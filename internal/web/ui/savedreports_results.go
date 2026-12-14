package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// SavedRepAnswerPage is a report run on current data (runReport): the
// results as the API answered them, each measure as it wrote it (an
// amount with its currency, never summed across currencies here), the
// specification's assumptions and commentary, and the form that runs it
// again. Nothing of the run is kept.
func SavedRepAnswerPage(s Shell, a SavedRepAnswer) templ.Component {
	return Screen(s, savedRepAnswerDocument(a))
}

// savedRepAnswerDocument fills the document.
func savedRepAnswerDocument(a SavedRepAnswer) ds.DocumentPage {
	body := []templ.Component{}
	if a.Again != nil {
		body = append(body, ds.Decisions{Label: ds.M(i18n.SavedRepActions), Forms: []ds.ActionForm{SavedRepRunForm(*a.Again, i18n.SavedRepRunAgain)}})
	}
	body = append(body, savedRepAbout(a.Question, a.Assumptions, a.Commentary)...)
	body = append(body, savedRepResults(a.Results)...)
	return ds.DocumentPage{
		Header: ds.PageHeader{
			Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.SavedRepTitle), Href: SavedReportsPath}, {Label: ds.M(i18n.SavedRepOne), Href: SavedReportPath(a.ID)},
				{Label: ds.M(i18n.SavedRepAnswerTitle)}},
			Title: ds.M(i18n.SavedRepAnswerTitle),
			Facts: ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.SavedRepReportTitle), Value: ds.Data(a.Title)},
				{Label: ds.M(i18n.SavedRepRunThrough), Value: ds.Data(a.Through)}}},
		},
		Notice: ds.Message{ID: "savedrep-answered", Title: ds.M(i18n.SavedRepAnsweredTitle), Body: ds.M(i18n.SavedRepAnswered)},
		Body:   ds.Group(body...),
	}
}

// ReportRun is a kept run's page (getReportRun): its facts, the problem
// that failed it, and its results as the worker kept them, each with its
// CSV.
func ReportRun(s Shell, rp SavedRepRunPage) templ.Component {
	return Screen(s, savedRepRunDocument(rp))
}

// savedRepRunDocument fills the document.
func savedRepRunDocument(rp SavedRepRunPage) ds.DocumentPage {
	r := rp.Row
	var notice templ.Component
	if rp.FailCode != "" {
		notice = ds.Message{Tone: ds.Danger, ID: "savedrep-failed", Title: ds.M(i18n.SavedRepRunFailed, rp.FailCode), Body: ds.Data(rp.FailDetail)}
	}
	facts := []ds.Fact{{Label: ds.M(i18n.SavedRepRunReport), Value: codeLinkData(r.Report, r.ReportPath)}, {Label: ds.M(i18n.SavedRepRunAs), Value: party(r.RunAs)},
		{Label: ds.M(i18n.SavedRepRunCompanies), Value: savedRepCodes(r.Companies)}, {Label: ds.M(i18n.SavedRepRunThrough), Value: ds.Data(r.Through)},
		{Label: ds.M(i18n.SavedRepRunKept), Value: ds.DateTime(rp.Kept)}, {Label: ds.M(i18n.SavedRepRunHash), Value: code(rp.SHA256)}}
	body := []templ.Component{ds.Card{Title: ds.M(i18n.SavedRepFactsTitle), Body: ds.Facts{Rows: true, Items: facts}}}
	body = append(body, savedRepAbout("", rp.Assumptions, rp.Commentary)...)
	body = append(body, savedRepResults(rp.Results)...)
	return ds.DocumentPage{
		Header: ds.PageHeader{
			Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.SavedRepRunsTitle), Href: ReportRunsPath}, {Label: ds.M(i18n.SavedRepRunOne)}},
			Title:      ds.M(i18n.SavedRepRunOne), Status: savedRepStatusTag(r.Status, r.State),
			Facts: ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.SavedRepRunDay), Value: ds.Date(r.Day)}}},
		},
		Notice: notice,
		Body:   ds.Group(body...),
	}
}

// codeLinkData is another party's text linked to its page, or the text
// alone where the person has none.
func codeLinkData(text, path string) templ.Component {
	if path == "" {
		return ds.Data(text)
	}
	return ds.Link{Label: ds.Raw(text), Href: path}
}

// savedRepAbout are the cards of what a report answers: its question,
// its assumptions and its commentary as answered; none where it has none.
func savedRepAbout(question string, assumptions []string, commentary string) []templ.Component {
	var facts []ds.Fact
	if question != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.SavedRepQuestion), Value: ds.Data(question)})
	}
	for _, a := range assumptions {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.SavedRepAssumption), Value: ds.Data(a)})
	}
	if commentary != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.SavedRepCommentary), Value: ds.Data(commentary)})
	}
	if len(facts) == 0 {
		return nil
	}
	return []templ.Component{ds.Card{Title: ds.M(i18n.SavedRepAboutTitle), Body: ds.Facts{Rows: true, Items: facts}}}
}

// savedRepResults are the results, a card each.
func savedRepResults(results []SavedRepResult) []templ.Component {
	if len(results) == 0 {
		return []templ.Component{ds.Empty{Icon: "document-table", Title: ds.M(i18n.SavedRepNoResults)}}
	}
	out := make([]templ.Component, 0, len(results))
	for _, res := range results {
		out = append(out, savedRepResult(res))
	}
	return out
}

// savedRepResult is one result: its table of the first rows, what is not
// shown said under it, and its CSV.
func savedRepResult(res SavedRepResult) ds.Card {
	t := ds.Table{Caption: ds.M(i18n.SavedRepResultCaption, res.QueryID), Density: "compact",
		Empty: ds.Empty{Icon: "document-table", Title: ds.M(i18n.SavedRepNoRows)}}
	for _, c := range res.Columns {
		t.Columns = append(t.Columns, ds.Column{Label: ds.Raw(c.Label), Numeric: c.Measure})
	}
	for _, row := range res.Rows {
		cells := make([]templ.Component, 0, len(row))
		for _, c := range row {
			cells = append(cells, savedRepCell(c))
		}
		t.Rows = append(t.Rows, ds.Row{Cells: cells})
	}
	parts := []templ.Component{t}
	if len(res.Rows) < res.Total {
		parts = append(parts, ds.Note{Body: ds.M(i18n.SavedRepRowsShown, len(res.Rows), res.Total), Muted: true})
	}
	if res.Truncated {
		parts = append(parts, ds.Note{Body: ds.M(i18n.SavedRepTruncated), Muted: true})
	}
	if res.CSV != "" {
		parts = append(parts, ds.Group(journalLinks(journalLink{res.CSV, i18n.SavedRepCSVLink})...))
	}
	return ds.Card{Title: ds.Raw(res.Title), Aside: ds.Code(res.QueryID), Body: ds.Group(parts...)}
}

// savedRepCell is a cell as the API wrote it: a money measure with its
// currency, a quantity with its unit, any other measure as a figure, a
// dimension's value as data; the dash where it cannot be computed.
func savedRepCell(c SavedRepCell) templ.Component {
	switch {
	case c.Null:
		return none
	case !c.Measure:
		return ds.Data(c.Value)
	case c.Currency != "":
		return ds.Money(c.Value, c.Currency)
	case c.Unit != "":
		return ds.Group(ds.Number(c.Value), ds.Value(" "), ds.Code(c.Unit))
	}
	return ds.Number(c.Value)
}
