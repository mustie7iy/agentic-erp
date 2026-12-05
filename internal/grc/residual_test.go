package grc_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// residualOf is the JSON of a residual rating.
func residualOf(likelihood, impact int) string {
	return fmt.Sprintf(`{"kind": "residual", "likelihood": %d, "impact": %d}`, likelihood, impact)
}

// rateDetails are the audit details of a risk's ratings, as JSON, in the
// order they were written.
func (e env) rateDetails(t *testing.T, id string) []string {
	t.Helper()
	var out []string
	pgtest.Scan(t, `SELECT coalesce(array_agg(detail::text ORDER BY seq), '{}') FROM audit.audit_event
		WHERE tenant_id = $1 AND object_type = 'grc.risk' AND object_id = $2 AND action = 'grc.risk.rate'`, []any{e.Tenant.ID, id}, &out)
	return out
}

// TestResidualRating: a risk is rated after its controls besides before
// them; the residual rating is kept with its kind, becomes the risk's
// residual one at the next version and leaves the inherent one as it is;
// the audit record keeps the residual rating before and after, and
// RiskChanged carries both ratings (T98f acceptance; ADR-0078 §15).
func TestResidualRating(t *testing.T) {
	e := setup(t)
	id, _ := e.risk(t, "Duplicate payments", "Payments", 2, 4)
	path := "/v1/risks/" + id
	before, _ := e.Must(200, "GET", path, "", "")
	for _, f := range []string{"residual_likelihood", "residual_impact", "residual_score", "residual_rated_at", "residual_rated_by", "residual_rated_by_name"} {
		if _, has := before[f]; has {
			t.Errorf("%s: got %v, want it absent before a residual rating", f, before[f])
		}
	}
	rating, _ := e.As(e.carla).Must(201, "POST", path+"/ratings", residualOf(1, 3), "")
	wantFields(t, rating, map[string]any{"risk_id": id, "kind": "residual", "likelihood": float64(1), "impact": float64(3), "score": float64(3),
		"rated_by": e.carla.ID.String(), "rated_by_name": "Carla Controller"})
	read, tag := e.Must(200, "GET", path, "", "")
	wantFields(t, read, map[string]any{"likelihood": float64(2), "impact": float64(4), "score": float64(8), "rated_by": e.Tenant.Human.ID.String(),
		"rated_at": before["rated_at"], "residual_likelihood": float64(1), "residual_impact": float64(3), "residual_score": float64(3),
		"residual_rated_by": e.carla.ID.String(), "residual_rated_by_name": "Carla Controller", "residual_rated_at": rating["rated_at"],
		"version": float64(2)})
	if tag != `"2"` {
		t.Errorf("ETag after the residual rating: got %s, want \"2\"", tag)
	}
	e.Must(201, "POST", path+"/ratings", residualOf(1, 2), "")
	// An inherent rating equal to the residual one is taken: controls may
	// leave a risk as it is.
	e.Must(201, "POST", path+"/ratings", `{"kind": "inherent", "likelihood": 1, "impact": 2}`, "")
	ratings, _ := e.Must(200, "GET", path+"/ratings", "", "")
	if got, want := column(objects(t, ratings, "items"), "kind"), "inherent residual residual inherent"; got != want {
		t.Errorf("ratings, the latest first: got %s, want %s", got, want)
	}
	details := e.rateDetails(t, id)
	if len(details) != 3 {
		t.Fatalf("rating records: got %d, want 3", len(details))
	}
	for i, want := range []string{`"kind": "residual"`, `"before": null`, `"likelihood": 1`, `"impact": 3`} {
		if !strings.Contains(details[0], want) {
			t.Errorf("the first residual rating's record [%d]: got %s, want %s", i, details[0], want)
		}
	}
	if want := `"before": {"score": 3, "impact": 3, "likelihood": 1}`; !strings.Contains(details[1], want) {
		t.Errorf("the second residual rating's record: got %s, want %s", details[1], want)
	}
	if want := `"before": {"score": 8, "impact": 4, "likelihood": 2}`; !strings.Contains(details[2], want) {
		t.Errorf("the inherent rating's record: got %s, want %s", details[2], want)
	}
	events := e.riskEvents(t)
	if len(events) != 4 {
		t.Fatalf("events: got %d, want 4", len(events))
	}
	wantFields(t, events[0], map[string]any{"residual_likelihood": nil, "residual_impact": nil, "residual_score": nil})
	wantFields(t, events[1], map[string]any{"change": "rated", "likelihood": float64(2), "impact": float64(4), "score": float64(8),
		"residual_likelihood": float64(1), "residual_impact": float64(3), "residual_score": float64(3), "version": float64(2)})
	for i, kind := range []string{"inherent", "residual", "residual", "inherent"} {
		if r, ok := events[i]["rating"].(map[string]any); !ok || r["kind"] != kind {
			t.Errorf("event %d's rating: got %v, want one of kind %s", i, events[i]["rating"], kind)
		}
	}
}

// TestResidualAboveInherentRefused: controls lower a risk and never
// raise it, so a residual likelihood or impact above the inherent one
// and an inherent one below the residual are refused, whichever rating
// moves, and nothing is kept; a kind the contract does not list is
// refused naming it (ADR-0078 §15).
func TestResidualAboveInherentRefused(t *testing.T) {
	e := setup(t)
	id, _ := e.risk(t, "Duplicate payments", "Payments", 2, 4)
	path := "/v1/risks/" + id
	e.Must(201, "POST", path+"/ratings", residualOf(2, 3), "")
	for _, c := range []struct {
		name, body string
		status     int
		code       string
	}{
		{"a residual likelihood above the inherent", residualOf(3, 1), 422, "grc.residual_above_inherent"},
		{"a residual impact above the inherent", residualOf(1, 5), 422, "grc.residual_above_inherent"},
		{"an inherent likelihood below the residual", `{"likelihood": 1, "impact": 5}`, 422, "grc.residual_above_inherent"},
		{"an inherent impact below the residual", `{"kind": "inherent", "likelihood": 5, "impact": 2}`, 422, "grc.residual_above_inherent"},
		{"a kind the contract does not list", `{"kind": "target", "likelihood": 1, "impact": 1}`, 422, "request.validation_failed"},
		{"a residual likelihood of 6", residualOf(6, 1), 400, "request.invalid_body"},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := e.in(t).Problem(c.status, c.code, "POST", path+"/ratings", c.body, "")
			if c.code != "request.validation_failed" {
				return
			}
			if errs := objects(t, m, "errors"); len(errs) == 0 || errs[0]["field"] != "kind" {
				t.Errorf("field: got %v, want kind", errs)
			}
		})
	}
	read, _ := e.Must(200, "GET", path, "", "")
	wantFields(t, read, map[string]any{"score": float64(8), "residual_score": float64(6), "version": float64(2)})
	ratings, _ := e.Must(200, "GET", path+"/ratings", "", "")
	if n := len(objects(t, ratings, "items")); n != 2 {
		t.Errorf("ratings after the refusals: got %d, want 2", n)
	}
	if a := e.riskAudited(t, id); strings.Join(a, " ") != "grc.risk.create grc.risk.rate" {
		t.Errorf("audit: got %v, want a creation and one rating", a)
	}
	closed, tag := e.risk(t, "Fraud", "Payments", 3, 3)
	e.Must(200, "POST", "/v1/risks/"+closed+":close", `{"reason": "Mitigated."}`, tag)
	e.Problem(409, "grc.risk_closed", "POST", "/v1/risks/"+closed+"/ratings", residualOf(1, 1), "")
}

// TestRegisterByResidual: the register is ordered by the residual score,
// highest or lowest first, a risk not rated residually last either way,
// in pages; by the inherent score lowest first; and filtered by a least
// inherent or residual score (ADR-0078 §15).
func TestRegisterByResidual(t *testing.T) {
	e := setup(t)
	cyber, _ := e.risk(t, "Cyber attack", "IT", 5, 5)
	ash, _ := e.risk(t, "Ash cloud", "Operations", 4, 2)
	bribery, _ := e.risk(t, "Bribery", "Compliance", 3, 3)
	e.risk(t, "Fraud", "Payments", 2, 2)
	e.risk(t, "Duplicate payments", "Payments", 2, 4)
	e.Must(201, "POST", "/v1/risks/"+cyber+"/ratings", residualOf(2, 2), "")
	e.Must(201, "POST", "/v1/risks/"+ash+"/ratings", residualOf(3, 2), "")
	e.Must(201, "POST", "/v1/risks/"+bribery+"/ratings", residualOf(2, 2), "")
	for _, c := range []struct{ name, query, want string }{
		// Residual scores: Ash cloud 6, Bribery and Cyber attack 4, the
		// others none; inherent: Cyber attack 25, Bribery 9, Ash cloud and
		// Duplicate payments 8, Fraud 4.
		{"by residual score, the highest first", "order_by=residual_score%20desc", "Ash cloud Bribery | Cyber attack Duplicate payments | Fraud"},
		{"by residual score, the lowest first", "order_by=residual_score", "Bribery Cyber attack | Ash cloud Duplicate payments | Fraud"},
		{"by inherent score, the lowest first", "order_by=score%20asc", "Fraud Ash cloud | Duplicate payments Bribery | Cyber attack"},
		{"by inherent score, the highest first", "order_by=score%20desc", "Cyber attack Bribery | Ash cloud Duplicate payments | Fraud"},
		{"at least an inherent score", "score_min=9&order_by=residual_score%20desc", "Bribery Cyber attack"},
		{"at least a residual score", "residual_score_min=4", "Cyber attack Bribery | Ash cloud"},
		{"at least a residual score, by it", "residual_score_min=5&order_by=residual_score%20desc", "Ash cloud"},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := e.in(t)
			if got := e.pages(t, c.query); got != c.want {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
	first, _ := e.Must(200, "GET", "/v1/risks?page_size=1&order_by=residual_score%20desc", "", "")
	token := apitest.String(t, first, "next_page_token")
	e.Problem(400, "request.invalid_page_token", "GET", "/v1/risks?page_size=1&order_by=score%20desc&page_token="+token, "", "")
	for _, order := range []string{"title", "score,%20residual_score", "likelihood%20desc"} {
		e.Problem(400, "request.invalid_order_by", "GET", "/v1/risks?order_by="+order, "", "")
	}
	for _, q := range []string{"score_min=0", "residual_score_min=26"} {
		e.Problem(400, "request.invalid_parameter", "GET", "/v1/risks?"+q, "", "")
	}
}

// pages reads the whole register with the query, two risks a page: each
// page's titles joined by " ", the pages by " | ".
func (e env) pages(t *testing.T, query string) string {
	t.Helper()
	var titles []string
	token := ""
	for range 10 {
		q := "/v1/risks?page_size=2&" + query
		if token != "" {
			q += "&page_token=" + token
		}
		page, _ := e.Must(200, "GET", q, "", "")
		titles = append(titles, column(objects(t, page, "items"), "title"))
		next, has := page["next_page_token"].(string)
		if !has {
			break
		}
		token = next
	}
	return strings.Join(titles, " | ")
}

// TestResidualColumnsWithoutARating pins the invariant scanRisk relies
// on: a risk's residual likelihood and impact are set only beside a
// residual rating (Rate writes the two together). A row given the columns
// past Rate, which the database's checks allow, is refused on read (500,
// with scanRisk's error) rather than shown with a residual rating no one
// recorded or read into a panic (review of T98f).
func TestResidualColumnsWithoutARating(t *testing.T) {
	e := setup(t)
	id, _ := e.risk(t, "Duplicate payments", "Payments", 2, 4)
	pgtest.Exec(t, `UPDATE grc.risk SET residual_likelihood = 1, residual_impact = 1, version = version + 1 WHERE tenant_id = $1 AND id = $2`, e.Tenant.ID, id)
	if code, body, _ := e.Do("GET", "/v1/risks/"+id, "", ""); code != 500 {
		t.Errorf("a risk with residual columns and no residual rating: got %d %v, want 500", code, body)
	}
	// The refusal is scanRisk's error, not a panic on the missing rating.
	if logs, want := e.API.Logs(), "without a residual rating"; !strings.Contains(logs, want) || strings.Contains(logs, `"panic"`) {
		t.Errorf("logs: got %s, want %q and no panic", logs, want)
	}
}
