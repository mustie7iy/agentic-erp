package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// Rates is the exchange rates' list (batch 117, ADR-0085) on the list
// template: the rates by type and currency pair, the newest first, or
// those in effect on a day; a person who may record rates is offered the
// form. A rate is the API's decimal string, written with every digit.
func Rates(s Shell, l RateList) templ.Component {
	return Screen(s, ratesPage(l))
}

// ratesPage fills the list.
func ratesPage(l RateList) ds.ListPage {
	p := ds.ListPage{Header: ds.PageHeader{Title: ds.M(i18n.MasterRatesTitle), Sub: ds.M(i18n.MasterRatesLead)}, Filters: rateFilters(l.Filters)}
	if l.New != "" {
		p.Header.Actions = ds.Button{Label: ds.M(i18n.MasterRateNew), Kind: ds.Primary, Icon: "add", Href: l.New}
	}
	var notices []templ.Component
	if l.Done {
		notices = append(notices, ds.Message{Tone: ds.Success, ID: "rate-done", Title: ds.M(i18n.InvoiceDoneTitle), Body: ds.M(i18n.MasterRateDone)})
	}
	if l.Refusal != nil {
		notices = append(notices, RefusalMessage(*l.Refusal))
	} else {
		p.Table = ratesTable(l)
	}
	p.Notice = ds.Group(notices...)
	return p
}

// rateFilters are the list's filters, a plain GET form: the rate type,
// the pair's currencies and the day the rate is in effect on.
func rateFilters(f RateFilters) ds.FilterBar {
	return ds.FilterBar{Action: ExchangeRatesPath, Clear: ExchangeRatesPath, Fields: []ds.Field{
		{Kind: ds.SelectField, ID: "rates-type", Name: FieldRateType, Label: ds.M(i18n.MasterRateType), Options: choices(i18n.MasterRateTypeAll, RateTypes, f.Type)},
		currencyField("rates-from", FieldFromCurrency, i18n.MasterRateFrom, f.From, f.FromError, f.Currency),
		currencyField("rates-to", FieldToCurrency, i18n.MasterRateTo, f.To, f.ToError, f.Currency),
		msgError(ds.Field{Kind: ds.DateField, ID: "rates-valid-on", Name: FieldValidOn, Label: ds.M(i18n.MasterRateValidOn),
			Value: f.ValidOn}, f.ValidError),
	}}
}

// currencyField is a filter's currency, chosen from the currencies (every
// currency its empty choice) or, by a person who may not read them, typed
// by its ISO code, with what is wrong with it.
func currencyField(id, name string, label i18n.Key, value string, err i18n.Key, currencies Lookup) ds.Field {
	return filtered(msgError(ds.Field{ID: id, Name: name, Label: ds.M(label), Help: ds.M(i18n.MasterCurrencyHint), Value: value, Code: true,
		Attrs: templ.Attributes{"translate": "no", "autocomplete": "off", "maxlength": "3"}}, err), currencies.Filter(value, i18n.InvoicesStatusAll))
}

// ratesTable is a page of rates.
func ratesTable(l RateList) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.MasterRatesCaption),
		Columns: []ds.Column{{Label: ds.M(i18n.MasterRateType)}, {Label: ds.M(i18n.MasterRateFrom)}, {Label: ds.M(i18n.MasterRateTo)},
			{Label: ds.M(i18n.MasterRateValidFrom)}, {Label: ds.M(i18n.MasterRate), Numeric: true}, {Label: ds.M(i18n.MasterRateSource)},
			{Label: ds.M(i18n.MasterRateRecorded)}, {Label: ds.M(i18n.MasterRateRecordedBy)}},
		Empty:      ds.Empty{Icon: "currency-dollar-euro", Title: ds.M(i18n.MasterRatesEmpty)},
		Pagination: ds.Pagination{Next: l.More},
	}
	// The day a rate was recorded alone, in UTC, as the periods' list
	// writes the day of a change: no screen states a time's zone yet.
	for _, r := range l.Rows {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{
			labelMsg(r.Type), ds.Code(r.From), ds.Code(r.To), ds.Date(r.ValidFrom), ds.Number(r.Rate), ds.Data(r.Source),
			ds.Date(r.RecordedAt.UTC()), principal(r.RecordedBy),
		}})
	}
	return t
}

// RateNew is the form that records an exchange rate, on the form
// template: rates are insert-only, so there is no change form. A person
// who may not record rates is told so in place of the form.
func RateNew(s Shell, f RateForm) templ.Component {
	return Screen(s, rateFormPage(f))
}

// rateFormPage fills the page.
func rateFormPage(f RateForm) templ.Component {
	header := ds.PageHeader{
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.MasterNavRates), Href: ExchangeRatesPath}, {Label: ds.M(i18n.MasterRateNewTitle)}},
		Title:      ds.M(i18n.MasterRateNewTitle), Sub: ds.M(i18n.MasterRateNewLead),
	}
	if f.Barred {
		return barredPage(header, i18n.MasterRateBarredTitle, i18n.MasterRateBarred)
	}
	var notice templ.Component
	if f.Refusal != nil {
		notice = RefusalMessage(*f.Refusal)
	}
	return ds.FormPage{Header: header, Notice: notice, Form: rateForm(f)}
}

// rateForm posts the rate with the CSRF token and the form's own
// idempotency key; createExchangeRate takes no If-Match (it creates).
func rateForm(f RateForm) ds.Form {
	field := func(fd ds.Field) ds.Field { return msgError(fd, f.Errors[fd.Name]) }
	plain := templ.Attributes{"translate": "no", "autocomplete": "off"}
	return ds.Form{ID: "rate-form", Action: RateNewPath, CSRF: f.CSRF, Hidden: []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}},
		Sections: []ds.Section{{Fields: []ds.Field{
			field(ds.Field{Kind: ds.SelectField, ID: "rate-type", Name: FieldRateType, Label: ds.M(i18n.MasterRateType), Required: true,
				Options: choices("", RateTypes, f.Type)}),
			field(ds.Field{Kind: ds.DateField, ID: "rate-valid-from", Name: FieldValidFrom, Label: ds.M(i18n.MasterRateValidFrom),
				Help: ds.M(i18n.MasterRateValidFromHint), Value: f.ValidFrom, Required: true}),
			picked(field(ds.Field{ID: "rate-from", Name: FieldFromCurrency, Label: ds.M(i18n.MasterRateFrom), Help: ds.M(i18n.MasterCurrencyHint), Value: f.From,
				Code: true, Required: true, Attrs: plain}), f.Currency.Choose(f.From, false, "")),
			picked(field(ds.Field{ID: "rate-to", Name: FieldToCurrency, Label: ds.M(i18n.MasterRateTo), Help: ds.M(i18n.MasterCurrencyHint), Value: f.To,
				Code: true, Required: true, Attrs: plain}), f.Currency.Choose(f.To, false, "")),
			field(ds.Field{ID: "rate-rate", Name: FieldRate, Label: ds.M(i18n.MasterRate), Help: ds.M(i18n.MasterRateHint), Value: f.Rate,
				Code: true, Required: true, Attrs: templ.Attributes{"translate": "no", "autocomplete": "off", "inputmode": "decimal"}}),
			field(ds.Field{ID: "rate-source", Name: FieldSource, Label: ds.M(i18n.MasterRateSource), Help: ds.M(i18n.MasterRateSourceHint), Value: f.Source,
				Required: true, Attrs: plain}),
		}}},
		Actions: ds.Group(ds.Button{Label: ds.M(i18n.MasterRateSubmit), Kind: ds.Primary, Submit: true, Attrs: templ.Attributes{"id": "rate-submit"}},
			ds.Button{Label: ds.M(i18n.MasterRateCancel), Kind: ds.Subtle, Href: ExchangeRatesPath})}
}
