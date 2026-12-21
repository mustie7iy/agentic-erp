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
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/sap"
)

// priceConfig is customerConfig with the condition types the prices
// name: PR00 a price, K007 a percentage discount, KA00 a fixed discount,
// KZ00 a surcharge and HD00 a header discount; KF00 is none.
func priceConfig(c *config.Config) {
	customerConfig(c)
	c.Pricing.ConditionTypes = []config.ConditionType{{Code: "PR00", Name: "Price", Kind: config.ConditionPrice},
		{Code: "K007", Name: "Customer discount", Kind: config.ConditionDiscountPercent},
		{Code: "KA00", Name: "Fixed discount", Kind: config.ConditionDiscountAmount},
		{Code: "KZ00", Name: "Surcharge", Kind: config.ConditionSurchargeAmount},
		{Code: "HD00", Name: "Header discount", Kind: config.ConditionDiscountPercent, Header: true}}
}

// priceSetup is a tenant with withPrices' configuration whose people may
// also read materials, customers and prices.
func priceSetup(t *testing.T) env {
	t.Helper()
	return stockSetupWith(t, priceConfig, append(slices.Clone(customerPerms), "sales.price.read")...)
}

// condition is a condition record of sales organization 2000 and
// distribution channel 10, valid from 1 January 2026 without end, in an
// access table by its customer (A005 with one, A004 without), with its
// one item.
type condition struct {
	knumh, kschl, matnr, kunnr string
	item                       sap.KONP
}

// add adds the record and its item to the extract.
func (c condition) add(x *sap.Extract) {
	c.item.KNUMH, c.item.KOPOS, c.item.KAPPL, c.item.KSCHL = c.knumh, "01", sap.ApplicationSales, c.kschl
	x.KONP = append(x.KONP, c.item)
	if c.kunnr == "" {
		x.A004 = append(x.A004, sap.A004{KAPPL: sap.ApplicationSales, KSCHL: c.kschl, VKORG: "2000", VTWEG: "10", MATNR: c.matnr, DATBI: "99991231",
			DATAB: "20260101", KNUMH: c.knumh})
		return
	}
	x.A005 = append(x.A005, sap.A005{KAPPL: sap.ApplicationSales, KSCHL: c.kschl, VKORG: "2000", VTWEG: "10", KUNNR: c.kunnr, MATNR: c.matnr,
		DATBI: "99991231", DATAB: "20260101", KNUMH: c.knumh})
}

func price(kbetr, konwa, kpein, kmein string) sap.KONP {
	return sap.KONP{KRECH: sap.CalcQuantity, KBETR: kbetr, KONWA: konwa, KPEIN: kpein, KMEIN: kmein}
}

func fixed(kbetr string) sap.KONP {
	return sap.KONP{KRECH: sap.CalcFixed, KBETR: kbetr, KONWA: "EUR"}
}

// withPrices is withMaterials with withCustomers' customer master and
// company 2000's sales prices (V277): five records taken over (steel
// sheet M-1's price for everyone, Kunde Eins's price of shelving M-2 by
// the box of 10 until the end of 2027 and its 5 percent discount on M-1,
// a fixed discount on M-2 and Tiny GmbH's released surcharge on it in
// A305), records held back with their reasons, and records SAP no longer
// applies, left out.
func withPrices() *sap.Extract {
	x, c, base := withMaterials(), withCustomers(), tiny()
	x.KNA1, x.KNB1, x.KNB5, x.KNVV, x.KNVP, x.KNVK, x.KNBK, x.TVKO, x.ADR6 = c.KNA1, c.KNB1, c.KNB5, c.KNVV, c.KNVP, c.KNVK, c.KNBK, c.TVKO, c.ADR6
	x.SKB1 = append(x.SKB1, c.SKB1[len(base.SKB1):]...)
	x.ADRC = append(x.ADRC, c.ADRC[len(base.ADRC):]...)
	for _, r := range []condition{
		{"0000000001", "PR00", "M-1", "", price("12.50", "EUR", "", "KG")},
		{"0000000002", "PR00", "M-2", kundeEins, price("99.00", "EUR", "10", "BOX")},
		{"0000000003", "K007", "M-1", kundeEins, sap.KONP{KRECH: sap.CalcPercentage, KBETR: "-50.00"}},
		{"0000000004", "KA00", "M-2", "", fixed("-2.00")},
		{"0000000006", "KF00", "M-1", "", price("1.00", "EUR", "1", "KG")},
		{"0000000008", "PR00", "M-2", "", price("80.00", "EUR", "1", "EA")},
		{"0000000009", "PR00", "M-3", "", price("1.00", "EUR", "1", "ST")},
		{"0000000010", "PR00", "M-1", gesperrt, price("11.00", "EUR", "1", "KG")},
		{"0000000011", "PR00", "M-1", erika, price("11.00", "EUR", "1", "KG")},
		{"0000000012", "PR00", "M-1", heldBack, sap.KONP{KRECH: sap.CalcPercentage, KBETR: "-10.00"}},
		{"0000000013", "K007", "M-2", "", sap.KONP{KRECH: sap.CalcPercentage, KBETR: "-1000.00"}},
		{"0000000014", "PR00", "M-2", tinyKunde, price("5", "XXX", "0.5", "ZZ")},
		{"0000000015", "PR00", "M-1", tinyKunde, price("10.00", "EUR", "1", "KG")},
		{"0000000016", "PR00", "M-1", tinyKunde, price("10.50", "EUR", "1", "KG")},
		{"0000000017", "HD00", "M-1", "", sap.KONP{KRECH: sap.CalcPercentage, KBETR: "-20.00"}},
		{"0000000020", "PR00", "M-2", tinyKunde, price("1.00", "EUR", "1", "EA")},
		{"0000000021", "PR00", "M-2", unbekannt, price("1.00", "EUR", "1", "EA")},
		{"0000000022", "KZ00", "M-1", "", fixed("-1.00")},
		{"0000000023", "PR00", "M-6", "", price("1.00", "EUR", "1", "EA")},
	} {
		r.add(x)
	}
	x.A005[0].DATBI = "20271231"
	x.KONM = []sap.KONM{{KNUMH: "0000000008", KOPOS: "01"}}
	x.KONW = []sap.KONW{{KNUMH: "0000000008", KOPOS: "01"}} // a value scale beside the quantity scale
	for i, r := range x.A005 {
		switch r.KNUMH {
		case "0000000016":
			x.A005[i].VTWEG = "20" // the same key as 0000000015 from another sales area
		case "0000000020":
			x.A005[i].KAPPL = "M"
		}
	}
	x.A305 = []sap.A305{{KAPPL: sap.ApplicationSales, KSCHL: "KZ00", VKORG: "2000", VTWEG: "10", KUNNR: tinyKunde, MATNR: "M-2", KFRST: "",
		DATBI: "99991231", DATAB: "20260101", KNUMH: "0000000005"},
		{KAPPL: sap.ApplicationSales, KSCHL: "PR00", VKORG: "2000", VTWEG: "10", KUNNR: kundeEins, MATNR: "M-1", KFRST: "A",
			DATBI: "99991231", DATAB: "20260101", KNUMH: "0000000007"},
		// Flagged for deletion, and valid until before the run's day: left out.
		{KAPPL: sap.ApplicationSales, KSCHL: "PR00", VKORG: "2000", VTWEG: "10", KUNNR: kundeEins, MATNR: "M-2", DATBI: "99991231",
			DATAB: "20260101", KNUMH: "0000000030"},
		{KAPPL: sap.ApplicationSales, KSCHL: "PR00", VKORG: "2000", VTWEG: "10", KUNNR: kundeEins, MATNR: "M-2", DATBI: "20260630",
			DATAB: "20260101", KNUMH: "0000000031"}}
	x.KONP = append(x.KONP, sap.KONP{KNUMH: "0000000005", KOPOS: "01", KAPPL: sap.ApplicationSales, KSCHL: "KZ00", KRECH: sap.CalcFixed, KBETR: "1.50", KONWA: "EUR"},
		sap.KONP{KNUMH: "0000000007", KOPOS: "01", KAPPL: sap.ApplicationSales, KSCHL: "PR00", KRECH: sap.CalcQuantity, KBETR: "9.00", KONWA: "EUR", KMEIN: "KG"},
		sap.KONP{KNUMH: "0000000007", KOPOS: "02", KAPPL: sap.ApplicationSales, KSCHL: "PR00", KRECH: sap.CalcQuantity, KBETR: "8.00", KONWA: "EUR", KMEIN: "KG"},
		sap.KONP{KNUMH: "0000000030", KOPOS: "01", KAPPL: sap.ApplicationSales, KSCHL: "PR00", KRECH: sap.CalcQuantity, KBETR: "1.00", KONWA: "EUR", KMEIN: "EA",
			LOEVM_KO: sap.Yes},
		sap.KONP{KNUMH: "0000000031", KOPOS: "01", KAPPL: sap.ApplicationSales, KSCHL: "PR00", KRECH: sap.CalcQuantity, KBETR: "1.00", KONWA: "EUR", KMEIN: "EA"})
	return x
}

// priceFindings are the warnings withPrices' records raise, each by its
// record, and the records left out without one.
var priceFindings = map[string]string{
	"0000000006": "condition type KF00 is not one of the configuration's (pricing.condition_types)",
	"0000000007": "its release status \"A\" (A305-KFRST) is not released; it has 2 condition items (KONP)",
	"0000000008": "it has a scale (KONM, KONW)",
	"0000000009": "material M-3 is not taken over",
	"0000000010": "customer 500005 is blocked for posting in company 2000 (KNB1-SPERR, KNA1-SPERR)",
	"0000000011": "customer 500003 has no sales data in company 2000",
	"0000000012": "customer 500004 is not taken over; its calculation type \"A\" (KONP-KRECH) is not C",
	"0000000013": "is not a discount, a negative percentage of less than 100 percent",
	"0000000014": "its rate \"5\" XXX (KONP-KBETR, KONWA) is not an amount above zero in a known currency; its pricing unit \"0.5\" (KONP-KPEIN) " +
		"is not a whole number of at least 1; its unit \"ZZ\" (KONP-KMEIN) is no unit of measure",
	"0000000015": "condition records 0000000016 price it too for company 2000",
	"0000000016": "condition records 0000000015 price it too for company 2000",
	"0000000017": "condition type HD00 is a header condition type",
	"0000000020": "application \"M\" is not sales (V)",
	"0000000021": "customer 500007 is not taken over",
	"0000000022": "is not an amount above zero in a known currency",
	"0000000023": "material M-6 is not taken over",
}

// checkPriceFindings checks each record's warning, and that the records
// left out raise none.
func checkPriceFindings(t *testing.T, q string) {
	t.Helper()
	for knumh, want := range priceFindings {
		t.Run(knumh, func(t *testing.T) {
			line := ""
			for l := range strings.Lines(q) {
				if strings.Contains(l, " "+knumh+": ") {
					line = l
				}
			}
			if !strings.HasPrefix(line, "warning ") || !strings.Contains(line, want) {
				t.Errorf("finding of %s: got %q, want a warning holding %q", knumh, line, want)
			}
		})
	}
	for _, knumh := range []string{"0000000030", "0000000031", "0000000001", "0000000005"} {
		if strings.Contains(q, knumh) {
			t.Errorf("quality: got\n%s\nwant no finding of %s", q, knumh)
		}
	}
}

// numberOf is the number of the material taken over from the MATNR.
func (e env) numberOf(t *testing.T, matnr string) string {
	t.Helper()
	var n string
	if err := pgtest.Admin(t).QueryRow(context.Background(), `SELECT m.number FROM materials.material m JOIN integration.external_ref r
		ON r.tenant_id = m.tenant_id AND r.entity_id = m.id WHERE r.tenant_id = $2 AND r.object = 'MARA' AND r.external_key = $1`,
		matnr, e.Tenant.ID).Scan(&n); err != nil {
		t.Fatalf("material %s: %v", matnr, err)
	}
	return n
}

// pricesOfBatch are the price records of the batch as "item key customer
// type kind rate from to".
func (e env) pricesOfBatch(t *testing.T, batch string) []string {
	t.Helper()
	page, _ := e.Must(200, "GET", "/v1/sales-prices?page_size=50&batch_id="+batch, "", "")
	var out []string
	for _, it := range page["items"].([]any) {
		m := it.(map[string]any)
		rate := fmt.Sprint(m["percent"])
		for _, f := range []string{"unit_price", "amount"} {
			if a, ok := m[f].(map[string]any); ok {
				rate = fmt.Sprintf("%v %v per %v %v", a["amount"], a["currency"], m["price_unit"], m["unit"])
			}
		}
		out = append(out, fmt.Sprintf("%v %v %v %v %s %v-%v", m["item_key"], m["customer_name"], m["condition_type"], m["kind"], rate, m["valid_from"], m["valid_to"]))
	}
	slices.Sort(out)
	return out
}

// TestMigratedPrices (V277): a run takes the extract's condition records
// over as the company's price records in one batch of origin sap, each by
// the material's number and the customer's partner, and holds back what
// the platform cannot hold with its reasons; the reconciliation agrees,
// and a run of the same extract takes nothing over again. A record that
// differs from SAP's since fails the reconciliation, naming it.
func TestMigratedPrices(t *testing.T) {
	e := priceSetup(t)
	write(t, e.dir, "prices.json", withPrices())
	conn := e.connector(t, "prices.json")
	_, got := e.act(t, e.run(t, conn, "documents", false, e.DE.String()), "start")
	if got["status"] != "loaded" {
		t.Fatalf("status: got %v (%s %v), want loaded", got["status"], quality(got), loadIssues(got))
	}
	checkPriceFindings(t, quality(got))
	expectFields(t, "loaded", report(got)["loaded"].(map[string]any), map[string]any{"prices": 5.0})
	expectFields(t, "extract", report(got)["extract"].(map[string]any), map[string]any{"a004": 9.0, "a005": 10.0, "a305": 4.0, "konp": 24.0,
		"konm": 1.0, "konw": 1.0})
	batches := report(got)["price_batches"].([]any)
	if len(batches) != 1 {
		t.Fatalf("price batches: got %v, want one", batches)
	}
	b := batches[0].(map[string]any)
	expectFields(t, "price batch", b, map[string]any{"company_code": "2000", "legal_entity_id": e.DE.String(), "records": 5.0})
	m1, m2 := e.numberOf(t, "M-1"), e.numberOf(t, "M-2")
	want := []string{
		m1 + " <nil> PR00 price 12.50 EUR per 1 KG 2026-01-01-<nil>",
		m1 + " Kunde Eins K007 discount_percent 5 2026-01-01-<nil>",
		m2 + " <nil> KA00 discount_amount 2.00 EUR per <nil> <nil> 2026-01-01-<nil>",
		m2 + " Kunde Eins PR00 price 99.00 EUR per 10 BOX 2026-01-01-2027-12-31",
		m2 + " Tiny GmbH KZ00 surcharge_amount 1.50 EUR per <nil> <nil> 2026-01-01-<nil>",
	}
	slices.Sort(want)
	if got := e.pricesOfBatch(t, b["batch_id"].(string)); !slices.Equal(got, want) {
		t.Errorf("the batch's records: got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if n := count(t, `SELECT count(*) FROM sales.price_batch WHERE tenant_id = $1 AND origin = 'sap' AND reason LIKE 'Migration run %: SAP''s condition records'`,
		e.Tenant.ID); n != 1 {
		t.Errorf("batches of origin sap: got %d, want 1", n)
	}
	if n := count(t, `SELECT count(*) FROM integration.external_ref WHERE tenant_id = $1 AND object = 'KONP' AND entity_type = 'sales.price'`,
		e.Tenant.ID); n != 5 {
		t.Errorf("references KONP: got %d, want 5", n)
	}
	run := got
	if _, got = e.act(t, run, "reconcile"); got["status"] != "reconciled" {
		t.Fatalf("reconciled: got %v (%v %v)", got["status"], diffsOf(got), report(got)["issues"])
	}
	for name, want := range map[string]string{"Prices": "5", "Prices: records with differences": "0"} {
		expectFields(t, "check "+name, checkOf(t, got, "2000", name), map[string]any{"sap": want, "platform": want, "pass": true})
	}
	_, again := e.act(t, e.run(t, conn, "documents", false, e.DE.String()), "start")
	if loaded := report(again)["loaded"].(map[string]any); loaded["prices"] != nil || report(again)["price_batches"] != nil {
		t.Errorf("loaded again: got %v and batches %v, want no price", loaded, report(again)["price_batches"])
	}
	e.priceDifferences(t, again)
}

// priceDifferences reconciles the loaded run against an extract whose
// records changed since: one's rate, one taken over no longer there, one
// new.
func (e env) priceDifferences(t *testing.T, run map[string]any) {
	t.Helper()
	x := withPrices()
	x.KONP[0].KBETR = "13.00"
	x.A004 = slices.DeleteFunc(x.A004, func(r sap.A004) bool { return r.KNUMH == "0000000004" })
	x.A005[0].KNUMH, x.KONP[1].KNUMH = "0000000040", "0000000040" // Kunde Eins's price of M-2 under a record number no run took over
	x.A004 = append(x.A004, sap.A004{KAPPL: sap.ApplicationSales, KSCHL: "PR00", VKORG: "2000", VTWEG: "10", MATNR: "M-1", DATBI: "99991231",
		DATAB: "20260101", KNUMH: "0000000060"}) // no item: refused, and reported by the reconciliation
	write(t, e.dir, "prices.json", x)
	_, got := e.act(t, run, "reconcile")
	if got["status"] != "failed" {
		t.Fatalf("status: got %v, want failed", got["status"])
	}
	want := []string{
		"condition record 0000000001: material M-1; every customer; PR00 13.00 EUR per 1 KG; valid 2026-01-01 to open | " +
			"material M-1; every customer; PR00 12.50 EUR per 1 KG; valid 2026-01-01 to open",
		"condition record 0000000002: none | material M-2; customer 500001; PR00 99.00 EUR per 10 BOX; valid 2026-01-01 to 2027-12-31",
		"condition record 0000000004: none | material M-2; every customer; KA00 amount 2.00 EUR; valid 2026-01-01 to open",
		"condition record 0000000040: material M-2; customer 500001; PR00 99.00 EUR per 10 BOX; valid 2026-01-01 to 2027-12-31 | none",
	}
	var diffs []string
	for _, d := range diffsOf(got) {
		if strings.HasPrefix(d, "condition record ") {
			diffs = append(diffs, d)
		}
	}
	if !slices.Equal(diffs, want) {
		t.Errorf("diffs: got\n%s\nwant\n%s", strings.Join(diffs, "\n"), strings.Join(want, "\n"))
	}
	if issues := fmt.Sprint(report(got)["issues"]); !strings.Contains(issues, "condition record 0000000060 has no item (KONP)") {
		t.Errorf("reconciliation issues: got %s, want the record of no item refused", issues)
	}
}

// TestMigratedPricesInTwoCompanies (V277): a run of companies 1000 and
// 2000 records each company's prices in a batch of its own, in company
// code order, holds back a customer's record of a company the customer
// is not taken over into, and reconciles each company's prices alone.
func TestMigratedPricesInTwoCompanies(t *testing.T) {
	e := priceSetup(t)
	x := withPrices()
	x.T001 = append(x.T001, sap.T001{BUKRS: "1000", BUTXT: "Acme Corp US", WAERS: "USD", LAND1: "US"})
	x.SKB1 = append(x.SKB1, sap.SKB1{BUKRS: "1000", SAKNR: "0000120000", TXT50: "Receivables", XBILK: "X", MITKZ: "D"})
	x.A004 = append(x.A004, sap.A004{KAPPL: sap.ApplicationSales, KSCHL: "PR00", VKORG: "1000", VTWEG: "10", MATNR: "M-1", DATBI: "99991231",
		DATAB: "20260101", KNUMH: "0000000070"})
	x.A005 = append(x.A005, sap.A005{KAPPL: sap.ApplicationSales, KSCHL: "PR00", VKORG: "1000", VTWEG: "10", KUNNR: kundeEins, MATNR: "M-1",
		DATBI: "99991231", DATAB: "20260101", KNUMH: "0000000071"})
	x.KONP = append(x.KONP, sap.KONP{KNUMH: "0000000070", KOPOS: "01", KAPPL: sap.ApplicationSales, KSCHL: "PR00", KRECH: sap.CalcQuantity, KBETR: "9.00",
		KONWA: "USD", KMEIN: "KG"},
		sap.KONP{KNUMH: "0000000071", KOPOS: "01", KAPPL: sap.ApplicationSales, KSCHL: "PR00", KRECH: sap.CalcQuantity, KBETR: "8.00", KONWA: "USD", KMEIN: "KG"})
	write(t, e.dir, "two.json", x)
	_, got := e.act(t, e.run(t, e.connector(t, "two.json"), "documents", false, e.DE.String(), e.US.String()), "start")
	if got["status"] != "loaded" {
		t.Fatalf("status: got %v (%s %v), want loaded", got["status"], quality(got), loadIssues(got))
	}
	if q, want := quality(got), "customer 500001 is not taken over into company 1000"; !strings.Contains(q, "0000000071: ") || !strings.Contains(q, want) {
		t.Errorf("quality: got\n%s\nwant record 0000000071 held back: %s", q, want)
	}
	var batches []string
	for _, b := range report(got)["price_batches"].([]any) {
		m := b.(map[string]any)
		batches = append(batches, fmt.Sprintf("%v %v", m["company_code"], m["records"]))
	}
	if want := []string{"1000 1", "2000 5"}; !slices.Equal(batches, want) {
		t.Errorf("price batches: got %v, want %v", batches, want)
	}
	if _, got = e.act(t, got, "reconcile"); got["status"] != "reconciled" {
		t.Fatalf("reconciled: got %v (%v %v)", got["status"], diffsOf(got), report(got)["issues"])
	}
	for company, want := range map[string]string{"1000": "1", "2000": "5"} {
		expectFields(t, "check Prices of "+company, checkOf(t, got, company, "Prices"), map[string]any{"sap": want, "platform": want, "pass": true})
	}
}

// TestPercentagesOfAnExternalExtract (V277): an extract in external form
// holds its percentage discounts back, since the form SAP displays them in
// is not confirmed, and takes its prices and fixed amounts over.
func TestPercentagesOfAnExternalExtract(t *testing.T) {
	e := priceSetup(t)
	write(t, e.dir, "external.json", withPrices())
	c, _ := e.Must(201, "POST", "/v1/connectors", `{"kind": "sap_file", "name": "SAP external", "settings": {"path": "external.json", "amount_format": "external"}}`, "")
	_, got := e.act(t, e.run(t, c["id"].(string), "documents", false, e.DE.String()), "start")
	if got["status"] != "loaded" {
		t.Fatalf("status: got %v (%s %v), want loaded", got["status"], quality(got), loadIssues(got))
	}
	if q := quality(got); !strings.Contains(q, "warning A005 0000000003: ") || !strings.Contains(q, "in external form, in which a percentage is not read") {
		t.Errorf("quality: got\n%s\nwant Kunde Eins's discount 0000000003 held back for the external form", q)
	}
	expectFields(t, "loaded", report(got)["loaded"].(map[string]any), map[string]any{"prices": 4.0})
}

// TestPriceQualityGate (V277): a record of no item, named twice, of a
// sales organization TVKO does not assign or whose validity is no date,
// and an item listed twice, refuse the run.
func TestPriceQualityGate(t *testing.T) {
	e := priceSetup(t)
	x := withPrices()
	x.A004 = append(x.A004, sap.A004{KAPPL: sap.ApplicationSales, KSCHL: "PR00", VKORG: "2000", VTWEG: "10", MATNR: "M-1", DATBI: "99991231",
		DATAB: "20260101", KNUMH: "0000000050"},
		sap.A004{KAPPL: sap.ApplicationSales, KSCHL: "PR00", VKORG: "2000", VTWEG: "10", MATNR: "M-2", DATBI: "99991231", DATAB: "20260101", KNUMH: "0000000001"},
		sap.A004{KAPPL: sap.ApplicationSales, KSCHL: "PR00", VKORG: "1000", VTWEG: "10", MATNR: "M-2", DATBI: "99991231", DATAB: "20260101", KNUMH: "0000000051"},
		sap.A004{KAPPL: sap.ApplicationSales, KSCHL: "PR00", VKORG: "2000", VTWEG: "10", MATNR: "M-2", DATBI: "9999-12-31", DATAB: "20260101", KNUMH: "0000000052"})
	x.TVKO = append(x.TVKO, sap.TVKO{VKORG: "1000", BUKRS: "1000"})
	x.KONP = append(x.KONP, x.KONP[1], sap.KONP{KNUMH: "0000000051", KOPOS: "01"}, sap.KONP{KNUMH: "0000000052", KOPOS: "01"})
	x.A004 = append(x.A004, sap.A004{KAPPL: sap.ApplicationSales, KSCHL: "PR00", VKORG: "9000", VTWEG: "10", MATNR: "M-2", DATBI: "99991231", DATAB: "20260101",
		KNUMH: "0000000053"},
		sap.A004{KAPPL: sap.ApplicationSales, KSCHL: "PR00", VKORG: "2000", VTWEG: "10", MATNR: "M-2", DATBI: "20260101", DATAB: "20260102", KNUMH: "0000000054"})
	x.KONP = append(x.KONP, sap.KONP{KNUMH: "0000000053", KOPOS: "01"}, sap.KONP{KNUMH: "0000000054", KOPOS: "01"})
	write(t, e.dir, "bad.json", x)
	_, got := e.act(t, e.run(t, e.connector(t, "bad.json"), "documents", false, e.DE.String()), "start")
	if got["status"] != "failed" {
		t.Fatalf("status: got %v, want failed", got["status"])
	}
	q := quality(got)
	for _, want := range []string{
		"error A004 0000000050: condition record 0000000050 has no item (KONP)",
		"error A004 0000000001: condition record 0000000001 is named by two access table rows",
		"error KONP 0000000002/01: the condition item is listed twice",
		"error A004 0000000052: the validity 20260101 to 9999-12-31 (DATAB, DATBI) is not two dates",
		"error A004 0000000054: the validity 20260102 to 20260101 (DATAB, DATBI) is not two dates",
		"error A004 0000000053: sales organization 9000 is not assigned to a company code of the scope (TVKO)",
	} {
		if !strings.Contains(q, want) {
			t.Errorf("quality: got\n%s\nwant it to hold %s", q, want)
		}
	}
	if strings.Contains(q, "0000000051") {
		t.Errorf("quality: got\n%s\nwant the record of company 1000, outside the scope, left out of the extract", q)
	}
}

// TestPriceTakeOverRefused (V277): a record the sales prices refuse (a
// customer an earlier run took over, blocked for posting on the platform
// since) refuses the load, naming the record, and nothing is recorded.
func TestPriceTakeOverRefused(t *testing.T) {
	e := priceSetup(t)
	x := withPrices()
	write(t, e.dir, "prices.json", x)
	conn := e.connector(t, "prices.json")
	first := withPrices()
	first.A004, first.A005, first.A305, first.KONP, first.KONM = nil, nil, nil, nil, nil
	write(t, e.dir, "prices.json", first)
	if _, got := e.act(t, e.run(t, conn, "documents", false, e.DE.String()), "start"); got["status"] != "loaded" {
		t.Fatalf("the customers' run: got %v (%s)", got["status"], loadIssues(got))
	}
	if _, err := pgtest.Admin(t).Exec(context.Background(), `UPDATE partner.customer_company SET is_posting_blocked = true, version = version + 1
		WHERE tenant_id = $2 AND legal_entity_id = $3
		AND partner_id = (SELECT entity_id FROM integration.external_ref WHERE tenant_id = $2 AND object = 'KNA1' AND external_key = $1)`,
		kundeEins, e.Tenant.ID, e.DE); err != nil {
		t.Fatal(err)
	}
	write(t, e.dir, "prices.json", x)
	_, got := e.act(t, e.run(t, conn, "documents", false, e.DE.String()), "start")
	if got["status"] != "failed" {
		t.Fatalf("status: got %v, want failed", got["status"])
	}
	if issues := strings.Join(loadIssues(got), "\n"); !strings.Contains(issues, "KONP 2000: ") || !strings.Contains(issues, "KONP/0000000003") {
		t.Errorf("load refusals: got\n%s\nwant the company's records refused, naming KONP/0000000003", issues)
	}
	if n := count(t, `SELECT count(*) FROM sales.price WHERE legal_entity_id = $1`, e.DE); n != 0 {
		t.Errorf("price records: got %d, want none", n)
	}
}

// TestPriceDatabaseFailures runs a load and a reconciliation of prices
// with each of their database statements failing in turn.
func TestPriceDatabaseFailures(t *testing.T) {
	e := priceSetup(t)
	h := endpoints(e.dir)
	yes := func(int32) error { return nil }
	write(t, e.dir, "prices.json", withPrices())
	run := e.run(t, e.connector(t, "prices.json"), "documents", false, e.DE.String())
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
