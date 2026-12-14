package ui

import (
	"strings"
	"testing"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// hookComponents are the lane webhooks's screens and their parts, with the
// variants their branches need: components() takes them in, so
// TestComponentsRender runs every write's error path.
func hookComponents() map[string]templ.Component {
	r := refusal()
	act := func(verb string) *HookAction {
		return &HookAction{Action: WebhookPath("1") + "/" + verb, CSRF: "c", ETag: `"1"`, Key: "k"}
	}
	full := hookPageFixture()
	full.Ping, full.Pause, full.Replay, full.Rotate, full.Delete = act(HookPing), act(HookPause), act(HookReplay), act(HookRotate), act(HookDelete)
	full.Replay.Since, full.Replay.SinceError = "2026-10-01", i18n.HookSinceInvalid
	paused := hookPageFixture()
	paused.Resume, paused.Status, paused.DisabledReason, paused.Done, paused.Queued = act(HookResume), "disabled", "failing", i18n.HookDoneReplayed, "3"
	paused.Refusal = &r
	odd := HookPage{ID: "1", Endpoint: "https://x", Status: "archived", DisabledReason: "unplugged", Why: i18n.HookInactive, DeliveriesInvalid: true}
	return map[string]templ.Component{
		"HookListPage":           HookListPage(signedIn(), hookListFixture()),
		"hook list empty":        hookListPage(HookList{Tabs: hookListFixture().Tabs}),
		"hook list refused":      hookListPage(HookList{Refusal: &r}),
		"HookDocument":           HookDocument(signedIn(), full),
		"hook page paused":       hookPage(paused),
		"hook page odd":          hookPage(odd),
		"hook page refused list": hookPage(HookPage{ID: "1", Why: i18n.HookReadOnly, DeliveriesRefusal: &r, Done: i18n.HookDoneUpdated}),
		"HookDeliveryDocument":   HookDeliveryDocument(signedIn(), hookDeliveryFixture(true)),
		"hook delivery plain":    hookDeliveryPage(HookDeliveryPage{ID: "d", Subscription: WebhookPath("1"), Type: "t", Status: "dropped", Refusal: &r}),
		"HookFormPage":           HookFormPage(signedIn(), hookFormFixture(false)),
		"hook form change":       hookFormPage(hookFormFixture(true)),
		"hook form barred":       hookFormPage(HookForm{Barred: true, Change: true}),
		"hook form refused": hookFormPage(HookForm{Action: NewWebhookPath, Refusal: &r, Values: map[string]string{FieldHookURL: "x"},
			Errors: map[string]FormSaid{FieldHookURL: {Key: i18n.HookURLInvalid}, FieldHookEvent: {Code: "integration.unknown_event_type"}}}),
		"hook form events wrong": hookFormPage(HookForm{Action: NewWebhookPath, Values: map[string]string{},
			Errors: map[string]FormSaid{FieldHookEvent: {Key: i18n.HookEventsNeeded}}}),
		"HookKeyDocument": HookKeyDocument(signedIn(), HookKeyPage{SigningKey: "whsec_shownonce", Path: WebhookPath("1"), Endpoint: "https://x"}),
		"hook key rotated": hookKeyPage(HookKeyPage{Rotated: true, SigningKey: "whsec_shownonce", Path: WebhookPath("1"), Endpoint: "https://x",
			PreviousUntil: &day}),
	}
}

// hookListFixture is a page of two subscriptions, one failing, one of a
// status the API adds later, with a next page and the way to a new one.
func hookListFixture() HookList {
	return HookList{Tabs: []StatusTab{{Label: i18n.HookTabCurrent, Path: WebhooksPath, Current: true}}, New: NewWebhookPath,
		More: WebhooksPath + "?page=2", Rows: []HookRow{
			{Path: WebhookPath("1"), Description: "Supplier portal", Endpoint: "https://hooks.example.com/erp?…", Status: "active", Events: 3,
				Failing: &day, Created: day},
			{Path: WebhookPath("2"), Endpoint: "https://b.example.com", Status: "archived", Events: 1, Created: day}}}
}

// hookPageFixture is an active subscription with two deliveries, one
// delivered and one pending, a next page, and its audit history.
func hookPageFixture() HookPage {
	return HookPage{ID: "1", Endpoint: "https://hooks.example.com/erp?…", Description: "Supplier portal", Status: "active",
		Events: []string{"ledger.*", "com.example.erp.tenancy.org_unit_created.v1"}, Failing: &day, PreviousUntil: &day, Created: day, Updated: day,
		Edit: WebhookEditPath("1"), Audit: "/reports/audit?object_id=1", DeliveryStatus: "pending", DeliverySince: "2026-10-01",
		MoreDeliveries: WebhookPath("1") + "?page=2",
		Deliveries: []HookDeliveryRow{{Path: WebhookDeliveryPath("1", "d1"), Type: "com.example.erp.ledger.period_opened.v1", Status: "delivered",
			Occurred: day, Attempts: 1, LastStatus: 200}, {Path: WebhookDeliveryPath("1", "d2"), Type: "webhook.ping", Status: "pending", Occurred: day,
			Next: &day}}}
}

// hookDeliveryFixture is a failed delivery with its last error, and its
// redelivery when may.
func hookDeliveryFixture(may bool) HookDeliveryPage {
	d := HookDeliveryPage{ID: "d1", Subscription: WebhookPath("1"), Type: "com.example.erp.ledger.period_opened.v1", Event: "e1", Subject: "s1",
		Status: "dead", Occurred: day, Created: day, Updated: day, Attempts: 8, LastStatus: 500, LastError: "HTTP 500", Next: &day, Delivered: &day,
		Done: i18n.HookDoneRedelivered}
	if may {
		d.Redeliver = &HookAction{Action: WebhookDeliveryPath("1", "d1") + "/" + HookRedeliver, CSRF: "c", ETag: `"1"`, Key: "k"}
	}
	return d
}

// hookFormFixture is the form with a context chosen whole, a type chosen
// and one the form does not offer.
func hookFormFixture(change bool) HookForm {
	f := HookForm{Change: change, Action: NewWebhookPath, Back: WebhooksPath, CSRF: "c", Key: "k", Values: map[string]string{FieldHookURL: "https://x"},
		Groups: []HookEventGroup{{Context: "ledger", All: true, Types: []HookEventChoice{{Type: "com.example.erp.ledger.period_opened.v1"}}},
			{Context: "tax", Types: []HookEventChoice{{Type: "com.example.erp.tax.tax_return_filed.v1", Chosen: true}, {Type: "odd"}}}},
		Others: []string{"com.example.erp.future.thing.v1"}}
	if change {
		f.Action, f.ETag, f.Current = WebhookEditPath("1"), `"2"`, "https://hooks.example.com/erp?…"
	}
	return f
}

// TestHookViews: the list shows a subscription's endpoint without its
// query and words for no description; an active subscription's page
// offers the actions its status allows and no resume; the key's page
// shows the key once, read only; a change's form keeps the endpoint
// unless another is typed and is sent at the version read.
func TestHookViews(t *testing.T) {
	t.Parallel()
	list := markup(t, HookListPage(signedIn(), hookListFixture()))
	for _, want := range []string{"Supplier portal", "https://hooks.example.com/erp?…", "No description", "archived", "New webhook"} {
		if !strings.Contains(list, want) {
			t.Errorf("list: got no %q", want)
		}
	}
	page := markup(t, hookComponents()["HookDocument"])
	for _, want := range []string{"Send a ping", "Pause", "Replay deliveries", "Rotate the signing key", "Delete", `name="since"`,
		"com.example.erp.ledger.period_opened.v1", "webhook.ping", "Choose a day within the last 30 days."} {
		if !strings.Contains(page, want) {
			t.Errorf("page: got no %q", want)
		}
	}
	if strings.Contains(page, "Resume") {
		t.Error("an active subscription's page: got Resume")
	}
	key := markup(t, HookKeyDocument(signedIn(), HookKeyPage{SigningKey: "whsec_shownonce", Path: WebhookPath("1"), Endpoint: "https://x"}))
	if n := strings.Count(key, "whsec_shownonce"); n != 1 || !strings.Contains(key, "readonly") {
		t.Errorf("key page: got the key %d times, read only %v; want once, read only", n, strings.Contains(key, "readonly"))
	}
	change := markup(t, HookFormPage(signedIn(), hookFormFixture(true)))
	for _, want := range []string{"Leave it empty to keep", "Every ledger event", "tax_return_filed", "com.example.erp.future.thing.v1",
		`name="if_match"`} {
		if !strings.Contains(change, want) {
			t.Errorf("change form: got no %q", want)
		}
	}
}
