package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// Revaluation is the foreign-currency revaluation of a company
// (ADR-0052 §2, T73i) on the document template: the preview's form, what
// a preview would value with the post of its run, and the company's
// runs.
func Revaluation(s Shell, rp RevaluationPage) templ.Component {
	return Screen(s, revaluationDocument(rp))
}

// revaluationDocument fills the revaluation's page. The page's one
// primary button is the post of a previewed run, the preview's until
// then.
func revaluationDocument(rp RevaluationPage) ds.DocumentPage {
	p := ds.DocumentPage{Header: ds.PageHeader{
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.JobClose), Href: ClosePath}, {Label: ds.M(i18n.RevaluationTitle)}},
		Title:      ds.M(i18n.RevaluationTitle), Sub: ds.M(i18n.RevaluationLead)}}
	if rp.Refusal != nil {
		p.Notice = RefusalMessage(*rp.Refusal)
	}
	var cards []templ.Component
	if rp.Form != nil {
		cards = append(cards, ds.Card{Body: revaluationForm(*rp.Form, rp.Preview == nil || rp.Preview.Post == nil)})
	}
	if rp.Preview != nil {
		cards = append(cards, previewCards(*rp.Preview)...)
	}
	p.Body = ds.Group(append(cards, revaluationRuns(rp))...)
	return p
}

// revaluationForm previews a revaluation: the company, the ledger and
// the key date, posted with the CSRF token and a fresh idempotency key.
func revaluationForm(f RevaluationForm, primary bool) ds.ActionForm {
	company := ds.Field{Kind: ds.SelectField, ID: "revalue-company", Name: FieldCompany, Label: ds.M(i18n.ProposeCompany), Options: options(f.Companies)}
	if f.CompanyError != "" {
		company.Error = ds.M(f.CompanyError)
	}
	fields := []ds.Field{company}
	if f.Ledgers != nil {
		fields = append(fields, ds.Field{Kind: ds.SelectField, ID: "revalue-ledger", Name: FieldLedger, Label: ds.M(i18n.PeriodLedger), Options: options(f.Ledgers)})
	}
	day := ds.Field{Kind: ds.DateField, ID: "revalue-keydate", Name: FieldKeyDate, Label: ds.M(i18n.RevaluationKeyDate),
		Help: ds.M(i18n.RevaluationKeyDateHint), Value: f.KeyDate}
	if f.KeyDateError != "" {
		day.Error = ds.M(f.KeyDateError)
	}
	submit := ds.Button{Label: ds.M(i18n.PreviewSubmit), Attrs: templ.Attributes{"id": "preview-button"}}
	if primary {
		submit.Kind = ds.Primary
	}
	return ds.ActionForm{Action: PreviewPath, CSRF: f.CSRF, Hidden: []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}}, Title: ds.M(i18n.PreviewTitle),
		Fields: append(fields, day), Submit: submit}
}

// previewCards are what a revaluation at the key date would value, and
// the post of its run.
func previewCards(v PreviewView) []templ.Component {
	cards := []templ.Component{ds.Card{Title: ds.M(i18n.PreviewResultTitle), Body: ds.Facts{Rows: true, Items: []ds.Fact{
		{Label: ds.M(i18n.RevaluationKeyDate), Value: ds.Date(v.KeyDate)},
		{Label: ds.M(i18n.RevaluationPeriod), Value: ds.M(i18n.PeriodHeading, v.Period, yearText(v.Year))},
		{Label: ds.M(i18n.RevaluationRateType), Value: labelMsg(v.RateType)}}}}}
	cards = append(cards, valued(v.Totals, v.Items)...)
	if v.Post != nil {
		cards = append(cards, ds.Card{Body: postForm(*v.Post)})
	}
	return cards
}

// postForm posts the previewed run: the preview's company, ledger and
// key date, with the CSRF token and a fresh idempotency key.
func postForm(f PostForm) ds.ActionForm {
	return ds.ActionForm{Action: RevaluePostPath, CSRF: f.CSRF, Help: ds.M(i18n.RevaluationPostHint),
		Hidden: []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}, {Name: FieldCompany, Value: f.Company}, {Name: FieldLedger, Value: f.Ledger},
			{Name: FieldKeyDate, Value: f.KeyDate}},
		Submit: ds.Button{Label: ds.M(i18n.RevaluationPostButton), Kind: ds.Primary, Attrs: templ.Attributes{"id": "revaluation-post-button"}}}
}

// valued are a revaluation's totals and items, each in its card, or that
// nothing is valued.
func valued(totals []TotalView, items []ItemView) []templ.Component {
	if len(items) == 0 {
		return []templ.Component{ds.Message{Body: ds.M(i18n.PreviewNothing)}}
	}
	return []templ.Component{ds.Card{Title: ds.M(i18n.RevaluationTotalsTitle), Body: totalsTable(totals)},
		ds.Card{Title: ds.M(i18n.RevaluationItemsTitle), Body: ds.Inert(itemsTable(items))}}
}

// direction is an item's or a total's direction in words: gain, loss or
// none.
func direction(l Label) ds.Tag {
	tone := ds.Neutral
	switch l.Key {
	case i18n.DirectionGain:
		tone = ds.Success
	case i18n.DirectionLoss:
		tone = ds.Warning
	default: // no difference, or a direction the workspace does not know
	}
	return ds.Tag{Label: labelMsg(l), Tone: tone}
}

// totalsTable is a revaluation's totals per account, currency and
// direction.
func totalsTable(totals []TotalView) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.RevaluationTotalsTitle), Density: "compact",
		Columns: []ds.Column{{Label: ds.M(i18n.DifferenceAccount)}, {Label: ds.M(i18n.DifferenceCurrency)}, {Label: ds.M(i18n.RevaluationDirection)},
			{Label: ds.M(i18n.RevaluationItemCount), Numeric: true}, {Label: ds.M(i18n.RevaluationAmount), Numeric: true},
			{Label: ds.M(i18n.RevaluationBooked), Numeric: true}, {Label: ds.M(i18n.RevaluationValued), Numeric: true},
			{Label: ds.M(i18n.RevaluationDifference), Numeric: true}, {Label: ds.M(i18n.RevaluationDifferenceGC), Numeric: true}},
		Empty: ds.Empty{Title: ds.M(i18n.RevaluationNoDifference)},
	}
	for _, tv := range totals {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{ds.Code(tv.Account), ds.Code(tv.Currency), direction(tv.Direction), ds.Count(tv.Items),
			moneyValue(tv.Amount), moneyValue(tv.Booked), moneyValue(tv.Valued), moneyValue(tv.Difference), moneyValue(tv.DifferenceGC)}})
	}
	return t
}

// itemsTable is every valued item, with or without a difference; its
// partners' names are data.
func itemsTable(items []ItemView) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.RevaluationItemsTitle), Density: "compact",
		Columns: []ds.Column{{Label: ds.M(i18n.DifferenceAccount)}, {Label: ds.M(i18n.RevaluationItem)}, {Label: ds.M(i18n.RevaluationAmount), Numeric: true},
			{Label: ds.M(i18n.RevaluationBooked), Numeric: true}, {Label: ds.M(i18n.RevaluationRate), Numeric: true},
			{Label: ds.M(i18n.RevaluationValued), Numeric: true}, {Label: ds.M(i18n.RevaluationDifference), Numeric: true},
			{Label: ds.M(i18n.RevaluationDifferenceGC), Numeric: true}, {Label: ds.M(i18n.RevaluationDirection)}},
	}
	for _, it := range items {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{ds.Code(it.Account), valuedItem(it), moneyValue(it.Amount), moneyValue(it.Booked),
			itemRate(it.Rate), moneyValue(it.Valued), moneyValue(it.Difference), moneyValue(it.DifferenceGC), direction(it.Direction)}})
	}
	return t
}

// valuedItem names a valued item: an open item by its entry, line and
// partner, or an account's balance.
func valuedItem(it ItemView) templ.Component {
	if it.Entry == "" {
		return ds.M(i18n.RevaluationBalance)
	}
	return ds.Group(ds.Link{Label: ds.Raw(it.Entry), Href: it.EntryPath, Code: true}, ds.Value(" "), ds.M(i18n.RevaluationLine, it.Line),
		ds.Value(" "), ds.Data(it.Partner))
}

// itemRate is the rate an item was valued at, with every decimal; a
// balance valued at zero has none.
func itemRate(rate string) templ.Component {
	if rate == "" {
		return ds.Data("")
	}
	return ds.Number(rate)
}

// revaluationRuns are the company's runs, or the API's refusal in their
// place.
func revaluationRuns(rp RevaluationPage) ds.Card {
	card := ds.Card{Title: ds.M(i18n.RevaluationRunsTitle)}
	if rp.RunsError != nil {
		card.Body = RefusalMessage(*rp.RunsError)
		return card
	}
	t := ds.Table{
		Caption: ds.M(i18n.RevaluationRunsTitle),
		Columns: []ds.Column{{Label: ds.M(i18n.RevaluationKeyDate)}, {Label: ds.M(i18n.RevaluationStatus)}, {Label: ds.M(i18n.PeriodLedger)},
			{Label: ds.M(i18n.RevaluationItemCount), Numeric: true}, {Label: ds.M(i18n.RevaluationPostedBy)}, {Label: ds.M(i18n.RevaluationPostedAt)}},
		Empty:      ds.Empty{Icon: "calendar-month", Title: ds.M(i18n.RevaluationRunsNone)},
		Pagination: ds.Pagination{Next: rp.RunsMore},
	}
	for _, r := range rp.Runs {
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{ds.Date(r.KeyDate), revaluationState(r.Status), ds.Data(r.Ledger),
			ds.Count(r.Items), principal(r.CreatedBy), ds.Date(r.CreatedAt.UTC())}})
	}
	card.Body = ds.Inert(t)
	return card
}

// revaluationState is a run's status in words.
func revaluationState(l Label) ds.Tag {
	tone := ds.Neutral
	if l.Key == i18n.RevaluationPosted {
		tone = ds.Success
	}
	return ds.Tag{Label: labelMsg(l), Tone: tone}
}

// RevaluationRun is one revaluation run on the document template: its
// summary, its entries, the cancel of a posted run, its totals and
// items.
func RevaluationRun(s Shell, rp RevaluationRunPage) templ.Component {
	return Screen(s, revaluationRunDocument(rp))
}

// revaluationRunDocument fills the run's page.
func revaluationRunDocument(rp RevaluationRunPage) ds.DocumentPage {
	h := rp.Header
	facts := ds.Facts{}
	if h.Company != "" {
		facts.Items = append(facts.Items, ds.Fact{Label: ds.M(i18n.InvoiceCompany), Value: ds.Data(h.Company)})
	}
	facts.Items = append(facts.Items, ds.Fact{Label: ds.M(i18n.PeriodLedger), Value: ds.Data(h.Ledger)},
		ds.Fact{Label: ds.M(i18n.RevaluationKeyDate), Value: ds.Date(h.KeyDate)},
		ds.Fact{Label: ds.M(i18n.RevaluationRateType), Value: labelMsg(h.RateType)},
		ds.Fact{Label: ds.M(i18n.RevaluationItemCount), Value: ds.Count(h.Items)},
		ds.Fact{Label: ds.M(i18n.RevaluationPostedBy), Value: principal(h.CreatedBy)},
		ds.Fact{Label: ds.M(i18n.RevaluationPostedAt), Value: ds.Date(h.CreatedAt.UTC())})
	cards := []templ.Component{runEntries(rp)}
	if rp.Cancel != nil {
		cards = append(cards, ds.Card{Body: cancelForm(*rp.Cancel)})
	}
	return ds.DocumentPage{
		Header: ds.PageHeader{
			Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.JobClose), Href: ClosePath}, {Label: ds.M(i18n.RevaluationTitle), Href: rp.Back},
				{Label: ds.M(i18n.RevaluationRunTitle)}},
			Title: ds.M(i18n.RevaluationRunTitle), Status: revaluationState(h.Status), Facts: facts},
		Notice: doneOrRefused("revaluation-done", rp.Done, rp.Refusal),
		Body:   ds.Group(append(cards, valued(rp.Totals, rp.Items)...)...),
	}
}

// runEntries links the run's two entries, or says it posted none.
func runEntries(rp RevaluationRunPage) ds.Card {
	card := ds.Card{Title: ds.M(i18n.RevaluationEntriesTitle), Body: ds.M(i18n.RevaluationNoEntries)}
	if rp.Valuation != "" {
		card.Body = ds.Group(ds.Link{Label: ds.M(i18n.RevaluationValuationEntry), Href: rp.Valuation, Standalone: true},
			ds.Link{Label: ds.M(i18n.RevaluationResetEntry), Href: rp.Reset, Standalone: true})
	}
	return card
}

// cancelForm is the cancel of a posted run: a real form posting the CSRF
// token, the run's ETag as If-Match, the form's own idempotency key and
// the reason. It reverses two entries, so its button warns.
func cancelForm(f CancelRunForm) ds.ActionForm {
	return ds.ActionForm{Action: f.Action, CSRF: f.CSRF, Hidden: decisionHidden(f.ETag, f.Key), Title: ds.M(i18n.RevaluationCancelTitle),
		Help:   ds.M(i18n.RevaluationCancelHint),
		Fields: []ds.Field{commentField("revaluation-cancel-text", i18n.RevaluationCancelReason, i18n.ActionReasonHint, f.Text, f.TextError)},
		Submit: ds.Button{Label: ds.M(i18n.RevaluationCancelButton), Kind: ds.DangerKind, Attrs: templ.Attributes{"id": "revaluation-cancel-button"}}}
}
