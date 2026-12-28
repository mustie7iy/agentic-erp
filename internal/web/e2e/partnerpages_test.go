package e2e

import (
	"fmt"
	"sort"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// partnerPages is the stack of a configured tenant whose approver keeps
// business partners (lane scrsales): a customer set up in company 2000
// with nothing open, and a supplier with a payments bank account (IBAN
// ending 3000).
type partnerPages struct {
	stack
	de                 uuid.UUID
	customer, supplier uuid.UUID
	account            uuid.UUID
}

// newPartnerPages builds it.
func newPartnerPages(t *testing.T) partnerPages {
	t.Helper()
	f := fixture.NewWith(t, nil, func(doc *config.Config) {
		de := doc.Company("2000")
		de.ChartOfAccounts = append(de.ChartOfAccounts, config.Account{Number: "120000", Name: "Trade receivables", Type: config.Asset,
			CustomerReconciliation: true})
	}, "tenancy.org.read", "partner.supplier.read", "partner.supplier.change", "partner.bank.change", "partner.privacy.block",
		"sales.customer_sales_data.read", "sales.customer_sales_data.write")
	s := partnerPages{de: f.DE, customer: f.Customer(t, "BP70000002", "Contoso Retail"), supplier: f.NewSupplier(t, "BP80000001")}
	pgtest.Exec(t, `INSERT INTO partner.customer_company (tenant_id, partner_id, legal_entity_id, reconciliation_account_id, payment_term_code,
		created_by, updated_by) VALUES ($1, $2, $3, $4, 'NT30', $5, $5)`, f.Tenant.ID, s.customer, f.DE, f.Account(t, "2000", "120000"), f.Tenant.Human.ID)
	s.account = f.BankAccount(t, s.supplier, "DE89370400440532013000", "Acme Supplies")
	s.stack = stackFor(t, f.Tenant, f.Approver)
	return s
}

// changesHeld are the partner's changes as the API holds them, "kind
// status" each, sorted.
func changesHeld(t *testing.T, s partnerPages, partner uuid.UUID) string {
	t.Helper()
	var out []string
	for _, c := range apiItems(t, s.stack, s.ten.Human, "/v1/partner-changes?partner_id="+partner.String()) {
		out = append(out, fmt.Sprintf("%v %v", c["kind"], c["status"]))
	}
	sort.Strings(out)
	return strings.Join(out, ", ")
}

// TestRoundTripsOfPartnerPages: a customer's sales data set up (refused
// first for a price group too long); its personal data blocked from the
// customer's page and its block lifted from the supplier's, then again
// the other way (each refused first without a reason); a new bank
// account requested (refused first for a date that is none), a change of
// master data requested (refused first for a legal name too long) and
// the end of the supplier's account requested (refused first without a
// date).
func TestRoundTripsOfPartnerPages(t *testing.T) {
	endToEnd(t)
	s := newPartnerPages(t)
	v := visiting(t, s.stack)
	customer := "/customers/" + s.customer.String()
	roundTrip(t, v, trip{route: "POST /customers/{id}/sales-data", page: customer + "/sales-data", form: "sales-data-form",
		wrong: map[string]string{"price_group": "ABCDEFGHIJKL"}, field: "price_group",
		right: map[string]string{"price_group": "", "partial_delivery": "complete_item", "legal_entity_id": s.de.String()},
		read: func(t *testing.T) string {
			t.Helper()
			var out []string
			for _, d := range apiItems(t, s.stack, s.ten.Human, "/v1/customer-sales-data?customer_id="+s.customer.String()) {
				out = append(out, fmt.Sprintf("%v %v %v", d["company_code"], d["price_group"], d["partial_delivery"]))
			}
			return strings.Join(out, ", ")
		}, want: "2000 <nil> complete_item", done: "The sales data was saved.", shown: []string{"Complete items"},
		list: customer, listed: []string{"Complete items"}})
	privacy := func(t *testing.T) string {
		t.Helper()
		_, body := apiRead(t, s.stack, s.ten.Human, "/v1/business-partners/"+s.customer.String())
		return fmt.Sprintf("blocked %v", body["personal_data_blocked_at"] != nil)
	}
	// One partner's personal data, blocked and unblocked from the
	// customers' and the suppliers' pages in turn.
	privacyPage := func(base string) string { return base + "/" + s.customer.String() + "/personal-data" }
	roundTrip(t, v, trip{route: "POST /customers/{id}/personal-data/block", page: privacyPage("/customers"), form: "privacy-block",
		wrong: map[string]string{"comment": " "}, field: "comment", right: map[string]string{"comment": "Asked by the customer."},
		read: privacy, want: "blocked true", done: "The personal data was blocked.", shown: []string{"BP70000002"}, list: privacyPage("/customers"), listed: []string{"BP70000002"}})
	roundTrip(t, v, trip{route: "POST /suppliers/{id}/personal-data/unblock", page: privacyPage("/suppliers"), form: "privacy-unblock",
		wrong: map[string]string{"comment": " "}, field: "comment", right: map[string]string{"comment": "Asked by the customer."},
		read: privacy, want: "blocked false", done: "The block of the personal data was lifted.", shown: []string{"BP70000002"}, list: privacyPage("/suppliers"), listed: []string{"BP70000002"}})
	roundTrip(t, v, trip{route: "POST /suppliers/{id}/personal-data/block", page: privacyPage("/suppliers"), form: "privacy-block",
		wrong: map[string]string{"comment": " "}, field: "comment", right: map[string]string{"comment": "Asked by the customer."},
		read: privacy, want: "blocked true", done: "The personal data was blocked.", shown: []string{"BP70000002"}, list: privacyPage("/suppliers"), listed: []string{"BP70000002"}})
	roundTrip(t, v, trip{route: "POST /customers/{id}/personal-data/unblock", page: privacyPage("/customers"), form: "privacy-unblock",
		wrong: map[string]string{"comment": " "}, field: "comment", right: map[string]string{"comment": "Asked by the customer."},
		read: privacy, want: "blocked false", done: "The block of the personal data was lifted.", shown: []string{"BP70000002"}, list: privacyPage("/customers"), listed: []string{"BP70000002"}})
	supplier := "/suppliers/" + s.supplier.String()
	day := daysFromNow(7)
	roundTrip(t, v, trip{route: "POST /suppliers/{id}/bank-accounts/new", page: supplier + "/bank-accounts/new", form: "bank-change-form",
		// The account number is not drawn again after a refusal (it is typed
		// again), so it is typed with the right values only.
		wrong: map[string]string{"bank_valid_from": "soon", "bank_country_code": "DE", "reason": "New house bank."}, field: "bank_valid_from",
		right: map[string]string{"bank_valid_from": day, "bank_account_number": "DE89370400440532013000"},
		read:  func(t *testing.T) string { t.Helper(); return changesHeld(t, s, s.supplier) }, want: "bank_change pending, create applied",
		done: "The new bank account was requested", shown: []string{"BP80000001"}, list: supplier, listed: []string{"BP80000001"}})
	roundTrip(t, v, trip{route: "POST /suppliers/{id}/change", page: supplier + "/change", form: "partner-change-form",
		// The language is chosen from the list, which offers no wrong one
		// (ADR-0087): the change is refused first for a legal name too long.
		wrong: map[string]string{"language": "fr", "legal_name": strings.Repeat("n", 201), "reason": "Corresponds in French."}, field: "legal_name",
		right: map[string]string{"legal_name": "Nordwind Supplies Inc."},
		read:  func(t *testing.T) string { t.Helper(); return changesHeld(t, s, s.supplier) }, want: "bank_change pending, create applied, update pending",
		done: "The change was requested", shown: []string{"BP80000001"}, list: supplier, listed: []string{"BP80000001"}})
	other := newPartnerPages(t)
	ov := visiting(t, other.stack)
	account := "/suppliers/" + other.supplier.String() + "/bank-accounts/" + other.account.String()
	roundTrip(t, ov, trip{route: "POST /suppliers/{id}/bank-accounts/{account}/end", page: account, form: "bank-end",
		wrong: map[string]string{"valid_to": "", "comment": "Account closed."}, field: "valid_to", right: map[string]string{"valid_to": daysFromNow(30)},
		read: func(t *testing.T) string { t.Helper(); return changesHeld(t, other, other.supplier) }, want: "bank_change pending, create applied",
		done: "The end of the bank account was requested", shown: []string{"BP80000001"}, list: "/suppliers/" + other.supplier.String(),
		listed: []string{"3000"}})
}
