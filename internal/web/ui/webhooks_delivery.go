package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// HookDeliveryDocument is a delivery's page (getWebhookDelivery;
// ADR-0041): the event it sends, its status and the outcome of its last
// attempt, and its redelivery first for a person who may.
func HookDeliveryDocument(s Shell, d HookDeliveryPage) templ.Component {
	return Screen(s, hookDeliveryPage(d))
}

// hookDeliveryPage fills the document.
func hookDeliveryPage(d HookDeliveryPage) ds.DocumentPage {
	facts := []ds.Fact{{Label: ds.M(i18n.HookEventType), Value: ds.Code(d.Type)}, {Label: ds.M(i18n.HookEventID), Value: ds.Code(d.Event)},
		{Label: ds.M(i18n.HookSubject), Value: ds.Code(d.Subject)}, {Label: ds.M(i18n.HookOccurred), Value: ds.DateTime(d.Occurred)},
		{Label: ds.M(i18n.HookAttempts), Value: number(d.Attempts)}, {Label: ds.M(i18n.HookLastStatus), Value: hookHTTP(d.LastStatus)}}
	if d.LastError != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.HookLastError), Value: ds.Data(d.LastError)})
	}
	facts = append(facts, ds.Fact{Label: ds.M(i18n.HookNextAttempt), Value: hookWhen(d.Next)},
		ds.Fact{Label: ds.M(i18n.HookDeliveredAt), Value: hookWhen(d.Delivered)}, ds.Fact{Label: ds.M(i18n.HookRecorded), Value: ds.DateTime(d.Created)},
		ds.Fact{Label: ds.M(i18n.HookUpdated), Value: ds.DateTime(d.Updated)})
	decisions := ds.Decisions{Label: ds.M(i18n.HookActionsTitle)}
	if a := d.Redeliver; a != nil {
		decisions.Forms = []ds.ActionForm{{ID: "hook-redeliver", Action: a.Action, CSRF: a.CSRF, Hidden: sentHidden(a.ETag, a.Key),
			Help: ds.M(i18n.HookRedeliverHint), Submit: ds.Button{Label: ds.M(i18n.HookRedeliverButton),
				Attrs: templ.Attributes{"id": "hook-redeliver-button"}}}}
	}
	return ds.DocumentPage{
		Header: ds.PageHeader{
			Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.HookTitle), Href: WebhooksPath}, {Label: ds.M(i18n.HookOne), Href: d.Subscription},
				{Label: ds.Raw(d.Type)}},
			Title: ds.M(i18n.HookDeliveryTitle), Sub: ds.Raw(d.Type), Status: hookStatus(d.Status), Facts: ds.Facts{Items: facts},
		},
		Notice: doneOrRefused("hook-done", d.Done, d.Refusal),
		Body:   decisions,
	}
}
