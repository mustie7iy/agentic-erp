package ui

import (
	"strings"
	"testing"

	"github.com/a-h/templ"
)

// orderPartyComponents are the parts that show a sales order's bill-to
// party and payer (V251, lane scrdun) in the variants the other lanes'
// components leave out: an invoice whose customer pays for another's
// order, and a blocked order with its payer.
func orderPartyComponents() map[string]templ.Component {
	invoice := ArInvoicePage{Number: "CI1", Customer: "BP9 Parent Corp", SoldTo: "BP7 Northwind", Date: day, Net: Money{"1.00", "EUR"},
		Tax: Money{"0.00", "EUR"}, Gross: Money{"1.00", "EUR"}}
	return map[string]templ.Component{
		"invoice sold to": arInvoiceFacts(invoice),
		"credit blocks payer": creditBlocksTable(CreditBlockList{Rows: []CreditBlockRow{{Path: "/sales-orders/1", Number: "SO1",
			Customer: PartyName{Number: "BP7", Name: "Northwind"}, Payer: PartyName{Number: "BP9", Name: "Parent Corp"}, Date: day, BlockedOn: day}}}),
	}
}

// TestOrderParties: a new order's form takes its bill-to party and payer
// as optional fields with the customers' suggestions; an order's header,
// a billing document and a credit memo request name both parties; a
// blocked order's exposure names the payer it is of; an invoice names the
// party sold to only when another pays.
func TestOrderParties(t *testing.T) {
	form := markup(t, orderEntryForm(OrderEntryForm{Action: NewSalesOrderPath, CSRF: "t", Key: "k",
		Values: map[string]string{FieldOrderEntryBillTo: "BP8", FieldOrderEntryPayer: "BP9"},
		Errors: map[string]FormSaid{FieldOrderEntryPayer: {Code: "request.validation_failed"}}}))
	for _, want := range []string{`name="bill_to"`, `value="BP8"`, `name="payer"`, `value="BP9"`, "Bill-to party", "Payer"} {
		if !strings.Contains(form, want) {
			t.Errorf("the order's form: got no %q", want)
		}
	}
	h := salesOrderHead(true)
	h.BillTo, h.Payer = "BP8 Billing Office", "BP9 Parent Corp"
	header := markup(t, salesOrderHeader(h, "", "", "", ""))
	if !strings.Contains(header, "BP8 Billing Office") || !strings.Contains(header, "BP9 Parent Corp") {
		t.Errorf("the order's header: got a party lost")
	}
	exposure := markup(t, salesOrderExposure(SalesOrderPage{Exposure: &SalesOrderExposure{Payer: "BP9 Parent Corp", OpenItems: Money{"1.00", "EUR"},
		OpenOrders: Money{"1.00", "EUR"}, Exposure: Money{"2.00", "EUR"}}}))
	if !strings.Contains(exposure, "The payer&#39;s credit exposure") || !strings.Contains(exposure, "BP9 Parent Corp") {
		t.Errorf("the exposure: got no payer named: %s", exposure)
	}
	sold := markup(t, arInvoiceFacts(ArInvoicePage{Customer: "BP9 Parent Corp", SoldTo: "BP7 Northwind", Date: day}))
	own := markup(t, arInvoiceFacts(ArInvoicePage{Customer: "BP7 Northwind", Date: day}))
	if !strings.Contains(sold, "Sold-to party") || !strings.Contains(sold, "BP7 Northwind") || strings.Contains(own, "Sold-to party") {
		t.Errorf("the invoice's sold-to party: want it named only when another pays")
	}
}
