package integration

import (
	"context"
	"fmt"

	"github.com/google/uuid"
)

// customerCredit takes over the credit limits and dunning blocks of the
// customers the run took over (A008), each one step, in customer and
// company code order: a record the services refuse fails the run, as a
// customer does. Each is kept by SAP's key as an external reference
// (KNKK/<KUNNR>/<KKBER>, KNB5/<KUNNR>/<BUKRS>), so a later run takes over
// none an earlier one took over, whatever a person has changed of it since
// (a supplier's rule: a later run extends, never overwrites). A limit the
// customer has on the platform already, set by a person, stays: SAP's is
// not taken over, a warning.
func (l *loader) customerCredit(ctx context.Context) error {
	for _, c := range l.customerPlan {
		id, ok := l.refs["KNA1/"+c.kunnr]
		if !ok { // its supplier was refused, which fails the run
			continue
		}
		for _, cc := range c.codes {
			le := l.t.entities[cc].ID
			if lim, ok := c.limits[cc]; ok {
				if err := l.takeOverLimit(ctx, c.kunnr, le, id, lim); err != nil {
					return err
				}
			}
			if reason, ok := c.blocks[cc]; ok {
				if err := l.takeOverBlock(ctx, c.kunnr+"/"+cc, le, id, reason); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// takeOverLimit takes over the customer's planned limit in the company
// unless an earlier run did or the customer has one.
func (l *loader) takeOverLimit(ctx context.Context, kunnr string, le, customer uuid.UUID, lim plannedLimit) error {
	key := kunnr + "/" + lim.area
	if _, earlier := l.refs["KNKK/"+key]; earlier {
		return nil
	}
	has, err := l.e.Credit.Limits(ctx, le, []uuid.UUID{customer})
	if err != nil {
		return fmt.Errorf("integration: read the credit limit of customer %s: %w", kunnr, err)
	}
	if _, ok := has[customer]; ok {
		l.issues = append(l.issues, Issue{Severity: SevWarning, Table: "KNKK", Key: key,
			Message: "the customer has a credit limit on the platform already, which stays: SAP's is not taken over"})
		return nil
	}
	done, err := l.step(ctx, "KNKK", key, func() error {
		id, err := l.e.Credit.TakeOver(ctx, le, customer, l.plain(lim.amount, lim.currency), lim.currency, lim.nextReview)
		if err != nil {
			return err
		}
		return l.addRef(ctx, "credit.credit_limit", id, "KNKK", key)
	})
	if done {
		l.counts.CreditLimits++
	}
	return err
}

// takeOverBlock blocks the customer from dunning in the company with the
// reason unless an earlier run did.
func (l *loader) takeOverBlock(ctx context.Context, key string, le, customer uuid.UUID, reason string) error {
	if _, earlier := l.refs["KNB5/"+key]; earlier {
		return nil
	}
	done, err := l.step(ctx, "KNB5", key, func() error {
		id, err := l.e.Dunning.TakeOver(ctx, le, customer, reason)
		if err != nil {
			return err
		}
		return l.addRef(ctx, "collections.dunning_block", id, "KNB5", key)
	})
	if done {
		l.counts.DunningBlocks++
	}
	return err
}
