package ui

import (
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// scrcollComponents are the screens lane scrcoll added for collections'
// and receivables' operations without one, with the variants their
// branches need (the dispute case's form and its assignee and note among
// them): components() takes them in, so TestComponentsRender runs every
// branch.
func scrcollComponents() map[string]templ.Component {
	r := refusal()
	out := map[string]templ.Component{}
	for _, kind := range []string{CollCollectors, CollContacts, CollPromises, CollBlocks} {
		out["CollRecords "+kind] = CollRecords(signedIn(), collListOf(kind))
		out["CollRecords refused "+kind] = CollRecords(signedIn(), CollList{Kind: kind, Refusal: &r})
		out["CollRecords invalid "+kind] = CollRecords(signedIn(), CollList{Kind: kind, Invalid: true})
		out["CollRecord "+kind] = CollRecord(signedIn(), collRecordOf(kind, true))
		out["CollRecord ended "+kind] = CollRecord(signedIn(), collRecordOf(kind, false))
	}
	for _, kind := range []string{CollCollectors, CollContacts, CollPromises, CollBlocks, CollDisputes} {
		for name, f := range collFormsOf(kind) {
			out["NewCollRecord "+kind+" "+name] = NewCollRecord(signedIn(), f)
		}
	}
	list := disputeListView(true)
	list.New = CollNewPath(CollDisputes, nil)
	out["Disputes new"] = Disputes(signedIn(), list)
	page := disputePageView(true)
	page.Update = &DisputeUpdateForm{Action: "/disputes/1/update", CSRF: "c", ETag: `"4"`, Key: "k", People: []Option{{"p1", "Avery Lee", false}},
		Assignee: "p1", Note: "Call back", NoteError: i18n.CollRecTooLong}
	out["Dispute update"] = Dispute(signedIn(), page)
	maps.Copy(out, scrcollArComponents())
	maps.Copy(out, collPickComponents()) // with their pick lists
	return out
}

// collDay is the tests' day.
var collDay = time.Date(2026, 6, 30, 9, 15, 0, 0, time.UTC)

// collListOf is a page of the kind's records with a next page: one active
// or open, one ended or broken, a collector no longer active.
func collListOf(kind string) CollList {
	amount, paid := Money{"100.00", "EUR"}, Money{"40.00", "EUR"}
	rows := []CollRow{
		{Path: "/x/1", Company: "2000", Customer: PartyName{"BP1", "Southwind"}, Collector: "Avery Lee", CollectorActive: true, At: collDay,
			Contact: "Ann", Outcome: "Reached", Resubmission: &collDay, Amount: &amount, Paid: &paid, Date: &collDay, Document: "100000001",
			Reason: "Agreed by phone", By: "Robin", Status: Label{Key: i18n.CollRecActive, Raw: "active"}},
		{Path: "/x/2", Company: "2000", Customer: PartyName{"BP2", "Northwind"}, Collector: "Sam", At: collDay, Status: Label{Key: i18n.CollRecBroken,
			Raw: "broken"}},
		{Path: "/x/3", Company: "2000", Status: Label{Key: i18n.CollRecKept, Raw: "kept"}},
		{Path: "/x/4", Company: "2000", Status: Label{Raw: "new"}},
	}
	return CollList{Kind: kind, Tabs: []StatusTab{{Label: i18n.InvoicesStatusAll, Path: "/x", Current: true}}, Companies: []Option{{"c1", "Acme", true}},
		New: CollNewPath(kind, nil), Rows: rows, More: "/x?page=2"}
}

// collRecordOf is a record's page, active with its decision or ended.
func collRecordOf(kind string, active bool) CollRecordPage {
	amount := Money{"100.00", "EUR"}
	v := CollRecordView{CollRow: CollRow{Company: "2000", Customer: PartyName{"BP1", "Southwind"}, Collector: "Avery Lee", At: collDay,
		Outcome: "Reached", Amount: &amount, Paid: &amount, Date: &collDay, Reason: "Agreed", Status: Label{Key: i18n.CollRecActive, Raw: "active"}},
		CompanyName: "Acme GmbH", CustomerPath: "/customers/1", Note: "Will pay", StatusDate: &collDay,
		Items: []CollPromiseItem{{Document: "100000001", Due: collDay, Amount: amount, Local: amount, Open: true}, {Document: "100000002", Due: collDay,
			Amount: amount, Local: amount}}}
	rp := CollRecordPage{Kind: kind, Record: v, Done: i18n.CollRecDoneRecorded}
	if !active {
		rp.Record.Note = "" // an ended record without a note shows the dash
	}
	if active {
		rp.Act = &CollAction{Action: "/x/1/remove", CSRF: "c", ETag: `"1"`, Key: "k"}
	} else {
		rp.Record.EndedAt, rp.Record.EndedBy, rp.Record.Status, rp.Done = &collDay, "Robin", Label{}, ""
		r := refusal()
		rp.Refusal = &r
	}
	return rp
}

// collFormsOf are the kind's form in its states: fresh, with errors, a
// customer chosen with its items, its items refused, barred, without a
// company.
func collFormsOf(kind string) map[string]CollForm {
	r := refusal()
	base := func() CollForm {
		return CollForm{Kind: kind, Action: CollNewPath(kind, nil), CSRF: "c", Key: "k", Companies: []Option{{"c1", "Acme", false}, {"c2", "Beta", true}},
			People: []Option{{"p1", "Avery Lee", false}}, Outcomes: []Option{{"reached", "reached", false}}, Zone: "Europe/Berlin",
			Values: map[string]string{FieldCompany: "c1", FieldCurrency: "EUR", FieldCollCollector: "p1", FieldCollItemChoice: "2026:e:1",
				FieldCollAssignee: "p1", FieldCollDisputed + "2026:e:1": "5.00"}}
	}
	wrong := base()
	wrong.Errors = map[string]FormSaid{FieldCollCustomer: {Key: i18n.CollRecCustomerNeeded}, FieldDate: {Key: i18n.CollRecDateNeeded},
		FieldCollReason: {Code: "x"}, FieldCollDisputed + "2026:e:1": {Key: i18n.CollectionAmountInvalid}}
	wrong.Refusal = &r
	chosen := base()
	chosen.Customer, chosen.CustomerID, chosen.More = &PartyName{"BP1", "Southwind"}, "u1", "/x?page=2"
	chosen.Items = []ClearingChoice{{Value: "2026:e:1", Item: OpenItemRow{Number: "100000001", Posting: collDay, Amount: Money{"1.00", "EUR"},
		AmountLC: Money{"1.00", "EUR"}}, Chosen: true}, {Value: "2026:e:2", Item: OpenItemRow{Number: "100000002", Posting: collDay, Due: &collDay,
		Amount: Money{"2.00", "USD"}, AmountLC: Money{"1.80", "EUR"}}}}
	chosen.ChooseError = i18n.CollRecItemsNeeded
	both := chosen
	both.Errors = wrong.Errors
	lastPage := chosen
	lastPage.More = ""
	refusedItems := base()
	refusedItems.Customer, refusedItems.ItemsRefusal = &PartyName{"BP1", "Southwind"}, &r
	return map[string]CollForm{"fresh": base(), "wrong": wrong, "chosen": chosen, "wrong and unchosen": both, "items refused": refusedItems,
		"last page": lastPage,
		"barred":    {Kind: kind, Barred: true}, "no company": {Kind: kind, Refusal: &r}}
}

// TestScrcollViews: the records' lists, pages and forms say what they
// hold and post where they should.
func TestScrcollViews(t *testing.T) {
	ctx := locale(t)
	c := scrcollComponents()
	for name, tc := range map[string]struct {
		c    templ.Component
		want []string
	}{
		"collectors":   {c["CollRecords collectors"], []string{"Collector assignments", "Avery Lee", "Sam", "No longer active", `href="/collector-assignments/new"`}},
		"contacts":     {c["CollRecords contacts"], []string{"Contacts with customers", "Reached", "Ann"}},
		"promises":     {c["CollRecords promises"], []string{"Promises to pay", "100.00", "40.00", "Broken", "Kept"}},
		"blocks":       {c["CollRecords blocks"], []string{"Dunning blocks", "100000001", "The whole customer", "Agreed by phone"}},
		"remove":       {c["CollRecord collectors"], []string{`action="/x/1/remove"`, "Remove the assignment", `name="if_match"`}},
		"release":      {c["CollRecord blocks"], []string{"Release the block"}},
		"promise":      {c["CollRecord promises"], []string{"Items promised", "Still open", "Cleared", "Judged on"}},
		"ended":        {c["CollRecord ended collectors"], []string{"Ended by", "Robin"}},
		"contact form": {c["NewCollRecord contacts fresh"], []string{"Time (Europe/Berlin)", `list="coll-outcomes"`, `name="contact_date"`}},
		"choose":       {c["NewCollRecord promises fresh"], []string{`method="get"`, "Show the open items"}},
		"promise form": {c["NewCollRecord promises chosen"], []string{`name="customer_id" type="hidden" value="u1"`, `name="currency" type="hidden" value="EUR"`, "100000001"}},
		"block form":   {c["NewCollRecord blocks chosen"], []string{`name="block_item"`, "The whole customer", "More open items"}},
		"last page":    {c["NewCollRecord blocks last page"], []string{`name="block_item"`, "100000001"}},
		"barred":       {c["NewCollRecord blocks barred"], []string{"You may not place dunning blocks"}},
		"wrong":        {c["NewCollRecord collectors wrong"], []string{"Some fields need your attention", "Avery Lee"}},
		"dispute form": {c["NewCollRecord disputes chosen"], []string{`name="disputed_2026:e:1"`, `name="currency_of_2026:e:2" type="hidden" value="USD"`,
			"Disputed of 100000002", "Nobody", "Open the case", `href="/disputes"`}},
		"dispute wrong": {c["NewCollRecord disputes wrong and unchosen"], []string{"Choose at least one of the customer&#39;s open items.",
			"Enter an amount"}},
		"disputes new": {c["Disputes new"], []string{`href="/disputes/new"`, "Open a dispute case"}},
		"case update":  {c["Dispute update"], []string{`action="/disputes/1/update"`, "Save the assignee and note", "This is too long.", "Call back"}},
	} {
		var b strings.Builder
		if err := tc.c.Render(ctx, &b); err != nil {
			t.Fatal(err)
		}
		for _, want := range tc.want {
			if !strings.Contains(b.String(), want) {
				t.Errorf("%s: no %q", name, want)
			}
		}
	}
}
