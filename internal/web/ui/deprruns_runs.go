package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// deprRunPollSeconds is how often a running run's page asks for its
// status.
const deprRunPollSeconds = 2

// deprRunTones are the tones of the runs' and their batches' statuses
// the catalog names.
var deprRunTones = map[string]string{"queued": ds.Warning, "running": ds.Warning, "posted": ds.Success, "failed": ds.Danger}

// deprRunTag is a status in its words, or the dash for none.
func deprRunTag(l Label) templ.Component {
	if l == (Label{}) {
		return none
	}
	return labelTag(l, deprRunTones[l.Raw])
}

// deprRunLedgerChoice is the choice of a ledger, the first option
// standing for none; "" is what the API takes as the leading ledger, or,
// in a list, every ledger.
func deprRunLedgerChoice(id, value string, first i18n.Key, ledgers []Option) ds.Field {
	all := []ds.Option{{Value: "", Label: ds.M(first)}}
	return ds.Field{Kind: ds.SelectField, ID: id, Name: FieldLedger, Label: ds.M(i18n.DeprRunLedger), Value: value, Options: append(all, options(ledgers)...)}
}

// deprRunYearField is a fiscal year's field, with what is wrong with it:
// each page gives it its list of years (yearFilter, yearChosen).
func deprRunYearField(id, value string, err i18n.Key) ds.Field {
	return msgError(ds.Field{ID: id, Name: FieldYear, Label: ds.M(i18n.DeprRunYear), Help: ds.M(i18n.DeprRunYearHint), Value: value,
		Attrs: templ.Attributes{"inputmode": "numeric"}}, err)
}

// DeprRuns is the depreciation runs' list (ADR-0057 §7) on the list
// template: by status, a company's, a ledger's or a year's, the latest
// first, each linked to its page, with the way to a new one.
func DeprRuns(s Shell, l DeprRunList) templ.Component {
	return Screen(s, deprRunsPage(l))
}

// deprRunsPage fills the list template; a filter in the address that is
// not one, or the API's refusal, is said in the table's place.
func deprRunsPage(l DeprRunList) ds.ListPage {
	f := l.Filters
	header := ds.PageHeader{Title: ds.M(i18n.DeprRunNav), Sub: ds.M(i18n.DeprRunLead), Tabs: statusTabs(i18n.DeprRunTabs, l.Tabs)}
	if l.New != "" {
		header.Actions = ds.Button{Label: ds.M(i18n.DeprRunNew), Kind: ds.Primary, Icon: "add", Href: l.New}
	}
	bar := ds.FilterBar{Action: DepreciationRunsPath, Hidden: []ds.Hidden{{Name: FieldStatus, Value: f.Status}}}
	if f.Companies != nil {
		bar.Fields = append(bar.Fields, companyChoice("deprrun-company", f.Companies))
	}
	if f.Ledgers != nil {
		bar.Fields = append(bar.Fields, deprRunLedgerChoice("deprrun-ledger", f.Ledger, i18n.DeprRunLedgerAll, f.Ledgers))
	}
	bar.Fields = append(bar.Fields, yearFilter(deprRunYearField("deprrun-year", f.Year, f.YearError), f.Years, i18n.InvoicesStatusAll, ""))
	p := ds.ListPage{Header: header, Filters: bar}
	switch {
	case f.YearError != "":
		p.Notice = ds.Message{Tone: ds.Danger, Title: ds.M(i18n.DeprRunsRefused), Body: ds.M(i18n.FilterInvalid)}
	case l.Refusal != nil:
		p.Notice = RefusalMessage(*l.Refusal)
	default:
		p.Table = deprRunsTable(l)
	}
	return p
}

// deprRunsTable is a page of runs.
func deprRunsTable(l DeprRunList) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.DeprRunNav),
		Columns: columns([]i18n.Key{i18n.DeprRunStarted, i18n.InvoiceCompany, i18n.DeprRunLedger, i18n.DeprRunPeriodCol, i18n.DeprRunStatus,
			i18n.DeprRunAssetsPosted, i18n.DeprRunAssetsSkipped, i18n.DeprRunAmount, i18n.DeprRunBy}, i18n.DeprRunAssetsPosted, i18n.DeprRunAssetsSkipped,
			i18n.DeprRunAmount),
		Empty:      ds.Empty{Icon: "arrow-trending-down", Title: ds.M(i18n.DeprRunEmpty)},
		Pagination: ds.Pagination{Next: l.More},
	}
	for _, r := range l.Rows {
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{ds.DateTime(r.Started), ds.Code(r.Company), code(r.Ledger),
			settlePeriod(r.Year, r.Period), deprRunTag(r.Status), settleCount(r.Posted), settleCount(r.Skipped), optionalMoney(r.Amount), principal(r.By)}})
	}
	return t
}

// DeprRun is a depreciation run on the document template: what it
// posted, the problem that failed it and its batches; while it is
// queued or running, its status, asked for again until it has ended.
func DeprRun(s Shell, d DeprRunDoc) templ.Component {
	return Screen(s, deprRunDocument(d))
}

// deprRunDocument fills the document.
func deprRunDocument(d DeprRunDoc) ds.DocumentPage {
	title := ds.M(i18n.DeprRunTitle)
	var notices []templ.Component
	if d.Notice != "" {
		notices = append(notices, ds.Message{Tone: ds.Success, ID: "deprrun-done", Title: ds.M(i18n.InvoiceDoneTitle), Body: ds.M(d.Notice)})
	}
	if d.Error != nil {
		notices = append(notices, RefusalMessage(*d.Error))
	}
	body := []templ.Component{ds.Card{Title: ds.M(i18n.DeprRunFactsTitle), Body: deprRunFacts(d)}}
	if d.Waiting {
		body = append(body, ds.Card{Title: ds.M(i18n.DeprRunWaitingTitle), Body: ds.Group(
			ds.Live{Get: DepreciationRunStatusPath(d.ID), Every: deprRunPollSeconds, Status: true, Body: DeprRunStatus(d)},
			ds.Note{Body: ds.M(i18n.DeprRunAuto), Muted: true}),
			Foot: ds.Link{Label: ds.M(i18n.DeprRunRefresh), Href: DepreciationRunPath(d.ID), Standalone: true}})
	}
	body = append(body, ds.Card{Title: ds.M(i18n.DeprRunBatchesTitle), Body: deprRunBatchesTable(d.Batches)})
	return ds.DocumentPage{
		Header: ds.PageHeader{
			Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.DeprRunNav), Href: DepreciationRunsPath}, {Label: title}},
			Title:      title, Status: deprRunTag(d.Status),
			Facts: ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.InvoiceCompany), Value: ds.Code(d.Company)},
				{Label: ds.M(i18n.DeprRunLedger), Value: code(d.Ledger)}, {Label: ds.M(i18n.DeprRunPeriodCol), Value: settlePeriod(d.Year, d.Period)},
				{Label: ds.M(i18n.DeprRunPosting), Value: ds.Date(d.Posting)}, {Label: ds.M(i18n.DeprRunStarted), Value: ds.DateTime(d.Started)},
				{Label: ds.M(i18n.DeprRunBy), Value: principal(d.By)}}},
		},
		Notice: ds.Group(notices...),
		Body:   ds.Group(body...),
	}
}

// DeprRunStatus is a running run's status, as its page asks for it.
func DeprRunStatus(d DeprRunDoc) templ.Component {
	return ds.Facts{Rows: true, Items: []ds.Fact{{Label: ds.M(i18n.DeprRunStatus), Value: deprRunTag(d.Status)}}}
}

// deprRunFacts are, once the run planned, the assets it selected,
// posted and skipped, and the depreciation it posted.
func deprRunFacts(d DeprRunDoc) ds.Facts {
	return ds.Facts{Rows: true, Items: []ds.Fact{{Label: ds.M(i18n.DeprRunAssetsPlanned), Value: settleCount(d.Planned)},
		{Label: ds.M(i18n.DeprRunAssetsPosted), Value: settleCount(d.Done)}, {Label: ds.M(i18n.DeprRunAssetsSkipped), Value: settleCount(d.Skipped)},
		{Label: ds.M(i18n.DeprRunAmount), Value: optionalMoney(d.Amount)}}}
}

// deprRunBatchesTable is the run's batches, each with its journal entry
// once posted.
func deprRunBatchesTable(batches []DeprRunBatch) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.DeprRunBatchesTitle), Density: "compact",
		Columns: columns([]i18n.Key{i18n.DeprRunBatchNo, i18n.DeprRunStatus, i18n.DeprRunBatchAssets, i18n.DeprRunAssetsPosted, i18n.DeprRunAssetsSkipped,
			i18n.DeprRunAmount, i18n.DeprRunEntry}, i18n.DeprRunBatchNo, i18n.DeprRunBatchAssets, i18n.DeprRunAssetsPosted, i18n.DeprRunAssetsSkipped,
			i18n.DeprRunAmount),
		Empty: ds.Empty{Icon: "arrow-trending-down", Title: ds.M(i18n.DeprRunBatchesEmpty)},
	}
	for _, b := range batches {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{ds.Count(b.No), deprRunTag(b.Status), ds.Count(b.Assets), settleCount(b.Posted),
			settleCount(b.Skipped), optionalMoney(b.Amount), settleEntry(b.Entry)}})
	}
	return t
}
