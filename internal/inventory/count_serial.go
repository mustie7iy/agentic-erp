package inventory

import (
	"context"
	"fmt"
	"math/big"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
)

// Counts of serial-numbered materials (S2c6, V412; ADR-0082 As built
// S2c6; SAP MI04's serial numbers of a count item, from memory): an item
// of a serial-managed material lists the units in stock at the location
// as the document is created, by serial number (inventory.count_serial,
// book). Its count names the serial number of each unit found; a unit
// the book holds is found or not, and a unit found besides the book is
// listed as found. Posting moves each unit not found out of stock (702)
// and each found besides the book into it (701), each line naming its
// units, so an item whose units differ from its book posts both though
// its quantity matches.

// CountSerial is a unit a count item counts: its serial number, whether
// the book held it at the location, whether the item's latest count found
// it (nil until counted) and, once posted, the material document that
// moved it, when one did.
type CountSerial struct {
	SerialID               uuid.UUID  `json:"serial_id"`
	Number                 string     `json:"number"`
	Book                   bool       `json:"book"`
	Found                  *bool      `json:"found"`
	MaterialDocumentID     *uuid.UUID `json:"material_document_id"`
	MaterialDocumentNumber *string    `json:"material_document_number"`
}

// movedUnits are how many of an item's units its latest count did not
// find of the book's and found besides them.
func movedUnits(serials []CountSerial) (gone, found int) {
	for _, s := range serials {
		switch {
		case !s.moves():
		case s.Book:
			gone++
		default:
			found++
		}
	}
	return gone, found
}

// enteredUnits are movedUnits of a count entering the units found (ids)
// on an item whose book lists serials.
func enteredUnits(serials []CountSerial, ids []uuid.UUID) (gone, found int) {
	book := 0
	for _, s := range serials {
		if !s.Book {
			continue
		}
		book++
		if !slices.Contains(ids, s.SerialID) {
			gone++
		}
	}
	return gone, len(ids) - (book - gone)
}

// moves reports whether posting moves the unit: the book held it and the
// count did not find it, or the count found it and the book did not.
func (s CountSerial) moves() bool { return s.Found != nil && *s.Found != s.Book }

// bookSerials lists, for each item of a new document, the units of its
// material in stock at the document's location, as its book. Only a
// serial-managed material's units are written (inventory.serial), and they
// are read under the stock rows' locks freeze took: every movement of
// them locks the location's stock row first.
func bookSerials(ctx context.Context, tx pgx.Tx, n numbering) error {
	if _, err := tx.Exec(ctx, `INSERT INTO inventory.count_serial (tenant_id, count_document_id, item_no, serial_id, material_id, book)
		SELECT i.tenant_id, i.count_document_id, i.item_no, s.id, s.material_id, true FROM inventory.count_item i
		JOIN inventory.serial s ON s.tenant_id = i.tenant_id AND s.material_id = i.material_id AND s.plant_id = i.plant_id
			AND s.storage_location_id = i.storage_location_id
		WHERE i.count_document_id = $1 ORDER BY i.item_no, s.number COLLATE "C"`, n.id); err != nil {
		return fmt.Errorf("inventory: serial numbers of count document %s: %w", n.number, err)
	}
	return nil
}

// serialAt is a serial number an entry names: its id and where it is in
// stock, nil when in none, or that it is in transit by a stock transport
// order's goods issue (S2g3), in no stock but not where a count finds it.
type serialAt struct {
	id      uuid.UUID
	at      *place
	transit bool
}

// entrySerials reads the serial numbers the entries name, of their items'
// materials, with where each is in stock or whether it is in transit.
// Read without a lock: posting locks and checks them again (takeSerials).
func entrySerials(ctx context.Context, tx pgx.Tx, d CountDocument, entries []CountEntry) (map[serialKey]serialAt, error) {
	material := map[int]uuid.UUID{}
	for _, it := range d.Items {
		material[int(it.ItemNo)] = it.MaterialID
	}
	var ms []uuid.UUID
	var numbers []string
	for _, en := range entries {
		for _, s := range en.SerialNumbers {
			ms, numbers = append(ms, material[en.ItemNo]), append(numbers, s)
		}
	}
	out := map[serialKey]serialAt{}
	if len(numbers) == 0 {
		return out, nil
	}
	rows, _ := tx.Query(ctx, `SELECT s.material_id, s.number, s.id, s.plant_id, s.storage_location_id, s.in_transit FROM inventory.serial s
		JOIN unnest($1::uuid[], $2::text[]) AS x (m, n) ON s.material_id = x.m AND s.number = x.n`, ms, numbers)
	var k serialKey
	var v serialAt
	var plant, location *uuid.UUID
	if _, err := pgx.ForEachRow(rows, []any{&k.material, &k.number, &v.id, &plant, &location, &v.transit}, func() error {
		v.at = nil
		if plant != nil {
			v.at = &place{*plant, *location}
		}
		out[k] = v
		return nil
	}); err != nil {
		return nil, fmt.Errorf("inventory: serial numbers counted on count document %s: %w", d.Number, err)
	}
	return out, nil
}

// countedSerials checks the serial numbers an entry of an item names and
// answers their ids: one for each unit counted of a serial-managed
// material, which is counted in whole units of its base unit (422
// inventory.serial_quantity, inventory.serial_required), each named once
// (422 inventory.serial_repeated), one of the material's (422
// inventory.serial_unknown: a count creates none) and in stock at the
// document's location or in none, not in stock elsewhere nor in transit
// (409 inventory.serial_elsewhere: a unit in transit is on its way to the
// receiving plant, whose goods receipt alone takes it in, S2g3); none for
// another material (422 inventory.serial_not_allowed).
func countedSerials(at string, d CountDocument, it CountItem, en CountEntry, base *big.Rat, known map[serialKey]serialAt, r refs) ([]uuid.UUID, error) {
	m, n := r.materials[it.MaterialID], len(en.SerialNumbers)
	switch {
	case !m.SerialManaged && n > 0:
		return nil, problem.Invalid("inventory.serial_not_allowed", at+"serial_numbers", "Material "+m.Number+" has no serial number profile; "+
			"its count names no serial numbers.")
	case !m.SerialManaged:
		return nil, nil
	case !base.IsInt():
		return nil, problem.Invalid("inventory.serial_quantity", at+"quantity", "Material "+m.Number+" has a serial number profile, so it is "+
			"counted in whole units of its base unit "+m.BaseUnit+", one serial number each; "+en.Quantity+" "+en.Unit+" is "+money.PlainQuantity(base)+
			" "+m.BaseUnit+".")
	case big.NewInt(int64(n)).Cmp(base.Num()) != 0:
		return nil, problem.Invalid("inventory.serial_required", at+"serial_numbers", fmt.Sprintf("Material %s has a serial number profile; the "+
			"count finds %s %s and names %d serial numbers, one for each unit found.", m.Number, money.PlainQuantity(base), m.BaseUnit, n))
	}
	ids := make([]uuid.UUID, n)
	for j, s := range en.SerialNumbers {
		field := fmt.Sprintf("%sserial_numbers[%d]", at, j)
		k, ok := known[serialKey{it.MaterialID, s}]
		switch {
		case slices.Contains(en.SerialNumbers[:j], s):
			return nil, problem.Invalid("inventory.serial_repeated", field, "Serial number "+s+" is named twice; each unit is counted once.")
		case !ok:
			return nil, problem.Invalid("inventory.serial_unknown", field, "Material "+m.Number+" has no serial number "+s+"; a count creates "+
				"none: a unit is received under its serial number first.")
		case k.transit:
			return nil, problem.Conflict("inventory.serial_elsewhere", "Serial number "+s+" of material "+m.Number+" is in transit by a stock "+
				"transport order's goods issue (GET /v1/serial-numbers/"+k.id.String()+"); only that order's goods receipt takes it in, so a "+
				"count does not find it here.")
		case k.at != nil && *k.at != (place{d.PlantID, d.StorageLocationID}):
			return nil, problem.Conflict("inventory.serial_elsewhere", "Serial number "+s+" of material "+m.Number+" is in stock at another "+
				"storage location (GET /v1/serial-numbers/"+k.id.String()+"); count it where the book has it, and move it here once "+
				"both counts are posted.")
		}
		ids[j] = k.id
	}
	return ids, nil
}

// writeSerialCounts writes what the counts of serial-managed materials'
// items found: each unit of such an item found or not, a unit found
// besides the book listed as found. The caller holds the document's row
// lock.
func writeSerialCounts(ctx context.Context, tx pgx.Tx, d CountDocument, counts []counting) error {
	var items, foundItems []int16
	var found []uuid.UUID
	for _, c := range counts {
		if c.serials == nil {
			continue
		}
		items = append(items, c.itemNo)
		for _, id := range c.serials {
			foundItems, found = append(foundItems, c.itemNo), append(found, id)
		}
	}
	if len(items) == 0 {
		return nil
	}
	if _, err := tx.Exec(ctx, `UPDATE inventory.count_serial SET found = false WHERE count_document_id = $1 AND item_no = ANY($2)`, d.ID, items); err != nil {
		return fmt.Errorf("inventory: units counted on count document %s: %w", d.Number, err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO inventory.count_serial (tenant_id, count_document_id, item_no, serial_id, material_id, book, found)
		SELECT i.tenant_id, i.count_document_id, i.item_no, x.s, i.material_id, false, true
		FROM unnest($2::smallint[], $3::uuid[]) WITH ORDINALITY AS x (n, s, o)
		JOIN inventory.count_item i ON i.count_document_id = $1 AND i.item_no = x.n ORDER BY x.o
		ON CONFLICT (tenant_id, count_document_id, serial_id) DO UPDATE SET found = true`, d.ID, foundItems, found); err != nil {
		return fmt.Errorf("inventory: units found on count document %s: %w", d.Number, err)
	}
	return nil
}

// serialLines are the lines of a serial-managed material's item (l, of
// no quantity yet): the units the book held and the count did not find
// out of stock, and those it found besides the book into it, each line
// naming its units; none when the count matches the book unit by unit.
// Each line carries the item's reason where it is a reason of the line's
// type (countReason checked it against both).
func serialLines(l Line, it CountItem, inv config.Inventory) []Line {
	var gone, found []string
	for _, s := range it.Serials {
		switch {
		case !s.moves():
		case s.Book:
			gone = append(gone, s.Number)
		default:
			found = append(found, s.Number)
		}
	}
	var out []Line
	for _, side := range []struct {
		numbers []string
		sign    int64
		mt      string
	}{{found, 1, countGain}, {gone, -1, countLoss}} {
		if len(side.numbers) == 0 {
			continue
		}
		n := big.NewRat(int64(len(side.numbers)), 1)
		m := l
		m.Quantity, m.EntryQuantity, m.SerialNumbers = money.PlainQuantity(new(big.Rat).Mul(n, big.NewRat(side.sign, 1))), money.PlainQuantity(n),
			side.numbers
		if m.ReasonCode != nil && !reasonOf(side.mt, *m.ReasonCode, inv) {
			m.ReasonCode = nil
		}
		out = append(out, m)
	}
	return out
}

// writeMovedSerials names on each unit a posting moved the material
// document that moved it.
func writeMovedSerials(ctx context.Context, tx pgx.Tx, d CountDocument, moved []postedLine) error {
	var items []int16
	var numbers, docs []string
	for _, l := range moved {
		for _, s := range l.SerialNumbers {
			items, numbers, docs = append(items, l.ItemNo), append(numbers, s), append(docs, l.doc.String())
		}
	}
	if len(numbers) == 0 {
		return nil
	}
	if _, err := tx.Exec(ctx, `UPDATE inventory.count_serial c SET material_document_id = x.d::uuid
		FROM unnest($2::smallint[], $3::text[], $4::text[]) AS x (n, s, d) JOIN inventory.serial s ON s.number = x.s
		WHERE c.count_document_id = $1 AND c.item_no = x.n AND c.serial_id = s.id AND s.material_id = c.material_id`, d.ID, items, numbers, docs); err != nil {
		return fmt.Errorf("inventory: units moved by count document %s: %w", d.Number, err)
	}
	return nil
}

// serialDetail is an item's units as its audit records name them.
func serialDetail(serials []CountSerial) []map[string]any {
	out := make([]map[string]any, len(serials))
	for i, s := range serials {
		out[i] = map[string]any{"serial_id": s.SerialID, "number": s.Number, "book": s.Book, "found": s.Found, "material_document_id": s.MaterialDocumentID}
	}
	return out
}

// foundNumbers are the serial numbers an item's latest count found.
func foundNumbers(serials []CountSerial) []string {
	out := []string{}
	for _, s := range serials {
		if s.Found != nil && *s.Found {
			out = append(out, s.Number)
		}
	}
	return out
}
