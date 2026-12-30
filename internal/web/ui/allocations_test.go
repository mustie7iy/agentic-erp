package ui

import (
	"maps"
	"net/url"
	"strings"
	"testing"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// allocComponents are the lane allocations's screens and their parts, with the
// variants their branches need: components() takes them in, so
// TestComponentsRender runs every write's error path.
func allocComponents() map[string]templ.Component {
	r := refusal()
	out := lcPickComponents() // the lane's forms and filters with their pick lists (lookups_lc_test.go)
	maps.Copy(out, map[string]templ.Component{
		"AllocCycles":              AllocCycles(signedIn(), allocCycleList(true)),
		"alloc cycles plain":       allocCyclesPage(allocCycleList(false)),
		"alloc cycles invalid":     allocCyclesPage(AllocCycleList{Invalid: true}),
		"alloc cycles refused":     allocCyclesPage(AllocCycleList{Refusal: &r}),
		"AllocCycleDocument":       AllocCycleDocument(signedIn(), allocCyclePage(true)),
		"alloc cycle plain":        allocCycleDocumentPage(allocCyclePage(false)),
		"alloc cycle nothing":      allocCycleDocumentPage(AllocCyclePage{Code: "C1", Nothing: "2026/11", RunsError: &r}),
		"AllocCycleFormPage":       AllocCycleFormPage(signedIn(), allocCycleForm(true)),
		"alloc cycle form plain":   allocCycleFormPage(allocCycleForm(false)),
		"alloc cycle form barred":  allocCycleFormPage(AllocCycleForm{Barred: true}),
		"alloc cycle form none":    allocCycleFormPage(AllocCycleForm{NoCompany: true}),
		"alloc cycle form choice":  allocCycleFormPage(AllocCycleForm{Companies: []Option{{Value: "c1", Text: "Acme"}}}),
		"AllocRunFormPage":         AllocRunFormPage(signedIn(), allocRunForm(true)),
		"alloc run form plain":     allocRunFormPage(allocRunForm(false)),
		"alloc run form barred":    allocRunFormPage(AllocRunForm{Barred: true}),
		"AllocRuns":                AllocRuns(signedIn(), allocRunList(true)),
		"alloc runs plain":         allocRunsPage(allocRunList(false)),
		"alloc runs invalid":       allocRunsPage(AllocRunList{Invalid: true}),
		"alloc runs refused":       allocRunsPage(AllocRunList{Refusal: &r}),
		"AllocRunDocument":         AllocRunDocument(signedIn(), allocRunPage(true)),
		"alloc run plain":          allocRunDocumentPage(allocRunPage(false)),
		"AllocKeys":                AllocKeys(signedIn(), allocKeyList(true)),
		"alloc keys plain":         allocKeysPage(allocKeyList(false)),
		"alloc keys invalid":       allocKeysPage(AllocKeyList{Invalid: true}),
		"alloc keys refused":       allocKeysPage(AllocKeyList{Refusal: &r}),
		"AllocKeyDocument":         AllocKeyDocument(signedIn(), allocKeyPage(true)),
		"alloc key plain":          allocKeyDocumentPage(allocKeyPage(false)),
		"alloc key refused values": allocKeyDocumentPage(AllocKeyPage{Code: "EMPL", Asked: true, ValuesError: &r}),
		"AllocKeyFormPage":         AllocKeyFormPage(signedIn(), allocKeyForm(true)),
		"alloc key form plain":     allocKeyFormPage(allocKeyForm(false)),
		"alloc key form barred":    allocKeyFormPage(AllocKeyForm{Barred: true}),
		"AllocPostFormPage":        AllocPostFormPage(signedIn(), allocPostForm(true)),
		"alloc post form plain":    allocPostFormPage(allocPostForm(false)),
		"alloc post form barred":   allocPostFormPage(AllocPostForm{Barred: true}),
	})
	return out
}

// allocCycleList is the list: two rows with a next page, the senders and
// the way to a new cycle, or one row alone.
func allocCycleList(full bool) AllocCycleList {
	row := AllocCycleRow{Path: "/allocation-cycles/1", Code: "SHARED", Name: "Shared services", Company: "Acme", Kind: Label{Key: i18n.AllocKindDistribution},
		Basis: Label{Key: i18n.AllocBasisPercentages}, Sender: "1000", Receivers: 2}
	if !full {
		return AllocCycleList{Rows: []AllocCycleRow{row}}
	}
	odd := row
	odd.Kind, odd.Basis = Label{Raw: "settlement"}, Label{Raw: "by_weight"}
	return AllocCycleList{Companies: []Option{{Value: "c1", Text: "Acme", Selected: true}}, Senders: []Option{{Value: "s1", Text: "1000 Admin"}},
		Code: "SHARED", Kind: "assessment", Rows: []AllocCycleRow{row, odd}, More: "/allocation-cycles?page=t", New: NewAllocationCyclePath}
}

// allocRunRows are two runs, one reversed and one whose entry the person
// may not open.
func allocRunRows() []AllocRunRow {
	return []AllocRunRow{
		{Path: "/allocation-runs/1", Cycle: "SHARED", CycleName: "Shared services", Kind: Label{Key: i18n.AllocKindDistribution}, Year: 2026, Period: 11,
			Posting: day, Sender: "1000", Amount: Money{Amount: "999.99", Currency: "EUR"}, Entry: "100000043", EntryPath: "/journal/entries/1"},
		{Path: "/allocation-runs/2", Cycle: "SHARED", Kind: Label{Raw: "settlement"}, Year: 2026, Period: 10, Posting: day, Sender: "1000",
			Amount: Money{Amount: "-0.75", Currency: "EUR"}, Entry: "100000040", Reversed: true},
	}
}

// allocCyclePage is a cycle: an assessment of two segments with its runs,
// done, or a bare one.
func allocCyclePage(full bool) AllocCyclePage {
	amount := Money{Amount: "100.00", Currency: "EUR"}
	cp := AllocCyclePage{Code: "SHARED", Name: "Shared services", Company: "Acme", Kind: Label{Key: i18n.AllocKindDistribution},
		Segments: []AllocSegmentView{{No: 1, Senders: []string{"1000"}, Basis: Label{Key: i18n.AllocBasisPercentages},
			Receivers: []AllocReceiverView{{Center: "2000", Percentage: "60.00"}, {Center: "3000", Percentage: "40.00"}}}}}
	if !full {
		return cp
	}
	cp.Kind, cp.Account, cp.Done, cp.Run, cp.Audit = Label{Key: i18n.AllocKindAssessment}, "6990", i18n.AllocDoneCreated, "/allocation-cycles/1/run", "/audit?o=1"
	cp.Segments = append(cp.Segments,
		AllocSegmentView{No: 2, Senders: []string{"2000", "3000"}, Basis: Label{Key: i18n.AllocBasisKeyFigure}, KeyFigure: "EMPL", KeyPath: "/key-figures/1",
			Receivers: []AllocReceiverView{{Center: "4000"}}},
		AllocSegmentView{No: 3, Senders: []string{"4000"}, Basis: Label{Key: i18n.AllocBasisActuals}, BasisAccounts: []string{"510000", "520000"},
			Receivers: []AllocReceiverView{{Center: "5000", Amount: &amount}}})
	cp.Runs, cp.RunsMore, cp.RunsAll = allocRunRows(), "/allocation-cycles/1?page=t", "/allocation-runs?allocation_cycle_id=1"
	return cp
}

// allocCycleForm is the form of a company with what was typed wrong, or
// bare.
func allocCycleForm(full bool) AllocCycleForm {
	f := AllocCycleForm{Company: "c1", CompanyName: "Acme", Currency: "EUR", CSRF: "c", Key: "k", Values: map[string]string{},
		Lines: []AllocFormLine{{No: 1, Values: map[string]string{}}}}
	if !full {
		return f
	}
	r := refusal()
	f.Values = map[string]string{FieldAllocCode: "bad code", FieldAllocKind: "assessment", FieldAllocBasis: "statistical_key_figure", FieldAllocKeyFigure: "k1"}
	f.Errors = map[string]FormSaid{FieldAllocCode: {Key: i18n.AllocCodeInvalid}, FieldAllocSender: {Code: "unknown"}}
	f.Lines = []AllocFormLine{{No: 1, Values: map[string]string{FieldAllocReceiver: "2000", FieldAllocPercentage: "x"},
		Errors: map[string]FormSaid{FieldAllocPercentage: {Key: i18n.AllocPercentageInvalid}}}, {No: 2, Values: map[string]string{}, Focus: true}}
	f.LinesError, f.Refusal = i18n.AllocReceiversNeeded, &r
	f.Basis = []Picked{{Value: "699000"}, {Value: "x", Error: i18n.AllocAccountUnknown}}
	f.Centers, f.Accounts = []Option{{Value: "1000", Text: "1000"}}, []Option{{Value: "6990", Text: "6990 Assessments"}}
	f.KeyFigures = []Option{{Value: "k1", Text: "EMPL Employees"}}
	for len(f.Lines) < MaxFormLines {
		f.Lines = append(f.Lines, AllocFormLine{No: len(f.Lines) + 1, Values: map[string]string{}})
	}
	return f
}

// allocRunForm is the run's form with a period wrong and refused, or bare.
func allocRunForm(full bool) AllocRunForm {
	f := AllocRunForm{Action: "/allocation-cycles/1/run", CSRF: "c", ETag: `"1"`, Key: "k", Cycle: "SHARED", CyclePath: "/allocation-cycles/1",
		Name: "Shared services", Kind: Label{Key: i18n.AllocKindDistribution}, Sender: "1000", Values: map[string]string{FieldYear: "2026"}}
	if full {
		r := refusal()
		f.Values[FieldPeriod], f.Errors, f.Refusal = "17", map[string]FormSaid{FieldPeriod: {Key: i18n.AllocPeriodInvalid}}, &r
	}
	return f
}

// allocRunList is the runs' list with its tabs and filters, or bare.
func allocRunList(full bool) AllocRunList {
	if !full {
		return AllocRunList{Rows: allocRunRows()[:1]}
	}
	return AllocRunList{Companies: []Option{{Value: "c1", Text: "Acme"}}, Year: "2026", Period: "11", Cycle: "1", Reversed: "true",
		Tabs: []StatusTab{{Label: i18n.AllocRunsAll, Path: "/allocation-runs"}, {Label: i18n.AllocRunsReversed, Path: "/allocation-runs?reversed=true",
			Current: true}}, Rows: allocRunRows(), More: "/allocation-runs?page=t"}
}

// allocRunPage is a run: reversed, with the cycle's receivers, or in force
// with its reversal's form refused.
func allocRunPage(reversed bool) AllocRunPage {
	rp := AllocRunPage{Cycle: "SHARED", CycleName: "Shared services", CyclePath: "/allocation-cycles/1", Kind: Label{Key: i18n.AllocKindDistribution},
		Year: 2026, Period: 11, Posting: day, Sender: "1000", Amount: Money{Amount: "999.99", Currency: "EUR"}, Accounts: 1, Entry: "100000043",
		EntryPath: "/journal/entries/1", By: Name{Text: "Carla"}, At: day}
	if reversed {
		rp.Reversal, rp.ReversalPath, rp.ReversedAt, rp.ReversedBy = "100000050", "/journal/entries/2", &day, Name{Text: "Carla"}
		rp.Receivers, rp.Why, rp.Done = []AllocReceiverView{{Center: "2000", Percentage: "60.00"}}, i18n.AllocRunNotYours, i18n.AllocDoneReversed
		return rp
	}
	r := refusal()
	rp.Reverse, rp.Refusal = &AllocAction{Action: "/allocation-runs/1/reverse", CSRF: "c", ETag: `"1"`, Key: "k"}, &r
	rp.Reversal = ""
	return rp
}

// allocKeyList is the key figures' list, or bare.
func allocKeyList(full bool) AllocKeyList {
	row := AllocKeyRow{Path: "/key-figures/1", Code: "EMPL", Name: "Employees", Unit: "EA", Company: "Acme"}
	if !full {
		return AllocKeyList{Rows: []AllocKeyRow{row}}
	}
	return AllocKeyList{Companies: []Option{{Value: "c1", Text: "Acme"}}, Code: "EMPL", Rows: []AllocKeyRow{row, row}, More: "/key-figures?page=t",
		New: NewKeyFigurePath}
}

// allocKeyPage is a key figure: its values in a period with their total,
// or before a period is asked for with the period typed wrong.
func allocKeyPage(full bool) AllocKeyPage {
	kp := AllocKeyPage{ID: "1", Code: "EMPL", Name: "Employees", Unit: "EA", Company: "Acme"}
	if !full {
		kp.Year, kp.Period, kp.YearError, kp.PeriodError = "1800", "x", i18n.AllocYearInvalid, i18n.AllocPeriodInvalid
		return kp
	}
	kp.Year, kp.Period, kp.Asked, kp.Total, kp.More = "2026", "11", true, "4.5", "/key-figures/1?page=t"
	kp.Values = []AllocKeyValue{{Center: "2000", Value: "3"}, {Center: "3000", Value: "1.5"}}
	kp.Post, kp.Audit, kp.Done = "/key-figures/1/post", "/audit?o=1", i18n.AllocKeyDonePosted
	return kp
}

// allocKeyForm is the form with what was typed wrong and refused, or bare.
func allocKeyForm(full bool) AllocKeyForm {
	f := AllocKeyForm{CSRF: "c", Key: "k", Companies: []Option{{Value: "c1", Text: "Acme"}}, Values: map[string]string{FieldCompany: "c1"}}
	if full {
		r := refusal()
		f.Errors, f.Refusal = map[string]FormSaid{FieldAllocUnit: {Key: i18n.AllocUnitInvalid}}, &r
	}
	return f
}

// allocPostForm is the posting's form with what was typed wrong and
// refused, or bare.
func allocPostForm(full bool) AllocPostForm {
	f := AllocPostForm{Action: "/key-figures/1/post", CSRF: "c", Key: "k", KeyFigure: "EMPL", KeyPath: "/key-figures/1", Name: "Employees", Unit: "EA",
		Values: map[string]string{FieldYear: "2026"}, Lines: []AllocFormLine{{No: 1, Values: map[string]string{}}}}
	if !full {
		return f
	}
	r := refusal()
	f.Errors, f.LinesError, f.Refusal = map[string]FormSaid{FieldPeriod: {Key: i18n.AllocPeriodNeeded}}, i18n.AllocValuesNeeded, &r
	f.Centers = []Option{{Value: "2000", Text: "2000"}}
	for len(f.Lines) < MaxFormLines {
		f.Lines = append(f.Lines, AllocFormLine{No: len(f.Lines) + 1, Values: map[string]string{}})
	}
	return f
}

// TestAllocForms: each of the lane's forms posts to its address with the
// CSRF token first, its idempotency key, the document's ETag where it
// changes one, and its fields; its button is the one the tests and the
// browser suite press.
func TestAllocForms(t *testing.T) {
	cycle := allocCycleForm(false)
	for name, tc := range map[string]struct {
		form   templ.Component
		id     string
		action string
		fields string
	}{
		"cycle": {allocCycleFormOf(cycle), "alloc-cycle-form", NewAllocationCyclePath, "csrf_token idempotency_key legal_entity_id code name kind " +
			"assessment_account share_basis statistical_key_figure_id sender basis_accounts receiver percentage amount line_remove"},
		"run":     {allocRunFormPage(allocRunForm(false)), "alloc-run", "/allocation-cycles/1/run", "csrf_token if_match idempotency_key fiscal_year period"},
		"reverse": {allocRunActions(allocRunPage(false)), "alloc-reverse", "/allocation-runs/1/reverse", "csrf_token if_match idempotency_key"},
		"key":     {allocKeyFormPage(allocKeyForm(false)), "alloc-key-form", NewKeyFigurePath, "csrf_token idempotency_key legal_entity_id code name unit"},
		"post": {allocPostFormPage(allocPostForm(false)), "alloc-post-form", "/key-figures/1/post",
			"csrf_token idempotency_key fiscal_year period cost_center value line_remove"},
	} {
		t.Run(name, func(t *testing.T) {
			form := find(parse(t, locale(t), tc.form), "form")
			if id, _ := attr(form, "id"); id != tc.id {
				t.Fatalf("form: got %q, want %q", id, tc.id)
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
		})
	}
}

// TestAllocPaths: the lane's addresses, a list's with its filters.
func TestAllocPaths(t *testing.T) {
	q := url.Values{FieldYear: {"2026"}}
	for name, tc := range map[string]struct{ got, want string }{
		"cycle":   {AllocationCyclePath("1"), "/allocation-cycles/1"},
		"run":     {AllocationRunPath("2"), "/allocation-runs/2"},
		"key":     {KeyFigurePath("3"), "/key-figures/3"},
		"run it":  {AllocationCycleRunPath("1"), "/allocation-cycles/1/run"},
		"post":    {KeyFigurePostPath("3"), "/key-figures/3/post"},
		"cycles":  {AllocationCyclesFor(q), "/allocation-cycles?fiscal_year=2026"},
		"runs":    {AllocationRunsFor(q), "/allocation-runs?fiscal_year=2026"},
		"keys":    {KeyFiguresFor(url.Values{}), "/key-figures"},
		"key for": {KeyFigureFor("3", q), "/key-figures/3?fiscal_year=2026"},
	} {
		t.Run(name, func(t *testing.T) {
			if tc.got != tc.want {
				t.Errorf("got %q, want %q", tc.got, tc.want)
			}
		})
	}
}
