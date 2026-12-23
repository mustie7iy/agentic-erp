package integration

import (
	"cmp"
	"context"

	"github.com/mustie7iy/agentic-erp/internal/sap"
)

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
// step, kept by its SAP number. A refused order is a refusal of the load
// naming it; the others are taken over.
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
	numbers, err := l.orderedMaterials(ctx, todo)
	if err != nil {
		return err
	}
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
		}
	}
	return nil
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
