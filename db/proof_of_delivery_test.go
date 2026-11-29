package db

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

// The statements of a proof of delivery of the scene's delivery (S2a2,
// migration 000515): the proof, its customer the delivery's, and an item.
const (
	proofOf = `INSERT INTO shipping.outbound_delivery_proof (tenant_id, outbound_delivery_id, customer_id, received_date, signed_by_name, recorded_at,
		recorded_by, recorded_by_name) SELECT $1, $2, d.customer_id, $3::date, $4, now(), $1, 'Wade Clerk' FROM shipping.outbound_delivery d WHERE d.id = $2`
	proofItem = `INSERT INTO shipping.outbound_delivery_proof_item (tenant_id, outbound_delivery_id, item_no, issued_quantity, received_quantity,
		difference_reason) VALUES ($1, $2, $3, $4::numeric, $5::numeric, $6)`
)

// proof is the scene's delivery's proof of delivery, received on the day,
// signed by no one.
func (s shippingScene) proof(day string) stmt { return step(proofOf, s.tenant, s.delivery, day, nil) }

// received is what the proof says of item 1: received of 5 issued, why
// less.
func (s shippingScene) received(qty string, reason any) stmt {
	return step(proofItem, s.tenant, s.delivery, 1, "5", qty, reason)
}

// TestProofOfDeliveryRules (S2a2, migration 000515; ADR-0083 As built
// S2a2): a delivery's proof of delivery is one per delivery, of its own
// customer, while its goods issue is posted and not reversed, received on
// or after its goods issue's day; who signed for it 1 to 80 characters
// when given, who recorded it named in 1 to 200. Its items are items of
// the delivery, received from zero to what was issued, a reason (short or
// damaged) exactly when less. A correction changes the day, the signer,
// the recorder and the items' received quantities and reasons, never what
// was issued; nothing is deleted. Once a proof exists, the delivery's
// goods issue and its partial goods issues are not reversed.
func TestProofOfDeliveryRules(t *testing.T) {
	need(t)
	cases := []struct {
		name string
		run  func(s shippingScene) []stmt
		want string // empty: allowed
	}{
		{"received in full", func(s shippingScene) []stmt { return append(s.issued(), s.proof("2026-11-20"), s.received("5", nil)) }, ""},
		{"received short", func(s shippingScene) []stmt {
			return append(s.issued(), s.proof("2026-11-21"), s.received("4", "short"))
		}, ""},
		{"received damaged, none of it", func(s shippingScene) []stmt {
			return append(s.issued(), s.proof("2026-11-21"), s.received("0", "damaged"))
		}, ""},
		{"signed by someone", func(s shippingScene) []stmt {
			return append(s.issued(), step(proofOf, s.tenant, s.delivery, "2026-11-20", strings.Repeat("D", 80)))
		}, ""},
		{"a signer of 81 characters", func(s shippingScene) []stmt {
			return append(s.issued(), step(proofOf, s.tenant, s.delivery, "2026-11-20", strings.Repeat("D", 81)))
		}, "outbound_delivery_proof_signed_by_check"},
		{"an empty signer", func(s shippingScene) []stmt {
			return append(s.issued(), step(proofOf, s.tenant, s.delivery, "2026-11-20", ""))
		},
			"outbound_delivery_proof_signed_by_check"},
		{"an empty recorder's name", func(s shippingScene) []stmt {
			return append(s.issued(), s.proof("2026-11-20"), step(`UPDATE shipping.outbound_delivery_proof SET recorded_by_name = ''`))
		}, "outbound_delivery_proof_recorded_by_check"},
		{"a recorder's name of 201 characters", func(s shippingScene) []stmt {
			return append(s.issued(), s.proof("2026-11-20"), step(`UPDATE shipping.outbound_delivery_proof SET recorded_by_name = $1`, strings.Repeat("W", 201)))
		}, "outbound_delivery_proof_recorded_by_check"},
		{"twice", func(s shippingScene) []stmt { return append(s.issued(), s.proof("2026-11-20"), s.proof("2026-11-21")) }, "outbound_delivery_proof_pkey"},
		{"another customer's", func(s shippingScene) []stmt {
			return append(s.issued(), step(`INSERT INTO shipping.outbound_delivery_proof (tenant_id, outbound_delivery_id, customer_id, received_date, recorded_at,
				recorded_by, recorded_by_name) VALUES ($1, $2, gen_random_uuid(), '2026-11-20', now(), $1, 'Wade Clerk')`, s.tenant, s.delivery))
		}, "outbound_delivery_proof_delivery_fkey"},
		{"of a delivery created", func(s shippingScene) []stmt { return append(s.made(), s.proof("2026-11-20")) }, "received on or after its goods issue's day"},
		{"received before the goods issue", func(s shippingScene) []stmt { return append(s.issued(), s.proof("2026-11-19")) }, "received on or after its goods issue's day"},
		{"corrected to before the goods issue", func(s shippingScene) []stmt {
			return append(s.issued(), s.proof("2026-11-20"), step(`UPDATE shipping.outbound_delivery_proof SET received_date = '2026-11-19'`))
		}, "received on or after its goods issue's day"},
		{"corrected", func(s shippingScene) []stmt {
			return append(s.issued(), s.proof("2026-11-20"), s.received("4", "short"),
				step(`UPDATE shipping.outbound_delivery_proof SET received_date = '2026-11-22', signed_by_name = 'Dana', recorded_at = now(), recorded_by = $1,
					recorded_by_name = 'Sally Admin'`, s.tenant),
				step(`UPDATE shipping.outbound_delivery_proof_item SET received_quantity = 5, difference_reason = NULL`))
		}, ""},
		{"its customer changed", func(s shippingScene) []stmt {
			return append(s.issued(), s.proof("2026-11-20"), step(`UPDATE shipping.outbound_delivery_proof SET customer_id = gen_random_uuid()`))
		}, "permission denied"},
		{"deleted", func(s shippingScene) []stmt {
			return append(s.issued(), s.proof("2026-11-20"), step(`DELETE FROM shipping.outbound_delivery_proof`))
		}, "permission denied"},
		{"an item of no proof", func(s shippingScene) []stmt { return append(s.issued(), s.received("5", nil)) }, "outbound_delivery_proof_item_proof_fkey"},
		{"an item the delivery lacks", func(s shippingScene) []stmt {
			return append(s.issued(), s.proof("2026-11-20"), step(proofItem, s.tenant, s.delivery, 2, "5", "5", nil))
		}, "outbound_delivery_proof_item_item_fkey"},
		{"an item twice", func(s shippingScene) []stmt {
			return append(s.issued(), s.proof("2026-11-20"), s.received("5", nil), s.received("4", "short"))
		}, "outbound_delivery_proof_item_pkey"},
		{"issued below zero", func(s shippingScene) []stmt {
			return append(s.issued(), s.proof("2026-11-20"), step(proofItem, s.tenant, s.delivery, 1, "-1", "0", "short"))
		}, "outbound_delivery_proof_item_issued_check"},
		{"received more than issued", func(s shippingScene) []stmt {
			return append(s.issued(), s.proof("2026-11-20"), s.received("6", "short"))
		},
			"outbound_delivery_proof_item_received_check"},
		{"received below zero", func(s shippingScene) []stmt {
			return append(s.issued(), s.proof("2026-11-20"), s.received("-1", "short"))
		},
			"outbound_delivery_proof_item_received_check"},
		{"short without a reason", func(s shippingScene) []stmt { return append(s.issued(), s.proof("2026-11-20"), s.received("4", nil)) },
			"outbound_delivery_proof_item_difference"},
		{"in full with a reason", func(s shippingScene) []stmt {
			return append(s.issued(), s.proof("2026-11-20"), s.received("5", "short"))
		},
			"outbound_delivery_proof_item_difference"},
		{"an unknown reason", func(s shippingScene) []stmt {
			return append(s.issued(), s.proof("2026-11-20"), s.received("4", "lost"))
		},
			"outbound_delivery_proof_item_reason_check"},
		{"what was issued changed", func(s shippingScene) []stmt {
			return append(s.issued(), s.proof("2026-11-20"), s.received("5", nil), step(`UPDATE shipping.outbound_delivery_proof_item SET issued_quantity = 6`))
		}, "permission denied"},
		{"an item deleted", func(s shippingScene) []stmt {
			return append(s.issued(), s.proof("2026-11-20"), s.received("5", nil), step(`DELETE FROM shipping.outbound_delivery_proof_item`))
		}, "permission denied"},
		{"the goods issue reversed after it", func(s shippingScene) []stmt {
			return append(s.issued(), s.proof("2026-11-20"), s.reverse("goods_issue_reversed", "2026-11-21", id(), "MD2"))
		}, "its proof of delivery is recorded"},
		{"the goods issue reversed without one", func(s shippingScene) []stmt {
			return append(s.issued(), s.reverse("goods_issue_reversed", "2026-11-21", id(), "MD2"))
		}, ""},
		{"a partial goods issue reversed after it", func(s shippingScene) []stmt {
			return append(s.picked(), s.partial(1), s.partialOf(1, "2"), step(shippingIssue, s.delivery, s.document), s.proof("2026-11-20"),
				step(partialReversal, s.delivery, 1, "2026-11-21", id(), "MD2"))
		}, "its proof of delivery is recorded"},
		{"a partial goods issue reversed without one", func(s shippingScene) []stmt {
			return append(s.picked(), s.partial(1), s.partialOf(1, "2"), step(shippingIssue, s.delivery, s.document),
				step(partialReversal, s.delivery, 1, "2026-11-21", id(), "MD2"))
		}, ""},
		{"a delivery with a proof touched", func(s shippingScene) []stmt {
			return append(s.issued(), s.proof("2026-11-20"), step(`UPDATE shipping.outbound_delivery SET version = version + 1 WHERE id = $1`, s.delivery))
		}, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := shippingScene{tenant: id(), company: id(), delivery: id(), document: id()}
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
	t.Run("another tenant's proof", func(t *testing.T) {
		s := shippingScene{tenant: id(), company: id(), delivery: id(), document: id()}
		err := asApp(t, s.tenant, func(tx pgx.Tx) error {
			return all(tx, append(s.issued(), step(proofOf, id(), s.delivery, "2026-11-20", nil))...)
		})
		failsWith(t, err, "row-level security")
	})
}

// TestProofOfDeliveryAsOwner (S2a2, migration 000515): past the grants,
// as the owner, a proof is not deleted nor moved to another delivery or
// customer, and its items are not deleted nor what was issued changed.
func TestProofOfDeliveryAsOwner(t *testing.T) {
	need(t)
	ctx := context.Background()
	for name, change := range map[string]string{
		"a proof deleted":           `DELETE FROM shipping.outbound_delivery_proof WHERE outbound_delivery_id = $1`,
		"a proof's customer":        `UPDATE shipping.outbound_delivery_proof SET customer_id = gen_random_uuid() WHERE outbound_delivery_id = $1`,
		"an item deleted":           `DELETE FROM shipping.outbound_delivery_proof_item WHERE outbound_delivery_id = $1`,
		"an item's issued quantity": `UPDATE shipping.outbound_delivery_proof_item SET issued_quantity = 6 WHERE outbound_delivery_id = $1`,
		"an item's number":          `UPDATE shipping.outbound_delivery_proof_item SET item_no = 2 WHERE outbound_delivery_id = $1`,
	} {
		t.Run(name, func(t *testing.T) {
			s := shippingScene{tenant: id(), company: id(), delivery: id(), document: id()}
			tx, err := testDB.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback(ctx)
			if _, err := tx.Exec(ctx, "SELECT set_config('app.tenant_id', $1, true)", s.tenant.String()); err != nil {
				t.Fatal(err)
			}
			if err := all(tx, append(s.issued(), s.proof("2026-11-20"), s.received("5", nil))...); err != nil {
				t.Fatal(err)
			}
			failsWith(t, exec(tx, change, s.delivery), "insert-only")
		})
	}
}

// TestProofOfDeliveryDownRefused (S2a2, migration 000515): the down
// refuses, rather than drops, proofs of delivery (06 §6.4), reading every
// tenant's rows: a migrating role held to row-level security fails it
// rather than finding none.
func TestProofOfDeliveryDownRefused(t *testing.T) {
	need(t)
	ctx := context.Background()
	tx, err := testDB.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	s := shippingScene{tenant: id(), company: id(), delivery: id(), document: id()}
	if _, err := tx.Exec(ctx, "SELECT set_config('app.tenant_id', $1, true)", s.tenant.String()); err != nil {
		t.Fatal(err)
	}
	if err := all(tx, append(s.issued(), s.proof("2026-11-20"), step(`SELECT set_config('app.tenant_id', '', true)`), step(`SAVEPOINT migrator`))...); err != nil {
		t.Fatal(err)
	}
	down := migrationNamed(t, "000515_proof_of_delivery").Down
	if err := asMigrator(tx); err != nil {
		t.Fatal(err)
	}
	failsWith(t, exec(tx, down), "row-level security")
	if err := exec(tx, `ROLLBACK TO SAVEPOINT migrator`); err != nil {
		t.Fatal(err)
	}
	failsWith(t, exec(tx, down), "proofs of delivery of outbound deliveries exist")
}
