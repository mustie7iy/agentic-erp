package web

import (
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// hookRealURL is a public address written as an IP literal, so the API's
// check at write time needs no DNS; its query stands for the endpoint's
// own key, which no page may show.
const hookRealURL = "https://93.184.216.34/erp?code=kept-out-of-pages"

// hookSigningKeys finds signing keys in a page. A test names how many it
// found, never the key: a failure message must not carry it.
var hookSigningKeys = regexp.MustCompile(`whsec_[A-Za-z0-9+/=]+`)

// TestWebhooks: against the real API, the approver makes a webhook (its
// signing key shown once on the answer and on no other page), changes
// it, pings it and redelivers the ping, pauses and resumes it, replays
// today's deliveries, rotates its key and deletes it. Each route calls
// only the operations its inventory lists.
func TestWebhooks(t *testing.T) {
	t.Parallel()
	s := newStack(t, stackOptions{permissions: []string{permReadWebhooks, permHookManage}, seed: func(fixture.Env) {}})
	b := s.browser()
	b.signIn()
	rec := recordCalls(t, s)
	get := func(route, path string, wants ...string) page {
		t.Helper()
		r := b.get(path)
		status(t, path, r, http.StatusOK)
		p := r.page(t)
		holds(t, path, p.mainText(), wants...)
		if strings.Contains(p.raw, "kept-out-of-pages") || hookSigningKeys.MatchString(p.raw) {
			t.Errorf("%s: shows the endpoint's query or a signing key", path)
		}
		inventoried(t, route, rec.take())
		return p
	}
	post := func(route, action string, v url.Values, done string) string {
		t.Helper()
		r := b.do(http.MethodPost, action, v)
		if r.status != http.StatusSeeOther || !strings.Contains(r.location(), "done="+done) {
			t.Fatalf("%s: got %d to %q, want 303 saying %s", route, r.status, r.location(), done)
		}
		inventoried(t, route, rec.take())
		return r.location()
	}
	get("GET /webhooks", ui.WebhooksPath, "No webhook here", "New webhook")
	newPage := get("GET /webhooks/new", ui.NewWebhookPath, "Every ledger event", "Create the webhook")
	if n := len(newPage.raw); n > 100_000 {
		t.Errorf("the new webhook's form weighs %d bytes, want under 100 KB", n)
	}
	form := newPage.form(ui.NewWebhookPath)
	r := b.do(http.MethodPost, ui.NewWebhookPath, url.Values{"csrf_token": {field(form, "csrf_token")}, ui.FieldIdempotency: {field(form, ui.FieldIdempotency)},
		ui.FieldHookURL: {hookRealURL}, ui.FieldHookDescription: {"Supplier portal"},
		ui.FieldHookEvent: {"ledger.*", "com.example.erp.tenancy.org_unit_created.v1"}})
	if n := len(hookSigningKeys.FindAllString(r.body, -1)); r.status != http.StatusOK || n != 1 || r.location() != "" {
		t.Fatalf("made: got %d with %d signing keys, location %q; want 200 with the key once, on the answer", r.status, n, r.location())
	}
	inventoried(t, "POST /webhooks/new", rec.take())
	var sub string
	for link := range linksOf(r.page(t)) {
		if id, ok := strings.CutPrefix(link, ui.WebhooksPath+"/"); ok && !strings.Contains(id, "/") && id != "new" {
			sub = id
		}
	}
	if sub == "" {
		t.Fatal("made: no link to the webhook on the key's page")
	}
	path := ui.WebhookPath(sub)
	get("GET /webhooks", ui.WebhooksPath, "Supplier portal", "https://93.184.216.34/erp?…", "Active")
	doc := get("GET /webhooks/{id}", path, "Supplier portal", "ledger.*", "No delivery here")

	edit := ui.WebhookEditPath(sub)
	ef := get("GET /webhooks/{id}/edit", edit, "Leave it empty to keep https://93.184.216.34/erp?…").form(edit)
	v := values(ef, "")
	v.Del("comment")
	v[ui.FieldHookDescription], v[ui.FieldHookEvent] = []string{"Supplier portal (production)"}, []string{"ledger.*", "tax.*"}
	get("GET /webhooks/{id}", post("POST /webhooks/{id}/edit", edit, v, "updated"), "The webhook was changed.", "Supplier portal (production)", "tax.*")

	act := func(verb, done string, more ...string) string {
		t.Helper()
		doc = get("GET /webhooks/{id}", path)
		action := path + "/" + verb
		fv := values(doc.form(action), "")
		fv.Del("comment")
		for i := 0; i+1 < len(more); i += 2 {
			fv.Set(more[i], more[i+1])
		}
		return post("POST /webhooks/{id}/"+verb, action, fv, done)
	}
	delivery := act(ui.HookPing, ui.HookPing)
	dp := get("GET /webhooks/{id}/deliveries/{delivery}", delivery, "The ping was queued", "Redeliver")
	redeliver := strings.TrimSuffix(delivery, "?done=ping") + "/" + ui.HookRedeliver
	rv := values(dp.form(redeliver), "")
	rv.Del("comment")
	get("GET /webhooks/{id}/deliveries/{delivery}", post("POST /webhooks/{id}/deliveries/{delivery}/redeliver", redeliver, rv, ui.HookRedeliver),
		"The delivery was queued again.")
	get("GET /webhooks/{id}", act(ui.HookPause, ui.HookPause), "The webhook was paused.", "Paused", "Resume")
	get("GET /webhooks/{id}", act(ui.HookResume, ui.HookResume), "The webhook was resumed.", "Active", "Pause")
	today := time.Now().UTC().Format(time.DateOnly)
	get("GET /webhooks/{id}", act(ui.HookReplay, ui.HookReplay, ui.FieldHookSince, today), "deliveries were queued again.")
	get("GET /webhooks/{id}", ui.WebhookFor(sub)(url.Values{ui.FieldStatus: {"pending"}, ui.FieldHookSince: {today}}), "webhook.ping")

	doc = get("GET /webhooks/{id}", path)
	rotate := path + "/" + ui.HookRotate
	rotv := values(doc.form(rotate), "")
	rotv.Del("comment")
	r = b.do(http.MethodPost, rotate, rotv)
	if n := len(hookSigningKeys.FindAllString(r.body, -1)); r.status != http.StatusOK || n != 1 || !strings.Contains(r.body, "Previous key signs until") {
		t.Fatalf("rotated: got %d with %d signing keys; want 200 with the new key once and the previous key's end", r.status, n)
	}
	inventoried(t, "POST /webhooks/{id}/rotate", rec.take())
	r = b.do(http.MethodPost, rotate, rotv)
	if r.status != http.StatusSeeOther || !strings.HasSuffix(r.location(), "done=rotated_again") {
		t.Errorf("rotated again by the same form: got %d to %q, want the page saying the key was shown", r.status, r.location())
	}
	rec.take()
	get("GET /webhooks/{id}", act(ui.HookDelete, ui.HookDelete), "The webhook was deleted.", "This webhook is deleted")
	get("GET /webhooks", ui.WebhooksFor(url.Values{ui.FieldStatus: {"deleted"}}), "Supplier portal (production)")
}
