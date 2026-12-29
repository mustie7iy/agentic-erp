package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// Mass price changes and price uploads (changeSalesPrices,
// uploadSalesPrices, ADR-0067 As built V276), each previewed first
// (previewSalesPriceChange, previewSalesPriceUpload): the page asks for
// the change or the file, shows the records the API would record, and
// records exactly those from the preview's own form. Records are never
// changed: a batch records new ones, which the prices' list shows by the
// batch.

// The pages, under the prices' list.
const (
	SalesPriceChangePath = SalesPricesPath + "/change"
	SalesPriceUploadPath = SalesPricesPath + "/upload"
	// SalesPriceUploadPreviewPath previews an upload's file.
	SalesPriceUploadPreviewPath = SalesPriceUploadPath + "/preview"
)

// The forms' fields besides FieldCompany, FieldCurrency, FieldOrderEntryFrom,
// FieldOrderEntryTo, FieldOrderEntryCustomer and FieldIdempotency.
const (
	FieldPriceReason    = "reason"
	FieldPriceCondition = "condition_type"
	FieldPriceItemKeys  = "item_keys"
	FieldPriceGroup     = "price_group"
	FieldPricePercent   = "percent"
	FieldPriceAmount    = "amount"
	FieldPriceFile      = "file"
	FieldPriceContent   = "content" // the previewed file, sent again to record it
	FieldPriceBatch     = "batch_id"
	FieldPriceAsked     = "asked" // the change's form was sent: preview it
)

// The prices' list's FieldOrderEntryDone after a batch is recorded.
const (
	PriceBatchChanged  = "changed"
	PriceBatchUploaded = "uploaded"
)

// PriceProposal is a record a batch would record, as the preview shows
// it: its item key, for whom, its kind, its rate (a price per a quantity
// of a unit, a percentage or an amount), its days and, for a change, the
// record it is changed from; Line is an upload's file line, 0 for a
// change's.
type PriceProposal struct {
	Line           int32
	ItemKey        string
	Customer       PartyName
	Group          string
	Kind           Label
	Condition      string
	Price          *Money // a price's, or a fixed amount's (Fixed)
	Fixed          bool
	PriceUnit      int32
	Unit           string
	Percent        string
	From, To       string
	Scaled         bool
	Before         *Money // the changed record's price or amount
	BeforeFrom     string // the day the changed record is valid from
	BeforeIsAmount bool
}

// PricePreview is what a batch would record: the company, how many
// records, and the first of them (Shown of Count).
type PricePreview struct {
	Company string
	Count   int32
	Records []PriceProposal
}

// PriceRowError is a refused upload's wrong field: the file's line and
// its column, and why.
type PriceRowError struct {
	Line   string
	Column string
	Why    FormSaid
}

// PriceBatchForm is a mass change's or an upload's page: what was typed
// (Values, by field name, with what is wrong with each), the preview once
// asked for with the hidden values that record it, and the API's
// refusal. Barred is the page of a person who may not record prices.
type PriceBatchForm struct {
	Barred    bool
	CSRF, Key string
	Companies []Option
	Values    map[string]string
	Errors    map[string]FormSaid
	RowErrors []PriceRowError
	Preview   *PricePreview
	Record    []ds.Hidden // the preview's values the record sends
	Refusal   *Refusal
	Picks     PriceChangePicks
}

// PriceChangePicks are the mass change's pick lists (ADR-0087): the
// customers searched within the company, the condition types, the price
// groups and the currencies listed.
type PriceChangePicks struct {
	Customers, Conditions, Groups, Currencies Lookup
}

// SalesPriceChangePage is the mass change's page.
func SalesPriceChangePage(s Shell, f PriceBatchForm) templ.Component {
	return Screen(s, priceBatchPage(f, priceChangeHeader(), priceChangeAsk(f), SalesPriceChangePath, i18n.PriceChangeRecord, i18n.PriceChangeRecordHelp))
}

// SalesPriceUploadPage is the upload's page.
func SalesPriceUploadPage(s Shell, f PriceBatchForm) templ.Component {
	return Screen(s, priceBatchPage(f, priceUploadHeader(), priceUploadAsk(f), SalesPriceUploadPath, i18n.PriceUploadRecord, i18n.PriceUploadRecordHelp))
}

func priceChangeHeader() ds.PageHeader {
	return ds.PageHeader{Title: ds.M(i18n.PriceChangeTitle), Sub: ds.M(i18n.PriceChangeLead),
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.OrderEntryPricesTitle), Href: SalesPricesPath}, {Label: ds.M(i18n.PriceChangeTitle)}}}
}

func priceUploadHeader() ds.PageHeader {
	return ds.PageHeader{Title: ds.M(i18n.PriceUploadTitle), Sub: ds.M(i18n.PriceUploadLead),
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.OrderEntryPricesTitle), Href: SalesPricesPath}, {Label: ds.M(i18n.PriceUploadTitle)}}}
}

// priceBatchPage is the page: the form that asks, then the preview and
// the form that records it. The page's one primary button is the
// preview's until there is a preview to record.
func priceBatchPage(f PriceBatchForm, header ds.PageHeader, ask ds.Form, action string, record, help i18n.Key) templ.Component {
	switch {
	case f.Barred:
		return barredPage(header, i18n.OrderEntryBarredTitle, i18n.PriceBatchBarred)
	case len(f.Companies) == 0:
		return ds.DocumentPage{Header: header, Body: ds.Empty{Icon: "building", Title: ds.M(i18n.OrderEntryNoCompany)}}
	}
	p := ds.DocumentPage{Header: header}
	if f.Refusal != nil {
		p.Notice = RefusalMessage(*f.Refusal)
	}
	body := []templ.Component{ds.Card{Body: ask}}
	if len(f.RowErrors) > 0 {
		body = append(body, ds.Card{Title: ds.M(i18n.PriceUploadRowErrors), Body: priceRowErrors(f.RowErrors)})
	}
	if f.Preview != nil {
		body = append(body, priceBatchPreview(*f.Preview, f.CSRF, action, f.Record, record, help)...)
	}
	p.Body = ds.Group(body...)
	return p
}

// priceField is a field with its value and what is wrong with it.
func priceField(f PriceBatchForm, d ds.Field) ds.Field { return saidField(f.Values, f.Errors, d) }

// priceChangeAsk asks what to change and how: a GET form, which previews
// the change.
func priceChangeAsk(f PriceBatchForm) ds.Form {
	field := func(d ds.Field) ds.Field { return priceField(f, d) }
	submit := ds.Button{Label: ds.M(i18n.PriceBatchPreview), Submit: true, Attrs: templ.Attributes{"id": "price-change-preview"}}
	if f.Preview == nil {
		submit.Kind = ds.Primary
	}
	return ds.Form{ID: "price-change", Action: SalesPriceChangePath, Get: true, Hidden: []ds.Hidden{{Name: FieldPriceAsked, Value: "1"}},
		Errors: formErrors("price-change-errors", f.Errors),
		Sections: []ds.Section{{Title: ds.M(i18n.PriceChangeWhich), Help: ds.M(i18n.PriceChangeWhichHelp), Fields: []ds.Field{
			field(ds.Field{Kind: ds.SelectField, ID: "price-change-company", Name: FieldCompany, Label: ds.M(i18n.ProposeCompany), Options: options(f.Companies)}),
			field(ds.Field{Kind: ds.DateField, ID: "price-change-from", Name: FieldOrderEntryFrom, Label: ds.M(i18n.OrderEntryValidFrom),
				Help: ds.M(i18n.PriceChangeFromHelp)}),
			field(ds.Field{Kind: ds.DateField, ID: "price-change-to", Name: FieldOrderEntryTo, Label: ds.M(i18n.OrderEntryValidTo), Optional: true,
				Help: ds.M(i18n.PriceChangeToHelp)}),
			field(ds.Field{ID: "price-change-condition", Name: FieldPriceCondition, Label: ds.M(i18n.PriceChangeCondition), Optional: true, Code: true,
				Help: ds.M(i18n.PriceChangeConditionHelp), Pick: f.Picks.Conditions.Filter(f.Values[FieldPriceCondition], i18n.DSPickNone)}),
			field(ds.Field{Kind: ds.TextAreaField, ID: "price-change-keys", Name: FieldPriceItemKeys, Label: ds.M(i18n.PriceChangeItemKeys), Optional: true,
				Code: true, Wide: true, Help: ds.M(i18n.PriceChangeItemKeysHelp)}),
			field(ds.Field{ID: "price-change-customer", Name: FieldOrderEntryCustomer, Label: ds.M(i18n.OrderEntryCustomer), Optional: true, Code: true,
				Help: ds.M(i18n.PriceChangeCustomerHelp), Attrs: templ.Attributes{"autocomplete": "off"}, Pick: f.Picks.Customers.Among("#price-change-company")}),
			field(ds.Field{ID: "price-change-group", Name: FieldPriceGroup, Label: ds.M(i18n.PriceChangeGroup), Optional: true, Code: true,
				Pick: f.Picks.Groups.Filter(f.Values[FieldPriceGroup], i18n.DSPickNone)}),
		}}, {Title: ds.M(i18n.PriceChangeHow), Help: ds.M(i18n.PriceChangeHowHelp), Fields: []ds.Field{
			field(ds.Field{ID: "price-change-percent", Name: FieldPricePercent, Label: ds.M(i18n.PriceChangePercent), Optional: true,
				Help: ds.M(i18n.PriceChangePercentHelp), Attrs: templ.Attributes{"inputmode": "decimal", "autocomplete": "off"}}),
			field(ds.Field{ID: "price-change-amount", Name: FieldPriceAmount, Label: ds.M(i18n.PriceChangeAmount), Optional: true,
				Help: ds.M(i18n.PriceChangeAmountHelp), Attrs: templ.Attributes{"inputmode": "decimal", "autocomplete": "off"}}),
			field(ds.Field{ID: "price-change-currency", Name: FieldCurrency, Label: ds.M(i18n.EntryCurrency), Optional: true, Code: true,
				Help: ds.M(i18n.PriceChangeCurrencyHelp), Pick: f.Picks.Currencies.Choose(f.Values[FieldCurrency], true, "")}),
			field(ds.Field{ID: "price-change-reason", Name: FieldPriceReason, Label: ds.M(i18n.PriceBatchReason), Wide: true}),
		}}},
		Actions: ds.Region{Row: true, Body: ds.Group(submit, ds.Button{Label: ds.M(i18n.OrderEntryCancel), Kind: ds.Subtle, Href: SalesPricesPath})}}
}

// priceUploadAsk asks for the company, the reason and the file: a form
// that uploads the file to preview it.
func priceUploadAsk(f PriceBatchForm) ds.Form {
	field := func(d ds.Field) ds.Field { return priceField(f, d) }
	submit := ds.Button{Label: ds.M(i18n.PriceBatchPreview), Submit: true, Attrs: templ.Attributes{"id": "price-upload-preview"}}
	if f.Preview == nil {
		submit.Kind = ds.Primary
	}
	file := field(ds.Field{ID: "price-upload-file", Name: FieldPriceFile, Label: ds.M(i18n.PriceUploadFile), Help: ds.M(i18n.PriceUploadFileHelp),
		Wide: true})
	return ds.Form{ID: "price-upload", Action: SalesPriceUploadPreviewPath, Multipart: true, CSRF: f.CSRF,
		Errors: formErrors("price-upload-errors", f.Errors),
		Sections: []ds.Section{{Title: ds.M(i18n.PriceUploadWhat), Help: ds.M(i18n.PriceUploadWhatHelp), Fields: []ds.Field{
			field(ds.Field{Kind: ds.SelectField, ID: "price-upload-company", Name: FieldCompany, Label: ds.M(i18n.ProposeCompany), Options: options(f.Companies)}),
			field(ds.Field{ID: "price-upload-reason", Name: FieldPriceReason, Label: ds.M(i18n.PriceBatchReason), Wide: true}),
			ds.File(file, ".csv,text/csv"),
		}}},
		Actions: ds.Region{Row: true, Body: ds.Group(submit, ds.Button{Label: ds.M(i18n.OrderEntryCancel), Kind: ds.Subtle, Href: SalesPricesPath})}}
}

// formErrors is the summary of a form's wrong fields, linking to each,
// nil when none is wrong.
func formErrors(id string, errs map[string]FormSaid) *ds.Message {
	if len(errs) == 0 {
		return nil
	}
	return &ds.Message{ID: id, Tone: ds.Danger, Title: ds.M(i18n.PriceBatchFix)}
}

// priceRowErrors are an upload's wrong fields by the file's line and
// column.
func priceRowErrors(rows []PriceRowError) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.PriceUploadRowErrors), Density: "compact",
		Columns: columns([]i18n.Key{i18n.PriceUploadLine, i18n.PriceUploadColumn, i18n.PriceUploadWhy}, i18n.PriceUploadLine)}
	for _, r := range rows {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{ds.Raw(r.Line), code(r.Column), formSaid(r.Why)}})
	}
	return t
}

// priceBatchPreview is what the batch would record and the form that
// records it; nothing to record says so in the form's place.
func priceBatchPreview(v PricePreview, csrf, action string, hidden []ds.Hidden, record, help i18n.Key) []templ.Component {
	cards := []templ.Component{ds.Card{Title: ds.M(i18n.PriceBatchPreviewTitle), Aside: ds.Count(int(v.Count)), Body: ds.Group(
		ds.Facts{Rows: true, Items: []ds.Fact{{Label: ds.M(i18n.ProposeCompany), Value: ds.Data(v.Company)},
			{Label: ds.M(i18n.PriceBatchCount), Value: ds.Count(int(v.Count))}}},
		priceProposalTable(v))}}
	if int(v.Count) > len(v.Records) {
		cards = append(cards, ds.Message{ID: "price-batch-more", Body: ds.M(i18n.PriceBatchMore, len(v.Records), v.Count)})
	}
	if v.Count == 0 {
		return cards
	}
	form := ds.ActionForm{ID: "price-batch-record", Action: action, CSRF: csrf, Hidden: hidden, Title: ds.M(record), Help: ds.M(help),
		Submit: ds.Button{Label: ds.M(record), Kind: ds.Primary, Attrs: templ.Attributes{"id": "price-batch-record-button"}}}
	if action == SalesPriceUploadPath {
		form.Attrs = templ.Attributes{"enctype": "multipart/form-data"}
	}
	return append(cards, ds.Card{Body: form})
}

// priceProposalTable is the records the batch would record: each with
// its file line (an upload's) or the record it changes (a change's).
func priceProposalTable(v PricePreview) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.PriceBatchPreviewTitle), Density: "compact",
		Columns: columns([]i18n.Key{i18n.PriceUploadLine, i18n.OrderEntryItemKey, i18n.OrderEntryPriceFor, i18n.OrderEntryKind, i18n.OrderEntryPrice,
			i18n.OrderEntryPer, i18n.OrderEntryValidFrom, i18n.OrderEntryValidTo, i18n.PriceBatchBefore},
			i18n.PriceUploadLine, i18n.OrderEntryPrice, i18n.OrderEntryPer, i18n.PriceBatchBefore),
		Empty: ds.Empty{Icon: "tag", Title: ds.M(i18n.PriceBatchNone)}}
	for _, r := range v.Records {
		row := SalesPriceRow{ItemKey: r.ItemKey, Customer: r.Customer, Group: r.Group, Kind: r.Kind, Condition: r.Condition, Unit: r.Unit,
			Percent: r.Percent, Price: r.Price, Fixed: r.Fixed, PriceUnit: r.PriceUnit, From: r.From, To: r.To, Scaled: r.Scaled}
		line := none
		if r.Line > 0 {
			line = number(int64(r.Line))
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{line, code(r.ItemKey), salesPriceFor(row), salesPriceKind(row), salesPriceValue(row),
			salesPricePer(row), ds.Raw(r.From), salesPriceTo(row), priceBefore(r)}})
	}
	return t
}

// priceBefore is the record a change changes: its rate and the day it is
// valid from; empty for an upload's record.
func priceBefore(r PriceProposal) templ.Component {
	if r.Before == nil {
		return none
	}
	return ds.Group(money(*r.Before), ds.Value(" "), ds.M(i18n.PriceBatchBeforeFrom, r.BeforeFrom))
}
