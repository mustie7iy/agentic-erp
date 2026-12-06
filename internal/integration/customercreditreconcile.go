package integration

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/money"
)

// countKeyed adds a check per key either side counts, name followed by
// the key: SAP's count against the platform's.
func (rc *reconciler) countKeyed(cc, name string, sapSide, platform map[string]int) {
	for _, key := range sortedKeys(unionKeys(sapSide, platform)) {
		rc.add(cc, name+key, strconv.Itoa(sapSide[key]), strconv.Itoa(platform[key]), sapSide[key] == platform[key])
	}
}

// customerCredit compares the customers' credit limits and dunning
// blocks in the company by SAP customer number (A008): those the load
// plans to take over against the limits and the blocks until released
// (collections' LastKeyDate) of the partners runs loaded (ids), each
// shown where either side has any: `Credit limits` with the customers
// with differences (amount and next review date), `Credit limits in
// <currency> total`, and `Dunning blocks` with the customers with
// differences (the reason).
func (rc *reconciler) customerCredit(ctx context.Context, s companyScope, ids []uuid.UUID) error {
	limits, err := rc.e.Credit.Limits(ctx, s.le, ids)
	if err != nil {
		return fmt.Errorf("integration: reconcile the customers' credit limits in company %s: %w", s.cc, err)
	}
	blocks, err := rc.e.Dunning.Blocks(ctx, s.le, ids)
	if err != nil {
		return fmt.Errorf("integration: reconcile the customers' dunning blocks in company %s: %w", s.cc, err)
	}
	sapLimits, platformLimits, sapBlocks, platformBlocks := map[string]string{}, map[string]string{}, map[string]string{}, map[string]string{}
	var sapTotal, platformTotal money.Minor
	for _, c := range rc.customers.planned {
		if l, ok := c.limits[s.cc]; ok {
			sapLimits[c.kunnr], sapTotal = limitText(s.format(l.amount), l.nextReview, true), sapTotal+l.amount
		}
		if b, ok := c.blocks[s.cc]; ok {
			sapBlocks[c.kunnr] = b
		}
	}
	for kunnr, id := range rc.customers.loaded {
		if l, ok := limits[id]; ok {
			platformLimits[kunnr] = limitText(s.format(l.Amount), l.NextReview, l.Active)
			platformTotal += l.Amount
		}
		if b, ok := blocks[id]; ok {
			platformBlocks[kunnr] = b
		}
	}
	rc.compareKeyed(s.cc, "Credit limits", "customers", "customer ", sapLimits, platformLimits)
	if len(sapLimits) > 0 || len(platformLimits) > 0 {
		rc.add(s.cc, "Credit limits in "+s.cur+" total", s.format(sapTotal), s.format(platformTotal), sapTotal == platformTotal)
	}
	rc.compareKeyed(s.cc, "Dunning blocks", "customers", "customer ", sapBlocks, platformBlocks)
	return nil
}

// limitText is a credit limit as a difference shows it: its amount, its
// next review date, and that it waits for its approval when it is not
// active.
func limitText(amount string, next *time.Time, active bool) string {
	text := "limit " + amount
	if next != nil {
		text += ", next review " + next.Format(time.DateOnly)
	}
	if !active {
		text += ", pending"
	}
	return text
}
