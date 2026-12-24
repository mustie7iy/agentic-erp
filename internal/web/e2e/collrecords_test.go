package e2e

import (
	"fmt"
	"strings"
	"testing"
)

// The collector's records (lane scrcoll) against the real API: the
// collections stack (collections_test.go) whose collector may also
// assign customers, record contacts and promises, place dunning blocks
// and read the people; each record's list, page and form in the browser,
// the dispute case's form among them, and each form's round trip.

// collRecPerms are what the collector may do besides the collections
// stack's.
var collRecPerms = []string{"collections.collector.assign", "collections.worklist.write", "collections.dunning.block", "partner.supplier.read",
	"identity.access.read"}

// collRecords is the collections stack with records made through the API:
// Southwind assigned to the collector, a contact, a block of the whole
// customer and, for the pages' checks, a promise on the March invoice
// (the round trips make their own).
type collRecords struct {
	collections
	march                               string // the March invoice's journal entry
	assignment, contact, promise, block string
}

// newCollRecords makes the stack and its records, a promise among them
// when promise is set.
func newCollRecords(t *testing.T, promise bool) collRecords {
	t.Helper()
	s := collRecords{collections: newCollections(t, collRecPerms...)}
	s.march = marchEntry(t, s.collections)
	customer := s.customer.String()
	record := func(path, body string) string {
		t.Helper()
		return fmt.Sprint(apiSend(t, s.stack, s.ten.Human, 201, path, body, "")["id"])
	}
	s.assignment = record("/v1/collector-assignments", fmt.Sprintf(`{"legal_entity_id": %q, "customer_id": %q, "collector_id": %q}`, s.f.DE, customer,
		s.collector.ID))
	s.contact = record("/v1/customer-contacts", fmt.Sprintf(`{"legal_entity_id": %q, "customer_id": %q, "contacted_at": "2026-06-29T08:00:00Z",
		"outcome": "left_message", "contact_name": "Ann Buyer", "note": "Asked for a call back"}`, s.f.DE, customer))
	if promise {
		s.promise = record("/v1/promises-to-pay", fmt.Sprintf(`{"legal_entity_id": %q, "customer_id": %q, "promised_date": %q,
		"promised_amount": {"amount": "60.00", "currency": "EUR"}, "items": [{"fiscal_year": 2026, "journal_entry_id": %q, "line_no": 1}]}`,
			s.f.DE, customer, daysFromNow(10), s.march))
	}
	s.block = record("/v1/dunning-blocks", fmt.Sprintf(`{"legal_entity_id": %q, "customer_id": %q, "reason": "Payment plan agreed",
		"valid_to": %q}`, s.f.DE, customer, daysFromNow(20)))
	return s
}

// marchEntry is the journal entry of Southwind's March invoice.
func marchEntry(t *testing.T, s collections) string {
	t.Helper()
	invoices := apiItems(t, s.stack, s.ten.Human, "/v1/customer-invoices?invoice_date_to=2026-03-31")
	if len(invoices) != 1 {
		t.Fatalf("the March invoices: got %d, want 1", len(invoices))
	}
	return fmt.Sprint(invoices[0]["journal_entry_id"])
}

// checkCollRecordPages checks each kind's list, page and form, and the
// dispute case's form, in the languages at a desktop's and a phone's
// width, with every check of TestPagesInTheBrowser and axe at zero.
func checkCollRecordPages(t *testing.T, s collRecords, langs []lang) {
	t.Helper()
	browserCtx := browse(t)
	src := axe(t)
	signIn(t, browserCtx, s.stack)
	chosen := "?legal_entity_id=" + s.f.DE.String() + "&customer=BP70000001"
	paths := []string{"/collector-assignments", "/collector-assignments/" + s.assignment, "/collector-assignments/new",
		"/customer-contacts", "/customer-contacts/" + s.contact, "/customer-contacts/new",
		"/promises-to-pay", "/promises-to-pay/" + s.promise, "/promises-to-pay/new", "/promises-to-pay/new" + chosen,
		"/dunning-blocks", "/dunning-blocks/" + s.block, "/dunning-blocks/new" + chosen, "/disputes/new" + chosen}
	for _, l := range langs {
		for _, width := range []int64{1280, 390} {
			for _, path := range paths {
				t.Run(fmt.Sprintf("%s %d %s", l.lang, width, path), func(t *testing.T) {
					checkPage(t, browserCtx, s.stack, src, l.header, l.lang, l.dir, width, path)
				})
			}
		}
	}
}

// TestCollRecordsInTheBrowser: the collector's records in English and
// French.
func TestCollRecordsInTheBrowser(t *testing.T) {
	checkCollRecordPages(t, newCollRecords(t, true), []lang{{"", "en", "ltr"}, {"fr-CA", "fr-CA", "ltr"}})
}

// TestCollRecordsInPseudoLocalesInTheBrowser: the collector's records in
// both pseudo-locales.
func TestCollRecordsInPseudoLocalesInTheBrowser(t *testing.T) {
	checkCollRecordPages(t, newCollRecords(t, true), []lang{{"en-XA", "en-XA", "ltr"}, {"ar-XB", "ar-XB", "rtl"}})
}

// collRecHeld is a record as the API holds it: the fields named, in
// order.
func collRecHeld(t *testing.T, s collRecords, path string, fields ...string) string {
	t.Helper()
	code, body := apiRead(t, s.stack, s.ten.Human, path)
	if code != 200 {
		return fmt.Sprintf("status=%d", code)
	}
	out := make([]string, 0, len(fields))
	for _, f := range fields {
		v := body[f]
		if m, ok := v.(map[string]any); ok {
			v = m["amount"]
		}
		out = append(out, fmt.Sprint(v))
	}
	return strings.Join(out, " ")
}

// collRecLatest is the id of the latest record of a list, "" for none.
func collRecLatest(t *testing.T, s collRecords, path string) string {
	t.Helper()
	items := apiItems(t, s.stack, s.ten.Human, path)
	if len(items) == 0 {
		return ""
	}
	return fmt.Sprint(items[0]["id"])
}

// TestRoundTripsOfCollRecords: the assignment removed and a new one made
// (refused first without a customer); a contact recorded (refused first
// for a time that is none); a promise (refused first for an amount that
// is none); the block released and a block of the March invoice placed
// (refused first for an end that is no date); a dispute case opened on the
// March invoice (refused first for an amount that is none), and the open
// case's assignee and note changed (refused first for a note too long).
func TestRoundTripsOfCollRecords(t *testing.T) {
	endToEnd(t)
	s := newCollRecords(t, false)
	v := visiting(t, s.stack)
	de, me := s.f.DE.String(), s.collector.ID.String()
	assignment := func(t *testing.T) string {
		t.Helper()
		return collRecHeld(t, s, "/v1/collector-assignments/"+s.assignment, "status", "customer_number")
	}
	roundTrip(t, v, trip{route: "POST /collector-assignments/{id}/remove", page: "/collector-assignments/" + s.assignment, form: "coll-remove",
		read: assignment, want: "removed BP70000001", done: "The assignment is removed.", shown: []string{"Removed"},
		list: "/collector-assignments?status=removed", listed: []string{"Southwind"}})
	latest := func(path string, fields ...string) func(t *testing.T) string {
		return func(t *testing.T) string {
			t.Helper()
			id := collRecLatest(t, s, path+"?legal_entity_id="+de)
			if id == "" {
				return "none"
			}
			return collRecHeld(t, s, path+"/"+id, fields...)
		}
	}
	roundTrip(t, v, trip{route: "POST /collector-assignments/new", page: "/collector-assignments/new?legal_entity_id=" + de, form: "coll-form",
		wrong: map[string]string{"legal_entity_id": de, "customer": "", "collector_id": me}, field: "customer",
		right: map[string]string{"customer": "BP70000001"},
		read:  latest("/v1/collector-assignments", "status", "customer_number"), want: "active BP70000001",
		done: "The customer is assigned to the collector.", shown: []string{"Southwind", "Active"}, list: "/collector-assignments?status=active"})
	yesterday := daysFromNow(-1)
	roundTrip(t, v, trip{route: "POST /customer-contacts/new", page: "/customer-contacts/new?legal_entity_id=" + de, form: "coll-form",
		wrong: map[string]string{"legal_entity_id": de, "customer": "BP70000001", "contact_date": yesterday, "contact_time": "9h",
			"outcome": "reached", "note": "Pays on Friday"}, field: "contact_time", right: map[string]string{"contact_time": "09:30"},
		read: latest("/v1/customer-contacts", "outcome", "note"), want: "reached Pays on Friday", done: "It is recorded.",
		shown: []string{"Pays on Friday"}, list: "/customer-contacts", listed: []string{"Southwind"}})
	chosen := "?legal_entity_id=" + de + "&customer=BP70000001"
	item := "2026:" + s.march + ":1"
	roundTrip(t, v, trip{route: "POST /dunning-blocks/{id}/release", page: "/dunning-blocks/" + s.block, form: "coll-release",
		read: func(t *testing.T) string {
			t.Helper()
			return collRecHeld(t, s, "/v1/dunning-blocks/"+s.block, "status", "reason")
		},
		want: "released Payment plan agreed", done: "The dunning block is released.", shown: []string{"Released"},
		list: "/dunning-blocks?status=released", listed: []string{"Payment plan agreed"}})
	end := daysFromNow(30)
	roundTrip(t, v, trip{route: "POST /dunning-blocks/new", page: "/dunning-blocks/new" + chosen, form: "coll-form",
		wrong: map[string]string{"reason": "Invoice queried", "valid_to": "soon", "block_item": item}, field: "valid_to",
		right: map[string]string{"valid_to": end},
		read:  latest("/v1/dunning-blocks", "status", "reason", "valid_to"), want: "active Invoice queried " + end,
		done: "The dunning block is placed.", shown: []string{"Invoice queried", end}, list: "/dunning-blocks?status=active"})
	promised := daysFromNow(14)
	roundTrip(t, v, trip{route: "POST /promises-to-pay/new", page: "/promises-to-pay/new" + chosen, form: "coll-form",
		wrong: map[string]string{"amount": "lots", "date": promised, "item": item}, field: "amount",
		right: map[string]string{"amount": "40.00"},
		read:  latest("/v1/promises-to-pay", "status", "promised_amount", "promised_date"), want: "open 40.00 " + promised,
		done: "It is recorded.", shown: []string{"40.00", promised}, list: "/promises-to-pay"})
	field := "disputed_" + item
	roundTrip(t, v, trip{route: "POST /disputes/new", page: "/disputes/new" + chosen, form: "coll-form",
		wrong: map[string]string{"reason": "Half the goods arrived broken", field: "half"}, field: field, right: map[string]string{field: "50.00"},
		read: latest("/v1/dispute-cases", "status", "disputed_amount", "reason"), want: "open 50.00 Half the goods arrived broken",
		done: "The dispute case is open.", shown: []string{"Half the goods arrived broken", "50.00"}, list: "/disputes?status=open"})
	roundTrip(t, v, trip{route: "POST /disputes/{id}/update", page: "/disputes/" + s.dispute.String(), form: "case-update",
		wrong: map[string]string{"assignee_id": me, "note": strings.Repeat("n", 2001)}, field: "note", right: map[string]string{"note": "Buyer calls back"},
		read: func(t *testing.T) string {
			t.Helper()
			return collRecHeld(t, s, "/v1/dispute-cases/"+s.dispute.String(), "assignee_id", "note")
		},
		want: me + " Buyer calls back", done: "The case is changed.", shown: []string{"Buyer calls back"}, list: "/disputes?status=open",
		listed: []string{"Delivered two weeks late"}})
}
