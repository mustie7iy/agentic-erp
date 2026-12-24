package shipping

import (
	"context"
	"fmt"
	"math/big"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/inventory"
	"github.com/mustie7iy/agentic-erp/internal/materials"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/sales"
)

// Batches and serial numbers in a delivery's goods issue (S2f2, S2g2;
// ADR-0083 As built S2f2): the person posting it names, for each picked
// item of a batch-managed or serial-managed material, what its picked
// quantity issues: one entry per batch it leaves from (SAP's batch split,
// from memory), each with the serial numbers of its units, or one with the
// serial numbers of a material without batches. Each entry is an item of
// the 601 inventory posts, which checks the batch and the serial numbers
// against the stock at the storage location under its locks; the
// delivery's item keeps what each of its lines issued
// (shipping.outbound_delivery_issue_line), and the reversal (602) gives
// the same back. Every other picked item issues its picked quantity as
// one line, as before.

// IssueInput is what a goods issue issues of the delivery's item ItemNo,
// or part of it: a quantity in the item's unit, from the batch numbered
// Batch ("" for a material without batches), with the serial numbers of
// its units (none for a material without them).
type IssueInput struct {
	ItemNo         int32
	Quantity, Unit string
	Batch          string
	SerialNumbers  []string
}

// IssueLine is what a line of a delivery's goods issue issued of its item
// of a batch-managed or serial-managed material: the 601's line, the
// quantity in the item's unit, the batch by id and number (nil for a
// material without batches) and its units' serial numbers, sorted (nil
// for a material without them).
type IssueLine struct {
	LineNo        int16      `json:"line_no"`
	Quantity      string     `json:"quantity"`
	BatchID       *uuid.UUID `json:"batch_id"`
	BatchNumber   *string    `json:"batch_number"`
	SerialNumbers []string   `json:"serial_numbers"`
}

// issuePlan is a goods issue's items as inventory posts them, in the
// material document's item order, and where each came from: src[k] is
// items[k]'s delivery item (an index of the delivery's items) and the
// entry naming it, -1 for an item issued whole, which no entry names.
// Entries from named on are not the request's: its items' picks named
// them (V400).
type issuePlan struct {
	items []inventory.DeliveryItem
	src   []issueSource
	named int
}

type issueSource struct{ item, entry int }

// issueRequest is a goods issue's request as checked entry by entry
// (entries): the delivery's materials, each item's entries by item
// number, in the request's order, and their sum. The first named entries
// are the request's; the goods issue adds the entries its items' picks
// named after them (pickedEntries, V400).
type issueRequest struct {
	ms     map[uuid.UUID]materials.Material
	byItem map[int32][]int
	sums   map[int32]*big.Rat
	named  int
}

// entries reads the delivery's materials and checks the request's
// entries, naming items[j]: each of an item the delivery has (422
// shipping.unknown_item), a quantity more than zero
// (shipping.invalid_quantity) in the item's unit (shipping.unit_mismatch).
// The goods issue (wholePlan) and a partial goods issue (partialPlan)
// then check the items' sums, each its own way.
func (e *Endpoints) entries(ctx context.Context, d Delivery, in []IssueInput) (issueRequest, error) {
	ms, err := e.deliveryMaterials(ctx, d)
	if err != nil {
		return issueRequest{}, err
	}
	r := issueRequest{ms: ms, byItem: map[int32][]int{}, sums: map[int32]*big.Rat{}, named: len(in)}
	for j, it := range in {
		if err := entryRefused(d, j, it); err != nil {
			return issueRequest{}, err
		}
		if r.sums[it.ItemNo] == nil {
			r.sums[it.ItemNo] = new(big.Rat)
		}
		r.byItem[it.ItemNo] = append(r.byItem[it.ItemNo], j)
		r.sums[it.ItemNo].Add(r.sums[it.ItemNo], money.ParseRat(it.Quantity))
	}
	return r, nil
}

// entryRefused checks the request's entry j, it.
func entryRefused(d Delivery, j int, it IssueInput) error {
	field := fmt.Sprintf("items[%d]", j)
	if it.ItemNo < 1 || int(it.ItemNo) > len(d.Items) {
		return problem.Invalid("shipping.unknown_item", field+".item_no", fmt.Sprintf("Outbound delivery %s has no item %d.", d.Number, it.ItemNo))
	}
	item := d.Items[it.ItemNo-1] // items are numbered from 1 in order (insert)
	switch {
	case money.PositiveQuantity(it.Quantity) != nil:
		return problem.Invalid("shipping.invalid_quantity", field+".quantity.value", fmt.Sprintf(
			"A quantity issued is a plain decimal more than zero of at most %d integer digits and %d decimals.", money.QuantityIntDigits,
			money.QuantityDecimals))
	case it.Unit != item.Unit:
		return problem.Invalid("shipping.unit_mismatch", field+".quantity.unit", fmt.Sprintf("Item %d of outbound delivery %s is in %s; "+
			"it is issued in that unit.", it.ItemNo, d.Number, item.Unit))
	}
	return nil
}

// wholePlan is the goods issue's items, in item order: each item with
// something picked its partial goods issues did not take, as its entries
// name it, or that whole when it has none. It refuses an entry of an item
// of a material managed in no batches and without serial numbers (422
// shipping.item_not_tracked), entries that do not add up to what is
// picked of their item and not issued (shipping.issue_quantity_mismatch),
// and such an item of a batch-managed or serial-managed material that is
// not named (shipping.tracking_required).
func (r issueRequest) wholePlan(d Delivery, in []IssueInput) (issuePlan, error) {
	for j, it := range in[:r.named] { // only the request's entries: a pick names lines of a batch-managed material alone
		if m := r.ms[d.Items[it.ItemNo-1].MaterialID]; !tracked(m) { // entries checked the item
			return issuePlan{}, problem.Invalid("shipping.item_not_tracked", fmt.Sprintf("items[%d].item_no", j), fmt.Sprintf("Item %d of "+
				"outbound delivery %s is material %s, managed in no batches and without serial numbers; it issues its picked quantity, unnamed.",
				it.ItemNo, d.Number, m.Number))
		}
	}
	for _, it := range d.Items {
		left, entries := it.unissued(), r.byItem[it.ItemNo]
		switch m := r.ms[it.MaterialID]; {
		case len(entries) == 0 && left.Sign() > 0 && tracked(m):
			return issuePlan{}, problem.Invalid("shipping.tracking_required", "items", fmt.Sprintf("Item %d of outbound delivery %s is material "+
				"%s, %s; its goods issue names what its %s %s picked issue (items with item_no %d).", it.ItemNo, d.Number, m.Number, tracking(m),
				money.PlainQuantity(left), it.Unit, it.ItemNo))
		case len(entries) > 0 && r.sums[it.ItemNo].Cmp(left) != 0:
			return issuePlan{}, problem.Invalid("shipping.issue_quantity_mismatch", fmt.Sprintf("items[%d].quantity.value", entries[0]),
				fmt.Sprintf("Item %d of outbound delivery %s has %s %s picked and not issued; its entries issue %s %s, which is not that.", it.ItemNo,
					d.Number, money.PlainQuantity(left), it.Unit, money.PlainQuantity(r.sums[it.ItemNo]), it.Unit))
		}
	}
	return r.plan(d, in, true), nil
}

// plan is the material document's items, in item order: each entry,
// and, with rest, each item no entry names whole, as what is picked of it
// and not issued, if anything.
func (r issueRequest) plan(d Delivery, in []IssueInput, rest bool) issuePlan {
	plan := issuePlan{named: r.named}
	for i, it := range d.Items {
		item := inventory.DeliveryItem{MaterialID: it.MaterialID, PlantID: d.PlantID, StorageLocationID: d.StorageLocationID,
			Quantity: money.PlainQuantity(it.unissued()), Unit: it.Unit, CustomerID: &d.CustomerID, ItemKey: it.ItemKey}
		if len(r.byItem[it.ItemNo]) == 0 {
			if rest && it.unissued().Sign() > 0 {
				plan.items, plan.src = append(plan.items, item), append(plan.src, issueSource{i, -1})
			}
			continue
		}
		for _, j := range r.byItem[it.ItemNo] {
			item.Quantity, item.Batch, item.SerialNumbers = in[j].Quantity, in[j].Batch, in[j].SerialNumbers
			plan.items, plan.src = append(plan.items, item), append(plan.src, issueSource{i, j})
		}
	}
	return plan
}

// partialPlan is a partial goods issue's items: what its entries name,
// and nothing else. An item's entries issue at most what is picked of it
// and earlier partial goods issues did not take (422
// shipping.exceeds_picked_quantity), and something picked is left after
// it (shipping.issues_whole_delivery), so the delivery's goods issue can
// always close it: it issues the rest and gives back what is not picked.
func (r issueRequest) partialPlan(d Delivery, in []IssueInput) (issuePlan, error) {
	rest := false
	for _, it := range d.Items {
		left, entries := it.unissued(), r.byItem[it.ItemNo]
		if len(entries) > 0 && r.sums[it.ItemNo].Cmp(left) > 0 {
			return issuePlan{}, problem.Invalid("shipping.exceeds_picked_quantity", fmt.Sprintf("items[%d].quantity.value", entries[0]),
				fmt.Sprintf("Item %d of outbound delivery %s has %s %s picked and not issued; its entries issue %s %s, which is more.", it.ItemNo,
					d.Number, money.PlainQuantity(left), it.Unit, money.PlainQuantity(r.sums[it.ItemNo]), it.Unit))
		}
		after := left
		if r.sums[it.ItemNo] != nil {
			after.Sub(after, r.sums[it.ItemNo])
		}
		rest = rest || after.Sign() > 0
	}
	if !rest {
		return issuePlan{}, problem.Invalid("shipping.issues_whole_delivery", "items", "A partial goods issue of outbound delivery "+d.Number+
			" leaves something picked for its goods issue; this one issues all that is picked: post its goods issue (postOutboundDeliveryGoodsIssue), "+
			"which issues it, gives back what is not picked and closes the delivery.")
	}
	return r.plan(d, in, false), nil
}

// unissued is what is picked of an item and its partial goods issues did
// not take: what a goods issue issues of it.
func (it Item) unissued() *big.Rat {
	return new(big.Rat).Sub(money.ParseRat(it.Picked), money.ParseRat(it.Partly))
}

// holds is what the delivery holds of the item's order item: its quantity
// less what its partial goods issues took.
func (it Item) holds() *big.Rat {
	return new(big.Rat).Sub(money.ParseRat(it.Quantity), money.ParseRat(it.Partly))
}

// tracked says whether a material's goods issue names its batches or
// serial numbers.
func tracked(m materials.Material) bool { return m.BatchManaged || m.SerialManaged }

// tracking says what a tracked material's goods issue names.
func tracking(m materials.Material) string {
	switch {
	case m.BatchManaged && m.SerialManaged:
		return "managed in batches and with a serial number profile, so its goods issue names its batches and its units' serial numbers"
	case m.BatchManaged:
		return "managed in batches, so its goods issue names the batches it leaves from"
	}
	return "with a serial number profile, so its goods issue names its units' serial numbers"
}

// asRequest names a refusal of the material document's item k by the
// request's entry it is: items[j] for an entry j, with its quantity's
// value and its item number for inventory's quantity and material; a
// field of an item the request does not name, issued whole or from the
// batches its pick named, is left out, as the request has none (every
// field inventory names is of one of its items).
func (p issuePlan) asRequest(err error) error {
	return problem.Renamed(err, func(field string) (string, bool) {
		for k, s := range p.src {
			rest, ok := strings.CutPrefix(field, fmt.Sprintf("items[%d].", k))
			if !ok || s.entry < 0 || s.entry >= p.named {
				continue
			}
			switch rest {
			case "quantity":
				rest = "quantity.value"
			case "material_id", "plant_id", "storage_location_id":
				rest = "item_no"
			}
			return fmt.Sprintf("items[%d].%s", s.entry, rest), true
		}
		return "", false
	})
}

// costs gives each issued item its cost, what its lines took from the
// stock: one line per item of the material document (an issue's item
// moves one location).
func (p issuePlan) costs(doc inventory.Document, items []sales.IssuedItem) {
	for _, l := range doc.Lines {
		i := p.src[l.ItemNo-1].item
		items[i].Cost -= l.Amount // the lines' sum was posted in one WA entry, whose amounts the ledger keeps within an amount's range
	}
}

// writeLines writes what each line of the goods issue issued of an item
// of a batch-managed or serial-managed material the request named, with
// its batch and serial numbers as inventory moved them (a serial number
// has no comma, so a line's are sent joined): the goods issue's lines
// (issueNo 0), or partial goods issue issueNo's.
func (p issuePlan) writeLines(ctx context.Context, tx pgx.Tx, d Delivery, doc inventory.Document, issueNo int16) error {
	var lineNo []int16
	var itemNo []int32
	var quantities []string
	var batches []*uuid.UUID
	var numbers, serials []*string
	for _, l := range doc.Lines {
		s := p.src[l.ItemNo-1]
		if s.entry < 0 || l.BatchID == nil && len(l.SerialNumbers) == 0 { // a partial goods issue names untracked items too
			continue
		}
		var joined *string
		if len(l.SerialNumbers) > 0 {
			j := strings.Join(l.SerialNumbers, ",")
			joined = &j
		}
		lineNo, itemNo, quantities = append(lineNo, l.LineNo), append(itemNo, d.Items[s.item].ItemNo), append(quantities, l.EntryQuantity)
		batches, numbers, serials = append(batches, l.BatchID), append(numbers, l.BatchNumber), append(serials, joined)
	}
	if len(lineNo) == 0 {
		return nil
	}
	query := `INSERT INTO shipping.outbound_delivery_issue_line (tenant_id, outbound_delivery_id, line_no, item_no, quantity, batch_id,
			batch_number, serial_numbers)
		SELECT d.tenant_id, d.id, x.l, x.i, x.q, x.b, x.n, string_to_array(x.s, ',') FROM shipping.outbound_delivery d,
			unnest($2::smallint[], $3::integer[], $4::numeric[], $5::uuid[], $6::text[], $7::text[]) AS x (l, i, q, b, n, s)
		WHERE d.id = $1 ORDER BY x.l`
	args := []any{d.ID, lineNo, itemNo, quantities, batches, numbers, serials}
	if issueNo > 0 {
		query = `INSERT INTO shipping.outbound_delivery_partial_issue_line (tenant_id, outbound_delivery_id, issue_no, line_no, item_no, quantity,
			batch_id, batch_number, serial_numbers)
		SELECT d.tenant_id, d.id, $8, x.l, x.i, x.q, x.b, x.n, string_to_array(x.s, ',') FROM shipping.outbound_delivery d,
			unnest($2::smallint[], $3::integer[], $4::numeric[], $5::uuid[], $6::text[], $7::text[]) AS x (l, i, q, b, n, s)
		WHERE d.id = $1 ORDER BY x.l`
		args = append(args, issueNo)
	}
	if _, err := tx.Exec(ctx, query, args...); err != nil {
		return fmt.Errorf("shipping: goods issue lines of outbound delivery %s: %w", d.Number, err)
	}
	return nil
}
