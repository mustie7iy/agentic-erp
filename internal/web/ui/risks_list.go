package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// Risks is the risk register on the list template (ADR-0085): every risk
// of the tenant, the highest inherent score first (or residual, as the
// order chosen says), filtered by status, category and least score, each
// linked to its page.
func Risks(s Shell, l RiskList) templ.Component {
	return Screen(s, risksPage(l))
}

// risksPage fills the list: the new risk is the page's primary action
// for a person who may record one; a filter that is not valid or the
// API's refusal takes the table's place.
func risksPage(l RiskList) ds.ListPage {
	p := ds.ListPage{Filters: riskFilters(l.Filters), Header: ds.PageHeader{Title: ds.M(i18n.RiskTitle), Sub: ds.M(i18n.RiskLead)}}
	if l.New != "" {
		p.Header.Actions = ds.Button{Label: ds.M(i18n.RiskNew), Kind: ds.Primary, Icon: "add", Href: l.New}
	}
	switch {
	case l.Invalid:
		p.Notice = ds.Message{Tone: ds.Danger, Title: ds.M(i18n.RiskRefused), Body: ds.M(i18n.FilterInvalid)}
	case l.Refusal != nil:
		p.Notice = RefusalMessage(*l.Refusal)
	default:
		p.Table = riskTable(l.Rows)
		p.Table.Pagination = ds.Pagination{Next: l.More}
	}
	return p
}

// riskFilters are the register's filters, a plain GET form: the status,
// the category, the least inherent score and the order.
func riskFilters(f RiskFilters) ds.FilterBar {
	bar := ds.FilterBar{Action: RisksPath}
	if f != (RiskFilters{}) {
		bar.Clear = RisksPath
	}
	bar.Fields = []ds.Field{
		{Kind: ds.SelectField, ID: "risk-status", Name: FieldStatus, Label: ds.M(i18n.MasterStatus), Options: choices(i18n.RiskStatusAll, RiskStatuses, f.Status)},
		{ID: "risk-category", Name: FieldRiskCategory, Label: ds.M(i18n.RiskCategory), Value: f.Category, Attrs: templ.Attributes{"maxlength": "100"}},
		{Kind: ds.SelectField, ID: "risk-score-min", Name: FieldRiskScoreMin, Label: ds.M(i18n.RiskScoreMin), Options: riskScoreMins(f.ScoreMin)},
		{Kind: ds.SelectField, ID: "risk-order", Name: FieldRiskOrder, Label: ds.M(i18n.RiskOrder), Options: choices(i18n.RiskOrderInherent, RiskOrders, f.Order)},
	}
	return bar
}

// riskScoreThresholds are the least scores the filter offers: the
// products a five-by-five matrix reaches at its bands' edges.
var riskScoreThresholds = []string{"4", "8", "12", "16", "20"}

// riskScoreMins are the least scores to choose from after every score.
func riskScoreMins(chosen string) []ds.Option {
	out := []ds.Option{{Value: "", Label: ds.M(i18n.RiskScoreAny)}}
	for _, v := range riskScoreThresholds {
		out = append(out, ds.Option{Value: v, Label: ds.M(i18n.RiskScoreAtLeast, v), Selected: v == chosen})
	}
	return out
}

// riskTable is a page of the register.
func riskTable(rows []RiskRow) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.RiskListLabel),
		Columns: columns([]i18n.Key{i18n.RiskTitleField, i18n.RiskCategory, i18n.RiskOwner, i18n.RiskInherent, i18n.RiskResidual, i18n.RiskControls,
			i18n.MasterStatus}, i18n.RiskInherent, i18n.RiskResidual, i18n.RiskControls),
		Empty: ds.Empty{Icon: "warning", Title: ds.M(i18n.RiskEmpty), Body: ds.M(i18n.RiskEmptyBody)},
	}
	for _, r := range rows {
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{ds.Data(r.Title), ds.Data(r.Category), party(r.Owner),
			riskScore(&r.Inherent), riskScore(r.Residual), ds.Count(r.Controls), riskStatus(r.Status)}})
	}
	return t
}

// riskScore is a rating's score with its likelihood and impact, or the
// dash where there is none.
func riskScore(s *RiskScore) templ.Component {
	if s == nil {
		return none
	}
	return ds.M(i18n.RiskScoreOf, s.Score, s.Likelihood, s.Impact)
}

// riskStatus is a risk's status: open as a warning (it is still to be
// managed), closed and any other as it is.
func riskStatus(l Label) ds.Tag {
	if l.Key == i18n.RiskStatusOpen {
		return labelTag(l, ds.Warning)
	}
	return labelTag(l, ds.Neutral)
}
