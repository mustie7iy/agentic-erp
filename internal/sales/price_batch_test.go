package sales_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
)

// Mass price changes and price uploads (V276; ADR-0067 As built V276).

const (
	priceChanges = "/v1/sales-price-changes"
	priceUploads = "/v1/sales-price-uploads"
)

// changeBody is a mass change of company 2000 from 2021-06-01 with the
// further fields given, each as the request names it.
func (e env) changeBody(t *testing.T, more map[string]any) string {
	t.Helper()
	body := map[string]any{"legal_entity_id": e.DE, "valid_from": "2021-06-01", "reason": "Price increase 2021"}
	for k, v := range more {
		body[k] = v
	}
	return mustJSON(t, body)
}

// upload posts a file of price records of company 2000 to the path, the
// upload or its preview, and returns the status and body.
func (e env) upload(t *testing.T, path, reason, file string) (int, map[string]any) {
	t.Helper()
	return e.PostForm(t, path, [][2]string{{"legal_entity_id", e.DE.String()}, {"reason", reason}, {"file", file}})
}

// proposed are a preview's records, each as "key customer-number name (or -) rate from..to
// [based on rate]" in the order the preview gives them.
func proposed(t *testing.T, preview map[string]any) []string {
	t.Helper()
	raw, _ := preview["records"].([]any)
	out := make([]string, len(raw))
	for i, r := range raw {
		p, _ := r.(map[string]any)
		rate := fmt.Sprint(p["percent"], "%")
		switch {
		case p["unit_price"] != nil:
			rate = amount(t, p, "unit_price")
		case p["amount"] != nil:
			rate = amount(t, p, "amount")
		}
		customer := "-"
		if p["customer_id"] != nil {
			customer = fmt.Sprint(p["customer_number"], " ", p["customer_name"])
		}
		out[i] = fmt.Sprintf("%v %s %s %v..%v", p["item_key"], customer, rate, p["valid_from"], p["valid_to"])
		if src, ok := p["based_on"].(map[string]any); ok {
			before := "-"
			if src["unit_price"] != nil {
				before = amount(t, src, "unit_price")
			}
			if src["amount"] != nil {
				before = amount(t, src, "amount")
			}
			out[i] += " from " + before
		}
		if p["line"] != nil {
			out[i] += fmt.Sprint(" line ", p["line"])
		}
	}
	return out
}

// batchPrices are the records a batch recorded, by item key, each as
// "key rate from..to".
func (e env) batchPrices(t *testing.T, batch string) []string {
	t.Helper()
	page, _ := e.Must(200, "GET", "/v1/sales-prices?batch_id="+batch, "", "")
	var out []string
	for _, p := range items(t, page) {
		rate := fmt.Sprint(p["percent"], "%")
		if p["unit_price"] != nil {
			rate = amount(t, p, "unit_price")
		}
		if p["amount"] != nil {
			rate = amount(t, p, "amount")
		}
		out = append(out, fmt.Sprintf("%v %s %v..%v", p["item_key"], rate, p["valid_from"], p["valid_to"]))
	}
	return out
}

func wantList(t *testing.T, what string, got, want []string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("%s:\n got  %q\n want %q", what, got, want)
	}
}

// TestPricesChangedByPercent: a mass change by a percentage previews and
// records, for each key valid on its day, a new record from the record a
// determination takes, its price and its scale levels' prices changed and
// rounded half away from zero, its last day kept; the superseded, other
// currencies' and other types' records stay; the batch is audited and
// each record published with it; a document made after the day takes the
// new price.
func TestPricesChangedByPercent(t *testing.T) {
	e := setupFixedAmounts(t, "PR00", "KF00", "ZFEE")
	e.priced(t, rec{amount: "9.00"})                                        // superseded by the next
	e.priced(t, rec{amount: "10.00", from: "2021-01-01", to: "2027-12-31"}) // the general price
	e.priced(t, rec{amount: "8.33", customer: e.customer})                  // Northwind's
	e.priced(t, rec{key: "BOLT-M10", amount: "0.80", currency: "USD"})      // another currency
	e.priced(t, rec{key: "OLD", amount: "5.00", to: "2021-05-31"})          // not valid on the day
	e.priced(t, rec{condition: "ZFEE", fixed: "2.50"})                      // another type
	scaled := e.record(t, map[string]any{"item_key": "BOLT-M8", "unit": "EA", "unit_price": map[string]any{"amount": "1.00", "currency": "EUR"},
		"scale_basis": "quantity", "scale": []any{map[string]any{"from_quantity": map[string]any{"value": "100", "unit": "EA"},
			"unit_price": map[string]any{"amount": "0.90", "currency": "EUR"}}}})
	e.Must(201, "POST", "/v1/sales-prices", scaled, "")
	body := e.changeBody(t, map[string]any{"currency": "EUR", "percent": "3.5"})

	preview, _ := e.Must(200, "POST", priceChanges+"/preview", body, "")
	want := []string{"BOLT-M8 - 1.04 EUR 2021-06-01..<nil> from 1.00 EUR", "BRACKET-M8 - 10.35 EUR 2021-06-01..2027-12-31 from 10.00 EUR",
		"BRACKET-M8 BP70000001 Northwind Traders 8.62 EUR 2021-06-01..<nil> from 8.33 EUR"}
	wantList(t, "preview", proposed(t, preview), want)
	fields(t, preview, map[string]any{"count": float64(3), "company_code": "2000"})
	if n := e.count(t, `SELECT count(*) FROM sales.price_batch WHERE tenant_id = $1`); n != 0 {
		t.Errorf("batches after the preview: got %d, want 0", n)
	}

	batch, _ := e.Must(200, "POST", priceChanges, body, "")
	fields(t, batch, map[string]any{"origin": "change", "records": float64(3), "reason": "Price increase 2021", "version": float64(1), "company_code": "2000"})
	id := batch["id"].(string)
	// Listed by item key, then in the order recorded, which is the preview's.
	wantList(t, "recorded", e.batchPrices(t, id), []string{"BOLT-M8 1.04 EUR 2021-06-01..<nil>", "BRACKET-M8 10.35 EUR 2021-06-01..2027-12-31",
		"BRACKET-M8 8.62 EUR 2021-06-01..<nil>"})
	page, _ := e.Must(200, "GET", "/v1/sales-prices?batch_id="+id+"&item_key=BOLT-M8", "", "")
	if got := items(t, page); len(got) != 1 || amount(t, got[0]["scale"].([]any)[0].(map[string]any), "unit_price") != "0.93 EUR" || got[0]["batch_id"] != id {
		t.Errorf("the scaled price: got %v, want its level at 0.93 EUR, of the batch", got)
	}
	if n := e.audits(t, "sales.price_batch.create", id); n != 1 {
		t.Errorf("audit records of the batch: got %d, want 1", n)
	}
	if n := len(e.events(t, "sales_price_changed", "batch_id", id)); n != 3 {
		t.Errorf("SalesPriceChanged of the batch: got %d, want 3", n)
	}
	if p := amount(t, e.quotedItem(t, e.customer, e.unpriced(line{})), "unit_price"); p != "8.62 EUR" {
		t.Errorf("Northwind's price after the change: got %s, want 8.62 EUR", p)
	}
}

// TestPricesChangedByAmount: a change by an amount selects the records in
// its currency, of the condition type it names (a fixed amount's here)
// or, without one, the prices recorded without a type, narrowed by item
// keys and customer, and ends them on its own last day when it gives one.
func TestPricesChangedByAmount(t *testing.T) {
	e := setupFixedAmounts(t, "PR00", "KF00", "ZFEE")
	e.priced(t, rec{condition: "ZFEE", fixed: "2.50"})
	e.priced(t, rec{condition: "ZFEE", fixed: "4.00", key: "BOLT-M8"})
	e.priced(t, rec{amount: "10.00", customer: e.customer})
	e.priced(t, rec{amount: "10.00"})
	e.priced(t, rec{amount: "10.00", currency: "USD"})
	eur := func(v string) map[string]any { return map[string]any{"amount": v, "currency": "EUR"} }
	fee, _ := e.Must(200, "POST", priceChanges+"/preview", e.changeBody(t, map[string]any{"condition_type": "ZFEE", "item_keys": []string{"BRACKET-M8"},
		"amount": eur("0.25"), "valid_to": "2021-12-31"}), "")
	wantList(t, "the fee", proposed(t, fee), []string{"BRACKET-M8 - 2.75 EUR 2021-06-01..2021-12-31 from 2.50 EUR"})
	lowered, _ := e.Must(200, "POST", priceChanges, e.changeBody(t, map[string]any{"customer_id": e.customer, "amount": eur("-1.50")}), "")
	wantList(t, "Northwind's price", e.batchPrices(t, lowered["id"].(string)), []string{"BRACKET-M8 8.50 EUR 2021-06-01..<nil>"})
}

// TestPriceChangeRefusals: a change is refused, naming the field, for a
// wrong rate, reason, validity or condition type, a selection of nothing
// or of more than 5,000 records, and a record that would not be valid;
// nothing is recorded.
func TestPriceChangeRefusals(t *testing.T) {
	e := setupFixedAmounts(t, "PR00", "K007", "KF00")
	price := e.priced(t, rec{amount: "1.00"})
	e.priced(t, rec{amount: "5.00", customer: e.customer})
	eur := func(v string) map[string]any { return map[string]any{"amount": v, "currency": "EUR"} }
	cases := []struct {
		name  string
		more  map[string]any
		code  string
		field string
	}{
		{"neither percent nor amount", map[string]any{}, "sales.price_change_rate", "percent"},
		{"both", map[string]any{"percent": "2", "amount": eur("1.00")}, "sales.price_change_rate", "percent"},
		{"an amount of nothing", map[string]any{"amount": eur("0.00")}, "sales.price_change_rate", "amount.amount"},
		{"an amount in another currency than the one named", map[string]any{"currency": "USD", "amount": eur("1.00")}, "sales.currency_mismatch", "amount.currency"},
		{"an amount in an unknown currency", map[string]any{"amount": map[string]any{"amount": "1.00", "currency": "XXX"}}, "sales.unknown_currency", "amount.currency"},
		{"a percent of nothing", map[string]any{"percent": "0"}, "sales.invalid_percent", "percent"},
		{"a percent of -100", map[string]any{"percent": "-100"}, "sales.invalid_percent", "percent"},
		{"a percent above 1000", map[string]any{"percent": "1000.5"}, "sales.invalid_percent", "percent"},
		{"a percent of seven decimals", map[string]any{"percent": "1.0000001"}, "sales.invalid_percent", "percent"},
		{"a percent that is no number", map[string]any{"percent": "x"}, "sales.invalid_percent", "percent"},
		{"a reason of white space", map[string]any{"percent": "2", "reason": " "}, "request.validation_failed", "reason"},
		{"a last day before the first", map[string]any{"percent": "2", "valid_to": "2021-05-31"}, "sales.invalid_validity", "valid_to"},
		{"an unknown condition type", map[string]any{"percent": "2", "condition_type": "ZZZZ"}, "sales.unknown_condition_type", "condition_type"},
		{"a discount's condition type", map[string]any{"percent": "2", "condition_type": "K007"}, "sales.price_change_kind", "condition_type"},
		{"nothing selected", map[string]any{"percent": "2", "item_keys": []string{"NONE"}}, "sales.price_change_empty", "valid_from"},
		{"a price lowered to nothing", map[string]any{"amount": eur("-1.00")}, "sales.price_change_invalid", "prices[" + price + "].unit_price.amount"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			for _, path := range []string{priceChanges + "/preview", priceChanges} {
				got := e.In(t).Problem(422, c.code, "POST", path, e.changeBody(t, c.more), "")
				if f := field(got); f != c.field {
					t.Errorf("%s: field: got %v, want %s", path, f, c.field)
				}
			}
		})
	}
	t.Run("an amount of too many decimals", func(t *testing.T) {
		got := e.In(t).Problem(400, "request.invalid_amount", "POST", priceChanges, e.changeBody(t, map[string]any{"amount": eur("1.001")}), "")
		if f := field(got); f != "amount.amount" {
			t.Errorf("field: got %v, want amount.amount", f)
		}
	})
	t.Run("a customer that can no longer be sold to", func(t *testing.T) {
		pgtest.Exec(t, `UPDATE partner.business_partner SET status = 'blocked', version = version + 1 WHERE id = $1`, e.customer)
		got := e.In(t).Problem(422, "sales.price_change_invalid", "POST", priceChanges, e.changeBody(t, map[string]any{"percent": "2"}), "")
		if f, _ := field(got).(string); !strings.HasSuffix(f, "].customer_id") {
			t.Errorf("field: got %v, want the record's customer_id", f)
		}
	})
	t.Run("a price raised out of range", func(t *testing.T) {
		var huge string
		pgtest.Scan(t, `INSERT INTO sales.price (tenant_id, id, legal_entity_id, item_key, uom_code, currency, unit_price, price_unit, valid_from, created_by)
			VALUES ($1, gen_random_uuid(), $2, 'HUGE', 'EA', 'EUR', 900000000000000000, 1, '2020-01-01', $3) RETURNING id::text`,
			[]any{e.Tenant.ID, e.DE, e.Tenant.Human.ID}, &huge)
		got := e.In(t).Problem(422, "sales.price_change_invalid", "POST", priceChanges, e.changeBody(t, map[string]any{"percent": "1000", "item_keys": []string{"HUGE"}}), "")
		if f := field(got); f != "prices["+huge+"]" {
			t.Errorf("field: got %v, want prices[%s]", f, huge)
		}
	})
	t.Run("a scale level raised out of range", func(t *testing.T) {
		var scaled string
		pgtest.Scan(t, `INSERT INTO sales.price (tenant_id, id, legal_entity_id, item_key, uom_code, currency, unit_price, price_unit, valid_from, created_by,
				scale_basis, scale_uom_code)
			VALUES ($1, gen_random_uuid(), $2, 'HUGE-SCALE', 'EA', 'EUR', 100, 1, '2020-01-01', $3, 'quantity', 'EA') RETURNING id::text`,
			[]any{e.Tenant.ID, e.DE, e.Tenant.Human.ID}, &scaled)
		pgtest.Exec(t, `INSERT INTO sales.price_scale (tenant_id, price_id, level, from_quantity, unit_price) VALUES ($1, $2, 1, 10, 900000000000000000)`,
			e.Tenant.ID, scaled)
		got := e.In(t).Problem(422, "sales.price_change_invalid", "POST", priceChanges, e.changeBody(t, map[string]any{"percent": "1000", "item_keys": []string{"HUGE-SCALE"}}), "")
		if f := field(got); f != "prices["+scaled+"]" {
			t.Errorf("field: got %v, want prices[%s]", f, scaled)
		}
	})
	t.Run("more than 5,000 records", func(t *testing.T) {
		pgtest.Exec(t, `INSERT INTO sales.price (tenant_id, id, legal_entity_id, item_key, uom_code, currency, unit_price, price_unit, valid_from, created_by)
			SELECT $1, gen_random_uuid(), $2, 'BULK-' || n, 'EA', 'EUR', 100, 1, '2020-01-01', $3 FROM generate_series(1, 5001) n`, e.Tenant.ID, e.DE, e.Tenant.Human.ID)
		e.In(t).Problem(422, "sales.price_batch_too_large", "POST", priceChanges, e.changeBody(t, map[string]any{"percent": "2"}), "")
	})
	if n := e.count(t, `SELECT count(*) FROM sales.price_batch WHERE tenant_id = $1`); n != 0 {
		t.Errorf("batches: got %d, want 0", n)
	}
}

const uploadHeader = "item_key,customer_number,condition_type,unit,unit_price,price_unit,percent,amount,currency,valid_from,valid_to\n"

// TestPricesUploaded: a file's rows are previewed with their lines and
// recorded in the file's order as one batch, a price for a customer by
// number per 100, a discount and a fixed amount; the records are listed by
// the batch, audited and published with it.
func TestPricesUploaded(t *testing.T) {
	e := setupFixedAmounts(t, "PR00", "K007", "KF00")
	file := "\xEF\xBB\xBF" + uploadHeader + "BRACKET-M8,BP70000001,,EA,1175.00,100,,,EUR,2027-01-01,2027-12-31\n" +
		"BRACKET-M8,,K007,,,,5,,,2027-01-01,\n" + "BOLT-M8,,KF00,,,,,2.00,EUR,2027-01-01,\n"
	code, preview := e.upload(t, priceUploads+"/preview", "Price list 2027", file)
	if code != 200 {
		t.Fatalf("preview: got %d %v, want 200", code, preview)
	}
	wantList(t, "preview", proposed(t, preview), []string{"BRACKET-M8 BP70000001 Northwind Traders 1175.00 EUR 2027-01-01..2027-12-31 line 2", "BRACKET-M8 - 5% 2027-01-01..<nil> line 3",
		"BOLT-M8 - 2.00 EUR 2027-01-01..<nil> line 4"})
	code, batch := e.upload(t, priceUploads, "Price list 2027", file)
	if code != 200 {
		t.Fatalf("upload: got %d %v, want 200", code, batch)
	}
	fields(t, batch, map[string]any{"origin": "upload", "records": float64(3), "reason": "Price list 2027"})
	id := batch["id"].(string)
	wantList(t, "recorded", e.batchPrices(t, id), []string{"BOLT-M8 2.00 EUR 2027-01-01..<nil>", "BRACKET-M8 1175.00 EUR 2027-01-01..2027-12-31",
		"BRACKET-M8 5% 2027-01-01..<nil>"})
	if n := e.audits(t, "sales.price_batch.create", id); n != 1 {
		t.Errorf("audit records of the batch: got %d, want 1", n)
	}
	if n := len(e.events(t, "sales_price_changed", "batch_id", id)); n != 3 {
		t.Errorf("SalesPriceChanged of the batch: got %d, want 3", n)
	}
}

// TestPriceUploadRefusals: a file that cannot be read, has no row, or has
// a wrong row is refused naming every wrong field by its line, the
// reason when it is white space; nothing is recorded.
func TestPriceUploadRefusals(t *testing.T) {
	e := setupFixedAmounts(t, "PR00", "K007")
	cases := []struct {
		name, reason, file string
		code               string
		want               []string
	}{
		{"an unknown column", "r", "item_key,valid_from,colour\n", "sales.price_upload_invalid", []string{`file: column "colour" is unknown or repeated`}},
		{"no row", "r", uploadHeader, "sales.price_upload_invalid", []string{"file: at least one row, a price record"}},
		{"rows that cannot be read", "r", uploadHeader + "A,NOBODY,,EA,1.00,0,,,EUR,2027-13-01,someday\n", "sales.price_upload_invalid",
			[]string{"rows[2].valid_from: a day, YYYY-MM-DD", "rows[2].valid_to: a day, YYYY-MM-DD", "rows[2].price_unit: a whole number of at least 1",
				"rows[2].customer_number: the number of a business partner"}},
		{"rows that are not records", "r", uploadHeader + "A,,,EA,,,,,EUR,2027-01-01,\n" + "B,,,EA,1.00,,,,XXX,2027-01-01,\n" +
			"C,,K007,,,,5,1.00,EUR,2027-01-01,\n", "sales.price_upload_invalid",
			[]string{"rows[2].unit_price: A price gives unit_price.", "rows[3].currency: The currency is not known.",
				"rows[4].amount: A price gives unit and unit_price, with price_unit when it is not 1; a discount gives condition_type, " +
					"a type of kind discount_percent, and percent; a fixed amount gives condition_type, a type of kind discount_amount or surcharge_amount, " +
					"and amount. This record is a discount."}},
		{"a reason of white space", " ", uploadHeader + "A,,,EA,1.00,,,,EUR,2027-01-01,\n", "request.validation_failed", []string{"reason: A batch is recorded for a reason of 1 to 200 characters."}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			for _, path := range []string{priceUploads + "/preview", priceUploads} {
				code, got := e.upload(t, path, c.reason, c.file)
				if code != 422 || got["code"] != c.code {
					t.Fatalf("%s: got %d %v, want 422 %s", path, code, got, c.code)
				}
				var named []string
				errs, _ := got["errors"].([]any)
				for _, fe := range errs {
					f, _ := fe.(map[string]any)
					named = append(named, fmt.Sprint(f["field"], ": ", f["message"]))
				}
				wantList(t, path, named, c.want)
			}
		})
	}
	if n := e.count(t, `SELECT count(*) FROM sales.price_batch WHERE tenant_id = $1`); n != 0 {
		t.Errorf("batches: got %d, want 0", n)
	}
}

// TestPriceBatchDatabaseFailures: a mass change and an upload, and their
// previews, outside a unit of work and with each database statement
// failing in turn.
func TestPriceBatchDatabaseFailures(t *testing.T) {
	e := setupFixedAmounts(t, "PR00", "KF00")
	e.priced(t, rec{amount: "10.00"})
	e.priced(t, rec{condition: "KF00", fixed: "1.00", customer: e.customer})
	e.Must(201, "POST", "/v1/sales-prices", e.record(t, map[string]any{"item_key": "BOLT-M8", "unit": "EA", "unit_price": map[string]any{"amount": "1.00", "currency": "EUR"},
		"scale_basis": "quantity", "scale": []any{map[string]any{"from_quantity": map[string]any{"value": "100", "unit": "EA"},
			"unit_price": map[string]any{"amount": "0.90", "currency": "EUR"}}}}), "")
	h := endpoints(t, time.Now())
	change := &gen.SalesPriceChangeCreate{LegalEntityID: e.DE, ValidFrom: instant(t, "2021-06-01T00:00:00Z"), Reason: "r", Percent: gen.NewOptString("2")}
	fixed := &gen.SalesPriceChangeCreate{LegalEntityID: e.DE, ValidFrom: instant(t, "2021-06-01T00:00:00Z"), Reason: "r", ConditionType: gen.NewOptString("KF00"),
		Amount: gen.NewOptMoney(gen.Money{Amount: "0.50", Currency: "EUR"})}
	file := &gen.SalesPriceUploadMultipart{LegalEntityID: e.DE, Reason: "r", File: uploadHeader + "A,BP70000001,,EA,1.00,,,,EUR,2027-01-01,\n"}
	calls := map[string]func(ctx context.Context) error{
		"preview a change": func(ctx context.Context) error {
			_, err := h.PreviewSalesPriceChange(ctx, change, gen.PreviewSalesPriceChangeParams{})
			return err
		},
		"change prices": func(ctx context.Context) error {
			_, err := h.ChangeSalesPrices(ctx, change, gen.ChangeSalesPricesParams{})
			return err
		},
		"change fixed amounts": func(ctx context.Context) error {
			_, err := h.ChangeSalesPrices(ctx, fixed, gen.ChangeSalesPricesParams{})
			return err
		},
		"preview an upload": func(ctx context.Context) error {
			_, err := h.PreviewSalesPriceUpload(ctx, file, gen.PreviewSalesPriceUploadParams{})
			return err
		},
		"upload prices": func(ctx context.Context) error {
			_, err := h.UploadSalesPrices(ctx, file, gen.UploadSalesPricesParams{})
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

// noConfiguration is a tenant without an active configuration.
type noConfiguration struct{}

func (noConfiguration) Document(context.Context) (*config.Config, int32, error) {
	return nil, 0, problem.Conflict("config.not_bootstrapped", "The tenant has no configuration yet.")
}

// TestPriceBatchWithoutConfiguration: a refusal that names no field of a
// record, such as a tenant without a configuration, is answered as it is,
// never taken for a row's finding and passed over.
func TestPriceBatchWithoutConfiguration(t *testing.T) {
	e := setupFixedAmounts(t, "PR00", "K007")
	h := endpoints(t, time.Now())
	h.Settings = noConfiguration{}
	file := &gen.SalesPriceUploadMultipart{LegalEntityID: e.DE, Reason: "r", File: uploadHeader + "BRACKET-M8,,K007,,,,5,,,2027-01-01,\n"}
	for name, call := range map[string]func(ctx context.Context) error{
		"preview an upload": func(ctx context.Context) error {
			_, err := h.PreviewSalesPriceUpload(ctx, file, gen.PreviewSalesPriceUploadParams{})
			return err
		},
		"upload prices": func(ctx context.Context) error {
			_, err := h.UploadSalesPrices(ctx, file, gen.UploadSalesPricesParams{})
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			err := apitest.InRequest(t, e.Tenant, e.Tenant.Human, call)
			if got := problem.From(err).Code; got != "config.not_bootstrapped" {
				t.Errorf("got %v, want config.not_bootstrapped", err)
			}
		})
	}
	if n := e.count(t, `SELECT count(*) FROM sales.price_batch WHERE tenant_id = $1`); n != 0 {
		t.Errorf("batches: got %d, want 0", n)
	}
}
