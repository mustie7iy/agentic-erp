package e2e

import (
	"fmt"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// The round trips of administration's integration and organisation forms
// (PO 2026-12-16, ADR-0052 As built 2026-12-16: the form ledger):
// webhooks, connectors, change requests with their regression suites,
// organisational units and approvals. Each form is filled in as its page
// draws it, sent wrong once and then right, its result read on the list,
// on the detail page and through the API. A form that is a button alone
// has its refusal waived (formledger_test.go's waived).

// TestRoundTripsOfWebhooks: a webhook's texts changed (refused first for
// an endpoint that is no HTTPS address), pinged, paused, resumed, its
// deliveries replayed (refused first for a day that is no date), one
// delivery queued again and the webhook deleted. Its making and the
// rotation of its key answer with the key on the POST's own page, never
// a redirect, and are not round trips (notYet).
func TestRoundTripsOfWebhooks(t *testing.T) {
	endToEnd(t)
	s := newHooks(t)
	v := visiting(t, s.stack)
	sub := "/webhooks/" + s.sub
	held := func(t *testing.T) string {
		t.Helper()
		return apiFields(t, s.stack, s.ten.Human, "/v1/webhook-subscriptions/"+s.sub, "description", "status", "version")
	}
	deliveries := func(t *testing.T) string {
		t.Helper()
		return fmt.Sprintf("deliveries=%d", len(apiItems(t, s.stack, s.ten.Human, "/v1/webhook-subscriptions/"+s.sub+"/deliveries")))
	}
	roundTrip(t, v, trip{route: "POST /webhooks/{id}/edit", page: sub + "/edit", form: "hook-form",
		wrong: map[string]string{"url": "http://93.184.216.34/erp", "description": "Ledger feed"}, field: "url",
		right: map[string]string{"url": ""},
		read:  held, want: "description=Ledger feed status=active version=2", done: "The webhook was changed.",
		shown: []string{"Ledger feed"}, list: "/webhooks"})

	roundTrip(t, v, trip{route: "POST /webhooks/{id}/ping", page: sub, form: "hook-ping",
		read: deliveries, want: "deliveries=2", done: "The ping was queued",
		detail: sub, shown: []string{"Ledger feed"}, list: "/webhooks", listed: []string{"Ledger feed"}})

	roundTrip(t, v, trip{route: "POST /webhooks/{id}/pause", page: sub, form: "hook-pause",
		read: held, want: "description=Ledger feed status=paused version=3", done: "The webhook was paused.",
		shown: []string{"Ledger feed"}, list: "/webhooks", listed: []string{"Ledger feed", "Paused"}})

	roundTrip(t, v, trip{route: "POST /webhooks/{id}/resume", page: sub, form: "hook-resume",
		read: held, want: "description=Ledger feed status=active version=4", done: "The webhook was resumed.",
		shown: []string{"Ledger feed"}, list: "/webhooks", listed: []string{"Ledger feed", "Active"}})

	event := deliveredEvent(t, s)
	replayed := func(t *testing.T) string {
		t.Helper()
		return apiFields(t, s.stack, s.ten.Human, "/v1/webhook-subscriptions/"+s.sub+"/deliveries/"+event, "status", "attempts", "version")
	}
	roundTrip(t, v, trip{route: "POST /webhooks/{id}/replay", page: sub, form: "hook-replay",
		wrong: map[string]string{"since": "yesterday"}, field: "since", right: map[string]string{"since": daysFromNow(0)},
		read: replayed, want: "status=pending attempts=0 version=2", done: "1 deliveries were queued again.",
		shown: []string{"Ledger feed"}, list: "/webhooks", listed: []string{"Ledger feed"}})

	delivery := sub + "/deliveries/" + s.delivery
	attempts := func(t *testing.T) string {
		t.Helper()
		return apiFields(t, s.stack, s.ten.Human, "/v1/webhook-subscriptions/"+s.sub+"/deliveries/"+s.delivery, "status", "version")
	}
	roundTrip(t, v, trip{route: "POST /webhooks/{id}/deliveries/{delivery}/redeliver", page: delivery, form: "hook-redeliver",
		read: attempts, want: "status=pending version=2", done: "The delivery was queued again.",
		shown: []string{"ping"}, list: sub, listed: []string{"Ledger feed"}})

	roundTrip(t, v, trip{route: "POST /webhooks/{id}/delete", page: sub, form: "hook-delete",
		read: held, want: "description=Ledger feed status=deleted version=5", done: "The webhook was deleted.",
		shown: []string{"Ledger feed"}, list: "/webhooks?status=deleted", listed: []string{"Ledger feed"}})
}

// deliveredEvent is a delivery of an organisational unit's event to the
// webhook, delivered once at the endpoint today, as the fan-out and the
// dispatcher record one (the stack runs neither): a delivery a replay
// queues again, which a ping's is not.
func deliveredEvent(t *testing.T, s hookData) string {
	t.Helper()
	id, event := uuid.NewString(), uuid.NewString()
	pgtest.Exec(t, `INSERT INTO integration.webhook_delivery (tenant_id, id, subscription_id, event_id, type, subject, occurred_at, body,
		status, attempts, last_status, delivered_at) VALUES ($1, $2, $3, $4, 'com.example.erp.tenancy.org_unit_created.v1', $4, now(), '{}',
		'delivered', 1, 200, now())`, s.ten.ID, id, s.sub, event)
	return id
}
