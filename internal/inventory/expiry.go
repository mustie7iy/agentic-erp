package inventory

import (
	"fmt"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
)

// An expired batch's check at goods issue (S2f3; ADR-0082 As built S2f3):
// a company whose configuration checks batch expiry
// (companies[].batches.expiry_check, off by default) refuses an issue to a
// customer or to consumption, the movement types marked expiry (601 and
// its partial goods issues, 201), from a batch whose expiry date is before
// the posting's day, the company's day the document is dated. A batch
// expiring on that day is still issued, and one with no expiry date is
// never refused. Expired stock always leaves by the movements not marked:
// a scrapping (551), a transfer to blocked stock or another location, a
// return to the supplier, a count or a reversal. A batch's dates never
// change (receiptBatches), so the check reads them before the posting's
// locks and nothing it reads can change under them.

// expiredBatches refuses the first item, in the items' order, that issues
// from a batch expired before day (422 inventory.batch_expired, naming
// items[k].<field>, the batch and its expiry date), when the movement type
// is checked and the company checks batch expiry; r.batches holds every
// batch the items name.
func expiredBatches(mt movementType, items []ItemInput, field string, r refs, c companyOf) error {
	if !mt.expiry || !c.co.ChecksBatchExpiry() {
		return nil
	}
	for k, it := range items {
		if it.BatchID == nil {
			continue
		}
		b := r.batches[*it.BatchID]
		if b.ExpiryDate == nil || !b.ExpiryDate.Before(c.day.Date) {
			continue
		}
		m := r.materials[it.MaterialID]
		return problem.Invalid("inventory.batch_expired", fmt.Sprintf("items[%d].%s", k, field), "Batch "+b.Number+" of material "+m.Number+
			" expired on "+b.ExpiryDate.Format(time.DateOnly)+", before "+c.day.Date.Format(time.DateOnly)+", today in company "+c.le.Code+
			", which issues no expired batch to a customer, to consumption or to another plant or company: it is scrapped (551) or moved to blocked stock (344).")
	}
	return nil
}
