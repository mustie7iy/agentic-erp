package web

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

func TestRecentCompany(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		referer, want string
	}{
		"no page before":          {"", ""},
		"a filter's company":      {"http://example.com/center-balances?legal_entity_id=le1&year=2026", "le1"},
		"the explorer's company":  {"http://example.com/explore/process?company=le2", "le2"},
		"the filter's first":      {"http://example.com/x?company=le2&legal_entity_id=le1", "le1"},
		"a page without company":  {"http://example.com/today", ""},
		"another site's page":     {"http://elsewhere.example/x?legal_entity_id=le1", ""},
		"an address that is none": {"http://example.com/%zz?legal_entity_id=le1", ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := httptest.NewRequest("GET", "http://example.com/plan-actual", nil)
			if tc.referer != "" {
				r.Header.Set("Referer", tc.referer)
			}
			if got := recentCompany(r); got != tc.want {
				t.Errorf("recentCompany: got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestDefaultCompany(t *testing.T) {
	t.Parallel()
	options := func() []ui.Option {
		return []ui.Option{{Value: "acme", Text: "Acme Corp US"}, {Value: "maple", Text: "Maple Industries Canada"}}
	}
	for name, tc := range map[string]struct {
		asked, recent, want string
		options             []ui.Option
		selected            int // the option marked chosen, -1 for none
	}{
		"asked":                         {asked: "maple", recent: "acme", options: options(), want: "maple", selected: -1},
		"asked, no options":             {asked: "maple", want: "maple", selected: -1},
		"no options":                    {recent: "maple", want: "", selected: -1},
		"the recent company":            {recent: "maple", options: options(), want: "maple", selected: 1},
		"a recent company not listed":   {recent: "other", options: options(), want: "acme", selected: 0},
		"no recent company: the first":  {options: options(), want: "acme", selected: 0},
		"the recent company, the first": {recent: "acme", options: options(), want: "acme", selected: 0},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if got := defaultCompany(tc.asked, tc.recent, tc.options); got != tc.want {
				t.Errorf("defaultCompany: got %q, want %q", got, tc.want)
			}
			for i, o := range tc.options {
				if want := i == tc.selected; o.Selected != want {
					t.Errorf("option %s chosen: got %v, want %v", o.Value, o.Selected, want)
				}
			}
		})
	}
}

func TestDefaultPlant(t *testing.T) {
	t.Parallel()
	acme, maple := uuid.New(), uuid.New()
	p3100, p100, a1 := uuid.New(), uuid.New(), uuid.New()
	plants := []gen.OrgUnit{{ID: a1, LegalEntityID: acme}, {ID: p3100, LegalEntityID: maple}, {ID: p100, LegalEntityID: maple}}
	for name, tc := range map[string]struct {
		referer string
		plants  []gen.OrgUnit
		want    string
	}{
		"no plants":                     {referer: "/x?plant_id=" + p100.String(), want: ""},
		"no page before: the first":     {plants: plants, want: a1.String()},
		"the plant named before":        {referer: "/x?plant_id=" + p100.String(), plants: plants, want: p100.String()},
		"the recent company's first":    {referer: "/x?legal_entity_id=" + maple.String(), plants: plants, want: p3100.String()},
		"a plant not listed, a company": {referer: "/x?plant_id=" + uuid.NewString() + "&legal_entity_id=" + maple.String(), plants: plants, want: p3100.String()},
		"a company without plants":      {referer: "/x?legal_entity_id=" + uuid.NewString(), plants: plants, want: a1.String()},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := httptest.NewRequest("GET", "http://example.com/counts/due", nil)
			if tc.referer != "" {
				r.Header.Set("Referer", "http://example.com"+tc.referer)
			}
			if got := defaultPlant(r, tc.plants); got != tc.want {
				t.Errorf("defaultPlant: got %q, want %q", got, tc.want)
			}
		})
	}
}

// TestDefaultCompanyCarried: a page that opens on the company the page
// before named carries it, and the currency it defaulted, in its next
// page's link, whose own Referer names no company: page 2 is of the
// company page 1 showed, under the token the API gave for it.
func TestDefaultCompanyCarried(t *testing.T) {
	t.Parallel()
	first, maple := uuid.New(), uuid.New()
	st := cashStub(maple, uuid.New())
	st.routes["GET /v1/legal-entities"] = answer(200, `{"items":[`+companyJSON(first, "1000", "Acme Corp US", "US", "USD")+`,`+
		companyJSON(maple, "3000", "Maple Industries Canada", "CA", "CAD")+`]}`)
	_, b, _ := stubStack(t, st)
	fl := b.get("/cash/forecast/flows", "Referer", b.s.public+"/cash/forecast?legal_entity_id="+maple.String()).page(t)
	asked := st.asked("currency")
	for param, want := range map[string]string{"legal_entity_id": maple.String(), "currency": "CAD"} {
		if got := asked.Get(param); got != want {
			t.Errorf("the flows' call, %s: got %q, want %q", param, got, want)
		}
	}
	next := nextPageOf(fl, 0)
	for _, want := range []string{"legal_entity_id=" + maple.String(), "currency=CAD", "page=p2"} {
		if !strings.Contains(next, want) {
			t.Errorf("the next page's link: got %q, want %s in it", next, want)
		}
	}
}
