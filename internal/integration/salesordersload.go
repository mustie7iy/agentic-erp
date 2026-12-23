package integration

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/sap"
)

// orderBatch is the most open sales orders one run takes over (product
// owner 2026-12-21, V258): the rest wait for the next run of the
// extract, which takes over only what no run took over before.
var orderBatch = 5000

// salesOrders checks the open sales orders (V258) after the plants,
// materials and customers, which they name.
func (q *qualityCheck) salesOrders() {
	plants, _ := plantsOf(q.e)
	_, issues := ordersOf(q.e, q.t, plants, q.plannedMaterials(), q.plannedCustomers())
	q.out = append(q.out, issues...)
}

// salesOrders takes over the open sales orders the plan takes over
// (ordersOf) that no run took over before (VBAK/<VBELN>), last, once the
// customers, materials and stock they name are there: each order in one
// step, kept by its SAP number, at most orderBatch of them by SAP number,
// the rest counted as remaining with a warning. A refused order is a
// refusal of the load naming it; the others are taken over, and the
// credit exposure of their customers is read again after them
// (orderExposures).
func (l *loader) salesOrders(ctx context.Context) error {
	plants, _ := plantsOf(l.ext)               // the quality gate reported
	mats, _ := materialsOf(l.ext, l.t, plants) // what each of these
	planned, _ := ordersOf(l.ext, l.t, plants, mats, l.customerPlan)
	var todo []sapOrder
	for _, o := range planned {
		if _, ok := l.refs["VBAK/"+o.vbeln]; !ok {
			todo = append(todo, o)
		}
	}
	if len(todo) == 0 {
		return nil
	}
	if len(todo) > orderBatch {
		l.ordersRemaining, l.waiting = len(todo)-orderBatch, map[string]int{}
		for _, o := range todo[orderBatch:] {
			l.waiting[o.company]++
		}
		l.issues = append(l.issues, Issue{Severity: SevWarning, Table: "VBAK", Key: todo[orderBatch].vbeln, Message: fmt.Sprintf(
			"%d open sales orders, from this one on, wait for the next run: a run takes at most %d over; run the extract again to take them over",
			l.ordersRemaining, orderBatch)})
		todo = todo[:orderBatch]
	}
	numbers, err := l.orderedMaterials(ctx, todo)
	if err != nil {
		return err
	}
	var taken []sapOrder
	for _, o := range todo {
		in := l.migratedOrder(o, numbers)
		done, err := l.step(ctx, "VBAK", o.vbeln, func() error {
			id, err := l.e.SalesOrders.TakeOver(ctx, in)
			if err != nil {
				return err
			}
			return l.addRef(ctx, "sales.sales_order", id, "VBAK", o.vbeln)
		})
		if err != nil {
			return err
		}
		if done {
			l.counts.SalesOrders++
			taken = append(taken, o)
		}
	}
	return l.orderExposures(ctx, taken)
}

// orderExposures reads again, after the orders taken over, the credit
// exposure of each of their customers in the order's company (product
// owner 2026-12-21): the orders were confirmed without a credit check, so
// a customer over its limit after them is a warning for a person to
// decide on, by company code and customer number.
func (l *loader) orderExposures(ctx context.Context, taken []sapOrder) error {
	seen := map[string]bool{}
	for _, o := range slices.SortedFunc(slices.Values(taken), func(a, b sapOrder) int {
		return cmp.Or(cmp.Compare(a.company, b.company), cmp.Compare(a.kunnr, b.kunnr))
	}) {
		if seen[o.company+"/"+o.kunnr] {
			continue
		}
		seen[o.company+"/"+o.kunnr] = true
		if err := l.orderExposure(ctx, o); err != nil {
			return err
		}
	}
	return nil
}

// orderExposure reads the exposure of the order's customer in its
// company in a savepoint: one credit cannot compute (an order in a
// currency without an average rate to the company's on its date, an
// amount out of range) is a warning naming why, the orders staying
// taken over; any other error stops the load.
func (l *loader) orderExposure(ctx context.Context, o sapOrder) error {
	le, customer := l.t.entities[o.company], l.refs["KNA1/"+o.kunnr]
	if _, err := l.tx.Exec(ctx, `SAVEPOINT exposure`); err != nil {
		return fmt.Errorf("integration: open the savepoint for customer %s's exposure: %w", o.kunnr, err)
	}
	x, err := l.e.Credit.Exposure(ctx, le.ID, customer)
	if err != nil {
		p := problem.From(err)
		if p.Status >= 500 {
			return fmt.Errorf("integration: credit exposure of customer %s in company %s after its orders: %w", o.kunnr, o.company, err)
		}
		if _, err := l.tx.Exec(ctx, `ROLLBACK TO SAVEPOINT exposure`); err != nil {
			return fmt.Errorf("integration: roll back customer %s's exposure: %w", o.kunnr, err)
		}
		l.issues = append(l.issues, Issue{Severity: SevWarning, Table: "KNA1", Key: o.kunnr, Message: fmt.Sprintf(
			"the customer's credit exposure in company %s could not be read again after its open sales orders were taken over (%s): "+
				"check it on the platform before its orders are delivered", o.company, refusal(p))})
		return nil
	}
	if _, err := l.tx.Exec(ctx, `RELEASE SAVEPOINT exposure`); err != nil {
		return fmt.Errorf("integration: release the savepoint for customer %s's exposure: %w", o.kunnr, err)
	}
	l.exposures = append(l.exposures, l.exposureOf(o, le.ID, customer, le.LocalCurrency, x))
	return nil
}

// exposureOf is a customer's exposure as the report shows it, with a
// warning when it is over the customer's limit.
func (l *loader) exposureOf(o sapOrder, le, customer uuid.UUID, currency string, x MigratedExposure) CustomerExposure {
	out := CustomerExposure{CompanyCode: o.company, LegalEntityID: le, CustomerID: customer, CustomerNumber: sap.Alpha(o.kunnr),
		Currency: currency, Exposure: l.plain(x.Total, currency), Within: x.Within}
	if x.Limit != nil {
		limit := l.plain(*x.Limit, currency)
		out.Limit = &limit
	}
	if !x.Within {
		l.issues = append(l.issues, Issue{Severity: SevWarning, Table: "KNA1", Key: o.kunnr, Message: fmt.Sprintf(
			"after its open sales orders were taken over without a credit check, the customer's credit exposure in company %s, %s %s, "+
				"is over its credit limit, %s %s: a person decides on its orders", o.company, out.Exposure, currency, *out.Limit, currency)})
	}
	return out
}

// migratedOrder is a planned order as sales takes it over: its customer
// the partner its KUNNR was migrated as, its plant and materials those
// their WERKS and MATNRs were, its revenue account the scope's of the
// company.
func (l *loader) migratedOrder(o sapOrder, numbers map[string]string) MigratedOrder {
	in := MigratedOrder{LegalEntityID: l.t.entities[o.company].ID, CustomerID: l.refs["KNA1/"+o.kunnr], Currency: o.currency,
		DeliveryDate: o.delivery, PlantID: l.refs["T001W/"+o.werks], SourceNumber: sap.Alpha(o.vbeln)}
	if o.zterm != "" {
		zterm := o.zterm
		in.PaymentTermCode = &zterm
	}
	for _, it := range o.items {
		in.Items = append(in.Items, MigratedOrderItem{MaterialID: l.refs["MARA/"+it.matnr], ItemKey: numbers[it.matnr],
			Description: cmp.Or(it.text, numbers[it.matnr]), Quantity: it.open, Unit: it.unit, UnitPrice: l.plain(it.price, o.currency),
			PriceUnit: it.priceUnit, AccountID: l.t.revenue[o.company], TaxCode: it.tax})
	}
	return in
}

// orderedMaterials are the numbers of the materials the orders name, by
// MATNR, as the runs migrated them.
func (l *loader) orderedMaterials(ctx context.Context, orders []sapOrder) (map[string]string, error) {
	var matnrs []string
	for _, o := range orders {
		for _, it := range o.items {
			matnrs = append(matnrs, it.matnr)
		}
	}
	return l.migratedNumbers(ctx, matnrs)
}
