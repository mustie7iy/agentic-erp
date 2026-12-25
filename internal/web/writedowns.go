package web

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The write-down of inventories to net realisable value (V373; IAS 2 ¶9,
// ¶28-¶34; ADR-0082 As built V373; lane scr147, PO 2026-12-22: a screen
// for every operation): the values entered by key date and the form that
// enters a valuation's value (linked from the valuation's page), in this
// file with the routes and the inventory; the write-down runs, the form
// that computes one, a run's page with its lines and its posting in
// writedowns_run.go. Every amount is the API's decimal string; the
// workspace computes nothing.

// writeDownPageSize is how many values, runs or lines a page shows.
const writeDownPageSize = 25

// The lane's reads.
var (
	opNRVs           = Operation{ID: "listNetRealizableValues", HiddenBy: permValuationRead}
	opWriteDowns     = Operation{ID: "listNetRealizableValueRuns", HiddenBy: permValuationRead}
	opWriteDownPage  = []Operation{opMe, {ID: "getNetRealizableValueRun", HiddenBy: permValuationRead}, {ID: "listNetRealizableValueRunLines", HiddenBy: permValuationRead}}
	opNRVForm        = []Operation{opMe, opValuation}
	opWriteDownsList = []Operation{opMe, opCompanies, opWriteDowns}
)

// writeDownRoutes routes the screens; routes.go's laterScreenRoutes
// calls it.
func (s *Server) writeDownRoutes(route func(string, http.HandlerFunc)) {
	for path, page := range map[string]func(http.ResponseWriter, *http.Request, *person){ui.NRVPath: s.nrvList, ui.NewNRVPath: s.newNRV,
		ui.WriteDownsPath: s.writeDowns, ui.WriteDownsPath + "/{id}": s.writeDown} {
		route("GET "+path, s.signedIn(page))
	}
	for path, send := range map[string]func(http.ResponseWriter, *http.Request, *person){ui.NewNRVPath: s.enterNRV,
		ui.NewWriteDownPath: s.computeWriteDown, ui.WriteDownsPath + "/{id}/" + ui.WriteDownPost: s.postWriteDown} {
		route("POST "+path, s.signedIn(s.csrf(send)))
	}
}

// writeDownScreens are the operations each route calls, by its pattern;
// operations.go's Screens takes them in.
var writeDownScreens = map[string][]Operation{
	"GET /net-realizable-values":      {opMe, opCompanies, opNRVs},
	"GET /net-realizable-values/new":  opNRVForm,
	"POST /net-realizable-values/new": append([]Operation{{ID: "loadNetRealizableValues", HiddenBy: permValuationWrite, HumanOnly: true}}, opNRVForm...),
	"GET /write-downs":                opWriteDownsList,
	"POST /write-downs/new": append([]Operation{{ID: "createNetRealizableValueRun", HiddenBy: permValuationWrite, HumanOnly: true}},
		opWriteDownsList...),
	"GET /write-downs/{id}": opWriteDownPage,
	"POST /write-downs/{id}/post": append([]Operation{{ID: "postNetRealizableValueRun", HiddenBy: permValuationWrite, HumanOnly: true}},
		opWriteDownPage...),
}

// nrvList is the values' list as the address filters it.
func (s *Server) nrvList(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	l := ui.NRVList{KeyDate: strings.TrimSpace(q.Get(ui.FieldKeyDate)), Companies: companyOptions(s.companies(ctx, m), q.Get(ui.FieldCompany))}
	params := gen.ListNetRealizableValuesParams{PageSize: gen.NewOptInt32(writeDownPageSize), PageToken: optText(q.Get(ui.FieldPage))}
	var valid bool
	params.LegalEntityID, valid = idParam(q.Get(ui.FieldCompany))
	params.KeyDate, l.KeyDateError = dateParam(l.KeyDate)
	status := http.StatusOK
	switch {
	case !valid:
		l.Invalid, status = true, http.StatusBadRequest
	case l.KeyDateError != "":
		status = http.StatusBadRequest
	default:
		res, err := s.API.ListNetRealizableValues(ctx, params)
		if page, ok := res.(*gen.NetRealizableValuePage); ok {
			l.Rows, l.More = nrvRows(page.Items, m), nextList(ui.NRVsFor, without(q, "done"), page.NextPageToken)
			break
		}
		prob, show := s.refusal(w, r, p, "listNetRealizableValues", res, err)
		if !show {
			return
		}
		l.Refusal, status = explainIn(i18n.ValuationProblems, i18n.NRVRefused, prob, m), int(prob.Status)
	}
	s.render(w, r, status, ui.NRVs(s.page(i18n.NRVTitle, ui.NRVPath, p, m), l, q.Get("done") == nrvEntered))
}

// nrvEntered is the notice of a value just entered.
const nrvEntered = "entered"

// nrvRows are a page of values as the list shows them.
func nrvRows(items []gen.NetRealizableValue, m me) []ui.NRVRow {
	out := make([]ui.NRVRow, 0, len(items))
	for _, v := range items {
		row := ui.NRVRow{Material: v.MaterialNumber, Description: v.MaterialDescription, Plant: v.PlantCode, Company: v.CompanyCode, KeyDate: v.KeyDate,
			Price: moneyOf(v.Price), PriceUnit: v.PriceUnit}
		if m.may(permValuationRead) {
			row.Valuation = ui.ValuationPath(v.ValuationID.String())
		}
		out = append(out, row)
	}
	return out
}

// nrvTyped is what the person sent in the value's form, and what is
// wrong with it; key is the form's key, kept when the screen's own checks
// refused it.
type nrvTyped struct {
	valuation, keyDate, value, key string
	keyDateErr, valueErr           i18n.Key
}

// newNRV is the form for the valuation its address names.
func (s *Server) newNRV(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showNRVForm(w, r, p, m, http.StatusOK, nrvTyped{valuation: r.URL.Query().Get(ui.FieldValuation)}, nil)
}

// showNRVForm reads the valuation and renders the form with status,
// holding what was typed. A person who may not enter values gets no form
// and nothing read.
func (s *Server) showNRVForm(w http.ResponseWriter, r *http.Request, p *person, m me, status int, t nrvTyped, refused *ui.Refusal) {
	page := s.page(i18n.NRVNewTitle, ui.NRVPath, p, m)
	if !m.may(permValuationWrite) {
		s.render(w, r, http.StatusForbidden, ui.NewNRV(page, ui.NRVForm{Barred: true}))
		return
	}
	id, err := uuid.Parse(t.valuation)
	if err != nil {
		s.notFound(w, r)
		return
	}
	v, _, ok := s.readValuation(w, r, p, m, id)
	if !ok {
		return
	}
	s.render(w, r, status, ui.NewNRV(page, ui.NRVForm{CSRF: p.CSRF, Key: keptOrNew(t.key), Valuation: id.String(), ValuationPath: ui.ValuationPath(id.String()),
		Material: v.MaterialNumber, Description: v.MaterialDescription, Plant: v.PlantCode, Company: v.CompanyCode, Price: moneyOf(v.Price),
		PriceUnit: v.PriceUnit, Unit: v.Quantity.Unit, KeyDate: t.keyDate, Value: t.value, KeyDateError: t.keyDateErr, ValueError: t.valueErr,
		Refusal: refused}))
}

// enterNRV enters the value typed (loadNetRealizableValues): done, the
// person goes to the values of its company and key date; refused, the
// form says why with what was typed kept.
func (s *Server) enterNRV(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.NRVPath, i18n.NRVBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	f := r.PostForm
	t := nrvTyped{valuation: f.Get(ui.FieldValuation), keyDate: strings.TrimSpace(f.Get(ui.FieldKeyDate)), value: strings.TrimSpace(f.Get(ui.FieldNRVPrice)),
		key: key}
	id, err := uuid.Parse(t.valuation)
	if err != nil {
		s.notFound(w, r)
		return
	}
	// The value's currency and digits are the valuation's, as the API
	// answers it, never the form's.
	v, _, ok := s.readValuation(w, r, p, m, id)
	if !ok {
		return
	}
	body, ok := nrvBody(r.Context(), v, &t)
	if !ok {
		s.showNRVForm(w, r, p, m, http.StatusUnprocessableEntity, t, nil)
		return
	}
	res, err := s.API.LoadNetRealizableValues(r.Context(), body, gen.LoadNetRealizableValuesParams{IdempotencyKey: key})
	if _, ok := res.(*gen.NetRealizableValueListHeaders); ok {
		http.Redirect(w, r, ui.NRVsFor(url.Values{ui.FieldKeyDate: {t.keyDate}, ui.FieldCompany: {v.LegalEntityID.String()}, "done": {nrvEntered}}),
			http.StatusSeeOther)
		return
	}
	prob, show := s.refusal(w, r, p, "loadNetRealizableValues", res, err)
	if !show {
		return
	}
	t.key = "" // the API keeps its refusal under the key: a resend is another request
	s.showNRVForm(w, r, p, m, int(prob.Status), t, explainIn(i18n.ValuationProblems, i18n.NRVCreateRefused, prob, m))
}

// nrvBody checks what was typed before the API is called (t's errors,
// and ok false): the key date a date, the value an amount of zero or
// more read in the person's locale with no more digits than the
// valuation's currency shows (ADR-0005), sent in that currency.
func nrvBody(ctx context.Context, v gen.MaterialValuation, t *nrvTyped) (*gen.NetRealizableValueLoad, bool) {
	day, err := time.Parse(time.DateOnly, t.keyDate)
	if err != nil {
		t.keyDateErr = i18n.NRVKeyDateNeeded
	}
	loc, _ := i18n.From(ctx) // every request has its locale (localized)
	amount, wrong := amountBound(loc, t.value, decimals(v.Price.Amount))
	switch {
	case t.value == "":
		t.valueErr = i18n.NRVValueNeeded
	case wrong != "":
		t.valueErr = i18n.NRVValueInvalid
	}
	if t.keyDateErr != "" || t.valueErr != "" {
		return nil, false
	}
	return &gen.NetRealizableValueLoad{KeyDate: day, Items: []gen.NetRealizableValueLoadItem{{MaterialID: v.MaterialID, PlantID: v.PlantID,
		Price: gen.Money{Amount: amount.Value, Currency: v.Price.Currency}}}}, true
}
