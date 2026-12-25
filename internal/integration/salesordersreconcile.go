package integration

import (
	"cmp"
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/sap"
)

// orderStates are the open sales orders' two sides (V258): SAP's open
// orders as the load plans them (ordersOf), and the orders runs took them
// over as (VBAK/<VBELN> references), read once.
type orderStates struct {
	planned []sapOrder
	loaded  map[string]MigratedOrder // VBELN -> order
	// plantOf is the WERKS each plant was taken over from, by id.
	plantOf map[uuid.UUID]string
}

// readOrders plans the SAP side, refusing what the quality gate refuses,
// and reads the orders runs took over, after the materials and customers
// are read (readStock, readCustomers).
func (rc *reconciler) readOrders(ctx context.Context) error {
	st := &orderStates{loaded: map[string]MigratedOrder{}, plantOf: map[uuid.UUID]string{}}
	var issues []Issue
	st.planned, issues = ordersOf(rc.ext, rc.t, rc.materials.plants, rc.materials.materials, rc.customers.planned)
	for _, i := range issues {
		if i.Severity == SevError {
			rc.rec.Issues = append(rc.rec.Issues, i)
		}
	}
	vbelnOf := map[uuid.UUID]string{}
	var ids []uuid.UUID
	for _, ref := range sortedKeys(rc.r) {
		if vbeln, ok := strings.CutPrefix(ref, "VBAK/"); ok {
			vbelnOf[rc.r[ref]], ids = vbeln, append(ids, rc.r[ref])
		}
		if werks, ok := strings.CutPrefix(ref, "T001W/"); ok {
			st.plantOf[rc.r[ref]] = werks
		}
	}
	orders, err := rc.e.SalesOrders.Orders(ctx, ids)
	if err != nil {
		return fmt.Errorf("integration: reconcile the sales orders taken over: %w", err)
	}
	for id, o := range orders {
		st.loaded[vbelnOf[id]] = o
	}
	rc.orders = st
	return nil
}

// orderControls compares the company's open sales orders by SAP number
// where either side has any: SAP's open orders taken over (held-back
// and left-out ones not) against the orders runs took over in the legal
// entity, each by its customer, currency, plant and open items: material,
// open quantity and unit, price per pricing unit and tax code (V258).
// SAP's open orders no run took over are counted apart, as waiting for
// the next run, and pass only in a rehearsal's reconciliation, and only
// as many as its load left for the next run in the company (rc.waiting):
// a rehearsal of more orders than one batch reconciles what it loaded,
// but a go-live reconciles only once runs took every open order over, so
// an order left for the next run, opened in SAP since or never taken
// over fails it.
func (rc *reconciler) orderControls(s companyScope) {
	st := rc.orders
	sapSide, platform := map[string]string{}, map[string]string{}
	waiting := 0
	for _, o := range st.planned {
		if o.company != s.cc {
			continue
		}
		if _, taken := rc.r["VBAK/"+o.vbeln]; !taken {
			waiting++
			continue
		}
		items := make([]string, len(o.items))
		for i, it := range o.items {
			items[i] = orderItemText(sap.Alpha(it.matnr), it.open, it.unit, it.price.Plain(rc.t.exponents[o.currency]), it.priceUnit, it.tax)
		}
		sapSide[sap.Alpha(o.vbeln)] = orderText(sap.Alpha(o.kunnr), o.currency, o.werks, items)
	}
	for vbeln, o := range st.loaded {
		if o.LegalEntityID != s.le {
			continue
		}
		items := make([]string, len(o.Items))
		for i, it := range o.Items {
			material := cmp.Or(rc.prices.materialOf[it.ItemKey], "of item key "+it.ItemKey)
			items[i] = orderItemText(sap.Alpha(material), it.Quantity, it.Unit, it.UnitPrice, it.PriceUnit, it.TaxCode)
		}
		customer := cmp.Or(rc.customerOf[o.CustomerID], "of partner "+o.CustomerID.String())
		plant := cmp.Or(st.plantOf[o.PlantID], "of unit "+o.PlantID.String())
		platform[sap.Alpha(vbeln)] = orderText(customer, o.Currency, plant, items)
	}
	rc.compareKeyed(s.cc, "Open sales orders", "orders", "sales order ", sapSide, platform)
	if waiting > 0 {
		rc.add(s.cc, "Open sales orders: waiting for the next run", strconv.Itoa(waiting), "0", waiting <= rc.waiting[s.cc])
	}
}

// orderText is an order as the comparison shows it.
func orderText(customer, currency, plant string, items []string) string {
	return fmt.Sprintf("customer %s in %s from plant %s: %s", customer, currency, plant, strings.Join(items, "; "))
}

// orderItemText is an open item as the comparison shows it.
func orderItemText(material, quantity, unit, price string, priceUnit int32, tax string) string {
	return fmt.Sprintf("%s %s %s at %s per %d, tax %s", material, quantity, unit, price, priceUnit, tax)
}
