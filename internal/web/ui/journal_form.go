package ui

import (
	"maps"
	"strconv"
	"strings"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// EntryFormPage is the entry form as a page of its own: a new entry's, or
// a parked one's change: a form of the design system (ADR-0085). Without
// a company to enter an entry in, the page says so in place of the form.
func EntryFormPage(s Shell, f EntryForm) templ.Component {
	return Screen(s, entryFormPage(f))
}

// entryFormPage fills the page: under the parked entries in the
// breadcrumb, a change under its entry too, its company a fact of the
// header.
func entryFormPage(f EntryForm) templ.Component {
	title := i18n.NewEntryTitle
	if f.Edit {
		title = i18n.EditEntryTitle
	}
	crumbs := ds.Breadcrumb{{Label: ds.M(i18n.JournalTitle), Href: JournalPath}}
	header := ds.PageHeader{Title: ds.M(title), Sub: ds.M(i18n.EntryFormLead)}
	if f.Edit {
		crumbs = append(crumbs, ds.Crumb{Label: ds.M(i18n.ParkedTitle), Href: f.Back})
		header.Facts = ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.InvoiceCompany), Value: ds.Data(f.Company)}}}
	}
	crumbs = append(crumbs, ds.Crumb{Label: ds.M(title)})
	header.Breadcrumb = crumbs
	notice := journalNotice("", "", f.Refusal)
	if !f.Edit && len(f.Companies) == 0 {
		return ds.DocumentPage{Header: header, Notice: notice, Body: ds.Empty{Icon: "building", Title: ds.M(i18n.EntryNoCompany)}}
	}
	return ds.FormPage{Header: header, Notice: notice, Form: entryFormOf(f)}
}

// EntryFormView is the entry form alone, which htmx swaps in when a new
// entry's company is chosen.
func EntryFormView(f EntryForm) templ.Component { return entryFormOf(f) }

// entryFormOf is the entry form: a real form posting the CSRF token, the
// form's own idempotency key and, for a change, the entry's ETag as
// If-Match and its values as opened; its header, then its lines, its
// running totals and, for a new entry, a file of lines in their place.
// The send is the form's first button, so it is the one Enter presses in
// a field (HTML's implicit submission); the file's button follows the
// others for the same reason.
func entryFormOf(f EntryForm) ds.Form {
	hidden := []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}}
	if f.Edit {
		hidden = append(hidden, ds.Hidden{Name: FieldIfMatch, Value: f.ETag})
		for _, name := range EntryWasFields {
			hidden = append(hidden, ds.Hidden{Name: FieldWas + name, Value: f.Was[name]})
		}
		// A change's company is not chosen: the form holds it for its lists.
		hidden = append(hidden, ds.Hidden{Name: FieldCompany, Value: f.CompanyID})
	} else {
		hidden = append(hidden, ds.Hidden{Name: FieldFilledFor, Value: f.FilledFor}, ds.Hidden{Name: FieldFilledOn, Value: f.FilledOn})
	}
	var body []templ.Component
	if f.Changed {
		body = append(body, ds.Message{Tone: ds.Warning, ID: "entry-changed", Title: ds.M(i18n.EntryCompanyChangedTitle), Body: ds.M(i18n.EntryCompanyChanged)})
	}
	body = append(body, entryLists(f), EntryLines(f),
		ds.Card{Title: ds.M(i18n.EntryTotalsTitle), Body: ds.Region{ID: "entry-totals", Live: true, Body: EntryTotalsBody(f.Totals)}})
	actions := []templ.Component{ds.Region{ID: "entry-buttons", Row: true, Body: entryButtons(f)}}
	if f.File != nil {
		body = append(body, entryFile(*f.File))
		actions = append(actions, ds.Button{Label: ds.M(i18n.EntryFileButton), Icon: "arrow-upload", Submit: true, Attrs: templ.Attributes{
			"id": "entry-file-button", "formaction": string(templ.URL(NewEntryFile)), "formenctype": "multipart/form-data", "formmethod": "post"}})
	}
	if f.CanTemplate {
		body = append(body, entryTemplateSection(f))
		actions = append(actions, entryTemplateButton())
	}
	return ds.Form{ID: "entry-form", Action: f.Action, CSRF: f.CSRF, Hidden: hidden, Sections: []ds.Section{{Title: ds.M(i18n.EntryHeaderTitle),
		Fields: entryHeaderFields(f)}}, Body: ds.Group(body...), Actions: ds.Group(actions...)}
}

// entryHeaderFields are the entry's header: a new entry's company, its
// type, dates and currency, a new entry's ledgers where its company keeps
// several, its reference and its text. What the person typed is data,
// never translated.
func entryHeaderFields(f EntryForm) []ds.Field {
	var fields []ds.Field
	if !f.Edit {
		fields = append(fields, companyField(f))
	}
	currencyHelp := ds.M(i18n.EntryCurrencyHint)
	if f.Local != "" {
		currencyHelp = ds.M(i18n.EntryCurrencyOf, f.Local)
	}
	fields = append(fields,
		picked(entryField(f, ds.Field{ID: "entry-doctype", Name: FieldDocType, Label: ds.M(i18n.EntryDocType), Help: ds.M(i18n.EntryDocTypeHint), Value: f.DocType,
			Code: true}), f.Picks.DocTypes.Choose(f.DocType, false, "")),
		entryField(f, ds.Field{Kind: ds.DateField, ID: "entry-docdate", Name: FieldDocDate, Label: ds.M(i18n.EntryDocDate), Value: f.DocDate}),
		entryField(f, ds.Field{Kind: ds.DateField, ID: "entry-postingdate", Name: FieldPostingDate, Label: ds.M(i18n.EntryPostingDate),
			Help: ds.M(i18n.EntryPostingDateHint), Value: f.PostingDate}),
		entryField(f, ds.Field{Kind: ds.DateField, ID: "entry-taxdate", Name: FieldTaxDate, Label: ds.M(i18n.EntryTaxDate), Help: ds.M(i18n.EntryTaxDateHint), Value: f.TaxDate}),
		entryCurrency(f, currencyHelp))
	if len(f.PostTo) > 0 {
		postTo := ds.Field{Kind: ds.SelectField, ID: "entry-post-to", Name: FieldPostTo, Label: ds.M(i18n.EntryPostTo), Help: ds.M(i18n.EntryPostToHint)}
		for _, o := range f.PostTo {
			postTo.Options = append(postTo.Options, ds.Option{Value: o.Value, Label: postToText(o), Selected: o.Selected})
		}
		fields = append(fields, entryField(f, postTo))
	}
	return append(fields,
		entryField(f, ds.Field{ID: "entry-reference", Name: FieldReference, Label: ds.M(i18n.EntryReference), Help: ds.M(i18n.EntryReferenceHint), Value: f.Reference}),
		entryField(f, ds.Field{ID: "entry-header", Name: FieldHeaderText, Label: ds.M(i18n.EntryHeaderText), Help: ds.M(i18n.EntryHeaderTextHint), Value: f.Header,
			Wide: true}))
}

// entryCurrency is the entry's currency, chosen from the currencies: the
// hint that names the company's stays, the one that says how a code is
// typed does not.
func entryCurrency(f EntryForm, help ds.Msg) ds.Field {
	currency := picked(entryField(f, ds.Field{ID: "entry-currency", Name: FieldCurrency, Label: ds.M(i18n.EntryCurrency), Help: help, Value: f.Currency,
		Code: true}), f.Picks.Currency.Choose(f.Currency, false, ""))
	if f.Local != "" {
		currency.Help = help
	}
	return currency
}

// entryField is a header's field with its error, by its name, and its
// value kept from translation.
func entryField(f EntryForm, field ds.Field) ds.Field {
	if err := f.Errors[field.Name]; err != "" {
		field.Error = ds.M(err)
	}
	field.Attrs = templ.Attributes{"translate": "no"}
	return field
}

// companyField is a new entry's company: chosen with htmx, the form is
// rendered again for it, its currency, dates, ledgers and accounts the
// company's; without htmx, sending the form does so (FieldFilledFor).
func companyField(f EntryForm) ds.Field {
	company := ds.Field{Kind: ds.SelectField, ID: "entry-company", Name: FieldCompany, Label: ds.M(i18n.ProposeCompany), Options: options(f.Companies),
		Attrs: templ.Attributes{"hx-post": string(templ.URL(f.Action)), "hx-trigger": "change", "hx-target": "#entry-form", "hx-swap": "outerHTML",
			"hx-vals": `{"` + FieldOp + `":"` + OpCompany + `"}`}}
	if f.CompanyError != "" {
		company.Error = ds.M(f.CompanyError)
	}
	return company
}

// postToText is a ledgers' choice in words: every ledger, a ledger or a
// ledger group, its code and name data.
func postToText(o Option) ds.Msg {
	switch {
	case strings.HasPrefix(o.Value, PostToLedger):
		return ds.M(i18n.EntryPostToLedger, o.Text)
	case strings.HasPrefix(o.Value, PostToGroup):
		return ds.M(i18n.EntryPostToGroup, o.Text)
	case o.Value == "":
		return ds.M(i18n.EntryPostToAll)
	default: // a choice the form held that is none of these, refused on its field
		return ds.Raw(o.Value)
	}
}

// The lists a column of the lines shares, each drawn once.
const (
	entryAccountList  = "entry-accounts"
	entrySegmentList  = "entry-segments"
	entryTaxCodeList  = "entry-tax-codes"
	entryTaxAreaList  = "entry-tax-areas"
	entryUnitList     = "entry-units"
	entryCompanyField = "#entry-form [name=" + FieldCompany + "]" // a new entry's choice, a change's hidden field
)

// entryLists are the lists the lines' columns share, drawn once outside
// the lines, so they stay when htmx swaps the lines: the segments, the
// company's tax codes and tax jurisdictions and the units; and, for a
// person who may not read the accounts' pick list, the company's
// accounts suggested by number, as before the lists.
func entryLists(f EntryForm) templ.Component {
	var lists []templ.Component
	if !f.Picks.Accounts.searched() {
		s := ds.Suggestions{ID: entryAccountList}
		for _, o := range f.Accounts {
			s.Options = append(s.Options, ds.Option{Value: o.Value, Label: ds.Raw(o.Text)})
		}
		lists = append(lists, s)
	}
	for _, l := range []struct {
		list Lookup
		id   string
	}{{f.Picks.Segments, entrySegmentList}, {f.Picks.TaxCodes, entryTaxCodeList}, {f.Picks.TaxAreas, entryTaxAreaList}, {f.Picks.Units, entryUnitList}} {
		if l.list.searched() {
			lists = append(lists, l.list.SharedList(l.id))
		}
	}
	return ds.Group(lists...)
}

// entryLinePick is the pick list of a line's field: its account, cost
// center and profit center searched in the form's company, its partner
// among every partner, and its segment, tax code, tax jurisdiction and
// unit from the column's list; none for an amount, a quantity or a text.
func entryLinePick(p EntryPicks, name string) *ds.Pick {
	switch name {
	case FieldLineAccount:
		return p.Accounts.Search(entryCompanyField)
	case FieldLineCostCenter:
		return p.CostCenters.Search(entryCompanyField)
	case FieldLineProfit:
		return p.ProfitCenters.Search(entryCompanyField)
	case FieldLinePartner:
		return p.Partners.Search("")
	case FieldLineSegment:
		return p.Segments.Shared(entrySegmentList)
	case FieldLineTaxCode:
		return p.TaxCodes.Shared(entryTaxCodeList)
	case FieldLineTaxArea:
		return p.TaxAreas.Shared(entryTaxAreaList)
	case FieldLineUnit:
		return p.Units.Shared(entryUnitList)
	}
	return nil
}

// EntryLines are the form's lines, the section htmx swaps when a line is
// added or left out: a table of inputs, a line a row, each with its
// error, what the API refused of it, and its box to leave it out.
func EntryLines(f EntryForm) templ.Component {
	cols := []ds.Column{{Label: ds.M(i18n.LineNo)}}
	for _, fd := range lineFields {
		cols = append(cols, ds.Column{Label: ds.M(fd.Label), Numeric: lineNumeric(fd.Name)})
	}
	lines := ds.EditLines{ID: "entry-lines", Title: ds.M(i18n.EntryLinesTitle), Help: ds.M(i18n.EntryLinesHint),
		Columns: append(cols, ds.Column{Label: ds.M(i18n.EntryLineRemove)})}
	if f.LinesError != "" {
		lines.Error = ds.M(f.LinesError)
	}
	for _, l := range f.Lines {
		lines.Lines = append(lines.Lines, entryLine(f, l))
	}
	return lines
}

// entryLine is one line of the form.
func entryLine(f EntryForm, l LineInput) ds.EditLine {
	action := f.Action
	line := ds.EditLine{Head: ds.M(i18n.EntryLineHeading, l.No)}
	for _, fd := range lineFields {
		cell := ds.EditCell{ID: lineID(l.No, fd.Name), Name: fd.Name, Value: lineValue(l, fd.Name), Numeric: lineNumeric(fd.Name),
			Code: !lineNumeric(fd.Name) && fd.Name != FieldLineText, Attrs: lineAttrs(action, l, fd.Name, !f.Picks.Accounts.searched()),
			Pick: entryLinePick(f.Picks, fd.Name)}
		if err := l.Errors[fd.Name]; err != "" {
			cell.Error = ds.M(err)
		}
		line.Cells = append(line.Cells, cell)
	}
	line.Cells = append(line.Cells, ds.EditCell{ID: lineID(l.No, FieldLineRemove), Name: FieldLineRemove, Value: strconv.Itoa(l.No), Check: true,
		Attrs: removeAttrs(action)})
	for _, rf := range l.Refused {
		if rf.Field != "" {
			line.Notes = append(line.Notes, refusedText(rf))
			continue
		}
		line.Notes = append(line.Notes, ds.M(i18n.EntryLineRefused, rf.Reason))
	}
	return line
}

// lineNumeric reports whether a line's field is an amount or a quantity.
func lineNumeric(name string) bool {
	return name == FieldLineAmount || name == FieldLineTaxBase || name == FieldLineQuantity
}

// lineAttrs are more of a line's input: what is typed is data, never
// translated or completed by the browser; the accounts' suggestions on
// the account of a person who may not read the accounts' pick list
// (suggested), autofocus on the line just added, and on the amount the
// running totals asked again when it changes (htmx).
func lineAttrs(action string, l LineInput, name string, suggested bool) templ.Attributes {
	a := templ.Attributes{"translate": "no", "autocomplete": "off"}
	switch name {
	case FieldLineAccount:
		if suggested {
			a["list"] = entryAccountList
		}
		if l.Focus {
			a["autofocus"] = true
		}
	case FieldLineAmount:
		a["inputmode"] = "decimal"
		maps.Copy(a, totalsAttrs(action))
	case FieldLineTaxBase, FieldLineQuantity:
		a["inputmode"] = "decimal"
	}
	return a
}

// totalsAttrs ask the form's running totals again, the totals' contents
// alone swapped inside their live region, which stays in the page so a
// screen reader says the change (htmx; without it they are those of the
// form's last rendering).
func totalsAttrs(action string) templ.Attributes {
	return templ.Attributes{"hx-post": string(templ.URL(action)), "hx-trigger": "change", "hx-target": "#entry-totals", "hx-swap": "innerHTML",
		"hx-vals": `{"` + FieldOp + `":"` + OpTotals + `"}`}
}

// removeAttrs leave the line out: on the next send without htmx, at once
// with it, which posts the form for its lines (ADR-0052 §8).
func removeAttrs(action string) templ.Attributes {
	return templ.Attributes{"hx-post": string(templ.URL(action)), "hx-trigger": "change", "hx-target": "#entry-lines", "hx-swap": "outerHTML"}
}

// EntryTotalsBody are the running debits, credits and difference inside
// their live region, said again when they change: htmx swaps the region's
// contents when an amount changes, and out of band when the lines do
// (EntryLinesSwap).
func EntryTotalsBody(t EntryTotals) templ.Component {
	totals := ds.Facts{Rows: true, Items: []ds.Fact{
		{Label: ds.M(i18n.EntryDebits), Value: ds.Money(t.Debits, t.Currency)},
		{Label: ds.M(i18n.EntryCredits), Value: ds.Money(t.Credits, t.Currency)},
		{Label: ds.M(i18n.EntryDifference), Value: ds.Money(t.Difference, t.Currency)}}}
	if t.Uncounted == 0 {
		return totals
	}
	return ds.Group(totals, ds.Message{Tone: ds.Warning, Body: ds.M(i18n.EntryTotalsUncounted, t.Uncounted)})
}

// EntryLinesSwap is what htmx swaps when the form's lines change: the
// lines' section, and out of band the running totals' contents, inside
// their live region, which stays in the page, and the form's buttons.
func EntryLinesSwap(f EntryForm) templ.Component {
	return ds.Group(EntryLines(f), ds.Region{Swap: "innerHTML:#entry-totals", Body: EntryTotalsBody(f.Totals)},
		ds.Region{Swap: "innerHTML:#entry-buttons", Body: entryButtons(f)})
}

// entryButtons are the form's buttons inside their region: the send, the
// form's one primary button; a new entry's post at once; and the line's
// add, offered while the form takes another, so htmx sends them again
// with the lines (EntryLinesSwap). The add is a real submit without htmx,
// the lines' section alone swapped with it.
func entryButtons(f EntryForm) templ.Component {
	send := i18n.EntryParkButton
	if f.Edit {
		send = i18n.EntrySaveButton
	}
	buttons := []templ.Component{ds.Button{Label: ds.M(send), Kind: ds.Primary, Submit: true, Name: FieldOp, Value: "send",
		Attrs: templ.Attributes{"id": "entry-send-button"}}}
	if f.CanPost {
		buttons = append(buttons, ds.Button{Label: ds.M(i18n.EntryPostButton), Submit: true, Name: FieldOp, Value: OpPost,
			Attrs: templ.Attributes{"id": "entry-post-button"}})
	}
	if f.CanAdd() {
		buttons = append(buttons, ds.Button{Label: ds.M(i18n.EntryAddLine), Kind: ds.Subtle, Icon: "add", Submit: true, Name: FieldOp, Value: OpAdd,
			Attrs: templ.Attributes{"id": "entry-add-button", "hx-post": string(templ.URL(f.Action)), "hx-target": "#entry-lines", "hx-swap": "outerHTML"}})
	}
	return ds.Group(buttons...)
}

// entryFile is a new entry's file of lines, which parks it with the
// file's lines in place of those typed, and what is wrong with the file
// or its rows; its button is among the form's.
func entryFile(f LinesUpload) ds.Card {
	var body []templ.Component
	if rows := rowErrors(f); rows != nil {
		rows.Tone = ds.Danger
		body = append(body, *rows)
	}
	if f.Again {
		body = append(body, ds.Message{Body: ds.M(i18n.UploadChooseAgain)})
	}
	return ds.Card{Title: ds.M(i18n.EntryFileTitle), Body: ds.Group(append(body, csvField("entry-file", i18n.EntryFileHint, f.FileError))...)}
}
