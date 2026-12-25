package ui

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// screensComponents are the search's views, for components().
func screensComponents() map[string]templ.Component {
	s := signedIn()
	s.Nav = NavFor(func(string) bool { return true })
	return map[string]templ.Component{
		"Screens":       Screens(s, ScreenSearch{Hits: s.Nav[:3]}),
		"Screens none":  Screens(s, ScreenSearch{Words: "nothing"}),
		"Screens words": Screens(s, ScreenSearch{Words: "lease", Hits: []ds.NavRow{s.Nav[1]}}),
	}
}

func french(t *testing.T) context.Context {
	t.Helper()
	c, err := i18n.Load(false)
	if err != nil {
		t.Fatal(err)
	}
	return i18n.With(context.Background(), c.Match("fr-CA"))
}

func rowPaths(rows []ds.NavRow) string {
	var out []string
	for _, r := range rows {
		out = append(out, r.Path)
	}
	return strings.Join(out, " ")
}

// TestFindScreens: the search finds a screen by words of its name, its
// module's or its group's, in the person's language, case and accents
// aside; words naming one screen go to it; it never offers a row the
// person's side bar is not drawn from, nor a module without screens or a
// screen still planned; no words list every screen.
func TestFindScreens(t *testing.T) {
	ctx := locale(t)
	all := NavFor(func(string) bool { return true })
	assets := NavFor(func(p string) bool { return p == "assets.asset.read" })
	for name, tc := range map[string]struct {
		ctx   context.Context
		nav   []ds.NavRow
		words string
		hits  string
		jump  string
	}{
		"one screen by its name":     {ctx, all, "lease runs", DepreciationRunsPath + " " + LeaseRunsPath, LeaseRunsPath},
		"any case":                   {ctx, all, "LEASE RUNS", DepreciationRunsPath + " " + LeaseRunsPath, LeaseRunsPath},
		"by its group's name":        {ctx, assets, "leases", FixedAssetsPath + " " + AcquisitionsPath + " " + RetirementsPath + " " + TransfersPath + " " + DepreciationRunsPath + " " + AssetHistorySheetPath, ""},
		"a screen the person lacks":  {ctx, assets, "lease runs", DepreciationRunsPath, DepreciationRunsPath},
		"exact name among several":   {ctx, assets, "transfers", TransfersPath, TransfersPath},
		"french, without its accent": {french(t), all, "ecritures", "", ""},
		"nothing":                    {ctx, all, "zzz", "", ""},
	} {
		t.Run(name, func(t *testing.T) {
			hits, jump := FindScreens(tc.ctx, tc.nav, tc.words)
			if tc.hits != "" && rowPaths(hits) != tc.hits {
				t.Errorf("hits: got %q, want %q", rowPaths(hits), tc.hits)
			}
			if tc.hits == "" && name != "french, without its accent" && len(hits) != 0 {
				t.Errorf("hits: got %q, want none", rowPaths(hits))
			}
			if jump != tc.jump {
				t.Errorf("jump: got %q, want %q", jump, tc.jump)
			}
		})
	}
	if hits, _ := FindScreens(french(t), all, "ecritures"); !strings.Contains(rowPaths(hits), JournalPath) {
		t.Errorf("french: got %q, want the journal (Écritures) among them", rowPaths(hits))
	}
	every, jump := FindScreens(ctx, all, "  ")
	if jump != "" || len(every) != len(all) {
		t.Errorf("no words: got %d rows and %q, want every one of %d and no jump", len(every), jump, len(all))
	}
	table := []ds.NavRow{{Module: i18n.ModuleSales, Label: i18n.ModuleSales, Icon: "people"},
		{Path: "/x", Label: i18n.LeaseNav, Icon: "key", Planned: true}, {Path: "/y", Label: i18n.LeaseNav, Icon: "key"}}
	if hits, _ := FindScreens(ctx, table, ""); rowPaths(hits) != "/y" {
		t.Errorf("no screen: got %q, want the built screen alone", rowPaths(hits))
	}
}

// TestNavPruning: a screen reached from an area's page (Under) names a row
// of its own module that is in the side bar itself, and every person
// shown it is shown that row: its permissions are among the area's, and
// the area's All among its own.
func TestNavPruning(t *testing.T) {
	byPath := map[string]ds.NavRow{}
	for _, r := range Navigation {
		byPath[r.Path] = r
	}
	moved := 0
	for _, r := range Navigation {
		if r.Under == "" {
			continue
		}
		moved++
		head, ok := byPath[r.Under]
		switch {
		case !ok:
			t.Errorf("%s: under %s, which is no row", r.Path, r.Under)
		case head.Under != "" || head.Module != r.Module || head.Planned:
			t.Errorf("%s: under %s, want a built row of the side bar in its module", r.Path, r.Under)
		}
		for _, p := range r.Any {
			if !slices.Contains(head.Any, p) {
				t.Errorf("%s: %s shows it, not its area %s", r.Path, p, r.Under)
			}
		}
		for _, p := range head.All {
			if !slices.Contains(r.All, p) {
				t.Errorf("%s: its area %s needs %s too, which it does not", r.Path, r.Under, p)
			}
		}
	}
	if moved != 46 {
		t.Errorf("moved: got %d rows, want the 33 ADR-0085 lists, screens batch 144's 3, batch 145's 8 and lane scr147's 2", moved)
	}
}

// TestScreensPage: the search's page names its words in its form and
// lists each screen found as a link with its module and group; none found
// says so and offers to clear the words.
func TestScreensPage(t *testing.T) {
	ctx := locale(t)
	got := markupOf(t, ctx, screensComponents()["Screens words"])
	for _, want := range []string{`action="/screens"`, `name="q"`, `value="lease"`, `href="` + ApprovalsPath + `"`} {
		if !strings.Contains(got, want) {
			t.Errorf("words: want %s", want)
		}
	}
	none := markupOf(t, ctx, screensComponents()["Screens none"])
	if !strings.Contains(none, "No screen you may open is named so") || !strings.Contains(none, `href="/screens"`) {
		t.Error("none found: want the empty state and the way to clear the words")
	}
}
