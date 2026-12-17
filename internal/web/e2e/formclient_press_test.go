package e2e

import (
	"net/url"
	"strings"
	"testing"

	"golang.org/x/net/html"
)

// TestFormPress: a button pressed sends its own name and value with the
// form, to its formaction in its formenctype when it names them, and a
// form found by the path it is posted to is never a filter that gets the
// same path.
func TestFormPress(t *testing.T) {
	page := `<form method="get" action="/entries"><input name="q" value="x"></form>
<form id="f" method="post" action="/entries"><input name="a" value="1">
<button type="submit" id="park" name="op" value="send">Park</button>
<button id="file" formaction="/entries/file" formenctype="multipart/form-data" formmethod="post">File</button></form>`
	doc, err := html.Parse(strings.NewReader(page))
	if err != nil {
		t.Fatal(err)
	}
	r := reply{status: 200, doc: doc, url: &url.URL{Path: "/entries"}}
	sent := func(f *form) string {
		var out []string
		for _, fl := range f.fields {
			if fl.sent {
				out = append(out, fl.name+"="+fl.value)
			}
		}
		return f.action + " " + f.enctype + " " + strings.Join(out, "&")
	}
	for _, c := range []struct{ name, key, press, want string }{
		{"by its id, no button pressed", "f", "", "/entries  a=1"},
		{"by its path, not the filter", "/entries", "", "/entries  a=1"},
		{"a button with a name", "f", "park", "/entries  a=1&op=send"},
		{"a button with its own action", "f", "file", "/entries/file multipart/form-data a=1"},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := formOf(t, r, c.key)
			if c.press != "" {
				f.press(t, c.press)
			}
			if got := sent(f); got != c.want {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
	t.Run("the pressed button cannot be typed into", func(t *testing.T) {
		f := formOf(t, r, "f")
		f.press(t, "park")
		if got := f.fields[len(f.fields)-1].kind(); got != "fixed" {
			t.Errorf("got %q, want fixed", got)
		}
	})
}
