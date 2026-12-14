package web

import (
	"net/http"
	"slices"
	"strings"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// Webhook subscriptions (list, new, page with deliveries, edit, pause,
// resume, ping, replay, delete, rotate the signing key) and a delivery's
// page with its redelivery (batch 123, lane webhooks; ADR-0041, ADR-0085).
// Every write is x-agent:false: human-only. The signing key is in create's
// and rotate's answers only and is drawn on that POST's own page, never in
// an address, a cookie, a log line or a test's failure message. Its names
// begin with Hook and never hold "secret", "token", "pass", "pw" or "cred"
// (gosec G101). This file is the lane's routes, inventory and what its
// pages share; the list and a subscription's page are in
// webhooks_page.go, its actions in webhooks_act.go, the forms in
// webhooks_form.go, a delivery's page in webhooks_delivery.go and the
// event types offered in webhooks_events.go. routes.go and operations.go
// already call both and need no further change.
//
// A subscription's URL may carry the endpoint's own key in its query
// (the contract says so): no page shows the query, and a change's form
// leaves the URL as it is unless another is typed.

// permHookManage is the x-permission of every webhook write; the reads'
// is operations.go's permReadWebhooks.
const permHookManage = "integration.webhook.manage"

// hookPageSize is how many subscriptions or deliveries a page shows.
const hookPageSize = 25

// The lane's operations: the subscription's and the delivery's reads, the
// subscription's actions by verb (all people's alone), and the reads of
// each page.
var (
	opHook           = Operation{ID: "getWebhookSubscription", HiddenBy: permReadWebhooks}
	opHookDeliveries = Operation{ID: "listWebhookDeliveries", HiddenBy: permReadWebhooks}
	opHookDelivery   = Operation{ID: "getWebhookDelivery", HiddenBy: permReadWebhooks}
	opHookActions    = map[string]Operation{
		ui.HookPause:  {ID: "pauseWebhookSubscription", HiddenBy: permHookManage, HumanOnly: true},
		ui.HookResume: {ID: "resumeWebhookSubscription", HiddenBy: permHookManage, HumanOnly: true},
		ui.HookPing:   {ID: "pingWebhookSubscription", HiddenBy: permHookManage, HumanOnly: true},
		ui.HookReplay: {ID: "replayWebhookDeliveries", HiddenBy: permHookManage, HumanOnly: true},
		ui.HookRotate: {ID: "rotateWebhookSubscriptionSecret", HiddenBy: permHookManage, HumanOnly: true},
		ui.HookDelete: {ID: "deleteWebhookSubscription", HiddenBy: permHookManage, HumanOnly: true},
	}
	opHookDocument = []Operation{opMe, opHook, opHookDeliveries}
	opHookForm     = []Operation{opMe, opHook}
	opHookDelivDoc = []Operation{opMe, opHookDelivery}
)

// webhookRoutes routes the lane's pages; routes.go's screenRoutes calls it.
func (s *Server) webhookRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.WebhooksPath, s.signedIn(s.hookList))
	route("GET "+ui.NewWebhookPath, s.signedIn(s.hookNew))
	route("POST "+ui.NewWebhookPath, s.signedIn(s.csrf(s.hookCreate)))
	route("GET "+ui.WebhooksPath+"/{id}", s.signedIn(s.hookDocument))
	route("GET "+ui.WebhooksPath+"/{id}/"+ui.HookEdit, s.signedIn(s.hookEdit))
	route("POST "+ui.WebhooksPath+"/{id}/"+ui.HookEdit, s.signedIn(s.csrf(s.hookUpdate)))
	for verb := range opHookActions {
		route("POST "+ui.WebhooksPath+"/{id}/"+verb, s.signedIn(s.csrf(s.hookAct(verb))))
	}
	route("GET "+ui.WebhooksPath+"/{id}/deliveries/{delivery}", s.signedIn(s.hookDelivery))
	route("POST "+ui.WebhooksPath+"/{id}/deliveries/{delivery}/"+ui.HookRedeliver, s.signedIn(s.csrf(s.hookRedeliver)))
}

// hookScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract. A refused
// action draws the subscription's page again, so it lists that page's
// reads after its write.
var hookScreens = func() map[string][]Operation {
	screens := map[string][]Operation{
		"GET /webhooks":           {opMe, {ID: "listWebhookSubscriptions", HiddenBy: permReadWebhooks}},
		"GET /webhooks/new":       {opMe},
		"POST /webhooks/new":      {{ID: "createWebhookSubscription", HiddenBy: permHookManage, HumanOnly: true}, opMe},
		"GET /webhooks/{id}":      opHookDocument,
		"GET /webhooks/{id}/edit": opHookForm,
		"POST /webhooks/{id}/edit": slices.Concat([]Operation{{ID: "updateWebhookSubscription", HiddenBy: permHookManage, HumanOnly: true}},
			opHookForm),
		"GET /webhooks/{id}/deliveries/{delivery}": opHookDelivDoc,
		"POST /webhooks/{id}/deliveries/{delivery}/redeliver": slices.Concat([]Operation{{ID: "redeliverWebhookDelivery",
			HiddenBy: permHookManage, HumanOnly: true}}, opHookDelivDoc),
	}
	for verb, op := range opHookActions {
		screens["POST /webhooks/{id}/"+verb] = slices.Concat([]Operation{op}, opHookDocument)
	}
	return screens
}()

// The notices of what was just done, on a subscription's and a
// delivery's page, by the address's done.
var hookDone = map[string]i18n.Key{"updated": i18n.HookDoneUpdated, "created_again": i18n.HookDoneCreatedAgain,
	"rotated_again": i18n.HookDoneRotatedAgain, ui.HookPause: i18n.HookDonePaused, ui.HookResume: i18n.HookDoneResumed,
	ui.HookDelete: i18n.HookDoneDeleted, ui.HookReplay: i18n.HookDoneReplayed, ui.HookPing: i18n.HookDonePinged,
	ui.HookRedeliver: i18n.HookDoneRedelivered}

// hookEndpoint is a subscription's URL as the pages show it: without its
// query, which may carry the endpoint's own key, and without a fragment;
// an ellipsis says a query was left out.
func hookEndpoint(raw string) string {
	before, _, _ := strings.Cut(raw, "#")
	endpoint, query, hasQuery := strings.Cut(before, "?")
	if hasQuery && query != "" {
		return endpoint + "?…"
	}
	return endpoint
}
