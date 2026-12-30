package web

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The variance comments (ADR-0058 §10; lane scrclose, PO 2026-12-22): a
// close's comments are a tab of its page (listVarianceComments, oldest
// first as the API orders them), each comment a page of its own
// (getVarianceComment) on which a person who may comment accepts an
// agent's proposal, as it is or with a text of their own, or rejects it
// with a reason (acceptVarianceComment, rejectVarianceComment; If-Match
// the comment's ETag). A person writes a comment on a row of the
// variance report (createVarianceComment), which the API accepts at
// once: the row's link opens the report with the row chosen and its
// form. Citations are not offered by the form (the agent cites entries;
// a person's comment is its text): the form's default.

const permComment = "closing.variance.comment"

// The comment statuses the catalog names, the list's status choices and
// the notices of what was just done.
var (
	varCommentStatuses = map[string]i18n.Key{"proposed": i18n.ClosingCommentStatusProposed, "accepted": i18n.ClosingCommentStatusAccepted,
		"rejected": i18n.ClosingCommentStatusRejected, "superseded": i18n.ClosingCommentStatusSuperseded}
	varCommentDone = map[string]i18n.Key{"accepted": i18n.ClosingCommentDoneAccepted, "rejected": i18n.ClosingCommentDoneRejected,
		"written": i18n.ClosingCommentDoneWritten}
	commentDecided = map[string]string{ui.CommentAccept: "accepted", ui.CommentReject: "rejected"}
)

// commentsPath is a close's comments; varCommentPath one comment's page.
func commentsPath(id uuid.UUID) string { return closePath(id) + ui.CommentsSuffix }

func varCommentPath(id uuid.UUID) string { return ui.VarianceCommentsPath + "/" + id.String() }

// commentTextMax is the most characters a comment's text holds.
const commentTextMax = 120

// varCommentTyped is the variance report as asked for, with the row chosen
// and what the person typed in its comment and what is wrong with it.
type varCommentTyped struct {
	basis, rows, page, account, done string
	text                             string
	textErr                          i18n.Key
}

// rowLinks are a report's ways from its rows to their comments.
type rowLinks struct {
	id      uuid.UUID
	vp      ui.VariancePage
	page    string
	explain bool // the person may write a comment and the close still changes
}

// query is the report's own query with key set to value.
func (l rowLinks) query(key, value string) url.Values {
	q := url.Values{ui.FieldBasis: {l.vp.Basis}, ui.FieldRows: {l.vp.Rows}, "page": {l.page}}
	q.Set(key, value)
	return q
}

// of are a row's comments of the report's basis and the report with the
// row chosen to explain ("" when the person may not).
func (l rowLinks) of(account uuid.UUID) (string, string) {
	comments := ui.ListPath(commentsPath(l.id), url.Values{ui.FieldAccount: {account.String()}, ui.FieldBasis: {l.vp.Basis}})
	if !l.explain {
		return comments, ""
	}
	return comments, ui.ListPath(variancesPath(l.id), l.query(ui.FieldExplain, account.String())) + "#" + ui.CommentFormID
}

// commentFormOf is the comment form of the row chosen, when it is on the
// page and the person may write one: nil otherwise.
func commentFormOf(page gen.PeriodCloseVariancePage, p *person, l rowLinks, t varCommentTyped) *ui.VarCommentForm {
	if !l.explain || t.account == "" {
		return nil
	}
	for _, v := range page.Items {
		if v.AccountID.String() == t.account {
			return &ui.VarCommentForm{Action: commentsPath(l.id), CSRF: p.CSRF, Key: uuid.NewString(), Basis: l.vp.Basis, AccountID: t.account,
				Account: codeName(v.AccountNumber, v.AccountName), Rows: l.vp.Rows, Page: l.page, Text: t.text, TextError: t.textErr}
		}
	}
	return nil
}

// writeComment writes the person's comment on the row the form names
// (createVarianceComment): done, the report says so with the row's
// comment; refused, the report is rendered again with the refusal and
// the text typed.
func (s *Server) writeComment(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	key, ok := s.formKey(w, r, variancesPath(id), i18n.ClosingCloseBack)
	if !ok {
		return
	}
	t := varCommentTyped{basis: r.PostForm.Get(ui.FieldBasis), rows: r.PostForm.Get(ui.FieldRows), account: r.PostForm.Get(ui.FieldAccount),
		page: r.PostForm.Get(ui.FieldPage), text: r.PostForm.Get(ui.FieldComment)}
	account, err := uuid.Parse(t.account)
	if err != nil || !variancePattern.MatchString(t.basis) {
		s.notTheForm(w, r, variancesPath(id), i18n.ClosingCloseBack)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	if t.textErr = commentTextError(t.text); t.textErr != "" {
		s.showVariances(w, r, p, m, id, http.StatusUnprocessableEntity, t, nil)
		return
	}
	res, err := s.API.CreateVarianceComment(r.Context(), &gen.VarianceCommentInput{CloseID: id, Basis: t.basis, AccountID: account,
		Text: strings.TrimSpace(t.text)}, gen.CreateVarianceCommentParams{IdempotencyKey: key})
	if _, done := res.(*gen.ProposeVarianceCommentCreatedHeaders); done {
		q := url.Values{ui.FieldBasis: {t.basis}, ui.FieldRows: {t.rows}, "done": {"written"}}
		if t.page != "" {
			q.Set(ui.FieldPage, t.page) // back to the page of the row explained
		}
		http.Redirect(w, r, ui.ListPath(variancesPath(id), q), http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "createVarianceComment", res, err); show {
		s.showVariances(w, r, p, m, id, int(prob.Status), t, explainIn(i18n.ClosingProblems, i18n.ClosingCommentWriteRefused, prob, m))
	}
}

// commentTextError is what is wrong with a comment's text: none, or
// more than the API takes.
func commentTextError(text string) i18n.Key {
	if strings.TrimSpace(text) == "" {
		return i18n.ClosingCommentTextNeeded
	}
	return reasonError(text, false)
}

// closeComments is a close's comments (listVarianceComments), oldest
// first, filtered by the status, basis and account the query names.
func (s *Server) closeComments(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	pc, _, ok := s.readClose(w, r, p, m, id)
	if !ok {
		return
	}
	q := r.URL.Query()
	h := closeHeader(pc, false)
	h.Tabs[0].Current, h.Tabs[2].Current = false, true
	l := ui.VarCommentList{Header: h, Action: commentsPath(id), Back: closePath(id), Status: q.Get(ui.FieldStatus), Basis: q.Get(ui.FieldBasis),
		Account: q.Get(ui.FieldAccount), ReportOfAll: ui.ListPath(commentsPath(id), with(q, ui.FieldAccount, ""))}
	status := http.StatusOK
	if params, valid := commentParams(id, q); !valid {
		l.Invalid, status = true, http.StatusBadRequest
	} else {
		res, err := s.API.ListVarianceComments(r.Context(), params)
		page, ok := res.(*gen.VarianceCommentPage)
		if !ok {
			prob, show := s.refusal(w, r, p, "listVarianceComments", res, err)
			if !show {
				return
			}
			l.Refusal, status = explainIn(i18n.ClosingProblems, i18n.ClosingCommentsRefusedTitle, prob, m), int(prob.Status)
		} else {
			l.Rows = commentRows(page.Items)
			if next := page.NextPageToken.Or(""); next != "" {
				l.More = ui.ListPath(commentsPath(id), with(q, "page", next))
			}
		}
	}
	s.render(w, r, status, ui.VarianceComments(s.page(i18n.ClosingCommentsTitle, ui.ClosingPath, p, m), l))
}

// commentParams are the API's filters the query asks for, and whether
// its account is an id and its basis one as the contract writes it.
func commentParams(id uuid.UUID, q url.Values) (gen.ListVarianceCommentsParams, bool) {
	params := gen.ListVarianceCommentsParams{CloseID: gen.NewOptUUID(id), PageSize: gen.NewOptInt32(closingPageSize)}
	var valid bool
	params.AccountID, valid = idParam(q.Get(ui.FieldAccount))
	if v := q.Get(ui.FieldBasis); v != "" {
		params.Basis, valid = gen.NewOptString(v), valid && variancePattern.MatchString(v)
	}
	if v := q.Get(ui.FieldStatus); v != "" {
		params.Status, valid = gen.NewOptString(v), valid && variancePattern.MatchString(v)
	}
	if v := q.Get("page"); v != "" {
		params.PageToken = gen.NewOptString(v)
	}
	return params, valid
}

// commentRows are a page of comments as the list shows them, each
// comment's text cut to its start.
func commentRows(items []gen.VarianceComment) []ui.VarCommentRow {
	out := make([]ui.VarCommentRow, 0, len(items))
	for _, c := range items {
		out = append(out, ui.VarCommentRow{Path: varCommentPath(c.ID), Account: codeName(c.AccountNumber, c.AccountName),
			Basis: labelOf(varianceBases, c.Basis), Status: labelOf(varCommentStatuses, c.Status), Stale: c.Stale.Or(false), Text: shortText(c.Text),
			Author: ui.Name{Text: c.AuthorName, Agent: c.AuthorKind == "agent"}, Variance: moneyOf(c.Variance), Created: c.CreatedAt})
	}
	return out
}

// shortText is a text's first commentTextMax characters, an ellipsis
// marking the rest.
func shortText(text string) string {
	runes := []rune(text)
	if len(runes) <= commentTextMax {
		return text
	}
	return string(runes[:commentTextMax]) + "…"
}

// varianceComment is a comment's page.
func (s *Server) varianceComment(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.varShowComment(w, r, p, m, id, http.StatusOK, closeTyped{}, nil)
}

// varShowComment reads the comment (getVarianceComment) and renders its page
// with status: for a proposal, its acceptance and rejection fresh (the
// comment's current ETag, new idempotency keys) holding what the person
// typed, and the API's refusal of what they asked.
func (s *Server) varShowComment(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, status int, t closeTyped, refused *ui.Refusal) {
	res, err := s.API.GetVarianceComment(r.Context(), gen.GetVarianceCommentParams{ID: id})
	got, ok := res.(*gen.GetVarianceCommentOKHeaders)
	if !ok {
		s.unread(w, r, p, m, unreadable{op: "getVarianceComment", res: res, err: err, title: i18n.ClosingCommentTitle, nav: ui.ClosingPath,
			heading: i18n.ClosingCommentRefusedTitle, backText: i18n.ClosingBack})
		return
	}
	cp := commentPage(got.Response, m)
	cp.Done, cp.Refusal = varCommentDone[r.URL.Query().Get("done")], refused
	switch {
	case got.Response.Status != "proposed":
	case m.may(permComment):
		tag := got.ETag.Or(etag.Format(got.Response.Version))
		cp.Accept = &ui.RejectForm{Action: varCommentPath(id) + "/" + ui.CommentAccept, CSRF: p.CSRF, ETag: tag, Key: uuid.NewString()}
		cp.Reject = &ui.RejectForm{Action: varCommentPath(id) + "/" + ui.CommentReject, CSRF: p.CSRF, ETag: tag, Key: uuid.NewString()}
		typed := map[string]*ui.RejectForm{ui.CommentAccept: cp.Accept, ui.CommentReject: cp.Reject}[t.verb]
		if typed != nil {
			typed.Text, typed.TextError = t.text, t.textErr
		}
	default:
		cp.Why = i18n.ClosingCommentNotYours
	}
	s.render(w, r, status, ui.VarianceComment(s.page(i18n.ClosingCommentTitle, ui.ClosingPath, p, m), cp))
}

// commentPage is a comment as its page shows it.
func commentPage(c gen.VarianceComment, m me) ui.VarCommentPage {
	cp := ui.VarCommentPage{Close: closePath(c.CloseID), Comments: commentsPath(c.CloseID), Company: codeName(c.CompanyCode, c.CompanyName),
		Year: c.FiscalYear, Period: c.FiscalPeriod, Account: codeName(c.AccountNumber, c.AccountName), Basis: labelOf(varianceBases, c.Basis),
		Status: labelOf(varCommentStatuses, c.Status), Stale: c.Stale.Or(false), Edited: c.Edited, Text: c.Text, ProposedText: c.ProposedText.Or(""),
		Author: ui.Name{Text: c.AuthorName, Agent: c.AuthorKind == "agent"}, Actual: moneyOf(c.Actual), Comparison: moneyOf(c.Comparison),
		Variance: moneyOf(c.Variance), Created: c.CreatedAt, DecidedBy: c.DecidedByName.Or(""), DecidedAt: instantOf(c.DecidedAt),
		Reason: c.DecisionReason.Or(""), Audit: auditLink(m, c.ID)}
	if session, ok := c.SessionID.Get(); ok {
		cp.Session = sessionLink(m, session)
	}
	for _, cited := range c.Citations {
		cp.Citations = append(cp.Citations, ui.Citation{Number: cited.DocumentNumber, Year: cited.FiscalYear, Posting: cited.PostingDate,
			Path: entryPath(cited.JournalEntryID)})
	}
	return cp
}

// varDecideComment accepts or rejects the agent's proposal
// (acceptVarianceComment, rejectVarianceComment): done, the comment's
// page says so; refused, it is rendered again with the refusal and the
// text typed.
func (s *Server) varDecideComment(verb string) func(http.ResponseWriter, *http.Request, *person) {
	return func(w http.ResponseWriter, r *http.Request, p *person) {
		id, err := uuid.Parse(r.PathValue("id"))
		if err != nil {
			s.notFound(w, r)
			return
		}
		ifMatch, key, ok := s.formFields(w, r, varCommentPath(id), i18n.ClosingCloseBack)
		if !ok {
			return
		}
		m, ok := s.whoami(w, r, p)
		if !ok {
			return
		}
		t := closeTyped{verb: verb, text: r.PostForm.Get(ui.FieldComment)}
		if t.textErr = reasonError(t.text, verb == ui.CommentReject); t.textErr != "" {
			s.varShowComment(w, r, p, m, id, http.StatusUnprocessableEntity, t, nil)
			return
		}
		res, err := s.varSendCommentDecision(r.Context(), id, ifMatch, key, t)
		if _, done := res.(*gen.AcceptVarianceCommentOKHeaders); done {
			http.Redirect(w, r, varCommentPath(id)+"?done="+commentDecided[verb], http.StatusSeeOther)
			return
		}
		if prob, show := s.refusal(w, r, p, commentOps[verb].ID, res, err); show {
			s.varShowComment(w, r, p, m, id, int(prob.Status), t, explainIn(i18n.ClosingProblems, i18n.ClosingCommentRefusedTitle, prob, m))
		}
	}
}

// varSendCommentDecision sends the decision: an acceptance with the text typed in
// place of the agent's, or as it is when none was; a rejection with its
// reason.
func (s *Server) varSendCommentDecision(ctx context.Context, id uuid.UUID, ifMatch, key string, t closeTyped) (any, error) {
	text := strings.TrimSpace(t.text)
	if t.verb == ui.CommentReject {
		return s.API.RejectVarianceComment(ctx, &gen.ReasonInput{Reason: text}, gen.RejectVarianceCommentParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	}
	var body gen.OptVarianceCommentAccept
	if text != "" {
		body = gen.NewOptVarianceCommentAccept(gen.VarianceCommentAccept{Text: gen.NewOptString(text)})
	}
	return s.API.AcceptVarianceComment(ctx, body, gen.AcceptVarianceCommentParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
}

// The comments' reads and decisions, each hidden by its x-permission;
// the decisions are people's alone.
var (
	varOpComment = []Operation{opMe, {ID: "getVarianceComment", HiddenBy: permReadCloses}}
	opVariances  = []Operation{opMe, opGetClose, {ID: "listPeriodCloseVariances", HiddenBy: permReadCloses}}
	commentOps   = map[string]Operation{
		ui.CommentAccept: {ID: "acceptVarianceComment", HiddenBy: permComment, HumanOnly: true},
		ui.CommentReject: {ID: "rejectVarianceComment", HiddenBy: permComment, HumanOnly: true},
	}
)

// commentRoutes routes the comments' pages and forms (closingRoutes).
func (s *Server) commentRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.ClosingPath+"/{id}"+ui.CommentsSuffix, s.signedIn(s.closeComments))
	route("POST "+ui.ClosingPath+"/{id}"+ui.CommentsSuffix, s.signedIn(s.csrf(s.writeComment)))
	route("GET "+ui.VarianceCommentsPath+"/{id}", s.signedIn(s.varianceComment))
	for verb := range commentOps {
		route("POST "+ui.VarianceCommentsPath+"/{id}/"+verb, s.signedIn(s.csrf(s.varDecideComment(verb))))
	}
}

// commentScreens are the operations of the comments' routes
// (closingScreens).
func commentScreens(screens map[string][]Operation) {
	screens["GET /closing/{id}/comments"] = []Operation{opMe, opGetClose, {ID: "listVarianceComments", HiddenBy: permReadCloses}}
	screens["POST /closing/{id}/comments"] = append([]Operation{{ID: "createVarianceComment", HiddenBy: permComment, HumanOnly: true}}, opVariances...)
	screens["GET /variance-comments/{id}"] = varOpComment
	for verb, op := range commentOps {
		screens["POST /variance-comments/{id}/"+verb] = append([]Operation{op}, varOpComment...)
	}
}
