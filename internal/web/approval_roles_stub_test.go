package web

import (
	"fmt"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// rolesStub is a request of two steps, its first approved by Ann and its
// second, decided by the Treasurer role, awaiting decisions; the
// Treasurer is held by the requester, by Ann, by Bo twice over and by
// Cy, whose name the API does not give; the roles and the grants answer
// as roles and grants say.
type rolesStub struct {
	req                    gen.ApprovalRequest
	approver, treasurer    uuid.UUID
	requester, ann, bo, cy uuid.UUID
}

func newRolesStub() rolesStub {
	rs := rolesStub{approver: uuid.New(), treasurer: uuid.New(), requester: uuid.New(), ann: uuid.New(), bo: uuid.New(), cy: uuid.New()}
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	rs.req = gen.ApprovalRequest{ID: uuid.New(), Version: 1, CreatedAt: at, UpdatedAt: at, ObjectType: "new_kind", ObjectID: uuid.New(), Title: "Unblock",
		RequesterID: rs.requester, Status: "pending", CurrentStep: 2,
		Steps:     []gen.ApprovalStep{{StepNo: 1, RoleID: rs.approver, Required: 1, Approvals: 1}, {StepNo: 2, RoleID: rs.treasurer, Required: 2, Approvals: 0}},
		Decisions: []gen.Decision{{ID: uuid.New(), StepNo: 1, ActorID: rs.ann, Decision: "approve", DecidedAt: at}}}
	return rs
}

func (rs rolesStub) roles(t *testing.T, treasurer string) http.HandlerFunc {
	t.Helper()
	return answerOf(t, &gen.RolePage{Items: []gen.Role{{ID: rs.approver, Version: 1, Code: "APPROVER", Name: "Approver", Status: "active", PermissionCodes: []string{}},
		{ID: rs.treasurer, Version: 1, Code: "TREASURER", Name: "Treasurer", Status: treasurer, PermissionCodes: []string{}}}})
}

func (rs rolesStub) grants(t *testing.T, next string, holders ...uuid.UUID) http.HandlerFunc {
	t.Helper()
	page := &gen.RoleAssignmentPage{}
	for _, h := range holders {
		page.Items = append(page.Items, gen.RoleAssignment{ID: uuid.New(), PrincipalID: h, RoleID: rs.treasurer})
	}
	if next != "" {
		page.NextPageToken = gen.NewOptString(next)
	}
	return answerOf(t, page)
}

func (rs rolesStub) names(t *testing.T) http.HandlerFunc {
	t.Helper()
	return answerOf(t, &gen.PrincipalNames{Items: []gen.PrincipalName{{ID: rs.requester, DisplayName: "Rita", Kind: "human"},
		{ID: rs.ann, DisplayName: "Ann", Kind: "human"}, {ID: rs.bo, DisplayName: "Bo", Kind: "human"}}})
}

// TestRequestDeciders: a request's page names each step's role and, for
// the step awaiting decisions, who holds its role today but the requester
// and who approved already, as far as the person may read the roles and
// their grants (identity.access.read); otherwise "an approver", never a
// role's id. The roles are read once for every step, the grants once for
// the current step's role, today's.
func TestRequestDeciders(t *testing.T) {
	t.Parallel()
	rs := newRolesStub()
	many := []uuid.UUID{rs.requester, rs.ann, rs.bo, rs.bo, rs.cy}
	for range maxHolders { // ten holders more: beyond the ten the page names
		many = append(many, uuid.New())
	}
	for name, tc := range map[string]struct {
		perms   []string
		roles   http.HandlerFunc
		grants  http.HandlerFunc
		want    []string
		notWant []string
		calls   []string // the calls made besides me, the request and the names
		log     string
	}{
		"roles and holders readable": {[]string{permReadAccess}, rs.roles(t, "active"), rs.grants(t, "", rs.requester, rs.ann, rs.bo, rs.bo, rs.cy),
			[]string{"Step 2 of 2 · decided by Treasurer", "Step 1 · Decided by Approver · Approvals: 1 of 1",
				"Step 2 · Decided by Treasurer · Approvals: 0 of 2 · Held today by Bo and others Current step"},
			[]string{"Rita,", "Ann,", "Bo, Bo"}, []string{"/v1/roles", "/v1/role-assignments"}, ""},
		"more holders than named": {[]string{permReadAccess}, rs.roles(t, "active"), rs.grants(t, "", many...),
			[]string{"Held today by Bo and others"}, nil, []string{"/v1/roles", "/v1/role-assignments"}, ""},
		"holders on a next page": {[]string{permReadAccess}, rs.roles(t, "active"), rs.grants(t, "t2", rs.bo),
			[]string{"Held today by Bo and others"}, nil, []string{"/v1/roles", "/v1/role-assignments"}, ""},
		"no one else holds it": {[]string{permReadAccess}, rs.roles(t, "active"), rs.grants(t, "", rs.requester, rs.ann),
			[]string{"Decided by Treasurer · Approvals: 0 of 2 · No one else holds this role today Current step"}, []string{"Held today"},
			[]string{"/v1/roles", "/v1/role-assignments"}, ""},
		"the role inactive": {[]string{permReadAccess}, rs.roles(t, "inactive"), nil,
			[]string{"Decided by Treasurer · Approvals: 0 of 2 · The role is inactive: no one can approve this step Current step"}, []string{"Held today"},
			[]string{"/v1/roles"}, ""},
		"roles not readable": {nil, nil, nil,
			[]string{"Step 2 of 2 · decided by an approver", "Step 1 · Decided by an approver · Approvals: 1 of 1",
				"Step 2 · Decided by an approver · Approvals: 0 of 2 Current step"},
			[]string{rs.treasurer.String(), rs.approver.String(), "Held today", "No one else"}, nil, ""},
		"roles refused, holders read": {[]string{permReadAccess}, answer(503, problemJSON(503, "platform.unavailable")), rs.grants(t, "", rs.bo),
			[]string{"Step 2 · Decided by an approver · Approvals: 0 of 2 · Held today by Bo Current step"}, []string{rs.treasurer.String()},
			[]string{"/v1/roles", "/v1/role-assignments"}, "roles could not be read"},
		"holders refused": {[]string{permReadAccess}, rs.roles(t, "active"), answer(403, problemJSON(403, "identity.permission_missing")),
			[]string{"Step 2 · Decided by Treasurer · Approvals: 0 of 2 Current step"}, []string{"Held today", "No one else"},
			[]string{"/v1/roles", "/v1/role-assignments"}, "a role's holders could not be read"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var (
				mu    sync.Mutex
				calls []string
			)
			seen := func(h http.HandlerFunc) http.HandlerFunc {
				return func(w http.ResponseWriter, r *http.Request) {
					mu.Lock()
					calls = append(calls, r.URL.Path)
					mu.Unlock()
					if r.URL.Path == "/v1/role-assignments" {
						if got, want := r.URL.Query().Get("role_id"), rs.treasurer.String(); got != want {
							t.Errorf("the grants: of role %q, want the current step's %q", got, want)
						}
						if got := r.URL.Query().Get("valid_on"); got == "" {
							t.Error("the grants: not of today")
						}
					}
					h(w, r)
				}
			}
			routes := map[string]http.HandlerFunc{"GET /v1/me": answer(200, meJSON(append([]string{permReadApprovals}, tc.perms...)...)),
				"GET /v1/approval-requests/": answerOf(t, &rs.req), "GET /v1/principal-names": rs.names(t)}
			if tc.roles != nil {
				routes["GET /v1/roles"] = seen(tc.roles)
			}
			if tc.grants != nil {
				routes["GET /v1/role-assignments"] = seen(tc.grants)
			}
			s, b, _ := stubStack(t, &stubbed{routes: routes})
			r := b.get(requestPath(rs.req.ID))
			if r.status != http.StatusOK {
				t.Fatalf("got %d: %s", r.status, r.body)
			}
			main := r.page(t).mainText()
			holds(t, name, main, tc.want...)
			for _, no := range tc.notWant {
				if strings.Contains(main, no) {
					t.Errorf("got %q, want no %q in it", main, no)
				}
			}
			mu.Lock()
			defer mu.Unlock()
			if fmt.Sprint(calls) != fmt.Sprint(tc.calls) {
				t.Errorf("calls: got %v, want %v", calls, tc.calls)
			}
			if tc.log != "" && !strings.Contains(s.logs.String(), tc.log) {
				t.Errorf("logs: got %q, want %q in them", s.logs.String(), tc.log)
			}
		})
	}
}

// TestRequestDecidersClosed: a request no longer pending, or whose
// current step the API does not list, reads no holders: no one decides
// it now.
func TestRequestDecidersClosed(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(*gen.ApprovalRequest){
		"approved":        func(a *gen.ApprovalRequest) { a.Status = "approved" },
		"no current step": func(a *gen.ApprovalRequest) { a.CurrentStep = 3 },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			rs := newRolesStub()
			change(&rs.req)
			routes := map[string]http.HandlerFunc{"GET /v1/me": answer(200, meJSON(permReadApprovals, permReadAccess)),
				"GET /v1/approval-requests/": answerOf(t, &rs.req), "GET /v1/principal-names": rs.names(t), "GET /v1/roles": rs.roles(t, "active")}
			_, b, _ := stubStack(t, &stubbed{routes: routes})
			r := b.get(requestPath(rs.req.ID))
			if r.status != http.StatusOK {
				t.Fatalf("got %d: %s", r.status, r.body)
			}
			main := r.page(t).mainText()
			holds(t, name, main, "Step 1 · Decided by Approver · Approvals: 1 of 1", "Step 2 · Decided by Treasurer · Approvals: 0 of 2")
			if strings.Contains(main, "Held today") || strings.Contains(main, "Current step") {
				t.Errorf("got %q, want no holders and no current step", main)
			}
		})
	}
}

// TestInboxRoles: a list names the role deciding each pending request's
// current step, reading the roles once, and only when it holds a pending
// request and the person may read them.
func TestInboxRoles(t *testing.T) {
	t.Parallel()
	rs := newRolesStub()
	closed := rs.req
	closed.ID, closed.Status = uuid.New(), "approved"
	for name, tc := range map[string]struct {
		perms []string
		items []gen.ApprovalRequest
		want  string
		roles int
	}{
		"pending, roles readable":     {[]string{permReadAccess}, []gen.ApprovalRequest{rs.req, closed}, "Step 2 of 2 · Treasurer", 1},
		"pending, roles not readable": {nil, []gen.ApprovalRequest{rs.req}, "Step 2 of 2 · an approver", 0},
		"none pending":                {[]string{permReadAccess}, []gen.ApprovalRequest{closed}, "Step 2 of 2", 0},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var roles atomic.Int32
			routes := map[string]http.HandlerFunc{"GET /v1/me": answer(200, meJSON(append([]string{permReadApprovals}, tc.perms...)...)),
				"GET /v1/approval-requests": answerOf(t, &gen.ApprovalRequestPage{Items: tc.items}), "GET /v1/principal-names": rs.names(t),
				"GET /v1/roles": func(w http.ResponseWriter, r *http.Request) { roles.Add(1); rs.roles(t, "active")(w, r) }}
			_, b, _ := stubStack(t, &stubbed{routes: routes})
			r := b.get(ui.ListPath(ui.ApprovalsPath, map[string][]string{ui.FieldView: {ui.ViewMine}}))
			if r.status != http.StatusOK {
				t.Fatalf("got %d: %s", r.status, r.body)
			}
			main := r.page(t).mainText()
			holds(t, name, main, tc.want)
			if tc.roles == 0 && strings.Contains(main, "Treasurer") {
				t.Errorf("got %q, want no role named", main)
			}
			if got := int(roles.Load()); got != tc.roles {
				t.Errorf("roles read: got %d, want %d", got, tc.roles)
			}
		})
	}
}
