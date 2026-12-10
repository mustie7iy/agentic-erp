package ui

import (
	"testing"

	"github.com/a-h/templ"
)

// purchaseOrderComponents are the lane orders's screens and their parts, with the
// variants their branches need: components() takes them in, so
// TestComponentsRender runs every write's error path. None yet.
func purchaseOrderComponents() map[string]templ.Component {
	return map[string]templ.Component{}
}

// TestPurchasingPaths: the addresses the Purchasing lanes link to each
// other by (an order's pages, its form and its changes, the receipt and
// the return for an order, each list's document) are the ones their
// routes are registered at.
func TestPurchasingPaths(t *testing.T) {
	for name, tc := range map[string]struct{ got, want string }{
		"order":           {PurchaseOrderPath("o1"), "/purchasing/orders/o1"},
		"new order":       {NewPurchaseOrderPath, "/purchasing/orders/new"},
		"order's form":    {PurchaseOrderEditPath("o1"), "/purchasing/orders/o1/edit"},
		"order's match":   {PurchaseOrderMatchPath("o1"), "/purchasing/orders/o1/match"},
		"order's file":    {PurchaseOrderDocumentPath("o1"), "/purchasing/orders/o1/document"},
		"changes":         {PurchaseOrderChangesPath("o1"), "/purchasing/orders/o1/changes"},
		"new change":      {NewPurchaseOrderChangePath("o1"), "/purchasing/orders/o1/changes/new"},
		"change":          {PurchaseOrderChangePath("o1", "c1"), "/purchasing/orders/o1/changes/c1"},
		"receipt":         {GoodsReceiptPath("g1"), "/purchasing/receipts/g1"},
		"receive":         {NewGoodsReceiptFor("o 1"), "/purchasing/receipts/new?order=o+1"},
		"return":          {ReturnGoodsReceiptFor("o1"), "/purchasing/receipts/return?order=o1"},
		"requisition":     {RequisitionPath("r1"), "/purchasing/requisitions/r1"},
		"new requisition": {NewRequisitionPath, "/purchasing/requisitions/new"},
		"rfq":             {RfqPath("q1"), "/purchasing/rfqs/q1"},
		"new rfq":         {NewRfqPath, "/purchasing/rfqs/new"},
		"contract":        {ContractPath("k1"), "/purchasing/contracts/k1"},
		"new contract":    {NewContractPath, "/purchasing/contracts/new"},
	} {
		t.Run(name, func(t *testing.T) {
			if tc.got != tc.want {
				t.Errorf("got %q, want %q", tc.got, tc.want)
			}
		})
	}
}
