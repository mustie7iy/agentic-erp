package web

import (
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// A saved report's page (getReport): its facts, schedule and queries,
// its kept runs (listReportRuns, the latest first) and, for its owner,
// whom it is shared with (listReportShares: a report shared with the
// person is its owner's to share, the API answering others 403). With
// getCurrentPrincipal four calls. Its actions are real forms posted at
// the version read with the form's own idempotency key: a run on current
// data (runReport, whose answer is drawn at once: nothing of it is kept),
// the end of its schedule, its removal for good, and the end of a share.
// Done, the page says so; refused, it is drawn again fresh from the API
// with the refusal, each form with a new key (the API keeps its refusal
// under the old one).

// savedRepDoneField names what was just done in the page's address.
const savedRepDoneField = "done"

// savedRepDoneOf is the notice of each action done, by its segment.
var savedRepDoneOf = map[string]string{ui.SavedRepRemove: "removed", ui.SavedRepUnschedule: "unscheduled"}

// savedRepActTitles are the titles of each action's refusal.
var savedRepActTitles = map[string]i18n.Key{ui.SavedRepRun: i18n.SavedRepRunRefused, ui.SavedRepRemove: i18n.SavedRepRemoveRefused,
	ui.SavedRepUnschedule: i18n.SavedRepUnscheduleRefused}

// savedRepID is the report's id in the address; ok is false, the
// answer written, when it is none.
func (s *Server) savedRepID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return uuid.Nil, false
	}
	return id, true
}

// savedRepDocument is a saved report's page.
func (s *Server) savedRepDocument(w http.ResponseWriter, r *http.Request, p *person) {
	id, ok := s.savedRepID(w, r)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showSavedRep(w, r, p, m, id, http.StatusOK, nil)
}

// showSavedRep renders the report's page with status, fresh from the
// API, with the refusal of what was just asked (nil: what was just done,
// as the address says).
func (s *Server) showSavedRep(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, status int, refusal *ui.Refusal) {
	rep, tag, ok := s.readSavedRep(w, r, p, m, id)
	if !ok {
		return
	}
	rp := savedRepPageOf(rep, tag, p, m)
	rp.Refusal = refusal
	if refusal == nil {
		rp.Done = r.URL.Query().Get(savedRepDoneField)
	}
	if !s.savedRepRuns(w, r, p, m, id, &rp) || rp.Owned && !s.savedRepShares(w, r, p, m, id, &rp) {
		return
	}
	s.render(w, r, status, ui.SavedReport(s.page(i18n.SavedRepOne, ui.SavedReportsPath, p, m), rp))
}

// readSavedRep reads the report and its ETag. ok is false when the
// answer is already written: not found, or the API's refusal on a page
// of its own.
func (s *Server) readSavedRep(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID) (gen.Report, string, bool) {
	res, err := s.API.GetReport(r.Context(), gen.GetReportParams{ID: id})
	got, ok := res.(*gen.GetReportOKHeaders)
	if !ok {
		s.savedRepUnread(w, r, p, m, savedRepReportUnread, res, err)
		return gen.Report{}, "", false
	}
	return got.Response, got.ETag.Or(etag.Format(got.Response.Version)), true
}

// savedRepPageOf is the report as its page shows it, with the actions the
// person may take: a run of an active report for one who may run
// queries; for its owner who may change reports, its schedule, the end of
// its schedule, a share and its removal while it is active.
func savedRepPageOf(rep gen.Report, tag string, p *person, m me) ui.SavedRepPage {
	id := rep.ID.String()
	rp := ui.SavedRepPage{ID: id, Title: rep.Title, Question: rep.Question.Or(""), Owner: rep.OwnerName, Access: labelOf(savedRepAccesses, rep.Access),
		AccessState: rep.Access, Status: labelOf(savedRepStatuses, rep.Status), State: rep.Status, Created: rep.CreatedAt,
		Schedule: savedRepPlanOf(rep.Schedule), Queries: savedRepQueriesOf(rep.Queries), Commentary: rep.Spec.Commentary.Or(""),
		Owned: rep.Access == "owner", RunsAll: ui.ReportRunsOf(id)}
	act := func(segment string) *ui.SavedRepAction {
		return &ui.SavedRepAction{Action: ui.SavedRepPart(id, segment), CSRF: p.CSRF, ETag: tag, Key: uuid.NewString()}
	}
	if rep.Status != "active" {
		return rp
	}
	if m.may(permSavedRepRead) && m.may(permSpendAnalytics) {
		rp.Run = act(ui.SavedRepRun)
	}
	if rp.Owned && m.may(permWriteReports) {
		rp.Remove, rp.ScheduleForm, rp.ShareForm = act(ui.SavedRepRemove), ui.SavedRepPart(id, ui.SavedRepSchedule), ui.NewSavedRepSharePath(id)
		if rep.Schedule.Set {
			rp.Unschedule = act(ui.SavedRepUnschedule)
		}
	}
	return rp
}

// savedRepQueriesOf are the report's queries as saved, by their ids.
func savedRepQueriesOf(queries gen.ReportQueries) []ui.SavedRepQuery {
	out := make([]ui.SavedRepQuery, 0, len(queries))
	for id, q := range queries {
		out = append(out, ui.SavedRepQuery{ID: id, Measures: q.Measures, By: q.By, Filters: len(q.Where), OrderBy: q.OrderBy.Or(""), Desc: q.Desc.Or(false),
			Limit: q.Limit.Or(0)})
	}
	slices.SortFunc(out, func(a, b ui.SavedRepQuery) int { return strings.Compare(a.ID, b.ID) })
	return out
}

// savedRepRuns reads a page of the report's kept runs, the latest first.
// ok is false when the answer is already written; a refusal is shown in
// their place.
func (s *Server) savedRepRuns(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, rp *ui.SavedRepPage) bool {
	q := r.URL.Query()
	params := gen.ListReportRunsParams{ReportID: gen.NewOptUUID(id), PageSize: gen.NewOptInt32(savedRepListSize)}
	setString(&params.PageToken, q.Get(ui.FieldSavedRepRunsPage))
	res, err := s.API.ListReportRuns(r.Context(), params)
	page, ok := res.(*gen.ReportRunPage)
	if !ok {
		rp.RunsError, ok = s.inPlace(w, r, p, m, i18n.SavedRepProblems, "listReportRuns", res, err, i18n.SavedRepRunsRefused, "runs-refusal")
		return ok
	}
	rp.Runs, rp.RunsMore = savedRepRunRows(page.Items), savedRepNext(id, q, ui.FieldSavedRepRunsPage, page.NextPageToken)
	return true
}

// savedRepShares reads a page of the report's shares, the earliest first,
// each active one with the form that ends it for a person who may change
// reports. ok is false when the answer is already written; a refusal is
// shown in their place.
func (s *Server) savedRepShares(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, rp *ui.SavedRepPage) bool {
	q := r.URL.Query()
	params := gen.ListReportSharesParams{ID: id, PageSize: gen.NewOptInt32(savedRepListSize)}
	setString(&params.PageToken, q.Get(ui.FieldSavedRepShares))
	res, err := s.API.ListReportShares(r.Context(), params)
	page, ok := res.(*gen.ReportSharePage)
	if !ok {
		rp.SharesError, ok = s.inPlace(w, r, p, m, i18n.SavedRepProblems, "listReportShares", res, err, i18n.SavedRepSharesRefused, "shares-refusal")
		return ok
	}
	for _, sh := range page.Items {
		v := ui.SavedRepShare{Person: sh.PrincipalName.Or(""), RoleCode: sh.RoleCode.Or(""), RoleName: sh.RoleName.Or(""), Since: sh.CreatedAt,
			Status: labelOf(savedRepStatuses, sh.Status), State: sh.Status}
		if sh.Status == "active" && m.may(permWriteReports) {
			v.End = &ui.SavedRepAction{Action: ui.SavedRepShareEndPath(rp.ID, sh.ID.String()), CSRF: p.CSRF, ETag: etag.Format(sh.Version),
				Key: uuid.NewString()}
		}
		rp.Shares = append(rp.Shares, v)
	}
	rp.SharesMore = savedRepNext(id, q, ui.FieldSavedRepShares, page.NextPageToken)
	return true
}

// savedRepNext is the page's address with one of its lists' next page,
// "" on the last; what was just done is not said again.
func savedRepNext(id uuid.UUID, q url.Values, name string, token gen.OptString) string {
	next := token.Or("")
	if next == "" {
		return ""
	}
	return ui.SavedReportPath(id.String()) + "?" + with(without(q, savedRepDoneField), name, next).Encode()
}

// savedRepAct takes the page's action of the segment: a run is answered
// with its results at once; a removal or the end of a schedule by the
// page saying so; a refusal by the page drawn again with it.
func (s *Server) savedRepAct(segment string) func(http.ResponseWriter, *http.Request, *person) {
	return func(w http.ResponseWriter, r *http.Request, p *person) {
		id, ok := s.savedRepID(w, r)
		if !ok {
			return
		}
		ifMatch, key, ok := s.formFields(w, r, ui.SavedReportPath(id.String()), i18n.SavedRepBack)
		if !ok {
			return
		}
		m, ok := s.whoami(w, r, p)
		if !ok {
			return
		}
		res, err := s.savedRepSend(r, segment, id, ifMatch, key)
		switch got := res.(type) {
		case *gen.ReportResultsHeaders:
			s.savedRepAnswer(w, r, p, m, got.Response, ifMatch)
			return
		case *gen.RemoveReportOKHeaders:
			http.Redirect(w, r, ui.SavedReportPath(id.String())+"?"+savedRepDoneField+"="+savedRepDoneOf[segment], http.StatusSeeOther)
			return
		}
		if prob, show := s.refusal(w, r, p, opSavedRepActs[segment].ID, res, err); show {
			s.showSavedRep(w, r, p, m, id, int(prob.Status), explainIn(i18n.SavedRepProblems, savedRepActTitles[segment], prob, m))
		}
	}
}

// savedRepSend sends the action of the segment at the version read.
func (s *Server) savedRepSend(r *http.Request, segment string, id uuid.UUID, ifMatch, key string) (any, error) {
	switch segment {
	case ui.SavedRepRun:
		return s.API.RunReport(r.Context(), gen.RunReportParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	case ui.SavedRepRemove:
		return s.API.RemoveReport(r.Context(), gen.RemoveReportParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	}
	return s.API.UnscheduleReport(r.Context(), gen.UnscheduleReportParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
}

// savedRepAnswer draws a run on current data: its results as the API
// answered them, and the form that runs it again at the same version
// (a run changes nothing) with a new key.
func (s *Server) savedRepAnswer(w http.ResponseWriter, r *http.Request, p *person, m me, res gen.ReportResults, tag string) {
	id := res.ReportID.String()
	a := ui.SavedRepAnswer{ID: id, Title: res.Title, Question: res.Spec.Question.Or(""), Through: res.DataThrough, Assumptions: res.Spec.Assumptions,
		Commentary: res.Spec.Commentary.Or(""), Results: savedRepResultsOf(res.Spec, res.Results, nil),
		Again: &ui.SavedRepAction{Action: ui.SavedRepPart(id, ui.SavedRepRun), CSRF: p.CSRF, ETag: tag, Key: uuid.NewString()}}
	s.render(w, r, http.StatusOK, ui.SavedRepAnswerPage(s.page(i18n.SavedRepAnswerTitle, ui.SavedReportsPath, p, m), a))
}

// savedRepShareEnd ends one of the report's shares at the share's
// version: from then on its reader neither reads nor runs the report.
func (s *Server) savedRepShareEnd(w http.ResponseWriter, r *http.Request, p *person) {
	id, ok := s.savedRepID(w, r)
	if !ok {
		return
	}
	share, err := uuid.Parse(r.PathValue("share"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	ifMatch, key, ok := s.formFields(w, r, ui.SavedReportPath(id.String()), i18n.SavedRepBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	res, err := s.API.EndReportShare(r.Context(), gen.EndReportShareParams{ID: id, ShareID: share, IfMatch: ifMatch, IdempotencyKey: key})
	if _, ok := res.(*gen.ReportShareHeaders); ok {
		http.Redirect(w, r, ui.SavedReportPath(id.String())+"?"+savedRepDoneField+"=share_ended", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "endReportShare", res, err); show {
		s.showSavedRep(w, r, p, m, id, int(prob.Status), explainIn(i18n.SavedRepProblems, i18n.SavedRepShareEndRefused, prob, m))
	}
}
