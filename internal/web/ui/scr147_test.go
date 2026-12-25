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
	for _, part := range []map[string]templ.Component{writeDownComponents()} {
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
		"NRVs":                    NRVs(signedIn(), values, true),
		"nrvs invalid":            nrvsPage(NRVList{Invalid: true}, false),
		"nrvs refused":            nrvsPage(NRVList{Refusal: &r}, false),
		"nrvs key date wrong":     nrvsPage(NRVList{KeyDate: "x", KeyDateError: i18n.FilterDateInvalid}, false),
		"NewNRV":                  NewNRV(signedIn(), form),
		"new nrv barred":          newNRVPage(NRVForm{Barred: true}),
		"WriteDowns":              WriteDowns(signedIn(), runs),
		"write-downs invalid":     writeDownsPage(WriteDownList{Invalid: true}),
		"write-downs refused":     writeDownsPage(WriteDownList{Refusal: &r}),
		"write-downs key date":    writeDownsPage(WriteDownList{KeyDate: "x", KeyDateError: i18n.FilterDateInvalid}),
		"WriteDownDocument":       WriteDownDocument(signedIn(), computed),
		"write-down posted":       writeDownDocumentPage(posted),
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
