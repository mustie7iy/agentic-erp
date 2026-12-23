package materials

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/approvals"
	"github.com/mustie7iy/agentic-erp/internal/platform/audit"
	"github.com/mustie7iy/agentic-erp/internal/platform/authz"
	"github.com/mustie7iy/agentic-erp/internal/platform/errs"
	"github.com/mustie7iy/agentic-erp/internal/platform/numbering"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// Mass changes of materials (ADR-0082 As built V342; SAP MM17's mass
// maintenance, governed as SAP MDG's mass change request is: one change
// request for many objects, one approval; from memory): one request sets
// the same material group, or the same status at one plant, on up to
// MaxMassMaterials materials. It is checked as a change of each material
// is (Change), opens a pending material change of each material it
// changes, as a single change does, and leaves out the materials already
// as it asks; one approval request decides them all: approved, each is
// applied to its material as it is then; rejected or withdrawn, each is
// closed alike. A material it changes takes no other change meanwhile
// (material_change_one_pending), but a block.

// MaxMassMaterials is the most materials one mass change names: a
// planner's selection of a material group or a plant's range, and what one
// transaction locks and writes.
const MaxMassMaterials = 500

// MassPlantStatus is the status a mass change sets at one plant: a
// configured plant status's code in force from ValidFrom (YYYY-MM-DD, the
// plant company's day; "" at once), "" removing the plant's status.
type MassPlantStatus struct {
	PlantID   uuid.UUID `json:"plant_id"`
	Status    string    `json:"status,omitempty"`
	ValidFrom string    `json:"status_valid_from,omitempty"`
}

// MassInput is a mass change as a request asks for it: the materials by
// id, and what it sets, the group, a plant's status or both.
type MassInput struct {
	Materials []uuid.UUID
	Group     *string
	Plant     *MassPlantStatus
	Reason    string
}

// Unchanged is a material a mass change left out: it was already as the
// change asks.
type Unchanged struct {
	MaterialID uuid.UUID `json:"material_id"`
	Number     string    `json:"number"`
}

// MassRequested is a mass change's payload: what it sets, nil when it
// leaves it, and the materials it left out.
type MassRequested struct {
	Group     *string          `json:"material_group,omitempty"`
	Plant     *MassPlantStatus `json:"plant_status,omitempty"`
	Unchanged []Unchanged      `json:"unchanged"`
}

// MassChange is a row of materials.material_mass_change; its statuses are
// a material change's (ChangePending, ChangeApplied, ChangeRejected,
// ChangeCancelled).
type MassChange struct {
	ID                   uuid.UUID
	Number               string
	Requested            MassRequested
	Reason, Status       string
	MaterialsChanged     int32
	WorkflowRequestID    *uuid.UUID
	RequestedBy          uuid.UUID
	AppliedAt            *time.Time
	Version              int32
	CreatedAt, UpdatedAt time.Time
	CreatedBy, UpdatedBy uuid.UUID
}

const massColumns = `id, number, payload, reason, status, materials_changed, workflow_request_id, requested_by, applied_at, version, created_at,
	created_by, updated_at, updated_by`

func scanMass(row pgx.Row) (MassChange, error) {
	var c MassChange
	err := row.Scan(&c.ID, &c.Number, &c.Requested, &c.Reason, &c.Status, &c.MaterialsChanged, &c.WorkflowRequestID, &c.RequestedBy, &c.AppliedAt,
		&c.Version, &c.CreatedAt, &c.CreatedBy, &c.UpdatedAt, &c.UpdatedBy)
	return c, errs.Wrapf(err, "scan material mass change")
}

// getMass reads a mass change; lock takes its row lock.
func getMass(ctx context.Context, tx pgx.Tx, id uuid.UUID, lock bool) (MassChange, error) {
	q := `SELECT ` + massColumns + ` FROM materials.material_mass_change WHERE id = $1`
	if lock {
		q += ` FOR UPDATE`
	}
	c, err := scanMass(tx.QueryRow(ctx, q, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return c, problem.NotFoundOf("material mass change")
	}
	if err != nil {
		return c, fmt.Errorf("materials: read material mass change %s: %w", id, err)
	}
	return c, nil
}

// member is a material a mass change changes: the material under its
// lock, what its change asks for and its audit detail.
type member struct {
	m      Material
	req    Requested
	detail map[string]any
}

// RequestMass requests a mass change (MassInput): its fields are checked
// once (checkMass), then each material, locked in id order (ADR-0008: two
// mass changes naming the same materials lock them in one order), as a
// change of it is checked; a refusal names the material by its index
// (material_ids[i]), an unknown one as 422 request.reference_not_found. A material already as the change asks is left out;
// when every one is, it is refused (422 materials.nothing_to_change).
func (e *Endpoints) RequestMass(ctx context.Context, in MassInput) (MassChange, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return MassChange{}, err
	}
	if err := e.checkMass(ctx, in); err != nil {
		return MassChange{}, err
	}
	members, unchanged, err := e.members(ctx, tx, in)
	if err != nil {
		return MassChange{}, err
	}
	if len(members) == 0 {
		return MassChange{}, problem.Unprocessable("materials.nothing_to_change", "Every material named is already as the mass change asks.")
	}
	mc, err := insertMass(ctx, tx, p, in, unchanged, len(members))
	if err != nil {
		return MassChange{}, err
	}
	if err := recordMass(ctx, mc, "materials.mass_change.request", map[string]any{"number": mc.Number, "material_group": in.Group,
		"plant_status": in.Plant, "materials_changed": mc.MaterialsChanged, "unchanged": len(unchanged)}); err != nil {
		return MassChange{}, err
	}
	for _, mb := range members {
		if err := requestMember(ctx, tx, p, mc, mb, in.Reason); err != nil {
			return MassChange{}, err
		}
	}
	return e.openMass(ctx, tx, p, mc)
}

// checkMass checks what a mass change sets and names: each material once
// (422 materials.material_listed_twice naming material_ids[i]), at least
// one field (422 materials.nothing_to_change), a group the configuration
// allows (422 materials.unknown_material_group naming material_group), and
// an active plant of a company the caller may act in (422
// materials.plant_invalid naming plant_status.plant_id) with a status of
// the configuration's (422 materials.unknown_plant_status naming
// plant_status.status) and a valid-from day only with one (422
// materials.invalid_plant_status naming plant_status.status_valid_from).
func (e *Endpoints) checkMass(ctx context.Context, in MassInput) error {
	seen := map[uuid.UUID]bool{}
	for i, id := range in.Materials {
		if seen[id] {
			return problem.Invalid("materials.material_listed_twice", fmt.Sprintf("material_ids[%d]", i), "The material is named twice.")
		}
		seen[id] = true
	}
	if in.Group == nil && in.Plant == nil {
		return problem.Unprocessable("materials.nothing_to_change", "The mass change sets neither a material group nor a plant's status.")
	}
	doc, err := e.settings(ctx)
	if err != nil {
		return err
	}
	if in.Group != nil {
		if err := checkGroup(doc.Materials, *in.Group); err != nil {
			return err
		}
	}
	if in.Plant == nil {
		return nil
	}
	plant := []PlantInput{{PlantID: in.Plant.PlantID, Status: in.Plant.Status, StatusValidFrom: in.Plant.ValidFrom}}
	err = checkPlantStatuses(doc.Materials, plant)
	if err == nil {
		_, err = e.checkPlants(ctx, plant)
	}
	return problem.Renamed(err, func(field string) (string, bool) {
		rest, ok := strings.CutPrefix(field, "plants[0]")
		return "plant_status" + rest, ok
	})
}

// members reads the materials a mass change names under their locks, in
// id order, and is those it changes, each with what its change asks for,
// and those it leaves out.
func (e *Endpoints) members(ctx context.Context, tx pgx.Tx, in MassInput) ([]member, []Unchanged, error) {
	access, err := authz.Companies(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("materials: company access for a mass change: %w", err)
	}
	index := make(map[uuid.UUID]int, len(in.Materials))
	for i, id := range in.Materials {
		index[id] = i
	}
	var members []member
	unchanged := []Unchanged{}
	for _, id := range slices.SortedFunc(slices.Values(in.Materials), byBytes) {
		mb, same, err := e.member(ctx, tx, id, in, access)
		if err != nil {
			field := fmt.Sprintf("material_ids[%d]", index[id])
			if problem.From(err).Status == http.StatusNotFound {
				return nil, nil, problem.ReferenceNotFound(field, "material", "No material has this id.")
			}
			return nil, nil, problem.Led(err, field+": ")
		}
		if same {
			unchanged = append(unchanged, Unchanged{MaterialID: mb.m.ID, Number: mb.m.Number})
			continue
		}
		members = append(members, mb)
	}
	slices.SortFunc(unchanged, func(a, b Unchanged) int { return strings.Compare(a.Number, b.Number) })
	return members, unchanged, nil
}

// member reads one material of a mass change under its lock and checks
// its change as Change checks one: not pending (409
// materials.invalid_status), no change pending (409
// materials.change_pending), at the plant whose status the change sets
// (422 materials.not_at_plant); same is true when the change would leave
// it as it is.
func (e *Endpoints) member(ctx context.Context, tx pgx.Tx, id uuid.UUID, in MassInput, access authz.Access) (member, bool, error) {
	m, err := load(ctx, tx, id, true)
	if err != nil {
		return member{}, false, err
	}
	switch {
	case m.Status == Pending:
		return member{}, false, problem.Conflict("materials.invalid_status", "Material "+m.Number+" is pending until its create change is decided.")
	case m.PendingChangeNumber != nil:
		return member{}, false, problem.Conflict("materials.change_pending", "Material "+m.Number+" has a pending change, "+*m.PendingChangeNumber+
			"; it is decided first.")
	}
	ch := Change{Group: in.Group}
	if in.Plant != nil {
		plants, ok := plantsWith(m, access, *in.Plant)
		if !ok {
			return member{}, false, problem.Unprocessable("materials.not_at_plant", "Material "+m.Number+
				" is not extended to the plant whose status the mass change sets.")
		}
		ch.Plants = &plants
	}
	req, fields, before, to, err := e.requested(ctx, tx, m, ch)
	if p := (*problem.Problem)(nil); errors.As(err, &p) && p.Code == "materials.nothing_to_change" {
		return member{m: m}, true, nil
	}
	if err != nil {
		return member{}, false, err
	}
	return member{m: m, req: req, detail: map[string]any{"number": m.Number, "fields": fields, "before": before.detail(fields),
		"after": to.detail(fields)}}, false, nil
}

// plantsWith are the material's plants in the caller's companies as a
// change gives them: each keeps what it has (KeepStatus and the other
// Keep fields, so a field the plant gains later is kept too), but the
// one whose status the mass change sets; ok is false when the material
// is not at that plant.
func plantsWith(m Material, access authz.Access, ps MassPlantStatus) ([]PlantInput, bool) {
	var out []PlantInput
	found := false
	for _, p := range m.Plants {
		if !access.Allows(p.LegalEntityID) {
			continue
		}
		in := PlantInput{PlantID: p.PlantID, StorageLocations: p.StorageLocations, KeepStatus: true, KeepPlannedDelivery: true,
			KeepQualityInspection: true}
		if p.PlantID == ps.PlantID {
			in.Status, in.StatusValidFrom, in.KeepStatus, found = ps.Status, ps.ValidFrom, false, true
		}
		out = append(out, in)
	}
	return out, found
}

// insertMass writes the mass change, pending.
func insertMass(ctx context.Context, tx pgx.Tx, p reqctx.Principal, in MassInput, unchanged []Unchanged, changed int) (MassChange, error) {
	number, err := numbering.Next(ctx, tx, p.TenantID, "materials", "material_mass_change", "MM")
	if err != nil {
		return MassChange{}, fmt.Errorf("materials: number a material mass change: %w", err)
	}
	c, err := scanMass(tx.QueryRow(ctx, `INSERT INTO materials.material_mass_change (tenant_id, id, number, payload, reason, status, materials_changed,
			requested_by, created_by, updated_by)
		VALUES ($1, $2, $3, $4, $5, 'pending', $6, $7, $7, $7) RETURNING `+massColumns,
		p.TenantID, uuid.Must(uuid.NewV7()), number, MassRequested{Group: in.Group, Plant: in.Plant, Unchanged: unchanged}, in.Reason, changed, p.ID))
	if err != nil {
		return c, fmt.Errorf("materials: insert material mass change %s: %w", number, err)
	}
	return c, nil
}

// requestMember writes the pending change of one material of the mass
// change, audited and published as a single change's request is.
func requestMember(ctx context.Context, tx pgx.Tx, p reqctx.Principal, mc MassChange, mb member, reason string) error {
	c, err := insertChange(ctx, tx, p, KindUpdate, mb.m.ID, mb.req, reason, nil, false, &mc.ID)
	if err != nil {
		return err
	}
	mb.detail["material_change_id"], mb.detail["material_change_number"] = c.ID, c.Number
	mb.detail["mass_change_id"], mb.detail["mass_change_number"] = mc.ID, mc.Number
	return recordChange(ctx, c, mb.m, "materials.change.request", nil, mb.detail)
}

// recordMass adds the audit record of a mass change's step (ADR-0011).
// It publishes no event of its own: each material change it opens or
// decides publishes MaterialChangeChanged, and each material it changes
// MaterialChanged, which are what consumers act on.
func recordMass(ctx context.Context, mc MassChange, action string, detail map[string]any) error {
	if err := audit.Record(ctx, action, "materials.material_mass_change", mc.ID, detail); err != nil {
		return fmt.Errorf("materials: record %s of material mass change %s: %w", action, mc.Number, err)
	}
	return nil
}

// openMass opens the approval request of a pending mass change and links
// it; one the configuration needs no approval for is applied at once.
func (e *Endpoints) openMass(ctx context.Context, tx pgx.Tx, p reqctx.Principal, mc MassChange) (MassChange, error) {
	id, needed, err := e.Approvals.Open(ctx, approvals.NewRequest{ObjectType: approvals.MaterialMassChange, ObjectID: mc.ID,
		Title: fmt.Sprintf("Material mass change %s of %d materials", mc.Number, mc.MaterialsChanged)})
	if err != nil {
		return MassChange{}, fmt.Errorf("materials: open the approval of material mass change %s: %w", mc.Number, err)
	}
	if !needed {
		return e.decideMass(ctx, mc.ID, ChangeApplied, "apply")
	}
	linked, err := scanMass(tx.QueryRow(ctx, `UPDATE materials.material_mass_change SET workflow_request_id = $2, version = version + 1, updated_by = $3
		WHERE id = $1 RETURNING `+massColumns, mc.ID, id, p.ID))
	if err != nil {
		return linked, fmt.Errorf("materials: link material mass change %s to approval request %s: %w", mc.Number, id, err)
	}
	return linked, nil
}

// massChanges are a mass change's material changes in its materials' id
// order, the order its request locked them in.
func massChanges(ctx context.Context, tx pgx.Tx, id uuid.UUID) ([]MaterialChange, error) {
	rows, _ := tx.Query(ctx, `SELECT `+changeColumns+` FROM materials.material_change WHERE mass_change_id = $1 ORDER BY material_id`, id)
	cs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (MaterialChange, error) { return scanChange(r) })
	if err != nil {
		return nil, fmt.Errorf("materials: the changes of material mass change %s: %w", id, err)
	}
	return cs, nil
}

// decideMass decides a pending mass change: each of its material changes
// applied (status ChangeApplied), rejected or cancelled, then the mass
// change itself (409 materials.invalid_status when it is not pending).
// Its materials are locked first, in id order, as its request locked
// them, then the mass change, then each material change (decided), so a
// decision takes its locks in the order the request and a single change
// of one of its materials take theirs: material before change (ADR-0008).
func (e *Endpoints) decideMass(ctx context.Context, id uuid.UUID, status, action string) (MassChange, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return MassChange{}, err
	}
	if _, err := getMass(ctx, tx, id, false); err != nil {
		return MassChange{}, err
	}
	cs, err := massChanges(ctx, tx, id)
	if err != nil {
		return MassChange{}, err
	}
	for _, c := range cs {
		if _, err := load(ctx, tx, c.MaterialID, true); err != nil {
			return MassChange{}, err
		}
	}
	mc, err := getMass(ctx, tx, id, true)
	if err != nil {
		return MassChange{}, err
	}
	if mc.Status != ChangePending {
		return mc, problem.Conflict("materials.invalid_status", "Material mass change "+mc.Number+" is "+mc.Status+"; "+action+" requires it pending.")
	}
	for _, c := range cs {
		if err := e.decideMember(ctx, tx, p, c.ID, status, action); err != nil {
			return MassChange{}, problem.Led(err, "Material change "+c.Number+" of mass change "+mc.Number+": ")
		}
	}
	closed, err := scanMass(tx.QueryRow(ctx, `UPDATE materials.material_mass_change SET status = $2, applied_at = CASE WHEN $2 = 'applied' THEN now() END,
			version = version + 1, updated_by = $3 WHERE id = $1 AND status = 'pending' RETURNING `+massColumns, id, status, p.ID))
	if err != nil {
		return MassChange{}, fmt.Errorf("materials: %s material mass change %s: %w", action, mc.Number, err)
	}
	return closed, recordMass(ctx, closed, "materials.mass_change."+action, map[string]any{"number": closed.Number, "status": closed.Status,
		"materials_changed": closed.MaterialsChanged})
}

// decideMember applies, rejects or cancels one material change of a mass
// change, as its own decision would.
func (e *Endpoints) decideMember(ctx context.Context, tx pgx.Tx, p reqctx.Principal, change uuid.UUID, status, action string) error {
	c, m, err := decided(ctx, tx, change, action)
	if err != nil {
		return err
	}
	if status == ChangeApplied {
		_, err = e.applyDecided(ctx, tx, p, c, m)
		return err
	}
	_, err = closeChange(ctx, tx, p, c, m, status, action)
	return err
}

// MassApprovals moves material mass changes on when their approval
// requests complete (approvals.Handler, approvals.Locator).
type MassApprovals struct{ Endpoints *Endpoints }

// Approved applies the mass change's material changes.
func (a MassApprovals) Approved(ctx context.Context, mass, _ uuid.UUID) error {
	_, err := a.Endpoints.decideMass(ctx, mass, ChangeApplied, "apply")
	return err
}

// Rejected rejects them.
func (a MassApprovals) Rejected(ctx context.Context, mass, _ uuid.UUID, _ string) error {
	_, err := a.Endpoints.decideMass(ctx, mass, ChangeRejected, "reject")
	return err
}

// Cancelled withdraws them: the requester cancelled the request.
func (a MassApprovals) Cancelled(ctx context.Context, mass, _ uuid.UUID, _ string) error {
	_, err := a.Endpoints.decideMass(ctx, mass, ChangeCancelled, "cancel")
	return err
}

// Resources is where the API reads each mass change.
func (MassApprovals) Resources(_ context.Context, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	return approvals.Paths("/v1/material-mass-changes/%s", ids), nil
}
