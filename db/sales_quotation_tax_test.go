package db

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// TestSalesQuotationTaxRules (V244, migration 000657; ADR-0067, As built
// V244): a quotation's output tax is none or not negative, with the
// revision it was calculated at, not after the quotation's; the customer's
// answer leaves both as they were, also for the tables' owner; a revision
// kept may calculate it again, a quotation made before V244 included, or
// leave it at its revision, as the previous version's does.
func TestSalesQuotationTaxRules(t *testing.T) {
	need(t)
	const quotation = `INSERT INTO sales.quotation (tenant_id, id, document_number, legal_entity_id, customer_id, quotation_date, valid_until,
		currency, net_amount, tax_amount, tax_revision, status, created_by, updated_by)
		VALUES ($1, $2, 'QT1', gen_random_uuid(), gen_random_uuid(), '2026-03-12', '2026-04-12', 'EUR', 100, $3, $4, 'open', $1, $1)`
	const answer = `UPDATE sales.quotation SET status = 'accepted', tax_amount = $2, version = version + 1 WHERE id = $1`
	const kept = `INSERT INTO sales.quotation_revision (tenant_id, id, quotation_id, revision, quotation_version, net_amount_before, net_amount_after,
		valid_until_before, valid_until_after, items, created_by, created_by_name)
		VALUES ($1, gen_random_uuid(), $2, 2, 2, 100, 100, '2026-04-12', '2026-04-19', '[]', $1, 'Ann')`
	const revise = `UPDATE sales.quotation SET revision = 2, valid_until = '2026-04-19', tax_amount = $2, tax_revision = 2, version = version + 1 WHERE id = $1`
	// reviseBefore is a revision as the previous version writes it: the tax as it was.
	const reviseBefore = `UPDATE sales.quotation SET revision = 2, valid_until = '2026-04-19', net_amount = 50, version = version + 1 WHERE id = $1`
	const answerAt = `UPDATE sales.quotation SET status = 'accepted', tax_revision = $2, version = version + 1 WHERE id = $1`
	type scene struct{ tenant, quotation uuid.UUID }
	made := func(s scene, tax any, more ...stmt) []stmt {
		var at any
		if tax != nil {
			at = 1
		}
		return append([]stmt{step(quotation, s.tenant, s.quotation, tax, at)}, more...)
	}
	cases := []struct {
		name string
		run  func(s scene) []stmt
		want string // empty: allowed
	}{
		{"a quotation with its tax", func(s scene) []stmt { return made(s, 19) }, ""},
		{"a quotation of no tax", func(s scene) []stmt { return made(s, 0) }, ""},
		{"a quotation made before V244", func(s scene) []stmt { return made(s, nil) }, ""},
		{"a negative tax", func(s scene) []stmt { return made(s, -1) }, "quotation_tax_not_negative"},
		{"a tax without its revision", func(s scene) []stmt { return []stmt{step(quotation, s.tenant, s.quotation, 19, nil)} },
			"quotation_tax_revision"},
		{"a revision without a tax", func(s scene) []stmt { return []stmt{step(quotation, s.tenant, s.quotation, nil, 1)} },
			"quotation_tax_revision"},
		{"a tax of revision 0", func(s scene) []stmt { return []stmt{step(quotation, s.tenant, s.quotation, 19, 0)} },
			"quotation_tax_revision"},
		{"a tax of a revision after the quotation's", func(s scene) []stmt { return []stmt{step(quotation, s.tenant, s.quotation, 19, 2)} },
			"quotation_tax_revision"},
		{"answered with its tax's revision changed", func(s scene) []stmt {
			return made(s, 19, step(kept, s.tenant, s.quotation), step(reviseBefore, s.quotation), step(answerAt, s.quotation, 2))
		}, "only an open quotation changes, by being accepted or rejected, or by a revision kept"},
		{"revised by the previous version, the tax left at its revision", func(s scene) []stmt {
			return made(s, 19, step(kept, s.tenant, s.quotation), step(reviseBefore, s.quotation))
		}, ""},
		{"answered, its tax as it was", func(s scene) []stmt { return made(s, 19, step(answer, s.quotation, 19)) }, ""},
		{"answered, none as it had none", func(s scene) []stmt { return made(s, nil, step(answer, s.quotation, nil)) }, ""},
		{"answered with its tax changed", func(s scene) []stmt { return made(s, 19, step(answer, s.quotation, 20)) },
			"only an open quotation changes, by being accepted or rejected, or by a revision kept"},
		{"answered with a tax it did not have", func(s scene) []stmt { return made(s, nil, step(answer, s.quotation, 19)) },
			"only an open quotation changes, by being accepted or rejected, or by a revision kept"},
		{"answered with its tax changed, by the tables' owner", func(s scene) []stmt {
			return made(s, 19, step(`SET LOCAL ROLE erp_owner`), step(answer, s.quotation, 20))
		}, "only an open quotation changes, by being accepted or rejected, or by a revision kept"},
		{"revised, its tax calculated again", func(s scene) []stmt {
			return made(s, 19, step(kept, s.tenant, s.quotation), step(revise, s.quotation, 38))
		}, ""},
		{"revised, a quotation made before V244 given its tax", func(s scene) []stmt {
			return made(s, nil, step(kept, s.tenant, s.quotation), step(revise, s.quotation, 19))
		}, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := scene{tenant: id(), quotation: id()}
			err := asApp(t, s.tenant, func(tx pgx.Tx) error { return all(tx, c.run(s)...) })
			if c.want != "" {
				failsWith(t, err, c.want)
				return
			}
			if err != nil {
				t.Fatalf("got %v, want no error", err)
			}
		})
	}
}

// TestSalesQuotationTaxRevert (V244, migration 000657's down): the revert
// is refused, before it changes anything, while a quotation shows its tax.
func TestSalesQuotationTaxRevert(t *testing.T) {
	need(t)
	down := ""
	for _, m := range Migrations() {
		if strings.HasSuffix(m.Name, "_sales_quotation_tax") {
			down = m.Down
		}
	}
	if down == "" {
		t.Fatal("got no migration named …_sales_quotation_tax in db/migrations, want the one the test is about")
	}
	ctx := context.Background()
	tx, err := testDB.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	tenant := id()
	if err := all(tx, step(`SELECT set_config('app.tenant_id', $1, true)`, tenant.String()),
		step(`INSERT INTO sales.quotation (tenant_id, id, document_number, legal_entity_id, customer_id, quotation_date, valid_until, currency,
			net_amount, tax_amount, tax_revision, status, created_by, updated_by) VALUES ($1, gen_random_uuid(), 'QT1', gen_random_uuid(),
			gen_random_uuid(), '2026-03-12', '2026-04-12', 'EUR', 100, 19, 1, 'open', $1, $1)`, tenant)); err != nil {
		t.Fatal(err)
	}
	failsWith(t, exec(tx, down), "reverting would drop it")
}
