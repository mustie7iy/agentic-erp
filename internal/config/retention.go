package config

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// The document kinds a retention rule is for (ADR-0079 §2): a company's
// journal entries and the personal data it holds.
const (
	RetentionJournalEntry = "journal_entry"
	RetentionPersonalData = "personal_data"
)

// RetentionKinds are the document kinds of the first version, in the
// order they are listed.
var RetentionKinds = []string{RetentionJournalEntry, RetentionPersonalData}

// MaxRetentionYears is the longest a rule keeps a document: 99 years
// after its fiscal year ends.
const MaxRetentionYears = 99

// RetentionRule is how long a company keeps the documents of one kind
// (ADR-0079 §2): the whole years after the end of the fiscal year they
// belong to. The rules are the tenant's own: a country pack may suggest a
// period with its legal source (V493, ADR-0079 §2), which applying the
// pack merges in where the company has no rule of its own, and a kind
// without a rule has nothing past retention. Years is a pointer so that a
// rule without it is refused rather than read as zero years, which would
// put every ended year past retention. Source is the law a period rests
// on: the pack's, for a period taken from one; a change request may set
// or change it as any part of the rule, and a rule may have none.
type RetentionRule struct {
	Kind   string `yaml:"kind" json:"kind"`
	Years  *int   `yaml:"years" json:"years"`
	Source string `yaml:"source,omitempty" json:"source,omitempty"`
}

// MaxRetentionSource is the longest a rule's source may be.
const MaxRetentionSource = 1000

// String is the rule as a reviewer reads it in a note: its years, not the
// pointer to them.
func (r RetentionRule) String() string {
	years := "none"
	if r.Years != nil {
		years = strconv.Itoa(*r.Years)
	}
	return fmt.Sprintf("{Kind:%s Years:%s Source:%s}", r.Kind, years, r.Source)
}

// RetentionFor is the company's rule for the document kind, or nil when
// it has none.
func (co *Company) RetentionFor(kind string) *RetentionRule {
	for i := range co.Retention {
		if co.Retention[i].Kind == kind {
			return &co.Retention[i]
		}
	}
	return nil
}

// RetentionEnds is the last day a document of a fiscal year ending on
// yearEnd is kept under a rule of years: the same day years later, or
// the last day of February when yearEnd is the 29th and that year has
// none (ADR-0079 §3).
func RetentionEnds(yearEnd time.Time, years int) time.Time {
	end := yearEnd.AddDate(years, 0, 0)
	if end.Day() != yearEnd.Day() { // 29 February to a year without one
		end = end.AddDate(0, 0, -end.Day())
	}
	return end
}

// retention checks a company's retention rules.
func (v *validator) retention(p string, co *Company) {
	v.out = append(v.out, CheckRetentionRules(p+".retention", co.Retention)...)
}

// CheckRetentionRules checks retention rules listed at p, a company's or a
// country pack's: each for a known kind, once, with a whole number of
// years from 0 to MaxRetentionYears and, when it has a source, one of
// more than white space and at most MaxRetentionSource characters.
func CheckRetentionRules(p string, rules []RetentionRule) []Finding {
	v := &validator{}
	seen := map[string]bool{}
	for _, r := range rules {
		rp := fmt.Sprintf("%s[%s]", p, r.Kind)
		switch {
		case !slices.Contains(RetentionKinds, r.Kind):
			v.err(rp+".kind", "must be one of %s", strings.Join(RetentionKinds, ", "))
		case seen[r.Kind]:
			v.err(rp, "a kind has one retention rule per company")
		}
		seen[r.Kind] = true
		if r.Years == nil || *r.Years < 0 || *r.Years > MaxRetentionYears {
			v.err(rp+".years", "must be a whole number of years from 0 to %d", MaxRetentionYears)
		}
		if r.Source != "" && (strings.TrimSpace(r.Source) == "" || utf8.RuneCountInString(r.Source) > MaxRetentionSource) {
			v.err(rp+".source", "must be more than white space and at most %d characters", MaxRetentionSource)
		}
	}
	return v.out
}
