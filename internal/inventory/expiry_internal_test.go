package inventory

import (
	"errors"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/materials"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// TestExpiryMovementTypes (S2f3): the movement types an expired batch is
// refused by are the issues to a customer and to consumption, 201 and
// 601 (whose partial goods issues are 601s too); a scrapping, transfer,
// return to the supplier, count or reversal never is, so a type added
// later is held to the choice.
func TestExpiryMovementTypes(t *testing.T) {
	var checked []string
	for _, code := range slices.Sorted(maps.Keys(movementTypes)) {
		if movementTypes[code].expiry {
			checked = append(checked, code)
		}
	}
	if want := []string{"201", "351", "601", "643"}; !slices.Equal(checked, want) {
		t.Errorf("the movement types checked for expiry: got %v, want %v", checked, want)
	}
}

// TestExpiredBatches (S2f3): on the posting's day a batch expiring that
// day or later, or never, is issued, and one that expired the day before
// is refused naming its item's field, its number and both dates; a company
// that does not check, or a movement type that is not checked, refuses
// nothing.
func TestExpiredBatches(t *testing.T) {
	day := time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC)
	m := materials.Material{ID: uuid.New(), Number: "M-1"}
	batch := func(number string, expires *time.Time) Batch {
		return Batch{ID: uuid.New(), MaterialID: m.ID, Number: number, ExpiryDate: expires}
	}
	yesterday, today := day.AddDate(0, 0, -1), day
	expired, lastDay, never := batch("B-OLD", &yesterday), batch("B-DAY", &today), batch("B-NEVER", nil)
	r := refs{materials: map[uuid.UUID]materials.Material{m.ID: m},
		batches: map[uuid.UUID]Batch{expired.ID: expired, lastDay.ID: lastDay, never.ID: never}}
	item := func(b *Batch) ItemInput {
		it := ItemInput{MaterialID: m.ID}
		if b != nil {
			it.BatchID = &b.ID
		}
		return it
	}
	checking := companyOf{le: tenancy.Entity{Code: "2000"}, co: &config.Company{Batches: config.CompanyBatches{ExpiryCheck: true}},
		day: config.CompanyDay{Date: day}}
	usable := []ItemInput{item(nil), item(&lastDay), item(&never)}
	if err := expiredBatches(movementTypes["201"], usable, "batch_id", r, checking); err != nil {
		t.Errorf("no batch, one expiring today and one never expiring: got %v, want none refused", err)
	}
	err := expiredBatches(movementTypes["601"], append(usable, item(&expired)), "batch_number", r, checking)
	var p *problem.Problem
	switch {
	case !errors.As(err, &p):
		t.Fatalf("a batch expired yesterday: got %v, want a problem", err)
	case p.Code != "inventory.batch_expired" || len(p.Errors) != 1 || p.Errors[0].Field != "items[3].batch_number":
		t.Errorf("a batch expired yesterday: got %s %v, want inventory.batch_expired naming items[3].batch_number", p.Code, p.Errors)
	case p.Detail != "Batch B-OLD of material M-1 expired on 2026-11-28, before 2026-11-29, today in company 2000, which issues no expired batch "+
		"to a customer, to consumption or to another plant or company: it is scrapped (551) or moved to blocked stock (344).":
		t.Errorf("the refusal's detail: got %q, want the batch, its expiry date and the day", p.Detail)
	}
	for name, c := range map[string]struct {
		mt string
		co companyOf
	}{
		"a scrapping":                       {"551", checking},
		"a transfer to blocked stock":       {"344", checking},
		"a company that does not check":     {"201", companyOf{co: &config.Company{}, day: checking.day}},
		"a company the configuration lacks": {"601", companyOf{day: checking.day}},
	} {
		t.Run(name, func(t *testing.T) {
			if err := expiredBatches(movementTypes[c.mt], []ItemInput{item(&expired)}, "batch_id", r, c.co); err != nil {
				t.Errorf("got %v, want nothing refused", err)
			}
		})
	}
}

// TestBatchNotSupported (S2f): a movement type that carries no batch (a
// count's 701) refuses a batch-managed material, naming its material;
// every other movement type carries batches since S2f4.
func TestBatchNotSupported(t *testing.T) {
	m := materials.Material{ID: uuid.New(), Number: "M-1", BatchManaged: true}
	err := batchOf("items[0].", ItemInput{MaterialID: m.ID}, movementTypes["701"], m, refs{})
	var p *problem.Problem
	if !errors.As(err, &p) || p.Code != "inventory.batch_not_supported" {
		t.Fatalf("a count's 701 of a batch-managed material: got %v, want inventory.batch_not_supported", err)
	}
	if len(p.Errors) != 1 || p.Errors[0].Field != "items[0].material_id" {
		t.Errorf("the refusal's fields: got %v, want items[0].material_id", p.Errors)
	}
}
