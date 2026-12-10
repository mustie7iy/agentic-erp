package ds

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/a-h/templ"
	templruntime "github.com/a-h/templ/runtime"
)

// TestStatement: a statement is one table in a frame the keyboard
// reaches, named by its caption; a section's title heads its lines across
// every column, a line is headed by its own label, indented by its level,
// and a subtotal and a total are ruled off; one without sections draws
// nothing.
func TestStatement(t *testing.T) {
	ctx := locale(t)
	got := html(t, ctx, statementExhibit().View)
	for _, want := range []string{
		`<div aria-label="Consolidated balance sheet" class="erp-table-wrap" role="region" tabindex="0">`,
		`<table class="erp-table erp-statement">`,
		`<th scope="col" class="erp-num">Eliminations</th>`,
		`<tr class="erp-statement-head"><th colspan="4" scope="rowgroup">Assets</th></tr>`,
		`<th class="erp-statement-l1" scope="row">`,
		`<th class="erp-statement-l2" scope="row">of which loans</th>`,
		`<tr class="erp-statement--subtotal"><th scope="row">Total assets</th>`,
		`<tr class="erp-statement--total"><th scope="row">Profit for the year to date</th>`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("got %s, want %s in it", got, want)
		}
	}
	if n := strings.Count(got, "<tbody>"); n != 3 {
		t.Errorf("sections: got %d bodies, want 3", n)
	}
	if n := strings.Count(got, "erp-statement-head"); n != 2 {
		t.Errorf("headings: got %d, want 2 (the closing lines have none)", n)
	}
	if n := strings.Count(got, "<table"); n != 1 {
		t.Errorf("tables: got %d, want 1 (a statement without sections draws nothing)", n)
	}
	cancelledRefused(t, Statement{Sections: []StatementSection{{}}})
	// Rendered inside another component's children, which it does not draw.
	var out bytes.Buffer
	if err := statementExhibit().View.Render(templ.WithChildren(ctx, nil), &out); err != nil || out.String() != got {
		t.Errorf("with no children: got %v and %d bytes, want the same %d", err, out.Len(), len(got))
	}
}

// TestStatementWrites: every write of the statement's template that the
// writer refuses returns the write's error (the exhibit is rendered by
// this test alone until the gallery lists it).
func TestStatementWrites(t *testing.T) {
	ctx := locale(t)
	size := templruntime.DefaultBufferSize
	templruntime.DefaultBufferSize = 1 // every write reaches the failing writer at once
	t.Cleanup(func() { templruntime.DefaultBufferSize = size })
	c := statementExhibit().View
	for n := 0; ; n++ {
		if n > 40000 {
			t.Fatal("no render succeeded within 40000 writes")
		}
		var b templruntime.Buffer
		b.Reset(&failAfter{n: n})
		err := c.Render(ctx, &b)
		if err == nil {
			err = b.Flush()
		}
		if err == nil {
			break
		}
		if !errors.Is(err, errWrite) {
			t.Fatalf("write %d: got %v, want the write's error", n, err)
		}
	}
}
