package web

import (
	"maps"
	"net/http"
	"net/url"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// Clearings and recurring entries: the clearings, a new clearing of open items, and the entry templates (batch 117, lane clearing; ADR-0052 §2, ADR-0085). This file is
// the lane's: its routes, its inventory, the clearings' list and a
// clearing's page. The form that clears open items is in
// clearings_form.go, the entry templates in clearings_templates.go.
// routes.go and operations.go already call both and need no further
// change.

// clearingRoutes routes the lane's pages; routes.go's screenRoutes calls it.
func (s *Server) clearingRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.ClearingsPath, s.signedIn(s.clearingList))
	route("GET "+ui.NewClearingPath, s.signedIn(s.newClearing))
	route("POST "+ui.NewClearingPath, s.signedIn(s.csrf(s.createClearing)))
	route("GET "+ui.ClearingsPath+"/{id}", s.signedIn(s.clearingDoc))
	route("GET "+ui.TemplatesPath, s.signedIn(s.templateList))
	route("GET "+ui.TemplatesPath+"/{id}", s.signedIn(s.templateDoc))
	route("POST "+ui.TemplatesPath+"/{id}/"+ui.TemplatePark, s.signedIn(s.csrf(s.templatePark)))
	route("POST "+ui.TemplatesPath+"/{id}/"+ui.TemplateRetire, s.signedIn(s.csrf(s.templateRetire)))
	route("POST "+ui.TemplatesPath+"/{id}/"+ui.TemplateChange, s.signedIn(s.csrf(s.changeTemplate)))
	route("POST "+ui.NewEntryTemplatePath, s.signedIn(s.csrf(s.saveAsTemplate)))
}

// permPostClearings is createClearing's x-permission: the list offers a
// new clearing by it (advisory, ADR-0052 §7).
const permPostClearings = "ledger.clearing.post"

// The lane's reads, a page's at most six (ADR-0052 §10): the lists name
// their companies and people; the form lists a company's open items by a
// reconciliation account of its chart and a partner looked up by number
// or, without one, the page's partners by their ids, never both, dated
// the company's today; a template's page names its lines' accounts and
// partners.
var (
	opClearings    = []Operation{opMe, opCompanies, {ID: "listClearings", HiddenBy: permReadEntries}, opNames}
	opClearing     = []Operation{opMe, {ID: "getClearing", HiddenBy: permReadEntries}, opCompanies, opNames}
	opClearingForm = []Operation{opMe, opCompanies, opToday, opAccounts, opSupplier, opListItems, opPickLists}
	opTemplates    = []Operation{opMe, opCompanies, {ID: "listEntryTemplates", HiddenBy: permReadEntries}, opNames}
	opTemplate     = []Operation{opMe, {ID: "getEntryTemplate", HiddenBy: permReadEntries}, opCompanies, opAccounts, opSupplier, opNames}
)

// clearingScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract.
var clearingScreens = map[string][]Operation{
	"GET /clearings":      opClearings,
	"GET /clearings/new":  opClearingForm,
	"POST /clearings/new": append([]Operation{{ID: "createClearing", HiddenBy: permPostClearings}}, opClearingForm...),
	"GET /clearings/{id}": opClearing,
	"GET /templates":      opTemplates,
	"GET /templates/{id}": opTemplate,
	"POST /templates/{id}/park": append([]Operation{{ID: "parkFromEntryTemplate", HiddenBy: permParkEntries}},
		opTemplate...),
	"POST /templates/{id}/retire": append([]Operation{{ID: "retireEntryTemplate", HiddenBy: permParkEntries}},
		opTemplate...),
	"POST /templates/{id}/change": append([]Operation{{ID: "updateEntryTemplate", HiddenBy: permParkEntries}},
		opTemplate...),
	"POST /journal/new/template": append(append([]Operation{{ID: "createEntryTemplate", HiddenBy: permParkEntries}}, opEntryForm...), opLookups...),
}

// clearingPageSize is how many clearings, and how many templates, a list
// page shows.
const clearingPageSize = 25

// clearingProblems are the lane's own messages before the manual
// entries': a template parks an entry as the entry form does, and is
// refused for the same reasons.
var clearingProblems = func() map[string]i18n.Key {
	out := maps.Clone(i18n.EntryProblems)
	maps.Copy(out, i18n.ClearingProblems)
	return out
}()

// clearingDone is the notice of what was just done to a clearing.
var clearingDone = map[string]i18n.Key{"cleared": i18n.ClearingDoneCleared}

// clearingPath is a clearing's page.
func clearingPath(id uuid.UUID) string { return ui.ClearingsPath + "/" + id.String() }

// companyAndPage are a list's company and page as its address names them:
// the company unset for every company; valid is false when it is no id.
func companyAndPage(q url.Values) (company gen.OptUUID, token gen.OptString, valid bool) {
	company, valid = idParam(q.Get(ui.FieldCompany))
	if v := q.Get(ui.FieldPage); v != "" {
		token = gen.NewOptString(v)
	}
	return company, token, valid
}

// clearingList is the clearings' list: a company's, or every company's
// the person may see, the latest first.
func (s *Server) clearingList(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	companies := s.companies(ctx, m)
	l := ui.ClearingList{Companies: companyOptions(companies, q.Get(ui.FieldCompany))}
	if mayLedgerReports(m) {
		l.OpenItems = ui.OpenItemsPath
	}
	if m.may(permPostClearings) {
		l.New = ui.NewClearingFor(url.Values{ui.FieldCompany: {q.Get(ui.FieldCompany)}})
	}
	params := gen.ListClearingsParams{PageSize: gen.NewOptInt32(clearingPageSize), OrderBy: gen.NewOptString("clearing_date desc")}
	status, valid := http.StatusOK, false
	if params.LegalEntityID, params.PageToken, valid = companyAndPage(q); !valid {
		l.Invalid, status = true, http.StatusBadRequest
	} else {
		res, err := s.API.ListClearings(ctx, params)
		page, ok := readList[gen.ClearingPage](s, w, r, p, m, "listClearings", res, err, i18n.ClearingRefusedTitle, &l.Refusal, &status)
		if !ok {
			return
		}
		if page != nil {
			l.Rows = s.clearingRows(r, p, page.Items, companies)
			l.More = nextList(ui.ClearingsFor, q, page.NextPageToken)
		}
	}
	s.render(w, r, status, ui.Clearings(s.page(i18n.ClearingTitle, ui.ClearingsPath, p, m), l))
}

// readList is a list's page as the API answered it, or nil with its
// refusal explained in the lane's words and its status; ok is false when
// the answer is already written (apiFailed).
func readList[P any](s *Server, w http.ResponseWriter, r *http.Request, p *person, m me, operation string, res any, err error, title i18n.Key,
	refused **ui.Refusal, status *int) (*P, bool) {
	if page, isPage := res.(*P); isPage {
		return page, true
	}
	prob, show := s.refusal(w, r, p, operation, res, err)
	if !show {
		return nil, false
	}
	*refused, *status = explainIn(clearingProblems, title, prob, m), int(prob.Status)
	return nil, true
}

// nextList is the list's next page's path, "" on the last page.
func nextList(list func(url.Values) string, q url.Values, token gen.OptString) string {
	next := token.Or("")
	if next == "" {
		return ""
	}
	return list(with(q, ui.FieldPage, next))
}

// clearingRows are a page of clearings, each with its company and who
// cleared it by name.
func (s *Server) clearingRows(r *http.Request, p *person, items []gen.Clearing, companies map[uuid.UUID]string) []ui.ClearingRow {
	ids := make([]uuid.UUID, 0, len(items))
	for _, c := range items {
		ids = append(ids, c.CreatedBy)
	}
	names := s.names(r.Context(), p, ids)
	out := make([]ui.ClearingRow, 0, len(items))
	for _, c := range items {
		out = append(out, ui.ClearingRow{Path: clearingPath(c.ID), Date: c.ClearingDate, Company: companies[c.LegalEntityID], Items: len(c.Items),
			By: names[c.CreatedBy], Reset: c.ResetAt.Set})
	}
	return out
}

// docRefused answers a document's first read that the API refused: not
// found, or the refusal on a page of its own, under the list's row of the
// navigation, with the way back to the list.
func (s *Server) docRefused(w http.ResponseWriter, r *http.Request, p *person, m me, operation string, res any, err error, list string,
	title, heading, backText i18n.Key) {
	s.unreadIn(w, r, p, m, clearingProblems, docRead{op: operation, list: list, title: title, heading: heading, back: backText}, res, err)
}

// clearingDoc is a clearing's page: its facts, the entry it posted and
// the lines it cleared, each linked to its entry.
func (s *Server) clearingDoc(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx := r.Context()
	res, err := s.API.GetClearing(ctx, gen.GetClearingParams{ID: id})
	got, ok := res.(*gen.GetClearingOKHeaders)
	if !ok {
		s.docRefused(w, r, p, m, "getClearing", res, err, ui.ClearingsPath, i18n.ClearingDocTitle, i18n.ClearingDocRefusedTitle, i18n.ClearingBack)
		return
	}
	c := got.Response
	ids := []uuid.UUID{c.CreatedBy}
	if by, ok := c.ResetBy.Get(); ok {
		ids = append(ids, by)
	}
	names := s.names(ctx, p, ids)
	cp := ui.ClearingPage{Date: c.ClearingDate, Company: s.companies(ctx, m)[c.LegalEntityID], Entry: entryPath(c.ClearingEntryID),
		By: names[c.CreatedBy], At: c.CreatedAt, Done: clearingDone[r.URL.Query().Get("done")]}
	if at, ok := c.ResetAt.Get(); ok {
		cp.ResetAt, cp.ResetBy = &at, names[c.ResetBy.Value]
	}
	for _, it := range c.Items {
		cp.Items = append(cp.Items, ui.ClearingItem{Year: it.FiscalYear, ID: it.JournalEntryID.String(), Entry: entryPath(it.JournalEntryID), Line: it.LineNo})
	}
	s.render(w, r, http.StatusOK, ui.Clearing(s.page(i18n.ClearingDocTitle, ui.ClearingsPath, p, m), cp))
}
