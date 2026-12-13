package web

import (
	"net/http"
	"net/url"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// A profit center's page (SAP KE53) reads the center, a page of its
// hierarchy paths and one of its center changes (the newest first, so a
// pending one, of which there is one at most, leads), the companies'
// names and its segment: with getCurrentPrincipal six calls (ADR-0052
// §10). The requester's name is on the change's own page.

// profitCtrListSize is how many paths and changes the page lists at a
// time, each paged by its own token.
const profitCtrListSize = 10

// The page's query names of the two lists' next pages.
const (
	profitCtrPathsPage   = "paths_page"
	profitCtrChangesPage = "changes_page"
)

// The words for a center change's kind and status.
var (
	profitCtrChangeKinds = map[string]i18n.Key{"create": i18n.ProfitCtrKindCreate, "redate": i18n.ProfitCtrKindRedate, "lock": i18n.ProfitCtrKindLock,
		"move": i18n.ProfitCtrKindMove, "assign": i18n.ProfitCtrKindAssign, "place": i18n.ProfitCtrKindPlace}
	profitCtrChangeStatuses = map[string]i18n.Key{"pending": i18n.ProfitCtrChangeStatusPending, "applied": i18n.ProfitCtrChangeStatusApplied,
		"rejected": i18n.ProfitCtrChangeStatusRejected, "cancelled": i18n.ProfitCtrChangeStatusCancelled}
)

// profitCtrRequests are the requests a profit center's page offers, in
// their order.
var profitCtrRequests = []ui.ProfitCtrLink{{Label: i18n.ProfitCtrRedateTitle, Path: ui.ProfitCtrRedate},
	{Label: i18n.ProfitCtrLockTitle, Path: ui.ProfitCtrLock}, {Label: i18n.ProfitCtrMoveTitle, Path: ui.ProfitCtrMove},
	{Label: i18n.ProfitCtrAssignTitle, Path: ui.ProfitCtrAssign}}

// profitCtrDocument is a profit center's page.
func (s *Server) profitCtrDocument(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	c, _, ok := s.readProfitCtr(w, r, p, m, id)
	if !ok {
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	pp := profitCtrPage(c, s.companies(ctx, m), m)
	pp.Done = profitCtrDone[q.Get("done")]
	if !s.profitCtrPaths(w, r, p, m, id, q, &pp) || !s.profitCtrChanges(w, r, p, m, id, q, &pp) {
		return
	}
	if sid, ok := c.SegmentID.Get(); ok {
		pp.Segment, pp.SegmentPath = s.profitCtrSegmentName(r, sid), ui.SegmentPath(sid.String())
	}
	s.render(w, r, http.StatusOK, ui.ProfitCtrDocument(s.page(i18n.ProfitCtrOne, ui.ProfitCentersPath, p, m), pp))
}

// readProfitCtr reads the profit center and its ETag. ok is false when
// the answer is already written: not found, or the refusal on a page of
// its own.
func (s *Server) readProfitCtr(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID) (gen.ProfitCenter, string, bool) {
	res, err := s.API.GetProfitCenter(r.Context(), gen.GetProfitCenterParams{ID: id})
	return profitCtrDoc(s, w, r, p, m, profitCtrCenterRead.of(res, err), profitCtrCenterOf)
}

// profitCtrCenterRead is the page of a profit center the API did not give.
var profitCtrCenterRead = profitCtrRead{op: "getProfitCenter", title: i18n.ProfitCtrOne, list: ui.ProfitCentersPath, refused: i18n.ProfitCtrDocRefused,
	back: i18n.ProfitCtrBack}

// profitCtrCenterOf is the profit center getProfitCenter gave.
func profitCtrCenterOf(h *gen.GetProfitCenterOKHeaders) (gen.ProfitCenter, gen.OptString, int32) {
	return h.Response, h.ETag, h.Response.Version
}

// of is the read with the API's answer.
func (u profitCtrRead) of(res any, err error) profitCtrRead {
	u.res, u.err = res, err
	return u
}

// profitCtrDoc is the document the API gave as the success H, with its
// ETag (from its version when the API sent none); ok is false with the
// answer written when the API did not give it.
func profitCtrDoc[H, T any](s *Server, w http.ResponseWriter, r *http.Request, p *person, m me, u profitCtrRead,
	of func(H) (T, gen.OptString, int32)) (T, string, bool) {
	got, ok := u.res.(H)
	if !ok {
		s.profitCtrUnread(w, r, p, m, u)
		var none T
		return none, "", false
	}
	doc, tag, version := of(got)
	return doc, tag.Or(etag.Format(version)), true
}

// profitCtrRead is a profit center or segment the API did not give: the
// call, its answer and the page of its refusal.
type profitCtrRead struct {
	op                   string
	res                  any
	err                  error
	title, refused, back i18n.Key
	list                 string
}

// profitCtrUnread answers a read the API did not give: not found, or the
// refusal on a page of its own leading back to the list.
func (s *Server) profitCtrUnread(w http.ResponseWriter, r *http.Request, p *person, m me, u profitCtrRead) {
	prob, show := s.refusal(w, r, p, u.op, u.res, u.err)
	switch {
	case !show:
	case prob.Status == http.StatusNotFound:
		s.notFound(w, r)
	default:
		s.render(w, r, int(prob.Status), ui.RefusalScreen(s.page(u.title, u.list, p, m), u.refused, u.list, u.back,
			*explainIn(i18n.ProfitCtrProblems, u.refused, prob, m)))
	}
}

// profitCtrPage is a profit center as its page shows it: what the API
// says of it, its companies by the names the person may see, its pending
// change, and the forms the person may use: its texts while it is not
// rejected, the requests while it is active.
func profitCtrPage(c gen.ProfitCenter, companies map[uuid.UUID]string, m me) ui.ProfitCtrPage {
	id := c.ID.String()
	pp := ui.ProfitCtrPage{Code: c.Code, Name: c.Name, Description: c.Description.Or(""), Responsible: c.Responsible,
		Status: labelOf(profitCtrStatuses, c.Status), Companies: profitCtrCompanyNames(c.LegalEntityIds, companies), From: profitCtrDay(c.ValidFrom),
		To: profitCtrDay(c.ValidTo), Audit: auditLink(m, c.ID)}
	for _, period := range c.Periods {
		pp.Periods = append(pp.Periods, ui.ProfitCtrPeriod{From: period.ValidFrom, To: profitCtrDay(period.ValidTo), Locked: period.Locked})
	}
	if change, ok := c.PendingChangeID.Get(); ok {
		pp.Pending = ui.CenterChangePath(change.String())
		if m.may(permReadApprovals) {
			pp.Approvals = ui.ApprovalsPath
		}
	}
	if !m.may(permChangeCenters) {
		return pp
	}
	if c.Status != "rejected" {
		pp.Edit = ui.ProfitCenterFormPath(id, ui.ProfitCtrEdit)
	}
	if c.Status == "active" {
		for _, l := range profitCtrRequests {
			pp.Requests = append(pp.Requests, ui.ProfitCtrLink{Label: l.Label, Path: ui.ProfitCenterFormPath(id, l.Path)})
		}
	}
	return pp
}

// profitCtrPaths reads a page of the center's hierarchy paths. ok is
// false when the answer is already written; a refusal is shown in their
// place.
func (s *Server) profitCtrPaths(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, q url.Values, pp *ui.ProfitCtrPage) bool {
	params := gen.ListProfitCenterPathsParams{ID: id, PageSize: gen.NewOptInt32(profitCtrListSize)}
	if token := q.Get(profitCtrPathsPage); token != "" {
		params.PageToken = gen.NewOptString(token)
	}
	res, err := s.API.ListProfitCenterPaths(r.Context(), params)
	page, ok := res.(*gen.CenterPathPage)
	if !ok {
		pp.PathsError, ok = s.inPlace(w, r, p, m, i18n.ProfitCtrProblems, "listProfitCenterPaths", res, err, i18n.ProfitCtrPathsRefused, "paths-refusal")
		return ok
	}
	for _, path := range page.Items {
		row := ui.ProfitCtrPathRow{Hierarchy: path.HierarchyCode, Path: ui.HierarchyPath(path.HierarchyID.String()), Standard: path.IsStandard}
		for _, n := range path.Nodes {
			row.Nodes = append(row.Nodes, codeName(n.Code, n.Name))
		}
		pp.Paths = append(pp.Paths, row)
	}
	pp.PathsMore = profitCtrNext(id, q, profitCtrPathsPage, page.NextPageToken)
	return true
}

// profitCtrChanges reads a page of the center's changes, the newest
// first. ok is false when the answer is already written; a refusal is
// shown in their place.
func (s *Server) profitCtrChanges(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, q url.Values, pp *ui.ProfitCtrPage) bool {
	params := gen.ListCenterChangesParams{ProfitCenterID: gen.NewOptUUID(id), PageSize: gen.NewOptInt32(profitCtrListSize),
		OrderBy: gen.NewOptString("created_at desc")}
	if token := q.Get(profitCtrChangesPage); token != "" {
		params.PageToken = gen.NewOptString(token)
	}
	res, err := s.API.ListCenterChanges(r.Context(), params)
	page, ok := res.(*gen.CenterChangePage)
	if !ok {
		pp.ChangesError, ok = s.inPlace(w, r, p, m, i18n.ProfitCtrProblems, "listCenterChanges", res, err, i18n.ProfitCtrChangesRefused, "changes-refusal")
		return ok
	}
	for _, c := range page.Items {
		v := ui.ProfitCtrChange{Path: ui.CenterChangePath(c.ID.String()), Kind: labelOf(profitCtrChangeKinds, c.Kind),
			Status: labelOf(profitCtrChangeStatuses, c.Status), Reason: c.Reason, Created: c.CreatedAt}
		if at, ok := c.AppliedAt.Get(); ok {
			v.Applied = &at
		}
		pp.Changes = append(pp.Changes, v)
	}
	pp.ChangesMore = profitCtrNext(id, q, profitCtrChangesPage, page.NextPageToken)
	return true
}

// profitCtrNext is the page's address with a list's next page, "" when
// there is none; the notice of what was just done is not kept.
func profitCtrNext(id uuid.UUID, q url.Values, name string, token gen.OptString) string {
	next := token.Or("")
	if next == "" {
		return ""
	}
	return ui.ProfitCenterPath(id.String()) + "?" + with(without(q, "done"), name, next).Encode()
}

// profitCtrSegmentName is the segment by code and name; its id when it
// could not be read (logged): a name is no reason to refuse the page.
func (s *Server) profitCtrSegmentName(r *http.Request, id uuid.UUID) string {
	res, err := s.API.GetSegment(r.Context(), gen.GetSegmentParams{ID: id})
	got, ok := res.(*gen.GetSegmentOKHeaders)
	if !ok {
		s.Log.WarnContext(r.Context(), "web: a profit center's segment could not be read", unanswered("getSegment", res, err)...)
		return id.String()
	}
	return codeName(got.Response.Code, got.Response.Name)
}
