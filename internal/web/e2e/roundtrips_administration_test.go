package e2e

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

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

// TestRoundTripsOfWebhooks: a webhook made (refused first for an
// endpoint that is no HTTPS address), its texts changed (refused the same
// way), pinged, paused, resumed, its deliveries replayed (refused first
// for a day that is no date), one delivery queued again, its signing key
// rotated and the webhook deleted. The making and the rotation answer
// with the key on the POST's own page, never a redirect, drawn once
// (answered).
func TestRoundTripsOfWebhooks(t *testing.T) {
	endToEnd(t)
	s := newHooks(t)
	v := visiting(t, s.stack)
	sub := "/webhooks/" + s.sub
	hooks := func(t *testing.T) string {
		t.Helper()
		var out []string
		for _, h := range apiItems(t, s.stack, s.ten.Human, "/v1/webhook-subscriptions") {
			out = append(out, fmt.Sprintf("%v=%v", h["description"], h["status"]))
		}
		slices.Sort(out)
		return strings.Join(out, ",")
	}
	// The page of the webhook the form makes, found by its description.
	payroll := func(t *testing.T) string {
		t.Helper()
		for _, h := range apiItems(t, s.stack, s.ten.Human, "/v1/webhook-subscriptions") {
			if h["description"] == "Payroll feed" {
				return fmt.Sprint("/webhooks/", h["id"])
			}
		}
		t.Fatal("no webhook described Payroll feed")
		return ""
	}
	roundTrip(t, v, trip{route: "POST /webhooks/new", page: "/webhooks/new", form: "hook-form",
		wrong: map[string]string{"url": "http://93.184.216.34/payroll", "description": "Payroll feed", "event_type": "ledger.*"}, field: "url",
		right: map[string]string{"url": "https://93.184.216.34/payroll"},
		read:  hooks, want: "Payroll feed=active,Supplier portal=active", answered: true, answer: signingKeyOnce(v, payroll), done: "Webhook made",
		shown: []string{"https://93.184.216.34/payroll", "Copy the signing key now"}, list: "/webhooks", listed: []string{"Payroll feed"}})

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

	// The delivery and the replay's day come from one instant: a replay
	// from today would find nothing of a delivery made before midnight.
	at := time.Now().UTC()
	event := deliveredEvent(t, s, at)
	replayed := func(t *testing.T) string {
		t.Helper()
		return apiFields(t, s.stack, s.ten.Human, "/v1/webhook-subscriptions/"+s.sub+"/deliveries/"+event, "status", "attempts", "version")
	}
	roundTrip(t, v, trip{route: "POST /webhooks/{id}/replay", page: sub, form: "hook-replay",
		wrong: map[string]string{"since": "yesterday"}, field: "since", right: map[string]string{"since": at.Format(time.DateOnly)},
		read: replayed, want: "status=pending attempts=0 version=2", done: "1 deliveries were queued again.",
		shown: []string{"Ledger feed"}, list: "/webhooks", listed: []string{"Ledger feed"}})

	// One delivered event queued again by hand, made after the replay,
	// which would otherwise queue it too: a delivery still pending, as the
	// setup's ping is, is queued already.
	delivered := deliveredEvent(t, s, at)
	attempts := func(t *testing.T) string {
		t.Helper()
		return apiFields(t, s.stack, s.ten.Human, "/v1/webhook-subscriptions/"+s.sub+"/deliveries/"+delivered, "status", "attempts", "version")
	}
	roundTrip(t, v, trip{route: "POST /webhooks/{id}/deliveries/{delivery}/redeliver", page: sub + "/deliveries/" + delivered, form: "hook-redeliver",
		read: attempts, want: "status=pending attempts=0 version=2", done: "The delivery was queued again.",
		// The page shows what the redelivery reset: pending again, no
		// attempt, no last status and no delivery, where the event had
		// one attempt, a 200 and its time.
		shown: []string{"Webhook delivery Pending", "Attempts 0 Last HTTP status – Next attempt", "Delivered – Recorded"}, list: sub, listed: []string{"Ledger feed"}})

	rotated := func(t *testing.T) string {
		t.Helper()
		_, body := apiRead(t, s.stack, s.ten.Human, "/v1/webhook-subscriptions/"+s.sub)
		_, previous := body["previous_secret_expires_at"]
		return fmt.Sprintf("version=%v previous_key_signs=%v secret_shown=%v", body["version"], previous, body["secret"] != nil)
	}
	roundTrip(t, v, trip{route: "POST /webhooks/{id}/rotate", page: sub, form: "hook-rotate",
		read: rotated, want: "version=5 previous_key_signs=true secret_shown=false", answered: true, answer: signingKeyOnce(v, func(*testing.T) string { return sub }),
		done: "Signing key rotated", shown: []string{"Previous key signs until"}, list: "/webhooks", listed: []string{"Ledger feed"}})

	roundTrip(t, v, trip{route: "POST /webhooks/{id}/delete", page: sub, form: "hook-delete",
		read: held, want: "description=Ledger feed status=deleted version=6", done: "The webhook was deleted.",
		shown: []string{"Ledger feed"}, list: "/webhooks?status=deleted", listed: []string{"Ledger feed"}})
}

// deliveredEvent is a delivery of an organisational unit's event to the
// webhook, which occurred and was delivered once at the endpoint at at:
// a delivery a replay queues again, which a ping's is not. The stack runs
// neither the fan-out nor the dispatcher, so the row holds what a replay
// and a redelivery read (status, attempts, the delivery's time); its body
// is a placeholder, never sent, and its version the first, where the
// dispatcher's claim and record would have raised it.
func deliveredEvent(t *testing.T, s hookData, at time.Time) string {
	t.Helper()
	id, event := uuid.NewString(), uuid.NewString()
	pgtest.Exec(t, `INSERT INTO integration.webhook_delivery (tenant_id, id, subscription_id, event_id, type, subject, occurred_at, body,
		status, attempts, last_status, delivered_at) VALUES ($1, $2, $3, $4, 'com.example.erp.tenancy.org_unit_created.v1', $4, $5, '{}',
		'delivered', 1, 200, $5)`, s.ten.ID, id, s.sub, event, at)
	return id
}

// signingKeyOnce checks the page a webhook's making or rotation answers
// with: its signing key, whsec_ and more, in the field drawn to copy it,
// and nowhere else on the page; nor, afterwards, on the webhooks' list or
// on the webhook's own page, the address hook gives.
func signingKeyOnce(v *visitor, hook func(t *testing.T) string) func(t *testing.T, r reply) {
	return func(t *testing.T, r reply) {
		t.Helper()
		field := byID(r.doc, "hook-signing-key")
		if field == nil {
			t.Fatalf("%s: got no signing key field (%s)", r.url.Path, mainText(r))
		}
		key := attrValue(field, "value")
		if !strings.HasPrefix(key, "whsec_") || len(key) <= len("whsec_") {
			t.Fatalf("%s: got signing key %q, want whsec_ and the key", r.url.Path, key)
		}
		if n := strings.Count(r.body, key); n != 1 {
			t.Errorf("%s: the signing key is on the page %d times, want once", r.url.Path, n)
		}
		for _, path := range []string{"/webhooks", hook(t)} {
			later := v.in(t).get(path)
			shows(t, later)
			if strings.Contains(later.body, key) {
				t.Errorf("%s: got the signing key on the page afterwards, want it drawn once", path)
			}
		}
	}
}

// TestRoundTripsOfConnectors: a bank's SFTP connector made (refused
// first without its name), the SAP connector's page size changed (refused
// first for a size that is no number), disabled for a reason (refused
// first without one) and enabled again.
func TestRoundTripsOfConnectors(t *testing.T) {
	endToEnd(t)
	c := newConnectors(t)
	v := visiting(t, c.stack)
	banks := func(t *testing.T) string {
		t.Helper()
		var out []string
		for _, it := range apiItems(t, c.stack, c.ten.Human, "/v1/connectors?kind=bank_sftp") {
			out = append(out, fmt.Sprintf("%v %v %v", it["name"], it["status"], it["settings"]))
		}
		return strings.Join(out, ",")
	}
	key := "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl"
	roundTrip(t, v, trip{route: "POST /connectors/new", page: "/connectors/new?kind=bank_sftp", form: "conn-form",
		wrong: map[string]string{"name": "", "vault_ref": c.ref, "set_host": "sftp.bank.example.com", "set_user": "acme", "set_host_key": key,
			"set_directory": "/outgoing"}, field: "name", right: map[string]string{"name": "House bank"},
		read: banks, want: "House bank active map[directory:/outgoing host:sftp.bank.example.com host_key:" + key + " user:acme]",
		done: "The connector is created and active.", shown: []string{"House bank", "sftp.bank.example.com"}, list: "/connectors", listed: []string{"House bank"}})

	sap := "/connectors/" + c.sap
	held := func(t *testing.T) string {
		t.Helper()
		return apiFields(t, c.stack, c.ten.Human, "/v1"+sap, "name", "status", "settings", "version")
	}
	roundTrip(t, v, trip{route: "POST /connectors/{id}/edit", page: sap + "/edit", form: "conn-form",
		wrong: map[string]string{"name": "S4 production", "set_page_size": "lots"}, field: "set_page_size", right: map[string]string{"set_page_size": "200"},
		read: held, want: "name=S4 production status=active settings=map[base_url:https://s4.example.com client:100 page_size:200] version=2",
		done: "The connector is changed.", shown: []string{"S4 production"}, list: "/connectors"})

	roundTrip(t, v, trip{route: "POST /connectors/{id}/disable", page: sap, form: "conn-disable",
		wrong: map[string]string{"comment": ""}, field: "comment", right: map[string]string{"comment": "Supplier change"},
		read: held, want: "name=S4 production status=disabled settings=map[base_url:https://s4.example.com client:100 page_size:200] version=3",
		done: "The connector is disabled.", shown: []string{"S4 production"}, list: "/connectors", listed: []string{"S4 production", "Disabled"}})

	roundTrip(t, v, trip{route: "POST /connectors/{id}/enable", page: sap, form: "conn-enable",
		read: held, want: "name=S4 production status=active settings=map[base_url:https://s4.example.com client:100 page_size:200] version=4",
		done: "The connector is enabled.", shown: []string{"S4 production"}, list: "/connectors", listed: []string{"S4 production", "Active"}})
}

// TestRoundTripsOfChangeRequests: a change request proposed from the
// active configuration (refused first without its title) that renames
// an account, a cosmetic change needing no approval, submitted and
// activated; and a draft's texts changed (refused first without its
// title), simulated and withdrawn (refused first without the reason).
func TestRoundTripsOfChangeRequests(t *testing.T) {
	endToEnd(t)
	s := newChangeReqs(t, "config.change.activate")
	v := visiting(t, s.stack)
	who := s.ten.Human
	titled := func(t *testing.T) string {
		t.Helper()
		var out []string
		for _, c := range apiItems(t, s.stack, who, "/v1/change-requests?page_size=100") {
			if c["title"] == "Rename the bank account" {
				out = append(out, fmt.Sprintf("%v %v", c["status"], c["id"]))
			}
		}
		return strings.Join(out, ",")
	}
	var active string
	for _, fl := range formOf(t, v.get("/change-requests/new"), "changereq-form").fields {
		if fl.name == "proposed" {
			active = fl.value
		}
	}
	proposed := strings.Replace(active, `"name": "Bank - Operating"`, `"name": "Bank - Operating USD"`, 1)
	if proposed == active {
		t.Fatal("the active configuration names no account Bank - Operating")
	}
	created := func(t *testing.T) string {
		t.Helper()
		status, _, _ := strings.Cut(titled(t), " ")
		return status
	}
	roundTrip(t, v, trip{route: "POST /change-requests/new", page: "/change-requests/new", form: "changereq-form",
		wrong: map[string]string{"title": "", "rationale": "The bank's own name", "proposed": proposed}, field: "title",
		right: map[string]string{"title": "Rename the bank account"},
		read:  created, want: "draft", done: "The draft was created.",
		shown: []string{"Rename the bank account", "Bank - Operating USD"}, list: "/change-requests", listed: []string{"Rename the bank account"}})

	_, id, _ := strings.Cut(titled(t), " ")
	request := "/change-requests/" + id
	state := func(t *testing.T) string {
		t.Helper()
		return apiFields(t, s.stack, who, "/v1"+request, "status", "version")
	}
	roundTrip(t, v, trip{route: "POST /change-requests/{id}/submit", page: request, form: "changereq-submit",
		read: state, want: "status=approved version=2", done: "The request was submitted.",
		shown: []string{"Rename the bank account"}, list: "/change-requests?status=approved", listed: []string{"Rename the bank account"}})

	roundTrip(t, v, trip{route: "POST /change-requests/{id}/activate", page: request, form: "changereq-activate",
		read: state, want: "status=active version=3", done: "The configuration was activated for every company.",
		shown: []string{"Rename the bank account"}, list: "/change-requests?status=active", listed: []string{"Rename the bank account"}})

	draft := "/change-requests/" + s.draft
	texts := func(t *testing.T) string {
		t.Helper()
		return apiFields(t, s.stack, who, "/v1"+draft, "title", "rationale", "status", "version")
	}
	roundTrip(t, v, trip{route: "POST /change-requests/{id}/edit", page: draft + "/edit", form: "changereq-form",
		wrong: map[string]string{"title": "", "rationale": "Second pass"}, field: "title", right: map[string]string{"title": "Review the limits"},
		read: texts, want: "title=Review the limits rationale=Second pass status=draft version=2", done: "The draft was saved.",
		shown: []string{"Review the limits", "Second pass"}, list: "/change-requests", listed: []string{"Review the limits"}})

	simulations := func(t *testing.T) string {
		t.Helper()
		return fmt.Sprintf("simulations=%d", len(apiItems(t, s.stack, who, "/v1/operations?kind=config.simulate")))
	}
	roundTrip(t, v, trip{route: "POST /change-requests/{id}/simulate", page: draft, form: "changereq-simulate",
		read: simulations, want: "simulations=1", done: "The simulation is running",
		detail: draft, shown: []string{"Review the limits"}, list: "/change-requests", listed: []string{"Review the limits"}})

	roundTrip(t, v, trip{route: "POST /change-requests/{id}/withdraw", page: draft, form: "changereq-withdraw",
		wrong: map[string]string{"reason": ""}, field: "reason", right: map[string]string{"reason": "Not needed this year"},
		read: texts, want: "title=Review the limits rationale=Second pass status=withdrawn version=3", done: "The request was withdrawn.",
		shown: []string{"Review the limits"}, list: "/change-requests?status=withdrawn", listed: []string{"Review the limits"}})
}

// TestRoundTripsOfRegressionSuites: a regression suite captured under
// the active configuration (refused first for a window that is no
// number).
func TestRoundTripsOfRegressionSuites(t *testing.T) {
	endToEnd(t)
	s := newChangeReqs(t, "config.change.activate")
	v := visiting(t, s.stack)
	suites := func(t *testing.T) string {
		t.Helper()
		var out []string
		for _, it := range apiItems(t, s.stack, s.ten.Human, "/v1/regression-suites") {
			if it["name"] == "Before the year end" {
				out = append(out, fmt.Sprintf("%v %v", it["window_days"], it["case_count"]))
			}
		}
		return strings.Join(out, ",")
	}
	roundTrip(t, v, trip{route: "POST /regression-suites/new", page: "/regression-suites/new", form: "changereq-suite-form",
		wrong: map[string]string{"name": "Before the year end", "window_days": "a month", "allow_empty": "true"}, field: "window_days",
		right: map[string]string{"window_days": "30"},
		read:  suites, want: "30 0", done: "The suite was captured under the active configuration.",
		shown: []string{"Before the year end"}, list: "/regression-suites", listed: []string{"Before the year end"}})
}

// TestRoundTripsOfOrgUnits: a new plant of company 2000 (a create refused
// first without its name), its name changed (an edit at the version
// read, refused first without one), and the decisions its status allows
// in turn: activated and unblocked (buttons), blocked (with the reason it
// needs).
func TestRoundTripsOfOrgUnits(t *testing.T) {
	endToEnd(t)
	o := newOrgUnits(t)
	v := visiting(t, o.stack)
	byCode := func(t *testing.T) map[string]any {
		t.Helper()
		for _, u := range apiItems(t, o.stack, o.ten.Human, "/v1/org-units?page_size=100") {
			if u["code"] == "P200" {
				return u
			}
		}
		return nil
	}
	created := func(t *testing.T) string {
		t.Helper()
		u := byCode(t)
		if u == nil {
			return "none"
		}
		return fmt.Sprintf("%v %v %v", u["kind"], u["name"], u["status"])
	}
	roundTrip(t, v, trip{route: "POST /org-units/new", page: "/org-units/new", form: "orgunit-new",
		wrong: map[string]string{"legal_entity_id": o.company, "kind": "plant", "code": "P200", "name": ""}, field: "name",
		right: map[string]string{"name": "Harbour plant"},
		read:  created, want: "plant Harbour plant inactive", done: "The org unit is created, inactive.",
		shown: []string{"P200", "Harbour plant"}, list: "/org-units", listed: []string{"P200", "Harbour plant"}})

	unit := "/org-units/" + fmt.Sprint(byCode(t)["id"])
	held := func(t *testing.T) string {
		t.Helper()
		return apiFields(t, o.stack, o.ten.Human, "/v1"+unit, "name", "status", "version")
	}
	roundTrip(t, v, trip{route: "POST /org-units/{id}/edit", page: unit + "/edit", form: "orgunit-form",
		wrong: map[string]string{"name": ""}, field: "name", right: map[string]string{"name": "Harbour plant Hamburg"},
		read: held, want: "name=Harbour plant Hamburg status=inactive version=2", done: "The org unit is changed.",
		shown: []string{"Harbour plant Hamburg"}, list: "/org-units", listed: []string{"Harbour plant Hamburg"}})
	roundTrip(t, v, trip{route: "POST /org-units/{id}/activate", page: unit, form: "orgunit-activate",
		read: held, want: "name=Harbour plant Hamburg status=active version=3", done: "The org unit is active.",
		shown: []string{"Harbour plant Hamburg"}, list: "/org-units?status=active", listed: []string{"Harbour plant Hamburg"}})
	roundTrip(t, v, trip{route: "POST /org-units/{id}/block", page: unit, form: "orgunit-block",
		wrong: map[string]string{"comment": ""}, field: "comment", right: map[string]string{"comment": "Flood damage"},
		read: held, want: "name=Harbour plant Hamburg status=blocked version=4", done: "The org unit is blocked.",
		shown: []string{"Harbour plant Hamburg"}, list: "/org-units?status=blocked", listed: []string{"Harbour plant Hamburg"}})
	roundTrip(t, v, trip{route: "POST /org-units/{id}/unblock", page: unit, form: "orgunit-unblock",
		read: held, want: "name=Harbour plant Hamburg status=active version=5", done: "The org unit is unblocked.",
		shown: []string{"Harbour plant Hamburg"}, list: "/org-units?status=active", listed: []string{"Harbour plant Hamburg"}})
}

// TestRoundTripsOfApprovals: a requisition's request approved with a
// comment (refused first for one longer than 2,000 characters), which
// keeps it waiting for a further approval its policy asks for; a
// partner change's rejected (refused first without the reason), each by
// the approver from the request's page, and another partner change's
// withdrawn by its requester (refused first without why).
func TestRoundTripsOfApprovals(t *testing.T) {
	endToEnd(t)
	s := newApprovals(t)
	decided := func(id uuid.UUID) func(t *testing.T) string {
		return func(t *testing.T) string {
			t.Helper()
			return apiFields(t, s.stack, s.f.Approver, "/v1/approval-requests/"+id.String(), "status", "version")
		}
	}
	titleOf := func(id uuid.UUID) string {
		return strings.TrimPrefix(apiFields(t, s.stack, s.f.Approver, "/v1/approval-requests/"+id.String(), "title"), "title=")
	}
	v := visiting(t, s.stack)
	request := "/approvals/" + s.requisition.String()
	title := titleOf(s.requisition)
	roundTrip(t, v, trip{route: "POST /approvals/{id}/approve", page: request, form: request + "/approve",
		wrong: map[string]string{"comment": strings.Repeat("Checked. ", 223)}, field: "comment", right: map[string]string{"comment": "Checked against the budget"},
		read: decided(s.requisition), want: "status=pending version=2", done: "You approved the request.",
		detail: request, shown: []string{title, "Checked against the budget"}, list: "/approvals?view=all&status=pending", listed: []string{title}})

	partner := "/approvals/" + s.partner.String()
	title = titleOf(s.partner)
	roundTrip(t, v, trip{route: "POST /approvals/{id}/reject", page: partner, form: partner + "/reject",
		wrong: map[string]string{"comment": ""}, field: "comment", right: map[string]string{"comment": "Duplicate of an existing supplier"},
		read: decided(s.partner), want: "status=rejected version=2", done: "You rejected the request.",
		detail: partner, shown: []string{title, "Duplicate of an existing supplier"}, list: "/approvals?view=all&status=rejected", listed: []string{title}})

	s.signInAs(s.requester)
	mine := "/approvals/" + s.more[0].String()
	title = titleOf(s.more[0])
	roundTrip(t, visiting(t, s.stack), trip{route: "POST /approvals/{id}/cancel", page: mine, form: mine + "/cancel",
		wrong: map[string]string{"comment": ""}, field: "comment", right: map[string]string{"comment": "Bought through the framework contract"},
		read: decided(s.more[0]), want: "status=cancelled version=2", done: "You withdrew your request.",
		detail: mine, shown: []string{title}, list: "/approvals?view=mine&status=cancelled", listed: []string{title}})
}
