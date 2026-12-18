package web

import (
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

func TestRecentCompany(t *testing.T) {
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
