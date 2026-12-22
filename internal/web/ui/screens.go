package ui

import (
	"context"
	"strings"
	"unicode"

	"github.com/a-h/templ"
	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// ScreensPath is the screens' search (product owner 2026-12-21): the
// header's field sends its words here, and without words it is the list
// of every screen the person may open, which the shell's foot links.
const ScreensPath = "/screens"

// ScreenSearch is what the search found: the words as given, the rows of
// the person's navigation they match, in the navigation's order.
type ScreenSearch struct {
	Words string
	Hits  []ds.NavRow
}

// FindScreens are the screens of nav (the rows the person's side bar is
// drawn from, NavFor: the search never offers a screen the side bar would
// not) whose name, module's name or group's name in the request's
// language holds every word, case and accents aside; every screen
// without words. A row that is no screen (a module without screens, a
// screen still planned) is never found. jump is the one screen the words
// name: the only one found, or the only one whose own name they are.
func FindScreens(ctx context.Context, nav []ds.NavRow, words string) (hits []ds.NavRow, jump string) {
	want := strings.Fields(fold(words))
	var named []ds.NavRow
	for _, r := range nav {
		if r.Path == "" || r.Planned {
			continue
		}
		name := fold(i18n.T(ctx, r.Label))
		if !holdsAll(name+" "+fold(keyText(ctx, r.Module))+" "+fold(keyText(ctx, r.Group)), want) {
			continue
		}
		hits = append(hits, r)
		if len(want) > 0 && name == strings.Join(want, " ") {
			named = append(named, r)
		}
	}
	switch {
	case len(want) == 0:
	case len(hits) == 1:
		jump = hits[0].Path
	case len(named) == 1:
		jump = named[0].Path
	}
	return hits, jump
}

// keyText is a key's text, "" for none (a row of no module or group).
func keyText(ctx context.Context, k i18n.Key) string {
	if k == "" {
		return ""
	}
	return i18n.T(ctx, k)
}

func holdsAll(text string, words []string) bool {
	for _, w := range words {
		if !strings.Contains(text, w) {
			return false
		}
	}
	return true
}

// fold is s in lower case without its accents, so "ecritures" finds
// "Écritures".
func fold(s string) string {
	plain, _, err := transform.String(transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC), s)
	if err != nil {
		// The transformers neither fail nor run short on a string held in
		// memory; were one to, the text is searched as it is.
		plain = s
	}
	return strings.ToLower(plain)
}

// Screens is the search's page: the words in a plain GET form, then the
// screens found, each a link, with its module and group.
func Screens(s Shell, f ScreenSearch) templ.Component {
	return Screen(s, ds.ListPage{
		Header: ds.PageHeader{Title: ds.M(i18n.ScreensTitle), Sub: ds.M(i18n.ScreensLead)},
		Filters: ds.FilterBar{Action: ScreensPath, Clear: clearWords(f.Words), Fields: []ds.Field{{ID: "screens-words", Name: ds.ScreensWords,
			Label: ds.M(i18n.ScreensWordsLabel), Help: ds.M(i18n.ScreensWordsHint), Value: f.Words}}},
		Table: screensTable(f),
	})
}

// clearWords is the list without words, once there are words.
func clearWords(words string) string {
	if words == "" {
		return ""
	}
	return ScreensPath
}

func screensTable(f ScreenSearch) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.ScreensCaption),
		Columns: []ds.Column{{Label: ds.M(i18n.ScreensScreen)}, {Label: ds.M(i18n.ScreensModule)}, {Label: ds.M(i18n.ScreensGroup)}},
		Empty:   ds.Empty{Icon: "search", Title: ds.M(i18n.ScreensEmpty), Body: ds.M(i18n.ScreensEmptyHelp)},
	}
	for _, r := range f.Hits {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{
			ds.Link{Label: ds.M(r.Label), Href: r.Path}, optionalKey(r.Module), optionalKey(r.Group),
		}})
	}
	return t
}

// optionalKey is a key's text, nothing for none.
func optionalKey(k i18n.Key) templ.Component {
	if k == "" {
		return ds.Value("")
	}
	return ds.M(k)
}
