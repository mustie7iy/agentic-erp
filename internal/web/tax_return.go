package web

import (
	"context"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// A prepared tax return (getTaxReturn, ADR-0049 §11): its snapshot as it
// was prepared, its status and who moved it, and the decisions a person
// takes on it: recording that it was filed on the authority's portal,
// with the authority's confirmation (fileTaxReturn), and its withdrawal
// with a reason (withdrawTaxReturn), both human-only. Its approval is
// decided in the approvals inbox, by another person than its preparer
// (the API's rule), which the page links. With getCurrentPrincipal and
// the people's names a return's page makes three calls. Each decision is
// a real form with the return's ETag as If-Match and its own idempotency
// key; refused, the page is rendered again, fresh from the API, with the
// refusal and what was typed.

// maxConfirmation is the longest confirmation number the API takes
// (TaxReturnFile).
const maxConfirmation = 100

// taxDone is the notice of each thing just done to a return.
var taxDone = map[string]i18n.Key{"prepared": i18n.TaxDonePrepared, "filed": i18n.TaxDoneFiled, "withdrawn": i18n.TaxDoneWithdrawn}

// taxDoneOf is the notice of each decision done.
var taxDoneOf = map[string]string{ui.TaxFile: "filed", ui.TaxWithdraw: "withdrawn"}

// taxTyped is what the person sent in a return's form that the API
// refused or that was not valid: the decision's verb, its fields and
// their errors.
type taxTyped struct {
	verb                        string
	number, date, text          string
	numberErr, dateErr, textErr i18n.Key
}

// valid reports whether nothing is wrong with what was typed.
func (t taxTyped) valid() bool { return t.numberErr == "" && t.dateErr == "" && t.textErr == "" }

// taxReturn is a prepared return's page.
func (s *Server) taxReturn(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showTaxReturn(w, r, p, m, id, http.StatusOK, taxTyped{}, nil)
}

// showTaxReturn reads the return and renders its page with status: the
// forms fresh (the return's current ETag, new idempotency keys) holding
// what the person typed, and the API's refusal of what they asked.
func (s *Server) showTaxReturn(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, status int, t taxTyped, refused *ui.Refusal) {
	res, err := s.API.GetTaxReturn(r.Context(), gen.GetTaxReturnParams{ID: id})
	got, ok := res.(*gen.GetTaxReturnOKHeaders)
	if !ok {
		s.taxRefused(w, r, p, m, "getTaxReturn", res, err, i18n.TaxReturnTitle, i18n.TaxReturnRefusedTitle)
		return
	}
	ret := got.Response
	names := s.names(r.Context(), p, returnPrincipals(ret))
	rp := ui.TaxReturnPage{Summary: taxSnapshot(ret), Kind: labelOf(returnKinds, ret.Kind), Status: labelOf(returnStatuses, ret.Status),
		PreparedBy: names[ret.CreatedBy], PreparedAt: ret.CreatedAt, Hash: ret.ItemsHash, Done: taxDone[r.URL.Query().Get("done")], Refusal: refused,
		Actions: taxReturnForms(ret, m, p, got.ETag.Or(etag.Format(ret.Version)), t)}
	if amended, ok := ret.AmendsID.Get(); ok {
		rp.Amends = taxReturnPath(amended)
	}
	if by, ok := ret.ApprovedBy.Get(); ok {
		name := names[by]
		rp.ApprovedBy = &name
	}
	if at, ok := ret.ApprovedAt.Get(); ok {
		rp.ApprovedAt = &at
	}
	if m.may(permReadApprovals) {
		rp.Request = ui.ApprovalsPath + "/" + ret.ApprovalRequestID.String()
	}
	if f, ok := ret.Filing.Get(); ok {
		rp.Filing = &ui.TaxFiling{Number: f.ConfirmationNumber, FiledOn: f.FiledOn, RecordedBy: names[f.RecordedBy], RecordedAt: f.RecordedAt}
	}
	if d, ok := ret.Decision.Get(); ok {
		rp.Decision = &ui.TaxDecision{By: names[d.DecidedBy], At: d.DecidedAt, Comment: d.Comment.Or("")}
	}
	s.render(w, r, status, ui.TaxReturn(s.page(i18n.TaxReturnTitle, ui.TaxPath, p, m), rp))
}

// returnPrincipals are the people a return's page names: who prepared it,
// who approved it, who recorded its filing and who withdrew or rejected
// it.
func returnPrincipals(ret gen.TaxReturn) []uuid.UUID {
	ids := []uuid.UUID{ret.CreatedBy}
	if by, ok := ret.ApprovedBy.Get(); ok {
		ids = append(ids, by)
	}
	if f, ok := ret.Filing.Get(); ok {
		ids = append(ids, f.RecordedBy)
	}
	if d, ok := ret.Decision.Get(); ok {
		ids = append(ids, d.DecidedBy)
	}
	return ids
}

// taxSnapshot is the return's snapshot as the API gives it: every box
// with its amount, the part from prior-period items and the period's
// figure after the return.
func taxSnapshot(ret gen.TaxReturn) ui.TaxSummary {
	out := ui.TaxSummary{Registration: registrationPath(ret.RegistrationID), Code: ret.RegistrationCode, ReturnType: ret.ReturnType,
		ReturnName: ret.ReturnName, Start: ret.PeriodStart, End: ret.PeriodEnd, PackCountry: ret.Pack.Country, PackVersion: ret.Pack.Version,
		Currency: ret.Currency, Items: ret.ItemCount,
		Prior: ui.TaxPrior{Items: ret.PriorPeriod.ItemCount, Tax: moneyOf(ret.PriorPeriod.Tax), Threshold: optionalMoney(ret.PriorPeriod.Threshold),
			Above: ret.PriorPeriod.AboveThreshold}}
	for _, b := range ret.Boxes {
		out.Boxes = append(out.Boxes, ui.TaxBox{Code: b.Code, Label: b.Label, Kind: labelOf(boxKinds, b.Kind), Amount: moneyOf(b.Amount),
			Prior: moneyOf(b.PriorPeriodAmount), Corrected: new(moneyOf(b.CorrectedAmount)), Items: optionalCount(b.ItemCount)})
	}
	return out
}

// taxReturnForms are the person's decisions on the return in its status
// (advisory, ADR-0052 §7: the API decides each call): an approved return
// is recorded as filed by a person who may file; a prepared or approved
// one is withdrawn by a person who may prepare. The form the person sent
// holds what they typed.
func taxReturnForms(ret gen.TaxReturn, m me, p *person, tag string, t taxTyped) []ui.TaxReturnForm {
	var verbs []string
	if ret.Status == "approved" && m.may(permFileReturns) {
		verbs = append(verbs, ui.TaxFile)
	}
	if (ret.Status == "prepared" || ret.Status == "approved") && m.may(permPrepareReturns) {
		verbs = append(verbs, ui.TaxWithdraw)
	}
	out := make([]ui.TaxReturnForm, 0, len(verbs))
	for _, verb := range verbs {
		f := ui.TaxReturnForm{Verb: verb, Action: taxReturnPath(ret.ID) + "/" + verb, CSRF: p.CSRF, ETag: tag, Key: uuid.NewString()}
		if t.verb == verb {
			f.Number, f.FiledOn, f.Text = t.number, t.date, t.text
			f.NumberError, f.DateError, f.TextError = t.numberErr, t.dateErr, t.textErr
		}
		out = append(out, f)
	}
	return out
}

// decideTaxReturn takes the decision verb on the return.
func (s *Server) decideTaxReturn(verb string) func(http.ResponseWriter, *http.Request, *person) {
	return func(w http.ResponseWriter, r *http.Request, p *person) {
		id, err := uuid.Parse(r.PathValue("id"))
		if err != nil {
			s.notFound(w, r)
			return
		}
		ifMatch, key, ok := s.formFields(w, r, taxReturnPath(id), i18n.TaxReturnBack)
		if !ok {
			return
		}
		m, ok := s.whoami(w, r, p)
		if !ok {
			return
		}
		t, filing := checkTaxReturn(verb, r)
		if !t.valid() {
			s.showTaxReturn(w, r, p, m, id, http.StatusUnprocessableEntity, t, nil)
			return
		}
		res, err := s.sendTaxReturn(r.Context(), verb, id, ifMatch, key, filing, t.text)
		if _, ok := res.(*gen.FileTaxReturnOKHeaders); ok {
			http.Redirect(w, r, taxReturnPath(id)+"?done="+taxDoneOf[verb], http.StatusSeeOther)
			return
		}
		if prob, show := s.refusal(w, r, p, taxOps[verb].ID, res, err); show {
			s.showTaxReturn(w, r, p, m, id, int(prob.Status), t, explainIn(i18n.TaxProblems, i18n.TaxActionRefusedTitle, prob, m))
		}
	}
}

// checkTaxReturn is what the person typed for the decision and what is
// wrong with it, checked before the API is called so it stays on the
// page: a filing needs the authority's confirmation number, of at most
// maxConfirmation characters, and its date; a withdrawal needs a reason.
// Whether the date is one the authority could have confirmed on is the
// API's to say.
func checkTaxReturn(verb string, r *http.Request) (taxTyped, gen.TaxReturnFile) {
	t := taxTyped{verb: verb}
	if verb == ui.TaxWithdraw {
		t.text = r.PostForm.Get(ui.FieldComment)
		t.textErr = reasonError(t.text, true)
		return t, gen.TaxReturnFile{}
	}
	t.number, t.date = strings.TrimSpace(r.PostForm.Get(ui.FieldConfirmation)), strings.TrimSpace(r.PostForm.Get(ui.FieldFiledOn))
	switch {
	case t.number == "":
		t.numberErr = i18n.TaxFileNumberNeeded
	case utf8.RuneCountInString(t.number) > maxConfirmation:
		t.numberErr = i18n.TaxFileNumberTooLong
	}
	filing := gen.TaxReturnFile{ConfirmationNumber: t.number}
	filing.FiledOn, t.dateErr = requiredDate(t.date)
	return t, filing
}

// sendTaxReturn calls the verb's operation.
func (s *Server) sendTaxReturn(ctx context.Context, verb string, id uuid.UUID, ifMatch, key string, filing gen.TaxReturnFile, reason string) (any, error) {
	if verb == ui.TaxFile {
		return s.API.FileTaxReturn(ctx, &filing, gen.FileTaxReturnParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	}
	// ui.TaxWithdraw: the routes are the verbs of taxOps.
	return s.API.WithdrawTaxReturn(ctx, &gen.ReasonInput{Reason: reason}, gen.WithdrawTaxReturnParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
}
