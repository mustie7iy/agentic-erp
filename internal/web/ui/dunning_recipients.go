package ui

import (
	"net/url"
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The dunning e-mail addresses (lane scrdun; V071, ADR-0065 As built
// V071, ADR-0085): the address each company e-mails a customer's dunning
// letters to, as a list by company, and the forms that add one
// (createDunningRecipient) and change one (updateDunningRecipient, at the
// version the list gave). An address is the customer's personal data: it
// is shown as data, to the people the API lists it for.

// DunningRecipientsPath is the addresses' list and
// DunningRecipientNewPath the form that adds one.
const (
	DunningRecipientsPath   = "/dunning-recipients"
	DunningRecipientNewPath = DunningRecipientsPath + "/new"
	// FieldDunMailEmail is the forms' address.
	FieldDunMailEmail = "email"
)

// DunningRecipientsFor is the addresses' list with the query.
func DunningRecipientsFor(q url.Values) string { return listPath(DunningRecipientsPath, q) }

// DunningRecipientNewFor is the form that adds an address, with what its
// address names (a company, a customer's number).
func DunningRecipientNewFor(q url.Values) string { return listPath(DunningRecipientNewPath, q) }

// DunningRecipientChangeFor is the form that changes the address: at the
// address's own path, with the company and the customer it is read by
// (the API reads an address only in its list).
func DunningRecipientChangeFor(id, company, customer string) string {
	return listPath(DunningRecipientSavePath(id), url.Values{FieldCompany: {company}, FieldCollCustomerID: {customer}})
}

// DunningRecipientSavePath is an address's change: its form, and where
// the form is posted.
func DunningRecipientSavePath(id string) string { return DunningRecipientsPath + "/" + id + "/change" }

// DunningRecipientRow is one address of the list: its customer's number,
// its company by name (its id when the name could not be read), the
// address, when it last changed and the way to its change for a person
// who may.
type DunningRecipientRow struct {
	Customer string
	Company  string
	Email    string
	Changed  time.Time
	Change   string
}

// DunningRecipientList is the addresses' list: the company filter, a page
// of addresses with the next page's path, the way to a new one for a
// person who may add one, what was just done, and why there are none.
type DunningRecipientList struct {
	Companies []Option // nil: the companies could not be listed
	Invalid   bool
	Done      i18n.Key
	Refusal   *Refusal
	New       string
	Rows      []DunningRecipientRow
	More      string
}

// DunningRecipients is the addresses' list on the list template, by
// customer number as the API orders them.
func DunningRecipients(s Shell, l DunningRecipientList) templ.Component {
	return Screen(s, dunningRecipientsPage(l))
}

// dunningRecipientsPage fills the list: adding an address is its primary
// action.
func dunningRecipientsPage(l DunningRecipientList) ds.ListPage {
	p := ds.ListPage{
		Header: ds.PageHeader{Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.CollectionNavDunning), Href: DunningPath},
			{Label: ds.M(i18n.DunMailRecipientsTitle)}}, Title: ds.M(i18n.DunMailRecipientsTitle), Sub: ds.M(i18n.DunMailRecipientsLead)},
		Filters: ds.FilterBar{Action: DunningRecipientsPath, Clear: DunningRecipientsPath},
	}
	if l.New != "" {
		p.Header.Actions = ds.Button{Label: ds.M(i18n.DunMailRecipientsNew), Kind: ds.Primary, Icon: "add", Href: l.New}
	}
	if l.Companies != nil {
		p.Filters.Fields = append(p.Filters.Fields, companyChoice("recipients-company", l.Companies))
	}
	var notices []templ.Component
	if l.Done != "" {
		notices = append(notices, ds.Message{Tone: ds.Success, ID: "recipient-done", Title: ds.M(i18n.InvoiceDoneTitle), Body: ds.M(l.Done)})
	}
	switch {
	case l.Invalid:
		notices = append(notices, ds.Message{Tone: ds.Danger, Title: ds.M(i18n.DunMailRecipientsRefused), Body: ds.M(i18n.FilterInvalid)})
	case l.Refusal != nil:
		notices = append(notices, RefusalMessage(*l.Refusal))
	default:
		p.Table = dunningRecipientsTable(l)
	}
	p.Notice = noticeGroup(notices)
	return p
}

// dunningRecipientsTable is a page of addresses.
func dunningRecipientsTable(l DunningRecipientList) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.DunMailRecipientsTitle),
		Columns: columns([]i18n.Key{i18n.CollectionCustomer, i18n.CollectionCompany, i18n.DunMailAddress, i18n.DunMailChanged,
			i18n.DunMailRecipientChange}),
		Empty:      ds.Empty{Icon: "mail", Title: ds.M(i18n.DunMailRecipientsEmpty), Body: ds.M(i18n.DunMailRecipientsEmptyBody)},
		Pagination: ds.Pagination{Next: l.More},
	}
	for _, r := range l.Rows {
		change := templ.Component(none)
		if r.Change != "" {
			change = ds.Actions{{Label: ds.M(i18n.DunMailRecipientChange), Href: r.Change}}
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{ds.Code(r.Customer), ds.Data(r.Company), ds.Data(r.Email),
			ds.DateTime(r.Changed), change}})
	}
	return t
}

// DunningRecipientForm is the form that adds an address or changes one:
// what was typed and what is wrong with it by field, the companies a new
// one chooses among, and, for a change, the address's customer and
// company and the version it was read at.
type DunningRecipientForm struct {
	Action    string
	CSRF      string
	Key       string
	Barred    bool // the person may not write addresses: no form
	Values    map[string]string
	Errors    map[string]FormSaid
	Companies []Option
	Customers Lookup // the customers' pick list a new address searches (lookups.go)
	Refusal   *Refusal
	// A change's: the address's version as If-Match, its customer's number
	// and its company's name.
	Edit     bool
	ETag     string
	Customer string
	Company  string
}

// DunningRecipientPage is the form's page on the form template; a person
// who may not write addresses gets a notice in its place.
func DunningRecipientPage(s Shell, f DunningRecipientForm) templ.Component {
	return Screen(s, dunningRecipientPage(f))
}

// dunningRecipientPage fills the page.
func dunningRecipientPage(f DunningRecipientForm) templ.Component {
	title, lead := i18n.DunMailRecipientsNew, i18n.DunMailRecipientNewLead
	if f.Edit {
		title, lead = i18n.DunMailRecipientChangeTitle, i18n.DunMailRecipientChangeLead
	}
	header := ds.PageHeader{Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.CollectionNavDunning), Href: DunningPath},
		{Label: ds.M(i18n.DunMailRecipientsTitle), Href: DunningRecipientsPath}, {Label: ds.M(title)}}, Title: ds.M(title), Sub: ds.M(lead)}
	switch {
	case f.Barred:
		return barredPage(header, i18n.DunMailRecipientBarredTitle, i18n.DunMailRecipientBarred)
	case !f.Edit && len(f.Companies) == 0:
		return ds.DocumentPage{Header: header, Body: ds.Empty{Icon: "building", Title: ds.M(i18n.EntryNoCompany)}}
	}
	if f.Edit {
		header.Facts = ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.CollectionCustomer), Value: code(f.Customer)},
			{Label: ds.M(i18n.CollectionCompany), Value: ds.Data(f.Company)}}}
	}
	return ds.FormPage{Header: header, Notice: doneOrRefused("", "", f.Refusal), Form: dunningRecipientForm(f)}
}

// dunningRecipientForm is the form: a real form posting the CSRF token,
// its own idempotency key and, for a change, the address's version as
// If-Match with the company and customer it was read by. Its save is its
// one primary button.
func dunningRecipientForm(f DunningRecipientForm) ds.Form {
	email := ds.Field{ID: "recipient-email", Name: FieldDunMailEmail, Label: ds.M(i18n.DunMailAddress), Help: ds.M(i18n.DunMailAddressHint),
		Required: true, Wide: true, Attrs: templ.Attributes{"autocomplete": "off", "inputmode": "email"}}
	hidden := []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}}
	fields := []ds.Field{email}
	submit := i18n.DunMailRecipientAdd
	if f.Edit {
		hidden = append(hidden, ds.Hidden{Name: FieldIfMatch, Value: f.ETag}, ds.Hidden{Name: FieldCompany, Value: f.Values[FieldCompany]},
			ds.Hidden{Name: FieldCollCustomerID, Value: f.Values[FieldCollCustomerID]})
		submit = i18n.DunMailRecipientSave
	} else {
		fields = []ds.Field{
			{Kind: ds.SelectField, ID: "recipient-company", Name: FieldCompany, Label: ds.M(i18n.CollectionCompany), Options: options(f.Companies),
				Required: true},
			{ID: "recipient-customer", Name: FieldCollCustomer, Label: ds.M(i18n.CollectionCustomer), Help: ds.M(i18n.CollRecCustomerHint), Code: true,
				Required: true, Attrs: templ.Attributes{"autocomplete": "off"}, Pick: f.Customers.Search("")},
			email,
		}
	}
	fields, wrong := saidWrong(f.Values, f.Errors, fields)
	form := ds.Form{ID: "recipient", Action: f.Action, CSRF: f.CSRF, Hidden: hidden, Sections: []ds.Section{{Fields: fields}},
		Actions: formActions(submit, "recipient-save", i18n.DunMailRecipientsBack, DunningRecipientsPath)}
	if len(wrong) > 0 {
		form.Errors = &ds.Message{Tone: ds.Danger, Title: ds.M(i18n.DunMailRecipientFix), Items: wrong}
	}
	return form
}
