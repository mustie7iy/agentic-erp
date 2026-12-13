package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// ExploreDrill is the documents behind a row of the explorer's answer
// (drillAnalyticsQuery, ADR-0044 As built T94b): the metric and the row
// by its value of each dimension, the row's figure as the API answers it,
// and a page of its documents; or what stands in their place.
type ExploreDrill struct {
	Back     string // the explorer with the same query
	Metric   string
	Row      []ExploreDimValue
	Invalid  bool
	Refusal  *Refusal
	Total    *Money
	Lineage  SpendLineage
	Answered bool // the API answered: its lineage and documents are shown
	Docs     []ExploreDoc
	More     string
}

// ExploreDimValue is a dimension of the row by its name and the row's
// value of it.
type ExploreDimValue struct{ Dim, Value string }

// ExploreDoc is a document behind the figure: its kind, its number linked
// to its page ("" where the workspace has none for its kind), its
// company's code and its part of the figure in the figure's currency.
type ExploreDoc struct {
	Kind    Label
	Number  string
	Path    string
	Company string
	Amount  Money
}

// ExploreDocuments is the documents' page: a list under the explorer in
// the breadcrumb, the metric and the row as facts.
func ExploreDocuments(s Shell, d ExploreDrill) templ.Component {
	return Screen(s, exploreDocumentsPage(d))
}

// exploreDocumentsPage fills the list.
func exploreDocumentsPage(d ExploreDrill) ds.ListPage {
	header := ds.PageHeader{Title: ds.M(i18n.ExploreDocumentsTitle), Sub: ds.M(i18n.ExploreDocumentsLead),
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.ExploreTitle), Href: d.Back}, {Label: ds.M(i18n.ExploreDocumentsTitle)}},
		Actions:    ds.Button{Label: ds.M(i18n.ExploreBack), Icon: "arrow-left", Href: d.Back}}
	facts := []ds.Fact{{Label: ds.M(i18n.ExploreMetric), Value: code(d.Metric)}}
	for _, v := range d.Row {
		facts = append(facts, ds.Fact{Label: ds.Raw(v.Dim), Value: exploreCell(v.Value)})
	}
	if d.Total != nil {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.ExploreFigure), Value: money(*d.Total)})
	}
	p := ds.ListPage{Header: header}
	switch {
	case d.Invalid:
		p.Notice = reportInvalid()
		return p
	case d.Refusal != nil:
		p.Notice = RefusalMessage(*d.Refusal)
	}
	if d.Answered {
		facts = append(facts, exploreFacts(d.Lineage)...)
		p.Table = exploreDocsTable(d)
	}
	p.Header.Facts = ds.Facts{Items: facts}
	return p
}

// exploreDocsTable is the page of documents in the API's order, each
// linked to its page where the workspace has one.
func exploreDocsTable(d ExploreDrill) ds.Table {
	t := reportTable(i18n.ExploreDocumentsTitle, i18n.ExploreDocumentsEmpty, d.More,
		columns([]i18n.Key{i18n.ExploreDocNumber, i18n.ExploreDocKind, i18n.ExploreCompany, i18n.ExploreDocAmount}, i18n.ExploreDocAmount)...)
	for _, doc := range d.Docs {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{code(doc.Number), labelMsg(doc.Kind), code(doc.Company), money(doc.Amount)},
			Href: doc.Path})
	}
	return t
}
