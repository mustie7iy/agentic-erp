package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// ConsolidationDifferences is a run's intercompany matching on the
// document template (ADR-0085): the run's header, the acceptance of the
// difference chosen, the API's totals by status, and a page of the
// differences by status, each pair's two sides beside each other.
func ConsolidationDifferences(s Shell, dp ConsolDifferencesPage) templ.Component {
	return Screen(s, consolDifferencesDocument(dp))
}

// consolDifferencesDocument fills the document.
func consolDifferencesDocument(dp ConsolDifferencesPage) ds.DocumentPage {
	var notices, body []templ.Component
	if dp.Done != "" {
		notices = append(notices, ds.Message{Tone: ds.Success, Title: ds.M(i18n.InvoiceDoneTitle), Body: ds.M(dp.Done)})
	}
	if dp.Refusal != nil {
		notices = append(notices, RefusalMessage(*dp.Refusal))
	}
	if dp.Accept != nil {
		body = append(body, consolAcceptCard(*dp.Accept))
	}
	list := ds.Card{Title: ds.M(i18n.ConsolTabDifferences)}
	tabs := statusTabs(i18n.ConsolDiffStatusNav, dp.Tabs)
	if dp.ListError != nil {
		list.Body = ds.Group(tabs, RefusalMessage(*dp.ListError))
	} else {
		list.Body = ds.Group(tabs, consolDifferencesTable(dp))
		if len(dp.Totals) > 0 {
			body = append(body, consolDifferenceTotals(dp.Totals))
		}
	}
	body = append(body, list)
	return ds.DocumentPage{Header: consolRunHeader(dp.Header), Notice: ds.Group(notices...), Body: ds.Group(body...)}
}

// consolDiffTone is the tone of a difference's status; the word says it.
func consolDiffTone(l Label) string {
	switch l.Key {
	case i18n.ConsolDiffMatched, i18n.ConsolDiffWithin, i18n.ConsolDiffAccepted:
		return ds.Success
	case i18n.ConsolDiffOpen:
		return ds.Warning
	default:
		return ds.Neutral
	}
}

// consolDifferencesTable is a page of differences: the elimination, the
// pair, each side's amount, their difference and the tolerance, the
// status, who accepted it and why, and the way to accept an open one.
func consolDifferencesTable(dp ConsolDifferencesPage) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.ConsolTabDifferences),
		Columns: []ds.Column{{Label: ds.M(i18n.ConsolElimination)}, {Label: ds.M(i18n.ConsolCompany)}, {Label: ds.M(i18n.ConsolPartner)},
			{Label: ds.M(i18n.ConsolDiffAmount), Numeric: true}, {Label: ds.M(i18n.ConsolDiffPartnerAmount), Numeric: true},
			{Label: ds.M(i18n.ConsolDiffDifference), Numeric: true}, {Label: ds.M(i18n.ConsolDiffTolerance), Numeric: true},
			{Label: ds.M(i18n.ConsolStatus)}, {Label: ds.M(i18n.ConsolDiffAcceptedBy)}, {Label: ds.M(i18n.ConsolDiffReason)},
			{Label: ds.M(i18n.ConsolDiffDecision), Hidden: true}},
		Empty:      ds.Empty{Icon: "checkmark-circle", Title: ds.M(i18n.ConsolDiffNone)},
		Pagination: ds.Pagination{Next: dp.More},
	}
	for _, d := range dp.Rows {
		by, reason, accept := templ.Component(none), templ.Component(none), templ.Component(nil)
		if d.AcceptedBy != "" {
			by = party(d.AcceptedBy)
			if d.AcceptedAt != nil {
				by = ds.Group(by, ds.Value(" "), ds.Date(d.AcceptedAt.UTC()))
			}
		}
		if d.Reason != "" {
			reason = ds.Data(d.Reason)
		}
		if d.Accept != "" {
			accept = ds.Link{Label: ds.M(i18n.ConsolDiffAccept), Href: d.Accept}
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{ds.Data(d.Elimination), named(d.Company, d.CompanyName), ds.Data(d.Partner),
			money(d.Amount), optionalMoney(d.PartnerAmount), optionalMoney(d.Difference), optionalMoney(d.Tolerance),
			labelTag(d.Status, consolDiffTone(d.Status)), by, reason, accept}})
	}
	return t
}

// consolDifferenceTotals are the differences by status as the API totals
// them over the filter.
func consolDifferenceTotals(totals []ConsolDifferenceTotal) ds.Card {
	t := ds.Table{
		Caption: ds.M(i18n.ConsolDiffTotals),
		Columns: []ds.Column{{Label: ds.M(i18n.ConsolStatus)}, {Label: ds.M(i18n.ConsolDiffCount), Numeric: true},
			{Label: ds.M(i18n.ConsolDiffAmount), Numeric: true}, {Label: ds.M(i18n.ConsolDiffPartnerAmount), Numeric: true},
			{Label: ds.M(i18n.ConsolDiffDifference), Numeric: true}},
		Density: "compact",
	}
	for _, tt := range totals {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{labelTag(tt.Status, consolDiffTone(tt.Status)), number(tt.Count), money(tt.Amount),
			optionalMoney(tt.PartnerAmount), optionalMoney(tt.Difference)}})
	}
	return ds.Card{Title: ds.M(i18n.ConsolDiffTotals), Body: t}
}

// consolAcceptCard accepts an open difference: its two sides beside each
// other with their difference and the tolerance, then a real form posting
// the CSRF token, the difference's ETag as If-Match and its own
// idempotency key with the required reason, which confirms it. Its
// button is the page's primary action.
func consolAcceptCard(f ConsolAcceptForm) ds.Card {
	d := f.Difference
	facts := ds.Facts{Items: []ds.Fact{
		{Label: ds.M(i18n.ConsolElimination), Value: ds.Data(d.Elimination)},
		{Label: ds.M(i18n.ConsolDiffSide, d.Company), Value: money(d.Amount)},
		{Label: ds.M(i18n.ConsolDiffPartnerSide, d.Partner), Value: optionalMoney(d.PartnerAmount)},
		{Label: ds.M(i18n.ConsolDiffDifference), Value: optionalMoney(d.Difference)},
		{Label: ds.M(i18n.ConsolDiffTolerance), Value: optionalMoney(d.Tolerance)},
	}}
	form := ds.ActionForm{ID: "accept-difference", Action: f.Action, CSRF: f.CSRF, Help: ds.M(i18n.ConsolAcceptLead), Hidden: append(sentHidden(f.ETag, f.Key), ds.Hidden{Name: FieldDifference, Value: f.ID}),
		Fields: []ds.Field{msgError(ds.Field{Kind: ds.TextAreaField, ID: "accept-text", Name: FieldComment, Label: ds.M(i18n.ConsolAcceptReason),
			Help: ds.M(i18n.ActionReasonHint), Value: f.Text, Required: true}, f.TextError)},
		Submit: ds.Button{Label: ds.M(i18n.ConsolAcceptButton), Kind: ds.Primary, Submit: true, Attrs: templ.Attributes{"id": "accept-button"}}}
	return ds.Card{Title: ds.M(i18n.ConsolAcceptTitle), Body: ds.Group(facts, form),
		Foot: ds.Link{Label: ds.M(i18n.ConsolAcceptCancel), Href: f.Cancel, Standalone: true}}
}
