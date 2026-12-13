package web

import (
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The new hierarchy's form (createHierarchy; ADR-0050 §3): an empty tree
// of cost or profit centers with its root, which takes the hierarchy's
// code and name. A hierarchy changes no center, so it is created at once,
// not requested; a tenant has one standard hierarchy of each kind. A
// person who may not request center changes is told so with 403 and
// nothing is read (GET and POST alike).

// The longest name and reason the contract takes, in characters.
const (
	hierMaxName   = 100
	hierMaxReason = 2000
)

// hierEntry is what the person typed in a form: its fields by name, what
// is wrong with each, the API's refusal and the key the form sends: the
// one it was sent with when the screen's own checks refuse it (nothing
// was sent under it), a fresh one otherwise ("": the API keeps its
// refusal under the key, so what is sent again is another request).
type hierEntry struct {
	v       map[string]string
	errs    map[string]ui.FormSaid
	refusal *ui.Refusal
	key     string
}

// fail records what is wrong with a field.
func (t *hierEntry) fail(field string, key i18n.Key) {
	if t.errs == nil {
		t.errs = map[string]ui.FormSaid{}
	}
	t.errs[field] = ui.FormSaid{Key: key}
}

// refuse records the API's refusal: said above the form by its code, and
// beside each field its FieldErrors name (the API's names are the form's),
// in the code's words where the lane has them.
func (t *hierEntry) refuse(prob gen.Problem, m me, title i18n.Key) {
	t.refusal = explainIn(i18n.HierProblems, title, prob, m)
	why := ui.FormSaid{Key: i18n.HierProblems[prob.Code], Code: prob.Code}
	for _, fe := range prob.Errors {
		if _, typed := t.v[fe.Field]; typed {
			if t.errs == nil {
				t.errs = map[string]ui.FormSaid{}
			}
			t.errs[fe.Field] = why
		}
	}
}

// readHierEntry reads the posted form's fields, trimmed.
func readHierEntry(r *http.Request, names ...string) hierEntry {
	t := hierEntry{v: map[string]string{}}
	for _, name := range names {
		t.v[name] = strings.TrimSpace(r.PostForm.Get(name))
	}
	return t
}

// checkCode checks a code: needed, of the contract's form (typed in any
// case, sent in capitals).
func (t *hierEntry) checkCode() {
	t.v[ui.FieldHierCode] = strings.ToUpper(t.v[ui.FieldHierCode])
	switch code := t.v[ui.FieldHierCode]; {
	case code == "":
		t.fail(ui.FieldHierCode, i18n.HierCodeNeeded)
	case !hierCodeForm.MatchString(code):
		t.fail(ui.FieldHierCode, i18n.HierCodeInvalid)
	}
}

// checkText checks a name or a reason: needed, and no longer than max.
func (t *hierEntry) checkText(field string, max int, needed, long i18n.Key) {
	switch v := t.v[field]; {
	case v == "":
		t.fail(field, needed)
	case utf8.RuneCountInString(v) > max:
		t.fail(field, long)
	}
}

// hierMay reads the signed-in person; ok is false when the answer is
// written: the API's own, or, for a person who may not request center
// changes, the form's page saying so (barred) with 403, nothing more read.
func (s *Server) hierMay(w http.ResponseWriter, r *http.Request, p *person, barred func(ui.Shell) templ.Component) (me, bool) {
	m, ok := s.whoami(w, r, p)
	if ok && !m.may(permChangeCenters) {
		s.render(w, r, http.StatusForbidden, barred(s.page(i18n.HierTitle, ui.HierarchiesPath, p, m)))
		return m, false
	}
	return m, ok
}

// hierNewBarred is the new hierarchy's page for a person who may not
// create one.
func hierNewBarred(shell ui.Shell) templ.Component {
	return ui.HierNewPage(shell, ui.HierNewForm{Barred: true})
}

// hierNew is the new hierarchy's form, of cost centers unless the
// address names the kind.
func (s *Server) hierNew(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.hierMay(w, r, p, hierNewBarred)
	if !ok {
		return
	}
	t := hierEntry{v: map[string]string{ui.FieldHierKind: r.URL.Query().Get(ui.FieldHierKind)}}
	s.showHierNew(w, r, p, m, http.StatusOK, t)
}

// showHierNew renders the form with status, holding what was typed.
func (s *Server) showHierNew(w http.ResponseWriter, r *http.Request, p *person, m me, status int, t hierEntry) {
	f := ui.HierNewForm{CSRF: p.CSRF, Key: keptOrNew(t.key), Values: t.v, Errors: t.errs, Refusal: t.refusal}
	s.render(w, r, status, ui.HierNewPage(s.page(i18n.HierNewTitle, ui.HierarchiesPath, p, m), f))
}

// hierCreate creates the hierarchy (createHierarchy). Done, its page says
// so; refused, the form says why and keeps what was typed.
func (s *Server) hierCreate(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.NewHierarchyPath, i18n.HierBack)
	if !ok {
		return
	}
	m, ok := s.hierMay(w, r, p, hierNewBarred)
	if !ok {
		return
	}
	t := readHierEntry(r, ui.FieldHierKind, ui.FieldHierCode, ui.FieldHierName, ui.FieldHierIsStandard)
	if _, known := hierKinds[t.v[ui.FieldHierKind]]; !known {
		t.fail(ui.FieldHierKind, i18n.HierKindNeeded)
	}
	t.checkCode()
	t.checkText(ui.FieldHierName, hierMaxName, i18n.HierNameNeeded, i18n.HierNameLong)
	if len(t.errs) > 0 {
		t.key = key
		s.showHierNew(w, r, p, m, http.StatusUnprocessableEntity, t)
		return
	}
	body := &gen.HierarchyCreate{Kind: t.v[ui.FieldHierKind], Code: t.v[ui.FieldHierCode], Name: t.v[ui.FieldHierName],
		IsStandard: gen.NewOptBool(t.v[ui.FieldHierIsStandard] == "true")}
	res, err := s.API.CreateHierarchy(r.Context(), body, gen.CreateHierarchyParams{IdempotencyKey: key})
	if got, ok := res.(*gen.HierarchyHeaders); ok {
		http.Redirect(w, r, ui.HierarchyPath(got.Response.ID.String())+"?done=created", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "createHierarchy", res, err); show {
		t.refuse(prob, m, i18n.HierNewRefused)
		s.showHierNew(w, r, p, m, int(prob.Status), t)
	}
}
