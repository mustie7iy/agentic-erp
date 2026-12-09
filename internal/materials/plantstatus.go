package materials

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
)

// A material's status at a plant (ADR-0082 As built S1a5; SAP MARC's
// MMSTA and MMSTD with T141's per-function messages, from memory): one of
// the configuration's plant statuses (materials.plant_statuses), set on
// the plant as its storage locations are, through a material change
// approved as the plant's other fields are, and in force from its
// valid-from day, the plant company's day, or at once when it names none.
// The status refuses what the configuration says it refuses: a new
// purchase order item of the material at the plant, a new sales order
// item delivered from it, the planning run of the plant proposing for it.
// Each of those contexts asks here (Blocks, Blocking) in its own check of
// a new item or of the run's materials; documents made before stay as
// they are, so what was ordered is still received and issued.

// plantView is a plant as a change compares it: its storage locations in
// the order they are read in, the material's status there and its
// planned delivery time in days (As built S2l2; 0 for none).
type plantView struct {
	Locations         []uuid.UUID
	Status, ValidFrom string
	Delivery          int32
	// Inspection sends the plant's receipts into quality inspection
	// (As built S1c4).
	Inspection bool
}

// equal reports whether two plants are alike.
func (p plantView) equal(o plantView) bool {
	return p.Status == o.Status && p.ValidFrom == o.ValidFrom && p.Delivery == o.Delivery && p.Inspection == o.Inspection &&
		slices.Equal(p.Locations, o.Locations)
}

// statuses are the view's plants with a status, as the audit names them:
// the status by plant id, with its valid-from day when it has one.
func (v view) statuses() map[uuid.UUID]map[string]string {
	out := map[uuid.UUID]map[string]string{}
	for _, id := range slices.SortedFunc(maps.Keys(v.Plants), byBytes) {
		if p := v.Plants[id]; p.Status != "" {
			out[id] = map[string]string{"status": p.Status, "status_valid_from": p.ValidFrom}
		}
	}
	return out
}

// nullable is s, nil when it is empty: an event's absent value.
func nullable(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// checkPlantStatuses checks the statuses a request gives its plants: each
// one of the configuration's plant statuses (422
// materials.unknown_plant_status naming plants[i].status), and a
// valid-from day only with a status (422 materials.invalid_plant_status
// naming plants[i].status_valid_from).
func checkPlantStatuses(lists config.Materials, plants []PlantInput) error {
	for i, p := range plants {
		field := fmt.Sprintf("plants[%d]", i)
		if p.Status == "" && p.StatusValidFrom != "" {
			return problem.Invalid("materials.invalid_plant_status", field+".status_valid_from", "A valid-from day is given with the plant's status.")
		}
		if _, ok := lists.PlantStatus(p.Status); p.Status != "" && !ok {
			return problem.Invalid("materials.unknown_plant_status", field+".status", "Plant status "+p.Status+
				" is not one of the configuration's (materials.plant_statuses).")
		}
	}
	return nil
}

// keptStatuses are the plants a change gives the material with the
// status each one that names none keeps: its plant's, with its valid-from
// day, none for a plant the material is not at; only an explicit null
// lifts a status, so a change of a plant's storage locations never lifts
// one unseen. A plant's planned delivery time is kept alike (As built
// S2l2): only an explicit null removes it. A valid-from day without a
// status value is refused (422 materials.invalid_plant_status naming
// plants[i].status_valid_from).
func keptStatuses(m Material, plants []PlantInput) ([]PlantInput, error) {
	out := make([]PlantInput, len(plants))
	for i, p := range plants {
		if p.KeepStatus && p.StatusValidFrom != "" {
			return nil, problem.Invalid("materials.invalid_plant_status", fmt.Sprintf("plants[%d].status_valid_from", i),
				"A valid-from day is given with the plant's status.")
		}
		have, ok := m.Plant(p.PlantID)
		if ok && p.KeepStatus {
			p.Status, p.StatusValidFrom = have.Status, have.StatusValidFrom
		}
		if ok && p.KeepPlannedDelivery {
			p.PlannedDeliveryDays = have.PlannedDeliveryDays
		}
		p.KeepStatus, p.KeepPlannedDelivery = false, false
		out[i] = p
	}
	return out, nil
}

// changedPlants checks the plants a change gives the material as a
// creation's are (checkPlants), their statuses against the active
// configuration, and answers each plant's company.
func (e *Endpoints) changedPlants(ctx context.Context, plants []PlantInput) (map[uuid.UUID]uuid.UUID, error) {
	doc, err := e.settings(ctx)
	if err != nil {
		return nil, err
	}
	if err := checkPlantStatuses(doc.Materials, plants); err != nil {
		return nil, err
	}
	return e.checkPlants(ctx, plants)
}

// StatusAt is the material's status at the plant in force on day, a
// company's day at midnight UTC: its code, "" when it has none there, is
// not extended to the plant, or the status is valid from a later day.
func (m Material) StatusAt(plant uuid.UUID, day time.Time) string {
	p, ok := m.Plant(plant)
	if !ok || p.Status == "" || (p.StatusValidFrom != "" && p.StatusValidFrom > day.Format(time.DateOnly)) {
		return ""
	}
	return p.Status
}

// Blocks is the configured plant status that refuses the function (a
// config.Function constant) for the material at the plant on day, ok =
// false when its status there, if any in force, does not. A status the
// configuration no longer lists blocks nothing; it cannot be removed once
// activated, so a stored one is listed.
func (m Material) Blocks(plant uuid.UUID, function string, day time.Time, lists config.Materials) (config.PlantStatus, bool) {
	code := m.StatusAt(plant, day)
	if code == "" {
		return config.PlantStatus{}, false
	}
	s, ok := lists.PlantStatus(code)
	return s, ok && s.Blocks(function)
}

// Blocking is Blocks for a caller that has not read the configuration or
// its day: both are read only when the material has a status at the
// plant, so a material without one costs no read. day is the plant
// company's day, as the caller judges its document by.
func Blocking(ctx context.Context, docs config.Documents, m Material, plant uuid.UUID, function string,
	day func(context.Context) (time.Time, error)) (config.PlantStatus, bool, error) {
	if p, ok := m.Plant(plant); !ok || p.Status == "" {
		return config.PlantStatus{}, false, nil
	}
	d, err := day(ctx)
	if err != nil {
		return config.PlantStatus{}, false, err
	}
	doc, _, err := docs.Document(ctx)
	if err != nil {
		return config.PlantStatus{}, false, fmt.Errorf("materials: plant statuses: %w", err)
	}
	s, blocked := m.Blocks(plant, function, d, doc.Materials)
	return s, blocked, nil
}

// BlockedText is a refusal's text for a new document of the material that
// its plant status refuses: the material, the status's code and
// description, and the function.
func (m Material) BlockedText(s config.PlantStatus, function string) string {
	return m.BlockedAt(s, "the plant", function, "documents made before keep it")
}

// BlockedAt is a refusal's text naming the material, the status's code
// and description, where it stands, the function refused and what is
// still allowed (BlockedText's, and a goods movement's: As built V330).
func (m Material) BlockedAt(s config.PlantStatus, where, function, still string) string {
	return fmt.Sprintf("Material %s has status %s (%s) at %s, which refuses %s; %s.", m.Number, s.Code, s.Description, where, function, still)
}

// plantStatusAPI is the plant's status as the API gives it, described
// and with what it refuses by the active configuration; absent when the
// plant has none.
func plantStatusAPI(p Plant, lists config.Materials) gen.OptMaterialPlantStatus {
	if p.Status == "" {
		return gen.OptMaterialPlantStatus{}
	}
	s, _ := lists.PlantStatus(p.Status) // a status is never removed once activated: a stored one is configured
	return gen.NewOptMaterialPlantStatus(gen.MaterialPlantStatus{Code: p.Status, Description: s.Description, ValidFrom: optDay(p.StatusValidFrom),
		Blocks: s.Blocked()})
}

// dayText is a request's day as the context keeps it, YYYY-MM-DD, "" when
// absent.
func dayText(d gen.OptDate) string {
	if !d.Set {
		return ""
	}
	return d.Value.Format(time.DateOnly)
}

// optDay is a kept day as the API gives it, absent when "".
func optDay(s string) gen.OptDate {
	d, err := time.Parse(time.DateOnly, s)
	if err != nil {
		return gen.OptDate{} // "" (none); a stored day is a date, so nothing else fails
	}
	return gen.NewOptDate(d)
}
