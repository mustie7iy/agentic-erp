package ui

import (
	"strings"
	"testing"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// leaseComponents are the lane leases's screens and their parts, with the
// variants their branches need: components() takes them in, so
// TestComponentsRender runs every write's error path.
func leaseComponents() map[string]templ.Component {
	r := refusal()
	return map[string]templ.Component{
		"Leases":                Leases(signedIn(), leaseListOf(true)),
		"leases plain":          leasesPage(leaseListOf(false)),
		"leases invalid":        leasesPage(LeaseList{Invalid: true}),
		"leases refused":        leasesPage(LeaseList{Refusal: &r}),
		"leases lessor unknown": leasesPage(LeaseList{Lessor: "BP9", LessorError: i18n.LeaseLessorNeeded}),
		"lease status unknown":  leaseStatus(Label{Raw: "ended"}, "ended"),
		"Lease":                 Lease(signedIn(), leasePageOf(true)),
		"lease active":          leaseDocument(leasePageOf(false)),
		"lease schedule":        leaseDocument(leaseScheduleTab(leasePageOf(true), nil)),
		"lease schedule gone":   leaseDocument(leaseScheduleTab(LeasePage{Number: "LC1"}, &r)),
		"lease schedule none":   leaseDocument(leaseScheduleTab(LeasePage{Number: "LC1"}, nil)),
		"LeaseFormPage":         LeaseFormPage(signedIn(), leaseFormOf(false, false)),
		"lease form wrong":      leaseFormPage(leaseFormWrong(leaseFormOf(false, false), &r)),
		"lease form draft":      leaseFormPage(leaseFormWrong(leaseFormOf(true, false), &r)),
		"lease form active":     leaseFormPage(leaseFormWrong(leaseFormOf(true, true), nil)),
		"lease form barred":     leaseFormPage(LeaseForm{Barred: true}),
		"LeaseRuns":             LeaseRuns(signedIn(), leaseRunListOf(true)),
		"lease runs plain":      leaseRunsPage(leaseRunListOf(false)),
		"lease runs invalid":    leaseRunsPage(LeaseRunList{Invalid: true}),
		"lease runs refused":    leaseRunsPage(LeaseRunList{Refusal: &r}),
		"LeaseRunFormPage":      LeaseRunFormPage(signedIn(), LeaseRunForm{CSRF: "c", Key: "k", Companies: []Option{{Value: "c1", Text: "Acme"}}}),
		"lease run form wrong": leaseRunFormPage(LeaseRunForm{CSRF: "c", Key: "k", Year: "x", CompanyError: i18n.LeaseCompanyNeeded,
			YearError: i18n.LeaseYearInvalid, PeriodError: i18n.LeasePeriodNeeded, Refusal: &r}),
		"lease run form barred": leaseRunFormPage(LeaseRunForm{Barred: true}),
		"LeaseRun":              LeaseRun(signedIn(), leaseRunOf(true)),
		"lease run empty":       leaseRunDocument(leaseRunOf(false)),
		"LeaseSplitPage":        LeaseSplitPage(signedIn(), leaseSplitOf(true)),
		"lease split ask":       leaseSplitPage(leaseSplitOf(false)),
		"lease split refused":   leaseSplitPage(LeaseSplit{Company: "c1", KeyDate: "x", DateError: i18n.LeaseKeyDateInvalid, Refusal: &r}),
	}
}

// eurOf is an amount in euros.
func eurOf(a string) Money { return Money{Amount: a, Currency: "EUR"} }

// leaseListOf is the list: two contracts, one of a status and a frequency
// the workspace does not know, filtered by company and lessor, for a
// person who may enter one, with a next page; or a page without
// companies to choose and no contract.
func leaseListOf(full bool) LeaseList {
	if !full {
		return LeaseList{Split: LeaseSplitPath}
	}
	return LeaseList{Tabs: []StatusTab{{Label: i18n.LeaseStatusActive, Path: LeasesPath, Current: true}}, New: NewLeasePath, Split: LeaseSplitPath,
		More: "/leases?page=t2", Companies: []Option{{Value: "c1", Text: "Acme GmbH", Selected: true}}, Company: "c1", Lessor: "BP1",
		Rows: []LeaseRow{{Path: "/leases/l1", Number: "LC000001", Lessor: PartyName{Number: "BP1", Name: "Tyrell"}, Company: "2000", Start: day, End: day,
			Payment: eurOf("1000.00"), Frequency: Label{Key: i18n.LeaseMonthly}, Status: Label{Key: i18n.LeaseStatusActive}, State: "active"},
			{Path: "/leases/l2", Number: "LC000002", Start: day, End: day, Payment: eurOf("50.00"), Frequency: Label{Raw: "weekly"},
				Status: Label{Raw: "ended"}, State: "ended"}}}
}

// leasePageOf is a contract: a draft with its activation, correction and
// a schedule, its payments on two pages and the API's refusal; or active,
// read by a person who may not change it, with what its activation
// posted.
func leasePageOf(draft bool) LeasePage {
	lp := LeasePage{ID: "l1", Number: "LC000001", Path: "/leases/l1", Company: "2000", Lessor: PartyName{Number: "BP1", Name: "Tyrell"}, Center: "1000",
		Start: day, End: day, Term: 36, Count: 36, Payment: eurOf("1000.00"), Total: eurOf("36000.00"), Frequency: Label{Key: i18n.LeaseMonthly},
		Timing: Label{Raw: "midway"}, Rate: "6.25", Runs: LeaseRunsPath,
		Tabs: []StatusTab{{Label: i18n.LeasePaymentsTitle, Path: "/leases/l1", Current: true},
			{Label: i18n.LeaseScheduleTitle, Path: "/leases/l1?tab=schedule"}},
		Payments: []LeasePayment{{No: 1, Due: day, Amount: eurOf("1000.00")}}}
	if !draft {
		lp.Status, lp.State, lp.Rate = Label{Key: i18n.LeaseStatusActive}, "active", ""
		lp.Liability, lp.RightOfUse = &Money{Amount: "32000.00", Currency: "EUR"}, &Money{Amount: "33000.00", Currency: "EUR"}
		lp.Entry, lp.Split, lp.Done = &LeaseEntry{Number: "100001", Year: 2026, Path: "/journal/e1"}, LeaseSplitPath, i18n.LeaseDoneActivated
		lp.Modify, lp.Modifications = "/leases/l1/modify", "/leases/l1/modifications"
		return lp
	}
	r := refusal()
	lp.Status, lp.State, lp.Edit, lp.Refusal = Label{Key: i18n.LeaseStatusDraft}, "draft", "/leases/l1/edit", &r
	lp.CenterPath, lp.PaymentsPrev, lp.PaymentsMore = "/cost-centers/k1", "/leases/l1?from=1", "/leases/l1?from=26"
	lp.Activate = &LeaseAction{Action: "/leases/l1/activate", CSRF: "c", ETag: `"g3"`, Key: "k"}
	lp.Schedule = &LeaseSchedule{Liability: eurOf("32000.00"), StartPayment: eurOf("1000.00"), RightOfUse: eurOf("33000.00"), PerYear: 12,
		Payments: eurOf("36000.00"), Interest: eurOf("3000.00"), Depreciation: eurOf("33000.00"), More: "/leases/l1?tab=schedule&from=26",
		Lines: []LeaseLine{{No: 1, Start: day, End: day, Paid: day, Opening: eurOf("33000.00"), Payment: eurOf("1000.00"), Interest: eurOf("0.00"),
			Closing: eurOf("32000.00"), Depreciation: eurOf("916.67"), RightOfUse: eurOf("32083.33")}}}
	return lp
}

// leaseScheduleTab is the contract's page on its schedule's tab, its
// schedule refused when r is given.
func leaseScheduleTab(lp LeasePage, r *Refusal) LeasePage {
	lp.Tab, lp.ScheduleError = LeaseTabSchedule, r
	return lp
}

// leaseFormOf is a fresh form: a new contract's, or a draft's or an
// active contract's correction.
func leaseFormOf(edit, active bool) LeaseForm {
	f := LeaseForm{Action: NewLeasePath, Back: LeasesPath, CSRF: "c", Key: "k", Currency: "EUR",
		Companies: []Option{{Value: "c1", Text: "Acme GmbH"}}, Values: map[string]string{FieldCompany: "c1", FieldLeaseFrequency: "quarterly",
			FieldLeaseTiming: "arrears"}}
	if edit {
		f.Edit, f.Active, f.Number, f.Back, f.Action, f.ETag = true, active, "LC000001", "/leases/l1", "/leases/l1/edit", `"g3"`
	}
	return f
}

// leaseFormWrong is the form with a field wrong in the screen's words,
// another in the API's code, and the API's refusal.
func leaseFormWrong(f LeaseForm, r *Refusal) LeaseForm {
	f.Errors, f.Refusal = map[string]FormSaid{FieldLeaseLessor: {Key: i18n.LeaseLessorNeeded}, FieldLeaseCenter: {Code: "leases.cost_center_invalid"}}, r
	return f
}

// leaseRunListOf is the runs' list: a run, filtered by company, for a
// person who may run, with a next page; or no run and no company.
func leaseRunListOf(full bool) LeaseRunList {
	if !full {
		return LeaseRunList{}
	}
	return LeaseRunList{Companies: []Option{{Value: "c1", Text: "Acme GmbH", Selected: true}}, Company: "c1", New: NewLeaseRunPath, More: "/lease-runs?page=t2",
		Rows: []LeaseRunRow{{Path: "/lease-runs/r1", Company: "2000", Year: 2026, Period: 1, Posted: day, Contracts: 2, Postings: 1, Interest: eurOf("150.00"),
			Depreciation: eurOf("916.67"), By: Name{Text: "Lena Leases"}, At: day}}}
}

// leaseRunOf is a run that posted for a contract, on two pages, just
// posted; or one that posted nothing.
func leaseRunOf(posted bool) LeaseRunPage {
	d := LeaseRunPage{ID: "r1", Company: "2000 Acme GmbH", Year: 2026, Period: 1, Posted: day, Contracts: 1, Interest: eurOf("0.00"),
		Depreciation: eurOf("0.00"), By: Name{Text: "Lena Leases"}, At: day}
	if posted {
		d.Postings, d.Done, d.Prev, d.More = 1, i18n.LeaseDonePosted, "/lease-runs/r1?from=1", "/lease-runs/r1?from=26"
		d.Payments = LeaseRunPayments{Count: 1, Amount: eurOf("1000.00"), Prev: "/lease-runs/r1?payments_from=1", More: "/lease-runs/r1?payments_from=26",
			Rows: []LeaseRunPayment{{Number: "LC000001", Path: "/leases/l1", Lessor: PartyName{Number: "BP1", Name: "Tyrell"}, First: 1, Last: 1,
				Amount: eurOf("1000.00"), Posted: day, Entry: LeaseEntry{Number: "100003", Year: 2026, Path: "/journal/e3"}}}}
		d.Lines = []LeasePosting{{Number: "LC000001", Path: "/leases/l1", Lessor: PartyName{Number: "BP1", Name: "Tyrell"}, Center: "1000", First: 1, Last: 2,
			Interest: eurOf("150.00"), Depreciation: eurOf("916.67"), Entry: LeaseEntry{Number: "100002", Year: 2026, Path: "/journal/e2"}}}
	}
	return d
}

// leaseSplitOf is the split read, a contract on two pages, with the
// ledgers to choose; or asked for nothing yet.
func leaseSplitOf(read bool) LeaseSplit {
	f := LeaseSplit{Companies: []Option{{Value: "c1", Text: "Acme GmbH"}}}
	if !read {
		return f
	}
	f.Company, f.KeyDate, f.Ledgers = "c1", "2026-12-31", []Option{{Value: "g1", Text: "0L Leading"}}
	f.Report = &LeaseSplitReport{Company: "2000 Acme GmbH", Ledger: "0L Leading", KeyDate: day, Until: day, Liability: eurOf("20000.00"),
		Current: eurOf("11000.00"), NonCurrent: eurOf("9000.00"), NotPosted: eurOf("0.00"), Account: "260000 Lease liabilities",
		Balance: eurOf("20000.00"), Posted: eurOf("20000.00"), Difference: eurOf("0.00"), Prev: "/lease-liability-split?from=1",
		More: "/lease-liability-split?from=26", Items: []LeaseSplitItem{{Number: "LC000001", Path: "/leases/l1", Lessor: PartyName{Number: "BP1",
			Name: "Tyrell"}, Center: "1000", End: day, Liability: eurOf("20000.00"), Current: eurOf("11000.00"), NonCurrent: eurOf("9000.00"),
			NotPosted: eurOf("0.00")}}}
	return f
}

// TestLeaseForms: each lease write is a real form posting the CSRF token
// and an idempotency key, a correction and an activation the version
// read as If-Match besides; a draft's correction takes every term and a
// reason, an active contract's the lessor, the cost center and a reason;
// a person who may not use a form gets none.
func TestLeaseForms(t *testing.T) {
	doc := leasePageOf(true)
	terms := "lessor commencement_date term_months payment_amount payment_frequency payment_timing annual_discount_rate_percent cost_center"
	for name, tc := range map[string]struct {
		form   templ.Component
		action string
		fields string
	}{
		"new":      {leaseFormPage(leaseFormOf(false, false)), NewLeasePath, "csrf_token idempotency_key legal_entity_id " + terms},
		"draft":    {leaseFormPage(leaseFormOf(true, false)), "/leases/l1/edit", "csrf_token if_match idempotency_key " + terms + " reason"},
		"active":   {leaseFormPage(leaseFormOf(true, true)), "/leases/l1/edit", "csrf_token if_match idempotency_key lessor cost_center reason"},
		"activate": {leaseActivateForm(*doc.Activate, doc), "/leases/l1/activate", "csrf_token if_match idempotency_key"},
		"run":      {leaseRunFormPage(LeaseRunForm{CSRF: "c", Key: "k"}), NewLeaseRunPath, "csrf_token idempotency_key legal_entity_id fiscal_year period"},
	} {
		t.Run(name, func(t *testing.T) {
			form := intOrderWrite(parse(t, locale(t), tc.form))
			if form == nil {
				t.Fatal("got no form")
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
			if got, has := values[FieldIfMatch]; has && got != `"g3"` {
				t.Errorf("If-Match: got %q, want the version read", got)
			}
		})
	}
	for name, page := range map[string]templ.Component{"new": leaseFormPage(LeaseForm{Barred: true, CSRF: "c", Key: "k"}),
		"run": leaseRunFormPage(LeaseRunForm{Barred: true, CSRF: "c", Key: "k"})} {
		if form := intOrderWrite(parse(t, locale(t), page)); form != nil {
			t.Errorf("barred, %s: got a form, want none", name)
		}
	}
}

// TestLeasePaths: a contract's pages are its own path's segments, and
// the lists keep their queries.
func TestLeasePaths(t *testing.T) {
	for got, want := range map[string]string{
		LeasePart("l1", LeaseActivate):                    "/leases/l1/activate",
		NewLeaseFor(map[string][]string{"x": {"1"}}):      "/leases/new?x=1",
		NewLeaseRunFor(map[string][]string{"x": {"1"}}):   "/lease-runs/new?x=1",
		LeaseRunsFor(nil):                                 LeaseRunsPath,
		LeaseRunFor("r1", map[string][]string{"x": {""}}): "/lease-runs/r1",
	} {
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

// TestLeaseTerms: the list draws its page's contracts from commencement
// to end, each by its number and lessor with its status in its tooltip;
// a list without contracts draws no chart.
func TestLeaseTerms(t *testing.T) {
	ctx := locale(t)
	got := markupOf(t, ctx, leasesPage(leaseListOf(true)))
	for _, want := range []string{"Terms of the contracts on this page", `aria-label="LC000001 Tyrell: 2026-10-22 – 2026-10-22 · Active"`,
		`aria-label="LC000002: 2026-10-22 – 2026-10-22 · ended"`, "<td>ended</td>"} {
		if !strings.Contains(got, want) {
			t.Errorf("got %s, want %q in it", got, want)
		}
	}
	if got := markupOf(t, ctx, leasesPage(LeaseList{})); strings.Contains(got, "erp-chart") {
		t.Errorf("no contracts: got a chart in %s", got)
	}
}
