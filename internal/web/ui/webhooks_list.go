package ui

import (
	"strconv"
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// hookStatuses are a subscription's and a delivery's statuses in their
// words and tones; a status the API adds later is shown as it wrote it.
var hookStatuses = map[string]struct {
	key  i18n.Key
	tone string
}{
	"active": {i18n.HookStatusActive, ds.Success}, "paused": {i18n.HookStatusPaused, ds.Warning},
	"disabled": {i18n.HookStatusDisabled, ds.Danger}, "deleted": {i18n.HookStatusDeleted, ds.Neutral},
	"pending": {i18n.HookStatusPending, ds.Info}, "delivered": {i18n.HookStatusDelivered, ds.Success},
	"dead": {i18n.HookStatusDead, ds.Danger}, "dropped": {i18n.HookStatusDropped, ds.Neutral},
}

// hookStatus is a status as a tag, in its word.
func hookStatus(status string) ds.Tag {
	if s, ok := hookStatuses[status]; ok {
		return ds.Tag{Label: ds.M(s.key), Tone: s.tone}
	}
	return ds.Tag{Label: ds.Raw(status)}
}

// hookWhen is an instant the API may leave out, the dash for none.
func hookWhen(at *time.Time) templ.Component {
	if at == nil {
		return none
	}
	return ds.DateTime(*at)
}

// hookCount is a count as it is written.
func hookCount(n int) ds.Msg { return ds.Raw(strconv.Itoa(n)) }

// HookListPage is the webhook subscriptions' list
// (listWebhookSubscriptions; ADR-0041): those not deleted first, newest
// first, each with its endpoint (the query left out), what it is for,
// how many event types it names, its status and since when it fails.
func HookListPage(s Shell, l HookList) templ.Component {
	return Screen(s, hookListPage(l))
}

// hookListPage fills the list: a new subscription is its primary action;
// the API's refusal takes the table's place.
func hookListPage(l HookList) ds.ListPage {
	header := ds.PageHeader{Title: ds.M(i18n.HookTitle), Sub: ds.M(i18n.HookLead), Tabs: statusTabs(i18n.HookTabs, l.Tabs)}
	if l.New != "" {
		header.Actions = ds.Button{Label: ds.M(i18n.HookNew), Kind: ds.Primary, Icon: "add", Href: l.New}
	}
	p := ds.ListPage{Header: header}
	if l.Refusal != nil {
		p.Notice = RefusalMessage(*l.Refusal)
		return p
	}
	t := ds.Table{Caption: ds.M(i18n.HookCaption),
		Columns: columns([]i18n.Key{i18n.HookDescription, i18n.HookEndpoint, i18n.HookEvents, i18n.HookStatus, i18n.HookFailingSince,
			i18n.HookCreated}, i18n.HookEvents),
		Empty:      ds.Empty{Icon: "plug-connected", Title: ds.M(i18n.HookEmpty), Body: ds.M(i18n.HookEmptyHint)},
		Pagination: ds.Pagination{Next: l.More}}
	for _, r := range l.Rows {
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{hookDescription(r.Description), ds.Code(r.Endpoint),
			hookCount(r.Events), hookStatus(r.Status), hookWhen(r.Failing), ds.DateTime(r.Created)}})
	}
	p.Table = t
	return p
}

// hookDescription is what a subscription is for, as its maker wrote it,
// or the words for none.
func hookDescription(d string) templ.Component {
	if d == "" {
		return ds.M(i18n.HookNoDescription)
	}
	return ds.Data(d)
}
