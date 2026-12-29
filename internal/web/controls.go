package web

import (
	"net/http"
	"net/url"
	"slices"
	"time"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The control library (list, new, a control's page with its tests and
// sign-offs, edit, retire), its tests and its owners' sign-offs (record,
// sign off, withdraw) and the control matrix with the links of each
// control to what enforces it (link, remove) (batch 135, lane controls;
// ADR-0078 §2-§3, §7-§8, §14; ADR-0085). Its names begin with GrcControl:
// Control is the materials' field. This file is the lane's routes, its
// inventory and the library's list; a control's page is in
// controls_page.go, its forms in controls_form.go, the tests' and
// sign-offs' in controls_record.go and the matrix's in controls_links.go.
//
// What a person may see or do is the API's to decide: a write is hidden
// from a person without its operation's x-permission and its form drawn
// for them as a page that says so (403, nothing else read); whatever the
// API refuses (a sign-off by anyone but the owner, a period not yet
// started, a test dated tomorrow, a link to a permission not in the
// catalog) is said in its words and code, never pre-empted. A test and a
// sign-off and its withdrawal are x-agent:false: human-only.

// The lane's permissions (TestAdminPermissions holds each to the
// contract): reading and writing the library, testing a control and
// signing one off, which grc.control.write neither gives nor needs
// (product owner 2026-12-01, T98e).
const (
	permGrcControlRead    = "grc.control.read"
	permGrcControlWrite   = "grc.control.write"
	permGrcControlTest    = "grc.control.test"
	permGrcControlSignOff = "grc.control.sign_off"
)

// grcControlPageSize is how many controls a list or the matrix shows,
// and how many tests and sign-offs a control's page shows at a time.
const grcControlPageSize = 25

// The lane's reads and writes, each hidden by its operation's
// x-permission; the tests' and sign-offs' are human-only.
var (
	opGrcControl         = Operation{ID: "getControl", HiddenBy: permGrcControlRead}
	opGrcControlTests    = Operation{ID: "listControlTests", HiddenBy: permGrcControlRead}
	opGrcControlSignOffs = Operation{ID: "listControlSignOffs", HiddenBy: permGrcControlRead}
	opGrcControlMatrix   = Operation{ID: "getControlMatrix", HiddenBy: permGrcControlRead}
	opGrcControlPeople   = Operation{ID: "listPrincipals", HiddenBy: permReadAccess}
	opGrcControlRules    = Operation{ID: "listSodRules", HiddenBy: permReadAccess}
	opGrcControlPage     = []Operation{opMe, opGrcControl, opGrcControlTests, opGrcControlSignOffs}
	opGrcControlEdit     = []Operation{opMe, opGrcControl, opGrcControlPeople, opNames}
	opGrcControlOne      = []Operation{opMe, opGrcControl}
	opGrcControlLinkForm = []Operation{opMe, opGrcControl, opGrcControlRules}
	opGrcControlMatrixed = []Operation{opMe, opGrcControlMatrix}
	grcControlWrite      = func(id string) Operation { return Operation{ID: id, HiddenBy: permGrcControlWrite} }
	grcControlTested     = Operation{ID: "createControlTest", HiddenBy: permGrcControlTest, HumanOnly: true}
	grcControlSigned     = func(id string) Operation { return Operation{ID: id, HiddenBy: permGrcControlSignOff, HumanOnly: true} }
)

// controlRoutes routes the lane's pages; routes.go's screenRoutes calls
// it. A literal segment (new) wins over an id.
func (s *Server) controlRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.GrcControlsPath, s.signedIn(s.grcControlList))
	route("GET "+ui.NewGrcControlPath, s.signedIn(s.grcControlNew))
	route("POST "+ui.NewGrcControlPath, s.signedIn(s.csrf(s.grcControlCreate)))
	route("GET "+ui.GrcControlsPath+"/{id}", s.signedIn(s.grcControlDocument))
	route("GET "+ui.GrcControlsPath+"/{id}/edit", s.signedIn(s.grcControlEdit))
	route("POST "+ui.GrcControlsPath+"/{id}/edit", s.signedIn(s.csrf(s.grcControlUpdate)))
	route("POST "+ui.GrcControlsPath+"/{id}/retire", s.signedIn(s.csrf(s.grcControlRetire)))
	route("GET "+ui.GrcControlsPath+"/{id}/tests/new", s.signedIn(s.grcControlTestNew))
	route("POST "+ui.GrcControlsPath+"/{id}/tests/new", s.signedIn(s.csrf(s.grcControlTestSend)))
	route("GET "+ui.GrcControlsPath+"/{id}/sign-offs/new", s.signedIn(s.grcControlSignOffNew))
	route("POST "+ui.GrcControlsPath+"/{id}/sign-offs/new", s.signedIn(s.csrf(s.grcControlSignOffSend)))
	route("POST "+ui.GrcControlsPath+"/{id}/sign-offs/{signoff}/withdraw", s.signedIn(s.csrf(s.grcControlWithdraw)))
	route("GET "+ui.GrcControlsPath+"/{id}/links/new", s.signedIn(s.grcControlLinkNew))
	route("POST "+ui.GrcControlsPath+"/{id}/links/new", s.signedIn(s.csrf(s.grcControlLinkSend)))
	route("POST "+ui.GrcControlsPath+"/{id}/links/{link}/remove", s.signedIn(s.csrf(s.grcControlUnlink)))
	route("GET "+ui.GrcControlMatrixPath, s.signedIn(s.grcControlMatrix))
}

// grcControlScreens are the operations each of the lane's routes calls,
// by its pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract.
var grcControlScreens = map[string][]Operation{
	"GET /controls":                                    {opMe, {ID: "listControls", HiddenBy: permGrcControlRead}},
	"GET /controls/new":                                {opMe, opGrcControlPeople, opNames},
	"POST /controls/new":                               {grcControlWrite("createControl"), opMe, opGrcControlPeople, opNames},
	"GET /controls/{id}":                               opGrcControlPage,
	"GET /controls/{id}/edit":                          opGrcControlEdit,
	"POST /controls/{id}/edit":                         slices.Concat([]Operation{grcControlWrite("updateControl")}, opGrcControlEdit),
	"POST /controls/{id}/retire":                       slices.Concat([]Operation{grcControlWrite("retireControl")}, opGrcControlPage),
	"GET /controls/{id}/tests/new":                     opGrcControlOne,
	"POST /controls/{id}/tests/new":                    slices.Concat([]Operation{grcControlTested}, opGrcControlOne),
	"GET /controls/{id}/sign-offs/new":                 opGrcControlOne,
	"POST /controls/{id}/sign-offs/new":                slices.Concat([]Operation{grcControlSigned("createControlSignOff")}, opGrcControlOne),
	"POST /controls/{id}/sign-offs/{signoff}/withdraw": slices.Concat([]Operation{grcControlSigned("withdrawControlSignOff")}, opGrcControlPage),
	"GET /controls/{id}/links/new":                     opGrcControlLinkForm,
	"POST /controls/{id}/links/new":                    slices.Concat([]Operation{grcControlWrite("createControlLink"), opPickList}, opGrcControlLinkForm),
	"POST /controls/{id}/links/{link}/remove":          slices.Concat([]Operation{grcControlWrite("removeControlLink")}, opGrcControlMatrixed),
	"GET /control-matrix":                              opGrcControlMatrixed,
}

// grcControlLabels are the words of the values of one of the contract's
// open enumerations, by value.
func grcControlLabels(choices ...[]ui.GrcControlChoice) map[string]i18n.Key {
	out := map[string]i18n.Key{}
	for _, cs := range choices {
		for _, c := range cs {
			out[c.Value] = c.Label
		}
	}
	return out
}

// The words of the lane's open enumerations: a control's status,
// frequency and nature, a test's result, a sign-off's conclusion and
// status, a link's kind, the state of a control's links and why a link
// does not hold.
var (
	grcControlStatuses    = map[string]i18n.Key{"active": i18n.GrcControlActive, "retired": i18n.GrcControlRetiredStatus}
	grcControlFrequencies = grcControlLabels(ui.GrcControlFrequencies)
	grcControlNatures     = grcControlLabels(ui.GrcControlNatures)
	grcControlResults     = grcControlLabels(ui.GrcControlResults)
	grcControlConclusions = grcControlLabels(ui.GrcControlConclusions)
	grcControlKinds       = grcControlLabels(ui.GrcControlKinds)
	grcControlSignOffs    = map[string]i18n.Key{"signed": i18n.GrcControlSigned, "withdrawn": i18n.GrcControlWithdrawnStatus}
	grcControlStates      = map[string]i18n.Key{"holding": i18n.GrcControlStateHolding, "broken": i18n.GrcControlStateBroken,
		"none": i18n.GrcControlStateNone}
	grcControlBroken = map[string]i18n.Key{"permission_not_in_catalog": i18n.GrcControlBrokenPermission,
		"sod_rule_not_started": i18n.GrcControlBrokenNotStarted, "sod_rule_ended": i18n.GrcControlBrokenEnded,
		"configuration_path_without_value": i18n.GrcControlBrokenPath}
)

// grcControlTabs are the library's views: the active controls first,
// then those whose owner has not signed them off for their current
// period, those whose last test failed, the retired and all.
var grcControlTabs = []accessRoleTab{{"", i18n.GrcControlActive}, {ui.GrcControlUnsigned, i18n.GrcControlTabUnsigned},
	{ui.GrcControlFailed, i18n.GrcControlTabFailed}, {ui.GrcControlRetired, i18n.GrcControlRetiredStatus}, {ui.GrcControlAll, i18n.GrcControlTabAll}}

// grcControlToday is the API's day today, the UTC day: a test's date is
// the database's date today or earlier.
func (s *Server) grcControlToday() time.Time {
	y, mo, d := s.now().UTC().Date()
	return time.Date(y, mo, d, 0, 0, 0, 0, time.UTC)
}

// grcControlList is the control library (listControls), by code, in the
// view the address asks for: the active controls unless another.
func (s *Server) grcControlList(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	q := r.URL.Query()
	l := ui.GrcControlList{Tabs: accessRoleStatusTabs(ui.GrcControlsFor, q, grcControlTabs)}
	if m.may(permGrcControlWrite) {
		l.New = ui.NewGrcControlPath
	}
	if m.may(permReadAccess) && m.may(permReadConfigVersions) {
		l.Matrix = ui.GrcControlMatrixPath
	}
	status := http.StatusOK
	params, valid := grcControlParams(q)
	if !valid {
		l.Invalid, status = true, http.StatusBadRequest
	} else {
		res, err := s.API.ListControls(r.Context(), params)
		page, ok := res.(*gen.ControlPage)
		if !ok {
			prob, show := s.refusal(w, r, p, "listControls", res, err)
			if !show {
				return
			}
			l.Refusal, status = explainIn(i18n.GrcControlProblems, i18n.GrcControlRefused, prob, m), int(prob.Status)
		} else {
			l.Rows, l.More = grcControlRows(page.Items), nextList(ui.GrcControlsFor, q, page.NextPageToken)
		}
	}
	s.render(w, r, status, ui.GrcControls(s.page(i18n.GrcControlTitle, ui.GrcControlsPath, p, m), l))
}

// grcControlParams are the API's filters the view asks for, by code, and
// whether the view is one of the list's.
func grcControlParams(q url.Values) (gen.ListControlsParams, bool) {
	params := gen.ListControlsParams{PageSize: gen.NewOptInt32(grcControlPageSize), OrderBy: gen.NewOptString("code")}
	setString(&params.PageToken, q.Get(ui.FieldPage))
	switch q.Get(ui.FieldStatus) {
	case "":
		params.Status = gen.NewOptString("active")
	case ui.GrcControlUnsigned:
		params.Status, params.CurrentPeriodSignedOff = gen.NewOptString("active"), gen.NewOptBool(false)
	case ui.GrcControlFailed:
		params.Status, params.LastResult = gen.NewOptString("active"), gen.NewOptString("failed")
	case ui.GrcControlRetired:
		params.Status = gen.NewOptString("retired")
	case ui.GrcControlAll:
	default:
		return params, false
	}
	return params, true
}

// grcControlRows are a page of controls as the list shows them.
func grcControlRows(items []gen.Control) []ui.GrcControlRow {
	out := make([]ui.GrcControlRow, 0, len(items))
	for _, c := range items {
		row := ui.GrcControlRow{Path: ui.GrcControlPath(c.ID.String()), Code: c.Code, Objective: c.Objective, Process: c.Process,
			Owner: ui.Name{Text: c.OwnerName}, Frequency: labelOf(grcControlFrequencies, c.Frequency), Period: c.CurrentPeriod,
			SignedOff: c.CurrentPeriodSignedOff, Status: labelOf(grcControlStatuses, c.Status), State: c.Status}
		if t, ok := c.LastTest.Get(); ok {
			last := grcControlTestRow(t)
			row.Last = &last
		}
		out = append(out, row)
	}
	return out
}

// grcControlTestRow is a test as the pages show it.
func grcControlTestRow(t gen.ControlTest) ui.GrcControlTestRow {
	return ui.GrcControlTestRow{On: t.TestedOn, Result: labelOf(grcControlResults, t.Result), State: t.Result, Note: t.Note,
		By: ui.Name{Text: t.TestedByName}}
}
