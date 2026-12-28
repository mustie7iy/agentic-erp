package ui

import (
	"strconv"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// Clearings is the clearings' list (ADR-0052 §2, batch 117) on the list
// template (ADR-0085): the clearings of a company or of every one, the
// latest first, each linked to its page, with the way to a new clearing
// and to the open items' report.
func Clearings(s Shell, l ClearingList) templ.Component {
	return Screen(s, clearingsPage(l))
}

// clearingsPage fills the list. The new clearing is the page's primary
// action, for a person who may clear.
func clearingsPage(l ClearingList) ds.ListPage {
	var actions []templ.Component
	if l.OpenItems != "" {
		actions = append(actions, ds.Button{Label: ds.M(i18n.ClearingOpenItems), Href: l.OpenItems})
	}
	if l.New != "" {
		actions = append(actions, ds.Button{Label: ds.M(i18n.ClearingNew), Kind: ds.Primary, Icon: "add", Href: l.New})
	}
	p := ds.ListPage{Header: ds.PageHeader{Title: ds.M(i18n.ClearingTitle), Sub: ds.M(i18n.ClearingLead), Actions: ds.Group(actions...)},
		Filters: companyFilter(ClearingsPath, "clearings-company", l.Companies, nil)}
	switch {
	case l.Invalid:
		p.Notice = ds.Message{Tone: ds.Danger, Title: ds.M(i18n.ClearingRefusedTitle), Body: ds.M(i18n.FilterInvalid)}
	case l.Refusal != nil:
		p.Notice = RefusalMessage(*l.Refusal)
	default:
		p.Table = clearingsTable(l)
	}
	return p
}

// companyFilter is a list's choice of company or of every one, a plain
// GET form keeping the hidden values; no filter when the companies could
// not be listed.
func companyFilter(action, id string, companies []Option, hidden []ds.Hidden) ds.FilterBar {
	bar := ds.FilterBar{Action: action, Hidden: hidden}
	if companies != nil {
		bar.Fields = []ds.Field{companyChoice(id, companies)}
	}
	return bar
}

// clearingsTable is a page of clearings.
func clearingsTable(l ClearingList) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.ClearingListLabel),
		Columns: []ds.Column{{Label: ds.M(i18n.ClearingDate)}, {Label: ds.M(i18n.InvoiceCompany)}, {Label: ds.M(i18n.ClearingCount), Numeric: true},
			{Label: ds.M(i18n.ClearingBy)}, {Label: ds.M(i18n.ClearingState)}},
		Empty:      ds.Empty{Icon: "link", Title: ds.M(i18n.ClearingEmpty)},
		Pagination: ds.Pagination{Next: l.More},
	}
	for _, r := range l.Rows {
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{
			ds.Date(r.Date), party(r.Company), number(r.Items), principal(r.By), clearingState(r.Reset),
		}})
	}
	return t
}

// clearingState says whether a clearing holds or was reset.
func clearingState(reset bool) ds.Tag {
	if reset {
		return ds.Tag{Label: ds.M(i18n.ClearingStateReset), Tone: ds.Warning}
	}
	return ds.Tag{Label: ds.M(i18n.ClearingStateHolds), Tone: ds.Success}
}

// Clearing is one clearing on the document template: its facts, the way
// to the entry it posted, and the lines it cleared, each linked to its
// entry.
func Clearing(s Shell, cp ClearingPage) templ.Component {
	return Screen(s, clearingDocument(cp))
}

// clearingDocument fills the document. The API names a cleared line by
// its entry's id and its number; the entry's page shows the rest.
func clearingDocument(cp ClearingPage) ds.DocumentPage {
	facts := []ds.Fact{{Label: ds.M(i18n.ClearingBy), Value: principal(cp.By)}, {Label: ds.M(i18n.ClearingAt), Value: ds.Date(cp.At.UTC())}}
	var notices []templ.Component
	if cp.Done != "" {
		notices = append(notices, ds.Message{Tone: ds.Success, ID: "clearing-done", Title: ds.M(i18n.InvoiceDoneTitle), Body: ds.M(cp.Done)})
	}
	if cp.ResetAt != nil {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.ClearingResetBy), Value: principal(cp.ResetBy)},
			ds.Fact{Label: ds.M(i18n.ClearingResetAt), Value: ds.Date(cp.ResetAt.UTC())})
		notices = append(notices, ds.Message{Tone: ds.Warning, ID: "clearing-reset", Title: ds.M(i18n.ClearingStateReset), Body: ds.M(i18n.ClearingResetNote)})
	}
	body := []templ.Component{ds.Card{Title: ds.M(i18n.ClearingFactsTitle), Body: ds.Facts{Rows: true, Items: facts}}}
	body = append(body, journalLinks(journalLink{cp.Entry, i18n.ClearingEntryLink})...)
	items := ds.Table{Caption: ds.M(i18n.ClearingItemsTitle), Density: "compact",
		Columns: []ds.Column{{Label: ds.M(i18n.ClearingItemYear)}, {Label: ds.M(i18n.ClearingItemEntry)}, {Label: ds.M(i18n.ClearingItemLine), Numeric: true}}}
	for _, it := range cp.Items {
		items.Rows = append(items.Rows, ds.Row{Cells: []templ.Component{number(it.Year), reportEntry(it.ID, it.Entry), number(it.Line)}})
	}
	header := []ds.Fact{{Label: ds.M(i18n.ClearingDate), Value: ds.Date(cp.Date)}, {Label: ds.M(i18n.ClearingCount), Value: number(len(cp.Items))}}
	if cp.Company != "" {
		header = append([]ds.Fact{{Label: ds.M(i18n.InvoiceCompany), Value: ds.Raw(cp.Company)}}, header...)
	}
	return ds.DocumentPage{
		Header: ds.PageHeader{
			Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.ClearingTitle), Href: ClearingsPath}, {Label: ds.M(i18n.ClearingDocTitle)}},
			Title:      ds.M(i18n.ClearingHeading, isoDate(cp.Date)), Status: clearingState(cp.ResetAt != nil), Facts: ds.Facts{Items: header},
		},
		Notice: ds.Group(notices...),
		Body:   ds.Group(append(body, ds.Card{Title: ds.M(i18n.ClearingItemsTitle), Body: items})...),
	}
}

// clearingItemID is an open item's box's id, by its place in the page.
func clearingItemID(i int) string { return "clearing-item-" + strconv.Itoa(i+1) }

// clearingChooseError is the id of what is wrong with the choice, which
// every box is described by.
const clearingChooseError = "clearing-choose-error"

// NewClearing is the form that clears open items (createClearing): the
// person narrows the open items to a company, an account and a partner,
// ticks those that settle each other and gives the clearing's date.
// Whether they balance is the API's to say: the form adds nothing up.
// While items are listed it is the form template (ADR-0085); otherwise
// the document template says why there is nothing to choose.
func NewClearing(s Shell, f ClearingForm) templ.Component {
	return Screen(s, clearingFormPage(f))
}

// clearingFormPage fills the page for the state the form is in.
func clearingFormPage(f ClearingForm) templ.Component {
	header := ds.PageHeader{
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.ClearingTitle), Href: ClearingsPath}, {Label: ds.M(i18n.ClearingNewTitle)}},
		Title:      ds.M(i18n.ClearingNewTitle), Sub: ds.M(i18n.ClearingNewLead),
	}
	if f.Barred {
		return barredPage(header, i18n.ClearingBarredTitle, i18n.ClearingBarred)
	}
	var notices []templ.Component
	if f.Refusal != nil {
		notices = append(notices, RefusalMessage(*f.Refusal))
	}
	filter := ds.Card{Title: ds.M(i18n.ClearingFilterTitle), Body: clearingFilters(f)}
	list := ds.Card{Title: ds.M(i18n.ClearingItemsListTitle)}
	switch {
	case f.Invalid:
		list.Body = ds.Message{Tone: ds.Danger, Title: ds.M(i18n.ClearingItemsRefusedTitle), Body: ds.M(i18n.FilterInvalid)}
	case f.PartnerError != "":
		// The partner's field says what is wrong: nothing is listed under it.
		return ds.DocumentPage{Header: header, Notice: ds.Group(notices...), Body: filter}
	case f.ItemsRefusal != nil:
		list.Body = RefusalMessage(*f.ItemsRefusal)
	case len(f.Items) == 0:
		list.Body = ds.Note{Body: ds.M(i18n.ClearingItemsNone)}
	default:
		return ds.FormPage{Header: header, Notice: ds.Group(append(notices, filter)...), Form: clearingForm(f)}
	}
	return ds.DocumentPage{Header: header, Notice: ds.Group(notices...), Body: ds.Group(filter, list)}
}

// clearingFilters are the choice of the open items listed, a plain GET
// form, so a choice is an address to keep or share. A choice that could
// not be listed is not offered.
func clearingFilters(f ClearingForm) ds.FilterBar {
	bar := ds.FilterBar{Action: NewClearingPath, Clear: NewClearingPath}
	if f.Companies != nil {
		bar.Fields = append(bar.Fields, ds.Field{Kind: ds.SelectField, ID: "clearing-company", Name: FieldCompany, Label: ds.M(i18n.FilterCompany),
			Options: options(f.Companies)})
	}
	if f.Accounts != nil {
		all := []ds.Option{{Value: "", Label: ds.M(i18n.ClearingAccountAll)}}
		bar.Fields = append(bar.Fields, ds.Field{Kind: ds.SelectField, ID: "clearing-account", Name: FieldAccount, Label: ds.M(i18n.ClearingAccount),
			Options: append(all, options(f.Accounts)...)})
	}
	bar.Fields = append(bar.Fields, filtered(msgError(ds.Field{ID: "clearing-partner", Name: FieldPartner, Label: ds.M(i18n.ClearingPartner),
		Help: ds.M(i18n.ClearingPartnerHint), Value: f.Partner, Code: true, Attrs: typed("")}, f.PartnerError), f.Partners.Search("")))
	return bar
}

// clearingForm is the clearing: a real form posting the CSRF token and
// its own idempotency key, the choice its items were listed by (so a
// refused form lists them again), the clearing's date and the items,
// each a box.
func clearingForm(f ClearingForm) ds.Form {
	form := ds.Form{Action: NewClearingPath, CSRF: f.CSRF,
		Hidden: []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}, {Name: FieldCompany, Value: f.Company}, {Name: FieldAccount, Value: f.Account},
			{Name: FieldPartner, Value: f.Partner}, {Name: FieldPage, Value: f.Page}},
		Sections: []ds.Section{{Title: ds.M(i18n.ClearingChoose), Fields: []ds.Field{
			msgError(ds.Field{Kind: ds.DateField, ID: "clearing-date", Name: FieldDate, Label: ds.M(i18n.ClearingDate),
				Help: ds.M(i18n.ClearingDateHint), Value: f.Date, Required: true}, f.DateError)}}},
		Body:    ds.Card{Title: ds.M(i18n.ClearingItemsListTitle), Body: clearingChoices(f)},
		Actions: ds.Button{Label: ds.M(i18n.ClearingSubmit), Kind: ds.Primary, Submit: true}}
	if f.ChooseError != "" {
		form.Errors = &ds.Message{ID: clearingChooseError, Title: ds.M(f.ChooseError)}
	}
	return form
}

// clearingChoices is the page of open items, each with its box labelled
// by its entry's number, in a table that scrolls sideways on its own.
// The amounts are the API's, with their signs; the references are another
// party's: data.
func clearingChoices(f ClearingForm) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.ClearingItemsListTitle),
		Columns: []ds.Column{{Label: ds.M(i18n.OpenItemDocument)}, {Label: ds.M(i18n.EntryLinePartner)}, {Label: ds.M(i18n.EntryReference)},
			{Label: ds.M(i18n.EntryPostingDate)}, {Label: ds.M(i18n.OpenItemDue)}, {Label: ds.M(i18n.EntryLineAmount), Numeric: true},
			{Label: ds.M(i18n.EntryLineAmountLC), Numeric: true}},
		Pagination: ds.Pagination{Next: f.More},
	}
	for i, c := range f.Items {
		box := ds.Check{ID: clearingItemID(i), Name: FieldClearingItem, Value: c.Value, Label: ds.Code(c.Item.Number), Checked: c.Chosen}
		if f.ChooseError != "" {
			box.DescribedBy = clearingChooseError
		}
		var due templ.Component = ds.M(i18n.OpenItemNoDue)
		if c.Item.Due != nil {
			due = ds.Date(*c.Item.Due)
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{box, codeOrNone(c.Item.Partner), ds.Data(c.Item.Reference), ds.Date(c.Item.Posting), due,
			money(c.Item.Amount), money(c.Item.AmountLC)}})
	}
	return t
}
