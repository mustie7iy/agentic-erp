package web

import (
	"context"
	"slices"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// Who decides a request (ADR-0052 §7): each step names the role whose
// holders may approve it (ApprovalStep.role_id). A person who may read
// the tenant's roles and their grants (listRoles and listRoleAssignments,
// both identity.access.read) sees each step's role by its name and, for
// the step awaiting decisions, the people who hold that role today; any
// other person sees "an approver", never the role's id. Two reads at most,
// whatever the number of steps: the roles once, and the current step's
// role's grants once. Holding the role is not all an approval needs (the
// decide permission and the object type's approval permission besides,
// which only the API checks), so the page says who holds the role, not
// who will approve.

const (
	// rolesPageSize is listRoles' largest page: a tenant's roles in one
	// read. A role beyond it is "an approver".
	rolesPageSize = 500
	// holdersPageSize is the grants read of the current step's role, and
	// maxHolders the holders named; the others are "and others".
	holdersPageSize = 50
	maxHolders      = 10
)

// deciders is who decides a request, as far as the person may read it.
type deciders struct {
	roles   map[uuid.UUID]gen.Role // nil when not read
	holders []uuid.UUID            // the current step's role's holders the page names
	more    bool                   // holders beyond those named
	read    bool                   // the holders were read
}

// roles are the tenant's roles by id, read once when need and the person
// may read them; nil otherwise, or when the API refused (logged): every
// step is then "an approver".
func (s *Server) roles(ctx context.Context, m me, need bool) map[uuid.UUID]gen.Role {
	if !need || !m.may(permReadAccess) {
		return nil
	}
	res, err := s.API.ListRoles(ctx, gen.ListRolesParams{PageSize: gen.NewOptInt32(rolesPageSize)})
	page, ok := res.(*gen.RolePage)
	if !ok {
		s.Log.WarnContext(ctx, "web: roles could not be read", unanswered("listRoles", res, err)...)
		return nil
	}
	out := make(map[uuid.UUID]gen.Role, len(page.Items))
	for _, r := range page.Items {
		out[r.ID] = r
	}
	return out
}

// decidersOf reads the request's roles and, while it is pending, the
// people who hold its current step's role today (the API's day, UTC),
// but the requester, who never decides their own request, and who
// approved it already, as a person approves a request once
// (approveApprovalRequest). A role known inactive has no holder to read:
// no one may approve its step.
func (s *Server) decidersOf(ctx context.Context, m me, a gen.ApprovalRequest) deciders {
	d := deciders{roles: s.roles(ctx, m, true)}
	st, ok := currentStep(a)
	if !ok || a.Status != "pending" || !m.may(permReadAccess) {
		return d
	}
	if r, known := d.roles[st.RoleID]; known && r.Status != "active" {
		return d
	}
	res, err := s.API.ListRoleAssignments(ctx, gen.ListRoleAssignmentsParams{RoleID: gen.NewOptUUID(st.RoleID),
		ValidOn: gen.NewOptDate(s.now().UTC()), PageSize: gen.NewOptInt32(holdersPageSize)})
	page, ok := res.(*gen.RoleAssignmentPage)
	if !ok {
		s.Log.WarnContext(ctx, "web: a role's holders could not be read", unanswered("listRoleAssignments", res, err)...)
		return d
	}
	left := []uuid.UUID{a.RequesterID}
	for _, dec := range a.Decisions {
		if dec.Decision == "approve" {
			left = append(left, dec.ActorID)
		}
	}
	d.read, d.more = true, page.NextPageToken.Or("") != ""
	for _, g := range page.Items {
		if slices.Contains(left, g.PrincipalID) || slices.Contains(d.holders, g.PrincipalID) {
			continue
		}
		if len(d.holders) == maxHolders {
			d.more = true
			break
		}
		d.holders = append(d.holders, g.PrincipalID)
	}
	return d
}

// currentStep is the request's step awaiting decisions.
func currentStep(a gen.ApprovalRequest) (gen.ApprovalStep, bool) {
	i := slices.IndexFunc(a.Steps, func(st gen.ApprovalStep) bool { return st.StepNo == a.CurrentStep })
	if i < 0 {
		return gen.ApprovalStep{}, false
	}
	return a.Steps[i], true
}

// roleName is the role's name, "" when it was not read ("an approver").
func roleName(roles map[uuid.UUID]gen.Role, id uuid.UUID) string { return roles[id].Name }

// steps are the request's steps as its page shows them: each by its role,
// the current one marked with its role's holders when they were read.
func (d deciders) steps(a gen.ApprovalRequest, names map[uuid.UUID]ui.Name) []ui.Step {
	out := make([]ui.Step, 0, len(a.Steps))
	for _, st := range a.Steps {
		step := ui.Step{No: st.StepNo, Required: st.Required, Approvals: st.Approvals, Current: a.Status == "pending" && st.StepNo == a.CurrentStep,
			Role: roleName(d.roles, st.RoleID)}
		if r, known := d.roles[st.RoleID]; known && r.Status != "active" {
			step.Inactive = true
		}
		if step.Current && d.read {
			h := &ui.Holders{More: d.more}
			for _, id := range d.holders {
				// A name the API did not give is one of the others: a
				// list of "Unknown" would say nothing.
				if n := names[id]; n.Text != "" {
					h.Names = append(h.Names, n)
				} else {
					h.More = true
				}
			}
			step.Holders = h
		}
		out = append(out, step)
	}
	return out
}

// pending reports whether any of the requests is pending: a list reads
// the roles only for those, whose current step it names.
func pending(reqs []gen.ApprovalRequest) bool {
	return slices.ContainsFunc(reqs, func(a gen.ApprovalRequest) bool { return a.Status == "pending" })
}
