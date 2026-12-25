package ui

import (
	"maps"
	"net/url"
	"testing"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// scr147Components are the screens of lane scr147 (batch 145's
// write-downs, credit losses and mass changes) and their parts, with the
// variants their branches need: components takes them in, so
// TestComponentsRender runs every one.
func scr147Components() map[string]templ.Component {
	out := map[string]templ.Component{}
	for _, part := range []map[string]templ.Component{writeDownComponents(), creditLossComponents(), creditLossRunComponents(), massChangeComponents()} {
		maps.Copy(out, part)
	}
	return out
}

// writeDownComponents are the net realisable values, their form, the
// write-down runs and a run's page.
func writeDownComponents() map[string]templ.Component {
	r := refusal()
	eur := func(a string) Money { return Money{Amount: a, Currency: "EUR"} }
	companies := []Option{{Value: "c1", Text: "Acme GmbH", Selected: true}}
	values := NRVList{KeyDate: "2026-12-31", Companies: companies, More: "/more", Rows: []NRVRow{
		{Material: "M1", Description: "Bracket", Valuation: "/valuations/1", Plant: "P100", Company: "2000", KeyDate: day, Price: eur("9.20"), PriceUnit: 1},
		{Material: "M2", Plant: "P100", Company: "2000", KeyDate: day, Price: eur("0.00"), PriceUnit: 10}}}
	form := NRVForm{CSRF: "c", Key: "k", Valuation: "v1", ValuationPath: "/valuations/v1", Material: "M1", Description: "Bracket", Plant: "P100",
		Company: "2000", Price: eur("12.50"), PriceUnit: 1, Unit: "EA", KeyDate: "x", Value: "cheap", KeyDateError: i18n.NRVKeyDateNeeded,
		ValueError: i18n.NRVValueInvalid, Refusal: &r}
	runs := WriteDownList{KeyDate: "2026-12-31", Companies: companies, More: "/more", ComputeRefusal: &r,
		Compute: &WriteDownCompute{CSRF: "c", Key: "k", KeyDate: "x", Companies: companies, CompanyError: i18n.WriteDownCompanyNeeded,
			KeyDateError: i18n.NRVKeyDateNeeded},
		Rows: []WriteDownRow{{Path: "/write-downs/1", Company: "2000", KeyDate: day, Status: Label{Key: i18n.WriteDownStatusComputed},
			Carrying: eur("500.00"), WriteDown: eur("72.00"), Lines: 2, WrittenDown: 1, CreatedAt: day},
			{Path: "/write-downs/2", Company: "2000", KeyDate: day, Status: Label{Key: i18n.WriteDownStatusPosted}, Carrying: eur("500.00"),
				WriteDown: eur("72.00"), CreatedAt: day},
			{Path: "/write-downs/3", Company: "2000", KeyDate: day, Status: Label{Raw: "frozen"}, Carrying: eur("0.00"), WriteDown: eur("0.00"), CreatedAt: day}}}
	price, value := eur("10.70"), eur("428.00")
	computed := WriteDownPage{Company: "2000", KeyDate: day, Status: Label{Key: i18n.WriteDownStatusComputed}, Carrying: eur("500.00"),
		WriteDown: eur("72.00"), Lines: 2, WithoutValue: 1, WrittenDown: 1, CreatedBy: Name{Text: "Carla"}, CreatedAt: day, Audit: "/audit",
		Tabs: []StatusTab{{Label: i18n.WriteDownTabAll, Path: "/write-downs/1", Current: true}}, More: "/more",
		Rows: []WriteDownLine{{No: 1, Material: "M1", Description: "Bracket", Valuation: "/valuations/1", Plant: "P100", Class: "3000", Quantity: "40",
			Unit: "EA", Carrying: eur("500.00"), Price: &price, PriceUnit: 1, Value: &value, WriteDown: eur("72.00")},
			{No: 2, Material: "M2", Plant: "P100", Class: "3000", Quantity: "3", Unit: "EA", Carrying: eur("0.00"), PriceUnit: 1, WriteDown: eur("0.00")}},
		Post: &RunDecision{Action: "/write-downs/1/post", CSRF: "c", ETag: `"2"`, Key: "k"}, Done: i18n.WriteDownDoneComputed, Refusal: &r}
	posted := WriteDownPage{Company: "2000", KeyDate: day, Status: Label{Key: i18n.WriteDownStatusReversed}, Carrying: eur("500.00"),
		WriteDown: eur("72.00"), CreatedAt: day, PostedBy: Name{Text: "Paul"}, PostedAt: &day,
		Entry: &WriteDownEntry{Number: "100000042", Path: "/journal/entries/1", Year: 2026}, Reversal: &WriteDownEntry{Number: "100000077", Year: 2027},
		Replaced: "/write-downs/0", ReversedBy: "/write-downs/2", Why: i18n.WriteDownNotYours, LinesError: &r}
	return map[string]templ.Component{
		"NRVs":                 NRVs(signedIn(), values, true),
		"nrvs invalid":         nrvsPage(NRVList{Invalid: true}, false),
		"nrvs refused":         nrvsPage(NRVList{Refusal: &r}, false),
		"nrvs key date wrong":  nrvsPage(NRVList{KeyDate: "x", KeyDateError: i18n.FilterDateInvalid}, false),
		"NewNRV":               NewNRV(signedIn(), form),
		"new nrv barred":       newNRVPage(NRVForm{Barred: true}),
		"WriteDowns":           WriteDowns(signedIn(), runs),
		"write-downs invalid":  writeDownsPage(WriteDownList{Invalid: true}),
		"write-downs refused":  writeDownsPage(WriteDownList{Refusal: &r}),
		"write-downs key date": writeDownsPage(WriteDownList{KeyDate: "x", KeyDateError: i18n.FilterDateInvalid}),
		"WriteDownDocument":    WriteDownDocument(signedIn(), computed),
		"write-down posted":    writeDownDocumentPage(posted),
		"write-down without entry": writeDownDocumentPage(WriteDownPage{Company: "2000", KeyDate: day, Status: Label{Key: i18n.WriteDownStatusPosted},
			CreatedAt: day, PostedAt: &day}),
		"write-down status other": writeDownStatus(Label{Raw: "frozen"}),
	}
}

// TestWriteDownPaths: the screens' addresses carry only the filters set.
func TestWriteDownPaths(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct{ got, want string }{
		"a run":               {WriteDownPath("r1"), "/write-downs/r1"},
		"a run's tab":         {WriteDownFor("r1", url.Values{FieldWrittenDown: {"true"}, "page": {""}}), "/write-downs/r1?written_down=true"},
		"the values":          {NRVsFor(url.Values{FieldKeyDate: {""}}), "/net-realizable-values"},
		"the runs of a day":   {WriteDownsFor(url.Values{FieldKeyDate: {"2026-12-31"}}), "/write-downs?key_date=2026-12-31"},
		"a valuation's value": {NewNRVFor("v1"), "/net-realizable-values/new?valuation_id=v1"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if tc.got != tc.want {
				t.Errorf("got %q, want %q", tc.got, tc.want)
			}
		})
	}
}

// creditLossComponents are the credit loss runs, the matrix, its form and
// the proposal.
func creditLossComponents() map[string]templ.Component {
	r := refusal()
	eur := func(a string) Money { return Money{Amount: a, Currency: "EUR"} }
	companies := []Option{{Value: "c1", Text: "Acme GmbH", Selected: true}}
	buckets := []ReceivableBucket{{Kind: Label{Key: i18n.AgingNotDue}}, {Kind: Label{Key: i18n.AgingOverdue}, From: 1, To: 30},
		{Kind: Label{Key: i18n.AgingOverdue}, From: 31}}
	rows := []LossRateRow{{Rates: []string{"0.300", "1.500", "6.000"}}, {Code: "PUBLIC", Name: "Public bodies", Rates: []string{"0.100"},
		Customers: []PartyName{{Number: "C1", Name: "City of Toronto"}}, Error: i18n.ECLRatesNeeded}}
	runs := CreditLossList{Companies: companies, More: "/more", ComputeRefusal: &r,
		Compute: &CreditLossCompute{CSRF: "c", Key: "k", KeyDate: "x", Companies: companies, CompanyError: i18n.ECLCompanyNeeded,
			KeyDateError: i18n.ECLKeyDateNeeded},
		Rows: []CreditLossRow{{Path: "/credit-losses/1", Company: "2000", KeyDate: day, Status: Label{Key: i18n.ECLStatusComputed},
			Open: eur("100.00"), Base: eur("90.00"), Allowance: eur("5.40"), Customers: 2, CreatedAt: day},
			{Path: "/credit-losses/2", Company: "2000", KeyDate: day, Status: Label{Key: i18n.ECLStatusPosted}, CreatedAt: day},
			{Path: "/credit-losses/3", Company: "2000", KeyDate: day, Status: Label{Key: i18n.ECLStatusSuperseded}, CreatedAt: day}}}
	matrix := CreditLossMatrixPage{Companies: companies, Company: "c1", CompanyCode: "2000", Buckets: buckets, Rows: rows, Version: 2, UpdatedAt: &day,
		Edit: "/credit-loss-matrix/edit", Proposal: "/credit-loss-proposal", Done: true}
	form := CreditLossMatrixForm{Update: true, CSRF: "c", Key: "k", ETag: `"2"`, Company: "c1", Code: "2000", AgingDays: "30, x",
		AgingDaysError: i18n.ECLAgingDaysInvalid, Buckets: buckets, Rows: rows, Refusal: &r, Cancel: "/credit-loss-matrix",
		Proposal: &MatrixProposal{Cohort: "2025-12-31", Missing: []MissingRate{{Bucket: buckets[1]}, {Code: "PUBLIC", Name: "Public bodies", Bucket: buckets[0]}}}}
	proposal := CreditLossProposalPage{Companies: companies, Cohort: "2025-12-31", Asked: true, Use: "/credit-loss-matrix/edit?rate=1",
		Rows: []LossProposalRow{{Bucket: buckets[0], Items: 3, Open: eur("10.00"), WrittenOff: eur("0.00"), Proposed: "0.000", Current: "0.300",
			FirstOfGroup: true}, {Bucket: buckets[2], Open: eur("0.00"), WrittenOff: eur("0.00")},
			{Code: "PUBLIC", Name: "Public bodies", Bucket: buckets[1], Open: eur("0.00"), WrittenOff: eur("0.00"), FirstOfGroup: true}}}
	return map[string]templ.Component{
		"CreditLosses":          CreditLosses(signedIn(), runs),
		"credit losses invalid": creditLossesPage(CreditLossList{Invalid: true}),
		"credit losses refused": creditLossesPage(CreditLossList{Refusal: &r}),
		"CreditLossMatrix":      CreditLossMatrix(signedIn(), matrix),
		"matrix missing":        creditLossMatrixPage(CreditLossMatrixPage{Companies: companies, Company: "c1", Missing: true, New: "/new"}),
		"matrix to choose":      creditLossMatrixPage(CreditLossMatrixPage{}),
		"matrix refused":        creditLossMatrixPage(CreditLossMatrixPage{Company: "c1", Refusal: &r}),
		"CreditLossMatrixEdit":  CreditLossMatrixEdit(signedIn(), form),
		"matrix new":            creditLossMatrixFormPage(CreditLossMatrixForm{AgingDays: "30", Buckets: buckets, Rows: rows[:1]}),
		"matrix new proposed": creditLossMatrixFormPage(CreditLossMatrixForm{AgingDays: "30", Buckets: buckets, Rows: rows[:1],
			Proposal: &MatrixProposal{Cohort: "2025-12-31", Missing: []MissingRate{{Bucket: buckets[1]}}}}),
		"matrix proposed in full": creditLossMatrixFormPage(CreditLossMatrixForm{Update: true, AgingDays: "30", Buckets: buckets, Rows: rows[:1],
			Proposal: &MatrixProposal{Cohort: "2025-12-31"}}),
		"matrix barred":           creditLossMatrixFormPage(CreditLossMatrixForm{Barred: true}),
		"CreditLossProposal":      CreditLossProposal(signedIn(), proposal),
		"proposal invalid":        creditLossProposalPage(CreditLossProposalPage{Invalid: true}),
		"proposal refused":        creditLossProposalPage(CreditLossProposalPage{Refusal: &r}),
		"proposal not asked":      creditLossProposalPage(CreditLossProposalPage{CohortError: i18n.ECLDateInvalid}),
		"credit loss status else": creditLossStatus(Label{Raw: "frozen"}),
	}
}

// creditLossRunComponents are a run's page computed, posted and
// reversed.
func creditLossRunComponents() map[string]templ.Component {
	r := refusal()
	eur := func(a string) Money { return Money{Amount: a, Currency: "EUR"} }
	change, previous := eur("5.40"), eur("0.00")
	report := []CreditLossReportRow{{Bucket: ReceivableBucket{Kind: Label{Key: i18n.AgingNotDue}}, Customers: 1, Items: 2, Open: eur("90.00"),
		Credit: eur("0.00"), Base: eur("90.00"), Rate: "6.000", Allowance: eur("5.40")}, {Bucket: ReceivableBucket{Kind: Label{Raw: "later"}}, Group: "PUBLIC",
		Open: eur("0.00"), Credit: eur("0.00"), Base: eur("0.00"), Rate: "0.100", Allowance: eur("0.00")}}
	computed := CreditLossPage{Company: "2000", KeyDate: day, Status: Label{Key: i18n.ECLStatusComputed}, MatrixVersion: 2, Customers: 1, Items: 2,
		Open: eur("90.00"), Credit: eur("0.00"), Base: eur("90.00"), Allowance: eur("5.40"), CreatedBy: Name{Text: "Carla"}, CreatedAt: day,
		Matrix: "/credit-loss-matrix", Audit: "/audit", Change: &change, Report: report, More: "/more",
		Rows: []CreditLossCustomer{{Customer: PartyName{Number: "C1", Name: "Maple"}, Group: "PUBLIC", Items: 2, Open: eur("90.00"), Credit: eur("0.00"),
			Base: eur("90.00"), Allowance: eur("5.40")}},
		Post: &RunDecision{Action: "/credit-losses/1/post", CSRF: "c", ETag: `"1"`, Key: "k"}, Done: i18n.ECLDoneComputed, Refusal: &r}
	posted := CreditLossPage{Company: "2000", KeyDate: day, Status: Label{Key: i18n.ECLStatusPosted}, Allowance: eur("5.40"), CreatedAt: day,
		Matrix: "/credit-loss-matrix", Previous: &previous, PreviousKeyDate: &day, Change: &change, Posted: true, PostedAt: &day, PostedBy: Name{Text: "Paul"},
		Entry:   &CreditLossEntry{Number: "100000042", Path: "/journal/1"},
		Reverse: &CreditLossReverseForm{Action: "/credit-losses/1/reverse", CSRF: "c", ETag: `"2"`, Key: "k", Reason: " ", ReasonError: i18n.ActionReasonNeeded}}
	reversed := CreditLossPage{Company: "2000", KeyDate: day, Status: Label{Key: i18n.ECLStatusReversed}, CreatedAt: day, PostedAt: &day,
		ReversedAt: &day, ReversedBy: Name{Text: "Paul"}, Reason: "Paid after the key date", ReversalEntry: &CreditLossEntry{Number: "100000077"},
		ReportError: &r, CustomersError: &r, Why: i18n.ECLNotYours}
	return map[string]templ.Component{
		"CreditLossDocument":   CreditLossDocument(signedIn(), computed),
		"credit loss posted":   creditLossDocumentPage(posted),
		"credit loss reversed": creditLossDocumentPage(reversed),
	}
}

// TestCreditLossPaths: the screens' addresses carry only the filters
// set, and a group's rates are named for it.
func TestCreditLossPaths(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct{ got, want string }{
		"a run":                 {CreditLossPath("r1"), "/credit-losses/r1"},
		"a run's next page":     {CreditLossFor("r1", url.Values{FieldPage: {"p2"}, FieldCompany: {""}}), "/credit-losses/r1?page=p2"},
		"the runs":              {CreditLossesFor(url.Values{FieldCompany: {""}}), "/credit-losses"},
		"a company's matrix":    {CreditLossMatrixFor(url.Values{FieldCompany: {"c1"}}), "/credit-loss-matrix?legal_entity_id=c1"},
		"the proposal":          {CreditLossProposalFor(url.Values{FieldCohortDate: {"2025-12-31"}}), "/credit-loss-proposal?cohort_date=2025-12-31"},
		"the rates of no group": {LossRateField(""), "rate"},
		"a group's rates":       {LossRateField("PUBLIC"), "rate.PUBLIC"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if tc.got != tc.want {
				t.Errorf("got %q, want %q", tc.got, tc.want)
			}
		})
	}
}

// massChangeComponents are the mass changes of materials and the form
// that requests one.
func massChangeComponents() map[string]templ.Component {
	r := refusal()
	from := day
	rows := []MassChangeRow{
		{Number: "MM00000001", Status: Label{Key: i18n.MassChangeStatusPending}, Group: "ELEC", Plant: MassChangePlant("P100", "NP", &from), Changed: 2,
			Unchanged: 1, RequestedBy: Name{Text: "Ana"}, At: day, Approval: "/approvals/1"},
		{Number: "MM00000002", Status: Label{Key: i18n.MassChangeStatusApplied}, Plant: MassChangePlant("P100", "", nil), Changed: 1, At: day},
		{Number: "MM00000003", Status: Label{Key: i18n.MassChangeStatusRejected}, Plant: MassChangePlant("P100", "NP", nil), At: day},
		{Number: "MM00000004", Status: Label{Raw: "archived"}, Group: "ELEC", At: day},
	}
	return map[string]templ.Component{
		"mass changes":         MassChanges(shell(), MassChangeList{Rows: rows, More: "/more", New: true, Done: true}),
		"mass changes empty":   MassChanges(shell(), MassChangeList{}),
		"mass changes invalid": MassChanges(shell(), MassChangeList{Invalid: true}),
		"mass changes refused": MassChanges(shell(), MassChangeList{Refusal: &r}),
		"mass change form": NewMassChange(shell(), MassChangeForm{CSRF: "c", Key: "k", Materials: "M1 M1", Plants: []Option{{Value: "p", Text: "P100"}},
			MaterialsError: i18n.MassChangeMaterialsTwice, MaterialsArg: "M1", GroupError: i18n.MaterialFormProblemGroup, PlantError: i18n.MassChangePlantNeeded,
			StatusError: i18n.MassChangeProblemUnknownStatus, FromError: i18n.MassChangeDateInvalid, Refusal: &r}),
		"mass change form plain":  NewMassChange(shell(), MassChangeForm{CSRF: "c", Key: "k"}),
		"mass change form barred": NewMassChange(shell(), MassChangeForm{Barred: true}),
	}
}
