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
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/sap"
)

// orderConfig is priceConfig with company 2000's output tax code A1, VAT
// at 19% on account 175000, which SAP's orders name.
func orderConfig(c *config.Config) {
	priceConfig(c)
	de := c.Company("2000")
	de.ChartOfAccounts = append(de.ChartOfAccounts, config.Account{Number: "175000", Name: "Output VAT", Type: config.Liability})
	de.TaxCodes = append(de.TaxCodes, config.TaxCode{Code: "A1", Description: "Output VAT 19%", Direction: config.TaxOutput, Kind: config.TaxStandard,
		Components: []config.TaxComponent{{Key: "vat", Jurisdiction: "DE", AccountKey: config.KeyOutput, Account: "175000",
			Rates: []config.TaxRate{{RatePercent: "19", ValidFrom: "2026-01-01"}}}}})
}

// orderSetup is a tenant with orderConfig whose people may also read
// sales orders.
func orderSetup(t *testing.T) env {
	t.Helper()
	return stockSetupWith(t, orderConfig, append(slices.Clone(customerPerms), "sales.price.read", "sales.order.read")...)
}

// sapOrderRow is an order of withOrders: its header and its items, each
// with its tax code ("" for no tax condition).
type sapOrderRow struct {
	head  sap.VBAK
	items []sap.VBAP
	taxes []string
}

// add adds the order to the extract with its pricing elements.
func (o sapOrderRow) add(x *sap.Extract) {
	o.head.KNUMV = "K" + o.head.VBELN
	x.VBAK = append(x.VBAK, o.head)
	for i, it := range o.items {
		it.VBELN = o.head.VBELN
		x.VBAP = append(x.VBAP, it)
		if o.taxes[i] != "" {
			x.KONV = append(x.KONV, sap.KONV{KNUMV: o.head.KNUMV, KPOSN: it.POSNR, KSCHL: "MWST", KOAID: sap.ConditionClassTax, MWSK1: o.taxes[i]},
				sap.KONV{KNUMV: o.head.KNUMV, KPOSN: it.POSNR, KSCHL: "PR00", KOAID: "B"})
		}
	}
}

// head is a sales order of sales area 2000/10 to the customer in EUR,
// dated 1 November 2026.
func head(vbeln, kunnr string) sap.VBAK {
	return sap.VBAK{VBELN: vbeln, VBTYP: sap.CategoryOrder, AUART: "TA", AUDAT: "20261101", VKORG: "2000", VTWEG: "10", KUNNR: kunnr, WAERK: "EUR"}
}

// line is an order item of the material from plant P1 at the net price
// per 1 of the unit.
func line(posnr, matnr, qty, unit, netpr string) sap.VBAP {
	return sap.VBAP{POSNR: posnr, MATNR: matnr, ARKTX: "Item " + matnr, KWMENG: qty, VRKME: unit, NETPR: netpr, WERKS: "P1"}
}

// withOrders is withPrices with company 2000's sales documents (V258):
// two orders taken over (Kunde Eins's order 10001, 40 of its 100 KG of
// M-1 delivered, billed and goods-issued, an item rejected and one
// complete; Tiny GmbH's order 10012, asked for before the cutover), one
// delivered in full and asked for long before (10002) and a quotation,
// left out, and orders held back, each for one reason (10011's requested
// delivery date SAP's initial 00000000, none; 10016 blocked for delivery
// with an item blocked for billing and its schedule lines for delivery).
func withOrders() *sap.Extract {
	x := withPrices()
	first := head("0000010001", kundeEins)
	first.VDATU = "20271215"
	rejected, complete := line("000020", "M-2", "5", "EA", "80.00"), line("000030", "M-2", "5", "EA", "80.00")
	rejected.ABGRU = "01"
	shelf := line("000040", "M-2", "3", "EA", "99.00")
	shelf.KPEIN, shelf.KMEIN, shelf.ARKTX = "10", "EA", ""
	past := head("0000010012", tinyKunde)
	past.VDATU = "20260101"
	byOrder := line("000010", "M-1", "1", "KG", "1.00")
	sub := line("000020", "M-1", "1", "KG", "1.00")
	sub.UEPOS = "000010"
	other := line("000020", "M-1", "1", "KG", "1.00")
	other.WERKS = "P2"
	perBox := line("000010", "M-2", "1", "EA", "1.00")
	perBox.KMEIN = "BOX"
	delivered, unset, blocked := head("0000010002", kundeEins), head("0000010011", kundeEins), head("0000010016", kundeEins)
	delivered.VDATU, unset.VDATU, blocked.LIFSK = "20250101", sap.NoDate, "01"
	unbillable := line("000010", "M-1", "1", "KG", "1.00")
	unbillable.FAKSP = "02"
	x.VBEP = []sap.VBEP{{VBELN: "0000010016", POSNR: "000010", ETENR: "0001", LIFSP: "03"}, {VBELN: "0000010016", POSNR: "000010", ETENR: "0002", LIFSP: "03"},
		{VBELN: "0000010001", POSNR: "000010", ETENR: "0001"}}
	for _, o := range []sapOrderRow{
		{first, []sap.VBAP{line("000010", "M-1", "100", "KG", "12.50"), rejected, complete, shelf}, []string{"A1", "A1", "A1", "A1"}},
		{delivered, []sap.VBAP{line("000010", "M-1", "10", "KG", "12.50")}, []string{"A1"}},
		{head("0000010003", kundeEins), []sap.VBAP{line("000010", "M-1", "10", "KG", "12.50")}, []string{"A1"}},
		{head("0000010004", kundeEins), []sap.VBAP{line("000010", "M-1", "10", "KG", "12.50")}, []string{""}},
		{head("0000010005", kundeEins), []sap.VBAP{line("000010", "M-1", "1", "KG", "1.00"), other}, []string{"A1", "A1"}},
		{head("0000010006", erika), []sap.VBAP{line("000010", "M-1", "1", "KG", "1.00")}, []string{"A1"}},
		{head("0000010007", kundeEins), []sap.VBAP{perBox}, []string{"A1"}},
		{head("0000010008", kundeEins), []sap.VBAP{line("000010", "M-1", "1", "KG", "1.00"), sub}, []string{"A1", "A1"}},
		{head("0000010009", kundeEins), []sap.VBAP{byOrder}, []string{"A1"}},
		{head("0000010010", kundeEins), []sap.VBAP{line("000010", "M-3", "1", "ST", "1.00")}, []string{"A1"}},
		{unset, []sap.VBAP{line("000010", "M-1", "1", "KG", "1.00")}, []string{"A1"}},
		{past, []sap.VBAP{line("000010", "M-1", "2.5", "KG", "11.00")}, []string{"A1"}},
		{head("0000010013", kundeEins), []sap.VBAP{line("000010", "M-1", "1", "KG", "1.00")}, []string{"V1"}},
		{head("0000010015", kundeEins), []sap.VBAP{line("000010", "M-1", "1", "KG", "0.00")}, []string{"A1"}},
		{blocked, []sap.VBAP{unbillable}, []string{"A1"}},
	} {
		o.add(x)
	}
	quote := head("0000010014", kundeEins)
	quote.VBTYP = "B"
	sapOrderRow{quote, []sap.VBAP{line("000010", "M-1", "1", "KG", "1.00")}, []string{"A1"}}.add(x)
	x.VBUP = []sap.VBUP{{VBELN: "0000010001", POSNR: "000030", GBSTA: sap.StatusComplete}, {VBELN: "0000010009", POSNR: "000010", FKSAA: sap.StatusComplete},
		{VBELN: "0080000001", POSNR: "000010", WBSTA: sap.StatusComplete, FKSTA: sap.StatusComplete},
		{VBELN: "0080000002", POSNR: "000010", WBSTA: sap.StatusComplete, FKSTA: sap.StatusComplete},
		{VBELN: "0080000003", POSNR: "000010", WBSTA: sap.StatusComplete, FKSTA: sap.StatusOpen}}
	x.LIPS = []sap.LIPS{{VBELN: "0080000001", POSNR: "000010", VGBEL: "0000010001", VGPOS: "000010", LFIMG: "40", VRKME: "KG"},
		{VBELN: "0080000002", POSNR: "000010", VGBEL: "0000010002", VGPOS: "000010", LFIMG: "10", VRKME: "KG"},
		{VBELN: "0080000003", POSNR: "000010", VGBEL: "0000010003", VGPOS: "000010", LFIMG: "4", VRKME: "KG"}}
	x.VBKD = []sap.VBKD{{VBELN: "0000010001", POSNR: sap.HeaderItem, ZTERM: "NT30"}, {VBELN: "0000010011", POSNR: sap.HeaderItem, ZTERM: "ZZ99"}}
	return x
}

// orderFindings are the warnings withOrders' orders raise, each by its
// order.
var orderFindings = map[string]string{
	"0000010003": "delivery 80000003 item 10 is not billed in full (VBUP-FKSTA): bill it in SAP before the cutover",
	"0000010004": "item 10 has no active tax condition with a tax code (KONV-KOAID D, MWSK1)",
	"0000010005": "its open items deliver from plants P1, P2; an order of the platform delivers from one",
	"0000010006": "customer 500003 has no sales data in company 2000",
	"0000010007": "item 10 its price is per BOX (KMEIN), not per its sales unit EA, and is not converted",
	"0000010008": "item 20 is a sub-item of item 10 (UEPOS)",
	"0000010009": "item 10 is billed by order (VBUP-FKSAA C)",
	"0000010010": "item 10 material M-3 is not taken over",
	"0000010011": "its payment terms ZZ99 (VBKD-ZTERM) are not configured",
	"0000010012": "requested delivery date 2026-01-01 (VDATU) is before the cutover day: it is taken over without one",
	"0000010013": "item 10 its tax code V1 (KONV-MWSK1) is not an output tax code of company 2000",
	"0000010015": "item 10 its net price \"0.00\" EUR (NETPR) is not an amount above zero",
	"0000010016": "SAP blocks its schedule lines for delivery (VBEP-LIFSP 03)",
}

// checkOrderFindings checks each order's warning, and that the orders
// left out or taken over whole raise none.
func checkOrderFindings(t *testing.T, q string) {
	t.Helper()
	for vbeln, want := range orderFindings {
		t.Run(vbeln, func(t *testing.T) {
			line := ""
			for l := range strings.Lines(q) {
				if strings.Contains(l, "VBAK "+vbeln+": ") {
					line = l
				}
			}
			if !strings.HasPrefix(line, "warning ") || !strings.Contains(line, want) {
				t.Errorf("finding of %s: got %q, want a warning holding %q", vbeln, line, want)
			}
		})
	}
	for _, vbeln := range []string{"0000010001", "0000010002", "0000010014"} {
		if strings.Contains(q, "VBAK "+vbeln) {
			t.Errorf("quality: got\n%s\nwant no finding of %s", q, vbeln)
		}
	}
}

// orderRun defines a run of company 2000 naming its revenue account
// 400000 for the orders taken over.
func (e env) orderRun(t *testing.T, connector string) map[string]any {
	t.Helper()
	return e.revenueRun(t, connector, e.Account(t, "2000", "400000"))
}

// revenueRun defines a run of company 2000 naming the account as its
// revenue account.
func (e env) revenueRun(t *testing.T, connector string, account uuid.UUID) map[string]any {
	t.Helper()
	r, _ := e.Must(201, "POST", "/v1/migration-runs", fmt.Sprintf(`{"connector_id": %q, "mode": "documents", "is_rehearsal": false,
		"scope": {"legal_entity_ids": [%q], "fiscal_year": 2026, "revenue_accounts": [{"legal_entity_id": %q, "account_id": %q}]}}`,
		connector, e.DE, e.DE, account), "")
	return r
}

// takenOrders are the company's sales orders taken over, by SAP number,
// as "status term delivery plant: item key quantity unit price per price
// unit source tax account conditions; ...".
func (e env) takenOrders(t *testing.T) map[string]string {
	t.Helper()
	page, _ := e.Must(200, "GET", "/v1/sales-orders?page_size=50&taken_over=true&legal_entity_id="+e.DE.String(), "", "")
	out := map[string]string{}
	for _, it := range page["items"].([]any) {
		o := it.(map[string]any)
		number, ok := o["source_document_number"].(string)
		if !ok {
			continue
		}
		var items []string
		for _, i := range o["items"].([]any) {
			m := i.(map[string]any)
			items = append(items, fmt.Sprintf("%v %v %v %v per %v %v %v %v", m["description"], m["quantity"].(map[string]any)["value"],
				m["quantity"].(map[string]any)["unit"], m["unit_price"].(map[string]any)["amount"], m["price_unit"], m["price_source"], m["tax_code"],
				m["account_id"] == e.Account(t, "2000", "400000").String()))
		}
		out[number] = fmt.Sprintf("%v %v %v %v: %s", o["status"], o["payment_term_code"], o["requested_delivery_date"], o["plant_code"],
			strings.Join(items, "; "))
	}
	return out
}

// TestMigratedSalesOrders (V258): a run takes SAP's open sales orders over
// as confirmed orders of the company for what is open of their items, at
// SAP's prices, keeping each SAP number; it holds back what the platform
// cannot hold with its reasons and leaves out what is not open. A run of
// the same extract takes nothing over again.
func TestMigratedSalesOrders(t *testing.T) {
	e := orderSetup(t)
	write(t, e.dir, "orders.json", withOrders())
	conn := e.connector(t, "orders.json")
	_, got := e.act(t, e.orderRun(t, conn), "start")
	if got["status"] != "loaded" {
		t.Fatalf("status: got %v (%s %v), want loaded", got["status"], quality(got), loadIssues(got))
	}
	checkOrderFindings(t, quality(got))
	expectFields(t, "loaded", report(got)["loaded"].(map[string]any), map[string]any{"sales_orders": 2.0})
	expectFields(t, "extract", report(got)["extract"].(map[string]any), map[string]any{"vbak": 16.0, "vbap": 21.0, "vbup": 5.0, "lips": 3.0,
		"vbkd": 2.0, "vbep": 3.0, "konv": 40.0})
	m2 := e.numberOf(t, "M-2")
	want := map[string]string{
		"10001": fmt.Sprintf("confirmed NT30 2027-12-15 P1: Item M-1 60 KG 12.50 per 1 manual A1 true; %s 3 EA 99.00 per 10 manual A1 true", m2),
		"10012": "confirmed NT30 <nil> P1: Item M-1 2.5 KG 11.00 per 1 manual A1 true",
	}
	if got := e.takenOrders(t); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("orders taken over: got\n%v\nwant\n%v", got, want)
	}
	if n := count(t, `SELECT count(*) FROM integration.external_ref WHERE tenant_id = $1 AND object = 'VBAK' AND entity_type = 'sales.sales_order'`,
		e.Tenant.ID); n != 2 {
		t.Errorf("references VBAK: got %d, want 2", n)
	}
	if n := count(t, `SELECT count(*) FROM audit.audit_event WHERE tenant_id = $1 AND action = 'sales.sales_order.take_over'
		AND detail ->> 'source_document_number' IN ('10001', '10012')`, e.Tenant.ID); n != 2 {
		t.Errorf("audit records of the take-over: got %d, want 2", n)
	}
	// An order created here (written directly, a draft), beside those taken over.
	if _, err := pgtest.Admin(t).Exec(context.Background(), `INSERT INTO sales.sales_order (tenant_id, id, document_number, legal_entity_id,
		customer_id, order_date, currency, payment_term_code, net_amount, status, created_by, updated_by)
		SELECT tenant_id, gen_random_uuid(), 'HERE-1', legal_entity_id, customer_id, order_date, currency, payment_term_code, net_amount, 'draft',
		created_by, created_by FROM sales.sales_order WHERE tenant_id = $1 AND source_document_number = '10012'`, e.Tenant.ID); err != nil {
		t.Fatal(err)
	}
	for query, want := range map[string]string{"source_document_number=10001": "10001", "source_document_number=10002": "",
		"taken_over=false": "<nil>", "taken_over=true": "10001 10012"} {
		t.Run(query, func(t *testing.T) {
			page, _ := e.Must(200, "GET", "/v1/sales-orders?"+query, "", "")
			var got []string
			for _, it := range page["items"].([]any) {
				got = append(got, fmt.Sprint(it.(map[string]any)["source_document_number"]))
			}
			slices.Sort(got)
			if strings.Join(got, " ") != want {
				t.Errorf("orders listed: got %q, want %q", strings.Join(got, " "), want)
			}
		})
	}
	_, again := e.act(t, e.orderRun(t, conn), "start")
	if loaded := report(again)["loaded"].(map[string]any); loaded["sales_orders"] != nil {
		t.Errorf("loaded again: got %v, want no sales order", loaded)
	}
}

// TestSalesOrderOfManyFaults (V258): one order whose open items the
// platform cannot hold for every remaining reason is held back naming each
// of them: a currency the platform lacks, a quantity of none, a delivery in
// another unit and one not goods-issued, a plant not taken over, a
// fractional pricing unit and two tax codes.
func TestSalesOrderOfManyFaults(t *testing.T) {
	e := orderSetup(t)
	x := withOrders()
	h := head("0000010030", kundeEins)
	h.WAERK = "XXX"
	zero, otherUnit, notIssued := line("000010", "M-1", "0", "KG", "1.00"), line("000020", "M-1", "5", "KG", "1.00"), line("000030", "M-1", "5", "KG", "1.00")
	elsewhere, twoTaxes := line("000040", "M-1", "5", "KG", "1.00"), line("000050", "M-1", "5", "KG", "1.00")
	elsewhere.WERKS, elsewhere.KPEIN = "P9", "0.5"
	sapOrderRow{h, []sap.VBAP{zero, otherUnit, notIssued, elsewhere, twoTaxes}, []string{"A1", "A1", "A1", "A1", "A1"}}.add(x)
	x.KONV = append(x.KONV, sap.KONV{KNUMV: "K" + h.VBELN, KPOSN: "000050", KSCHL: "MWST", KOAID: sap.ConditionClassTax, MWSK1: "V1"})
	x.LIPS = append(x.LIPS, sap.LIPS{VBELN: "0080000030", POSNR: "000010", VGBEL: h.VBELN, VGPOS: "000020", LFIMG: "1000", VRKME: "G"},
		sap.LIPS{VBELN: "0080000031", POSNR: "000010", VGBEL: h.VBELN, VGPOS: "000030", LFIMG: "1", VRKME: "KG"})
	x.VBUP = append(x.VBUP, sap.VBUP{VBELN: "0080000031", POSNR: "000010", WBSTA: sap.StatusPartly, FKSTA: sap.StatusOpen})
	write(t, e.dir, "faults.json", x)
	_, got := e.act(t, e.orderRun(t, e.connector(t, "faults.json")), "start")
	q := quality(got)
	for _, want := range []string{
		`its currency "XXX" (WAERK) is not known`,
		`item 10 orders "0" (KWMENG), which is not a quantity above zero`,
		`item 20 delivery 80000030 item 10 delivers "1000" G (LIPS-LFIMG, VRKME), not a quantity in the sales unit KG`,
		"item 30 delivery 80000031 item 10 is not goods-issued in full (VBUP-WBSTA)",
		"item 40 plant P9 is not taken over into company 2000",
		`item 40 its pricing unit "0.5" (KPEIN) is not a whole number of at least 1`,
		"item 50 has tax conditions of several tax codes A1, V1 (KONV-MWSK1)",
	} {
		t.Run(want, func(t *testing.T) {
			if !strings.Contains(q, "VBAK 0000010030: sales order 10030 of customer 500001 is held back: ") || !strings.Contains(q, want) {
				t.Errorf("quality: got\n%s\nwant order 10030 held back for %s", q, want)
			}
		})
	}
}

// TestSalesOrdersWithoutRevenueAccount (V258): a run whose scope names no
// revenue account of the company holds every open order back, saying so.
func TestSalesOrdersWithoutRevenueAccount(t *testing.T) {
	e := orderSetup(t)
	write(t, e.dir, "orders.json", withOrders())
	_, got := e.act(t, e.run(t, e.connector(t, "orders.json"), "documents", false, e.DE.String()), "start")
	if got["status"] != "loaded" {
		t.Fatalf("status: got %v (%s %v), want loaded", got["status"], quality(got), loadIssues(got))
	}
	if q := quality(got); !strings.Contains(q, "VBAK 0000010001: sales order 10001 of customer 500001 is held back: "+
		"the run's scope names no revenue account of company 2000 (scope.revenue_accounts)") {
		t.Errorf("quality: got\n%s\nwant order 10001 held back for want of a revenue account", q)
	}
	if loaded := report(got)["loaded"].(map[string]any); loaded["sales_orders"] != nil {
		t.Errorf("loaded: got %v, want no sales order", loaded)
	}
}

// TestSalesOrderScope (V258): a revenue account of a company outside the
// scope, or a company's named twice, refuses the run's definition; an
// account that is not a revenue account of the company's chart holds its
// orders back.
func TestSalesOrderScope(t *testing.T) {
	e := orderSetup(t)
	write(t, e.dir, "orders.json", withOrders())
	conn := e.connector(t, "orders.json")
	revenue := e.Account(t, "2000", "400000")
	for name, accounts := range map[string]string{
		"a company outside the scope": fmt.Sprintf(`[{"legal_entity_id": %q, "account_id": %q}]`, e.US, revenue),
		"a company named twice": fmt.Sprintf(`[{"legal_entity_id": %q, "account_id": %q}, {"legal_entity_id": %q, "account_id": %q}]`,
			e.DE, revenue, e.DE, revenue),
	} {
		t.Run(name, func(t *testing.T) {
			e.Must(422, "POST", "/v1/migration-runs", fmt.Sprintf(`{"connector_id": %q, "mode": "documents", "is_rehearsal": false,
				"scope": {"legal_entity_ids": [%q], "fiscal_year": 2026, "revenue_accounts": %s}}`, conn, e.DE, accounts), "")
		})
	}
	r := e.revenueRun(t, conn, e.Account(t, "2000", "520000"))
	if got := fmt.Sprint(r["scope"].(map[string]any)["revenue_accounts"]); !strings.Contains(got, e.DE.String()) {
		t.Errorf("the run's scope: got %s, want its revenue account", got)
	}
	for name, run := range map[string]map[string]any{"an expense account": r, "an account of no chart": e.revenueRun(t, conn, uuid.New())} {
		t.Run(name, func(t *testing.T) {
			_, got := e.act(t, run, "start")
			if q := quality(got); !strings.Contains(q, "the revenue account the run's scope names for company 2000 is not a revenue account of its chart") {
				t.Errorf("quality: got\n%s\nwant the orders held back for it", q)
			}
		})
	}
}

// TestSalesOrderQualityGate (V258): a document listed twice, an item
// listed twice, a sales organization TVKO does not assign and a date that
// is no date refuse the run.
func TestSalesOrderQualityGate(t *testing.T) {
	e := orderSetup(t)
	x := withOrders()
	x.VBAK = append(x.VBAK, x.VBAK[0], head("0000010020", kundeEins), head("0000010021", kundeEins), head("0000010022", kundeEins))
	x.VBAK[len(x.VBAK)-3].VKORG = "9000"
	x.VBAK[len(x.VBAK)-2].AUDAT = "2026-11-01"
	x.VBAK[len(x.VBAK)-1].VDATU = "someday"
	x.VBAP = append(x.VBAP, x.VBAP[0], line("000010", "M-1", "1", "KG", "1.00"), line("000010", "M-1", "1", "KG", "1.00"))
	x.VBAP[len(x.VBAP)-2].VBELN, x.VBAP[len(x.VBAP)-1].VBELN = "0000010021", "0000010022"
	write(t, e.dir, "bad.json", x)
	_, got := e.act(t, e.orderRun(t, e.connector(t, "bad.json")), "start")
	if got["status"] != "failed" {
		t.Fatalf("status: got %v, want failed", got["status"])
	}
	q := quality(got)
	for _, want := range []string{
		"error VBAK 0000010001: the sales document is listed twice",
		"error VBAP 0000010001/000010: the sales document item is listed twice",
		"error VBAK 0000010020: sales organization 9000 is not assigned to a company code of the scope (TVKO)",
		"error VBAK 0000010021: the document date \"2026-11-01\" (AUDAT) is not a date",
		"error VBAK 0000010022: the requested delivery date \"someday\" (VDATU) is not a date",
	} {
		if !strings.Contains(q, want) {
			t.Errorf("quality: got\n%s\nwant it to hold %s", q, want)
		}
	}
}

// TestSalesOrderTakeOverRefused (V258): an order sales refuses (its
// customer, taken over by an earlier run, blocked for posting on the
// platform since) is a refusal of the load naming it, and nothing of it
// stays.
func TestSalesOrderTakeOverRefused(t *testing.T) {
	e := orderSetup(t)
	first := withOrders()
	first.VBAK, first.VBAP = nil, nil
	write(t, e.dir, "orders.json", first)
	conn := e.connector(t, "orders.json")
	if _, got := e.act(t, e.orderRun(t, conn), "start"); got["status"] != "loaded" {
		t.Fatalf("the customers' run: got %v (%s)", got["status"], loadIssues(got))
	}
	if _, err := pgtest.Admin(t).Exec(context.Background(), `UPDATE partner.customer_company SET is_posting_blocked = true, version = version + 1
		WHERE tenant_id = $2 AND legal_entity_id = $3
		AND partner_id = (SELECT entity_id FROM integration.external_ref WHERE tenant_id = $2 AND object = 'KNA1' AND external_key = $1)`,
		kundeEins, e.Tenant.ID, e.DE); err != nil {
		t.Fatal(err)
	}
	write(t, e.dir, "orders.json", withOrders())
	_, got := e.act(t, e.orderRun(t, conn), "start")
	if issues := strings.Join(loadIssues(got), "\n"); !strings.Contains(issues, "VBAK 0000010001: ") {
		t.Errorf("load refusals: got\n%s\nwant order 10001 refused", issues)
	}
	if n := count(t, `SELECT count(*) FROM sales.sales_order WHERE legal_entity_id = $1 AND source_document_number = '10001'`, e.DE); n != 0 {
		t.Errorf("order 10001: got %d, want none", n)
	}
}

// TestSalesOrderDatabaseFailures runs a load of open sales orders with
// each of its database statements failing in turn.
func TestSalesOrderDatabaseFailures(t *testing.T) {
	e := orderSetup(t)
	h := endpoints(e.dir)
	write(t, e.dir, "orders.json", withOrders())
	run := e.orderRun(t, e.connector(t, "orders.json"))
	apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, "load", func(ctx context.Context) error {
		_, err := h.StartRun(ctx, uuid.MustParse(run["id"].(string)), func(int32) error { return nil })
		return err
	})
}
