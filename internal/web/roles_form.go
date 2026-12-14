package web

import (
	"net/http"
	"regexp"

	"github.com/a-h/templ"
	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// A role's forms: a new role (createRole), its code, name and
// description, created active and granting nothing; and an existing
// role's name and description (updateRole, a merge patch at the role's
// ETag; an empty description clears it). The shapes are the contract's,
// checked before the API is called so what was typed stays on the page
// (supplierDraft's, suppliers_form.go). Each form keeps its idempotency
// key until the API answers, so a resubmit never creates twice; the API
// keeps a refusal under its key too, so the form refused takes a new one
// (keptOrNew). A person who may not manage access is told so with 403,
// and nothing is read for them (GET and POST alike).

// accessRoleCodeForm is a role's code as the contract has it.
var accessRoleCodeForm = regexp.MustCompile(`^[A-Za-z0-9_]{1,40}$`)

// accessRoleTexts are a role's name and description, with the API's name
// of each.
var accessRoleTexts = []supplierField{
	{name: ui.FieldAccessRoleName, api: "name", required: true, max: 200},
	{name: ui.FieldAccessRoleText, api: "description", max: 2000},
}

// accessRoleNewFields are a new role's fields: its code, then its texts.
var accessRoleNewFields = append([]supplierField{{name: ui.FieldAccessRoleCode, api: "code", required: true, max: 40, shape: accessRoleCodeForm}},
	accessRoleTexts...)

// accessRoleNew is a new role's form.
func (s *Server) accessRoleNew(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.accessRoleMayManage(w, r, p, false)
	if !ok {
		return
	}
	s.showAccessRoleForm(w, r, p, m, http.StatusOK, ui.AccessRoleForm{Key: uuid.NewString()}, supplierDraft{values: map[string]string{}})
}

// accessRoleMay reads the signed-in person; ok is false when the answer
// is written: the API's own, or, for a person who may not manage access,
// the form's page barred draws, saying so with 403, nothing else read.
func (s *Server) accessRoleMay(w http.ResponseWriter, r *http.Request, p *person, current string, barred func(ui.Shell) templ.Component) (me, bool) {
	m, ok := s.whoami(w, r, p)
	if ok && !m.may(permManageAccess) {
		s.render(w, r, http.StatusForbidden, barred(s.page(i18n.AccessRoleBarredTitle, current, p, m)))
		return m, false
	}
	return m, ok
}

// accessRoleMayManage is accessRoleMay for a role's form, a new one's or
// (edit) an existing one's.
func (s *Server) accessRoleMayManage(w http.ResponseWriter, r *http.Request, p *person, edit bool) (me, bool) {
	return s.accessRoleMay(w, r, p, ui.RolesPath, func(sh ui.Shell) templ.Component {
		return ui.AccessRoleFormPage(sh, ui.AccessRoleForm{Barred: true, Edit: edit})
	})
}

// showAccessRoleForm renders a role's form with status, holding what was
// typed and what is wrong with it.
func (s *Server) showAccessRoleForm(w http.ResponseWriter, r *http.Request, p *person, m me, status int, f ui.AccessRoleForm, d supplierDraft) {
	f.CSRF, f.Values, f.Errors, f.Refusal = p.CSRF, d.values, d.errs, d.refusal
	title := i18n.AccessRoleNewTitle
	if f.Edit {
		title = i18n.AccessRoleEditTitle
	}
	s.render(w, r, status, ui.AccessRoleFormPage(s.page(title, ui.RolesPath, p, m), f))
}

// accessRoleCreate creates the role (createRole): done, the person goes
// to its page; not valid or refused, the form says why and keeps what was
// typed.
func (s *Server) accessRoleCreate(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.NewRolePath, i18n.AccessRoleBackList)
	if !ok {
		return
	}
	m, ok := s.accessRoleMayManage(w, r, p, false)
	if !ok {
		return
	}
	d := readPartnerDraft(r.PostForm, accessRoleNewFields)
	d.check()
	if !d.valid() {
		s.showAccessRoleForm(w, r, p, m, http.StatusUnprocessableEntity, ui.AccessRoleForm{Key: key}, d)
		return
	}
	v := d.values
	res, err := s.API.CreateRole(r.Context(), &gen.RoleCreate{Code: v[ui.FieldAccessRoleCode], Name: v[ui.FieldAccessRoleName],
		Description: optText(v[ui.FieldAccessRoleText])}, gen.CreateRoleParams{IdempotencyKey: key})
	if got, ok := res.(*gen.RoleHeaders); ok {
		http.Redirect(w, r, ui.RolePath(got.Response.ID.String())+"?"+ui.FieldAccessRoleDone+"=created", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "createRole", res, err); show {
		d.refused(prob)
		d.refusal = explainIn(i18n.AccessRoleProblems, i18n.AccessRoleNewRefused, prob, m)
		s.showAccessRoleForm(w, r, p, m, int(prob.Status), ui.AccessRoleForm{Key: keptOrNew("")}, d)
	}
}

// accessRoleEdit is the form of a role's name and description, filled
// with them as the role has them.
func (s *Server) accessRoleEdit(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.accessRoleMayManage(w, r, p, true)
	if !ok {
		return
	}
	role, tag, ok := s.readAccessRole(w, r, p, m, id)
	if !ok {
		return
	}
	d := supplierDraft{values: map[string]string{ui.FieldAccessRoleName: role.Name, ui.FieldAccessRoleText: role.Description.Or("")}}
	s.showAccessRoleForm(w, r, p, m, http.StatusOK, ui.AccessRoleForm{Edit: true, ID: id.String(), Code: role.Code, ETag: tag, Key: uuid.NewString()}, d)
}

// accessRoleUpdate changes the role's name and description at the ETag
// the form was drawn with: done, the person goes to its page; not valid
// or refused, the form says why, drawn again at the role's ETag as read
// now.
func (s *Server) accessRoleUpdate(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	ifMatch, key, ok := s.formFields(w, r, ui.RoleEditPath(id.String()), i18n.AccessRoleBack)
	if !ok {
		return
	}
	m, ok := s.accessRoleMayManage(w, r, p, true)
	if !ok {
		return
	}
	role, tag, ok := s.readAccessRole(w, r, p, m, id)
	if !ok {
		return
	}
	f := ui.AccessRoleForm{Edit: true, ID: id.String(), Code: role.Code, ETag: tag, Key: key}
	d := readPartnerDraft(r.PostForm, accessRoleTexts)
	d.check()
	if !d.valid() {
		s.showAccessRoleForm(w, r, p, m, http.StatusUnprocessableEntity, f, d)
		return
	}
	body := gen.RoleUpdate{Name: gen.NewOptString(d.values[ui.FieldAccessRoleName]), Description: gen.NewOptNilString(d.values[ui.FieldAccessRoleText])}
	if d.values[ui.FieldAccessRoleText] == "" {
		body.Description.SetToNull()
	}
	res, err := s.API.UpdateRole(r.Context(), &body, gen.UpdateRoleParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	if _, ok := res.(*gen.UpdateRoleOKHeaders); ok {
		http.Redirect(w, r, ui.RolePath(id.String())+"?"+ui.FieldAccessRoleDone+"=edited", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "updateRole", res, err); show {
		d.refused(prob)
		d.refusal = explainIn(i18n.AccessRoleProblems, i18n.AccessRoleEditRefused, prob, m)
		f.Key = keptOrNew("")
		s.showAccessRoleForm(w, r, p, m, int(prob.Status), f, d)
	}
}
