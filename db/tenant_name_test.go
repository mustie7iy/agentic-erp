package db

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// TestTenantNameUnique (000585; product owner 2026-12-15; ADR-0015 As
// built, tenant names): no two live tenants (provisioning, active or
// suspended) share a name, compared without case (Unicode's simple case
// mapping) and with every run of white space as one space and none at
// either end; an offboarded tenant's name is free again, and bringing an
// offboarded tenant back, or renaming one, onto a live name is refused.
// Each tenant is written as the application role in its own scope, as
// provisioning writes it: the index sees past row-level security.
func TestTenantNameUnique(t *testing.T) {
	need(t)
	type row struct {
		name, status string
	}
	cases := []struct {
		name  string
		first row
		then  row
		want  string // empty: allowed
	}{
		{"the same name twice", row{"Maple", "active"}, row{"Maple", "active"}, "tenant_name_live"},
		{"another case and white space around it", row{"Maple", "active"}, row{"  mAPLE ", "active"}, "tenant_name_live"},
		{"runs of white space inside", row{"Maple  Pilot", "active"}, row{"maple pilot", "active"}, "tenant_name_live"},
		{"a tab and a no-break space", row{"Maple\tPilot", "active"}, row{"maple pilot", "active"}, "tenant_name_live"},
		{"letters outside ASCII", row{"ÄLPHA Ödeme", "active"}, row{"älpha ödeme", "active"}, "tenant_name_live"},
		{"a suspended tenant's name", row{"Maple", "suspended"}, row{"maple", "active"}, "tenant_name_live"},
		{"a provisioning tenant's name", row{"Maple", "provisioning"}, row{"Maple", "active"}, "tenant_name_live"},
		{"an offboarded tenant's name", row{"Maple", "offboarded"}, row{"Maple", "active"}, ""},
		{"two offboarded tenants", row{"Maple", "offboarded"}, row{"maple", "offboarded"}, ""},
		{"punctuation counts", row{"Maple-Pilot", "active"}, row{"Maple Pilot", "active"}, ""},
		{"white space between letters counts", row{"MaplePilot", "active"}, row{"Maple Pilot", "active"}, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			run := uuid.NewString()[:8] + " " // the package database keeps every earlier run's tenants
			first, then := id(), id()
			mustApp(t, first, func(tx pgx.Tx) error { return insertTenant(tx, first, run+c.first.name, c.first.status) })
			err := asApp(t, then, func(tx pgx.Tx) error { return insertTenant(tx, then, run+c.then.name, c.then.status) })
			if c.want == "" {
				if err != nil {
					t.Fatalf("got %v, want the second tenant created", err)
				}
				return
			}
			failsWith(t, err, c.want)
		})
	}
	t.Run("an offboarded tenant brought back onto a live name", func(t *testing.T) {
		name := uuid.NewString()[:8] + " Maple"
		gone, live := id(), id()
		mustApp(t, gone, func(tx pgx.Tx) error { return insertTenant(tx, gone, name, "offboarded") })
		mustApp(t, live, func(tx pgx.Tx) error { return insertTenant(tx, live, name, "active") })
		failsWith(t, asApp(t, gone, func(tx pgx.Tx) error {
			return exec(tx, `UPDATE tenancy.tenant SET status = 'active', version = version + 1 WHERE id = $1`, gone)
		}), "tenant_name_live")
	})
	t.Run("a tenant renamed onto a live name", func(t *testing.T) {
		run := uuid.NewString()[:8] + " "
		a, b := id(), id()
		mustApp(t, a, func(tx pgx.Tx) error { return insertTenant(tx, a, run+"Maple", "active") })
		mustApp(t, b, func(tx pgx.Tx) error { return insertTenant(tx, b, run+"Birch", "active") })
		failsWith(t, asApp(t, b, func(tx pgx.Tx) error {
			return exec(tx, `UPDATE tenancy.tenant SET name = $2, version = version + 1 WHERE id = $1`, b, run+"MAPLE")
		}), "tenant_name_live")
	})
}

func insertTenant(tx pgx.Tx, tenant uuid.UUID, name, status string) error {
	return exec(tx, `INSERT INTO tenancy.tenant (id, name, region, group_currency, status) VALUES ($1, $2, 'eu-west', 'EUR', $3)`, tenant, name, status)
}

// TestTenantNameKey: the key 000585 compares names by.
func TestTenantNameKey(t *testing.T) {
	need(t)
	for in, want := range map[string]string{
		"Maple":              "maple",
		"  Maple \t Pilot\n": "maple pilot",
		"MAPLE  PILOT":       "maple pilot",
		"ÄLPHA ÖDEME":        "älpha ödeme",
		"Maple-Pilot Inc.":   "maple-pilot inc.",
	} {
		t.Run(in, func(t *testing.T) {
			var got string
			if err := testDB.QueryRow(context.Background(), `SELECT tenancy.tenant_name_key($1)`, in).Scan(&got); err != nil {
				t.Fatal(err)
			}
			if got != want {
				t.Errorf("got %q, want %q", got, want)
			}
		})
	}
}

// TestTenantNameMigration: 000585 refuses a database whose live tenants
// already share a name, naming them, and renames nothing; offboarded ones
// sharing it do not count. Once one of the pair is offboarded, it runs.
func TestTenantNameMigration(t *testing.T) {
	conn := emptyDatabase(t)
	ctx := context.Background()
	migrateBefore(t, conn, "000585_tenant_name_unique")
	a, b, gone := id(), id(), id()
	for _, r := range []struct {
		id           uuid.UUID
		name, status string
	}{{a, "Maple", "active"}, {b, " maple", "suspended"}, {gone, "MAPLE", "offboarded"}, {id(), "Birch", "active"}} {
		if _, err := conn.Exec(ctx, `INSERT INTO tenancy.tenant (id, name, region, group_currency, status) VALUES ($1, $2, 'eu-west', 'EUR', $3)`, r.id, r.name, r.status); err != nil {
			t.Fatal(err)
		}
	}
	_, err := Migrate(ctx, conn)
	failsWith(t, err, "live tenants share a name")
	for _, want := range []string{a.String(), b.String(), "'maple'"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the refusal: got %q, want it to name %s", err, want)
		}
	}
	if strings.Contains(err.Error(), gone.String()) {
		t.Errorf("the refusal: got %q, want the offboarded tenant left out", err)
	}
	rows, _ := conn.Query(ctx, `SELECT name FROM tenancy.tenant ORDER BY id`)
	names, qerr := pgx.CollectRows(rows, pgx.RowTo[string])
	if qerr != nil {
		t.Fatal(qerr)
	}
	if got := strings.Join(names, "|"); got != "Maple| maple|MAPLE|Birch" {
		t.Errorf("names after the refusal: got %q, want them unchanged", got)
	}
	if _, err := conn.Exec(ctx, `UPDATE tenancy.tenant SET status = 'offboarded', version = version + 1 WHERE id = $1`, b); err != nil {
		t.Fatal(err)
	}
	if _, err := Migrate(ctx, conn); err != nil {
		t.Fatalf("with one live Maple: %v", err)
	}
}
