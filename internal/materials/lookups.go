package materials

import (
	"context"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/platform/lookup"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// LookupMaterials is the tenant's materials by number, each with its
// default description, for the forms that name one (ADR-0087): a blocked
// material is marked inactive. Materials are the tenant's, so no company
// narrows them. A number is free text, so it and the description are
// compared in capitals, as the database stores them for the prefix
// indexes (number_norm, description_norm).
func LookupMaterials(ctx context.Context, q lookup.Query) ([]lookup.Entry, error) {
	return lookup.Rows(ctx, q, lookup.Select{Kind: "materials",
		SQL: `SELECT m.id::text, m.number, m.description, m.status <> 'active' FROM materials.material m
			WHERE (m.number_norm ^@ upper($5) OR m.description_norm ^@ upper($5))`})
}

// LookupUnits is the units of measure by code, as GET /v1/units-of-measure
// has them: the standard units and the tenant's own, a removed one left
// out and a retired one marked inactive. A unit is named by its code and
// has no id to send.
func LookupUnits(ctx context.Context, q lookup.Query) ([]lookup.Entry, error) {
	return lookup.Rows(ctx, q, lookup.Select{Kind: "units of measure",
		SQL: `SELECT '', u.code, u.name, u.retired FROM (SELECT code, name, false AS retired FROM ref.unit_of_measure
				UNION ALL SELECT code, name, retired_at IS NOT NULL FROM materials.unit_of_measure WHERE removed_at IS NULL) u
			WHERE (u.code ^@ upper($5) OR lower(u.name) LIKE lower($4))`})
}

// shippedLanguages are the languages the product ships in, as the
// workspace's catalogs name them (internal/web/i18n/locales;
// TestShippedLanguages holds the two equal): the tags a material's
// description is offered in before any material carries another.
var shippedLanguages = []string{DefaultLanguage, "fr-CA"}

// LookupLanguageTags is the language tags a material's descriptions are
// chosen from (ADR-0087 As built, lane lkk). A description takes any
// well-formed tag (checkLanguage), which no list can hold, so the list
// is the tags known to be wanted: the languages the product ships in and
// those the tenant's materials carry, a default description's or a
// further one's that is not removed. A tag is listed by its code alone:
// its name depends on the reader's language, which the workspace knows
// and the API does not. The tags in use are a handful among many
// materials: each is found by a probe of material_default_language and
// material_description_language (lookup.Distinct; migrations 000709 and
// 000710), they are read whole and the page is cut from them.
func LookupLanguageTags(ctx context.Context, q lookup.Query) ([]lookup.Entry, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, fmt.Errorf("materials: language tags: %w", err)
	}
	rows, _ := tx.Query(ctx, `SELECT value FROM (`+lookup.Distinct("m.description_language", "materials.material m", "")+`) defaults
		UNION SELECT value FROM (`+lookup.Distinct("d.language", "materials.material_description d", "d.removed_at IS NULL")+`) further`)
	tags, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("materials: language tags in use: %w", err)
	}
	tags = append(tags, shippedLanguages...)
	slices.Sort(tags)
	tags = slices.Compact(tags)
	all := make([]lookup.Entry, len(tags))
	for i, tag := range tags {
		all[i] = lookup.Entry{Code: tag, Name: tag}
	}
	return lookup.Page(all, q), nil
}
