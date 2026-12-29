package materials_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/materials"
	"github.com/mustie7iy/agentic-erp/internal/platform/lookup"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

func TestLookupMaterials(t *testing.T) {
	ten := apitest.NewLookupTenant(t)
	id := apitest.IDs(3)
	pgtest.Unguarded(t, `INSERT INTO materials.material (tenant_id, id, number, legal_entity_id, description, base_uom_code, material_type, material_group, status,
			created_by, updated_by, number_norm, description_norm)
		SELECT $1, m.id::uuid, m.number, $3, m.description, 'EA', 'finished_good', 'G1', m.status, $2, $2, upper(m.number), upper(m.description)
		FROM unnest($4::text[], $5::text[], $6::text[], $7::text[]) AS m(id, number, description, status)`, ten.ID, ten.Human.ID, ten.First, id,
		[]string{"FG-100", "fg-200", "RAW1"}, []string{"Finished widget", "finished gadget", "Steel 10%"}, []string{"active", "blocked", "active"})
	apitest.Lookup(t, ten.Tenant, materials.LookupMaterials, apitest.LookupFixture{
		Want: []lookup.Entry{{ID: id[0], Code: "FG-100", Name: "Finished widget"}, {ID: id[1], Code: "fg-200", Name: "finished gadget", Inactive: true},
			{ID: id[2], Code: "RAW1", Name: "Steel 10%"}}})
}

// TestLookupUnits: the standard units, which every tenant has, then the
// tenant's own, a retired one marked and a removed one left out.
func TestLookupUnits(t *testing.T) {
	ten := apitest.NewLookupTenant(t)
	pgtest.Unguarded(t, `INSERT INTO materials.unit_of_measure (tenant_id, id, code, name, decimals, retired_at, retired_by, removed_at, removed_by, created_by, updated_by)
		SELECT $1, gen_random_uuid(), u.code, u.name, 0, CASE WHEN u.code = 'ZZRET' THEN now() END, CASE WHEN u.code = 'ZZRET' THEN $2::uuid END,
			CASE WHEN u.code = 'ZZREM' THEN now() END, CASE WHEN u.code = 'ZZREM' THEN $2::uuid END, $2, $2
		FROM unnest($3::text[], $4::text[]) AS u(code, name)`, ten.ID, ten.Human.ID, []string{"ZZBOX", "ZZRET", "ZZREM"}, []string{"Box of ten", "zz retired", "Removed"})
	var standard []lookup.Entry
	rows, err := pgtest.Admin(t).Query(t.Context(), `SELECT code, name FROM ref.unit_of_measure ORDER BY code`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var e lookup.Entry
		if err := rows.Scan(&e.Code, &e.Name); err != nil {
			t.Fatal(err)
		}
		standard = append(standard, e)
	}
	if err := rows.Err(); err != nil || len(standard) == 0 {
		t.Fatalf("standard units: %d read, %v", len(standard), err)
	}
	apitest.Lookup(t, ten.Tenant, materials.LookupUnits, apitest.LookupFixture{Shared: standard,
		Want: append(standard[:len(standard):len(standard)], lookup.Entry{Code: "ZZBOX", Name: "Box of ten"}, lookup.Entry{Code: "ZZRET", Name: "zz retired", Inactive: true})})
}

// TestLookupMaterialsReadsItsPrefix: a prefix few materials match is
// found through the prefix indexes on the stored capitals
// (material_number_prefix, material_description_prefix), not by reading
// the tenant's materials; and a page without a prefix reads its own rows
// in the order of material_number_order, not every material to sort them.
func TestLookupMaterialsReadsItsPrefix(t *testing.T) {
	ten := apitest.NewLookupTenant(t)
	id := apitest.IDs(3)
	pgtest.Unguarded(t, `INSERT INTO materials.material (tenant_id, id, number, legal_entity_id, description, base_uom_code, material_type, material_group, status,
			created_by, updated_by, number_norm, description_norm)
		SELECT $1, m.id::uuid, m.number, $3, m.description, 'EA', 'finished_good', 'G1', 'active', $2, $2, upper(m.number), upper(m.description)
		FROM unnest($4::text[], $5::text[], $6::text[]) AS m(id, number, description)`, ten.ID, ten.Human.ID, ten.First, id,
		[]string{"WD-1", "X-2", "FILL"}, []string{"Zinc plate", "wd spray", "Filler"})
	pgtest.CopyRows(t, pgx.Identifier{"materials", "material"}, id[2], 5000, map[string]string{"number": "'F' || g", "number_norm": "'F' || g",
		"description": "'Filler ' || g", "description_norm": "'FILLER ' || g"})
	apitest.LookupReadsAtMost(t, ten.Tenant, ten.Human, materials.LookupMaterials, lookup.Query{Prefix: "wd", Limit: 20}, "materials.material", 20)
	apitest.LookupReadsAtMost(t, ten.Tenant, ten.Human, materials.LookupMaterials, lookup.Query{After: "F2", Limit: 20}, "materials.material", 60)
}

// TestLookupLanguageTags: the languages the product ships in, which
// every tenant is offered, and the tags the tenant's materials carry: a
// default description's and a further description's, each once, and not
// a removed description's.
func TestLookupLanguageTags(t *testing.T) {
	ten := apitest.NewLookupTenant(t)
	id := apitest.IDs(3)
	pgtest.Unguarded(t, `INSERT INTO materials.material (tenant_id, id, number, legal_entity_id, description, description_language, base_uom_code, material_type,
			material_group, status, created_by, updated_by, number_norm, description_norm)
		SELECT $1, m.id::uuid, m.number, $3, m.number, m.language, 'EA', 'finished_good', 'G1', 'active', $2, $2, m.number, m.number
		FROM unnest($4::text[], $5::text[], $6::text[]) AS m(id, number, language)`, ten.ID, ten.Human.ID, ten.First, id,
		[]string{"LT-1", "LT-2", "LT-3"}, []string{"de", "de", "en"})
	pgtest.Unguarded(t, `INSERT INTO materials.material_description (tenant_id, material_id, language, description, created_by, removed_at, removed_by)
		SELECT $1, d.material::uuid, d.language, 'Text', $2, CASE WHEN d.language = 'es-419' THEN now() END, CASE WHEN d.language = 'es-419' THEN $2::uuid END
		FROM unnest($3::text[], $4::text[]) AS d(material, language)`, ten.ID, ten.Human.ID,
		[]string{id[0], id[1], id[2], id[2]}, []string{"ar-AE", "ar-AE", "zh-Hant-TW", "es-419"})
	tag := func(code string) lookup.Entry { return lookup.Entry{Code: code, Name: code} }
	apitest.Lookup(t, ten.Tenant, materials.LookupLanguageTags, apitest.LookupFixture{Shared: []lookup.Entry{tag("en"), tag("fr-CA")},
		Want: []lookup.Entry{tag("ar-AE"), tag("de"), tag("en"), tag("fr-CA"), tag("zh-Hant-TW")}})
}

// TestLookupLanguageTagsOutsideARequest: the list is read in a request's
// transaction; without one it is an error, not a list of the shipped
// languages alone.
func TestLookupLanguageTagsOutsideARequest(t *testing.T) {
	if got, err := materials.LookupLanguageTags(context.Background(), lookup.Query{Limit: 10}); err == nil {
		t.Errorf("got %v and no error, want an error", got)
	}
}

// TestShippedLanguages: a tenant without a material is offered the
// workspace's catalogs' languages, no more and no fewer.
func TestShippedLanguages(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("..", "web", "i18n", "locales", "*.json"))
	if err != nil || len(files) == 0 {
		t.Fatalf("the workspace's catalogs: %d found, %v", len(files), err)
	}
	var shipped []lookup.Entry
	for _, f := range files {
		tag := strings.TrimSuffix(filepath.Base(f), ".json")
		shipped = append(shipped, lookup.Entry{Code: tag, Name: tag})
	}
	bare := pgtest.NewTenant(t)
	apitest.LookupIs(t, bare, bare.Human, materials.LookupLanguageTags, lookup.Query{Limit: 100}, shipped)
}
