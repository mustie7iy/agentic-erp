package ui

import (
	"strconv"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// ReturnReasons are the reasons a returns order is created for, in the
// order the form offers them (ReturnsOrderCreate.reason).
var ReturnReasons = []string{"defective", "wrong_item", "not_wanted", "other"}

// ReturnReasonKeys are the reasons' words.
var ReturnReasonKeys = map[string]i18n.Key{"defective": i18n.ReturnsReasonDefective, "wrong_item": i18n.ReturnsReasonWrongItem,
	"not_wanted": i18n.ReturnsReasonNotWanted, "other": i18n.ReturnsReasonOther}

// ReturnsForm is the form that returns a posted billing document's
// items: the document (its id, and what the API says of it where the
// person may read it), the reason, a line for each billed item, the
// form's own idempotency key, what is wrong, and the API's refusal.
// Barred is a person who may not create returns orders, NoBilling a form
// opened without a document, Invalid one whose document is no id.
type ReturnsForm struct {
	Barred, NoBilling, Invalid bool
	BillingID, CSRF, Key       string
	Billing                    *ReturnsBillingView
	BillingRefusal             *Refusal
	Reason, Text               string
	ReasonError, TextError     i18n.Key
	Lines                      []ReturnsFormLine
	LinesError                 i18n.Key
	Refusal                    *Refusal
}

// ReturnsBillingView is the billing document a form returns from: its
// number and page, its customer, company and date.
type ReturnsBillingView struct {
	Number, Path, Customer, Company string
}

// ReturnsFormLine is a billed item and what was typed of it: the quantity
// returned (a credit memo request by amount types the amount credited,
// shown beside the item's net amount and what is credited of it already,
// in Unit, the document's currency), and what is wrong with it.
type ReturnsFormLine struct {
	No                     int32
	Key, Description, Unit string
	Billed, Amount         string
	Credited               string
	CreditedCurrency       string // the credited amount's own currency
	Quantity               string
	Error                  i18n.Key
}

// NewReturns is the form (ADR-0085).
func NewReturns(s Shell, f ReturnsForm) templ.Component {
	return Screen(s, returnsFormPage(f))
}

// returnsFormPage fills the page: the form template, or the document
// template with a message alone where there is no form to fill.
func returnsFormPage(f ReturnsForm) templ.Component {
	header := ds.PageHeader{
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.ReturnsNav), Href: ReturnsPath}, {Label: ds.M(i18n.ReturnsNewTitle)}},
		Title:      ds.M(i18n.ReturnsNewTitle), Sub: ds.M(i18n.ReturnsNewLead),
	}
	if page, ok := noDocumentPage(header, f.Barred, f.NoBilling, f.Invalid, i18n.ReturnsBarredTitle, i18n.ReturnsBarred, i18n.ReturnsNoBilling); ok {
		return page
	}
	reasons := make([]ds.Option, 0, len(ReturnReasons))
	for _, r := range ReturnReasons {
		reasons = append(reasons, ds.Option{Value: r, Label: ds.M(ReturnReasonKeys[r]), Selected: r == f.Reason})
	}
	fields := []ds.Field{
		msgError(ds.Field{Kind: ds.SelectField, ID: "returns-reason", Name: FieldRetReason, Label: ds.M(i18n.ReturnsReason), Options: reasons,
			Required: true}, f.ReasonError),
		msgError(ds.Field{Kind: ds.TextAreaField, ID: "returns-text", Name: FieldRetText, Label: ds.M(i18n.ReturnsReasonText),
			Help: ds.M(i18n.ReturnsReasonTextHint), Value: f.Text, Optional: true, Wide: true}, f.TextError),
	}
	hidden, lines := billedLines("returns-lines", f.Lines, f.LinesError, false)
	return ds.FormPage{Header: header, Notice: refusalsOf(f.Refusal, f.BillingRefusal), Form: ds.Form{
		ID: "returns-form", Action: NewReturnsPath, CSRF: f.CSRF,
		Hidden:   append([]ds.Hidden{{Name: FieldIdempotency, Value: f.Key}, {Name: ReturnsBilling, Value: f.BillingID}}, hidden...),
		Sections: []ds.Section{{Title: ds.M(i18n.ReturnsNewSection), Fields: fields}},
		Body:     ds.Group(billingViewCard(f.Billing), lines),
		Actions:  formActions(i18n.ReturnsNewButton, "returns-submit", i18n.ReturnsBack, ReturnsPath),
	}}
}

// noDocumentPage is a form's page where there is no form to fill: a
// person who may not create the document, or a form opened without the
// billing document it starts from (or with one that is no id).
func noDocumentPage(header ds.PageHeader, barred, none, invalid bool, barredTitle, barredBody, noneBody i18n.Key) (templ.Component, bool) {
	switch {
	case barred:
		return barredPage(header, barredTitle, barredBody), true
	case none, invalid:
		body := ds.M(noneBody)
		if invalid {
			body = ds.M(i18n.FilterInvalid)
		}
		return ds.DocumentPage{Header: header, Notice: ds.Message{Tone: ds.Warning, Title: ds.M(i18n.ReturnsNoBillingTitle), Body: body,
			Actions: ds.Link{Label: ds.M(i18n.ReturnsBillingLink), Href: BillingFor(nil)}}}, true
	}
	return nil, false
}

// refusalsOf are the refusals said above a form, the write's first.
func refusalsOf(refusals ...*Refusal) templ.Component {
	var out []templ.Component
	for _, r := range refusals {
		if r != nil {
			out = append(out, RefusalMessage(*r))
		}
	}
	return noticeGroup(out)
}

// billingViewCard is the billing document a form starts from; nothing
// where it was not read.
func billingViewCard(b *ReturnsBillingView) templ.Component {
	if b == nil {
		return none
	}
	return ds.Card{Title: ds.M(i18n.ReturnsBillingDoc), Body: ds.Facts{Items: []ds.Fact{
		{Label: ds.M(i18n.ReturnsBillingDoc), Value: codeLink(b.Number, b.Path)},
		{Label: ds.M(i18n.BillingCustomer), Value: ds.Data(b.Customer)},
		{Label: ds.M(i18n.InvoiceCompany), Value: ds.Data(b.Company)},
	}}}
}

// billedLines are a line for each billed item: the quantity returned of
// it, or, by amount, the net amount credited (each "" leaves the item
// out), and the hidden fields that send each item's number and unit
// beside it.
func billedLines(id string, lines []ReturnsFormLine, err i18n.Key, byAmount bool) ([]ds.Hidden, templ.Component) {
	if lines == nil {
		return nil, none
	}
	head, help := i18n.ReturnsLineQuantity, i18n.ReturnsLinesHint
	if byAmount {
		head, help = i18n.MemoRequestsLineAmount, i18n.MemoRequestsLinesHint
	}
	var hidden []ds.Hidden
	l := ds.EditLines{ID: id, Title: ds.M(i18n.BillingItemsTitle), Help: ds.M(help), Error: keyMsg(err), Columns: columns([]i18n.Key{i18n.SalesOrderItem, head}, head)}
	for i, line := range lines {
		hidden = append(hidden, ds.Hidden{Name: FieldRetItem, Value: itemNo(line.No)}, ds.Hidden{Name: FieldRetUnit, Value: line.Unit})
		billed := ds.M(i18n.ReturnsLineBilled, line.No, line.Description, line.Billed, line.Unit)
		if byAmount {
			billed = ds.M(i18n.MemoRequestsLineBilled, line.No, line.Description, line.Amount, line.Unit, line.Credited, line.CreditedCurrency)
		}
		l.Lines = append(l.Lines, ds.EditLine{Head: billed, Cells: []ds.EditCell{{ID: id + "-" + strconv.Itoa(i), Name: FieldRetQuantity, Value: line.Quantity,
			Error: keyMsg(line.Error), Numeric: true, Attrs: templ.Attributes{"inputmode": "decimal"}}}})
	}
	return hidden, l
}
