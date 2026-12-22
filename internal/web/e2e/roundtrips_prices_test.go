package e2e

import (
	"fmt"
	"net/url"
	"strings"
	"testing"
)

// TestRoundTripsOfPriceBatches: the SERVICE price raised by ten percent
// from today, previewed first (the preview's page draws the form that
// records it, a button); and a file of one price previewed (refused first
// without its reason, the file chosen again) and recorded from the
// preview (a button), the list then showing the batch's records.
func TestRoundTripsOfPriceBatches(t *testing.T) {
	endToEnd(t)
	s := newOrderEntries(t)
	v := visiting(t, s.stack)
	co, today := s.f.DE.String(), daysFromNow(0)
	prices := func(t *testing.T) string {
		t.Helper()
		var out []string
		for _, p := range apiItems(t, s.stack, s.ten.Human, "/v1/sales-prices?legal_entity_id="+co) {
			u, _ := p["unit_price"].(map[string]any) // a price has its unit price
			out = append(out, fmt.Sprintf("%v %v from %v", p["item_key"], u["amount"], p["valid_from"]))
		}
		return strings.Join(out, ",")
	}
	ask := url.Values{"asked": {"1"}, "legal_entity_id": {co}, "valid_from": {today}, "item_keys": {"SERVICE"}, "percent": {"10"},
		"reason": {"Yearly price increase"}}
	preview := "/sales-prices/change?" + ask.Encode()
	shows(t, v.get(preview), "What would be recorded", "SERVICE", "99.00", "90.00")
	roundTrip(t, v, trip{route: "POST /sales-prices/change", page: preview, form: "price-batch-record",
		read: prices, want: "SERVICE 90.00 from 2026-01-01,SERVICE 99.00 from " + today, done: "Prices changed",
		shown: []string{"SERVICE", "99.00", today}, list: "/sales-prices?item_key=SERVICE", listed: []string{"99.00", "90.00"}})

	file := upload{name: "prices.csv", contentType: "text/csv",
		content: []byte("item_key,unit,unit_price,currency,valid_from\nWORKSHOP-DAY,EA,640.00,EUR," + today + "\n")}
	held := prices(t)
	roundTrip(t, v, trip{route: "POST /sales-prices/upload/preview", page: "/sales-prices/upload", form: "price-upload", answered: true,
		wrong: map[string]string{"legal_entity_id": co, "reason": ""}, wrongFiles: map[string]upload{"file": file}, field: "reason",
		right: map[string]string{"reason": "Workshop prices"}, files: map[string]upload{"file": file},
		read: prices, want: held, done: "What would be recorded", shown: []string{"WORKSHOP-DAY", "640.00"},
		list: "/sales-prices", listed: []string{"SERVICE"}})
	previewed := func(t *testing.T, v *visitor) reply {
		t.Helper()
		f := formOf(t, v.get("/sales-prices/upload"), "price-upload")
		f.set(t, "legal_entity_id", co)
		f.set(t, "reason", "Workshop prices")
		r := f.submit(v, map[string]upload{"file": file})
		shows(t, r, "What would be recorded", "WORKSHOP-DAY", "640.00")
		return r
	}
	roundTrip(t, v, trip{route: "POST /sales-prices/upload", page: "/sales-prices/upload/preview", reach: previewed, form: "price-batch-record",
		read: prices, want: held + ",WORKSHOP-DAY 640.00 from " + today, done: "Prices uploaded",
		shown: []string{"WORKSHOP-DAY", "640.00"}, list: "/sales-prices?item_key=WORKSHOP-DAY", listed: []string{"640.00", today}})
}
