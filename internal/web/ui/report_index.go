package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// Reports is the reports' index (ADR-0052 §2, T73j): the reports the
// person may read, each house bank's reconciliation report, and a
// document's audit history by its id; for a person who may read none of
// them, what to do.
func Reports(s Shell, l ReportLinks) templ.Component {
	return Screen(s, reportsPage(l))
}

// reportsPage fills the dashboard: a card for each kind of report.
func reportsPage(l ReportLinks) ds.DashboardPage {
	p := ds.DashboardPage{Header: ds.PageHeader{Title: ds.M(i18n.ReportsTitle), Sub: ds.M(i18n.ReportsLead)}}
	if l.TrialBalance != "" {
		p.Cards = append(p.Cards, ds.Card{Span: 6, Body: ds.List{
			reportItem(l.TrialBalance, i18n.TrialBalanceTitle, i18n.ReportsTrialBalanceLead),
			reportItem(l.OpenItems, i18n.OpenItemsTitle, i18n.ReportsOpenItemsLead),
			reportItem(l.GRIR, i18n.GRIRReportTitle, i18n.ReportsGRIRLead),
			reportItem(l.LedgerRecon, i18n.LedgerReconTitle, i18n.ReportsLedgerReconLead),
		}})
	}
	if len(l.Banks) > 0 || l.BanksUnread {
		p.Cards = append(p.Cards, reportBanks(l))
	}
	if l.Audit {
		p.Cards = append(p.Cards, ds.Card{Title: ds.M(i18n.AuditTitle), Span: 12, Body: auditFilters("", ""), Foot: ds.M(i18n.AuditLead)})
	}
	if len(p.Cards) == 0 {
		p.Cards = append(p.Cards, ds.Card{Span: 12, Body: ds.Empty{Icon: "data-bar-vertical", Title: ds.M(i18n.ReportsNone)}})
	}
	return p
}

// reportItem is one report of the index: its link and what it shows.
func reportItem(path string, title, lead i18n.Key) ds.ListItem {
	return ds.ListItem{Title: ds.M(title), Sub: ds.M(lead), Href: path, End: ds.Glyph{Name: "chevron-right", Small: true, Flip: true}}
}

// reportBanks are the house banks, each with its statements and its
// reconciliation report; when they could not be listed, that.
func reportBanks(l ReportLinks) ds.Card {
	card := ds.Card{Title: ds.M(i18n.ReportsBanksTitle), Span: 6}
	if l.BanksUnread {
		card.Body = ds.Message{Tone: ds.Warning, Body: ds.M(i18n.ReportsBanksUnread)}
		return card
	}
	var list ds.List
	for _, b := range l.Banks {
		list = append(list, reportBank(b))
	}
	card.Body, card.Foot = list, ds.M(i18n.ReportsBanksLead)
	return card
}

// reportBank is one house bank: its code, masked account and currency,
// its company as the API names it, and its two links.
func reportBank(b HouseBank) ds.ListItem {
	title := []templ.Component{ds.Code(bankText(b)), ds.Value(" "), ds.Code(b.Currency)}
	if b.Inactive {
		title = append(title, ds.Value(" "), ds.Tag{Label: ds.M(i18n.BankInactive), Small: true})
	}
	return ds.ListItem{Title: ds.Group(title...), Sub: ds.Raw(b.Company), End: ds.Group(
		ds.Link{Label: ds.M(i18n.BankItsStatements), Href: b.Statements}, ds.Value(" "), ds.Link{Label: ds.M(i18n.BankItsReport), Href: b.Report})}
}

// auditFilters name the document whose audit history to show, by its id:
// a plain GET form.
func auditFilters(object string, err i18n.Key) ds.FilterBar {
	f := reportField("audit-object", FieldObject, i18n.AuditObject, i18n.AuditObjectHint, object, err)
	f.Code = true
	return ds.FilterBar{Action: AuditPath, Fields: []ds.Field{f}}
}

// Audit is a document's audit history (ADR-0052 §2, ADR-0011, T73j): who
// did what to it and when, newest first; without a document, the form
// that names one. The details are data.
func Audit(s Shell, ap AuditPage) templ.Component {
	return Screen(s, auditPage(ap))
}

// auditPage fills the list.
func auditPage(ap AuditPage) ds.ListPage {
	p := ds.ListPage{Header: reportHeader(i18n.AuditTitle, i18n.AuditLead), Filters: auditFilters(ap.Object, ap.ObjectError)}
	switch {
	case ap.Refusal != nil:
		p.Notice = RefusalMessage(*ap.Refusal)
	case ap.Object != "" && ap.ObjectError == "":
		p.Table = auditTable(ap)
		if len(ap.Rows) > 0 {
			p.Toolbar = reportDownload(ap.CSV)
		}
	}
	return p
}

// auditTable is a page of the document's events. The day alone, in UTC,
// as the history always showed it: no screen states a time's zone yet.
func auditTable(ap AuditPage) ds.Table {
	t := reportTable(i18n.AuditTitle, i18n.AuditEmpty, ap.More,
		reportCol(i18n.AuditAt), reportCol(i18n.AuditAction), reportCol(i18n.AuditActor), reportCol(i18n.AuditActorKind), reportCol(i18n.AuditOutcome),
		reportCol(i18n.AuditAddress), reportCol(i18n.AuditDetails))
	t.Empty = ds.Empty{Icon: "history", Title: ds.M(i18n.AuditEmpty)}
	for _, r := range ap.Rows {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{
			ds.Date(r.At.UTC()), ds.Code(r.Action), ds.Principal{Name: r.Actor.Text, Agent: r.Actor.Agent}, labelMsg(r.Kind),
			ds.Code(r.Outcome), reportCode(r.Address), auditDetails(r.Details),
		}})
	}
	return t
}

// auditDetails are an event's details, each by its name and its value as
// the API gives it, on the row's one line; the dash for an event without
// any.
func auditDetails(details []AuditDetail) templ.Component {
	if len(details) == 0 {
		return ds.Dash
	}
	var parts []templ.Component
	for i, d := range details {
		if i > 0 {
			parts = append(parts, ds.Value(" · "))
		}
		parts = append(parts, ds.Code(d.Name), ds.Value(" "), ds.Data(d.Value))
	}
	return ds.Group(parts...)
}
