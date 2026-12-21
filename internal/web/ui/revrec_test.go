package ui

import (
	"net/url"
	"strings"
	"testing"

	"github.com/a-h/templ"
	"golang.org/x/net/html"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// revRecComponents are the lane revrec's screens and their parts, with the
// variants their branches need: components() takes them in, so
// TestComponentsRender runs every write's error path.
func revRecComponents() map[string]templ.Component {
	r := refusal()
	return map[string]templ.Component{
		"RevRecContracts":          RevRecContracts(signedIn(), revRecListOf(true)),
		"revrec contracts plain":   RevRecContracts(signedIn(), RevRecContractList{}),
		"revrec contracts invalid": RevRecContracts(signedIn(), RevRecContractList{Invalid: true}),
		"revrec contracts refused": RevRecContracts(signedIn(), RevRecContractList{Refusal: &r}),
		"RevRecContract":           RevRecContract(signedIn(), revRecDocOf(false)),
		"revrec contract active":   revRecContractDocument(revRecDocOf(true)),
		"revrec contract schedule": revRecContractDocument(revRecScheduleOf(false)),
		"revrec schedule refused":  revRecContractDocument(revRecScheduleOf(true)),
		"RevRecNewPage":            RevRecNewPage(signedIn(), revRecNewOf(true)),
		"revrec new plain":         revRecNewPage(revRecNewOf(false)),
		"revrec new missing":       revRecNewPage(RevRecNewForm{Missing: true}),
		"revrec new barred":        revRecNewPage(RevRecNewForm{Barred: true}),
		"RevRecEditPage":           RevRecEditPage(signedIn(), revRecEditOf(true)),
		"revrec edit plain":        revRecEditPage(revRecEditOf(false)),
		"revrec edit fixed":        revRecEditPage(RevRecEditForm{ID: "c1", Fixed: true}),
		"revrec edit barred":       revRecEditPage(RevRecEditForm{Barred: true}),
		"RevRecRuns":               RevRecRuns(signedIn(), revRecRunsOf(true)),
		"revrec runs plain":        RevRecRuns(signedIn(), RevRecRunList{}),
		"revrec runs invalid":      RevRecRuns(signedIn(), RevRecRunList{Invalid: true}),
		"revrec runs refused":      RevRecRuns(signedIn(), RevRecRunList{Refusal: &r}),
		"RevRecRun":                RevRecRun(signedIn(), revRecRunOf(true)),
		"revrec run nothing":       revRecRunDocument(revRecRunOf(false)),
		"revrec run reversed":      revRecRunDocument(revRecReversedRun()),
		"RevRecRunFormPage":        RevRecRunFormPage(signedIn(), revRecRunFormOf(true)),
		"revrec run form plain":    revRecRunFormPage(revRecRunFormOf(false)),
		"revrec run form barred":   revRecRunFormPage(RevRecRunForm{Barred: true}),
	}
}

// revRecCAD is an amount in Canadian dollars.
func revRecCAD(amount string) Money { return Money{Amount: amount, Currency: "CAD"} }

// revRecListOf is the contracts' list: a draft, and an ended contract of
// a status the workspace does not know, with a next page; or none.
func revRecListOf(full bool) RevRecContractList {
	if !full {
		return RevRecContractList{}
	}
	return RevRecContractList{Status: "", Tabs: []StatusTab{{Label: i18n.RevRecStatusDraft, Path: RevenueContractsPath, Current: true}},
		Companies: []Option{{Value: "c1", Text: "3000 Maple", Selected: true}}, More: RevenueContractsPath + "?page=t2",
		Rows: []RevRecContractRow{{Path: RevenueContractPath("c1"), Order: "SO100002", Company: "3000", Customer: PartyName{Number: "BP100042", Name: "Northwind"},
			Status: Label{Key: i18n.RevRecStatusDraft, Raw: "draft"}, Price: revRecCAD("2700.00"), Obligations: 2},
			{Path: RevenueContractPath("c2"), Order: "SO100003", Company: "3000", Status: Label{Raw: "archived"}, Ended: true, Price: revRecCAD("0.00")}}}
}

// revRecDocOf is a contract's page: an active contract, its obligations
// allocated, one over time and one satisfied on a day; or a draft just
// created with the ways to change and to activate it.
func revRecDocOf(active bool) RevRecContractDoc {
	allocated := revRecCAD("1446.43")
	d := RevRecContractDoc{ID: "c1", Order: "SO100002", OrderPath: SalesOrderPath("o1"), Company: "3000 Maple", Customer: PartyName{Number: "BP100042",
		Name: "Northwind"}, Status: Label{Key: i18n.RevRecStatusDraft, Raw: "draft"}, Price: revRecCAD("2700.00"), Created: day, By: Name{Text: "Nora"},
		Obligations: []RevRecObligation{
			{No: 1, Item: 1, Key: "BRACKET-M8", Description: "Machined bracket", Timing: Label{Key: i18n.RevRecTimingPoint, Raw: "point_in_time"}, On: &day,
				Net: revRecCAD("1500.00"), Price: revRecCAD("1500.00")},
			{No: 2, Item: 2, Description: "Support", Timing: Label{Key: i18n.RevRecTimingOver, Raw: "over_time"}, From: &day, To: &day,
				Net: revRecCAD("1200.00"), Price: revRecCAD("1300.00"), Ended: &day}}}
	if !active {
		d.Done, d.Edit = i18n.RevRecDoneCreated, RevenueContractEditPath("c1")
		d.Activate = &RevRecAction{Action: RevenueContractActivatePath("c1"), CSRF: "c", ETag: `"2"`, Key: "k"}
		return d
	}
	r := refusal()
	d.Status, d.Active, d.Refusal, d.Ended = Label{Key: i18n.RevRecStatusActive, Raw: "active"}, true, &r, &day
	d.Obligations[0].Allocated = &allocated
	return d
}

// revRecScheduleOf is an active contract's schedule, or its refusal.
func revRecScheduleOf(refused bool) RevRecContractDoc {
	d := revRecDocOf(true)
	d.ScheduleShown, d.Refusal = true, nil
	if refused {
		r := refusal()
		d.ScheduleRefusal = &r
		return d
	}
	d.Schedule = &RevRecSchedule{AsOf: day, Price: revRecCAD("2700.00"), Recognized: revRecCAD("500.00"), Planned: revRecCAD("1200.00"),
		Unscheduled: revRecCAD("1000.00"), Obligations: []RevRecScheduleObligation{{No: 1, Description: "Machined bracket",
			Timing: Label{Key: i18n.RevRecTimingPoint, Raw: "point_in_time"}, Allocated: revRecCAD("1500.00"), Recognized: revRecCAD("500.00"),
			Planned: revRecCAD("0.00"), Unscheduled: revRecCAD("1000.00")}},
		Periods: []RevRecPeriod{{Year: 2026, Period: 11, Amount: revRecCAD("500.00"), Recognized: revRecCAD("500.00"), Planned: revRecCAD("0.00")}}}
	return d
}

// revRecNewOf is a new contract's page: the order read and the creation
// refused; or the order not read.
func revRecNewOf(read bool) RevRecNewForm {
	f := RevRecNewForm{Order: "o1", OrderPath: SalesOrderPath("o1"), CSRF: "c", Key: "k"}
	if !read {
		r := refusal()
		f.OrderRefusal = &r
		return f
	}
	net, r := revRecCAD("2700.00"), refusal()
	f.Number, f.Customer, f.Status, f.Net, f.Refusal = "SO100002", PartyName{Number: "BP100042", Name: "Northwind"}, Label{Raw: "confirmed"}, &net, &r
	return f
}

// revRecEditOf is the obligations' form: refused, a date and a price
// wrong; or as read.
func revRecEditOf(refused bool) RevRecEditForm {
	f := RevRecEditForm{ID: "c1", Order: "SO100002", CSRF: "c", ETag: `"2"`, Key: "k", Currency: "CAD",
		Lines:  []RevRecEditLine{{No: 1, Description: "Machined bracket", Net: revRecCAD("1500.00")}, {No: 2, Description: "Support", Net: revRecCAD("1200.00")}},
		Values: map[string]string{RevRecField(FieldRevRecTiming, 1): RevRecPointInTime, RevRecField(FieldRevRecTiming, 2): RevRecOverTime}}
	if refused {
		r := refusal()
		f.Refusal = &r
		f.Errors = map[string]FormSaid{RevRecField(FieldRevRecService, 2): {Key: i18n.RevRecProblemPeriodRequired},
			RevRecField(FieldRevRecPrice, 1): {Code: "revenue.odd"}}
	}
	return f
}

// revRecRunsOf is the runs' list, a run in force and one reversed, with a
// next page and the way to a new run; or none.
func revRecRunsOf(full bool) RevRecRunList {
	if !full {
		return RevRecRunList{}
	}
	return RevRecRunList{Companies: []Option{{Value: "c1", Text: "3000 Maple"}}, New: NewRevenueRunPath, More: RevenueRunsPath + "?page=t2",
		Rows: []RevRecRunRow{{Path: RevenueRunPath("r1"), Company: "3000", Year: 2026, Period: 11, Posted: day, At: day, Contracts: 1, Entries: 1,
			Revenue: revRecCAD("1500.00"), Assets: revRecCAD("1500.00"), Liabilities: revRecCAD("0.00"), By: Name{Text: "Nora"}},
			{Path: RevenueRunPath("r0"), Company: "3000", Year: 2026, Period: 10, Posted: day, At: day, Contracts: 1, Entries: 1,
				Revenue: revRecCAD("900.00"), Assets: revRecCAD("900.00"), Liabilities: revRecCAD("0.00"), By: Name{Text: "Nora"}, Reversed: true}}}
}

// revRecReversedRun is a run reversed through the API (V047).
func revRecReversedRun() RevRecRunDoc {
	d := revRecRunOf(true)
	d.Done, d.Reversal = "", &RevRecReversal{At: day, By: Name{Text: "Ruth"}, Reason: "Posted on the wrong contract figures"}
	d.Postings[0].Reversal, d.Postings[0].ReversalPath = "100077", "/journal/entries/e2"
	return d
}

// revRecRunOf is a run that posted for a contract, with a further page
// of postings, just posted; or one that posted nothing.
func revRecRunOf(posted bool) RevRecRunDoc {
	d := RevRecRunDoc{Company: "3000 Maple", Year: 2026, Period: 11, Contracts: 1, Posted: day, At: day, By: Name{Text: "Nora"},
		Recognized: revRecCAD("1500.00"), Billed: revRecCAD("0.00"), Assets: revRecCAD("1500.00"), Liabilities: revRecCAD("0.00"), Revenue: revRecCAD("1500.00")}
	if posted {
		d.Entries, d.Done, d.More = 1, i18n.RevRecDonePosted, RevenueRunFrom("r1", 25)
		d.Postings = []RevRecPosting{{Order: "SO100002", Contract: RevenueContractPath("c1"), Customer: PartyName{Number: "BP100042", Name: "Northwind"},
			Recognized: revRecCAD("1500.00"), Billed: revRecCAD("0.00"), Assets: revRecCAD("1500.00"), Liabilities: revRecCAD("0.00"),
			Revenue: revRecCAD("1500.00"), Entry: "100042", EntryPath: "/journal/entries/e1"}}
	}
	return d
}

// revRecRunFormOf is the run's form refused with each field wrong; or
// fresh.
func revRecRunFormOf(refused bool) RevRecRunForm {
	f := RevRecRunForm{Companies: []Option{{Value: "c1", Text: "3000 Maple", Selected: true}}, Company: "c1", Year: "2026", CSRF: "c", Key: "k"}
	if refused {
		r := refusal()
		f.Refusal, f.Year, f.Period = &r, "26", "x"
		f.CompanyError, f.YearError, f.PeriodError = i18n.RevRecCompanyNeeded, i18n.RevRecYearInvalid, i18n.RevRecPeriodInvalid
	}
	return f
}

// TestRevRecPaths: the lane's own addresses.
func TestRevRecPaths(t *testing.T) {
	for name, tc := range map[string]struct{ got, want string }{
		"edit":           {RevenueContractEditPath("c1"), "/revenue-contracts/c1/edit"},
		"activate":       {RevenueContractActivatePath("c1"), "/revenue-contracts/c1/activate"},
		"schedule":       {RevenueContractSchedulePath("c1"), "/revenue-contracts/c1?view=schedule"},
		"contracts":      {RevenueContractsFor(url.Values{FieldStatus: {"active"}, FieldCompany: {""}}), "/revenue-contracts?status=active"},
		"run":            {RevenueRunPath("r1"), "/revenue-runs/r1"},
		"new run":        {NewRevenueRunPath, "/revenue-runs/new"},
		"runs":           {RevenueRunsFor(url.Values{FieldPage: {"t2"}}), "/revenue-runs?page=t2"},
		"run from":       {RevenueRunFrom("r1", 25), "/revenue-runs/r1?from=25"},
		"obligation's":   {RevRecField(FieldRevRecPrice, 12), "price_12"},
		"order's new":    {NewRevenueContractFor("o1"), "/revenue-contracts/new?order=o1"},
		"contracts list": {RevenueContractsPath, "/revenue-contracts"},
	} {
		t.Run(name, func(t *testing.T) {
			if tc.got != tc.want {
				t.Errorf("got %q, want %q", tc.got, tc.want)
			}
		})
	}
}

// TestRevRecForms: each form that writes sends its action the token, its
// own key and what it names: the contract's If-Match where it changes it.
func TestRevRecForms(t *testing.T) {
	for name, tc := range map[string]struct {
		form           templ.Component
		id, action     string
		fields         string
		ifMatchWritten bool
	}{
		"create":   {revRecNewPage(revRecNewOf(true)), "revrec-new", NewRevenueContractPath, "csrf_token idempotency_key order", false},
		"activate": {revRecContractDocument(revRecDocOf(false)), "revrec-activate", RevenueContractActivatePath("c1"), "csrf_token if_match idempotency_key", true},
		"edit": {revRecEditPage(revRecEditOf(false)), "revrec-edit-form", RevenueContractEditPath("c1"),
			"csrf_token if_match idempotency_key timing_1 service_from_1 service_to_1 satisfied_on_1 price_1 timing_2 service_from_2 service_to_2 satisfied_on_2 price_2",
			true},
		"run": {revRecRunFormPage(revRecRunFormOf(false)), "revrec-run-form", NewRevenueRunPath, "csrf_token idempotency_key legal_entity_id fiscal_year period", false},
	} {
		t.Run(name, func(t *testing.T) {
			var form *html.Node
			for _, f := range elements(parse(t, locale(t), tc.form), "form") {
				if id, _ := attr(f, "id"); id == tc.id {
					form = f
				}
			}
			if form == nil {
				t.Fatalf("got no form %s", tc.id)
			}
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
			if tc.ifMatchWritten && values[FieldIfMatch] != `"2"` {
				t.Errorf("if_match: got %q, want the contract's ETag", values[FieldIfMatch])
			}
		})
	}
}

// TestRevRecPages: what each page says and links to in its states.
func TestRevRecPages(t *testing.T) {
	for name, tc := range map[string]struct {
		page     templ.Component
		has, not []string
	}{
		"contracts": {RevRecContracts(signedIn(), revRecListOf(true)), []string{`href="/revenue-contracts/c1"`, "SO100002", "Northwind", "2,700.00",
			"Ended", "page=t2"}, []string{"/revenue-contracts/new"}},
		"a draft": {revRecContractDocument(revRecDocOf(false)), []string{`href="/revenue-contracts/c1/edit"`, "erp-btn--danger", "Activate the contract",
			"A draft:", "satisfied on 2026-10-22", "from 2026-10-22 to 2026-10-22", `href="/sales-orders/o1"`, "is created, as a draft"},
			[]string{"view=schedule"}},
		"an active contract": {revRecContractDocument(revRecDocOf(true)), []string{"1,446.43", `href="/revenue-contracts/c1?view=schedule"`},
			[]string{"revrec-activate", "/edit\"", "A draft:"}},
		"its schedule": {revRecContractDocument(revRecScheduleOf(false)), []string{"Awaiting delivery", "1,000.00", "Period 11 of 2026", "As of"},
			[]string{"Order item"}},
		"an order's new contract": {revRecNewPage(revRecNewOf(true)), []string{"SO100002", "confirmed", "Create the revenue contract",
			`href="/sales-orders/o1"`}, nil},
		"no order named": {revRecNewPage(RevRecNewForm{Missing: true}), []string{"Open a confirmed sales order"}, []string{"<form"}},
		"barred":         {revRecNewPage(RevRecNewForm{Barred: true}), []string{"You may not create or change revenue contracts."}, []string{"<form"}},
		"the form refused": {revRecEditPage(revRecEditOf(true)), []string{"An obligation over time needs both days", "Refused by the ERP (revenue.odd).",
			`href="#revrec-from-2"`, "Obligation 2: Support"}, nil},
		"a fixed contract": {revRecEditPage(RevRecEditForm{ID: "c1", Order: "SO100002", Fixed: true}), []string{"The contract is fixed"}, []string{"<form"}},
		"runs": {RevRecRuns(signedIn(), revRecRunsOf(true)), []string{`href="/revenue-runs/new"`, `href="/revenue-runs/r1"`, "Period 11 of 2026",
			"In force", `href="/revenue-runs/r0"`, ">Reversed<"}, nil},
		"a run": {revRecRunDocument(revRecRunOf(true)), []string{`href="/revenue-contracts/c1"`, `href="/journal/entries/e1"`, "from=25", "The run is posted.",
			"In force"}, []string{"Reversed", "Reason for the reversal", "Reversal entry"}},
		"a reversed run": {revRecRunDocument(revRecReversedRun()), []string{">Reversed<", "Reversed at", "Reversed by", "Ruth", "Reason for the reversal",
			"Posted on the wrong contract figures", "Reversal entry", `href="/journal/entries/e2"`}, []string{"In force"}},
		"a run of nothing": {revRecRunDocument(revRecRunOf(false)), []string{"The run posted nothing"}, nil},
		"the run's form": {revRecRunFormPage(revRecRunFormOf(true)), []string{"erp-btn--danger", "Run and post", "Enter a fiscal year from 1900 to 9999.",
			"this screen does not reverse it"}, []string{"neither reversed nor repeated"}},
	} {
		t.Run(name, func(t *testing.T) {
			got := markup(t, tc.page)
			for _, want := range tc.has {
				if !strings.Contains(got, want) {
					t.Errorf("got it without %q", want)
				}
			}
			for _, not := range tc.not {
				if strings.Contains(got, not) {
					t.Errorf("got %q on it, want it absent", not)
				}
			}
		})
	}
}
