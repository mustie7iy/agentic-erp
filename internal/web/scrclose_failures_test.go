package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// TestScrcloseFailures: each page and form of lane scrclose's screens
// answers what it cannot do: an address that names no id is not found,
// a form without its version or key is not the page's, and a person the
// API cannot name, or a list it cannot give, leaves the page unavailable.
func TestScrcloseFailures(t *testing.T) {
	id := uuid.NewString()
	st := &stubbed{routes: map[string]http.HandlerFunc{"GET /v1/me": answer(200, meJSON(permReadCloses, permManageCloses, permComment, permParkEntries))}}
	_, b, token := stubStack(t, st)
	form := func(extra url.Values) url.Values {
		v := url.Values{"csrf_token": {token}, "if_match": {`"1"`}, "idempotency_key": {uuid.NewString()}, ui.FieldTask: {"AUDIT"},
			ui.FieldAccount: {uuid.NewString()}, ui.FieldBasis: {"plan"}, ui.FieldTemplateName: {"Rent"}}
		for k, vs := range extra {
			v[k] = vs
		}
		return v
	}
	posts := []string{"/closing/%s/assign", "/year-end/%s/assign", "/closing/%s/comments", "/variance-comments/%s/accept", "/templates/%s/change",
		"/tax/registrations/%s/audit-files"}
	at := func(pattern, v string) string { return strings.Replace(pattern, "%s", v, 1) }
	for _, pattern := range posts {
		t.Run("not an id "+pattern, func(t *testing.T) {
			status(t, pattern, b.do(http.MethodPost, at(pattern, "x"), form(nil)), http.StatusNotFound)
		})
		t.Run("no key "+pattern, func(t *testing.T) {
			status(t, pattern, b.do(http.MethodPost, at(pattern, id), form(url.Values{"idempotency_key": {""}, "if_match": {""}})), http.StatusBadRequest)
		})
	}
	for _, path := range []string{"/closing/x/comments", "/variance-comments/x", "/tax/registrations/x/audit-files", "/tax/audit-files/x",
		"/tax/audit-files/x/content"} {
		status(t, "not an id "+path, b.get(path), http.StatusNotFound)
	}
	status(t, "a comment on no account", b.do(http.MethodPost, at("/closing/%s/comments", id), form(url.Values{ui.FieldAccount: {"x"}})),
		http.StatusBadRequest)

	down := answer(503, problemJSON(503, "platform.unavailable"))
	for _, path := range []string{"/consolidation/accounts", "/consolidation/asset-history?group_code=ACME&fiscal_year=2026",
		"/tax/registrations/" + id + "/audit-files"} {
		st.routes["GET /v1/group-accounts"], st.routes["GET /v1/consolidation-groups/ACME/asset-history-sheet"] = down, down
		st.routes["GET /v1/consolidation-groups"], st.routes["GET /v1/tax-audit-files"] = answer(200, consolGroupsJSON), down
		st.routes["GET /v1/tax-registrations/"+id+"/periods"] = answer(200, periodsJSON(uuid.MustParse(id)))
		status(t, "a list unavailable "+path, b.get(path), http.StatusServiceUnavailable)
	}

	st.routes["GET /v1/me"] = down
	for _, path := range []string{"/closing/" + id + "/comments", "/variance-comments/" + id, "/consolidation/accounts", "/consolidation/asset-history",
		"/tax/registrations/" + id + "/audit-files", "/tax/audit-files/" + id, "/tax/audit-files/" + id + "/content"} {
		status(t, "who am I, unavailable: "+path, b.get(path), http.StatusServiceUnavailable)
	}
	for _, pattern := range append(posts, "/journal/new/template") {
		status(t, "who am I, unavailable: "+pattern, b.do(http.MethodPost, at(pattern, id), form(nil)), http.StatusServiceUnavailable)
	}
}
