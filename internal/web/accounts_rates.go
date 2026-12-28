package web

import (
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The exchange rates (batch 117, lane masterdata): the list by type,
// currency pair and the day a rate is in effect on (listExchangeRates),
// and the form that records one (createExchangeRate). Rates are
// insert-only, so there is no change and no deletion. A rate is the
// API's decimal string from the form to the API and back to the page:
// the workspace never parses it into a number.

// decimalString is the contract's Decimal: what a rate is sent as. That
// a rate is positive is the API's rule (ledger.invalid_rate).
var decimalString = regexp.MustCompile(`^-?(0|[1-9][0-9]{0,15})(\.[0-9]{1,12})?$`)

// maxRateSource is the longest source the API takes.
const maxRateSource = 40

// currencyTyped is a currency code as typed, in capitals.
func currencyTyped(v string) string { return strings.ToUpper(strings.TrimSpace(v)) }

// rateList is the exchange rates' list, the newest first.
func (s *Server) rateList(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	q := r.URL.Query()
	l := ui.RateList{Done: q.Get("done") == "recorded", Filters: ui.RateFilters{Type: q.Get(ui.FieldRateType), From: currencyTyped(q.Get(ui.FieldFromCurrency)),
		To: currencyTyped(q.Get(ui.FieldToCurrency)), ValidOn: strings.TrimSpace(q.Get(ui.FieldValidOn)),
		Currency: s.lookupList(r.Context(), m, ui.LookupCurrency, uuid.Nil)}}
	if m.may(permMaintainRates) {
		l.New = ui.RateNewPath
	}
	status := http.StatusOK
	if params, valid := rateParams(q, &l.Filters); !valid {
		status = http.StatusUnprocessableEntity
	} else {
		res, err := s.API.ListExchangeRates(r.Context(), params)
		page, isPage := res.(*gen.ExchangeRatePage)
		if !isPage {
			prob, show := s.refusal(w, r, p, "listExchangeRates", res, err)
			if !show {
				return
			}
			l.Refusal, status = explainIn(i18n.MasterProblems, i18n.MasterRatesRefused, prob, m), int(prob.Status)
		} else {
			l.Rows = s.rateRows(r, p, page.Items)
			if next := page.NextPageToken.Or(""); next != "" {
				l.More = ui.RatesFor(with(without(q, "done"), "page", next))
			}
		}
	}
	s.render(w, r, status, ui.Rates(s.page(i18n.MasterRatesTitle, ui.ExchangeRatesPath, p, m), l))
}

// rateParams are the API's filters the query asks for; a currency or a
// day that is none is its filter's error, and the list is not asked for.
func rateParams(q url.Values, f *ui.RateFilters) (gen.ListExchangeRatesParams, bool) {
	params := gen.ListExchangeRatesParams{PageSize: gen.NewOptInt32(masterPageSize), OrderBy: gen.NewOptString("valid_from desc")}
	if f.Type != "" {
		params.RateType = gen.NewOptString(f.Type)
	}
	for _, c := range []struct {
		value string
		set   *gen.OptString
		err   *i18n.Key
	}{{f.From, &params.FromCurrency, &f.FromError}, {f.To, &params.ToCurrency, &f.ToError}} {
		switch {
		case c.value == "":
		case !currencyCode.MatchString(c.value):
			*c.err = i18n.MasterCurrencyInvalid
		default:
			*c.set = gen.NewOptString(c.value)
		}
	}
	params.ValidOn, f.ValidError = dateParam(f.ValidOn)
	if v := q.Get("page"); v != "" {
		params.PageToken = gen.NewOptString(v)
	}
	return params, f.FromError == "" && f.ToError == "" && f.ValidError == ""
}

// rateRows are a page of rates, each with who recorded it by name.
func (s *Server) rateRows(r *http.Request, p *person, items []gen.ExchangeRate) []ui.RateRow {
	ids := make([]uuid.UUID, 0, len(items))
	for _, x := range items {
		ids = append(ids, x.CreatedBy)
	}
	names := s.names(r.Context(), p, ids)
	out := make([]ui.RateRow, 0, len(items))
	for _, x := range items {
		out = append(out, ui.RateRow{Type: labelOf(exchangeRateTypes, x.RateType), From: x.FromCurrency, To: x.ToCurrency, ValidFrom: x.ValidFrom,
			Rate: string(x.Rate), Source: x.Source, RecordedAt: x.CreatedAt, RecordedBy: names[x.CreatedBy]})
	}
	return out
}

// rateTyped is what the person sent in the rate form, what is wrong with
// it by field, and the API's refusal of it; the form is rendered again
// with it.
type rateTyped struct {
	kind, from, to, validFrom, rate, source string
	errs                                    map[string]i18n.Key
	refusal                                 *ui.Refusal
}

// check is what is wrong with the rate, checked before the API is called
// so it stays on the page, and the body to send: the rate as typed.
func (t *rateTyped) check() gen.ExchangeRateCreate {
	t.errs = map[string]i18n.Key{}
	body := gen.ExchangeRateCreate{RateType: t.kind, FromCurrency: t.from, ToCurrency: t.to, Rate: gen.Decimal(t.rate), Source: t.source}
	if t.kind == "" {
		t.errs[ui.FieldRateType] = i18n.MasterRateTypeNeeded
	}
	for name, v := range map[string]string{ui.FieldFromCurrency: t.from, ui.FieldToCurrency: t.to} {
		if !currencyCode.MatchString(v) {
			t.errs[name] = i18n.MasterCurrencyInvalid
		}
	}
	var dateErr i18n.Key
	if body.ValidFrom, dateErr = requiredDate(t.validFrom); dateErr != "" {
		t.errs[ui.FieldValidFrom] = dateErr
	}
	if !decimalString.MatchString(t.rate) {
		t.errs[ui.FieldRate] = i18n.MasterRateInvalid
	}
	if n := utf8.RuneCountInString(t.source); n == 0 || n > maxRateSource {
		t.errs[ui.FieldSource] = i18n.MasterRateSourceInvalid
	}
	return body
}

// rateNew is the form that records a rate, empty.
func (s *Server) rateNew(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showRateForm(w, r, p, m, http.StatusOK, rateTyped{})
}

// showRateForm renders the form, fresh (a new idempotency key), holding
// what was sent and what is wrong with it. A person who may not record
// rates gets no form, and the page says so.
func (s *Server) showRateForm(w http.ResponseWriter, r *http.Request, p *person, m me, status int, t rateTyped) {
	f := ui.RateForm{CSRF: p.CSRF, Key: uuid.NewString(), Type: t.kind, From: t.from, To: t.to, ValidFrom: t.validFrom, Rate: t.rate, Source: t.source,
		Errors: t.errs, Refusal: t.refusal, Barred: !m.may(permMaintainRates)}
	if f.Barred {
		status = http.StatusForbidden
	} else {
		f.Currency = s.lookupList(r.Context(), m, ui.LookupCurrency, uuid.Nil)
	}
	s.render(w, r, status, ui.RateNew(s.page(i18n.MasterRateNewTitle, ui.ExchangeRatesPath, p, m), f))
}

// rateCreate records the rate (createExchangeRate): done, the person
// goes to the list of the rate's pair and type, which says so; refused,
// the form says why and keeps what was sent.
func (s *Server) rateCreate(w http.ResponseWriter, r *http.Request, p *person) {
	key := r.PostForm.Get(ui.FieldIdempotency)
	if _, err := uuid.Parse(key); err != nil {
		// Not the page's form: nothing to keep or explain.
		s.render(w, r, http.StatusBadRequest, ui.Problem(s.chrome(r, i18n.RefusedTitle), i18n.RefusedTitle, i18n.ProblemInvoiceBody, ui.ExchangeRatesPath,
			i18n.MasterRateCancel))
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	f := r.PostForm
	t := rateTyped{kind: f.Get(ui.FieldRateType), from: currencyTyped(f.Get(ui.FieldFromCurrency)), to: currencyTyped(f.Get(ui.FieldToCurrency)),
		validFrom: strings.TrimSpace(f.Get(ui.FieldValidFrom)), rate: strings.TrimSpace(f.Get(ui.FieldRate)), source: strings.TrimSpace(f.Get(ui.FieldSource))}
	body := t.check()
	if len(t.errs) > 0 {
		s.showRateForm(w, r, p, m, http.StatusUnprocessableEntity, t)
		return
	}
	res, err := s.API.CreateExchangeRate(r.Context(), &body, gen.CreateExchangeRateParams{IdempotencyKey: key})
	if _, created := res.(*gen.ExchangeRateHeaders); created {
		http.Redirect(w, r, ui.RatesFor(url.Values{ui.FieldRateType: {t.kind}, ui.FieldFromCurrency: {t.from}, ui.FieldToCurrency: {t.to}, "done": {"recorded"}}),
			http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "createExchangeRate", res, err); show {
		t.refusal = explainIn(i18n.MasterProblems, i18n.MasterRateRefused, prob, m)
		s.showRateForm(w, r, p, m, int(prob.Status), t)
	}
}
