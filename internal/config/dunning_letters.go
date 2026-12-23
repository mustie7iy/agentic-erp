package config

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/mustie7iy/agentic-erp/internal/platform/plaintext"
)

// DunningLetter is the text a company's dunning notices of one level are
// written in, in one language (V071; ADR-0065 As built V071): a subject
// and a plain-text body, each holding placeholders, {customer_name} and
// the like (LetterPlaceholders), which a notice's own values replace.
// Neither may hold a control character but the body's line feeds and
// tabs: the subject becomes a mail header line, where a line break would
// start another header. A company with no letter for a level and
// language writes with the product's shipped one (collections).
type DunningLetter struct {
	Level    int    `yaml:"level" json:"level"`
	Language string `yaml:"language" json:"language"`
	Subject  string `yaml:"subject" json:"subject"`
	Body     string `yaml:"body" json:"body"`
}

// The bounds of a letter's texts, in characters.
const (
	MaxLetterSubjectLength = 200
	MaxLetterBodyLength    = 8000
)

// LetterItems is the placeholder the notice's overdue items are written
// in, one line each: a body's alone, since it spans lines.
const LetterItems = "items"

// LetterPlaceholders are the names a letter's {placeholder} may take,
// each replaced by the notice's own value: the customer's name and
// number, the company's name, the run's key date, the notice's level,
// its overdue amount, charge, interest and total, and its items.
var LetterPlaceholders = []string{"customer_name", "customer_number", "company_name", "key_date", "level",
	"overdue_amount", "charge_amount", "interest_amount", "total_amount", LetterItems}

// LetterPart is a piece of a letter's text: Text as written, or the
// value of Placeholder when it names one.
type LetterPart struct {
	Text        string
	Placeholder string
}

// errUnclosed and errUnknown are why ParseLetter refuses a text.
var (
	errUnclosed = errors.New("a { opens a placeholder that no } closes")
	errUnknown  = errors.New("unknown placeholder")
)

// ParseLetter splits a letter's text into its literal pieces and its
// placeholders, in order. A { always opens a placeholder: one naming no
// placeholder of LetterPlaceholders, or never closed, refuses the text,
// so a letter that validated renders whole and a typing mistake is not
// sent to a customer as written.
func ParseLetter(text string) ([]LetterPart, error) {
	var parts []LetterPart
	for text != "" {
		open := strings.IndexByte(text, '{')
		if open < 0 {
			return append(parts, LetterPart{Text: text}), nil
		}
		if open > 0 {
			parts = append(parts, LetterPart{Text: text[:open]})
		}
		name, rest, ok := strings.Cut(text[open+1:], "}")
		switch {
		case !ok:
			return nil, errUnclosed
		case !slices.Contains(LetterPlaceholders, name):
			return nil, fmt.Errorf("%w {%s}", errUnknown, name)
		}
		parts = append(parts, LetterPart{Placeholder: name})
		text = rest
	}
	return parts, nil
}

// letterLanguageRe is a letter's language as a business partner's is
// kept: two lower-case letters (ISO 639-1).
var letterLanguageRe = regexp.MustCompile(`^[a-z]{2}$`)

// dunningLetters checks a company's dunning letters: each for one of the
// company's levels, in a language of two lower-case letters, once per
// level and language, with a subject and a body within their bounds,
// neither white space alone, without control characters but the body's
// line feeds and tabs, and with known placeholders only, the items in
// the body alone.
func (v *validator) dunningLetters(p string, d Dunning) {
	seen := map[string]bool{}
	for _, l := range d.Letters {
		key := fmt.Sprintf("%d/%s", l.Level, l.Language)
		lp := p + ".letters[" + key + "]"
		if l.Level < 1 || l.Level > len(d.Levels) {
			v.err(lp+".level", "a letter is for one of the company's %d dunning levels", len(d.Levels))
		}
		if !letterLanguageRe.MatchString(l.Language) || seen[key] {
			v.err(lp+".language", "a language of two lower-case letters (ISO 639-1), one letter per level and language")
		}
		seen[key] = true
		v.letterText(lp+".subject", l.Subject, MaxLetterSubjectLength, "")
		v.letterText(lp+".body", l.Body, MaxLetterBodyLength, "\n\t")
	}
}

// letterText checks one of a letter's texts: 1 to limit characters, not
// white space alone, no control character outside allowed, and
// placeholders ParseLetter knows, {items} only where line feeds are.
func (v *validator) letterText(p, text string, limit int, allowed string) {
	if n := len([]rune(text)); n > limit || strings.TrimSpace(text) == "" {
		v.err(p, "a text of 1 to %d characters, not white space alone", limit)
		return
	}
	if strings.ContainsFunc(text, func(r rune) bool { return plaintext.Unsafe(r) && !strings.ContainsRune(allowed, r) }) {
		v.err(p, "no control characters, line or paragraph separators or bidirectional controls (a line feed or a tab only in a body)")
		return
	}
	parts, err := ParseLetter(text)
	if err != nil {
		v.err(p, "%v: the placeholders are {%s}", err, strings.Join(LetterPlaceholders, "}, {"))
		return
	}
	if !strings.ContainsRune(allowed, '\n') && slices.Contains(parts, LetterPart{Placeholder: LetterItems}) {
		v.err(p, "{%s} spans lines: it is the body's alone", LetterItems)
	}
}

// Letter is the company's letter for a level in a language, and whether
// it has one: the one written in that language, else the first of the
// level in the order configured, so a customer whose language the company
// writes no letter in is written to in one it does.
func (d Dunning) Letter(level int, language string) (DunningLetter, bool) {
	var first *DunningLetter
	for i, l := range d.Letters {
		switch {
		case l.Level != level:
		case l.Language == language:
			return l, true
		case first == nil:
			first = &d.Letters[i]
		}
	}
	if first == nil {
		return DunningLetter{}, false
	}
	return *first, true
}
