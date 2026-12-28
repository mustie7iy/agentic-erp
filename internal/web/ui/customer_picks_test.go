package ui

import (
	"testing"

	"github.com/a-h/templ"
)

// The customer a dunning address, a receipt's application and an account
// statement name, searched in the customers' pick list (ADR-0087; the
// roll-out to Finance, lane lf3).

// customerPickComponents are the form and the two filters drawn with the
// customers' list; receivableComponents takes them in.
func customerPickComponents() map[string]templ.Component {
	receipt := arReceiptFormOf(false)
	receipt.Customers = listedOf(LookupCustomer)
	return map[string]templ.Component{
		"recipient new picked": dunningRecipientPage(DunningRecipientForm{Action: DunningRecipientNewPath, CSRF: "c", Key: "k",
			Companies: []Option{{Value: "c1", Text: "Acme"}}, Customers: listedOf(LookupCustomer)}),
		"new ar receipt picked": arReceiptFormPage(receipt),
		"statement picked": receivablesStatementPage(ReceivableStatementPage{NoCustomer: true,
			Filters: ReceivableStatementFilters{Companies: []Option{{Value: "c", Text: "Acme"}}, Customers: listedOf(LookupCustomer)}}),
	}
}

// TestCustomerFilterPicks: the customer of a new dunning address, of a
// receipt's application and of an account statement is a search of the
// customers' lookup.
func TestCustomerFilterPicks(t *testing.T) {
	c := customerPickComponents()
	for name, id := range map[string]string{"recipient new picked": "recipient-customer", "new ar receipt picked": "arreceipt-customer",
		"statement picked": "statement-customer"} {
		holdsControls(t, name, markup(t, c[name]), map[string][]string{id: {`<input`, `data-erp-pick="search"`, `hx-get="/lookups/customer"`}})
	}
}
