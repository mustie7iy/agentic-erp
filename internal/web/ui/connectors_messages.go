package ui

import (
	"net/url"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// ConnMessages is the integration messages' list on the list template
// (ADR-0082 As built S2q, S2r, S2s; ADR-0085): the messages exchanged
// with the tenant's warehouse, transport and trade compliance systems, a
// tab each, newest first, filtered by connector, direction, status, and
// by the outbound delivery or the purchase order the address names, each
// linked to its connector and its document. The failed ones are the
// administrator's worklist: their problem's code is in the row.
func ConnMessages(s Shell, l ConnMsgList) templ.Component {
	return Screen(s, connMsgPage(l))
}

// connMsgPage fills the list: a filter that is not valid or the API's
// refusal takes the table's place.
func connMsgPage(l ConnMsgList) ds.ListPage {
	p := ds.ListPage{Filters: connMsgFilters(l),
		Header: ds.PageHeader{Title: ds.M(i18n.ConnMsgTitle), Sub: ds.M(i18n.ConnMsgLead), Tabs: statusTabs(i18n.ConnMsgTabs, l.Tabs)}}
	switch {
	case l.Invalid:
		p.Notice = ds.Message{Tone: ds.Danger, Title: ds.M(i18n.ConnMsgRefused), Body: ds.M(i18n.FilterInvalid)}
	case l.Refusal != nil:
		p.Notice = RefusalMessage(*l.Refusal)
	default:
		p.Table = connMsgTable(l)
	}
	return p
}

// connMsgFilters are the list's filters, a plain GET form keeping the
// kind's tab and the document the address names: the kind's connectors
// (not offered when they could not be listed), the direction and the
// status.
func connMsgFilters(l ConnMsgList) ds.FilterBar {
	f := l.Filters
	bar := ds.FilterBar{Action: IntegrationMessagesPath, Hidden: []ds.Hidden{{Name: FieldConnKind, Value: l.Kind}}}
	if f.Delivery != "" {
		bar.Hidden = append(bar.Hidden, ds.Hidden{Name: FieldConnDelivery, Value: f.Delivery})
	}
	if f.Order != "" {
		bar.Hidden = append(bar.Hidden, ds.Hidden{Name: FieldConnOrder, Value: f.Order})
	}
	if f != (ConnMsgFilters{}) {
		bar.Clear = ConnMessagesFor(url.Values{FieldConnKind: {l.Kind}})
	}
	if len(l.Connectors) > 0 {
		bar.Fields = append(bar.Fields, ds.Field{Kind: ds.SelectField, ID: "conn-msg-connector", Name: FieldConnConnector, Label: ds.M(i18n.ConnMsgConnector),
			Options: append([]ds.Option{{Value: "", Label: ds.M(i18n.ConnMsgConnectorAll)}}, options(l.Connectors)...)})
	}
	bar.Fields = append(bar.Fields,
		ds.Field{Kind: ds.SelectField, ID: "conn-msg-direction", Name: FieldConnDirection, Label: ds.M(i18n.ConnMsgDirection),
			Options: labelOptions(i18n.ConnMsgDirectionAll, l.Directions)},
		ds.Field{Kind: ds.SelectField, ID: "conn-msg-status", Name: FieldStatus, Label: ds.M(i18n.ConnStatus),
			Options: labelOptions(i18n.ConnMsgStatusAll, l.Statuses)})
	return bar
}

// connMsgTable is a page of messages.
func connMsgTable(l ConnMsgList) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.ConnMsgListLabel),
		Columns: columns([]i18n.Key{i18n.ConnMsgAt, i18n.ConnMsgConnector, i18n.ConnMsgDirection, i18n.ConnMsgKind, i18n.ConnMsgDocument,
			i18n.ConnMsgCompany, i18n.ConnMsgPlant, i18n.ConnStatus, i18n.ConnMsgAttempts, i18n.ConnMsgNext, i18n.ConnMsgProblem,
			i18n.ConnMsgMaterial}, i18n.ConnMsgAttempts),
		Empty:      ds.Empty{Icon: "mail-inbox", Title: ds.M(i18n.ConnMsgEmpty), Body: ds.M(i18n.ConnMsgEmptyBody)},
		Pagination: ds.Pagination{Next: l.More}}
	for _, r := range l.Rows {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{ds.DateTime(r.At.UTC()), codeLinkData(r.Connector, r.ConnectorPath),
			labelMsg(r.Direction), labelMsg(r.Kind), codeLink(r.Document, r.DocumentPath), code(r.Company), code(r.Plant),
			connMsgStatus(r.Status, r.State), number(r.Attempts), connMsgNext(r), connMsgProblem(r), codeLink(r.Material, r.MaterialPath)}})
	}
	return t
}

// connMsgNext is when a pending message is next sent, the dash for any
// other.
func connMsgNext(r ConnMsgRow) templ.Component {
	if r.Next == nil {
		return none
	}
	return ds.DateTime(r.Next.UTC())
}

// connMsgProblem is the problem that stopped the message, its code with
// the API's detail as data (the warehouse system's own words among it),
// the dash without one.
func connMsgProblem(r ConnMsgRow) templ.Component {
	if r.Problem == "" {
		return none
	}
	if r.Detail == "" {
		return ds.Code(r.Problem)
	}
	return ds.Group(ds.Code(r.Problem), ds.Excerpt(r.Detail))
}

// connMsgStatus is a message's status in its words: sent, posted or
// recorded is done, pending waits, failed and refused need someone.
func connMsgStatus(l Label, state string) ds.Tag {
	tone := map[string]string{"sent": ds.Success, "posted": ds.Success, "recorded": ds.Success, "pending": ds.Info, "failed": ds.Danger,
		"refused": ds.Danger}[state]
	if tone == "" {
		tone = ds.Neutral
	}
	return labelTag(l, tone)
}
