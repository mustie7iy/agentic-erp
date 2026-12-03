package db

import (
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

// closeShortFor closes the scene's delivery short on 2026-11-21 with a
// reason, its description and a note (S2b8, migration 000560), as the
// application does.
const closeShortFor = `UPDATE shipping.outbound_delivery SET status = 'closed_short', closed_short_date = '2026-11-21', shortfall_reason_code = $2,
	shortfall_reason = $3, shortfall_note = $4, version = version + 1 WHERE id = $1`

// shortFor is the scene's delivery issued in part, picked down to it and
// closed short with the reason, its description and the note.
func (s shippingScene) shortFor(code, description, note any) []stmt {
	return append(s.picked(), s.partial(1), s.partialOf(1, "2"),
		step(`UPDATE shipping.outbound_delivery_item SET picked_quantity = 2 WHERE outbound_delivery_id = $1`, s.delivery),
		step(closeShortFor, s.delivery, code, description, note))
}

// TestDeliveryShortfallReasonRules (S2b8, migration 000560; ADR-0083 As
// built S2b8): a delivery closed short names a reason's code of 1 to 10
// capitals, digits or underscores with a description of 1 to 80
// characters, or neither, and a note that is not white space and at most
// 2000 characters, or none; a delivery not closed short names none of
// them; closed short, they change no more.
func TestDeliveryShortfallReasonRules(t *testing.T) {
	need(t)
	cases := []struct {
		name string
		run  func(s shippingScene) []stmt
		want string // empty: allowed
	}{
		{"a reason and a note", func(s shippingScene) []stmt { return s.shortFor("DAMAGED", "Damaged in the warehouse", "Two cracked") }, ""},
		{"a reason alone", func(s shippingScene) []stmt { return s.shortFor("DAMAGED", "Damaged in the warehouse", nil) }, ""},
		{"a note alone", func(s shippingScene) []stmt { return s.shortFor(nil, nil, "Two cracked") }, ""},
		{"neither", func(s shippingScene) []stmt { return s.shortFor(nil, nil, nil) }, ""},
		{"a code without its description", func(s shippingScene) []stmt { return s.shortFor("DAMAGED", nil, nil) },
			"outbound_delivery_shortfall_reason"},
		{"a description without its code", func(s shippingScene) []stmt { return s.shortFor(nil, "Damaged", nil) },
			"outbound_delivery_shortfall_reason"},
		{"a code in small letters", func(s shippingScene) []stmt { return s.shortFor("damaged", "Damaged", nil) },
			"outbound_delivery_shortfall_reason"},
		{"a code of 11", func(s shippingScene) []stmt { return s.shortFor("DAMAGED_ONE", "Damaged", nil) },
			"outbound_delivery_shortfall_reason"},
		{"an empty description", func(s shippingScene) []stmt { return s.shortFor("DAMAGED", "", nil) },
			"outbound_delivery_shortfall_reason"},
		{"a description of 81", func(s shippingScene) []stmt { return s.shortFor("DAMAGED", strings.Repeat("d", 81), nil) },
			"outbound_delivery_shortfall_reason"},
		{"a note of white space", func(s shippingScene) []stmt { return s.shortFor(nil, nil, "  ") }, "outbound_delivery_shortfall_reason"},
		{"a note of 2001", func(s shippingScene) []stmt { return s.shortFor(nil, nil, strings.Repeat("n", 2001)) },
			"outbound_delivery_shortfall_reason"},
		{"a reason while created", func(s shippingScene) []stmt {
			return append(s.picked(), step(`UPDATE shipping.outbound_delivery SET shortfall_reason_code = 'DAMAGED', shortfall_reason = 'Damaged',
				version = version + 1 WHERE id = $1`, s.delivery))
		}, "outbound_delivery_shortfall_reason"},
		{"a note on a cancelled delivery", func(s shippingScene) []stmt {
			return append(s.picked(), step(`UPDATE shipping.outbound_delivery SET status = 'cancelled', cancelled_date = '2026-11-21',
				cancellation_reason = 'Not needed', shortfall_note = 'x', version = version + 1 WHERE id = $1`, s.delivery))
		}, "outbound_delivery_shortfall_reason"},
		{"its reason changed once closed", func(s shippingScene) []stmt {
			return append(s.shortFor("DAMAGED", "Damaged in the warehouse", nil),
				step(`UPDATE shipping.outbound_delivery SET shortfall_reason_code = 'NOSTOCK', shortfall_reason = 'Not in stock' WHERE id = $1`, s.delivery))
		}, "its goods issue is posted, so it changes no more"},
		{"its note added once closed", func(s shippingScene) []stmt {
			return append(s.shortFor("DAMAGED", "Damaged in the warehouse", nil),
				step(`UPDATE shipping.outbound_delivery SET shortfall_note = 'Later' WHERE id = $1`, s.delivery))
		}, "its goods issue is posted, so it changes no more"},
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

// TestDeliveryShortfallReasonDownRefused (S2b8, migration 000560): the
// down refuses, rather than drops, deliveries closed short with a reason
// or a note (06 §6.4), reading every tenant's rows.
func TestDeliveryShortfallReasonDownRefused(t *testing.T) {
	need(t)
	down := migrationNamed(t, "000560_delivery_shortfall_reason").Down
	for name, closed := range map[string]func(s shippingScene) []stmt{
		"a reason": func(s shippingScene) []stmt { return s.shortFor("DAMAGED", "Damaged in the warehouse", nil) },
		"a note":   func(s shippingScene) []stmt { return s.shortFor(nil, nil, "Two cracked") },
	} {
		t.Run(name, func(t *testing.T) {
			s := shippingScene{tenant: id(), company: id(), delivery: id(), document: id()}
			downRefused(t, down, s.tenant, closed(s), "outbound deliveries closed short with a reason exist")
		})
	}
}
