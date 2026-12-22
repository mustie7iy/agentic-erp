package materials

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/authz"
	"github.com/mustie7iy/agentic-erp/internal/platform/clock"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/platform/uom"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// PlantInput is a plant a request extends a material to, with the storage
// locations it is kept in there and the material's status there (As built
// S1a5; "" for none) in force from StatusValidFrom (YYYY-MM-DD; "" at
// once). KeepStatus is a request that names no status: a change keeps the
// one the plant has (keptStatuses), a creation gives it none.
// PlannedDeliveryDays is the material's planned delivery time there (As
// built S2l2; nil for none), kept alike when KeepPlannedDelivery
// (keptStatuses).
// QualityInspection sends the plant's purchase order receipts that name no
// stock type into quality inspection (As built S1c4);
// KeepQualityInspection is a request that does not say: a change keeps
// what the plant has (keptInspection), a creation gives it false.
type PlantInput struct {
	PlantID               uuid.UUID
	StorageLocations      []uuid.UUID
	Status                string
	StatusValidFrom       string
	KeepStatus            bool
	PlannedDeliveryDays   *int32
	KeepPlannedDelivery   bool
	QualityInspection     bool
	KeepQualityInspection bool
}

// UnitInput is an alternative unit a request gives a material, with one
// of its dimensions, weights and GTIN (S1a3).
type UnitInput struct {
	Code                   string
	Numerator, Denominator int32
	Measures               Measures
}

// Input is a material as a request creates it (ADR-0082 §4).
type Input struct {
	LegalEntityID uuid.UUID
	// Description is the default description, in DescriptionLanguage
	// (DefaultLanguage when empty); Descriptions are the further ones
	// (S1a2).
	Description         string
	DescriptionLanguage string
	Descriptions        []Description
	BaseUnit            string
	// BaseMeasures are one of the base unit's dimensions, weights and
	// GTIN (S1a3).
	BaseMeasures Measures
	Type         string
	Group        string
	Plants       []PlantInput
	Units        []UnitInput
	// BatchManaged manages the material in batches (As built S2f).
	BatchManaged bool
	// SerialManaged gives the material a serial number profile (As built
	// S2g).
	SerialManaged bool
	// Reason is the creator's, kept on the create change.
	Reason string
	// ConfirmDuplicate creates the material though others have its
	// description (ADR-0082 §9).
	ConfirmDuplicate bool
}

// company is the company whose range numbers a material, one the caller
// may act in (422 request.reference_not_found naming legal_entity_id).
func (e *Endpoints) company(ctx context.Context, id uuid.UUID) (tenancy.Entity, error) {
	access, err := authz.Companies(ctx)
	if err != nil {
		return tenancy.Entity{}, fmt.Errorf("materials: company access for legal entity %s: %w", id, err)
	}
	le, ok, err := e.LegalEntities.Entity(ctx, id)
	if err != nil {
		return tenancy.Entity{}, fmt.Errorf("materials: legal entity %s: %w", id, err)
	}
	if !ok || !access.Allows(id) {
		return tenancy.Entity{}, problem.ReferenceNotFound("legal_entity_id", "legal entity", "no legal entity with this id that you can access")
	}
	return le, nil
}

// number draws a material's number from the company's material range of
// the fiscal year of the company's date today, in its time zone
// (ADR-0082 §6).
func (e *Endpoints) number(ctx context.Context, le tenancy.Entity, doc *config.Config) (string, error) {
	day, err := doc.CompanyDay(le.Code, clock.Now(e.Now))
	if err != nil {
		return "", fmt.Errorf("materials: today in company %s: %w", le.Code, err)
	}
	year, err := e.Calendar.FiscalYear(ctx, le.ID, day.Date)
	if err != nil {
		return "", fmt.Errorf("materials: fiscal year of %s in company %s: %w", day.Date.Format(time.DateOnly), le.Code, err)
	}
	n, err := e.Numbers.Next(ctx, le.ID, NumberRange, year)
	if err != nil {
		return "", fmt.Errorf("materials: number a material in company %s: %w", le.Code, err)
	}
	return n, nil
}

// knownUnits refuses a unit of measure that is neither a standard one nor
// one of the tenant's own (422 materials.unknown_unit naming its field),
// and a retired one of the tenant's that the material does not already
// have (422 materials.unit_retired; As built V336). fields name each
// code's field, in the request's order; has are the units the material
// has, none for a new one.
func knownUnits(ctx context.Context, tx pgx.Tx, codes, fields, has []string) error {
	units, err := uom.Lookup(ctx, tx, codes)
	if err != nil {
		return fmt.Errorf("materials: %w", err)
	}
	for i, c := range codes {
		u, ok := units[c]
		switch {
		case !ok:
			return problem.Invalid("materials.unknown_unit", fields[i], c+" is not a unit of measure.")
		case u.Retired && !slices.Contains(has, c):
			return problem.Invalid("materials.unit_retired", fields[i], "Unit "+c+" is retired: a material keeps it, none is given it anew.")
		}
	}
	return nil
}

// checkUnits checks a material's alternative units: known units other
// than the base unit, each once. Their factors' range, 1 to 1,000,000, is
// the contract's and the database's. has are the units the material has
// (knownUnits).
func checkUnits(ctx context.Context, tx pgx.Tx, base string, units []UnitInput, has []string) error {
	codes, fields := []string{base}, []string{"base_unit"}
	seen := map[string]bool{}
	for i, u := range units {
		field := fmt.Sprintf("alternative_units[%d].unit", i)
		switch {
		case u.Code == base:
			return problem.Invalid("materials.base_unit_conversion", field, u.Code+" is the base unit, which converts to itself; give only other units.")
		case seen[u.Code]:
			return problem.Invalid("materials.duplicate_unit", field, u.Code+" is given twice.")
		}
		seen[u.Code] = true
		codes, fields = append(codes, u.Code), append(fields, field)
	}
	return knownUnits(ctx, tx, codes, fields, has)
}

// checkPlants checks the plants a request extends a material to: each an
// active plant of a company the caller may act in, given once, and each
// of its storage locations an active storage location under it, given
// once. It answers each plant's company, by plant.
func (e *Endpoints) checkPlants(ctx context.Context, plants []PlantInput) (map[uuid.UUID]uuid.UUID, error) {
	access, err := authz.Companies(ctx)
	if err != nil {
		return nil, fmt.Errorf("materials: company access for plants: %w", err)
	}
	var ids []uuid.UUID
	for _, p := range plants {
		ids = append(append(ids, p.PlantID), p.StorageLocations...)
	}
	units, err := e.LegalEntities.OrgUnits(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("materials: %d plants and storage locations: %w", len(ids), err)
	}
	companies, seen := map[uuid.UUID]uuid.UUID{}, map[uuid.UUID]bool{}
	for i, p := range plants {
		field := fmt.Sprintf("plants[%d].plant_id", i)
		u, ok := units[p.PlantID]
		switch {
		case !ok || u.Kind != kindPlant || u.Status != tenancy.Active || !access.Allows(u.LegalEntityID):
			return nil, problem.Invalid("materials.plant_invalid", field, "No active plant with this id in a company you can access.")
		case companies[p.PlantID] != uuid.Nil:
			return nil, problem.Invalid("materials.duplicate_plant", field, "Plant "+u.Code+" is given twice.")
		}
		companies[p.PlantID] = u.LegalEntityID
		for j, s := range p.StorageLocations {
			field := fmt.Sprintf("plants[%d].storage_location_ids[%d]", i, j)
			l, ok := units[s]
			switch {
			case !ok || l.Kind != kindStorageLocation || l.Status != tenancy.Active || l.ParentID == nil || *l.ParentID != p.PlantID:
				return nil, problem.Invalid("materials.storage_location_invalid", field, "No active storage location with this id under plant "+u.Code+".")
			case seen[s]:
				return nil, problem.Invalid("materials.duplicate_storage_location", field, "Storage location "+l.Code+" is given twice.")
			}
			seen[s] = true
		}
	}
	return companies, nil
}

// defaulted is the input with DefaultLanguage when it names no language,
// and its measures written as they are kept (Measures.canonical).
func (in Input) defaulted() Input {
	if in.DescriptionLanguage == "" {
		in.DescriptionLanguage = DefaultLanguage
	}
	in.BaseMeasures, in.Units = in.BaseMeasures.canonical(), canonicalUnits(in.Units)
	return in
}

// canonicalUnits are units with their measures written as they are kept,
// a copy: the request's own slice stays as given.
func canonicalUnits(units []UnitInput) []UnitInput {
	out := make([]UnitInput, len(units))
	for i, u := range units {
		u.Measures, out[i] = u.Measures.canonical(), u
	}
	return out
}

// says checks what a request says of a material before anything is
// written: its descriptions and their languages, a type and a group the
// configuration's lists allow (checkType, checkGroup), then its units,
// their measures and plants with their statuses (checkPlantStatuses) and
// receipts into quality inspection (checkInspection). The texts' lengths and the group's form are
// the contract's and the database's.
func (e *Endpoints) says(ctx context.Context, tx pgx.Tx, in Input, lists config.Materials) (map[uuid.UUID]uuid.UUID, error) {
	if err := problem.RequireText("description", in.Description); err != nil {
		return nil, err
	}
	if err := checkLanguage("description_language", in.DescriptionLanguage); err != nil {
		return nil, err
	}
	if err := checkDescriptions(in.DescriptionLanguage, in.Descriptions); err != nil {
		return nil, err
	}
	if err := checkType(lists, in.Type); err != nil {
		return nil, err
	}
	if err := checkGroup(lists, in.Group); err != nil {
		return nil, err
	}
	if in.BatchManaged && !stocked[in.Type] {
		return nil, problem.Invalid("materials.batch_managed_not_stocked", "batch_managed", "A material of type "+in.Type+
			" is kept in no stock, so it has no batches.")
	}
	if in.SerialManaged && !stocked[in.Type] {
		return nil, problem.Invalid("materials.serial_managed_not_stocked", "serial_managed", "A material of type "+in.Type+
			" is kept in no stock, so its units have no serial numbers.")
	}
	if err := checkUnits(ctx, tx, in.BaseUnit, in.Units, nil); err != nil {
		return nil, err
	}
	if err := checkMeasures(ctx, tx, uuid.Nil, measuresOf(in.BaseUnit, &in.BaseMeasures, in.Units)); err != nil {
		return nil, err
	}
	if err := checkPlantStatuses(lists, in.Plants); err != nil {
		return nil, err
	}
	if err := checkInspection(in.SerialManaged, in.Plants); err != nil {
		return nil, err
	}
	return e.checkPlants(ctx, in.Plants)
}

// Create creates a material (ADR-0082 §4-§6, §9): the request checked,
// the materials of its description found and refused unless confirmed, and
// the similar ones found while the configuration says so (As built S1b2), the
// material numbered from its company's material range and written pending
// with its plants, storage locations and alternative units, and its create
// change opened with the possible duplicates for its approval; the audit
// records, MaterialChanged and MaterialChangeChanged in the request's
// transaction.
func (e *Endpoints) Create(ctx context.Context, in Input) (Material, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return Material{}, err
	}
	in = in.defaulted()
	le, err := e.company(ctx, in.LegalEntityID)
	if err != nil {
		return Material{}, err
	}
	doc, err := e.settings(ctx)
	if err != nil {
		return Material{}, err
	}
	companies, err := e.says(ctx, tx, in, doc.Materials)
	if err != nil {
		return Material{}, err
	}
	dups, err := possibleDuplicates(ctx, tx, in, doc.Materials.DuplicateCheck)
	if err != nil {
		return Material{}, err
	}
	number, err := e.number(ctx, le, doc)
	if err != nil {
		return Material{}, err
	}
	m, err := e.insert(ctx, tx, p, le, in, companies, number, Pending)
	if err != nil {
		return Material{}, err
	}
	c, err := insertChange(ctx, tx, p, KindCreate, m.ID, requestedOf(m, in, companies), in.Reason, dups, false, nil)
	if err != nil {
		return Material{}, err
	}
	if err := e.record(ctx, m, change{action: "create", name: "created", detail: map[string]any{"number": m.Number, "description": m.Description,
		"description_language": m.DescriptionLanguage, "descriptions": descriptionDetail(m.Descriptions), "base_unit": m.BaseUnit, "material_type": m.Type, "material_group": m.Group, "status": m.Status, "batch_managed": m.BatchManaged,
		"serial_managed": m.SerialManaged, "plants": plantIDs(m.Plants), "alternative_units": unitDetail(m.Units),
		"measures": measureDetail(m.BaseUnit, m.BaseMeasures, m.Units), "material_change_id": c.ID, "possible_duplicates": len(dups),
		"duplicate_confirmation_required": c.ConfirmationRequired}}, nil); err != nil {
		return Material{}, err
	}
	if err := recordChange(ctx, c, m, "materials.change.request", nil, nil); err != nil {
		return Material{}, err
	}
	if _, err := e.open(ctx, tx, p, c, m.Number); err != nil {
		return Material{}, err
	}
	return load(ctx, tx, m.ID, false)
}

// insert writes the material with its number in the status, pending for
// a request and active for a migration (Migration), with its further
// descriptions, plants, storage locations, units and their measures.
func (e *Endpoints) insert(ctx context.Context, tx pgx.Tx, p reqctx.Principal, le tenancy.Entity, in Input, companies map[uuid.UUID]uuid.UUID,
	number, status string) (Material, error) {
	id := uuid.Must(uuid.NewV7())
	if _, err := tx.Exec(ctx, `INSERT INTO materials.material (tenant_id, id, number, legal_entity_id, description, description_language, base_uom_code,
			material_type, material_group, status, batch_managed, serial_managed, created_by, updated_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $13)`,
		p.TenantID, id, number, le.ID, in.Description, in.DescriptionLanguage, in.BaseUnit, in.Type, in.Group, status, in.BatchManaged, in.SerialManaged,
		p.ID); err != nil {
		return Material{}, fmt.Errorf("materials: insert material %s: %w", number, err)
	}
	if err := writeDescriptions(ctx, tx, p, id, in.Descriptions); err != nil {
		return Material{}, err
	}
	if err := writePlants(ctx, tx, p, id, in.Plants, companies); err != nil {
		return Material{}, err
	}
	if err := writeUnits(ctx, tx, p, id, in.Units); err != nil {
		return Material{}, err
	}
	if err := writeMeasures(ctx, tx, p, id, measuresOf(in.BaseUnit, &in.BaseMeasures, in.Units)); err != nil {
		return Material{}, err
	}
	return load(ctx, tx, id, false)
}

// requestedOf is a create change's payload: the material as requested.
func requestedOf(m Material, in Input, companies map[uuid.UUID]uuid.UUID) Requested {
	units := make([]RequestedUnit, len(in.Units))
	for i, u := range in.Units {
		units[i] = RequestedUnit(u)
	}
	descriptions := slices.Clone(m.Descriptions)
	var base *Measures
	if !m.BaseMeasures.IsZero() {
		base = &m.BaseMeasures
	}
	return Requested{Description: &m.Description, DescriptionLanguage: &m.DescriptionLanguage, Descriptions: &descriptions, BaseUnit: &m.BaseUnit,
		BaseMeasures: base, Type: &m.Type, Group: &m.Group, Plants: requestedPlants(in.Plants, companies), Units: &units, BatchManaged: &m.BatchManaged,
		SerialManaged: &m.SerialManaged}
}

// writePlants writes the plants a material is extended to and their
// storage locations, giving back a plant or storage location removed
// earlier rather than writing it twice.
func writePlants(ctx context.Context, tx pgx.Tx, p reqctx.Principal, material uuid.UUID, plants []PlantInput, companies map[uuid.UUID]uuid.UUID) error {
	for _, pl := range plants {
		if _, err := tx.Exec(ctx, `INSERT INTO materials.plant_data (tenant_id, material_id, plant_id, legal_entity_id, created_by, status, status_valid_from,
				planned_delivery_days, receipts_to_quality_inspection)
			VALUES ($1, $2, $3, $4, $5, nullif($6, ''), nullif($7, '')::date, $8, $9) ON CONFLICT (tenant_id, material_id, plant_id)
			DO UPDATE SET removed_at = NULL, removed_by = NULL, status = EXCLUDED.status, status_valid_from = EXCLUDED.status_valid_from,
				planned_delivery_days = EXCLUDED.planned_delivery_days, receipts_to_quality_inspection = EXCLUDED.receipts_to_quality_inspection`,
			p.TenantID, material, pl.PlantID, companies[pl.PlantID], p.ID, pl.Status, pl.StatusValidFrom, pl.PlannedDeliveryDays, pl.QualityInspection); err != nil {
			return fmt.Errorf("materials: extend material %s to plant %s: %w", material, pl.PlantID, err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO materials.storage_location_data (tenant_id, material_id, plant_id, storage_location_id, created_by)
			SELECT $1, $2, $3, s, $4 FROM unnest($5::uuid[]) AS s
			ON CONFLICT (tenant_id, material_id, storage_location_id) DO UPDATE SET removed_at = NULL, removed_by = NULL`,
			p.TenantID, material, pl.PlantID, p.ID, pl.StorageLocations); err != nil {
			return fmt.Errorf("materials: storage locations of material %s at plant %s: %w", material, pl.PlantID, err)
		}
	}
	return nil
}

// writeUnits writes a material's alternative units, setting the factors
// of one it has, or had and lost, rather than writing it twice.
func writeUnits(ctx context.Context, tx pgx.Tx, p reqctx.Principal, material uuid.UUID, units []UnitInput) error {
	codes, nums, dens := make([]string, len(units)), make([]int32, len(units)), make([]int32, len(units))
	for i, u := range units {
		codes[i], nums[i], dens[i] = u.Code, u.Numerator, u.Denominator
	}
	if _, err := tx.Exec(ctx, `INSERT INTO materials.unit_conversion (tenant_id, material_id, uom_code, numerator, denominator, created_by)
		SELECT $1, $2, x.code, x.num, x.den, $3 FROM unnest($4::text[], $5::int[], $6::int[]) AS x (code, num, den)
		ON CONFLICT (tenant_id, material_id, uom_code) DO UPDATE SET numerator = EXCLUDED.numerator, denominator = EXCLUDED.denominator,
			removed_at = NULL, removed_by = NULL`, p.TenantID, material, p.ID, codes, nums, dens); err != nil {
		return fmt.Errorf("materials: alternative units of material %s: %w", material, err)
	}
	return nil
}

// plantIDs are the plants' ids, as the audit names them.
func plantIDs(plants []Plant) []uuid.UUID {
	out := make([]uuid.UUID, len(plants))
	for i, p := range plants {
		out[i] = p.PlantID
	}
	return out
}

// unitDetail is the units as the audit names them: each unit with its
// factors.
func unitDetail(units []Unit) []string {
	out := make([]string, len(units))
	for i, u := range units {
		out[i] = fmt.Sprintf("%s %d/%d", u.Code, u.Numerator, u.Denominator)
	}
	return out
}
