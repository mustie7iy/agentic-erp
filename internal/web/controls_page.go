package web

import (
	"net/http"
	"net/url"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// A control's page (getControl; SAP GRC Process Control's control): its
// texts, owner, frequency, nature, references and current sign-off
// period, its tests (listControlTests) and sign-offs
// (listControlSignOffs), each a page at a time, latest first, and its
// decisions: the withdrawal of its latest sign-off that stands
// (withdrawControlSignOff, at the sign-off's version, with a reason) and
// its retirement (retireControl, at the control's ETag). With
// getCurrentPrincipal four calls.

// grcControlDone are the notices of what was just done, by the word the
// address carries.
var grcControlDone = map[string]i18n.Key{"created": i18n.GrcControlDoneCreated, "edited": i18n.GrcControlDoneEdited,
	"retired": i18n.GrcControlDoneRetired, "tested": i18n.GrcControlDoneTested, "signed": i18n.GrcControlDoneSigned,
	"withdrawn": i18n.GrcControlDoneWithdrawn, "linked": i18n.GrcControlDoneLinked, "unlinked": i18n.GrcControlDoneUnlinked}

// grcControlShown is what a control's page shows beside the control: the
// withdrawal's reason as typed and what is wrong with it, kept with its
// key; the API's refusal of a decision.
type grcControlShown struct {
	reason, key string
	reasonErr   i18n.Key
	refusal     *ui.Refusal
}

// grcControlDocument is a control's page.
func (s *Server) grcControlDocument(w http.ResponseWriter, r *http.Request, p *person) {
	id, ok := s.grcControlID(w, r)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showGrcControl(w, r, p, m, id, http.StatusOK, grcControlShown{})
}

// grcControlID is the control's id in the address; ok is false, not
// found answered, when it is none.
func (s *Server) grcControlID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return uuid.UUID{}, false
	}
	return id, true
}

// readGrcControl reads the control and its ETag. ok is false when the
// answer is already written: not found, or the API's refusal on a page of
// its own.
func (s *Server) readGrcControl(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID) (gen.Control, string, bool) {
	res, err := s.API.GetControl(r.Context(), gen.GetControlParams{ID: id})
	if got, ok := res.(*gen.GetControlOKHeaders); ok {
		return got.Response, got.ETag.Or(etag.Format(got.Response.Version)), true
	}
	s.unreadIn(w, r, p, m, i18n.GrcControlProblems, docRead{op: "getControl", list: ui.GrcControlsPath, title: i18n.GrcControlOne,
		heading: i18n.GrcControlDocRefused, back: i18n.GrcControlBackList}, res, err)
	return gen.Control{}, "", false
}

// showGrcControl renders the control's page with status, fresh from the
// API: what was just done as the address says, or what v holds.
func (s *Server) showGrcControl(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, status int, v grcControlShown) {
	c, tag, ok := s.readGrcControl(w, r, p, m, id)
	if !ok {
		return
	}
	cp := grcControlPageOf(c, m)
	cp.Refusal, cp.Audit = v.refusal, auditLink(m, id)
	if v.refusal == nil && v.reasonErr == "" {
		cp.Done = grcControlDone[r.URL.Query().Get(ui.FieldGrcControlDone)]
	}
	if c.Status == "active" && m.may(permGrcControlWrite) {
		cp.Retire = &ui.GrcControlAction{Action: ui.GrcControlRetirePath(cp.ID), CSRF: p.CSRF, ETag: tag, Key: uuid.NewString()}
	}
	if so, ok := c.LastSignOff.Get(); ok && c.Status == "active" && m.may(permGrcControlSignOff) {
		cp.Withdraw = &ui.GrcControlWithdraw{GrcControlAction: ui.GrcControlAction{Action: ui.GrcControlWithdrawPath(cp.ID, so.ID.String()),
			CSRF: p.CSRF, ETag: etag.Format(so.Version), Key: keptOrNew(v.key)}, Period: so.Period, Reason: v.reason, Error: v.reasonErr}
	}
	if !s.grcControlTests(w, r, p, m, id, &cp) || !s.grcControlSignOffs(w, r, p, m, id, &cp) {
		return
	}
	s.render(w, r, status, ui.GrcControl(s.page(i18n.GrcControlOne, ui.GrcControlsPath, p, m), cp))
}

// grcControlPageOf is the control as its page shows it, with the ways to
// the forms the person may use: an active control's edit, link, test and
// sign-off, and its links in the matrix for a person who may read it.
func grcControlPageOf(c gen.Control, m me) ui.GrcControlPage {
	cp := ui.GrcControlPage{ID: c.ID.String(), Code: c.Code, Objective: c.Objective, Process: c.Process, Owner: ui.Name{Text: c.OwnerName},
		Frequency: labelOf(grcControlFrequencies, c.Frequency), Nature: labelOf(grcControlNatures, c.Nature),
		Status: labelOf(grcControlStatuses, c.Status), State: c.Status, References: c.FrameworkReferences, Period: c.CurrentPeriod,
		SignedOff: c.CurrentPeriodSignedOff}
	if c.Status == "active" {
		if m.may(permGrcControlWrite) {
			cp.Edit, cp.Link = ui.GrcControlEditPath(cp.ID), ui.GrcControlLinkPath(cp.ID)
		}
		if m.may(permGrcControlTest) {
			cp.Test = ui.GrcControlTestPath(cp.ID)
		}
		if m.may(permGrcControlSignOff) {
			cp.SignOff = ui.GrcControlSignOffPath(cp.ID)
		}
	}
	if m.may(permReadAccess) && m.may(permReadConfigVersions) {
		cp.Matrix = ui.GrcControlMatrixFor(url.Values{ui.FieldGrcControlProcess: {c.Process}})
	}
	return cp
}

// grcControlTests reads a page of the control's tests, latest first. ok
// is false when the answer is already written; a refusal is shown in
// their place.
func (s *Server) grcControlTests(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, cp *ui.GrcControlPage) bool {
	q := r.URL.Query()
	params := gen.ListControlTestsParams{ID: id, PageSize: gen.NewOptInt32(grcControlPageSize)}
	setString(&params.PageToken, q.Get(ui.FieldGrcControlTPage))
	res, err := s.API.ListControlTests(r.Context(), params)
	page, ok := res.(*gen.ControlTestPage)
	if !ok {
		cp.TestsError, ok = s.inPlace(w, r, p, m, i18n.GrcControlProblems, "listControlTests", res, err, i18n.GrcControlTestsRefused,
			"tests-refusal")
		return ok
	}
	for _, t := range page.Items {
		cp.Tests = append(cp.Tests, grcControlTestRow(t))
	}
	cp.TestsMore = grcControlNext(id, q, ui.FieldGrcControlTPage, page.NextPageToken)
	return true
}

// grcControlSignOffs reads a page of the control's sign-offs, the latest
// period first. ok is false when the answer is already written; a
// refusal is shown in their place.
func (s *Server) grcControlSignOffs(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, cp *ui.GrcControlPage) bool {
	q := r.URL.Query()
	params := gen.ListControlSignOffsParams{ID: id, PageSize: gen.NewOptInt32(grcControlPageSize)}
	setString(&params.PageToken, q.Get(ui.FieldGrcControlSPage))
	res, err := s.API.ListControlSignOffs(r.Context(), params)
	page, ok := res.(*gen.ControlSignOffPage)
	if !ok {
		cp.SignOffsError, ok = s.inPlace(w, r, p, m, i18n.GrcControlProblems, "listControlSignOffs", res, err, i18n.GrcControlSignOffsRefused,
			"sign-offs-refusal")
		return ok
	}
	for _, so := range page.Items {
		row := ui.GrcControlSignOffRow{Period: so.Period, Conclusion: labelOf(grcControlConclusions, so.Conclusion), Concluded: so.Conclusion,
			Comment: so.Comment, Status: labelOf(grcControlSignOffs, so.Status), State: so.Status, By: ui.Name{Text: so.SignedByName},
			At: so.SignedAt, Reason: so.WithdrawalReason.Or(""), WithdrawnBy: ui.Name{Text: so.WithdrawnByName.Or("")},
			WithdrawnAt: so.WithdrawnAt.Or(time.Time{})}
		cp.SignOffs = append(cp.SignOffs, row)
	}
	cp.SignOffsMore = grcControlNext(id, q, ui.FieldGrcControlSPage, page.NextPageToken)
	return true
}

// grcControlNext is the page's address with one of its lists' next page,
// "" on the last; what was just done is not said again.
func grcControlNext(id uuid.UUID, q url.Values, name string, token gen.OptString) string {
	next := token.Or("")
	if next == "" {
		return ""
	}
	return ui.GrcControlPath(id.String()) + "?" + with(without(q, ui.FieldGrcControlDone), name, next).Encode()
}
