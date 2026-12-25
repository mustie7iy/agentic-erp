package sales_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/sales"
)

// askingParty stands in for the credit context as asking does, and keeps
// whose credit it was asked for: "party amount on exposure", the party as
// names calls it.
type askingParty struct {
	h     *sales.Endpoints
	limit *money.Minor
	names map[uuid.UUID]string
	asked *[]string
}

func (a askingParty) Check(ctx context.Context, legalEntity, customer uuid.UUID, amount money.Minor) (sales.CreditCheck, error) {
	_, exposure, err := a.h.OpenOrders(ctx, legalEntity, customer)
	if err != nil {
		return sales.CreditCheck{}, err
	}
	*a.asked = append(*a.asked, fmt.Sprintf("%s %d on %d", a.names[customer], amount, exposure))
	return sales.CreditCheck{HasLimit: true, Limit: *a.limit, Exposure: exposure, Within: exposure+amount <= *a.limit}, nil
}

// payerDates is pricingDates with a customer whose sales data in company
// 2000 name another payer, Northwind Holdings (V251), and a credit
// stand-in that keeps which of the two it was asked for.
type payerDates struct {
	*pricingDates
	payer uuid.UUID
}

func setupPayerDates(t *testing.T, limit money.Minor) payerDates {
	t.Helper()
	p := payerDates{pricingDates: setupPricingDates(t, limit)}
	p.payer = p.partner(t, "BP70000013", "Northwind Holdings", "active", "customer")
	p.companyData(t, p.payer, p.DE, "NT30")
	p.Must(201, "POST", "/v1/customer-sales-data", p.withFunctions(p.customer, party("payer", p.payer, false)), "")
	p.h.Credit = askingParty{h: p.h, limit: &p.limit, names: map[uuid.UUID]string{p.payer: "payer", p.customer: "customer"}, asked: &p.asked}
	return p
}

// state words the order's credit: its block, its pricing date, the open
// orders of the payer and of the ordering customer and what the step
// asked of credit, which it takes off the list.
func (p payerDates) state(t *testing.T, o sales.Order) string {
	t.Helper()
	var open [2]money.Minor
	for i, party := range []uuid.UUID{p.payer, p.customer} {
		if err := p.inRequest(t, func(ctx context.Context) (err error) {
			_, open[i], err = p.h.OpenOrders(ctx, p.DE, party)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	asked := strings.Join(p.asked, ", ")
	p.asked = nil
	return fmt.Sprintf("%s (%s), payer's open %d, customer's open %d, asked %q", o.CreditBlock, day(o.PricingDate), open[0], open[1], asked)
}

// TestPayersCreditOnThePricingDate (T77g with V251 billing; batch 148's
// cross check): an order whose payer is another party than its customer
// is valued with its tax on its pricing date, whatever day the check
// runs, and that value is asked of the payer's credit and counts in the
// payer's open orders, never the ordering customer's.
func TestPayersCreditOnThePricingDate(t *testing.T) {
	p := setupPayerDates(t, 20000)
	// Net 100.00 on 10 March, confirmed on the 20th, when A1 is at 16%.
	o := p.confirmed(t, "2026-03-20", p.entered("A1"))
	if o.Parties.Payer != p.payer {
		t.Fatalf("the order's payer: got %s, want Northwind Holdings %s", o.Parties.Payer, p.payer)
	}
	reprice := sales.OrderChangeInput{Reprice: true}
	steps := []struct {
		name  string
		day   string
		limit money.Minor
		want  string
	}{
		{"the confirmation ten days later asks the payer at the order date's 19%", "", 20000,
			`none (), payer's open 11900, customer's open 0, asked "payer 11900 on 0"`},
		{"a repricing at the 20th's 16% frees the payer's room and asks nothing", "2026-03-20", 20000,
			`none (2026-03-20), payer's open 11600, customer's open 0, asked ""`},
		{"a repricing at the 25th's 25% over the payer's limit blocks the order", "2026-03-25", 12499,
			`blocked (2026-03-25), payer's open 0, customer's open 0, asked "payer 900 on 11600"`},
	}
	for _, s := range steps {
		t.Run(s.name, func(t *testing.T) {
			p.limit = s.limit
			if s.day != "" {
				o = p.changed(t, s.day, o, reprice)
			}
			if got := p.state(t, o); got != s.want {
				t.Errorf("got %s, want %s", got, s.want)
			}
		})
	}
	t.Run("the block records the value at the pricing date's rate", func(t *testing.T) {
		var gross money.Minor
		pgtest.Scan(t, `SELECT credit_block_gross_local FROM sales.sales_order WHERE id = $1`, []any{o.ID}, &gross)
		if gross != 12500 {
			t.Errorf("got %d, want 12500: 100.00 and 25%%", gross)
		}
	})
}

// TestRedatingARepricedPayersOrder (T77g with V253 and V251 billing;
// batch 148's cross check): a change of an item's requested delivery date
// alone prices nothing, so on a repriced order with another payer it
// leaves the pricing date and the value with its tax as they were and
// asks credit nothing, though the day's rate is another; a change of the
// quantity with the date is valued at the pricing date's rate and asked
// of the payer, and a repricing after it moves the day for the whole
// order.
func TestRedatingARepricedPayersOrder(t *testing.T) {
	p := setupPayerDates(t, 30000)
	o := p.changed(t, "2026-03-20", p.confirmed(t, "2026-03-10", p.entered("A1")), sales.OrderChangeInput{Reprice: true})
	if got, want := p.state(t, o), `none (2026-03-20), payer's open 11600, customer's open 0, asked "payer 11900 on 0"`; got != want {
		t.Fatalf("confirmed and repriced: got %s, want %s", got, want)
	}
	april := instant(t, "2026-04-10T00:00:00Z")
	may := instant(t, "2026-05-11T00:00:00Z")
	steps := []struct {
		name  string
		limit money.Minor
		in    sales.OrderChangeInput
		want  string
	}{
		{"the item's date alone, on a day at 25%", 30000,
			sales.OrderChangeInput{Items: []sales.ItemChangeInput{{ItemNo: 1, DateSet: true, Date: &april}}},
			`none (2026-03-20), payer's open 11600, customer's open 0, asked ""`},
		{"the quantity with the date takes the pricing date's 16%", 30000,
			sales.OrderChangeInput{Items: []sales.ItemChangeInput{{ItemNo: 1, Quantity: ptr("2"), Unit: ptr("H"), DateSet: true, Date: &may}}},
			`none (2026-03-20), payer's open 23200, customer's open 0, asked "payer 11600 on 11600"`},
		{"a repricing then takes the 25th's 25% and blocks the order over the payer's limit", 24999, sales.OrderChangeInput{Reprice: true},
			`blocked (2026-03-25), payer's open 0, customer's open 0, asked "payer 1800 on 23200"`},
	}
	for _, s := range steps {
		t.Run(s.name, func(t *testing.T) {
			p.limit = s.limit
			o = p.changed(t, "2026-03-25", o, s.in)
			if got := p.state(t, o); got != s.want {
				t.Errorf("got %s, want %s", got, s.want)
			}
		})
	}
}
