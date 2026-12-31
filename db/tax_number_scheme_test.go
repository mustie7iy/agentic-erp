package db

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// The tax number schemes (ADR-0088, migrations 000712 to 000715): a
// tenant's own list, seeded with the product owner's ten of 2026-12-30.

const schemeSQL = `INSERT INTO partner.tax_number_scheme (tenant_id, id, code, country_code, region, name, is_default, pattern, on_mismatch, created_by, updated_by)
	VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $1, $1)`

// TestTaxNumberSchemeRules: what the database refuses of a scheme.
func TestTaxNumberSchemeRules(t *testing.T) {
	need(t)
	tenant := id()
	mustApp(t, tenant, func(tx pgx.Tx) error { return exec(tx, `SELECT partner.seed_tax_number_schemes($1, $1)`, tenant) })
	insert := func(code, country string, region any, name string, first bool, pattern any, mismatch string) func(tx pgx.Tx) error {
		return func(tx pgx.Tx) error {
			return exec(tx, schemeSQL, tenant, id(), code, country, region, name, first, pattern, mismatch)
		}
	}
	set := func(sql string) func(tx pgx.Tx) error {
		return func(tx pgx.Tx) error { return exec(tx, sql+` WHERE code = 'CA_BN'`) }
	}
	for name, c := range map[string]struct {
		do   func(tx pgx.Tx) error
		want string
	}{
		"a code in small letters":   {insert("de_vat", "DE", nil, "VAT", false, nil, "error"), "tax_number_scheme_code_check"},
		"a code of 41 characters":   {insert("DE_"+strings.Repeat("A", 38), "DE", nil, "VAT", false, nil, "error"), "tax_number_scheme_code_check"},
		"another country's code":    {insert("DE_VAT", "FR", nil, "VAT", false, nil, "error"), "tax_number_scheme_country_check"},
		"an unknown country":        {insert("ZZ_VAT", "ZZ", nil, "VAT", false, nil, "error"), "tax_number_scheme_country_code_fkey"},
		"a region in small letters": {insert("DE_VAT", "DE", "be", "VAT", false, nil, "error"), "tax_number_scheme_region_check"},
		"a blank name":              {insert("DE_VAT", "DE", nil, " ", false, nil, "error"), "tax_number_scheme_name_check"},
		"an empty pattern":          {insert("DE_VAT", "DE", nil, "VAT", false, "", "error"), "tax_number_scheme_pattern_check"},
		"an unknown setting":        {insert("DE_VAT", "DE", nil, "VAT", false, nil, "ignore"), "tax_number_scheme_on_mismatch_check"},
		"a code twice":              {insert("CA_BN", "CA", nil, "BN", false, nil, "error"), "tax_number_scheme_code_once"},
		"a second default":          {insert("CA_X", "CA", nil, "X", true, nil, "error"), "tax_number_scheme_one_default"},
		"its code changed":          {set(`UPDATE partner.tax_number_scheme SET code = 'CA_NB', version = version + 1`), "permission denied"},
		"its country changed":       {set(`UPDATE partner.tax_number_scheme SET country_code = 'AE', version = version + 1`), "permission denied"},
		"its version kept":          {set(`UPDATE partner.tax_number_scheme SET name = 'BN'`), "optimistic lock"},
		"deleted":                   {set(`DELETE FROM partner.tax_number_scheme`), "permission denied"},
	} {
		t.Run(name, func(t *testing.T) { failsWith(t, asApp(t, tenant, c.do), c.want) })
	}
	// An inactive default leaves the place to another.
	mustApp(t, tenant, func(tx pgx.Tx) error {
		return all(tx, step(`UPDATE partner.tax_number_scheme SET is_active = false, version = version + 1 WHERE code = 'CA_GST_HST'`),
			step(`UPDATE partner.tax_number_scheme SET is_default = true, version = version + 1 WHERE code = 'CA_BN'`))
	})
	mustApp(t, id(), func(tx pgx.Tx) error {
		var n int
		if err := tx.QueryRow(context.Background(), `SELECT count(*) FROM partner.tax_number_scheme`).Scan(&n); err != nil {
			return err
		}
		if n != 0 {
			t.Errorf("another tenant: got %d schemes, want none", n)
		}
		return nil
	})
}

// TestInputTaxReviewCheck: a review of an invoice's input tax has its time
// and its person, or neither.
func TestInputTaxReviewCheck(t *testing.T) {
	need(t)

	var def string
	var validated bool
	if err := testDB.QueryRow(context.Background(), `SELECT pg_get_constraintdef(oid), convalidated FROM pg_constraint WHERE conname = 'supplier_invoice_input_tax_review_check'`).
		Scan(&def, &validated); err != nil {
		t.Fatal(err)
	}
	if want := "CHECK (((input_tax_reviewed_at IS NULL) = (input_tax_reviewed_by IS NULL)))"; def != want || !validated {
		t.Errorf("the check: got %s, validated %t; want %s, validated", def, validated, want)
	}
}

// TestTaxNumberSchemesMigrated (000712, 000713): every tenant with a person
// to add them in the name of gets the ten schemes, its active administrator
// role alone the permission; a number under AE_TRN moves to AE_VAT_TRN, in
// a pending change too, unless the partner has one there, and every other
// scheme stays. The downs, after those of the review columns (000714,
// 000715), take the list, the permission and the move back.
func TestTaxNumberSchemesMigrated(t *testing.T) {
	conn := emptyDatabase(t)
	ctx := t.Context()
	migrateBefore(t, conn, "000712_tax_number_schemes")
	administered, bare, empty := id(), id(), id()
	admin, clerk, creator := id(), id(), id()
	partners := map[string]uuid.UUID{"UAE": id(), "BOTH": id(), "OTHER": id()}
	const taxSQL = `INSERT INTO partner.tax_identifier (tenant_id, partner_id, scheme, value_cipher, value_fingerprint, value_last4, created_by, updated_by)
		VALUES ($1, $2, $3, '\x01', repeat('a', 64), $4, $1, $1)`
	const changeSQL = `INSERT INTO partner.partner_change (tenant_id, id, number, kind, partner_id, payload, reason, status, applied_at, requested_by, created_by, updated_by)
		VALUES ($1, gen_random_uuid(), $2, 'update', $3, $4::jsonb, 'r', $5, CASE WHEN $5 = 'applied' THEN now() END, $1, $1, $1)`
	const roleSQL = `INSERT INTO identity.role (tenant_id, id, code, name, status, created_by, updated_by) VALUES ($1, $2, $3, $3, 'active', $4, $4)`
	inTenant(t, conn, administered, func(tx pgx.Tx) error {
		steps := []stmt{step(`INSERT INTO tenancy.tenant (id, name, region, group_currency, status) VALUES ($1, 'Administered', 'eu-west', 'EUR', 'active')`, administered),
			step(roleSQL, administered, admin, "tenant_admin", creator), step(roleSQL, administered, clerk, "clerk", creator)}
		for number, p := range partners {
			steps = append(steps, step(`INSERT INTO partner.business_partner (tenant_id, id, number, kind, name, country_code, status, created_by, updated_by)
				VALUES ($1, $2, $3, 'organization', $3, 'AE', 'active', $1, $1)`, administered, p, number))
		}
		return all(tx, append(steps,
			step(taxSQL, administered, partners["UAE"], "AE_TRN", "0001"),
			step(taxSQL, administered, partners["BOTH"], "AE_TRN", "0002"), step(taxSQL, administered, partners["BOTH"], "AE_VAT_TRN", "0003"),
			step(taxSQL, administered, partners["OTHER"], "CA_TAX", "0004"),
			step(changeSQL, administered, "PC1", partners["UAE"], `{"tax_identifiers": [{"scheme": "CA_TAX"}, {"scheme": "AE_TRN", "value_last4": "0005"}]}`, "pending"),
			step(changeSQL, administered, "PC2", partners["BOTH"], `{"tax_identifiers": [{"scheme": "AE_TRN"}, {"scheme": "AE_VAT_TRN"}]}`, "pending"),
			step(changeSQL, administered, "PC3", partners["OTHER"], `{"tax_identifiers": [{"scheme": "AE_TRN"}]}`, "applied"),
			step(changeSQL, administered, "PC4", partners["OTHER"], `{"name": "X"}`, "pending"))...)
	})
	person := id()
	inTenant(t, conn, bare, func(tx pgx.Tx) error {
		return all(tx, step(`INSERT INTO tenancy.tenant (id, name, region, group_currency, status) VALUES ($1, 'Bare', 'eu-west', 'EUR', 'active')`, bare),
			step(`INSERT INTO identity.principal (tenant_id, id, kind, external_issuer, external_subject, display_name, status, created_by, updated_by)
				VALUES ($1, $2, 'human', 'https://idp.example', 'ada', 'Ada', 'active', $2, $2)`, bare, person))
	})
	inTenant(t, conn, empty, func(tx pgx.Tx) error {
		return exec(tx, `INSERT INTO tenancy.tenant (id, name, region, group_currency, status) VALUES ($1, 'Empty', 'eu-west', 'EUR', 'offboarded')`, empty)
	})
	if _, err := Migrate(ctx, conn); err != nil {
		t.Fatal(err)
	}
	read := func(tx pgx.Tx, sql string, args ...any) string {
		t.Helper()
		var got string
		if err := tx.QueryRow(ctx, sql, args...).Scan(&got); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return got
	}
	const taxes = `SELECT string_agg(p.number || ' ' || t.scheme || ' ' || t.value_last4, ', ' ORDER BY p.number, t.scheme)
		FROM partner.tax_identifier t JOIN partner.business_partner p ON p.tenant_id = t.tenant_id AND p.id = t.partner_id`
	const changes = `SELECT string_agg(number || ' ' || coalesce((SELECT string_agg(x ->> 'scheme', '+') FROM jsonb_array_elements(payload -> 'tax_identifiers') x), '-'), ', ' ORDER BY number)
		FROM partner.partner_change`
	const lists = `SELECT coalesce(string_agg(t.name || ' ' || s.n || ' ' || (s.by = ANY($1)), ', ' ORDER BY t.name), '')
		FROM (SELECT tenant_id, count(*) AS n, min(created_by::text)::uuid AS by FROM partner.tax_number_scheme GROUP BY tenant_id) s JOIN tenancy.tenant t ON t.id = s.tenant_id`
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	check := func(what, got, want string) {
		t.Helper()
		if got != want {
			t.Errorf("%s: got %s, want %s", what, got, want)
		}
	}
	check("the lists", read(tx, lists, []uuid.UUID{creator, person}), "Administered 10 true, Bare 10 true")
	check("the permission's roles", read(tx, `SELECT coalesce(string_agg(r.code || ' ' || (rp.created_by = $1), ', '), '') FROM identity.role_permission rp
		JOIN identity.role r ON r.id = rp.role_id WHERE rp.permission_code = 'partner.tax_scheme.manage'`, creator), "tenant_admin true")
	check("the numbers", read(tx, taxes), "BOTH AE_TRN 0002, BOTH AE_VAT_TRN 0003, OTHER CA_TAX 0004, UAE AE_VAT_TRN 0001")
	check("the changes", read(tx, changes), "PC1 CA_TAX+AE_VAT_TRN, PC2 AE_TRN+AE_VAT_TRN, PC3 AE_TRN, PC4 -")

	for _, name := range []string{"000715_validate_input_tax_review_check", "000714_supplier_invoice_input_tax_review", "000713_tax_number_scheme_ae_vat_trn"} {
		if err := exec(tx, migrationNamed(t, name).Down); err != nil {
			t.Fatalf("%s down: %v", name, err)
		}
	}
	check("the numbers after the down", read(tx, taxes), "BOTH AE_TRN 0002, BOTH AE_VAT_TRN 0003, OTHER CA_TAX 0004, UAE AE_TRN 0001")
	check("the changes after the down", read(tx, changes), "PC1 CA_TAX+AE_TRN, PC2 AE_TRN+AE_VAT_TRN, PC3 AE_TRN, PC4 -")
	if err := all(tx, step(`INSERT INTO identity.sod_rule (tenant_id, id, permission_a, permission_b, description, valid_from, created_by)
		VALUES ($1, gen_random_uuid(), 'partner.supplier.create', 'partner.tax_scheme.manage', 'Lists apart from partners', current_date, $1)`, administered),
		step(migrationNamed(t, "000712_tax_number_schemes").Down)); err != nil {
		t.Fatalf("000712 down: %v", err)
	}
	check("what the down leaves of the permission", read(tx, `SELECT ((SELECT count(*) FROM ref.permission WHERE code = 'partner.tax_scheme.manage')
		+ (SELECT count(*) FROM identity.sod_rule) + (SELECT count(*) FROM identity.role_permission))::text`), "0")
}
