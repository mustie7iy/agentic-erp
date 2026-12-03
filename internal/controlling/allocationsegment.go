package controlling

import (
	"context"
	"fmt"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/apitypes"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
)

// Several senders and segments (T60t; ADR-0064 As built T60t). A cycle's
// own sender, receivers and share basis are its first segment, which may
// name further senders; the segments after it (controlling.allocation_segment)
// each have their senders, receivers and share basis, and a run takes them
// in their order (allocationrun.go). The kind and the assessment account
// are the cycle's. A cost center sends in one segment of a cycle, once,
// and may receive in several; a sender of one segment may receive in
// another, as SAP's segments of a cycle allow.

// cycleSender is a sender of a segment; Code is named by the ledger's
// port when the cycle is read.
type cycleSender struct {
	CostCenterID uuid.UUID
	Code         string
}

// segment is a segment of a cycle: Number is its place, 1 for the cycle's
// own; a segment by key figure alone has its key figure, one by actual
// values alone its basis accounts.
type segment struct {
	Number        int16
	ShareBasis    string
	KeyFigureID   *uuid.UUID
	KeyFigureCode string
	BasisAccounts []basisAccount
	Senders       []cycleSender
	Receivers     []cycleReceiver
}

// segmentsOf are a cycle's segments in their order, its own first with
// its sender before its further senders.
func segmentsOf(c cycle) []segment {
	first := segment{Number: 1, ShareBasis: c.ShareBasis, KeyFigureID: c.KeyFigureID, KeyFigureCode: c.KeyFigureCode, BasisAccounts: c.BasisAccounts,
		Senders: append([]cycleSender{{CostCenterID: c.SenderID, Code: c.SenderCode}}, c.MoreSenders...), Receivers: c.Receivers}
	return append([]segment{first}, c.Segments...)
}

// view is the cycle as one sender of one of its segments charges its
// receivers: the sender, the segment's basis and receivers, the cycle's
// kind and assessment account; the line builders and the weights take a
// cycle of one sender and one segment.
func (c cycle) view(s segment, sender cycleSender) cycle {
	v := c
	v.SenderID, v.SenderCode = sender.CostCenterID, sender.Code
	v.ShareBasis, v.KeyFigureID, v.KeyFigureCode, v.BasisAccounts, v.Receivers = s.ShareBasis, s.KeyFigureID, s.KeyFigureCode, s.BasisAccounts, s.Receivers
	v.MoreSenders, v.Segments = nil, nil
	return v
}

// multiple reports whether a cycle has more than one sender or segment.
func (c cycle) multiple() bool { return len(c.MoreSenders) > 0 || len(c.Segments) > 0 }

// sendersOf are the cost centers that send in any segment of the cycle.
func sendersOf(c cycle) []uuid.UUID {
	var out []uuid.UUID
	for _, s := range segmentsOf(c) {
		for _, d := range s.Senders {
			out = append(out, d.CostCenterID)
		}
	}
	return out
}

// usesBasis reports whether a segment of the cycle has the share basis.
func usesBasis(c cycle, basis string) bool {
	return slices.ContainsFunc(segmentsOf(c), func(s segment) bool { return s.ShareBasis == basis })
}

// withSegments gives the cycles (at: a cycle's place by its id) their
// further senders and their segments after the first, in their order,
// each segment's key figure named.
func withSegments(ctx context.Context, tx pgx.Tx, ids []uuid.UUID, cycles []cycle, at map[uuid.UUID]int) error {
	rows, _ := tx.Query(ctx, `SELECT g.cycle_id, g.segment, g.share_basis, g.statistical_key_figure_id, coalesce(k.code, ''), g.basis_account_ids
		FROM controlling.allocation_segment g LEFT JOIN controlling.statistical_key_figure k ON k.tenant_id = g.tenant_id AND k.id = g.statistical_key_figure_id
		WHERE g.cycle_id = ANY($1) ORDER BY g.cycle_id, g.segment`, ids)
	var id uuid.UUID
	var s segment
	var accounts []uuid.UUID
	if _, err := pgx.ForEachRow(rows, []any{&id, &s.Number, &s.ShareBasis, &s.KeyFigureID, &s.KeyFigureCode, &accounts}, func() error {
		g := s
		g.BasisAccounts = nil
		for _, a := range accounts {
			g.BasisAccounts = append(g.BasisAccounts, basisAccount{ID: a})
		}
		cycles[at[id]].Segments = append(cycles[at[id]].Segments, g)
		return nil
	}); err != nil {
		return fmt.Errorf("controlling: segments of allocation cycles: %w", err)
	}
	rows, _ = tx.Query(ctx, `SELECT cycle_id, segment, cost_center_id FROM controlling.allocation_sender WHERE cycle_id = ANY($1)
		ORDER BY cycle_id, segment, position`, ids)
	var number int16
	var center uuid.UUID
	if _, err := pgx.ForEachRow(rows, []any{&id, &number, &center}, func() error {
		c := &cycles[at[id]]
		if number == 1 {
			c.MoreSenders = append(c.MoreSenders, cycleSender{CostCenterID: center})
		} else { // segments are numbered 2 on without a gap (allocation_segment_numbered)
			c.Segments[number-2].Senders = append(c.Segments[number-2].Senders, cycleSender{CostCenterID: center})
		}
		return nil
	}); err != nil {
		return fmt.Errorf("controlling: senders of allocation cycles: %w", err)
	}
	return nil
}

// addReceiver gives a receiver to its segment of the cycle.
func addReceiver(c *cycle, number int16, r cycleReceiver) {
	if number == 1 {
		c.Receivers = append(c.Receivers, r)
		return
	}
	c.Segments[number-2].Receivers = append(c.Segments[number-2].Receivers, r)
}

// centersOf are every center a cycle names, senders and receivers.
func centersOf(c cycle) []uuid.UUID {
	out := sendersOf(c)
	for _, s := range segmentsOf(c) {
		for _, r := range s.Receivers {
			out = append(out, r.CostCenterID)
		}
	}
	return out
}

// nameCenters names a cycle's senders and receivers, in every segment.
func nameCenters(c *cycle, refs map[uuid.UUID]ledger.CostCenterRef) {
	c.SenderCode = refs[c.SenderID].Code
	nameSenders(c.MoreSenders, refs)
	nameReceivers(c.Receivers, refs)
	for k := range c.Segments {
		nameSenders(c.Segments[k].Senders, refs)
		nameReceivers(c.Segments[k].Receivers, refs)
	}
}

func nameSenders(senders []cycleSender, refs map[uuid.UUID]ledger.CostCenterRef) {
	for j := range senders {
		senders[j].Code = refs[senders[j].CostCenterID].Code
	}
}

func nameReceivers(receivers []cycleReceiver, refs map[uuid.UUID]ledger.CostCenterRef) {
	for j := range receivers {
		receivers[j].Code = refs[receivers[j].CostCenterID].Code
	}
}

// sendersToAPI are a segment's senders as the API shows them.
func sendersToAPI(senders []cycleSender) []gen.AllocationSender {
	out := make([]gen.AllocationSender, len(senders))
	for j, d := range senders {
		out[j] = gen.AllocationSender{CostCenterID: d.CostCenterID, CostCenterCode: d.Code}
	}
	return out
}

// segmentsToAPI are a cycle's segments after the first as the API shows
// them.
func segmentsToAPI(c cycle) []gen.AllocationSegment {
	var out []gen.AllocationSegment
	for _, s := range c.Segments {
		g := gen.AllocationSegment{Segment: int32(s.Number), ShareBasis: s.ShareBasis, Senders: sendersToAPI(s.Senders),
			Receivers: receiversToAPI(s.Receivers, c.Currency, c.Exp), BasisAccounts: basisAccountsToAPI(s.BasisAccounts)}
		if s.KeyFigureID != nil {
			g.StatisticalKeyFigureID, g.StatisticalKeyFigureCode = gen.NewOptUUID(*s.KeyFigureID), gen.NewOptString(s.KeyFigureCode)
		}
		out = append(out, g)
	}
	return out
}

// sendersDetail are senders as a cycle's audit record and events carry
// them.
func sendersDetail(senders []cycleSender) []map[string]any {
	out := make([]map[string]any, len(senders))
	for j, d := range senders {
		out[j] = map[string]any{"cost_center_id": d.CostCenterID, "cost_center_code": d.Code}
	}
	return out
}

// segmentsDetail are a cycle's segments after the first as its audit
// record (event false) or its events carry them.
func segmentsDetail(c cycle, event bool) []map[string]any {
	out := make([]map[string]any, len(c.Segments))
	for k, s := range c.Segments {
		v := c.view(s, cycleSender{})
		out[k] = map[string]any{"segment": s.Number, "share_basis": s.ShareBasis, "senders": sendersDetail(s.Senders), "receivers": receiversDetail(v, event)}
		if s.KeyFigureID != nil {
			out[k]["statistical_key_figure_id"], out[k]["statistical_key_figure_code"] = *s.KeyFigureID, s.KeyFigureCode
		}
		if s.BasisAccounts != nil {
			out[k]["basis_accounts"] = basisAccountsDetail(v)
		}
	}
	return out
}

// segmentSpec is a segment of a create request as newCycle checks it: the
// path its fields are named by ("" for the cycle's own segment), its
// senders with the field each is named by, the list a second sender by
// fixed amounts is refused on, its basis and receivers.
type segmentSpec struct {
	prefix        string
	senders       []uuid.UUID
	senderFields  []string
	sendersField  string
	basis         string
	keyFigure     gen.OptUUID
	basisAccounts []uuid.UUID
	receivers     []gen.AllocationReceiverCreate
}

// specsOf are a create request's segments, its own first.
func specsOf(req *gen.AllocationCycleCreate) []segmentSpec {
	first := segmentSpec{senders: append([]uuid.UUID{req.SenderCostCenterID}, req.AdditionalSenderCostCenterIds...),
		senderFields: []string{"sender_cost_center_id"}, sendersField: "additional_sender_cost_center_ids", basis: req.ShareBasis.Or(SharesFixedPercentages),
		keyFigure: req.StatisticalKeyFigureID, basisAccounts: req.BasisAccountIds, receivers: req.Receivers}
	for j := range req.AdditionalSenderCostCenterIds {
		first.senderFields = append(first.senderFields, fmt.Sprintf("additional_sender_cost_center_ids[%d]", j))
	}
	specs := []segmentSpec{first}
	for i, s := range req.Segments {
		prefix := fmt.Sprintf("segments[%d].", i)
		spec := segmentSpec{prefix: prefix, senders: s.SenderCostCenterIds, sendersField: prefix + "sender_cost_center_ids",
			basis: s.ShareBasis.Or(SharesFixedPercentages), keyFigure: s.StatisticalKeyFigureID, basisAccounts: s.BasisAccountIds, receivers: s.Receivers}
		for j := range s.SenderCostCenterIds {
			spec.senderFields = append(spec.senderFields, fmt.Sprintf("%ssender_cost_center_ids[%d]", prefix, j))
		}
		specs = append(specs, spec)
	}
	return specs
}

// segmentCenters checks a segment's centers: each sender an active cost
// center of the company sending in no segment of the cycle before (sends:
// the senders of the segments before), each receiver an active cost
// center of the company, none a sender of the segment or named twice in
// it.
func segmentCenters(s segmentSpec, le uuid.UUID, refs map[uuid.UUID]ledger.CostCenterRef, sends map[uuid.UUID]bool) []problem.FieldError {
	const want = "an active cost center of the legal entity"
	var bad []problem.FieldError
	own := map[uuid.UUID]bool{}
	for j, id := range s.senders {
		reason, message := centerState(refs, id, le), want
		if sends[id] {
			reason, message = "sends_twice", "a cost center that sends in one segment of the cycle, once"
		}
		sends[id], own[id] = true, true
		if reason != "" {
			bad = append(bad, problem.FieldError{Field: s.senderFields[j], Code: reason, Message: message})
		}
	}
	seen := map[uuid.UUID]bool{}
	for j, r := range s.receivers {
		field, reason, message := fmt.Sprintf("%sreceivers[%d].cost_center_id", s.prefix, j), centerState(refs, r.CostCenterID, le), want
		switch {
		case own[r.CostCenterID]:
			reason, message = "is_sender", "a cost center other than the sender"
		case seen[r.CostCenterID]:
			reason, message = "duplicate", "a cost center named once"
		}
		seen[r.CostCenterID] = true
		if reason != "" {
			bad = append(bad, problem.FieldError{Field: field, Code: reason, Message: message})
		}
	}
	return bad
}

// oneSender refuses a segment by fixed amounts with more than one sender:
// its amounts are charged once, to one sender.
func oneSender(s segmentSpec) []problem.FieldError {
	if s.basis != SharesFixedAmounts || len(s.senders) < 2 {
		return nil
	}
	return []problem.FieldError{{Field: s.sendersField, Code: "one_sender", Message: "one sender: a segment by fixed amounts charges its amounts once"}}
}

// newSegment checks a segment of a create request whose centers were
// checked (centersBad) and returns it, its number left to newCycle, with
// its field errors in the order a cycle's are named.
func (e *Endpoints) newSegment(ctx context.Context, tx pgx.Tx, le uuid.UUID, kind, currency string, exp int, s segmentSpec,
	refs map[uuid.UUID]ledger.CostCenterRef, centersBad []problem.FieldError) (segment, []problem.FieldError, error) {
	basisBad, figure, err := e.cycleBasis(ctx, tx, le, kind, s)
	if err != nil {
		return segment{}, nil, err
	}
	accountsBad, accounts, err := e.cycleBasisAccounts(ctx, le, s)
	if err != nil {
		return segment{}, nil, err
	}
	shares, sharesBad := cycleShares(s)
	amounts, amountsBad := cycleAmounts(s, currency, exp)
	g := segment{ShareBasis: s.basis, KeyFigureID: apitypes.Ptr[uuid.UUID](s.keyFigure), KeyFigureCode: figure, BasisAccounts: accounts,
		Senders: make([]cycleSender, len(s.senders)), Receivers: make([]cycleReceiver, len(s.receivers))}
	for j, id := range s.senders {
		g.Senders[j] = cycleSender{CostCenterID: id, Code: refs[id].Code}
	}
	for j, r := range s.receivers {
		g.Receivers[j] = cycleReceiver{CostCenterID: r.CostCenterID, Code: refs[r.CostCenterID].Code, ShareBP: shares[j], Amount: amounts[j]}
	}
	return g, slices.Concat(basisBad, oneSender(s), accountsBad, centersBad, sharesBad, amountsBad), nil
}

// insertSegments writes a new cycle's receivers, in every segment at their
// place across the cycle, and for a cycle of several senders or segments
// its further senders and its segments after the first.
func insertSegments(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, c cycle) error {
	var numbers []int16
	var centers []uuid.UUID
	var shares []int32
	var amounts []money.Minor
	var senders struct {
		numbers, positions []int16
		centers            []uuid.UUID
	}
	for _, s := range segmentsOf(c) {
		for _, r := range s.Receivers {
			numbers, centers, shares, amounts = append(numbers, s.Number), append(centers, r.CostCenterID), append(shares, r.ShareBP), append(amounts, r.Amount)
		}
		for j, d := range s.Senders {
			if s.Number > 1 || j > 0 { // the cycle's own sender is its column
				senders.numbers, senders.positions = append(senders.numbers, s.Number), append(senders.positions, int16(j+1))
				senders.centers = append(senders.centers, d.CostCenterID)
			}
		}
	}
	// A share or an amount of zero is none: the receiver holds the other, or
	// neither on a key figure or actual values.
	if _, err := tx.Exec(ctx, `INSERT INTO controlling.allocation_receiver (tenant_id, cycle_id, position, segment, cost_center_id, share_bp, amount)
		SELECT $1, $2, r.n, r.segment, r.center, nullif(r.bp, 0), nullif(r.amount, 0)
		FROM unnest($3::smallint[], $4::uuid[], $5::int[], $6::bigint[]) WITH ORDINALITY AS r(segment, center, bp, amount, n)`,
		tenant, c.ID, numbers, centers, shares, amounts); err != nil {
		return fmt.Errorf("controlling: insert the receivers of allocation cycle %s: %w", c.ID, err)
	}
	if !c.multiple() {
		return nil
	}
	if _, err := tx.Exec(ctx, `INSERT INTO controlling.allocation_sender (tenant_id, cycle_id, segment, position, cost_center_id)
		SELECT $1, $2, s.segment, s.position, s.center FROM unnest($3::smallint[], $4::smallint[], $5::uuid[]) AS s(segment, position, center)`,
		tenant, c.ID, senders.numbers, senders.positions, senders.centers); err != nil {
		return fmt.Errorf("controlling: insert the senders of allocation cycle %s: %w", c.ID, err)
	}
	for _, s := range c.Segments {
		if _, err := tx.Exec(ctx, `INSERT INTO controlling.allocation_segment (tenant_id, cycle_id, legal_entity_id, segment, share_basis,
				statistical_key_figure_id, basis_account_ids) VALUES ($1, $2, $3, $4, $5, $6, $7)`,
			tenant, c.ID, c.LegalEntityID, s.Number, s.ShareBasis, s.KeyFigureID, basisAccountIDs(c.view(s, cycleSender{}))); err != nil {
			return fmt.Errorf("controlling: insert segment %d of allocation cycle %s: %w", s.Number, c.ID, err)
		}
	}
	return nil
}
