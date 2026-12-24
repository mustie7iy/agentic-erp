package ui

import (
	"slices"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// Collections is the collection worklist on the list template (ADR-0085):
// a company's customers with overdue items on a key date, the largest
// overdue amount first as the API orders them, filtered by company, key
// date and collector in a plain GET form, with the API's totals over
// every customer listed above them. A list rather than a dashboard: the
// totals are the API's exact amounts, which a tile's compact figure would
// round.
func Collections(s Shell, w CollectionWorklist) templ.Component {
	return Screen(s, collectionsPage(w))
}

// collectionsPage fills the list: why there are no customers, or the
// totals, are its notice.
func collectionsPage(w CollectionWorklist) ds.ListPage {
	p := ds.ListPage{
		Header:  ds.PageHeader{Title: ds.M(i18n.CollectionTitle), Sub: ds.M(i18n.CollectionLead)},
		Filters: collectionFilters(w),
		Toolbar: ds.Toolbar{Start: collRecordLinks(w.Blocks)},
	}
	switch {
	case w.Invalid:
		p.Notice = ds.Message{Tone: ds.Danger, Title: ds.M(i18n.CollectionRefusedTitle), Body: ds.M(i18n.FilterInvalid)}
	case w.Refusal != nil:
		p.Notice = RefusalMessage(*w.Refusal)
	case w.Choose:
		p.Notice = ds.Message{Title: ds.M(i18n.CollectionChooseTitle), Body: ds.M(i18n.CollectionChooseBody)}
	default:
		p.Notice, p.Table = collectionTotals(*w.Totals), collectionTable(w)
	}
	return p
}

// collectionFilters are the worklist's company, key date and collector, a
// plain GET form. The companies are not offered when they could not be
// listed: the address may still name one.
func collectionFilters(w CollectionWorklist) ds.FilterBar {
	bar := ds.FilterBar{Action: CollectionsPath, Clear: CollectionsPath}
	if w.Companies != nil {
		// The worklist is one company's: until one is chosen, the choice
		// says so.
		companies := options(w.Companies)
		if !slices.ContainsFunc(w.Companies, func(o Option) bool { return o.Selected }) {
			companies = append([]ds.Option{{Value: "", Label: ds.M(i18n.CollectionChooseCompany), Selected: true}}, companies...)
		}
		bar.Fields = append(bar.Fields, ds.Field{Kind: ds.SelectField, ID: "worklist-company", Name: FieldCompany, Label: ds.M(i18n.FilterCompany),
			Options: companies})
	}
	mine := []ds.Option{{Value: "", Label: ds.M(i18n.CollectionCollectorAll)},
		{Value: CollectorMine, Label: ds.M(i18n.CollectionCollectorMine), Selected: w.Collector == CollectorMine}}
	bar.Fields = append(bar.Fields,
		msgError(ds.Field{Kind: ds.DateField, ID: "worklist-key-date", Name: FieldKeyDate, Label: ds.M(i18n.CollectionKeyDate),
			Help: ds.M(i18n.CollectionKeyDateHint), Value: w.KeyDate}, w.KeyDateError),
		ds.Field{Kind: ds.SelectField, ID: "worklist-collector", Name: FieldCollector, Label: ds.M(i18n.CollectionCollector), Options: mine})
	return bar
}

// collectionTotals are the API's totals over every customer the worklist
// lists, not the page's.
func collectionTotals(t CollectionTotals) ds.Card {
	facts := []ds.Fact{
		{Label: ds.M(i18n.CollectionCompany), Value: named(t.Company, t.CompanyName)},
		{Label: ds.M(i18n.CollectionKeyDate), Value: ds.Date(t.KeyDate)},
		{Label: ds.M(i18n.CollectionCustomers), Value: number(t.Customers)},
		{Label: ds.M(i18n.CollectionOverdue), Value: money(t.Overdue)},
		{Label: ds.M(i18n.CollectionOpen), Value: money(t.Open)},
		{Label: ds.M(i18n.CollectionDisputed), Value: ds.Group(money(t.Disputed), ds.Value(" "), ds.M(i18n.CollectionCases, t.DisputeCases))},
		{Label: ds.M(i18n.CollectionPromised), Value: money(t.Promised)},
		{Label: ds.M(i18n.CollectionResubmissions), Value: number(t.Resubmissions)},
		{Label: ds.M(i18n.CollectionResubmissionsOwed), Value: money(t.ResubmissionsOwed)},
	}
	return ds.Card{Title: ds.M(i18n.CollectionTotalsTitle), Body: ds.Facts{Items: facts}}
}

// collectionTable is a page of the worklist's customers. A row links to
// the customer's account statement where the person may read it.
func collectionTable(w CollectionWorklist) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.CollectionTitle),
		Columns: columns([]i18n.Key{i18n.CollectionCustomer, i18n.CollectionOverdue, i18n.CollectionOpen, i18n.CollectionOldestDue,
			i18n.CollectionLevel, i18n.CollectionLastDunned, i18n.CollectionDisputed, i18n.CollectionPromised, i18n.CollectionLastContact, i18n.CollectionCollector},
			i18n.CollectionOverdue, i18n.CollectionOpen, i18n.CollectionLevel, i18n.CollectionDisputed, i18n.CollectionPromised),
		Empty:      ds.Empty{Icon: "people", Title: ds.M(i18n.CollectionEmpty), Body: ds.M(i18n.CollectionEmptyBody)},
		Pagination: ds.Pagination{Next: w.More},
	}
	for _, c := range w.Rows {
		row := ds.Row{Cells: []templ.Component{partyCell(PartyName{Number: c.Number, Name: c.Name}), money(c.Overdue), money(c.Open), ds.Date(c.OldestDue),
			number(c.Level), optionalDate(c.LastDunned), collectionDisputed(c), collectionPromised(c), collectionContact(c), collectionCollector(c)}}
		if w.Statements {
			row.Href = ReceivablesStatementFor(c.ID, w.Company)
		}
		t.Rows = append(t.Rows, row)
	}
	return t
}

// collectionDisputed is what the customer's open dispute cases dispute and
// how many they are, the dash for none.
func collectionDisputed(c CollectionCustomer) templ.Component {
	if c.Disputed == nil {
		return none
	}
	return ds.Group(money(*c.Disputed), ds.Value(" "), ds.M(i18n.CollectionCases, c.DisputeCases))
}

// collectionPromised is what the customer's open promises promise, and
// that some are broken, in words.
func collectionPromised(c CollectionCustomer) templ.Component {
	parts := []templ.Component{none}
	if c.Promised != nil {
		parts[0] = money(*c.Promised)
	}
	if c.BrokenPromises > 0 {
		parts = append(parts, ds.Value(" "), ds.Tag{Label: ds.M(i18n.CollectionBroken, c.BrokenPromises), Tone: ds.Warning})
	}
	return ds.Group(parts...)
}

// collectionContact is the customer's last contact's outcome and day, the
// dash for none.
func collectionContact(c CollectionCustomer) templ.Component {
	if c.LastContact == nil {
		return none
	}
	return ds.Group(ds.Data(c.Outcome), ds.Value(" "), ds.Date(c.LastContact.UTC()))
}

// collectionCollector is the customer's collector, flagged when the
// collector may no longer work the worklist, the dash for none.
func collectionCollector(c CollectionCustomer) templ.Component {
	if c.Collector == "" {
		return none
	}
	if c.CollectorActive {
		return party(c.Collector)
	}
	return ds.Group(party(c.Collector), ds.Value(" "), ds.Tag{Label: ds.M(i18n.CollectionCollectorInactive), Tone: ds.Warning})
}
