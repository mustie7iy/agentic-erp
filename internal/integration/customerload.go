package integration

import (
	"context"
	"fmt"
	"slices"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/partner"
)

// customers reports the customer master's issues (customersOf).
func (q *qualityCheck) customers() {
	_, issues := customersOf(q.e, q.t)
	q.out = append(q.out, issues...)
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
	np.CustomerCompanies, np.Reason = c.companies, reason
	done, err := l.step(ctx, "KNA1", c.kunnr, func() error {
		id, err := l.e.Partners.Create(ctx, np)
		if err != nil {
			return err
		}
		if err := l.addRef(ctx, "partner.business_partner", id, "KNA1", c.kunnr); err != nil {
			return err
		}
		return l.setUpSales(ctx, c, id, c.codes)
	})
	if done {
		l.counts.Customers++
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
	done, err := l.step(ctx, "KNA1", c.kunnr, func() error {
		if len(missing) > 0 {
			if err := l.e.Partners.AddCustomerCompanies(ctx, id, missing, reason); err != nil {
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
			return nil, nil, err
		}
		if !cu.SetUp {
			missing = append(missing, c.companies[i])
		}
		if _, planned := c.sales[code]; !planned {
			continue
		}
		if cu.Status != "" && cu.Status != partner.Active {
			// Sales refuses sales data for a partner that is not active: a
			// supplier an earlier run blocked, which this extract does not
			// carry to say so (customersOf plans none for one it does).
			l.issues = append(l.issues, Issue{Severity: SevWarning, Table: "KNVV", Key: c.kunnr + "/" + code, Message: fmt.Sprintf(
				"no sales data in company %s: the customer's partner is %s, and sales sets up sales data for a customer it may sell to", code, cu.Status)})
			continue
		}
		groups, err := l.e.Sales.Groups(ctx, le, []uuid.UUID{id})
		if err != nil {
			return nil, nil, err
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
