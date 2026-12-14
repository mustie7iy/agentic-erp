package web

import (
	"net/http"
	"slices"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The principals' list (listPrincipals): people first, agents and
// services a tab each, active ones until another status is chosen, by
// name. A person sees their own row as any other.

// userStatuses are the status filter's values, active first (the list's
// default) and every status last.
var userStatuses = []string{"active", "blocked", "deprovisioned", ui.UserAll}

// userKindLabels are the kinds' tabs' labels.
var userKindLabels = map[string]i18n.Key{"human": i18n.UserKindHuman, "agent": i18n.UserKindAgent, "service": i18n.UserKindService}

// userList is a page of the principals of a kind and status, by name.
func (s *Server) userList(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	q := r.URL.Query()
	l := ui.UserList{Kind: q.Get(ui.FieldUserKind), Status: q.Get(ui.FieldStatus)}
	if l.Kind == "" {
		l.Kind = ui.UserKinds[0]
	}
	if l.Status == "" {
		l.Status = userStatuses[0]
	}
	for _, k := range ui.UserKinds {
		l.Tabs = append(l.Tabs, ui.StatusTab{Label: userKindLabels[k], Path: ui.UsersFor(with(q, ui.FieldUserKind, k)), Current: k == l.Kind})
	}
	if m.may(permManageAccess) {
		l.New = ui.NewUserPath
	}
	status := http.StatusOK
	if l.Invalid = !slices.Contains(ui.UserKinds, l.Kind) || !slices.Contains(userStatuses, l.Status); l.Invalid {
		status = http.StatusBadRequest
	} else {
		params := gen.ListPrincipalsParams{Kind: gen.NewOptString(l.Kind), PageSize: gen.NewOptInt32(userPageSize),
			OrderBy: gen.NewOptString("display_name")}
		if l.Status != ui.UserAll {
			params.Status = gen.NewOptString(l.Status)
		}
		setString(&params.PageToken, q.Get(ui.FieldPage))
		res, err := s.API.ListPrincipals(r.Context(), params)
		if page, ok := res.(*gen.PrincipalPage); ok {
			l.Rows, l.More = userRows(page.Items), nextList(ui.UsersFor, q, page.NextPageToken)
		} else {
			prob, show := s.refusal(w, r, p, "listPrincipals", res, err)
			if !show {
				return
			}
			l.Refusal, status = explainIn(i18n.UserProblems, i18n.UserRefused, prob, m), int(prob.Status)
		}
	}
	s.render(w, r, status, ui.Users(s.page(i18n.UserTitle, ui.UsersPath, p, m), l))
}

// userRows are a page of principals as the list shows them.
func userRows(items []gen.Principal) []ui.UserRow {
	out := make([]ui.UserRow, 0, len(items))
	for _, u := range items {
		out = append(out, ui.UserRow{Path: ui.UserPath(u.ID.String()), Name: u.DisplayName, Kind: u.Kind, Email: u.Email.Or(""),
			Status: u.Status, AllCompanies: u.AllCompanies, Created: u.CreatedAt})
	}
	return out
}
