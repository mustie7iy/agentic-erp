package shipping_test

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/app"
	"github.com/mustie7iy/agentic-erp/internal/config"
	gomoney "github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/mrp"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// Returns both ways (batch 98S integration): a return to the supplier
// (122, S1e2; ADR-0082 As built S1e2) and a customer's return into stock
// (653, S2b4; ADR-0083 As built S2b4) of one moving-priced material, each
// through the API, with the valuation (ADR-0082 §2), the availability
// check (S2j), the counts due (S2c2) and the ABC analysis (S2c3) reading
// what they leave.

// returnsEnv is env with GR/IR, a price difference account for the
// bracket's valuation class and a supplier, whose released order valued
// through GR/IR buys 100 EA of the bracket at 3.00 EUR into S1 of P1.
type returnsEnv struct {
	env
	po  uuid.UUID
	day string
}

func setupReturns(t *testing.T) returnsEnv {
	t.Helper()
	return setupReturnsDue(t, nil)
}

// setupReturnsDue is setupReturns with the order's item due on the day
// (nil: none, so due on the order's date).
func setupReturnsDue(t *testing.T, due *string) returnsEnv {
	t.Helper()
	e := returnsEnv{env: setupWith(t, func(c *config.Config) {
		valued(c)
		de := c.Company("2000")
		de.ChartOfAccounts = append(de.ChartOfAccounts, config.Account{Number: "191000", Name: "GR/IR clearing", Type: config.Liability},
			config.Account{Number: "590000", Name: "Price differences", Type: config.Expense})
		de.AccountDetermination.GRIR, de.AccountDetermination.PriceDifference = "191000", "590000"
		de.AccountDetermination.Inventory[0].PriceDifference = "231000" // class 3000, the bracket's
	}, "procurement.receipt.post", "procurement.order.create", "partner.supplier.read"), day: time.Now().UTC().Format(time.DateOnly)}
	supplier := e.NewSupplier(t, "S-1")
	e.po = uuid.Must(uuid.NewV7())
	pgtest.Exec(t, `INSERT INTO procurement.purchase_order (tenant_id, id, document_number, legal_entity_id, supplier_id, currency, order_date,
		payment_term_code, status, created_by, updated_by) VALUES ($1, $2, 'PO-1', $3, $4, 'EUR', '2026-11-01', 'NT30', 'draft', $5, $5)`,
		e.Tenant.ID, e.po, e.DE, supplier, e.Tenant.Human.ID)
	pgtest.Exec(t, `INSERT INTO procurement.purchase_order_item (tenant_id, purchase_order_id, item_no, material_id, description, quantity, uom_code,
		unit_price, price_unit, account_id, valuation_price, valuation_price_unit, plant_id, storage_location_id, delivery_date)
		VALUES ($1, $2, 1, $3, 'Bracket', 100, 'EA', 300, 1, $4, 300, 1, $5, $6, $7::date)`,
		e.Tenant.ID, e.po, e.bracket, e.Account(t, "2000", "150000"), e.p1, e.s1, due)
	pgtest.Exec(t, `UPDATE procurement.purchase_order SET status = 'released', valuation = 'gr_ir', version = version + 1 WHERE id = $1`, e.po)
	return e
}

// goodsMovement posts the order's goods movement of the movement type
// ("" a receipt) of qty EA of item 1: the movement.
func (e returnsEnv) goodsMovement(t *testing.T, movementType, qty string) map[string]any {
	t.Helper()
	b := map[string]any{"legal_entity_id": e.DE, "document_date": e.day, "posting_date": e.day,
		"items": []any{map[string]any{"purchase_order_id": e.po, "po_item_no": 1, "quantity": map[string]any{"value": qty, "unit": "EA"}}}}
	if movementType != "" {
		b["movement_type"], b["reason"] = movementType, "Scratched"
	}
	got, _ := e.Must(201, "POST", "/v1/goods-receipts", mustJSON(t, b), "")
	return got
}

// stockAccount is company 2000's stock account 150000 in the leading
// ledger, as "amount EUR".
func (e returnsEnv) stockAccount(t *testing.T) string {
	t.Helper()
	var cents int64
	pgtest.Scan(t, `SELECT coalesce(sum(l.amount_lc), 0)::bigint FROM ledger.journal_line l JOIN ledger.gl_account a ON a.id = l.account_id
		WHERE l.tenant_id = $1 AND l.legal_entity_id = $2 AND a.number = '150000'
			AND l.ledger_id = (SELECT g.id FROM ledger.ledger g WHERE g.tenant_id = l.tenant_id AND g.is_leading)`, []any{e.Tenant.ID, e.DE}, &cents)
	return gomoney.Minor(cents).Plain(2) + " EUR"
}

// reconciles checks that the bracket's valuation holds the stock on hand
// at S1 and that its value is the stock account's balance, the only
// material the company keeps in stock.
func (e returnsEnv) reconciles(t *testing.T, stage, want string) {
	t.Helper()
	if got := e.valuationOf(t, e.bracket); got != want {
		t.Errorf("the valuation %s: got %s, want %s", stage, got, want)
	}
	page, _ := e.Must(200, "GET", "/v1/stock?material_id="+e.bracket, "", "")
	if got := fmt.Sprintf("%v %s", rows(t, page, "items")[0]["quantity"].(map[string]any)["value"], e.stockAccount(t)); got != want {
		t.Errorf("the stock and the stock account %s: got %s, want %s", stage, got, want)
	}
}

// TestReturnsBothWays: the bracket (200 EA worth 400.00 at a moving price)
// receives 10 EA at 3.00 (430.00); 4 go back to the supplier at the
// moving price, 8.19 of the 430.00, the 3.81 rest of GR/IR's 12.00 on
// price differences; 50 EA are delivered (102.38 of 421.81) and 20 of
// them come back at what their goods issue took, 40.95. After each the
// valuation's quantity is the stock and its value the stock account's;
// an order confirms the stock on hand after both; the location stays due
// for its count, which the stock it holds and its last count decide, not
// the movements; and the ABC analysis's consumption is the goods issue
// alone: neither return is consumption (ADR-0082 As built S2c3).
func TestReturnsBothWays(t *testing.T) {
	e := setupReturns(t)
	for _, code := range []string{"A", "B", "C"} {
		indicator, _ := e.Must(201, "POST", "/v1/cycle-count-indicators", mustJSON(t, map[string]any{"plant_id": e.p1, "code": code, "interval_days": 90}), "")
		if code == "A" {
			e.Must(201, "POST", "/v1/cycle-count-materials", mustJSON(t, map[string]any{"material_id": e.bracket, "indicator_id": indicator["id"]}), "")
		}
	}
	e.reconciles(t, "at the start", "200 400.00 EUR")
	e.goodsMovement(t, "", "10")
	e.reconciles(t, "after the receipt", "210 430.00 EUR")
	ret := e.goodsMovement(t, "122", "4")
	doc, _ := e.Must(200, "GET", "/v1/material-documents/"+ret["material_document_id"].(string), "", "")
	if l := rows(t, doc, "lines")[0]; money(l["amount"]) != "-8.19 EUR" || money(l["price_difference"]) != "-3.81 EUR" {
		t.Errorf("the 122's line: got %s, price difference %s; want -8.19 EUR, -3.81 EUR", money(l["amount"]), money(l["price_difference"]))
	}
	e.reconciles(t, "after the return to the supplier", "206 421.81 EUR")
	order := e.order(t, false, e.ofMaterial(e.bracket, "50 EA"))
	d, _ := e.shipped(t, order, "1 50 EA")
	if c := money(d["cost_of_goods_sold"]); c != "102.38 EUR" {
		t.Errorf("the goods issue's cost: got %s, want 102.38 EUR (50 of 206 EA worth 421.81)", c)
	}
	e.reconciles(t, "after the goods issue", "156 319.43 EUR")
	back, _ := e.returning(t, e.posted(t, order), "1 20 EA")
	got, _ := e.Must(201, "POST", returnsOrders+"/"+back+"/receipts", receipt(t, d["goods_issue_date"].(string), received("1 20 EA", at(e.s1))), "")
	if c := money(rows(t, got, "items")[0]["cost"]); c != "40.95 EUR" {
		t.Errorf("the 653's cost: got %s, want 40.95 EUR, 20 of the 50 EA the goods issue took 102.38 for", c)
	}
	e.reconciles(t, "after the customer's return", "176 360.38 EUR")
	if _, o := e.confirmedAt(t, e.p1, e.ofMaterial(e.bracket, "1000 EA")); confirmedOf(t, o) != "176 EA" {
		t.Errorf("an order of 1000 EA: got %s confirmed, want the 176 EA on hand after both returns", confirmedOf(t, o))
	}
	if got, want := e.countsDue(t), []string{"S1 true A never"}; !slices.Equal(got, want) {
		t.Errorf("the counts due after both returns: got %v, want %v", got, want)
	}
	from := time.Now().UTC().AddDate(0, 0, -29).Format(time.DateOnly)
	a, _ := e.Must(200, "GET", fmt.Sprintf("/v1/cycle-count-abc-analysis?plant_id=%s&from=%s&to=%s", e.p1, from, e.day), "", "")
	if l := rows(t, a, "lines"); len(l) != 1 || l[0]["consumption"].(map[string]any)["amount"] != "102.38" {
		t.Errorf("the ABC analysis: got %v, want the bracket's consumption 102.38, its goods issue's alone", l)
	}
}

// TestReturnedSerialIssuedAgain (S2b4 with S2g2): a serial number a
// customer returned into stock is in stock again and is issued again by
// the next delivery, which takes it out of stock.
func TestReturnedSerialIssuedAgain(t *testing.T) {
	e := setupTracked(t)
	first := e.order(t, false, e.ofMaterial(e.gauge, "1 EA"))
	id, tag := e.picked(t, first, "1 1 EA")
	d, _ := e.Must(200, "POST", deliveries+"/"+id+":postGoodsIssue", issueBody(t, part("1 1 EA", "", "G1")), tag)
	ret, _ := e.returning(t, e.posted(t, first), "1 1 EA")
	e.Must(201, "POST", returnsOrders+"/"+ret+"/receipts", receipt(t, d["goods_issue_date"].(string),
		received("1 1 EA", map[string]any{"storage_location_id": e.s1, "serial_numbers": []string{"G1"}})), "")
	if got := e.inStock(t, e.gauge); got != "G1 G2 G3" {
		t.Fatalf("the gauges in stock after the return: got %s, want G1 G2 G3", got)
	}
	second := e.order(t, false, e.ofMaterial(e.gauge, "1 EA"))
	id, tag = e.picked(t, second, "1 1 EA")
	e.Must(200, "POST", deliveries+"/"+id+":postGoodsIssue", issueBody(t, part("1 1 EA", "", "G1")), tag)
	if got := e.inStock(t, e.gauge); got != "G2 G3" {
		t.Errorf("the gauges in stock after G1 is issued again: got %s, want G2 G3", got)
	}
}

// TestPlanningRunAfterReturns (batch 99S integration: period lot sizes,
// which read the demand by day from sales' PlantRequirementsDue, beside
// batch 98S's returns): after 10 EA of the order's 100 are received and 4
// of them returned to the supplier (122), and 50 EA delivered and 20 of
// them returned by the customer into stock (653), a planning run of P1
// counts the stock the returns leave, 176 EA, the order's 94 EA open
// again (a 122 leaves the item to be received again, ADR-0082 As built
// S1e2) and, as demand, only the confirmed order still to be delivered:
// a customer's return does not reopen the order it was delivered on.
func TestPlanningRunAfterReturns(t *testing.T) {
	e := setupReturns(t)
	e.goodsMovement(t, "", "10")
	e.goodsMovement(t, "122", "4")
	order := e.order(t, false, e.ofMaterial(e.bracket, "50 EA"))
	d, _ := e.shipped(t, order, "1 50 EA")
	back, _ := e.returning(t, e.posted(t, order), "1 20 EA")
	e.Must(201, "POST", returnsOrders+"/"+back+"/receipts", receipt(t, d["goods_issue_date"].(string), received("1 20 EA", at(e.s1))), "")
	e.confirmedAt(t, e.p1, e.ofMaterial(e.bracket, "30 EA"))
	if got, want := e.planned(t, mrp.Weekly), "176 94 30 0 -"; got != want {
		t.Errorf("the run's stock, receipts, demand, shortage and receipts due late: got %s, want %s", got, want)
	}
}

// planned plans the bracket at P1 by a reorder point of 0 with the lot
// sizing procedure, plans a run of P1 and gives the bracket's line as
// "stock receipts demand shortage receipts-due-late" ("-" for none).
func (e returnsEnv) planned(t *testing.T, procedure string) string {
	t.Helper()
	m := app.MRP(app.Config{})
	var run uuid.UUID
	e.committed(t, func(ctx context.Context) error {
		_, err := m.CreatePlan(ctx, mrp.PlanInput{PlantID: e.p1, MaterialID: uuid.MustParse(e.bracket), AccountID: e.Account(t, "2000", "150000"),
			MRPType: mrp.ReorderPoint, ReorderPoint: "0", Lots: mrp.LotSizing{Procedure: procedure}})
		return err
	})
	e.committed(t, func(ctx context.Context) error {
		_, err := m.StartRun(ctx, e.p1)
		return err
	})
	pgtest.Scan(t, `SELECT id FROM mrp.run WHERE tenant_id = $1 AND plant_id = $2`, []any{e.Tenant.ID, e.p1}, &run)
	e.committed(t, func(ctx context.Context) error { return m.PlanRun(ctx, run) })
	var got string
	pgtest.Scan(t, `SELECT concat_ws(' ', trim_scale(stock), trim_scale(receipts), trim_scale(demand), trim_scale(shortage), coalesce(trim_scale(receipts_late)::text, '-'))
		FROM mrp.run_line WHERE tenant_id = $1 AND run_id = $2 AND material_id = $3`, []any{e.Tenant.ID, run, e.bracket}, &got)
	return got
}

// TestPlanningRunAfterPartialGoodsIssue (batch 101S integration: dated
// receipts, ADR-0084 As built, beside batch 100S's partial goods issues,
// ADR-0083 As built S2b5): an order of 250 EA asked for in 14 days, 60
// of it issued in part from a delivery of 100, demands on that day the
// 190 still open, against the 140 EA the issue leaves in stock. The
// purchase order's 100 EA due a week before that day cover the 50 short;
// due a week after it, they cover none of it: the run is 50 short and
// reports the 100 as due late.
func TestPlanningRunAfterPartialGoodsIssue(t *testing.T) {
	today := time.Now().UTC()
	for name, c := range map[string]struct {
		days int
		want string
	}{
		"a receipt due before the requirement": {7, "140 100 190 0 -"},
		"a receipt due after the requirement":  {21, "140 100 190 50 100"},
	} {
		t.Run(name, func(t *testing.T) {
			due := today.AddDate(0, 0, c.days).Format(time.DateOnly)
			e := setupReturnsDue(t, &due)
			order := e.askedFor(t, today.AddDate(0, 0, 14).Format(time.DateOnly), e.ofMaterial(e.bracket, "250 EA")).String()
			e.Must(200, "POST", "/v1/sales-orders/"+order+":confirm", "", `"1"`)
			d, tag := e.Must(201, "POST", deliveries, e.create(order, "1 100 EA"), "")
			id := d["id"].(string)
			_, tag = e.Must(200, "POST", deliveries+"/"+id+":pick", pick("1 100 EA"), tag)
			e.partly(t, id, tag, part("1 60 EA", ""))
			if got := e.planned(t, mrp.LotForLot); got != c.want {
				t.Errorf("the run's stock, receipts, demand, shortage and receipts due late: got %s, want %s", got, c.want)
			}
		})
	}
}
