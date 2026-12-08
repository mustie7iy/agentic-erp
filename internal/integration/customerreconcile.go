package integration

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/partner"
	"github.com/mustie7iy/agentic-erp/internal/sap"
)

// customerStates are the customer master's two sides: SAP's customers as
// the load plans them (customersOf), and the partners runs loaded for
// SAP's customer numbers (KNA1/<KUNNR> references), with their
// collections accounts, read once.
type customerStates struct {
	planned  []sapCustomer
	loaded   map[string]uuid.UUID // KUNNR -> partner
	accounts map[uuid.UUID]partner.PaymentAccount
}

// readCustomers plans the SAP side, refusing what the quality gate
// refuses (a reconciliation run extracts again without it), and reads
// the collections accounts of the partners runs loaded.
func (rc *reconciler) readCustomers(ctx context.Context) error {
	st := &customerStates{loaded: map[string]uuid.UUID{}}
	var issues []Issue
	st.planned, issues = customersOf(rc.ext, rc.t)
	for _, i := range issues {
		if i.Severity == SevError {
			rc.rec.Issues = append(rc.rec.Issues, i)
		}
	}
	var ids []uuid.UUID
	for _, ref := range sortedKeys(rc.r) {
		if kunnr, ok := strings.CutPrefix(ref, "KNA1/"); ok {
			st.loaded[kunnr], ids = rc.r[ref], append(ids, rc.r[ref])
		}
	}
	var err error
	if st.accounts, err = rc.e.Suppliers.CollectionAccounts(ctx, ids); err != nil {
		return fmt.Errorf("integration: reconcile the customers' collections accounts: %w", err)
	}
	rc.customers = st
	return nil
}

// customerMaster compares the customers set up in the company by SAP
// customer number: SAP's taken over (held-back ones left out) against the
// partners runs loaded that are set up as customers of the legal entity.
// A customer compares by its name, or the vendor whose supplier it
// joined, its reconciliation account, payment terms and posting block,
// its sales data with the price group, and, unless it joined a supplier,
// its group company and collections account. The customers of each
// payment terms key are counted on both sides, and their credit limits
// and dunning blocks compared (customerCredit, A008).
func (rc *reconciler) customerMaster(ctx context.Context, s companyScope) error {
	st := rc.customers
	sapSide, platform := map[string]string{}, map[string]string{}
	sapTerms, platformTerms := map[string]int{}, map[string]int{}
	for _, c := range st.planned {
		if text, ok := rc.sapCustomer(c, s.cc); ok {
			sapSide[c.kunnr] = text
			sapTerms[c.companies[slices.Index(c.codes, s.cc)].PaymentTermCode]++
		}
	}
	ids := make([]uuid.UUID, 0, len(st.loaded))
	for _, kunnr := range sortedKeys(st.loaded) {
		ids = append(ids, st.loaded[kunnr])
	}
	groups, err := rc.e.Sales.Groups(ctx, s.le, ids)
	if err != nil {
		return fmt.Errorf("integration: reconcile the customers' sales data in company %s: %w", s.cc, err)
	}
	for _, kunnr := range sortedKeys(st.loaded) {
		id := st.loaded[kunnr]
		// A partner not found is not set up (SetUp is false), so it
		// compares as absent, which the comparison then reports.
		cu, _, err := rc.e.Customers.Customer(ctx, id, s.le)
		if err != nil {
			return fmt.Errorf("integration: reconcile customer %s in company %s: %w", kunnr, s.cc, err)
		}
		if cu.SetUp {
			platform[kunnr] = rc.platformCustomer(cu, s, groups)
			platformTerms[cu.PaymentTermCode]++
		}
	}
	rc.compareKeyed(s.cc, "Customers", "customers", "customer ", sapSide, platform)
	rc.countKeyed(s.cc, "Customers with payment terms ", sapTerms, platformTerms)
	return rc.customerCredit(ctx, s, ids)
}

// sapCustomer is a planned customer as the comparison shows it in the
// company code, false when it is not set up there.
func (rc *reconciler) sapCustomer(c sapCustomer, cc string) (string, bool) {
	i := slices.Index(c.codes, cc)
	if i < 0 {
		return "", false
	}
	k := c.companies[i]
	head, bank, group := c.np.Name, "", ""
	if c.vendor != "" {
		head = "supplier of vendor " + sap.Alpha(c.vendor)
	} else {
		if len(c.np.BankAccounts) > 0 {
			bank = sapAccount(c.np.BankAccounts[0])
		}
		if c.np.GroupCompanyID != nil {
			group = c.np.GroupCompanyID.String()
		}
	}
	sales, has := c.sales[cc]
	return customerText(head, rc.accountNumber(cc, k.ReconciliationAccountID), k.PaymentTermCode, k.IsPostingBlocked, has, deref(sales), group, bank), true
}

// platformCustomer is a loaded customer as the comparison shows it: a
// partner that is a supplier migrated from SAP shows as that vendor's.
func (rc *reconciler) platformCustomer(cu partner.Customer, s companyScope, groups map[uuid.UUID]string) string {
	head, bank, group := cu.Name, "", ""
	if lifnr, ok := rc.vendorOf[cu.ID]; ok {
		head = "supplier of vendor " + lifnr
	} else {
		if a, ok := rc.customers.accounts[cu.ID]; ok {
			bank = bankAccount(a)
		}
		if cu.GroupCompanyID != nil {
			group = cu.GroupCompanyID.String()
		}
	}
	sales, has := groups[cu.ID]
	return customerText(head, rc.accountNumber(s.cc, cu.ReconciliationID), cu.PaymentTermCode, cu.IsPostingBlocked, has, sales, group, bank)
}

// customerText is a customer as a difference shows it.
func customerText(head, account, term string, blocked, hasSales bool, group, company, bank string) string {
	parts := []string{head, "reconciliation account " + account, "payment terms " + term}
	if blocked {
		parts = append(parts, "blocked for posting")
	}
	switch {
	case !hasSales:
		parts = append(parts, "no sales data")
	case group == "":
		parts = append(parts, "sales data without price group")
	default:
		parts = append(parts, "sales data with price group "+group)
	}
	if company != "" {
		parts = append(parts, "group company "+company)
	}
	if bank != "" {
		parts = append(parts, "collections account "+bank)
	}
	return strings.Join(parts, "; ")
}

// accountNumber is the number of the company's account with the id, as
// its chart has it; "" when the chart has none, which shows as a
// difference against SAP's number.
func (rc *reconciler) accountNumber(cc string, id uuid.UUID) string {
	number := ""
	for n, a := range rc.t.charts[cc] {
		if a.ID == id {
			number = n
		}
	}
	return number
}

// deref is the string p points to, "" for nil.
func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}
