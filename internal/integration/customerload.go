package integration

import (
	"context"
	"fmt"
	"slices"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/partner"
)

// customers reports the customer master's issues (customersOf) and keeps
// the customers the run takes over, whose items the journal may hold
// (customerItems, V007).
func (q *qualityCheck) customers() {
	plan, issues := customersOf(q.e, q.t)
	q.out = append(q.out, issues...)
	q.taken = takenCustomers(plan)
}

// customers loads the customers the plan takes over (customersOf), after
// the suppliers, which a customer may join: one an earlier run loaded is
// extended to the companies and sales data it lacks; one that is a vendor
// too joins that vendor's supplier; any other is created. Each is one
// step: a record the services refuse fails the run, as a supplier does.
// It takes the partner context's number range and change numbers, as the
// suppliers do, and inserts sales data, which nothing else locks.
func (l *loader) customers(ctx context.Context) error {
	plan, _ := customersOf(l.ext, l.t) // the quality gate reported the issues
	l.customerPlan = plan
	reason := "Migration run " + l.run.ID.String()
	for _, c := range plan {
		loaded, earlier := l.refs["KNA1/"+c.kunnr]
		supplier, joins := l.refs["LFA1/"+c.vendor]
		var err error
		switch {
		case earlier:
			err = l.extendCustomer(ctx, c, loaded, reason, false)
		case c.vendor != "" && joins:
			err = l.extendCustomer(ctx, c, supplier, reason, true)
		case c.vendor != "":
			// The suppliers' step refused the vendor, which fails the run;
			// the customer has no partner of its own to load as.
		default:
			err = l.createCustomer(ctx, c, reason)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// createCustomer creates the partner a customer becomes, with its company
// data, and sets up its sales data.
func (l *loader) createCustomer(ctx context.Context, c sapCustomer, reason string) error {
	np := c.np
	var blocked []partner.CustomerCompanyInput
	np.CustomerCompanies, blocked = unblocked(c.companies)
	np.Reason = reason
	var id uuid.UUID
	done, err := l.step(ctx, "KNA1", c.kunnr, func() error {
		var err error
		if id, err = l.e.Partners.Create(ctx, np); err != nil {
			return err
		}
		if err := l.addRef(ctx, "partner.business_partner", id, "KNA1", c.kunnr); err != nil {
			return err
		}
		return l.setUpSales(ctx, c, id, c.codes)
	})
	if done {
		l.counts.Customers++
		l.blockLater(c.kunnr, id, blocked)
	}
	return err
}

// extendCustomer gives a partner the customer's company data and sales
// data in the companies it lacks them in: a customer an earlier run
// loaded, or, joining, the supplier of the vendor the customer is too,
// which it then maps to by the customer's key. A partner not found has
// SetUp false, so its companies are requested from AddCustomerCompanies,
// which refuses an unknown partner.
func (l *loader) extendCustomer(ctx context.Context, c sapCustomer, id uuid.UUID, reason string, joining bool) error {
	missing, sales, err := l.customerGaps(ctx, c, id)
	if err != nil {
		return err
	}
	if !joining && len(missing) == 0 && len(sales) == 0 {
		return nil
	}
	added, blocked := unblocked(missing)
	done, err := l.step(ctx, "KNA1", c.kunnr, func() error {
		if len(added) > 0 {
			if err := l.e.Partners.AddCustomerCompanies(ctx, id, added, reason); err != nil {
				return err
			}
		}
		if joining {
			if err := l.addRef(ctx, "partner.business_partner", id, "KNA1", c.kunnr); err != nil {
				return err
			}
		}
		return l.setUpSales(ctx, c, id, sales)
	})
	if done {
		l.blockLater(c.kunnr, id, blocked)
	}
	switch {
	case done && joining:
		l.counts.CustomersOfSuppliers++
	case done:
		l.counts.CustomersExtended++
	}
	return err
}

// customerGaps are the company data the partner lacks of the customer's
// and the company codes whose sales data it lacks.
func (l *loader) customerGaps(ctx context.Context, c sapCustomer, id uuid.UUID) ([]partner.CustomerCompanyInput, []string, error) {
	var missing []partner.CustomerCompanyInput
	var sales []string
	for i, code := range c.codes {
		le := c.companies[i].LegalEntityID
		cu, _, err := l.e.Customers.Customer(ctx, id, le)
		if err != nil {
			return nil, nil, fmt.Errorf("integration: read customer %s in company %s: %w", c.kunnr, code, err)
		}
		if !cu.SetUp {
			missing = append(missing, c.companies[i])
		}
		if _, planned := c.sales[code]; !planned {
			continue
		}
		groups, err := l.e.Sales.Groups(ctx, le, []uuid.UUID{id})
		if err != nil {
			return nil, nil, fmt.Errorf("integration: read the sales data of customer %s in company %s: %w", c.kunnr, code, err)
		}
		if _, ok := groups[id]; !ok {
			sales = append(sales, code)
		}
	}
	return missing, sales, nil
}

// setUpSales sets up the customer's sales data in the company codes of
// codes it takes sales data in.
func (l *loader) setUpSales(ctx context.Context, c sapCustomer, id uuid.UUID, codes []string) error {
	for i, code := range c.codes {
		group, planned := c.sales[code]
		if !planned || !slices.Contains(codes, code) {
			continue
		}
		if err := l.e.Sales.SetUp(ctx, c.companies[i].LegalEntityID, id, group); err != nil {
			return err
		}
	}
	return nil
}

// customerBlock is a customer the load blocks for posting in companies
// once everything else loaded, as it blocks a supplier (block): by its
// SAP number, which a refusal is reported under, its partner and its
// company data in those companies, blocked (V007).
type customerBlock struct {
	kunnr     string
	partner   uuid.UUID
	companies []partner.CustomerCompanyInput
}

// unblocked is the company data a customer is set up with first: each
// company's without its posting block, so the journal can post the
// customer's open items there (the ledger refuses a posting on a customer
// blocked for posting, partner.Postings.PostingBlock); and the companies
// SAP blocks it in (KNB1-SPERR, KNA1-SPERR), with their block, which the
// load sets once the journal is posted (blockCustomers; V007).
func unblocked(companies []partner.CustomerCompanyInput) (in, blocked []partner.CustomerCompanyInput) {
	for _, c := range companies {
		if c.IsPostingBlocked {
			blocked = append(blocked, c)
			c.IsPostingBlocked = false
		}
		in = append(in, c)
	}
	return in, blocked
}

// blockLater keeps the companies a customer set up by this run is to be
// blocked in after the journal (blockCustomers).
func (l *loader) blockLater(kunnr string, id uuid.UUID, blocked []partner.CustomerCompanyInput) {
	if len(blocked) > 0 {
		l.customerBlocks = append(l.customerBlocks, customerBlock{kunnr: kunnr, partner: id, companies: blocked})
	}
}

// blockCustomers blocks for posting, in the companies SAP blocks them in,
// the customers this run set up there, once their open items are posted
// (V007): their company data again, with the block, through the partner
// context's migration, which applies the change at once.
func (l *loader) blockCustomers(ctx context.Context) error {
	for _, b := range l.customerBlocks {
		done, err := l.step(ctx, "KNB1", b.kunnr, func() error {
			return l.e.Partners.AddCustomerCompanies(ctx, b.partner, b.companies, "Posting-blocked in SAP")
		})
		if err != nil {
			return err
		}
		if done {
			l.counts.CustomersBlocked++
		}
	}
	return nil
}
