package e2e

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/app"
	"github.com/mustie7iy/agentic-erp/internal/capture"
	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/blobstore/blobstoretest"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// readsOrder answers one order's extraction (T90a), whatever the
// document.
type readsOrder struct{ e *capture.OrderExtraction }

func (x readsOrder) ExtractOrder(context.Context, []byte, string) (*capture.OrderExtraction, error) {
	return x.e, nil
}

// TestRoundTripsOfASalesCapture: a sales order captured from a customer's
// purchase order (lane scrsales), refused first for a revenue account
// the company does not have, then read by the extractor into a draft
// order of the customer it prints the number of, at its printed price.
func TestRoundTripsOfASalesCapture(t *testing.T) {
	endToEnd(t)
	f := fixture.NewWith(t, nil, func(doc *config.Config) {
		de := doc.Company("2000")
		de.ChartOfAccounts = append(de.ChartOfAccounts, config.Account{Number: "120000", Name: "Trade receivables", Type: config.Asset,
			CustomerReconciliation: true})
	}, "tenancy.org.read", "sales.order.read", "sales.order.write", "sales.order.capture", "ledger.account.read", "partner.supplier.read",
		"platform.operation.read")
	customer := f.Customer(t, "BP70000009", "Contoso Retail")
	pgtest.Exec(t, `INSERT INTO partner.customer_company (tenant_id, partner_id, legal_entity_id, reconciliation_account_id, payment_term_code,
		created_by, updated_by) VALUES ($1, $2, $3, $4, 'NT30', $5, $5)`, f.Tenant.ID, customer, f.DE, f.Account(t, "2000", "120000"), f.Tenant.Human.ID)
	s3 := blobstoretest.New(t)
	e := &capture.OrderExtraction{CustomerName: "Contoso Retail", CustomerNumber: "BP70000009", OrderNumber: "PO-CUST-7", Currency: "EUR",
		Items: []capture.OrderItem{{Description: "Consulting", Quantity: "3", Unit: "H", UnitPrice: "90.00"}}, Confidence: "high"}
	st := stackWith(t, f.Tenant, f.Approver, func(cfg *app.Config) { cfg.Objects, cfg.OrderExtractor = s3.Store(), readsOrder{e: e} })
	v := visiting(t, st)
	orders := func(t *testing.T) string {
		t.Helper()
		var out []string
		for _, o := range apiItems(t, st, st.ten.Human, "/v1/sales-orders?customer_id="+customer.String()) {
			out = append(out, fmt.Sprintf("%v %v", o["status"], o["net_amount"]))
		}
		return strings.Join(out, ",")
	}
	document := upload{name: "order.txt", contentType: "text/plain", content: []byte("Purchase order PO-CUST-7 from customer BP70000009: 3 H consulting at 90.00 EUR\n")}
	roundTrip(t, v, trip{route: "POST /sales-orders/capture", page: "/sales-orders/capture", form: "/sales-orders/capture",
		wrong: map[string]string{"legal_entity_id": f.DE.String(), "account": "999999"}, field: "account", right: map[string]string{"account": "400000"},
		files: map[string]upload{"file": document}, read: orders, want: "draft map[amount:270.00 currency:EUR]", done: "Draft",
		list: "/sales-orders?status=draft", shown: []string{"270.00", "Contoso Retail"}})
}

// TestRoundTripsOfAWithdrawnRejection: the rejection of a sales order
// item's undelivered rest withdrawn from the order's page (T78g; lane
// scrsales), refused first without a reason; the item's rest is open
// again and the item says its rejection is withdrawn.
func TestRoundTripsOfAWithdrawnRejection(t *testing.T) {
	endToEnd(t)
	f := fixture.NewWith(t, nil, func(doc *config.Config) {
		doc.Sales.RejectionReasons = []config.RejectionReason{{Code: "LATE", Description: "Delivery too late"}}
	}, "tenancy.org.read", "sales.order.read", "sales.order.write", "partner.supplier.read")
	customer := f.Customer(t, "BP70000010", "Fabrikam Stores")
	order := f.SalesOrder(t, f.DE, customer, "EUR", "2026-03-10", "confirmed", fixture.SalesItem{Key: "SERVICE", Net: 20000, Quantity: "2", Delivered: "1"})
	path := "/v1/sales-orders/" + order.String()
	_, tag := f.Must(200, "GET", path, "", "")
	f.Must(200, "POST", path+":change", `{"rejected_items": [{"item_no": 1, "reason_code": "LATE"}], "reason": "Customer cancelled the rest"}`, tag)
	st := stackFor(t, f.Tenant, f.Approver)
	v := visiting(t, st)
	withdrawn := func(t *testing.T) string {
		t.Helper()
		_, o := apiRead(t, st, st.ten.Human, path)
		items, _ := o["items"].([]any) // the order's items, as the API gives them
		if len(items) == 0 {
			return "no items"
		}
		it, _ := items[0].(map[string]any) // each item an object
		return fmt.Sprintf("withdrawn %v", it["rejection_withdrawn_in_change"] != nil)
	}
	page := "/sales-orders/" + order.String()
	roundTrip(t, v, trip{route: "POST /sales-orders/{id}/withdraw-rejection", page: page, form: "order-withdraw-rejection-1",
		wrong: map[string]string{"comment": " "}, field: "comment", right: map[string]string{"comment": "The customer wants the rest after all."},
		read: withdrawn, want: "withdrawn true", done: "The rejection was withdrawn", shown: []string{"Rejection withdrawn"},
		list: "/sales-orders?status=confirmed", listed: []string{"Fabrikam Stores"}})
}
