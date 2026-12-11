package ds

import (
	"context"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// Amount is an amount of money as the API gives it (ADR-0005: a decimal
// string with the currency's minor-unit digits, never a float), written
// as the design system asks: every decimal, in the locale's digits and
// grouping (i18n.Locale.Decimal), a negative amount in parentheses, the
// ISO 4217 code after it and never a symbol. Large is the standalone
// figure of a page header or an approval.
type Amount struct {
	Value    string // the API's decimal string, "1284330.00", "-5"
	Currency string // ISO 4217; "": the column's header names it
	Large    bool
}

// Money is the amount with its currency code.
func Money(value, currency string) Amount { return Amount{Value: value, Currency: currency} }

// Number is the decimal string alone, for a column whose header names the
// currency or the unit.
func Number(value string) Amount { return Amount{Value: value} }

// Negative reports whether the amount is below zero.
func (a Amount) Negative() bool {
	return strings.HasPrefix(a.Value, "-") && strings.Trim(a.Value, "-0.") != ""
}

// Figure is the amount's number: grouped, with every decimal, in
// parentheses when negative; outside a request with a locale, the API's
// digits.
func (a Amount) Figure(ctx context.Context) string {
	out := strings.TrimPrefix(a.Value, "-")
	if l, ok := i18n.From(ctx); ok {
		out = l.Decimal(out)
	}
	if a.Negative() {
		return "(" + out + ")"
	}
	return out
}

// Render writes the amount, kept left to right in a right-to-left page
// and never translated: its digits and signs are the locale's already.
func (a Amount) Render(ctx context.Context, w io.Writer) error {
	large, neg, code := "", "", ""
	if a.Large {
		large = "erp-amount--lg"
	}
	if a.Negative() {
		neg = "erp-neg"
	}
	if a.Currency != "" {
		code = `<small>` + templ.EscapeString(a.Currency) + `</small>` // never translated either: the attribute is inherited
	}
	return write(w, `<bdi class="`+classes("erp-amount", large, neg)+`" translate="no">`+templ.EscapeString(a.Figure(ctx))+code+`</bdi>`)
}

// Date is a day, as ISO 8601 (the workspace's one date format until dates
// follow the locale, ADR-0052 T73l), in a time element that carries the
// instant, unless the instant is that day's midnight in UTC (a date the
// API gives as a date): the element's text is then its machine-readable
// value already (HTML's "valid date string"), and a table of a hundred
// rows with three dates each is 3 KB lighter without the attribute.
func Date(t time.Time) templ.Component {
	return timeOf(t, time.DateOnly)
}

// DateTime is an instant to the minute, in the zone t carries (the
// company's, which the screen applies).
func DateTime(t time.Time) templ.Component {
	return timeOf(t, "2006-01-02 15:04")
}

// timeOf is a time element in the layout; the zero time is the dash.
func timeOf(t time.Time, layout string) templ.Component {
	if t.IsZero() {
		return Dash
	}
	text, instant := t.Format(layout), ` datetime="`+t.Format(time.RFC3339)+`"`
	if layout == time.DateOnly && t.Equal(time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)) {
		instant = ""
	}
	return templ.ComponentFunc(func(_ context.Context, w io.Writer) error {
		return write(w, `<time translate="no"`+instant+`>`+text+`</time>`)
	})
}

// Compact is a whole number in the short form of stat tiles and chart
// labels ("84.3K", "1.2M", "950"), truncated to one decimal with integer
// arithmetic; the exact value belongs beside it (a title, a table).
func Compact(n int64) string {
	sign, abs := "", uint64(n) //nolint:gosec // G115: a negative n is negated below, as an unsigned number
	if n < 0 {
		sign, abs = "−", -abs // two's complement: right for the smallest int64 too
	}
	for _, unit := range []struct {
		size   uint64
		suffix string
	}{{1_000_000_000, "B"}, {1_000_000, "M"}, {1_000, "K"}} {
		if abs >= unit.size {
			whole, tenth := abs/unit.size, abs%unit.size*10/unit.size
			if tenth == 0 {
				return sign + strconv.FormatUint(whole, 10) + unit.suffix
			}
			return sign + strconv.FormatUint(whole, 10) + "." + strconv.FormatUint(tenth, 10) + unit.suffix
		}
	}
	return sign + strconv.FormatUint(abs, 10)
}

// Code is a code, number or identifier (a document number, an account, an
// IBAN): monospaced, never translated, never truncated, kept left to right.
func Code(value string) templ.Component {
	return templ.ComponentFunc(func(_ context.Context, w io.Writer) error {
		return write(w, `<bdi class="erp-code" translate="no">`+templ.EscapeString(value)+`</bdi>`)
	})
}
