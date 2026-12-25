package sales_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/sales"
)

// asking stands in for the credit context: it answers a check from the
// sales context's own published read of the customer's open orders
// against a limit the test sets, and keeps what it was asked, "amount on
// exposure" in minor units.
type asking struct {
	h     *sales.Endpoints
	limit *money.Minor
	asked *[]string
}

func (a asking) Check(ctx context.Context, legalEntity, customer uuid.UUID, amount money.Minor) (sales.CreditCheck, error) {
	_, exposure, err := a.h.OpenOrders(ctx, legalEntity, customer)
	if err != nil {
		return sales.CreditCheck{}, err
	}
	*a.asked = append(*a.asked, fmt.Sprintf("%d on %d", amount, exposure))
	return sales.CreditCheck{HasLimit: true, Limit: *a.limit, Exposure: exposure, Within: exposure+amount <= *a.limit}, nil
}

// pricingDates is the credit check under a clock the test moves, with a
// customer's limit it sets, over output tax code A1 at 19% until 14 March
// 2026, 16% from 15 March and 25% from 22 March, code AG with a rate until
// 14 March only, BRACKET-M8 at 10.00 until it is 12.00 from 15 March and
// CLIP at 100.00 until it is 102.00 from then.
type pricingDates struct {
	env
	h     *sales.Endpoints
	limit money.Minor
	asked []string
}

func setupPricingDates(t *testing.T, limit money.Minor) *pricingDates {
	t.Helper()
	e := setupWith(t, func(doc *config.Config) {
		outputCodes(doc)
		doc.Pricing.ConditionTypes = conditionTypes
		doc.Pricing.Procedure = append(doc.Pricing.Procedure, config.ProcedureStep{ConditionType: "PR00"})
		de := doc.Company("2000")
		for i := range de.TaxCodes {
			if de.TaxCodes[i].Code == "A1" {
				gone := de.TaxCodes[i]
				gone.Code, gone.Description = "AG", "Output tax until 14 March"
				gone.Components = slices.Clone(gone.Components)
				gone.Components[0].Rates = []config.TaxRate{{RatePercent: "19", ValidFrom: "2026-01-01", ValidTo: "2026-03-14"}}
				de.TaxCodes[i].Components[0].Rates = []config.TaxRate{{RatePercent: "19", ValidFrom: "2026-01-01", ValidTo: "2026-03-14"},
					{RatePercent: "16", ValidFrom: "2026-03-15", ValidTo: "2026-03-21"}, {RatePercent: "25", ValidFrom: "2026-03-22"}}
				de.TaxCodes = append(de.TaxCodes, gone)
				break
			}
		}
	})
	e.priced(t, rec{amount: "10.00"})
	e.priced(t, rec{amount: "12.00", from: "2026-03-15"})
	e.priced(t, rec{key: "CLIP", amount: "100.00"})
	e.priced(t, rec{key: "CLIP", amount: "102.00", from: "2026-03-15"})
	p := &pricingDates{env: e, h: endpoints(t, instant(t, "2026-03-10T15:00:00Z")), limit: limit}
	p.h.Credit = asking{h: p.h, limit: &p.limit, asked: &p.asked}
	return p
}

// on moves the clock to noon in Toronto on the day.
func (p *pricingDates) on(t *testing.T, day string) {
	t.Helper()
	now := instant(t, day+"T16:00:00Z")
	p.h.Now = func() time.Time { return now }
}

// do runs fn in a request of its own, committed, which must succeed, and
// returns the order it gives.
func (p *pricingDates) do(t *testing.T, fn func(ctx context.Context) (sales.Order, error)) sales.Order {
	t.Helper()
	var o sales.Order
	if err := apitest.Committed(t, p.Tenant, p.Tenant.Human, func(ctx context.Context) (err error) { o, err = fn(ctx); return err }); err != nil {
		t.Fatal(err)
	}
	return o
}

// confirmed makes an order of the items on 10 March 2026 and confirms it
// on the day given.
func (p *pricingDates) confirmed(t *testing.T, day string, items ...sales.ItemInput) sales.Order {
	t.Helper()
	p.on(t, "2026-03-10")
	o := p.do(t, func(ctx context.Context) (sales.Order, error) {
		return p.h.MakeOrder(ctx, sales.OrderInput{LegalEntityID: &p.DE, CustomerID: &p.customer, Currency: ptr("EUR"), Items: items})
	})
	p.on(t, day)
	return p.do(t, func(ctx context.Context) (sales.Order, error) { return p.h.ConfirmOrder(ctx, o.ID, unchecked) })
}

// changed changes the order on the day given.
func (p *pricingDates) changed(t *testing.T, day string, o sales.Order, in sales.OrderChangeInput) sales.Order {
	t.Helper()
	p.on(t, day)
	return p.do(t, func(ctx context.Context) (sales.Order, error) { return p.h.ChangeOrder(ctx, o.ID, unchecked, in) })
}

// state words the order's credit: its block, its pricing date, the
// customer's open orders and the last check asked of credit ("" when the
// step asked none), which the step takes off the list.
func (p *pricingDates) state(t *testing.T, o sales.Order) string {
	t.Helper()
	var open money.Minor
	if err := p.inRequest(t, func(ctx context.Context) (err error) {
		_, open, err = p.h.OpenOrders(ctx, p.DE, p.customer)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	asked := strings.Join(p.asked, ", ")
	p.asked = nil
	return fmt.Sprintf("%s (%s), open %d, asked %q", o.CreditBlock, day(o.PricingDate), open, asked)
}

// changeCheck is the credit check in the audit record of the order's one
// change, nil when it holds none.
func (p *pricingDates) changeCheck(t *testing.T, o sales.Order) *string {
	t.Helper()
	var check *string
	pgtest.Scan(t, `SELECT (detail -> 'credit_check')::text FROM audit.audit_event WHERE tenant_id = $1 AND object_id = $2
		AND action = 'sales.sales_order.change'`, []any{p.Tenant.ID, o.ID}, &check)
	return check
}

// unchecked is an If-Match that accepts any version.
func unchecked(int32) error { return nil }

// entered is an item at an entered price of 100.00 an hour with the tax
// code.
func (p *pricingDates) entered(code string) sales.ItemInput {
	return sales.ItemInput{Description: "Fitting", Quantity: "1", Unit: "H", UnitPrice: &sales.Amount{Value: "100.00", Currency: "EUR"},
		AccountID: p.revenue, TaxCode: &code}
}

// TestCreditValueOnThePricingDate: the tax in an order's value for its
// customer's credit is the one its tax codes give on the order's pricing
// date, else its date, whatever day the check runs (product owner
// 2026-12-25; ADR-0066 As built T77g): at its confirmation, in the
// exposure, at a change, at a repricing, which moves the day and values
// the order again though its net value stays, and at a payment's check of
// the order blocked.
func TestCreditValueOnThePricingDate(t *testing.T) {
	p := setupPricingDates(t, 27000)
	bracket := sales.ItemInput{ItemKey: ptr("BRACKET-M8"), Description: "Bracket", Quantity: "2", Unit: "EA", AccountID: p.revenue, TaxCode: ptr("A1")}
	// Net 120.00 on 10 March, confirmed on the 20th, when A1 is at 16%.
	o := p.confirmed(t, "2026-03-20", bracket, p.entered("A1"))
	steps := []struct {
		name string
		day  string
		in   sales.OrderChangeInput
		want string
	}{
		{"the confirmation ten days later takes the order date's 19%", "", sales.OrderChangeInput{},
			`none (), open 14280, asked "14280 on 0"`},
		{"a repricing takes the 20th's price and its 16%", "2026-03-20", sales.OrderChangeInput{Reprice: true},
			`none (2026-03-20), open 14384, asked "104 on 14280"`},
		{"a change on the 25th, at 25% that day, takes the pricing date's 16%", "2026-03-25",
			sales.OrderChangeInput{Items: []sales.ItemChangeInput{{ItemNo: 2, Quantity: ptr("2"), Unit: ptr("H")}}},
			`none (2026-03-20), open 25984, asked "11600 on 14384"`},
		{"a repricing that moves no price values the tax at the new day's 25% and blocks the order", "2026-03-25", sales.OrderChangeInput{Reprice: true},
			`blocked (2026-03-25), open 0, asked "2016 on 25984"`},
	}
	for _, s := range steps {
		t.Run(s.name, func(t *testing.T) {
			if s.day != "" {
				o = p.changed(t, s.day, o, s.in)
			}
			if got := p.state(t, o); got != s.want {
				t.Errorf("got %s, want %s", got, s.want)
			}
		})
	}
	t.Run("the block records the value at the pricing date's rate", func(t *testing.T) {
		var gross, local money.Minor
		pgtest.Scan(t, `SELECT credit_block_gross, credit_block_gross_local FROM sales.sales_order WHERE id = $1`, []any{o.ID}, &gross, &local)
		if gross != 28000 || local != 28000 {
			t.Errorf("got %d and %d, want 28000 twice: 224.00 and 25%%", gross, local)
		}
	})
	t.Run("a payment's check on a later day asks the same value and lifts the block within the limit", func(t *testing.T) {
		p.on(t, "2026-04-02")
		var log pgtest.SyncBuffer
		c := &sales.CreditReleases{Endpoints: p.h, Pool: pgtest.Pool(t), AppRole: "erp_app", Log: releases(t, &log).Log}
		handled(t, c, p.paid(t, "IP-1", p.customer))
		if got, want := p.blocks(t, o.ID.String())+" "+strings.Join(p.asked, ", "), "blocked/5 28000 on 0"; got != want {
			t.Errorf("over the limit: got %s, want %s", got, want)
		}
		p.asked, p.limit = nil, 28000
		handled(t, c, p.paid(t, "IP-2", p.customer))
		if got, want := p.blocks(t, o.ID.String())+" "+strings.Join(p.asked, ", "), "none/6 28000 on 0"; got != want {
			t.Errorf("within the limit: got %s, want %s", got, want)
		}
	})
}

// TestRepricingRevaluesCredit: a repricing that moves an order's pricing
// date and none of its prices values its tax again (T77g): a value that
// falls asks credit nothing and frees the room; a blocked order that now
// fits is lifted; a tax code without a rate on the new day refuses the
// repricing of a confirmed order rather than leave it without a value.
func TestRepricingRevaluesCredit(t *testing.T) {
	reprice := sales.OrderChangeInput{Reprice: true}
	t.Run("a value that falls takes no check", func(t *testing.T) {
		p := setupPricingDates(t, 20000)
		o := p.confirmed(t, "2026-03-10", p.entered("A1"))
		if got, want := p.state(t, o), `none (), open 11900, asked "11900 on 0"`; got != want {
			t.Fatalf("confirmed: got %s, want %s", got, want)
		}
		o = p.changed(t, "2026-03-20", o, reprice)
		if got, want := p.state(t, o), `none (2026-03-20), open 11600, asked ""`; got != want {
			t.Errorf("repriced: got %s, want %s", got, want)
		}
		if check := p.changeCheck(t, o); check != nil {
			t.Errorf("the change's audit record: got the credit check %s, want none", *check)
		}
	})
	t.Run("the delivery check of the repriced order", func(t *testing.T) {
		p := setupPricingDates(t, 20000)
		o := p.changed(t, "2026-03-20", p.confirmed(t, "2026-03-10", p.entered("A1")), reprice)
		p.asked = nil
		p.on(t, "2026-03-25")
		if err := apitest.Committed(t, p.Tenant, p.Tenant.Human, func(ctx context.Context) error {
			_, err := p.h.Ship(ctx, sales.ShipInput{OrderID: o.ID, DeliveryID: uuid.New(), DeliveryNumber: "OD9", PlantID: uuid.New(), Open: []int32{1}})
			return err
		}); err != nil {
			t.Fatal(err)
		}
		var amount, exposure string
		pgtest.Scan(t, `SELECT detail->'credit_check'->'amount'->>'amount', detail->'credit_check'->'exposure'->>'amount' FROM audit.audit_event
			WHERE tenant_id = $1 AND object_id = $2 AND detail ? 'credit_check' ORDER BY seq DESC LIMIT 1`, []any{p.Tenant.ID, o.ID}, &amount, &exposure)
		if got, want := amount+" on "+exposure+", asked "+strings.Join(p.asked, ", "), "116.00 on 0.00, asked 0 on 11600"; got != want {
			t.Errorf("got %s, want %s: the order at the pricing date's 16%% on a day at 25%%", got, want)
		}
	})
	t.Run("a net value that rises under a lower rate takes no check", func(t *testing.T) {
		p := setupPricingDates(t, 20000)
		clip := sales.ItemInput{ItemKey: ptr("CLIP"), Description: "Clip", Quantity: "1", Unit: "EA", AccountID: p.revenue, TaxCode: ptr("A1")}
		o := p.changed(t, "2026-03-20", p.confirmed(t, "2026-03-10", clip), reprice)
		// 100.00 at 19% is 119.00; 102.00 at 16% is 118.32.
		if got, want := fmt.Sprintf("net %d, ", o.Net)+p.state(t, o), `net 10200, none (2026-03-20), open 11832, asked "11900 on 0"`; got != want {
			t.Errorf("got %s, want %s", got, want)
		}
		if check := p.changeCheck(t, o); check != nil {
			t.Errorf("the change's audit record: got the credit check %s, want none", *check)
		}
	})
	for _, c := range []struct {
		name  string
		limit money.Minor
		want  string
	}{
		{"a released order whose tax rises within the limit stays released", 12500, `released (2026-03-25), open 12500, asked "900 on 11600"`},
		{"a released order whose tax rises over the limit is blocked again", 12499, `blocked (2026-03-25), open 0, asked "900 on 11600"`},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := setupPricingDates(t, 11000)
			o := p.confirmed(t, "2026-03-10", p.entered("A1"))
			o = p.do(t, func(ctx context.Context) (sales.Order, error) { return p.h.ReleaseCreditBlock(ctx, o.ID, unchecked) })
			o = p.changed(t, "2026-03-20", o, reprice)
			if got, want := p.state(t, o), `released (2026-03-20), open 11600, asked "11900 on 0"`; got != want {
				t.Fatalf("released and repriced at 16%%: got %s, want %s", got, want)
			}
			p.limit = c.limit
			o = p.changed(t, "2026-03-25", o, reprice)
			if got := p.state(t, o); got != c.want {
				t.Errorf("repriced at 25%%: got %s, want %s", got, c.want)
			}
		})
	}
	t.Run("a blocked order that now fits is lifted", func(t *testing.T) {
		p := setupPricingDates(t, 11700)
		o := p.confirmed(t, "2026-03-10", p.entered("A1"))
		if got, want := p.state(t, o), `blocked (), open 0, asked "11900 on 0"`; got != want {
			t.Fatalf("confirmed: got %s, want %s", got, want)
		}
		o = p.changed(t, "2026-03-20", o, reprice)
		if got, want := p.state(t, o), `none (2026-03-20), open 11600, asked "11600 on 0"`; got != want {
			t.Errorf("repriced: got %s, want %s", got, want)
		}
	})
	t.Run("a tax code without a rate on the new day", func(t *testing.T) {
		p := setupPricingDates(t, 20000)
		o := p.confirmed(t, "2026-03-10", p.entered("AG"))
		p.on(t, "2026-03-20")
		err := p.inRequest(t, func(ctx context.Context) error {
			_, err := p.h.ChangeOrder(ctx, o.ID, unchecked, reprice)
			return err
		})
		refusal(t, err, 422, "sales.unknown_tax_code")
		if err == nil || !strings.Contains(err.Error(), "on the order's pricing date 2026-03-20") {
			t.Errorf("got %v, want the refusal to name the pricing date 2026-03-20", err)
		}
		if got, want := p.state(t, o), `none (), open 11900, asked "11900 on 0"`; got != want {
			t.Errorf("the order after the refusal: got %s, want %s", got, want)
		}
	})
}

// codesFrom knows no tax code before a day: a configuration changed since
// the order was made.
type codesFrom struct {
	sales.Accounts
	from time.Time
}

func (c codesFrom) TaxCode(ctx context.Context, le uuid.UUID, code string, date time.Time) (ledger.TaxCode, bool, error) {
	if date.Before(c.from) {
		return ledger.TaxCode{}, false, nil
	}
	return c.Accounts.TaxCode(ctx, le, code, date)
}

// TestRepricingAnOrderNotValuedBefore: a repricing of a confirmed order
// whose tax code has since lost its rate on the former pricing date is
// refused naming that day: the increase is not guessed.
func TestRepricingAnOrderNotValuedBefore(t *testing.T) {
	p := setupPricingDates(t, 20000)
	o := p.confirmed(t, "2026-03-10", p.entered("A1"))
	p.h.Accounts = codesFrom{Accounts: p.h.Accounts, from: instant(t, "2026-03-15T00:00:00Z")}
	p.on(t, "2026-03-20")
	err := p.inRequest(t, func(ctx context.Context) error {
		_, err := p.h.ChangeOrder(ctx, o.ID, unchecked, sales.OrderChangeInput{Reprice: true})
		return err
	})
	refusal(t, err, 422, "sales.unknown_tax_code")
	if err == nil || !strings.Contains(err.Error(), "on the order's pricing date 2026-03-10") {
		t.Errorf("got %v, want the refusal to name the former pricing date 2026-03-10", err)
	}
}

// TestRepricingABilledOrder: the increase a repricing checks is that of
// what is open of the order, its part of the exposure: the tax of a billed
// item, the customer's open item, moves with the day too and is no part of
// it, whether the whole order's value falls or rises (review round 1).
func TestRepricingABilledOrder(t *testing.T) {
	p := setupPricingDates(t, 200000)
	fitting := p.entered("A1")
	fitting.UnitPrice = &sales.Amount{Value: "1000.00", Currency: "EUR"}
	o := p.confirmed(t, "2026-03-10", fitting,
		sales.ItemInput{ItemKey: ptr("BRACKET-M8"), Description: "Bracket", Quantity: "2", Unit: "EA", AccountID: p.revenue, TaxCode: ptr("A1")})
	id := o.ID.String()
	p.Must(201, "POST", deliveries(id), delivered(o.OrderDate.Format(time.DateOnly), "1 1 H"), "")
	doc, _ := p.Must(201, "POST", billings, bill(id, ""), "")
	p.Must(200, "POST", posting(doc["id"].(string)), "", `"1"`)
	if got, want := p.state(t, o), `none (), open 2380, asked "121380 on 0"`; got != want {
		t.Fatalf("item 1 billed: got %s, want %s, the bracket's 20.00 at 19%% open", got, want)
	}
	steps := []struct {
		name  string
		day   string
		limit money.Minor
		want  string
	}{
		// The whole order falls, 1,213.80 to 1,187.84; its open part rises, 23.80 to 27.84.
		{"the open part's increase is checked though the whole value falls", "2026-03-20", 200000, `none (2026-03-20), open 2784, asked "404 on 2380"`},
		// The whole order rises by 92.16; its open part by 2.16, to 30.00.
		{"the open part's increase alone takes room", "2026-03-25", 3000, `none (2026-03-25), open 3000, asked "216 on 2784"`},
	}
	for _, s := range steps {
		t.Run(s.name, func(t *testing.T) {
			p.limit = s.limit
			o = p.changed(t, s.day, o, sales.OrderChangeInput{Reprice: true})
			if got := p.state(t, o); got != s.want {
				t.Errorf("got %s, want %s", got, s.want)
			}
		})
	}
}

// ratedOn answers every conversion at 0.80 and keeps the days asked.
type ratedOn struct {
	rates
	days *[]string
}

func (r ratedOn) Conversion(ctx context.Context, from, to string, date time.Time) (ledger.Conversion, error) {
	*r.days = append(*r.days, date.Format(time.DateOnly))
	return r.rates.Conversion(ctx, from, to, date)
}

// TestRepricedOrderRateDate: a repriced order in another currency takes
// its tax on its pricing date and its rate into the company's currency on
// its own date still (ADR-0066 As built T77b and T77g).
func TestRepricedOrderRateDate(t *testing.T) {
	p := setupPricingDates(t, 20000)
	var days []string
	p.h.Rates = ratedOn{rates: "0.8", days: &days}
	dollars := p.entered("A1")
	dollars.UnitPrice = &sales.Amount{Value: "100.00", Currency: "USD"}
	p.on(t, "2026-03-10")
	o := p.do(t, func(ctx context.Context) (sales.Order, error) {
		return p.h.MakeOrder(ctx, sales.OrderInput{LegalEntityID: &p.DE, CustomerID: &p.customer, Currency: ptr("USD"), Items: []sales.ItemInput{dollars}})
	})
	o = p.do(t, func(ctx context.Context) (sales.Order, error) { return p.h.ConfirmOrder(ctx, o.ID, unchecked) })
	o = p.changed(t, "2026-03-20", o, sales.OrderChangeInput{Reprice: true})
	// 116.00 USD at 16% is 92.80 EUR at 0.80.
	if got, want := p.state(t, o), `none (2026-03-20), open 9280, asked "9520 on 0"`; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
	if len(days) == 0 || slices.ContainsFunc(days, func(d string) bool { return d != "2026-03-10" }) {
		t.Errorf("the days rates were read on: got %v, want the order's date 2026-03-10 each time", days)
	}
}
