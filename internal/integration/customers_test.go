package integration_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/app"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/operations"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/sap"
)

// customerSetup is a tenant whose companies 1000 and 2000 have the
// customer reconciliation account 120000 and whose configuration has the
// price groups 01 and 02, whose people may also read partners and
// customers' sales data, and whose API reads extracts from a directory of
// its own.
func customerSetup(t *testing.T) env {
	t.Helper()
	return customerSetupWith(t, func(*config.Config) {})
}

// customerPerms are what reading the customers a run took over takes
// besides perms.
var customerPerms = []string{"partner.supplier.read", "sales.customer_sales_data.read"}

// customerConfig gives companies 1000 and 2000 the customer
// reconciliation account 120000 and the configuration the price groups 01
// and 02.
func customerConfig(doc *config.Config) {
	for _, code := range []string{"1000", "2000"} {
		co := doc.Company(code)
		co.ChartOfAccounts = append(co.ChartOfAccounts, config.Account{Number: "120000", Name: "Trade receivables", Type: config.Asset,
			CustomerReconciliation: true})
	}
	doc.Pricing.PriceGroups = []config.PriceGroup{{Code: "01", Name: "Wholesale"}, {Code: "02", Name: "Retail"}}
}

// customerSetupWith is customerSetup with the configuration as configure
// leaves it and the further permissions.
func customerSetupWith(t *testing.T, configure func(*config.Config), more ...string) env {
	t.Helper()
	f := fixture.NewWith(t, nil, func(doc *config.Config) {
		customerConfig(doc)
		configure(doc)
	}, append(append(slices.Clone(perms), customerPerms...), more...)...)
	dir := t.TempDir()
	f.API = apitest.NewWith(t, func(c *app.Config) { c.ExtractDir = dir })
	return env{Env: f, dir: dir}
}

// Customers of withCustomers.
const (
	kundeEins   = "0000500001"
	tinyKunde   = "0000500002"
	erika       = "0000500003"
	heldBack    = "0000500004"
	gesperrt    = "0000500005"
	geloescht   = "0000500006"
	unbekannt   = "0000500007"
	noCompanies = "0000500008"
)

// withCustomers is tiny with company 2000's customer master (V235):
// Kunde Eins, in German, with a legal name, tax numbers, an address and
// two bank accounts, in price group 01 in both its sales areas, and what
// the platform does not hold (a central order block, payment methods, a
// dunning block, a second sales area's currency and payment terms, a
// partner function naming another customer, a contact person, an e-mail
// address); Tiny GmbH, which is vendor 0000000001 too; Erika Mustermann,
// a natural person naming a vendor no run holds, without sales data;
// Held Back AG, on the vendor reconciliation account with payment terms
// the configuration lacks and two price groups; Gesperrt KG, blocked for
// posting; Gelöscht, flagged for deletion; Unbekannt, in a price group
// the configuration lacks; and Ohne Firma, whose one company data is
// flagged for deletion.
func withCustomers() *sap.Extract {
	x := tiny()
	x.SKB1 = append(x.SKB1, sap.SKB1{BUKRS: "2000", SAKNR: "0000120000", TXT50: "Receivables", XBILK: "X", MITKZ: "D"})
	x.TVKO = []sap.TVKO{{VKORG: "2000", BUKRS: "2000"}, {VKORG: "1000", BUKRS: "1000"}}
	customer := func(r sap.KNA1, akont, zterm string, groups ...string) {
		x.KNA1 = append(x.KNA1, r)
		x.KNB1 = append(x.KNB1, sap.KNB1{KUNNR: r.KUNNR, BUKRS: "2000", AKONT: akont, ZTERM: zterm})
		for i, g := range groups {
			x.KNVV = append(x.KNVV, sap.KNVV{KUNNR: r.KUNNR, VKORG: "2000", VTWEG: fmt.Sprintf("%d0", i+1), SPART: "00", KONDA: g})
		}
	}
	customer(sap.KNA1{KUNNR: kundeEins, NAME1: "Kunde Eins", NAME2: "Handel", LAND1: "DE", STCD1: "DE-TAX-1", STCEG: "DE111111111", SPRAS: "D",
		ADRNR: "A1", AUFSD: "01"}, "0000120000", "NT30", "01", "01")
	x.KNB1[len(x.KNB1)-1].ZWELS = "E"
	x.KNVV[len(x.KNVV)-1].WAERS, x.KNVV[len(x.KNVV)-1].ZTERM = "USD", "NT45"
	x.ADRC = append(x.ADRC, sap.ADRC{ADDRNUMBER: "A1", STREET: "Unter den Linden 1", CITY1: "Berlin", POST_CODE1: "10117", COUNTRY: "DE"})
	x.ADR6 = []sap.ADR6{{ADDRNUMBER: "A1", CONSNUMBER: "001"}}
	x.KNBK = []sap.KNBK{{KUNNR: kundeEins, BANKS: "DE", BANKN: "DE89370400440532013000"}, {KUNNR: kundeEins, BANKS: "DE", BANKN: "DE02120300000000202051"}}
	x.KNB5 = []sap.KNB5{{KUNNR: kundeEins, BUKRS: "2000", MANSP: "A"}}
	x.KNVP = []sap.KNVP{{KUNNR: kundeEins, VKORG: "2000", VTWEG: "10", SPART: "00", PARVW: "AG", KUNN2: kundeEins},
		{KUNNR: kundeEins, VKORG: "2000", VTWEG: "10", SPART: "00", PARVW: "WE", KUNN2: erika}}
	x.KNVK = []sap.KNVK{{PARNR: "0000000101", KUNNR: kundeEins}}
	customer(sap.KNA1{KUNNR: tinyKunde, NAME1: "Tiny GmbH", LAND1: "DE", STCD1: "DE123", LIFNR: "0000000001"}, "0000120000", "NT30", "")
	customer(sap.KNA1{KUNNR: erika, NAME1: "Erika Mustermann", LAND1: "DE", STKZN: sap.Yes, LIFNR: "0000009999"}, "0000120000", "NT60")
	customer(sap.KNA1{KUNNR: heldBack, NAME1: "Held Back AG", LAND1: "DE"}, "0000211000", "ZZ99", "01", "02")
	customer(sap.KNA1{KUNNR: gesperrt, NAME1: "Gesperrt KG", LAND1: "DE", SPERR: sap.Yes}, "0000120000", "NT30", "")
	customer(sap.KNA1{KUNNR: geloescht, NAME1: "Gelöscht GmbH", LAND1: "DE", LOEVM: sap.Deleted}, "0000120000", "NT30")
	customer(sap.KNA1{KUNNR: unbekannt, NAME1: "Unbekannt GmbH", LAND1: "DE"}, "0000120000", "NT30", "99")
	customer(sap.KNA1{KUNNR: noCompanies, NAME1: "Ohne Firma GmbH", LAND1: "DE"}, "0000120000", "NT30")
	x.KNB1[len(x.KNB1)-1].LOEVM = sap.Deleted
	return x
}

// partnerByName is the tenant's business partner with the name.
func (e env) partnerByName(t *testing.T, name string) map[string]any {
	t.Helper()
	page, _ := e.Must(200, "GET", "/v1/business-partners?page_size=50", "", "")
	for _, it := range page["items"].([]any) {
		if m := it.(map[string]any); m["name"] == name {
			p, _ := e.Must(200, "GET", "/v1/business-partners/"+m["id"].(string), "", "")
			return p
		}
	}
	t.Fatalf("partner %q: not in %v", name, page["items"])
	return nil
}

// salesData is the customer's sales data as "company price group", by
// company code.
func (e env) salesData(t *testing.T, partnerID string) string {
	t.Helper()
	page, _ := e.Must(200, "GET", "/v1/customer-sales-data?customer_id="+partnerID, "", "")
	var out []string
	for _, it := range page["items"].([]any) {
		m := it.(map[string]any)
		out = append(out, fmt.Sprintf("%v %v", m["company_code"], m["price_group"]))
	}
	slices.Sort(out)
	return strings.Join(out, ", ")
}

// TestMigratedCustomers: a run creates the customers of the scope's
// company codes active with their company and sales data, a customer that
// is a vendor too joins its supplier, customers the platform cannot hold
// are held back with their reasons and every value the platform does not
// hold is a warning naming its record; the reconciliation agrees by
// customer. A run of the same extract loads nothing again; one with a
// company more extends the customer; a change in SAP after the load is a
// difference (V235).
func TestMigratedCustomers(t *testing.T) {
	e := customerSetup(t)
	write(t, e.dir, "customers.json", withCustomers())
	conn := e.connector(t, "customers.json")
	_, got := e.act(t, e.run(t, conn, "documents", false, e.DE.String()), "start")
	if got["status"] != "loaded" {
		t.Fatalf("status: got %v (%v %v), want loaded", got["status"], quality(got), loadIssues(got))
	}
	e.customerFindings(t, quality(got))
	expectFields(t, "loaded", report(got)["loaded"].(map[string]any), map[string]any{"customers": 3.0, "customers_of_suppliers": 1.0,
		"customers_extended": nil, "suppliers": 1.0, "customers_blocked": 1.0, "dunning_blocks": 1.0, "credit_limits": nil})
	expectFields(t, "extract", report(got)["extract"].(map[string]any), map[string]any{"kna1": 8.0, "knb1": 8.0, "knvv": 7.0, "knvp": 2.0,
		"knvk": 1.0, "knbk": 2.0, "knb5": 1.0, "tvko": 1.0, "adr6": 1.0})
	e.customerMasters(t)
	run := got
	_, got = e.act(t, run, "reconcile")
	if got["status"] != "reconciled" {
		t.Fatalf("reconciled: got %v (%v %v)", got["status"], report(got)["diffs"], report(got)["issues"])
	}
	for name, want := range map[string]string{"Customers": "4", "Customers: customers with differences": "0"} {
		expectFields(t, "check "+name, checkOf(t, got, "2000", name), map[string]any{"sap": want, "platform": want, "pass": true})
	}
	_, again := e.act(t, e.run(t, conn, "documents", false, e.DE.String()), "start")
	expectFields(t, "loaded again", report(again)["loaded"].(map[string]any), map[string]any{"customers": nil, "customers_of_suppliers": nil,
		"customers_extended": nil, "customers_blocked": nil, "dunning_blocks": nil})
	_, got = e.act(t, again, "reconcile")
	if got["status"] != "reconciled" {
		t.Errorf("reconciled again: got %v (%v)", got["status"], report(got)["diffs"])
	}
	e.customerInTwoCompanies(t)
}

// customerFindings checks the run's quality findings about customers.
func (e env) customerFindings(t *testing.T, q string) {
	t.Helper()
	for _, want := range []string{
		"warning KNA1 " + heldBack + ": held back: reconciliation account 211000 is not a customer reconciliation account of company 2000; " +
			`payment terms "ZZ99" (KNB1-ZTERM) are not in the configuration; its sales areas in company 2000 name different price groups (KNVV-KONDA 01, 02)`,
		"warning KNA1 " + unbekannt + `: held back: price group "99" (KNVV-KONDA) is not in the configuration (pricing.price_groups)`,
		"warning KNA1 " + geloescht + ": flagged for deletion in SAP (KNA1-LOEVM); not migrated",
		"warning KNB1 " + noCompanies + "/2000: company data flagged for deletion in SAP (KNB1-LOEVM); not migrated",
		"warning KNA1 " + noCompanies + ": no company data left in the scope's company codes; not migrated",
		"warning KNA1 " + erika + ": names vendor 0000009999 (KNA1-LIFNR), which neither the extract nor an earlier run holds: it loads as a partner of its own",
		"warning KNVV " + gesperrt + "/2000/10/00: sales area of company 2000, where the customer is blocked for posting",
		"warning KNA1 " + kundeEins + `: central order block "01" (KNA1-AUFSD) is not taken over`,
		"warning KNB1 " + kundeEins + `/2000: payment methods "E" (KNB1-ZWELS) are not taken over`,
		"warning KNB5 " + kundeEins + `/2000/: dunning block "A" (KNB5-MANSP) has no reason in company 2000's configuration (dunning.block_reasons): ` +
			"the customer is blocked with SAP's key as its reason",
		"warning KNVV " + kundeEins + `/2000/20/00: WAERS "USD" (KNVV) are not taken over`,
		"warning KNVV " + kundeEins + `/2000/20/00: payment terms "NT45" (KNVV-ZTERM) are not taken over: the customer takes its company data's, "NT30"`,
		"warning KNVP " + kundeEins + "/2000: the ship-to parties (WE) of company 2000 do not include the customer itself: the first, customer " +
			erika + ", is taken over as the default",
		"warning KNVK " + kundeEins + "/0000000101: contact person 0000000101 is not taken over",
		"warning ADR6 " + kundeEins + ": 1 e-mail address(es) of its central address (ADR6 A1) are not taken over",
		"warning KNBK " + kundeEins + ": the customer has 2 bank accounts; only the one with the lowest bank details ID (none, ending 2051) loads",
	} {
		if !strings.Contains(q, want) {
			t.Errorf("quality: got\n%s\nwant it to hold %s", q, want)
		}
	}
	if strings.Contains(q, "KNVP "+kundeEins+"/2000/10/00/AG/") {
		t.Errorf("quality: got\n%s\nwant no finding on the customer's own sold-to function", q)
	}
}

// customerMasters checks the partners the run created or joined.
func (e env) customerMasters(t *testing.T) {
	t.Helper()
	one := e.partnerByName(t, "Kunde Eins")
	expectFields(t, "Kunde Eins", one, map[string]any{"kind": "organization", "legal_name": "Kunde Eins Handel", "language": "de", "status": "active"})
	if got := fmt.Sprint(one["roles"]); got != "[customer]" {
		t.Errorf("Kunde Eins's roles: got %s, want [customer]", got)
	}
	var schemes []string
	for _, x := range one["tax_identifiers"].([]any) {
		schemes = append(schemes, fmt.Sprint(x.(map[string]any)["scheme"]))
	}
	if got := strings.Join(schemes, " "); got != "DE_TAX DE_VAT" {
		t.Errorf("Kunde Eins's tax schemes: got %s, want DE_TAX DE_VAT", got)
	}
	if got := len(one["addresses"].([]any)); got != 1 {
		t.Errorf("Kunde Eins's addresses: got %d, want 1", got)
	}
	banks, _ := e.Must(200, "GET", "/v1/business-partners/"+one["id"].(string)+"/bank-accounts", "", "")
	if items := banks["items"].([]any); len(items) != 1 || items[0].(map[string]any)["purpose"] != "collections" {
		t.Errorf("Kunde Eins's bank accounts: got %v, want one collections account", items)
	}
	if got := e.salesData(t, one["id"].(string)); got != "2000 01" {
		t.Errorf("Kunde Eins's sales data: got %q, want 2000 01", got)
	}
	if got, want := e.partnerFunctions(t, one["id"].(string)), "2000: ship_to Erika Mustermann true"; got != want {
		t.Errorf("Kunde Eins's partner functions: got %q, want %q", got, want)
	}
	tinyGmbH := e.partnerByName(t, "Tiny GmbH")
	if got := fmt.Sprint(tinyGmbH["roles"]); got != "[customer supplier]" {
		t.Errorf("Tiny GmbH's roles: got %s, want [customer supplier]", got)
	}
	if got := e.salesData(t, tinyGmbH["id"].(string)); got != "2000 <nil>" {
		t.Errorf("Tiny GmbH's sales data: got %q, want 2000 without a price group", got)
	}
	expectFields(t, "Erika Mustermann", e.partnerByName(t, "Erika Mustermann"), map[string]any{"kind": "person"})
	gesperrtKG := e.partnerByName(t, "Gesperrt KG")
	if blocked := gesperrtKG["customer_companies"].([]any)[0].(map[string]any)["is_posting_blocked"]; blocked != true {
		t.Errorf("Gesperrt KG's posting block: got %v, want true", blocked)
	}
	if got := e.salesData(t, gesperrtKG["id"].(string)); got != "" {
		t.Errorf("Gesperrt KG's sales data: got %q, want none", got)
	}
	page, _ := e.Must(200, "GET", "/v1/business-partners?page_size=50", "", "")
	var names []string
	for _, it := range page["items"].([]any) {
		// The fixture's suppliers BP90000001 and BP90000002.
		if name := fmt.Sprint(it.(map[string]any)["name"]); !strings.HasPrefix(name, "BP9") {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	if got := strings.Join(names, ", "); got != "Erika Mustermann, Gesperrt KG, Kunde Eins, Tiny GmbH" {
		t.Errorf("partners: got %s, want the supplier and three customers of their own", got)
	}
}

// customerInTwoCompanies runs the scope with company 1000 too, where
// Kunde Eins is set up with a sales area: the run extends it, and each
// company reconciles.
func (e env) customerInTwoCompanies(t *testing.T) {
	t.Helper()
	x := withCustomers()
	x.T001 = append(x.T001, sap.T001{BUKRS: "1000", BUTXT: "Acme Corp US", WAERS: "USD", LAND1: "US"})
	x.SKB1 = append(x.SKB1, sap.SKB1{BUKRS: "1000", SAKNR: "0000120000", TXT50: "Receivables", XBILK: "X", MITKZ: "D"})
	x.KNB1 = append(x.KNB1, sap.KNB1{KUNNR: kundeEins, BUKRS: "1000", AKONT: "0000120000", ZTERM: "NT60"})
	x.KNVV = append(x.KNVV, sap.KNVV{KUNNR: kundeEins, VKORG: "1000", VTWEG: "10", SPART: "00", KONDA: "02"})
	write(t, e.dir, "both.json", x)
	_, run := e.act(t, e.run(t, e.connector(t, "both.json"), "documents", false, e.DE.String(), e.US.String()), "start")
	expectFields(t, "loaded with company 1000", report(run)["loaded"].(map[string]any), map[string]any{"customers_extended": 1.0, "customers": nil})
	_, got := e.act(t, run, "reconcile")
	if got["status"] != "reconciled" {
		t.Fatalf("both companies reconciled: got %v (%v %v)", got["status"], report(got)["diffs"], report(got)["issues"])
	}
	expectFields(t, "1000 customers", checkOf(t, got, "1000", "Customers"), map[string]any{"sap": "1", "platform": "1"})
	if got := e.salesData(t, e.partnerByName(t, "Kunde Eins")["id"].(string)); got != "1000 02, 2000 01" {
		t.Errorf("Kunde Eins's sales data in both companies: got %q, want 1000 02, 2000 01", got)
	}
}

// TestMigratedCustomerDifferences: a customer SAP changed after the
// load (other payment terms and price group, a posting block on the
// customer that joined its supplier) or that the platform lacks is a
// difference by customer number; an extract the gate would refuse fails
// the reconciliation (V235).
func TestMigratedCustomerDifferences(t *testing.T) {
	e := customerSetup(t)
	write(t, e.dir, "customers.json", withCustomers())
	run := e.run(t, e.connector(t, "customers.json"), "documents", false, e.DE.String())
	e.act(t, run, "start")
	x := withCustomers()
	x.KNB1[0].ZTERM = "NT60"
	x.KNVV[0].KONDA, x.KNVV[1].KONDA = "02", "02"
	x.KNB1[1].SPERR = sap.Yes
	x.KNA1 = append(x.KNA1, sap.KNA1{KUNNR: "0000500009", NAME1: "Neu GmbH", LAND1: "DE"})
	x.KNB1 = append(x.KNB1, sap.KNB1{KUNNR: "0000500009", BUKRS: "2000", AKONT: "0000120000", ZTERM: "NT30"},
		sap.KNB1{KUNNR: "0000500099", BUKRS: "2000", AKONT: "0000120000", ZTERM: "NT30"})
	write(t, e.dir, "customers.json", x)
	_, got := e.act(t, run, "reconcile")
	if got["status"] != "failed" {
		t.Fatalf("status: got %v, want failed", got["status"])
	}
	var diffs []string
	for _, d := range report(got)["diffs"].([]any) {
		m := d.(map[string]any)
		diffs = append(diffs, fmt.Sprintf("%v: %v | %v", m["key"], m["sap"], m["platform"]))
	}
	want := []string{
		"customer 0000500001: Kunde Eins; reconciliation account 120000; payment terms NT60; sales data with price group 02; collections account iban DE ending 2051 | " +
			"Kunde Eins; reconciliation account 120000; payment terms NT30; sales data with price group 01; collections account iban DE ending 2051",
		"customer 0000500002: supplier of vendor 1; reconciliation account 120000; payment terms NT30; blocked for posting; no sales data | " +
			"supplier of vendor 1; reconciliation account 120000; payment terms NT30; sales data without price group",
		"customer 0000500009: Neu GmbH; reconciliation account 120000; payment terms NT30; no sales data | none",
	}
	if !slices.Equal(diffs, want) {
		t.Errorf("diffs: got\n%s\nwant\n%s", strings.Join(diffs, "\n"), strings.Join(want, "\n"))
	}
	if issues := fmt.Sprint(report(got)["issues"]); !strings.Contains(issues, "0000500099") {
		t.Errorf("reconciliation issues: got %s, want the company data of no customer refused", issues)
	}
}

// TestCustomerQualityGate: a customer listed twice, company data listed
// twice or of no customer, sales area data of a sales organization TVKO
// does not assign and a contact person of no customer refuse the run
// (V235).
func TestCustomerQualityGate(t *testing.T) {
	e := customerSetup(t)
	x := withCustomers()
	x.KNA1 = append(x.KNA1, sap.KNA1{KUNNR: kundeEins, NAME1: "Kunde Eins, again", LAND1: "DE"})
	x.KNB1 = append(x.KNB1, sap.KNB1{KUNNR: tinyKunde, BUKRS: "2000", AKONT: "0000120000", ZTERM: "NT30"},
		sap.KNB1{KUNNR: "0000500099", BUKRS: "2000", AKONT: "0000120000", ZTERM: "NT30"})
	x.KNVV = append(x.KNVV, sap.KNVV{KUNNR: tinyKunde, VKORG: "9000", VTWEG: "10", SPART: "00"})
	x.KNVK = append(x.KNVK, sap.KNVK{PARNR: "0000000102", KUNNR: "0000500098"})
	write(t, e.dir, "bad.json", x)
	_, got := e.act(t, e.run(t, e.connector(t, "bad.json"), "documents", false, e.DE.String()), "start")
	if got["status"] != "failed" {
		t.Fatalf("status: got %v, want failed", got["status"])
	}
	q := quality(got)
	for _, want := range []string{
		"error KNA1 " + kundeEins + ": the customer is listed twice",
		"error KNB1 " + tinyKunde + "/2000: the row is listed twice",
		"error KNB1 0000500099/2000: customer 0000500099 is not in KNA1",
		"error KNVV " + tinyKunde + "/9000/10/00: sales organization 9000 is not in TVKO, which assigns it its company code",
	} {
		if !strings.Contains(q, want) {
			t.Errorf("quality: got\n%s\nwant it to hold %s", q, want)
		}
	}
	if strings.Contains(q, "0000500098") {
		t.Errorf("quality: got\n%s\nwant the contact person of no customer of the scope left out of the extract", q)
	}
}

// withMoreCustomers is withCustomers over companies 2000 and 1000 (V235):
// a customer without a name and one whose Canadian bank details the
// platform cannot hold, held back; Kunde Eins with a sales area deleted
// and one of company 1000, where it has no company data; Tiny GmbH with
// its own name, a VAT number, an address, bank details, a language and a
// trading partner, which the supplier keeps; and customers in language
// Z1, with an address that is not one, of a UAE address with a TRN, of
// group company 1000, with an open invoice, and of a company ID of no
// company code.
func withMoreCustomers() *sap.Extract {
	x := withCustomers()
	x.T001 = append(x.T001, sap.T001{BUKRS: "1000", BUTXT: "Acme Corp US", WAERS: "USD", LAND1: "US", RCOMP: "001000"})
	x.SKB1 = append(x.SKB1, sap.SKB1{BUKRS: "1000", SAKNR: "0000120000", TXT50: "Receivables", XBILK: "X", MITKZ: "D"})
	add := func(r sap.KNA1) {
		x.KNA1 = append(x.KNA1, r)
		x.KNB1 = append(x.KNB1, sap.KNB1{KUNNR: r.KUNNR, BUKRS: "2000", AKONT: "0000120000", ZTERM: "NT30"})
	}
	add(sap.KNA1{KUNNR: "0000600001", LAND1: "DE"})
	add(sap.KNA1{KUNNR: "0000600002", NAME1: "Maple Ltd", LAND1: "CA"})
	x.KNBK = append(x.KNBK, sap.KNBK{KUNNR: "0000600002", BANKS: "CA", BANKL: "1", BANKN: "12"})
	add(sap.KNA1{KUNNR: "0000600003", NAME1: "Sprache GmbH", LAND1: "DE", SPRAS: "Z1", ADRNR: "A9"})
	add(sap.KNA1{KUNNR: "0000600004", NAME1: "Gulf Trading LLC", LAND1: "AE", STCEG: "100000000000003"})
	add(sap.KNA1{KUNNR: "0000600005", NAME1: "Acme Corp US", LAND1: "US", VBUND: "001000"})
	add(sap.KNA1{KUNNR: "0000600006", NAME1: "Outside Group", LAND1: "DE", VBUND: "009999"})
	x.KNVV = append(x.KNVV, sap.KNVV{KUNNR: kundeEins, VKORG: "2000", VTWEG: "30", SPART: "00", LOEVM: sap.Deleted},
		sap.KNVV{KUNNR: kundeEins, VKORG: "1000", VTWEG: "10", SPART: "00"})
	for i, r := range x.KNA1 {
		if r.KUNNR == tinyKunde {
			x.KNA1[i].NAME1, x.KNA1[i].STCEG, x.KNA1[i].ADRNR, x.KNA1[i].SPRAS, x.KNA1[i].VBUND = "Tiny Sales GmbH", "DE222", "A1", "D", "001000"
		}
	}
	x.KNBK = append(x.KNBK, sap.KNBK{KUNNR: tinyKunde, BANKS: "DE", BANKN: "DE89370400440532013000"})
	// An open invoice of the group company's customer, whose lines take its
	// trading partner (V007).
	x.ACDOCA = append(x.ACDOCA, customerLine("0100000030", "000001", "20260316", "0000120000", "70.00", "0000600005", "IC-1"),
		customerLine("0100000030", "000002", "20260316", "0000520000", "-70.00", "", "IC-1"))
	return x
}

// TestMigratedCustomerWarnings: what withMoreCustomers holds that the
// platform cannot is a warning naming its record, and the rest loads and
// reconciles in both companies; a later run whose extract no longer has
// the vendor joins its customer to the supplier an earlier run loaded
// (V235).
func TestMigratedCustomerWarnings(t *testing.T) {
	e := customerSetup(t)
	write(t, e.dir, "more.json", withMoreCustomers())
	_, got := e.act(t, e.run(t, e.connector(t, "more.json"), "documents", false, e.DE.String(), e.US.String()), "start")
	if got["status"] != "loaded" {
		t.Fatalf("status: got %v (%v %v), want loaded", got["status"], quality(got), loadIssues(got))
	}
	q := quality(got)
	for _, want := range []string{
		"warning KNA1 0000600001: held back: it has no name (KNA1-NAME1)",
		"warning KNA1 0000600002: held back: ",
		"warning KNVV " + kundeEins + "/2000/30/00: sales area data flagged for deletion in SAP (KNVV-LOEVM); not migrated",
		"warning KNVV " + kundeEins + "/1000/10/00: sales area of company 1000, where the customer has no company data (KNB1); not migrated",
		"warning KNA1 " + tinyKunde + ": joins the supplier of vendor 0000000001, whose general data the partner keeps: its name and tax number 1 " +
			"differ from the vendor's; its VAT registration number (KNA1-STCEG); its central address (KNA1-ADRNR); its bank details (KNBK); " +
			"its language (KNA1-SPRAS); its trading partner (KNA1-VBUND) are not taken over",
		`warning KNA1 0000600003: language key "Z1" (KNA1-SPRAS) has no language tag the platform knows; the customer loads without a language`,
		"warning KNA1 0000600003: the customer has ",
		"warning KNA1 0000600006: names trading partner 009999 (KNA1-VBUND), which is the company ID of no company code in the extract (T001-RCOMP): " +
			"the customer loads linked to no company of the group",
	} {
		if !strings.Contains(q, want) {
			t.Errorf("quality: got\n%s\nwant it to hold %s", q, want)
		}
	}
	gulf := e.partnerByName(t, "Gulf Trading LLC")
	if x := fmt.Sprint(gulf["tax_identifiers"]); !strings.Contains(x, "AE_VAT_TRN") {
		t.Errorf("the UAE customer's tax numbers: got %s, want its TRN under AE_VAT_TRN", x)
	}
	if gc := e.partnerByName(t, "Acme Corp US")["group_company_id"]; gc != e.US.String() {
		t.Errorf("group company: got %v, want %s", gc, e.US)
	}
	_, got = e.act(t, got, "reconcile")
	if got["status"] != "reconciled" {
		t.Fatalf("reconciled: got %v (%v %v)", got["status"], report(got)["diffs"], report(got)["issues"])
	}
	e.joinEarlierSupplier(t)
}

// joinEarlierSupplier loads tiny's vendor alone, then a customer naming it
// from an extract without vendors: the customer joins the supplier the
// earlier run loaded.
func (e env) joinEarlierSupplier(t *testing.T) {
	t.Helper()
	vendor := tiny()
	vendor.LFA1[0].LIFNR, vendor.LFB1[0].LIFNR, vendor.LFBK[0].LIFNR = "0000000007", "0000000007", "0000000007"
	vendor.LFA1[0].NAME1 = "Seven GmbH"
	vendor.EKKO, vendor.EKPO, vendor.MSEG, vendor.RBKP, vendor.RSEG, vendor.ACDOCA = nil, nil, nil, nil, nil, nil
	write(t, e.dir, "vendor.json", vendor)
	e.act(t, e.run(t, e.connector(t, "vendor.json"), "documents", false, e.DE.String()), "start")
	x := tiny()
	x.LFA1, x.LFB1, x.LFBK, x.EKKO, x.EKPO, x.MSEG, x.RBKP, x.RSEG, x.ACDOCA = nil, nil, nil, nil, nil, nil, nil, nil, nil
	x.SKB1 = append(x.SKB1, sap.SKB1{BUKRS: "2000", SAKNR: "0000120000", TXT50: "Receivables", XBILK: "X", MITKZ: "D"})
	x.KNA1 = []sap.KNA1{{KUNNR: "0000700001", NAME1: "Seven GmbH", LAND1: "DE", LIFNR: "0000000007"}}
	x.KNB1 = []sap.KNB1{{KUNNR: "0000700001", BUKRS: "2000", AKONT: "0000120000", ZTERM: "NT30"}}
	write(t, e.dir, "customer.json", x)
	_, got := e.act(t, e.run(t, e.connector(t, "customer.json"), "documents", false, e.DE.String()), "start")
	expectFields(t, "loaded", report(got)["loaded"].(map[string]any), map[string]any{"customers_of_suppliers": 1.0, "customers": nil})
	if roles := fmt.Sprint(e.partnerByName(t, "Seven GmbH")["roles"]); roles != "[customer supplier]" {
		t.Errorf("Seven GmbH's roles: got %s, want [customer supplier]", roles)
	}
}

// TestCustomerDatabaseFailures loads customers, extends them to company
// 1000 and reconciles them with each database statement failing in turn,
// each call rolled back, the runs it builds on committed (V235).
func TestCustomerDatabaseFailures(t *testing.T) {
	e := customerSetup(t)
	h := endpoints(e.dir)
	yes := func(int32) error { return nil }
	write(t, e.dir, "customers.json", withCustomers())
	first := e.run(t, e.connector(t, "customers.json"), "documents", false, e.DE.String())
	call := func(name string, fn func(context.Context, uuid.UUID, func(int32) error) (operations.Operation, error), run map[string]any) {
		apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, name, func(ctx context.Context) error {
			_, err := fn(ctx, uuid.MustParse(run["id"].(string)), yes)
			return err
		})
	}
	call("load", h.StartRun, first)
	e.act(t, first, "start")
	x := withMoreCustomers()
	x.KNB1 = append(x.KNB1, sap.KNB1{KUNNR: kundeEins, BUKRS: "1000", AKONT: "0000120000", ZTERM: "NT60"})
	write(t, e.dir, "more.json", x)
	more := e.run(t, e.connector(t, "more.json"), "documents", false, e.DE.String(), e.US.String())
	call("extend", h.StartRun, more)
	e.act(t, more, "start")
	call("reconcile", h.ReconcileRun, more)
}

// TestMigratedCustomerBeforeItsVendor: a customer an earlier run loaded
// as a partner of its own, because the vendor KNA1-LIFNR names was out of
// that run's scope, stays that partner when a later run loads the vendor:
// the run warns, and both companies reconcile (V235).
func TestMigratedCustomerBeforeItsVendor(t *testing.T) {
	e := customerSetup(t)
	x := tiny()
	x.EKKO, x.EKPO, x.MSEG, x.RBKP, x.RSEG, x.ACDOCA = nil, nil, nil, nil, nil, nil
	x.T001 = append(x.T001, sap.T001{BUKRS: "1000", BUTXT: "Acme Corp US", WAERS: "USD", LAND1: "US"})
	x.SKB1 = append(x.SKB1, sap.SKB1{BUKRS: "1000", SAKNR: "0000211000", MITKZ: "K"},
		sap.SKB1{BUKRS: "2000", SAKNR: "0000120000", TXT50: "Receivables", XBILK: "X", MITKZ: "D"})
	x.LFB1[0].BUKRS = "1000"
	x.KNA1 = []sap.KNA1{{KUNNR: "0000800001", NAME1: "Early GmbH", LAND1: "DE", LIFNR: "0000000001"}}
	x.KNB1 = []sap.KNB1{{KUNNR: "0000800001", BUKRS: "2000", AKONT: "0000120000", ZTERM: "NT30"}}
	write(t, e.dir, "x.json", x)
	conn := e.connector(t, "x.json")
	_, got := e.act(t, e.run(t, conn, "documents", false, e.DE.String()), "start")
	expectFields(t, "first run", report(got)["loaded"].(map[string]any), map[string]any{"customers": 1.0, "suppliers": nil})
	_, got = e.act(t, e.run(t, conn, "documents", false, e.DE.String(), e.US.String()), "start")
	if got["status"] != "loaded" {
		t.Fatalf("second run: got %v (%v %v), want loaded", got["status"], quality(got), loadIssues(got))
	}
	want := "warning KNA1 0000800001: names vendor 0000000001 (KNA1-LIFNR), but an earlier run took the customer over as a partner of its own"
	if q := quality(got); !strings.Contains(q, want) {
		t.Errorf("quality: got\n%s\nwant it to hold %s", q, want)
	}
	expectFields(t, "second run", report(got)["loaded"].(map[string]any), map[string]any{"customers_of_suppliers": nil, "suppliers": 1.0})
	_, got = e.act(t, got, "reconcile")
	if got["status"] != "reconciled" {
		t.Errorf("reconciled: got %v (%v %v)", got["status"], report(got)["diffs"], report(got)["issues"])
	}
}

// blockedVendor is tiny's vendor alone, blocked in SAP (LFA1-SPERR), with
// company 2000's customer reconciliation account.
func blockedVendor() *sap.Extract {
	x := tiny()
	x.EKKO, x.EKPO, x.MSEG, x.RBKP, x.RSEG, x.ACDOCA = nil, nil, nil, nil, nil, nil
	x.LFA1[0].SPERR = sap.Yes
	x.SKB1 = append(x.SKB1, sap.SKB1{BUKRS: "2000", SAKNR: "0000120000", TXT50: "Receivables", XBILK: "X", MITKZ: "D"})
	return x
}

// TestMigratedCustomerOfABlockedSupplier: a customer joining a supplier
// SAP blocks gets its company data and no sales data, a warning saying
// why, whether the extract carries the vendor's block or an earlier run
// blocked the supplier and the extract no longer has the vendor, and the
// run reconciles; a second customer naming the vendor is held back
// (V235).
func TestMigratedCustomerOfABlockedSupplier(t *testing.T) {
	for name, vendorInExtract := range map[string]bool{"in the extract": true, "blocked by an earlier run": false} {
		t.Run(name, func(t *testing.T) {
			e := customerSetup(t).in(t)
			write(t, e.dir, "vendor.json", blockedVendor())
			e.act(t, e.run(t, e.connector(t, "vendor.json"), "documents", false, e.DE.String()), "start")
			x := blockedVendor()
			if !vendorInExtract {
				x.LFA1, x.LFB1, x.LFBK = nil, nil, nil
			}
			for _, k := range []string{"0000900001", "0000900002"} {
				x.KNA1 = append(x.KNA1, sap.KNA1{KUNNR: k, NAME1: "Tiny GmbH", LAND1: "DE", LIFNR: "0000000001"})
				x.KNB1 = append(x.KNB1, sap.KNB1{KUNNR: k, BUKRS: "2000", AKONT: "0000120000", ZTERM: "NT30"})
				x.KNVV = append(x.KNVV, sap.KNVV{KUNNR: k, VKORG: "2000", VTWEG: "10", SPART: "00"})
			}
			x.TVKO = []sap.TVKO{{VKORG: "2000", BUKRS: "2000"}}
			write(t, e.dir, "customer.json", x)
			_, got := e.act(t, e.run(t, e.connector(t, "customer.json"), "documents", false, e.DE.String()), "start")
			if got["status"] != "loaded" {
				t.Fatalf("status: got %v (%v %v), want loaded", got["status"], quality(got), loadIssues(got))
			}
			expectFields(t, "loaded", report(got)["loaded"].(map[string]any), map[string]any{"customers_of_suppliers": 1.0})
			found := quality(got) + "\n" + strings.Join(loadIssues(got), "\n")
			for _, want := range []string{"KNA1 0000900002: held back: vendor 0000000001 (KNA1-LIFNR) is customer 0000900001's too",
				"KNVV 0000900001/2000/10/00: sales area of company 2000: the customer joins the supplier of vendor 0000000001, which is blocked"} {
				if !strings.Contains(found, want) {
					t.Errorf("findings: got\n%s\nwant them to hold %s", found, want)
				}
			}
			tinyGmbH := e.partnerByName(t, "Tiny GmbH")
			if got := e.salesData(t, tinyGmbH["id"].(string)); got != "" {
				t.Errorf("sales data: got %q, want none", got)
			}
			_, got = e.act(t, got, "reconcile")
			if got["status"] != "reconciled" {
				t.Errorf("reconciled: got %v (%v %v)", got["status"], report(got)["diffs"], report(got)["issues"])
			}
		})
	}
}

// TestMigratedCustomerOfARefusedSupplier: a customer naming a vendor whose
// supplier the load refuses is not loaded either, and the run fails for
// the supplier's refusal alone (V235).
func TestMigratedCustomerOfARefusedSupplier(t *testing.T) {
	e := customerSetup(t)
	x := blockedVendor()
	x.LFA1[0].SPERR, x.LFA1[0].LAND1 = "", "ZZ"
	x.KNA1 = []sap.KNA1{{KUNNR: "0000900001", NAME1: "Tiny GmbH", LAND1: "DE", LIFNR: "0000000001"}}
	x.KNB1 = []sap.KNB1{{KUNNR: "0000900001", BUKRS: "2000", AKONT: "0000120000", ZTERM: "NT30"}}
	write(t, e.dir, "x.json", x)
	_, got := e.act(t, e.run(t, e.connector(t, "x.json"), "documents", false, e.DE.String()), "start")
	if got["status"] != "failed" {
		t.Fatalf("status: got %v, want failed", got["status"])
	}
	if load := strings.Join(loadIssues(got), "\n"); !strings.HasPrefix(load, "LFA1 0000000001: ") || strings.Contains(load, "KNA1") {
		t.Errorf("load refusals: got\n%s\nwant the supplier's alone", load)
	}
}
