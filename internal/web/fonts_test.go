package web

import (
	"bytes"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// fontFace is one @font-face rule of a stylesheet.
var fontFace = regexp.MustCompile(`@font-face\s*\{([^}]*)\}`)

// declaration is the value of one property of a rule's body.
func declaration(body, property string) string {
	m := regexp.MustCompile(`(?:^|;)\s*` + property + `:\s*([^;]*)`).FindStringSubmatch(body)
	if m == nil {
		return ""
	}
	return strings.TrimSpace(m[1])
}

// TestFontsServed: the tokens' stylesheet a page links begins with IBM
// Plex's faces (ADR-0085, PO 2026-12-22), each a family of the design
// system's stacks at a weight its stylesheets use, shown at once in the
// system's font until loaded (swap), and naming one font of this origin,
// which is served as WOFF2 and cached for a year as every static file is.
// Every embedded font is named by a face, and Sans and Mono are subsets
// fetched by unicode-range, Arabic only for Arabic text.
func TestFontsServed(t *testing.T) {
	s, _ := testServer(t)
	h := s.Handler()
	css := get(t, h, s.Assets.Tokens, "").Body.String()
	faces := fontFace.FindAllStringSubmatch(css, -1)
	if len(faces) != 14 {
		t.Fatalf("font faces: got %d, want 14", len(faces))
	}
	if first := strings.Index(css, "@font-face"); first < 0 || strings.Index(css, ":root") < first {
		t.Errorf("tokens' stylesheet: want the font faces before the tokens")
	}
	named := map[string]bool{}
	for _, face := range faces {
		body := face[1]
		family, weight := declaration(body, "font-family"), declaration(body, "font-weight")
		t.Run(family+" "+weight+" "+strings.SplitN(declaration(body, "unicode-range"), ",", 2)[0], func(t *testing.T) {
			checkFace(t, body, family, weight)
			u := regexp.MustCompile(`^url\("([^"]+)"\) format\("woff2"\)$`).FindStringSubmatch(declaration(body, "src"))
			if u == nil {
				t.Fatalf("src: got %q, want one url of this origin, as WOFF2", declaration(body, "src"))
			}
			named[checkFontFile(t, h, u[1])] = true
		})
	}
	embedded, err := fs.Glob(static, "static/fonts/*.woff2")
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range embedded {
		if !named[path.Base(p)] {
			t.Errorf("%s: embedded, and no face names it", p)
		}
	}
}

// checkFace checks one face's family, weight, style, display and range.
func checkFace(t *testing.T, body, family, weight string) {
	t.Helper()
	if !slices.Contains([]string{`"IBM Plex Sans"`, `"IBM Plex Sans Arabic"`, `"IBM Plex Mono"`}, family) {
		t.Errorf("font-family: got %s, want a family of the design system's stacks", family)
	}
	if weight != "400" && weight != "600" {
		t.Errorf("font-weight: got %s, want 400 or 600, the weights the stylesheets use", weight)
	}
	if got := declaration(body, "font-style"); got != "normal" {
		t.Errorf("font-style: got %q, want normal", got)
	}
	if got := declaration(body, "font-display"); got != "swap" {
		t.Errorf("font-display: got %q, want swap", got)
	}
	ranges := declaration(body, "unicode-range")
	if ranges == "" {
		t.Errorf("unicode-range: got none, want the face's subset")
	}
	if want := "U+0600-06FF, U+0750-077F, U+0870-08FF, U+FB50-FDFF, U+FE70-FEFF"; family == `"IBM Plex Sans Arabic"` && ranges != want {
		t.Errorf("unicode-range of Arabic: got %q, want the Arabic blocks alone, %q", ranges, want)
	}
}

// checkFontFile fetches the font at p and checks it is served as an
// embedded WOFF2 file, with a static file's headers; it returns the
// embedded file's name.
func checkFontFile(t *testing.T, h http.Handler, p string) string {
	t.Helper()
	rec := get(t, h, p, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("%s: got %d, want 200", p, rec.Code)
	}
	for name, want := range map[string]string{"Content-Type": "font/woff2", "Cache-Control": "public, max-age=31536000, immutable",
		"X-Content-Type-Options": "nosniff", "Cross-Origin-Resource-Policy": "same-origin"} {
		if got := rec.Header().Get(name); got != want {
			t.Errorf("%s: %s: got %q, want %q", p, name, got, want)
		}
	}
	m := regexp.MustCompile(`^/static/fonts/([A-Za-z0-9-]+)\.[0-9a-f]{12}\.woff2$`).FindStringSubmatch(p)
	if m == nil {
		t.Fatalf("path: got %q, want /static/fonts/<name>.<hash>.woff2", p)
	}
	embedded, err := fs.ReadFile(static, "static/fonts/"+m[1]+".woff2")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(rec.Body.Bytes(), embedded) {
		t.Errorf("%s: got %d bytes, want the embedded %s.woff2 (%d bytes)", p, rec.Body.Len(), m[1], len(embedded))
	}
	return m[1] + ".woff2"
}

// TestFontFacesRefused: a face that names anything but a font beside it
// is refused at start-up, so no face can point at another origin or at
// nothing.
func TestFontFacesRefused(t *testing.T) {
	paths := map[string]string{"fonts/a.woff2": "/static/fonts/a.0.woff2", "css/b.css": "/static/css/b.0.css"}
	for name, css := range map[string]string{
		"another origin":  `src: url("https://fonts.example/a.woff2")`,
		"another folder":  `src: url("../css/b.css")`,
		"not a font":      `src: url(b.css)`,
		"not embedded":    `src: url('c.woff2')`,
		"protocol-less":   `src: url(//fonts.example/a.woff2)`,
		"no name":         `src: url()`,
		"one of two gone": `src: url("a.woff2"), url("c.woff2")`,
		"upper case":      `src: URL("https://fonts.example/a.woff2")`,
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := fontFaces([]byte(css), paths); err == nil || !strings.Contains(err.Error(), "no embedded font") {
				t.Errorf("got %v, want no embedded font", err)
			}
		})
	}
	got, err := fontFaces([]byte(`src: url( 'a.woff2' ), url(a.woff2)`), paths)
	if err != nil {
		t.Fatal(err)
	}
	if want := "src: url(\"/static/fonts/a.0.woff2\"), url(\"/static/fonts/a.0.woff2\")\n"; string(got) != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// fontHosts are addresses of the font services a stylesheet or a page
// might load a font from instead of this origin.
var fontHosts = []string{"fonts.googleapis", "fonts.gstatic", "typekit", "use.fontawesome", "fonts.bunny", "rsms.me", "cdn.", "unpkg", "jsdelivr"}

// TestNoFontHost: neither the stylesheets and script the workspace serves
// nor any page template or component names a font service (ADR-0085, PO
// 2026-12-22): the fonts are this origin's.
func TestNoFontHost(t *testing.T) {
	var checked int
	check := func(name string, body []byte) {
		checked++
		for _, host := range fontHosts {
			if bytes.Contains(bytes.ToLower(body), []byte(host)) {
				t.Errorf("%s: names %q", name, host)
			}
		}
	}
	err := fs.WalkDir(static, "static", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || path.Ext(p) == ".woff2" {
			return err
		}
		body, err := fs.ReadFile(static, p)
		check(p, body)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	err = filepath.WalkDir("ui", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !slices.Contains([]string{".templ", ".go"}, filepath.Ext(p)) || strings.HasSuffix(p, "_test.go") {
			return err
		}
		body, err := os.ReadFile(p)
		check(p, body)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if checked < 50 {
		t.Fatalf("checked %d files: the check judged nothing", checked)
	}
}

// TestFontLicence: the fonts' licence, the SIL Open Font License 1.1 with
// IBM's copyright and reserved font name, is beside them.
func TestFontLicence(t *testing.T) {
	b, err := os.ReadFile("static/fonts/IBM-Plex.LICENSE")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`Copyright © 2017 IBM Corp. with Reserved Font Name "Plex"`, "SIL OPEN FONT LICENSE Version 1.1"} {
		if !strings.Contains(string(b), want) {
			t.Errorf("IBM-Plex.LICENSE: no %q", want)
		}
	}
}
