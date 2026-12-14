package web

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/go-faster/jx"
	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// A new change request's form (createChangeRequest) and a draft's edit
// form (updateChangeRequest, a merge patch at the version read): its
// title and rationale, the configuration version it is based on, and the
// full proposed configuration as JSON text. A new one starts from the
// active version (listConfigVersions, is_active): its number is the base
// and its document the text to change; a person who may not read the
// versions types both. The text is checked to be one JSON object no
// larger than the form carries and is sent value by value as the raw
// JSON typed (changeReqDocOf): the workspace never decodes a value of
// it, so no amount, rate or limit in it is ever read as a float, and its
// numbers reach the API as written. Every rule of what the document may
// hold is the API's, said above the form with the fields it names, the
// form keeping what was typed. The form's own checks keep its
// idempotency key (nothing was sent under it); the API's refusal gives
// it a new one. A person who may not propose changes is told so with
// 403 and nothing more is read (GET and POST alike).

// The contract's limits of a change request: its title's and rationale's
// lengths in characters; and the largest document the form takes, in
// bytes, within the multipart form csrfUpload reads and the API's body.
const (
	changeReqMaxTitle     = 200
	changeReqMaxRationale = 10000
	changeReqMaxDocument  = maxStatementFile
)

// changeReqFields are the form's fields.
var changeReqFields = []string{ui.FieldChangeReqTitle, ui.FieldChangeReqRationale, ui.FieldChangeReqBase, ui.FieldChangeReqProposed}

// errChangeReqDoc is a proposed document that is not one JSON object.
var errChangeReqDoc = errors.New("web: the proposed configuration is not one JSON object")

// changeReqEntry is what the person typed in the form: its fields by
// name, what is wrong with each, the API's refusal with the fields it
// named, and the key the form is drawn again with ("" for a new one).
type changeReqEntry struct {
	v        map[string]string
	errs     map[string]ui.FormSaid
	refusal  *ui.Refusal
	findings []ui.ChangeReqFinding
	key      string
}

// changeReqEntryOf reads the form's fields; the document as typed, the
// others trimmed.
func changeReqEntryOf(r *http.Request) changeReqEntry {
	t := changeReqEntry{v: map[string]string{}}
	for _, name := range changeReqFields {
		t.v[name] = strings.TrimSpace(r.PostForm.Get(name))
	}
	return t
}

// fail records what is wrong with a field.
func (t *changeReqEntry) fail(field string, key i18n.Key) {
	if t.errs == nil {
		t.errs = map[string]ui.FormSaid{}
	}
	t.errs[field] = ui.FormSaid{Key: key}
}

// refuse records the API's refusal: said above the form by its code with
// the fields it named, and beside each of the form's own fields it names
// (a proposal's finding names a path under proposed, said beside the
// document).
func (t *changeReqEntry) refuse(prob gen.Problem, m me, title i18n.Key) {
	t.refusal, t.findings = explainIn(i18n.ChangeReqProblems, title, prob, m), changeReqFindingsOf(prob)
	for _, fe := range prob.Errors {
		field, _, _ := strings.Cut(fe.Field, ".")
		if _, typed := t.v[field]; typed {
			if t.errs == nil {
				t.errs = map[string]ui.FormSaid{}
			}
			t.errs[field] = ui.FormSaid{Key: i18n.ChangeReqProblems[prob.Code], Code: prob.Code}
		}
	}
}

// check checks the fields as the contract has them and answers the base
// version and the document they make.
func (t *changeReqEntry) check() (int32, map[string]jx.Raw) {
	switch title := t.v[ui.FieldChangeReqTitle]; {
	case title == "":
		t.fail(ui.FieldChangeReqTitle, i18n.ChangeReqTitleNeeded)
	case utf8.RuneCountInString(title) > changeReqMaxTitle:
		t.fail(ui.FieldChangeReqTitle, i18n.ChangeReqTitleLong)
	}
	if utf8.RuneCountInString(t.v[ui.FieldChangeReqRationale]) > changeReqMaxRationale {
		t.fail(ui.FieldChangeReqRationale, i18n.ChangeReqRationaleLong)
	}
	base, err := strconv.ParseInt(t.v[ui.FieldChangeReqBase], 10, 32)
	if err != nil || base < 1 {
		t.fail(ui.FieldChangeReqBase, i18n.ChangeReqBaseInvalid)
	}
	doc, err := changeReqDocOf(t.v[ui.FieldChangeReqProposed])
	switch {
	case len(t.v[ui.FieldChangeReqProposed]) > changeReqMaxDocument:
		t.fail(ui.FieldChangeReqProposed, i18n.ChangeReqProposedLarge)
	case err != nil:
		t.fail(ui.FieldChangeReqProposed, i18n.ChangeReqProposedInvalid)
	}
	return int32(base), doc
}

// changeReqDocOf is the proposed document typed: one JSON object, each
// of its values kept as the raw JSON typed (never decoded), nothing
// after it.
func changeReqDocOf(text string) (map[string]jx.Raw, error) {
	dec := json.NewDecoder(strings.NewReader(text))
	var doc map[string]json.RawMessage
	if err := dec.Decode(&doc); err != nil || doc == nil {
		return nil, errChangeReqDoc
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, errChangeReqDoc
	}
	out := make(map[string]jx.Raw, len(doc))
	for k, v := range doc {
		out[k] = jx.Raw(v)
	}
	return out, nil
}

// changeReqText is a configuration document as the form and the page
// show it: its keys in order, each value as the API wrote it, indented
// (json.Indent changes the spaces alone: a number stays as written).
func changeReqText[M ~map[string]jx.Raw](doc M) string {
	var compact bytes.Buffer
	compact.WriteByte('{')
	for i, k := range slices.Sorted(maps.Keys(doc)) {
		if i > 0 {
			compact.WriteByte(',')
		}
		name, _ := json.Marshal(k) // a string always encodes
		compact.Write(name)
		compact.WriteByte(':')
		compact.Write(doc[k])
	}
	compact.WriteByte('}')
	var out bytes.Buffer
	if err := json.Indent(&out, compact.Bytes(), "", "  "); err != nil {
		return compact.String() // the API's own JSON indents; shown as it is otherwise
	}
	return out.String()
}

// changeReqBarred is the form's page for a person who may not propose
// changes: 403, nothing more read. It reports whether it answered.
func (s *Server) changeReqBarred(w http.ResponseWriter, r *http.Request, p *person, m me, title i18n.Key) bool {
	if m.may(permChangeReqPropose) {
		return false
	}
	s.render(w, r, http.StatusForbidden, ui.ChangeReqFormPage(s.page(title, ui.ChangeRequestsPath, p, m), ui.ChangeReqForm{Barred: true}))
	return true
}

// changeReqNew is the new request's form, from the active version.
func (s *Server) changeReqNew(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok || s.changeReqBarred(w, r, p, m, i18n.ChangeReqNewTitle) {
		return
	}
	f := ui.ChangeReqForm{CSRF: p.CSRF, Key: uuid.NewString(), Values: map[string]string{}}
	if !m.may(permReadConfigVersions) {
		f.VersionError = &ui.Refusal{ID: "changereq-versions", Title: i18n.ChangeReqVersionsBarredTitle, Message: i18n.ChangeReqVersionsBarred}
		s.render(w, r, http.StatusOK, ui.ChangeReqFormPage(s.page(i18n.ChangeReqNewTitle, ui.ChangeRequestsPath, p, m), f))
		return
	}
	res, err := s.API.ListConfigVersions(r.Context(), gen.ListConfigVersionsParams{IsActive: gen.NewOptBool(true), PageSize: gen.NewOptInt32(1)})
	page, ok := res.(*gen.ConfigVersionPage)
	switch {
	case !ok:
		if f.VersionError, ok = s.inPlace(w, r, p, m, i18n.ChangeReqProblems, "listConfigVersions", res, err, i18n.ChangeReqVersionRefused,
			"changereq-versions"); !ok {
			return
		}
	case len(page.Items) == 0:
		f.VersionError = &ui.Refusal{ID: "changereq-versions", Title: i18n.ChangeReqVersionRefused, Message: i18n.ChangeReqNoActive}
	default:
		v := page.Items[0]
		f.Values[ui.FieldChangeReqBase], f.Values[ui.FieldChangeReqProposed] = strconv.Itoa(int(v.Number)), changeReqText(v.Document)
	}
	s.render(w, r, http.StatusOK, ui.ChangeReqFormPage(s.page(i18n.ChangeReqNewTitle, ui.ChangeRequestsPath, p, m), f))
}

// changeReqCreate makes the draft (createChangeRequest). Done, its page
// says so; not valid or refused, the form says why and keeps what was
// typed.
func (s *Server) changeReqCreate(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.NewChangeRequestPath, i18n.ChangeReqBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok || s.changeReqBarred(w, r, p, m, i18n.ChangeReqNewTitle) {
		return
	}
	t := changeReqEntryOf(r)
	base, doc := t.check()
	show := func(status int) {
		f := ui.ChangeReqForm{CSRF: p.CSRF, Key: keptOrNew(t.key), Values: t.v, Errors: t.errs, Refusal: t.refusal, Findings: t.findings}
		s.render(w, r, status, ui.ChangeReqFormPage(s.page(i18n.ChangeReqNewTitle, ui.ChangeRequestsPath, p, m), f))
	}
	if len(t.errs) > 0 {
		t.key = key
		show(http.StatusUnprocessableEntity)
		return
	}
	body := gen.ChangeRequestCreate{Title: t.v[ui.FieldChangeReqTitle], Rationale: optText(t.v[ui.FieldChangeReqRationale]), BaseVersion: base,
		Proposed: gen.ChangeRequestCreateProposed(doc)}
	res, err := s.API.CreateChangeRequest(r.Context(), &body, gen.CreateChangeRequestParams{IdempotencyKey: key})
	if got, ok := res.(*gen.ChangeRequestHeaders); ok {
		http.Redirect(w, r, ui.ChangeRequestPath(got.Response.ID.String())+"?"+changeReqDoneField+"=created", http.StatusSeeOther) // #nosec G710 -- a fixed path and a UUID
		return
	}
	if prob, refused := s.refusal(w, r, p, "createChangeRequest", res, err); refused {
		t.refuse(prob, m, i18n.ChangeReqNewRefused)
		show(int(prob.Status))
	}
}

// changeReqEditForm is a draft's edit form, holding what the API holds.
func (s *Server) changeReqEditForm(w http.ResponseWriter, r *http.Request, p *person) {
	id, ok := s.changeReqID(w, r)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok || s.changeReqBarred(w, r, p, m, i18n.ChangeReqEditTitle) {
		return
	}
	c, tag, ok := s.readChangeReq(w, r, p, m, id)
	if !ok {
		return
	}
	t := changeReqEntry{v: map[string]string{ui.FieldChangeReqTitle: c.Title, ui.FieldChangeReqRationale: c.Rationale,
		ui.FieldChangeReqBase: strconv.Itoa(int(c.BaseVersion)), ui.FieldChangeReqProposed: changeReqText(c.Proposed)}}
	s.showChangeReqEdit(w, r, p, m, http.StatusOK, c, tag, t)
}

// showChangeReqEdit renders the edit form with status, holding what was
// typed, posted at the version read.
func (s *Server) showChangeReqEdit(w http.ResponseWriter, r *http.Request, p *person, m me, status int, c gen.ChangeRequest, tag string, t changeReqEntry) {
	f := ui.ChangeReqForm{ID: c.ID.String(), Number: c.Number, ETag: tag, CSRF: p.CSRF, Key: keptOrNew(t.key), Values: t.v, Errors: t.errs,
		Refusal: t.refusal, Findings: t.findings}
	s.render(w, r, status, ui.ChangeReqFormPage(s.page(i18n.ChangeReqEditTitle, ui.ChangeRequestsPath, p, m), f))
}

// changeReqUpdate changes the draft (updateChangeRequest: its title,
// rationale, base and the whole document, replaced). Done, its page says
// so; not valid or refused, the form says why and keeps what was typed.
func (s *Server) changeReqUpdate(w http.ResponseWriter, r *http.Request, p *person) {
	id, ok := s.changeReqID(w, r)
	if !ok {
		return
	}
	ifMatch, key, ok := s.formFields(w, r, ui.ChangeReqPart(id.String(), ui.ChangeReqEdit), i18n.ChangeReqBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok || s.changeReqBarred(w, r, p, m, i18n.ChangeReqEditTitle) {
		return
	}
	c, tag, ok := s.readChangeReq(w, r, p, m, id)
	if !ok {
		return
	}
	t := changeReqEntryOf(r)
	base, doc := t.check()
	if len(t.errs) > 0 {
		t.key = key
		s.showChangeReqEdit(w, r, p, m, http.StatusUnprocessableEntity, c, ifMatch, t)
		return
	}
	body := gen.ChangeRequestUpdate{Title: gen.NewOptString(t.v[ui.FieldChangeReqTitle]), Rationale: gen.NewOptString(t.v[ui.FieldChangeReqRationale]),
		BaseVersion: gen.NewOptInt32(base), Proposed: gen.NewOptChangeRequestUpdateProposed(gen.ChangeRequestUpdateProposed(doc))}
	res, err := s.API.UpdateChangeRequest(r.Context(), &body, gen.UpdateChangeRequestParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	if _, ok := res.(*gen.UpdateChangeRequestOKHeaders); ok {
		http.Redirect(w, r, ui.ChangeRequestPath(id.String())+"?"+changeReqDoneField+"=updated", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "updateChangeRequest", res, err); show {
		t.refuse(prob, m, i18n.ChangeReqEditRefused)
		s.showChangeReqEdit(w, r, p, m, int(prob.Status), c, tag, t)
	}
}
