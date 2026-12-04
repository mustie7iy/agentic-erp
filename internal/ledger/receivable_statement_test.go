package ledger_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/ledger"
)

// history reads the customer's lines posted by the date, in a request.
func history(t *testing.T, e env, customer uuid.UUID, to string) []ledger.ReceivableLine {
	t.Helper()
	var lines []ledger.ReceivableLine
	if err := apitest.InRequest(t, e.ten, e.ten.Human, func(ctx context.Context) (err error) {
		lines, err = ledger.OpenItems{}.ReceivableHistory(ctx, e.de, customer, date(to))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return lines
}

// TestReceivableHistory (T75p): a customer's lines posted by a date come
// by posting date with their document type, the day each was closed and
// the clearing that holds it, whether that day is after the date or not;
// a reversal dated before its original is left out with the original;
// and on every day the lines OpenOn keeps are the items ReceivableOn
// returns. North: an invoice of 1000 (1 March) cleared against a credit
// of 1000 (2 March) on 10 March by a clearing entry; a debit of 500 (3
// March) reversed on 12 March; a debit of 700 (20 March) reversed with a
// date of 15 March. The receivables context tests the account statement
// built on them.
func TestReceivableHistory(t *testing.T) {
	e := setup(t)
	if err := apply(t, e, withReceivables(t)); err != nil {
		t.Fatal(err)
	}
	north := e.newCustomer(t, "BP00000031", true)
	var invoice, credit, reversed, early ledger.Entry
	if err := apitest.Committed(t, e.ten, e.ten.Human, func(ctx context.Context) (err error) {
		post := func(to *ledger.Entry, in ledger.Posting) {
			if err == nil {
				*to, err = postings().Post(ctx, in)
			}
		}
		post(&invoice, customerPosting(t, e, north, 1000, "2026-03-01", nil))
		post(&credit, customerPosting(t, e, north, -1000, "2026-03-02", nil))
		post(&reversed, customerPosting(t, e, north, 500, "2026-03-03", nil))
		post(&early, customerPosting(t, e, north, 700, "2026-03-20", nil))
		for _, r := range []struct {
			id  uuid.UUID
			day string
		}{{reversed.ID, "2026-03-12"}, {early.ID, "2026-03-15"}} {
			if err == nil {
				on := date(r.day)
				_, err = postings().Reverse(ctx, r.id, &on, nil)
			}
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	e.Must(201, "POST", "/v1/clearings", clearing(e.de, "2026-03-10", ref{map[string]any{"fiscal_year": 2026, "id": invoice.ID.String()}, 1},
		ref{map[string]any{"fiscal_year": 2026, "id": credit.ID.String()}, 1}), "")
	for _, c := range []struct{ name, to, want string }{
		{"before anything closed: each line with the day it was closed later", "2026-03-05",
			"2026-03-01 SA 1000 closed 2026-03-10 cleared 2026-03-10; 2026-03-02 SA -1000 closed 2026-03-10 cleared 2026-03-10; " +
				"2026-03-03 SA 500 closed 2026-03-12 cleared 2026-03-12; "},
		{"the month: the clearing entry's lines and the reversal's, not the reversal dated before its original", "2026-03-31",
			"2026-03-01 SA 1000 closed 2026-03-10 cleared 2026-03-10; 2026-03-02 SA -1000 closed 2026-03-10 cleared 2026-03-10; " +
				"2026-03-03 SA 500 closed 2026-03-12 cleared 2026-03-12; 2026-03-10 AB -1000 closed 2026-03-10 cleared 2026-03-10; " +
				"2026-03-10 AB 1000 closed 2026-03-10 cleared 2026-03-10; 2026-03-12 SA -500 closed 2026-03-12 cleared 2026-03-12; "},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := shownHistory(history(t, e, north, c.to)); got != c.want {
				t.Errorf("lines: got %s, want %s", got, c.want)
			}
		})
	}
	lines := history(t, e, north, "2026-03-31")
	for day := date("2026-02-28"); !day.After(date("2026-03-31")); day = day.AddDate(0, 0, 1) {
		var open []ledger.ReceivableItem
		if err := apitest.InRequest(t, e.ten, e.ten.Human, func(ctx context.Context) (err error) {
			open, err = ledger.OpenItems{}.ReceivableOn(ctx, e.de, []uuid.UUID{north}, day)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		var kept []ledger.ItemRef
		for _, l := range lines {
			if l.OpenOn(day) {
				kept = append(kept, l.ItemRef)
			}
		}
		want := make([]ledger.ItemRef, len(open))
		for i, it := range open {
			want[i] = it.ItemRef
		}
		order := func(a, b ledger.ItemRef) int { return strings.Compare(fmt.Sprint(a), fmt.Sprint(b)) }
		if slices.SortFunc(kept, order); !slices.Equal(kept, slices.SortedFunc(slices.Values(want), order)) {
			t.Errorf("open on %s: got %v, want ReceivableOn's %v", day.Format(time.DateOnly), kept, want)
		}
	}
	if _, err := (ledger.OpenItems{}).ReceivableHistory(context.Background(), e.de, north, date("2026-03-31")); err == nil {
		t.Error("outside a unit of work: got nil error, want an error")
	}
	apitest.EveryFailure(t, e.ten, e.ten.Human, "customer lines", func(ctx context.Context) error {
		_, err := ledger.OpenItems{}.ReceivableHistory(ctx, e.de, north, date("2026-03-31"))
		return err
	})
}

// shownHistory is the lines as "posting date type amount closed <day>
// cleared <day>; …", a clearing's entry checked to be named.
func shownHistory(lines []ledger.ReceivableLine) string {
	var b strings.Builder
	for _, l := range lines {
		fmt.Fprintf(&b, "%s %s %d", l.PostingDate.Format(time.DateOnly), l.DocumentType, l.Amount)
		if l.ClosedOn != nil {
			fmt.Fprintf(&b, " closed %s", l.ClosedOn.Format(time.DateOnly))
		}
		if k := l.Clearing; k != nil {
			fmt.Fprintf(&b, " cleared %s", k.Date.Format(time.DateOnly))
			if k.EntryID == uuid.Nil || k.Number == "" || k.DocumentType == "" || k.EntryYear != 2026 {
				fmt.Fprintf(&b, " (clearing entry unnamed: %+v)", *k)
			}
		}
		b.WriteString("; ")
	}
	return b.String()
}
