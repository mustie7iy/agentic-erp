package collections

import (
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/config"
)

// TestLetterWrittenAroundValidation: a configured letter that does not
// parse (a configuration written around validation) is an error naming
// the text, never a letter sent with its placeholders as written.
func TestLetterWrittenAroundValidation(t *testing.T) {
	cases := map[string]config.DunningLetter{
		"subject": {Level: 1, Language: "en", Subject: "Reminder {nobody}", Body: "Dear {customer_name}"},
		"body":    {Level: 1, Language: "en", Subject: "Reminder", Body: "Dear {customer_name"},
	}
	for name, letter := range cases {
		t.Run(name, func(t *testing.T) {
			f := letterFrom{run: Run{Currency: "EUR", Exponent: 2}, dunning: config.Dunning{Letters: []config.DunningLetter{letter}}}
			_, err := f.write(Notice{Level: 1})
			if err == nil || !strings.Contains(err.Error(), "the "+name+" of the level 1 letter") {
				t.Errorf("error: got %v, want one naming the %s", err, name)
			}
		})
	}
}

// TestShippedLetterParses: the shipped text holds known placeholders
// only, so every company without letters writes with it.
func TestShippedLetterParses(t *testing.T) {
	for name, text := range map[string]string{"subject": shippedLetter.Subject, "body": shippedLetter.Body} {
		if _, err := config.ParseLetter(text); err != nil {
			t.Errorf("the shipped %s: got %v, want it to parse", name, err)
		}
	}
}

// TestLetterValuesKeptToTheirLine: a customer's name or an item's
// reference holding a line break or a bidirectional override is written
// on its own line, so it can forge neither a mail header in the subject
// nor an item line in the body.
func TestLetterValuesKeptToTheirLine(t *testing.T) {
	reference := "CI-1\n1800000099  X  2026-01-01  1  0.01 EUR"
	f := letterFrom{run: Run{Currency: "EUR", Exponent: 2}, company: "Acme\u2028GmbH", customer: "Northwind\r\nBcc: x@evil.example",
		dunning: config.Dunning{Letters: []config.DunningLetter{{Level: 1, Language: "en", Subject: "Reminder for {customer_name}",
			Body: "{company_name}\n{items}"}}}}
	l, err := f.write(Notice{Level: 1, Items: []Item{{DocumentNumber: "18\u202e00", Reference: &reference, Currency: "EUR", Exponent: 2}}})
	if err != nil {
		t.Fatal(err)
	}
	if want := "Reminder for Northwind  Bcc: x@evil.example"; l.Subject != want {
		t.Errorf("subject: got %q, want %q", l.Subject, want)
	}
	if lines := strings.Split(l.Body, "\n"); len(lines) != 2 || lines[0] != "Acme GmbH" || !strings.HasPrefix(lines[1], "18 00  CI-1 1800000099  X") {
		t.Errorf("body: got %q, want the company's line and one item line", l.Body)
	}
}
