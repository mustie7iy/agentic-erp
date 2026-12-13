package ui

import (
	"strconv"
	"strings"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// AllocCycles is the allocation cycles' list (listAllocationCycles; SAP
// KSU5/KSV5's cycles): each with its company, kind, share basis, sender and
// how many receivers it has.
func AllocCycles(s Shell, l AllocCycleList) templ.Component { return Screen(s, allocCyclesPage(l)) }

// allocCyclesPage fills the list: a new cycle is its primary action; a
// filter that is not valid or the API's refusal takes the table's place.
func allocCyclesPage(l AllocCycleList) ds.ListPage {
	p := ds.ListPage{Header: ds.PageHeader{Title: ds.M(i18n.AllocCyclesTitle), Sub: ds.M(i18n.AllocCyclesLead)}, Filters: allocCycleFilters(l)}
	if l.New != "" {
		p.Header.Actions = ds.Button{Label: ds.M(i18n.AllocCycleNew), Kind: ds.Primary, Icon: "add", Href: l.New}
	}
	switch {
	case l.Invalid:
		p.Notice = ds.Message{Tone: ds.Danger, Title: ds.M(i18n.AllocCyclesRefused), Body: ds.M(i18n.FilterInvalid)}
	case l.Refusal != nil:
		p.Notice = RefusalMessage(*l.Refusal)
	default:
		p.Table = allocCycleTable(l)
	}
	return p
}

// allocCycleFilters are the list's company, its sender (the company's cost
// centers, once a company is chosen), the code and the kind.
func allocCycleFilters(l AllocCycleList) ds.FilterBar {
	bar := ds.FilterBar{Action: AllocationCyclesPath, Clear: AllocationCyclesPath}
	if l.Companies != nil {
		bar.Fields = append(bar.Fields, companyChoice("alloc-cycles-company", l.Companies))
	}
	if l.Senders != nil {
		bar.Fields = append(bar.Fields, ds.Field{Kind: ds.SelectField, ID: "alloc-cycles-sender", Name: FieldAllocSenderID, Label: ds.M(i18n.AllocSender),
			Options: append([]ds.Option{{Label: ds.M(i18n.AllocSenderAll)}}, options(l.Senders)...)})
	}
	return ds.FilterBar{Action: bar.Action, Clear: bar.Clear, Fields: append(bar.Fields,
		ds.Field{ID: "alloc-cycles-code", Name: FieldAllocCode, Label: ds.M(i18n.AllocCode), Value: l.Code, Code: true,
			Attrs: templ.Attributes{"translate": "no", "autocomplete": "off"}},
		ds.Field{Kind: ds.SelectField, ID: "alloc-cycles-kind", Name: FieldAllocKind, Label: ds.M(i18n.AllocKind), Options: allocKindOptions(l.Kind, true)})}
}

// allocKindOptions are the kinds to choose from, the chosen one selected;
// with all, the choice of every kind first.
func allocKindOptions(chosen string, all bool) []ds.Option {
	var out []ds.Option
	if all {
		out = append(out, ds.Option{Label: ds.M(i18n.AllocKindAll)})
	}
	return append(out,
		ds.Option{Value: "distribution", Label: ds.M(i18n.AllocKindDistribution), Selected: chosen == "distribution"},
		ds.Option{Value: "assessment", Label: ds.M(i18n.AllocKindAssessment), Selected: chosen == "assessment"})
}

// allocCycleTable is a page of cycles, each leading to its page.
func allocCycleTable(l AllocCycleList) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.AllocCyclesTitle),
		Columns: columns([]i18n.Key{i18n.AllocCode, i18n.AllocName, i18n.AllocCompany, i18n.AllocKind, i18n.AllocBasis, i18n.AllocSender,
			i18n.AllocReceiverCount}, i18n.AllocReceiverCount),
		Empty:      ds.Empty{Icon: "share", Title: ds.M(i18n.AllocCyclesEmpty), Body: ds.M(i18n.AllocCyclesEmptyHint)},
		Pagination: ds.Pagination{Next: l.More}}
	for _, r := range l.Rows {
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{code(r.Code), ds.Data(r.Name), ds.Data(r.Company), labelMsg(r.Kind),
			labelMsg(r.Basis), code(r.Sender), number(r.Receivers)}})
	}
	return t
}

// AllocCycleDocument is a cycle's page (ADR-0064 §5): its kind, its
// assessment account, each segment's senders, share basis and receivers
// with their shares as the API wrote them, and its runs, the latest first.
// Running it for a period is its primary action.
func AllocCycleDocument(s Shell, cp AllocCyclePage) templ.Component {
	return Screen(s, allocCycleDocumentPage(cp))
}

// allocCycleDocumentPage fills the document.
func allocCycleDocumentPage(cp AllocCyclePage) ds.DocumentPage {
	facts := []ds.Fact{{Label: ds.M(i18n.AllocCompany), Value: ds.Data(cp.Company)}, {Label: ds.M(i18n.AllocKind), Value: labelMsg(cp.Kind)}}
	if cp.Account != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.AllocAccount), Value: code(cp.Account)})
	}
	p := ds.DocumentPage{
		Header: ds.PageHeader{Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.AllocCyclesTitle), Href: AllocationCyclesPath}, {Label: ds.Raw(cp.Code)}},
			Title: ds.M(i18n.AllocCycleOne), Code: cp.Code, Sub: ds.Raw(cp.Name), Facts: ds.Facts{Items: facts}, Actions: allocCycleActions(cp)},
		Notice: allocCycleNotice(cp),
	}
	cards := make([]templ.Component, 0, len(cp.Segments)+1)
	for _, seg := range cp.Segments {
		cards = append(cards, ds.Card{Title: ds.M(i18n.AllocSegmentTitle, strconv.Itoa(int(seg.No))), Body: allocSegmentBody(seg)})
	}
	p.Body = ds.Group(append(cards, ds.Card{Title: ds.M(i18n.AllocRunsTitle), Body: allocCycleRuns(cp)})...)
	return p
}

// allocCycleActions are the page's buttons: the run, its primary action,
// for a person who may run cycles, and the audit trail.
func allocCycleActions(cp AllocCyclePage) templ.Component {
	var buttons []templ.Component
	if cp.Run != "" {
		buttons = append(buttons, ds.Button{Label: ds.M(i18n.AllocRunButton), Kind: ds.Primary, Icon: "flash", Href: cp.Run})
	}
	if cp.Audit != "" {
		buttons = append(buttons, ds.Button{Label: ds.M(i18n.AuditLink), Href: cp.Audit, Icon: "history"})
	}
	if len(buttons) == 0 {
		return nil
	}
	return ds.Group(buttons...)
}

// allocCycleNotice is what was just done: the cycle created, or a run
// that found nothing to post in its period.
func allocCycleNotice(cp AllocCyclePage) templ.Component {
	switch {
	case cp.Nothing != "":
		return ds.Message{Tone: ds.Warning, ID: "alloc-nothing", Title: ds.M(i18n.AllocNothingTitle), Body: ds.M(i18n.AllocNothing, cp.Nothing)}
	case cp.Done != "":
		return ds.Message{Tone: ds.Success, ID: "alloc-done", Title: ds.M(cp.Done)}
	}
	return nil
}

// allocSegmentBody is a segment: its senders, its share basis with its key
// figure or basis accounts, and its receivers with their shares.
func allocSegmentBody(seg AllocSegmentView) templ.Component {
	facts := []ds.Fact{{Label: ds.M(i18n.AllocSenders), Value: code(strings.Join(seg.Senders, ", "))},
		{Label: ds.M(i18n.AllocBasis), Value: labelMsg(seg.Basis)}}
	if seg.KeyFigure != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.AllocKeyFigure), Value: codeLink(seg.KeyFigure, seg.KeyPath)})
	}
	if len(seg.BasisAccounts) > 0 {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.AllocBasisAccounts), Value: code(strings.Join(seg.BasisAccounts, ", "))})
	}
	return ds.Group(ds.Facts{Rows: true, Items: facts}, allocReceiverTable(seg.Receivers))
}

// allocReceiverTable is the receivers with their shares: a percentage or
// an amount, the dash where the basis gives none.
func allocReceiverTable(receivers []AllocReceiverView) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.AllocReceivers), Density: "compact",
		Columns: columns([]i18n.Key{i18n.AllocReceiver, i18n.AllocPercentage, i18n.AllocAmount}, i18n.AllocPercentage, i18n.AllocAmount)}
	for _, r := range receivers {
		pct := codeOrNone("")
		if r.Percentage != "" {
			pct = ds.M(i18n.AllocPercent, r.Percentage)
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{codeLink(r.Center, r.Path), pct, optionalMoney(r.Amount)}})
	}
	return t
}

// allocCycleRuns are the cycle's runs a page at a time, the API's refusal
// in their place, with the way to every run of the cycle.
func allocCycleRuns(cp AllocCyclePage) templ.Component {
	if cp.RunsError != nil {
		return RefusalMessage(*cp.RunsError)
	}
	t := allocRunTable(cp.Runs, cp.RunsMore, false)
	return ds.Group(t, ds.Link{Label: ds.M(i18n.AllocRunsOfCycle), Href: cp.RunsAll})
}

// allocRunTable is a page of runs, each leading to its page; with cycle,
// each names its cycle.
func allocRunTable(runs []AllocRunRow, more string, cycle bool) ds.Table {
	labels := []i18n.Key{i18n.AllocPeriod, i18n.AllocPosting, i18n.AllocSender, i18n.AllocRunAmount, i18n.AllocEntry, i18n.AllocRunStatus}
	if cycle {
		labels = append([]i18n.Key{i18n.AllocCycleOne, i18n.AllocKind}, labels...)
	}
	t := ds.Table{Caption: ds.M(i18n.AllocRunsTitle), Columns: columns(labels, i18n.AllocRunAmount),
		Empty:      ds.Empty{Icon: "flash", Title: ds.M(i18n.AllocRunsEmpty), Body: ds.M(i18n.AllocRunsEmptyHint)},
		Pagination: ds.Pagination{Next: more}}
	for _, r := range runs {
		status := ds.Tag{Label: ds.M(i18n.AllocInForce), Tone: ds.Success}
		if r.Reversed {
			status = ds.Tag{Label: ds.M(i18n.AllocReversed), Tone: ds.Warning}
		}
		cells := []templ.Component{ds.M(i18n.AllocYearPeriod, strconv.Itoa(int(r.Year)), strconv.Itoa(int(r.Period))), ds.Date(r.Posting),
			code(r.Sender), money(r.Amount), codeLink(r.Entry, r.EntryPath), status}
		if cycle {
			cells = append([]templ.Component{ds.Group(code(r.Cycle), ds.Value(" "), ds.Data(r.CycleName)), labelMsg(r.Kind)}, cells...)
		}
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: cells})
	}
	return t
}
