package ui

import (
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// WriteDownDocument is a write-down run on the document template
// (getNetRealizableValueRun): its company, key date and status, its
// totals and counts, who computed and posted it and its journal entries;
// its posting while computed; and its lines a page at a time, all of them
// or those written down or not (listNetRealizableValueRunLines). The
// page computes nothing.
func WriteDownDocument(s Shell, p WriteDownPage) templ.Component {
	return Screen(s, writeDownDocumentPage(p))
}

// writeDownDocumentPage fills the document.
func writeDownDocumentPage(p WriteDownPage) ds.DocumentPage {
	d := ds.DocumentPage{
		Header: runHeader(runHead{list: i18n.WriteDownTitle, href: WriteDownsPath, one: i18n.WriteDownOne, code: p.Company,
			status: writeDownStatus(p.Status), keyDate: i18n.NRVKeyDate, day: p.KeyDate, figure: i18n.WriteDownCarrying, value: p.Carrying,
			total: i18n.WriteDownAmount, sum: p.WriteDown}),
		Notice: doneOrRefused("write-down-done", p.Done, p.Refusal),
		Body: ds.Group(writeDownDecisions(p), ds.Card{Title: ds.M(i18n.WriteDownFactsTitle), Body: writeDownFacts(p)},
			ds.Card{Title: ds.M(i18n.WriteDownLinesTitle), Body: writeDownLines(p)}),
	}
	if p.Audit != "" {
		d.Header.Actions = ds.Button{Label: ds.M(i18n.AuditLink), Href: p.Audit, Icon: "history"}
	}
	return d
}

// runHead is a run page's header: its list, its title, its company and
// status, its key date, a figure and its total, shown large.
type runHead struct {
	list, one, keyDate, figure, total i18n.Key
	href, code                        string
	status                            ds.Tag
	day                               time.Time
	value, sum                        Money
}

// runHeader is a run page's header under its list in the breadcrumb.
func runHeader(h runHead) ds.PageHeader {
	return ds.PageHeader{Breadcrumb: ds.Breadcrumb{{Label: ds.M(h.list), Href: h.href}, {Label: ds.M(h.one)}}, Title: ds.M(h.one), Code: h.code,
		Status: h.status, Facts: ds.Facts{Items: []ds.Fact{{Label: ds.M(h.keyDate), Value: ds.Date(h.day)}, {Label: ds.M(h.figure), Value: money(h.value)},
			{Label: ds.M(h.total), Value: ds.Amount{Value: h.sum.Amount, Currency: h.sum.Currency, Large: true}}}}}
}

// writeDownDecisions are the run's posting, or why there is none.
func writeDownDecisions(p WriteDownPage) ds.Decisions {
	var forms []ds.ActionForm
	if p.Post != nil {
		forms = append(forms, runButton("write-down-post", *p.Post, i18n.WriteDownPostHelp, i18n.WriteDownPostButton))
	}
	return runDecisions(i18n.WriteDownActions, p.Why, forms)
}

// runDecisions are a run's decisions under their label, with why there
// are none where it says.
func runDecisions(label, why i18n.Key, forms []ds.ActionForm) ds.Decisions {
	d := ds.Decisions{Label: ds.M(label), Forms: forms}
	if why != "" {
		d.Note = ds.Note{Body: ds.M(why)}
	}
	return d
}

// runButton is a decision on a run that asks for nothing and cannot be
// undone; its button's id is the form's with "-button".
func runButton(id string, f RunDecision, help, submit i18n.Key) ds.ActionForm {
	return ds.ActionForm{ID: id, Action: f.Action, CSRF: f.CSRF, Hidden: sentHidden(f.ETag, f.Key), Help: ds.M(help),
		Submit: ds.Button{Label: ds.M(submit), Kind: ds.DangerKind, Attrs: templ.Attributes{"id": id + "-button"}}}
}

// writeDownFacts are the run's counts, who computed and posted it, its
// entries and the runs it replaced and was reversed by.
func writeDownFacts(p WriteDownPage) ds.Facts {
	f := ds.Facts{Rows: true, Items: []ds.Fact{
		{Label: ds.M(i18n.WriteDownLines), Value: number(p.Lines)},
		{Label: ds.M(i18n.WriteDownWrittenDown), Value: number(p.WrittenDown)},
		{Label: ds.M(i18n.WriteDownWithoutValue), Value: number(p.WithoutValue)},
		{Label: ds.M(i18n.WriteDownNegative), Value: number(p.Negative)},
		{Label: ds.M(i18n.WriteDownComputedBy), Value: principal(p.CreatedBy)},
		{Label: ds.M(i18n.WriteDownComputedAt), Value: ds.DateTime(p.CreatedAt)},
	}}
	if p.PostedAt != nil {
		f.Items = append(f.Items, ds.Fact{Label: ds.M(i18n.WriteDownPostedBy), Value: principal(p.PostedBy)},
			ds.Fact{Label: ds.M(i18n.WriteDownPostedAt), Value: ds.DateTime(*p.PostedAt)},
			ds.Fact{Label: ds.M(i18n.ValuationEntry), Value: writeDownEntry(p.Entry)})
	}
	if p.Reversal != nil {
		f.Items = append(f.Items, ds.Fact{Label: ds.M(i18n.WriteDownReversal), Value: writeDownEntry(p.Reversal)})
	}
	if p.Replaced != "" {
		f.Items = append(f.Items, ds.Fact{Label: ds.M(i18n.WriteDownReplaced), Value: ds.Link{Label: ds.M(i18n.WriteDownOpen), Href: p.Replaced}})
	}
	if p.ReversedBy != "" {
		f.Items = append(f.Items, ds.Fact{Label: ds.M(i18n.WriteDownReversedBy), Value: ds.Link{Label: ds.M(i18n.WriteDownOpen), Href: p.ReversedBy}})
	}
	return f
}

// writeDownLines are the run's lines under their tabs, a page at a time;
// the API's refusal in their place.
func writeDownLines(p WriteDownPage) templ.Component {
	tabs := statusTabs(i18n.WriteDownTabsLabel, p.Tabs)
	if p.LinesError != nil {
		return ds.Group(tabs, RefusalMessage(*p.LinesError))
	}
	t := ds.Table{Caption: ds.M(i18n.WriteDownLinesTitle),
		Columns: columns([]i18n.Key{i18n.WriteDownLine, i18n.ValuationMaterial, i18n.ValuationDescription, i18n.ValuationPlant, i18n.ValuationClassLabel,
			i18n.ValuationQuantity, i18n.WriteDownCarrying, i18n.WriteDownPrice, i18n.ValuationPer, i18n.NRVValue, i18n.WriteDownAmount},
			i18n.WriteDownLine, i18n.ValuationQuantity, i18n.WriteDownCarrying, i18n.WriteDownPrice, i18n.ValuationPer, i18n.NRVValue, i18n.WriteDownAmount),
		Empty:      ds.Empty{Icon: "money-calculator", Title: ds.M(i18n.WriteDownLinesNone)},
		Density:    "compact",
		Pagination: ds.Pagination{Next: p.More}}
	for _, l := range p.Rows {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{number(l.No), codeLink(l.Material, l.Valuation), ds.Data(l.Description), code(l.Plant),
			code(l.Class), ds.Money(l.Quantity, l.Unit), money(l.Carrying), optionalMoney(l.Price), number(l.PriceUnit), optionalMoney(l.Value),
			money(l.WriteDown)}})
	}
	return ds.Group(tabs, t)
}
