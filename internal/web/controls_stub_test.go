package web

import (
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// grcControlStubIDs are a stubbed tenant's ids: the person, a control,
// its owner, its standing sign-off, a link and a rule.
type grcControlStubIDs struct{ me, control, owner, signOff, link, rule uuid.UUID }

func newGrcControlStubIDs() grcControlStubIDs {
	return grcControlStubIDs{me: uuid.New(), control: uuid.New(), owner: uuid.New(), signOff: uuid.New(), link: uuid.New(), rule: uuid.New()}
}

// grcControlAll are every permission the lane's pages ask for.
var grcControlAll = []string{permGrcControlRead, permGrcControlWrite, permGrcControlTest, permGrcControlSignOff, permReadAccess,
	permReadConfigVersions}

// grcControlPeriod is the stubbed control's current period, the month of
// the fixture's day.
var grcControlPeriod = stubDay.Format("2006-01")

// grcControlTestJSON is a test of the control, passed.
func grcControlTestJSON(id grcControlStubIDs) gen.ControlTest {
	return gen.ControlTest{ID: uuid.New(), ControlID: id.control, ControlCode: "PAY-01", TestedOn: stubDay, Result: "passed", Note: "Seen the log",
		TestedBy: id.me, TestedByName: "Tess Tester", CreatedAt: stubDay}
}

// grcControlSignOffJSON is the control's sign-off for its period, standing.
func grcControlSignOffJSON(id grcControlStubIDs) gen.ControlSignOff {
	return gen.ControlSignOff{ID: id.signOff, ControlID: id.control, ControlCode: "PAY-01", Period: grcControlPeriod, PeriodStart: stubDay,
		PeriodEnd: stubDay, Conclusion: "effective", Comment: "All seen", Status: "signed", SignedBy: id.owner, SignedByName: "Olga Owner",
		SignedAt: stubDay, Version: 2}
}

// grcControlJSON is the control, active, tested and signed off.
func grcControlJSON(id grcControlStubIDs) *gen.Control {
	return &gen.Control{ID: id.control, Version: 3, CreatedAt: stubDay, CreatedBy: id.me, UpdatedAt: stubDay, Code: "PAY-01",
		Objective: "Release by another", Process: "Payments", OwnerID: id.owner, OwnerName: "Olga Owner", Frequency: "monthly", Nature: "manual",
		Status: "active", FrameworkReferences: []string{"ICFR 4.2"}, LastTest: gen.NewOptControlTest(grcControlTestJSON(id)),
		CurrentPeriod: grcControlPeriod, CurrentPeriodSignedOff: true, LastSignOff: gen.NewOptControlSignOff(grcControlSignOffJSON(id))}
}

// grcControlLinks are the control's links: a permission that holds, a
// rule that ended, a rule not read and a path in a configuration version.
func grcControlLinks(id grcControlStubIDs) []gen.ControlLink {
	l := gen.ControlLink{ID: id.link, Version: 1, CreatedAt: stubDay, CreatedBy: id.me, UpdatedAt: stubDay, ControlID: id.control,
		ControlCode: "PAY-01", Status: "active"}
	perm, rule, bare, path := l, l, l, l
	perm.Kind, perm.Holds = "permission", true
	perm.PermissionCode, perm.PermissionDescription = gen.NewOptString("payments.run.release"), gen.NewOptString("Release payment runs")
	rule.ID, rule.Kind, rule.SodRuleID, rule.BrokenReason = uuid.New(), "sod_rule", gen.NewOptUUID(id.rule), gen.NewOptString("sod_rule_ended")
	rule.SodRule = gen.NewOptSodRuleSummary(gen.SodRuleSummary{PermissionA: "payables.invoice.post", PermissionB: "payments.run.release",
		Description: "Who posts does not pay", ValidFrom: stubDay})
	bare.ID, bare.Kind, bare.SodRuleID = uuid.New(), "sod_rule", gen.NewOptUUID(uuid.New())
	path.ID, path.Kind, path.ConfigurationPath, path.ConfigurationVersion = uuid.New(), "configuration_path",
		gen.NewOptString("companies[3000].approvals"), gen.NewOptInt32(7)
	path.Holds = true
	return []gen.ControlLink{perm, rule, bare, path}
}

// grcControlMatrixJSON is the matrix: the control with its links, and a
// control without any.
func grcControlMatrixJSON(id grcControlStubIDs) *gen.ControlMatrix {
	other := *grcControlJSON(id)
	other.ID, other.Code = uuid.New(), "NEW-01"
	return &gen.ControlMatrix{AsOf: stubDay, Totals: gen.ControlMatrixTotals{Controls: 2, ControlsBroken: 1, ControlsWithoutLinks: 1, Links: 4,
		LinksHolding: 2, LinksBroken: 2}, NextPageToken: gen.NewOptString("m2"),
		Items: []gen.ControlMatrixRow{{Control: *grcControlJSON(id), LinkState: "broken", Links: grcControlLinks(id)},
			{Control: other, LinkState: "none"}}}
}

// grcControlStubs are the API's answers to the lane's pages for a person
// holding the permissions.
func grcControlStubs(t *testing.T, id grcControlStubIDs, perms ...string) *stubbed {
	t.Helper()
	c := grcControlJSON(id)
	retired := *c
	retired.ID, retired.Code, retired.Status, retired.LastTest, retired.Frequency = uuid.New(), "OLD", "archived", gen.OptControlTest{}, "hourly"
	withdrawn := grcControlSignOffJSON(id)
	withdrawn.ID, withdrawn.Status, withdrawn.WithdrawalReason = uuid.New(), "withdrawn", gen.NewOptString("Found later")
	withdrawn.WithdrawnByName, withdrawn.WithdrawnAt = gen.NewOptString("Olga Owner"), gen.NewOptDateTime(stubDay)
	people := gen.PrincipalPage{Items: []gen.Principal{{ID: id.owner, Version: 1, CreatedAt: stubDay, CreatedBy: id.me, UpdatedAt: stubDay,
		Kind: "human", DisplayName: "Olga Owner", Status: "active"}, {ID: id.me, Version: 1, CreatedAt: stubDay, CreatedBy: id.me,
		UpdatedAt: stubDay, Kind: "human", DisplayName: "Ada Admin", Status: "active"}}}
	rules := gen.SodRulePage{Items: []gen.SodRule{{ID: id.rule, ValidFrom: stubDay, CreatedAt: stubDay, CreatedBy: id.me,
		PermissionA: "payables.invoice.post", PermissionB: "payments.run.release", Description: "Who posts does not pay"}}}
	link := grcControlLinks(id)[0]
	one := "/v1/controls/" + id.control.String()
	return &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":                     answer(200, materialMeJSON(id.me, perms...)),
		"GET /v1/principal-names":        answerOf(t, &gen.PrincipalNames{Items: []gen.PrincipalName{{ID: id.me, DisplayName: "Ada Admin", Kind: "human"}}}),
		"GET /v1/principals":             answerOf(t, &people),
		"GET /v1/sod-rules":              answerOf(t, &rules),
		"GET /v1/controls":               answerOf(t, &gen.ControlPage{Items: []gen.Control{*c, retired}, NextPageToken: gen.NewOptString("c2")}),
		"GET /v1/controls/":              accessRoleTagged(t, c, `"3"`),
		"GET " + one + "/tests":          answerOf(t, &gen.ControlTestPage{Items: []gen.ControlTest{grcControlTestJSON(id)}, NextPageToken: gen.NewOptString("t2")}),
		"GET " + one + "/sign-offs":      answerOf(t, &gen.ControlSignOffPage{Items: []gen.ControlSignOff{grcControlSignOffJSON(id), withdrawn}, NextPageToken: gen.NewOptString("s2")}),
		"GET /v1/control-matrix":         answerOf(t, grcControlMatrixJSON(id)),
		"POST /v1/controls":              answer(201, string(must(t, c))),
		"PATCH /v1/controls/":            answerOf(t, c),
		"POST " + one + ":retire":        answerOf(t, &retired),
		"POST " + one + "/tests":         answer(201, mustJSON(t, new(grcControlTestJSON(id)))),
		"POST " + one + "/sign-offs":     answer(201, mustJSON(t, new(grcControlSignOffJSON(id)))),
		"POST " + one + "/sign-offs/":    answerOf(t, &withdrawn),
		"POST " + one + "/links":         answer(201, mustJSON(t, &link)),
		"POST " + one + "/links/":        answerOf(t, &link),
		"GET /v1/controls/x":             accessRoleMissing,
		"GET /v1/controls/not-a-control": accessRoleMissing,
	}}
}

// grcControlPost posts the fields with the session's token, a key and
// the control's ETag unless given.
func grcControlPost(b *browser, token, path string, fields url.Values) response {
	v := url.Values{"csrf_token": {token}, ui.FieldIdempotency: {uuid.NewString()}, ui.FieldIfMatch: {`"3"`}}
	for k, vs := range fields {
		v[k] = vs
	}
	return b.do(http.MethodPost, path, v)
}

// grcControlLastQuery is the query of the stub's last call.
func grcControlLastQuery(st *stubbed) url.Values {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.queries[len(st.queries)-1]
}

// TestGrcControlListStubbed: the library shows each control with its
// last test and sign-off, a status and frequency the workspace does not
// know as they are, the next page, and the ways to a new control and the
// matrix for a person who may use them; each tab asks the API for its
// filter; a view the list does not have is refused before the API; the
// API's refusal is said in the table's place, its failure is its own.
func TestGrcControlListStubbed(t *testing.T) {
	t.Parallel()
	id := newGrcControlStubIDs()
	st := grcControlStubs(t, id, grcControlAll...)
	_, b, _ := stubStack(t, st)
	l := b.get(ui.GrcControlsPath).page(t)
	holds(t, "the list", l.mainText(), "PAY-01", "Release by another", "Olga Owner", "Monthly", "Passed", "Signed off", "OLD", "archived",
		"hourly", "Never tested", "New control", "Control matrix")
	holds(t, "the next page", l.raw, "page=c2")
	for _, tc := range []struct{ name, view, param, want string }{
		{"active", "", "status", "active"},
		{"unsigned", ui.GrcControlUnsigned, "current_period_signed_off", "false"},
		{"failed", ui.GrcControlFailed, "last_result", "failed"},
		{"retired", ui.GrcControlRetired, "status", "retired"},
		{"all", ui.GrcControlAll, "status", ""},
	} {
		status(t, tc.name, b.get(ui.GrcControlsFor(url.Values{ui.FieldStatus: {tc.view}})), http.StatusOK)
		if got := grcControlLastQuery(st).Get(tc.param); got != tc.want {
			t.Errorf("%s: got %s=%q, want %q", tc.name, tc.param, got, tc.want)
		}
	}
	status(t, "a view it has not", b.get(ui.GrcControlsFor(url.Values{ui.FieldStatus: {"odd"}})), http.StatusBadRequest)

	st.routes["GET /v1/me"] = answer(200, materialMeJSON(id.me, permGrcControlRead))
	if p := b.get(ui.GrcControlsPath).page(t); strings.Contains(p.raw, `href="`+ui.NewGrcControlPath+`"`) ||
		strings.Contains(p.raw, `href="`+ui.GrcControlMatrixPath+`"`) {
		t.Error("a reader: got the new control's or the matrix's way, want neither")
	}
	st.routes["GET /v1/controls"] = accessRoleDenied
	refused := b.get(ui.GrcControlsPath)
	status(t, "refused", refused, http.StatusForbidden)
	holds(t, "refused", refused.page(t).mainText(), "The controls could not be listed", "identity.permission_missing")
	st.routes["GET /v1/controls"] = accessRoleDown
	status(t, "down", b.get(ui.GrcControlsPath), http.StatusServiceUnavailable)
	st.routes["GET /v1/me"] = accessRoleDown
	for _, path := range []string{ui.GrcControlsPath, ui.GrcControlPath(id.control.String()), ui.GrcControlMatrixPath} {
		status(t, path+" me down", b.get(path), http.StatusServiceUnavailable)
	}
}

// TestGrcControlPageStubbed: a control's page shows its texts, tests and
// sign-offs (the withdrawn one with its reason) with each list's next
// page, what was just done, the ways to its forms, the matrix filtered by
// its process, its retirement and the withdrawal of its standing sign-off
// at the sign-off's version; a reader sees none of the decisions; a
// retired control offers none; a list the API refuses is said in its
// place; a control the API does not find is not found.
func TestGrcControlPageStubbed(t *testing.T) {
	t.Parallel()
	id := newGrcControlStubIDs()
	control := id.control.String()
	st := grcControlStubs(t, id, grcControlAll...)
	_, b, _ := stubStack(t, st)
	path := ui.GrcControlPath(control)
	p := b.get(path + "?done=signed").page(t)
	holds(t, "the control", p.mainText(), "The control was signed off.", "Release by another", "ICFR 4.2", "Seen the log", "Tess Tester",
		"All seen", "Found later", "Record a test", "Sign off", "Change the control", "Link to what enforces it", "Retire the control")
	holds(t, "the next pages and the matrix", p.raw, "tests_page=t2", "sign_offs_page=s2", "/control-matrix?process=Payments")
	withdraw := ui.GrcControlWithdrawPath(control, id.signOff.String())
	if got := field(p.form(withdraw), ui.FieldIfMatch); got != `"2"` {
		t.Errorf("the withdrawal: got If-Match %q, want the sign-off's version", got)
	}
	if got := field(p.form(ui.GrcControlRetirePath(control)), ui.FieldIfMatch); got != `"3"` {
		t.Errorf("the retirement: got If-Match %q, want the control's ETag", got)
	}
	if strings.Contains(p.raw, "tests_page=t2&amp;done") || strings.Contains(p.raw, "done=signed&amp;tests_page") {
		t.Error("the next page: got the notice carried on, want it left out")
	}
	status(t, "not an id", b.get(ui.GrcControlsPath+"/x"), http.StatusNotFound)

	st.routes["GET /v1/me"] = answer(200, materialMeJSON(id.me, permGrcControlRead))
	reader := b.get(path).page(t)
	holds(t, "a reader", reader.mainText(), "needs a permission you do not hold")
	for _, way := range []string{withdraw, ui.GrcControlRetirePath(control), ui.GrcControlEditPath(control), "/control-matrix?"} {
		if strings.Contains(reader.raw, way) {
			t.Errorf("a reader: got %s, want none", way)
		}
	}
	st.routes["GET /v1/me"] = answer(200, materialMeJSON(id.me, grcControlAll...))
	retired := grcControlJSON(id)
	retired.Status = "retired"
	st.routes["GET /v1/controls/"] = accessRoleTagged(t, retired, `"4"`)
	st.routes["GET /v1/controls/"+control+"/tests"] = answerOf(t, &gen.ControlTestPage{})
	if r := b.get(path).page(t); strings.Contains(r.raw, withdraw) || strings.Contains(r.raw, ui.GrcControlTestPath(control)) ||
		strings.Contains(r.raw, "tests_page=") {
		t.Error("a retired control, never tested: got a decision, a form or a next page offered, want none")
	}
	st.routes["GET /v1/controls/"] = accessRoleTagged(t, grcControlJSON(id), `"3"`)

	one := "/v1/controls/" + control
	st.routes["GET "+one+"/tests"], st.routes["GET "+one+"/sign-offs"] = accessRoleDenied, accessRoleDenied
	holds(t, "lists refused", b.get(path).page(t).mainText(), "The tests could not be shown", "The sign-offs could not be shown")
	st.routes["GET "+one+"/sign-offs"] = accessRoleDown
	status(t, "sign-offs down", b.get(path), http.StatusServiceUnavailable)
	st.routes["GET "+one+"/tests"] = accessRoleDown
	status(t, "tests down", b.get(path), http.StatusServiceUnavailable)
	st.routes["GET /v1/controls/"] = accessRoleMissing
	status(t, "not found", b.get(path), http.StatusNotFound)
	st.routes["GET /v1/controls/"] = accessRoleDenied
	r := b.get(path)
	status(t, "refused", r, http.StatusForbidden)
	holds(t, "refused", r.page(t).mainText(), "The control could not be shown", "Back to the controls")
}

// TestGrcControlFormsStubbed: a control's forms. A person who may not
// write the library is told so with 403 and nothing sent; the owner is
// the person on a new control, chosen among the tenant's active people;
// when they cannot be read the person, and on an edit the control's
// owner, are offered; a form the screen refuses keeps what was typed and
// its key; one the API refuses says why in its words, a reference it
// names marked, with a fresh key; an edit sends only what differs, the
// references cleared as an empty list.
func TestGrcControlFormsStubbed(t *testing.T) {
	t.Parallel()
	id := newGrcControlStubIDs()
	control := id.control.String()
	st := grcControlStubs(t, id, grcControlAll...)
	_, b, token := stubStack(t, st)
	form := b.get(ui.NewGrcControlPath).page(t)
	holds(t, "new", form.mainText(), "New control", "Olga Owner", "Save the control")
	holds(t, "new", form.raw, `<option selected value="`+id.me.String()+`">`)
	edit := ui.GrcControlEditPath(control)
	holds(t, "edit", b.get(edit).page(t).raw, `<option selected value="`+id.owner.String()+`">`, "ICFR 4.2")
	st.routes["GET /v1/principals"] = accessRoleDenied
	holds(t, "no people", b.get(ui.NewGrcControlPath).page(t).raw, `<option selected value="`+id.me.String()+`">Ada Admin`)
	holds(t, "no people edit", b.get(edit).page(t).raw, `<option selected value="`+id.owner.String()+`">Olga Owner`)
	st.routes["GET /v1/principals"] = answerOf(t, &gen.PrincipalPage{})
	holds(t, "the person beyond the page of people", b.get(ui.NewGrcControlPath).page(t).raw,
		`<option selected value="`+id.me.String()+`">Ada Admin`)
	holds(t, "the owner beyond the page of people", b.get(edit).page(t).raw, `<option selected value="`+id.owner.String()+`">Olga Owner`)
	nameless := *grcControlJSON(id)
	nameless.OwnerName = ""
	st.routes["GET /v1/controls/"] = accessRoleTagged(t, &nameless, `"3"`)
	holds(t, "an owner without a name", b.get(edit).page(t).raw, `<option selected value="`+id.owner.String()+`">`+id.owner.String()+`</option>`)
	odd := *grcControlJSON(id)
	odd.Frequency, odd.Nature = "hourly", "hybrid"
	st.routes["GET /v1/controls/"] = accessRoleTagged(t, &odd, `"3"`)
	holds(t, "values the form does not know", b.get(edit).page(t).raw, `<option selected value="hourly">hourly`,
		`<option selected value="hybrid">hybrid`)
	st.routes["GET /v1/controls/"] = accessRoleTagged(t, grcControlJSON(id), `"3"`)
	status(t, "edit not an id", b.get(ui.GrcControlsPath+"/x/edit"), http.StatusNotFound)
	status(t, "update not an id", grcControlPost(b, token, ui.GrcControlsPath+"/x/edit", nil), http.StatusNotFound)

	valid := url.Values{"code": {"PAY-02"}, "objective": {"Release by another"}, "process": {"Payments"}, "owner_id": {id.owner.String()},
		"frequency": {"monthly"}, "nature": {"manual"}, "framework_references": {"ICFR 4.2\n\nSOX 404\n"}}
	status(t, "no key", grcControlPost(b, token, ui.NewGrcControlPath, url.Values{ui.FieldIdempotency: {"k"}}), http.StatusBadRequest)
	key := uuid.NewString()
	typo := grcControlPost(b, token, ui.NewGrcControlPath, with(with(valid, ui.FieldIdempotency, key), "code", "PAY 02"))
	status(t, "a code of no valid form", typo, http.StatusUnprocessableEntity)
	if got := field(typo.page(t).form(ui.NewGrcControlPath), ui.FieldIdempotency); got != key {
		t.Errorf("the screen's refusal: got the key %q, want %q kept", got, key)
	}
	long := grcControlPost(b, token, ui.NewGrcControlPath, with(valid, "framework_references", strings.Repeat("x", 201)))
	status(t, "a reference too long", long, http.StatusUnprocessableEntity)
	holds(t, "a reference too long", long.page(t).mainText(), "At most 50 references")
	var sent string
	st.routes["POST /v1/controls"] = func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		sent = string(body)
		answer(201, string(must(t, grcControlJSON(id))))(w, r)
	}
	created := grcControlPost(b, token, ui.NewGrcControlPath, valid)
	status(t, "created", created, http.StatusSeeOther)
	if got, want := created.location(), ui.GrcControlPath(control)+"?done=created"; got != want {
		t.Errorf("created: got %q, want %q", got, want)
	}
	holds(t, "the references sent", sent, `"framework_references":["ICFR 4.2","SOX 404"]`)

	status(t, "no ETag", grcControlPost(b, token, edit, url.Values{ui.FieldIfMatch: {""}}), http.StatusBadRequest)
	status(t, "no objective", grcControlPost(b, token, edit, with(valid, "objective", "")), http.StatusUnprocessableEntity)
	st.routes["PATCH /v1/controls/"] = func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		sent = string(body)
		answerOf(t, grcControlJSON(id))(w, r)
	}
	changed := url.Values{"objective": {"Released by two"}, "process": {"Treasury"}, "owner_id": {id.me.String()}, "frequency": {"quarterly"},
		"nature": {"automated"}, "framework_references": {""}}
	edited := grcControlPost(b, token, edit, changed)
	status(t, "edited", edited, http.StatusSeeOther)
	holds(t, "the patch", sent, `"objective":"Released by two"`, `"process":"Treasury"`, `"owner_id":"`+id.me.String(), `"frequency":"quarterly"`,
		`"nature":"automated"`, `"framework_references":[]`)
	status(t, "unchanged", grcControlPost(b, token, edit, with(valid, "framework_references", "ICFR 4.2")), http.StatusSeeOther)
	if sent != "{}" {
		t.Errorf("unchanged: got %s, want an empty patch", sent)
	}

	st.routes["POST /v1/controls"] = fieldsProblem("grc.invalid_framework_reference", "framework_references[1]")
	st.routes["PATCH /v1/controls/"] = answer(412, problemJSON(412, "request.version_mismatch"))
	ref := grcControlPost(b, token, ui.NewGrcControlPath, with(valid, ui.FieldIdempotency, key))
	status(t, "a reference refused", ref, http.StatusUnprocessableEntity)
	holds(t, "a reference refused", ref.page(t).mainText(), "The control was not recorded", "A framework reference is given once")
	holds(t, "a reference refused", ref.page(t).raw, `id="grccontrol-refs-error"`)
	if got := field(ref.page(t).form(ui.NewGrcControlPath), ui.FieldIdempotency); got == key {
		t.Error("the API's refusal: got the key kept, want a new one")
	}
	stale := grcControlPost(b, token, edit, changed)
	status(t, "stale", stale, http.StatusPreconditionFailed)
	holds(t, "stale", stale.page(t).mainText(), "The control was not changed", "It was changed since you opened it.")
	st.routes["POST /v1/controls"], st.routes["PATCH /v1/controls/"] = accessRoleDown, accessRoleDown
	status(t, "create down", grcControlPost(b, token, ui.NewGrcControlPath, valid), http.StatusServiceUnavailable)
	status(t, "update down", grcControlPost(b, token, edit, changed), http.StatusServiceUnavailable)
	st.routes["GET /v1/controls/"] = accessRoleMissing
	status(t, "edit gone", b.get(edit), http.StatusNotFound)
	status(t, "update gone", grcControlPost(b, token, edit, changed), http.StatusNotFound)
}

// TestGrcControlBarredStubbed: each form of a person without its
// permission is a page that says so with 403, nothing else read; a
// failed read of the person is the API's failure.
func TestGrcControlBarredStubbed(t *testing.T) {
	t.Parallel()
	id := newGrcControlStubIDs()
	control := id.control.String()
	st := grcControlStubs(t, id, permGrcControlRead)
	_, b, token := stubStack(t, st)
	forms := []string{ui.NewGrcControlPath, ui.GrcControlEditPath(control), ui.GrcControlTestPath(control), ui.GrcControlSignOffPath(control),
		ui.GrcControlLinkPath(control)}
	for _, path := range forms {
		r := b.get(path)
		status(t, path+" barred", r, http.StatusForbidden)
		holds(t, path+" barred", r.page(t).mainText(), "You may not change this")
		status(t, path+" barred post", grcControlPost(b, token, path, url.Values{"objective": {"x"}}), http.StatusForbidden)
	}
	st.routes["GET /v1/me"] = accessRoleDown
	for _, path := range forms {
		status(t, path+" me down", b.get(path), http.StatusServiceUnavailable)
	}
	for _, path := range []string{ui.GrcControlRetirePath(control), ui.GrcControlWithdrawPath(control, id.signOff.String()),
		ui.GrcControlUnlinkPath(control, id.link.String())} {
		status(t, path+" me down", grcControlPost(b, token, path, nil), http.StatusServiceUnavailable)
	}
}

// TestGrcControlRecordsStubbed: a test's and a sign-off's forms. The
// test is dated today by default, the sign-off for the control's period;
// a form the screen refuses keeps its key; one the API refuses says why
// with a fresh key; one it takes leads to the control's page saying so.
func TestGrcControlRecordsStubbed(t *testing.T) {
	t.Parallel()
	id := newGrcControlStubIDs()
	control := id.control.String()
	st := grcControlStubs(t, id, grcControlAll...)
	_, b, token := stubStack(t, st)
	test, signOff := ui.GrcControlTestPath(control), ui.GrcControlSignOffPath(control)
	if got, want := field(b.get(test).page(t).form(test), "tested_on"), time.Now().UTC().Format(time.DateOnly); got != want {
		t.Errorf("the test's day: got %q, want %q", got, want)
	}
	so := b.get(signOff).page(t)
	holds(t, "the sign-off", so.mainText(), "Only the control's owner signs it off.", "Olga Owner")
	if got := field(so.form(signOff), "period"); got != grcControlPeriod {
		t.Errorf("the period: got %q, want %q", got, grcControlPeriod)
	}
	for _, path := range []string{test, signOff} {
		status(t, path+" no key", grcControlPost(b, token, path, url.Values{ui.FieldIdempotency: {""}}), http.StatusBadRequest)
		x := strings.Replace(path, control, "x", 1)
		status(t, x, b.get(x), http.StatusNotFound)
		status(t, x+" post", grcControlPost(b, token, x, nil), http.StatusNotFound)
	}
	day := stubDay.Format(time.DateOnly)
	tests := url.Values{"tested_on": {day}, "result": {"passed"}, "note": {"Seen the log"}}
	signs := url.Values{"period": {grcControlPeriod}, "conclusion": {"effective"}, "comment": {"All seen"}}
	key := uuid.NewString()
	for _, tc := range []struct {
		path, done string
		fields     url.Values
		wrong      string
	}{{test, "tested", tests, "note"}, {signOff, "signed", signs, "comment"}} {
		bad := grcControlPost(b, token, tc.path, with(with(tc.fields, ui.FieldIdempotency, key), tc.wrong, ""))
		status(t, tc.path+" wrong", bad, http.StatusUnprocessableEntity)
		if got := field(bad.page(t).form(tc.path), ui.FieldIdempotency); got != key {
			t.Errorf("%s: got the key %q, want %q kept", tc.path, got, key)
		}
		ok := grcControlPost(b, token, tc.path, tc.fields)
		status(t, tc.path+" done", ok, http.StatusSeeOther)
		if got, want := ok.location(), ui.GrcControlPath(control)+"?done="+tc.done; got != want {
			t.Errorf("%s: got %q, want %q", tc.path, got, want)
		}
	}
	one := "/v1/controls/" + control
	st.routes["POST "+one+"/tests"] = answer(422, problemJSON(422, "grc.test_in_future"))
	st.routes["POST "+one+"/sign-offs"] = answer(403, problemJSON(403, "grc.not_control_owner"))
	future := grcControlPost(b, token, test, with(tests, ui.FieldIdempotency, key))
	status(t, "a test tomorrow", future, http.StatusUnprocessableEntity)
	holds(t, "a test tomorrow", future.page(t).mainText(), "The test was not recorded", "A test is dated today or earlier.")
	if got := field(future.page(t).form(test), ui.FieldIdempotency); got == key {
		t.Error("the API's refusal: got the key kept, want a new one")
	}
	notOwner := grcControlPost(b, token, signOff, signs)
	status(t, "not the owner", notOwner, http.StatusForbidden)
	holds(t, "not the owner", notOwner.page(t).mainText(), "The control was not signed off", "Only the control's owner signs it off")
	st.routes["POST "+one+"/tests"], st.routes["POST "+one+"/sign-offs"] = accessRoleDown, accessRoleDown
	status(t, "test down", grcControlPost(b, token, test, tests), http.StatusServiceUnavailable)
	status(t, "sign-off down", grcControlPost(b, token, signOff, signs), http.StatusServiceUnavailable)
	st.routes["GET /v1/controls/"] = accessRoleMissing
	status(t, "test gone", b.get(test), http.StatusNotFound)
	status(t, "sign-off gone", grcControlPost(b, token, signOff, signs), http.StatusNotFound)
}

// TestGrcControlDecisionsStubbed: a sign-off's withdrawal and a
// control's retirement. Each is sent at the version the page was drawn
// with; a withdrawal without a reason draws the page again with the
// reason's error and its key; the API's refusal is said on the page; a
// decision the API takes leads to the page saying so.
func TestGrcControlDecisionsStubbed(t *testing.T) {
	t.Parallel()
	id := newGrcControlStubIDs()
	control := id.control.String()
	st := grcControlStubs(t, id, grcControlAll...)
	_, b, token := stubStack(t, st)
	withdraw, retire := ui.GrcControlWithdrawPath(control, id.signOff.String()), ui.GrcControlRetirePath(control)
	status(t, "withdraw not an id", grcControlPost(b, token, ui.GrcControlWithdrawPath("x", "y"), nil), http.StatusNotFound)
	status(t, "withdraw not a sign-off", grcControlPost(b, token, ui.GrcControlWithdrawPath(control, "y"), nil), http.StatusNotFound)
	status(t, "retire not an id", grcControlPost(b, token, ui.GrcControlRetirePath("x"), nil), http.StatusNotFound)
	for _, path := range []string{withdraw, retire} {
		status(t, path+" no ETag", grcControlPost(b, token, path, url.Values{ui.FieldIfMatch: {""}}), http.StatusBadRequest)
	}
	key := uuid.NewString()
	empty := grcControlPost(b, token, withdraw, url.Values{ui.FieldIdempotency: {key}, "reason": {""}})
	status(t, "no reason", empty, http.StatusUnprocessableEntity)
	if got := field(empty.page(t).form(withdraw), ui.FieldIdempotency); got != key {
		t.Errorf("no reason: got the key %q, want %q kept", got, key)
	}
	holds(t, "no reason", empty.page(t).raw, `id="grccontrol-withdraw-reason-error"`)
	if strings.Contains(empty.page(t).mainText(), "was withdrawn.") {
		t.Error("no reason: got a notice of what was done, want none")
	}
	var tag string
	one := "/v1/controls/" + control
	st.routes["POST "+one+"/sign-offs/"] = func(w http.ResponseWriter, r *http.Request) {
		tag = r.Header.Get("If-Match")
		answerOf(t, new(grcControlSignOffJSON(id)))(w, r)
	}
	done := grcControlPost(b, token, withdraw, url.Values{ui.FieldIfMatch: {`"2"`}, "reason": {"Found later"}})
	status(t, "withdrawn", done, http.StatusSeeOther)
	if got, want := done.location(), ui.GrcControlPath(control)+"?done=withdrawn"; got != want || tag != `"2"` {
		t.Errorf("withdrawn: got %q at If-Match %q, want %q at the sign-off's", got, tag, want)
	}
	retired := grcControlPost(b, token, retire, nil)
	status(t, "retired", retired, http.StatusSeeOther)
	if got, want := retired.location(), ui.GrcControlPath(control)+"?done=retired"; got != want {
		t.Errorf("retired: got %q, want %q", got, want)
	}

	st.routes["POST "+one+"/sign-offs/"] = answer(409, problemJSON(409, "grc.sign_off_withdrawn"))
	st.routes["POST "+one+":retire"] = answer(409, problemJSON(409, "grc.control_retired"))
	twice := grcControlPost(b, token, withdraw, url.Values{"reason": {"Again"}})
	status(t, "withdrawn twice", twice, http.StatusConflict)
	holds(t, "withdrawn twice", twice.page(t).mainText(), "The sign-off was not withdrawn", "The sign-off was already withdrawn.")
	gone := grcControlPost(b, token, retire, nil)
	status(t, "retired twice", gone, http.StatusConflict)
	holds(t, "retired twice", gone.page(t).mainText(), "The control was not retired", "The control is retired")
	st.routes["POST "+one+"/sign-offs/"], st.routes["POST "+one+":retire"] = accessRoleDown, accessRoleDown
	status(t, "withdraw down", grcControlPost(b, token, withdraw, url.Values{"reason": {"Again"}}), http.StatusServiceUnavailable)
	status(t, "retire down", grcControlPost(b, token, retire, nil), http.StatusServiceUnavailable)
}

// TestGrcControlMatrixStubbed: the matrix shows each control with its
// links, by what each names and whether it holds, the totals and the
// next page; its tabs and filters ask the API; a filter too long is
// refused before the API; a person who may write the library has each
// link's removal at its version; the API's refusal is said in the
// table's place; a removal taken leads to the matrix saying so, one
// refused draws it again with why.
func TestGrcControlMatrixStubbed(t *testing.T) {
	t.Parallel()
	id := newGrcControlStubIDs()
	control := id.control.String()
	st := grcControlStubs(t, id, grcControlAll...)
	_, b, token := stubStack(t, st)
	m := b.get(ui.GrcControlMatrixFor(url.Values{ui.FieldGrcControlDone: {"linked"}})).page(t)
	holds(t, "the matrix", m.mainText(), "The link was made.", "PAY-01", "payments.run.release", "Release payment runs",
		"payables.invoice.post / payments.run.release", "Rule ended", "companies[3000].approvals", "v7", "NEW-01", "No link", "Without a link")
	holds(t, "the next page", m.raw, "page=m2")
	unlink := ui.GrcControlUnlinkPath(control, id.link.String())
	if got := field(m.form(unlink), ui.FieldIfMatch); got != `"1"` {
		t.Errorf("the removal: got If-Match %q, want the link's version", got)
	}
	status(t, "filtered", b.get(ui.GrcControlMatrixFor(url.Values{ui.FieldGrcControlLinkState: {"broken"},
		ui.FieldGrcControlProcess: {"Payments"}, ui.FieldGrcControlFramework: {"ICFR"}})), http.StatusOK)
	q := grcControlLastQuery(st)
	if q.Get("link_state") != "broken" || q.Get("process") != "Payments" || q.Get("framework_reference") != "ICFR" {
		t.Errorf("the filters: got %v, want each asked of the API", q)
	}
	status(t, "too long", b.get(ui.GrcControlMatrixFor(url.Values{ui.FieldGrcControlProcess: {strings.Repeat("p", 101)}})), http.StatusBadRequest)
	holds(t, "the rule to its page", m.raw, `href="`+ui.SodRulePath(id.rule.String())+`"`)
	if got := strings.Count(m.raw, `class="erp-link erp-code" href="`+ui.SodRulesPath+"/"); got != 2 {
		t.Errorf("the rules to their pages: got %d links, want 2 (the rule not read too)", got)
	}
	filters := url.Values{ui.FieldGrcControlProcess: {"Payments"}, ui.FieldGrcControlLinkState: {"broken"}}
	filtered := b.get(ui.GrcControlMatrixFor(with(filters, ui.FieldGrcControlDone, "linked"))).page(t)
	unlinkFiltered := ui.GrcControlUnlinkFor(control, id.link.String(), filters)
	if got := field(filtered.form(unlinkFiltered), ui.FieldIfMatch); got != `"1"` {
		t.Errorf("the removal of a filtered matrix: got If-Match %q, want the link's version", got)
	}

	status(t, "unlink not an id", grcControlPost(b, token, ui.GrcControlUnlinkPath("x", "y"), nil), http.StatusNotFound)
	status(t, "unlink not a link", grcControlPost(b, token, ui.GrcControlUnlinkPath(control, "y"), nil), http.StatusNotFound)
	status(t, "unlink no ETag", grcControlPost(b, token, unlink, url.Values{ui.FieldIfMatch: {""}}), http.StatusBadRequest)
	removed := grcControlPost(b, token, unlink, url.Values{ui.FieldIfMatch: {`"1"`}})
	status(t, "removed", removed, http.StatusSeeOther)
	if got, want := removed.location(), ui.GrcControlMatrixPath+"?done=unlinked"; got != want {
		t.Errorf("removed: got %q, want %q", got, want)
	}
	removedFiltered := grcControlPost(b, token, unlinkFiltered+"&"+ui.FieldPage+"=m2", url.Values{ui.FieldIfMatch: {`"1"`}})
	if got, want := removedFiltered.location(), ui.GrcControlMatrixPath+"?done=unlinked&link_state=broken&process=Payments"; got != want {
		t.Errorf("removed from a filtered matrix: got %q, want %q", got, want)
	}
	one := "/v1/controls/" + control
	st.routes["POST "+one+"/links/"] = answer(409, problemJSON(409, "grc.control_link_removed"))
	twice := grcControlPost(b, token, unlink, nil)
	status(t, "removed twice", twice, http.StatusConflict)
	holds(t, "removed twice", twice.page(t).mainText(), "The link was not removed", "The link was already removed.")
	again := grcControlPost(b, token, unlinkFiltered, nil)
	status(t, "removed twice from a filtered matrix", again, http.StatusConflict)
	if q := grcControlLastQuery(st); q.Get("process") != "Payments" || q.Get("link_state") != "broken" {
		t.Errorf("the matrix redrawn after a refusal: got %v, want the filters it was sent from", q)
	}
	holds(t, "removed twice from a filtered matrix", again.page(t).raw, `href="/control-matrix?link_state=broken&amp;process=Payments"`)
	st.routes["POST "+one+"/links/"] = accessRoleDown
	status(t, "remove down", grcControlPost(b, token, unlink, nil), http.StatusServiceUnavailable)

	st.routes["GET /v1/me"] = answer(200, materialMeJSON(id.me, permGrcControlRead, permReadAccess, permReadConfigVersions))
	if strings.Contains(b.get(ui.GrcControlMatrixPath).page(t).raw, unlink) {
		t.Error("a reader: got a link's removal, want none")
	}
	st.routes["GET /v1/control-matrix"] = answer(403, problemJSON(403, "config.not_bootstrapped"))
	refused := b.get(ui.GrcControlMatrixPath)
	status(t, "refused", refused, http.StatusForbidden)
	holds(t, "refused", refused.page(t).mainText(), "The control matrix could not be shown", "The tenant has no configuration yet.")
	st.routes["GET /v1/control-matrix"] = accessRoleDown
	status(t, "down", b.get(ui.GrcControlMatrixPath), http.StatusServiceUnavailable)
}

// TestGrcControlLinkStubbed: a link's form offers the workspace's
// permissions and the tenant's rules, a rule typed when they cannot be
// read; the kind's own field is needed and only it sent; a form the
// screen refuses keeps its key; one the API refuses says why with a fresh
// key; a link made leads to the matrix of the control's process.
func TestGrcControlLinkStubbed(t *testing.T) {
	t.Parallel()
	id := newGrcControlStubIDs()
	control := id.control.String()
	st := grcControlStubs(t, id, grcControlAll...)
	_, b, token := stubStack(t, st)
	link := ui.GrcControlLinkPath(control)
	form := b.get(link).page(t)
	holds(t, "the form", form.raw, `value="`+id.rule.String()+`"`, `list="grccontrol-permissions"`, `<option selected value="permission">`)
	x := strings.Replace(link, control, "x", 1)
	status(t, x, b.get(x), http.StatusNotFound)
	status(t, x+" post", grcControlPost(b, token, x, nil), http.StatusNotFound)
	status(t, "no key", grcControlPost(b, token, link, url.Values{ui.FieldIdempotency: {""}}), http.StatusBadRequest)
	key := uuid.NewString()
	for name, fields := range map[string]url.Values{
		"no kind":           {"kind": {""}, "permission_code": {"a.b"}},
		"no permission":     {"kind": {"permission"}, "sod_rule_id": {id.rule.String()}},
		"a permission typo": {"kind": {"permission"}, "permission_code": {"Payments"}},
		"no rule":           {"kind": {"sod_rule"}, "permission_code": {"a.b"}},
	} {
		bad := grcControlPost(b, token, link, with(fields, ui.FieldIdempotency, key))
		status(t, name, bad, http.StatusUnprocessableEntity)
		if got := field(bad.page(t).form(link), ui.FieldIdempotency); got != key {
			t.Errorf("%s: got the key %q, want %q kept", name, got, key)
		}
	}
	var sent string
	st.routes["POST /v1/controls/"+control+"/links"] = func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		sent = string(body)
		answer(201, mustJSON(t, &grcControlLinks(id)[0]))(w, r)
	}
	for _, tc := range []struct {
		fields url.Values
		want   string
	}{
		{url.Values{"kind": {"permission"}, "permission_code": {"payments.run.release"}, "configuration_path": {"left.out"}},
			`{"kind":"permission","permission_code":"payments.run.release"}`},
		{url.Values{"kind": {"sod_rule"}, "sod_rule_id": {id.rule.String()}}, `{"kind":"sod_rule","sod_rule_id":"` + id.rule.String() + `"}`},
		{url.Values{"kind": {"configuration_path"}, "configuration_path": {"companies[3000].approvals"}},
			`{"kind":"configuration_path","configuration_path":"companies[3000].approvals"}`},
		{url.Values{"kind": {"odd"}}, `{"kind":"odd"}`},
	} {
		made := grcControlPost(b, token, link, tc.fields)
		status(t, tc.want, made, http.StatusSeeOther)
		if got, want := made.location(), ui.GrcControlMatrixPath+"?done=linked&process=Payments"; got != want {
			t.Errorf("made: got %q, want %q", got, want)
		}
		if sent != tc.want {
			t.Errorf("sent: got %s, want %s", sent, tc.want)
		}
	}
	st.routes["POST /v1/controls/"+control+"/links"] = fieldsProblem("grc.unknown_permission", "permission_code")
	st.routes["GET /v1/sod-rules"] = accessRoleDenied
	unknown := grcControlPost(b, token, link, url.Values{ui.FieldIdempotency: {key}, "kind": {"permission"}, "permission_code": {"no.such"}})
	status(t, "unknown", unknown, http.StatusUnprocessableEntity)
	holds(t, "unknown", unknown.page(t).mainText(), "The link was not made", "The ERP holds no permission of this code.")
	holds(t, "a rule typed", unknown.page(t).raw, `<input`, `name="sod_rule_id"`, "the rules could not be listed for you")
	if got := field(unknown.page(t).form(link), ui.FieldIdempotency); got == key {
		t.Error("the API's refusal: got the key kept, want a new one")
	}
	st.routes["POST /v1/controls/"+control+"/links"] = accessRoleDown
	status(t, "link down", grcControlPost(b, token, link, url.Values{"kind": {"permission"}, "permission_code": {"a.b"}}), http.StatusServiceUnavailable)
}
