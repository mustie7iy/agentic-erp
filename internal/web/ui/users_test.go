package ui

import (
	"net/url"
	"strings"
	"testing"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// userComponents are the lane users's screens and their parts, with the
// variants their branches need: components() takes them in, so
// TestComponentsRender runs every write's error path.
func userComponents() map[string]templ.Component {
	r := refusal()
	return map[string]templ.Component{
		"Users":                 Users(signedIn(), userListOf(true)),
		"users plain":           usersPage(userListOf(false)),
		"users invalid":         usersPage(UserList{Invalid: true}),
		"users refused":         usersPage(UserList{Refusal: &r}),
		"UserDocument":          UserDocument(signedIn(), userPageOf(true)),
		"user plain":            userPage(userPageOf(false)),
		"user refused grants":   userPage(UserPage{Kind: "robot", Status: "archived", RolesRefusal: &r, CompaniesRefusal: &r}),
		"UserFormPage":          UserFormPage(signedIn(), userFormOf(false, true)),
		"user form plain":       userFormPage(userFormOf(false, false)),
		"user form edit":        userFormPage(userFormOf(true, true)),
		"user form edit person": userFormPage(UserForm{Edit: true, Kind: "human", Name: "Jane", Values: map[string]string{}}),
		"user form barred":      userFormPage(UserForm{Barred: true}),
		"user form picked":      userFormPage(laUserPicked()),
		"UserGrantFormPage":     UserGrantFormPage(signedIn(), userGrantFormOf(true, true)),
		"user grant company":    userGrantFormPage(userGrantFormOf(false, false)),
		"user grant typed":      userGrantFormPage(UserGrantForm{Role: true, Person: "Jane", Back: "/users/1"}),
		"user grant barred":     userGrantFormPage(UserGrantForm{Barred: true}),
		"UserEndFormPage":       UserEndFormPage(signedIn(), userEndFormOf(true, true)),
		"user end company":      userEndFormPage(userEndFormOf(false, false)),
		"user end ended": userEndFormPage(UserEndForm{Ended: true, Person: "Jane", Back: "/users/1",
			Grant: UserGrant{State: UserGrantEnded, From: day}}),
		"user end barred": userEndFormPage(UserEndForm{Barred: true, Role: true}),
	}
}

// userListOf is the list: a person and an agent with a next page, the
// tabs and the way to a new one, or one row alone.
func userListOf(full bool) UserList {
	row := UserRow{Path: "/users/1", Name: "Jane Doe", Kind: "human", Email: "jane@example.com", Status: "active", Created: day}
	if !full {
		return UserList{Kind: "human", Status: "active", Rows: []UserRow{row}}
	}
	agent := UserRow{Path: "/users/2", Name: "Clerk bot", Kind: "agent", Status: "suspended", AllCompanies: true, Created: day}
	return UserList{Kind: "agent", Status: UserAll, Rows: []UserRow{row, agent}, More: "/users?page=t", New: "/users/new",
		Tabs: []StatusTab{{Label: i18n.UserKindHuman, Path: "/users?kind=human"}, {Label: i18n.UserKindAgent, Path: "/users?kind=agent",
			Current: true}}}
}

// userPageOf is a principal's page: an agent with its profile, its
// block, roles and companies in every state, or a bare person.
func userPageOf(full bool) UserPage {
	u := UserPage{ID: "1", Name: "Jane Doe", Kind: "human", Status: "active", Created: day, Updated: day, SignIn: &UserSignIn{}}
	if !full {
		return u
	}
	r := refusal()
	budget := Money{Amount: "500.00", Currency: "EUR"}
	u.Kind, u.Name, u.SignIn, u.AllCompanies = "agent", "Clerk bot", nil, true
	u.Email, u.Subject, u.Issuer = "bot@example.com", "sub-1", "https://idp"
	u.Agent = &UserAgent{Autonomy: 1, Type: "ap_exceptions", Model: "erp-default", Description: "Matches invoices", Budget: &budget}
	u.Done, u.Refusal, u.Audit = i18n.UserDoneCreated, &r, "/reports/audit?object=1"
	u.Edit, u.AddRole, u.AddCompany = "/users/1/edit", "/users/1/roles/new", "/users/1/companies/new"
	u.Block = &UserBlockForm{Action: "/users/1/block", CSRF: "c", ETag: `"3"`, Key: "k", ReasonError: i18n.ActionReasonNeeded}
	later := day.AddDate(0, 1, 0)
	u.Roles = []UserGrant{{Name: "Accountant", Code: "ACC", From: day, State: UserGrantHolds, End: "/role-assignments/a1/end"},
		{From: day, To: &later, State: UserGrantEnded}}
	u.Companies = []UserGrant{{Name: "Acme GmbH", Code: "2000", From: later, State: UserGrantLater, End: "/company-access/c1/end"}}
	return u
}

// userFormOf is the form of a new principal or of a change: an agent's,
// holding errors and a refusal, or fresh.
func userFormOf(edit, full bool) UserForm {
	f := UserForm{Edit: edit, Action: "/users/new", Back: "/users", CSRF: "c", ETag: `"3"`, Key: "k",
		Values: map[string]string{FieldUserKind: "human"}}
	if edit {
		f.Action, f.Back, f.Name, f.Kind = "/users/1/edit", "/users/1", "Clerk bot", "agent"
	}
	if !full {
		return f
	}
	r := refusal()
	f.Refusal = &r
	f.Values = map[string]string{FieldUserKind: "agent", FieldUserName: "Clerk bot", FieldUserAll: "true", FieldUserAutonomy: "2",
		FieldUserAgentType: "tax", FieldUserModel: "erp-default"}
	f.Errors = map[string]FormSaid{FieldUserEmail: {Key: i18n.UserEmailInvalid}, FieldUserAbout: {Key: i18n.UserAboutNeeded}}
	return f
}

// userGrantFormOf is a grant's form, a role's or a company's: with
// options, errors and a refusal, or fresh with no option to choose.
func userGrantFormOf(role, full bool) UserGrantForm {
	f := UserGrantForm{Role: role, Person: "Jane Doe", Back: "/users/1", Action: "/users/1/roles/new", CSRF: "c", Key: "k",
		Options: []Option{}, Values: map[string]string{}}
	if !role {
		f.Action = "/users/1/companies/new"
	}
	if !full {
		return f
	}
	r := refusal()
	f.Refusal, f.Options = &r, []Option{{Value: "r1", Text: "ACC Accountant", Selected: true}, {Value: "r2", Text: "AP Payables"}}
	f.Values = map[string]string{FieldUserRole: "r1", FieldUserFrom: "2026-01-01"}
	f.Errors = map[string]FormSaid{FieldUserFrom: {Key: i18n.AccessRoleProblemBackdated, Code: "identity.backdated_grant"}}
	return f
}

// userEndFormOf is an end's form, a role's or a company's: refused with
// the day wrong, or fresh.
func userEndFormOf(role, full bool) UserEndForm {
	f := UserEndForm{Role: role, Person: "Jane Doe", Back: "/users/1", Action: "/role-assignments/a1/end", CSRF: "c", ETag: `"3"`, Key: "k",
		Until: "2026-12-14", Grant: UserGrant{Name: "Accountant", Code: "ACC", From: day, State: UserGrantHolds}}
	if !role {
		f.Action = "/company-access/c1/end"
	}
	if !full {
		return f
	}
	r := refusal()
	f.Refusal, f.UntilError = &r, FormSaid{Key: i18n.AccessRoleProblemEnd, Code: "identity.invalid_end"}
	return f
}

// TestUserForms: each form posts what its operation needs: the CSRF
// token first, a change's If-Match and its own idempotency key, and the
// fields the person fills; the block's and the end's buttons are the
// dangerous kind.
func TestUserForms(t *testing.T) {
	agent := " autonomy_level agent_type model description budget budget_currency"
	for name, tc := range map[string]struct {
		form           templ.Component
		fields, button string
		danger         bool
	}{
		"new": {userFormPage(userFormOf(false, false)), "csrf_token idempotency_key kind display_name email external_subject all_companies" + agent,
			"user-save", false},
		"edit": {userFormPage(userFormOf(true, false)), "csrf_token if_match idempotency_key kind display_name email all_companies" + agent,
			"user-save", false},
		"block": {userPage(userPageOf(true)), "csrf_token if_match idempotency_key reason", "user-block-button", true},
		"role":  {userGrantFormPage(userGrantFormOf(true, false)), "csrf_token idempotency_key role_id valid_from valid_to", "user-grant-save", false},
		"company": {userGrantFormPage(userGrantFormOf(false, false)), "csrf_token idempotency_key legal_entity_id valid_from valid_to",
			"user-grant-save", false},
		"end": {userEndFormPage(userEndFormOf(true, false)), "csrf_token if_match idempotency_key valid_to", "user-end-save", true},
	} {
		t.Run(name, func(t *testing.T) {
			form := find(parse(t, locale(t), tc.form), "form")
			if got, _ := attr(form, "method"); got != "post" {
				t.Errorf("method: got %q, want post", got)
			}
			names, values := formFields(form)
			if got := strings.Join(names, " "); got != tc.fields {
				t.Errorf("fields: got %q, want %q", got, tc.fields)
			}
			if values[CSRFField] != "c" || values[FieldIdempotency] != "k" {
				t.Errorf("hidden fields: got %v, want the token and the key", values)
			}
			if got, has := values[FieldIfMatch]; has && got != `"3"` {
				t.Errorf("If-Match: got %q, want the version read", got)
			}
			button := find(form, "button")
			if got, _ := attr(button, "id"); got != tc.button {
				t.Errorf("button: got id %q, want %q", got, tc.button)
			}
			if got, _ := attr(button, "class"); strings.Contains(got, "erp-btn--danger") != tc.danger {
				t.Errorf("button: got class %q, want the dangerous kind %v", got, tc.danger)
			}
		})
	}
}

// TestUserPageShows: an agent's page says what was done, shows its
// profile and budget, its grants with their states and ends, and the ways
// to grant more; a bare person's page offers nothing to change and says
// how a person comes to sign in.
func TestUserPageShows(t *testing.T) {
	got := markup(t, userPage(userPageOf(true)))
	for _, want := range []string{"The user was created.", "Agent profile", "erp-default", "500.00", "ap_exceptions", "Holds", "Ended",
		"Starts later", "Unknown", `href="/role-assignments/a1/end"`, `href="/company-access/c1/end"`, `href="/users/1/roles/new"`,
		`href="/users/1/companies/new"`, `href="/users/1/edit"`, "Every company"} {
		if !strings.Contains(got, want) {
			t.Errorf("the agent's page: got no %q in %s", want, got)
		}
	}
	plain := markup(t, userPage(userPageOf(false)))
	if strings.Contains(plain, `href="/users/1/`) || strings.Contains(plain, `id="user-block"`) || !strings.Contains(plain, `id="user-sign-in"`) {
		t.Errorf("a reader's page of a person: got %s", plain)
	}
}

// TestUserListShows: the list shows its kind tabs, a status the workspace
// does not know as written and the next page; its filter keeps the kind.
func TestUserListShows(t *testing.T) {
	got := markup(t, usersPage(userListOf(true)))
	for _, want := range []string{"suspended", `href="/users?page=t"`, `href="/users/new"`, `name="kind"`, `value="agent"`,
		`href="/users?kind=human"`} {
		if !strings.Contains(got, want) {
			t.Errorf("the list: got no %q in %s", want, got)
		}
	}
}

// TestUserGrantFormShows: the grant's form offers its choices, the one
// chosen selected, and says what is wrong first; with the list unread it
// asks for the id typed.
func TestUserGrantFormShows(t *testing.T) {
	got := markup(t, userGrantFormPage(userGrantFormOf(true, true)))
	for _, want := range []string{`<option selected value="r1">`, "AP Payables", `id="user-grant-errors"`, "A grant cannot start in the past: the access history must stay as it was."} {
		if !strings.Contains(got, want) {
			t.Errorf("the form: got no %q in %s", want, got)
		}
	}
	typed := markup(t, userGrantFormPage(UserGrantForm{Role: true, Person: "Jane", Back: "/users/1"}))
	if strings.Contains(typed, "<select") {
		t.Errorf("roles unread: got a choice, want the id typed in %s", typed)
	}
}

// TestUserSignInShows: a bound person's page offers the binding anew and
// its removal, a danger with its reason; an unbound one's, the binding.
func TestUserSignInShows(t *testing.T) {
	u := userPageOf(false)
	u.SignIn = &UserSignIn{Bound: true, Bind: "/users/1/binding", Unbind: &UserBlockForm{Action: "/users/1/unbind", CSRF: "c", ETag: `"3"`,
		Key: "k", ReasonError: i18n.ActionReasonNeeded}}
	got := markup(t, userPage(u))
	for _, want := range []string{`href="/users/1/binding"`, "Replace the binding", `action="/users/1/unbind"`, `id="user-unbind-button"`,
		`name="reason"`, `value="&#34;3&#34;"`} {
		if !strings.Contains(got, want) {
			t.Errorf("a bound person: got no %q in %s", want, got)
		}
	}
	u.SignIn = &UserSignIn{Bind: "/users/1/binding"}
	got = markup(t, userPage(u))
	if !strings.Contains(got, "Bind to an identity provider") || strings.Contains(got, "/unbind") {
		t.Errorf("an unbound person: got %s, want the binding and no removal", got)
	}
}

// TestUserBindingFormShows: the binding's form offers the active
// providers, the one chosen selected, and says what is wrong first; with
// the providers unread it asks for the id typed; a tenant without one is
// told so with no form; a person who may not bind people gets no form.
func TestUserBindingFormShows(t *testing.T) {
	f := UserBindingForm{Person: "Jane", Back: "/users/1", Issuer: "https://old", Subject: "jane", Action: "/users/1/binding", CSRF: "c",
		ETag: `"3"`, Key: "k", Options: []Option{{Value: "p1", Text: "https://idp", Selected: true}},
		Values: map[string]string{FieldUserBindSubject: ""}, Errors: map[string]FormSaid{FieldUserBindSubject: {Key: i18n.UserBindSubjectNeeded}}}
	got := markup(t, userBindingFormPage(f))
	for _, want := range []string{`<option selected value="p1">`, "https://idp", "https://old", `id="user-bind-errors"`, `name="if_match"`} {
		if !strings.Contains(got, want) {
			t.Errorf("the form: got no %q in %s", want, got)
		}
	}
	f.Options = nil
	if typed := markup(t, userBindingFormPage(f)); strings.Contains(typed, "<select") {
		t.Errorf("providers unread: got a choice, want the id typed in %s", typed)
	}
	f.Options = []Option{}
	if none := markup(t, userBindingFormPage(f)); !strings.Contains(none, `id="user-no-provider"`) || strings.Contains(none, "<form") {
		t.Errorf("no provider: got %s, want the notice and no form", none)
	}
	if barred := markup(t, userBindingFormPage(UserBindingForm{Barred: true})); strings.Contains(barred, "<form") || !strings.Contains(barred, `id="barred"`) {
		t.Errorf("barred: got %s", barred)
	}
}

// TestUserPathsBuilt: a principal's forms and the list filtered are their
// addresses, empty filters left out.
func TestUserPathsBuilt(t *testing.T) {
	for got, want := range map[string]string{
		UserEditPath("1"):    "/users/1/edit",
		UserBlockPath("1"):   "/users/1/block",
		UserBindingPath("1"): "/users/1/binding",
		UserUnbindPath("1"):  "/users/1/unbind",
		UsersFor(url.Values{FieldUserKind: {"agent"}, FieldStatus: {""}}): "/users?kind=agent",
	} {
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}
