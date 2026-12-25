package e2e

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
)

// creditLosses is the stack of a configured tenant whose approver keeps
// the allowance for expected credit losses (V020): both companies name
// their allowance and impairment accounts; company 2000 has a provision
// matrix (buckets to 30 days and past it) and a run computed as at
// today, company 1000 none.
type creditLosses struct {
	stack
	f                    fixture.Env
	de, us, run, keyDate string
}

func newCreditLosses(t *testing.T) creditLosses {
	t.Helper()
	f := fixture.NewWith(t, nil, func(c *config.Config) {
		for _, code := range []string{"1000", "2000"} {
			co := c.Company(code)
			co.ChartOfAccounts = append(co.ChartOfAccounts, config.Account{Number: "129000", Name: "Allowance for expected credit losses", Type: config.Asset},
				config.Account{Number: "686000", Name: "Impairment losses on receivables", Type: config.Expense})
			co.AccountDetermination.CreditLossAllowance, co.AccountDetermination.CreditLossExpense = "129000", "686000"
		}
	}, "tenancy.org.read", "ledger.entry.read", "receivables.invoice.read", "receivables.credit_loss.write")
	f.Must(201, "POST", "/v1/credit-loss-matrices", fmt.Sprintf(`{"legal_entity_id": %q, "aging_days": [30], "rates": ["0.300", "1.500", "6.000"]}`,
		f.DE), "")
	// Today: the fixture's companies keep no time zone, so their day is
	// UTC's.
	keyDate := time.Now().UTC().Format(time.DateOnly)
	run, _ := f.Must(201, "POST", "/v1/credit-loss-runs", fmt.Sprintf(`{"legal_entity_id": %q, "key_date": %q}`, f.DE, keyDate), "")
	return creditLosses{stack: stackFor(t, f.Tenant, f.Approver), f: f, de: f.DE.String(), us: f.US.String(), run: run["id"].(string), keyDate: keyDate}
}

// checkCreditLossPages checks the runs, a run's page, the matrix, its
// form and the proposal, in the languages at a desktop's and a phone's
// width, with every check of TestPagesInTheBrowser and axe at zero.
func checkCreditLossPages(t *testing.T, c creditLosses, langs []lang) {
	t.Helper()
	browserCtx := browse(t)
	src := axe(t)
	signIn(t, browserCtx, c.stack)
	cohort := time.Now().UTC().AddDate(0, -1, 0).Format(time.DateOnly)
	paths := []string{"/credit-losses", "/credit-losses/" + c.run, "/credit-loss-matrix?legal_entity_id=" + c.de,
		"/credit-loss-matrix/edit?legal_entity_id=" + c.de, "/credit-loss-proposal?legal_entity_id=" + c.de + "&cohort_date=" + cohort}
	for _, l := range langs {
		for _, width := range []int64{1280, 390} {
			for _, path := range paths {
				t.Run(fmt.Sprintf("%s %d %s", l.lang, width, path), func(t *testing.T) {
					checkPage(t, browserCtx, c.stack, src, l.header, l.lang, l.dir, width, path)
				})
			}
		}
	}
}

// TestCreditLossesInTheBrowser: the credit loss pages in English and
// French.
func TestCreditLossesInTheBrowser(t *testing.T) {
	checkCreditLossPages(t, newCreditLosses(t), []lang{{"", "en", "ltr"}, {"fr-CA", "fr-CA", "ltr"}})
}

// TestCreditLossesInPseudoLocalesInTheBrowser: the credit loss pages in
// both pseudo-locales.
func TestCreditLossesInPseudoLocalesInTheBrowser(t *testing.T) {
	checkCreditLossPages(t, newCreditLosses(t), []lang{{"en-XA", "en-XA", "ltr"}, {"ar-XB", "ar-XB", "rtl"}})
}

// TestRoundTripsOfCreditLosses: company 1000's matrix set up (refused
// first for days that are no numbers), company 2000's rates changed
// (refused first for a rate left empty), a run computed (refused first
// for a key date out of range), the fixture's run posted (a button) and
// reversed (refused first without a reason).
func TestRoundTripsOfCreditLosses(t *testing.T) {
	endToEnd(t)
	c := newCreditLosses(t)
	v := visiting(t, c.stack)
	who := c.ten.Human
	matrix := func(company string) func(t *testing.T) string {
		return func(t *testing.T) string {
			t.Helper()
			code, body := apiRead(t, c.stack, who, "/v1/credit-loss-matrices/"+company)
			if code != 200 {
				return fmt.Sprint(code)
			}
			var rates []string
			for _, r := range body["rates"].([]any) {
				rates = append(rates, fmt.Sprint(r.(map[string]any)["rate_percent"]))
			}
			return fmt.Sprintf("%v %s", body["aging_days"], strings.Join(rates, ","))
		}
	}
	roundTrip(t, v, trip{route: "POST /credit-loss-matrix/new", page: "/credit-loss-matrix/new?legal_entity_id=" + c.us, form: "matrix-form",
		wrong: map[string]string{"aging_days": "30, x", "rate#1": "0.2", "rate#2": "1", "rate#3": "4", "rate#4": "9", "rate#5": "40"}, field: "aging_days",
		right: map[string]string{"aging_days": "30, 60, 90"}, read: matrix(c.us), want: "[30 60 90] 0.200,1.000,4.000,9.000,40.000",
		done: "The provision matrix was saved.", shown: []string{"40.000"}, list: "/credit-loss-matrix?legal_entity_id=" + c.us})
	roundTrip(t, v, trip{route: "POST /credit-loss-matrix/edit", page: "/credit-loss-matrix/edit?legal_entity_id=" + c.de, form: "matrix-form",
		wrong: map[string]string{"rate#3": ""}, field: "rate", right: map[string]string{"rate#3": "7.5"}, read: matrix(c.de),
		want: "[30] 0.300,1.500,7.500", done: "The provision matrix was saved.", shown: []string{"7.500"},
		list: "/credit-loss-matrix?legal_entity_id=" + c.de})

	runs := func(t *testing.T) string {
		t.Helper()
		var out []string
		for _, r := range apiItems(t, c.stack, who, "/v1/credit-loss-runs?legal_entity_id="+c.de) {
			out = append(out, fmt.Sprint(r["status"]))
		}
		return strings.Join(out, ",")
	}
	roundTrip(t, v, trip{route: "POST /credit-losses/new", page: "/credit-losses", form: "credit-loss-compute",
		wrong: map[string]string{"legal_entity_id": c.de, "key_date": "3000-01-01"}, field: "key_date", right: map[string]string{"key_date": c.keyDate},
		read: runs, want: "computed,computed", done: "The run was computed.", shown: []string{"0.00"}, list: "/credit-losses?legal_entity_id=" + c.de,
		listed: []string{"Computed"}})

	status := func(t *testing.T) string {
		t.Helper()
		_, body := apiRead(t, c.stack, who, "/v1/credit-loss-runs/"+c.run)
		return fmt.Sprint(body["status"])
	}
	page := "/credit-losses/" + c.run
	roundTrip(t, v, trip{route: "POST /credit-losses/{id}/post", page: page, form: "credit-loss-post", read: status, want: "posted",
		done: "The change of the allowance was posted.", shown: []string{"Posted"}, list: "/credit-losses?legal_entity_id=" + c.de,
		listed: []string{"Posted"}})
	roundTrip(t, v, trip{route: "POST /credit-losses/{id}/reverse", page: page, form: "credit-loss-reverse",
		wrong: map[string]string{"reason": ""}, field: "reason", right: map[string]string{"reason": "A customer paid after the key date"},
		read: status, want: "reversed", done: "The run was reversed.", shown: []string{"A customer paid after the key date"},
		list: "/credit-losses?legal_entity_id=" + c.de, listed: []string{"Reversed"}})
}
