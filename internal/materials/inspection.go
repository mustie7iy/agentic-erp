package materials

import (
	"fmt"
	"maps"
	"slices"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
)

// Receipts into quality inspection (ADR-0082 As built S1c4; SAP MARC's
// INSMK, "post to inspection stock", from memory): a material at a plant
// may send its purchase order goods receipts that name no stock type into
// quality inspection stock, where they are not available until a person
// releases them (321). It is set on the plant as its status is (S1a5),
// through a material change approved as the plant's other fields are, and
// read by inventory's receipt of an order's stock items. A serial-managed
// material's serial numbers are not held by stock type yet (S1c3), so its
// receipts go into unrestricted stock alone and its plants do not send
// them into quality inspection.

// keptInspection are the plants a change gives the material with what
// each one that does not say keeps: whether its plant sends receipts into
// quality inspection, false for a plant the material is not at.
func keptInspection(m Material, plants []PlantInput) []PlantInput {
	out := make([]PlantInput, len(plants))
	for i, p := range plants {
		if have, ok := m.Plant(p.PlantID); ok && p.KeepQualityInspection {
			p.QualityInspection = have.ReceiptsToQualityInspection
		}
		p.KeepQualityInspection = false
		out[i] = p
	}
	return out
}

// checkInspection refuses a plant of a serial-managed material that sends
// its receipts into quality inspection (422 materials.inspection_not_supported
// naming plants[i].receipts_to_quality_inspection).
func checkInspection(serialManaged bool, plants []PlantInput) error {
	if !serialManaged {
		return nil
	}
	for i, p := range plants {
		if p.QualityInspection {
			return problem.Invalid("materials.inspection_not_supported", fmt.Sprintf("plants[%d].receipts_to_quality_inspection", i),
				"A serial-managed material's receipts go into unrestricted stock: its serial numbers are not held by stock type yet.")
		}
	}
	return nil
}

// inspected are the view's plants that send their receipts into quality
// inspection, in the order its plants are read in, as the audit names them.
func (v view) inspected() []uuid.UUID {
	out := []uuid.UUID{}
	for _, id := range slices.SortedFunc(maps.Keys(v.Plants), byBytes) {
		if v.Plants[id].Inspection {
			out = append(out, id)
		}
	}
	return out
}
