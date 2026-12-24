package procurement

import (
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
)

// TestSettableRefusesIntercompany (V381, review round 1): an intercompany
// order's item is not set delivery completed by hand, its supplying
// plant shipping the order whole; another order's item is.
func TestSettableRefusesIntercompany(t *testing.T) {
	plant := uuid.New()
	for _, c := range []struct {
		name  string
		plant *uuid.UUID
		want  string // the problem code; empty: settable
	}{
		{"an intercompany order", &plant, "procurement.intercompany_delivery_completed"},
		{"a supplier's order", nil, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			err := settable(PurchaseOrder{DocumentNumber: "4500000001", SupplyingPlantID: c.plant, Items: []Item{{No: 1}}}, 1, true)
			var p *problem.Problem
			switch {
			case c.want == "" && err != nil:
				t.Errorf("got %v, want no error", err)
			case c.want != "" && (!errors.As(err, &p) || p.Code != c.want):
				t.Errorf("got %v, want %s", err, c.want)
			}
		})
	}
}
