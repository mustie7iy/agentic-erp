package web

import (
	"cmp"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The comments on the forecast variance (listForecastVarianceComments,
// createForecastVarianceComment, getForecastVarianceComment and the
// decision on the forecast agent's proposals,
// acceptForecastVarianceCommentProposal and
// rejectForecastVarianceCommentProposal), ADR-0051 §11; lane scrcash, PO
// 2026-12-22. Every write is a real form with its own idempotency key; a
// decision is sent at the comment's ETag. The agent's proposal itself
// (proposeForecastVarianceComment) is the agent's call, not a screen's.

// commentPageSize is how many comments a page lists.
const commentPageSize = 25

// commentStatuses are the comments' list's tabs, every status first.
var commentStatuses = []string{"", "proposed", "accepted", "rejected"}

// The notices of a comment's page.
var commentDone = map[string]i18n.Key{"saved": i18n.CashCommentSaved, "accepted": i18n.CashCommentAcceptedDone, "rejected": i18n.CashCommentRejectedDone}

// commentPath is a comment's page.
func commentPath(id uuid.UUID) string { return ui.CashCommentPath(id.String()) }

// cashComments are the comments on the variance, newest first, of the
// status and company the address names.
func (s *Server) cashComments(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	l := ui.CommentList{Tabs: statusTabsOf(ui.CashCommentsFor, q, commentStatuses, ui.CashCommentStatuses, i18n.CashCommentsAll),
		Companies: companyOptions(s.companies(ctx, m), q.Get(ui.FieldCompany)), Status: q.Get(ui.FieldStatus),
		Variance: ui.CashFor(ui.CashVariancePath, url.Values{ui.FieldCompany: {q.Get(ui.FieldCompany)}})}
	params := gen.ListForecastVarianceCommentsParams{Status: optional(l.Status), PageSize: gen.NewOptInt32(commentPageSize),
		PageToken: optional(q.Get("page"))}
	var companyOK bool
	params.LegalEntityID, companyOK = idParam(q.Get(ui.FieldCompany))
	status := http.StatusOK
	if l.Invalid = !companyOK; l.Invalid {
		status = http.StatusBadRequest
	} else {
		res, err := s.API.ListForecastVarianceComments(ctx, params)
		page, isPage := res.(*gen.ForecastVarianceCommentPage)
		if !isPage {
			prob, show := s.refusal(w, r, p, "listForecastVarianceComments", res, err)
			if !show {
				return
			}
			l.Refusal, status = explainIn(i18n.CashProblems, i18n.CashCommentsRefusedTitle, prob, m), int(prob.Status)
		} else {
			for _, c := range page.Items {
				l.Rows = append(l.Rows, ui.CommentRow{Path: commentPath(c.ID), Created: c.CreatedAt, Company: c.CompanyCode, From: c.From, To: c.To,
					Lag: c.Lag, Item: c.LiquidityItem.Or(""), Text: c.Text, Status: labelOf(ui.CashCommentStatuses, c.Status)})
			}
			if next := page.NextPageToken.Or(""); next != "" {
				l.More = ui.CashCommentsFor(with(q, "page", next))
			}
		}
	}
	s.render(w, r, status, ui.CashComments(s.page(i18n.CashCommentsTitle, ui.CashPath, p, m), l))
}

// commentMay reads the signed-in person; ok is false when the answer is
// written: the API's own, or, for a person who may not comment, the page
// that says so with 403 and no form.
func (s *Server) commentMay(w http.ResponseWriter, r *http.Request, p *person) (me, bool) {
	m, ok := s.whoami(w, r, p)
	if ok && !m.may(permCommentVariance) {
		s.render(w, r, http.StatusForbidden, ui.NewCashComment(s.page(i18n.CashCommentNewTitle, ui.CashPath, p, m), ui.CommentForm{Barred: true}))
		return m, false
	}
	return m, ok
}

// commentRow is the row a comment explains as a form names it; ok is
// false when it is not one the variance's page could have named.
func commentRow(v url.Values) (ui.CommentForm, gen.ForecastVarianceCommentCreate, bool) {
	f := ui.CommentForm{Company: v.Get(ui.FieldCompany), From: v.Get(ui.FieldFrom), To: v.Get(ui.FieldTo), Lag: cmp.Or(v.Get(ui.FieldLag), "7"),
		Item: strings.TrimSpace(v.Get(ui.FieldItem)), Unclassified: v.Get(ui.FieldUnclassified) == "true"}
	company, errCompany := uuid.Parse(f.Company)
	from, _ := dateParam(f.From)
	to, _ := dateParam(f.To)
	lag, errLag := strconv.ParseInt(f.Lag, 10, 32)
	body := gen.ForecastVarianceCommentCreate{LegalEntityID: company, From: from.Value, To: to.Value, Lag: gen.NewOptInt32(int32(lag)),
		LiquidityItem: optional(f.Item), Unclassified: flagged(f.Unclassified)}
	return f, body, errCompany == nil && from.Set && to.Set && errLag == nil && (f.Item == "") == f.Unclassified
}

// newCashComment is the form of a comment on the row the address names.
func (s *Server) newCashComment(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.commentMay(w, r, p)
	if !ok {
		return
	}
	f, _, valid := commentRow(r.URL.Query())
	s.showCommentForm(w, r, p, m, f, uuid.NewString(), valid, http.StatusOK)
}

// showCommentForm renders the form with status; a row the variance could
// not have named is refused with 400 and the way back to the variance.
func (s *Server) showCommentForm(w http.ResponseWriter, r *http.Request, p *person, m me, f ui.CommentForm, key string, valid bool, status int) {
	f.CSRF, f.Key = p.CSRF, key
	if valid {
		f.CompanyName = s.companies(r.Context(), m)[uuid.MustParse(f.Company)]
		f.Variance = ui.CashFor(ui.CashVariancePath, url.Values{ui.FieldCompany: {f.Company}, ui.FieldFrom: {f.From}, ui.FieldTo: {f.To},
			ui.FieldLag: {f.Lag}})
	} else {
		f.Refusal, status = &ui.Refusal{Title: i18n.CashCommentRefusedTitle, Message: i18n.CashCommentRowInvalid}, http.StatusBadRequest
	}
	s.render(w, r, status, ui.NewCashComment(s.page(i18n.CashCommentNewTitle, ui.CashPath, p, m), f))
}

// createCashComment saves the person's comment: done, its page says so;
// refused, the form says why and keeps the text.
func (s *Server) createCashComment(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.CashVariancePath, i18n.CashBack)
	if !ok {
		return
	}
	m, ok := s.commentMay(w, r, p)
	if !ok {
		return
	}
	f, body, valid := commentRow(r.PostForm)
	f.Text = strings.TrimSpace(r.PostForm.Get(ui.FieldComment))
	if n := utf8.RuneCountInString(f.Text); valid && (n == 0 || n > maxComment) {
		f.TextError = i18n.CashCommentTextNeeded
		s.showCommentForm(w, r, p, m, f, key, valid, http.StatusUnprocessableEntity)
		return
	}
	if !valid {
		s.showCommentForm(w, r, p, m, f, key, valid, http.StatusBadRequest)
		return
	}
	body.Text = f.Text
	res, err := s.API.CreateForecastVarianceComment(r.Context(), &body, gen.CreateForecastVarianceCommentParams{IdempotencyKey: key})
	if got, ok := res.(*gen.CreateForecastVarianceCommentCreatedHeaders); ok {
		http.Redirect(w, r, commentPath(got.Response.ID)+"?done=saved", http.StatusSeeOther) // #nosec G710 -- a fixed path and a UUID
		return
	}
	if prob, show := s.refusal(w, r, p, "createForecastVarianceComment", res, err); show {
		// The API keeps its refusal under the key: what is sent again,
		// corrected, is another request.
		f.Refusal = explainIn(i18n.CashWriteProblems, i18n.CashCommentRefusedTitle, prob, m)
		s.showCommentForm(w, r, p, m, f, uuid.NewString(), true, int(prob.Status))
	}
}

// cashComment is a comment's page.
func (s *Server) cashComment(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showComment(w, r, p, m, id, http.StatusOK, commentTyped{}, nil)
}

// commentTyped is what the person typed in a decision's form the API or
// the workspace refused: its verb, the text and what is wrong with it.
type commentTyped struct {
	verb, text string
	textErr    i18n.Key
}

// showComment reads the comment (getForecastVarianceComment) and renders
// its page with status: while proposed, the decisions for a person who
// may comment, the one refused as the person sent it.
func (s *Server) showComment(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, status int, t commentTyped, refusal *ui.Refusal) {
	res, err := s.API.GetForecastVarianceComment(r.Context(), gen.GetForecastVarianceCommentParams{ID: id})
	got, ok := res.(*gen.GetForecastVarianceCommentOKHeaders)
	if !ok {
		s.unread(w, r, p, m, unreadable{op: "getForecastVarianceComment", res: res, err: err, title: i18n.CashCommentTitle, nav: ui.CashCommentsPath,
			heading: i18n.CashCommentRefusedRead, backText: i18n.CashBack})
		return
	}
	c := got.Response
	cp := ui.CommentPage{Status: labelOf(ui.CashCommentStatuses, c.Status), Company: c.CompanyCode, From: c.From, To: c.To, Lag: c.Lag,
		Item: c.LiquidityItem.Or(""), ItemName: c.LiquidityItemName.Or(""), SnapshotDate: c.SnapshotDate, Text: c.Text,
		ProposedText: c.ProposedText.Or(""), Agent: c.SessionID.Set, CreatedAt: c.CreatedAt, CreatedBy: c.CreatedBy.String(),
		DecidedBy: optionalID(c.DecidedBy), DecidedAt: instantOf(c.DecidedAt), Reason: c.DecisionReason.Or(""),
		Done: commentDone[r.URL.Query().Get("done")], Refusal: refusal,
		Variance: ui.CashFor(ui.CashVariancePath, url.Values{ui.FieldCompany: {c.LegalEntityID.String()}, ui.FieldFrom: {c.From.Format("2006-01-02")},
			ui.FieldTo: {c.To.Format("2006-01-02")}, ui.FieldLag: {strconv.Itoa(int(c.Lag))}})}
	if m.may(permReadCashForecast) {
		cp.Snapshot = snapshotPath(c.SnapshotID)
	}
	for _, ci := range c.Citations {
		cp.Citations = append(cp.Citations, docRefOf(ci.Kind, ci.ID, "", m))
	}
	if c.Status == "proposed" && m.may(permCommentVariance) {
		etag, action := got.ETag.Or(""), commentPath(id)
		cp.Accept = &ui.AcceptCommentForm{Action: action + "/" + ui.CommentAccept, CSRF: p.CSRF, ETag: etag, Key: uuid.NewString()}
		cp.Reject = &ui.RejectForm{Action: action + "/" + ui.CommentReject, CSRF: p.CSRF, ETag: etag, Key: uuid.NewString()}
		switch t.verb {
		case ui.CommentAccept:
			cp.Accept.Text, cp.Accept.TextError = t.text, t.textErr
		case ui.CommentReject:
			cp.Reject.Text, cp.Reject.TextError = t.text, t.textErr
		}
	}
	s.render(w, r, status, ui.CashComment(s.page(i18n.CashCommentTitle, ui.CashPath, p, m), cp))
}

// optionalID is an id the API may leave out, as text.
func optionalID(id gen.OptUUID) string {
	if v, ok := id.Get(); ok {
		return v.String()
	}
	return ""
}

// decideComment accepts or rejects the agent's proposal: done, its page
// says so; refused, the page says why and keeps the text.
func (s *Server) decideComment(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	verb := r.PathValue("verb")
	if err != nil || (verb != ui.CommentAccept && verb != ui.CommentReject) {
		s.notFound(w, r)
		return
	}
	ifMatch, key, ok := s.formFields(w, r, commentPath(id), i18n.CashBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	t := commentTyped{verb: verb, text: strings.TrimSpace(r.PostForm.Get(ui.FieldComment))}
	if verb == ui.CommentReject {
		t.textErr = reasonError(t.text, true)
	} else if utf8.RuneCountInString(t.text) > maxComment {
		t.textErr = i18n.CashCommentOwnTextLong
	}
	if t.textErr != "" {
		s.showComment(w, r, p, m, id, http.StatusUnprocessableEntity, t, nil)
		return
	}
	res, err := s.sendCommentDecision(r, id, t, ifMatch, key)
	if _, ok := res.(*gen.AcceptForecastVarianceCommentProposalOKHeaders); ok {
		http.Redirect(w, r, commentPath(id)+"?done="+verb+"ed", http.StatusSeeOther)
		return
	}
	op := "acceptForecastVarianceCommentProposal"
	if verb == ui.CommentReject {
		op = "rejectForecastVarianceCommentProposal"
	}
	if prob, show := s.refusal(w, r, p, op, res, err); show {
		s.showComment(w, r, p, m, id, int(prob.Status), t, explainIn(i18n.CashWriteProblems, i18n.CashCommentDecideRefused, prob, m))
	}
}

// sendCommentDecision sends the decision; both answer with the comment.
func (s *Server) sendCommentDecision(r *http.Request, id uuid.UUID, t commentTyped, ifMatch, key string) (any, error) {
	if t.verb == ui.CommentReject {
		return s.API.RejectForecastVarianceCommentProposal(r.Context(), &gen.ReasonInput{Reason: t.text},
			gen.RejectForecastVarianceCommentProposalParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	}
	var body gen.OptForecastVarianceCommentAccept
	if t.text != "" {
		body = gen.NewOptForecastVarianceCommentAccept(gen.ForecastVarianceCommentAccept{Text: gen.NewOptString(t.text)})
	}
	return s.API.AcceptForecastVarianceCommentProposal(r.Context(), body,
		gen.AcceptForecastVarianceCommentProposalParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
}
