package integration_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/sap"
)

// partnerFunctions is a customer's partner functions in each company it
// has sales data in: "code: function name default, ...", the companies
// joined by "; ".
func (e env) partnerFunctions(t *testing.T, partnerID string) string {
	t.Helper()
	page, _ := e.Must(200, "GET", "/v1/customer-sales-data?customer_id="+partnerID, "", "")
	var out []string
	for _, it := range page["items"].([]any) {
		d := it.(map[string]any)
		var fs []string
		for _, f := range d["partner_functions"].([]any) {
			m := f.(map[string]any)
			fs = append(fs, fmt.Sprintf("%v %v %v", m["function"], m["partner_name"], m["default"]))
		}
		if len(fs) > 0 {
			out = append(out, fmt.Sprintf("%v: %s", d["company_code"], strings.Join(fs, ", ")))
		}
	}
	slices.Sort(out)
	return strings.Join(out, "; ")
}

// withFunctions is withCustomers with Kunde Eins also set up in company
// 1000 and with partner functions in both: in 2000 itself and Erika as
// ship-to parties, Tiny GmbH its payer, different bill-to parties in its
// two sales areas, a function the platform does not hold, one naming a
// vendor and one naming a customer no run takes over, and a ship-to
// party and the customer's own row in a sales area flagged for deletion;
// in 1000 Tiny GmbH, which has no company data there, as its payer.
// Erika's ship-to row sorts before the customer's own, which still
// becomes the default.
func withFunctions() *sap.Extract {
	x := withCustomers()
	x.T001 = append(x.T001, sap.T001{BUKRS: "1000", BUTXT: "Acme Corp US", WAERS: "USD", LAND1: "US"})
	x.SKB1 = append(x.SKB1, sap.SKB1{BUKRS: "1000", SAKNR: "0000120000", TXT50: "Receivables", XBILK: "X", MITKZ: "D"})
	x.KNB1 = append(x.KNB1, sap.KNB1{KUNNR: kundeEins, BUKRS: "1000", AKONT: "0000120000", ZTERM: "NT60"})
	x.KNVV = append(x.KNVV, sap.KNVV{KUNNR: kundeEins, VKORG: "1000", VTWEG: "10", SPART: "00"},
		sap.KNVV{KUNNR: kundeEins, VKORG: "2000", VTWEG: "30", SPART: "00", LOEVM: sap.Deleted})
	area := func(vkorg, vtweg, parvw, parza string) sap.KNVP {
		return sap.KNVP{KUNNR: kundeEins, VKORG: vkorg, VTWEG: vtweg, SPART: "00", PARVW: parvw, PARZA: parza}
	}
	with := func(f sap.KNVP, set func(*sap.KNVP)) sap.KNVP { set(&f); return f }
	x.KNVP = append(x.KNVP,
		with(area("2000", "10", "WE", "001"), func(f *sap.KNVP) { f.KUNN2 = kundeEins }),
		with(area("2000", "20", "WE", ""), func(f *sap.KNVP) { f.KUNN2 = erika }),
		with(area("2000", "10", "RG", ""), func(f *sap.KNVP) { f.KUNN2 = tinyKunde }),
		with(area("2000", "10", "RE", ""), func(f *sap.KNVP) { f.KUNN2 = tinyKunde }),
		with(area("2000", "20", "RE", ""), func(f *sap.KNVP) { f.KUNN2 = erika }),
		with(area("2000", "10", "ZM", ""), func(f *sap.KNVP) { f.KUNN2 = erika }),
		with(area("2000", "10", "WE", "002"), func(f *sap.KNVP) { f.LIFNR = "0000000001" }),
		with(area("2000", "10", "WE", "003"), func(f *sap.KNVP) { f.KUNN2 = "0000999999" }),
		with(area("1000", "10", "RG", ""), func(f *sap.KNVP) { f.KUNN2 = tinyKunde }),
		with(area("2000", "30", "WE", ""), func(f *sap.KNVP) { f.KUNN2 = tinyKunde }),
		with(area("2000", "30", "WE", "001"), func(f *sap.KNVP) { f.KUNN2 = kundeEins }),
	)
	return x
}

// TestMigratedPartnerFunctions (V230): a run takes SAP's ship-to, bill-to
// and payer parties (KNVP WE, RE, RG) that are customers over with the
// customer's sales data in their company, the customer itself the default
// ship-to party; what it cannot take over is a warning naming its record;
// a later run keeps the functions held on the platform since.
func TestMigratedPartnerFunctions(t *testing.T) {
	e := customerSetupWith(t, func(*config.Config) {}, "sales.customer_sales_data.write")
	write(t, e.dir, "functions.json", withFunctions())
	conn := e.connector(t, "functions.json")
	_, got := e.act(t, e.run(t, conn, "documents", false, e.DE.String(), e.US.String()), "start")
	if got["status"] != "loaded" {
		t.Fatalf("status: got %v (%v %v), want loaded", got["status"], quality(got), loadIssues(got))
	}
	q := quality(got)
	for _, want := range []string{
		"warning KNVP " + kundeEins + "/2000: the sales areas of company 2000 name different bill_to parties (KNVP-RE " + tinyKunde + ", " + erika +
			"): none is taken over, and the function is the customer itself",
		"warning KNVP " + kundeEins + "/2000/10/00/ZM/: partner function ZM names customer " + erika + ": the platform holds ship-to, bill-to and payer " +
			"parties that are customers alone, so it is not taken over",
		"warning KNVP " + kundeEins + "/2000/10/00/WE/002: partner function WE names vendor 0000000001",
		"warning KNVP " + kundeEins + "/2000/10/00/WE/003: partner function WE names customer 0000999999, which neither this run nor an earlier one " +
			"takes over: not taken over",
		"warning KNVP " + kundeEins + "/1000/10/00/RG/: payer " + tinyKunde + " has no company data in company 1000 (KNB1), which a payer needs",
		"warning KNVP " + kundeEins + "/2000/30/00/WE/: partner function WE names customer " + tinyKunde + " in a sales area whose sales data are " +
			"not taken over: not taken over",
	} {
		if !strings.Contains(q, want) {
			t.Errorf("quality: got\n%s\nwant it to hold %s", q, want)
		}
	}
	if self := "WE names customer " + kundeEins; strings.Contains(q, self) {
		t.Errorf("quality: got\n%s\nwant no warning of the customer's own ship-to row in the deleted sales area", q)
	}
	if strings.Contains(q, "do not include the customer itself") {
		t.Errorf("quality: got\n%s\nwant no warning of the default ship-to party, the customer itself being one", q)
	}
	one := e.partnerByName(t, "Kunde Eins")["id"].(string)
	want := "2000: ship_to Kunde Eins true, ship_to Erika Mustermann false, payer Tiny GmbH true"
	if got := e.partnerFunctions(t, one); got != want {
		t.Errorf("Kunde Eins's partner functions: got %q, want %q", got, want)
	}
	page, _ := e.Must(200, "GET", "/v1/customer-sales-data?customer_id="+one+"&legal_entity_id="+e.DE.String(), "", "")
	data := page["items"].([]any)[0].(map[string]any)
	path := "/v1/customer-sales-data/" + data["id"].(string)
	e.Must(200, "PATCH", path, `{"partner_functions": []}`, fmt.Sprintf(`"%v"`, data["version"]))
	_, again := e.act(t, e.run(t, conn, "documents", false, e.DE.String(), e.US.String()), "start")
	if again["status"] != "loaded" {
		t.Fatalf("loaded again: got %v (%v)", again["status"], loadIssues(again))
	}
	if got := e.partnerFunctions(t, one); got != "" {
		t.Errorf("Kunde Eins's partner functions after a later run: got %q, want none, as kept on the platform", got)
	}
}

// TestMigratedFunctionsOfACustomerNotLoaded (V230): a customer the load
// refuses takes no partner functions, and a function naming it, as
// bill-to or ship-to party, is left out of another's: the run reports
// the refused supplier alone, and no refusal of partner functions.
func TestMigratedFunctionsOfACustomerNotLoaded(t *testing.T) {
	e := customerSetup(t)
	x := blockedVendor()
	x.LFA1[0].SPERR, x.LFA1[0].LAND1 = "", "ZZ"
	x.TVKO = []sap.TVKO{{VKORG: "2000", BUKRS: "2000"}}
	x.KNA1 = []sap.KNA1{{KUNNR: "0000900001", NAME1: "Tiny GmbH", LAND1: "DE", LIFNR: "0000000001"},
		{KUNNR: "0000900002", NAME1: "Zweite GmbH", LAND1: "DE"}, {KUNNR: "0000900003", NAME1: "Dritte GmbH", LAND1: "DE"}}
	x.KNB1, x.KNVV, x.KNVP = nil, nil, nil
	for _, k := range []string{"0000900001", "0000900002", "0000900003"} {
		x.KNB1 = append(x.KNB1, sap.KNB1{KUNNR: k, BUKRS: "2000", AKONT: "0000120000", ZTERM: "NT30"})
		x.KNVV = append(x.KNVV, sap.KNVV{KUNNR: k, VKORG: "2000", VTWEG: "10", SPART: "00"})
	}
	x.KNVP = []sap.KNVP{{KUNNR: "0000900001", VKORG: "2000", VTWEG: "10", SPART: "00", PARVW: "RG", KUNN2: "0000900002"},
		{KUNNR: "0000900002", VKORG: "2000", VTWEG: "10", SPART: "00", PARVW: "RE", KUNN2: "0000900001"},
		{KUNNR: "0000900003", VKORG: "2000", VTWEG: "10", SPART: "00", PARVW: "WE", KUNN2: "0000900001"}}
	write(t, e.dir, "x.json", x)
	_, got := e.act(t, e.run(t, e.connector(t, "x.json"), "documents", false, e.DE.String()), "start")
	load := strings.Join(loadIssues(got), "\n")
	if !strings.HasPrefix(load, "LFA1 0000000001: ") {
		t.Errorf("load refusals: got\n%s\nwant the supplier's first", load)
	}
	if strings.Contains(load, "KNVP") {
		t.Errorf("load refusals: got\n%s\nwant none of partner functions", load)
	}
}

// TestMigratedPayerBlockedEarlier (V230): a payer an earlier run took over
// and blocked for posting is refused as the payer of a customer's sales
// data; the refusal is a warning and the run loads without the parties.
func TestMigratedPayerBlockedEarlier(t *testing.T) {
	e := customerSetup(t)
	write(t, e.dir, "first.json", withCustomers())
	if _, got := e.act(t, e.run(t, e.connector(t, "first.json"), "documents", false, e.DE.String()), "start"); got["status"] != "loaded" {
		t.Fatalf("first run: got %v (%v)", got["status"], loadIssues(got))
	}
	x := withCustomers()
	x.KNVP = append(x.KNVP, sap.KNVP{KUNNR: tinyKunde, VKORG: "2000", VTWEG: "10", SPART: "00", PARVW: "RG", KUNN2: gesperrt})
	write(t, e.dir, "second.json", x)
	_, got := e.act(t, e.run(t, e.connector(t, "second.json"), "documents", false, e.DE.String()), "start")
	if got["status"] != "loaded" {
		t.Fatalf("second run: got %v (%v), want loaded", got["status"], loadIssues(got))
	}
	load := strings.Join(loadIssues(got), "\n")
	if want := "KNVP " + tinyKunde + "/2000: sales.customer_not_usable"; !strings.Contains(load, want) {
		t.Errorf("load issues: got\n%s\nwant them to hold %s", load, want)
	}
	if want := "; the partner functions are not taken over"; !strings.Contains(load, want) {
		t.Errorf("load issues: got\n%s\nwant them to hold %s", load, want)
	}
	if got := e.partnerFunctions(t, e.partnerByName(t, "Tiny GmbH")["id"].(string)); got != "" {
		t.Errorf("Tiny GmbH's partner functions: got %q, want none", got)
	}
}
