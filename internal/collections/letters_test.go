package collections_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/collections"
	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// lettered is dunning with company 2000's letters of level 1 in English
// and German.
func lettered(doc *config.Config) {
	dunning(doc)
	doc.Company("2000").Dunning.Letters = []config.DunningLetter{
		{Level: 1, Language: "en", Subject: "Reminder {level}: {customer_number}",
			Body: "To {customer_name} from {company_name} on {key_date}:\n{items}\n\tOverdue {overdue_amount}, charge {charge_amount}, " +
				"interest {interest_amount}, total {total_amount}."},
		{Level: 1, Language: "de", Subject: "Mahnung {level}", Body: "Sehr geehrte Damen und Herren von {customer_name},\n{items}"},
	}
}

// letterOf reads the letter of the run's notice of the customer.
func (e env) letterOf(t *testing.T, run string, customer uuid.UUID) map[string]any {
	t.Helper()
	page, _ := e.Must(200, "GET", "/v1/dunning-runs/"+run+"/notices?customer_id="+customer.String(), "", "")
	notices := objects(t, page, "items")
	if len(notices) != 1 {
		t.Fatalf("notices of %s: got %d, want 1", customer, len(notices))
	}
	letter, _ := e.Must(200, "GET", "/v1/dunning-runs/"+run+"/notices/"+apitest.String(t, notices[0], "id")+"/letter", "", "")
	return letter
}

// TestDunningLetterWritten (V071 slice 1): a notice is written out in the
// company's letter for its level in the customer's language, else in the
// level's first letter, with the notice's values in place of the
// placeholders and an item line per item; a company without letters
// writes with the shipped text; reading it changes nothing.
func TestDunningLetterWritten(t *testing.T) {
	e := setupWith(t, lettered)
	entries := e.story(t)
	pgtest.Exec(t, `UPDATE partner.business_partner SET language = 'de', version = version + 1 WHERE tenant_id = $1 AND id = $2`, e.Tenant.ID, e.north)
	pgtest.Exec(t, `UPDATE partner.business_partner SET language = 'fr', version = version + 1 WHERE tenant_id = $1 AND id = $2`, e.Tenant.ID, e.south)
	started, _ := e.Must(201, "POST", "/v1/dunning-runs", run(e.DE, keyDate), "")
	id := apitest.String(t, started, "id")
	audits := e.audits(t)

	north := e.letterOf(t, id, e.north)
	for f, want := range map[string]any{"dunning_run_id": id, "customer_id": e.north.String(), "customer_number": "BP70000002", "level": float64(1),
		"language": "de", "source": "configured", "subject": "Mahnung 1",
		"body": "Sehr geehrte Damen und Herren von Northwind Traders,\n" +
			entries[0].DocumentNumber + "  CI-A  2026-03-31  91  100.00 EUR\n" + entries[1].DocumentNumber + "  CI-B  2026-06-25  5  50.00 EUR"} {
		if north[f] != want {
			t.Errorf("Northwind's letter, %s: got %q, want %q", f, north[f], want)
		}
	}
	// Southwind writes in French, which the company has no letter in: the level's first, English.
	south := e.letterOf(t, id, e.south)
	for f, want := range map[string]any{"language": "en", "source": "configured", "subject": "Reminder 1: BP70000001",
		"body": "To Southwind Ltd from Acme GmbH on 2026-06-30:\n" + entries[7].DocumentNumber + "  CI-USD  2026-04-30  61  200.00 USD\n" +
			"\tOverdue 160.00 EUR, charge 0.00 EUR, interest 0.00 EUR, total 160.00 EUR."} {
		if south[f] != want {
			t.Errorf("Southwind's letter, %s: got %q, want %q", f, south[f], want)
		}
	}
	if after := e.audits(t); after != audits {
		t.Errorf("audit records after reading letters: got %d, want %d: reading changes nothing", after, audits)
	}
}

// audits counts the tenant's audit records.
func (e env) audits(t *testing.T) int {
	t.Helper()
	var n int
	pgtest.Scan(t, `SELECT count(*) FROM audit.audit_event WHERE tenant_id = $1`, []any{e.Tenant.ID}, &n)
	return n
}

// TestDunningLetterShipped: a company without a letter for a notice's
// level writes with the product's shipped English text.
func TestDunningLetterShipped(t *testing.T) {
	e := setup(t)
	entries := e.story(t)
	started, _ := e.Must(201, "POST", "/v1/dunning-runs", run(e.DE, keyDate), "")
	south := e.letterOf(t, apitest.String(t, started, "id"), e.south)
	want := "Dear Southwind Ltd,\n\nAccording to our records, the following items of your account BP70000001 were overdue on 2026-06-30:\n\n" +
		"Document  Reference  Due date  Days overdue  Amount\n" + entries[7].DocumentNumber + "  CI-USD  2026-04-30  61  200.00 USD\n\n" +
		"Overdue amount: 160.00 EUR\nDunning charge: 0.00 EUR\nInterest: 0.00 EUR\nTotal due: 160.00 EUR\n\n" +
		"Please pay the total due without delay. If you have paid in the meantime, please disregard this reminder.\n\nYours faithfully,\nAcme GmbH"
	for f, want := range map[string]any{"language": "en", "source": "shipped", "subject": "Payment reminder from Acme GmbH (level 1)", "body": want} {
		if south[f] != want {
			t.Errorf("%s: got %q, want %q", f, south[f], want)
		}
	}
}

// TestDunningLetterNotFound: a notice that is not the run's, or none, is
// not found, and so is a run of a company the caller may not act in.
func TestDunningLetterNotFound(t *testing.T) {
	e := setup(t)
	e.story(t)
	first, _ := e.Must(201, "POST", "/v1/dunning-runs", run(e.DE, keyDate), "")
	second, _ := e.Must(201, "POST", "/v1/dunning-runs", run(e.DE, keyDate), "")
	page, _ := e.Must(200, "GET", "/v1/dunning-runs/"+apitest.String(t, first, "id")+"/notices", "", "")
	notice := apitest.String(t, objects(t, page, "items")[0], "id")
	cases := map[string]string{
		"another run's notice": "/v1/dunning-runs/" + apitest.String(t, second, "id") + "/notices/" + notice + "/letter",
		"no notice":            "/v1/dunning-runs/" + apitest.String(t, first, "id") + "/notices/" + uuid.NewString() + "/letter",
	}
	for name, path := range cases {
		t.Run(name, func(t *testing.T) {
			e.Problem(404, "request.not_found", "GET", path, "", "")
		})
	}
	t.Run("another company's run", func(t *testing.T) {
		other := e.As(e.Reader(t, "A person of company 1000", e.US))
		other.In(t).Problem(404, "request.not_found", "GET", "/v1/dunning-runs/"+apitest.String(t, first, "id")+"/notices/"+notice+"/letter", "", "")
	})
}

// TestDunningLetterOfABlockedCustomer: a customer with no language is
// written to in the level's first letter; the name of a customer whose
// personal data is blocked is masked in it, as the notice's is (ADR-0079
// §11).
func TestDunningLetterOfABlockedCustomer(t *testing.T) {
	e := setupWith(t, lettered)
	e.story(t)
	started, _ := e.Must(201, "POST", "/v1/dunning-runs", run(e.DE, keyDate), "")
	id := apitest.String(t, started, "id")
	pgtest.Exec(t, `UPDATE partner.business_partner SET personal_data_blocked_at = now(), status = 'blocked', version = version + 1 WHERE id = $1`, e.north)
	north := e.letterOf(t, id, e.north)
	if got := north["language"]; got != "en" {
		t.Errorf("language of a customer without one: got %v, want en, the level's first letter", got)
	}
	if body, _ := north["body"].(string); !strings.HasPrefix(body, "To [blocked] from Acme GmbH") {
		t.Errorf("body: got %q, want the customer's name masked", body)
	}
}

// broken is the configuration as stored, with company 2000's letter of
// level 1 written around validation.
type broken struct{ collections.Settings }

func (b broken) Document(ctx context.Context) (*config.Config, int32, error) {
	doc, v, err := b.Settings.Document(ctx)
	if err != nil {
		return nil, 0, err
	}
	out := *doc
	out.Companies = slices.Clone(doc.Companies)
	out.Company("2000").Dunning.Letters = []config.DunningLetter{{Level: 1, Language: "en", Subject: "Reminder {nobody}", Body: "Dear"}}
	return &out, v, nil
}

// TestDunningLetterWrittenAroundValidation: a stored letter that does not
// parse fails the read, never answering its placeholders as written.
func TestDunningLetterWrittenAroundValidation(t *testing.T) {
	e := setupWith(t, lettered)
	e.story(t)
	started, _ := e.Must(201, "POST", "/v1/dunning-runs", run(e.DE, keyDate), "")
	id := uuid.MustParse(apitest.String(t, started, "id"))
	var notice uuid.UUID
	pgtest.Scan(t, `SELECT id FROM collections.dunning_notice WHERE dunning_run_id = $1 ORDER BY customer_number LIMIT 1`, []any{id}, &notice)
	h := endpoints(t)
	h.Settings = broken{h.Settings}
	err := e.inRequest(t, func(ctx context.Context) error {
		_, err := h.GetDunningLetter(ctx, gen.GetDunningLetterParams{ID: id, NoticeID: notice})
		return err
	})
	if err == nil || !strings.Contains(err.Error(), "the subject of the level 1 letter") {
		t.Errorf("got %v, want an error naming the letter's subject", err)
	}
}
