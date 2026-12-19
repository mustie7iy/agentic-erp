package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// TestGrcControls: against the real API, the person records a control
// they own, which the library lists; changes its process; records a test
// of it dated today; signs it off for its current period and withdraws
// the sign-off with a reason; links it to a permission, which the matrix
// of its process shows holding, and removes the link; and retires it.
// Each route calls only what its inventory lists.
func TestGrcControls(t *testing.T) {
	t.Parallel()
	s := newStack(t, stackOptions{permissions: grcControlAll, seed: func(fixture.Env) {}})
	b := s.browser()
	b.signIn()
	rec := recordCalls(t, s)
	get := func(route, path string, wants ...string) page {
		t.Helper()
		r := b.get(path)
		status(t, path, r, http.StatusOK)
		p := r.page(t)
		holds(t, path, p.mainText(), wants...)
		inventoried(t, route, rec.take())
		return p
	}
	send := func(route string, p page, action string, more url.Values, done string) string {
		t.Helper()
		at := accessRoleDoneAt(t, route, accessRoleSend(b, p.form(action), action, more), done)
		inventoried(t, route, rec.take())
		return at
	}
	form := get("GET /controls/new", ui.NewGrcControlPath, "New control")
	wrong := accessRoleSend(b, form.form(ui.NewGrcControlPath), ui.NewGrcControlPath, url.Values{"code": {"PAY 01"}})
	status(t, "a code of no valid form", wrong, http.StatusUnprocessableEntity)
	inventoried(t, "POST /controls/new", rec.take())
	owner := form.selected("grccontrol-owner")
	at := send("POST /controls/new", wrong.page(t), ui.NewGrcControlPath, url.Values{"code": {"Z-PAY-01"}, "objective": {"Release by another"},
		"process": {"Payments"}, "owner_id": {owner}, "frequency": {"monthly"}, "nature": {"manual"}, "framework_references": {"ICFR 4.2"}}, "created")
	id := strings.TrimSuffix(strings.TrimPrefix(at, ui.GrcControlsPath+"/"), "?done=created")
	get("GET /controls/{id}", at, "The control was recorded.", "Z-PAY-01", "ICFR 4.2", "Never tested")
	get("GET /controls", ui.GrcControlsPath, "Z-PAY-01", "Release by another")

	edit := ui.GrcControlEditPath(id)
	at = send("POST /controls/{id}/edit", get("GET /controls/{id}/edit", edit, "Z-PAY-01"), edit, url.Values{"objective": {"Release by another"},
		"process": {"Treasury"}, "owner_id": {owner}, "frequency": {"monthly"}, "nature": {"manual"}, "framework_references": {"ICFR 4.2"}}, "edited")
	get("GET /controls/{id}", at, "The control was changed.", "Treasury")

	test := ui.GrcControlTestPath(id)
	tp := get("GET /controls/{id}/tests/new", test, "Record a test")
	at = send("POST /controls/{id}/tests/new", tp, test, url.Values{"tested_on": {field(tp.form(test), "tested_on")}, "result": {"passed"},
		"note": {"Seen the release log"}}, "tested")
	get("GET /controls/{id}", at, "The test was recorded.", "Seen the release log", "Passed")

	signOff := ui.GrcControlSignOffPath(id)
	sp := get("GET /controls/{id}/sign-offs/new", signOff, "Sign the control off")
	at = send("POST /controls/{id}/sign-offs/new", sp, signOff, url.Values{"period": {field(sp.form(signOff), "period")},
		"conclusion": {"effective"}, "comment": {"All releases seen"}}, "signed")
	doc := get("GET /controls/{id}", at, "The control was signed off.", "All releases seen")
	var withdraw string
	for _, f := range doc.all("form", "") {
		if a := attrOf(f, "action"); strings.HasSuffix(a, "/withdraw") {
			withdraw = a
		}
	}
	at = send("POST /controls/{id}/sign-offs/{signoff}/withdraw", doc, withdraw, url.Values{"reason": {"Found a gap later"}}, "withdrawn")
	get("GET /controls/{id}", at, "The sign-off was withdrawn.", "Found a gap later")

	link := ui.GrcControlLinkPath(id)
	lp := get("GET /controls/{id}/links/new", link, "Link the control")
	made := accessRoleSend(b, lp.form(link), link, url.Values{"kind": {"permission"}, "permission_code": {permGrcControlSignOff}})
	inventoried(t, "POST /controls/{id}/links/new", rec.take())
	if want := ui.GrcControlMatrixFor(url.Values{"process": {"Treasury"}, "done": {"linked"}}); made.status != http.StatusSeeOther || made.location() != want {
		t.Fatalf("the link made: got %d to %q, want 303 to %q", made.status, made.location(), want)
	}
	matrix := get("GET /control-matrix", made.location(), "The link was made.", "Z-PAY-01", permGrcControlSignOff, "Holding")
	var unlink string
	for _, f := range matrix.all("form", "") {
		if a := attrOf(f, "action"); strings.Contains(a, "/remove") {
			unlink = a
		}
	}
	removed := accessRoleSend(b, matrix.form(unlink), unlink, nil)
	inventoried(t, "POST /controls/{id}/links/{link}/remove", rec.take())
	if want := ui.GrcControlMatrixFor(url.Values{"process": {"Treasury"}, "done": {"unlinked"}}); removed.status != http.StatusSeeOther ||
		removed.location() != want {
		t.Fatalf("the link removed: got %d to %q, want 303 to %q, the matrix it was removed from", removed.status, removed.location(), want)
	}
	get("GET /control-matrix", removed.location(), "The link was removed.")

	at = send("POST /controls/{id}/retire", get("GET /controls/{id}", ui.GrcControlPath(id)), ui.GrcControlRetirePath(id), nil, "retired")
	get("GET /controls/{id}", at, "The control was retired.", "Retired")
}
