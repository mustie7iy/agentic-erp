package config

import (
	"slices"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/platform/currency"
)

// withLetters is withDunning with company 1000's letters: level 1 in
// English and French, level 2 in English.
func withLetters(t *testing.T) *Config {
	t.Helper()
	c := withDunning(t)
	c.Company("1000").Dunning.Letters = []DunningLetter{
		{Level: 1, Language: "en", Subject: "Reminder {level} from {company_name}", Body: "Dear {customer_name},\n\n{items}\n\tTotal: {total_amount}"},
		{Level: 1, Language: "fr", Subject: "Rappel", Body: "Bonjour {customer_name}"},
		{Level: 2, Language: "en", Subject: "Second reminder", Body: "{overdue_amount} is overdue."},
	}
	return c
}

// TestDunningLettersValid: letters per level and language with known
// placeholders validate; each rule refuses the letter's own field.
func TestDunningLettersValid(t *testing.T) {
	if fs := Validate(withLetters(t), currency.Seeded()); HasErrors(fs) {
		t.Fatalf("three letters: got %v, want no errors", fs)
	}
	const letter = "companies[1000].dunning.letters"
	cases := []struct {
		name          string
		change        func(*DunningLetter)
		path, message string
	}{
		{"level 0", func(l *DunningLetter) { l.Level = 0 }, letter + "[0/en].level", "one of the company's 3 dunning levels"},
		{"a level the company has not", func(l *DunningLetter) { l.Level = 4 }, letter + "[4/en].level", "one of the company's 3 dunning levels"},
		{"a language in capitals", func(l *DunningLetter) { l.Language = "EN" }, letter + "[1/EN].language", "two lower-case letters"},
		{"a level and language twice", func(l *DunningLetter) { l.Language = "fr" }, letter + "[1/fr].language", "one letter per level and language"},
		{"no subject", func(l *DunningLetter) { l.Subject = "" }, letter + "[1/en].subject", "1 to 200 characters"},
		{"a subject of white space", func(l *DunningLetter) { l.Subject = " \t" }, letter + "[1/en].subject", "not white space alone"},
		{"a subject too long", func(l *DunningLetter) { l.Subject = strings.Repeat("é", 201) }, letter + "[1/en].subject", "1 to 200 characters"},
		{"a header in the subject", func(l *DunningLetter) { l.Subject = "Reminder\r\nBcc: x@example.com" }, letter + "[1/en].subject", "no control characters"},
		{"a tab in the subject", func(l *DunningLetter) { l.Subject = "Reminder\tnow" }, letter + "[1/en].subject", "no control characters"},
		{"an override in the subject", func(l *DunningLetter) { l.Subject = "Reminder \u202e1" }, letter + "[1/en].subject", "no control characters"},
		{"a line separator in the body", func(l *DunningLetter) { l.Body = "Dear\u2028Customer" }, letter + "[1/en].body", "no control characters"},
		{"a carriage return in the body", func(l *DunningLetter) { l.Body = "Dear\r\nCustomer" }, letter + "[1/en].body", "no control characters"},
		{"a body too long", func(l *DunningLetter) { l.Body = strings.Repeat("x", 8001) }, letter + "[1/en].body", "1 to 8000 characters"},
		{"an unknown placeholder", func(l *DunningLetter) { l.Body = "Dear {customer}" }, letter + "[1/en].body", "unknown placeholder {customer}: the placeholders are {customer_name}"},
		{"a brace never closed", func(l *DunningLetter) { l.Body = "Dear {customer_name" }, letter + "[1/en].body", "no } closes"},
		{"the items in the subject", func(l *DunningLetter) { l.Subject = "Items {items}" }, letter + "[1/en].subject", "{items} spans lines"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := withLetters(t)
			tc.change(&c.Company("1000").Dunning.Letters[0])
			fs := Validate(c, currency.Seeded())
			if !slices.ContainsFunc(fs, func(f Finding) bool {
				return f.Severity == SevError && f.Path == tc.path && strings.Contains(f.Message, tc.message)
			}) {
				t.Errorf("findings: got %v, want an error at %s saying %q", fs, tc.path, tc.message)
			}
		})
	}
}

// TestParseLetter: a text splits into its literal pieces and its
// placeholders in order; a closing brace alone is text.
func TestParseLetter(t *testing.T) {
	parts, err := ParseLetter("Dear {customer_name}, {level}} due{items}")
	if err != nil {
		t.Fatalf("parse: got %v, want no error", err)
	}
	want := []LetterPart{{Text: "Dear "}, {Placeholder: "customer_name"}, {Text: ", "}, {Placeholder: "level"}, {Text: "} due"}, {Placeholder: "items"}}
	if !slices.Equal(parts, want) {
		t.Errorf("parts: got %v, want %v", parts, want)
	}
	if parts, err := ParseLetter(""); err != nil || len(parts) != 0 {
		t.Errorf("an empty text: got %v, %v, want no parts", parts, err)
	}
}

// TestDunningLetterChosen: a level's letter in the customer's language,
// else the level's first as configured, else none.
func TestDunningLetterChosen(t *testing.T) {
	d := withLetters(t).Company("1000").Dunning
	cases := []struct {
		name        string
		level       int
		language    string
		wantSubject string
		wantOK      bool
	}{
		{"in the language", 1, "fr", "Rappel", true},
		{"the level's first for another language", 1, "de", "Reminder {level} from {company_name}", true},
		{"the only letter of a level", 2, "fr", "Second reminder", true},
		{"a level without letters", 3, "en", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			l, ok := d.Letter(tc.level, tc.language)
			if ok != tc.wantOK || l.Subject != tc.wantSubject {
				t.Errorf("letter: got %q, %v, want %q, %v", l.Subject, ok, tc.wantSubject, tc.wantOK)
			}
		})
	}
}

// TestDunningLettersTier: letters post nothing, so a letter added or
// changed is tier 2, operational, named by its level and language.
func TestDunningLettersTier(t *testing.T) {
	changed := withLetters(t)
	changed.Company("1000").Dunning.Letters[2].Body = "Overdue: {overdue_amount}."
	diffs, _ := Diff(withLetters(t), changed) // Diff never fails
	if len(diffs) != 1 || diffs[0].Path != "companies[1000].dunning.letters[2/en].body" || diffs[0].Tier != TierOperational {
		t.Errorf("changes: got %v, want the level 2 English body at tier %v", diffs, TierOperational)
	}
}
