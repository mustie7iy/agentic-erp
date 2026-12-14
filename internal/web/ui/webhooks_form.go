package ui

import (
	"strconv"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// hookEventsID is the id of the form's event types, which the error
// summary links to.
const hookEventsID = "hook-events"

// HookFormPage is a subscription's form (createWebhookSubscription, or
// updateWebhookSubscription for a change; ADR-0041): its HTTPS endpoint,
// what it is for, and the event types it receives, by context, each
// context's every type at once or one by one. A change leaves the
// endpoint as it is unless another is typed: the page never shows its
// query, which may carry the endpoint's own key. A person who may not
// make or change subscriptions gets the page saying so in place of the
// form.
func HookFormPage(s Shell, f HookForm) templ.Component {
	return Screen(s, hookFormPage(f))
}

// hookFormPage fills the page, under the subscriptions in the
// breadcrumb.
func hookFormPage(f HookForm) templ.Component {
	title, lead, submit := i18n.HookNewTitle, i18n.HookNewLead, i18n.HookCreate
	if f.Change {
		title, lead, submit = i18n.HookEditTitle, i18n.HookEditLead, i18n.HookSave
	}
	header := ds.PageHeader{Title: ds.M(title), Sub: ds.M(lead),
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.HookTitle), Href: WebhooksPath}, {Label: ds.M(title)}}}
	if f.Barred {
		return barredPage(header, i18n.HookBarredTitle, i18n.HookBarred)
	}
	hidden := []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}}
	if f.Change {
		hidden = sentHidden(f.ETag, f.Key)
	}
	fields, wrong := saidWrong(f.Values, f.Errors, hookFields(f))
	form := ds.Form{ID: "hook-form", Action: f.Action, CSRF: f.CSRF, Hidden: hidden,
		Sections: []ds.Section{{Title: ds.M(i18n.HookEndpointTitle), Fields: fields}},
		Body:     hookEventChoices(f), Actions: formActions(submit, "hook-save", i18n.HookBack, f.Back)}
	if why, bad := f.Errors[FieldHookEvent]; bad {
		wrong = append(wrong, ds.Link{Label: hookSaid(why), Href: "#" + hookEventsID})
	}
	if len(wrong) > 0 {
		form.Errors = &ds.Message{ID: "hook-errors", Title: ds.M(i18n.HookFormErrors), Items: wrong}
	}
	return ds.FormPage{Header: header, Notice: orderEntryNotice(false, f.Refusal), Form: form}
}

// hookFields are the endpoint and what it is for; a change's endpoint is
// typed only to replace it.
func hookFields(f HookForm) []ds.Field {
	url := ds.Field{ID: "hook-url", Name: FieldHookURL, Label: ds.M(i18n.HookEndpoint), Help: ds.M(i18n.HookURLHelp), Wide: true, Code: true,
		Required: true, Attrs: templ.Attributes{"autocomplete": "off", "inputmode": "url", "maxlength": "2048", "translate": "no"}}
	if f.Change {
		url.Required, url.Optional, url.Help = false, true, ds.M(i18n.HookURLKeep, f.Current)
	}
	return []ds.Field{url, {ID: "hook-description", Name: FieldHookDescription, Label: ds.M(i18n.HookDescription), Optional: true, Wide: true,
		Attrs: templ.Attributes{"maxlength": "200"}}}
}

// hookSaid is what the form says of its event types: its own words, or
// the API's code where the catalog explains none.
func hookSaid(why FormSaid) ds.Msg {
	if why.Key == "" {
		return ds.M(i18n.HookEventsRefused, why.Code)
	}
	return ds.M(why.Key)
}

// hookEventChoices are the event types by context, each a fold opened
// where one of its types is chosen: the context's every type, then each
// type by its name within the context; then those chosen that the form
// does not offer, kept as they are. What is wrong with the choice is said
// above them.
func hookEventChoices(f HookForm) ds.Region {
	var folds ds.Accordion
	for _, g := range f.Groups {
		open := g.All
		boxes := []templ.Component{ds.Note{Body: ds.M(i18n.HookEventsFoldHelp), Muted: true},
			ds.Check{ID: "hook-ev-" + g.Context, Name: FieldHookEvent, Value: g.Context + ".*",
				Label: ds.M(i18n.HookEventsEvery, g.Context), Checked: g.All}}
		for i, c := range g.Types {
			open = open || c.Chosen
			boxes = append(boxes, ds.Check{ID: "hook-ev-" + g.Context + "-" + strconv.Itoa(i), Name: FieldHookEvent, Value: c.Type,
				Label: ds.Code(hookShortType(g.Context, c.Type)), Checked: c.Chosen})
		}
		folds = append(folds, ds.Fold{Summary: ds.M(i18n.HookEventsFold, g.Context, len(g.Types)), Body: hookStack(boxes), Open: open})
	}
	if len(f.Others) > 0 {
		boxes := []templ.Component{ds.Note{Body: ds.M(i18n.HookEventsOtherHelp), Muted: true}}
		for i, o := range f.Others {
			boxes = append(boxes, ds.Check{ID: "hook-ev-other-" + strconv.Itoa(i), Name: FieldHookEvent, Value: o, Label: ds.Code(o), Checked: true})
		}
		folds = append(folds, ds.Fold{Summary: ds.M(i18n.HookEventsOther), Body: hookStack(boxes), Open: true})
	}
	parts := []templ.Component{ds.Note{Body: ds.M(i18n.HookEventsHelp)}}
	if why, bad := f.Errors[FieldHookEvent]; bad {
		parts = append(parts, ds.Message{Tone: ds.Danger, ID: "hook-events-error", Title: hookSaid(why)})
	}
	return ds.Region{ID: hookEventsID, Stack: true, Body: ds.Group(append(parts, folds)...)}
}

// hookShortType is an event type without its context's prefix, as a
// fold of that context lists it.
func hookShortType(context, eventType string) string {
	prefix := "com.example.erp." + context + "."
	if len(eventType) > len(prefix) && eventType[:len(prefix)] == prefix {
		return eventType[len(prefix):]
	}
	return eventType
}

// hookStack are a fold's check boxes one under another, apart enough to
// be touched one by one (WCAG 2.2 target size).
func hookStack(boxes []templ.Component) ds.Region {
	return ds.Region{Stack: true, Body: ds.Group(boxes...)}
}
