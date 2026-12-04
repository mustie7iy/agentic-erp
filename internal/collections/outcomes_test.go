package collections_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/collections"
	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
)

// retired is the active flag of a retired contact outcome.
var retired = new(bool)

// configuredOutcomes are a tenant's contact outcomes (T76k): two in use
// and one retired; T76g's fixed outcomes are not among them.
var configuredOutcomes = []config.ContactOutcome{{Code: "callback", Name: "Call back requested"}, {Code: "promised", Name: "Promised to pay"},
	{Code: "emailed", Name: "Emailed", Active: retired}}

// withOutcomes is the collections tests' configuration with the
// configured contact outcomes.
func withOutcomes(doc *config.Config) {
	dunning(doc)
	doc.Collections.ContactOutcomes = configuredOutcomes
}

// TestConfiguredContactOutcomes (T76k acceptance): with outcomes
// configured, a contact names an active one and reads back with its name,
// which the worklist shows with the customer's last contact and the audit
// record keeps; a fixed outcome the tenant did not configure is unknown,
// a retired one refused, each naming outcome.
func TestConfiguredContactOutcomes(t *testing.T) {
	e := setupWith(t, withOutcomes)
	e.story(t)
	got, _ := e.Must(201, "POST", "/v1/customer-contacts", contactOf(e.DE, e.north, "2026-06-29T09:00:00Z", "callback", ""), "")
	if g, w := fields(t, got, "outcome", "outcome_name"), "outcome callback, outcome_name Call back requested"; g != w {
		t.Errorf("the contact: got %s, want %s", g, w)
	}
	rows, _ := e.listed(t, keyDate)
	if g, w := fields(t, rows[e.north.String()], "last_contact_outcome", "last_contact_outcome_name"),
		"last_contact_outcome callback, last_contact_outcome_name Call back requested"; g != w {
		t.Errorf("Northwind on the worklist: got %s, want %s", g, w)
	}
	if row := rows[e.south.String()]; row["last_contact_outcome_name"] != nil {
		t.Errorf("Southwind, never contacted: got last_contact_outcome_name %v, want none", row["last_contact_outcome_name"])
	}
	var audited string
	pgtest.Scan(t, `SELECT detail->>'outcome_name' FROM audit.audit_event WHERE tenant_id = $1 AND action = 'collections.customer_contact.record'`,
		[]any{e.Tenant.ID}, &audited)
	if audited != "Call back requested" {
		t.Errorf("the audit record's outcome name: got %q, want Call back requested", audited)
	}
	for _, c := range []struct{ name, outcome, code, detail string }{
		{"a fixed outcome not configured", "reached", "collections.unknown_outcome", `"reached" is no outcome of a contact; the outcomes are callback, promised.`},
		{"a retired outcome", "emailed", "collections.outcome_retired", `The outcome "emailed" (Emailed) is retired`},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := e.In(t).Problem(422, c.code, "POST", "/v1/customer-contacts", contactOf(e.DE, e.north, "2026-06-29T10:00:00Z", c.outcome, ""), "")
			if !strings.Contains(mustJSON(t, p["errors"]), `"field":"outcome"`) {
				t.Errorf("errors: got %v, want one naming outcome", p["errors"])
			}
			if d, _ := p["detail"].(string); !strings.HasPrefix(d, c.detail) {
				t.Errorf("detail: got %q, want it to start %q", d, c.detail)
			}
		})
	}
}

// changingOutcomes is the active configuration with the contact outcomes
// the test sets in turn, as an activation would change them.
type changingOutcomes struct {
	collections.Settings
	outcomes []config.ContactOutcome
}

func (c *changingOutcomes) Document(ctx context.Context) (*config.Config, int32, error) {
	doc, v, err := c.Settings.Document(ctx)
	if err == nil {
		doc.Collections.ContactOutcomes = c.outcomes
	}
	return doc, v, err
}

// TestContactOutcomeNamesKept (T76k): a contact keeps its outcome and its
// name as recorded. One recorded while the tenant configures no outcomes
// stores no name and reads T76g's fixed name; once outcomes are
// configured, renamed and retired, the contacts recorded before read as
// they were, each new contact takes the name as it is then, and the
// worklist shows the last contact's.
func TestContactOutcomeNamesKept(t *testing.T) {
	e := setup(t)
	e.story(t)
	h := endpoints(t)
	settings := &changingOutcomes{Settings: h.Settings}
	h.Settings = settings
	at := time.Date(2026, 6, 29, 9, 0, 0, 0, time.UTC)
	record := func(outcome string) collections.Contact {
		t.Helper()
		var c collections.Contact
		if err := apitest.Committed(t, e.Tenant, e.Tenant.Human, func(ctx context.Context) error {
			var err error
			c, err = h.RecordContact(ctx, collections.ContactInput{LegalEntityID: e.DE, CustomerID: e.north, ContactedAt: at, Outcome: outcome})
			return err
		}); err != nil {
			t.Fatalf("record %s: %v", outcome, err)
		}
		at = at.Add(time.Hour)
		return c
	}
	fixed := record("left_message")
	settings.outcomes = []config.ContactOutcome{{Code: "left_message", Name: "Voicemail left"}, {Code: "callback", Name: "Call back requested"}}
	voicemail, callback := record("left_message"), record("callback")
	settings.outcomes = []config.ContactOutcome{{Code: "left_message", Name: "Voicemail left", Active: retired}, {Code: "callback", Name: "Asked to call back"}}
	asked := record("callback")
	stored := map[uuid.UUID]*string{}
	for _, c := range []collections.Contact{fixed, voicemail, callback, asked} {
		var name *string
		pgtest.Scan(t, `SELECT outcome_name FROM collections.customer_contact WHERE id = $1`, []any{c.ID}, &name)
		stored[c.ID] = name
	}
	for _, c := range []struct {
		name    string
		contact collections.Contact
		want    string
		stored  bool
	}{
		{"recorded with no outcomes configured", fixed, "left_message Message left", false},
		{"configured under the same code", voicemail, "left_message Voicemail left", true},
		{"configured", callback, "callback Call back requested", true},
		{"after the rename", asked, "callback Asked to call back", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			var read collections.Contact
			if err := e.inRequest(t, func(ctx context.Context) error {
				var err error
				read, err = collections.GetContact(ctx, c.contact.ID)
				return err
			}); err != nil {
				t.Fatal(err)
			}
			if g := read.Outcome + " " + read.OutcomeName; g != c.want {
				t.Errorf("read back: got %s, want %s", g, c.want)
			}
			if g := c.contact.Outcome + " " + c.contact.OutcomeName; g != c.want {
				t.Errorf("as recorded: got %s, want %s", g, c.want)
			}
			if got := stored[c.contact.ID] != nil; got != c.stored {
				t.Errorf("a name stored: got %v, want %v", got, c.stored)
			}
		})
	}
	rows, _ := e.listed(t, keyDate)
	if g, w := fields(t, rows[e.north.String()], "last_contact_outcome", "last_contact_outcome_name"),
		"last_contact_outcome callback, last_contact_outcome_name Asked to call back"; g != w {
		t.Errorf("Northwind on the worklist: got %s, want %s", g, w)
	}
	err := e.inRequest(t, func(ctx context.Context) error {
		_, err := h.RecordContact(ctx, collections.ContactInput{LegalEntityID: e.DE, CustomerID: e.north, ContactedAt: at, Outcome: "left_message"})
		return err
	})
	if p := problem.From(err); p.Code != "collections.outcome_retired" {
		t.Errorf("left_message once retired: got %v, want collections.outcome_retired", err)
	}
}

// noConfiguration is a tenant without an active configuration.
type noConfiguration struct{ collections.Settings }

func (noConfiguration) Document(context.Context) (*config.Config, int32, error) {
	return nil, 0, problem.Conflict("config.not_bootstrapped", "The tenant has no configuration yet.")
}

// TestContactOutcomesWithoutConfiguration (T76k): a tenant without an
// active configuration records no contact, as a resubmission date would
// need its company's day: 409 config.not_bootstrapped, wrapped.
func TestContactOutcomesWithoutConfiguration(t *testing.T) {
	e := setup(t)
	h := endpoints(t)
	h.Settings = noConfiguration{h.Settings}
	err := e.inRequest(t, func(ctx context.Context) error {
		_, err := h.RecordContact(ctx, collections.ContactInput{LegalEntityID: e.DE, CustomerID: e.north, ContactedAt: time.Date(2026, 6, 29, 9, 0, 0, 0,
			time.UTC), Outcome: "reached"})
		return err
	})
	var p *problem.Problem
	if !errors.As(err, &p) || p.Code != "config.not_bootstrapped" || !strings.Contains(err.Error(), "collections: contact outcomes") {
		t.Errorf("got %v, want config.not_bootstrapped wrapped by collections: contact outcomes", err)
	}
}
