package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// ProfitCtrSegmentDocument is a segment on the document template (IFRS 8
// operating segment): its code and name, its description, and its profit
// centers a page at a time, each leading to its page.
func ProfitCtrSegmentDocument(s Shell, sp ProfitCtrSegmentPage) templ.Component {
	return Screen(s, profitCtrSegmentDocument(sp))
}

// profitCtrSegmentDocument fills the document.
func profitCtrSegmentDocument(sp ProfitCtrSegmentPage) ds.DocumentPage {
	h := ds.PageHeader{Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.ProfitCtrSegmentsTitle), Href: SegmentsPath}, {Label: ds.Raw(sp.Code)}},
		Title: ds.M(i18n.ProfitCtrSegmentOne), Code: sp.Code, Sub: ds.Raw(sp.Name),
		Facts: ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.ProfitCtrDescription), Value: profitCtrText(sp.Description)}}}}
	var actions []templ.Component
	if sp.Edit != "" {
		actions = append(actions, ds.Button{Label: ds.M(i18n.ProfitCtrEditTexts), Href: sp.Edit, Icon: "edit"})
	}
	if sp.Audit != "" {
		actions = append(actions, ds.Button{Label: ds.M(i18n.AuditLink), Href: sp.Audit, Icon: "history"})
	}
	if len(actions) > 0 {
		h.Actions = ds.Group(actions...)
	}
	var body templ.Component
	if sp.RowsError != nil {
		body = RefusalMessage(*sp.RowsError)
	} else {
		body = ds.Group(profitCtrTable(sp.Rows, sp.More, false), ds.Link{Label: ds.M(i18n.ProfitCtrSegmentCentersAll), Href: sp.Centers, Standalone: true})
	}
	var notice templ.Component
	if sp.Done != "" {
		notice = ds.Message{Tone: ds.Success, ID: "segment-done", Title: ds.M(i18n.InvoiceDoneTitle), Body: ds.M(sp.Done)}
	}
	return ds.DocumentPage{Header: h, Notice: notice, Body: ds.Card{Title: ds.M(i18n.ProfitCtrSegmentCentersTitle), Body: body}}
}
