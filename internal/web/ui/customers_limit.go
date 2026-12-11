package ui

import (
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The form that sets a customer's credit limit in one company (ADR-0066
// §2, T77d; ADR-0085's document template): the customer's exposure there,
// its limit as it is, the form that sets the first one or changes it, and
// the limit's changes with their approval requests. A first limit, a
// raise and a change of the validity wait for the approval of another
// person; the page says so and links the request. The amount is the
// person's own, typed in their locale and sent as the API's decimal
// string: the page computes nothing.

// The form's fields, by the names it posts them under.
const (
	FieldLimitAmount = "limit_amount"
	FieldLimitFrom   = "valid_from"
	FieldLimitTo     = "valid_to"
	FieldLimitReview = "next_review_on"
)

// CustomerLimitChange is one change of a credit limit: what it is, its
// status, the amount and days it asks for and the amount before (a
// change's), who asked and when, when it was decided, and its approval
// request for a person who may read one ("" otherwise).
type CustomerLimitChange struct {
	Kind, Status     Label
	Limit            Money
	Before           *Money
	From, To, Review *time.Time
	By               Name
	Created          time.Time
	Decided          *time.Time
	Request          string
}

// CustomerLimitForm is the form that sets the limit: a real form with
// the limit's ETag (none for a first limit) and its own idempotency key,
// the company it is in, the currency the amount is in, what the person
// typed by field and what is wrong with each.
type CustomerLimitForm struct {
	Action, CSRF, ETag, Key, Company, Currency string
	Values                                     map[string]string
	Errors                                     map[string]i18n.Key
	Update                                     bool
}

// CustomerLimitPage is the credit limit's page: the customer and the
// company, the companies to choose from when none is chosen, the
// customer's exposure there, its limit (nil: none yet), the limit's
// changes a page at a time, the form (nil while a change waits for
// approval), that change's approval request, a notice of what was just
// done, and the API's refusal of what was asked. Barred: the person may
// not set limits, and nothing else is shown.
type CustomerLimitPage struct {
	Customer, Number, Name, Company string
	Choose                          []Option
	Exposure                        *CustomerExposure
	Limit                           *CustomerLimit
	Changes                         []CustomerLimitChange
	ChangesMore                     string
	ChangesError                    *Refusal
	Form                            *CustomerLimitForm
	Waiting                         bool
	WaitingRequest                  string
	Done                            i18n.Key
	Refusal                         *Refusal
	Barred                          bool
}

// CustomerLimitDocument is the credit limit's page.
func CustomerLimitDocument(s Shell, lp CustomerLimitPage) templ.Component {
	return Screen(s, customerLimitPage(lp))
}

// customerLimitPage fills the document: barred, a notice alone; with no
// company chosen, the choice of one; else the limit's sections.
func customerLimitPage(lp CustomerLimitPage) ds.DocumentPage {
	title := ds.M(i18n.CustomerLimitTitle)
	header := ds.PageHeader{Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.CustomerTitle), Href: CustomersPath}}, Title: title, Sub: ds.M(i18n.CustomerLimitLead)}
	if lp.Number != "" {
		header.Breadcrumb = append(header.Breadcrumb, ds.Crumb{Label: ds.Raw(lp.Number), Href: lp.Customer})
		header.Facts = ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.CustomerOne), Value: party(lp.Name)}, {Label: ds.M(i18n.InvoiceCompany), Value: party(lp.Company)}}}
	}
	header.Breadcrumb = append(header.Breadcrumb, ds.Crumb{Label: title})
	if lp.Barred {
		return ds.DocumentPage{Header: header, Notice: ds.Message{Tone: ds.Warning, Title: ds.M(i18n.CustomerBarredTitle), Body: ds.M(i18n.CustomerLimitBarred)}}
	}
	notices := limitNotices(lp)
	if lp.Choose != nil {
		return ds.DocumentPage{Header: header, Notice: ds.Group(notices...), Body: ds.Card{Title: ds.M(i18n.CustomerLimitChoose), Body: limitChoice(lp)}}
	}
	body := []templ.Component{}
	if lp.Exposure != nil {
		body = append(body, ds.Card{Title: ds.M(i18n.CustomerExposureTitle), Body: exposureFacts(*lp.Exposure)})
	}
	body = append(body, ds.Card{Title: ds.M(i18n.CustomerLimitNow), Body: limitFacts(lp.Limit)})
	if lp.Form != nil {
		body = append(body, ds.Card{Title: ds.M(limitFormTitle(*lp.Form)), Body: limitForm(*lp.Form)})
	}
	if lp.Limit != nil {
		body = append(body, ds.Card{Title: ds.M(i18n.CustomerLimitChanges), Body: limitChanges(lp)})
	}
	return ds.DocumentPage{Header: header, Notice: ds.Group(notices...), Body: ds.Group(body...)}
}

// limitNotices are what was just done, the API's refusal, and the change
// that waits for approval with the way to its request.
func limitNotices(lp CustomerLimitPage) []templ.Component {
	var out []templ.Component
	if lp.Done != "" {
		out = append(out, ds.Message{Tone: ds.Success, Title: ds.M(i18n.InvoiceDoneTitle), Body: ds.M(lp.Done)})
	}
	if lp.Refusal != nil {
		out = append(out, RefusalMessage(*lp.Refusal))
	}
	if lp.Waiting {
		m := ds.Message{Tone: ds.Warning, ID: "limit-waiting", Title: ds.M(i18n.CustomerChangeWaiting), Body: ds.M(i18n.CustomerLimitWaiting)}
		if lp.WaitingRequest != "" {
			m.Items = []ds.Link{{Label: ds.M(i18n.MatchApprovalOpen), Href: lp.WaitingRequest}}
		}
		out = append(out, m)
	}
	return out
}

// limitChoice is the choice of the company whose limit to set: a plain
// GET form, so the chosen company is an address.
func limitChoice(lp CustomerLimitPage) ds.Form {
	return ds.Form{ID: "limit-company", Action: lp.Customer + "/" + CustomerCreditLimit, Get: true,
		Sections: []ds.Section{{Help: ds.M(i18n.CustomerLimitChooseHelp), Fields: []ds.Field{{Kind: ds.SelectField, ID: "limit-company-choice",
			Name: FieldCompany, Label: ds.M(i18n.InvoiceCompany), Required: true, Options: options(lp.Choose)}}}},
		Actions: ds.Button{Label: ds.M(i18n.CustomerLimitChooseSubmit), Kind: ds.Primary, Submit: true}}
}

// limitFacts are the limit as it is, or that there is none yet.
func limitFacts(l *CustomerLimit) templ.Component {
	if l == nil {
		return ds.Note{Body: ds.M(i18n.CustomerLimitNone), Muted: true}
	}
	return ds.Facts{Rows: true, Items: []ds.Fact{{Label: ds.M(i18n.CustomerLimit), Value: money(l.Limit)}, {Label: ds.M(i18n.SupplierStatus), Value: limitStatus(*l)},
		{Label: ds.M(i18n.SupplierValidFrom), Value: until(l.From)}, {Label: ds.M(i18n.SupplierValidTo), Value: until(l.To)},
		{Label: ds.M(i18n.CustomerReview), Value: until(l.Review)}}}
}

// limitFormTitle is the form's title: a first limit, or a change.
func limitFormTitle(f CustomerLimitForm) i18n.Key {
	if f.Update {
		return i18n.CustomerLimitChange
	}
	return i18n.CustomerLimitSet
}

// limitFieldID is the id of the form's field of the name.
func limitFieldID(name string) string { return "limit-" + name }

// limitForm is the form itself: a real form posting the CSRF token, the
// limit's ETag as If-Match and its own idempotency key, the company in a
// hidden field; a summary of what is wrong first; its one primary button.
func limitForm(f CustomerLimitForm) ds.Form {
	fields := []ds.Field{{Kind: ds.AmountField, Name: FieldLimitAmount, Label: ds.M(i18n.CustomerLimit), Help: ds.M(i18n.CustomerLimitAmountHint),
		Unit: f.Currency, Required: true},
		{Kind: ds.DateField, Name: FieldLimitFrom, Label: ds.M(i18n.SupplierValidFrom), Help: ds.M(i18n.CustomerLimitDateHint)},
		{Kind: ds.DateField, Name: FieldLimitTo, Label: ds.M(i18n.SupplierValidTo), Help: ds.M(i18n.CustomerLimitDateHint)},
		{Kind: ds.DateField, Name: FieldLimitReview, Label: ds.M(i18n.CustomerReview), Help: ds.M(i18n.CustomerLimitReviewHint)}}
	var wrong []ds.Link
	for i := range fields {
		fd := &fields[i]
		fd.ID, fd.Value = limitFieldID(fd.Name), f.Values[fd.Name]
		*fd = msgError(*fd, f.Errors[fd.Name])
		if f.Errors[fd.Name] != "" {
			wrong = append(wrong, ds.Link{Label: fd.Label, Href: "#" + fd.ID})
		}
	}
	form := ds.Form{ID: "limit-form", Action: f.Action, CSRF: f.CSRF,
		Hidden:   append(sentHidden(f.ETag, f.Key), ds.Hidden{Name: FieldCompany, Value: f.Company}),
		Sections: []ds.Section{{Help: ds.M(i18n.CustomerLimitFormHelp), Fields: fields}},
		Actions:  ds.Button{Label: ds.M(limitFormTitle(f)), Kind: ds.Primary, Submit: true}}
	if len(wrong) > 0 {
		form.Errors = &ds.Message{ID: "limit-errors", Title: ds.M(i18n.SupplierFormErrors), Items: wrong}
	}
	return form
}

// limitChanges are the limit's changes a page at a time, the newest
// first, each with its approval request; the API's refusal in their
// place.
func limitChanges(lp CustomerLimitPage) templ.Component {
	if lp.ChangesError != nil {
		return RefusalMessage(*lp.ChangesError)
	}
	t := ds.Table{
		Caption: ds.M(i18n.CustomerLimitChanges),
		Columns: columns([]i18n.Key{i18n.SupplierChangeKind, i18n.SupplierStatus, i18n.CustomerLimit, i18n.CustomerLimitBefore, i18n.SupplierValidFrom,
			i18n.SupplierValidTo, i18n.CustomerReview, i18n.SupplierChangeBy, i18n.SupplierChangeCreated, i18n.CustomerDecided, i18n.SupplierChangeRequest},
			i18n.CustomerLimit, i18n.CustomerLimitBefore),
		Empty:      ds.Empty{Icon: "history", Title: ds.M(i18n.CustomerLimitChangesNone)},
		Density:    "compact",
		Pagination: ds.Pagination{Next: lp.ChangesMore},
	}
	for _, c := range lp.Changes {
		decided, request := templ.Component(none), templ.Component(none)
		if c.Decided != nil {
			// The day in UTC, as the other screens show an instant.
			decided = ds.Date(c.Decided.UTC())
		}
		if c.Request != "" {
			request = ds.Link{Label: ds.M(i18n.MatchApprovalOpen), Href: c.Request}
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{labelMsg(c.Kind), labelTag(c.Status, changeTone(c.Status)), money(c.Limit),
			optionalMoney(c.Before), until(c.From), until(c.To), until(c.Review), principal(c.By), ds.Date(c.Created.UTC()), decided, request}})
	}
	return t
}
