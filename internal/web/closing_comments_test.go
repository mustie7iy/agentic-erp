package web

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// commentRecorder answers a comment's write with status and body and
// records what was sent: the method and path, If-Match, whether the
// idempotency key is one, and the body.
func commentRecorder(t *testing.T, sent *[]string, status int, body string) http.HandlerFunc {
	t.Helper()
	return func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("the stub: %v", err)
		}
		*sent = append(*sent, fmt.Sprint(r.Method, " ", r.URL.Path, " ", r.Header.Get("If-Match"), " ", uuid.Validate(r.Header.Get("Idempotency-Key")) == nil,
			" ", strings.TrimSpace(string(raw))))
		w.Header().Set("ETag", `"5"`)
		answer(status, body)(w, r)
	}
}

// stubbedComment is an agent's proposal on the close's office supplies,
// citing an entry, in the status.
func stubbedComment(id, closeID, account uuid.UUID, status string) gen.VarianceComment {
	day := time.Date(2026, 4, 2, 9, 0, 0, 0, time.UTC)
	return gen.VarianceComment{ID: id, CloseID: closeID, CompanyCode: "2000", CompanyName: "Acme GmbH", FiscalYear: 2026, FiscalPeriod: 3, Basis: "plan",
		AccountID: account, AccountNumber: "520000", AccountName: "Office supplies", Text: "The new office was furnished in March.", AuthorKind: "agent",
		AuthorName: "Close agent", Actual: eur("350.00"), Comparison: eur("100.00"), Variance: eur("250.00"), Status: status, Version: 4,
		CreatedAt: day, UpdatedAt: day, Citations: []gen.VarianceCitation{{JournalEntryID: closeID, FiscalYear: 2026, DocumentNumber: "100000042",
			PostingDate: day}}}
}

// TestVarianceCommentsStubbed: a row of the report leads to its comments
// and, for a person who may comment, to its explanation, whose form
// writes the comment the API accepts at once; the close's comments are
// listed as the API orders them, filtered as asked; and what is not
// valid or refused is said, the text kept.
func TestVarianceCommentsStubbed(t *testing.T) {
	cs, b, token := newClosingStub(t)
	cs.st.routes["GET /v1/me"] = answer(200, meJSON(permReadCloses, permManageCloses, permComment, permReadEntries))
	account := uuid.Nil
	report := variancesPath(cs.close)
	page := b.get(report + "?basis=plan").page(t)
	holds(t, "the row's links", page.raw, commentsPath(cs.close)+"?account_id="+account.String()+"&amp;basis=plan",
		"explain="+account.String()+"#variance-comment")
	form := b.get(report + "?basis=plan&explain=" + account.String()).page(t)
	holds(t, "the row's form", form.mainText(), "Explain the row", "520000 Office supplies")
	holds(t, "the row's form", form.raw, `action="`+commentsPath(cs.close)+`"`)

	var sent []string
	created := stubbedComment(uuid.New(), cs.close, account, "accepted")
	cs.st.routes["POST /v1/variance-comments"] = commentRecorder(t, &sent, 201, mustJSON(t, &created))
	post := func(fields url.Values) response {
		fields.Set("csrf_token", token)
		fields.Set("idempotency_key", uuid.NewString())
		return b.do(http.MethodPost, commentsPath(cs.close), fields)
	}
	r := post(url.Values{"basis": {"plan"}, "account_id": {account.String()}, "comment": {" Furnished "}, "rows": {ui.RowsRequiring}})
	if want := report + "?basis=plan&done=written&rows=requires_comment"; r.status != http.StatusSeeOther || r.location() != want {
		t.Errorf("written: got %d to %q, want 303 to %q", r.status, r.location(), want)
	}
	if len(sent) != 1 || !strings.Contains(sent[0], `"text":"Furnished"`) || !strings.Contains(sent[0], `"basis":"plan"`) ||
		!strings.HasPrefix(sent[0], "POST /v1/variance-comments  true ") {
		t.Errorf("sent: got %q, want the comment with its basis and text", sent)
	}
	holds(t, "written", b.get(r.location()).page(t).mainText(), "The comment is saved")
	r = post(url.Values{"basis": {"plan"}, "account_id": {account.String()}, "comment": {"Furnished"}, "page": {"t2"}})
	if want := report + "?basis=plan&done=written&page=t2"; r.location() != want {
		t.Errorf("written on page t2: got %q, want %q", r.location(), want)
	}

	sent = nil
	for name, tc := range map[string]struct {
		text, says string
	}{"no text": {"  ", "Enter the comment."}, "a text too long": {strings.Repeat("x", 2001), "at most 2,000 characters"}} {
		t.Run(name, func(t *testing.T) {
			r := post(url.Values{"basis": {"plan"}, "account_id": {account.String()}, "comment": {tc.text}})
			status(t, name, r, http.StatusUnprocessableEntity)
			holds(t, name, r.page(t).mainText(), tc.says)
		})
	}
	status(t, "a row that is none", post(url.Values{"basis": {"plan"}, "account_id": {"x"}, "comment": {"Furnished"}}), http.StatusBadRequest)
	status(t, "a basis that is none", post(url.Values{"basis": {"Plan!"}, "account_id": {account.String()}, "comment": {"Furnished"}}), http.StatusBadRequest)
	if len(sent) != 0 {
		t.Errorf("forms that are not valid: got %q sent, want none", sent)
	}
	cs.st.routes["POST /v1/variance-comments"] = answer(422, problemJSON(422, "closing.variance_row_unknown"))
	r = post(url.Values{"basis": {"plan"}, "account_id": {account.String()}, "comment": {"Furnished in March"}})
	status(t, "refused", r, http.StatusUnprocessableEntity)
	holds(t, "refused", r.page(t).mainText(), "The comment was not saved", "is not a row of the close's variance report", "Furnished in March")

	refusedOnPage(t, post, account)
	if q := cs.st.queries[len(cs.st.queries)-1]; q.Get("page_token") != "t2" {
		t.Errorf("the refused form's report: asked for %v, want page_token t2", q)
	}
	if got := b.get(report + "?basis=plan&page=t2&explain=" + uuid.NewString()).body; strings.Contains(got, "Explain the row") {
		t.Error("a row not on the page: got its explanation offered")
	}
	if q := cs.st.queries[len(cs.st.queries)-1]; q.Get("page_token") != "t2" {
		t.Errorf("the report's next page: asked for %v, want page_token t2", q)
	}
	cs.st.routes["GET /v1/me"] = answer(200, meJSON(permReadCloses, permReadEntries))
	if got := b.get(report + "?basis=plan&explain=" + account.String()).body; strings.Contains(got, "explain=") || strings.Contains(got, "Explain the row") {
		t.Error("a person who may not comment: got the explanation offered")
	}
}

// refusedOnPage: the comment form of a row on the report's second page
// carries the page, so a text the screen refuses renders that page again
// with the form, its error and the text, and a comment written returns
// to it.
func refusedOnPage(t *testing.T, post func(url.Values) response, account uuid.UUID) {
	t.Helper()
	long := strings.Repeat("y", 2001)
	r := post(url.Values{"basis": {"plan"}, "account_id": {account.String()}, "comment": {long}, "page": {"t2"}})
	status(t, "too long on page t2", r, http.StatusUnprocessableEntity)
	page := r.page(t)
	holds(t, "too long on page t2", page.mainText(), "Explain the row", "at most 2,000 characters")
	holds(t, "too long on page t2", page.raw, `name="page" type="hidden" value="t2"`, long)
}

// TestCloseCommentsStubbed: the close's comments, asked for with its
// filters, each linked to its page with the start of its text, a stale
// one said so; filters that are not valid and the API's refusal are
// said.
func TestCloseCommentsStubbed(t *testing.T) {
	cs, b, _ := newClosingStub(t)
	account := uuid.New()
	long := stubbedComment(uuid.New(), cs.close, account, "proposed")
	long.Text = strings.Repeat("é", 130)
	stale := stubbedComment(uuid.New(), cs.close, account, "accepted")
	stale.AuthorKind, stale.AuthorName, stale.Stale = "human", "Carla Controller", gen.NewOptBool(true)
	odd := stubbedComment(uuid.New(), cs.close, account, "withdrawn")
	cs.st.routes["GET /v1/variance-comments"] = answerOf(t, &gen.VarianceCommentPage{Items: []gen.VarianceComment{long, stale, odd},
		NextPageToken: gen.NewOptString("c2")})
	list := commentsPath(cs.close)
	before := len(cs.st.queries)
	page := b.get(list + "?account_id=" + account.String() + "&basis=plan&status=proposed").page(t)
	holds(t, "the comments", page.mainText(), "Variance comments", "Oldest first", strings.Repeat("é", 120)+"…", "Carla Controller", "Comment out of date",
		"withdrawn", "One account")
	holds(t, "the comments", page.raw, `href="`+varCommentPath(long.ID)+`"`, "page=c2")
	q := cs.st.queries[len(cs.st.queries)-1]
	for k, want := range map[string]string{"close_id": cs.close.String(), "account_id": account.String(), "basis": "plan", "status": "proposed"} {
		if got := q.Get(k); got != want {
			t.Errorf("asked for %s: got %q, want %q", k, got, want)
		}
	}
	if len(cs.st.queries) == before {
		t.Error("the list: the API was not asked")
	}
	for name, query := range map[string]string{"an account that is none": "?account_id=x", "a basis that is none": "?basis=Plan!",
		"a status that is none": "?status=Accepted!"} {
		t.Run(name, func(t *testing.T) {
			status(t, name, b.get(list+query), http.StatusBadRequest)
		})
	}
	cs.st.routes["GET /v1/variance-comments"] = answer(403, problemJSON(403, "identity.permission_missing"))
	status(t, "refused", b.get(list), http.StatusForbidden)
	cs.st.routes["GET /v1/variance-comments"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "unavailable", b.get(list), http.StatusServiceUnavailable)
	cs.st.routes["GET /v1/variance-comments"] = answerOf(t, &gen.VarianceCommentPage{})
	holds(t, "none", b.get(list+"?page=t2").page(t).mainText(), "No comments")
	if q := cs.st.queries[len(cs.st.queries)-1]; q.Get("page_token") != "t2" {
		t.Errorf("the next page: asked for %v, want page_token t2", q)
	}
	cs.st.routes["GET /v1/period-closes/"] = answer(404, problemJSON(404, "request.not_found"))
	status(t, "a close unknown", b.get(list), http.StatusNotFound)
}

// TestVarianceCommentStubbed: an agent's proposal's page shows the row,
// its figures, its text and the entries it cites; a person who may
// comment accepts it as it is or with a text of their own and rejects it
// with a reason, each at the comment's ETag; what is not valid and the
// API's refusal are said with the text kept; a decided comment offers
// nothing, and a person who may not comment is told who decides.
func TestVarianceCommentStubbed(t *testing.T) {
	cs, b, token := newClosingStub(t)
	cs.st.routes["GET /v1/me"] = answer(200, meJSON(permReadCloses, permComment, permReadEntries))
	id := uuid.New()
	proposed := stubbedComment(id, cs.close, uuid.New(), "proposed")
	cs.st.routes["GET /v1/variance-comments/"] = func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", `"4"`)
		answerOf(t, &proposed)(w, r)
	}
	path := varCommentPath(id)
	page := b.get(path).page(t)
	holds(t, "the proposal", page.mainText(), "520000 Office supplies", "The new office was furnished in March.", "Close agent", "100000042",
		"Accept the comment", "Reject the comment")
	holds(t, "the proposal", page.raw, `action="`+path+`/accept"`, `action="`+path+`/reject"`, `href="`+entryPath(cs.close)+`"`)

	var sent []string
	decided := mustJSON(t, &proposed)
	cs.st.routes["POST /v1/variance-comments/"] = commentRecorder(t, &sent, 200, decided)
	post := func(verb string, fields url.Values) response {
		fields.Set("csrf_token", token)
		fields.Set("if_match", `"4"`)
		fields.Set("idempotency_key", uuid.NewString())
		return b.do(http.MethodPost, path+"/"+verb, fields)
	}
	base := "/v1/variance-comments/" + id.String()
	for _, tc := range []struct {
		name, verb, text, done, want string
	}{
		{"accepted as it is", "accept", "  ", "accepted", "POST " + base + `:acceptProposal "4" true `},
		{"accepted with a text", "accept", " Furnished ", "accepted", "POST " + base + `:acceptProposal "4" true {"text":"Furnished"}`},
		{"rejected", "reject", "Not the cause", "rejected", "POST " + base + `:rejectProposal "4" true {"reason":"Not the cause"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sent = nil
			r := post(tc.verb, url.Values{"comment": {tc.text}})
			if want := path + "?done=" + tc.done; r.status != http.StatusSeeOther || r.location() != want {
				t.Errorf("got %d to %q, want 303 to %q", r.status, r.location(), want)
			}
			if len(sent) != 1 || sent[0] != tc.want {
				t.Errorf("sent: got %q, want %q", sent, tc.want)
			}
		})
	}
	holds(t, "done", b.get(path+"?done=rejected").page(t).mainText(), "The proposal is rejected.")

	sent = nil
	r := post("reject", url.Values{"comment": {" "}})
	status(t, "a rejection without a reason", r, http.StatusUnprocessableEntity)
	holds(t, "a rejection without a reason", r.page(t).mainText(), "Enter the reason.")
	r = post("accept", url.Values{"comment": {strings.Repeat("x", 2001)}})
	status(t, "a text too long", r, http.StatusUnprocessableEntity)
	holds(t, "a text too long", r.page(t).mainText(), "at most 2,000 characters")
	if len(sent) != 0 {
		t.Errorf("forms that are not valid: got %q sent, want none", sent)
	}
	cs.st.routes["POST /v1/variance-comments/"] = answer(409, problemJSON(409, "closing.comment_not_proposed"))
	r = post("reject", url.Values{"comment": {"Not the cause"}})
	status(t, "refused", r, http.StatusConflict)
	holds(t, "refused", r.page(t).mainText(), "The comment was not changed", "this one was already decided", "Not the cause")

	cs.st.routes["GET /v1/me"] = answer(200, meJSON(permReadCloses, permReadEntries))
	holds(t, "not theirs", b.get(path).page(t).mainText(), "A person who may comment on variances accepts or rejects")
	proposed.Status, proposed.DecidedByName, proposed.DecidedAt = "accepted", gen.NewOptString("Carla Controller"), gen.NewOptDateTime(proposed.CreatedAt)
	proposed.Edited, proposed.ProposedText = true, gen.NewOptString("The agent's text")
	decidedPage := b.get(path).page(t)
	holds(t, "decided", decidedPage.mainText(), "Decided by Carla Controller", "The agent's text")
	for _, unwanted := range []string{"Rejected by", "Reason"} {
		if strings.Contains(decidedPage.mainText(), unwanted) {
			t.Errorf("an accepted comment: got %q on its page, want it without", unwanted)
		}
	}
	proposed.Status, proposed.DecisionReason = "rejected", gen.NewOptString("Not the cause")
	holds(t, "rejected", b.get(path).page(t).mainText(), "Decided by Carla Controller", "Reason Not the cause")
	if strings.Contains(decidedPage.raw, path+"/accept") {
		t.Error("a decided comment: got its acceptance offered")
	}
	cs.st.routes["GET /v1/variance-comments/"] = answer(404, problemJSON(404, "request.not_found"))
	status(t, "unknown", b.get(path), http.StatusNotFound)
	status(t, "not an id", b.get(ui.VarianceCommentsPath+"/x"), http.StatusNotFound)
	status(t, "decision not an id", b.do(http.MethodPost, ui.VarianceCommentsPath+"/x/accept", url.Values{"csrf_token": {token}}), http.StatusNotFound)
	status(t, "comment not an id", b.do(http.MethodPost, "/closing/x/comments", url.Values{"csrf_token": {token}}), http.StatusNotFound)
	status(t, "list not an id", b.get("/closing/x/comments"), http.StatusNotFound)
}

// TestAgentSessionOfAProposalLinked: an accrual proposal and a variance
// comment the agent proposed link its session for a person who may read
// agents' sessions, and for no one else; a person's comment has none.
func TestAgentSessionOfAProposalLinked(t *testing.T) {
	cs, b, _ := newClosingStub(t)
	session, id := uuid.New(), uuid.New()
	accrual := stubbedAccrual(cs.accrual, cs.close, cs.run)
	accrual.SessionID = session
	comment := stubbedComment(id, cs.close, uuid.New(), "proposed")
	comment.SessionID = gen.NewOptUUID(session)
	cs.st.routes["GET /v1/accrual-proposals/"] = answerOf(t, &accrual)
	cs.st.routes["GET /v1/variance-comments/"] = answerOf(t, &comment)
	reader, other := meJSON(permReadCloses, permReadEntries, permReadRecommendations), meJSON(permReadCloses, permReadEntries)
	for name, tc := range map[string]struct {
		me, path string
		want     bool
	}{
		"an accrual, to a person who may read sessions": {reader, accrualPath(cs.accrual), true},
		"an accrual, to a person who may not":           {other, accrualPath(cs.accrual), false},
		"a comment, to a person who may read sessions":  {reader, varCommentPath(id), true},
		"a comment, to a person who may not":            {other, varCommentPath(id), false},
	} {
		t.Run(name, func(t *testing.T) {
			cs.st.routes["GET /v1/me"] = answer(200, tc.me)
			if got := linked(b.get(tc.path).page(t), ui.AgentSessionPath(session.String())); got != tc.want {
				t.Errorf("the agent's session linked: got %v, want %v", got, tc.want)
			}
		})
	}
	comment.SessionID = gen.OptUUID{}
	cs.st.routes["GET /v1/variance-comments/"] = answerOf(t, &comment)
	cs.st.routes["GET /v1/me"] = answer(200, reader)
	if linked(b.get(varCommentPath(id)).page(t), ui.AgentSessionsPath) {
		t.Error("a person's comment: got an agent's session linked, want none")
	}
}
