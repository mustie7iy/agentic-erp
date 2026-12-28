package ui

import (
	"net/url"
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// Down payment requests to suppliers (ADR-0037, SAP F-47; lane scrpay):
// their list by status and company, linked from the supplier invoices'
// list, a request's page with its cancellation while it is open
// (cancelDownPaymentRequest), and the form that requests one
// (createDownPaymentRequest). What a request moves is the API's: it
// posts nothing until a payment run pays it.

// The requests' addresses, the verb of a cancellation and the form's
// fields.
const (
	DPRequestsPath    = "/down-payment-requests"
	NewDPRequestPath  = DPRequestsPath + "/new"
	DPRequestCancel   = "cancel"
	FieldDPSupplier   = "supplier"
	FieldDPOrder      = "purchase_order"
	FieldDPAmount     = "amount"
	FieldDPCurrency   = "currency"
	FieldDPTaxCode    = "tax_code"
	FieldDPDue        = "due_date"
	FieldDPReference  = "reference"
	dpRequestsFilter  = "dprequests-company"
	dpRequestFormID   = "dprequest"
	dpRequestCancelID = "dprequest-cancel"
)

// DPRequestPath is a request's page.
func DPRequestPath(id string) string { return DPRequestsPath + "/" + id }

// DPRequestsFor is the list's address with its query.
func DPRequestsFor(q url.Values) string { return listPath(DPRequestsPath, q) }

// DPRequestList is the requests' list: its status tabs, the company
// filter, a page of requests, the way to a new one, and a filter that is
// not valid or the API's refusal.
type DPRequestList struct {
	Tabs      []StatusTab
	Status    string
	Companies []Option
	New       string
	Rows      []DPRequestRow
	More      string
	Invalid   bool
	Refusal   *Refusal
}

// DPRequestRow is one request in the list.
type DPRequestRow struct {
	Path, Number, Company, Reference string
	Status                           Label
	Supplier                         PartyName
	Due                              time.Time
	Amount, Tax                      Money
}

// DPRequests is the list on the list template.
func DPRequests(s Shell, l DPRequestList) templ.Component {
	return Screen(s, statusList{Title: i18n.DPReqTitle, Lead: i18n.DPReqLead, TabsLabel: i18n.DPReqTabs, NewLabel: i18n.DPReqNew,
		RefusedTitle: i18n.DPReqRefused, Path: DPRequestsPath, FilterID: dpRequestsFilter, New: l.New, Status: l.Status, Tabs: l.Tabs,
		Companies: l.Companies, Invalid: l.Invalid, Refusal: l.Refusal}.page(func() ds.Table { return dpRequestsTable(l) }))
}

// dpRequestsTable is a page of requests, the latest due first.
func dpRequestsTable(l DPRequestList) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.DPReqTitle),
		Columns: columns([]i18n.Key{i18n.DPReqNumber, i18n.DPReqStatus, i18n.InvoiceCompany, i18n.DPReqSupplier, i18n.DPReqDue, i18n.DPReqAmount,
			i18n.DPReqTax, i18n.DPReqReference}, i18n.DPReqAmount, i18n.DPReqTax),
		Empty: ds.Empty{Icon: "payment", Title: ds.M(i18n.DPReqEmpty)}, Pagination: ds.Pagination{Next: l.More}}
	for _, r := range l.Rows {
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{ds.Code(r.Number), dpStatus(r.Status), party(r.Company),
			partyCell(r.Supplier), ds.Date(r.Due), money(r.Amount), money(r.Tax), ds.Data(r.Reference)}})
	}
	return t
}

// dpTones are the tones of the statuses the catalog names.
var dpTones = map[string]string{"open": ds.Info, "paid": ds.Success, "cleared": ds.Success, "cancelled": ds.Neutral}

// dpStatus is a request's status in its words.
func dpStatus(l Label) ds.Tag { return labelTag(l, dpTones[l.Raw]) }

// DPRequestDoc is a request's page: its facts, the notice of what was
// just done, the API's refusal and its cancellation while it is open.
type DPRequestDoc struct {
	Number, Company, TaxCode, Reference, CancelReason string
	Status                                            Label
	Supplier                                          PartyName
	SupplierPath, Order, OrderPath                    string
	Due, Created                                      time.Time
	Amount, Tax                                       Money
	Done                                              i18n.Key
	Refusal                                           *Refusal
	Cancel                                            *ReasonForm
}

// ReasonForm is a decision that takes a reason, sent at the document's
// version with the form's own key: what was typed and what is wrong with
// it.
type ReasonForm struct {
	Action, CSRF, ETag, Key, Reason string
	ReasonError                     i18n.Key
}

// DPRequest is a request's page on the document template.
func DPRequest(s Shell, d DPRequestDoc) templ.Component {
	var notices []templ.Component
	if d.Done != "" {
		notices = append(notices, ds.Message{Tone: ds.Success, ID: "dprequest-done", Title: ds.M(i18n.InvoiceDoneTitle), Body: ds.M(d.Done)})
	}
	if d.Refusal != nil {
		notices = append(notices, RefusalMessage(*d.Refusal))
	}
	facts := []ds.Fact{{Label: ds.M(i18n.InvoiceCompany), Value: party(d.Company)},
		{Label: ds.M(i18n.DPReqSupplier), Value: supplierLink(d.Supplier, d.SupplierPath)},
		{Label: ds.M(i18n.DPReqOrder), Value: codeLinkOrNone(d.Order, d.OrderPath)},
		{Label: ds.M(i18n.DPReqTaxCode), Value: codeOrNone(d.TaxCode)}, {Label: ds.M(i18n.DPReqTax), Value: money(d.Tax)},
		{Label: ds.M(i18n.DPReqReference), Value: ds.Data(d.Reference)}, {Label: ds.M(i18n.DPReqCreated), Value: ds.Date(d.Created.UTC())}}
	if d.CancelReason != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.DPReqCancelReason), Value: ds.Data(d.CancelReason)})
	}
	body := []templ.Component{ds.Card{Title: ds.M(i18n.DPReqFacts), Body: ds.Facts{Items: facts}}}
	if c := d.Cancel; c != nil {
		body = append(body, ds.Card{Body: dangerFieldForm(dpRequestCancelID, c.Action, c.CSRF, sentHidden(c.ETag, c.Key), i18n.DPReqCancelHint,
			i18n.DPReqCancelButton, msgError(ds.Field{Kind: ds.TextAreaField, ID: dpRequestCancelID + "-reason", Name: FieldComment,
				Label: ds.M(i18n.DPReqCancelReason), Value: c.Reason, Required: true}, c.ReasonError))})
	}
	title := ds.M(i18n.DPReqDocTitle)
	return Screen(s, ds.DocumentPage{
		Header: ds.PageHeader{Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.DPReqTitle), Href: DPRequestsPath}, {Label: ds.Raw(d.Number)}},
			Title: title, Code: d.Number, Status: dpStatus(d.Status),
			Facts: ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.DPReqAmount), Value: ds.Amount{Value: d.Amount.Amount, Currency: d.Amount.Currency, Large: true}},
				{Label: ds.M(i18n.DPReqDue), Value: ds.Date(d.Due)}}}},
		Notice: ds.Group(notices...), Body: ds.Group(body...)})
}

// supplierLink is a supplier by name and number, linked to its page where
// the person may open it.
func supplierLink(p PartyName, path string) templ.Component {
	if path == "" || p.Name == "" {
		return partyCell(p)
	}
	return ds.DataLink{Text: p.Number + " " + p.Name, Href: path}
}

// codeLinkOrNone is a document's number linked to its page, the number
// alone, or the word for none where there is no document.
func codeLinkOrNone(number, path string) templ.Component {
	if number == "" {
		return ds.M(i18n.LineNone)
	}
	return codeLink(number, path)
}

// DPRequestLists are the pick lists of the form's fields (lookups.go,
// ADR-0087): the suppliers searched, the currencies and the company's
// input tax codes listed.
type DPRequestLists struct {
	Supplier, Currency, TaxCodes Lookup
}

// DPRequestForm is the form that requests a down payment: the companies,
// the pick lists of its fields, what was typed, what is wrong with it,
// and the API's refusal. Barred is the page of a person who may not
// request down payments. The purchase order, a document's number, is
// typed.
type DPRequestForm struct {
	DPRequestLists
	Barred    bool
	CSRF, Key string
	Companies []Option
	Values    map[string]string
	Errors    map[string]FormSaid
	Refusal   *Refusal
}

// NewDPRequest is the form on the form template.
func NewDPRequest(s Shell, f DPRequestForm) templ.Component {
	title := ds.M(i18n.DPReqNewTitle)
	header := ds.PageHeader{Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.DPReqTitle), Href: DPRequestsPath}, {Label: title}}, Title: title,
		Sub: ds.M(i18n.DPReqNewLead)}
	if f.Barred {
		return Screen(s, barredPage(header, i18n.DPReqBarredTitle, i18n.DPReqBarred))
	}
	fields := []ds.Field{
		{Kind: ds.SelectField, ID: dpRequestFormID + "-company", Name: FieldCompany, Label: ds.M(i18n.InvoiceCompany), Required: true,
			Options: append([]ds.Option{{Value: "", Label: ds.M(i18n.ScrChooseCompany)}}, options(f.Companies)...)},
		{ID: dpRequestFormID + "-supplier", Name: FieldDPSupplier, Label: ds.M(i18n.DPReqSupplier), Help: ds.M(i18n.DPReqSupplierHint), Required: true,
			Code: true, Attrs: typed(""), Pick: f.Supplier.Search("")},
		{ID: dpRequestFormID + "-order", Name: FieldDPOrder, Label: ds.M(i18n.DPReqOrder), Help: ds.M(i18n.DPReqOrderHint), Optional: true, Code: true},
		{Kind: ds.AmountField, ID: dpRequestFormID + "-amount", Name: FieldDPAmount, Label: ds.M(i18n.DPReqAmount), Help: ds.M(i18n.DPReqAmountHint),
			Required: true},
		{ID: dpRequestFormID + "-currency", Name: FieldDPCurrency, Label: ds.M(i18n.DPReqCurrency), Help: ds.M(i18n.DPReqCurrencyHint), Required: true, Code: true,
			Pick: f.Currency.Choose(f.Values[FieldDPCurrency], false, "")},
		{ID: dpRequestFormID + "-tax", Name: FieldDPTaxCode, Label: ds.M(i18n.DPReqTaxCode), Help: ds.M(i18n.DPReqTaxCodeHint), Optional: true, Code: true,
			Pick: f.TaxCodes.Choose(f.Values[FieldDPTaxCode], true, "#"+dpRequestFormID+"-company")},
		{Kind: ds.DateField, ID: dpRequestFormID + "-due", Name: FieldDPDue, Label: ds.M(i18n.DPReqDue), Required: true},
		{ID: dpRequestFormID + "-reference", Name: FieldDPReference, Label: ds.M(i18n.DPReqReference), Help: ds.M(i18n.DPReqReferenceHint), Optional: true},
	}
	fields, wrong := saidWrong(f.Values, f.Errors, fields)
	form := ds.Form{ID: dpRequestFormID, Action: NewDPRequestPath, CSRF: f.CSRF, Hidden: []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}},
		Sections: []ds.Section{{Title: ds.M(i18n.DPReqWhat), Fields: fields}},
		Actions:  formActions(i18n.DPReqSubmit, dpRequestFormID+"-submit", i18n.DPReqBack, DPRequestsPath)}
	if len(wrong) > 0 {
		form.Errors = &ds.Message{ID: dpRequestFormID + "-errors", Title: ds.M(i18n.ScrFormErrors), Items: wrong}
	}
	var notice templ.Component
	if f.Refusal != nil {
		notice = RefusalMessage(*f.Refusal)
	}
	return Screen(s, ds.FormPage{Header: header, Notice: notice, Form: form})
}
