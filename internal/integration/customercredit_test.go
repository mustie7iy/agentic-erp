package integration_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/operations"
	"github.com/mustie7iy/agentic-erp/internal/sap"
)

// creditSetup is customerSetup whose company 2000 duns at three levels
// and blocks a customer SAP blocks from dunning with key A for "Disputed
// in SAP", and whose people may read and set credit limits and read and
// run dunning.
func creditSetup(t *testing.T) env {
	t.Helper()
	return customerSetupWith(t, creditConfig, creditPerms...)
}

// creditConfig gives company 2000 its three dunning levels and the reason
// for SAP's dunning block key A.
func creditConfig(doc *config.Config) {
	co := doc.Company("2000")
	co.Dunning.Levels = []config.DunningLevel{{Level: 1, DaysOverdue: 5}, {Level: 2, DaysOverdue: 20}, {Level: 3, DaysOverdue: 40}}
	co.Dunning.BlockReasons = []config.DunningBlockReason{{Code: "A", Reason: "Disputed in SAP"}}
}

// creditPerms are what reading and setting credit limits and reading,
// running and blocking dunning take.
var creditPerms = []string{"credit.limit.read", "credit.limit.write", "collections.dunning.read", "collections.dunning.run", "collections.dunning.block"}

// withCredit is withCustomerItems with company 2000's credit control area
// 2000 in EUR and its customers' credit and dunning data (A008): Kunde
// Eins's limit of 1,500.00, reviewed next on 31 December 2026, in a risk
// category and blocked by credit management, and its dunning block A;
// Tiny GmbH's limit of zero, checked against its own, and a block of one
// of its two dunning areas; Erika Mustermann's limit, checked against
// Kunde Eins's; and Gesperrt KG blocked in both its dunning areas, with
// keys A and B.
func withCredit() *sap.Extract {
	x := withCustomerItems()
	x.T001[0].KKBER = "2000"
	x.T014 = []sap.T014{{KKBER: "2000", WAERS: "EUR"}}
	x.KNKK = []sap.KNKK{{KUNNR: kundeEins, KKBER: "2000", KLIMK: "1500.00", NXTRV: "20261231", CTLPC: "001", CRBLB: sap.Yes},
		{KUNNR: tinyKunde, KKBER: "2000", KLIMK: "0.00", KNKLI: tinyKunde, NXTRV: "00000000"},
		{KUNNR: erika, KKBER: "2000", KLIMK: "900.00", KNKLI: kundeEins}}
	x.KNB5 = append(x.KNB5, sap.KNB5{KUNNR: tinyKunde, BUKRS: "2000", MABER: "01", MANSP: "R"}, sap.KNB5{KUNNR: tinyKunde, BUKRS: "2000", MABER: "02"},
		sap.KNB5{KUNNR: gesperrt, BUKRS: "2000", MABER: "01", MANSP: "A"}, sap.KNB5{KUNNR: gesperrt, BUKRS: "2000", MABER: "02", MANSP: "B"})
	return x
}

// creditLimits are company 2000's credit limits as "<customer> <limit>
// <status> <next review>", sorted.
func (e env) creditLimits(t *testing.T) []string {
	t.Helper()
	page, _ := e.Must(200, "GET", "/v1/credit-limits?legal_entity_id="+e.DE.String(), "", "")
	var out []string
	for _, it := range page["items"].([]any) {
		m := it.(map[string]any)
		out = append(out, fmt.Sprintf("%v %v %v %v", m["customer_name"], m["limit"].(map[string]any)["amount"], m["status"], m["next_review_on"]))
	}
	slices.Sort(out)
	return out
}

// dunningBlocks are the active dunning blocks as "<customer> <reason>
// <valid to>", sorted, and their ids by customer name.
func (e env) dunningBlocks(t *testing.T) ([]string, map[string]string) {
	t.Helper()
	page, _ := e.Must(200, "GET", "/v1/dunning-blocks?status=active", "", "")
	var out []string
	ids := map[string]string{}
	for _, it := range page["items"].([]any) {
		m := it.(map[string]any)
		out = append(out, fmt.Sprintf("%v %v %v", m["customer_name"], m["reason"], m["valid_to"]))
		ids[fmt.Sprint(m["customer_name"])] = fmt.Sprint(m["id"])
	}
	slices.Sort(out)
	return out, ids
}

// TestMigratedCreditAndDunning (A008 acceptance): a run takes over the
// customers' credit limits, active at once in the company of their
// credit control area with their next review date, and their dunning
// blocks, until released, with the reason the company configures for
// SAP's key; what the platform cannot hold is a warning naming its
// record. The credit check uses the limit taken over, and a dunning run
// leaves the blocked customers' items out. The reconciliation counts the
// customers by payment terms and compares the limits, their total and the
// blocks. A later run takes nothing over again, a block a person released
// included, and a limit a person set stays: both are differences.
func TestMigratedCreditAndDunning(t *testing.T) {
	e := creditSetup(t)
	write(t, e.dir, "credit.json", withCredit())
	conn := e.connector(t, "credit.json")
	_, got := e.act(t, e.run(t, conn, "documents", false, e.DE.String()), "start")
	if got["status"] != "loaded" {
		t.Fatalf("status: got %v (%v %v), want loaded", got["status"], quality(got), loadIssues(got))
	}
	creditFindings(t, quality(got))
	expectFields(t, "loaded", report(got)["loaded"].(map[string]any), map[string]any{"credit_limits": 2.0, "dunning_blocks": 2.0})
	expectFields(t, "extract", report(got)["extract"].(map[string]any), map[string]any{"knkk": 3.0, "t014": 1.0, "knb5": 5.0})
	if g, w := strings.Join(e.creditLimits(t), "; "), "Kunde Eins 1500.00 active 2026-12-31; Tiny GmbH 0.00 active <nil>"; g != w {
		t.Errorf("credit limits: got %s, want %s", g, w)
	}
	blocks, ids := e.dunningBlocks(t)
	if g, w := strings.Join(blocks, "; "), "Gesperrt KG Disputed in SAP 2100-12-31; Kunde Eins Disputed in SAP 2100-12-31"; g != w {
		t.Errorf("dunning blocks: got %s, want %s", g, w)
	}
	e.creditEffects(t)
	_, got = e.act(t, got, "reconcile")
	if got["status"] != "reconciled" {
		t.Fatalf("reconciled: got %v (%v %v)", got["status"], report(got)["diffs"], report(got)["issues"])
	}
	for name, want := range map[string]string{"Customers with payment terms NT30": "3", "Credit limits": "2", "Credit limits: customers with differences": "0",
		"Credit limits in EUR total": "1500.00 EUR", "Dunning blocks": "2", "Dunning blocks: customers with differences": "0"} {
		expectFields(t, "check "+name, checkOf(t, got, "2000", name), map[string]any{"sap": want, "platform": want, "pass": true})
	}

	_, tag := e.Must(200, "GET", "/v1/dunning-blocks/"+ids["Kunde Eins"], "", "")
	e.Must(200, "POST", "/v1/dunning-blocks/"+ids["Kunde Eins"]+":release", "", tag)
	erikaID := e.partnerByName(t, "Erika Mustermann")["id"].(string)
	e.Must(201, "POST", "/v1/credit-limits", fmt.Sprintf(`{"legal_entity_id": %q, "customer_id": %q, "limit": {"amount": "500.00", "currency": "EUR"}}`,
		e.DE, erikaID), "")
	x := withCredit()
	x.KNKK[2].KNKLI = ""
	write(t, e.dir, "credit.json", x)
	_, again := e.act(t, e.run(t, conn, "documents", false, e.DE.String()), "start")
	expectFields(t, "loaded again", report(again)["loaded"].(map[string]any), map[string]any{"credit_limits": nil, "dunning_blocks": nil})
	if q, w := strings.Join(loadIssues(again), "\n"),
		"KNKK "+erika+"/2000: the customer has a credit limit on the platform already, which stays: SAP's is not taken over"; !strings.Contains(q, w) {
		t.Errorf("load again: got\n%s\nwant it to hold %s", q, w)
	}
	_, got = e.act(t, again, "reconcile")
	if got["status"] != "failed" {
		t.Fatalf("reconciled again: got %v, want failed on the differences", got["status"])
	}
	expectFields(t, "check credit limits again", checkOf(t, got, "2000", "Credit limits: customers with differences"), map[string]any{"pass": false})
	expectFields(t, "check blocks again", checkOf(t, got, "2000", "Dunning blocks: customers with differences"), map[string]any{"pass": false})
	if g := strings.Join(diffsOf(got), "\n"); !strings.Contains(g, "customer "+erika+": limit 900.00 EUR | limit 500.00 EUR, pending") ||
		!strings.Contains(g, "customer "+kundeEins+": Disputed in SAP | ") {
		t.Errorf("diffs: got %s, want Erika's limit and Kunde Eins's released block", g)
	}
}

// creditFindings checks the run's quality findings about credit and
// dunning data.
func creditFindings(t *testing.T, q string) {
	t.Helper()
	for _, want := range []string{
		"warning KNKK " + kundeEins + `/2000: risk category "001" (KNKK-CTLPC) is not taken over`,
		"warning KNKK " + kundeEins + "/2000: the block by credit management (KNKK-CRBLB) is not taken over",
		"warning KNKK " + erika + "/2000: the customer's credit is checked against customer " + kundeEins + "'s limit (KNKK-KNKLI)",
		"warning KNB5 " + tinyKunde + `/2000/01: dunning block "R" (KNB5-MANSP) of dunning area "01" is not taken over`,
		"warning KNB5 " + gesperrt + `/2000/02: dunning block "B" (KNB5-MANSP) differs from dunning area "01"'s, "A"`,
	} {
		if !strings.Contains(q, want) {
			t.Errorf("quality: got\n%s\nwant it to hold %s", q, want)
		}
	}
	if strings.Contains(q, "has no reason in company 2000's configuration") {
		t.Errorf("quality: got\n%s\nwant key A's configured reason used", q)
	}
}

// creditEffects: the credit check of an amount for Kunde Eins uses the
// limit taken over, and a dunning run leaves the overdue items of Kunde
// Eins and Gesperrt KG out as blocked (A008).
func (e env) creditEffects(t *testing.T) {
	t.Helper()
	kunde := e.partnerByName(t, "Kunde Eins")["id"].(string)
	check := func(amount string) map[string]any {
		got, _ := e.Must(200, "GET", "/v1/credit-exposure?legal_entity_id="+e.DE.String()+"&customer_id="+kunde+"&amount="+amount, "", "")
		return got
	}
	expectFields(t, "within the limit", check("1000.00"), map[string]any{"has_limit": true, "is_within_limit": true})
	expectFields(t, "beyond the limit", check("1400.00"), map[string]any{"has_limit": true, "is_within_limit": false})
	run, _ := e.Must(201, "POST", "/v1/dunning-runs", fmt.Sprintf(`{"legal_entity_id": %q, "key_date": "2026-06-30"}`, e.DE), "")
	var held []string
	for _, b := range run["blocked_items"].([]any) {
		m := b.(map[string]any)
		held = append(held, fmt.Sprintf("%v %v", m["customer_id"] == kunde, m["reference"]))
	}
	slices.Sort(held)
	if g, w := strings.Join(held, ", "), "false AR-3, true AR-1, true AR-USD"; g != w {
		t.Errorf("blocked items: got %s, want %s", g, w)
	}
}

// TestCustomerCreditNotTakenOver: a credit limit the platform cannot hold
// is a warning naming its record, and is not taken over: one of a credit
// control area of several company codes, in another currency than the
// company's, or of a company the customer is not set up in (A008).
func TestCustomerCreditNotTakenOver(t *testing.T) {
	e := creditSetup(t)
	for _, c := range []struct {
		name   string
		change func(x *sap.Extract)
		scope  []string
		want   string
	}{
		{"an area of several company codes", func(x *sap.Extract) {
			x.T001 = append(x.T001, sap.T001{BUKRS: "1000", BUTXT: "Acme Corp US", WAERS: "USD", LAND1: "US", KKBER: "2000"})
		}, []string{e.DE.String()}, "warning KNKK " + kundeEins + "/2000: credit control area 2000 spans company codes 1000, 2000"},
		{"another currency", func(x *sap.Extract) { x.T014[0].WAERS = "USD" }, []string{e.DE.String()},
			"warning KNKK " + kundeEins + "/2000: the credit limit is in USD (T014-WAERS), and a credit limit on the platform is in the company's currency, EUR"},
		{"a company the customer is not set up in", func(x *sap.Extract) {
			x.T001 = append(x.T001, sap.T001{BUKRS: "1000", BUTXT: "Acme Corp US", WAERS: "USD", LAND1: "US", KKBER: "1000"})
			x.T014 = append(x.T014, sap.T014{KKBER: "1000", WAERS: "USD"})
			x.KNKK = append(x.KNKK, sap.KNKK{KUNNR: kundeEins, KKBER: "1000", KLIMK: "10.00"})
		}, []string{e.DE.String(), e.US.String()}, "warning KNKK " + kundeEins + "/1000: the customer is not set up in company 1000, credit control area 1000's"},
	} {
		t.Run(c.name, func(t *testing.T) {
			x := withCredit()
			c.change(x)
			file := strings.ReplaceAll(c.name, " ", "-") + ".json"
			write(t, e.dir, file, x)
			_, got := e.act(t, e.run(t, e.connector(t, file), "documents", true, c.scope...), "start")
			if q := quality(got); !strings.Contains(q, c.want) {
				t.Errorf("quality: got\n%s\nwant it to hold %s", q, c.want)
			}
		})
	}
}

// TestCustomerCreditQualityGate: credit data that does not read refuses
// the run, naming each record: a credit limit that is no amount or is
// negative, a next review date that is no date, a record listed twice or
// of a credit control area no company code names, and an area T014
// lists twice (A008).
func TestCustomerCreditQualityGate(t *testing.T) {
	e := creditSetup(t)
	x := withCredit()
	x.KNKK = []sap.KNKK{{KUNNR: kundeEins, KKBER: "2000", KLIMK: "lots"}, {KUNNR: tinyKunde, KKBER: "2000", KLIMK: "-1.00"},
		{KUNNR: erika, KKBER: "2000", KLIMK: "1.00", NXTRV: "20261340"}, {KUNNR: gesperrt, KKBER: "2000", KLIMK: "1.00"},
		{KUNNR: gesperrt, KKBER: "2000", KLIMK: "2.00"}, {KUNNR: gesperrt, KKBER: "9999", KLIMK: "1.00"}}
	x.T014 = append(x.T014, x.T014[0])
	write(t, e.dir, "bad.json", x)
	_, got := e.act(t, e.run(t, e.connector(t, "bad.json"), "documents", false, e.DE.String()), "start")
	if got["status"] != "failed" {
		t.Fatalf("status: got %v, want failed", got["status"])
	}
	q := quality(got)
	for _, want := range []string{
		"error KNKK " + kundeEins + `/2000: the credit limit "lots" (KNKK-KLIMK) does not read`,
		"error KNKK " + tinyKunde + `/2000: the credit limit "-1.00" (KNKK-KLIMK) is negative`,
		"error KNKK " + erika + "/2000: the next review date (KNKK-NXTRV)",
		"error KNKK " + gesperrt + "/2000: the row is listed twice",
		"error KNKK " + gesperrt + "/9999: credit control area 9999 is not one a company code names (T001-KKBER) with its currency in T014",
		"error T014 2000: the credit control area is listed twice",
	} {
		if !strings.Contains(q, want) {
			t.Errorf("quality: got\n%s\nwant it to hold %s", q, want)
		}
	}
}

// TestCustomerCreditDatabaseFailures: every database error of the load of
// credit limits and dunning blocks and of their reconciliation fails the
// call (A008).
func TestCustomerCreditDatabaseFailures(t *testing.T) {
	e := creditSetup(t)
	h := endpoints(e.dir)
	yes := func(int32) error { return nil }
	write(t, e.dir, "credit.json", withCredit())
	run := e.run(t, e.connector(t, "credit.json"), "documents", false, e.DE.String())
	call := func(name string, fn func(context.Context, uuid.UUID, func(int32) error) (operations.Operation, error)) {
		apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, name, func(ctx context.Context) error {
			_, err := fn(ctx, uuid.MustParse(run["id"].(string)), yes)
			return err
		})
	}
	call("load", h.StartRun)
	e.act(t, run, "start")
	call("reconcile", h.ReconcileRun)
}
