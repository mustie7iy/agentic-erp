package web

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// Profit centers and segments: their lists, pages and requests (new, texts,
// validity, lock, move, assignment to companies), each but the texts a center
// change that waits in Approvals (batch 121, lane profitcenters; ADR-0050,
// ADR-0085). Its names begin with ProfitCtr: ProfitCenter… are the journal's
// and the invoices' fields. This file is the lane's: its routes, its
// inventory and the list; a profit center's page is in
// profitcenters_page.go, the new one's form in profitcenters_form.go, its
// other forms in profitcenters_requests.go, the segments' pages in
// profitcenters_segments.go. routes.go and operations.go already call both
// and need no further change.
//
// A request (a new center, its validity, lock, segment or companies) opens
// a center change that a controller holding ledger.cost_center.approve
// decides, never its requester (ADR-0050 §11): its page says it waits and
// links the change (ui.CenterChangePath, the hierarchies lane's page) and
// the approvals. Its texts and a segment are changed at once.

// The lane's operations, each hidden by its x-permission
// (ledger.cost_center.read and .change, permReadCenters and
// permChangeCenters): the lists and reads, and a profit center's forms by
// verb, the lock people's alone (x-agent: false).
var (
	opProfitCtrList     = Operation{ID: "listProfitCenters", HiddenBy: permReadCenters}
	opProfitCtrGet      = Operation{ID: "getProfitCenter", HiddenBy: permReadCenters}
	opProfitCtrSegments = Operation{ID: "listSegments", HiddenBy: permReadCenters}
	opProfitCtrSegment  = Operation{ID: "getSegment", HiddenBy: permReadCenters}
	opProfitCtrVerbs    = map[string]Operation{
		ui.ProfitCtrEdit:   {ID: "updateProfitCenter", HiddenBy: permChangeCenters},
		ui.ProfitCtrRedate: {ID: "redateProfitCenter", HiddenBy: permChangeCenters},
		ui.ProfitCtrLock:   {ID: "lockProfitCenter", HiddenBy: permChangeCenters, HumanOnly: true},
		ui.ProfitCtrMove:   {ID: "moveProfitCenter", HiddenBy: permChangeCenters},
		ui.ProfitCtrAssign: {ID: "assignProfitCenter", HiddenBy: permChangeCenters},
	}
	// opProfitCtrVerbReads are what each form reads besides the person and
	// the profit center: a move's segments, an assignment's companies.
	opProfitCtrVerbReads = map[string][]Operation{ui.ProfitCtrMove: {opProfitCtrSegments}, ui.ProfitCtrAssign: {opCompanies}}
	opProfitCtrForm      = []Operation{opMe, opCompanies, opProfitCtrSegments}
)

// profitCenterRoutes routes the lane's pages; routes.go's screenRoutes calls it.
func (s *Server) profitCenterRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.ProfitCentersPath, s.signedIn(s.profitCtrList))
	route("GET "+ui.NewProfitCenterPath, s.signedIn(s.profitCtrNew))
	route("POST "+ui.NewProfitCenterPath, s.signedIn(s.csrf(s.profitCtrCreate)))
	route("GET "+ui.ProfitCentersPath+"/{id}", s.signedIn(s.profitCtrDocument))
	for verb := range opProfitCtrVerbs {
		route("GET "+ui.ProfitCentersPath+"/{id}/"+verb, s.signedIn(s.profitCtrForm(verb)))
		route("POST "+ui.ProfitCentersPath+"/{id}/"+verb, s.signedIn(s.csrf(s.profitCtrSend(verb))))
	}
	route("GET "+ui.SegmentsPath, s.signedIn(s.profitCtrSegmentList))
	route("GET "+ui.NewSegmentPath, s.signedIn(s.profitCtrSegmentNew))
	route("POST "+ui.NewSegmentPath, s.signedIn(s.csrf(s.profitCtrSegmentCreate)))
	route("GET "+ui.SegmentsPath+"/{id}", s.signedIn(s.profitCtrSegmentDocument))
	route("GET "+ui.SegmentsPath+"/{id}/"+ui.ProfitCtrEdit, s.signedIn(s.profitCtrSegmentEdit))
	route("POST "+ui.SegmentsPath+"/{id}/"+ui.ProfitCtrEdit, s.signedIn(s.csrf(s.profitCtrSegmentUpdate)))
}

// profitCtrScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract. A profit
// center's page reads the center, its hierarchy paths, its changes, the
// companies' names and its segment: with getCurrentPrincipal six calls.
var profitCtrScreens = func() map[string][]Operation {
	segmentForm := []Operation{opMe, opProfitCtrSegment}
	screens := map[string][]Operation{
		"GET /profit-centers":     {opMe, opProfitCtrList, opCompanies, opProfitCtrSegments},
		"GET /profit-centers/new": slices.Concat(opProfitCtrForm, []Operation{opToday}),
		"POST /profit-centers/new": slices.Concat([]Operation{{ID: "createProfitCenter", HiddenBy: permChangeCenters}},
			opProfitCtrForm),
		"GET /profit-centers/{id}": {opMe, opProfitCtrGet, {ID: "listProfitCenterPaths", HiddenBy: permReadCenters},
			{ID: "listCenterChanges", HiddenBy: permReadCenters}, opCompanies, opProfitCtrSegment},
		"GET /segments":            {opMe, opProfitCtrSegments},
		"GET /segments/new":        {opMe},
		"POST /segments/new":       {{ID: "createSegment", HiddenBy: permChangeCenters}, opMe},
		"GET /segments/{id}":       {opMe, opProfitCtrSegment, opProfitCtrList},
		"GET /segments/{id}/edit":  segmentForm,
		"POST /segments/{id}/edit": slices.Concat([]Operation{{ID: "updateSegment", HiddenBy: permChangeCenters}}, segmentForm),
	}
	for verb, op := range opProfitCtrVerbs {
		form := slices.Concat([]Operation{opMe, opProfitCtrGet}, opProfitCtrVerbReads[verb])
		screens["GET /profit-centers/{id}/"+verb] = form
		screens["POST /profit-centers/{id}/"+verb] = slices.Concat([]Operation{op}, form)
	}
	return screens
}()

// profitCtrPageSize is how many profit centers or segments a list shows.
const profitCtrPageSize = 25

// The values of the profit centers' open enumerations the catalog names,
// the list's tabs (the active ones first, the list's default) and the
// notices of what was just done.
var (
	profitCtrStatuses = map[string]i18n.Key{"active": i18n.ProfitCtrStatusActive, "pending": i18n.ProfitCtrStatusPending,
		"rejected": i18n.ProfitCtrStatusRejected}
	profitCtrTabs = []struct {
		status string
		label  i18n.Key
	}{{"", i18n.ProfitCtrStatusActive}, {"pending", i18n.ProfitCtrStatusPending}, {"rejected", i18n.ProfitCtrStatusRejected},
		{ui.ProfitCtrStatusAll, i18n.ProfitCtrStatusAll}}
	profitCtrDone = map[string]i18n.Key{"created": i18n.ProfitCtrDoneCreated, ui.ProfitCtrEdit: i18n.ProfitCtrDoneEdit,
		ui.ProfitCtrRedate: i18n.ProfitCtrDoneRequested, ui.ProfitCtrLock: i18n.ProfitCtrDoneRequested, ui.ProfitCtrMove: i18n.ProfitCtrDoneRequested,
		ui.ProfitCtrAssign: i18n.ProfitCtrDoneRequested}
)

// profitCtrList is the profit centers' list: the active ones unless a tab
// says otherwise, by code, as the company, segment and code filter them.
func (s *Server) profitCtrList(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	companies, segments := s.companies(ctx, m), s.profitCtrSegmentsOf(ctx, m)
	l := ui.ProfitCtrList{Tabs: profitCtrStatusTabs(q), Status: q.Get(ui.FieldStatus), Code: strings.ToUpper(strings.TrimSpace(q.Get(ui.FieldProfitCtrCode))),
		Companies: companyOptions(companies, q.Get(ui.FieldCompany)), Segments: profitCtrSegmentOptions(segments, q.Get(ui.FieldProfitCtrSegment))}
	if m.may(permChangeCenters) {
		l.New = ui.NewProfitCenterPath
	}
	params, valid := profitCtrParams(q, &l)
	status := http.StatusOK
	switch {
	case !valid:
		l.Invalid, status = true, http.StatusBadRequest
	case l.CodeError != "":
		status = http.StatusBadRequest
	default:
		res, err := s.API.ListProfitCenters(ctx, params)
		page, ok := res.(*gen.ProfitCenterPage)
		if !ok {
			prob, show := s.refusal(w, r, p, "listProfitCenters", res, err)
			if !show {
				return
			}
			l.Refusal, status = explainIn(i18n.ProfitCtrProblems, i18n.ProfitCtrRefused, prob, m), int(prob.Status)
			break
		}
		l.Rows, l.More = profitCtrRows(page.Items, companies, profitCtrSegmentBook(segments)), nextList(ui.ProfitCentersFor, q, page.NextPageToken)
	}
	s.render(w, r, status, ui.ProfitCenters(s.page(i18n.ProfitCtrTitle, ui.ProfitCentersPath, p, m), l))
}

// profitCtrParams are the API's filters the query asks for, and whether
// they are ones it takes: a company and a segment by id, a code of the
// API's shape (said on its field otherwise), and the status: active when
// none is asked for, every one for all.
func profitCtrParams(q url.Values, l *ui.ProfitCtrList) (gen.ListProfitCentersParams, bool) {
	params := gen.ListProfitCentersParams{PageSize: gen.NewOptInt32(profitCtrPageSize), OrderBy: gen.NewOptString("code")}
	company, okCompany := idParam(q.Get(ui.FieldCompany))
	segment, okSegment := idParam(q.Get(ui.FieldProfitCtrSegment))
	params.LegalEntityID, params.SegmentID = company, segment
	switch st := q.Get(ui.FieldStatus); st {
	case "":
		params.Status = gen.NewOptString("active")
	case ui.ProfitCtrStatusAll:
	default:
		params.Status = gen.NewOptString(st)
	}
	if l.Code != "" {
		if !centerCode.MatchString(l.Code) {
			l.CodeError = i18n.ProfitCtrCodeInvalid
		}
		params.Code = gen.NewOptString(l.Code)
	}
	if v := q.Get(ui.FieldPage); v != "" {
		params.PageToken = gen.NewOptString(v)
	}
	return params, okCompany && okSegment
}

// profitCtrStatusTabs are the list's statuses, each keeping the other
// filters, the active ones the list's own address.
func profitCtrStatusTabs(q url.Values) []ui.StatusTab {
	current := q.Get(ui.FieldStatus)
	if current == "active" {
		current = ""
	}
	tabs := make([]ui.StatusTab, 0, len(profitCtrTabs))
	for _, t := range profitCtrTabs {
		tabs = append(tabs, ui.StatusTab{Label: t.label, Path: ui.ProfitCentersFor(with(q, ui.FieldStatus, t.status)), Current: current == t.status})
	}
	return tabs
}

// profitCtrRows are a page of profit centers as a list shows them: the
// segment by its code (from the segments read, "" when not among them)
// and the companies by the names the person may see.
func profitCtrRows(items []gen.ProfitCenter, companies map[uuid.UUID]string, segments map[uuid.UUID]gen.Segment) []ui.ProfitCtrRow {
	out := make([]ui.ProfitCtrRow, 0, len(items))
	for _, c := range items {
		row := ui.ProfitCtrRow{Path: ui.ProfitCenterPath(c.ID.String()), Code: c.Code, Name: c.Name, Companies: profitCtrCompanyNames(c.LegalEntityIds, companies),
			From: profitCtrDay(c.ValidFrom), To: profitCtrDay(c.ValidTo), Status: labelOf(profitCtrStatuses, c.Status), Pending: c.PendingChangeID.Set}
		if id, ok := c.SegmentID.Get(); ok {
			row.Segment = segments[id].Code
		}
		out = append(out, row)
	}
	return out
}

// profitCtrCompanyNames are the names of the companies the person may
// see among ids, in their order; the others are left out.
func profitCtrCompanyNames(ids []uuid.UUID, companies map[uuid.UUID]string) []string {
	var out []string
	for _, id := range ids {
		if name, ok := companies[id]; ok {
			out = append(out, name)
		}
	}
	return out
}

// profitCtrDay is an optional day as a view holds one: nil for none.
func profitCtrDay(d gen.OptDate) *time.Time {
	if v, ok := d.Get(); ok {
		return &v
	}
	return nil
}

// profitCtrSegmentsOf are the tenant's segments by code, a page of the
// API's largest; nil when the person may not read them or they could not
// be read (logged): a page then offers no choice of one.
func (s *Server) profitCtrSegmentsOf(ctx context.Context, m me) []gen.Segment {
	page, ok := listed[*gen.SegmentPage](ctx, s, m, permReadCenters, "listSegments", func() (any, error) {
		return s.API.ListSegments(ctx, gen.ListSegmentsParams{PageSize: gen.NewOptInt32(maxCenters), OrderBy: gen.NewOptString("code")})
	})
	if !ok {
		return nil
	}
	return append([]gen.Segment{}, page.Items...)
}

// profitCtrSegmentBook are the segments by id.
func profitCtrSegmentBook(segments []gen.Segment) map[uuid.UUID]gen.Segment {
	out := make(map[uuid.UUID]gen.Segment, len(segments))
	for _, sg := range segments {
		out[sg.ID] = sg
	}
	return out
}

// profitCtrSegmentOptions are the segments to choose from by code and
// name, the chosen one selected; nil when they could not be read.
func profitCtrSegmentOptions(segments []gen.Segment, chosen string) []ui.Option {
	if segments == nil {
		return nil
	}
	out := make([]ui.Option, 0, len(segments))
	for _, sg := range segments {
		out = append(out, ui.Option{Value: sg.ID.String(), Text: codeName(sg.Code, sg.Name), Selected: sg.ID.String() == chosen})
	}
	return out
}
