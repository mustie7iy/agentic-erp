package ui

import (
	"net/url"
	"strings"
	"testing"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// centerComponents are the lane centers's screens and their parts, with the
// variants their branches need: components() takes them in, so
// TestComponentsRender runs every write's error path.
func centerComponents() map[string]templ.Component {
	r := refusal()
	return map[string]templ.Component{
		"CostCenters":              CostCenters(signedIn(), centerListOf(true)),
		"centers plain":            centersPage(centerListOf(false)),
		"centers invalid":          centersPage(CenterList{Invalid: true}),
		"centers refused":          centersPage(CenterList{Refusal: &r}),
		"CostCenter":               CostCenter(signedIn(), centerPageOf(true)),
		"center plain":             centerDocumentPage(centerPageOf(false)),
		"center refused lists":     centerDocumentPage(CenterPage{PathsError: &r, ChangesError: &r}),
		"NewCostCenter":            NewCostCenter(signedIn(), centerFormOf(true)),
		"center form plain":        centerFormPage(centerFormOf(false)),
		"center form barred":       centerFormPage(CenterForm{Barred: true}),
		"center form no company":   centerFormPage(CenterForm{NoCompany: true, Refusal: &r}),
		"center form choice":       centerFormPage(CenterForm{Companies: []Option{{Value: "c1", Text: "Acme"}}}),
		"CostCenterRequest":        CostCenterRequest(signedIn(), centerRequestOf(CenterLock, true)),
		"center request barred":    centerRequestPage(CenterRequestForm{Verb: CenterMove, Barred: true}),
		"center request edit":      centerRequestPage(centerRequestOf(CenterEdit, false)),
		"center request redate":    centerRequestPage(centerRequestOf(CenterRedate, true)),
		"center request move":      centerRequestPage(centerRequestOf(CenterMove, true)),
		"center request move bare": centerRequestPage(centerRequestOf(CenterMove, false)),
	}
}

// centerListOf is the list: two rows (one active with a change waiting,
// one pending with no validity yet) with a next page, the companies and
// the way to a new one, or one row alone.
func centerListOf(full bool) CenterList {
	row := CenterRow{Path: "/cost-centers/1", Code: "1000", Name: "Administration", Company: "Acme GmbH", Responsible: "Jane Doe",
		Status: Label{Key: i18n.CenterStatusActive}, State: "active", From: day}
	if !full {
		return CenterList{Rows: []CenterRow{row}}
	}
	waiting, pending := row, CenterRow{Path: "/cost-centers/2", Code: "2000", Name: "Sales", Status: Label{Raw: "archived"}, State: "archived"}
	waiting.Pending = true
	return CenterList{Companies: []Option{{Value: "c1", Text: "Acme GmbH", Selected: true}}, Code: "1000", Rows: []CenterRow{waiting, pending},
		More: "/cost-centers?page=t", New: "/cost-centers/new?legal_entity_id=c1", Tabs: []StatusTab{{Label: i18n.CenterStatusActive, Path: "/cost-centers",
			Current: true}}}
}

// centerPageOf is a cost center: active with a change waiting, its
// periods, paths, changes and requests, or bare.
func centerPageOf(full bool) CenterPage {
	cp := CenterPage{Code: "1000", Name: "Administration", Responsible: "Jane Doe", Status: Label{Key: i18n.CenterStatusActive}, State: "active", From: day,
		Requests: CenterRequests{Why: i18n.CenterNotYours}}
	if !full {
		return cp
	}
	r := refusal()
	cp.Description, cp.Company, cp.Done, cp.Refusal, cp.Audit = "Head office", "Acme GmbH", i18n.CenterDoneRequested, &r, "/audit?object=1"
	cp.Periods = []CenterPeriod{{From: day, To: day, Category: "ADMIN", Profit: "PC1", LockCost: true}, {From: day, Category: "SALES"}}
	cp.Paths = []CenterHierarchyPath{{Hierarchy: "STANDARD", Path: "/hierarchies/h1", Standard: true, Nodes: []string{"STANDARD", "ADMIN"}},
		{Hierarchy: "REGIONS", Nodes: []string{"REGIONS"}}}
	cp.PathsMore, cp.ChangesMore = "/cost-centers/1?paths_page=t", "/cost-centers/1?changes_page=t"
	cp.Pending = &CenterChange{Path: "/center-changes/c2", Approval: "/approvals/w2"}
	cp.Changes = []CenterChange{{Path: "/center-changes/c2", Approval: "/approvals/w2", Kind: Label{Key: i18n.CenterKindLock},
		Status: Label{Key: i18n.CenterStatusPending}, State: "pending", At: day, Reason: "Wound down"},
		{Path: "/center-changes/c1", Kind: Label{Raw: "node_move"}, Status: Label{Key: i18n.CenterStatusApplied}, State: "applied", At: day, Applied: day,
			Reason: "New"}}
	cp.Requests = CenterRequests{Edit: "/cost-centers/1/edit", Redate: "/cost-centers/1/redate", Lock: "/cost-centers/1/lock",
		Move: "/cost-centers/1/move"}
	return cp
}

// centerFormOf is the form of a company: holding errors and a refusal,
// or fresh.
func centerFormOf(full bool) CenterForm {
	f := CenterForm{CSRF: "c", Key: "k", Company: "c1", CompanyName: "Acme GmbH", Values: map[string]string{}}
	if !full {
		return f
	}
	r := refusal()
	f.Refusal, f.Profits = &r, []Option{{Value: "p1", Text: "PC1 PC 1", Selected: true}}
	f.Nodes = []Option{{Value: "n1", Text: "STANDARD Standard"}}
	f.Values = map[string]string{FieldCenterCode: "1000", FieldCenterName: "Admin", FieldCenterCategory: "x"}
	f.Errors = map[string]i18n.Key{FieldCenterCategory: i18n.SupplierFieldInvalid, FieldCenterReason: i18n.SupplierFieldNeeded}
	return f
}

// centerRequestOf is the form verb of a cost center: holding errors, a
// refusal and choices, or fresh.
func centerRequestOf(verb string, full bool) CenterRequestForm {
	f := CenterRequestForm{Verb: verb, ID: "1", Code: "1000", Name: "Administration", CSRF: "c", ETag: `"3"`, Key: "k", Values: map[string]string{}}
	if !full {
		return f
	}
	r := refusal()
	f.Refusal, f.Profits = &r, []Option{{Value: "p1", Text: "PC1 PC 1"}}
	f.Values = map[string]string{FieldCenterLockCost: CenterSet, FieldProfitCenter: CenterNoProfit, FieldCenterOpenEnd: "true"}
	f.Errors = map[string]i18n.Key{FieldCenterFrom: i18n.CenterRedateNothing, FieldCenterLockCost: i18n.CenterLockNothing}
	return f
}

// TestCenterForms: each form posts what its operation needs: the CSRF
// token first, a request's If-Match and its own idempotency key, the
// company a new center is of, and the fields the person fills; a lock's
// button is the dangerous kind.
func TestCenterForms(t *testing.T) {
	const sent = "csrf_token if_match idempotency_key"
	for name, tc := range map[string]struct {
		form           templ.Component
		fields, button string
		danger         bool
	}{
		"new": {centerFormPage(centerFormOf(false)), "csrf_token idempotency_key legal_entity_id code name responsible description category " +
			"profit_center_id valid_from valid_to standard_node_id reason", "center-save", false},
		"edit":   {centerRequestPage(centerRequestOf(CenterEdit, false)), sent + " name responsible description", "center-request-save", false},
		"redate": {centerRequestPage(centerRequestOf(CenterRedate, false)), sent + " valid_from valid_to open_ended reason", "center-request-save", false},
		"lock": {centerRequestPage(centerRequestOf(CenterLock, false)),
			sent + " valid_from valid_to lock_actual_cost lock_actual_revenue lock_plan reason", "center-request-save", true},
		"move": {centerRequestPage(centerRequestOf(CenterMove, false)), sent + " valid_from profit_center_id category reason", "center-request-save", false},
	} {
		t.Run(name, func(t *testing.T) {
			form := find(parse(t, locale(t), tc.form), "form")
			if got, _ := attr(form, "method"); got != "post" {
				t.Errorf("method: got %q, want post", got)
			}
			names, values := formFields(form)
			if got := strings.Join(names, " "); got != tc.fields {
				t.Errorf("fields: got %q, want %q", got, tc.fields)
			}
			if values[CSRFField] != "c" || values[FieldIdempotency] != "k" {
				t.Errorf("hidden fields: got %v, want the token and the key", values)
			}
			if got, has := values[FieldIfMatch]; has && got != `"3"` {
				t.Errorf("If-Match: got %q, want the version read", got)
			}
			button := find(form, "button")
			if got, _ := attr(button, "id"); got != tc.button {
				t.Errorf("button: got id %q, want %q", got, tc.button)
			}
			if got, _ := attr(button, "class"); strings.Contains(got, "erp-btn--danger") != tc.danger {
				t.Errorf("button: got class %q, want the dangerous kind %v", got, tc.danger)
			}
		})
	}
}

// TestCenterPageShows: a cost center's page says the change that waits
// for approval on top with the ways to it and to its approval request,
// offers its requests, shows its periods' profit centers and locks, its
// hierarchies and its changes, the waiting one first; a bare page offers
// no request and says why.
func TestCenterPageShows(t *testing.T) {
	got := markup(t, centerDocumentPage(centerPageOf(true)))
	for _, want := range []string{`id="center-pending"`, "A change waits for approval", `href="/center-changes/c2"`, `href="/approvals/w2"`,
		`href="/cost-centers/1/edit"`, `href="/cost-centers/1/redate"`, `href="/cost-centers/1/lock"`, `href="/cost-centers/1/move"`,
		`href="/hierarchies/h1"`, "STANDARD / ADMIN", "PC1", "Locked", "node_move", `href="/cost-centers/1?paths_page=t"`,
		`href="/cost-centers/1?changes_page=t"`, "Your request was sent for approval."} {
		if !strings.Contains(got, want) {
			t.Errorf("the cost center's page: got no %q in %s", want, got)
		}
	}
	if strings.Index(got, "Wound down") > strings.Index(got, ">New<") {
		t.Errorf("changes: got the waiting change after the applied one in %s", got)
	}
	plain := markup(t, centerDocumentPage(centerPageOf(false)))
	if strings.Contains(plain, `href="/cost-centers/1/`) || !strings.Contains(plain, "ledger.cost_center.change") {
		t.Errorf("a reader's cost center: got %s", plain)
	}
}

// TestCenterListShows: the list marks a cost center whose change waits,
// says a pending one has no validity yet and an active one is open-ended,
// and keeps the status in its filters.
func TestCenterListShows(t *testing.T) {
	got := markup(t, centersPage(centerListOf(true)))
	for _, want := range []string{"Change waiting", "Open-ended", "archived", `href="/cost-centers/new?legal_entity_id=c1"`, `name="status"`} {
		if !strings.Contains(got, want) {
			t.Errorf("the list: got no %q in %s", want, got)
		}
	}
}

// TestCenterFormShows: the form names its company, offers its profit
// centers and the standard hierarchy's nodes, says what is wrong first;
// without a company it asks for one with a GET form.
func TestCenterFormShows(t *testing.T) {
	got := markup(t, centerFormPage(centerFormOf(true)))
	for _, want := range []string{"Acme GmbH", `id="center-errors"`, `href="#center-category"`, `href="#center-reason"`, `<option selected value="p1">`,
		`value="n1"`, `href="/cost-centers/new"`} {
		if !strings.Contains(got, want) {
			t.Errorf("the form: got no %q in %s", want, got)
		}
	}
	choice := find(parse(t, locale(t), centerFormPage(CenterForm{Companies: []Option{{Value: "c1", Text: "Acme"}}})), "form")
	if got, _ := attr(choice, "method"); got != "get" {
		t.Errorf("the choice of a company: method %q, want get", got)
	}
	moved := markup(t, centerRequestPage(centerRequestOf(CenterMove, true)))
	if !strings.Contains(moved, `<option selected value="none">`) {
		t.Errorf("a move to no profit center: got %s", moved)
	}
}

// TestCenterPaths: a cost center's forms and the list filtered are their
// addresses, empty filters left out.
func TestCenterPaths(t *testing.T) {
	for got, want := range map[string]string{
		CostCenterRequestPath("1", CenterLock):                                    "/cost-centers/1/lock",
		CostCenterEditPath("1"):                                                   "/cost-centers/1/edit",
		CostCentersFor(url.Values{FieldCenterCode: {"1000"}, FieldCompany: {""}}): "/cost-centers?code=1000",
		NewCostCenterFor(""):                                                      "/cost-centers/new",
	} {
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}
