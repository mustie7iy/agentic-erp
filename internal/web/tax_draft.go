package web

import (
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// A registration's draft return of a period (getTaxReturnDraft, ADR-0049
// §11): the boxes of the country pack's definition as the API computes
// them, the items a selection box sums when one is asked for
// (listTaxReturnDraftItems), and its preparation (prepareTaxReturn,
// human-only). With getCurrentPrincipal a draft's page makes three calls.
// The API says whether a period has ended, has a return already or may be
// amended: the page asks and explains its refusal, and decides none of it.

// The values of a draft's open enumerations the catalog names: a box's
// kind and a tax item's direction.
var (
	boxKinds      = map[string]i18n.Key{"selection": i18n.TaxBoxSelection, "expression": i18n.TaxBoxExpression}
	taxDirections = map[string]i18n.Key{"input": i18n.TaxDirectionInput, "output": i18n.TaxDirectionOutput}
)

// preparation is what the person sent in the prepare form that the API
// refused: the kind chosen, and the refusal.
type preparation struct {
	kind    string
	refusal *ui.Refusal
}

// codeTaxPeriodNotEnded is getTaxReturnDraft's refusal of a period that
// has not ended on the registrant's date.
const codeTaxPeriodNotEnded = "tax.period_not_ended"

// taxDraft is a draft return's page.
func (s *Server) taxDraft(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showDraft(w, r, p, m, id, r.URL.Query(), http.StatusOK, preparation{})
}

// showDraft reads the draft of the period the query names and renders its
// page with status: the draft, the items of the box asked for, the
// prepare form fresh (a new idempotency key) holding the kind chosen, and
// the API's refusals. A query that names no period is said on the page.
func (s *Server) showDraft(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, q url.Values, status int, pr preparation) {
	dp := ui.TaxDraftPage{Registration: registrationPath(id), PrepareRefusal: pr.refusal}
	start, wrong := requiredDate(strings.TrimSpace(q.Get(ui.FieldPeriodStart)))
	if wrong != "" {
		dp.Invalid = true
		s.renderDraft(w, r, p, m, status, http.StatusBadRequest, dp)
		return
	}
	res, err := s.API.GetTaxReturnDraft(r.Context(), gen.GetTaxReturnDraftParams{ID: id, PeriodStart: start})
	draft, ok := res.(*gen.TaxReturnDraft)
	if !ok {
		prob, show := s.refusal(w, r, p, "getTaxReturnDraft", res, err)
		switch {
		case !show:
		case prob.Status == http.StatusNotFound:
			s.notFound(w, r)
		case prob.Code == codeTaxPeriodNotEnded:
			// The period under way: its draft comes once it has ended, which
			// is its state and no error (the crawl's findings: a 409).
			dp.NotEnded = true
			s.renderDraft(w, r, p, m, status, http.StatusOK, dp)
		default:
			dp.Refusal = explainIn(i18n.TaxProblems, i18n.TaxDraftRefusedTitle, prob, m)
			s.renderDraft(w, r, p, m, status, int(prob.Status), dp)
		}
		return
	}
	dp.Draft = draftSummary(id, *draft)
	if box := q.Get("box"); box != "" {
		if dp.Items, ok = s.draftItems(w, r, p, m, id, start, box, q.Get("items_page")); !ok {
			return
		}
	}
	if m.may(permPrepareReturns) {
		dp.Prepare = &ui.TaxPrepareForm{Action: registrationPath(id) + "/" + ui.TaxPrepare, CSRF: p.CSRF, Key: uuid.NewString(),
			Period: start.Format(time.DateOnly), Kind: pr.kind}
	}
	s.renderDraft(w, r, p, m, status, http.StatusOK, dp)
}

// renderDraft renders the draft's page with status, or, when the page was
// asked for and not sent (status OK), with the status of what it shows.
func (s *Server) renderDraft(w http.ResponseWriter, r *http.Request, p *person, m me, status, shown int, dp ui.TaxDraftPage) {
	if status == http.StatusOK {
		status = shown
	}
	s.render(w, r, status, ui.TaxDraft(s.page(i18n.TaxDraftTitle, ui.TaxPath, p, m), dp))
}

// draftSummary is the draft as the API gives it; a selection box, whose
// items the API lists, links to them.
func draftSummary(id uuid.UUID, d gen.TaxReturnDraft) *ui.TaxSummary {
	out := &ui.TaxSummary{Registration: registrationPath(id), Code: d.RegistrationCode, ReturnType: d.ReturnType, ReturnName: d.ReturnName,
		Start: d.PeriodStart, End: d.PeriodEnd, PackCountry: d.Pack.Country, PackVersion: d.Pack.Version, Currency: d.Currency, Items: d.ItemCount,
		Prior: ui.TaxPrior{Items: d.PriorPeriod.ItemCount, Tax: moneyOf(d.PriorPeriod.Tax), Threshold: optionalMoney(d.PriorPeriod.Threshold),
			Above: d.PriorPeriod.AboveThreshold}}
	for _, b := range d.Boxes {
		box := ui.TaxBox{Code: b.Code, Label: b.Label, Kind: labelOf(boxKinds, b.Kind), Amount: moneyOf(b.Amount), Prior: moneyOf(b.PriorPeriodAmount),
			Items: optionalCount(b.ItemCount)}
		if b.Kind == "selection" {
			box.Drill = draftPath(id, d.PeriodStart, url.Values{"box": {b.Code}}) + "#tax-items"
		}
		out.Boxes = append(out.Boxes, box)
	}
	return out
}

// optionalMoney is an optional amount as the API gives it, nil when it
// gives none.
func optionalMoney(m gen.OptMoney) *ui.Money {
	v, ok := m.Get()
	if !ok {
		return nil
	}
	out := moneyOf(v)
	return &out
}

// optionalCount is an optional count as the API gives it, nil when it
// gives none.
func optionalCount(n gen.OptInt64) *int64 {
	v, ok := n.Get()
	if !ok {
		return nil
	}
	return &v
}

// draftItems reads a page of the items the draft's box sums, each linked
// to its journal entry for a person who may read entries. ok is false
// when the answer is already written; a refusal (a box that sums no
// items) is shown in the list's place.
func (s *Server) draftItems(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, start time.Time, box, token string) (*ui.TaxItems, bool) {
	params := gen.ListTaxReturnDraftItemsParams{ID: id, PeriodStart: start, Box: box, PageSize: gen.NewOptInt32(taxPageSize)}
	if token != "" {
		params.PageToken = gen.NewOptString(token)
	}
	res, err := s.API.ListTaxReturnDraftItems(r.Context(), params)
	page, listed := res.(*gen.TaxReturnItemPage)
	if !listed {
		refused, ok := s.inPlace(w, r, p, m, i18n.TaxProblems, "listTaxReturnDraftItems", res, err, i18n.TaxItemsRefusedTitle, "items-refusal")
		return &ui.TaxItems{Box: box, Refusal: refused}, ok
	}
	out := &ui.TaxItems{Box: page.Box}
	for _, it := range page.Items {
		row := ui.TaxItemRow{Document: it.DocumentNumber, ItemNo: it.ItemNo, TaxDate: it.TaxDate, Posting: it.PostingDate, CompanyCode: it.CompanyCode,
			TaxCode: it.TaxCode, Component: it.Component, Direction: labelOf(taxDirections, it.Direction), Base: moneyOf(it.Base), Tax: moneyOf(it.Tax),
			Recoverable: moneyOf(it.Recoverable), BoxAmount: moneyOf(it.BoxAmount), Prior: it.PriorPeriod}
		if m.may(permReadEntries) {
			row.Entry = entryPath(it.JournalEntryID)
		}
		out.Rows = append(out.Rows, row)
	}
	if next := page.NextPageToken.Or(""); next != "" {
		out.More = draftPath(id, start, url.Values{"box": {box}, "items_page": {next}}) + "#tax-items"
	}
	return out, true
}

// prepareTaxReturn prepares the registration's return of the period the
// draft's form names (prepareTaxReturn, human-only), as an original or an
// amendment: done, the person goes to the return's page, which says that
// it waits for its approval; refused, the draft is rendered again, fresh
// from the API, with the refusal and the kind chosen.
func (s *Server) prepareTaxReturn(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	key, ok := s.formKey(w, r, registrationPath(id), i18n.TaxBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	period, kind := strings.TrimSpace(r.PostForm.Get(ui.FieldPeriodStart)), r.PostForm.Get(ui.FieldReturnKind)
	q := url.Values{ui.FieldPeriodStart: {period}}
	start, wrong := requiredDate(period)
	if wrong != "" {
		s.showDraft(w, r, p, m, id, q, http.StatusUnprocessableEntity, preparation{kind: kind})
		return
	}
	body := gen.TaxReturnPrepare{PeriodStart: start}
	if kind != "" {
		body.Kind = gen.NewOptString(kind)
	}
	res, err := s.API.PrepareTaxReturn(r.Context(), &body, gen.PrepareTaxReturnParams{ID: id, IdempotencyKey: key})
	if prepared, ok := res.(*gen.TaxReturnHeaders); ok {
		http.Redirect(w, r, taxReturnPath(prepared.Response.ID)+"?done=prepared", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "prepareTaxReturn", res, err); show {
		s.showDraft(w, r, p, m, id, q, int(prob.Status), preparation{kind: kind, refusal: explainIn(i18n.TaxProblems, i18n.TaxPrepareRefusedTitle, prob, m)})
	}
}
