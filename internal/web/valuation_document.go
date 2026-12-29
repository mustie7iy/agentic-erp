package web

import (
	"context"
	"net/http"
	"regexp"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// A valuation's page and its two actions (ADR-0082 §8, S1d): a new price
// (changeMaterialPrice, SAP MR21) revalues the stock on hand and posts the
// difference on the company's day today; another valuation class
// (updateMaterialValuation) is taken only while the material has no stock
// in the plant. Each is a real form with the valuation's ETag as If-Match
// and its own idempotency key, so a double click or a resubmit replays
// the first answer; done, the page says so; refused, it is read again and
// rendered with the refusal and what was typed. The page reads the
// valuation, its revaluations, the material's documents at the plant and
// who made each change: with getCurrentPrincipal five calls.

// valuationListSize is how many revaluations and documents the page
// lists at a time, each paged by its own token.
const valuationListSize = 10

// The page's query names of the two lists' next pages.
const (
	valuationRevaluationsPage = "revaluations_page"
	valuationDocumentsPage    = "documents_page"
)

// valuationClassCode is a valuation class as the API takes one.
var valuationClassCode = regexp.MustCompile(`^[0-9A-Z]{1,4}$`)

// The words for a revaluation's kind, and the notices of what was just
// done.
var (
	valuationKinds = map[string]i18n.Key{"price_change": i18n.ValuationKindPrice, "invoice_difference": i18n.ValuationKindInvoice}
	valuationDone  = map[string]i18n.Key{ui.ValuationPrice: i18n.ValuationDonePriced, ui.ValuationClass: i18n.ValuationDoneClassed,
		"created": i18n.ValuationDoneCreated}
)

// valuationTyped is what the person sent in one of the page's forms
// (verb), and what is wrong with it; the form is rendered again with it.
type valuationTyped struct {
	verb, value string
	err         i18n.Key
}

// valuationDocument is a valuation's page.
func (s *Server) valuationDocument(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showValuation(w, r, p, m, id, http.StatusOK, valuationTyped{}, nil)
}

// readValuation reads the valuation and its ETag. ok is false when the
// answer is already written: not found, or the refusal on a page of its
// own.
func (s *Server) readValuation(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID) (gen.MaterialValuation, string, bool) {
	res, err := s.API.GetMaterialValuation(r.Context(), gen.GetMaterialValuationParams{ID: id})
	got, ok := res.(*gen.GetMaterialValuationOKHeaders)
	if !ok {
		prob, show := s.refusal(w, r, p, "getMaterialValuation", res, err)
		switch {
		case !show:
		case prob.Status == http.StatusNotFound:
			s.notFound(w, r)
		default:
			s.render(w, r, int(prob.Status), ui.RefusalScreen(s.page(i18n.ValuationOne, ui.ValuationsPath, p, m), i18n.ValuationDocRefused,
				ui.ValuationsPath, i18n.ValuationBack, *explainIn(i18n.ValuationProblems, i18n.ValuationDocRefused, prob, m)))
		}
		return gen.MaterialValuation{}, "", false
	}
	return got.Response, got.ETag.Or(etag.Format(got.Response.Version)), true
}

// showValuation reads the valuation and renders its page with status:
// its forms fresh (its current ETag, new idempotency keys) holding what
// the person typed, and the API's refusal of what they asked.
func (s *Server) showValuation(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, status int, t valuationTyped,
	refused *ui.Refusal) {
	v, tag, ok := s.readValuation(w, r, p, m, id)
	if !ok {
		return
	}
	vp := valuationPage(v, m)
	vp.Done, vp.Refusal = valuationDone[r.URL.Query().Get("done")], refused
	valuationForms(&vp, v, p, m, tag, t)
	if vp.ClassForm != nil {
		vp.ClassForm.Classes = listedOrTyped(s.lookupList(r.Context(), m, ui.LookupValuationClass, v.LegalEntityID))
	}
	var by []uuid.UUID
	if c, ok := v.LastPriceChange.Get(); ok {
		by = append(by, c.CreatedBy)
	}
	revaluations, ok := s.valuationRevaluations(w, r, p, m, v, &vp)
	if !ok {
		return
	}
	for _, rv := range revaluations {
		by = append(by, rv.CreatedBy)
	}
	if vp.DocumentsShown && !s.valuationDocuments(w, r, p, m, v, &vp) {
		return
	}
	names := s.names(r.Context(), p, by)
	if c, ok := v.LastPriceChange.Get(); ok {
		vp.Last = valuationChangeView(c, names, m)
	}
	for _, rv := range revaluations {
		vp.Revaluations = append(vp.Revaluations, valuationRevaluationView(rv, names, m))
	}
	s.render(w, r, status, ui.ValuationDocument(s.page(i18n.ValuationOne, ui.ValuationsPath, p, m), vp))
}

// valuationPage is a valuation as its page shows it: what the API says of
// it and the pages it leads to.
func valuationPage(v gen.MaterialValuation, m me) ui.ValuationPage {
	vp := ui.ValuationPage{Material: v.MaterialNumber, Description: v.MaterialDescription, Plant: codeName(v.PlantCode, v.PlantName),
		Company: v.CompanyCode, Class: v.ValuationClass, Control: labelOf(valuationControls, v.PriceControl), Price: moneyOf(v.Price),
		PriceUnit: v.PriceUnit, Quantity: v.Quantity.Value, Unit: v.Quantity.Unit, Value: moneyOf(v.Value), DocumentsShown: m.may(permReadStock),
		Links: ui.ValuationLinks{Audit: auditLink(m, v.ID)}}
	if m.may(permValuationWrite) {
		vp.Links.NRV = ui.NewNRVFor(v.ID.String())
	}
	if m.may(permReadMaterials) {
		vp.Links.Material = ui.MaterialPath(v.MaterialID.String())
	}
	// The stock's lists find the material by its number, which takes the
	// materials' read: without it the link would lead to a 422 (the
	// crawl's findings, 2026-12-17).
	if m.may(permReadStock) && m.may(permReadMaterials) {
		vp.Links.Stock = ui.StockFor(v.MaterialNumber, v.PlantID.String())
		vp.Links.Movements = ui.MovementsFor(v.MaterialNumber, v.PlantID.String())
	}
	return vp
}

// valuationForms are the valuation's two actions, or why there are none;
// each form holds what was typed in it.
func valuationForms(vp *ui.ValuationPage, v gen.MaterialValuation, p *person, m me, tag string, t valuationTyped) {
	if !m.may(permValuationWrite) {
		vp.Why = i18n.ValuationNotYours
		return
	}
	form := func(verb string) *ui.ValuationAction {
		a := &ui.ValuationAction{Action: ui.ValuationPath(v.ID.String()) + "/" + verb, CSRF: p.CSRF, ETag: tag, Key: uuid.NewString()}
		if t.verb == verb {
			a.Value, a.Error = t.value, t.err
		}
		return a
	}
	vp.PriceForm, vp.ClassForm = form(ui.ValuationPrice), form(ui.ValuationClass)
	vp.PriceForm.Currency = v.Price.Currency
	if t.verb != ui.ValuationClass {
		vp.ClassForm.Value = v.ValuationClass
	}
}

// valuationRevaluations reads a page of the valuation's revaluations,
// the newest first. ok is false when the answer is already written; a
// refusal is shown in their place.
func (s *Server) valuationRevaluations(w http.ResponseWriter, r *http.Request, p *person, m me, v gen.MaterialValuation,
	vp *ui.ValuationPage) ([]gen.MaterialRevaluation, bool) {
	q := r.URL.Query()
	params := gen.ListMaterialRevaluationsParams{MaterialID: gen.NewOptUUID(v.MaterialID), PlantID: gen.NewOptUUID(v.PlantID),
		PageSize: gen.NewOptInt32(valuationListSize), OrderBy: gen.NewOptString("created_at desc")}
	if token := q.Get(valuationRevaluationsPage); token != "" {
		params.PageToken = gen.NewOptString(token)
	}
	res, err := s.API.ListMaterialRevaluations(r.Context(), params)
	page, ok := res.(*gen.MaterialRevaluationPage)
	if !ok {
		vp.RevaluationsError, ok = s.inPlace(w, r, p, m, i18n.ValuationProblems, "listMaterialRevaluations", res, err,
			i18n.ValuationRevaluationsRefused, "revaluations-refusal")
		return nil, ok
	}
	if next := page.NextPageToken.Or(""); next != "" {
		vp.RevaluationsMore = ui.ValuationPath(v.ID.String()) + "?" + with(without(q, "done"), valuationRevaluationsPage, next).Encode()
	}
	return page.Items, true
}

// valuationDocuments reads a page of the material's documents at the
// plant, the latest first, and keeps their lines of the material at the
// plant. ok is false when the answer is already written; a refusal is
// shown in their place.
func (s *Server) valuationDocuments(w http.ResponseWriter, r *http.Request, p *person, m me, v gen.MaterialValuation, vp *ui.ValuationPage) bool {
	q := r.URL.Query()
	params := gen.ListMaterialDocumentsParams{MaterialID: gen.NewOptUUID(v.MaterialID), PlantID: gen.NewOptUUID(v.PlantID),
		PageSize: gen.NewOptInt32(valuationListSize)}
	if token := q.Get(valuationDocumentsPage); token != "" {
		params.PageToken = gen.NewOptString(token)
	}
	res, err := s.API.ListMaterialDocuments(r.Context(), params)
	page, ok := res.(*gen.MaterialDocumentPage)
	if !ok {
		vp.DocumentsError, ok = s.inPlace(w, r, p, m, i18n.ValuationProblems, "listMaterialDocuments", res, err, i18n.ValuationDocumentsRefused,
			"documents-refusal")
		return ok
	}
	for _, d := range page.Items {
		for _, line := range d.Lines {
			if line.MaterialID != v.MaterialID || line.PlantID != v.PlantID {
				continue
			}
			mv := ui.ValuationMovement{Path: ui.MovementPath(d.ID.String()), Number: d.Number, Line: line.LineNo, Type: d.MovementType,
				TypeName: d.MovementTypeName, Posting: d.PostingDate, Quantity: line.Quantity.Value, Unit: line.Quantity.Unit}
			if a, ok := line.Amount.Get(); ok {
				amount := moneyOf(a)
				mv.Amount = &amount
			}
			vp.Documents = append(vp.Documents, mv)
		}
	}
	if next := page.NextPageToken.Or(""); next != "" {
		vp.DocumentsMore = ui.ValuationPath(v.ID.String()) + "?" + with(without(q, "done"), valuationDocumentsPage, next).Encode()
	}
	return true
}

// valuationChangeView is the latest price change as the page shows it,
// its journal entry linked for a person who may open it.
func valuationChangeView(c gen.MaterialValuationPriceChange, names map[uuid.UUID]ui.Name, m me) *ui.ValuationChange {
	v := &ui.ValuationChange{Old: moneyOf(c.OldPrice), New: moneyOf(c.NewPrice), Revalued: moneyOf(c.Revaluation), Posting: c.PostingDate,
		Entry: c.JournalEntryNumber.Or(""), EntryYear: c.JournalEntryYear.Or(0), By: names[c.CreatedBy], At: c.CreatedAt}
	if id, ok := c.JournalEntryID.Get(); ok && m.may(permReadEntries) {
		v.EntryPath = entryPath(id)
	}
	return v
}

// valuationRevaluationView is a revaluation as the page shows it, its
// journal entry and supplier invoice linked for a person who may open
// them.
func valuationRevaluationView(rv gen.MaterialRevaluation, names map[uuid.UUID]ui.Name, m me) ui.ValuationRevaluation {
	v := ui.ValuationRevaluation{Kind: labelOf(valuationKinds, rv.Kind), Posting: rv.PostingDate, Amount: moneyOf(rv.Amount),
		Entry: rv.JournalEntryNumber, EntryYear: rv.JournalEntryYear, By: names[rv.CreatedBy]}
	if m.may(permReadEntries) {
		v.EntryPath = entryPath(rv.JournalEntryID)
	}
	if id, ok := rv.SupplierInvoiceID.Get(); ok && m.may(permReadInvoices) {
		v.Invoice = invoicePath(id)
	}
	return v
}

// valuationAct takes the action verb on the valuation: done, its page
// says so; refused, it is rendered again with the refusal and what was
// typed.
func (s *Server) valuationAct(verb string) func(http.ResponseWriter, *http.Request, *person) {
	return func(w http.ResponseWriter, r *http.Request, p *person) {
		id, err := uuid.Parse(r.PathValue("id"))
		if err != nil {
			s.notFound(w, r)
			return
		}
		ifMatch, key, ok := s.formFields(w, r, ui.ValuationPath(id.String()), i18n.ValuationBack)
		if !ok {
			return
		}
		m, ok := s.whoami(w, r, p)
		if !ok {
			return
		}
		// The price's currency and digits are the valuation's, as the API
		// answers it, never the form's.
		v, _, ok := s.readValuation(w, r, p, m, id)
		if !ok {
			return
		}
		t := valuationTyped{verb: verb, value: strings.TrimSpace(r.PostForm.Get(valuationFieldOf[verb]))}
		res, err := s.sendValuation(r.Context(), v, ifMatch, key, &t)
		if t.err != "" {
			s.showValuation(w, r, p, m, id, http.StatusUnprocessableEntity, t, nil)
			return
		}
		if valuationChanged(res) {
			http.Redirect(w, r, valuationPath(id, verb), http.StatusSeeOther)
			return
		}
		if prob, show := s.refusal(w, r, p, opValuationActions[verb].ID, res, err); show {
			s.showValuation(w, r, p, m, id, int(prob.Status), t, explainIn(i18n.ValuationProblems, i18n.ValuationActionRefused, prob, m))
		}
	}
}

// valuationFieldOf is the field each action's form sends its value in.
var valuationFieldOf = map[string]string{ui.ValuationPrice: ui.FieldValuationPrice, ui.ValuationClass: ui.FieldValuationClass}

// sendValuation checks what was typed before the API is called, so it
// stays on the page (t.err, and nothing sent), then calls the verb's
// operation: another class, or a new price in the valuation's currency,
// read in the person's locale and given that currency's digits, which
// the valuation's price shows (ADR-0005).
func (s *Server) sendValuation(ctx context.Context, v gen.MaterialValuation, ifMatch, key string, t *valuationTyped) (any, error) {
	if t.verb == ui.ValuationClass {
		t.value = strings.ToUpper(t.value)
		switch {
		case t.value == "":
			t.err = i18n.ValuationClassNeeded
		case !valuationClassCode.MatchString(t.value):
			t.err = i18n.ValuationClassInvalid
		default:
			return s.API.UpdateMaterialValuation(ctx, &gen.MaterialValuationUpdate{ValuationClass: t.value},
				gen.UpdateMaterialValuationParams{ID: v.ID, IfMatch: ifMatch, IdempotencyKey: key})
		}
		return nil, nil
	}
	loc, _ := i18n.From(ctx) // every request has its locale (localized)
	amount, wrong := amountBound(loc, t.value, decimals(v.Price.Amount))
	switch {
	case t.value == "":
		t.err = i18n.ValuationPriceNeeded
	case wrong != "":
		t.err = i18n.ValuationPriceInvalid
	default:
		return s.API.ChangeMaterialPrice(ctx, &gen.MaterialPriceChange{Price: gen.Money{Amount: amount.Value, Currency: v.Price.Currency}},
			gen.ChangeMaterialPriceParams{ID: v.ID, IfMatch: ifMatch, IdempotencyKey: key})
	}
	return nil, nil
}

// valuationChanged is whether an action's answer is the changed
// valuation.
func valuationChanged(res any) bool {
	switch res.(type) {
	case *gen.ChangeMaterialPriceOKHeaders, *gen.GetMaterialValuationOKHeaders:
		return true
	}
	return false
}
