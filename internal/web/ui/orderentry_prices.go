package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// SalesPrices is the sales prices' list (listSalesPrices): a company's
// or every company's records, by item key and a day they are valid on,
// each a price per its price unit or a discount, for every customer, a
// customer or a price group. Records are never changed: a new price is a
// new record from a later day, which the list's action records.
func SalesPrices(s Shell, l SalesPriceList) templ.Component { return Screen(s, salesPricesPage(l)) }

// salesPricesPage fills the list.
func salesPricesPage(l SalesPriceList) ds.ListPage {
	p := ds.ListPage{Header: ds.PageHeader{Title: ds.M(i18n.OrderEntryPricesTitle), Sub: ds.M(i18n.OrderEntryPricesLead)}, Filters: salesPriceFilters(l)}
	if l.New != "" {
		p.Header.Actions = ds.Group(ds.Button{Label: ds.M(i18n.PriceChangeNav), Icon: "arrow-trending", Href: l.Change},
			ds.Button{Label: ds.M(i18n.PriceUploadNav), Icon: "arrow-upload", Href: l.Upload},
			ds.Button{Label: ds.M(i18n.OrderEntryNewPrice), Kind: ds.Primary, Icon: "add", Href: l.New})
	}
	switch {
	case l.Invalid:
		p.Notice = ds.Message{Tone: ds.Danger, Title: ds.M(i18n.OrderEntryPricesRefused), Body: ds.M(i18n.FilterInvalid)}
	case l.Refusal != nil:
		p.Notice = RefusalMessage(*l.Refusal)
	default:
		p.Notice = salesPriceNotice(l)
		p.Table = salesPriceTable(l)
	}
	return p
}

// salesPriceNotice says what was just recorded: a price, or a batch's
// records, which the list then shows; a list of one batch's records says
// so. Nil for none.
func salesPriceNotice(l SalesPriceList) templ.Component {
	switch {
	case l.Created:
		return ds.Message{Tone: ds.Success, ID: "orderentry-done", Title: ds.M(i18n.OrderEntryPriceCreatedTitle), Body: ds.M(i18n.OrderEntryPriceCreated)}
	case l.Batched == PriceBatchChanged:
		return ds.Message{Tone: ds.Success, ID: "price-batch-done", Title: ds.M(i18n.PriceBatchChangedTitle), Body: ds.M(i18n.PriceBatchChangedBody)}
	case l.Batched == PriceBatchUploaded:
		return ds.Message{Tone: ds.Success, ID: "price-batch-done", Title: ds.M(i18n.PriceBatchUploadedTitle), Body: ds.M(i18n.PriceBatchUploadedBody)}
	case l.Batch:
		return ds.Message{ID: "price-batch-of", Body: ds.M(i18n.PriceBatchOfBatch)}
	}
	return nil
}

// salesPriceCompany is the selector of the filters' company, whose item
// keys the key's search offers: none where the companies could not be
// listed, and the search is the tenant's.
func salesPriceCompany(l SalesPriceList) string {
	if l.Companies == nil {
		return ""
	}
	return "#prices-company"
}

// salesPriceFilters are the list's company, item key and day; a company
// choice that could not be listed is not offered.
func salesPriceFilters(l SalesPriceList) ds.FilterBar {
	bar := ds.FilterBar{Action: SalesPricesPath, Clear: SalesPricesPath}
	if l.Companies != nil {
		bar.Fields = append(bar.Fields, ds.Field{Kind: ds.SelectField, ID: "prices-company", Name: FieldCompany, Label: ds.M(i18n.FilterCompany),
			Options: append([]ds.Option{{Label: ds.M(i18n.FilterCompanyAll)}}, options(l.Companies)...)})
	}
	bar.Fields = append(bar.Fields,
		barSearch(ds.Field{ID: "prices-key", Name: FieldOrderEntryKey, Label: ds.M(i18n.OrderEntryItemKey), Value: l.ItemKey, Code: true,
			Attrs: templ.Attributes{"translate": "no", "autocomplete": "off"}}, l.Keys, salesPriceCompany(l), ""),
		ds.Field{Kind: ds.DateField, ID: "prices-valid-on", Name: FieldOrderEntryValidOn, Label: ds.M(i18n.OrderEntryValidOn), Value: l.ValidOn})
	return bar
}

// salesPriceTable is a page of records.
func salesPriceTable(l SalesPriceList) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.OrderEntryPricesCaption),
		Columns: columns([]i18n.Key{i18n.OrderEntryItemKey, i18n.OrderEntryPriceFor, i18n.OrderEntryKind, i18n.OrderEntryPrice, i18n.OrderEntryPer,
			i18n.OrderEntryValidFrom, i18n.OrderEntryValidTo, i18n.FilterCompany}, i18n.OrderEntryPrice, i18n.OrderEntryPer),
		Empty:      ds.Empty{Icon: "tag", Title: ds.M(i18n.OrderEntryPricesEmpty)},
		Pagination: ds.Pagination{Next: l.More}}
	for _, r := range l.Rows {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{code(r.ItemKey), salesPriceFor(r), salesPriceKind(r), salesPriceValue(r),
			salesPricePer(r), ds.Raw(r.From), salesPriceTo(r), ds.Data(r.Company)}})
	}
	return t
}

// salesPriceFor is whom a record is for: a customer, a price group or
// every customer.
func salesPriceFor(r SalesPriceRow) templ.Component {
	switch {
	case r.Customer != (PartyName{}):
		return partyCell(r.Customer)
	case r.Group != "":
		return ds.Group(ds.M(i18n.OrderEntryGroup), ds.Value(" "), ds.Data(r.Group))
	}
	return ds.M(i18n.OrderEntryEveryone)
}

// salesPriceKind is a record's kind in words, its condition type beside
// it, and whether it has scale levels.
func salesPriceKind(r SalesPriceRow) templ.Component {
	parts := []templ.Component{labelMsg(r.Kind)}
	if r.Condition != "" {
		parts = append(parts, ds.Value(" "), code(r.Condition))
	}
	if r.Scaled {
		parts = append(parts, ds.Value(" "), ds.Tag{Label: ds.M(i18n.OrderEntryScaled)})
	}
	return ds.Group(parts...)
}

// salesPriceValue is a price as the API gave it, or a discount's percent.
func salesPriceValue(r SalesPriceRow) templ.Component {
	if r.Price != nil {
		return money(*r.Price)
	}
	return ds.M(i18n.OrderEntryPercent, r.Percent)
}

// salesPricePer is the quantity and unit a price is per; a discount or a
// fixed amount has none.
func salesPricePer(r SalesPriceRow) templ.Component {
	if r.Price == nil || r.Fixed {
		return ds.Raw(ds.Dash.Text)
	}
	return ds.Group(number(r.PriceUnit), ds.Value(" "), code(r.Unit))
}

// salesPriceTo is a record's last day, the dash for none.
func salesPriceTo(r SalesPriceRow) templ.Component {
	if r.To == "" {
		return ds.Raw(ds.Dash.Text)
	}
	return ds.Raw(r.To)
}

// SalesPriceFormPage is the form of a new price (ADR-0085). A person who
// may not record prices gets the page saying so in place of the form.
func SalesPriceFormPage(s Shell, f SalesPriceForm) templ.Component {
	return Screen(s, salesPriceFormPage(f))
}

// salesPriceFormPage fills the page, under the prices in the breadcrumb.
func salesPriceFormPage(f SalesPriceForm) templ.Component {
	header := ds.PageHeader{Title: ds.M(i18n.OrderEntryNewPriceTitle), Sub: ds.M(i18n.OrderEntryNewPriceLead),
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.OrderEntryPricesTitle), Href: SalesPricesPath}, {Label: ds.M(i18n.OrderEntryNewPriceTitle)}}}
	switch {
	case f.Barred:
		return barredPage(header, i18n.OrderEntryBarredTitle, i18n.OrderEntryPriceBarred)
	case len(f.Companies) == 0:
		return ds.DocumentPage{Header: header, Notice: orderEntryNotice(false, f.Refusal), Body: ds.Empty{Icon: "building", Title: ds.M(i18n.OrderEntryNoCompany)}}
	}
	return ds.FormPage{Header: header, Notice: orderEntryNotice(false, f.Refusal), Form: salesPriceForm(f)}
}

// SalesPriceFormView is the form alone, which htmx swaps in when its
// company is chosen.
func SalesPriceFormView(f SalesPriceForm) templ.Component { return salesPriceForm(f) }

// salesPriceForm is the form: what is priced, for whom, the price per a
// quantity of a unit in a currency, and the days it is valid. The
// customer is searched in the company's customers, the currency and the
// unit chosen from their lists (ADR-0087); the item key is typed, a
// material's number or the company's own key.
func salesPriceForm(f SalesPriceForm) ds.Form {
	field := func(d ds.Field) ds.Field { return saidField(f.Values, f.Errors, d) }
	var body []templ.Component
	if f.Changed {
		body = append(body, ds.Message{Tone: ds.Warning, ID: "orderentry-changed", Title: ds.M(i18n.EntryCompanyChangedTitle),
			Body: ds.M(i18n.OrderEntryCompanyChanged)})
	}
	if f.Suggest != "" {
		body = append(body, ds.Live{Get: f.Suggest})
	}
	return ds.Form{ID: "orderentry-price", Action: NewSalesPricePath, CSRF: f.CSRF,
		Hidden: []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}, {Name: FieldFilledFor, Value: f.FilledFor}},
		Sections: []ds.Section{{Title: ds.M(i18n.OrderEntryPriceWhat), Fields: []ds.Field{
			field(ds.Field{Kind: ds.SelectField, ID: "price-company", Name: FieldCompany, Label: ds.M(i18n.ProposeCompany), Options: options(f.Companies),
				Attrs: templ.Attributes{"hx-post": string(templ.URL(NewSalesPricePath)), "hx-trigger": "change", "hx-target": "#orderentry-price",
					"hx-swap": "outerHTML", "hx-vals": `{"` + FieldOp + `":"` + OpCompany + `"}`}}),
			field(ds.Field{ID: "price-key", Name: FieldOrderEntryKey, Label: ds.M(i18n.OrderEntryItemKey), Help: ds.M(i18n.OrderEntryPriceKeyHint), Code: true,
				Attrs: templ.Attributes{"list": oeMaterials, "autocomplete": "off"}}),
			offered(field(ds.Field{ID: "price-customer", Name: FieldOrderEntryCustomer, Label: ds.M(i18n.OrderEntryCustomer), Help: ds.M(i18n.OrderEntryPriceCustomerHint),
				Code: true, Optional: true, Attrs: templ.Attributes{"list": oeCustomers, "autocomplete": "off"}}), f.Customers.Search("#price-company")),
		}}, {Title: ds.M(i18n.OrderEntryPriceHow), Fields: []ds.Field{
			field(ds.Field{ID: "price-amount", Name: FieldOrderEntryPrice, Label: ds.M(i18n.OrderEntryPrice), Attrs: templ.Attributes{"inputmode": "decimal",
				"autocomplete": "off"}}),
			offered(field(ds.Field{ID: "price-currency", Name: FieldCurrency, Label: ds.M(i18n.EntryCurrency), Code: true}),
				f.Currencies.Choose(f.Values[FieldCurrency], false, "")),
			field(ds.Field{ID: "price-per", Name: FieldOrderEntryPriceUnit, Label: ds.M(i18n.OrderEntryPriceUnit), Help: ds.M(i18n.OrderEntryPriceUnitHint),
				Optional: true, Attrs: templ.Attributes{"inputmode": "numeric", "autocomplete": "off"}}),
			offered(field(ds.Field{ID: "price-unit", Name: FieldOrderEntryUnit, Label: ds.M(i18n.OrderEntryUnit), Code: true,
				Attrs: templ.Attributes{"list": oeUnits, "autocomplete": "off"}}), f.Units.Choose(f.Values[FieldOrderEntryUnit], false, "")),
			field(ds.Field{Kind: ds.DateField, ID: "price-from", Name: FieldOrderEntryFrom, Label: ds.M(i18n.OrderEntryValidFrom)}),
			field(ds.Field{Kind: ds.DateField, ID: "price-to", Name: FieldOrderEntryTo, Label: ds.M(i18n.OrderEntryValidTo), Help: ds.M(i18n.OrderEntryValidToHint),
				Optional: true}),
		}}},
		Body: ds.Group(body...),
		Actions: ds.Region{Row: true, Body: ds.Group(
			ds.Button{Label: ds.M(i18n.OrderEntryPriceSave), Kind: ds.Primary, Submit: true, Name: FieldOp, Value: "send", Attrs: templ.Attributes{"id": "price-save"}},
			ds.Button{Label: ds.M(i18n.OrderEntryCancel), Kind: ds.Subtle, Href: SalesPricesPath})}}
}
