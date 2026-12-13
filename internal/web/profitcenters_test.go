package web

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
)

// profitCtrStack is the workspace in front of a configured tenant whose
// person changes centers: segment SEG1, profit center PC10 of company
// 2000 in it under the standard hierarchy's leaf, and cost center CC100.
func profitCtrStack(t *testing.T) (*stack, fixture.JournalCenters) {
	t.Helper()
	var c fixture.JournalCenters
	s := newStack(t, stackOptions{permissions: fixture.JournalPermissions, seed: func(f fixture.Env) { c = f.Centers(t) }})
	return s, c
}

// profitCtrFill is a form's hidden fields from the page, with the values.
func profitCtrFill(t *testing.T, b *browser, path string, v url.Values) url.Values {
	t.Helper()
	f := formTo(b.get(path).page(t), path)
	if f == nil {
		t.Fatalf("%s: got no form posting to it", path)
	}
	for _, name := range []string{"csrf_token", "idempotency_key", "if_match"} {
		if got := field(f, name); got != "" {
			v.Set(name, got)
		}
	}
	return v
}

// TestProfitCenters: against the real API, the list shows PC10 with its
// segment and company; its page its period, its place in the standard
// hierarchy and the change that created it; a profit center is requested
// through the form and waits for approval; PC10's texts are changed at
// once and a move out of its segment waits for approval; a validity
// that would leave CC100's period uncovered is refused in the API's
// words, with what was typed kept; a segment is created and its texts
// changed, and SEG1's page lists PC10. Each route calls only what its
// inventory lists.
func TestProfitCenters(t *testing.T) {
	t.Parallel()
	s, c := profitCtrStack(t)
	b := s.browser()
	b.signIn()
	rec := recordCalls(t, s)
	check := func(route, path string, want int, wants ...string) {
		t.Helper()
		r := b.get(path)
		status(t, path, r, want)
		inventoried(t, route, rec.take())
		holds(t, path, r.page(t).mainText(), wants...)
	}
	pc, seg := "/profit-centers/"+c.Profit.String(), "/segments/"+c.Segment.String()
	check("GET /profit-centers", "/profit-centers", http.StatusOK, "PC10", "Profit center ten", "SEG1", "Active")
	check("GET /profit-centers/{id}", pc, http.StatusOK, "SEG1 Segment one", "STANDARD", "LEAF Leaf", "New profit center", "Applied")
	check("GET /segments", "/segments", http.StatusOK, "SEG1", "Segment one")
	check("GET /segments/{id}", seg, http.StatusOK, "PC10")

	send := func(route, path string, v url.Values) response {
		t.Helper()
		v = profitCtrFill(t, b, path, v)
		rec.take()
		r := b.do(http.MethodPost, path, v)
		inventoried(t, route, rec.take())
		return r
	}
	created := send("POST /profit-centers/new", "/profit-centers/new", url.Values{"code": {"pc20"}, "name": {"South"}, "responsible": {"Joe"},
		"valid_from": {"2026-01-01"}, "reason": {"New region"}, "legal_entity_ids": {fieldValues(t, b, "/profit-centers/new")}})
	status(t, "requested", created, http.StatusSeeOther)
	holds(t, "requested", b.get(created.location()).page(t).mainText(), "PC20", "The profit center was requested.", "A change waits for approval")

	r := send("POST /profit-centers/{id}/edit", pc+"/edit", url.Values{"name": {"Profit center North"}, "responsible": {"Jane Doe"}})
	status(t, "texts", r, http.StatusSeeOther)
	holds(t, "texts", b.get(r.location()).page(t).mainText(), "Profit center North", "The texts were saved.")
	r = send("POST /profit-centers/{id}/move", pc+"/move", url.Values{"segment_id": {""}, "reason": {"Segment closes"}})
	status(t, "moved", r, http.StatusSeeOther)
	holds(t, "moved", b.get(r.location()).page(t).mainText(), "A change waits for approval", "Other segment")
	r = send("POST /profit-centers/{id}/redate", pc+"/redate", url.Values{"valid_from": {"2026-01-01"}, "valid_to": {"2026-06-01"}, "reason": {"Ends"}})
	status(t, "a shorter validity", r, http.StatusConflict)
	holds(t, "a shorter validity", r.page(t).mainText(), "A cost center's period names this profit center", "Ends")
	for _, verb := range []string{"lock", "assign"} {
		check("GET /profit-centers/{id}/"+verb, pc+"/"+verb, http.StatusOK)
	}

	r = send("POST /segments/new", "/segments/new", url.Values{"code": {"seg2"}, "name": {"Segment two"}})
	status(t, "a segment", r, http.StatusSeeOther)
	holds(t, "a segment", b.get(r.location()).page(t).mainText(), "SEG2", "The segment was created.")
	r = send("POST /segments/{id}/edit", seg+"/edit", url.Values{"name": {"Retail"}, "description": {"Shops"}})
	status(t, "its texts", r, http.StatusSeeOther)
	holds(t, "its texts", b.get(r.location()).page(t).mainText(), "Retail", "Shops")
}

// fieldValues is the first company the new profit center's form offers.
func fieldValues(t *testing.T, b *browser, path string) string {
	t.Helper()
	for _, in := range b.get(path).page(t).all("input", "") {
		if attrOf(in, "name") == "legal_entity_ids" {
			return attrOf(in, "value")
		}
	}
	t.Fatalf("%s: got no company offered", path)
	return ""
}
