package db

import (
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Cycles whose receivers share by actual values (T60s, migrations
// 000549-000550; ADR-0064 As built T60s).

const actualCycleSQL = `INSERT INTO controlling.allocation_cycle (tenant_id, id, legal_entity_id, code, name, kind, sender_cost_center_id, share_basis,
	basis_account_ids, created_by, updated_by) VALUES ($1, $2, $3, $4, 'Cycle', 'distribution', $5, $6, $7, $8, $8)`

// accounts are n new account ids, as a cycle names its basis accounts.
func accounts(n int) []*uuid.UUID {
	out := make([]*uuid.UUID, n)
	for i := range out {
		a := id()
		out[i] = &a
	}
	return out
}

func TestAllocationActualValueRules(t *testing.T) {
	need(t)
	f := newFixture(t)
	// write writes a cycle of the basis with the accounts (nil for none)
	// and receivers with the shares given (nil for none), in one
	// transaction.
	write := func(t *testing.T, cycle uuid.UUID, code, basis string, accounts []*uuid.UUID, shares ...any) error {
		t.Helper()
		return asApp(t, f.tenant, func(tx pgx.Tx) error {
			if err := exec(tx, actualCycleSQL, f.tenant, cycle, f.entity, code, id(), basis, accounts, f.actor); err != nil {
				return err
			}
			for i, s := range shares {
				if err := exec(tx, allocationReceiverSQL, f.tenant, cycle, i+1, id(), s); err != nil {
					return err
				}
			}
			return nil
		})
	}
	cycle := id()
	if err := write(t, cycle, "ACTUAL", "actual_values", accounts(2), nil, nil); err != nil {
		t.Fatalf("a cycle by actual values: %v", err)
	}
	for name, c := range map[string]struct {
		basis    string
		accounts []*uuid.UUID
		shares   []any
		want     string
	}{
		"actual values without accounts":          {"actual_values", nil, []any{nil}, "allocation_cycle_basis_accounts"},
		"actual values with an empty list":        {"actual_values", []*uuid.UUID{}, []any{nil}, "allocation_cycle_basis_accounts"},
		"actual values with 21 accounts":          {"actual_values", accounts(21), []any{nil}, "allocation_cycle_basis_accounts"},
		"an account that is none in the list":     {"actual_values", append(accounts(1), nil), []any{nil}, "allocation_cycle_basis_accounts"},
		"accounts on fixed percentages":           {"fixed_percentages", accounts(1), []any{10000}, "allocation_cycle_basis_accounts"},
		"a receiver with a share by actual value": {"actual_values", accounts(1), []any{10000}, "none has a share of its own"},
		"a cycle by actual values without one":    {"actual_values", accounts(1), nil, "so it has receivers"},
		"a basis that is none":                    {"plan_values", nil, []any{nil}, "allocation_cycle_share_basis"},
	} {
		t.Run(name, func(t *testing.T) {
			failsWith(t, write(t, id(), "X", c.basis, c.accounts, c.shares...), c.want)
		})
	}
	t.Run("a cycle's basis accounts changed", func(t *testing.T) {
		failsWith(t, asApp(t, f.tenant, func(tx pgx.Tx) error {
			return exec(tx, `UPDATE controlling.allocation_cycle SET basis_account_ids = $2, version = version + 1 WHERE id = $1`, cycle, accounts(1))
		}), "keeps its company, code, kind, sender, assessment account, share basis, key figure and basis accounts")
	})
}
