package db

import (
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// dunningRecipient adds customer $3's address $4 in a company of tenant
// $1, id $2.
const dunningRecipient = `INSERT INTO collections.dunning_recipient (tenant_id, id, legal_entity_id, customer_id, customer_number, email, created_by,
	updated_by) VALUES ($1, $2, '00000000-0000-0000-0000-000000000001', $3, 'BP1', $4, $1, $1)`

// TestDunningRecipientRules (V071, migration 000644): an address is an
// address alone, one per customer and company; the application changes
// the address alone and deletes none.
func TestDunningRecipientRules(t *testing.T) {
	need(t)
	type scene struct{ tenant, id, other, customer uuid.UUID }
	add := func(s scene, email string) stmt { return step(dunningRecipient, s.tenant, s.id, s.customer, email) }
	cases := []struct {
		name string
		run  func(s scene) []stmt
		want string // empty: allowed
	}{
		{"an address", func(s scene) []stmt { return []stmt{add(s, "ap@northwind.example")} }, ""},
		{"no at sign", func(s scene) []stmt { return []stmt{add(s, "northwind")} }, "dunning_recipient_email_check"},
		{"a name with it", func(s scene) []stmt { return []stmt{add(s, "AP <ap@northwind.example>")} }, "dunning_recipient_email_check"},
		{"255 characters", func(s scene) []stmt { return []stmt{add(s, strings.Repeat("a", 243)+"@example.com")} }, "dunning_recipient_email_check"},
		{"no customer number", func(s scene) []stmt {
			return []stmt{step(strings.Replace(dunningRecipient, "'BP1'", "''", 1), s.tenant, s.id, s.customer, "ap@northwind.example")}
		}, "dunning_recipient_customer_number_check"},
		{"a second of the customer", func(s scene) []stmt {
			return []stmt{add(s, "ap@northwind.example"), step(dunningRecipient, s.tenant, s.other, s.customer, "ar@northwind.example")}
		}, "dunning_recipient_once"},
		{"the address changed", func(s scene) []stmt {
			return []stmt{add(s, "ap@northwind.example"),
				step(`UPDATE collections.dunning_recipient SET email = 'ar@northwind.example', version = version + 1 WHERE id = $1`, s.id)}
		}, ""},
		{"the customer changed", func(s scene) []stmt {
			return []stmt{add(s, "ap@northwind.example"), step(`UPDATE collections.dunning_recipient SET customer_id = gen_random_uuid() WHERE id = $1`, s.id)}
		}, "permission denied"},
		{"an address deleted", func(s scene) []stmt {
			return []stmt{add(s, "ap@northwind.example"), step(`DELETE FROM collections.dunning_recipient`)}
		}, "permission denied"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := scene{tenant: id(), id: id(), other: id(), customer: id()}
			err := asApp(t, s.tenant, func(tx pgx.Tx) error { return all(tx, c.run(s)...) })
			if c.want != "" {
				failsWith(t, err, c.want)
				return
			}
			if err != nil {
				t.Fatalf("got %v, want no error", err)
			}
		})
	}
}

// dunningEmailRun is a confirmed run $2 of tenant $1 with notice $3.
var dunningEmailRun = []string{
	`INSERT INTO collections.dunning_run (tenant_id, id, legal_entity_id, key_date, status, currency, notice_count, item_count, overdue_amount,
		created_by, updated_by) VALUES ($1, $2, '00000000-0000-0000-0000-000000000001', '2026-06-30', 'proposed', 'EUR', 1, 1, 10000, $1, $1)`,
	`INSERT INTO collections.dunning_notice (tenant_id, id, dunning_run_id, customer_id, customer_number, level, item_count, overdue_amount)
		VALUES ($1, $3, $2, gen_random_uuid(), 'BP1', 1, 1, 10000)`,
}

// dunningEmail queues notice $3 of run $2 of tenant $1 as e-mail $4.
const dunningEmail = `INSERT INTO collections.dunning_email (tenant_id, id, dunning_run_id, dunning_notice_id, legal_entity_id, customer_id,
	customer_number, recipient, language, subject, body, status, next_attempt_at, created_by, updated_by)
	VALUES ($1, $4, $2, $3, '00000000-0000-0000-0000-000000000001', gen_random_uuid(), 'BP1', 'ap@northwind.example', 'en', 'Reminder', 'Dear',
	'pending', now(), $1, $1)`

// TestDunningEmailRules (V071, migration 000644): an e-mail is one per
// notice; only a pending one is due and only a sent one has gone; a
// failed one names why; what it is for never changes, nor how a sent or
// withdrawn one ended; a failed one goes back to pending from no attempt,
// which alone may change its address and letter; none is deleted.
func TestDunningEmailRules(t *testing.T) {
	need(t)
	type scene struct{ tenant, run, notice, email, other uuid.UUID }
	const set = `UPDATE collections.dunning_email SET %s, version = version + 1 WHERE id = $1`
	upd := func(s scene, what string) stmt { return step(strings.Replace(set, "%s", what, 1), s.email) }
	failed := "status = 'failed', attempts = 1, next_attempt_at = NULL, last_error = 'collections.mail_refused'"
	cases := []struct {
		name string
		run  func(s scene) []stmt
		want string // empty: allowed
	}{
		{"an e-mail", func(s scene) []stmt { return nil }, ""},
		{"a second of the notice", func(s scene) []stmt {
			return []stmt{step(dunningEmail, s.tenant, s.run, s.notice, s.other)}
		}, "dunning_email_once"},
		{"a subject over two lines", func(s scene) []stmt {
			return []stmt{step(strings.Replace(dunningEmail, "'Reminder'", "E'Re\\nminder'", 1), s.tenant, s.run, s.notice, s.other)}
		}, "dunning_email_subject_check"},
		{"pending and not due", func(s scene) []stmt { return []stmt{upd(s, "next_attempt_at = NULL")} }, "dunning_email_pending"},
		{"sent", func(s scene) []stmt {
			return []stmt{upd(s, "status = 'sent', attempts = 1, next_attempt_at = NULL, sent_at = now()")}
		}, ""},
		{"sent without when", func(s scene) []stmt { return []stmt{upd(s, "status = 'sent', attempts = 1, next_attempt_at = NULL")} }, "dunning_email_sent"},
		{"failed", func(s scene) []stmt { return []stmt{upd(s, failed)} }, ""},
		{"failed without why", func(s scene) []stmt {
			return []stmt{upd(s, "status = 'failed', attempts = 1, next_attempt_at = NULL")}
		}, "dunning_email_failed"},
		{"failed queued again", func(s scene) []stmt {
			return []stmt{upd(s, failed), upd(s, "status = 'pending', attempts = 0, next_attempt_at = now(), last_error = NULL, recipient = 'ar@northwind.example'")}
		}, ""},
		{"failed queued again mid-way", func(s scene) []stmt {
			return []stmt{upd(s, failed), upd(s, "status = 'pending', next_attempt_at = now()")}
		}, "what it is for and how it ended stay as recorded"},
		{"the letter changed while pending", func(s scene) []stmt { return []stmt{upd(s, "body = 'Hello'")} },
			"what it is for and how it ended stay as recorded"},
		{"the notice changed", func(s scene) []stmt { return []stmt{upd(s, "customer_number = 'BP2'")} },
			"what it is for and how it ended stay as recorded"},
		{"sent sent again", func(s scene) []stmt {
			return []stmt{upd(s, "status = 'sent', attempts = 1, next_attempt_at = NULL, sent_at = now()"),
				upd(s, "status = 'pending', attempts = 0, next_attempt_at = now(), sent_at = NULL")}
		}, "what it is for and how it ended stay as recorded"},
		{"withdrawn", func(s scene) []stmt { return []stmt{upd(s, "status = 'withdrawn', next_attempt_at = NULL")} }, ""},
		{"withdrawn queued again", func(s scene) []stmt {
			return []stmt{upd(s, "status = 'withdrawn', next_attempt_at = NULL"), upd(s, "status = 'pending', next_attempt_at = now()")}
		}, "what it is for and how it ended stay as recorded"},
		{"an e-mail deleted", func(s scene) []stmt { return []stmt{step(`DELETE FROM collections.dunning_email`)} }, "permission denied"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := scene{tenant: id(), run: id(), notice: id(), email: id(), other: id()}
			setup := []stmt{step(dunningEmailRun[0], s.tenant, s.run), step(dunningEmailRun[1], s.tenant, s.run, s.notice),
				step(dunningEmail, s.tenant, s.run, s.notice, s.email)}
			err := asApp(t, s.tenant, func(tx pgx.Tx) error { return all(tx, append(setup, c.run(s)...)...) })
			if c.want != "" {
				failsWith(t, err, c.want)
				return
			}
			if err != nil {
				t.Fatalf("got %v, want no error", err)
			}
		})
	}
}

// TestDunningEmailsDownRefused (V071, migration 000644): the down refuses,
// rather than drops, an address or an e-mail, reading every tenant's rows.
func TestDunningEmailsDownRefused(t *testing.T) {
	need(t)
	down := migrationNamed(t, "000644_dunning_emails").Down
	tenant, run, notice := id(), id(), id()
	for name, rows := range map[string][]stmt{
		"an address": {step(dunningRecipient, tenant, id(), id(), "ap@northwind.example")},
		"an e-mail": {step(dunningEmailRun[0], tenant, run), step(dunningEmailRun[1], tenant, run, notice),
			step(dunningEmail, tenant, run, notice, id())},
	} {
		t.Run(name, func(t *testing.T) {
			downRefused(t, down, tenant, rows, "dunning e-mails or addresses exist")
		})
	}
}
