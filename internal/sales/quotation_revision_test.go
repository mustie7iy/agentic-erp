package sales_test

import (
	"context"
	"fmt"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/sales"
)

func revising(id string) string { return "/v1/quotations/" + id + ":change" }

func revisions(id string) string { return "/v1/quotations/" + id + "/revisions" }

// revisedItems are a revision's items, each as "no description change
// quantity before → after, net before → after".
func revisedItems(t *testing.T, r map[string]any) string {
	t.Helper()
	var out []string
	for _, it := range items(t, r) {
		out = append(out, fmt.Sprintf("%v %v %v %s → %s, %s → %s", it["item_no"], it["description"], it["change"], quantity(t, it, "quantity_before"),
			quantity(t, it, "quantity_after"), amount(t, it, "net_amount_before"), amount(t, it, "net_amount_after")))
	}
	return strings.Join(out, "; ")
}

// standing are a quotation's or an order's items, each as "no quantity =
// net".
func standing(t *testing.T, doc map[string]any) string {
	t.Helper()
	var out []string
	for _, it := range items(t, doc) {
		out = append(out, fmt.Sprintf("%v %s = %s", it["item_no"], quantity(t, it, "quantity"), amount(t, it, "net_amount")))
	}
	return strings.Join(out, "; ")
}

// TestQuotationRevised: an open quotation's item takes a new quantity,
// an item is added and one removed and its validity moves in one
// revision, priced again, its net value their sum exactly; the revision
// is kept with its values before and after, numbered from 2, audited and
// published; a second revision is numbered 3; the order from the accepted
// quotation copies its items as they stand, numbered from 1 (T78a2
// acceptance).
func TestQuotationRevised(t *testing.T) {
	e := setup(t)
	created, _ := e.Must(201, "POST", "/v1/quotations", e.body(e.customer, far, e.item(line{quantity: "3", code: "A1"}),
		e.item(line{quantity: "2", unit: "KG", price: "5.00"})), "")
	id := created["id"].(string)
	fields(t, created, map[string]any{"revision": float64(1), "version": float64(1)})
	body := `{"reason": "Five brackets, the freight dropped, an hour of fitting", "valid_until": "2099-06-30",
		"items": [{"item_no": 1, "quantity": {"value": "5", "unit": "EA"}}], "removed_items": [2], "new_items": [` +
		strings.Replace(e.item(line{price: "7.00", unit: "H"}), "Machined bracket", "Fitting on site", 1) + `]}`
	req := apitest.Req{Method: "POST", Path: revising(id), Body: body, Tenant: e.Tenant.ID, As: e.Tenant.Human, Key: apitest.NewKey(), IfMatch: `"1"`}
	first, replay := e.API.Do(req), e.API.Do(req)
	for i, rec := range []*httptest.ResponseRecorder{first, replay} {
		if rec.Code != 200 {
			t.Fatalf("status of call %d: got %d, want 200: %s", i+1, rec.Code, rec.Body)
		}
	}
	got := apitest.JSON(t, first)
	if b := apitest.JSON(t, replay); mustJSON(t, b) != mustJSON(t, got) {
		t.Errorf("replay: got %v, want the first answer %v", b, got)
	}
	fields(t, got, map[string]any{"status": "open", "revision": float64(2), "version": float64(2), "valid_until": "2099-06-30"})
	if tag := first.Header().Get("ETag"); tag != `"2"` {
		t.Errorf("ETag: got %s, want \"2\"", tag)
	}
	if n := amount(t, got, "net_amount"); n != "57.00 EUR" {
		t.Errorf("net value: got %s, want 57.00 EUR, 5 × 10.00 + 1 × 7.00", n)
	}
	if s := standing(t, got); s != "1 5 EA = 50.00 EUR; 3 1 H = 7.00 EUR" {
		t.Errorf("items: got %s, want item 1 at 5 EA and item 3 added after the removed item 2", s)
	}
	page, _ := e.Must(200, "GET", revisions(id), "", "")
	listed := items(t, page)
	if len(listed) != 1 {
		t.Fatalf("revisions: got %d, want 1", len(listed))
	}
	fields(t, listed[0], map[string]any{"revision": float64(2), "quotation_id": id, "version": float64(2),
		"reason": "Five brackets, the freight dropped, an hour of fitting", "valid_until_before": far, "valid_until_after": "2099-06-30",
		"created_by": e.Tenant.Human.ID.String()})
	if name, _ := listed[0]["created_by_name"].(string); name == "" {
		t.Errorf("created_by_name: got %v, want the revising person's name", listed[0]["created_by_name"])
	}
	if got := amount(t, listed[0], "net_amount_before") + " → " + amount(t, listed[0], "net_amount_after"); got != "40.00 EUR → 57.00 EUR" {
		t.Errorf("net value before and after: got %s, want 40.00 EUR → 57.00 EUR", got)
	}
	want := "1 Machined bracket changed 3 EA → 5 EA, 30.00 EUR → 50.00 EUR; 2 Machined bracket removed 2 KG → 0 KG, 10.00 EUR → 0.00 EUR; " +
		"3 Fitting on site added 0 H → 1 H, 0.00 EUR → 7.00 EUR"
	if s := revisedItems(t, listed[0]); s != want {
		t.Errorf("the revision's items: got %s, want %s", s, want)
	}
	if n := e.audits(t, "sales.quotation.change", id); n != 1 {
		t.Errorf("audit records of the revision: got %d, want 1", n)
	}
	events := e.events(t, "quotation_changed", "quotation_id", id)
	if len(events) != 2 {
		t.Fatalf("QuotationChanged events: got %d, want 2 (created, revised)", len(events))
	}
	fields(t, events[1], map[string]any{"status": "open", "status_before": "open", "revision": float64(2), "version": float64(2), "valid_until": "2099-06-30"})
	t.Run("a second revision, of the validity alone", func(t *testing.T) {
		again, _ := e.In(t).Must(200, "POST", revising(id), `{"valid_until": "2099-07-31"}`, `"2"`)
		fields(t, again, map[string]any{"revision": float64(3), "version": float64(3)})
		page, _ := e.In(t).Must(200, "GET", revisions(id)+"?order_by=revision%20desc", "", "")
		latest := items(t, page)[0]
		fields(t, latest, map[string]any{"revision": float64(3), "valid_until_before": "2099-06-30", "valid_until_after": "2099-07-31"})
		if n := len(items(t, latest)); n != 0 {
			t.Errorf("the revision's items: got %d, want none", n)
		}
	})
	t.Run("ordered as it stands", func(t *testing.T) {
		e.In(t).Must(200, "POST", "/v1/quotations/"+id+":accept", "", `"3"`)
		order, _ := e.In(t).Must(201, "POST", "/v1/sales-orders", fromQuotation(id), "")
		if s := standing(t, order); s != "1 5 EA = 50.00 EUR; 2 1 H = 7.00 EUR" {
			t.Errorf("the order's items: got %s, want the quotation's as they stand, numbered from 1", s)
		}
		if n := amount(t, order, "net_amount"); n != "57.00 EUR" {
			t.Errorf("the order's net value: got %s, want 57.00 EUR", n)
		}
		e.In(t).Problem(409, "sales.invalid_status", "POST", revising(id), `{"valid_until": "2099-08-31"}`, `"4"`)
	})
}

// TestQuotationRevisionPriced: a changed item priced from the price
// records takes the record valid on the quotation's own date again, at
// the scale level its new quantity reaches, whatever records start
// later; an entered price stays entered (T78a2 acceptance).
func TestQuotationRevisionPriced(t *testing.T) {
	e := setupPricing(t, "PR00")
	e.Must(201, "POST", "/v1/sales-prices", e.record(t, boltPrice()), "")
	// A cheaper price from after the quotation's date is not the one it is priced on.
	later := map[string]any{"item_key": "BOLT-M10", "unit": "EA", "unit_price": eur("0.10"), "valid_from": "2026-03-12"}
	e.Must(201, "POST", "/v1/sales-prices", e.record(t, later), "")
	h := endpoints(t, instant(t, "2026-03-10T15:00:00Z"))
	never := func(int32) error { return nil }
	err := e.inRequest(t, func(ctx context.Context) error {
		q, err := h.MakeQuotation(ctx, sales.QuotationInput{LegalEntityID: e.DE, CustomerID: e.customer, ValidUntil: instant(t, far+"T00:00:00Z"), Currency: "EUR",
			Items: []sales.ItemInput{{ItemKey: ptr("BOLT-M10"), Description: "Bolt", Quantity: "999", Unit: "EA", AccountID: e.revenue},
				{Description: "Fitting", Quantity: "1", Unit: "H", UnitPrice: &sales.Amount{Value: "90.00", Currency: "EUR"}, AccountID: e.revenue}}})
		if err != nil {
			return err
		}
		h.Now = func() time.Time { return instant(t, "2026-03-20T15:00:00Z") }
		r, err := h.ReviseQuotation(ctx, q.ID, never, sales.QuotationChangeInput{Items: []sales.ItemChangeInput{
			{ItemNo: 1, Quantity: ptr("1000"), Unit: ptr("EA")}, {ItemNo: 2, Quantity: ptr("2"), Unit: ptr("H")}}})
		if err != nil {
			return err
		}
		priced := func(it sales.Item) string { return fmt.Sprintf("%d at %d (%s)", it.Net, it.UnitPrice, it.PriceSource) }
		// 1000 × 0.70, the price's first level on the quotation's date.
		if got, want := priced(r.Items[0]), "70000 at 70 (price_list)"; got != want {
			t.Errorf("bolts: got %s, want %s", got, want)
		}
		if got, want := priced(r.Items[1]), "18000 at 9000 (manual)"; got != want {
			t.Errorf("fitting: got %s, want %s, at the price entered", got, want)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func ptr[T any](v T) *T { return &v }

// TestQuotationRevisionRefused: a revision is refused, naming the field
// that caused it, for a quotation that is not open, an item the quotation
// does not have or no longer has, an item named twice, a quantity in
// another unit, a validity before today, a request that changes nothing,
// one that leaves no item, an added item the item check refuses and too
// many items; at another version and without one; and nothing is written
// (T78a2 acceptance).
func TestQuotationRevisionRefused(t *testing.T) {
	e := setup(t)
	id := e.quoted(t)
	e.Must(200, "POST", revising(id), `{"items": [{"item_no": 1, "quantity": {"value": "2", "unit": "EA"}}], "new_items": [`+e.item(line{})+`]}`, `"1"`)
	e.Must(200, "POST", revising(id), `{"removed_items": [1]}`, `"2"`)
	many := make([]string, 999)
	for i := range many {
		many[i] = e.item(line{})
	}
	cases := []struct {
		name, body, code, field string
	}{
		{"an item the quotation does not have", `{"items": [{"item_no": 9, "quantity": {"value": "2", "unit": "EA"}}]}`, "sales.unknown_quotation_item", "items[0].item_no"},
		{"an item a revision removed", `{"items": [{"item_no": 1, "quantity": {"value": "2", "unit": "EA"}}]}`, "sales.unknown_quotation_item", "items[0].item_no"},
		{"an item removed again", `{"removed_items": [1]}`, "sales.unknown_quotation_item", "removed_items[0]"},
		{"an item changed twice", `{"items": [{"item_no": 2, "quantity": {"value": "2", "unit": "EA"}}, {"item_no": 2, "quantity": {"value": "3", "unit": "EA"}}]}`,
			"sales.item_repeated", "items[1].item_no"},
		{"an item changed and removed", `{"items": [{"item_no": 2, "quantity": {"value": "2", "unit": "EA"}}], "removed_items": [2]}`,
			"sales.item_repeated", "removed_items[0]"},
		{"a quantity in another unit", `{"items": [{"item_no": 2, "quantity": {"value": "2", "unit": "KG"}}]}`, "sales.unit_mismatch", "items[0].quantity.unit"},
		{"a validity before today", `{"valid_until": "2020-01-01"}`, "sales.invalid_validity", "valid_until"},
		{"no item left", `{"removed_items": [2]}`, "sales.items_required", "removed_items"},
		{"an added item in an unknown unit", `{"new_items": [` + e.item(line{unit: "XX"}) + `]}`, "sales.unknown_unit", "new_items[0].quantity.unit"},
		{"too many items", `{"new_items": [` + strings.Join(many, ", ") + `]}`, "sales.too_many_items", "new_items"},
		{"nothing changed", `{"items": [{"item_no": 2, "quantity": {"value": "1", "unit": "EA"}}], "valid_until": "` + far + `"}`, "sales.nothing_changed", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := e.In(t).Problem(422, c.code, "POST", revising(id), c.body, `"3"`)
			if c.field != "" && field(got) != c.field {
				t.Errorf("field: got %v, want %s", field(got), c.field)
			}
		})
	}
	t.Run("at another version, or none", func(t *testing.T) {
		e.In(t).Problem(412, "request.version_mismatch", "POST", revising(id), `{"valid_until": "2099-06-30"}`, `"1"`)
		e.In(t).Problem(428, "request.precondition_required", "POST", revising(id), `{"valid_until": "2099-06-30"}`, "")
	})
	t.Run("nothing written", func(t *testing.T) {
		got, _ := e.In(t).Must(200, "GET", "/v1/quotations/"+id, "", "")
		fields(t, got, map[string]any{"revision": float64(3), "version": float64(3)})
		page, _ := e.In(t).Must(200, "GET", revisions(id), "", "")
		if n := len(items(t, page)); n != 2 {
			t.Errorf("revisions: got %d, want the 2 made before the refusals", n)
		}
	})
	t.Run("answered", func(t *testing.T) {
		for _, answer := range []string{":accept", ":decline"} {
			other := e.quoted(t)
			e.In(t).Must(200, "POST", "/v1/quotations/"+other+answer, "", `"1"`)
			e.In(t).Problem(409, "sales.invalid_status", "POST", revising(other), `{"valid_until": "2099-06-30"}`, `"2"`)
		}
	})
	t.Run("an unknown quotation", func(t *testing.T) {
		e.In(t).Problem(404, "request.not_found", "POST", revising(uuid.NewString()), `{"valid_until": "2099-06-30"}`, `"1"`)
		e.In(t).Problem(404, "request.not_found", "GET", revisions(uuid.NewString()), "", "")
	})
}

// TestQuotationRevisionDates: a quotation past its validity on the
// company's date is not revised, its validity not even moved, and a new
// validity is not before the company's date today, in its time zone, not
// UTC's (T78a2 acceptance).
func TestQuotationRevisionDates(t *testing.T) {
	e := setup(t)
	// 03:00 UTC on 10 March is still 9 March in Toronto.
	h := endpoints(t, instant(t, "2026-03-10T03:00:00Z"))
	never := func(int32) error { return nil }
	err := e.inRequest(t, func(ctx context.Context) error {
		q, err := h.MakeQuotation(ctx, sales.QuotationInput{LegalEntityID: e.DE, CustomerID: e.customer, ValidUntil: instant(t, "2026-03-09T00:00:00Z"),
			Currency: "EUR", Items: []sales.ItemInput{{Description: "Bracket", Quantity: "1", Unit: "EA", UnitPrice: &sales.Amount{Value: "10.00", Currency: "EUR"},
				AccountID: e.revenue}}})
		if err != nil {
			return err
		}
		_, err = h.ReviseQuotation(ctx, q.ID, never, sales.QuotationChangeInput{ValidUntil: ptr(instant(t, "2026-03-08T00:00:00Z"))})
		refusal(t, err, 422, "sales.invalid_validity")
		r, err := h.ReviseQuotation(ctx, q.ID, never, sales.QuotationChangeInput{ValidUntil: ptr(instant(t, "2026-03-10T00:00:00Z"))})
		if err != nil {
			return err
		}
		// 03:00 UTC on 12 March is 11 March in Toronto: a day past its new validity.
		h.Now = func() time.Time { return instant(t, "2026-03-12T03:00:00Z") }
		_, err = h.ReviseQuotation(ctx, r.ID, never, sales.QuotationChangeInput{ValidUntil: ptr(instant(t, "2026-03-31T00:00:00Z"))})
		refusal(t, err, 409, "sales.quotation_expired")
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestQuotationRevisionsAtOnce: of two revisions, or a revision and an
// answer, at the same version, the second waits for the first's row lock
// and is then refused at the version it read; one revision is kept.
func TestQuotationRevisionsAtOnce(t *testing.T) {
	e := setup(t)
	for name, second := range map[string]apitest.Req{
		"two revisions":            {Method: "POST", Body: `{"valid_until": "2099-05-31"}`},
		"a revision and an answer": {Method: "POST", Path: ":accept"},
	} {
		t.Run(name, func(t *testing.T) {
			id := e.quoted(t)
			calls := []apitest.Req{{Method: "POST", Path: revising(id), Body: `{"valid_until": "2099-06-30"}`}, second}
			if second.Path == "" {
				calls[1].Path = revising(id)
			} else {
				calls[1].Path = "/v1/quotations/" + id + second.Path
			}
			codes := make([]int, 2)
			var wg sync.WaitGroup
			for i, c := range calls {
				c.Tenant, c.As, c.Key, c.IfMatch = e.Tenant.ID, e.Tenant.Human, apitest.NewKey(), `"1"`
				wg.Go(func() { codes[i] = e.API.Do(c).Code })
			}
			wg.Wait()
			slices.Sort(codes)
			if !slices.Equal(codes, []int{200, 412}) {
				t.Errorf("statuses: got %v, want one 200 and one 412", codes)
			}
			if ev := e.events(t, "quotation_changed", "quotation_id", id); len(ev) != 2 {
				t.Errorf("events: got %d, want 2 (created, one change)", len(ev))
			}
		})
	}
}

// TestQuotationRevisionsListed: a quotation's revisions are listed in
// pages by number, and only for a quotation of a company the caller may
// act in.
func TestQuotationRevisionsListed(t *testing.T) {
	e := setup(t)
	id := e.quoted(t)
	for i, until := range []string{"2099-05-31", "2099-06-30", "2099-07-31"} {
		e.Must(200, "POST", revising(id), `{"valid_until": "`+until+`"}`, fmt.Sprintf(`"%d"`, i+1))
	}
	var seen []any
	path := revisions(id) + "?page_size=2"
	for path != "" {
		page, _ := e.Must(200, "GET", path, "", "")
		for _, r := range items(t, page) {
			seen = append(seen, r["revision"])
		}
		path = ""
		if next, ok := page["next_page_token"].(string); ok {
			path = revisions(id) + "?page_size=2&page_token=" + next
		}
	}
	if got := fmt.Sprint(seen); got != "[2 3 4]" {
		t.Errorf("revisions in pages: got %s, want [2 3 4]", got)
	}
	reader := e.As(e.Reader(t, "US sales", e.US))
	reader.Problem(404, "request.not_found", "GET", revisions(id), "", "")
	reader.Problem(404, "request.not_found", "POST", revising(id), `{"valid_until": "2099-08-31"}`, `"4"`)
	nobody := e.As(e.Reader(t, "No sales", e.DE))
	pgtest.Exec(t, `DELETE FROM identity.principal_role WHERE tenant_id = $1 AND principal_id = $2`, e.Tenant.ID, nobody.As.ID)
	nobody.Problem(403, "identity.permission_missing", "GET", revisions(id), "", "")
	nobody.Problem(403, "identity.permission_missing", "POST", revising(id), `{"valid_until": "2099-08-31"}`, `"4"`)
}

// TestQuotationRevisionDatabaseFailures calls the revision's handlers
// outside a unit of work and with each of their database statements
// failing in turn.
func TestQuotationRevisionDatabaseFailures(t *testing.T) {
	e := setup(t)
	h := endpoints(t, time.Now())
	id := uuid.MustParse(e.quoted(t))
	revised := uuid.MustParse(e.quoted(t))
	e.Must(200, "POST", revising(revised.String()), `{"valid_until": "2099-06-30"}`, `"1"`)
	added := gen.SalesItemCreate{Description: gen.NewOptString("Freight"), Quantity: gen.Quantity{Value: "1", Unit: "KG"},
		UnitPrice: gen.NewOptMoney(gen.Money{Amount: "5.00", Currency: "EUR"}), AccountID: e.other, TaxCode: gen.NewOptString("A1")}
	calls := map[string]func(ctx context.Context) error{
		"revise": func(ctx context.Context) error {
			_, err := h.ChangeQuotation(ctx, &gen.QuotationChangeRequest{Reason: gen.NewOptString("More"), ValidUntil: gen.NewOptDate(instant(t, "2099-06-30T00:00:00Z")),
				Items: []gen.QuotationItemChange{{ItemNo: 1, Quantity: gen.Quantity{Value: "2", Unit: "EA"}}}, NewItems: []gen.SalesItemCreate{added}},
				gen.ChangeQuotationParams{ID: id, IfMatch: `"1"`})
			return err
		},
		"remove": func(ctx context.Context) error {
			_, err := h.ChangeQuotation(ctx, &gen.QuotationChangeRequest{NewItems: []gen.SalesItemCreate{added}, RemovedItems: []int32{1}},
				gen.ChangeQuotationParams{ID: id, IfMatch: `"1"`})
			return err
		},
		"revisions": func(ctx context.Context) error {
			_, err := h.ListQuotationRevisions(ctx, gen.ListQuotationRevisionsParams{ID: revised})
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
	t.Run("page size", func(t *testing.T) {
		err := e.inRequest(t, func(ctx context.Context) error {
			_, err := h.ListQuotationRevisions(ctx, gen.ListQuotationRevisionsParams{ID: revised, PageSize: gen.NewOptInt32(0)})
			return err
		})
		refusal(t, err, 400, "request.invalid_page_size")
	})
}

// TestQuotationRevisionTooLarge: a revision whose items' net values sum
// out of range is refused (422 sales.amount_too_large) and nothing is
// written.
func TestQuotationRevisionTooLarge(t *testing.T) {
	e := setup(t)
	huge := e.item(line{quantity: "50000000000", price: "1000000.00"})
	created, _ := e.Must(201, "POST", "/v1/quotations", e.body(e.customer, far, huge), "")
	id := created["id"].(string)
	e.Problem(422, "sales.amount_too_large", "POST", revising(id), `{"new_items": [`+huge+`]}`, `"1"`)
	got, _ := e.Must(200, "GET", "/v1/quotations/"+id, "", "")
	fields(t, got, map[string]any{"revision": float64(1), "version": float64(1)})
}

// TestQuotationRevisionJurisdictionDefaults: an item a revision adds
// takes the default jurisdiction a new quotation's item would, the
// company's establishment's, and the revision's audit record keeps it.
func TestQuotationRevisionJurisdictionDefaults(t *testing.T) {
	e := setupWith(t, emirates("AE-DU"))
	id := e.quoted(t)
	revised, _ := e.Must(200, "POST", revising(id), `{"new_items": [`+e.item(line{code: "U5"})+`]}`, `"1"`)
	if j := jurisdictions(t, revised); j != "- AE-DU" {
		t.Errorf("the quotation's items: got %s, want the added one in the company's AE-DU", j)
	}
	want := `[{"default": "AE-DU", "item_no": 2, "overridden": false, "tax_jurisdiction": "AE-DU"}]`
	if got := e.auditDetail(t, "sales.quotation.change", id, "tax_jurisdiction_defaults"); got != want {
		t.Errorf("the revision's defaults: got %s, want %s", got, want)
	}
}
