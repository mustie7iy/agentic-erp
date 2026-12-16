package web

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// A principal's page (getPrincipal) with its roles (listRoleAssignments,
// named by listRoles) and companies (listCompanyAccess, named by
// listLegalEntities): with getCurrentPrincipal six reads, the most a page
// makes. Its block is a danger form with a reason, sent at the version
// read with its own key; ending one's own access or blocking oneself is
// the API's to refuse, and the page shows its code.

// userShown is what a principal's page shows besides the principal: the
// API's refusal of what was asked, and the block's and the binding's
// removal's reason typed with what is wrong with it and the key its form
// keeps (nothing was sent under it).
type userShown struct {
	kept, keptAt            string // the form a draft filled in (keptDraft), at its version
	refused                 *ui.Refusal
	reason, key             string
	reasonError             i18n.Key
	unbindReason, unbindKey string
	unbindError             i18n.Key
}

// userDocument is a principal's page.
func (s *Server) userDocument(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	var shown userShown
	if d, ok := s.keptDraft(w, r, p); ok {
		shown = userKept(d)
	}
	s.showUser(w, r, p, m, id, http.StatusOK, shown)
}

// userKept is the block's or the binding's removal as the person typed it
// before a step-up sign-in came between, each with a new key.
func userKept(d formDraft) userShown {
	switch d.Form {
	case draftUserBlock:
		return userShown{kept: d.Form, keptAt: d.Version, reason: d.Fields[ui.FieldUserReason]}
	case draftUserUnbind:
		return userShown{kept: d.Form, keptAt: d.Version, unbindReason: d.Fields[ui.FieldUserReason]}
	}
	return userShown{}
}

// showUser reads the principal and renders its page with status: its
// block fresh (its current ETag, a new key, unless shown keeps one), its
// roles and companies.
func (s *Server) showUser(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, status int, shown userShown) {
	res, err := s.API.GetPrincipal(r.Context(), gen.GetPrincipalParams{ID: id})
	got, ok := res.(*gen.GetPrincipalOKHeaders)
	if !ok {
		s.userUnread(w, r, p, m, "getPrincipal", res, err)
		return
	}
	v := got.Response
	userKeptAt(&shown, got.ETag.Or(etag.Format(v.Version)), m)
	page := ui.UserPage{ID: v.ID.String(), Name: v.DisplayName, Kind: v.Kind, Email: v.Email.Or(""), Subject: v.ExternalSubject.Or(""),
		Issuer: v.ExternalIssuer.Or(""), Status: v.Status, AllCompanies: v.AllCompanies, Agent: userAgentOf(v.AgentProfile),
		Created: v.CreatedAt, Updated: v.UpdatedAt, Done: userDone[r.URL.Query().Get("done")], Refusal: shown.refused,
		SignIn: userSignInOf(v, got.ETag.Or(etag.Format(v.Version)), m, p, shown), Audit: auditLink(m, v.ID)}
	if m.may(permManageAccess) {
		page.Edit, page.AddRole, page.AddCompany = ui.UserEditPath(page.ID), ui.UserRolesNewPath(page.ID), ui.UserCompaniesNewPath(page.ID)
		if v.Status == "active" {
			page.Block = &ui.UserBlockForm{Action: ui.UserBlockPath(page.ID), CSRF: p.CSRF, ETag: got.ETag.Or(etag.Format(v.Version)),
				Key: keptOrNew(shown.key), Reason: shown.reason, ReasonError: shown.reasonError}
		}
	}
	// Said only where the form it filled in is drawn.
	page.Kept = shown.kept == draftUserBlock && page.Block != nil ||
		shown.kept == draftUserUnbind && page.SignIn != nil && page.SignIn.Unbind != nil
	if !s.userGrants(w, r, p, m, v.ID, &page) {
		return
	}
	s.render(w, r, status, ui.UserDocument(s.page(i18n.UserOne, ui.UsersPath, p, m), page))
}

// userKeptAt drops what a draft filled in when the person changed while
// the reader signed in again, and says so: sent at the version read now,
// the block or the binding's removal would act on a person the reader has
// not seen (ADR-0008).
func userKeptAt(shown *userShown, version string, m me) {
	if shown.kept == "" || shown.keptAt == version {
		return
	}
	title := i18n.UserBlockRefused
	if shown.kept == draftUserUnbind {
		title = i18n.UserUnbindRefused
	}
	*shown = userShown{refused: movedMeanwhile(title, m)}
}

// userAgentOf is an agent's profile as the page shows it, nil for none.
func userAgentOf(o gen.OptAgentProfile) *ui.UserAgent {
	a, ok := o.Get()
	if !ok {
		return nil
	}
	out := &ui.UserAgent{Autonomy: a.AutonomyLevel, Type: a.AgentType.Or(""), Model: a.Model, Description: a.Description}
	if b, ok := a.MonthlyBudget.Get(); ok {
		budget := moneyOf(b)
		out.Budget = &budget
	}
	return out
}

// userGrants reads the principal's roles and companies, each named,
// each refused in its own place. ok is false when the answer is already
// written.
func (s *Server) userGrants(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, page *ui.UserPage) bool {
	var ok bool
	if page.Roles, page.RolesRefusal, ok = s.userGrantsOf(w, r, p, m, userRoleGrant, id); !ok {
		return false
	}
	page.Companies, page.CompaniesRefusal, ok = s.userGrantsOf(w, r, p, m, userCompanyGrant, id)
	return ok
}

// userGrantsOf are the principal's grants of a kind, named by the roles
// or the companies the person may read (an id unnamed shows as unknown),
// or the API's refusal in their place. ok is false when the answer is
// already written.
func (s *Server) userGrantsOf(w http.ResponseWriter, r *http.Request, p *person, m me, g userGrantKind, id uuid.UUID) ([]ui.UserGrant,
	*ui.Refusal, bool) {
	ctx := r.Context()
	reads, res, err := s.userGrantList(ctx, g, id)
	if reads == nil {
		op, title, place := "listCompanyAccess", i18n.UserCompaniesRefused, "user-companies-refusal"
		if g.role {
			op, title, place = "listRoleAssignments", i18n.UserRolesRefused, "user-roles-refusal"
		}
		refused, ok := s.inPlace(w, r, p, m, i18n.UserProblems, op, res, err, title, place)
		return nil, refused, ok
	}
	names, today, manage := s.userGrantNames(ctx, m, g, len(reads) > 0), s.now().UTC(), m.may(permManageAccess)
	out := make([]ui.UserGrant, 0, len(reads))
	for _, v := range reads {
		n := names[v.what]
		out = append(out, userGrantOf(n[0], n[1], v.from, v.to, today, userEndLink(manage, g.endPath(v.id.String()))))
	}
	return out, nil, true
}

// userGrantList reads the principal's grants of a kind; reads is nil
// when the API did not give them, with its answer.
func (s *Server) userGrantList(ctx context.Context, g userGrantKind, id uuid.UUID) (reads []userGrantRead, res any, err error) {
	if g.role {
		res, err = s.API.ListRoleAssignments(ctx, gen.ListRoleAssignmentsParams{PrincipalID: gen.NewOptUUID(id),
			PageSize: gen.NewOptInt32(userGrantsSize)})
		if got, ok := res.(*gen.RoleAssignmentPage); ok {
			reads = []userGrantRead{}
			for _, v := range got.Items {
				reads = append(reads, userGrantRead{id: v.ID, what: v.RoleID, from: v.ValidFrom, to: v.ValidTo})
			}
		}
		return reads, res, err
	}
	res, err = s.API.ListCompanyAccess(ctx, gen.ListCompanyAccessParams{PrincipalID: gen.NewOptUUID(id), PageSize: gen.NewOptInt32(userGrantsSize)})
	if got, ok := res.(*gen.CompanyAccessPage); ok {
		reads = []userGrantRead{}
		for _, v := range got.Items {
			reads = append(reads, userGrantRead{id: v.ID, what: v.LegalEntityID, from: v.ValidFrom, to: v.ValidTo})
		}
	}
	return reads, res, err
}

// userGrantNames are the roles' or the companies' names and codes by id
// when need, none otherwise.
func (s *Server) userGrantNames(ctx context.Context, m me, g userGrantKind, need bool) map[uuid.UUID][2]string {
	out := map[uuid.UUID][2]string{}
	if !need {
		return out
	}
	if g.role {
		for id, v := range s.roles(ctx, m, true) {
			out[id] = [2]string{v.Name, v.Code}
		}
		return out
	}
	for id, v := range s.entities(ctx, m) {
		out[id] = [2]string{v.Name, v.Code}
	}
	return out
}

// userEndLink is the way to end a grant for a person who may manage
// access, "" otherwise.
func userEndLink(manage bool, path string) string {
	if !manage {
		return ""
	}
	return path
}

// userGrantOf is a grant as the page shows it on the UTC day today: one
// that has ended has no way to end it.
func userGrantOf(name, code string, from time.Time, to gen.OptDate, today time.Time, end string) ui.UserGrant {
	g := ui.UserGrant{Name: name, Code: code, From: from, State: ui.UserGrantHolds, End: end}
	day := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, time.UTC)
	if t, ok := to.Get(); ok {
		g.To = &t
		if !t.After(day) {
			g.State, g.End = ui.UserGrantEnded, ""
		}
	}
	if g.State == ui.UserGrantHolds && from.After(day) {
		g.State = ui.UserGrantLater
	}
	return g
}

// userBlock blocks the principal with the reason typed: done, its page
// says so; refused (the API's own refusal to block oneself among them),
// the page is read again and drawn with the refusal; a step-up asked
// keeps the reason across the sign-in, back on the page (formRefusal).
func (s *Server) userBlock(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	ifMatch, key, ok := s.formFields(w, r, ui.UserPath(id.String()), i18n.UserBackOne)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	reason := strings.TrimSpace(r.PostForm.Get(ui.FieldUserReason))
	if why := reasonError(reason, true); why != "" {
		// Nothing was sent: the form keeps its key.
		s.showUser(w, r, p, m, id, http.StatusUnprocessableEntity, userShown{reason: reason, reasonError: why, key: key})
		return
	}
	res, err := s.API.BlockPrincipal(r.Context(), &gen.ReasonInput{Reason: reason},
		gen.BlockPrincipalParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	if _, ok := res.(*gen.UpdatePrincipalOKHeaders); ok {
		http.Redirect(w, r, userDonePath(id.String(), "blocked"), http.StatusSeeOther)
		return
	}
	kept := formDraft{Path: ui.UserPath(id.String()), Form: draftUserBlock, Version: ifMatch, Fields: map[string]string{ui.FieldUserReason: reason}}
	if prob, show := s.formRefusal(w, r, p, "blockPrincipal", res, err, kept); show {
		s.showUser(w, r, p, m, id, int(prob.Status), userShown{refused: explainIn(i18n.UserProblems, i18n.UserBlockRefused, prob, m),
			reason: reason})
	}
}
