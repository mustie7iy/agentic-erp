package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// mrpPollSeconds is how often a queued run's page asks for its status.
const mrpPollSeconds = 2

// MrpRuns is the planning runs' list (ADR-0084 §3, batch 120) on the
// list template (ADR-0085): every run the person may see, or a plant's,
// the latest first, by status, each linked to its page, with the way to
// start one.
func MrpRuns(s Shell, l MrpRunList) templ.Component {
	return Screen(s, mrpRunsPage(l))
}

// mrpRunsPage fills the list. Starting a run is the page's primary
// action, for a person who may.
func mrpRunsPage(l MrpRunList) ds.ListPage {
	header := ds.PageHeader{Title: ds.M(i18n.MrpRunsTitle), Sub: ds.M(i18n.MrpRunsLead), Tabs: statusTabs(i18n.MrpRunsTabsLabel, l.Tabs)}
	if l.New != "" {
		header.Actions = ds.Button{Label: ds.M(i18n.MrpRunStartButton), Kind: ds.Primary, Icon: "arrow-sync", Href: l.New}
	}
	bar := ds.FilterBar{Action: PlanningRunsPath, Clear: PlanningRunsPath, Hidden: []ds.Hidden{{Name: FieldStatus, Value: l.Status}}}
	if l.Plants != nil {
		bar.Fields = []ds.Field{reportSelect("mrp-runs-plant", FieldPlant, i18n.MrpPlant, append([]Option{{Text: ""}}, l.Plants...), "")}
	}
	p := ds.ListPage{Header: header, Filters: bar}
	switch {
	case l.Invalid:
		p.Notice = ds.Message{Tone: ds.Danger, Title: ds.M(i18n.MrpRunsRefusedTitle), Body: ds.M(i18n.FilterInvalid)}
	case l.Refusal != nil:
		p.Notice = RefusalMessage(*l.Refusal)
	default:
		p.Table = mrpRunsTable(l.Rows, l.More, false)
	}
	return p
}

// mrpRunTones are the tones of the runs' statuses the catalog names.
var mrpRunTones = map[string]string{"queued": ds.Warning, "completed": ds.Success, "failed": ds.Danger}

// mrpRunStatus is a run's status in its words.
func mrpRunStatus(l Label) ds.Tag { return labelTag(l, mrpRunTones[l.Raw]) }

// mrpCount is a count the API gives once a run completed, or the dash.
func mrpCount(n *int32) templ.Component {
	if n == nil {
		return none
	}
	return ds.Count(*n)
}

// mrpRunsTable is a page of runs; compact, a plan's latest, without the
// pagination.
func mrpRunsTable(rows []MrpRunRow, more string, compact bool) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.MrpRunsTitle),
		Columns: columns([]i18n.Key{i18n.MrpRunStarted, i18n.MrpPlant, i18n.MrpCompany, i18n.MrpRunStatus, i18n.MrpRunDate, i18n.MrpRunPlanned,
			i18n.MrpRunProposed, i18n.MrpRunBy}, i18n.MrpRunPlanned, i18n.MrpRunProposed),
		Empty:      ds.Empty{Icon: "arrow-sync", Title: ds.M(i18n.MrpRunsEmpty)},
		Pagination: ds.Pagination{Next: more},
	}
	if compact {
		t.Density = "compact"
	}
	for _, r := range rows {
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{ds.DateTime(r.Started), ds.Data(r.Plant), ds.Code(r.Company),
			mrpRunStatus(r.Status), optionalDate(r.RunDate), mrpCount(r.Planned), mrpCount(r.Proposed), principal(r.By)}})
	}
	return t
}

// MrpRun is one planning run on the document template: what it planned
// and proposed, per material, and the requisitions it replaced; while it
// is queued, its status, asked for again until it has ended.
func MrpRun(s Shell, d MrpRunDoc) templ.Component {
	return Screen(s, mrpRunDocument(d))
}

// mrpRunDocument fills the document.
func mrpRunDocument(d MrpRunDoc) ds.DocumentPage {
	var notices []templ.Component
	if d.Done != "" {
		notices = append(notices, ds.Message{Tone: ds.Success, ID: "mrp-run-done", Title: ds.M(i18n.InvoiceDoneTitle), Body: ds.M(d.Done)})
	}
	if d.Error != nil {
		notices = append(notices, RefusalMessage(*d.Error))
	}
	title := ds.M(i18n.MrpRunTitle)
	body := []templ.Component{ds.Card{Title: ds.M(i18n.MrpRunFactsTitle), Body: mrpRunFacts(d)}}
	if d.Queued {
		body = append(body, ds.Card{Title: ds.M(i18n.MrpRunWaitingTitle), Body: ds.Group(
			ds.Live{Get: MrpRunStatusPath(d.ID), Every: mrpPollSeconds, Status: true, Body: MrpRunStatus(d)},
			ds.Note{Body: ds.M(i18n.MrpRunAuto), Muted: true}),
			Foot: ds.Link{Label: ds.M(i18n.MrpRunRefresh), Href: PlanningRunPath(d.ID), Standalone: true}})
	} else {
		body = append(body, ds.Card{Title: ds.M(i18n.MrpRunLinesTitle), Body: mrpRunLines(d)}, mrpRescheduling(d))
	}
	if len(d.Replaced) > 0 {
		body = append(body, ds.Card{Title: ds.M(i18n.MrpRunReplacedTitle), Body: mrpRunReplaced(d)})
	}
	return ds.DocumentPage{
		Header: ds.PageHeader{
			Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.MrpRunsTitle), Href: PlanningRunsPath}, {Label: title}},
			Title:      title, Status: mrpRunStatus(d.Status),
			Facts: ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.MrpPlant), Value: ds.Data(d.Plant)}, {Label: ds.M(i18n.MrpCompany), Value: ds.Code(d.Company)},
				{Label: ds.M(i18n.MrpRunStarted), Value: ds.DateTime(d.Started)}, {Label: ds.M(i18n.MrpRunBy), Value: principal(d.By)}}},
		},
		Notice: ds.Group(notices...),
		Body:   ds.Group(body...),
	}
}

// MrpRunStatus is a queued run's status, as its page asks for it.
func MrpRunStatus(d MrpRunDoc) templ.Component {
	return ds.Facts{Rows: true, Items: []ds.Fact{{Label: ds.M(i18n.MrpRunStatus), Value: mrpRunStatus(d.Status)}}}
}

// mrpRunFacts are what the run planned: its day, the counts the API gave
// once it completed, and the S&OP plan it counted as demand.
func mrpRunFacts(d MrpRunDoc) ds.Facts {
	facts := []ds.Fact{{Label: ds.M(i18n.MrpRunDate), Value: optionalDate(d.RunDate)}, {Label: ds.M(i18n.MrpRunPlanned), Value: mrpCount(d.Planned)},
		{Label: ds.M(i18n.MrpRunProposed), Value: mrpCount(d.Proposed)}, {Label: ds.M(i18n.MrpRunReplacements), Value: mrpCount(d.Replacements)}}
	sop := templ.Component(ds.M(i18n.MrpRunSopNo))
	switch {
	case d.SopPlan != nil:
		sop = ds.M(i18n.MrpRunSopPlan, *d.SopPlan)
	case d.SopDemand:
		sop = ds.M(i18n.MrpRunSopNone)
	}
	return ds.Facts{Rows: true, Items: append(facts, ds.Fact{Label: ds.M(i18n.MrpRunSop), Value: sop})}
}

// mrpRunLines are the run's lines, a material each, in its base unit: a
// wide table that scrolls in its card. A material's description is data.
func mrpRunLines(d MrpRunDoc) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.MrpRunLinesTitle), Density: "compact",
		Columns: columns([]i18n.Key{i18n.MrpMaterial, i18n.MrpDescription, i18n.MrpUnit, i18n.MrpReorder, i18n.MrpLineDemand, i18n.MrpLineStock,
			i18n.MrpLineReceipts, i18n.MrpLineShortage, i18n.MrpLotSize, i18n.MrpLineProposed, i18n.MrpLineLots, i18n.MrpLineOrderBy, i18n.MrpPushOut,
			i18n.MrpLineRequisition}, i18n.MrpReorder, i18n.MrpLineDemand, i18n.MrpLineStock, i18n.MrpLineReceipts, i18n.MrpLineShortage,
			i18n.MrpLineProposed, i18n.MrpLineLots, i18n.MrpPushOut),
		Empty: ds.Empty{Icon: "data-line", Title: ds.M(i18n.MrpRunLinesEmpty)}}
	for _, l := range d.Lines {
		lots := templ.Component(none)
		if l.Lots != nil {
			lots = ds.Count(*l.Lots)
		}
		req := templ.Component(none)
		if l.Requisition != "" {
			req = codeLink(l.Requisition, l.RequisitionPath)
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{ds.Code(l.Material), ds.Excerpt(l.Description), ds.Code(l.Unit), ds.Number(l.Reorder),
			ds.Number(l.Demand), ds.Number(l.Stock), ds.Number(l.Receipts), ds.Number(l.Shortage), labelMsg(l.LotSize), ds.Number(l.Proposed), lots,
			optionalDate(l.OrderBy), mrpDays(l.PushOut), req}})
	}
	return t
}

// mrpRunReplaced are the requisitions earlier runs proposed that this one
// cancelled.
func mrpRunReplaced(d MrpRunDoc) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.MrpRunReplacedTitle), Density: "compact",
		Columns: columns([]i18n.Key{i18n.MrpLineRequisition, i18n.MrpMaterial})}
	for _, r := range d.Replaced {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{codeLink(r.Requisition, r.Path), ds.Code(r.Material)}})
	}
	return t
}

// MrpRunFormPage is the form that starts a planning run on the form
// template; for a person who may not start runs, a notice alone.
func MrpRunFormPage(s Shell, f MrpRunForm) templ.Component {
	return Screen(s, mrpRunFormPage(f))
}

// mrpRunFormPage fills the form template: the plant, the S&OP plan as
// demand, and its one primary button.
func mrpRunFormPage(f MrpRunForm) templ.Component {
	title := ds.M(i18n.MrpRunNewTitle)
	header := ds.PageHeader{Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.MrpRunsTitle), Href: PlanningRunsPath}, {Label: title}}, Title: title,
		Sub: ds.M(i18n.MrpRunFormLead)}
	if f.Barred {
		return barredPage(header, i18n.MrpBarredTitle, i18n.MrpRunBarred)
	}
	var notice templ.Component
	if f.Refusal != nil {
		notice = RefusalMessage(*f.Refusal)
	}
	plant := msgError(ds.Field{Kind: ds.SelectField, ID: "mrp-run-plant", Name: FieldPlant, Label: ds.M(i18n.MrpPlant), Required: true,
		Options: options(append([]Option{{Text: ""}}, f.Plants...))}, f.PlantError)
	sop := ds.Field{Kind: ds.CheckboxField, ID: "mrp-run-sop", Name: FieldMrpSopDemand, Value: "true", Label: ds.M(i18n.MrpRunSopField),
		Help: ds.M(i18n.MrpRunSopHint), Checked: f.SopDemand}
	form := ds.Form{ID: "mrp-run-form", Action: NewPlanningRunPath, CSRF: f.CSRF, Hidden: []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}},
		Sections: []ds.Section{{Help: ds.M(i18n.MrpRunFormHelp), Fields: []ds.Field{plant, sop}}},
		Actions: ds.Group(ds.Button{Label: ds.M(i18n.MrpRunStartButton), Kind: ds.Primary, Submit: true, Attrs: templ.Attributes{"id": "mrp-run-start"}},
			ds.Button{Label: ds.M(i18n.MrpBack), Href: PlanningRunsPath})}
	if f.PlantError != "" {
		form.Errors = &ds.Message{ID: "mrp-run-errors", Title: ds.M(i18n.SupplierFormErrors), Items: []ds.Link{{Label: plant.Label, Href: "#" + plant.ID}}}
	}
	return ds.FormPage{Header: header, Notice: notice, Form: form}
}
