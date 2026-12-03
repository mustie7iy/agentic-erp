package procurement

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// TestCatalogItemWithoutAPrice: an item none of whose periods covers a
// day is broken data, reported naming the item and the day, never priced
// at nothing.
func TestCatalogItemWithoutAPrice(t *testing.T) {
	from := time.Date(2026, 6, 16, 0, 0, 0, 0, time.UTC)
	c := CatalogItem{ID: uuid.Must(uuid.NewV7()), Prices: []CatalogPrice{{ValidFrom: &from, UnitPrice: 48000}}}
	if _, err := c.on(from.AddDate(0, 0, -1)); err == nil || !strings.Contains(err.Error(), "no price valid on 2026-06-15") {
		t.Errorf("got %v, want the item without a price on 2026-06-15", err)
	}
	if got, err := c.on(from); err != nil || got.UnitPrice != 48000 || !got.PricedOn.Equal(from) {
		t.Errorf("got %v on %v (%v), want 48000 on %v", got.UnitPrice, got.PricedOn, err, from)
	}
}
