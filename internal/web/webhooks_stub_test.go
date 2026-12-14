package web

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api"
	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// hookIDs are a stubbed tenant's ids: the person, a subscription and a
// delivery of it.
type hookIDs struct{ me, sub, delivery uuid.UUID }

func newHookIDs() hookIDs { return hookIDs{me: uuid.New(), sub: uuid.New(), delivery: uuid.New()} }

// hookStubURL is a subscription's endpoint whose query carries the
// endpoint's own key: no page may show the query.
const hookStubURL = "https://hooks.example.com/erp?code=hidden-query-value"

// hookStubKey is the signing key the stubbed create and rotate answer.
const hookStubKey = "whsec_stubbed"

// hookJSON is the subscription in the status, at version 3.
func hookJSON(id hookIDs, status string) *gen.WebhookSubscription {
	return &gen.WebhookSubscription{ID: id.sub, Version: 3, CreatedAt: stubDay, CreatedBy: id.me, UpdatedAt: stubDay, URL: hookStubURL,
		Description: "Supplier portal", EventTypes: []string{"ledger.*", "com.example.erp.tenancy.org_unit_created.v1", "com.example.erp.gone.v1"},
		Status: status, FailingSince: gen.NewOptDateTime(stubDay)}
}

// hookDeliveryJSON is a delivery of the subscription that failed.
func hookDeliveryJSON(id hookIDs) *gen.WebhookDelivery {
	return &gen.WebhookDelivery{ID: id.delivery, Version: 2, SubscriptionID: id.sub, EventID: uuid.New(), Type: "com.example.erp.ledger.period_opened.v1",
		Subject: uuid.New(), OccurredAt: stubDay, Status: "dead", Attempts: 8, LastStatus: gen.NewOptInt32(500), LastError: gen.NewOptString("HTTP 500"),
		CreatedAt: stubDay, UpdatedAt: stubDay}
}

// hookSent is what the stubbed API was sent: each write's path, its
// keys, its If-Match and its body.
type hookSent struct {
	mu    sync.Mutex
	calls []hookCallSent
}

// hookCallSent is one write as the API received it.
type hookCallSent struct{ path, key, ifMatch, body string }

// answer records the request and answers with status and body.
func (h *hookSent) answer(status int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body) // a test's own stub: an unread body is an empty one
		h.mu.Lock()
		h.calls = append(h.calls, hookCallSent{path: r.URL.Path, key: r.Header.Get("Idempotency-Key"), ifMatch: r.Header.Get("If-Match"), body: string(b)})
		h.mu.Unlock()
		answer(status, body)(w, r)
	}
}

// last is the last write sent, none when nothing was.
func (h *hookSent) last() hookCallSent {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.calls) == 0 {
		return hookCallSent{}
	}
	return h.calls[len(h.calls)-1]
}

// hookStubs answer the webhooks' pages: the list, the subscription, its
// deliveries and a delivery, and every write, recorded in sent.
func hookStubs(t *testing.T, id hookIDs, sent *hookSent) *stubbed {
	t.Helper()
	sub := hookJSON(id, "active")
	created := *sub
	created.Secret = gen.NewOptString(hookStubKey)
	page := gen.WebhookSubscriptionPage{Items: []gen.WebhookSubscription{*sub, *hookJSON(id, "archived")}, NextPageToken: gen.NewOptString("h2")}
	page.Items[1].Description, page.Items[1].FailingSince = "", gen.OptDateTime{}
	deliveries := gen.WebhookDeliveryPage{Items: []gen.WebhookDelivery{*hookDeliveryJSON(id)}, NextPageToken: gen.NewOptString("d2")}
	path := "/v1/webhook-subscriptions/" + id.sub.String()
	return &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":                       answer(200, materialMeJSON(id.me, permReadWebhooks, permHookManage)),
		"GET /v1/webhook-subscriptions":    answerOf(t, &page),
		"GET /v1/webhook-subscriptions/":   answerOf(t, sub),
		"GET " + path + "/deliveries":      answerOf(t, &deliveries),
		"GET " + path + "/deliveries/":     answerOf(t, hookDeliveryJSON(id)),
		"POST /v1/webhook-subscriptions":   sent.answer(201, string(must(t, &created))),
		"PATCH /v1/webhook-subscriptions/": sent.answer(200, string(must(t, sub))),
		"POST " + path + ":":               sent.answer(200, string(must(t, sub))),
		"POST " + path + ":replay":         sent.answer(200, `{"queued":7}`),
		"POST " + path + ":rotateSecret":   sent.answer(200, string(must(t, &created))),
		"POST " + path + ":ping":           sent.answer(200, string(must(t, hookDeliveryJSON(id)))),
		"POST " + path + "/deliveries/":    sent.answer(200, string(must(t, hookDeliveryJSON(id)))),
	}}
}

// The API's refusals and its failure.
var (
	hookDenied  = answer(403, problemJSON(403, "identity.permission_missing"))
	hookMissing = answer(404, problemJSON(404, "request.not_found"))
	hookDown    = answer(503, problemJSON(503, "platform.unavailable"))
)

// hookPostAs posts the fields with the session's token.
func hookPostAs(b *browser, token, path string, fields url.Values) response {
	v := url.Values{"csrf_token": {token}}
	for k, vs := range fields {
		v[k] = vs
	}
	return b.do(http.MethodPost, path, v)
}

// hookFields are an action form's key and version as the page drew them.
func hookFields(p page, action string) url.Values {
	form := p.form(action)
	return url.Values{ui.FieldIdempotency: {field(form, ui.FieldIdempotency)}, ui.FieldIfMatch: {field(form, ui.FieldIfMatch)}}
}

// TestHookEventTypes: the event types the form offers are those the
// AsyncAPI contract marks x-webhook, in order.
func TestHookEventTypes(t *testing.T) {
	t.Parallel()
	want, err := api.WebhookEvents()
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(hookEventTypes, want) {
		t.Errorf("event types: got %d, want the contract's %d: %v", len(hookEventTypes), len(want), want)
	}
	if got := hookContextOf("other.thing"); got != "" {
		t.Errorf("a type of no context: got %q, want none", got)
	}
}

// TestHookListStubbed: the list asks for a status's subscriptions and the
// next page, shows each endpoint without its query, a status it does not
// know as written, and offers a new webhook only to a person who may
// manage them; a refusal is said in the table's place.
func TestHookListStubbed(t *testing.T) {
	t.Parallel()
	id := newHookIDs()
	st := hookStubs(t, id, &hookSent{})
	_, b, _ := stubStack(t, st)
	l := b.get(ui.WebhooksFor(url.Values{ui.FieldStatus: {"paused"}, ui.FieldPage: {"h1"}})).page(t)
	holds(t, "the list", l.mainText(), "Supplier portal https://hooks.example.com/erp?… 3 Active", "No description", "archived", "New webhook")
	if strings.Contains(l.raw, "hidden-query-value") {
		t.Error("the list shows an endpoint's query")
	}
	if q := st.asked("page_size"); q.Get("status") != "paused" || q.Get("page_token") != "h1" || q.Get("page_size") != "25" {
		t.Errorf("the list's query: got %v, want paused, h1, 25", q)
	}
	links := linksOf(l)
	for _, want := range []string{ui.WebhookPath(id.sub.String()), ui.NewWebhookPath, ui.WebhooksFor(url.Values{ui.FieldStatus: {"paused"}, ui.FieldPage: {"h2"}})} {
		if !links[want] {
			t.Errorf("link %q: not on the list", want)
		}
	}
	b.get(ui.WebhooksPath)
	if st.asked("page_size").Has("status") {
		t.Error("the default tab: got a status filter, want the API's default")
	}
	st.routes["GET /v1/webhook-subscriptions"] = hookDenied
	r := b.get(ui.WebhooksPath)
	status(t, "refused", r, http.StatusForbidden)
	holds(t, "refused", r.page(t).mainText(), "The webhooks cannot be shown")
	st.routes["GET /v1/webhook-subscriptions"] = hookDown
	if r := b.get(ui.WebhooksPath); r.status < 500 {
		t.Errorf("the API down: got %d", r.status)
	}
	st.routes["GET /v1/me"] = answer(200, materialMeJSON(id.me, permReadWebhooks))
	st.routes["GET /v1/webhook-subscriptions"] = answer(200, `{"items":[]}`)
	reader := b.get(ui.WebhooksPath).page(t).mainText()
	holds(t, "a reader", reader, "No webhook here")
	if strings.Contains(reader, "New webhook") {
		t.Error("a reader: offered a new webhook")
	}
}

// TestHookPageStubbed: a subscription's page shows its endpoint without
// the query, its event types and a page of its deliveries as filtered,
// and the actions its status allows to a person who may manage it; a
// reader gets none, a deleted one none, a disabled one resume. Filters
// that are none answer 400; the deliveries' refusal is said in their
// place; a subscription missing, refused or not an id has its own page.
func TestHookPageStubbed(t *testing.T) {
	t.Parallel()
	id := newHookIDs()
	st := hookStubs(t, id, &hookSent{})
	_, b, _ := stubStack(t, st)
	path := ui.WebhookPath(id.sub.String())
	doc := b.get(ui.WebhookFor(id.sub.String())(url.Values{ui.FieldStatus: {"dead"}, ui.FieldHookSince: {"2026-10-01"}, ui.FieldPage: {"d1"}})).page(t)
	holds(t, "the page", doc.mainText(), "Supplier portal", "https://hooks.example.com/erp?…", "ledger.*", "com.example.erp.gone.v1",
		"com.example.erp.ledger.period_opened.v1", "Failed", "500", "Send a ping", "Pause", "Replay deliveries", "Rotate the signing key", "Delete")
	if strings.Contains(doc.raw, "hidden-query-value") || strings.Contains(doc.mainText(), "Resume") {
		t.Error("the page shows the endpoint's query or offers resume to an active subscription")
	}
	if q := st.asked("since"); q.Get("status") != "dead" || q.Get("since") != "2026-10-01T00:00:00Z" || q.Get("page_token") != "d1" {
		t.Errorf("the deliveries' query: got %v", q)
	}
	links := linksOf(doc)
	for _, want := range []string{ui.WebhookEditPath(id.sub.String()), ui.WebhookDeliveryPath(id.sub.String(), id.delivery.String()),
		ui.WebhookFor(id.sub.String())(url.Values{ui.FieldStatus: {"dead"}, ui.FieldHookSince: {"2026-10-01"}, ui.FieldPage: {"d2"}})} {
		if !links[want] {
			t.Errorf("link %q: not on the page", want)
		}
	}
	for name, q := range map[string]string{"status": "status=lost", "since": "since=yesterday"} {
		r := b.get(path + "?" + q)
		status(t, name, r, http.StatusBadRequest)
		holds(t, name, r.page(t).mainText(), "The deliveries cannot be shown")
	}
	deliveries := "GET /v1/webhook-subscriptions/" + id.sub.String() + "/deliveries"
	st.routes[deliveries] = hookDenied
	holds(t, "deliveries refused", b.get(path).page(t).mainText(), "The deliveries cannot be shown")
	st.routes[deliveries] = hookDown
	if r := b.get(path); r.status < 500 {
		t.Errorf("deliveries with the API down: got %d", r.status)
	}
	st.routes[deliveries] = answer(200, `{"items":[]}`)

	for status, want := range map[string][]string{"paused": {"Resume", "Replay deliveries"}, "disabled": {"Resume", "Send a ping"}} {
		st.routes["GET /v1/webhook-subscriptions/"] = answerOf(t, hookJSON(id, status))
		text := b.get(path).page(t).mainText()
		holds(t, status, text, want...)
		if strings.Contains(text, "Pause ") {
			t.Errorf("%s: offered pause", status)
		}
	}
	disabled := hookJSON(id, "disabled")
	disabled.DisabledReason, disabled.PreviousSecretExpiresAt = gen.NewOptString("gone"), gen.NewOptDateTime(stubDay)
	st.routes["GET /v1/webhook-subscriptions/"] = answerOf(t, disabled)
	holds(t, "disabled", b.get(path).page(t).mainText(), "The endpoint answered 410 Gone", "Previous key signs until")
	st.routes["GET /v1/webhook-subscriptions/"] = answerOf(t, hookJSON(id, "deleted"))
	deleted := b.get(path).page(t)
	holds(t, "deleted", deleted.mainText(), "This webhook is deleted")
	if strings.Contains(deleted.raw, `id="hook-ping-button"`) || linksOf(deleted)[ui.WebhookEditPath(id.sub.String())] {
		t.Error("a deleted subscription: offered an action")
	}
	st.routes["GET /v1/webhook-subscriptions/"] = answerOf(t, hookJSON(id, "active"))
	st.routes["GET /v1/me"] = answer(200, materialMeJSON(id.me, permReadWebhooks))
	reader := b.get(path).page(t)
	holds(t, "a reader", reader.mainText(), "You may read this webhook but not change it.")
	if strings.Contains(reader.raw, `id="hook-ping-button"`) {
		t.Error("a reader: offered an action")
	}

	st.routes["GET /v1/webhook-subscriptions/"] = hookMissing
	status(t, "missing", b.get(path), http.StatusNotFound)
	status(t, "no id", b.get(ui.WebhooksPath+"/nope"), http.StatusNotFound)
	st.routes["GET /v1/webhook-subscriptions/"] = hookDenied
	r := b.get(path)
	status(t, "denied", r, http.StatusForbidden)
	holds(t, "denied", r.page(t).mainText(), "The webhook cannot be shown", "Back to the webhooks")
	st.routes["GET /v1/webhook-subscriptions/"] = hookDown
	if r := b.get(path); r.status < 500 {
		t.Errorf("the API down: got %d", r.status)
	}
}

// TestHookActionsStubbed: each action is sent with the form's key at the
// version read and answered by the page saying so; a replay says how
// many deliveries it queued, refused before the API for a day that is
// none (the form keeping its key); a ping leads to its delivery; a
// rotation draws the new key on its own answer, once, or says it was
// shown already; a refusal draws the page again with fresh keys.
func TestHookActionsStubbed(t *testing.T) {
	t.Parallel()
	id := newHookIDs()
	sent := &hookSent{}
	st := hookStubs(t, id, sent)
	_, b, token := stubStack(t, st)
	path := ui.WebhookPath(id.sub.String())
	doc := b.get(path).page(t)
	for verb, done := range map[string]string{ui.HookPause: path + "?done=pause", ui.HookDelete: path + "?done=delete",
		ui.HookPing: ui.WebhookDeliveryPath(id.sub.String(), id.delivery.String()) + "?done=ping"} {
		action := path + "/" + verb
		fields := hookFields(doc, action)
		r := hookPostAs(b, token, action, fields)
		if r.status != http.StatusSeeOther || r.location() != done {
			t.Errorf("%s: got %d to %q, want 303 to %q", verb, r.status, r.location(), done)
		}
		if got := sent.last(); got.key != fields.Get(ui.FieldIdempotency) || got.ifMatch != `"3"` {
			t.Errorf("%s: sent key %q at %q, want the form's at \"3\"", verb, got.key, got.ifMatch)
		}
	}
	holds(t, "paused", b.get(path+"?done=pause").page(t).mainText(), "The webhook was paused.")
	holds(t, "pinged", b.get(ui.WebhookDeliveryPath(id.sub.String(), id.delivery.String())+"?done=ping").page(t).mainText(), "The ping was queued")

	replay := path + "/" + ui.HookReplay
	fields := hookFields(doc, replay)
	fields.Set(ui.FieldHookSince, "")
	r := hookPostAs(b, token, replay, fields)
	status(t, "replay without a day", r, http.StatusUnprocessableEntity)
	if got := field(r.page(t).form(replay), ui.FieldIdempotency); got != fields.Get(ui.FieldIdempotency) {
		t.Errorf("replay without a day: drawn again with key %q, want the form's", got)
	}
	fields.Set(ui.FieldHookSince, "2026-10-01")
	r = hookPostAs(b, token, replay, fields)
	if r.status != http.StatusSeeOther || r.location() != path+"?done=replay&queued=7" {
		t.Errorf("replay: got %d to %q", r.status, r.location())
	}
	if got := sent.last(); !strings.Contains(got.body, `"since":"2026-10-01T00:00:00Z"`) {
		t.Errorf("replay: sent %s, want since the day's start in UTC", got.body)
	}
	holds(t, "replayed", b.get(r.location()).page(t).mainText(), "7 deliveries were queued again.")

	rotate := path + "/" + ui.HookRotate
	r = hookPostAs(b, token, rotate, hookFields(doc, rotate))
	status(t, "rotate", r, http.StatusOK)
	if n := strings.Count(r.body, hookStubKey); n != 1 || r.location() != "" || !strings.Contains(r.body, "Copy the signing key now") {
		t.Errorf("rotate: the key drawn %d times, location %q; want once, on the answer's own page", n, r.location())
	}
	if !strings.Contains(r.header.Get("Cache-Control"), "no-store") {
		t.Errorf("rotate: Cache-Control %q, want no-store", r.header.Get("Cache-Control"))
	}
	st.routes["POST /v1/webhook-subscriptions/"+id.sub.String()+":rotateSecret"] = sent.answer(200, string(must(t, hookJSON(id, "active"))))
	r = hookPostAs(b, token, rotate, hookFields(doc, rotate))
	if r.status != http.StatusSeeOther || r.location() != path+"?done=rotated_again" {
		t.Errorf("rotate replayed: got %d to %q", r.status, r.location())
	}

	pause := path + "/" + ui.HookPause
	st.routes["POST /v1/webhook-subscriptions/"+id.sub.String()+":"] = sent.answer(409, problemJSON(409, "integration.webhook_not_active"))
	fields = hookFields(doc, pause)
	r = hookPostAs(b, token, pause, fields)
	status(t, "pause refused", r, http.StatusConflict)
	again := r.page(t)
	holds(t, "pause refused", again.mainText(), "The action was not taken", "Only an active webhook can be paused.")
	if got := field(again.form(pause), ui.FieldIdempotency); got == fields.Get(ui.FieldIdempotency) {
		t.Error("pause refused: drawn again with the key sent, want a fresh one")
	}
	st.routes["POST /v1/webhook-subscriptions/"+id.sub.String()+":replay"] = sent.answer(422, problemJSON(422, "integration.invalid_replay_since"))
	fields = hookFields(doc, replay)
	fields.Set(ui.FieldHookSince, "2026-01-01")
	holds(t, "replay refused", hookPostAs(b, token, replay, fields).page(t).mainText(), "Deliveries are kept for 30 days",
		"Choose a day within the last 30 days.")
	st.routes["POST /v1/webhook-subscriptions/"+id.sub.String()+":"] = hookDown
	if r := hookPostAs(b, token, pause, hookFields(doc, pause)); r.status < 500 {
		t.Errorf("pause with the API down: got %d", r.status)
	}
	status(t, "no version", hookPostAs(b, token, pause, nil), http.StatusBadRequest)
	status(t, "no id", hookPostAs(b, token, ui.WebhooksPath+"/nope/"+ui.HookPause, url.Values{ui.FieldIfMatch: {`"3"`}}), http.StatusNotFound)
}

// TestHookFormsStubbed: a new webhook's form offers the contract's event
// types by context; what is wrong is said before the API and the form
// keeps its key; made, the signing key is drawn on the answer once, or
// the page says it was shown already; the API's refusal is said beside
// the event types with a fresh key. A change's form never shows the
// endpoint's query and sends it only when another is typed. A person who
// may not manage webhooks gets 403 and no form.
func TestHookFormsStubbed(t *testing.T) {
	t.Parallel()
	id := newHookIDs()
	sent := &hookSent{}
	st := hookStubs(t, id, sent)
	_, b, token := stubStack(t, st)
	form := b.get(ui.NewWebhookPath).page(t)
	holds(t, "the form", form.mainText(), "Every ledger event", "journal_entry_posted.v1", "Create the webhook")
	key := field(form.form(ui.NewWebhookPath), ui.FieldIdempotency)
	r := hookPostAs(b, token, ui.NewWebhookPath, url.Values{ui.FieldIdempotency: {key}, ui.FieldHookURL: {"http://x"},
		ui.FieldHookDescription: {strings.Repeat("d", 201)}})
	status(t, "typed wrong", r, http.StatusUnprocessableEntity)
	wrong := r.page(t)
	holds(t, "typed wrong", wrong.mainText(), "begins with https://", "Keep the description to 200", "Choose at least one event type.")
	if got := field(wrong.form(ui.NewWebhookPath), ui.FieldIdempotency); got != key || sent.last().path != "" {
		t.Errorf("typed wrong: key %q (want the form's), sent %q (want nothing)", got, sent.last().path)
	}
	many := url.Values{ui.FieldIdempotency: {key}, ui.FieldHookURL: {""}}
	for i := range 101 {
		many.Add(ui.FieldHookEvent, "x"+strings.Repeat("y", i))
	}
	holds(t, "nothing typed", hookPostAs(b, token, ui.NewWebhookPath, many).page(t).mainText(), "Type the endpoint's address.",
		"Choose at most 100 event types")

	typed := url.Values{ui.FieldIdempotency: {key}, ui.FieldHookURL: {hookStubURL}, ui.FieldHookDescription: {" Supplier portal "},
		ui.FieldHookEvent: {"ledger.*", "com.example.erp.tax.tax_return_filed.v1", "ledger.*"}}
	r = hookPostAs(b, token, ui.NewWebhookPath, typed)
	status(t, "made", r, http.StatusOK)
	if n := strings.Count(r.body, hookStubKey); n != 1 || r.location() != "" || strings.Contains(r.body, "hidden-query-value") {
		t.Errorf("made: the key drawn %d times, location %q; want once, on the answer, and no query", n, r.location())
	}
	var body gen.WebhookSubscriptionCreate
	if err := json.Unmarshal([]byte(sent.last().body), &body); err != nil {
		t.Fatal(err)
	}
	if body.URL != hookStubURL || body.Description.Value != "Supplier portal" || len(body.EventTypes) != 2 || sent.last().key != key {
		t.Errorf("made: sent %+v with key %q, want the typed values trimmed, the types once, the form's key", body, sent.last().key)
	}
	st.routes["POST /v1/webhook-subscriptions"] = sent.answer(201, string(must(t, hookJSON(id, "active"))))
	r = hookPostAs(b, token, ui.NewWebhookPath, typed)
	if r.status != http.StatusSeeOther || r.location() != ui.WebhookPath(id.sub.String())+"?done=created_again" {
		t.Errorf("made again: got %d to %q", r.status, r.location())
	}
	holds(t, "made again", b.get(r.location()).page(t).mainText(), "its signing key was shown then")
	refused := problemJSON(422, "integration.unknown_event_type")
	refused = strings.TrimSuffix(refused, "}") + `,"errors":[{"field":"event_types[1]","code":"invalid","message":"m"},{"field":"other","code":"x","message":"m"}]}`
	st.routes["POST /v1/webhook-subscriptions"] = sent.answer(422, refused)
	r = hookPostAs(b, token, ui.NewWebhookPath, typed)
	status(t, "refused", r, http.StatusUnprocessableEntity)
	again := r.page(t)
	holds(t, "refused", again.mainText(), "The webhook was not made", "An event type is not offered to webhooks")
	if got := field(again.form(ui.NewWebhookPath), ui.FieldIdempotency); got == key {
		t.Error("refused: drawn again with the key sent, want a fresh one")
	}
	st.routes["POST /v1/webhook-subscriptions"] = hookDown
	if r := hookPostAs(b, token, ui.NewWebhookPath, typed); r.status < 500 {
		t.Errorf("made with the API down: got %d", r.status)
	}
	status(t, "no key", hookPostAs(b, token, ui.NewWebhookPath, nil), http.StatusBadRequest)

	edit := ui.WebhookEditPath(id.sub.String())
	ef := b.get(edit).page(t)
	holds(t, "the edit form", ef.mainText(), "Leave it empty to keep https://hooks.example.com/erp?…", "Save")
	if strings.Contains(ef.raw, "hidden-query-value") {
		t.Error("the edit form shows the endpoint's query")
	}
	f := ef.form(edit)
	change := url.Values{ui.FieldIdempotency: {field(f, ui.FieldIdempotency)}, ui.FieldIfMatch: {field(f, ui.FieldIfMatch)}, ui.FieldHookURL: {""},
		ui.FieldHookDescription: {""}, ui.FieldHookEvent: {"com.example.erp.gone.v1"}}
	r = hookPostAs(b, token, edit, change)
	if r.status != http.StatusSeeOther || r.location() != ui.WebhookPath(id.sub.String())+"?done=updated" {
		t.Errorf("changed: got %d to %q", r.status, r.location())
	}
	if got := sent.last(); strings.Contains(got.body, `"url"`) || !strings.Contains(got.body, `"description":""`) || got.ifMatch != `"3"` {
		t.Errorf("changed: sent %s at %q, want no url, the description emptied, at \"3\"", got.body, got.ifMatch)
	}
	change.Del(ui.FieldHookEvent)
	r = hookPostAs(b, token, edit, change)
	status(t, "change wrong", r, http.StatusUnprocessableEntity)
	if got := field(r.page(t).form(edit), ui.FieldIdempotency); got != change.Get(ui.FieldIdempotency) {
		t.Errorf("change wrong: key %q, want the form's", got)
	}
	change.Set(ui.FieldHookEvent, "ledger.*")
	st.routes["PATCH /v1/webhook-subscriptions/"] = sent.answer(412, problemJSON(412, "request.version_mismatch"))
	r = hookPostAs(b, token, edit, change)
	status(t, "change refused", r, http.StatusPreconditionFailed)
	holds(t, "change refused", r.page(t).mainText(), "The webhook was not changed", "It changed since the page was read.")
	st.routes["PATCH /v1/webhook-subscriptions/"] = hookDown
	if r := hookPostAs(b, token, edit, change); r.status < 500 {
		t.Errorf("change with the API down: got %d", r.status)
	}
	st.routes["PATCH /v1/webhook-subscriptions/"] = sent.answer(404, problemJSON(404, "request.not_found"))
	st.routes["GET /v1/webhook-subscriptions/"] = hookMissing
	status(t, "changed a missing one", hookPostAs(b, token, edit, change), http.StatusNotFound)
	status(t, "a missing one's form", b.get(edit), http.StatusNotFound)
	status(t, "change wrong of a missing one", hookPostAs(b, token, edit, url.Values{ui.FieldIfMatch: {`"3"`}, ui.FieldIdempotency: {uuid.NewString()}}),
		http.StatusNotFound)
	status(t, "no id", b.get(ui.WebhooksPath+"/nope/edit"), http.StatusNotFound)
	status(t, "no id posted", hookPostAs(b, token, ui.WebhooksPath+"/nope/edit", change), http.StatusNotFound)
	status(t, "no version", hookPostAs(b, token, edit, url.Values{ui.FieldIdempotency: {uuid.NewString()}}), http.StatusBadRequest)

	st.routes["GET /v1/me"] = answer(200, materialMeJSON(id.me, permReadWebhooks))
	for name, r := range map[string]response{"new": b.get(ui.NewWebhookPath), "made": hookPostAs(b, token, ui.NewWebhookPath, typed),
		"edit": b.get(edit), "changed": hookPostAs(b, token, edit, change)} {
		status(t, name+" barred", r, http.StatusForbidden)
		holds(t, name+" barred", r.page(t).mainText(), "You may not manage webhooks")
	}
}

// TestHookDeliveryStubbed: a delivery's page shows its event and last
// attempt and, to a person who may, its redelivery, sent with the form's
// key at the version read and answered by the page saying so; refused,
// the page is drawn again with the refusal. A reader gets no redelivery;
// a delivery missing, refused or not an id has its own page.
func TestHookDeliveryStubbed(t *testing.T) {
	t.Parallel()
	id := newHookIDs()
	sent := &hookSent{}
	st := hookStubs(t, id, sent)
	_, b, token := stubStack(t, st)
	path := ui.WebhookDeliveryPath(id.sub.String(), id.delivery.String())
	doc := b.get(path).page(t)
	holds(t, "the delivery", doc.mainText(), "com.example.erp.ledger.period_opened.v1", "Failed", "8", "500", "HTTP 500", "Redeliver")
	redeliver := path + "/" + ui.HookRedeliver
	fields := hookFields(doc, redeliver)
	r := hookPostAs(b, token, redeliver, fields)
	if r.status != http.StatusSeeOther || r.location() != path+"?done=redeliver" {
		t.Errorf("redeliver: got %d to %q", r.status, r.location())
	}
	if got := sent.last(); got.key != fields.Get(ui.FieldIdempotency) || got.ifMatch != `"2"` {
		t.Errorf("redeliver: sent key %q at %q, want the form's at \"2\"", got.key, got.ifMatch)
	}
	holds(t, "redelivered", b.get(r.location()).page(t).mainText(), "The delivery was queued again.")
	st.routes["POST /v1/webhook-subscriptions/"+id.sub.String()+"/deliveries/"] = answer(409, problemJSON(409, "integration.webhook_disabled"))
	r = hookPostAs(b, token, redeliver, fields)
	status(t, "refused", r, http.StatusConflict)
	holds(t, "refused", r.page(t).mainText(), "The action was not taken", "The webhook is disabled: resume it first.")
	st.routes["POST /v1/webhook-subscriptions/"+id.sub.String()+"/deliveries/"] = hookDown
	if r := hookPostAs(b, token, redeliver, fields); r.status < 500 {
		t.Errorf("redeliver with the API down: got %d", r.status)
	}
	status(t, "no version", hookPostAs(b, token, redeliver, nil), http.StatusBadRequest)
	status(t, "no id", hookPostAs(b, token, ui.WebhookDeliveryPath(id.sub.String(), "nope")+"/"+ui.HookRedeliver, fields), http.StatusNotFound)
	status(t, "no subscription id", b.get(ui.WebhookDeliveryPath("nope", id.delivery.String())), http.StatusNotFound)

	st.routes["GET /v1/me"] = answer(200, materialMeJSON(id.me, permReadWebhooks))
	if strings.Contains(b.get(path).page(t).mainText(), "Redeliver") {
		t.Error("a reader: offered the redelivery")
	}
	delivery := "GET /v1/webhook-subscriptions/" + id.sub.String() + "/deliveries/"
	st.routes[delivery] = hookMissing
	status(t, "missing", b.get(path), http.StatusNotFound)
	st.routes[delivery] = hookDenied
	r = b.get(path)
	status(t, "denied", r, http.StatusForbidden)
	holds(t, "denied", r.page(t).mainText(), "The delivery cannot be shown", "Back to the webhooks")
	st.routes[delivery] = hookDown
	if r := b.get(path); r.status < 500 {
		t.Errorf("the API down: got %d", r.status)
	}
}

// TestHookEndpoint: a subscription's endpoint is shown without its query
// and fragment, an ellipsis saying a query was left out.
func TestHookEndpoint(t *testing.T) {
	t.Parallel()
	for raw, want := range map[string]string{"https://a.example/x?k=v#f": "https://a.example/x?…", "https://a.example/x?": "https://a.example/x",
		"https://a.example/x#f?k=v": "https://a.example/x", "https://a.example": "https://a.example"} {
		t.Run(raw, func(t *testing.T) {
			t.Parallel()
			if got := hookEndpoint(raw); got != want {
				t.Errorf("got %q, want %q", got, want)
			}
		})
	}
}

// TestHookWhoamiStubbed: with the person unreadable, every page and
// action answers the API's failure and calls nothing more.
func TestHookWhoamiStubbed(t *testing.T) {
	t.Parallel()
	id := newHookIDs()
	sent := &hookSent{}
	st := hookStubs(t, id, sent)
	_, b, token := stubStack(t, st)
	st.routes["GET /v1/me"] = hookDown
	sub, delivery := ui.WebhookPath(id.sub.String()), ui.WebhookDeliveryPath(id.sub.String(), id.delivery.String())
	for _, path := range []string{ui.WebhooksPath, sub, delivery} {
		if r := b.get(path); r.status < 500 {
			t.Errorf("%s with the person unreadable: got %d", path, r.status)
		}
	}
	fields := url.Values{ui.FieldIdempotency: {uuid.NewString()}, ui.FieldIfMatch: {`"3"`}}
	for _, path := range []string{sub + "/" + ui.HookPause, delivery + "/" + ui.HookRedeliver} {
		if r := hookPostAs(b, token, path, fields); r.status < 500 {
			t.Errorf("%s with the person unreadable: got %d", path, r.status)
		}
	}
	if got := sent.last().path; got != "" {
		t.Errorf("sent %s, want nothing", got)
	}
}
