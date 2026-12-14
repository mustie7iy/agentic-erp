package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// hookReasons are why the dispatcher disabled a subscription, in words;
// a reason the API adds later is shown as it wrote it.
var hookReasons = map[string]i18n.Key{"failing": i18n.HookReasonFailing, "gone": i18n.HookReasonGone}

// HookDocument is a subscription's page on the document template
// (ADR-0041; Stripe's and GitHub's webhook endpoint pages): its endpoint,
// event types and status, its actions first, then its deliveries, newest
// first, filtered by status and the day they were recorded from.
func HookDocument(s Shell, h HookPage) templ.Component {
	return Screen(s, hookPage(h))
}

// hookPage fills the document.
func hookPage(h HookPage) ds.DocumentPage {
	p := ds.DocumentPage{
		Header: ds.PageHeader{
			Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.HookTitle), Href: WebhooksPath}, {Label: ds.Raw(h.Endpoint)}},
			Title:      ds.M(i18n.HookOne), Sub: hookSub(h.Description), Status: hookStatus(h.Status), Facts: hookFacts(h),
		},
		Notice: hookNotice(h),
		Body:   ds.Group(hookActions(h), ds.Card{Title: ds.M(i18n.HookEvents), Body: hookEventList(h.Events)}, hookDeliveries(h)),
	}
	var actions []templ.Component
	if h.Edit != "" {
		actions = append(actions, ds.Button{Label: ds.M(i18n.HookEditButton), Href: h.Edit, Icon: "edit"})
	}
	if h.Audit != "" {
		actions = append(actions, ds.Button{Label: ds.M(i18n.AuditLink), Href: h.Audit, Icon: "history"})
	}
	if len(actions) > 0 {
		p.Header.Actions = ds.Group(actions...)
	}
	return p
}

// hookSub is what a subscription is for as its page's subtitle, or the
// words for none.
func hookSub(d string) ds.Msg {
	if d == "" {
		return ds.M(i18n.HookNoDescription)
	}
	return ds.Raw(d)
}

// hookFacts are the subscription's key facts: its endpoint, why it was
// disabled, since when it fails, until when its previous key also signs,
// and when it was made and changed.
func hookFacts(h HookPage) ds.Facts {
	facts := []ds.Fact{{Label: ds.M(i18n.HookEndpoint), Value: ds.Code(h.Endpoint)}}
	if h.DisabledReason != "" {
		why := templ.Component(ds.Raw(h.DisabledReason))
		if k, ok := hookReasons[h.DisabledReason]; ok {
			why = ds.M(k)
		}
		facts = append(facts, ds.Fact{Label: ds.M(i18n.HookDisabledReason), Value: why})
	}
	if h.Failing != nil {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.HookFailingSince), Value: ds.DateTime(*h.Failing)})
	}
	if h.PreviousUntil != nil {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.HookPreviousUntil), Value: ds.DateTime(*h.PreviousUntil)})
	}
	return ds.Facts{Items: append(facts, ds.Fact{Label: ds.M(i18n.HookCreated), Value: ds.DateTime(h.Created)},
		ds.Fact{Label: ds.M(i18n.HookUpdated), Value: ds.DateTime(h.Updated)})}
}

// hookNotice is what was just done (a replay with how many deliveries it
// queued) and the API's refusal of what was asked.
func hookNotice(h HookPage) templ.Component {
	if h.Done == i18n.HookDoneReplayed {
		var notices []templ.Component
		notices = append(notices, ds.Message{Tone: ds.Success, ID: "hook-done", Title: ds.M(i18n.InvoiceDoneTitle), Body: ds.M(h.Done, h.Queued)})
		if h.Refusal != nil {
			notices = append(notices, RefusalMessage(*h.Refusal))
		}
		return ds.Group(notices...)
	}
	return doneOrRefused("hook-done", h.Done, h.Refusal)
}

// hookEventList is the event types a subscription names, as the API
// wrote them.
func hookEventList(events []string) templ.Component {
	items := make([]templ.Component, 0, len(events))
	for _, e := range events {
		items = append(items, ds.Code(e))
	}
	return ds.Group(items...)
}

// hookActions are the subscription's actions, or why there are none.
// Replaying, rotating the signing key and deleting cannot be undone, so
// they are the dangerous kind and say what follows.
func hookActions(h HookPage) ds.Decisions {
	d := ds.Decisions{Label: ds.M(i18n.HookActionsTitle)}
	if h.Why != "" {
		d.Note = ds.Note{Body: ds.M(h.Why)}
	}
	plain := func(id string, a *HookAction, label, help i18n.Key, kind string) {
		if a != nil {
			d.Forms = append(d.Forms, ds.ActionForm{ID: "hook-" + id, Action: a.Action, CSRF: a.CSRF, Hidden: sentHidden(a.ETag, a.Key),
				Help: ds.M(help), Submit: ds.Button{Label: ds.M(label), Kind: kind, Attrs: templ.Attributes{"id": "hook-" + id + "-button"}}})
		}
	}
	plain(HookPing, h.Ping, i18n.HookPingButton, i18n.HookPingHint, "")
	plain(HookPause, h.Pause, i18n.HookPauseButton, i18n.HookPauseHint, "")
	plain(HookResume, h.Resume, i18n.HookResumeButton, i18n.HookResumeHint, "")
	if a := h.Replay; a != nil {
		d.Forms = append(d.Forms, ds.ActionForm{ID: "hook-replay", Action: a.Action, CSRF: a.CSRF, Hidden: sentHidden(a.ETag, a.Key),
			Help: ds.M(i18n.HookReplayHint), Fields: []ds.Field{msgError(ds.Field{Kind: ds.DateField, ID: "hook-since", Name: FieldHookSince,
				Label: ds.M(i18n.HookReplaySince), Value: a.Since, Required: true}, a.SinceError)},
			Submit: ds.Button{Label: ds.M(i18n.HookReplayButton), Kind: ds.DangerKind, Attrs: templ.Attributes{"id": "hook-replay-button"}}})
	}
	plain(HookRotate, h.Rotate, i18n.HookRotateButton, i18n.HookRotateHint, ds.DangerKind)
	plain(HookDelete, h.Delete, i18n.HookDeleteButton, i18n.HookDeleteHint, ds.DangerKind)
	return d
}

// hookDeliveries are the subscription's deliveries with their filters
// (status, recorded from a day), or the API's refusal or the filter that
// is not one in their place.
func hookDeliveries(h HookPage) ds.Card {
	opts := []ds.Option{{Label: ds.M(i18n.HookDeliveriesAll)}}
	for _, s := range []string{"pending", "delivered", "dead", "dropped"} {
		opts = append(opts, ds.Option{Value: s, Label: ds.M(hookStatuses[s].key), Selected: s == h.DeliveryStatus})
	}
	path := WebhookPath(h.ID)
	bar := ds.FilterBar{Action: path, Clear: path, Fields: []ds.Field{
		{Kind: ds.SelectField, ID: "hook-delivery-status", Name: FieldStatus, Label: ds.M(i18n.HookStatus), Options: opts},
		{Kind: ds.DateField, ID: "hook-delivery-since", Name: FieldHookSince, Label: ds.M(i18n.HookRecordedFrom), Value: h.DeliverySince}}}
	var body templ.Component
	switch {
	case h.DeliveriesInvalid:
		body = ds.Message{Tone: ds.Danger, Title: ds.M(i18n.HookDeliveriesRefused), Body: ds.M(i18n.FilterInvalid)}
	case h.DeliveriesRefusal != nil:
		body = RefusalMessage(*h.DeliveriesRefusal)
	default:
		body = hookDeliveryTable(h)
	}
	return ds.Card{Title: ds.M(i18n.HookDeliveriesTitle), Body: ds.Group(bar, body)}
}

// hookDeliveryTable is a page of deliveries, each leading to its page.
func hookDeliveryTable(h HookPage) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.HookDeliveriesTitle), Density: "compact",
		Columns: columns([]i18n.Key{i18n.HookEventType, i18n.HookOccurred, i18n.HookStatus, i18n.HookAttempts, i18n.HookLastStatus,
			i18n.HookNextAttempt}, i18n.HookAttempts, i18n.HookLastStatus),
		Empty:      ds.Empty{Icon: "mail-inbox", Title: ds.M(i18n.HookDeliveriesEmpty), Body: ds.M(i18n.HookDeliveriesEmptyHint)},
		Pagination: ds.Pagination{Next: h.MoreDeliveries}}
	for _, d := range h.Deliveries {
		t.Rows = append(t.Rows, ds.Row{Href: d.Path, Cells: []templ.Component{ds.Code(d.Type), ds.DateTime(d.Occurred), hookStatus(d.Status),
			number(d.Attempts), hookHTTP(d.LastStatus), hookWhen(d.Next)}})
	}
	return t
}

// hookHTTP is the endpoint's HTTP status, the dash for none.
func hookHTTP(status int32) templ.Component {
	if status == 0 {
		return none
	}
	return number(status)
}
