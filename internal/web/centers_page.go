package web

import (
	"net/http"
	"net/url"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// A cost center's page (getCostCenter, SAP KS03): its texts and validity,
// its periods with their profit centers by code, where it sits in each
// hierarchy (listCostCenterPaths) and its changes (listCenterChanges), the
// one that waits for approval first and on top of the page, with the ways
// to its page and its approval request. It reads the center, its paths,
// its changes, the companies and the company's profit centers: with
// getCurrentPrincipal six calls.

// centerListSize is how many hierarchy paths and changes the page lists
// at a time, each paged by its own token.
const centerListSize = 10

// The page's query names of its two lists' next pages, and of what was
// just done.
const (
	centerPathsPage   = "paths_page"
	centerChangesPage = "changes_page"
	centerDoneField   = "done"
)

// centerCreated is the notice of a new cost center requested; the others
// are the forms' verbs.
const centerCreated = "created"

// centerDone are the notices of what was just done: the texts saved, or
// a request sent for approval, never applied.
var centerDone = map[string]i18n.Key{centerCreated: i18n.CenterDoneCreated, ui.CenterEdit: i18n.CenterDoneTexts,
	ui.CenterRedate: i18n.CenterDoneRequested, ui.CenterLock: i18n.CenterDoneRequested, ui.CenterMove: i18n.CenterDoneRequested}

// centerDocument is a cost center's page.
func (s *Server) centerDocument(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	c, _, ok := s.readCenter(w, r, p, m, id)
	if !ok {
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	cp := centerPageOf(c, m)
	cp.Done, cp.Company = centerDone[q.Get(centerDoneField)], s.companies(ctx, m)[c.LegalEntityID]
	codes := map[uuid.UUID]string{}
	for _, pc := range s.centerProfits(ctx, c.LegalEntityID, "") {
		codes[pc.ID] = pc.Code
	}
	cp.Periods = centerPeriodsOf(c.Periods, codes)
	if !s.centerPaths(w, r, p, m, c, &cp) || !s.centerChanges(w, r, p, m, c, &cp) {
		return
	}
	s.render(w, r, http.StatusOK, ui.CostCenter(s.page(i18n.CenterOne, ui.CostCentersPath, p, m), cp))
}

// readCenter reads the cost center and its ETag. ok is false when the
// answer is already written (centerUnread).
func (s *Server) readCenter(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID) (gen.CostCenter, string, bool) {
	res, err := s.API.GetCostCenter(r.Context(), gen.GetCostCenterParams{ID: id})
	if got, ok := res.(*gen.GetCostCenterOKHeaders); ok {
		return got.Response, got.ETag.Or(etag.Format(got.Response.Version)), true
	}
	s.centerUnread(w, r, p, m, res, err)
	return gen.CostCenter{}, "", false
}

// centerUnread answers a cost center the API did not give: not found, or
// its refusal on a page of its own.
func (s *Server) centerUnread(w http.ResponseWriter, r *http.Request, p *person, m me, res gen.GetCostCenterRes, err error) {
	prob, show := s.refusal(w, r, p, "getCostCenter", res, err)
	if !show {
		return
	}
	if prob.Status == http.StatusNotFound {
		s.notFound(w, r)
		return
	}
	shell := s.page(i18n.CenterOne, ui.CostCentersPath, p, m)
	s.render(w, r, int(prob.Status), ui.RefusalScreen(shell, i18n.CenterDocRefused, ui.CostCentersPath, i18n.CenterBackList,
		*explainIn(i18n.CenterProblems, i18n.CenterDocRefused, prob, m)))
}

// centerPageOf is a cost center as its page shows it: what the API says
// of it, its requests, its audit history's page and the change that
// waits.
func centerPageOf(c gen.CostCenter, m me) ui.CenterPage {
	cp := ui.CenterPage{Code: c.Code, Name: c.Name, Description: c.Description.Or(""), Responsible: c.Responsible,
		Status: labelOf(centerStatuses, c.Status), State: c.Status, From: c.ValidFrom.Or(time.Time{}), To: c.ValidTo.Or(time.Time{}),
		Requests: centerRequestsOf(c, m), Audit: auditLink(m, c.ID)}
	if id, ok := c.PendingChangeID.Get(); ok {
		cp.Pending = &ui.CenterChange{Path: ui.CenterChangePath(id.String())}
	}
	return cp
}

// centerRequestsOf are the ways to the cost center's forms for the
// person, or why there are none: the texts' unless it is rejected; the
// requests only while it is active and no change of it waits, as the API
// takes one change at a time.
func centerRequestsOf(c gen.CostCenter, m me) ui.CenterRequests {
	id := c.ID.String()
	switch {
	case !m.may(permChangeCenters):
		return ui.CenterRequests{Why: i18n.CenterNotYours}
	case c.Status == "rejected":
		return ui.CenterRequests{Why: i18n.CenterWhyRejected}
	}
	r := ui.CenterRequests{Edit: ui.CostCenterEditPath(id)}
	switch {
	case c.Status != "active":
		r.Why = i18n.CenterWhyNotActive
	case c.PendingChangeID.Set:
		r.Why = i18n.CenterWhyPending
	default:
		r.Redate, r.Lock, r.Move = ui.CostCenterRequestPath(id, ui.CenterRedate), ui.CostCenterRequestPath(id, ui.CenterLock),
			ui.CostCenterRequestPath(id, ui.CenterMove)
	}
	return r
}

// centerPeriodsOf are the cost center's periods, each profit center by
// its code (by its id where the company's do not name it).
func centerPeriodsOf(periods []gen.CostCenterPeriod, codes map[uuid.UUID]string) []ui.CenterPeriod {
	out := make([]ui.CenterPeriod, 0, len(periods))
	for _, pd := range periods {
		v := ui.CenterPeriod{From: pd.ValidFrom, To: pd.ValidTo.Or(time.Time{}), Category: pd.Category, LockCost: pd.LockActualCost,
			LockRevenue: pd.LockActualRevenue, LockPlan: pd.LockPlan}
		if id, ok := pd.ProfitCenterID.Get(); ok {
			v.Profit = codes[id]
			if v.Profit == "" {
				v.Profit = id.String()
			}
		}
		out = append(out, v)
	}
	return out
}

// centerPaths reads a page of where the cost center sits in each
// hierarchy. ok is false when the answer is already written; a refusal
// is shown in their place.
func (s *Server) centerPaths(w http.ResponseWriter, r *http.Request, p *person, m me, c gen.CostCenter, cp *ui.CenterPage) bool {
	q := r.URL.Query()
	params := gen.ListCostCenterPathsParams{ID: c.ID, PageSize: gen.NewOptInt32(centerListSize)}
	setString(&params.PageToken, q.Get(centerPathsPage))
	res, err := s.API.ListCostCenterPaths(r.Context(), params)
	page, ok := res.(*gen.CenterPathPage)
	if !ok {
		cp.PathsError, ok = s.inPlace(w, r, p, m, i18n.CenterProblems, "listCostCenterPaths", res, err, i18n.CenterPathsRefused, "paths-refusal")
		return ok
	}
	for _, h := range page.Items {
		v := ui.CenterHierarchyPath{Hierarchy: h.HierarchyCode, Path: ui.HierarchyPath(h.HierarchyID.String()), Standard: h.IsStandard}
		for _, n := range h.Nodes {
			v.Nodes = append(v.Nodes, n.Code)
		}
		cp.Paths = append(cp.Paths, v)
	}
	cp.PathsMore = centerNext(c.ID, q, centerPathsPage, page.NextPageToken)
	return true
}

// centerChanges reads a page of the cost center's changes, the newest
// first and the one that waits before them, and names the waiting one's
// approval request on top of the page. ok is false when the answer is
// already written; a refusal is shown in their place.
func (s *Server) centerChanges(w http.ResponseWriter, r *http.Request, p *person, m me, c gen.CostCenter, cp *ui.CenterPage) bool {
	q := r.URL.Query()
	params := gen.ListCenterChangesParams{CostCenterID: gen.NewOptUUID(c.ID), PageSize: gen.NewOptInt32(centerListSize),
		OrderBy: gen.NewOptString("created_at desc")}
	setString(&params.PageToken, q.Get(centerChangesPage))
	res, err := s.API.ListCenterChanges(r.Context(), params)
	page, ok := res.(*gen.CenterChangePage)
	if !ok {
		cp.ChangesError, ok = s.inPlace(w, r, p, m, i18n.CenterProblems, "listCenterChanges", res, err, i18n.CenterChangesRefused, "changes-refusal")
		return ok
	}
	changes := slices.Clone(page.Items)
	slices.SortStableFunc(changes, func(a, b gen.CenterChange) int { return centerWaits(b) - centerWaits(a) })
	for _, ch := range changes {
		v := ui.CenterChange{Path: ui.CenterChangePath(ch.ID.String()), Kind: labelOf(centerKinds, ch.Kind), Status: labelOf(centerStatuses, ch.Status),
			State: ch.Status, At: ch.CreatedAt, Applied: ch.AppliedAt.Or(time.Time{}), Reason: ch.Reason}
		if wf, ok := ch.WorkflowRequestID.Get(); ok && m.may(permReadApprovals) {
			v.Approval = ui.ApprovalsPath + "/" + wf.String()
		}
		if cp.Pending != nil && v.Path == cp.Pending.Path {
			cp.Pending.Approval = v.Approval
		}
		cp.Changes = append(cp.Changes, v)
	}
	cp.ChangesMore = centerNext(c.ID, q, centerChangesPage, page.NextPageToken)
	return true
}

// centerWaits is 1 for a change that waits for approval, else 0.
func centerWaits(c gen.CenterChange) int {
	if c.Status == "pending" {
		return 1
	}
	return 0
}

// centerNext is the page's address with one of its lists' next page, ""
// on the last; what was just done is not said again.
func centerNext(id uuid.UUID, q url.Values, name string, token gen.OptString) string {
	next := token.Or("")
	if next == "" {
		return ""
	}
	return centerPath(id) + "?" + with(without(q, centerDoneField), name, next).Encode()
}
