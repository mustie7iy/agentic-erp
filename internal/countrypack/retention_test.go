package countrypack

import (
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/packs"
)

// TestRetentionPacks (V493, ADR-0079 §2): Canada 2026.14 and UAE 2026.12
// are 2026.13 and 2026.11 plus retention.yaml, a period for journal
// entries with its legal source and none for personal data, and the
// sources it rests on; unsigned, since no legal specialist has confirmed
// the periods (packs/<cc>/LEGAL-PENDING-V493.md). Canada's follows a
// signed-off version; the UAE's follows 2026.11, itself unsigned (V005).
// Canada's is followed by 2026.15 (V294), unsigned too, its latest by
// number, after 2026.1 by number, not by text; the UAE's is followed by
// 2026.13 (A004), 2026.14 (A005), 2026.15 (A013) and 2026.16 (V294),
// unsigned too.
func TestRetentionPacks(t *testing.T) {
	lib, err := LoadAll(packs.FS)
	if err != nil {
		t.Fatalf("LoadAll(packs.FS): %v", err)
	}
	for _, c := range []struct {
		country, prev, next string
		latest              string
		prevSigned          bool
		years               int
		source, url         string
	}{
		{"CA", "2026.13", "2026.14", "2026.15", true, 6, "Income Tax Act, R.S.C. 1985, c. 1 (5th Supp.), s. 230(4)(b)", "https://laws-lois.justice.gc.ca/eng/acts/I-3.3/section-230.html"},
		{"AE", "2026.11", "2026.12", "2026.16", false, 7, "Federal Decree-Law No. 47 of 2022", "https://mof.gov.ae/wp-content/uploads/2022/12/Federal-Decree-Law-No.-47-of-2022-EN.pdf"},
	} {
		t.Run(c.country, func(t *testing.T) {
			prev, next := lib.Get(c.country, c.prev), lib.Get(c.country, c.next)
			if prev == nil || next == nil {
				t.Fatalf("Get(%s, %s) and Get(%s, %s): got %v and %v, want both", c.country, c.prev, c.country, c.next, prev, next)
			}
			if next.SignedOff() || prev.SignedOff() != c.prevSigned {
				t.Errorf("sign-off: got %v on %s and %v on %s, want %v and false", prev.SignedOff(), prev.Dir(), next.SignedOff(), next.Dir(), c.prevSigned)
			}
			if got, want := lib.Latest(c.country).Manifest.Version, c.latest; got != want {
				t.Errorf("Latest(%s): got %s, want %s", c.country, got, want)
			}
			rules := next.Retention.Rules
			if len(rules) != 1 || rules[0].Kind != config.RetentionJournalEntry || rules[0].Years == nil || *rules[0].Years != c.years ||
				!strings.HasPrefix(rules[0].Source, c.source) {
				t.Errorf("retention: got %v, want journal entries for %d years under %s", rules, c.years, c.source)
			}
			if !slices.ContainsFunc(next.Manifest.Sources, func(s Source) bool { return s.URL == c.url && s.Retrieved == "2026-12-03" }) {
				t.Errorf("sources: got %+v, want %s read on 2026-12-03", next.Manifest.Sources, c.url)
			}
			same := *next
			same.Manifest, same.Retention = prev.Manifest, Retention{}
			if !reflect.DeepEqual(&same, prev) {
				t.Errorf("%s without its manifest and retention: got other than %s, want it unchanged", next.Dir(), prev.Dir())
			}
			sameFiles(t, prev.Dir(), next.Dir(), "pack.yaml", "retention.yaml")
		})
	}
}

// TestRetentionApplied (V493): applying a pack takes its period where the
// company has no rule for the kind, with its source; a rule the company
// set itself, longer or shorter, is kept with a conflict note, as is one
// for a kind the pack has none for; a company that kept the pack's period
// keeps it on the next upgrade, and one that changed it keeps its own.
func TestRetentionApplied(t *testing.T) {
	lib, err := LoadAll(packs.FS)
	if err != nil {
		t.Fatalf("LoadAll(packs.FS): %v", err)
	}
	prev, next := lib.Get("CA", "2026.13"), lib.Get("CA", "2026.14")
	o := Options{Company: "1000", On: time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC), FiscalYear: 2026}
	ten, two := 10, 2
	for _, c := range []struct {
		name  string
		own   []config.RetentionRule
		want  string
		notes string // a note's path naming the kind, or none
	}{
		{"no rule of its own", nil, "{Kind:journal_entry Years:6 Source:" + next.Retention.Rules[0].Source + "}", ""},
		{"ten years of its own", []config.RetentionRule{{Kind: config.RetentionJournalEntry, Years: &ten}}, "{Kind:journal_entry Years:10 Source:}",
			"companies[1000].retention[journal_entry]"},
		{"personal data only", []config.RetentionRule{{Kind: config.RetentionPersonalData, Years: &two}},
			"{Kind:personal_data Years:2 Source:} {Kind:journal_entry Years:6 Source:" + next.Retention.Rules[0].Source + "}", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			onPrev, _, err := Apply(companyIn(t, "CA", "CAD"), prev, lib, o)
			if err != nil {
				t.Fatalf("Apply %s: %v", prev.Dir(), err)
			}
			onPrev.Company("1000").Retention = c.own
			got, notes, err := Apply(onPrev, next, lib, o)
			if err != nil {
				t.Fatalf("Apply %s: %v", next.Dir(), err)
			}
			if s := rulesText(got.Company("1000").Retention); s != c.want {
				t.Errorf("rules: got %s, want %s", s, c.want)
			}
			if noted := hasNote(notes, "companies[1000].retention[journal_entry]", "conflict"); noted != (c.notes != "") {
				t.Errorf("notes: got %v, want a conflict noted %v", notes, c.notes != "")
			}
		})
	}
	t.Run("an upgrade keeps the pack's period or the company's", func(t *testing.T) {
		first, _, err := Apply(companyIn(t, "CA", "CAD"), next, lib, o)
		if err != nil {
			t.Fatal(err)
		}
		if _, notes, err := Apply(first, next, lib, o); err != nil || slices.ContainsFunc(notes, func(n config.Note) bool { return strings.Contains(n.Path, "retention") }) {
			t.Errorf("again: got %v, %v, want no note on retention", notes, err)
		}
		*first.Company("1000").Retention[0].Years = ten // the draft's own years: the library's pack is unchanged
		if got := *next.Retention.Rules[0].Years; got != 6 {
			t.Fatalf("the library's pack: got %d years, want 6", got)
		}
		again, notes, err := Apply(first, next, lib, o)
		if err != nil || rulesText(again.Company("1000").Retention) != "{Kind:journal_entry Years:10 Source:"+next.Retention.Rules[0].Source+"}" ||
			hasNote(notes, "companies[1000].retention[journal_entry]", "conflict") {
			t.Errorf("lengthened, then again: got %v, %v, %v, want ten years kept without a conflict", again.Company("1000").Retention, notes, err)
		}
	})
}

// rulesText is rules as their notes read.
func rulesText(rules []config.RetentionRule) string {
	out := make([]string, len(rules))
	for i, r := range rules {
		out[i] = r.String()
	}
	return strings.Join(out, " ")
}

// TestRetentionValidated (V493): a pack's period is checked as a
// company's rule is, needs its legal source, and is never for personal
// data (ADR-0079 §5).
func TestRetentionValidated(t *testing.T) {
	six, hundred := 6, 100
	for _, c := range []struct {
		name string
		rule config.RetentionRule
		path string
	}{
		{"no source", config.RetentionRule{Kind: config.RetentionJournalEntry, Years: &six}, "retention.yaml: retention[journal_entry].source"},
		{"a blank source", config.RetentionRule{Kind: config.RetentionJournalEntry, Years: &six, Source: " "}, "retention.yaml: retention[journal_entry].source"},
		{"100 years", config.RetentionRule{Kind: config.RetentionJournalEntry, Years: &hundred, Source: "s"}, "retention.yaml: retention[journal_entry].years"},
		{"an unknown kind", config.RetentionRule{Kind: "invoice", Years: &six, Source: "s"}, "retention.yaml: retention[invoice].kind"},
		{"personal data", config.RetentionRule{Kind: config.RetentionPersonalData, Years: &six, Source: "s"}, "retention.yaml: retention[personal_data].kind"},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := &Pack{Retention: Retention{Rules: []config.RetentionRule{c.rule}}}
			if fs := Validate(p); !slices.ContainsFunc(fs, func(f config.Finding) bool { return f.Severity == config.SevError && f.Path == c.path }) {
				t.Errorf("findings: got %v, want an error at %s", fs, c.path)
			}
		})
	}
}
