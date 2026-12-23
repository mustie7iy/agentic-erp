package sales_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// functionsOf is a sales data's partner functions as a test names them:
// "function number name default", joined by ", ".
func functionsOf(t *testing.T, d map[string]any) string {
	t.Helper()
	var out []string
	for _, f := range items(t, map[string]any{"items": d["partner_functions"]}) {
		out = append(out, fmt.Sprintf("%v %v %v %v", f["function"], f["partner_number"], f["partner_name"], f["default"]))
	}
	return strings.Join(out, ", ")
}

// withFunctions is the JSON of the customer's sales data in company 2000
// with the partner functions, each `{"function": ..., "partner_id": ...}`.
func (e env) withFunctions(customer uuid.UUID, functions ...string) string {
	return fmt.Sprintf(`{"legal_entity_id": %q, "customer_id": %q, "partner_functions": [%s]}`, e.DE, customer, strings.Join(functions, ", "))
}

// party is a partner function's JSON, the default when def is true.
func party(function string, id uuid.UUID, def bool) string {
	if def {
		return fmt.Sprintf(`{"function": %q, "partner_id": %q, "default": true}`, function, id)
	}
	return fmt.Sprintf(`{"function": %q, "partner_id": %q}`, function, id)
}

// TestPartnerFunctions (V230): a customer's sales data names its ship-to
// parties, one the default, its bill-to party and its payer; they read
// back in order with each party's number and name, a sole party its
// function's default; a change replaces them as a whole at the next
// version, the rows replaced kept and ended; an empty set leaves each
// function to the customer itself. The audit record and the event carry
// the parties by id and number, never by name.
func TestPartnerFunctions(t *testing.T) {
	e := setupGroups(t)
	halifax := e.partner(t, "BP70000011", "Northwind Halifax", "active", "customer")
	moncton := e.partner(t, "BP70000012", "Northwind Moncton", "active", "customer")
	payer := e.partner(t, "BP70000013", "Northwind Holdings", "active", "customer")
	truro := e.partner(t, "BP70000014", "Northwind Truro", "active", "customer")
	e.companyData(t, payer, e.DE, "NT30")
	made, tag := e.Must(201, "POST", "/v1/customer-sales-data", e.withFunctions(e.customer, party("payer", payer, false),
		party("ship_to", truro, false), party("ship_to", moncton, false), party("ship_to", halifax, true), party("bill_to", e.customer, false)), "")
	want := "ship_to BP70000011 Northwind Halifax true, ship_to BP70000012 Northwind Moncton false, ship_to BP70000014 Northwind Truro false, " +
		"bill_to BP70000001 Northwind Traders true, payer BP70000013 Northwind Holdings true"
	if got := functionsOf(t, made); got != want {
		t.Errorf("set up: got %s, want %s", got, want)
	}
	id := made["id"].(string)
	path := "/v1/customer-sales-data/" + id
	t.Run("read back and listed", func(t *testing.T) {
		read, _ := e.In(t).Must(200, "GET", path, "", "")
		if got := functionsOf(t, read); got != want {
			t.Errorf("read back: got %s, want %s", got, want)
		}
		page, _ := e.In(t).Must(200, "GET", "/v1/customer-sales-data?customer_id="+e.customer.String(), "", "")
		if got := functionsOf(t, items(t, page)[0]); got != want {
			t.Errorf("listed: got %s, want %s", got, want)
		}
	})
	grouped, tag := e.Must(200, "PATCH", path, `{"price_group": "02"}`, tag)
	if got := functionsOf(t, grouped); got != want {
		t.Errorf("a group set: got %s, want the functions kept, %s", got, want)
	}
	changed, tag := e.Must(200, "PATCH", path, `{"partner_functions": [`+party("ship_to", moncton, false)+`]}`, tag)
	if got, want := functionsOf(t, changed), "ship_to BP70000012 Northwind Moncton true"; got != want {
		t.Errorf("replaced: got %s, want %s", got, want)
	}
	if changed["version"] != float64(3) {
		t.Errorf("replaced: got version %v, want 3", changed["version"])
	}
	if changed["price_group"] != "02" {
		t.Errorf("replaced: got price group %v, want it kept, 02", changed["price_group"])
	}
	e.Problem(422, "sales.nothing_to_change", "PATCH", path, `{"partner_functions": [`+party("ship_to", moncton, true)+`]}`, tag)
	e.Problem(422, "sales.nothing_to_change", "PATCH", path, `{}`, tag)
	emptied, _ := e.Must(200, "PATCH", path, `{"partner_functions": [], "price_group": "01"}`, tag)
	if got := functionsOf(t, emptied); got != "" {
		t.Errorf("emptied: got %s, want none", got)
	}
	if emptied["price_group"] != "01" {
		t.Errorf("emptied: got price group %v, want 01", emptied["price_group"])
	}
	t.Run("each version's set kept", func(t *testing.T) {
		var got string
		pgtest.Scan(t, `SELECT string_agg(s, ' ' ORDER BY s) FROM (SELECT from_version || '-' || coalesce(until_version, 0) || ':' || count(*) AS s
			FROM sales.customer_partner_function WHERE tenant_id = $1 AND sales_data_id = $2 GROUP BY from_version, until_version) v`,
			[]any{e.Tenant.ID, id}, &got)
		if want := "1-3:5 3-4:1"; got != want {
			t.Errorf("rows by version: got %s, want %s", got, want)
		}
	})
	t.Run("published by id and number", func(t *testing.T) {
		var got []string
		for _, ev := range e.events(t, "customer_sales_data_changed", "customer_sales_data_id", id) {
			got = append(got, fmt.Sprintf("v%v %v", ev["version"], ev["partner_functions"]))
			if strings.Contains(fmt.Sprint(ev), "Northwind") {
				t.Errorf("event: got %v, want no party's name", ev)
			}
		}
		first := fmt.Sprintf("[map[default:true function:ship_to partner_id:%s partner_number:BP70000011] "+
			"map[default:false function:ship_to partner_id:%s partner_number:BP70000012] "+
			"map[default:false function:ship_to partner_id:%s partner_number:BP70000014] "+
			"map[default:true function:bill_to partner_id:%s partner_number:BP70000001] "+
			"map[default:true function:payer partner_id:%s partner_number:BP70000013]]", halifax, moncton, truro, e.customer, payer)
		want := fmt.Sprintf("v1 %s, v2 %s, v3 [map[default:true function:ship_to partner_id:%s partner_number:BP70000012]], v4 []", first, first, moncton)
		if s := strings.Join(got, ", "); s != want {
			t.Errorf("CustomerSalesDataChanged: got %s, want %s", s, want)
		}
	})
	t.Run("audited by id and number", func(t *testing.T) {
		var detail string
		pgtest.Scan(t, `SELECT detail::text FROM audit.audit_event WHERE tenant_id = $1 AND action = 'sales.customer_sales_data.change'
			AND object_id = $2 ORDER BY seq LIMIT 1`, []any{e.Tenant.ID, id}, &detail)
		for _, want := range []string{`"partner_number": "BP70000012"`, `"partner_functions_before": [{`} {
			if !strings.Contains(detail, want) {
				t.Errorf("audit detail: got %s, want it to hold %s", detail, want)
			}
		}
		if strings.Contains(detail, "Northwind") {
			t.Errorf("audit detail: got %s, want no party's name", detail)
		}
	})
}

// TestPartnerFunctionRefusals (V230): a set no customer can have and a
// party that cannot play its function are refused naming the entry, on
// set-up and on change alike; a ship-to or bill-to party needs no
// company data, a payer does.
func TestPartnerFunctionRefusals(t *testing.T) {
	e := setupGroups(t)
	other := e.partner(t, "BP70000011", "Northwind Halifax", "active", "customer")
	supplier := e.partner(t, "BP70000012", "Only a supplier", "active", "supplier")
	inactive := e.partner(t, "BP70000013", "Gone", "inactive", "customer")
	n := 0
	fresh := func(t *testing.T) uuid.UUID { // a customer without sales data, for each case
		t.Helper()
		n++
		return e.partner(t, fmt.Sprintf("BP7100%04d", n), "Fabrikam", "active", "customer")
	}
	const invalid = "request.validation_failed"
	cases := []struct {
		name       string
		functions  []string
		code       string
		field, why string // why: the field error's code
	}{
		{"an unknown function", []string{party("sold_to", other, false)}, invalid, "partner_functions[0].function", "unsupported"},
		{"a party twice", []string{party("ship_to", other, true), party("ship_to", other, false)}, invalid, "partner_functions[1]", "duplicate"},
		{"a party twice as payer", []string{party("payer", e.customer, false), party("payer", e.customer, false)}, invalid, "partner_functions[1]",
			"duplicate"},
		{"a second payer", []string{party("payer", e.customer, false), party("payer", other, false)}, invalid, "partner_functions[1]", "one_at_most"},
		{"a second bill-to party", []string{party("bill_to", e.customer, false), party("bill_to", other, false)}, invalid, "partner_functions[1]",
			"one_at_most"},
		{"two default ship-to parties", []string{party("ship_to", e.customer, true), party("ship_to", other, true)}, invalid, "partner_functions[1]",
			"second_default"},
		{"ship-to parties without a default", []string{party("ship_to", e.customer, false), party("ship_to", other, false)}, invalid,
			"partner_functions", "default_required"},
		{"an unknown party", []string{party("ship_to", uuid.New(), false)}, "request.reference_not_found", "partner_functions[0].partner_id", "not_found"},
		{"a supplier", []string{party("bill_to", supplier, false)}, "sales.customer_not_usable", "partner_functions[0].partner_id", "invalid"},
		{"an inactive customer", []string{party("ship_to", other, true), party("ship_to", inactive, false)}, "sales.customer_not_usable",
			"partner_functions[1].partner_id", "invalid"},
		{"a payer without company data", []string{party("payer", other, false)}, "sales.customer_not_usable", "partner_functions[0].partner_id",
			"invalid"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := e.In(t).Problem(422, c.code, "POST", "/v1/customer-sales-data", e.withFunctions(fresh(t), c.functions...), "")
			if f := field(got); f != c.field {
				t.Errorf("field: got %v, want %v", f, c.field)
			}
			errs, _ := got["errors"].([]any)
			if len(errs) == 0 {
				t.Fatalf("field errors: got none, want one coded %s", c.why)
			}
			first, _ := errs[0].(map[string]any)
			if first["code"] != c.why {
				t.Errorf("field error code: got %v, want %v", first["code"], c.why)
			}
		})
	}
	t.Run("a change", func(t *testing.T) {
		id := e.inGroup(t, e.customer, "")
		got := e.In(t).Problem(422, "sales.customer_not_usable", "PATCH", "/v1/customer-sales-data/"+id,
			`{"partner_functions": [`+party("payer", other, false)+`]}`, `"1"`)
		if f := field(got); f != "partner_functions[0].partner_id" {
			t.Errorf("field: got %v, want partner_functions[0].partner_id", f)
		}
	})
	t.Run("a ship-to and bill-to party without company data", func(t *testing.T) {
		made, _ := e.In(t).Must(201, "POST", "/v1/customer-sales-data", e.withFunctions(fresh(t), party("ship_to", other, false),
			party("bill_to", other, false)), "")
		if got, want := functionsOf(t, made), "ship_to BP70000011 Northwind Halifax true, bill_to BP70000011 Northwind Halifax true"; got != want {
			t.Errorf("got %s, want %s", got, want)
		}
	})
}
