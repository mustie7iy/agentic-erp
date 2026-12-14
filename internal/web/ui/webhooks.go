package ui

// Webhook subscriptions and their deliveries (batch 123, lane webhooks;
// ADR-0041, ADR-0085): the lane's views, each a Go function that fills a
// ds page template inside Screen (README.md). The texts are the i18n keys
// that begin with Hook, its names too; no name holds "secret", "token",
// "pass", "pw" or "cred" (gosec G101). The signing key is drawn on the
// answer of the POST that made it, never in an address.

// WebhooksPath is the webhook subscriptions' list.
const WebhooksPath = "/webhooks"

// WebhookPath is a subscription's page with its deliveries.
func WebhookPath(id string) string { return WebhooksPath + "/" + id }

// WebhookDeliveryPath is a delivery's page.
func WebhookDeliveryPath(id, delivery string) string {
	return WebhookPath(id) + "/deliveries/" + delivery
}
