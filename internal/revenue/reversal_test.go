package revenue_test

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/platform/outbox"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// reversal is the path that reverses the run.
func reversal(run map[string]any) string { return runs + "/" + run["id"].(string) + ":reverse" }

// segments are the entry's lines that carry a profitability segment, each
// as "account amount customer item key", in line order (V158).
func (e env) segments(t *testing.T, entry any) string {
	t.Helper()
	var shown string
	pgtest.Scan(t, `SELECT coalesce(string_agg(format('%s %s %s %s', a.number, l.amount_lc, s.customer_id, s.item_key), '; ' ORDER BY l.line_no), '')
		FROM ledger.journal_line l JOIN ledger.gl_account a ON a.tenant_id = l.tenant_id AND a.id = l.account_id
		JOIN ledger.profitability_segment s ON s.tenant_id = l.tenant_id AND s.id = l.profitability_segment_id
		WHERE l.tenant_id = $1 AND l.journal_entry_id = $2`, []any{e.Tenant.ID, entry}, &shown)
	return shown
}

// TestRecognitionRunReversal (V047 acceptance): the company's latest run
// in force is reversed as a whole, its entries reversed on its posting
// date, so revenue and the contract asset stand as the runs before it
// left them; the run is kept, marked reversed, and the period is run
// again, posting what the reversed run posted; an earlier run is not
// reversed while a later one is in force, a run is reversed once, and a
// run's entry is not reversed through the ledger.
func TestRecognitionRunReversal(t *testing.T) {
	e := setup(t)
	_, order := e.active(t, e.goods())
	e.delivered(t, order, 1, "50", "2026-01-15")
	january := e.ran(t, 1)
	e.billed(t, order, "2026-02-10")
	february := e.ran(t, 2)
	posting := postings(t, february)[0]

	t.Run("a run with a later one in force", func(t *testing.T) {
		p := e.Problem(409, "revenue.recognition_run_not_latest", "POST", reversal(january), `{"reason": "Wrong period."}`, `"1"`)
		if detail, _ := p["detail"].(string); !strings.Contains(detail, "2026/2") {
			t.Errorf("detail: got %q, want it to name the latest run, 2026/2", detail)
		}
	})
	t.Run("a run's entry through the ledger", func(t *testing.T) {
		e.Tenant.Grant(t, "ledger.entry.read", e.Tenant.Human)
		e.Tenant.Grant(t, "ledger.entry.post", e.Tenant.Human)
		entry := posting["journal_entry_id"].(string)
		_, tag := e.Must(200, "GET", "/v1/journal-entries/"+entry, "", "")
		p := e.Problem(409, "ledger.entry_owned_elsewhere", "POST", "/v1/journal-entries/"+entry+":reverse", "", tag)
		if detail, _ := p["detail"].(string); !strings.Contains(detail, "/v1/revenue-recognition-runs/{run id}:reverse") {
			t.Errorf("detail: got %q, want it to name the run's reversal", detail)
		}
	})

	e.Problem(412, "request.version_mismatch", "POST", reversal(february), `{"reason": "Stale."}`, `"2"`)
	reversed, tag := e.Must(200, "POST", reversal(february), `{"reason": "A delivery was confirmed in the wrong period."}`, `"1"`)
	t.Run("reversed", func(t *testing.T) {
		fields(t, reversed, map[string]any{"id": february["id"], "reversed_by": e.Tenant.Human.ID.String(),
			"reversal_reason": "A delivery was confirmed in the wrong period.", "posting_count": float64(1), "version": float64(2)})
		if tag != `"2"` {
			t.Errorf("ETag: got %s, want \"2\"", tag)
		}
		if _, ok := reversed["reversed_at"]; !ok {
			t.Error("reversed_at: got none, want the time")
		}
		got := postings(t, reversed)[0]
		fields(t, got, map[string]any{"journal_entry_id": posting["journal_entry_id"], "reversal_entry_year": float64(2026)})
		if got, want := e.entryLines(t, got["reversal_entry_id"]), "400000 -62500; 125000 62500"; got != want {
			t.Errorf("the reversal entry's lines: got %s, want %s, February's entry negated", got, want)
		}
		if got := e.balance(t, "125000"); got != 62500 {
			t.Errorf("contract assets: got %d, want 62500, as January left them", got)
		}
		// Batch 141's cross check (V047 × V158, V157): the reversal takes
		// the run's revenue back off its profitability segment.
		want := "400000 -62500 " + e.customer.String() + " BRACKET-M8"
		if got := e.segments(t, got["reversal_entry_id"]); got != want {
			t.Errorf("the reversal's revenue line's segment: got %q, want %q, the run's line turned", got, want)
		}
		read, readTag := e.Must(200, "GET", runs+"/"+february["id"].(string), "", "")
		if readTag != tag {
			t.Errorf("ETag read back: got %s, want %s", readTag, tag)
		}
		if a, b := mustJSON(t, read), mustJSON(t, reversed); a != b {
			t.Errorf("the run read back: got %s, want the reversal's answer %s", a, b)
		}
	})
	t.Run("once", func(t *testing.T) {
		e.Problem(409, "revenue.recognition_run_reversed", "POST", reversal(february), `{"reason": "Again."}`, `"2"`)
	})

	again := e.ran(t, 2)
	t.Run("the period run again", func(t *testing.T) {
		if got, want := totals(t, again), totals(t, february); got != want {
			t.Errorf("the run again: got %s, want %s, as the reversed run", got, want)
		}
		if got, want := moved(t, postings(t, again)[0]), "1 400000: 625.00 EUR - 625.00 EUR, -625.00 EUR"; got != want {
			t.Errorf("the posting's obligations: got %s, want %s", got, want)
		}
		if got := e.balance(t, "125000"); got != 0 {
			t.Errorf("contract assets: got %d, want 0", got)
		}
		if got := e.balance(t, "400000"); got != -62500 {
			t.Errorf("revenue: got %d, want -62500, what was delivered, once", got)
		}
		e.Problem(409, "revenue.recognition_run_not_latest", "POST", reversal(january), `{"reason": "Wrong period."}`, `"1"`)
		list, _ := e.Must(200, "GET", runs+"?legal_entity_id="+e.DE.String()+"&fiscal_period=2", "", "")
		var in []any
		for _, r := range apitest.List(t, list, "items") {
			run, _ := r.(map[string]any)
			in = append(in, run["reversal_reason"] == nil)
		}
		if want := []any{true, false}; !slices.Equal(in, want) {
			t.Errorf("period 2's runs in force: got %v, want %v, the run again first", in, want)
		}
		for filter, want := range map[string]any{"true": again["id"], "false": february["id"]} {
			got, _ := e.Must(200, "GET", runs+"?legal_entity_id="+e.DE.String()+"&fiscal_period=2&in_force="+filter, "", "")
			if items := apitest.List(t, got, "items"); len(items) != 1 || items[0].(map[string]any)["id"] != want {
				t.Errorf("period 2's runs with in_force=%s: got %v, want the run %v alone", filter, items, want)
			}
		}
		inForce := runs + "?legal_entity_id=" + e.DE.String() + "&in_force=true&page_size=1"
		first, _ := e.Must(200, "GET", inForce, "", "")
		token, _ := first["next_page_token"].(string)
		if items := apitest.List(t, first, "items"); token == "" || len(items) != 1 || items[0].(map[string]any)["id"] != again["id"] {
			t.Fatalf("the first page of the runs in force: got %v, want the run again and a token for the next", first)
		}
		next, _ := e.Must(200, "GET", inForce+"&page_token="+token, "", "")
		if items := apitest.List(t, next, "items"); len(items) != 1 || items[0].(map[string]any)["id"] != january["id"] {
			t.Errorf("the next page of the runs in force: got %v, want January's run alone", items)
		}
	})

	march := e.ran(t, 3)
	t.Run("a run that posted nothing", func(t *testing.T) {
		got, _ := e.Must(200, "POST", reversal(march), `{"reason": "Run too early."}`, `"1"`)
		fields(t, got, map[string]any{"posting_count": float64(0), "reversal_reason": "Run too early."})
	})
	t.Run("refused", func(t *testing.T) {
		e.Problem(404, "request.not_found", "POST", runs+"/"+uuid.NewString()+":reverse", `{"reason": "r"}`, "*")
		e.Problem(422, "request.validation_failed", "POST", reversal(again), `{"reason": "  "}`, `"1"`)
		e.Problem(400, "request.invalid_body", "POST", reversal(again), `{"reason": "`+strings.Repeat("r", 201)+`"}`, `"1"`)
		e.Problem(428, "request.precondition_required", "POST", reversal(again), `{"reason": "r"}`, "")
	})
	t.Run("audited and published", func(t *testing.T) {
		if n := e.count(t, `SELECT count(*) FROM audit.audit_event WHERE tenant_id = $1 AND action = 'revenue.recognition_run.reverse'
			AND object_type = 'revenue.recognition_run' AND object_id = $2 AND jsonb_array_length(detail->'reversals') = 1
			AND NOT detail::text LIKE '%wrong period%'`, february["id"]); n != 1 {
			t.Errorf("audit records of February's reversal: got %d, want 1, without the reason", n)
		}
		events := apitest.Published(t, e.Tenant, outbox.Event{Context: "revenue", Name: "revenue_recognition_reversed"})
		if len(events) != 2 {
			t.Fatalf("RevenueRecognitionReversed events: got %d, want 2", len(events))
		}
		fields(t, events[0], map[string]any{"revenue_recognition_run_id": february["id"], "legal_entity_code": "2000", "posting_date": "2026-02-28",
			"posting_count": float64(1)})
	})
}

// TestRecognitionRunReversalAtOnce: of two reversals of one run at once,
// at the version both read, one reverses it; the other waits for the
// company's lock and then meets the run's new version (412), so its
// entries are reversed once.
func TestRecognitionRunReversalAtOnce(t *testing.T) {
	e := setup(t)
	_, order := e.active(t, e.goods())
	e.delivered(t, order, 1, "50", "2026-01-15")
	run := e.ran(t, 1)
	codes := make([]int, 2)
	var wg sync.WaitGroup
	for i := range codes {
		req := apitest.Req{Method: "POST", Path: reversal(run), Body: `{"reason": "Twice."}`, Tenant: e.Tenant.ID, As: e.Tenant.Human, Key: apitest.NewKey(), IfMatch: `"1"`}
		wg.Go(func() { codes[i] = e.API.Do(req).Code })
	}
	wg.Wait()
	slices.Sort(codes)
	if !slices.Equal(codes, []int{200, 412}) {
		t.Errorf("statuses: got %v, want one 200 and one 412", codes)
	}
	if got := e.balance(t, "125000"); got != 0 {
		t.Errorf("contract assets: got %d, want 0, reversed once", got)
	}
}

// TestRecognitionRunReversalRefusedByLedger: a run of two postings whose
// period has been closed since is not reversed: the ledger refuses the
// first entry's reversal, and nothing of the reversal is kept.
func TestRecognitionRunReversalRefusedByLedger(t *testing.T) {
	e := setup(t)
	_, first := e.active(t, e.goods())
	_, second := e.active(t, e.goods())
	e.delivered(t, first, 1, "50", "2026-01-15")
	e.delivered(t, second, 1, "20", "2026-01-20")
	run := e.ran(t, 1)
	if got := len(postings(t, run)); got != 2 {
		t.Fatalf("postings: got %d, want 2", got)
	}
	page, _ := e.Must(200, "GET", fmt.Sprintf("/v1/fiscal-periods?legal_entity_id=%s&fiscal_year=2026&order_by=period&page_size=1", e.DE), "", "")
	january := page["items"].([]any)[0].(map[string]any)
	e.Must(200, "POST", "/v1/fiscal-periods/"+january["id"].(string)+":close", "", fmt.Sprintf(`"%v"`, january["version"]))
	e.Problem(409, "ledger.period_not_open", "POST", reversal(run), `{"reason": "Wrong period."}`, `"1"`)
	got, tag := e.Must(200, "GET", runs+"/"+run["id"].(string), "", "")
	if tag != `"1"` {
		t.Errorf("ETag: got %s, want \"1\", the run in force", tag)
	}
	if _, ok := got["reversed_at"]; ok {
		t.Errorf("reversed_at: got %v, want none", got["reversed_at"])
	}
	if n := e.count(t, `SELECT count(*) FROM revenue.recognition_posting_reversal WHERE tenant_id = $1`); n != 0 {
		t.Errorf("posting reversals kept: got %d, want none", n)
	}
	if got := e.balance(t, "125000"); got != 87500 {
		t.Errorf("contract assets: got %d, want 87500, as the run left them", got)
	}
}
