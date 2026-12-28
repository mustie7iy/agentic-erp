package ui

import (
	"strconv"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The forms that record a collector's records (lane scrcoll): assigning a
// customer to a collector, a contact with a customer, a promise to pay
// and a dunning block. A promise names some of the customer's open items
// and a block may name one, so those two forms choose the company and the
// customer first, in a plain GET form, and then list the customer's open
// items (listOpenItems, a page at a time) beside their own fields; the
// customer they post is the one that choice found, by its id. The API
// decides every rule (an item open, a date not past, a promise in the
// company's currency); the forms check only what they can read.

// CollForm is a record's form: its kind, what was typed and what is wrong
// with it by field, the choices it offers, and for a promise or a block
// the customer chosen and its open items.
type CollForm struct {
	Kind      string
	Action    string
	CSRF      string
	Key       string
	Barred    bool // the person may not record one: no form
	Values    map[string]string
	Errors    map[string]FormSaid
	Companies []Option
	People    []Option // the collectors to choose from
	Outcomes  []Option // the contact outcomes suggested to a person who may not read their list
	Picks     CollPicks
	Zone      string // the company's time zone a contact's time is in
	// Customer is the customer a promise's or a block's form chose (its
	// id in CustomerID); nil until one is.
	Customer     *PartyName
	CustomerID   string
	Items        []ClearingChoice
	More         string
	ItemsRefusal *Refusal
	ChooseError  i18n.Key
	Refusal      *Refusal
}

// CollPicks are the pick lists of the forms' fields (lookups.go): the
// customers searched, and the contact outcomes, the currencies, the
// company's output tax codes with the regions they name and its payment
// methods listed. A kind's form takes those of its own fields.
type CollPicks struct {
	Customers, Outcomes, Currencies, TaxCodes, Regions, Methods Lookup
}

// CollChooses says whether the kind's form chooses the customer first.
func CollChooses(kind string) bool {
	if kind == CollRefunds {
		return true
	}
	return kind == CollPromises || kind == CollBlocks || kind == CollDisputes
}

// NewCollRecord is the form's page on the form template; a person who may
// not record one gets a notice in its place.
func NewCollRecord(s Shell, f CollForm) templ.Component {
	return Screen(s, collFormPage(f))
}

// collFormPage fills the page: the choice of the customer until a promise
// or a block has one, else the form.
func collFormPage(f CollForm) templ.Component {
	x := collTextsOf[f.Kind]
	title := ds.M(x.newLabel)
	header := ds.PageHeader{Breadcrumb: ds.Breadcrumb{{Label: ds.M(collNav(f.Kind)), Href: collNavPath(f.Kind)},
		{Label: ds.M(x.title), Href: collBackPath(f.Kind)}, {Label: title}}, Title: title, Sub: ds.M(x.formLead)}
	switch {
	case f.Barred:
		return barredPage(header, x.barred, i18n.CollRecBarredBody)
	case len(f.Companies) == 0:
		return ds.DocumentPage{Header: header, Notice: doneOrRefused("", "", f.Refusal), Body: ds.Empty{Icon: "building", Title: ds.M(i18n.EntryNoCompany)}}
	case CollChooses(f.Kind) && f.Customer == nil:
		return ds.FormPage{Header: header, Notice: doneOrRefused("", "", f.Refusal), Form: collChooseForm(f)}
	}
	if f.Customer != nil {
		header.Facts = ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.CollectionCustomer), Value: partyCell(*f.Customer)}}}
	}
	return ds.FormPage{Header: header, Notice: doneOrRefused("", "", f.Refusal), Form: collRecordForm(f)}
}

// collNav is the area a kind's form is under: the dispute cases', or the
// worklist's.
func collNav(kind string) i18n.Key {
	switch kind {
	case CollDisputes:
		return i18n.CollectionNavDisputes
	case CollDownPayments, CollRefunds, CollRequestRefund:
		return i18n.ArInvoiceNav
	}
	return i18n.CollectionNav
}

// collNavPath is that area's page.
func collNavPath(kind string) string {
	switch kind {
	case CollDisputes:
		return DisputesPath
	case CollDownPayments, CollRefunds, CollRequestRefund:
		return ArInvoicesPath
	}
	return CollectionsPath
}

// collChooseForm chooses the company and the customer of a promise or a
// block: a GET form to the form's own address, which lists the
// customer's open items.
func collChooseForm(f CollForm) ds.Form {
	fields := []ds.Field{
		{Kind: ds.SelectField, ID: "coll-choose-company", Name: FieldCompany, Label: ds.M(i18n.ProposeCompany), Options: options(f.Companies)},
		{ID: "coll-choose-customer", Name: FieldCollCustomer, Label: ds.M(i18n.CollectionCustomer), Help: ds.M(i18n.CollRecCustomerHint),
			Code: true, Required: true, Attrs: typed(""), Pick: f.Picks.Customers.Search("")},
	}
	fields, wrong := saidWrong(f.Values, f.Errors, fields)
	form := ds.Form{ID: "coll-choose", Action: collPaths[f.Kind] + "/new", Get: true, Sections: []ds.Section{{Title: ds.M(i18n.CollRecChooseTitle),
		Help: ds.M(i18n.CollRecChooseHint), Fields: fields}},
		Actions: ds.Button{Label: ds.M(i18n.CollRecChooseButton), Kind: ds.Primary, Submit: true, Attrs: templ.Attributes{"id": "coll-choose-button"}}}
	form.Errors = collErrors(wrong)
	return form
}

// collErrors is a form's summary of what is wrong, each wrong field
// linked; nil when nothing is.
func collErrors(wrong []ds.Link) *ds.Message {
	if len(wrong) == 0 {
		return nil
	}
	return &ds.Message{ID: "coll-errors", Title: ds.M(i18n.CollRecFormErrors), Items: wrong}
}

// collRecordForm is the form that records the record: its fields by kind,
// a promise's or a block's open items, its hidden company and customer
// where they were chosen, and its button.
func collRecordForm(f CollForm) ds.Form {
	x := collTextsOf[f.Kind]
	fields, wrong := saidWrong(f.Values, f.Errors, collFields(f))
	hidden := []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}}
	if f.Customer != nil {
		hidden = append(hidden, ds.Hidden{Name: FieldCompany, Value: f.Values[FieldCompany]}, ds.Hidden{Name: FieldCollCustomerID, Value: f.CustomerID})
	}
	if f.Kind == CollPromises {
		hidden = append(hidden, ds.Hidden{Name: FieldCurrency, Value: f.Values[FieldCurrency]})
	}
	if f.Kind == CollDisputes {
		// The items listed, in their order, each with its currency: a
		// case's items are those of them with an amount typed.
		for _, it := range f.Items {
			hidden = append(hidden, ds.Hidden{Name: FieldClearingItem, Value: it.Value},
				ds.Hidden{Name: FieldCollCurrencyOf + it.Value, Value: it.Item.Amount.Currency})
		}
	}
	form := ds.Form{ID: "coll-form", Action: f.Action, CSRF: f.CSRF, Hidden: hidden,
		Sections: []ds.Section{{Title: ds.M(x.record), Fields: collSelected(f, fields)}},
		Actions:  formActions(x.submit, "coll-submit", i18n.CollRecBack, collBackPath(f.Kind))}
	if f.Kind == CollContacts {
		form.Body = formSuggestions("coll-outcomes", f.Outcomes)
	}
	if CollChooses(f.Kind) {
		form.Body = collItems(f)
	}
	if f.Kind == CollDisputes && f.ItemsRefusal == nil {
		var amounts []ds.Link
		form.Body, amounts = disputeItems(f)
		wrong = append(wrong, amounts...)
	}
	form.Errors = collErrors(wrong)
	switch {
	case f.ChooseError == "":
	case form.Errors == nil:
		form.Errors = &ds.Message{ID: "coll-choose-error", Title: ds.M(f.ChooseError)}
	default:
		form.Errors.Items = append(form.Errors.Items, ds.Link{Label: ds.M(f.ChooseError), Href: "#coll-form"})
	}
	return form
}

// collSelected marks the chosen company's and collector's options: the
// values typed name them.
func collSelected(f CollForm, fields []ds.Field) []ds.Field {
	for i := range fields {
		switch fields[i].Name {
		case FieldCompany:
			fields[i].Options = collOptions(f.Companies, f.Values[FieldCompany])
		case FieldCollCollector:
			fields[i].Options = append([]ds.Option{{Value: "", Label: ds.M(i18n.CollectionChoose)}}, collOptions(f.People, f.Values[FieldCollCollector])...)
		case FieldCollAssignee:
			fields[i].Options = append([]ds.Option{{Value: "", Label: ds.M(i18n.CollRecNobody)}}, collOptions(f.People, f.Values[FieldCollAssignee])...)
		}
	}
	return fields
}

// collOptions are the options with the one whose value is chosen
// selected (the first when none is, as a select shows it).
func collOptions(in []Option, chosen string) []ds.Option {
	out := make([]ds.Option, 0, len(in))
	for _, o := range in {
		out = append(out, ds.Option{Value: o.Value, Label: ds.Raw(o.Text), Selected: o.Value == chosen || (chosen == "" && o.Selected)})
	}
	return out
}

// collFields are the kind's fields, their values and errors filled by
// saidWrong.
func collFields(f CollForm) []ds.Field {
	company := ds.Field{Kind: ds.SelectField, ID: "coll-company", Name: FieldCompany, Label: ds.M(i18n.ProposeCompany)}
	customer := ds.Field{ID: "coll-customer", Name: FieldCollCustomer, Label: ds.M(i18n.CollectionCustomer), Help: ds.M(i18n.CollRecCustomerHint),
		Code: true, Required: true, Attrs: typed(""), Pick: f.Picks.Customers.Search("")}
	v, picks := f.Values, f.Picks
	switch f.Kind {
	case CollCollectors:
		return []ds.Field{company, customer, {Kind: ds.SelectField, ID: "coll-collector", Name: FieldCollCollector, Label: ds.M(i18n.CollRecCollector),
			Help: ds.M(i18n.CollRecCollectorHint), Required: true}}
	case CollContacts:
		return []ds.Field{company, customer,
			{Kind: ds.DateField, ID: "coll-contact-date", Name: FieldCollContactDate, Label: ds.M(i18n.CollRecContactDate), Required: true},
			{ID: "coll-contact-time", Name: FieldCollContactTime, Label: ds.M(i18n.CollRecContactTime, f.Zone), Help: ds.M(i18n.CollRecContactTimeHint),
				Code: true, Required: true},
			{ID: "coll-contact-name", Name: FieldCollContactName, Label: ds.M(i18n.CollRecContactName), Optional: true},
			collOutcome(f),
			{Kind: ds.TextAreaField, ID: "coll-note", Name: FieldCollNote, Label: ds.M(i18n.CollectionNote), Optional: true, Wide: true},
			{Kind: ds.DateField, ID: "coll-resubmission", Name: FieldCollResubmission, Label: ds.M(i18n.CollRecResubmission),
				Help: ds.M(i18n.CollRecResubmissionHint), Optional: true}}
	case CollPromises:
		return []ds.Field{{Kind: ds.AmountField, ID: "coll-amount", Name: FieldCollAmount, Label: ds.M(i18n.CollRecPromisedAmount),
			Help: ds.M(i18n.CollRecPromisedAmountHint), Unit: f.Values[FieldCurrency], Required: true},
			{Kind: ds.DateField, ID: "coll-promised-date", Name: FieldDate, Label: ds.M(i18n.CollRecPromisedDate), Required: true}}
	case CollDownPayments:
		return []ds.Field{company, customer,
			{Kind: ds.AmountField, ID: "coll-amount", Name: FieldCollAmount, Label: ds.M(i18n.ArDocAmount), Help: ds.M(i18n.ArDocDownPaymentAmountHint),
				Unit: f.Values[FieldCurrency], Required: true},
			{ID: "coll-currency", Name: FieldCurrency, Label: ds.M(i18n.ArDocCurrency), Help: ds.M(i18n.ArDocCurrencyHint), Code: true, Required: true,
				Pick: picks.Currencies.Choose(v[FieldCurrency], false, "")},
			{ID: "coll-tax-code", Name: FieldCollTaxCode, Label: ds.M(i18n.ArDocTaxCode), Help: ds.M(i18n.ArDocTaxCodeHint), Code: true, Optional: true,
				Pick: picks.TaxCodes.Choose(v[FieldCollTaxCode], true, collCompany)},
			{ID: "coll-jurisdiction", Name: FieldCollJurisdiction, Label: ds.M(i18n.ArDocJurisdiction), Help: ds.M(i18n.ArDocJurisdictionHint), Code: true,
				Optional: true, Pick: picks.Regions.Choose(v[FieldCollJurisdiction], true, collCompany)},
			{Kind: ds.DateField, ID: "coll-due-date", Name: FieldCollDueDate, Label: ds.M(i18n.ArDocDueDate), Required: true},
			{ID: "coll-reference", Name: FieldCollReference, Label: ds.M(i18n.ArDocReference), Optional: true}}
	case CollRefunds:
		// The company was chosen with the customer and does not change.
		return []ds.Field{collMethod(f, ""),
			{ID: "coll-reference", Name: FieldCollReference, Label: ds.M(i18n.ArDocReference), Optional: true}}
	case CollRequestRefund:
		return []ds.Field{company, {ID: "coll-request", Name: FieldCollRequest, Label: ds.M(i18n.ArDocRequestNumber),
			Help: ds.M(i18n.ArDocRequestNumberHint), Code: true, Required: true},
			collMethod(f, collCompany),
			{ID: "coll-reference", Name: FieldCollReference, Label: ds.M(i18n.ArDocReference), Optional: true}}
	case CollDisputes:
		return []ds.Field{{Kind: ds.TextAreaField, ID: "coll-reason", Name: FieldCollReason, Label: ds.M(i18n.CollectionReason), Required: true, Wide: true},
			{Kind: ds.SelectField, ID: "coll-assignee", Name: FieldCollAssignee, Label: ds.M(i18n.CollectionAssignee), Help: ds.M(i18n.CollRecAssigneeHint),
				Optional: true},
			{Kind: ds.TextAreaField, ID: "coll-note", Name: FieldCollNote, Label: ds.M(i18n.CollectionNote), Optional: true, Wide: true}}
	default:
		return []ds.Field{{Kind: ds.TextAreaField, ID: "coll-reason", Name: FieldCollReason, Label: ds.M(i18n.CollectionReason), Required: true, Wide: true},
			{Kind: ds.DateField, ID: "coll-valid-to", Name: FieldValidTo, Label: ds.M(i18n.CollRecValidTo), Help: ds.M(i18n.CollRecValidToHint),
				Required: true}}
	}
}

// collCompany is the company's field of a form that shows it: the lists
// of a company are asked for again when it changes.
const collCompany = "#coll-company"

// collOutcome is a contact's outcome: chosen among the outcomes the
// tenant configured, or typed with the usual ones suggested by a person
// who may not read that list.
func collOutcome(f CollForm) ds.Field {
	fd := ds.Field{ID: "coll-outcome", Name: FieldOutcome, Label: ds.M(i18n.CollRecOutcome), Help: ds.M(i18n.CollRecOutcomeHint), Code: true,
		Required: true, Pick: f.Picks.Outcomes.Choose(f.Values[FieldOutcome], false, "")}
	if fd.Pick == nil || fd.Pick.Unread {
		fd.Attrs = templ.Attributes{"list": "coll-outcomes"}
	}
	return fd
}

// collMethod is the payment method a refund is paid by, chosen among the
// company's (company: its field, "" where it is hidden).
func collMethod(f CollForm, company string) ds.Field {
	return ds.Field{ID: "coll-payment-method", Name: FieldCollPaymentMethod, Label: ds.M(i18n.ArDocPaymentMethod),
		Help: ds.M(i18n.ArDocPaymentMethodHint), Code: true, Optional: true, Pick: f.Picks.Methods.Choose(f.Values[FieldCollPaymentMethod], true, company)}
}

// collItems are the customer's open items to choose from: a promise's
// boxes, several of them, or a block's one choice among the whole
// customer and each item; the API's refusal to list them in their place.
func collItems(f CollForm) templ.Component {
	if f.ItemsRefusal != nil {
		return RefusalMessage(*f.ItemsRefusal)
	}
	if f.Kind == CollPromises {
		return ds.Card{Title: ds.M(i18n.CollRecPromiseItems), Body: clearingChoices(ClearingForm{Items: f.Items, More: f.More, ChooseError: f.ChooseError})}
	}
	if f.Kind == CollRefunds {
		return ds.Card{Title: ds.M(i18n.ArDocRefundItems), Body: clearingChoices(ClearingForm{Items: f.Items, More: f.More, ChooseError: f.ChooseError})}
	}
	chosen := f.Values[FieldCollItemChoice]
	c := ds.Choices{ID: "coll-block-item", Name: FieldCollItemChoice, Legend: ds.M(i18n.CollRecBlockWhat),
		Items: []ds.Choice{{Value: "", Label: ds.M(i18n.CollRecWholeCustomer), Checked: chosen == ""}}}
	for _, it := range f.Items {
		c.Items = append(c.Items, ds.Choice{Value: it.Value, Checked: chosen == it.Value, Label: ds.Group(ds.Code(it.Item.Number), ds.Value(" "),
			ds.Data(it.Item.Reference), ds.Value(" "), money(it.Item.Amount))})
	}
	if f.More != "" {
		return ds.Group(c, ds.Link{Label: ds.M(i18n.CollRecMoreItems), Href: f.More, Standalone: true})
	}
	return c
}

// disputeItems are the customer's open items, each with the amount
// disputed of it in the item's currency, none typed leaving it out of the
// case; the API checks each against what is still owed of it. The links
// are the amounts said wrong.
func disputeItems(f CollForm) (templ.Component, []ds.Link) {
	t := ds.Table{
		Caption: ds.M(i18n.CollRecDisputeItems),
		Columns: []ds.Column{{Label: ds.M(i18n.OpenItemDocument)}, {Label: ds.M(i18n.EntryReference)}, {Label: ds.M(i18n.OpenItemDue)},
			{Label: ds.M(i18n.EntryLineAmount), Numeric: true}, {Label: ds.M(i18n.CollectionDisputedAmount)}},
		Empty:      ds.Empty{Icon: "receipt-money", Title: ds.M(i18n.CollRecNoOpenItems)},
		Pagination: ds.Pagination{Next: f.More},
	}
	fields := make([]ds.Field, 0, len(f.Items))
	for i, c := range f.Items {
		fields = append(fields, ds.Field{Kind: ds.AmountField, ID: "coll-disputed-" + strconv.Itoa(i), Name: FieldCollDisputed + c.Value,
			Label: ds.M(i18n.CollRecDisputedOf, c.Item.Number), Unit: c.Item.Amount.Currency, Optional: true})
	}
	fields, wrong := saidWrong(f.Values, f.Errors, fields)
	for i, c := range f.Items {
		var due templ.Component = ds.M(i18n.OpenItemNoDue)
		if c.Item.Due != nil {
			due = ds.Date(*c.Item.Due)
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{code(c.Item.Number), ds.Data(c.Item.Reference), due, money(c.Item.Amount), fields[i]}})
	}
	return t, wrong
}
