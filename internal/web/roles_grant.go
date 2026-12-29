package web

import (
	"net/http"
	"regexp"
	"time"

	"github.com/a-h/templ"
	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// A role's grants' forms: a new grant (grantRolePermission), its
// permission's code searched in the API's catalog (ADR-0087: an entry of
// the list or nothing is sent; typed with suggestions by a person who
// may not read it) and its validity, from today
// unless a later day is typed; and a grant's end (endRolePermission at the
// grant's ETag, which getRolePermission gives): the day from which the
// role no longer grants it, today or later, which every holder of the
// role loses from that day, so its button is the dangerous kind. Both ask
// for a step-up (product owner 2026-12-17): the form is kept across the
// sign-in and drawn again on its own page, never sent (formRefusal).
// Nothing is deleted: the access history stays as it was (ADR-0010). The API
// refuses a code it does not hold, a backdated grant, one that overlaps
// another of the same code, an approval permission while an agent holds
// the role, and an end in the past or later than the one set: each is
// shown in its words, never pre-empted. Keys as a role's forms'
// (roles_form.go).

// accessRolePermForm is a permission's code as the contract has it.
var accessRolePermForm = regexp.MustCompile(`^[a-z_]+(\.[a-z_]+)+$`)

// accessRoleGrantFields are a new grant's fields, with the API's name of
// each.
var accessRoleGrantFields = []supplierField{
	{name: ui.FieldAccessRolePerm, api: "permission_code", required: true, max: 200, shape: accessRolePermForm},
	{name: ui.FieldValidFrom, api: "valid_from", date: true},
	{name: ui.FieldValidTo, api: "valid_to", date: true},
}

// accessRoleEndFields is an end's one field: the day it ends on.
var accessRoleEndFields = []supplierField{{name: ui.FieldValidTo, api: "valid_to", required: true, date: true}}

// accessRoleIDs are the role's id and, for a grant's end, the grant's in
// the address; ok is false, the answer written (not found), when either
// is none.
func (s *Server) accessRoleIDs(w http.ResponseWriter, r *http.Request, grant bool) (uuid.UUID, uuid.UUID, bool) {
	id, err := uuid.Parse(r.PathValue("id"))
	var g uuid.UUID
	if err == nil && grant {
		g, err = uuid.Parse(r.PathValue("grant"))
	}
	if err != nil {
		s.notFound(w, r)
		return uuid.Nil, uuid.Nil, false
	}
	return id, g, true
}

// accessRoleGrantMay is accessRoleMay for a grant's form.
func (s *Server) accessRoleGrantMay(w http.ResponseWriter, r *http.Request, p *person) (me, bool) {
	return s.accessRoleMay(w, r, p, ui.RolesPath, func(sh ui.Shell) templ.Component {
		return ui.AccessRoleGrantPage(sh, ui.AccessRoleGrantForm{Barred: true})
	})
}

// accessRoleGrantNew is the form of a new grant of the role, filled in as
// the person typed it before a step-up sign-in came between, if it did
// (keptDraft).
func (s *Server) accessRoleGrantNew(w http.ResponseWriter, r *http.Request, p *person) {
	id, _, ok := s.accessRoleIDs(w, r, false)
	if !ok {
		return
	}
	m, ok := s.accessRoleGrantMay(w, r, p)
	if !ok {
		return
	}
	role, _, ok := s.readAccessRole(w, r, p, m, id)
	if !ok {
		return
	}
	d, kept := supplierDraft{values: map[string]string{}}, false
	if k, ok := s.keptDraft(w, r, p); ok && k.Form == draftRoleGrant {
		d.values, kept = k.Fields, true
	}
	s.showAccessRoleGrant(w, r, p, m, http.StatusOK, role, uuid.NewString(), d, kept)
}

// showAccessRoleGrant renders the grant's form of the role with status,
// holding what was typed and the key it is sent with, kept when it came
// back after a step-up sign-in.
func (s *Server) showAccessRoleGrant(w http.ResponseWriter, r *http.Request, p *person, m me, status int, role gen.Role, key string, d supplierDraft,
	kept bool) {
	f := ui.AccessRoleGrantForm{ID: role.ID.String(), Code: role.Code, Name: role.Name, CSRF: p.CSRF, Key: key, Kept: kept,
		Permissions: s.lookupOf(m, ui.LookupPermission), Suggested: accessRoleSuggested(role.PermissionCodes), Values: d.values, Errors: d.errs, Refusal: d.refusal}
	s.render(w, r, status, ui.AccessRoleGrantPage(s.page(i18n.AccessRoleGrantTitle, ui.RolesPath, p, m), f))
}

// accessRoleGrantSend grants the role the permission: done, the person
// goes to the role's page, which lists it; not valid or refused, the form
// says why and keeps what was typed; a step-up asked keeps it across the
// sign-in, back on the form (formRefusal).
func (s *Server) accessRoleGrantSend(w http.ResponseWriter, r *http.Request, p *person) {
	id, _, ok := s.accessRoleIDs(w, r, false)
	if !ok {
		return
	}
	key, ok := s.formKey(w, r, ui.RoleGrantPath(id.String()), i18n.AccessRoleBack)
	if !ok {
		return
	}
	m, ok := s.accessRoleGrantMay(w, r, p)
	if !ok {
		return
	}
	role, _, ok := s.readAccessRole(w, r, p, m, id)
	if !ok {
		return
	}
	d := readPartnerDraft(r.PostForm, accessRoleGrantFields)
	d.check()
	s.permissionsPicked(r.Context(), m, &d, ui.FieldAccessRolePerm)
	if !d.valid() {
		s.showAccessRoleGrant(w, r, p, m, http.StatusUnprocessableEntity, role, key, d, false)
		return
	}
	v := d.values
	res, err := s.API.GrantRolePermission(r.Context(), &gen.RolePermissionCreate{PermissionCode: v[ui.FieldAccessRolePerm],
		ValidFrom: dayOf(v[ui.FieldValidFrom]), ValidTo: dayOf(v[ui.FieldValidTo])}, gen.GrantRolePermissionParams{ID: id, IdempotencyKey: key})
	if _, ok := res.(*gen.RolePermissionHeaders); ok {
		http.Redirect(w, r, ui.RolePath(id.String())+"?"+ui.FieldAccessRoleDone+"=granted", http.StatusSeeOther)
		return
	}
	kept := formDraft{Path: ui.RoleGrantPath(id.String()), Form: draftRoleGrant, Fields: v}
	if prob, show := s.formRefusal(w, r, p, "grantRolePermission", res, err, kept); show {
		d.refused(prob)
		d.refusal = explainIn(i18n.AccessRoleProblems, i18n.AccessRoleGrantRefused, prob, m)
		s.showAccessRoleGrant(w, r, p, m, int(prob.Status), role, keptOrNew(""), d, false)
	}
}

// accessRoleEndMay is accessRoleMay for a grant's end.
func (s *Server) accessRoleEndMay(w http.ResponseWriter, r *http.Request, p *person) (me, bool) {
	return s.accessRoleMay(w, r, p, ui.RolesPath, func(sh ui.Shell) templ.Component {
		return ui.AccessRoleEndPage(sh, ui.AccessRoleEndForm{Barred: true})
	})
}

// readAccessRoleGrant reads the role and its grant, with the grant's
// ETag. ok is false when the answer is already written: either not found,
// or the API's refusal on a page of its own.
func (s *Server) readAccessRoleGrant(w http.ResponseWriter, r *http.Request, p *person, m me, id, grant uuid.UUID) (gen.Role, gen.RolePermission,
	string, bool) {
	role, _, ok := s.readAccessRole(w, r, p, m, id)
	if !ok {
		return gen.Role{}, gen.RolePermission{}, "", false
	}
	res, err := s.API.GetRolePermission(r.Context(), gen.GetRolePermissionParams{ID: id, PermissionID: grant})
	if got, ok := res.(*gen.GetRolePermissionOKHeaders); ok {
		return role, got.Response, got.ETag.Or(""), true
	}
	if prob, show := s.refusal(w, r, p, "getRolePermission", res, err); show {
		if prob.Status == http.StatusNotFound {
			s.notFound(w, r)
		} else {
			s.render(w, r, int(prob.Status), ui.RefusalScreen(s.page(i18n.AccessRoleEndTitle, ui.RolesPath, p, m), i18n.AccessRoleGrantUnread,
				ui.RolePath(id.String()), i18n.AccessRoleBack, *explainIn(i18n.AccessRoleProblems, i18n.AccessRoleGrantUnread, prob, m)))
		}
	}
	return gen.Role{}, gen.RolePermission{}, "", false
}

// accessRoleEndForm is the form that ends one of the role's grants; its
// day starts on the first the API takes: today, or the day after the
// grant starts when that is later. A day typed before a step-up sign-in
// came between is drawn again when the grant did not change meanwhile
// (keptAt); otherwise the form is drawn as the grant is now, saying so.
func (s *Server) accessRoleEndForm(w http.ResponseWriter, r *http.Request, p *person) {
	id, grant, ok := s.accessRoleIDs(w, r, true)
	if !ok {
		return
	}
	m, ok := s.accessRoleEndMay(w, r, p)
	if !ok {
		return
	}
	role, g, tag, ok := s.readAccessRoleGrant(w, r, p, m, id, grant)
	if !ok {
		return
	}
	day := s.accessRoleToday()
	if first := g.ValidFrom.AddDate(0, 0, 1); first.After(day) {
		day = first
	}
	d := supplierDraft{values: map[string]string{ui.FieldValidTo: day.Format(time.DateOnly)}}
	kept := false
	if k, ok := s.keptDraft(w, r, p); ok && k.Form == draftRoleGrantEnd {
		if k.keptAt(tag) {
			d.values, kept = k.Fields, true
		} else {
			d.refusal = movedMeanwhile(i18n.AccessRoleEndRefused)
		}
	}
	s.showAccessRoleEnd(w, r, p, m, http.StatusOK, role, g, tag, uuid.NewString(), d, kept)
}

// showAccessRoleEnd renders the grant's end with status, at the grant's
// ETag as just read, holding the day typed and the key it is sent with,
// kept when it came back after a step-up sign-in.
func (s *Server) showAccessRoleEnd(w http.ResponseWriter, r *http.Request, p *person, m me, status int, role gen.Role, g gen.RolePermission, tag,
	key string, d supplierDraft, kept bool) {
	f := ui.AccessRoleEndForm{Kept: kept, ID: role.ID.String(), Code: role.Code, Name: role.Name, Grant: g.ID.String(), Permission: g.PermissionCode,
		From: g.ValidFrom, To: g.ValidTo.Or(time.Time{}), CSRF: p.CSRF, ETag: tag, Key: key, Values: d.values, Errors: d.errs, Refusal: d.refusal}
	s.render(w, r, status, ui.AccessRoleEndPage(s.page(i18n.AccessRoleEndTitle, ui.RolesPath, p, m), f))
}

// accessRoleEndSend ends the grant on the day typed, at the ETag the form
// was drawn with: done, the person goes to the role's page; not valid or
// refused, the form says why, drawn again at the grant's ETag as read now;
// a step-up asked keeps the day across the sign-in with the ETag it was
// typed at, back on the form (formRefusal).
func (s *Server) accessRoleEndSend(w http.ResponseWriter, r *http.Request, p *person) {
	id, grant, ok := s.accessRoleIDs(w, r, true)
	if !ok {
		return
	}
	ifMatch, key, ok := s.formFields(w, r, ui.RoleGrantEndPath(id.String(), grant.String()), i18n.AccessRoleBack)
	if !ok {
		return
	}
	m, ok := s.accessRoleEndMay(w, r, p)
	if !ok {
		return
	}
	role, g, tag, ok := s.readAccessRoleGrant(w, r, p, m, id, grant)
	if !ok {
		return
	}
	d := readPartnerDraft(r.PostForm, accessRoleEndFields)
	d.check()
	if !d.valid() {
		s.showAccessRoleEnd(w, r, p, m, http.StatusUnprocessableEntity, role, g, tag, key, d, false)
		return
	}
	res, err := s.API.EndRolePermission(r.Context(), &gen.EndInput{ValidTo: dayOf(d.values[ui.FieldValidTo]).Value},
		gen.EndRolePermissionParams{ID: id, PermissionID: grant, IfMatch: ifMatch, IdempotencyKey: key})
	if _, ok := res.(*gen.EndRolePermissionOKHeaders); ok {
		http.Redirect(w, r, ui.RolePath(id.String())+"?"+ui.FieldAccessRoleDone+"=ended", http.StatusSeeOther)
		return
	}
	kept := formDraft{Path: ui.RoleGrantEndPath(id.String(), grant.String()), Form: draftRoleGrantEnd, Version: ifMatch, Fields: d.values}
	if prob, show := s.formRefusal(w, r, p, "endRolePermission", res, err, kept); show {
		d.refused(prob)
		d.refusal = explainIn(i18n.AccessRoleProblems, i18n.AccessRoleEndRefused, prob, m)
		s.showAccessRoleEnd(w, r, p, m, int(prob.Status), role, g, tag, keptOrNew(""), d, false)
	}
}
