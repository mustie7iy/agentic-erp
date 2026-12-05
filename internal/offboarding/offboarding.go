// Package offboarding is the data lifecycle of an offboarded tenant
// (ADR-0021): its data is exported to locked object storage, kept in the
// cell for a grace period, then erased. A worker does both in rounds; an
// operator may erase earlier through the control plane. What stays after
// the erasure is the tenant row (that the tenant existed, and what became
// of its data) and the audit schema (what happened, hash-chained and
// anchored); everything else of the tenant is gone from the cell and lives
// on in the export only. A tenant's erasure is refused while a legal hold
// of it stands (ADR-0079 §13, A007).
package offboarding

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/platform/audit"
	"github.com/mustie7iy/agentic-erp/internal/platform/blobstore"
	"github.com/mustie7iy/agentic-erp/internal/platform/clock"
	"github.com/mustie7iy/agentic-erp/internal/platform/database"
	"github.com/mustie7iy/agentic-erp/internal/platform/outbox"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/platform/worker"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// Actor is the worker's id in audit trails: a system actor, never a token
// holder.
var Actor = uuid.NewSHA1(uuid.NameSpaceURL, []byte("urn:agentic-erp:offboarding"))

// Holds counts the tenant's active legal holds (records context,
// records.TenantHolds) in tx, a transaction of the application role in the
// tenant's scope, and holds them against a hold placed meanwhile until tx
// ends.
type Holds interface {
	Active(ctx context.Context, tx pgx.Tx) (int, error)
}

// Worker exports and erases offboarded tenants.
type Worker struct {
	Pool       *database.Pool
	Store      blobstore.Store // where exports go and the tenant's objects are; nil: the worker does nothing
	Holds      Holds           // the tenant's legal holds, which refuse its erasure; nil: no tenant is erased
	AppRole    string          // erp_app: reads and records in the tenant's scope
	WorkerRole string          // erp_worker: finds tenants across the cell, runs the erasure
	Interval   time.Duration   // between rounds; default 1 minute
	Grace      time.Duration   // between export and erasure
	Retention  time.Duration   // how long exports are locked; 0 leaves them unlocked
	ChunkRows  int             // rows per export object; default 10000 (bounds the memory a table takes)
	Log        *slog.Logger
	Now        func() time.Time
	// Begin starts transactions; nil means Pool.Begin. Tests replace it to
	// inject database failures.
	Begin database.BeginFunc
}

func (w *Worker) begin(ctx context.Context, s database.Scope) (pgx.Tx, error) {
	return database.BeginOr(ctx, w.Pool, w.Begin, s)
}

func (w *Worker) now() time.Time {
	return clock.Now(w.Now).UTC()
}

// Export is what an export did.
type Export struct {
	Ref        string    `json:"export_ref"` // the manifest's key
	Tables     int       `json:"tables"`
	Rows       int64     `json:"rows"`
	ExportedAt time.Time `json:"exported_at"`
	EraseAfter time.Time `json:"erase_after"`
}

// Erasure is what an erasure did.
type Erasure struct {
	Rows     map[string]int64 `json:"rows"`    // deleted, per table
	Objects  int              `json:"objects"` // deleted from the tenant's prefix by the round that completed the erasure
	Kept     int              `json:"kept"`    // objects left: the export and the anchors, and any other whose retention holds
	ErasedAt time.Time        `json:"erased_at"`
}

// manifest describes an export: the tenant, when, every table with its
// rows and the hash of its file, and the audit chain head at the time.
type manifest struct {
	TenantID   uuid.UUID       `json:"tenant_id"`
	Tenant     json.RawMessage `json:"tenant"`
	ExportedAt time.Time       `json:"exported_at"`
	ChainHead  *ChainHead      `json:"audit_chain_head,omitempty"`
	Tables     []exportedTable `json:"tables"`
}

type exportedTable struct {
	Name   string `json:"name"`
	Part   int    `json:"part"` // 1, 2, ... within the table
	Key    string `json:"key"`
	Rows   int64  `json:"rows"`
	Bytes  int    `json:"bytes"`
	SHA256 string `json:"sha256"`
}

// RunOnce does one round: exports the tenants offboarded and not yet
// exported, then erases those whose grace period has ended. A tenant whose
// erasure is refused while legal holds of it stand waits: the round goes
// on with the others, and the next one tries it again.
func (w *Worker) RunOnce(ctx context.Context) (exported, erased int, err error) {
	toExport, toErase, err := w.pending(ctx)
	if err != nil {
		return 0, 0, err
	}
	for _, t := range toExport {
		if _, err := w.Export(ctx, t); err != nil {
			return exported, erased, fmt.Errorf("exporting tenant %s: %w", t, err)
		}
		exported++
	}
	for _, t := range toErase {
		switch _, err := w.Erase(ctx, t, Actor, nil); {
		case err == nil:
			erased++
		case problem.From(err).Code != LegalHoldCode: // a held tenant's refusal Erase has recorded
			return exported, erased, fmt.Errorf("erasing tenant %s: %w", t, err)
		}
	}
	return exported, erased, nil
}

// Run rounds until ctx ends, logging failures.
func (w *Worker) Run(ctx context.Context) {
	worker.Loop(ctx, w.Interval, time.Minute, func(ctx context.Context) (bool, error) {
		exported, erased, err := w.RunOnce(ctx)
		if exported+erased > 0 && !worker.Failed(ctx, err) {
			w.Log.InfoContext(ctx, "offboarding round", "exported", exported, "erased", erased)
		}
		return false, err
	}, w.Log, "offboarding round failed")
}

// pending finds the tenants to export and to erase, as the worker role.
func (w *Worker) pending(ctx context.Context) (toExport, toErase []uuid.UUID, err error) {
	tx, err := w.begin(ctx, database.Scope{Role: w.WorkerRole, ReadOnly: true})
	if err != nil {
		return nil, nil, err
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	if toExport, err = tenancy.TenantsToExport(ctx, tx); err != nil {
		return nil, nil, fmt.Errorf("offboarding: %w", err)
	}
	if toErase, err = tenancy.TenantsToErase(ctx, tx, w.now()); err != nil {
		return nil, nil, fmt.Errorf("offboarding: %w", err)
	}
	return toExport, toErase, nil
}

// tenantTable is a tenant table: the name an export records it under, its
// schema and table, from which SQL's identifier is built, and its primary
// key's columns in key order.
type tenantTable struct {
	Name   string // schema.table, as format('%I.%I') renders it
	Schema string
	Table  string
	Key    []string
}

// ident is the table's quoted identifier for SQL.
func (t tenantTable) ident() string { return pgx.Identifier{t.Schema, t.Table}.Sanitize() }

// order is the ORDER BY list an export reads the table in: its primary key,
// or the row's text (column 1 of the export's query) for a table without
// one. Rows must come in the same order in every round, whatever plan the
// database picks: a resumed export keeps the parts an earlier round stored
// and writes the rest, so an order that changed between the rounds would
// export some rows twice and others never, and the erasure that follows
// would lose those for good.
func (t tenantTable) order() string {
	if len(t.Key) == 0 {
		return "1"
	}
	cols := make([]string, len(t.Key))
	for i, c := range t.Key {
		cols[i] = "t." + pgx.Identifier{c}.Sanitize()
	}
	return strings.Join(cols, ", ")
}

// tenantTables lists the tenant tables: every table with a tenant_id
// column, partitioned parents rather than their partitions. Export, import
// and the fingerprint read and write every context's tables through this
// list (ADR-0021, ADR-0030): an accepted exception to going through the
// owning context (06 §6.7), since they move the tenant's data as data.
func tenantTables(ctx context.Context, tx pgx.Tx) ([]tenantTable, error) {
	rows, _ := tx.Query(ctx, `SELECT format('%I.%I', ns.nspname, c.relname), ns.nspname, c.relname,
		coalesce((SELECT array_agg(pk.attname::text ORDER BY k.ord) FROM pg_index i
			CROSS JOIN LATERAL unnest(i.indkey::int2[]) WITH ORDINALITY k(attnum, ord)
			JOIN pg_attribute pk ON pk.attrelid = i.indrelid AND pk.attnum = k.attnum
			WHERE i.indrelid = c.oid AND i.indisprimary), '{}')
		FROM pg_class c
		JOIN pg_namespace ns ON ns.oid = c.relnamespace
		JOIN pg_attribute a ON a.attrelid = c.oid AND a.attname = 'tenant_id' AND NOT a.attisdropped
		WHERE c.relkind IN ('r', 'p') AND NOT c.relispartition AND ns.nspname NOT IN ('pg_catalog', 'information_schema')
		ORDER BY 1`)
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[tenantTable])
	if err != nil {
		return list, fmt.Errorf("offboarding: list tenant tables: %w", err)
	}
	return list, nil
}

// Export writes the tenant's data to the store, one JSON Lines object per
// table and a manifest, all locked for Retention, and records the export
// on the tenant with the time its data may be erased. An export keyed by
// the tenant's offboarding time is written once: objects already there
// (an earlier round that did not get to record itself) are kept and
// described as stored.
func (w *Worker) Export(ctx context.Context, tenant uuid.UUID) (Export, error) {
	if w.Store == nil {
		return Export{}, problem.Unavailable("This server has no object storage; offboarded tenants are not exported.", 0)
	}
	ex, err := w.writeExport(ctx, tenant)
	if err != nil {
		return Export{}, err
	}
	if err := w.recordExport(ctx, tenant, ex); err != nil {
		return Export{}, err
	}
	return ex, nil
}

// writeExport writes the tables and the manifest of an offboarded tenant
// that has not been exported, in one read-only transaction, and describes
// the export.
func (w *Worker) writeExport(ctx context.Context, tenant uuid.UUID) (Export, error) {
	tx, err := w.begin(ctx, database.Scope{Role: w.AppRole, TenantID: tenant, ReadOnly: true})
	if err != nil {
		return Export{}, err
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	row, offboardedAt, err := readExportable(ctx, tx, tenant)
	if err != nil {
		return Export{}, err
	}
	list, err := tenantTables(ctx, tx)
	if err != nil {
		return Export{}, err
	}
	now := w.now()
	dir := blobstore.Key(tenant, blobstore.KindExports, strconv.FormatInt(offboardedAt.Unix(), 10))
	opts := blobstore.PutOptions{ContentType: "application/x-ndjson"}
	if w.Retention > 0 {
		opts.RetainUntil = now.Add(w.Retention)
	}
	m := manifest{TenantID: tenant, Tenant: row, ExportedAt: now}
	var ex Export
	for _, t := range list {
		if Ephemeral(t.Name) {
			continue
		}
		parts, rows, err := w.exportTable(ctx, tx, tenant, t, dir, opts)
		if err != nil {
			return Export{}, err
		}
		m.Tables = append(m.Tables, parts...)
		ex.Rows += rows
	}
	if m.ChainHead, err = readHead(ctx, tx, tenant); err != nil {
		return Export{}, err
	}
	body, _ := json.Marshal(m) // plain fields and raw JSON always encode
	opts.ContentType = "application/json"
	if _, err := w.put(ctx, dir+"/manifest.json", body, opts); err != nil {
		return Export{}, err
	}
	tx.Rollback(context.WithoutCancel(ctx)) // the read-only transaction is done
	ex.Ref, ex.Tables, ex.ExportedAt, ex.EraseAfter = dir+"/manifest.json", len(m.Tables), now, now.Add(w.Grace)
	return ex, nil
}

// readExportable reads the tenant row as JSON and its offboarding time,
// when the tenant is offboarded and not exported yet.
func readExportable(ctx context.Context, tx pgx.Tx, tenant uuid.UUID) (json.RawMessage, time.Time, error) {
	t, row, err := tenancy.TenantJSON(ctx, tx, tenant)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, time.Time{}, problem.NotFoundOf("tenant")
	}
	if err != nil {
		return nil, time.Time{}, fmt.Errorf("offboarding: %w", err)
	}
	if t.Status != "offboarded" || t.ExportedAt != nil {
		return nil, time.Time{}, problem.Conflict("tenancy.invalid_transition", "Only an offboarded tenant that has not been exported is exported.")
	}
	return row, t.UpdatedAt, nil
}

// recordExport records the export on the tenant, in its audit trail and
// its events.
func (w *Worker) recordExport(ctx context.Context, tenant uuid.UUID, ex Export) error {
	now := ex.ExportedAt
	tx, err := w.begin(ctx, database.Scope{Role: w.AppRole, TenantID: tenant})
	if err != nil {
		return err
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	recorded, err := tenancy.RecordExport(ctx, tx, tenant, now, ex.Ref, ex.EraseAfter)
	if err != nil {
		return fmt.Errorf("offboarding: %w", err)
	}
	if !recorded {
		return problem.Conflict("tenancy.invalid_transition", "The tenant was exported by another round.")
	}
	if err := database.SetActor(ctx, tx, Actor); err != nil {
		return err
	}
	payload := map[string]any{"tenant_id": tenant, "export_ref": ex.Ref, "tables": ex.Tables, "rows": ex.Rows, "erase_after": ex.EraseAfter}
	if _, err := outbox.Write(ctx, tx, tenant, Actor, "", outbox.Event{Context: "tenancy", Name: "tenant_exported", AggregateType: "tenancy.tenant", AggregateID: tenant, Payload: payload}); err != nil {
		return err
	}
	actor := reqctx.Principal{ID: Actor, Kind: reqctx.KindSystem, TenantID: tenant}
	if err := audit.Write(ctx, tx, actor, "", now, audit.Entry{Action: "tenancy.tenant.export", ObjectType: "tenancy.tenant", ObjectID: tenant, Outcome: "succeeded", Detail: payload}); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("offboarding: commit export of tenant %s: %w", tenant, err)
	}
	return nil
}

// exportTable streams a table's rows into objects of ChunkRows each, so a
// table takes a bounded amount of memory whatever its size, and returns the
// parts written and the rows they hold.
func (w *Worker) exportTable(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, t tenantTable, dir string, opts blobstore.PutOptions) ([]exportedTable, int64, error) {
	name := t.Name
	chunk := w.ChunkRows
	if chunk <= 0 {
		chunk = 10000
	}
	rows, _ := tx.Query(ctx, `SELECT row_to_json(t)::text FROM `+t.ident()+` t WHERE tenant_id = $1 ORDER BY `+t.order(), tenant) // errors surface from ForEachRow
	var parts []exportedTable
	var total int64
	var buf strings.Builder
	n := 0
	flush := func() error {
		if n == 0 {
			return nil
		}
		part := len(parts) + 1
		key := fmt.Sprintf("%s/%s.%05d.jsonl", dir, strings.ReplaceAll(name, `"`, ""), part)
		content, err := w.put(ctx, key, []byte(buf.String()), opts)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(content)
		parts = append(parts, exportedTable{Name: name, Part: part, Key: key, Rows: int64(n), Bytes: len(content), SHA256: hex.EncodeToString(sum[:])})
		total += int64(n)
		buf.Reset()
		n = 0
		return nil
	}
	var line string
	var stored error // a part that could not be stored, reported as such rather than as a read failure
	if _, err := pgx.ForEachRow(rows, []any{&line}, func() error {
		buf.WriteString(line)
		buf.WriteByte('\n')
		if n++; n == chunk {
			stored = flush()
		}
		return stored
	}); err != nil {
		if stored != nil {
			return nil, 0, stored
		}
		return nil, 0, fmt.Errorf("reading %s: %w", name, err)
	}
	if err := flush(); err != nil {
		return nil, 0, err
	}
	return parts, total, nil
}

// put stores an object of the export, or reads back the one already there
// so that the manifest describes what is stored.
func (w *Worker) put(ctx context.Context, key string, content []byte, opts blobstore.PutOptions) ([]byte, error) {
	err := w.Store.Put(ctx, key, content, opts)
	if errors.Is(err, blobstore.ErrExists) {
		stored, _, gerr := w.Store.Get(ctx, key)
		if gerr != nil {
			return nil, fmt.Errorf("reading the stored %s: %w", key, gerr)
		}
		return stored, nil
	}
	if err != nil {
		return nil, fmt.Errorf("storing %s: %w", key, err)
	}
	return content, nil
}

// Erase deletes the tenant's objects from the store but the locked ones,
// then its rows from every table but the audit schema, and records the
// erasure on the tenant row, in its audit trail (which starts over after
// the erasure's own entry) and its events. Only an exported tenant is
// erased; the actor is the worker or the operator who asked, with detail
// for the audit entry.
//
// The erasure is one transaction of the application role in the tenant's
// scope, the path an export reads the tenant's data by (row-level security
// stays on). It first counts the tenant's active legal holds, holding them
// against one placed meanwhile until it ends, and is refused while any
// stands (A007, ADR-0079 §13): refuseHeld records the refusal and nothing
// is deleted. Then the objects go, so a store that fails stops the erasure
// before any row goes, and the rows go in the transaction that records
// the erasure, so the counts it records are those deleted: a round that
// deleted rows and failed to record them would leave the next round
// nothing to count. The objects counted are those the round that
// completes the erasure deleted and kept, since an object store records
// nothing for an earlier round.
func (w *Worker) Erase(ctx context.Context, tenant, actor uuid.UUID, detail map[string]any) (Erasure, error) {
	if w.Holds == nil {
		return Erasure{}, fmt.Errorf("offboarding: erase tenant %s: no reader of its legal holds is wired, so it is not erased", tenant)
	}
	tx, err := w.begin(ctx, database.Scope{Role: w.AppRole, TenantID: tenant})
	if err != nil {
		return Erasure{}, err
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	held, err := w.Holds.Active(ctx, tx)
	if err != nil {
		return Erasure{}, fmt.Errorf("offboarding: legal holds of tenant %s: %w", tenant, err)
	}
	ref, err := erasable(ctx, tx, tenant)
	if err != nil {
		return Erasure{}, err
	}
	if held > 0 {
		return Erasure{}, refuseHeld(ctx, tx, tenant, actor, detail, held, w.now())
	}
	er := Erasure{ErasedAt: w.now()}
	if er.Objects, er.Kept, err = w.eraseObjects(ctx, tenant); err != nil {
		return Erasure{}, err
	}
	if er.Rows, err = w.eraseRows(ctx, tx, tenant, actor, detail, ref, er); err != nil {
		return Erasure{}, err
	}
	return er, nil
}

// LegalHoldCode is the problem code of a step of a tenant's offboarding
// refused while legal holds of the tenant stand (409): its erasure here,
// and the control plane's offboarding itself (A010).
const LegalHoldCode = "tenancy.legal_hold"

// HeldRefusal is the problem refusing a step of a tenant's offboarding
// while held active legal holds of it stand; refused says what does not
// happen. It names how many holds stand, never their reasons or what they
// cover: a reason may name a dispute, and a hold's partner a person.
func HeldRefusal(held int, refused string) *problem.Problem {
	holds := "1 active legal hold"
	if held > 1 {
		holds = strconv.Itoa(held) + " active legal holds"
	}
	return problem.Conflict(LegalHoldCode, "The tenant has "+holds+"; "+refused+" while any legal hold stands.")
}

// RecordHeld records in the tenant's audit trail that action on it was
// refused while held active legal holds stood, as actor with detail
// (how many holds stand added, nothing of them), and commits tx, which
// has changed nothing else.
func RecordHeld(ctx context.Context, tx pgx.Tx, actor reqctx.Principal, trace string, now time.Time, action string, held int, detail map[string]any) error {
	if err := database.SetActor(ctx, tx, actor.ID); err != nil {
		return err
	}
	entry := map[string]any{"source": "problem", "code": LegalHoldCode, "active_legal_holds": held}
	maps.Copy(entry, detail)
	if err := audit.Write(ctx, tx, actor, trace, now, audit.Entry{Action: action, ObjectType: "tenancy.tenant", ObjectID: actor.TenantID,
		Outcome: "refused", Detail: entry}); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("offboarding: commit the refused %s of tenant %s: %w", action, actor.TenantID, err)
	}
	return nil
}

// refuseHeld refuses the erasure of a tenant with held active legal holds
// and records the refusal in the tenant's audit trail, committing tx,
// which has deleted nothing. The worker tries again every round, so its
// refusal is recorded once while the tenant's trail records nothing after
// it (refusedAlready); an operator's or a restore's, each a request of
// its own, every time.
func refuseHeld(ctx context.Context, tx pgx.Tx, tenant, actor uuid.UUID, detail map[string]any, held int, now time.Time) error {
	refusal := HeldRefusal(held, "its data is not erased")
	if actor == Actor {
		switch again, err := refusedAlready(ctx, tx, tenant, held); {
		case err != nil:
			return err
		case again:
			return refusal
		}
	}
	principal := reqctx.Principal{ID: actor, Kind: reqctx.KindSystem, TenantID: tenant}
	if err := RecordHeld(ctx, tx, principal, "", now, "tenancy.tenant.erase", held, detail); err != nil {
		return err
	}
	return refusal
}

// refusedAlready tells whether the tenant's latest audit entry is the
// worker's refusal of its erasure for as many holds.
func refusedAlready(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, held int) (bool, error) {
	var again bool
	err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM audit.chain_head h
		JOIN audit.audit_event e ON e.tenant_id = h.tenant_id AND e.seq = h.seq
		WHERE h.tenant_id = $1 AND e.action = 'tenancy.tenant.erase' AND e.outcome = 'refused' AND e.actor_id = $2
			AND e.detail ->> 'active_legal_holds' = $3)`, tenant, Actor, strconv.Itoa(held)).Scan(&again)
	if err != nil {
		return false, fmt.Errorf("offboarding: read the latest audit entry of tenant %s: %w", tenant, err)
	}
	return again, nil
}

// erasable reads the tenant's lifecycle and returns its export's
// reference when it is exported and not erased.
func erasable(ctx context.Context, tx pgx.Tx, tenant uuid.UUID) (string, error) {
	t, err := tenancy.GetLifecycle(ctx, tx, tenant)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", problem.NotFoundOf("tenant")
	}
	if err != nil {
		return "", fmt.Errorf("offboarding: %w", err)
	}
	switch {
	case t.Status != "offboarded" || t.ExportedAt == nil:
		return "", problem.Conflict("tenancy.invalid_transition", "Only an offboarded tenant whose export is complete is erased.")
	case t.ErasedAt != nil:
		return "", problem.Conflict("tenancy.invalid_transition", "The tenant has already been erased.")
	}
	return *t.ExportRef, nil // set with exported_at
}

// eraseRows deletes the rows of the tenant as the worker, the role that
// may run the erasure, and records the erasure as the application in the
// tenant's scope, committing tx, and returns the rows deleted per table.
func (w *Worker) eraseRows(ctx context.Context, tx pgx.Tx, tenant, actor uuid.UUID, detail map[string]any, ref string, er Erasure) (map[string]int64, error) {
	if err := database.Rescope(ctx, tx, database.Scope{Role: w.WorkerRole}); err != nil {
		return nil, err
	}
	if err := tx.QueryRow(ctx, `SELECT platform.erase_tenant($1)`, tenant).Scan(&er.Rows); err != nil {
		return nil, fmt.Errorf("offboarding: erase rows of tenant %s: %w", tenant, err)
	}
	if err := database.Rescope(ctx, tx, database.Scope{Role: w.AppRole, TenantID: tenant}); err != nil {
		return nil, err
	}
	if err := recordErasure(ctx, tx, tenant, actor, detail, ref, er); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("offboarding: commit erasure of tenant %s: %w", tenant, err)
	}
	return er.Rows, nil
}

// recordErasure records the erasure on the tenant row, in its audit trail
// (which starts over after this entry) and its events.
func recordErasure(ctx context.Context, tx pgx.Tx, tenant, actor uuid.UUID, detail map[string]any, ref string, er Erasure) error {
	recorded, err := tenancy.RecordErasure(ctx, tx, tenant, er.ErasedAt)
	if err != nil {
		return fmt.Errorf("offboarding: %w", err)
	}
	if !recorded {
		return problem.Conflict("tenancy.invalid_transition", "The tenant was erased by another round.")
	}
	if err := database.SetActor(ctx, tx, actor); err != nil {
		return err
	}
	var rows int64
	for _, n := range er.Rows {
		rows += n
	}
	payload := map[string]any{"tenant_id": tenant, "export_ref": ref, "rows": rows, "objects": er.Objects}
	if _, err := outbox.Write(ctx, tx, tenant, actor, "", outbox.Event{Context: "tenancy", Name: "tenant_erased", AggregateType: "tenancy.tenant", AggregateID: tenant, Payload: payload}); err != nil {
		return err
	}
	entry := map[string]any{"export_ref": ref, "rows": er.Rows, "objects": er.Objects, "objects_kept": er.Kept}
	for k, v := range detail {
		entry[k] = v
	}
	principal := reqctx.Principal{ID: actor, Kind: reqctx.KindSystem, TenantID: tenant}
	return audit.Write(ctx, tx, principal, "", er.ErasedAt, audit.Entry{Action: "tenancy.tenant.erase", ObjectType: "tenancy.tenant", ObjectID: tenant, Outcome: "succeeded", Detail: entry})
}

// eraseObjects deletes the tenant's objects and its analytical store
// (ADR-0044; its pointer rows go with the tenant's rows), keeping and
// counting its export and its audit anchors, which it never deletes, and
// any other object whose retention holds.
//
// The export and the anchors are kept by the erasure itself, not by the
// store's lock: a versioned S3 bucket under Object Lock answers a DELETE
// without a version with a delete marker, so the object would vanish from
// reads while its version stays locked, and a store without retention
// (ERP_OBJECT_RETENTION 0, a directory in development) would delete it
// outright. Either way the export could not be reinstated (import.go) and
// the verifier would find the chain's anchors gone and report tampering
// (ADR-0021 As built, coordinator 2026-11-17).
func (w *Worker) eraseObjects(ctx context.Context, tenant uuid.UUID) (deleted, kept int, err error) {
	eraser, ok := w.Store.(blobstore.Eraser)
	if !ok {
		return 0, 0, nil
	}
	var keys []string
	for _, prefix := range blobstore.TenantPrefixes(tenant) {
		listed, err := eraser.List(ctx, prefix)
		if err != nil {
			return 0, 0, err
		}
		keys = append(keys, listed...)
	}
	keep := []string{blobstore.Key(tenant, blobstore.KindExports, ""), blobstore.Key(tenant, blobstore.KindAnchors, "")}
	for _, key := range keys {
		if strings.HasPrefix(key, keep[0]) || strings.HasPrefix(key, keep[1]) {
			kept++
			continue
		}
		switch err := eraser.Delete(ctx, key); {
		case errors.Is(err, blobstore.ErrLocked):
			kept++
		case err != nil:
			return deleted, kept, err
		default:
			deleted++
		}
	}
	return deleted, kept, nil
}
