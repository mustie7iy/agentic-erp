package i18n

// HookProblems are the codes the webhooks' screens (batch 123, lane
// webhooks) explain in their own words, looked up before Problems: what
// createWebhookSubscription, updateWebhookSubscription,
// pauseWebhookSubscription, resumeWebhookSubscription,
// pingWebhookSubscription, replayWebhookDeliveries,
// rotateWebhookSubscriptionSecret, deleteWebhookSubscription and
// redeliverWebhookDelivery refuse.
var HookProblems = map[string]Key{
	"integration.invalid_webhook_url":    HookProblemURL,
	"integration.unknown_event_type":     HookProblemEventType,
	"integration.webhook_limit":          HookProblemLimit,
	"integration.webhook_deleted":        HookProblemDeleted,
	"integration.webhook_not_active":     HookProblemNotActive,
	"integration.webhook_already_active": HookProblemAlreadyActive,
	"integration.webhook_disabled":       HookProblemDisabled,
	"integration.invalid_replay_since":   HookProblemReplaySince,
	"request.version_mismatch":           HookProblemVersion,
}
