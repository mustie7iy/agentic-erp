package db

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// TestQuotationRevisionRules (T78a2, migration 000551; ADR-0067, As
// built T78a2): an open quotation is revised only with its next revision
// kept, numbered one above its own, and an answer leaves what was offered,
// its validity and its revision as they are; an item changes, is removed
// (naming the next revision) or is added (numbered after the highest)
// only with an open quotation's next revision kept, a removed item changes
// no more and no item is deleted; a revision is numbered from 2, after a
// version above 1, with net values above zero, a well-formed reason and
// its items as an array, once per number, and is never changed; the rules
// hold for the tables' owner too.
func TestQuotationRevisionRules(t *testing.T) {
	need(t)
	const header = `INSERT INTO sales.quotation (tenant_id, id, document_number, legal_entity_id, customer_id, quotation_date, valid_until,
		currency, net_amount, status, created_by, updated_by)
		VALUES ($1, $2, 'QT1', gen_random_uuid(), gen_random_uuid(), '2026-03-10', '2026-04-10', 'EUR', 300, 'open', $1, $1)`
	const item = `INSERT INTO sales.quotation_item (tenant_id, quotation_id, item_no, description, quantity, uom_code, unit_price, price_unit,
		net_amount, account_id) VALUES ($1, $2, $3, 'Bracket', 1, 'EA', 150, 1, 150, gen_random_uuid())`
	const kept = `INSERT INTO sales.quotation_revision (tenant_id, id, quotation_id, revision, quotation_version, reason, net_amount_before,
		net_amount_after, valid_until_before, valid_until_after, items, created_by, created_by_name)
		VALUES ($1, gen_random_uuid(), $2, $3, 2, $4, 300, $5, '2026-04-10', '2026-04-20', $6, $1, 'Sally Sales')`
	const revise = `UPDATE sales.quotation SET net_amount = 450, valid_until = '2026-04-20', revision = $1, version = version + 1`
	const answer = `UPDATE sales.quotation SET status = 'accepted', version = version + 1`
	type scene struct{ tenant, doc uuid.UUID }
	made := func(s scene, more ...stmt) []stmt {
		return append([]stmt{step(header, s.tenant, s.doc), step(item, s.tenant, s.doc, 1), step(item, s.tenant, s.doc, 2)}, more...)
	}
	revision := func(s scene, no int) stmt { return step(kept, s.tenant, s.doc, no, nil, 450, "[]") }
	owner := step(`SET LOCAL ROLE erp_owner`)
	cases := []struct {
		name string
		run  func(s scene) []stmt
		want string // empty: allowed
	}{
		{"revised with its revision kept", func(s scene) []stmt { return made(s, revision(s, 2), step(revise, 2)) }, ""},
		{"revised twice", func(s scene) []stmt {
			return made(s, revision(s, 2), step(revise, 2), revision(s, 3), step(revise, 3))
		}, ""},
		{"revised without a revision kept", func(s scene) []stmt { return made(s, step(revise, 2)) }, "only an open quotation changes"},
		{"revised without a revision kept, by the tables' owner", func(s scene) []stmt { return made(s, owner, step(revise, 2)) },
			"only an open quotation changes"},
		{"a revision number skipped", func(s scene) []stmt { return made(s, revision(s, 3), step(revise, 3)) }, "only an open quotation changes"},
		{"revised once answered", func(s scene) []stmt { return made(s, step(answer), revision(s, 2), step(revise, 2)) },
			"only an open quotation changes"},
		{"answered with a revision", func(s scene) []stmt {
			return made(s, revision(s, 2), step(`UPDATE sales.quotation SET status = 'accepted', revision = 2`))
		}, "only an open quotation changes"},
		{"answered with a new validity", func(s scene) []stmt {
			return made(s, step(`UPDATE sales.quotation SET status = 'rejected', valid_until = '2026-05-01'`))
		}, "only an open quotation changes"},
		{"made at revision 0", func(s scene) []stmt {
			return []stmt{step(strings.Replace(strings.Replace(header, "created_by, updated_by)", "created_by, updated_by, revision)", 1), "$1, $1)", "$1, $1, 0)", 1),
				s.tenant, s.doc)}
		}, "quotation_revision_positive"},
		{"an item changed with the next revision kept", func(s scene) []stmt {
			return made(s, revision(s, 2), step(`UPDATE sales.quotation_item SET quantity = 2, net_amount = 300 WHERE item_no = 1`), step(revise, 2))
		}, ""},
		{"an item changed without a revision kept", func(s scene) []stmt {
			return made(s, step(`UPDATE sales.quotation_item SET quantity = 2, net_amount = 300 WHERE item_no = 1`))
		}, "an item changes with its open quotation's next revision kept"},
		{"an item changed without a revision kept, by the tables' owner", func(s scene) []stmt {
			return made(s, owner, step(`UPDATE sales.quotation_item SET quantity = 2, net_amount = 300 WHERE item_no = 1`))
		}, "an item changes with its open quotation's next revision kept"},
		{"an item changed with a revision already applied", func(s scene) []stmt {
			return made(s, revision(s, 2), step(revise, 2), step(`UPDATE sales.quotation_item SET quantity = 2, net_amount = 300 WHERE item_no = 1`))
		}, "an item changes with its open quotation's next revision kept"},
		{"an answered quotation's item changed", func(s scene) []stmt {
			return made(s, step(answer), revision(s, 2), step(`UPDATE sales.quotation_item SET quantity = 2, net_amount = 300 WHERE item_no = 1`))
		}, "an item changes with its open quotation's next revision kept"},
		{"what an item names changed", func(s scene) []stmt {
			return made(s, revision(s, 2), step(`UPDATE sales.quotation_item SET description = 'Bolt' WHERE item_no = 1`))
		}, "permission denied"},
		{"an item removed naming the next revision", func(s scene) []stmt {
			return made(s, revision(s, 2), step(`UPDATE sales.quotation_item SET removed_in_revision = 2 WHERE item_no = 1`), step(revise, 2))
		}, ""},
		{"an item removed naming another revision", func(s scene) []stmt {
			return made(s, revision(s, 2), step(`UPDATE sales.quotation_item SET removed_in_revision = 3 WHERE item_no = 1`))
		}, "an item changes with its open quotation's next revision kept"},
		{"an item removed naming revision 1", func(s scene) []stmt {
			return made(s, owner, step(`ALTER TABLE sales.quotation_item DISABLE TRIGGER USER`),
				step(`UPDATE sales.quotation_item SET removed_in_revision = 1 WHERE item_no = 1`))
		}, "quotation_item_removed_in_revision_check"},
		{"a removed item changed", func(s scene) []stmt {
			return made(s, revision(s, 2), step(`UPDATE sales.quotation_item SET removed_in_revision = 2 WHERE item_no = 1`), step(revise, 2),
				revision(s, 3), step(`UPDATE sales.quotation_item SET quantity = 2, net_amount = 300 WHERE item_no = 1`))
		}, "it is removed, so it changes no more"},
		{"an item deleted", func(s scene) []stmt { return made(s, step(`DELETE FROM sales.quotation_item WHERE item_no = 1`)) }, "permission denied"},
		{"an item deleted by the tables' owner", func(s scene) []stmt {
			return made(s, owner, step(`DELETE FROM sales.quotation_item WHERE item_no = 1`))
		}, "DELETE is not allowed"},
		{"an item added with the next revision kept", func(s scene) []stmt {
			return made(s, revision(s, 2), step(item, s.tenant, s.doc, 3), step(revise, 2))
		}, ""},
		{"an item added after a removed one", func(s scene) []stmt {
			return made(s, revision(s, 2), step(`UPDATE sales.quotation_item SET removed_in_revision = 2 WHERE item_no = 2`), step(item, s.tenant, s.doc, 3))
		}, ""},
		{"an item added without a revision kept", func(s scene) []stmt {
			return made(s, revision(s, 2), step(revise, 2), step(item, s.tenant, s.doc, 3))
		}, "an item is added to an open quotation with a kept revision"},
		{"an item added to an answered quotation", func(s scene) []stmt { return made(s, step(answer), step(item, s.tenant, s.doc, 3)) },
			"an item is added to an open quotation with a kept revision"},
		{"an item added by the tables' owner without a revision kept", func(s scene) []stmt {
			return made(s, owner, step(answer), step(item, s.tenant, s.doc, 3))
		}, "an item is added to an open quotation with a kept revision"},
		{"an item added numbered below the highest", func(s scene) []stmt {
			return []stmt{step(header, s.tenant, s.doc), step(item, s.tenant, s.doc, 2), revision(s, 2), step(item, s.tenant, s.doc, 1)}
		}, "an item added is numbered after the quotation's highest"},
		{"a revision numbered 1", func(s scene) []stmt { return made(s, revision(s, 1)) }, "quotation_revision_no_check"},
		{"a revision numbered twice", func(s scene) []stmt { return made(s, revision(s, 2), revision(s, 2)) }, "quotation_revision_once"},
		{"a revision of no quotation", func(s scene) []stmt { return []stmt{revision(s, 2)} }, "quotation_revision_quotation_fkey"},
		{"a revision after version 1", func(s scene) []stmt {
			return made(s, step(strings.Replace(kept, "$3, 2, $4", "$3, 1, $4", 1), s.tenant, s.doc, 2, nil, 450, "[]"))
		}, "quotation_revision_version_check"},
		{"a net value of zero after it", func(s scene) []stmt { return made(s, step(kept, s.tenant, s.doc, 2, nil, 0, "[]")) },
			"quotation_revision_net_after_positive"},
		{"a net value of zero before it", func(s scene) []stmt {
			return made(s, step(strings.Replace(kept, "$4, 300", "$4, 0", 1), s.tenant, s.doc, 2, nil, 450, "[]"))
		}, "quotation_revision_net_before_positive"},
		{"a reason of white space", func(s scene) []stmt { return made(s, step(kept, s.tenant, s.doc, 2, "  ", 450, "[]")) },
			"quotation_revision_reason_check"},
		{"a reason of 500", func(s scene) []stmt {
			return made(s, step(kept, s.tenant, s.doc, 2, strings.Repeat("r", 500), 450, "[]"))
		}, ""},
		{"a reason of 501", func(s scene) []stmt {
			return made(s, step(kept, s.tenant, s.doc, 2, strings.Repeat("r", 501), 450, "[]"))
		},
			"quotation_revision_reason_check"},
		{"items that are no array", func(s scene) []stmt { return made(s, step(kept, s.tenant, s.doc, 2, nil, 450, "{}")) },
			"quotation_revision_items_check"},
		{"a revision changed", func(s scene) []stmt {
			return made(s, revision(s, 2), step(`UPDATE sales.quotation_revision SET reason = 'Later'`))
		},
			"permission denied"},
		{"a revision changed by the tables' owner", func(s scene) []stmt {
			return made(s, revision(s, 2), owner, step(`UPDATE sales.quotation_revision SET reason = 'Later'`))
		}, "UPDATE is not allowed"},
		{"a revision deleted by the tables' owner", func(s scene) []stmt {
			return made(s, revision(s, 2), owner, step(`DELETE FROM sales.quotation_revision`))
		}, "DELETE is not allowed"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := scene{tenant: id(), doc: id()}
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

// TestQuotationRevisionRevert (T78a2, migration 000551's down): the
// revert is refused, before it changes anything, while a quotation has
// been revised, a revision is kept or an item is removed.
func TestQuotationRevisionRevert(t *testing.T) {
	need(t)
	down := ""
	for _, m := range Migrations() {
		if strings.HasSuffix(m.Name, "_sales_quotation_revision") {
			down = m.Down
		}
	}
	if down == "" {
		t.Fatal("got no migration named …_sales_quotation_revision in db/migrations, want the one the test is about")
	}
	for name, revised := range map[string]string{
		"a quotation revised": `UPDATE sales.quotation SET revision = 2 WHERE id = $1`,
		"a revision kept": `INSERT INTO sales.quotation_revision (tenant_id, id, quotation_id, revision, quotation_version, net_amount_before,
			net_amount_after, valid_until_before, valid_until_after, items, created_by, created_by_name)
			SELECT tenant_id, gen_random_uuid(), id, 2, 2, 100, 100, valid_until, valid_until, '[]', tenant_id, 'Sally Sales' FROM sales.quotation WHERE id = $1`,
		"an item removed": `UPDATE sales.quotation_item SET removed_in_revision = 2 WHERE quotation_id = $1`,
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			tx, err := testDB.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback(ctx)
			tenant, doc := id(), id()
			if err := all(tx, step(`SELECT set_config('app.tenant_id', $1, true)`, tenant.String()),
				step(`INSERT INTO sales.quotation (tenant_id, id, document_number, legal_entity_id, customer_id, quotation_date, valid_until,
					currency, net_amount, status, created_by, updated_by)
					VALUES ($1, $2, 'QT1', gen_random_uuid(), gen_random_uuid(), '2026-03-10', '2026-04-10', 'EUR', 100, 'open', $1, $1)`, tenant, doc),
				step(`INSERT INTO sales.quotation_item (tenant_id, quotation_id, item_no, description, quantity, uom_code, unit_price, price_unit,
					net_amount, account_id) VALUES ($1, $2, 1, 'Bracket', 1, 'EA', 100, 1, 100, gen_random_uuid())`, tenant, doc),
				step(`ALTER TABLE sales.quotation DISABLE TRIGGER USER`), step(`ALTER TABLE sales.quotation_item DISABLE TRIGGER USER`),
				step(revised, doc)); err != nil {
				t.Fatal(err)
			}
			failsWith(t, exec(tx, down), "reverting would drop their revisions")
		})
	}
}
