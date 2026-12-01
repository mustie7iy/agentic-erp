package db

import (
	"testing"

	"github.com/jackc/pgx/v5"
)

// closeShort closes the scene's delivery short on the day (S2b6,
// migration 000528), as the application does.
const closeShort = `UPDATE shipping.outbound_delivery SET status = 'closed_short', closed_short_date = $2, version = version + 1 WHERE id = $1`

// closed is the scene's delivery picked, issued in part by partial goods
// issue 1 (2 BOX on 2026-11-20), picked down to it and closed short on
// 2026-11-21.
func (s shippingScene) closed() []stmt {
	return append(s.picked(), s.partial(1), s.partialOf(1, "2"),
		step(`UPDATE shipping.outbound_delivery_item SET picked_quantity = 2 WHERE outbound_delivery_id = $1`, s.delivery),
		step(closeShort, s.delivery, "2026-11-21"))
}

// TestDeliveryClosedShortRules (S2b6, migrations 000528 and 000529;
// ADR-0083 As built S2b6): a delivery closed short names its day, one in
// any other status none; closed, it changes no more, its items neither,
// and it takes no partial goods issue, but a partial goods issue of it is
// reversed and its version moves alone. Its proof of delivery is received
// on or after its last partial goods issue's day not reversed, and not at
// all once every one is reversed.
func TestDeliveryClosedShortRules(t *testing.T) {
	need(t)
	cases := []struct {
		name string
		run  func(s shippingScene) []stmt
		want string // empty: allowed
	}{
		{"closed short", func(s shippingScene) []stmt { return s.closed() }, ""},
		{"closed short without its day", func(s shippingScene) []stmt {
			return append(s.picked(), step(`UPDATE shipping.outbound_delivery SET status = 'closed_short', version = version + 1 WHERE id = $1`, s.delivery))
		}, "outbound_delivery_closed_short"},
		{"a day while created", func(s shippingScene) []stmt {
			return append(s.picked(), step(`UPDATE shipping.outbound_delivery SET closed_short_date = '2026-11-21', version = version + 1 WHERE id = $1`, s.delivery))
		}, "outbound_delivery_closed_short"},
		{"an unknown status", func(s shippingScene) []stmt {
			return append(s.picked(), step(`UPDATE shipping.outbound_delivery SET status = 'closed', version = version + 1 WHERE id = $1`, s.delivery))
		}, "outbound_delivery_status_check"},
		{"goods-issued once closed", func(s shippingScene) []stmt {
			return append(s.closed(), step(shippingIssue, s.delivery, s.document))
		}, "its goods issue is posted, so it changes no more"},
		{"its day changed", func(s shippingScene) []stmt {
			return append(s.closed(), step(`UPDATE shipping.outbound_delivery SET closed_short_date = '2026-11-22' WHERE id = $1`, s.delivery))
		}, "its goods issue is posted, so it changes no more"},
		{"an item picked once closed", func(s shippingScene) []stmt {
			return append(s.closed(), step(`UPDATE shipping.outbound_delivery_item SET picked_quantity = 3 WHERE outbound_delivery_id = $1`, s.delivery))
		}, "so its items change no more"},
		{"a partial goods issue once closed", func(s shippingScene) []stmt {
			return append(s.closed(), s.partial(2), s.partialOf(2, "1"))
		}, "so it takes no partial goods issue"},
		{"a partial goods issue reversed once closed", func(s shippingScene) []stmt {
			return append(s.closed(), step(partialReversal, s.delivery, 1, "2026-11-22", id(), "MD2"),
				step(`UPDATE shipping.outbound_delivery SET version = version + 1 WHERE id = $1`, s.delivery))
		}, ""},
		{"its proof on its last partial goods issue's day", func(s shippingScene) []stmt {
			return append(s.closed(), s.proof("2026-11-20"), step(proofItem, s.tenant, s.delivery, 1, "2", "2", nil))
		}, ""},
		{"its proof before it", func(s shippingScene) []stmt { return append(s.closed(), s.proof("2026-11-19")) },
			"received on or after its goods issue's day"},
		{"its proof corrected to before it", func(s shippingScene) []stmt {
			return append(s.closed(), s.proof("2026-11-20"), step(`UPDATE shipping.outbound_delivery_proof SET received_date = '2026-11-19'`))
		}, "received on or after its goods issue's day"},
		{"its proof on a kept issue's day, a later one reversed", func(s shippingScene) []stmt {
			return append(s.closed(), step(`INSERT INTO shipping.outbound_delivery_partial_issue (tenant_id, outbound_delivery_id, issue_no, goods_issue_date,
				material_document_id, material_document_number, currency, created_by) VALUES ($1, $2, 2, '2026-11-22', gen_random_uuid(), 'MD3', 'EUR', $1)`,
				s.tenant, s.delivery), step(partialReversal, s.delivery, 2, "2026-11-22", id(), "MD4"), s.proof("2026-11-20"))
		}, ""},
		{"its proof once every partial goods issue is reversed", func(s shippingScene) []stmt {
			return append(s.closed(), step(partialReversal, s.delivery, 1, "2026-11-22", id(), "MD2"), s.proof("2026-11-22"))
		}, "received on or after its goods issue's day"},
		{"a proof of one created", func(s shippingScene) []stmt {
			return append(s.picked(), s.partial(1), s.partialOf(1, "2"), s.proof("2026-11-20"))
		}, "received on or after its goods issue's day"},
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
}

// TestDeliveryClosedShortDownRefused (S2b6, migration 000528): the down
// refuses, rather than drops, deliveries closed short (06 §6.4), reading
// every tenant's rows.
func TestDeliveryClosedShortDownRefused(t *testing.T) {
	need(t)
	s := shippingScene{tenant: id(), company: id(), delivery: id(), document: id()}
	downRefused(t, migrationNamed(t, "000528_delivery_closed_short").Down, s.tenant, s.closed(), "outbound deliveries closed short exist")
}
