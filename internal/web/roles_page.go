package web

import (
	"net/http"
	"net/url"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// A role's page (getRole; SAP PFCG): its texts and status, its permission
// grants (listRolePermissions: those valid today, or all of them, ended
// ones too, as its tab asks) each with the way to its end, and the
// principals holding it today (listRoleAssignments) by name
// (listPrincipalNames), each leading to their page. With
// getCurrentPrincipal five calls.

// accessRoleDone are the notices of what was just done, by the word the
// address carries.
var accessRoleDone = map[string]i18n.Key{"created": i18n.AccessRoleDoneCreated, "edited": i18n.AccessRoleDoneEdited,
	"granted": i18n.AccessRoleDoneGranted, "ended": i18n.AccessRoleDoneEnded}

// accessRoleDocument is a role's page.
func (s *Server) accessRoleDocument(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	role, _, ok := s.readAccessRole(w, r, p, m, id)
	if !ok {
		return
	}
	q := r.URL.Query()
	rp := ui.AccessRolePage{ID: id.String(), Code: role.Code, Name: role.Name, Description: role.Description.Or(""),
		Status: labelOf(accessRoleStatuses, role.Status), State: role.Status, Done: accessRoleDone[q.Get(ui.FieldAccessRoleDone)],
		Audit: auditLink(m, id), GrantTabs: accessRoleGrantTabs(id, q)}
	if m.may(permManageAccess) {
		rp.Edit, rp.Grant = ui.RoleEditPath(rp.ID), ui.RoleGrantPath(rp.ID)
	}
	if !s.accessRoleGrants(w, r, p, m, id, &rp) || !s.accessRoleHolders(w, r, p, m, id, &rp) {
		return
	}
	s.render(w, r, http.StatusOK, ui.AccessRole(s.page(i18n.AccessRoleOne, ui.RolesPath, p, m), rp))
}

// readAccessRole reads the role and its ETag. ok is false when the
// answer is already written: not found, or the API's refusal on a page of
// its own.
func (s *Server) readAccessRole(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID) (gen.Role, string, bool) {
	res, err := s.API.GetRole(r.Context(), gen.GetRoleParams{ID: id})
	if got, ok := res.(*gen.GetRoleOKHeaders); ok {
		return got.Response, got.ETag.Or(etag.Format(got.Response.Version)), true
	}
	prob, show := s.refusal(w, r, p, "getRole", res, err)
	if !show {
		return gen.Role{}, "", false
	}
	if prob.Status == http.StatusNotFound {
		s.notFound(w, r)
		return gen.Role{}, "", false
	}
	shell := s.page(i18n.AccessRoleOne, ui.RolesPath, p, m)
	s.render(w, r, int(prob.Status), ui.RefusalScreen(shell, i18n.AccessRoleDocRefused, ui.RolesPath, i18n.AccessRoleBackList,
		*explainIn(i18n.AccessRoleProblems, i18n.AccessRoleDocRefused, prob, m)))
	return gen.Role{}, "", false
}

// accessRoleGrantTabs are the grants' two views: those valid today (the
// page's own address) and all, ended ones too.
func accessRoleGrantTabs(id uuid.UUID, q url.Values) []ui.StatusTab {
	all := q.Get(ui.FieldAccessRoleGrants) == ui.AccessRoleAll
	return []ui.StatusTab{{Label: i18n.AccessRoleGrantsToday, Path: ui.RolePath(id.String()), Current: !all},
		{Label: i18n.AccessRoleGrantsAll, Path: ui.RolePath(id.String()) + "?" + ui.FieldAccessRoleGrants + "=" + ui.AccessRoleAll, Current: all}}
}

// accessRoleGrants reads a page of the role's grants as the tab asks,
// each with the way to its end for a person who may manage access while
// it has not ended (open-ended, or ending after today). ok is false when
// the answer is already written; a refusal is shown in their place.
func (s *Server) accessRoleGrants(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, rp *ui.AccessRolePage) bool {
	q, today := r.URL.Query(), s.accessRoleToday()
	params := gen.ListRolePermissionsParams{ID: id, PageSize: gen.NewOptInt32(accessRolePageSize)}
	if q.Get(ui.FieldAccessRoleGrants) != ui.AccessRoleAll {
		params.ValidOn = gen.NewOptDate(today)
	}
	setString(&params.PageToken, q.Get(ui.FieldAccessRoleGPage))
	res, err := s.API.ListRolePermissions(r.Context(), params)
	page, ok := res.(*gen.RolePermissionPage)
	if !ok {
		rp.GrantsError, ok = s.inPlace(w, r, p, m, i18n.AccessRoleProblems, "listRolePermissions", res, err, i18n.AccessRoleGrantsRefused,
			"grants-refusal")
		return ok
	}
	for _, g := range page.Items {
		v := ui.AccessRoleGrant{Code: g.PermissionCode, From: g.ValidFrom, To: g.ValidTo.Or(time.Time{})}
		if m.may(permManageAccess) && (v.To.IsZero() || v.To.After(today)) {
			v.End = ui.RoleGrantEndPath(rp.ID, g.ID.String())
		}
		rp.Grants = append(rp.Grants, v)
	}
	rp.GrantsMore = accessRoleNext(id, q, ui.FieldAccessRoleGPage, page.NextPageToken)
	return true
}

// accessRoleHolders reads a page of the principals holding the role
// today, by name. ok is false when the answer is already written; a
// refusal is shown in their place.
func (s *Server) accessRoleHolders(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, rp *ui.AccessRolePage) bool {
	q := r.URL.Query()
	params := gen.ListRoleAssignmentsParams{RoleID: gen.NewOptUUID(id), ValidOn: gen.NewOptDate(s.accessRoleToday()),
		PageSize: gen.NewOptInt32(accessRolePageSize)}
	setString(&params.PageToken, q.Get(ui.FieldAccessRoleHPage))
	res, err := s.API.ListRoleAssignments(r.Context(), params)
	page, ok := res.(*gen.RoleAssignmentPage)
	if !ok {
		rp.HoldersError, ok = s.inPlace(w, r, p, m, i18n.AccessRoleProblems, "listRoleAssignments", res, err, i18n.AccessRoleHoldersRefused,
			"holders-refusal")
		return ok
	}
	ids := make([]uuid.UUID, 0, len(page.Items))
	for _, a := range page.Items {
		ids = append(ids, a.PrincipalID)
	}
	names := s.names(r.Context(), p, ids)
	for _, a := range page.Items {
		rp.Holders = append(rp.Holders, ui.AccessRoleHolder{Who: names[a.PrincipalID], Path: ui.UserPath(a.PrincipalID.String()), From: a.ValidFrom,
			To: a.ValidTo.Or(time.Time{})})
	}
	rp.HoldersMore = accessRoleNext(id, q, ui.FieldAccessRoleHPage, page.NextPageToken)
	return true
}

// accessRoleNext is the page's address with one of its lists' next page,
// "" on the last; what was just done is not said again.
func accessRoleNext(id uuid.UUID, q url.Values, name string, token gen.OptString) string {
	next := token.Or("")
	if next == "" {
		return ""
	}
	return ui.RolePath(id.String()) + "?" + with(without(q, ui.FieldAccessRoleDone), name, next).Encode()
}
