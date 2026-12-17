package e2e

import (
	"bytes"
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/textproto"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/net/html"
)

// A person at the workspace without a browser: what a browser sends for a
// form without its scripts, the form's own fields as the page drew them
// and what the person typed, so a round trip fills in the form the page
// shows rather than a request the test made up. A round trip needs no
// Chromium, so the ledger's checks run on every runner the suite runs on.

// visitor is a person's cookies and the workspace's address.
type visitor struct {
	t   *testing.T
	s   stack
	hc  *http.Client
	lst reply // the last answer, said when a check fails
}

// reply is an answer, read and parsed.
type reply struct {
	status int
	header http.Header
	body   string
	url    *url.URL
	doc    *html.Node
}

func (r reply) location() string { return r.header.Get("Location") }

// endToEnd skips a round trip's test in -short runs, before it builds its
// stack, as browse skips the browser's.
func endToEnd(t *testing.T) {
	t.Helper()
	if testing.Short() {
		t.Skip("end-to-end: a form's round trip")
	}
}

// visiting is a person who signs in at s's provider, as the provider signs
// people in next (stack.signInAs).
func visiting(t *testing.T, s stack) *visitor {
	t.Helper()
	endToEnd(t)
	jar, _ := cookiejar.New(nil) // with no options it cannot fail
	// The workspace's test server has its own certificate, on loopback.
	tr := &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}} //nolint:gosec // the test server's own certificate, on loopback
	t.Cleanup(tr.CloseIdleConnections)
	v := &visitor{t: t, s: s, hc: &http.Client{Jar: jar, Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	r := v.follow(v.get("/login/" + loginCode + "?return=/"))
	if target := refreshTarget(r.doc); target != "" {
		r = v.follow(v.get(target))
	}
	if r.status != http.StatusOK || r.url.Path != "/" {
		t.Fatalf("sign-in: got %d at %s, want the home page", r.status, r.url)
	}
	return v
}

// in is the same person (their cookies) failing t, a subtest's own, when
// a request fails.
func (v *visitor) in(t *testing.T) *visitor {
	t.Helper()
	c := *v
	c.t = t
	return &c
}

// send sends a request to the workspace (a path) or elsewhere (a URL), as
// a browser of the workspace's own page does.
func (v *visitor) send(method, target, contentType string, body io.Reader) reply {
	v.t.Helper()
	u := target
	if strings.HasPrefix(target, "/") {
		u = v.s.url + target
	}
	req, err := http.NewRequestWithContext(context.Background(), method, u, body)
	if err != nil {
		v.t.Fatal(err)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if method == http.MethodPost && strings.HasPrefix(u, v.s.url) {
		req.Header.Set("Origin", v.s.url)
		req.Header.Set("Sec-Fetch-Site", "same-origin")
	}
	resp, err := v.hc.Do(req)
	if err != nil {
		v.t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }() // read in full below
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		v.t.Fatal(err)
	}
	doc, err := html.Parse(bytes.NewReader(data))
	if err != nil {
		v.t.Fatal(err)
	}
	v.lst = reply{status: resp.StatusCode, header: resp.Header, body: string(data), url: req.URL, doc: doc}
	return v.lst
}

func (v *visitor) get(target string) reply {
	v.t.Helper()
	return v.send(http.MethodGet, target, "", nil)
}

// follow follows r's redirects, at most ten.
func (v *visitor) follow(r reply) reply {
	v.t.Helper()
	for i := 0; i < 10 && r.status >= 300 && r.status < 400; i++ {
		next, err := r.url.Parse(r.location())
		if err != nil {
			v.t.Fatal(err)
		}
		r = v.get(next.String())
	}
	return r
}

// refreshTarget is where a continue page (a meta refresh) goes on to, ""
// for another page.
func refreshTarget(doc *html.Node) string {
	target := ""
	walkNodes(doc, func(n *html.Node) {
		if n.Data == "meta" && strings.EqualFold(attrValue(n, "http-equiv"), "refresh") {
			_, target, _ = strings.Cut(attrValue(n, "content"), "url=")
		}
	})
	return target
}

func walkNodes(n *html.Node, fn func(*html.Node)) {
	if n.Type == html.ElementNode {
		fn(n)
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		walkNodes(c, fn)
	}
}

func attrValue(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

func hasAttr(n *html.Node, key string) bool {
	return slices.ContainsFunc(n.Attr, func(a html.Attribute) bool { return a.Key == key })
}

// byID is the element of the id, nil for none.
func byID(doc *html.Node, id string) *html.Node {
	var found *html.Node
	walkNodes(doc, func(n *html.Node) {
		if found == nil && attrValue(n, "id") == id {
			found = n
		}
	})
	return found
}

// collapsed is an element's text, its spaces collapsed.
func collapsed(n *html.Node) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
			b.WriteByte(' ')
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return strings.Join(strings.Fields(b.String()), " ")
}

// form is a form as the page drew it: its action, method, encoding and
// fields, in order, and its element in the page's document (for the
// buttons a person presses, press).
type form struct {
	id, action, enctype string
	fields              []field
	page                *url.URL
	node, doc           *html.Node
}

// field is one of a form's fields: its name, value and whether a browser
// sends it (an unchecked box is not sent), and the element itself.
type field struct {
	name, value string
	sent        bool
	file        bool
	node        *html.Node
}

// kind is the field's control as a person meets it: checkbox, radio,
// select, file, fixed (hidden, read-only or the button pressed: nothing
// to type) or text.
func (fl field) kind() string {
	t := attrValue(fl.node, "type")
	switch {
	case fl.file:
		return "file"
	case t == "checkbox" || t == "radio":
		return t
	case fl.node.Data == "select":
		return "select"
	case t == "hidden" || hasAttr(fl.node, "readonly") || submits(fl.node):
		return "fixed"
	}
	return "text"
}

// options are a select's option values, as selected reads them.
func options(s *html.Node) []string {
	var out []string
	walkNodes(s, func(o *html.Node) {
		if o.Data == "option" && !hasAttr(o, "disabled") {
			v := attrValue(o, "value")
			if !hasAttr(o, "value") {
				v = collapsed(o)
			}
			out = append(out, v)
		}
	})
	return out
}

// formOf reads a form of r's page, or fails: the form of the id, or, for
// a key beginning "/", the one posted to that path (a form the page draws
// without an id; a filter sent with a get to the same page is not it).
func formOf(t *testing.T, r reply, key string) *form {
	t.Helper()
	var n *html.Node
	walkNodes(r.doc, func(e *html.Node) {
		if n == nil && e.Data == "form" && (attrValue(e, "id") == key || (strings.HasPrefix(key, "/") && actionPath(r.url, attrValue(e, "action")) == key &&
			strings.EqualFold(attrValue(e, "method"), http.MethodPost))) {
			n = e
		}
	})
	if n == nil {
		t.Fatalf("%s: no form %s (status %d): %s", r.url.Path, key, r.status, mainText(r))
	}
	if m := attrValue(n, "method"); !strings.EqualFold(m, http.MethodPost) {
		t.Fatalf("form %s: method %q, want post", key, m)
	}
	id := attrValue(n, "id")
	f := &form{id: key, action: attrValue(n, "action"), enctype: attrValue(n, "enctype"), page: r.url, node: n, doc: r.doc}
	walkNodes(r.doc, func(e *html.Node) {
		if owned(e, n, id) && attrValue(e, "name") != "" && !hasAttr(e, "disabled") {
			if fl, ok := fieldOf(e); ok {
				f.fields = append(f.fields, fl)
			}
		}
	})
	return f
}

// actionPath is the path a form's action leads to from the page at u.
func actionPath(u *url.URL, action string) string {
	a, err := u.Parse(action)
	if err != nil {
		return ""
	}
	return a.Path
}

// owned says whether e belongs to the form n of the id: by its form
// attribute when it has one, which overrides the form it is inside, and
// otherwise by being inside it.
func owned(e, n *html.Node, id string) bool {
	if hasAttr(e, "form") {
		return id != "" && attrValue(e, "form") == id
	}
	for p := e.Parent; p != nil; p = p.Parent {
		if p == n {
			return true
		}
	}
	return false
}

// fieldOf is the field e is, as a browser sends it; buttons are sent only
// when clicked (form.press).
func fieldOf(e *html.Node) (field, bool) {
	name := attrValue(e, "name")
	switch e.Data {
	case "textarea":
		return field{name: name, value: textOnly(e), sent: true, node: e}, true
	case "select":
		return field{name: name, value: selected(e), sent: true, node: e}, true
	case "input":
		switch attrValue(e, "type") {
		case "submit", "button", "image", "reset":
			return field{}, false
		case "checkbox", "radio":
			v := attrValue(e, "value")
			if v == "" {
				v = "on"
			}
			return field{name: name, value: v, sent: hasAttr(e, "checked"), node: e}, true
		case "file":
			return field{name: name, file: true, node: e}, true
		}
		return field{name: name, value: attrValue(e, "value"), sent: true, node: e}, true
	}
	return field{}, false
}

func textOnly(n *html.Node) string {
	var b strings.Builder
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.TextNode {
			b.WriteString(c.Data)
		}
	}
	// A textarea's first newline is the markup's, not the value's.
	return strings.TrimPrefix(b.String(), "\n")
}

// selected is a select's value: its selected option's, or the first's.
func selected(s *html.Node) string {
	first, chosen := "", ""
	have := false
	walkNodes(s, func(o *html.Node) {
		if o.Data != "option" || hasAttr(o, "disabled") {
			return
		}
		v := attrValue(o, "value")
		if !hasAttr(o, "value") {
			v = collapsed(o)
		}
		if !have {
			first, have = v, true
		}
		if hasAttr(o, "selected") && chosen == "" {
			chosen = v
		}
	})
	if chosen != "" {
		return chosen
	}
	return first
}

// set does what a person does to the field of the name, which the form
// must draw: types value into a text field or a text area (the first of
// the name, or the n-th for "name#n", a line's field repeated on every
// line), chooses an option the select draws, checks the box of the value
// (others of the name as they are) or the radio of the value (its others
// unchecked); "!name" unchecks the box of the value. A hidden or
// read-only field cannot be typed into, nor a value a select does not
// offer chosen.
func (f *form) set(t *testing.T, name, value string) {
	t.Helper()
	uncheck := strings.HasPrefix(name, "!")
	name, nth := occurrence(t, strings.TrimPrefix(name, "!"))
	seen := 0
	for i := range f.fields {
		fl := &f.fields[i]
		if fl.name != name || fl.file {
			continue
		}
		if fl.kind() == "checkbox" || fl.kind() == "radio" {
			if fl.value == value {
				if uncheck && fl.kind() == "radio" {
					t.Fatalf("form %s: radio %q=%q cannot be unchecked, only another chosen", f.id, name, value)
				}
				f.choose(i, !uncheck)
				return
			}
			continue
		}
		if seen++; seen != nth {
			continue
		}
		if uncheck {
			t.Fatalf("form %s: %q is no box to uncheck", f.id, name)
		}
		switch fl.kind() {
		case "fixed":
			t.Fatalf("form %s: field %q is hidden or read-only; a person cannot type %q into it", f.id, name, value)
		case "select":
			if !slices.Contains(options(fl.node), value) {
				t.Fatalf("form %s: select %q offers %q, not %q", f.id, name, options(fl.node), value)
			}
		}
		fl.value = value
		return
	}
	t.Fatalf("form %s: no field %q (number %d) for %q", f.id, name, nth, value)
}

// choose checks or unchecks the box or radio at i; a radio checked
// unchecks the others of its name.
func (f *form) choose(i int, on bool) {
	fl := &f.fields[i]
	if on && fl.kind() == "radio" {
		for j := range f.fields {
			if f.fields[j].name == fl.name && f.fields[j].kind() == "radio" {
				f.fields[j].sent = false
			}
		}
	}
	fl.sent = on
}

// occurrence splits "name#n" into the name and n, 1 for a plain name.
func occurrence(t *testing.T, name string) (string, int) {
	t.Helper()
	base, n, ok := strings.Cut(name, "#")
	if !ok {
		return name, 1
	}
	i, err := strconv.Atoi(n)
	if err != nil || i < 1 {
		t.Fatalf("field %q: want name#n, n from 1", name)
	}
	return base, i
}

// holds says whether the form holds value in the field of the name
// ("name#n" for the n-th, "!name" for a box of the value left unchecked),
// as a browser would send it: a box or radio of the value checked, else
// the field's value.
func (f *form) holds(t *testing.T, name, value string) bool {
	t.Helper()
	unchecked := strings.HasPrefix(name, "!")
	name, nth := occurrence(t, strings.TrimPrefix(name, "!"))
	seen := 0
	for _, fl := range f.fields {
		if fl.name != name || fl.file {
			continue
		}
		if fl.kind() == "checkbox" || fl.kind() == "radio" {
			if fl.value == value {
				return fl.sent != unchecked
			}
			continue
		}
		if seen++; seen == nth {
			return fl.value == value
		}
	}
	return false
}

// press is the person clicking the form's submit button of the id, which
// the form must draw: a browser sends the button's own name and value
// with the form, to the button's formaction in its formenctype when it
// names them. A field the button adds cannot be typed into.
func (f *form) press(t *testing.T, id string) {
	t.Helper()
	b := byID(f.doc, id)
	if b == nil || !owned(b, f.node, attrValue(f.node, "id")) || hasAttr(b, "disabled") || !submits(b) {
		t.Fatalf("form %s: no submit button %q to press", f.id, id)
	}
	if m := attrValue(b, "formmethod"); m != "" && !strings.EqualFold(m, http.MethodPost) {
		t.Fatalf("form %s: button %q sends with %q, want post", f.id, id, m)
	}
	if hasAttr(b, "formaction") {
		f.action = attrValue(b, "formaction")
	}
	if hasAttr(b, "formenctype") {
		f.enctype = attrValue(b, "formenctype")
	}
	if name := attrValue(b, "name"); name != "" {
		f.fields = append(f.fields, field{name: name, value: attrValue(b, "value"), sent: true, node: b})
	}
}

// submits says whether e is a button that sends its form with its name
// and value: a button of type submit (a button's default) or an input of
// type submit.
func submits(e *html.Node) bool {
	t := strings.ToLower(attrValue(e, "type"))
	switch e.Data {
	case "button":
		return t == "" || t == "submit"
	case "input":
		return t == "submit"
	}
	return false
}

// upload is a file chosen for a form's file field.
type upload struct {
	name, contentType string
	content           []byte
}

// submit sends the form as a browser does, with files for its file
// fields, to its action (the page's own address when it names none).
func (f *form) submit(v *visitor, files map[string]upload) reply {
	v.t.Helper()
	action, err := f.page.Parse(f.action)
	if err != nil {
		v.t.Fatal(err)
	}
	if f.enctype != "multipart/form-data" {
		if len(files) > 0 {
			v.t.Fatalf("form %s: files for a form that sends none", f.id)
		}
		vals := url.Values{}
		for _, fl := range f.fields {
			if fl.sent && !fl.file {
				vals.Add(fl.name, fl.value)
			}
		}
		return v.send(http.MethodPost, action.String(), "application/x-www-form-urlencoded", strings.NewReader(vals.Encode()))
	}
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	for _, fl := range f.fields {
		if err := writePart(mw, fl, files); err != nil {
			v.t.Fatal(err)
		}
	}
	if err := mw.Close(); err != nil {
		v.t.Fatal(err)
	}
	return v.send(http.MethodPost, action.String(), mw.FormDataContentType(), &body)
}

// writePart writes a field into a multipart body, a file field with its
// chosen file (an empty part, as a browser sends, without one).
func writePart(mw *multipart.Writer, fl field, files map[string]upload) error {
	if !fl.file {
		if !fl.sent {
			return nil
		}
		return mw.WriteField(fl.name, fl.value)
	}
	up := files[fl.name]
	h := textproto.MIMEHeader{}
	h.Set("Content-Disposition", fmt.Sprintf(`form-data; name=%q; filename=%q`, fl.name, up.name))
	ct := up.contentType
	if ct == "" {
		ct = "application/octet-stream"
	}
	h.Set("Content-Type", ct)
	w, err := mw.CreatePart(h)
	if err != nil {
		return err
	}
	_, err = w.Write(up.content)
	return err
}
