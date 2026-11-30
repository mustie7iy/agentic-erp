package inventory

import (
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/materials"
)

// TestReceiptTypes (S1c4): each receipt item's stock type, its own or its
// material's plant's, unrestricted at a plant that does not inspect; a
// type none of the three is the caller's error (the contract's enum keeps
// it out), and a serial-managed material goes into unrestricted stock
// alone.
func TestReceiptTypes(t *testing.T) {
	inspected, plain, serial, p1, p2 := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	r := refs{materials: map[uuid.UUID]materials.Material{
		inspected: {ID: inspected, Number: "M1", Plants: []materials.Plant{{PlantID: p1, ReceiptsToQualityInspection: true}, {PlantID: p2}}},
		plain:     {ID: plain, Number: "M2", Plants: []materials.Plant{{PlantID: p1}}},
		serial:    {ID: serial, Number: "M3", SerialManaged: true, Plants: []materials.Plant{{PlantID: p1}}},
	}}
	got, err := receiptTypes([]OrderItem{{MaterialID: inspected, PlantID: p1}, {MaterialID: inspected, PlantID: p2}, {MaterialID: plain, PlantID: p1},
		{MaterialID: plain, PlantID: p1, StockType: Blocked}, {MaterialID: inspected, PlantID: p1, StockType: Unrestricted}, {MaterialID: serial, PlantID: p1}}, r)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := strings.Join(got, " "), "quality_inspection unrestricted unrestricted blocked unrestricted unrestricted"; got != want {
		t.Errorf("the items' stock types: got %s, want %s", got, want)
	}
	for _, c := range []struct {
		name string
		item OrderItem
		want string
	}{
		{"a type of none of the three", OrderItem{MaterialID: plain, PlantID: p1, StockType: "restricted"}, `names stock type "restricted"`},
		{"a serial-managed material into quality inspection", OrderItem{MaterialID: serial, PlantID: p1, StockType: QualityInspection}, "inventory.serial_not_supported"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if _, err := receiptTypes([]OrderItem{c.item}, r); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("got %v, want an error naming %s", err, c.want)
			}
		})
	}
}
