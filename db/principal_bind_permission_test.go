package db

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
)

// TestPrincipalBindPermission (migration 000585; ADR-0031 As built
// (idpbind); product owner, 2026-12-15): binding a person to an identity
// provider has its own permission, no approval one, and on a fresh
// database no role holds it.
func TestPrincipalBindPermission(t *testing.T) {
	need(t)
	var approval bool
	var roles int
	if err := testDB.QueryRow(context.Background(), `SELECT is_approval, (SELECT count(*) FROM identity.role_permission WHERE permission_code = p.code)
		FROM ref.permission p WHERE code = 'identity.principal.bind'`).Scan(&approval, &roles); err != nil {
		t.Fatal(err)
	}
	if approval {
		t.Error("identity.principal.bind is an approval permission, want one that is not")
	}
	if roles != 0 {
		t.Errorf("roles holding identity.principal.bind on a fresh database: got %d, want 0", roles)
	}
}

// TestUnboundPrincipal (migration 000585): a person whose binding was
// removed has neither subject nor issuer, which the database takes; a
// subject still needs its issuer (principal_issuer_with_subject).
func TestUnboundPrincipal(t *testing.T) {
	need(t)
	tenant := id()
	if err := asApp(t, tenant, func(tx pgx.Tx) error {
		return exec(tx, `INSERT INTO identity.principal (tenant_id, id, kind, display_name, status, created_by, updated_by)
			VALUES ($1, $1, 'human', 'Unbound', 'active', $1, $1)`, tenant)
	}); err != nil {
		t.Errorf("a person without subject or issuer: got %v, want it taken", err)
	}
	failsWith(t, asApp(t, tenant, func(tx pgx.Tx) error {
		return exec(tx, `INSERT INTO identity.principal (tenant_id, id, kind, external_subject, display_name, status, created_by, updated_by)
			VALUES ($1, $2, 'human', 'no-issuer', 'No issuer', 'active', $1, $1)`, tenant, id())
	}), "principal_issuer_with_subject")
}

// TestUnboundPrincipalDownRefused (migration 000585): the down refuses,
// rather than give a subject to, a person or a service whose binding was
// removed, which the check it restores cannot hold (06 §6.4).
func TestUnboundPrincipalDownRefused(t *testing.T) {
	need(t)
	down := migrationNamed(t, "000585_principal_binding").Down
	for _, kind := range []string{"human", "service"} {
		t.Run(kind, func(t *testing.T) {
			tenant := id()
			downRefused(t, down, tenant, []stmt{step(`INSERT INTO identity.principal (tenant_id, id, kind, display_name, status, created_by, updated_by)
				VALUES ($1, $1, $2, 'Unbound', 'active', $1, $1)`, tenant, kind)}, "principals_unbound_kept")
		})
	}
}
