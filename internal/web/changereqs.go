package web

import (
	"net/http"
	"net/url"
	"slices"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// Configuration change requests (list by status, new from the active
// version, page with its findings and simulation, edit, simulate, submit,
// withdraw, activate) and regression suites (list, new, page) (batch 123,
// lane changereqs; ADR-0009, ADR-0048, ADR-0085). The configuration drives
// posting, tax and approval limits: activateChangeRequest is x-agent:false,
// human-only, and a danger form. The stem is never config… (config*.go in
// internal/web is guarded); approval_object.go's changeRequestSummary is
// called, never copied. This file is the lane's routes, its inventory and
// the requests' list; a request's page and its actions are in
// changereqs_page.go, the new and edit forms in changereqs_form.go, a
// simulation's progress in changereqs_sim.go and the regression suites in
// changereqs_suites.go. routes.go and operations.go already call both and
// need no further change.
//
// The proposed configuration is a JSON document that passes through the
// workspace as text: it is checked to be one JSON object and sent to the
// API value by value as raw JSON (jx.Raw), never decoded into Go values,
// so no number in it is ever read as a float. Every rule of what it may
// hold is the API's, said back with the fields it names.

// The lane's permissions besides permReadConfig (operations.go): to
// propose (create, edit, simulate, submit, withdraw), to activate, to
// capture regression suites, and to read the configuration's versions (a
// new request's base).
const (
	permChangeReqPropose  = "config.change.propose"
	permChangeReqActivate = "config.change.activate"
	permChangeReqSuites   = "config.regression.manage"
	permChangeReqVersions = "config.version.read"
)

// changeReqPageSize is how many requests or suites a list shows.
const changeReqPageSize = 25

// The lane's reads, each hidden by its operation's x-permission, and the
// reads of each page.
var (
	opChangeReqGet      = Operation{ID: "getChangeRequest", HiddenBy: permReadConfig}
	opChangeReqPage     = []Operation{opMe, opChangeReqGet, opNames}
	opChangeReqVersions = Operation{ID: "listConfigVersions", HiddenBy: permChangeReqVersions}
	opChangeReqSuite    = Operation{ID: "getRegressionSuite", HiddenBy: permReadConfig}
	// opChangeReqActs are the page's actions by segment, each answered by
	// the page read again when the API refuses it.
	opChangeReqActs = map[string]Operation{
		ui.ChangeReqSimulate: {ID: "simulateChangeRequest", HiddenBy: permChangeReqPropose},
		ui.ChangeReqSubmit:   {ID: "submitChangeRequest", HiddenBy: permChangeReqPropose},
		ui.ChangeReqWithdraw: {ID: "withdrawChangeRequest", HiddenBy: permChangeReqPropose},
		ui.ChangeReqActivate: {ID: "activateChangeRequest", HiddenBy: permChangeReqActivate, HumanOnly: true},
	}
)

// changeReqRoutes routes the lane's pages; routes.go's screenRoutes calls
// it. The new forms' literal segments win over an id. The new and edit
// forms carry the whole configuration, larger than a plain form may be:
// they are multipart forms (csrfUpload).
func (s *Server) changeReqRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.ChangeRequestsPath, s.signedIn(s.changeReqList))
	route("GET "+ui.NewChangeRequestPath, s.signedIn(s.changeReqNew))
	route("POST "+ui.NewChangeRequestPath, s.signedIn(s.csrfUpload(s.changeReqCreate)))
	route("GET "+ui.ChangeRequestsPath+"/{id}", s.signedIn(s.changeReqDocument))
	route("GET "+ui.ChangeRequestsPath+"/{id}/"+ui.ChangeReqEdit, s.signedIn(s.changeReqEditForm))
	route("POST "+ui.ChangeRequestsPath+"/{id}/"+ui.ChangeReqEdit, s.signedIn(s.csrfUpload(s.changeReqUpdate)))
	for segment := range opChangeReqActs {
		route("POST "+ui.ChangeRequestsPath+"/{id}/"+segment, s.signedIn(s.csrf(s.changeReqAct(segment))))
	}
	route("GET "+ui.ChangeRequestsPath+"/{id}/"+ui.ChangeReqSimulations+"/{operation}", s.signedIn(s.changeReqSimulation))
	route("GET "+ui.RegressionSuitesPath, s.signedIn(s.changeReqSuiteList))
	route("GET "+ui.NewRegressionSuitePath, s.signedIn(s.changeReqSuiteNew))
	route("POST "+ui.NewRegressionSuitePath, s.signedIn(s.csrf(s.changeReqSuiteCreate)))
	route("GET "+ui.RegressionSuitesPath+"/{id}", s.signedIn(s.changeReqSuiteDocument))
}

// changeReqScreens are the operations each of the lane's routes calls, by
// its pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract.
var changeReqScreens = func() map[string][]Operation {
	screens := map[string][]Operation{
		"GET /change-requests":           {opMe, {ID: "listChangeRequests", HiddenBy: permReadConfig}, opNames},
		"GET /change-requests/new":       {opMe, opChangeReqVersions},
		"POST /change-requests/new":      {{ID: "createChangeRequest", HiddenBy: permChangeReqPropose}, opMe},
		"GET /change-requests/{id}":      opChangeReqPage,
		"GET /change-requests/{id}/edit": {opMe, opChangeReqGet},
		"POST /change-requests/{id}/edit": {{ID: "updateChangeRequest", HiddenBy: permChangeReqPropose}, opMe,
			opChangeReqGet},
		"GET /change-requests/{id}/simulations/{operation}": {opMe, opChangeReqGet, opOperation},
		"GET /regression-suites":                            {opMe, {ID: "listRegressionSuites", HiddenBy: permReadConfig}},
		"GET /regression-suites/new":                        {opMe},
		"POST /regression-suites/new":                       {{ID: "createRegressionSuite", HiddenBy: permChangeReqSuites}, opMe},
		"GET /regression-suites/{id}":                       {opMe, opChangeReqSuite, opNames},
	}
	for segment, op := range opChangeReqActs {
		screens["POST /change-requests/{id}/"+segment] = slices.Concat([]Operation{op}, opChangeReqPage)
	}
	return screens
}()

// The words for a change request's status and an evidence's kind, and
// the list's statuses as tabs: drafts first, then the requests on their
// way (awaiting evidence, pending approval, approved), and the ended.
var (
	changeReqStatuses = map[string]i18n.Key{"draft": i18n.ChangeReqStatusDraft, "validating": i18n.ChangeReqStatusValidating,
		"invalid": i18n.ChangeReqStatusInvalid, "awaiting_evidence": i18n.ChangeReqStatusEvidence, "pending_approval": i18n.ChangeReqStatusPending,
		"approved": i18n.ChangeReqStatusApproved, "active": i18n.ChangeReqStatusActive, "rejected": i18n.ChangeReqStatusRejected,
		"withdrawn": i18n.ChangeReqStatusWithdrawn}
	changeReqEvidenceKinds = map[string]i18n.Key{"simulation": i18n.ChangeReqKindSimulation, "regression": i18n.ChangeReqKindRegression}
	changeReqTabs          = []string{"draft", "awaiting_evidence", "pending_approval", "approved", "active", "invalid", "rejected", "withdrawn"}
)

// changeReqList is the change requests' list (listChangeRequests), the
// latest first, of one status: drafts unless the address names another.
func (s *Server) changeReqList(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	chosen := q.Get(ui.FieldStatus)
	if chosen == "" {
		chosen = changeReqTabs[0]
	}
	l := ui.ChangeReqList{Tabs: changeReqStatusTabs(chosen)}
	if m.may(permChangeReqPropose) {
		l.New = ui.NewChangeRequestPath
	}
	status := http.StatusOK
	if !slices.Contains(changeReqTabs, chosen) {
		l.Invalid, status = true, http.StatusBadRequest
	} else {
		params := gen.ListChangeRequestsParams{Status: gen.NewOptString(chosen), PageSize: gen.NewOptInt32(changeReqPageSize),
			OrderBy: gen.NewOptString("created_at desc")}
		setString(&params.PageToken, q.Get(ui.FieldPage))
		res, err := s.API.ListChangeRequests(ctx, params)
		page, ok := res.(*gen.ChangeRequestPage)
		if !ok {
			prob, show := s.refusal(w, r, p, "listChangeRequests", res, err)
			if !show {
				return
			}
			l.Refusal, status = explainIn(i18n.ChangeReqProblems, i18n.ChangeReqListRefused, prob, m), int(prob.Status)
		} else {
			l.Rows, l.More = s.changeReqRows(r, p, page.Items), nextList(ui.ChangeRequestsFor, q, page.NextPageToken)
		}
	}
	s.render(w, r, status, ui.ChangeRequests(s.page(i18n.ChangeReqTitle, ui.ChangeRequestsPath, p, m), l))
}

// changeReqStatusTabs are the list's statuses, each a tab.
func changeReqStatusTabs(chosen string) []ui.StatusTab {
	tabs := make([]ui.StatusTab, 0, len(changeReqTabs))
	for _, st := range changeReqTabs {
		tabs = append(tabs, ui.StatusTab{Label: changeReqStatuses[st], Path: ui.ChangeRequestsFor(url.Values{ui.FieldStatus: {st}}), Current: st == chosen})
	}
	return tabs
}

// changeReqRows are a page of change requests, each author by name.
func (s *Server) changeReqRows(r *http.Request, p *person, items []gen.ChangeRequest) []ui.ChangeReqRow {
	ids := make([]uuid.UUID, 0, len(items))
	for _, c := range items {
		ids = append(ids, c.AuthorID)
	}
	names := s.names(r.Context(), p, ids)
	out := make([]ui.ChangeReqRow, 0, len(items))
	for _, c := range items {
		out = append(out, ui.ChangeReqRow{Path: ui.ChangeRequestPath(c.ID.String()), Number: c.Number, Title: c.Title, Author: names[c.AuthorID],
			Base: c.BaseVersion, Tier: c.Tier, Status: labelOf(changeReqStatuses, c.Status), State: c.Status, Created: c.CreatedAt})
	}
	return out
}
