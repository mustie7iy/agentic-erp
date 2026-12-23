package inventory_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

const (
	nrvValues = "/v1/net-realizable-values"
	nrvRuns   = "/v1/net-realizable-value-runs"
)

// nrvItem is an item of a load: the material in the plant at the value
// in EUR per price unit.
func nrvItem(material string, plant uuid.UUID, price string) map[string]any {
	return map[string]any{"material_id": material, "plant_id": plant, "price": amount(price)}
}

// load enters the items' values for the key date and answers the values.
func (e env) load(t *testing.T, day string, items ...map[string]any) []map[string]any {
	t.Helper()
	got, _ := e.Must(200, "POST", nrvValues, mustJSON(t, map[string]any{"key_date": day, "items": items}), "")
	return rows(t, got, "items")
}

// daysAgo is the day so many days before today in company 2000, whose
// day is UTC's (the fixture's time zone).
func daysAgo(days int) string { return time.Now().UTC().AddDate(0, 0, -days).Format(time.DateOnly) }

// backdate dates the material document a week earlier, as if posted then:
// written past its insert-only trigger, as TestStock does.
func backdate(t *testing.T, doc map[string]any) {
	t.Helper()
	asAdmin(t, `UPDATE inventory.material_document SET posting_date = posting_date - 7 WHERE id = $1`, doc["id"])
}

// TestNetRealizableValues: values entered for a key date, one or many at
// once, are created at version 1, changed at a new version, left as they
// are when given unchanged, listed by key date, company, material and
// plant, and audited; a load with any wrong item writes nothing and names
// every wrong field.
func TestNetRealizableValues(t *testing.T) {
	e := setup(t)
	day := daysAgo(1)
	got := e.load(t, day, nrvItem(e.bracket, e.p1, "1.50"), nrvItem(e.bracket, e.p2, "3.00"))
	for _, c := range []struct {
		name string
		i    int
		want string
	}{{"P1", 0, "P1 1.50/1 v1"}, {"P2", 1, "P2 3.00/1 v1"}} {
		t.Run("created at "+c.name, func(t *testing.T) {
			n := got[c.i]
			if s := fmt.Sprintf("%v %v/%v v%v", n["plant_code"], n["price"].(map[string]any)["amount"], n["price_unit"], n["version"]); s != c.want {
				t.Errorf("got %s, want %s", s, c.want)
			}
		})
	}
	again := e.load(t, day, nrvItem(e.bracket, e.p2, "3.00"), nrvItem(e.bracket, e.p1, "1.40"))
	if s := fmt.Sprint(again[0]["version"], " ", again[1]["version"], " ", again[1]["price"].(map[string]any)["amount"]); s != "1 2 1.40" {
		t.Errorf("loaded again: got %s, want 1 2 1.40 (P2 unchanged, P1 changed)", s)
	}
	e.load(t, daysAgo(400), nrvItem(e.bracket, e.p1, "9.00"))
	var audited int
	pgtest.Scan(t, `SELECT count(*) FROM audit.audit_event WHERE tenant_id = $1 AND action = 'inventory.net_realizable_value.enter'`, []any{e.Tenant.ID}, &audited)
	if audited != 4 {
		t.Errorf("audit records: got %d, want 4 (three created, one changed)", audited)
	}
	for _, c := range []struct{ name, query, want string }{
		{"by key date", "?key_date=" + day, "P1 1.40, P2 3.00"},
		{"by plant", "?plant_id=" + e.p1.String(), "P1 1.40, P1 9.00"},
		{"by material and company", "?material_id=" + e.bracket + "&legal_entity_id=" + e.DE.String() + "&key_date=" + daysAgo(400), "P1 9.00"},
		{"of another company", "?legal_entity_id=" + e.US.String(), ""},
	} {
		t.Run("listed "+c.name, func(t *testing.T) {
			page, _ := e.Must(200, "GET", nrvValues+c.query, "", "")
			var got []string
			for _, n := range rows(t, page, "items") {
				got = append(got, fmt.Sprintf("%v %v", n["plant_code"], n["price"].(map[string]any)["amount"]))
			}
			if strings.Join(got, ", ") != c.want {
				t.Errorf("got %q, want %q", strings.Join(got, ", "), c.want)
			}
		})
	}
	outsider := e.Reader(t, "Outsider", e.US)
	if page, _ := e.As(outsider).Must(200, "GET", nrvValues, "", ""); len(rows(t, page, "items")) != 0 {
		t.Errorf("another company's caller: got %v, want no values", page["items"])
	}
	e.paged(t, nrvValues)
}

// paged checks the list at path is read a page of one at a time, the
// second page another item than the first, and refuses an order it cannot
// sort by.
func (e env) paged(t *testing.T, path string) {
	t.Helper()
	page, _ := e.Must(200, "GET", path+"?page_size=1", "", "")
	token, _ := page["next_page_token"].(string)
	if token == "" {
		t.Fatalf("%s: got no next page, want one", path)
	}
	next, _ := e.Must(200, "GET", path+"?page_size=1&page_token="+token, "", "")
	if a, b := rows(t, page, "items")[0]["id"], rows(t, next, "items")[0]["id"]; a == b {
		t.Errorf("%s: got %v on both pages, want another item on the second", path, a)
	}
	e.Problem(400, "request.invalid_order_by", "GET", path+"?order_by=nope", "", "")
}

// TestNetRealizableValuesRefused: a load naming an item twice, an item
// valued nowhere, an amount in another currency, below zero or with too
// many decimals is refused naming each field, and writes nothing.
func TestNetRealizableValuesRefused(t *testing.T) {
	e := setup(t)
	bolt := e.material(t, "Hex bolt M10", "raw_material", true)
	e.value(t, bolt, e.p1, "standard", "1.00")
	e.value(t, bolt, e.p2, "standard", "1.00")
	p := e.Problem(422, "inventory.nrv_load_invalid", "POST", nrvValues, mustJSON(t, map[string]any{"key_date": daysAgo(1), "items": []any{
		nrvItem(e.bracket, e.p1, "1.00"), nrvItem(e.bracket, e.p1, "1.00"), nrvItem(e.bracket, e.p3, "1.00"),
		map[string]any{"material_id": e.bracket, "plant_id": e.p2, "price": map[string]any{"amount": "1.00", "currency": "USD"}},
		nrvItem(uuid.NewString(), e.p2, "1.00"), nrvItem(bolt, e.p1, "-1.00"), nrvItem(bolt, e.p2, "1.001")}}), "")
	var got []string
	errs, _ := p["errors"].([]any)
	for _, x := range errs {
		got = append(got, fmt.Sprint(x.(map[string]any)["field"]))
	}
	want := "items[1].plant_id items[2].plant_id items[3].price.currency items[4].plant_id items[5].price.amount items[6].price.amount"
	if strings.Join(got, " ") != want {
		t.Errorf("fields: got %s, want %s", strings.Join(got, " "), want)
	}
	if page, _ := e.Must(200, "GET", nrvValues, "", ""); len(rows(t, page, "items")) != 0 {
		t.Errorf("written: got %v, want nothing", page["items"])
	}
	many := make([]any, 120)
	for i := range many {
		many[i] = nrvItem(uuid.NewString(), e.p1, "1.00")
	}
	p = e.Problem(422, "inventory.nrv_load_invalid", "POST", nrvValues, mustJSON(t, map[string]any{"key_date": daysAgo(1), "items": many}), "")
	if errs, _ := p["errors"].([]any); len(errs) != 100 {
		t.Errorf("fields named: got %d, want 100 at most", len(errs))
	}
}

// TestNetRealizableValueRun: a run compares each valuation's carrying
// value as at the end of the key date, what was posted after it left
// out, with its stock's net realisable value, and keeps the write-down
// each needs; an item without a value is counted and not written down;
// the valuations stay as they are.
func TestNetRealizableValueRun(t *testing.T) {
	e := setup(t)
	bolt := e.material(t, "Hex bolt M10", "raw_material", true)
	e.value(t, bolt, e.p1, "standard", "1.00")
	backdate(t, e.post(t, "561", e.item("10", "EA", nil)))
	backdate(t, e.post(t, "561", e.item("5", "EA", map[string]any{"plant_id": e.p2, "storage_location_id": e.s3})))
	backdate(t, e.post(t, "561", e.item("4", "EA", map[string]any{"material_id": bolt})))
	// After the key date: an issue and a receipt at another price, which
	// the run leaves out.
	e.post(t, "201", e.item("3", "EA", map[string]any{"cost_center_id": e.c1}))
	e.post(t, "501", e.item("10", "EA", map[string]any{"amount": amount("50.00")}))
	day := daysAgo(1)
	e.load(t, day, nrvItem(e.bracket, e.p1, "1.50"), nrvItem(e.bracket, e.p2, "3.00"))
	before := e.valuation(t, e.bracket, e.p1)
	run, _ := e.Must(201, "POST", nrvRuns, mustJSON(t, map[string]any{"legal_entity_id": e.DE, "key_date": day}), "")
	if s := fmt.Sprintf("%v %v %v carrying %v down %v lines %v without %v down %v", run["company_code"], run["key_date"], run["status"],
		run["carrying_value"].(map[string]any)["amount"], run["write_down"].(map[string]any)["amount"], run["line_count"], run["without_value"],
		run["written_down"]); s != "2000 "+day+" computed carrying 34.00 down 5.00 lines 3 without 1 down 1" {
		t.Errorf("run: got %s, want 2000 %s computed carrying 34.00 down 5.00 lines 3 without 1 down 1", s, day)
	}
	if got := e.valuation(t, e.bracket, e.p1); got != before {
		t.Errorf("the valuation: got %s, want %s, untouched", got, before)
	}
	id := run["id"].(string)
	page, _ := e.Must(200, "GET", nrvRuns+"/"+id+"/lines", "", "")
	var got []string
	for _, l := range rows(t, page, "items") {
		line := fmt.Sprintf("%v %v %v %v %v", l["line_no"], l["plant_code"], l["quantity"].(map[string]any)["value"], l["carrying_value"].(map[string]any)["amount"],
			l["write_down"].(map[string]any)["amount"])
		if v, ok := l["net_realizable_value"].(map[string]any); ok {
			line += fmt.Sprintf(" at %v: %v", l["price"].(map[string]any)["amount"], v["amount"])
		}
		got = append(got, line)
	}
	want := "1 P1 10 20.00 5.00 at 1.50: 15.00, 2 P2 5 10.00 0.00 at 3.00: 15.00, 3 P1 4 4.00 0.00"
	if strings.Join(got, ", ") != want {
		t.Errorf("lines: got %q, want %q", strings.Join(got, ", "), want)
	}
	for _, c := range []struct{ name, query, want string }{
		{"written down", "?written_down=true", "1"},
		{"not written down", "?written_down=false", "2"},
		{"a page of one", "?page_size=1", "1"},
	} {
		t.Run("lines "+c.name, func(t *testing.T) {
			page, _ := e.Must(200, "GET", nrvRuns+"/"+id+"/lines"+c.query, "", "")
			if got := fmt.Sprint(len(rows(t, page, "items"))); got != c.want {
				t.Errorf("got %s lines, want %s", got, c.want)
			}
		})
	}
	page, _ = e.Must(200, "GET", nrvRuns+"/"+id+"/lines?page_size=2", "", "")
	next, _ := e.Must(200, "GET", nrvRuns+"/"+id+"/lines?page_size=2&page_token="+page["next_page_token"].(string), "", "")
	if l := rows(t, next, "items"); len(l) != 1 || l[0]["line_no"] != float64(3) {
		t.Errorf("the second page: got %v, want line 3", next["items"])
	}
	one, tag := e.Must(200, "GET", nrvRuns+"/"+id, "", "")
	if one["created_by_name"] == "" || tag != `"1"` || one["write_down"].(map[string]any)["amount"] != "5.00" {
		t.Errorf("get: got %v (ETag %s), want its creator's name, ETag \"1\" and a write-down of 5.00", one, tag)
	}
	var audited int
	pgtest.Scan(t, `SELECT count(*) FROM audit.audit_event WHERE tenant_id = $1 AND action = 'inventory.nrv_run.create' AND object_id = $2`, []any{e.Tenant.ID, id}, &audited)
	if audited != 1 {
		t.Errorf("audit records: got %d, want 1", audited)
	}
}

// TestNetRealizableValueRunAsAt: the carrying value as at the key date
// leaves out a price change posted after it, as it leaves out movements;
// a document posted before its material was valued is in no valuation
// (ADR-0044 As built V549); stock at a price of zero is computed, worth
// nothing; stock worth less than nothing as at the key date, as a
// revaluation dated before it of stock received after it leaves, is kept
// and counted, and not written down even when a value is entered for it.
func TestNetRealizableValueRunAsAt(t *testing.T) {
	e := setupOrders(t)
	backdate(t, e.post(t, "561", e.item("10", "EA", nil)))
	e.post(t, "501", e.item("10", "EA", map[string]any{"amount": amount("50.00")}))
	change := e.changePrice(t, e.bracket, "1.00")["last_price_change"].(map[string]any)
	// The nut: a receipt and an issue, then valued, as if both were posted
	// before materials were valued (written past the trigger that stamps
	// the valuation's creation).
	e.value(t, e.nut, e.p1, "moving_average", "0.10")
	backdate(t, e.post(t, "561", e.item("5", "EA", map[string]any{"material_id": e.nut})))
	e.post(t, "201", e.item("5", "EA", map[string]any{"material_id": e.nut, "cost_center_id": e.c1}))
	asAdmin(t, `UPDATE inventory.valuation SET created_at = now() + interval '1 second' WHERE material_id = $1`, e.nut)
	// Free samples, at a price of zero, received two weeks ago.
	free := e.material(t, "Free sample", "trading_good", true)
	e.value(t, free, e.p1, "moving_average", "0.00")
	sample := e.post(t, "561", e.item("3", "EA", map[string]any{"material_id": free, "amount": amount("0.00")}))
	backdate(t, sample)
	backdate(t, sample)
	run := func(day string) map[string]any {
		got, _ := e.Must(201, "POST", nrvRuns, mustJSON(t, map[string]any{"legal_entity_id": e.DE, "key_date": day}), "")
		return got
	}
	for _, c := range []struct{ name, day, want string }{
		{"the price change left out", daysAgo(1), "bracket 10 20.00; free 3 0.00"},
		{"stock worth nothing", daysAgo(10), "free 3 0.00"},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := run(c.day)
			page, _ := e.Must(200, "GET", nrvRuns+"/"+r["id"].(string)+"/lines", "", "")
			var got []string
			for _, l := range rows(t, page, "items") {
				name := map[any]string{e.bracket: "bracket", free: "free", e.nut: "nut", e.bolt: "bolt"}[l["material_id"]]
				got = append(got, fmt.Sprintf("%s %v %v", name, l["quantity"].(map[string]any)["value"], l["carrying_value"].(map[string]any)["amount"]))
			}
			if s := strings.Join(got, "; "); s != c.want {
				t.Errorf("lines: got %s, want %s", s, c.want)
			}
		})
	}
	asAdmin(t, `UPDATE inventory.price_change SET posting_date = posting_date - 2 WHERE id = $1`, change["id"])
	e.load(t, daysAgo(1), nrvItem(e.bracket, e.p1, "0.50"))
	negative := run(daysAgo(1))
	if got, want := fmt.Sprint(negative["carrying_value"].(map[string]any)["amount"], " ", negative["write_down"].(map[string]any)["amount"], " ",
		negative["negative_value"], " ", negative["written_down"]), "-30.00 0.00 1 0"; got != want {
		t.Errorf("a line worth less than nothing: got %s, want %s (kept, counted, not written down)", got, want)
	}
}

// asAdmin runs sql with its arguments past the triggers that guard the
// rows, as a test dates what the API cannot.
func asAdmin(t *testing.T, sql string, args ...any) {
	t.Helper()
	admin := pgtest.Admin(t)
	for _, s := range []struct {
		sql  string
		args []any
	}{{`SET session_replication_role = replica`, nil}, {sql, args}, {`RESET session_replication_role`, nil}} {
		if _, err := admin.Exec(context.Background(), s.sql, s.args...); err != nil {
			t.Fatal(err)
		}
	}
}

// TestNetRealizableValueRunsListed: runs are listed the latest first,
// filtered by company and key date; another company's caller sees none
// and finds none.
func TestNetRealizableValueRunsListed(t *testing.T) {
	e := setup(t)
	backdate(t, e.post(t, "561", e.item("10", "EA", nil)))
	first, _ := e.Must(201, "POST", nrvRuns, mustJSON(t, map[string]any{"legal_entity_id": e.DE, "key_date": daysAgo(2)}), "")
	second, _ := e.Must(201, "POST", nrvRuns, mustJSON(t, map[string]any{"legal_entity_id": e.DE, "key_date": daysAgo(0)}), "")
	for _, c := range []struct{ name, query, want string }{
		{"all", "", fmt.Sprint(second["id"], first["id"])},
		{"by company and key date", "?legal_entity_id=" + e.DE.String() + "&key_date=" + daysAgo(2), fmt.Sprint(first["id"])},
		{"of another company", "?legal_entity_id=" + e.US.String(), ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			page, _ := e.Must(200, "GET", nrvRuns+c.query, "", "")
			var got string
			for _, r := range rows(t, page, "items") {
				got += fmt.Sprint(r["id"])
			}
			if got != c.want {
				t.Errorf("got %s, want %s", got, c.want)
			}
		})
	}
	outsider := e.As(e.Reader(t, "Outsider", e.US))
	if page, _ := outsider.Must(200, "GET", nrvRuns, "", ""); len(rows(t, page, "items")) != 0 {
		t.Errorf("another company's caller: got %v, want no runs", page["items"])
	}
	outsider.Problem(404, "request.not_found", "GET", nrvRuns+"/"+first["id"].(string), "", "")
	outsider.Problem(404, "request.not_found", "GET", nrvRuns+"/"+first["id"].(string)+"/lines", "", "")
	e.paged(t, nrvRuns)
	e.Problem(400, "request.invalid_order_by", "GET", nrvRuns+"/"+first["id"].(string)+"/lines?order_by=nope", "", "")
}

// TestNetRealizableValueRunRefused: a company the caller cannot act in, a
// key date to come, a company with no stock then and a value beyond the
// range of an amount are refused, and nothing is kept.
func TestNetRealizableValueRunRefused(t *testing.T) {
	e := setup(t)
	e.post(t, "561", e.item("10000", "EA", nil))
	for _, c := range []struct {
		name, code, body string
	}{
		{"an unknown company", "request.reference_not_found", mustJSON(t, map[string]any{"legal_entity_id": uuid.New(), "key_date": daysAgo(0)})},
		{"a day to come", "inventory.nrv_key_date_invalid", mustJSON(t, map[string]any{"legal_entity_id": e.DE, "key_date": daysAgo(-1)})},
		{"no stock as at the day", "inventory.nrv_nothing_to_value", mustJSON(t, map[string]any{"legal_entity_id": e.DE, "key_date": daysAgo(1)})},
		{"no stock in the company", "inventory.nrv_nothing_to_value", mustJSON(t, map[string]any{"legal_entity_id": e.US, "key_date": daysAgo(0)})},
	} {
		t.Run(c.name, func(t *testing.T) { e.Problem(422, c.code, "POST", nrvRuns, c.body, "") })
	}
	e.load(t, daysAgo(0), nrvItem(e.bracket, e.p1, "90000000000000.00"))
	e.Problem(422, "inventory.amount_too_large", "POST", nrvRuns, mustJSON(t, map[string]any{"legal_entity_id": e.DE, "key_date": daysAgo(0)}), "")
	// Two stocks each worth almost the most an amount can be: their sum is
	// beyond it.
	e.post(t, "561", e.item("1", "EA", map[string]any{"plant_id": e.p2, "storage_location_id": e.s3}))
	asAdmin(t, `UPDATE inventory.valuation SET value = 9000000000000000000 WHERE material_id = $1`, e.bracket)
	e.load(t, daysAgo(0), nrvItem(e.bracket, e.p1, "1.00"))
	e.Problem(422, "inventory.amount_too_large", "POST", nrvRuns, mustJSON(t, map[string]any{"legal_entity_id": e.DE, "key_date": daysAgo(0)}), "")
	if page, _ := e.Must(200, "GET", nrvRuns, "", ""); len(rows(t, page, "items")) != 0 {
		t.Errorf("kept: got %v, want no runs", page["items"])
	}
}

// TestNetRealizableValueDatabaseFailures: every database error of the
// values' and runs' operations is answered as an error, none outside a
// unit of work.
func TestNetRealizableValueDatabaseFailures(t *testing.T) {
	e := setup(t)
	h := endpoints(t)
	e.post(t, "561", e.item("10", "EA", nil))
	e.load(t, daysAgo(0), nrvItem(e.bracket, e.p1, "1.50"))
	run, _ := e.Must(201, "POST", nrvRuns, mustJSON(t, map[string]any{"legal_entity_id": e.DE, "key_date": daysAgo(0)}), "")
	id := uuid.MustParse(run["id"].(string))
	today, err := time.Parse(time.DateOnly, daysAgo(0))
	if err != nil {
		t.Fatal(err)
	}
	// Each load a new price, so that each writes and records it, whatever
	// an earlier call left.
	loads := 0
	calls := map[string]func(ctx context.Context) error{
		"load": func(ctx context.Context) error {
			loads++
			_, err := h.LoadNetRealizableValues(ctx, &gen.NetRealizableValueLoad{KeyDate: today, Items: []gen.NetRealizableValueLoadItem{
				{MaterialID: uuid.MustParse(e.bracket), PlantID: e.p1, Price: gen.Money{Amount: fmt.Sprintf("%d.00", loads), Currency: "EUR"}}}},
				gen.LoadNetRealizableValuesParams{})
			return err
		},
		"list values": func(ctx context.Context) error {
			_, err := h.ListNetRealizableValues(ctx, gen.ListNetRealizableValuesParams{})
			return err
		},
		"compute": func(ctx context.Context) error {
			_, err := h.CreateNetRealizableValueRun(ctx, &gen.NetRealizableValueRunCreate{LegalEntityID: e.DE, KeyDate: today},
				gen.CreateNetRealizableValueRunParams{})
			return err
		},
		"get": func(ctx context.Context) error {
			_, err := h.GetNetRealizableValueRun(ctx, gen.GetNetRealizableValueRunParams{ID: id})
			return err
		},
		"list runs": func(ctx context.Context) error {
			_, err := h.ListNetRealizableValueRuns(ctx, gen.ListNetRealizableValueRunsParams{})
			return err
		},
		"list lines": func(ctx context.Context) error {
			_, err := h.ListNetRealizableValueRunLines(ctx, gen.ListNetRealizableValueRunLinesParams{ID: id})
			return err
		},
	}
	for name, call := range calls {
		t.Run(name, func(t *testing.T) {
			if err := call(context.Background()); err == nil {
				t.Error("outside a unit of work: got nil error, want an error")
			}
			apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, name, call)
		})
	}
}
