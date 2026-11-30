package inventory_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/inventory"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
)

// expiryEnv is batchSetup's with company 2000 checking batch expiry or
// not (S2f3), and the sealant's batches OLD, expired a month ago, and
// GOOD, expiring in a year, 10 EA of each received at S1 (501), and L2,
// which never expires, 5 EA. Its dates are about a month from the host's
// day either way, so no company's time zone moves them across it.
type expiryEnv struct {
	batchEnv
	old, good, expiredOn string
}

func expirySetup(t *testing.T, check bool) expiryEnv {
	t.Helper()
	return expirySetupWith(t, func(c *config.Config) { c.Company("2000").Batches.ExpiryCheck = check })
}

// expirySetupWith is expirySetup under the configuration configure sets
// besides.
func expirySetupWith(t *testing.T, configure func(*config.Config)) expiryEnv {
	t.Helper()
	e := batchEnv{env: setupConfigured(t, func(c *config.Config) {
		valued(c)
		c.Company("2000").AccountDetermination.Inventory[0].CostOfGoodsSold = "515000" // a delivery's goods issue posts to it
		configure(c)
	}, batchPerms...)}
	e.sealant = e.batchMaterial(t, "Thread sealant")
	e.l2 = e.batch(t, e.sealant, "L2", "2026-11-10", "")["id"].(string)
	today := time.Now().UTC()
	day := func(months int) string { return today.AddDate(0, months, 0).Format(time.DateOnly) }
	x := expiryEnv{batchEnv: e, expiredOn: day(-1)}
	x.old = e.batch(t, e.sealant, "OLD", day(-3), x.expiredOn)["id"].(string)
	x.good = e.batch(t, e.sealant, "GOOD", day(-3), day(12))["id"].(string)
	e.post(t, "501", e.of(x.old, "10", nil), e.of(x.good, "10", nil), e.of(e.l2, "5", nil))
	return x
}

// TestBatchExpiryAtIssue (S2f3): where the company checks batch expiry, an
// issue to a cost center (201) from a batch expired before today is
// refused, naming the item's batch, the batch and its expiry date, and
// moves nothing, though the batch holds the quantity; the same quantity
// leaves from a batch that has not expired, or never expires. Expired
// stock still leaves by a scrapping (551), a transfer (311, 344) and a
// reversal of its receipt (502); it is still received (501).
func TestBatchExpiryAtIssue(t *testing.T) {
	e := expirySetup(t, true)
	center := map[string]any{"cost_center_id": e.c1}
	status, p, _ := e.Do("POST", docs, body(t, "201", e.of(e.good, "1", center), e.of(e.old, "2", center)), "")
	if status != 422 || p["code"] != "inventory.batch_expired" || field(p) != "items[1].batch_id" {
		t.Errorf("an issue from OLD: got %d %v %v, want 422 inventory.batch_expired naming items[1].batch_id", status, p["code"], field(p))
	}
	if d, _ := p["detail"].(string); !strings.Contains(d, "Batch OLD of material ") || !strings.Contains(d, "expired on "+e.expiredOn) {
		t.Errorf("the refusal's detail: got %q, want batch OLD and its expiry date %s", d, e.expiredOn)
	}
	if batched, _ := e.byBatch(t); batched != "S1 GOOD 10, S1 L2 5, S1 OLD 10" {
		t.Errorf("stock by batch after the refusal: got %q, want nothing moved", batched)
	}
	if got := batchLines(e.post(t, "201", e.of(e.good, "2", center), e.of(e.l2, "2", center))); got != "1:GOOD:-2 2:L2:-2" {
		t.Errorf("the same quantity from GOOD and L2: got %s, want both issued", got)
	}
	receipt := e.post(t, "501", e.of(e.old, "3", nil))
	e.post(t, "551", e.of(e.old, "2", center))
	e.post(t, "311", e.of(e.old, "2", map[string]any{"to_storage_location_id": e.s2}))
	e.post(t, "344", e.of(e.old, "1", nil))
	_, tag := e.Must(200, "GET", docs+"/"+receipt["id"].(string), "", "")
	if reversal, _ := e.Must(200, "POST", docs+"/"+receipt["id"].(string)+":reverse", "", tag); batchLines(reversal) != "1:OLD:-3" {
		t.Errorf("the reversal of OLD's receipt: got %s, want its 3 out again", batchLines(reversal))
	}
	if batched, _ := e.byBatch(t); batched != "S1 GOOD 8, S1 L2 3, S1 OLD 5, S2 OLD 2" {
		t.Errorf("unrestricted stock by batch: got %q, want OLD scrapped, moved to S2 and to blocked stock, and its receipt reversed", batched)
	}
}

// TestBatchExpiryOff (S2f3): a company that does not check batch expiry,
// the default, issues from an expired batch as from any other.
func TestBatchExpiryOff(t *testing.T) {
	e := expirySetup(t, false)
	if got := batchLines(e.post(t, "201", e.of(e.old, "2", map[string]any{"cost_center_id": e.c1}))); got != "1:OLD:-2" {
		t.Errorf("an issue from OLD: got %s, want it issued", got)
	}
}

// TestDeliveryBatchExpiry (S2f3): a delivery's goods issue (601) naming an
// expired batch by number is refused naming the item's batch_number, and
// posts nothing; naming a good one it posts. Shipping's tests post the
// delivery's goods issue and its parts through the API.
func TestDeliveryBatchExpiry(t *testing.T) {
	e := expirySetup(t, true)
	h := endpoints(t)
	item := func(batch string) inventory.DeliveryItem {
		return inventory.DeliveryItem{MaterialID: uuid.MustParse(e.sealant), PlantID: e.p1, StorageLocationID: e.s1, Quantity: "1", Unit: "EA", Batch: batch}
	}
	issue := func(items ...inventory.DeliveryItem) (inventory.Document, error) {
		var d inventory.Document
		err := e.inRequest(t, func(ctx context.Context) error {
			var err error
			d, err = h.IssueForDelivery(ctx, "OD1", items)
			return err
		})
		return d, err
	}
	var p *problem.Problem
	if _, err := issue(item("GOOD"), item("OLD")); !errors.As(err, &p) || p.Code != "inventory.batch_expired" || len(p.Errors) != 1 ||
		p.Errors[0].Field != "items[1].batch_number" {
		t.Errorf("a goods issue from OLD: got %v, want inventory.batch_expired naming items[1].batch_number", err)
	}
	if d, err := issue(item("GOOD")); err != nil || len(d.Lines) != 1 || d.MovementType != "601" {
		t.Errorf("a goods issue from GOOD: got %v %v, want one 601 line", d, err)
	}
	ctx := context.Background()
	if _, err := h.IssueForDelivery(ctx, "OD1", []inventory.DeliveryItem{item("GOOD")}); err == nil {
		t.Error("a goods issue outside a unit of work: got nil error, want an error")
	}
	if _, err := h.IssueForIntercompany(ctx, "PO1", []inventory.DeliveryItem{item("GOOD")}); err == nil {
		t.Error("an intercompany goods issue outside a unit of work: got nil error, want an error")
	}
}
