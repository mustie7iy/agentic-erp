package shipping

import (
	"context"
	"fmt"
	"math/big"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/clock"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// Proof of delivery (S2a2; ADR-0083 As built S2a2; SAP VLPOD, from
// memory, for the specialist): once a delivery's goods issue closes it,
// or it is closed short at what its partial goods issues issued (S2b6),
// a person records the customer's receipt of it as a whole, its partial
// goods issues' quantities included: the day received, who signed for it
// at the customer if given, and per item what was received, with the
// reason when less than issued. A correction replaces it in full. It
// changes no stock and posts nothing: a difference is reported, not
// returned, credited or claimed, and billing and revenue are untouched.
// Once it is recorded, the delivery's goods issue and partial goods
// issues are not reversed: what the customer sends back is a return.

// Reasons a customer received less than was issued.
const (
	ReasonShort   = "short"
	ReasonDamaged = "damaged"
)

// differenceReasons are the reasons in the order the contract lists them
// (outbound_delivery_proof_item_reason_check).
var differenceReasons = []string{ReasonShort, ReasonDamaged}

// ProofOfDelivery is a delivery's proof of delivery: the company's day
// the customer received it, who signed for it there if given, who
// recorded it or its latest correction, when, and their name then, and
// what was received of each item.
type ProofOfDelivery struct {
	ReceivedDate   time.Time   `json:"received_date"`
	SignedBy       *string     `json:"signed_by"`
	RecordedAt     time.Time   `json:"recorded_at"`
	RecordedBy     uuid.UUID   `json:"recorded_by"`
	RecordedByName string      `json:"recorded_by_name"`
	Items          []ProofItem `json:"items"`
}

// ProofItem is what the customer received of the delivery's item ItemNo,
// in its unit, beside what its goods issues issued and were not reversed,
// and why less, nil when all was received.
type ProofItem struct {
	ItemNo   int32   `json:"item_no"`
	Issued   string  `json:"issued_quantity"`
	Received string  `json:"received_quantity"`
	Reason   *string `json:"difference_reason"`
}

// difference is what was issued of the item and not received.
func (it ProofItem) difference() string {
	return money.PlainQuantity(new(big.Rat).Sub(money.ParseRat(it.Issued), money.ParseRat(it.Received)))
}

// ProofInput is a customer's receipt of a delivery as a person confirms
// it: the day, who signed for it if given, and the items received other
// than as issued.
type ProofInput struct {
	ReceivedDate time.Time
	SignedBy     *string
	Items        []ReceivedInput
}

// ReceivedInput is what was received of the delivery's item ItemNo, in
// its unit, and why less than issued; Reason "" names none.
type ReceivedInput struct {
	ItemNo         int32
	Quantity, Unit string
	Reason         string
}

// ConfirmProofOfDelivery records the customer's receipt of a delivery, or
// corrects the one recorded: the delivery read under its row lock
// (ADR-0008) at the version the caller read, goods-issued or closed short
// (409 shipping.goods_issue_not_posted while created, its partial goods
// issues included; shipping.goods_issue_reversed once reversed;
// shipping.nothing_issued once a delivery closed short has every partial
// goods issue reversed); received on a day from its last goods issue's
// not reversed (lastIssued) to the company's date today (422
// shipping.invalid_received_date); signed for by a name, if given, that is
// not white space alone (422 request.validation_failed); each item
// received as in names it (receipts), any other as issued. The proof and
// its items are written, naming the caller as they are named now; the
// version moves; the audit record, with the proof before on a correction,
// and OutboundDeliveryChanged are written in the request's transaction,
// neither naming a person. Nothing is posted. The delivery's lock is the
// one its goods issue's reversal and its partial goods issues' take first,
// so a reversal waits for the proof and then refuses (proofRecorded).
func (e *Endpoints) ConfirmProofOfDelivery(ctx context.Context, id uuid.UUID, ifMatch func(int32) error, in ProofInput) (Delivery, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return Delivery{}, err
	}
	d, err := accessible(ctx, tx, id, true)
	if err != nil {
		return Delivery{}, err
	}
	if err := ifMatch(d.Version); err != nil {
		return Delivery{}, err
	}
	if err := closed(d); err != nil {
		return Delivery{}, err
	}
	if in.SignedBy != nil {
		if err := problem.RequireText("signed_by", *in.SignedBy); err != nil {
			return Delivery{}, err
		}
	}
	if err := e.receivedOn(ctx, d, in.ReceivedDate); err != nil {
		return Delivery{}, err
	}
	items, err := receipts(d, in.Items)
	if err != nil {
		return Delivery{}, err
	}
	people, err := e.People.PersonNames(ctx, []uuid.UUID{p.ID})
	if err != nil {
		return Delivery{}, fmt.Errorf("shipping: name of the person confirming outbound delivery %s: %w", d.Number, err)
	}
	if err := writeProof(ctx, tx, p, d, ProofOfDelivery{ReceivedDate: in.ReceivedDate, SignedBy: in.SignedBy, RecordedAt: clock.Now(e.Now),
		RecordedBy: p.ID, RecordedByName: people[p.ID], Items: items}); err != nil {
		return Delivery{}, err
	}
	after, err := touch(ctx, tx, p, d)
	if err != nil {
		return Delivery{}, err
	}
	action, detail := "shipping.outbound_delivery.confirm_proof_of_delivery", map[string]any{"proof_of_delivery": proofEvent(after)}
	if d.Proof != nil {
		action, detail["proof_of_delivery_before"] = "shipping.outbound_delivery.correct_proof_of_delivery", proofEvent(d)
	}
	return after, e.record(ctx, action, after, detail)
}

// closed refuses a delivery whose goods issue is not posted, or is
// reversed, and one cancelled (S2b7): only a goods-issued delivery, or one closed short (S2b6) with
// a partial goods issue not reversed, is received as a whole.
func closed(d Delivery) error {
	switch d.Status {
	case ClosedShort:
		if _, ok := d.lastIssued(); !ok {
			return problem.Conflict("shipping.nothing_issued", "Every partial goods issue of outbound delivery "+d.Number+", closed short, is "+
				"reversed; nothing issued of it is received.")
		}
	case Created:
		return problem.Conflict("shipping.goods_issue_not_posted", "Outbound delivery "+d.Number+"'s goods issue is not posted; its receipt is "+
			"confirmed once its goods issue closes it, its partial goods issues with it, or once it is closed short (closeOutboundDeliveryShort).")
	case GoodsIssueReversed:
		return reversedAlready(d)
	case Cancelled:
		return cancelled(d)
	}
	return nil
}

// receivedOn refuses a day of receipt before the delivery's last goods
// issue or after the company's date today (422
// shipping.invalid_received_date).
func (e *Endpoints) receivedOn(ctx context.Context, d Delivery, day time.Time) error {
	le, today, err := e.today(ctx, d)
	if err != nil {
		return err
	}
	if last, _ := d.lastIssued(); day.Before(last) || day.After(today) { // closed checked there is one
		return problem.Invalid("shipping.invalid_received_date", "received_date", fmt.Sprintf("Outbound delivery %s was last goods-issued on %s "+
			"and company %s's date today is %s; it is received on a day from the one to the other.", d.Number, last.Format(time.DateOnly),
			le.Code, today.Format(time.DateOnly)))
	}
	return nil
}

// today is the delivery's company and the company's date today in its
// time zone.
func (e *Endpoints) today(ctx context.Context, d Delivery) (tenancy.Entity, time.Time, error) {
	le, _, err := e.LegalEntities.Entity(ctx, d.LegalEntityID) // a stored delivery's company exists
	if err != nil {
		return tenancy.Entity{}, time.Time{}, fmt.Errorf("shipping: company %s: %w", d.LegalEntityID, err)
	}
	today, err := config.DocumentDay(ctx, e.Settings, le.Code, clock.Now(e.Now))
	if err != nil {
		return tenancy.Entity{}, time.Time{}, fmt.Errorf("shipping: today in company %s: %w", le.Code, err)
	}
	return le, today.Date, nil
}

// lastIssued is the day the delivery's last goods left: its goods
// issue's, or, closed short (S2b6), its latest partial goods issue's not
// reversed (the goods of a reversed one came back), as the database's
// rule reads it (outbound_delivery_proof_issued); false when every
// partial goods issue is reversed.
func (d Delivery) lastIssued() (time.Time, bool) {
	if d.GoodsIssueDate != nil {
		return *d.GoodsIssueDate, true
	}
	var last time.Time
	found := false
	for _, pi := range d.PartialIssues {
		if pi.Reversal == nil && (!found || pi.Date.After(last)) {
			last, found = pi.Date, true
		}
	}
	return last, found
}

// receipts are what the customer received of each of the delivery's
// items: what in names, each item once (422 shipping.item_repeated) and
// one the delivery has (shipping.unknown_item), naming items[i]; a plain
// decimal of zero or more (shipping.invalid_quantity) in the item's unit
// (shipping.unit_mismatch) of at most what its goods issues issued and
// were not reversed (shipping.exceeds_issued_quantity); a reason, short
// or damaged (shipping.unknown_difference_reason), when less
// (shipping.difference_reason_required) and none when all
// (shipping.unexpected_difference_reason). An item in does not name is
// received as issued.
func receipts(d Delivery, in []ReceivedInput) ([]ProofItem, error) {
	issued := d.issuedOf()
	out := make([]ProofItem, len(d.Items))
	for i, it := range d.Items {
		q := money.PlainQuantity(issued[i])
		out[i] = ProofItem{ItemNo: it.ItemNo, Issued: q, Received: q}
	}
	named := map[int32]bool{}
	for i, r := range in {
		field := fmt.Sprintf("items[%d]", i)
		switch {
		case named[r.ItemNo]:
			return nil, problem.Invalid("shipping.item_repeated", field+".item_no", fmt.Sprintf("Item %d is named more than once.", r.ItemNo))
		case r.ItemNo < 1 || int(r.ItemNo) > len(d.Items):
			return nil, problem.Invalid("shipping.unknown_item", field+".item_no", fmt.Sprintf("Outbound delivery %s has no item %d.", d.Number, r.ItemNo))
		}
		named[r.ItemNo] = true
		got, err := received(d, out[r.ItemNo-1], r, field)
		if err != nil {
			return nil, err
		}
		out[r.ItemNo-1] = got
	}
	return out, nil
}

// received checks what was received of one item against what was issued.
func received(d Delivery, it ProofItem, r ReceivedInput, field string) (ProofItem, error) {
	item := d.Items[it.ItemNo-1] // items are numbered from 1 in order (insert)
	switch {
	case money.QuantityOrZero(r.Quantity) != nil:
		return ProofItem{}, problem.Invalid("shipping.invalid_quantity", field+".received_quantity.value", fmt.Sprintf(
			"A quantity received is 0 or a plain decimal more than zero of at most %d integer digits and %d decimals.", money.QuantityIntDigits,
			money.QuantityDecimals))
	case r.Unit != item.Unit:
		return ProofItem{}, problem.Invalid("shipping.unit_mismatch", field+".received_quantity.unit", fmt.Sprintf(
			"Item %d of outbound delivery %s is in %s; it is received in that unit.", it.ItemNo, d.Number, item.Unit))
	case money.ParseRat(r.Quantity).Cmp(money.ParseRat(it.Issued)) > 0:
		return ProofItem{}, problem.Invalid("shipping.exceeds_issued_quantity", field+".received_quantity.value", fmt.Sprintf(
			"Item %d of outbound delivery %s was issued %s %s; %s is more.", it.ItemNo, d.Number, it.Issued, item.Unit, r.Quantity))
	case r.Reason != "" && !slices.Contains(differenceReasons, r.Reason):
		return ProofItem{}, problem.Invalid("shipping.unknown_difference_reason", field+".difference_reason", "short or damaged.")
	}
	it.Received = money.PlainQuantity(money.ParseRat(r.Quantity))
	short := money.ParseRat(it.Received).Cmp(money.ParseRat(it.Issued)) < 0
	switch {
	case short && r.Reason == "":
		return ProofItem{}, problem.Invalid("shipping.difference_reason_required", field+".difference_reason", fmt.Sprintf(
			"Item %d of outbound delivery %s was issued %s %s and received %s; why less (short or damaged) is named.", it.ItemNo, d.Number, it.Issued,
			item.Unit, it.Received))
	case !short && r.Reason != "":
		return ProofItem{}, problem.Invalid("shipping.unexpected_difference_reason", field+".difference_reason", fmt.Sprintf(
			"Item %d of outbound delivery %s is received as issued, %s %s; no reason is named.", it.ItemNo, d.Number, it.Issued, item.Unit))
	}
	if short {
		it.Reason = &r.Reason
	}
	return it, nil
}

// issuedOf is what the goods-issued delivery's goods issue and partial
// goods issues issued of each item and were not reversed: the goods issue
// issued what is picked and the partial goods issues did not take, and a
// reversed partial goods issue's quantity went back to the order.
func (d Delivery) issuedOf() []*big.Rat {
	out := make([]*big.Rat, len(d.Items))
	for i, it := range d.Items {
		out[i] = it.unissued()
	}
	for _, pi := range d.PartialIssues {
		if pi.Reversal != nil {
			continue
		}
		for _, it := range pi.Items {
			out[it.ItemNo-1].Add(out[it.ItemNo-1], money.ParseRat(it.Quantity))
		}
	}
	return out
}

// writeProof writes the delivery's proof and its items, replacing the
// proof recorded: what was issued stays as first recorded, the same, as
// nothing is reversed after.
func writeProof(ctx context.Context, tx pgx.Tx, p reqctx.Principal, d Delivery, proof ProofOfDelivery) error {
	if _, err := tx.Exec(ctx, `INSERT INTO shipping.outbound_delivery_proof (tenant_id, outbound_delivery_id, customer_id, received_date, signed_by_name,
			recorded_at, recorded_by, recorded_by_name) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		ON CONFLICT (tenant_id, outbound_delivery_id) DO UPDATE SET received_date = excluded.received_date, signed_by_name = excluded.signed_by_name,
			recorded_at = excluded.recorded_at, recorded_by = excluded.recorded_by, recorded_by_name = excluded.recorded_by_name`,
		p.TenantID, d.ID, d.CustomerID, proof.ReceivedDate.Format(time.DateOnly), proof.SignedBy, proof.RecordedAt, proof.RecordedBy,
		proof.RecordedByName); err != nil {
		return fmt.Errorf("shipping: proof of delivery of outbound delivery %s: %w", d.Number, err)
	}
	items, issued, got, reasons := make([]int32, len(proof.Items)), make([]string, len(proof.Items)), make([]string, len(proof.Items)),
		make([]*string, len(proof.Items))
	for i, it := range proof.Items {
		items[i], issued[i], got[i], reasons[i] = it.ItemNo, it.Issued, it.Received, it.Reason
	}
	if _, err := tx.Exec(ctx, `INSERT INTO shipping.outbound_delivery_proof_item (tenant_id, outbound_delivery_id, item_no, issued_quantity,
			received_quantity, difference_reason)
		SELECT $1, $2, x.i, x.q, x.r, x.w FROM unnest($3::integer[], $4::numeric[], $5::numeric[], $6::text[]) AS x (i, q, r, w) ORDER BY x.i
		ON CONFLICT (tenant_id, outbound_delivery_id, item_no) DO UPDATE SET received_quantity = excluded.received_quantity,
			difference_reason = excluded.difference_reason`,
		p.TenantID, d.ID, items, issued, got, reasons); err != nil {
		return fmt.Errorf("shipping: items of the proof of delivery of outbound delivery %s: %w", d.Number, err)
	}
	return nil
}

// proofRecorded refuses reversing a goods issue of a delivery whose
// receipt is confirmed (409 shipping.proof_of_delivery_recorded): what
// the customer sends back is a return.
func proofRecorded(d Delivery) error {
	if d.Proof == nil {
		return nil
	}
	return problem.Conflict("shipping.proof_of_delivery_recorded", "Outbound delivery "+d.Number+"'s receipt by the customer is confirmed (received on "+
		d.Proof.ReceivedDate.Format(time.DateOnly)+"); its goods issues are not reversed, and what the customer sends back is a return.")
}

// proofEvent is a delivery's proof of delivery as OutboundDeliveryChanged
// and its audit records carry it, naming no person: who recorded it by
// id; nil before one is recorded.
func proofEvent(d Delivery) map[string]any {
	pr := d.Proof
	if pr == nil {
		return nil
	}
	units := d.units()
	items := make([]map[string]any, len(pr.Items))
	for i, it := range pr.Items {
		u := units[it.ItemNo]
		items[i] = map[string]any{"item_no": it.ItemNo, "issued_quantity": map[string]string{"value": it.Issued, "unit": u},
			"received_quantity": map[string]string{"value": it.Received, "unit": u}, "difference_quantity": map[string]string{"value": it.difference(), "unit": u},
			"difference_reason": it.Reason}
	}
	return map[string]any{"received_date": pr.ReceivedDate.Format(time.DateOnly), "recorded_at": pr.RecordedAt, "recorded_by": pr.RecordedBy, "items": items}
}
