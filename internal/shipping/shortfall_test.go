package shipping_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/config"
)

// Closing a delivery short with a reason for the shortfall (S2b8;
// ADR-0083 As built S2b8), through the API.

// shortfallReasons configures, besides valued, the shortfall reasons
// DAMAGED and NOSTOCK and the retired OLD.
func shortfallReasons(c *config.Config) {
	valued(c)
	retired := false
	c.Shipping.ShortfallReasons = []config.ShortfallReason{{Code: "DAMAGED", Description: "Damaged in the warehouse"},
		{Code: "NOSTOCK", Description: "Not in stock"}, {Code: "OLD", Description: "No longer used", Active: &retired}}
}

// shortClosable is a delivery of 4 EA of a new order, picked in full,
// issued in part (1 EA) and picked down to it, so it is closed short, with
// its version.
func (e env) shortClosable(t *testing.T) (order, id, tag string) {
	t.Helper()
	order = e.order(t, false, e.ofMaterial(e.bracket, "4 EA"))
	id, tag = e.picked(t, order, "1 4 EA")
	_, tag = e.partly(t, id, tag, part("1 1 EA", ""))
	_, tag = e.Must(200, "POST", deliveries+"/"+id+":pick", pick("1 1 EA"), tag)
	return order, id, tag
}

// TestCloseShortWithAReason: a tenant with shortfall reasons closes a
// delivery short with an active one and a note: the delivery keeps the
// reason's code, its description and the note; the list finds it by the
// reason; its audit record names all three and the order's the reason;
// its event carries the code alone. Without a reason, with one not
// configured or retired, or with a note of white space, it is refused,
// its version unchanged.
func TestCloseShortWithAReason(t *testing.T) {
	e := setupWith(t, shortfallReasons)
	order, id, tag := e.shortClosable(t)
	closeShort := deliveries + "/" + id + ":closeShort"
	for _, c := range []struct {
		name, body, code, field string
	}{
		{"no body", "", "shipping.shortfall_reason_required", "reason_code"},
		{"no reason", `{"note": "Two cracked"}`, "shipping.shortfall_reason_required", "reason_code"},
		{"an unknown reason", `{"reason_code": "LATE"}`, "shipping.unknown_shortfall_reason", "reason_code"},
		{"a retired reason", `{"reason_code": "OLD"}`, "shipping.shortfall_reason_retired", "reason_code"},
		{"a note of white space", `{"reason_code": "DAMAGED", "note": "  "}`, "request.validation_failed", "note"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if f := field(e.Problem(422, c.code, "POST", closeShort, c.body, tag)); f != c.field {
				t.Errorf("the refusal's field: got %v, want %s", f, c.field)
			}
		})
	}
	if now, nowTag := e.Must(200, "GET", deliveries+"/"+id, "", ""); now["status"] != "created" || nowTag != tag {
		t.Errorf("after the refusals: got %v with ETag %s, want created with %s", now["status"], nowTag, tag)
	}

	got, _ := e.Must(200, "POST", closeShort, `{"reason_code": "DAMAGED", "note": "Two cracked on the pallet"}`, tag)
	if s := shortfallOf(got); s != "closed_short DAMAGED Damaged in the warehouse: Two cracked on the pallet" {
		t.Errorf("the delivery: got %s, want closed_short for DAMAGED with its description and the note", s)
	}
	read, _ := e.Must(200, "GET", deliveries+"/"+id, "", "")
	if s := shortfallOf(read); s != shortfallOf(got) {
		t.Errorf("the delivery read again: got %s, want %s", s, shortfallOf(got))
	}
	for code, want := range map[string]int{"DAMAGED": 1, "NOSTOCK": 0, "OLD": 0} {
		t.Run("listed by "+code, func(t *testing.T) {
			page, _ := e.Must(200, "GET", deliveries+"?shortfall_reason_code="+code, "", "")
			if n := len(rows(t, page, "items")); n != want {
				t.Errorf("deliveries closed short for %s: got %d, want %d", code, n, want)
			}
		})
	}
	ev := e.events(t, id)
	if last := ev[len(ev)-1]; last["shortfall_reason_code"] != "DAMAGED" || strings.Contains(mustJSON(t, last), "Two cracked") ||
		strings.Contains(mustJSON(t, last), "Damaged in the warehouse") {
		t.Errorf("the event: got %v, want the reason's code alone, no description or note", last)
	}
	a := e.audits(t, id, "shipping.outbound_delivery.close_short")
	if len(a) != 1 || a[0]["shortfall_reason_code"] != "DAMAGED" || a[0]["shortfall_reason"] != "Damaged in the warehouse" ||
		a[0]["shortfall_note"] != "Two cracked on the pallet" {
		t.Errorf("the delivery's audit records: got %v, want one naming the reason, its description and the note", a)
	}
	if s := e.audits(t, order, "sales.sales_order.close_delivery_short"); len(s) != 1 || s[0]["shortfall_reason_code"] != "DAMAGED" ||
		s[0]["shortfall_reason"] != "Damaged in the warehouse" {
		t.Errorf("the order's audit records: got %v, want one naming the reason the rest came back for", s)
	}
}

// TestCloseShortWithReasonAlone: a reason without a note is kept without
// one, and the delivery's audit record names no note.
func TestCloseShortWithReasonAlone(t *testing.T) {
	e := setupWith(t, shortfallReasons)
	_, id, tag := e.shortClosable(t)
	got, _ := e.Must(200, "POST", deliveries+"/"+id+":closeShort", `{"reason_code": "NOSTOCK"}`, tag)
	if s := shortfallOf(got); s != "closed_short NOSTOCK Not in stock: <nil>" {
		t.Errorf("the delivery: got %s, want closed_short for NOSTOCK without a note", s)
	}
	if a := e.audits(t, id, "shipping.outbound_delivery.close_short"); len(a) != 1 || a[0]["shortfall_note"] != nil {
		t.Errorf("the audit record: got %v, want one naming no note", a)
	}
}

// TestCloseShortWithoutReasons: a tenant that configures no shortfall
// reasons closes short as before S2b8, with no reason on the delivery,
// its event or its order's audit record; a note alone is kept, and any
// reason code names none of the configuration's.
func TestCloseShortWithoutReasons(t *testing.T) {
	e := setup(t)
	order, id, tag := e.shortClosable(t)
	e.Problem(422, "shipping.unknown_shortfall_reason", "POST", deliveries+"/"+id+":closeShort", `{"reason_code": "DAMAGED"}`, tag)
	got, _ := e.Must(200, "POST", deliveries+"/"+id+":closeShort", `{"note": "The rest went to another customer"}`, tag)
	if s := shortfallOf(got); s != "closed_short <nil> <nil>: The rest went to another customer" {
		t.Errorf("the delivery: got %s, want closed_short with the note alone", s)
	}
	ev := e.events(t, id)
	if last := ev[len(ev)-1]; last["shortfall_reason_code"] != nil {
		t.Errorf("the event's reason: got %v, want null", last["shortfall_reason_code"])
	}
	if s := e.audits(t, order, "sales.sales_order.close_delivery_short"); len(s) != 1 || s[0]["shortfall_reason_code"] != nil {
		t.Errorf("the order's audit records: got %v, want one naming no reason", s)
	}
}

// TestCloseShortWithAReasonDatabaseFailures: every statement of closing a
// delivery short for a reason fails the request.
func TestCloseShortWithAReasonDatabaseFailures(t *testing.T) {
	e := setupWith(t, shortfallReasons)
	h := endpoints(t)
	_, id, tag := e.shortClosable(t)
	body := gen.NewOptOutboundDeliveryShortClosureInput(gen.OutboundDeliveryShortClosureInput{ReasonCode: gen.NewOptString("DAMAGED"),
		Note: gen.NewOptString("Two cracked")})
	apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, "close a delivery short for a reason", func(ctx context.Context) error {
		_, err := h.CloseOutboundDeliveryShort(ctx, body, gen.CloseOutboundDeliveryShortParams{ID: uuid.MustParse(id), IfMatch: tag})
		return err
	})
}

// shortfallOf is a delivery's status and why it was closed short, "status
// code description: note".
func shortfallOf(d map[string]any) string {
	return fmt.Sprintf("%v %v %v: %v", d["status"], d["shortfall_reason_code"], d["shortfall_reason"], d["shortfall_note"])
}
