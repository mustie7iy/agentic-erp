package controlling_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/platform/outbox"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// Cycles with several senders and segments (T60t, ADR-0064 As built T60t).

// ids are cost center ids as a JSON list's items.
func ids(centers ...uuid.UUID) string {
	out := make([]string, len(centers))
	for i, c := range centers {
		out[i] = fmt.Sprintf("%q", c)
	}
	return strings.Join(out, ", ")
}

// segmentJSON is a further segment of a new cycle by fixed percentages:
// its senders and its receivers.
func segmentJSON(senders []uuid.UUID, receivers ...share) string {
	rs := make([]string, len(receivers))
	for i, r := range receivers {
		rs[i] = fmt.Sprintf(`{"cost_center_id": %q, "percentage": %q}`, r.center, r.pct)
	}
	return fmt.Sprintf(`{"sender_cost_center_ids": [%s], "receivers": [%s]}`, ids(senders...), strings.Join(rs, ", "))
}

// withSegments is a new cycle's body with further senders of its first
// segment (none: the field left out) and further segments.
func withSegments(body string, more []uuid.UUID, segments ...string) string {
	body = strings.TrimSuffix(body, "}")
	if len(more) > 0 {
		body += fmt.Sprintf(`, "additional_sender_cost_center_ids": [%s]`, ids(more...))
	}
	if len(segments) > 0 {
		body += fmt.Sprintf(`, "segments": [%s]`, strings.Join(segments, ", "))
	}
	return body + "}"
}

// centersLine is a list of senders or receivers as their codes, each
// receiver with its percentage or amount when it has one.
func centersLine(list any) string {
	items, _ := list.([]any)
	out := make([]string, len(items))
	for i, it := range items {
		m := it.(map[string]any)
		out[i] = fmt.Sprint(m["cost_center_code"])
		if pct, ok := m["percentage"]; ok {
			out[i] += fmt.Sprint(" ", pct)
		}
		if amount, ok := m["amount"].(map[string]any); ok {
			out[i] += fmt.Sprint(" ", amount["amount"])
		}
	}
	return strings.Join(out, ", ")
}

// segmentsLine is a cycle's segments as "number basis: senders ->
// receivers", the first's senders as the cycle (or its event) lists them.
func segmentsLine(c map[string]any) string {
	parts := []string{fmt.Sprintf("1 %s: %s -> %s", basisLine(c), centersLine(c["senders"]), centersLine(c["receivers"]))}
	segments, _ := c["segments"].([]any)
	for _, s := range segments {
		m := s.(map[string]any)
		head := fmt.Sprint(m["segment"], " ", basisLine(m))
		if k, ok := m["statistical_key_figure_code"]; ok {
			head += fmt.Sprint(" ", k)
		}
		parts = append(parts, fmt.Sprintf("%s: %s -> %s", head, centersLine(m["senders"]), centersLine(m["receivers"])))
	}
	return strings.Join(parts, " | ")
}

func TestSegmentCycles(t *testing.T) {
	p := setup(t)
	fourth, fifth, sixth := p.center(t, "4000", "2026-01-01"), p.center(t, "5000", "2026-01-01"), p.center(t, "6000", "2026-01-01")
	figure := p.keyFigure(t, "HEADS")
	byFigure := strings.Replace(segmentJSON([]uuid.UUID{p.c.Sales}, share{sixth, "x"}), `, "percentage": "x"`, "", 1)
	byFigure = strings.Replace(byFigure, `"receivers"`, fmt.Sprintf(`"share_basis": "statistical_key_figure", "statistical_key_figure_id": %q, "receivers"`, figure), 1)
	byActuals := fmt.Sprintf(`{"sender_cost_center_ids": [%q], "share_basis": "actual_values", "basis_account_ids": [%q], "receivers": [{"cost_center_id": %q},
		{"cost_center_id": %q}]}`, fifth, p.office, sixth, p.c.Admin)
	body := withSegments(cycleBody(p.DE, "CHAIN", "distribution", p.c.Admin, share{p.c.Sales, "60"}, share{fifth, "40"}), []uuid.UUID{fourth}, byFigure, byActuals)
	created, _ := p.Must(201, "POST", "/v1/allocation-cycles", body, "")
	const line = "1 fixed_percentages: 1000, 4000 -> 2000 60.00, 5000 40.00 | 2 statistical_key_figure HEADS: 2000 -> 6000 | " +
		"3 actual_values 520000: 5000 -> 6000, 1000"
	want(t, "the new cycle", segmentsLine(created), line)
	id := created["id"].(string)
	read, _ := p.Must(200, "GET", "/v1/allocation-cycles/"+id, "", "")
	want(t, "the cycle read", segmentsLine(read), line)
	for _, sender := range []uuid.UUID{p.c.Admin, fourth, p.c.Sales, fifth} {
		wantList(t, fmt.Sprint("the cycles sender ", sender, " sends in"), cycles(t, p.Client, "?sender_cost_center_id="+sender.String()),
			[]string{"CHAIN distribution 1000 -> 2000 60.00, 5000 40.00"})
	}
	wantList(t, "the cycles a receiver alone is named in", cycles(t, p.Client, "?sender_cost_center_id="+sixth.String()), nil)
	page, _ := p.Must(200, "GET", "/v1/allocation-cycles?code=CHAIN", "", "")
	want(t, "the cycle listed", segmentsLine(apitest.List(t, page, "items")[0].(map[string]any)), line)
	one := p.cycle(t, "ONE", share{p.c.Sales, "100"})
	read, _ = p.Must(200, "GET", "/v1/allocation-cycles/"+one, "", "")
	want(t, "a cycle of one segment", segmentsLine(read), "1 fixed_percentages: 1000 -> 2000 100.00")
	// .v1 cannot carry segments: the cycle of one segment and one sender alone has it.
	want(t, "v1 events", len(p.events(t, "allocation_cycle_changed")), 1)
	v2 := apitest.Published(t, p.Tenant, outbox.Event{Context: "controlling", Name: "allocation_cycle_changed", Version: 2})
	want(t, "the v2 event's segments", segmentsLine(v2[0]), line)
	var audited string
	pgtest.Scan(t, `SELECT jsonb_array_length(detail->'senders') || ' ' || (detail->'segments'->1->'basis_accounts'->0->>'account_number')
		FROM audit.audit_event WHERE tenant_id = $1 AND action = 'controlling.allocation_cycle.create' ORDER BY seq LIMIT 1`, []any{p.Tenant.ID}, &audited)
	want(t, "audited: the first segment's senders and a segment's basis account", audited, "2 520000")
	t.Run("refusals of a create", func(t *testing.T) { segmentRefusals(t, p, fourth, fifth, sixth) })
}

// segmentRefusals: each field of a segment that cannot stand is named by
// its path.
func segmentRefusals(t *testing.T, p plan, fourth, fifth, sixth uuid.UUID) {
	t.Helper()
	base := cycleBody(p.DE, "X", "distribution", p.c.Admin, share{p.c.Sales, "100"})
	assessment := assessmentBody(p.DE, "X", p.c.Admin, p.assessed, share{p.c.Sales, "100"})
	fixed := fmt.Sprintf(`{"sender_cost_center_ids": [%s], "share_basis": "fixed_amounts", "receivers": [{"cost_center_id": %q,
		"amount": {"amount": "1.00", "currency": "EUR"}}]}`, ids(fourth, fifth), sixth)
	basis := func(b string) string {
		return strings.Replace(segmentJSON([]uuid.UUID{fourth}, share{sixth, "100"}), `"receivers"`, `"share_basis": "`+b+`", "receivers"`, 1)
	}
	for name, c := range map[string]struct {
		body string
		want []string
	}{
		"the cycle's sender named again":      {withSegments(base, []uuid.UUID{p.c.Admin}), []string{"additional_sender_cost_center_ids[0] sends_twice"}},
		"a further sender that is none":       {withSegments(base, []uuid.UUID{uuid.New()}), []string{"additional_sender_cost_center_ids[0] unknown"}},
		"a further sender that receives":      {withSegments(base, []uuid.UUID{p.c.Sales}), []string{"receivers[0].cost_center_id is_sender"}},
		"a sender in two segments":            {withSegments(base, []uuid.UUID{fourth}, segmentJSON([]uuid.UUID{fourth}, share{sixth, "100"})), []string{"segments[0].sender_cost_center_ids[0] sends_twice"}},
		"a sender twice in a segment":         {withSegments(base, nil, segmentJSON([]uuid.UUID{fourth, fourth}, share{sixth, "100"})), []string{"segments[0].sender_cost_center_ids[1] sends_twice"}},
		"a segment's receiver that sends":     {withSegments(base, nil, segmentJSON([]uuid.UUID{fourth}, share{fourth, "100"})), []string{"segments[0].receivers[0].cost_center_id is_sender"}},
		"a segment's receiver twice":          {withSegments(base, nil, segmentJSON([]uuid.UUID{fourth}, share{sixth, "50"}, share{sixth, "50"})), []string{"segments[0].receivers[1].cost_center_id duplicate"}},
		"a segment's percentages short":       {withSegments(base, nil, segmentJSON([]uuid.UUID{fourth}, share{sixth, "99"})), []string{"segments[0].receivers not_100"}},
		"a segment's basis that is none":      {withSegments(base, nil, basis("iterative")), []string{"segments[0].share_basis unsupported"}},
		"a segment by key figure without one": {withSegments(base, nil, basis("statistical_key_figure")), []string{"segments[0].statistical_key_figure_id required", "segments[0].receivers[0].percentage not_allowed"}},
		"a segment by actual values without accounts": {withSegments(base, nil, basis("actual_values")), []string{"segments[0].basis_account_ids required",
			"segments[0].receivers[0].percentage not_allowed"}},
		"a distribution's segment by fixed amounts": {withSegments(base, nil, strings.Replace(fixed, ids(fourth, fifth), ids(fourth), 1)), []string{"segments[0].share_basis not_allowed"}},
		"fixed amounts from two senders":            {withSegments(assessment, nil, fixed), []string{"segments[0].sender_cost_center_ids one_sender"}},
		"the first segment's amounts from two senders": {withSegments(p.fixedBody("X", "assessment", amount{p.c.Sales, "1.00"}),
			[]uuid.UUID{fourth}), []string{"additional_sender_cost_center_ids one_sender"}},
	} {
		t.Run(name, func(t *testing.T) {
			m := p.in(t).Problem(422, "controlling.allocation_cycle_invalid", "POST", "/v1/allocation-cycles", c.body, "")
			wantList(t, "field errors", fieldErrors(m), c.want)
		})
	}
	segments := make([]string, 20)
	for i := range segments {
		segments[i] = segmentJSON([]uuid.UUID{uuid.New()}, share{sixth, "100"})
	}
	p.in(t).Problem(400, "request.invalid_body", "POST", "/v1/allocation-cycles", withSegments(base, nil, segments...), "")
}

// baseValuesBySegment is a run result's base values as "segment center
// amount", in order.
func baseValuesBySegment(m map[string]any) string {
	values, _ := m["base_values"].([]any)
	out := make([]string, len(values))
	for i, v := range values {
		b := v.(map[string]any)
		out[i] = fmt.Sprint(b["segment"], " ", b["cost_center_code"], " ", b["value"].(map[string]any)["amount"])
	}
	return strings.Join(out, ", ")
}

// TestSegmentRun: a distribution of three segments runs as one entry: the
// first segment's two senders' costs go to its receivers, account by
// account; the second segment's sender, a receiver of the first, sends
// its own costs and what the first gave it, to a receiver and back to the
// first's sender; the third's sender sends by its receivers' actual
// values, read before the run.
func TestSegmentRun(t *testing.T) {
	p := setup(t)
	it := p.Account(t, "2000", "530000")
	fourth, fifth, sixth := p.center(t, "4000", "2026-01-01"), p.center(t, "5000", "2026-01-01"), p.center(t, "6000", "2026-01-01")
	byActuals := fmt.Sprintf(`{"sender_cost_center_ids": [%q], "share_basis": "actual_values", "basis_account_ids": [%q], "receivers": [{"cost_center_id": %q},
		{"cost_center_id": %q}]}`, fifth, p.office, sixth, p.c.Sales)
	c, _ := p.Must(201, "POST", "/v1/allocation-cycles", withSegments(cycleBody(p.DE, "CHAIN", "distribution", p.c.Admin, share{p.c.Sales, "60"},
		share{fifth, "40"}), []uuid.UUID{fourth}, segmentJSON([]uuid.UUID{p.c.Sales}, share{sixth, "50"}, share{p.c.Admin, "50"}), byActuals), "")
	path := fmt.Sprint("/v1/allocation-cycles/", c["id"])
	p.post(t, "2026-05-10", on(p.office, 10000, &p.c.Admin), on(p.office, 5000, &fourth), on(it, 1000, &fourth), on(p.office, 2000, &p.c.Sales),
		on(p.bank, -18000, nil))
	may, _ := p.Must(200, "POST", path+":run", settleBody(2026, 5), `"1"`)
	// 100.00 + 60.00 from the first segment's senders, 116.00 from 2000 (its
	// 20.00, 60.00 and 36.00 received), 64.00 from 5000 (40.00 and 24.00).
	want(t, "the run", ranLine(may), "CHAIN distribution 2026/5 on 2026-05-31 from 1000: 340.00 EUR on 7 account(s)")
	// 2000 had 20.00 on 520000 before the run, 6000 nothing.
	want(t, "the third segment's values", baseValuesBySegment(may), "3 6000 0.00, 3 2000 20.00")
	wantList(t, "the entry's lines", p.entryLines(t, apitest.Object(t, may, "run")["journal_entry_id"]), []string{
		"520000 -100.00 on center 1000", "520000 60.00 on center 2000", "520000 40.00 on center 5000",
		"520000 -50.00 on center 4000", "520000 30.00 on center 2000", "520000 20.00 on center 5000",
		"530000 -10.00 on center 4000", "530000 6.00 on center 2000", "530000 4.00 on center 5000",
		"520000 -110.00 on center 2000", "520000 55.00 on center 6000", "520000 55.00 on center 1000",
		"530000 -6.00 on center 2000", "530000 3.00 on center 6000", "530000 3.00 on center 1000",
		"520000 -60.00 on center 5000", "520000 60.00 on center 2000", "530000 -4.00 on center 5000", "530000 4.00 on center 2000"})
	for center, costs := range map[uuid.UUID][]string{p.c.Admin: {"520000 5500", "530000 300"}, fourth: nil, p.c.Sales: {"520000 6000", "530000 400"},
		fifth: nil, sixth: {"520000 5500", "530000 300"}} {
		wantList(t, fmt.Sprint("the costs of ", center), p.centerCosts(t, center), costs)
	}
	var audited string
	pgtest.Scan(t, `SELECT string_agg((v->>'segment') || ' ' || (v->>'cost_center_code'), ', ' ORDER BY n) FROM audit.audit_event,
		jsonb_array_elements(detail->'base_values') WITH ORDINALITY AS x(v, n) WHERE tenant_id = $1 AND action = 'controlling.allocation_cycle.run'`,
		[]any{p.Tenant.ID}, &audited)
	want(t, "the values in the run's audit record", audited, "3 6000, 3 2000")
	p.Problem(409, "controlling.allocation_run_exists", "POST", path+":run", settleBody(2026, 5), `"1"`)
	// Reversed, the run is taken back as one; run again, it posts the same.
	p.reverseRun(t, apitest.Object(t, may, "run")["id"])
	wantList(t, "the first sender's costs after the reversal", p.centerCosts(t, p.c.Admin), []string{"520000 10000"})
	again, _ := p.Must(200, "POST", path+":run", settleBody(2026, 5), `"1"`)
	want(t, "the run again", ranLine(again), "CHAIN distribution 2026/5 on 2026-05-31 from 1000: 340.00 EUR on 7 account(s)")
}

// TestSegmentAssessment: an assessment of three segments charges on the
// assessment account: its first segment's senders' primary costs, then a
// later sender's own primary costs (an assessment's charges to it are on
// the secondary account and are not sent on), then fixed amounts. Every
// sender of it is then assessed for the period.
func TestSegmentAssessment(t *testing.T) {
	p := setup(t)
	fourth, fifth, sixth := p.center(t, "4000", "2026-01-01"), p.center(t, "5000", "2026-01-01"), p.center(t, "6000", "2026-01-01")
	fixed := fmt.Sprintf(`{"sender_cost_center_ids": [%q], "share_basis": "fixed_amounts", "receivers": [{"cost_center_id": %q,
		"amount": {"amount": "25.00", "currency": "EUR"}}]}`, fifth, sixth)
	c, _ := p.Must(201, "POST", "/v1/allocation-cycles", withSegments(assessmentBody(p.DE, "ASSESS", p.c.Admin, p.assessed, share{p.c.Sales, "100"}),
		[]uuid.UUID{fourth}, segmentJSON([]uuid.UUID{p.c.Sales}, share{sixth, "100"}), fixed), "")
	want(t, "the cycle", segmentsLine(c), "1 fixed_percentages: 1000, 4000 -> 2000 100.00 | 2 fixed_percentages: 2000 -> 6000 100.00 | 3 fixed_amounts: 5000 -> 6000 25.00")
	p.post(t, "2026-05-10", on(p.office, 10000, &p.c.Admin), on(p.office, 6000, &fourth), on(p.office, 2000, &p.c.Sales), on(p.bank, -18000, nil))
	may, _ := p.Must(200, "POST", fmt.Sprint("/v1/allocation-cycles/", c["id"], ":run"), settleBody(2026, 5), `"1"`)
	want(t, "the run", ranLine(may), "ASSESS assessment 2026/5 on 2026-05-31 from 1000: 205.00 EUR on 3 account(s)")
	wantList(t, "the entry's lines", p.entryLines(t, apitest.Object(t, may, "run")["journal_entry_id"]), []string{
		"695000 -100.00 on center 1000", "695000 100.00 on center 2000", "695000 -60.00 on center 4000", "695000 60.00 on center 2000",
		"695000 -20.00 on center 2000", "695000 20.00 on center 6000", "695000 -25.00 on center 5000", "695000 25.00 on center 6000"})
	for name, sender := range map[string]uuid.UUID{"4000": fourth, "5000": fifth} {
		t.Run("a cycle of assessed sender "+name, func(t *testing.T) {
			other, _ := p.Must(201, "POST", "/v1/allocation-cycles", cycleBody(p.DE, "D"+name, "distribution", sender, share{p.c.Locked, "100"}), "")
			m := p.Problem(409, "controlling.allocation_sender_assessed", "POST", fmt.Sprint("/v1/allocation-cycles/", other["id"], ":run"),
				settleBody(2026, 5), `"1"`)
			want(t, "which sender", strings.HasPrefix(m["detail"].(string), "Cost center "+name+" was already assessed for 2026/5 by cycle ASSESS"), true)
		})
	}
}

// TestSegmentRunsOfSharedSenders: two cycles naming the same two senders
// in opposite orders, run at once, follow one another rather than wait
// for each other in a circle: each holds every cycle of its senders in id
// order. The first moves the senders' costs, the second finds none.
func TestSegmentRunsOfSharedSenders(t *testing.T) {
	p := setup(t)
	h := endpoints(t)
	fourth, fifth := p.center(t, "4000", "2026-01-01"), p.center(t, "5000", "2026-01-01")
	create := func(code string, sender, more, receiver uuid.UUID) uuid.UUID {
		c, _ := p.Must(201, "POST", "/v1/allocation-cycles", withSegments(cycleBody(p.DE, code, "distribution", sender, share{receiver, "100"}),
			[]uuid.UUID{more}), "")
		return uuid.MustParse(c["id"].(string))
	}
	first, second := create("AB", p.c.Admin, fourth, p.c.Sales), create("BA", fourth, p.c.Admin, fifth)
	p.post(t, "2026-05-10", on(p.office, 1000, &p.c.Admin), on(p.office, 500, &fourth), on(p.bank, -1500, nil))
	var posted []bool
	run := func(id uuid.UUID) func(ctx context.Context) error {
		return func(ctx context.Context) error {
			res, err := h.RunAllocationCycle(ctx, &gen.AllocationCycleRun{FiscalYear: 2026, FiscalPeriod: 5}, gen.RunAllocationCycleParams{ID: id, IfMatch: `"1"`})
			if err == nil {
				posted = append(posted, res.(*gen.AllocationRunResultHeaders).Response.Posted)
			}
			return err
		}
	}
	a, b := apitest.Serialized(t, p.Tenant, p.Tenant.Human, run(second), run(first))
	if a != nil || b != nil {
		t.Fatalf("runs: got %v and %v, want both answered", a, b)
	}
	want(t, "first and second posted", fmt.Sprint(posted), "[true false]")
	wantList(t, "the receiver of the cycle run first", p.centerCosts(t, fifth), []string{"520000 1500"})
	wantList(t, "the receiver of the cycle run second", p.centerCosts(t, p.c.Sales), nil)
}
