package db

import (
	"testing"

	"github.com/jackc/pgx/v5"
)

// cancelDelivery cancels the scene's delivery on the day for the reason
// (S2b7, migration 000547), as the application does.
const cancelDelivery = `UPDATE shipping.outbound_delivery SET status = 'cancelled', cancelled_date = $2, cancellation_reason = $3, version = version + 1
	WHERE id = $1`

// cancelled is the scene's delivery picked and cancelled on 2026-11-21.
func (s shippingScene) cancelled() []stmt {
	return append(s.picked(), step(cancelDelivery, s.delivery, "2026-11-21", "Not needed"))
}

// TestDeliveryCancellationRules (S2b7, migrations 000547 and 000548;
// ADR-0083 As built S2b7): a cancelled delivery names its day and a
// reason that is not white space and at most 2000 characters, one in any
// other status neither; it is cancelled only while no partial goods issue
// of it stands not reversed; cancelled, it changes no more, its items
// neither, and it takes no goods issue, partial goods issue or proof of
// delivery, but its shipment is recorded.
func TestDeliveryCancellationRules(t *testing.T) {
	need(t)
	long := make([]byte, 2001)
	for i := range long {
		long[i] = 'x'
	}
	cases := []struct {
		name string
		run  func(s shippingScene) []stmt
		want string // empty: allowed
	}{
		{"cancelled", func(s shippingScene) []stmt { return s.cancelled() }, ""},
		{"cancelled, its partial goods issue reversed", func(s shippingScene) []stmt {
			return append(s.picked(), s.partial(1), s.partialOf(1, "2"), step(partialReversal, s.delivery, 1, "2026-11-21", id(), "MD2"),
				step(cancelDelivery, s.delivery, "2026-11-21", "Not needed"))
		}, ""},
		{"cancelled with a partial goods issue standing", func(s shippingScene) []stmt {
			return append(s.picked(), s.partial(1), s.partialOf(1, "2"), step(cancelDelivery, s.delivery, "2026-11-21", "Not needed"))
		}, "so it is not cancelled"},
		{"cancelled without its day", func(s shippingScene) []stmt {
			return append(s.picked(), step(`UPDATE shipping.outbound_delivery SET status = 'cancelled', cancellation_reason = 'x', version = version + 1
				WHERE id = $1`, s.delivery))
		}, "outbound_delivery_cancelled"},
		{"cancelled without a reason", func(s shippingScene) []stmt {
			return append(s.picked(), step(`UPDATE shipping.outbound_delivery SET status = 'cancelled', cancelled_date = '2026-11-21', version = version + 1
				WHERE id = $1`, s.delivery))
		}, "outbound_delivery_cancelled"},
		{"a reason while created", func(s shippingScene) []stmt {
			return append(s.picked(), step(`UPDATE shipping.outbound_delivery SET cancellation_reason = 'x', version = version + 1 WHERE id = $1`, s.delivery))
		}, "outbound_delivery_cancelled"},
		{"a reason of white space", func(s shippingScene) []stmt {
			return append(s.picked(), step(cancelDelivery, s.delivery, "2026-11-21", "  "))
		}, "outbound_delivery_cancellation_reason_check"},
		{"a reason too long", func(s shippingScene) []stmt {
			return append(s.picked(), step(cancelDelivery, s.delivery, "2026-11-21", string(long)))
		}, "outbound_delivery_cancellation_reason_check"},
		{"goods-issued once cancelled", func(s shippingScene) []stmt {
			return append(s.cancelled(), step(shippingIssue, s.delivery, s.document))
		}, "its goods issue is posted, so it changes no more"},
		{"its reason changed", func(s shippingScene) []stmt {
			return append(s.cancelled(), step(`UPDATE shipping.outbound_delivery SET cancellation_reason = 'other' WHERE id = $1`, s.delivery))
		}, "its goods issue is posted, so it changes no more"},
		{"an item picked once cancelled", func(s shippingScene) []stmt {
			return append(s.cancelled(), step(`UPDATE shipping.outbound_delivery_item SET picked_quantity = 3 WHERE outbound_delivery_id = $1`, s.delivery))
		}, "so its items change no more"},
		{"a partial goods issue once cancelled", func(s shippingScene) []stmt {
			return append(s.cancelled(), s.partial(1), s.partialOf(1, "1"))
		}, "so it takes no partial goods issue"},
		{"a proof once cancelled", func(s shippingScene) []stmt { return append(s.cancelled(), s.proof("2026-11-21")) },
			"received on or after its goods issue's day"},
		{"its shipment once cancelled", func(s shippingScene) []stmt {
			return append(s.cancelled(), step(`UPDATE shipping.outbound_delivery SET shipment_number = 'SH1', carrier_code = 'DHL', freight_amount = 0,
				freight_currency = 'EUR', shipment_recorded_at = now(), version = version + 1 WHERE id = $1`, s.delivery))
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
	t.Run("with a partial goods issue standing, as the owner", func(t *testing.T) {
		s := shippingScene{tenant: id(), company: id(), delivery: id(), document: id()}
		err := asApp(t, s.tenant, asOwner(func(tx pgx.Tx) error {
			return all(tx, append(s.picked(), s.partial(1), s.partialOf(1, "2"), step(cancelDelivery, s.delivery, "2026-11-21", "Not needed"))...)
		}))
		failsWith(t, err, "so it is not cancelled")
	})
}

// TestDeliveryCancellationDownRefused (S2b7, migration 000547): the down
// refuses, rather than drops, cancelled deliveries (06 §6.4), reading
// every tenant's rows.
func TestDeliveryCancellationDownRefused(t *testing.T) {
	need(t)
	s := shippingScene{tenant: id(), company: id(), delivery: id(), document: id()}
	downRefused(t, migrationNamed(t, "000547_delivery_cancellation").Down, s.tenant, s.cancelled(), "cancelled outbound deliveries exist")
}
