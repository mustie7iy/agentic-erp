package materials

import (
	"maps"
	"slices"

	"github.com/google/uuid"
)

// A material's planned delivery time at a plant (ADR-0084 As built S2l2,
// ADR-0082 As built S2l2; SAP MARC's PLIFZ, from memory): the calendar
// days an order of it takes to arrive there, one to 999 (the contract's
// bounds and plant_data_planned_delivery_days_check), set on the plant
// as its status is, through a material change approved as the plant's
// other fields are. The planning run dates its proposals of the material
// at the plant back from the day each is needed by it; nothing else
// reads it.

// keptDeliveries are the plants a change gives the material with the
// planned delivery time each one that names none keeps: its plant's, none
// for a plant the material is not at; only an explicit null removes one,
// so a change of a plant's storage locations or status never removes it
// unseen.
func keptDeliveries(m Material, plants []PlantInput) []PlantInput {
	out := make([]PlantInput, len(plants))
	for i, p := range plants {
		if have, ok := m.Plant(p.PlantID); ok && p.KeepPlannedDelivery {
			p.PlannedDeliveryDays = have.PlannedDeliveryDays
		}
		p.KeepPlannedDelivery = false
		out[i] = p
	}
	return out
}

// days is a planned delivery time as a change compares it: 0 for none.
func days(d *int32) int32 {
	if d == nil {
		return 0
	}
	return *d
}

// deliveries are the view's plants with a planned delivery time, as the
// audit names them: the days by plant id.
func (v view) deliveries() map[uuid.UUID]int32 {
	out := map[uuid.UUID]int32{}
	for _, id := range slices.SortedFunc(maps.Keys(v.Plants), byBytes) {
		if d := v.Plants[id].Delivery; d != 0 {
			out[id] = d
		}
	}
	return out
}
