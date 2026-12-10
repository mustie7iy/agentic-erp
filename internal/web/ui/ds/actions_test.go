package ds

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/a-h/templ"
	templruntime "github.com/a-h/templ/runtime"
)

// TestActionParts renders the templates of the actions' components each
// alone, as TestComponentsRender does the others': into a writer that
// refuses its first, second, … write until one succeeds, and with a
// cancelled context, which a template refuses before writing.
func TestActionParts(t *testing.T) {
	ctx := locale(t)
	size := templruntime.DefaultBufferSize
	templruntime.DefaultBufferSize = 1
	t.Cleanup(func() { templruntime.DefaultBufferSize = size })
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	for name, c := range map[string]templ.Component{
		"action form":  ActionForm{Action: "/x", Title: Raw("Reject"), Help: Raw("why"), Fields: []Field{{ID: "r", Label: Raw("Reason")}}, Submit: Button{Label: Raw("Reject")}},
		"action title": actionTitle(Raw("Reject")), "live": Live{Get: "/x", Body: Raw("b")}, "live status": liveStatus(Raw("b")),
	} {
		t.Run(name, func(t *testing.T) {
			var out bytes.Buffer
			if err := c.Render(cancelled, &out); !errors.Is(err, context.Canceled) {
				t.Errorf("cancelled: got %v, want context.Canceled", err)
			}
			if err := c.Render(templ.WithChildren(ctx, nil), &out); err != nil {
				t.Errorf("render with nil children: %v", err)
			}
			for n := 0; n < 4000; n++ {
				var b templruntime.Buffer
				b.Reset(&failAfter{n: n})
				err := c.Render(ctx, &b)
				if err == nil {
					err = b.Flush()
				}
				if err == nil {
					return
				}
				if !errors.Is(err, errWrite) {
					t.Fatalf("write %d: got %v, want the write's error", n, err)
				}
			}
			t.Fatal("no render succeeded within 4000 writes")
		})
	}
}

// TestData: another party's text is escaped, keeps htmx out and is never
// translated; an empty one is the dash.
func TestData(t *testing.T) {
	ctx := locale(t)
	got := html(t, ctx, Data(`<a hx-get="/x">Pay now</a>`))
	if strings.Contains(got, "<a") || !strings.HasPrefix(got, `<bdi class="erp-data" translate="no" hx-disable>`) {
		t.Errorf("data: got %q, want it escaped inside hx-disable", got)
	}
	if got := html(t, ctx, Data("")); got != `<bdi class="erp-data" translate="no" hx-disable>–</bdi>` {
		t.Errorf("empty data: got %q, want the dash", got)
	}
	if got := html(t, ctx, Inert(Code("PO-1"))); !strings.HasPrefix(got, `<div class="erp-inert" hx-disable>`) || !strings.HasSuffix(got, `</div>`) {
		t.Errorf("inert: got %q, want the block inside hx-disable", got)
	}
	if got := html(t, ctx, Count(int32(12840))); got != `<bdi translate="no">12,840</bdi>` {
		t.Errorf("count: got %q, want it grouped and not translated", got)
	}
	if got := html(t, context.Background(), Count(-5)); got != `<bdi translate="no">-5</bdi>` {
		t.Errorf("count without a locale: got %q, want plain digits", got)
	}
	for n := range 3 {
		if err := Inert(Code("PO-1")).Render(ctx, &failAfter{n: n}); !errors.Is(err, errWrite) {
			t.Errorf("inert into a writer refusing write %d: got %v, want the write's error", n, err)
		}
	}
	who := html(t, ctx, Timeline{{Who: Raw("Avery"), What: Raw("approved"), Quote: Raw("fine")}})
	for _, want := range []string{`<b translate="no" hx-disable>Avery</b>`, `<blockquote translate="no" hx-disable>fine</blockquote>`} {
		if !strings.Contains(who, want) {
			t.Errorf("timeline: got %q, want %q in it", who, want)
		}
	}
}

// TestActionForm: the form posts the CSRF token first, then its hidden
// fields in their order, and its button always submits.
func TestActionForm(t *testing.T) {
	f := ActionForm{Action: "/x/approve", CSRF: "token", Hidden: []Hidden{{Name: "if_match", Value: `"1"`}, {Name: "idempotency_key", Value: "k"}},
		Submit: Button{Label: Raw("Approve"), Href: "/elsewhere"}}
	got := html(t, locale(t), f)
	token, match, key := strings.Index(got, `name="csrf_token"`), strings.Index(got, `name="if_match"`), strings.Index(got, `name="idempotency_key"`)
	if token < 0 || match < token || key < match {
		t.Errorf("hidden fields: got %q, want the token, the version and the key in that order", got)
	}
	for _, want := range []string{`method="post"`, `action="/x/approve"`, `type="submit"`, `value="&#34;1&#34;"`} {
		if !strings.Contains(got, want) {
			t.Errorf("form: got %q, want %q in it", got, want)
		}
	}
	if strings.Contains(got, "/elsewhere") {
		t.Errorf("form: got %q, want a button, not a link", got)
	}
}

// TestFile: a file field is a file input without a value, whatever the
// field held, with the kinds of file it offers.
func TestFile(t *testing.T) {
	ctx := locale(t)
	got := html(t, ctx, File(Field{Kind: AmountField, ID: "f", Name: "file", Label: Raw("Document"), Value: "x", Unit: "AED", Attrs: templ.Attributes{"data-x": "1"}}, ".pdf"))
	for _, want := range []string{`type="file"`, `accept=".pdf"`, `name="file"`, `value=""`, `data-x="1"`} {
		if !strings.Contains(got, want) {
			t.Errorf("file: got %q, want %q in it", got, want)
		}
	}
	if got := html(t, ctx, File(Field{ID: "f", Label: Raw("Document")}, "")); strings.Contains(got, "accept") {
		t.Errorf("any file: got %q, want no accept", got)
	}
}

// TestLive: a live part asks for itself when the page has loaded or every
// few seconds and is replaced whole; one without an address asks nothing.
func TestLive(t *testing.T) {
	ctx := locale(t)
	for name, tc := range map[string]struct {
		live Live
		want []string
		not  string
	}{
		"poll":   {Live{Get: "/x?part=status", Every: 2, Status: true, Body: Raw("running")}, []string{`role="status"`, `hx-get="/x?part=status"`, `hx-trigger="every 2s"`, `hx-swap="outerHTML"`}, ""},
		"load":   {Live{Get: "/x", Body: Raw("link")}, []string{`hx-trigger="load"`}, "role="},
		"ended":  {Live{Status: true, Body: Raw("failed")}, []string{`role="status"`, "failed"}, "hx-get"},
		"script": {Live{Get: "javascript:alert(1)"}, []string{"hx-get"}, "javascript:"},
	} {
		t.Run(name, func(t *testing.T) {
			got := html(t, ctx, tc.live)
			for _, want := range tc.want {
				if !strings.Contains(got, want) {
					t.Errorf("got %q, want %q in it", got, want)
				}
			}
			if tc.not != "" && strings.Contains(got, tc.not) {
				t.Errorf("got %q, want no %q", got, tc.not)
			}
		})
	}
}

// TestTableRegion: a table's frame scrolls sideways where the table is
// wider than its place, so it is a region named as the table is and
// reached with the keyboard; a table without a name has no such frame.
func TestTableRegion(t *testing.T) {
	ctx := locale(t)
	named := html(t, ctx, Table{Caption: Raw("Runs"), Columns: []Column{{Label: Raw("Day")}}})
	if want := `<div aria-label="Runs" class="erp-table-wrap" role="region" tabindex="0">`; !strings.HasPrefix(named, want) {
		t.Errorf("named: got %q, want it to start with %q", named, want)
	}
	plain := html(t, ctx, Table{Columns: []Column{{Label: Raw("Day")}}})
	if want := `<div class="erp-table-wrap">`; !strings.HasPrefix(plain, want) {
		t.Errorf("plain: got %q, want it to start with %q", plain, want)
	}
}
