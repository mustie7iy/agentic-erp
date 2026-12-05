package inventory

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"math/big"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/materials"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// Serial numbers (S2g; ADR-0082 As built S2g): a material with a serial
// number profile (materials.Material.SerialManaged, fixed once created)
// is moved only in whole units of its base unit by items that name the
// serial number of each unit. A serial number is unique for its material
// and in stock at most once: inventory.serial holds where it is now, and
// only its movements (inventory.movement_serial, its history) move it.
// The first receipt that names a serial number writes it, out of stock; a
// posting then locks the serial numbers its lines move, after the
// locations' and batches' stock rows, in one order, and refuses a receipt
// of one in stock or an issue of one not in stock at the line's location.
// A purchase order's goods receipt and its reversal carry them too (S2g1),
// as do a delivery's goods issue and its reversal (S2g2). The movement
// types that carry no serial numbers yet (a count's, a transfer between
// stock types) refuse a serial-managed material.
//
// Stock transport orders (S2g3; ADR-0082 As built S2g3): a unit issued by
// a stock transport order's goods issue (351, its line in transit naming
// it) or an intercompany one's (643, issuing it via transit) is in
// transit: in no stock, at neither plant, and no movement but the one
// taking it out of transit moves it (the 101's line in transit, or the
// receiving company's purchase order receipt via transit); that receipt's
// reversal (102) puts it back in transit. A unit is in transit by the
// goods issue that put it there, and a receipt takes out only that goods
// issue's units (Line.TransitDocumentID); which of them an order's
// receipt names is procurement's check (SerialsInTransit), which knows
// the order.

func init() {
	// takeSerials refuses both first, naming the serial number; these are
	// the database's answers should one pass it.
	problem.RegisterConstraint("serial_in_stock_once", func() *problem.Problem {
		return problem.Conflict("inventory.serial_in_stock", "A goods movement would receive a serial number that is in stock already.")
	})
	problem.RegisterConstraint("serial_issued_from_stock", func() *problem.Problem {
		return problem.Conflict("inventory.serial_not_in_stock", "A goods movement would issue a serial number not in stock at its location.")
	})
	problem.RegisterConstraint("serial_held_in_transit", func() *problem.Problem {
		return problem.Conflict("inventory.serial_in_transit", "A goods movement would receive a serial number that is in transit.")
	})
	problem.RegisterConstraint("serial_from_transit", func() *problem.Problem {
		return problem.Conflict("inventory.serial_not_in_transit", "A goods movement would take a serial number out of transit that is not in transit.")
	})
}

// lowerFirst is a movement type's name inside a sentence.
func lowerFirst(s string) string {
	return strings.ToLower(s[:1]) + s[1:]
}

// serialsOf checks an item's serial numbers: one for each unit it moves
// when the material is serial-managed and the movement type carries
// serial numbers, a whole number of units of the base unit, and none when
// the material is not serial-managed. A stock transport order's items at
// its creation (trackedLater) name none, but move whole units, which its
// goods issue names (S2g3).
func serialsOf(at string, it ItemInput, mt movementType, m materials.Material, base *big.Rat) error {
	n := len(it.SerialNumbers)
	switch {
	case m.SerialManaged && !mt.carriesSerials():
		return problem.Invalid("inventory.serial_not_supported", at+"material_id", "Material "+m.Number+" has a serial number profile; a "+
			lowerFirst(mt.name)+" does not carry serial numbers yet.")
	case !m.SerialManaged && n > 0:
		return problem.Invalid("inventory.serial_not_allowed", at+"serial_numbers", "Material "+m.Number+" has no serial number profile; the item "+
			"names no serial numbers.")
	case !m.SerialManaged:
		return nil
	case !base.IsInt():
		return problem.Invalid("inventory.serial_quantity", at+"quantity", "Material "+m.Number+" has a serial number profile, so an item moves whole "+
			"units of its base unit "+m.BaseUnit+", one serial number each; "+it.Quantity+" "+it.Unit+" is "+money.PlainQuantity(base)+" "+m.BaseUnit+".")
	case !mt.trackedLater && big.NewInt(int64(n)).Cmp(base.Num()) != 0:
		return problem.Invalid("inventory.serial_required", at+"serial_numbers", fmt.Sprintf("Material %s has a serial number profile; the item "+
			"moves %s %s and names %d serial numbers, one for each unit.", m.Number, money.PlainQuantity(base), m.BaseUnit, n))
	}
	return nil
}

// serialKey is a serial number of a material.
type serialKey struct {
	material uuid.UUID
	number   string
}

// compare orders serial keys as every posting writes and locks their
// rows: by material as PostgreSQL orders uuids (bytewise), then number
// (the C collation's order of the capitals, digits, '-' and '_' a number
// is made of, which is bytewise too).
func (k serialKey) compare(o serialKey) int {
	return cmp.Or(bytes.Compare(k.material[:], o.material[:]), strings.Compare(k.number, o.number))
}

// repeatedSerials refuses a serial number that a document's items name
// twice: a unit moves once in a document (a transfer's item receives what
// it issues, as two lines of one item).
func repeatedSerials(in []ItemInput) error {
	first := map[serialKey]bool{}
	for i, it := range in {
		for j, s := range it.SerialNumbers {
			k := serialKey{it.MaterialID, s}
			if first[k] {
				// The detail names no item: a goods receipt numbers its items
				// otherwise (procurement renumbers the field alone).
				return problem.Invalid("inventory.serial_repeated", fmt.Sprintf("items[%d].serial_numbers[%d]", i, j), "Serial number "+s+
					" is named twice in the document; each unit moves once in a document.")
			}
			first[k] = true
		}
	}
	return nil
}

// place is a storage location of a plant a serial number is in stock at.
type place struct{ plant, location uuid.UUID }

// whereabouts is where a serial number is: in stock at a place, in
// transit by a goods issue (S2g3; uuid.Nil while the document putting it
// there is being posted), or neither (issued, or not received yet).
type whereabouts struct {
	at      *place
	transit bool
	by      uuid.UUID
}

// takeSerials writes the serial numbers the receiving lines name the
// first time, out of stock, and locks every serial number the lines
// move, in serialKey order, after the caller locked the stock rows; then
// it walks the lines in their order, as movement_serial_moves applies
// them, and refuses a receipt of a serial number in stock (409
// inventory.serial_in_stock) or an issue of one not in stock at the
// line's location (409 inventory.serial_not_in_stock), each naming it.
func takeSerials(ctx context.Context, tx pgx.Tx, p reqctx.Principal, company uuid.UUID, lines []Line, r refs) error {
	keys, received := serialKeys(lines)
	if len(keys) == 0 {
		return nil
	}
	at, err := lockSerials(ctx, tx, p, company, received, keys)
	if err != nil {
		return err
	}
	for _, l := range lines {
		if err := moveSerials(l, at, r); err != nil {
			return err
		}
	}
	return nil
}

// serialKeys are the serial numbers the lines move and those of them the
// receiving lines name, each once and sorted.
func serialKeys(lines []Line) (keys, received []serialKey) {
	all, in := map[serialKey]bool{}, map[serialKey]bool{}
	for _, l := range lines {
		receives := money.ParseRat(l.Quantity).Sign() > 0
		for _, s := range l.SerialNumbers {
			all[serialKey{l.MaterialID, s}] = true
			in[serialKey{l.MaterialID, s}] = in[serialKey{l.MaterialID, s}] || receives
		}
	}
	for k := range all {
		keys = append(keys, k)
		if in[k] {
			received = append(received, k)
		}
	}
	slices.SortFunc(keys, serialKey.compare)
	slices.SortFunc(received, serialKey.compare)
	return keys, received
}

// moveSerials applies a line to where its serial numbers are, as
// movement_serial_moves does, refusing what it refuses: a receipt of one
// in stock or in transit, an issue of one not at the line's location, and
// taking one out of transit that is not in transit by the goods issue the
// line names (S2g3).
func moveSerials(l Line, at map[serialKey]*whereabouts, r refs) error {
	here, issue := &place{l.PlantID, l.StorageLocationID}, money.ParseRat(l.Quantity).Sign() < 0
	fromTransit := (issue && l.InTransit) || (!issue && l.ViaTransit)
	for _, s := range l.SerialNumbers {
		k := serialKey{l.MaterialID, s}
		w := at[k]
		if w == nil {
			w = &whereabouts{} // never received: in no stock
			at[k] = w
		}
		if err := serialRefused(s, l, *w, here, issue, fromTransit, r); err != nil {
			return err
		}
		*w = movedTo(l, here, issue)
	}
	return nil
}

// movedTo is where line l leaves a serial number it moves: an issue at a
// location out of stock, into transit via transit (by the goods issue a
// reversed receipt names, else by the line's own document); out of
// transit by a line in transit, nowhere; a receipt at the location, or in
// transit by a line in transit, by its own document.
func movedTo(l Line, here *place, issue bool) whereabouts {
	var by uuid.UUID // the document being posted
	if l.TransitDocumentID != nil {
		by = *l.TransitDocumentID
	}
	switch {
	case issue && l.InTransit:
		return whereabouts{}
	case issue:
		return whereabouts{transit: l.ViaTransit, by: by}
	case l.InTransit:
		return whereabouts{transit: true, by: by}
	}
	return whereabouts{at: here}
}

// serialRefused refuses moving serial number s by line l from where it is
// (w): an issue of one not at the line's location (here), taking one out
// of transit that is not in transit by the goods issue the line names, and
// a receipt, at a location or into transit, of one in transit or in stock.
// Neither transit refusal links the serial number's read: the receiving
// company of an intercompany order may not read a unit the supplying
// company issued.
func serialRefused(s string, l Line, w whereabouts, here *place, issue, fromTransit bool, r refs) error {
	number, read := r.materials[l.MaterialID].Number, "GET /v1/serial-numbers?material_id="+l.MaterialID.String()+"&number="+s
	switch {
	case fromTransit && (!w.transit || l.TransitDocumentID == nil || w.by != *l.TransitDocumentID):
		return problem.Conflict("inventory.serial_not_in_transit", "Serial number "+s+" of material "+number+" is not in transit by the goods issue "+
			"this goods receipt receives; a receipt takes out of transit only the units that goods issue put there.")
	case fromTransit:
		return nil
	case w.transit:
		return problem.Conflict("inventory.serial_in_transit", "Serial number "+s+" of material "+number+" is in transit by a stock transport "+
			"order's goods issue; only that order's goods receipt moves it.")
	case issue && (w.at == nil || *w.at != *here):
		return problem.Conflict("inventory.serial_not_in_stock", "Serial number "+s+" of material "+number+" is not in stock at "+r.where(keyOf(l))+".")
	case !issue && w.at != nil:
		return problem.Conflict("inventory.serial_in_stock", "Serial number "+s+" of material "+number+" is in stock already ("+read+").")
	}
	return nil
}

// lockSerials writes the received serial numbers not written yet, out of
// stock, and locks every one of keys, both in the keys' order; it answers
// where each is (S2g3: in stock or in transit). A serial number of keys
// an issue names that was never written is not in the answer: it is in no
// stock.
func lockSerials(ctx context.Context, tx pgx.Tx, p reqctx.Principal, company uuid.UUID, received, keys []serialKey) (map[serialKey]*whereabouts, error) {
	if err := newSerials(ctx, tx, p, func(serialKey) uuid.UUID { return company }, received); err != nil {
		return nil, err
	}
	ms, numbers := make([]uuid.UUID, len(keys)), make([]string, len(keys))
	for i, k := range keys {
		ms[i], numbers[i] = k.material, k.number
	}
	rows, _ := tx.Query(ctx, `SELECT s.material_id, s.number, s.plant_id, s.storage_location_id, s.transit_document_id FROM inventory.serial s
		JOIN unnest($1::uuid[], $2::text[]) AS x (m, n) ON s.material_id = x.m AND s.number = x.n
		ORDER BY s.material_id, s.number COLLATE "C" FOR UPDATE OF s`, ms, numbers)
	out := map[serialKey]*whereabouts{}
	var k serialKey
	var plant, location, transit *uuid.UUID
	if _, err := pgx.ForEachRow(rows, []any{&k.material, &k.number, &plant, &location, &transit}, func() error {
		out[k] = &whereabouts{}
		if transit != nil { // in transit (serial_transit_document)
			out[k].transit, out[k].by = true, *transit
		}
		if plant != nil {
			out[k].at = &place{*plant, *location}
		}
		return nil
	}); err != nil {
		return nil, fmt.Errorf("inventory: lock %d serial numbers: %w", len(keys), err)
	}
	return out, nil
}

// newSerials writes the received serial numbers not written yet, out of
// stock, in their order (serialKeys sorts them), each of the company
// companyOf names.
func newSerials(ctx context.Context, tx pgx.Tx, p reqctx.Principal, companyOf func(serialKey) uuid.UUID, received []serialKey) error {
	ids, les, ms := make([]uuid.UUID, len(received)), make([]uuid.UUID, len(received)), make([]uuid.UUID, len(received))
	numbers := make([]string, len(received))
	for i, k := range received {
		ids[i], les[i], ms[i], numbers[i] = uuid.Must(uuid.NewV7()), companyOf(k), k.material, k.number
	}
	if _, err := tx.Exec(ctx, `INSERT INTO inventory.serial (tenant_id, id, legal_entity_id, material_id, number, created_by)
		SELECT $1, x.id, x.le, x.m, x.n, $2 FROM unnest($3::uuid[], $4::uuid[], $5::uuid[], $6::text[]) WITH ORDINALITY AS x (id, le, m, n, o)
		ORDER BY x.o ON CONFLICT (tenant_id, material_id, number) DO NOTHING`, p.TenantID, p.ID, ids, les, ms, numbers); err != nil {
		return fmt.Errorf("inventory: write %d serial numbers: %w", len(received), err)
	}
	return nil
}

// writeSerials writes the serial numbers each line moves, in line order,
// as takeSerials checked them: movement_serial_moves moves each on its
// own, and movement_serials checks at commit that each line names one
// for each unit of a serial-managed material.
func writeSerials(ctx context.Context, tx pgx.Tx, p reqctx.Principal, document uuid.UUID, lines []Line) error {
	var lineNo []int16
	var ms []uuid.UUID
	var numbers []string
	var via []bool
	var by []uuid.UUID // uuid.Nil: the line names no goods issue
	for _, l := range lines {
		transit := uuid.Nil
		if l.TransitDocumentID != nil {
			transit = *l.TransitDocumentID
		}
		for _, s := range l.SerialNumbers {
			lineNo, ms, numbers, via, by = append(lineNo, l.LineNo), append(ms, l.MaterialID), append(numbers, s), append(via, l.ViaTransit), append(by, transit)
		}
	}
	if len(numbers) == 0 {
		return nil
	}
	// takeSerials locked every one, so the join misses none; should it,
	// movement_serials refuses the line at commit.
	if _, err := tx.Exec(ctx, `INSERT INTO inventory.movement_serial (tenant_id, material_document_id, line_no, serial_id, material_id, via_transit,
			transit_document_id)
		SELECT $1, $2, x.l, s.id, s.material_id, x.v, nullif(x.t, '00000000-0000-0000-0000-000000000000')
		FROM unnest($3::smallint[], $4::uuid[], $5::text[], $6::boolean[], $7::uuid[]) WITH ORDINALITY AS x (l, m, n, v, t, o)
		JOIN inventory.serial s ON s.tenant_id = $1 AND s.material_id = x.m AND s.number = x.n ORDER BY x.o`, p.TenantID, document, lineNo, ms, numbers,
		via, by); err != nil {
		return fmt.Errorf("inventory: serial numbers of material document %s: %w", document, err)
	}
	return nil
}
