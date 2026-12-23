package web

import (
	"cmp"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The memo records of the liquidity forecast (listMemoRecords,
// getMemoRecord, cancelMemoRecord, realiseMemoRecord and the decision on
// the forecast agent's proposals, acceptMemoRecordProposal and
// rejectMemoRecordProposal), ADR-0051 §7; lane scrcash, PO 2026-12-22.
// Every decision is a real form sent at the record's ETag with its own
// idempotency key. The agent's proposal itself (proposeMemoRecord) is the
// agent's call, not a screen's.

// memoPageSize is how many memo records a page lists.
const memoPageSize = 25

// memoTabs are the memo records' list's tabs, every status first.
var memoTabs = []string{"", "proposed", "active", "expired", "realised", "cancelled", "rejected"}

// The notices of a memo record's page.
var memoDone = map[string]i18n.Key{"saved": i18n.CashMemoSaved, "changed": i18n.CashMemoChanged, "cancelled": i18n.CashMemoCancelledDone,
	"realised": i18n.CashMemoRealisedDone, "accepted": i18n.CashMemoAcceptedDone, "rejected": i18n.CashMemoRejectedDone}

// memoPath is a memo record's page.
func memoPath(id uuid.UUID) string { return ui.CashMemoPath(id.String()) }

// cashMemos are the memo records of the status, company, batch and value
// dates the address names, in the API's order.
func (s *Server) cashMemos(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	l := ui.MemoList{Tabs: statusTabsOf(ui.CashMemosFor, q, memoTabs, ui.CashMemoStatuses, i18n.CashMemosAll),
		Companies: companyOptions(s.companies(ctx, m), q.Get(ui.FieldCompany)), Status: q.Get(ui.FieldStatus),
		From: strings.TrimSpace(q.Get(ui.FieldValueFrom)), To: strings.TrimSpace(q.Get(ui.FieldValueTo))}
	if m.may(permWriteMemos) {
		mine := url.Values{ui.FieldCompany: {q.Get(ui.FieldCompany)}}
		l.New, l.Upload = ui.CashFor(ui.NewCashMemoPath, mine), ui.CashFor(ui.CashMemoUploadPath, mine)
	}
	params := gen.ListMemoRecordsParams{Status: optional(l.Status), BatchKey: optional(q.Get(ui.FieldMemoBatch)), PageSize: gen.NewOptInt32(memoPageSize),
		PageToken: optional(q.Get("page"))}
	params.ValueFrom, l.FromError = dateParam(l.From)
	params.ValueTo, l.ToError = dateParam(l.To)
	var companyOK bool
	params.LegalEntityID, companyOK = idParam(q.Get(ui.FieldCompany))
	status := http.StatusOK
	switch {
	case !companyOK:
		l.Invalid, status = true, http.StatusBadRequest
	case l.FromError != "" || l.ToError != "":
		status = http.StatusUnprocessableEntity
	default:
		res, err := s.API.ListMemoRecords(ctx, params)
		page, isPage := res.(*gen.MemoRecordPage)
		if !isPage {
			prob, show := s.refusal(w, r, p, "listMemoRecords", res, err)
			if !show {
				return
			}
			l.Refusal, status = explainIn(i18n.CashProblems, i18n.CashMemosRefusedTitle, prob, m), int(prob.Status)
		} else {
			for _, mr := range page.Items {
				l.Rows = append(l.Rows, ui.MemoRow{Path: memoPath(mr.ID), ValueDate: mr.ValueDate, Expires: mr.ExpiresOn, Bank: mr.HouseBankCode.Or(""),
					Item: mr.LiquidityItem, Description: mr.Description.Or(""), Reference: mr.Reference.Or(""), Series: mr.Recurrence.Set,
					Certainty: labelOf(ui.CashCertainties, mr.Certainty), Origin: labelOf(ui.CashMemoOrigins, mr.Origin),
					Status: labelOf(ui.CashMemoStatuses, mr.Status), Amount: moneyOf(mr.Amount)})
			}
			if next := page.NextPageToken.Or(""); next != "" {
				l.More = ui.CashMemosFor(with(q, "page", next))
			}
		}
	}
	s.render(w, r, status, ui.CashMemos(s.page(i18n.CashMemosTitle, ui.CashPath, p, m), l))
}

// cashMemo is a memo record's page.
func (s *Server) cashMemo(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showMemo(w, r, p, m, id, http.StatusOK, memoTyped{}, nil)
}

// memoTyped is what the person typed in a decision's form the API or the
// workspace refused.
type memoTyped struct {
	verb string
	ui.MemoDecision
}

// memoLineOf is a statement line a memo record points to, linked for a
// person who may read statements.
func memoLineOf(l gen.StatementLineRef, m me) ui.MemoLine {
	out := ui.MemoLine{Statement: l.StatementID.String(), Line: l.LineNo}
	if m.may(permReadStatements) {
		out.Path = statementPath(l.StatementID)
	}
	return out
}

// showMemo reads the record (getMemoRecord) and renders its page with
// status: the decisions its status takes for a person who may write it,
// the one refused as the person sent it.
func (s *Server) showMemo(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, status int, t memoTyped, refusal *ui.Refusal) {
	ctx := r.Context()
	res, err := s.API.GetMemoRecord(ctx, gen.GetMemoRecordParams{ID: id})
	got, ok := res.(*gen.GetMemoRecordOKHeaders)
	if !ok {
		s.unread(w, r, p, m, unreadable{op: "getMemoRecord", res: res, err: err, title: i18n.CashMemoTitle, nav: ui.CashMemosPath,
			heading: i18n.CashMemoRefusedRead, backText: i18n.CashBack})
		return
	}
	mr := got.Response
	mp := memoPageOf(mr, m, s.companies(ctx, m)[mr.LegalEntityID])
	mp.Done, mp.Refusal = memoDone[r.URL.Query().Get("done")], refusal
	if m.may(permWriteMemos) {
		mp.Forms = memoForms(mr, got.ETag.Or(""), p.CSRF, t)
		if mr.Status == "active" {
			mp.Edit = ui.CashMemoEditPath(id.String())
		}
	}
	s.render(w, r, status, ui.CashMemo(s.page(i18n.CashMemoTitle, ui.CashPath, p, m), mp))
}

// memoPageOf is the record as its page shows it.
func memoPageOf(mr gen.MemoRecord, m me, company string) ui.MemoPage {
	mp := ui.MemoPage{Status: labelOf(ui.CashMemoStatuses, mr.Status), Certainty: labelOf(ui.CashCertainties, mr.Certainty),
		Origin: labelOf(ui.CashMemoOrigins, mr.Origin), Company: cmp.Or(company, mr.LegalEntityID.String()), Bank: mr.HouseBankCode.Or(""),
		Item: mr.LiquidityItem, Amount: moneyOf(mr.Amount), Direction: mr.Direction, ValueDate: mr.ValueDate, Expires: mr.ExpiresOn, ReadDate: mr.ReadDate,
		Description: mr.Description.Or(""), Reference: mr.Reference.Or(""), Batch: mr.BatchKey.Or(""), Reason: mr.Reason.Or(""),
		Comment: mr.Comment.Or(""), DecidedBy: optionalID(mr.DecidedBy), DecidedAt: instantOf(mr.DecidedAt)}
	if rec, ok := mr.Recurrence.Get(); ok {
		mp.Recurrence, mp.Count = labelOf(ui.CashMemoFrequencies, rec.Frequency), rec.Count.Or(0)
		if until, ok := rec.Until.Get(); ok {
			mp.Until = &until
		}
	}
	if of, ok := mr.RecurrenceOf.Get(); ok {
		mp.Series = memoPath(of)
	}
	if day, ok := mr.OccurrenceDate.Get(); ok {
		mp.Occurrence = &day
	}
	for _, l := range mr.Evidence {
		mp.Evidence = append(mp.Evidence, memoLineOf(l, m))
	}
	if l, ok := mr.RealisedBy.Get(); ok {
		line := memoLineOf(l, m)
		mp.RealisedBy = &line
	}
	return mp
}

// memoForms are the decisions the record's status takes: a proposal's
// acceptance and rejection, an active record's realisation and
// cancellation; none for a record that is closed.
func memoForms(mr gen.MemoRecord, etag, csrf string, t memoTyped) *ui.MemoForms {
	f := &ui.MemoForms{Action: memoPath(mr.ID), CSRF: csrf, ETag: etag, Series: mr.Recurrence.Set}
	fresh := func(verb string) *ui.MemoDecision {
		d := ui.MemoDecision{Key: uuid.NewString()}
		if t.verb == verb {
			d = t.MemoDecision
			d.Key = uuid.NewString()
		}
		return &d
	}
	switch mr.Status {
	case "proposed":
		f.Accept, f.Reject = fresh(ui.MemoAccept), fresh(ui.MemoReject)
	case "active":
		f.Realise, f.Cancel = fresh(ui.MemoRealise), fresh(ui.MemoCancel)
	default:
		return nil
	}
	return f
}

// decideMemo cancels, realises, accepts or rejects the record: done, its
// page says so; refused, the page says why and keeps what was typed.
func (s *Server) decideMemo(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	verb := r.PathValue("verb")
	if err != nil || memoVerbs[verb] == "" {
		s.notFound(w, r)
		return
	}
	ifMatch, key, ok := s.formFields(w, r, memoPath(id), i18n.CashBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	t := memoTypedOf(verb, r.PostForm)
	if !t.valid() {
		s.showMemo(w, r, p, m, id, http.StatusUnprocessableEntity, t, nil)
		return
	}
	res, err := s.sendMemoDecision(r, id, t, ifMatch, key)
	switch got := res.(type) {
	case *gen.UpdateMemoRecordOKHeaders:
		http.Redirect(w, r, memoPath(id)+"?done="+memoVerbs[verb], http.StatusSeeOther)
		return
	case *gen.MemoRecordHeaders:
		// A series' occurrence cancelled or realised is a new record for
		// that occurrence; the series stays active, so the notice belongs
		// on the new record's page (api/openapi.yaml, cancelMemoRecord).
		http.Redirect(w, r, memoPath(got.Response.ID)+"?done="+memoVerbs[verb], http.StatusSeeOther) // #nosec G710 -- a fixed path and a UUID
		return
	}
	if prob, show := s.refusal(w, r, p, memoOps[verb], res, err); show {
		s.showMemo(w, r, p, m, id, int(prob.Status), t, explainIn(i18n.CashWriteProblems, i18n.CashMemoDecideRefused, prob, m))
	}
}

// memoVerbs are the decisions by their verb, each with the notice it
// leads to.
var memoVerbs = map[string]string{ui.MemoCancel: "cancelled", ui.MemoRealise: "realised", ui.MemoAccept: "accepted", ui.MemoReject: "rejected"}

// memoOps are the decisions' operations by their verb.
var memoOps = map[string]string{ui.MemoCancel: "cancelMemoRecord", ui.MemoRealise: "realiseMemoRecord", ui.MemoAccept: "acceptMemoRecordProposal",
	ui.MemoReject: "rejectMemoRecordProposal"}

// memoTypedOf is the decision's form as the person sent it.
func memoTypedOf(verb string, v url.Values) memoTyped {
	return memoTyped{verb: verb, MemoDecision: ui.MemoDecision{Text: strings.TrimSpace(v.Get(ui.FieldComment)),
		Occurrence: strings.TrimSpace(v.Get(ui.FieldMemoOccurrence)), Statement: strings.TrimSpace(v.Get(ui.FieldMemoStatement)),
		Line: strings.TrimSpace(v.Get(ui.FieldMemoLine))}}
}

// valid checks what the form can tell before the API: a reason where one
// is needed, a date, and a statement line named whole; what is wrong is
// said on t.
func (t *memoTyped) valid() bool {
	t.TextError = reasonError(t.Text, t.verb == ui.MemoReject)
	if _, err := dateParam(t.Occurrence); err != "" {
		t.OccurrenceError = i18n.CashMemoDateNeeded
	}
	if t.verb == ui.MemoRealise && (t.Statement != "" || t.Line != "") {
		if _, err := uuid.Parse(t.Statement); err != nil {
			t.StatementError = i18n.CashMemoStatementInvalid
		}
		if n, err := strconv.ParseInt(t.Line, 10, 32); err != nil || n < 1 {
			t.LineError = i18n.CashMemoStatementInvalid
		}
	}
	return t.TextError == "" && t.OccurrenceError == "" && t.StatementError == "" && t.LineError == ""
}

// sendMemoDecision sends the decision as its operation takes it.
func (s *Server) sendMemoDecision(r *http.Request, id uuid.UUID, t memoTyped, ifMatch, key string) (any, error) {
	ctx := r.Context()
	occurrence, _ := dateParam(t.Occurrence) // checked by valid
	switch t.verb {
	case ui.MemoReject:
		return s.API.RejectMemoRecordProposal(ctx, &gen.ReasonInput{Reason: t.Text},
			gen.RejectMemoRecordProposalParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	case ui.MemoAccept:
		return s.API.AcceptMemoRecordProposal(ctx, gen.NewOptMemoRecordAccept(gen.MemoRecordAccept{Comment: optional(t.Text)}),
			gen.AcceptMemoRecordProposalParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	case ui.MemoCancel:
		return s.API.CancelMemoRecord(ctx, gen.NewOptMemoRecordCancel(gen.MemoRecordCancel{OccurrenceDate: occurrence, Comment: optional(t.Text)}),
			gen.CancelMemoRecordParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	}
	body := gen.MemoRecordRealise{OccurrenceDate: occurrence, Comment: optional(t.Text)}
	if statement, err := uuid.Parse(t.Statement); err == nil {
		line, _ := strconv.ParseInt(t.Line, 10, 32) // checked by valid
		body.StatementID, body.LineNo = gen.NewOptUUID(statement), gen.NewOptInt32(int32(line))
	}
	return s.API.RealiseMemoRecord(ctx, gen.NewOptMemoRecordRealise(body), gen.RealiseMemoRecordParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
}
