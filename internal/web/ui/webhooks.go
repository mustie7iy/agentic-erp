package ui

import (
	"net/url"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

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

// NewWebhookPath is the form of a new subscription.
const NewWebhookPath = WebhooksPath + "/new"

// WebhookEditPath is a subscription's edit form.
func WebhookEditPath(id string) string { return WebhookPath(id) + "/" + HookEdit }

// WebhooksFor is the subscriptions' list as the query filters it.
func WebhooksFor(q url.Values) string { return listPath(WebhooksPath, q) }

// WebhookFor is a subscription's page with its deliveries as the query
// filters them.
func WebhookFor(id string) func(url.Values) string {
	return func(q url.Values) string { return listPath(WebhookPath(id), q) }
}

// The segments after a subscription's path: its edit form and its
// actions (pause, resume, ping, replay, rotate the signing key, delete),
// and after a delivery's, its redelivery.
const (
	HookEdit      = "edit"
	HookPause     = "pause"
	HookResume    = "resume"
	HookPing      = "ping"
	HookReplay    = "replay"
	HookRotate    = "rotate"
	HookDelete    = "delete"
	HookRedeliver = "redeliver"
)

// The lane's fields, by the names its forms and filters send them under;
// the status tab is FieldStatus.
const (
	FieldHookURL         = "url"
	FieldHookDescription = "description"
	FieldHookEvent       = "event_type"
	FieldHookSince       = "since"
)

// HookRow is a subscription as the list shows it: its description, its
// endpoint without the query (which may carry the endpoint's own key),
// how many event types it names, its status, since when it fails (nil
// while deliveries succeed) and when it was made.
type HookRow struct {
	Path, Description, Endpoint, Status string
	Events                              int
	Failing                             *time.Time
	Created                             time.Time
}

// HookList is the subscriptions' list: its status tabs and the status
// shown, a page of subscriptions and the next page's address, the way to
// a new one ("" for a person who may not make one), and the API's
// refusal in the table's place.
type HookList struct {
	Tabs    []StatusTab
	Status  string
	Rows    []HookRow
	More    string
	New     string
	Refusal *Refusal
}

// HookAction is one of a subscription's or a delivery's actions: where
// it posts, the person's CSRF token, the ETag read and the form's
// idempotency key; a replay's day typed and what is wrong with it.
type HookAction struct {
	Action, CSRF, ETag, Key string
	Since                   string
	SinceError              i18n.Key
}

// HookDeliveryRow is a delivery as the subscription's page lists it: its
// event's type, when it occurred, its status, the attempts made since it
// was queued, the endpoint's last HTTP status (0 for none) and when it
// is attempted next (nil for never).
type HookDeliveryRow struct {
	Path, Type, Status   string
	Occurred             time.Time
	Attempts, LastStatus int32
	Next                 *time.Time
}

// HookPage is a subscription's page: its endpoint without the query, what
// it is for, its event types and status, why it was disabled and since
// when it fails, until when its previous signing key also signs, when it
// was made and changed, what was just done (with how many deliveries a
// replay queued) or refused, the way to its edit form ("" for none), its
// actions (nil where it has none, Why saying why there are none), its
// deliveries with their filters and the next page, their refusal in their
// place, and its audit history's address.
type HookPage struct {
	ID, Endpoint, Description, Status, DisabledReason string
	Events                                            []string
	Failing, PreviousUntil                            *time.Time
	Created, Updated                                  time.Time
	Done                                              i18n.Key
	Queued                                            string
	Refusal                                           *Refusal
	Edit                                              string
	Ping, Pause, Resume, Replay, Rotate, Delete       *HookAction
	Why                                               i18n.Key
	DeliveryStatus, DeliverySince                     string
	DeliveriesInvalid                                 bool
	Deliveries                                        []HookDeliveryRow
	MoreDeliveries                                    string
	DeliveriesRefusal                                 *Refusal
	Audit                                             string
}

// HookDeliveryPage is a delivery's page: its subscription's way back,
// its event (type, id, the resource it is about and when it occurred),
// its status, attempts, the endpoint's last answer or why it gave none,
// when it is attempted next and when it was accepted, what was just done
// or refused, and its redelivery (nil for a person who may not).
type HookDeliveryPage struct {
	ID, Subscription, Type, Event, Subject, Status string
	Occurred, Created, Updated                     time.Time
	Attempts, LastStatus                           int32
	LastError                                      string
	Next, Delivered                                *time.Time
	Done                                           i18n.Key
	Refusal                                        *Refusal
	Redeliver                                      *HookAction
}

// HookEventGroup is a context's event types offered to webhooks: the
// context's name, whether all of them is chosen (`<context>.*`), and
// each type with whether it is chosen.
type HookEventGroup struct {
	Context string
	All     bool
	Types   []HookEventChoice
}

// HookEventChoice is an event type the form offers and whether it is
// chosen.
type HookEventChoice struct {
	Type   string
	Chosen bool
}

// HookForm is a subscription's form, new or a Change: a person who may
// not make or change one is Barred; otherwise where it posts and the way
// back, the CSRF token, the form's key and, for a change, the ETag read
// and the endpoint as it is (without its query); what was typed, what is
// wrong with it, the event types by context, those chosen that the form
// does not offer (kept as they are), and the API's refusal.
type HookForm struct {
	Barred, Change  bool
	Action, Back    string
	CSRF, Key, ETag string
	Current         string
	Values          map[string]string
	Errors          map[string]FormSaid
	Groups          []HookEventGroup
	Others          []string
	Refusal         *Refusal
}

// HookKeyPage is the answer to making a subscription or rotating its
// signing key: the key, shown here once and nowhere else, the
// subscription's way, its endpoint without the query, and, after a
// rotation, until when the previous key also signs.
type HookKeyPage struct {
	Rotated       bool
	SigningKey    string
	Path          string
	Endpoint      string
	PreviousUntil *time.Time
}
