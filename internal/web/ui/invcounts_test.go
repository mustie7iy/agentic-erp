package ui

import (
	"strings"
	"testing"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// invCountComponents are the lane invcounts's screens and their parts, with the
// variants their branches need: components() takes them in, so
// TestComponentsRender runs every write's error path.
func invCountComponents() map[string]templ.Component {
	r := refusal()
	return map[string]templ.Component{
		"InvCounts":                InvCounts(signedIn(), invCountListOf(true)),
		"inv counts plain":         invCountsPage(invCountListOf(false)),
		"inv counts invalid":       invCountsPage(InvCountList{Invalid: true}),
		"inv counts refused":       invCountsPage(InvCountList{Refusal: &r}),
		"InvCountsDue":             InvCountsDue(signedIn(), invCountDueOf(true)),
		"inv counts due plain":     invCountsDuePage(invCountDueOf(false)),
		"inv counts due no plant":  invCountsDuePage(InvCountDue{NoPlant: true}),
		"inv counts due invalid":   invCountsDuePage(InvCountDue{Invalid: true}),
		"inv counts due refused":   invCountsDuePage(InvCountDue{Refusal: &r}),
		"NewInvCount":              NewInvCount(signedIn(), invCountFormOf(true)),
		"inv count form fresh":     invCountFormPage(invCountFormOf(false)),
		"inv count form unknown":   invCountFormPage(InvCountForm{Unknown: "MA9 MA10"}),
		"inv count form barred":    invCountFormPage(InvCountForm{Barred: true}),
		"InvCount":                 InvCount(signedIn(), invCountPageOf(true)),
		"inv count plain":          invCountDocument(invCountPageOf(false)),
		"inv count entry refused":  invCountEntryForm(InvCountEntry{Action: "/counts/1/count", Error: i18n.InvCountEnterNeeded}),
		"inv count recount wrong":  invCountRecountForm(InvCountRecountForm{Action: "/counts/1/recount", Error: i18n.InvCountRecountNeeded}),
		"inv count status unknown": invCountStatus(Label{Raw: "archived"}, "archived"),
	}
}

// invCountListOf is the list: two documents, one waiting for approval at
// a value, filtered with a material that is not known, for a person who
// may create one, with a next page; or a page of one document without
// filters to choose.
func invCountListOf(full bool) InvCountList {
	counting := InvCountRow{Path: "/counts/1", Number: "0100000001", Date: day, Plant: "P100 Main plant", Location: "P100S Main store", Items: 2,
		Status: Label{Key: i18n.InvCountStatusCounting}, State: "counting"}
	if !full {
		return InvCountList{Rows: []InvCountRow{counting}}
	}
	return InvCountList{Tabs: []StatusTab{{Label: i18n.InvCountTabAll, Path: "/counts", Current: true}}, New: NewCountPath, More: "/counts?page=t2",
		Plants: []Option{{Value: "p1", Text: "P100 Main plant", Selected: true}}, Locations: []Option{{Value: "l1", Text: "P100 / P100S Main store"}},
		Filters: InvCountFilters{Plant: "p1", Material: "MA9", Reason: "DMG", MaterialError: i18n.InvCountMaterialUnknown},
		Rows: []InvCountRow{counting, {Path: "/counts/2", Number: "0100000002", Date: day, Plant: "P100 Main plant", Location: "P100S Main store", Items: 1,
			Status: Label{Key: i18n.InvCountStatusPending}, State: "pending_approval", Value: &Money{Amount: "1250.00", Currency: "EUR"}}}}
}

// invCountDueOf is the counts due of a plant at a storage location chosen,
// for a person who may count them: a material never counted and one
// counted before; or of every storage location, one row linking to its
// location's.
func invCountDueOf(full bool) InvCountDue {
	never := InvCountDueRow{Material: "MA000001", Description: "Bracket", Location: "P100S Main store", Indicator: "A", Interval: 30}
	if !full {
		never.LocationPath = "/counts/due?plant_id=p1&storage_location_id=l1"
		return InvCountDue{Plants: []Option{{Value: "p1", Text: "P100 Main plant", Selected: true}}, Plant: "p1", Rows: []InvCountDueRow{never}}
	}
	last := day.AddDate(0, -2, 0)
	return InvCountDue{Plants: []Option{{Value: "p1", Text: "P100 Main plant", Selected: true}}, Locations: []Option{{Value: "l1", Text: "P100 / P100S"}},
		Plant: "p1", Location: "l1", Count: NewInvCountFor("p1", "l1", []string{"MA000001", "MA000002"}), More: "/counts/due?page=t2",
		Rows: []InvCountDueRow{never, {Material: "MA000002", Description: "Bolt", MaterialPath: "/materials/m2", Location: "P100S Main store",
			Indicator: "B", Interval: 60, LastCount: "0100000001", LastCountPath: "/counts/1", LastCounted: &last, DueOn: &day}}}
}

// invCountFormOf is the new document's form: sent with everything wrong
// and the API's refusal, or fresh from the counts due.
func invCountFormOf(sent bool) InvCountForm {
	f := InvCountForm{CSRF: "c", Key: "k", Locations: []Option{{Value: "l1", Text: "P100 / P100S Main store", Selected: true}}, Location: "l1",
		Materials: "MA000001\nMA000002"}
	if sent {
		r := refusal()
		f.Location, f.LocationError, f.MaterialsError, f.Refusal = "", i18n.InvCountLocationNeeded, i18n.InvCountMaterialsTooMany, &r
	}
	return f
}

// invCountPageOf is a count document: counting, recounting another, its
// first item counted twice and posted nothing yet, its second open, with
// every form and the API's refusal; or a posted document waiting for
// nothing, its items' differences posted, one handed to a recount
// document, read by a person who may do nothing more.
func invCountPageOf(full bool) InvCountPage {
	if !full {
		return InvCountPage{Number: "0100000003", Company: "2000", Date: day, Plant: "P100 Main plant", Location: "P100S Main store",
			Status: Label{Key: i18n.InvCountStatusPosted}, State: "posted", Done: i18n.InvCountDonePosted,
			Items: []InvCountItem{{No: 1, Material: "MA000001", Description: "Bracket", Book: InvCountQty{"10", "EA"}, Counted: &InvCountQty{"8", "EA"},
				CountNo: 1, CountedBy: "Avery", Reason: "DMG", Difference: &InvCountQty{"-2", "EA"}, Value: &Money{Amount: "-5.00", Currency: "EUR"},
				Document: "4900000001", DocumentPath: "/stock-movements/d1"},
				{No: 2, Material: "MA000002", Description: "Bolt", Book: InvCountQty{"4", "EA"}, Counted: &InvCountQty{"4", "EA"}, CountNo: 1,
					Recount: "0100000004", RecountPath: "/counts/4", RecountStatus: &Label{Key: i18n.InvCountStatusCounting}},
				{No: 3, Material: "MA000003", Description: "Nut", Book: InvCountQty{"1", "EA"}, Counted: &InvCountQty{"1", "EA"}, CountNo: 1,
					Recount: "0100000005"}}}
	}
	r := refusal()
	return InvCountPage{Number: "0100000002", Company: "2000", Date: day, Plant: "P100 Main plant", Location: "P100S Main store",
		Status: Label{Key: i18n.InvCountStatusPending}, State: "pending_approval", RecountOf: "0100000001", RecountOfPath: "/counts/1", Pending: true,
		Approval: "/approvals/a1", ApprovalValue: &Money{Amount: "1250.00", Currency: "EUR"}, Refusal: &r,
		Items: []InvCountItem{{No: 1, Material: "MA000001", Description: "Bracket", MaterialPath: "/materials/m1", Batch: "L1", Book: InvCountQty{"10", "EA"},
			Counted: &InvCountQty{"9", "EA"}, CountNo: 2, CountedBy: "Avery", Reason: "DMG"},
			{No: 2, Material: "MA000002", Description: "Bolt", Book: InvCountQty{"4.5", "KG"}}},
		Earlier: []InvCountEarlier{{Item: 1, CountNo: 1, Material: "MA000001", Quantity: InvCountQty{"7", "EA"}, Reason: "LOST", CountedBy: "Avery",
			RecountedBy: "Blake", CountedAt: day, RecountedAt: day}},
		Enter: &InvCountEntry{Action: "/counts/2/count", CSRF: "c", ETag: `"g3"`, Key: "k", Error: i18n.InvCountEnterNeeded,
			Lines: []InvCountLine{{No: 2, Material: "MA000002", Description: "Bolt", Unit: "KG", Quantity: "four", Reason: "x",
				QuantityError: i18n.InvCountQuantityInvalid, ReasonError: i18n.InvCountProblemReasonUnknown}}},
		Recount: &InvCountRecountForm{Action: "/counts/2/recount", CSRF: "c", ETag: `"g3"`, Key: "k", Error: i18n.InvCountRecountNeeded,
			Items: []InvCountChoice{{No: 1, Material: "MA000001", Description: "Bracket", Counted: InvCountQty{"9", "EA"}, Chosen: true}}},
		Post: &InvCountAction{Action: "/counts/2/post", CSRF: "c", ETag: `"g3"`, Key: "k"}}
}

// TestInvCountForms: the lane's writes are real forms that post the CSRF
// token and an idempotency key, a document's the document's ETag as
// If-Match besides; an item's fields are named by its number; the
// recount's two buttons name the way.
func TestInvCountForms(t *testing.T) {
	doc := invCountPageOf(true)
	for name, tc := range map[string]struct {
		form   templ.Component
		action string
		fields string
	}{
		"new":     {invCountForm(invCountFormOf(false)), NewCountPath, "csrf_token idempotency_key storage_location_id stock_type materials"},
		"enter":   {invCountEntryForm(*doc.Enter), "/counts/2/count", "csrf_token if_match idempotency_key quantity_2 reason_2"},
		"recount": {invCountRecountForm(*doc.Recount), "/counts/2/recount", "csrf_token if_match idempotency_key item"},
		"post":    {invCountPostForm(*doc.Post), "/counts/2/post", "csrf_token if_match idempotency_key"},
	} {
		t.Run(name, func(t *testing.T) {
			form := find(parse(t, locale(t), tc.form), "form")
			if got, _ := attr(form, "action"); got != tc.action {
				t.Errorf("action: got %q, want %q", got, tc.action)
			}
			names, values := formFields(form)
			if got := strings.Join(names, " "); got != tc.fields {
				t.Errorf("fields: got %q, want %q", got, tc.fields)
			}
			if values[CSRFField] != "c" || values[FieldIdempotency] != "k" {
				t.Errorf("hidden fields: got %v, want the token and the key", values)
			}
			if got, has := values[FieldIfMatch]; has && got != `"g3"` {
				t.Errorf("If-Match: got %q, want the version read", got)
			}
		})
	}
	got := plain(t, invCountRecountForm(*doc.Recount))
	for _, want := range []string{"Recount on this document", "Recount by a new document", "Item 1: MA000001"} {
		if !strings.Contains(got, want) {
			t.Errorf("the recount's form: got %q, want it to hold %q", got, want)
		}
	}
	if form := find(parse(t, locale(t), invCountFormPage(InvCountForm{Barred: true})), "form"); form != nil {
		t.Error("barred: got a form, want none")
	}
}

// TestInvCountPaths: the form of the counts due's materials names the
// plant, the storage location and each material; an item's field is its
// prefix and number.
func TestInvCountPaths(t *testing.T) {
	if got, want := NewInvCountFor("p1", "l1", []string{"MA1", "MA2"}), "/counts/new?material=MA1&material=MA2&plant_id=p1&storage_location_id=l1"; got != want {
		t.Errorf("NewInvCountFor: got %q, want %q", got, want)
	}
	if got := InvCountField(FieldInvCountQuantity, 12); got != "quantity_12" {
		t.Errorf("InvCountField: got %q, want quantity_12", got)
	}
}
