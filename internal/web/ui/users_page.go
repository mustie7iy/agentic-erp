package ui

import (
	"strconv"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// UserDocument is a principal's page on the document template (SAP's
// SU01: a user with its roles and organisational access): who it is, its
// status, its agent profile, its block first, its roles and its
// companies, each with its period and the way to end it, and its audit
// history. A person's page says how one created here comes to sign in.
func UserDocument(s Shell, u UserPage) templ.Component {
	return Screen(s, userPage(u))
}

// userPage fills the document.
func userPage(u UserPage) ds.DocumentPage {
	p := ds.DocumentPage{
		Header: ds.PageHeader{
			Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.UserTitle), Href: UsersPath}, {Label: ds.Raw(u.Name)}},
			Title:      ds.M(i18n.UserOne), Sub: ds.Raw(u.Name), Status: userStatus(u.Status), Facts: ds.Facts{Items: userFacts(u)},
		},
		Notice: doneOrRefused("user-done", u.Done, u.Refusal),
		Body:   ds.Group(userCards(u)...),
	}
	var actions []templ.Component
	if u.Edit != "" {
		actions = append(actions, ds.Button{Label: ds.M(i18n.UserEditButton), Href: u.Edit, Icon: "edit", Attrs: templ.Attributes{"id": "user-edit"}})
	}
	if u.Audit != "" {
		actions = append(actions, ds.Button{Label: ds.M(i18n.AuditLink), Href: u.Audit, Icon: "history"})
	}
	if len(actions) > 0 {
		p.Header.Actions = ds.Group(actions...)
	}
	return p
}

// userFacts are who the principal is: its kind, e-mail, sign-in subject
// and provider, companies, creation and last change.
func userFacts(u UserPage) []ds.Fact {
	return []ds.Fact{{Label: ds.M(i18n.UserKind), Value: userKind(u.Kind)}, {Label: ds.M(i18n.UserEmail), Value: userData(u.Email)},
		{Label: ds.M(i18n.UserSubject), Value: codeOrNone(u.Subject)}, {Label: ds.M(i18n.UserIssuer), Value: codeOrNone(u.Issuer)},
		{Label: ds.M(i18n.UserCompanies), Value: userCompanies(u.AllCompanies)}, {Label: ds.M(i18n.UserCreated), Value: ds.DateTime(u.Created)},
		{Label: ds.M(i18n.UserUpdated), Value: ds.DateTime(u.Updated)}}
}

// userCards are the page's sections: its block first (polish 2), how a
// person signs in, the agent's profile, its roles and its companies.
func userCards(u UserPage) []templ.Component {
	cards := []templ.Component{userActions(u)}
	if u.SignIn {
		cards = append(cards, ds.Message{ID: "user-sign-in", Title: ds.M(i18n.UserSignInTitle), Body: ds.M(i18n.UserSignInBinding)})
	}
	if a := u.Agent; a != nil {
		cards = append(cards, ds.Card{Title: ds.M(i18n.UserAgentTitle), Body: ds.Facts{Items: []ds.Fact{
			{Label: ds.M(i18n.UserAutonomy), Value: ds.Raw(strconv.Itoa(int(a.Autonomy)))}, {Label: ds.M(i18n.UserAgentType), Value: codeOrNone(a.Type)},
			{Label: ds.M(i18n.UserModel), Value: code(a.Model)}, {Label: ds.M(i18n.UserBudget), Value: optionalMoney(a.Budget)},
			{Label: ds.M(i18n.UserAbout), Value: ds.Data(a.Description)}}}})
	}
	cards = append(cards,
		ds.Card{Title: ds.M(i18n.UserRolesTitle), Body: userGrantsOf(u.Roles, u.RolesRefusal, i18n.UserRole, i18n.UserRolesEmpty, u.AddRole,
			i18n.UserRoleAdd, "user-add-role")},
		ds.Card{Title: ds.M(i18n.UserCompaniesTitle), Body: userGrantsOf(u.Companies, u.CompaniesRefusal, i18n.UserCompany,
			i18n.UserCompaniesEmpty, u.AddCompany, i18n.UserCompanyAdd, "user-add-company")})
	return cards
}

// userActions is the principal's block, a danger with its reason, for a
// person who may manage access while it is active.
func userActions(u UserPage) ds.Decisions {
	d := ds.Decisions{Label: ds.M(i18n.UserActionsTitle)}
	if b := u.Block; b != nil {
		d.Forms = append(d.Forms, ds.ActionForm{ID: "user-block", Action: b.Action, CSRF: b.CSRF, Hidden: sentHidden(b.ETag, b.Key),
			Help: ds.M(i18n.UserBlockHint), Fields: []ds.Field{msgError(ds.Field{Kind: ds.TextAreaField, ID: "user-reason", Name: FieldUserReason,
				Label: ds.M(i18n.UserReason), Value: b.Reason, Required: true}, b.ReasonError)},
			Submit: ds.Button{Label: ds.M(i18n.UserBlockButton), Kind: ds.DangerKind, Attrs: templ.Attributes{"id": "user-block-button"}}})
	}
	return d
}

// userGrantsOf is a principal's roles or companies, each with its period
// and state and the way to end it, the way to grant one more, or the
// API's refusal in their place.
func userGrantsOf(grants []UserGrant, refused *Refusal, what, empty i18n.Key, add string, addLabel i18n.Key, addID string) templ.Component {
	if refused != nil {
		return RefusalMessage(*refused)
	}
	t := ds.Table{Caption: ds.M(what), Density: "compact",
		Columns: columns([]i18n.Key{what, i18n.UserFrom, i18n.UserUntil, i18n.UserState, i18n.UserEndColumn}),
		Empty:   ds.Empty{Icon: "key", Title: ds.M(empty)}}
	for _, g := range grants {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{userGrantName(g), ds.Date(g.From), userUntil(g), userGrantState(g.State),
			userEndCell(g.End)}})
	}
	if add == "" {
		return t
	}
	return ds.Group(t, ds.Button{Label: ds.M(addLabel), Href: add, Icon: "add", Attrs: templ.Attributes{"id": addID}})
}

// userGrantName is the role or company granted, by its code and name, or
// unknown when it could not be read.
func userGrantName(g UserGrant) templ.Component {
	if g.Code == "" && g.Name == "" {
		return ds.M(i18n.UserUnknown)
	}
	return partyCell(PartyName{Number: g.Code, Name: g.Name})
}

// userUntil is the first day a grant no longer holds, open when it has
// none.
func userUntil(g UserGrant) templ.Component {
	if g.To == nil {
		return ds.M(i18n.UserOpen)
	}
	return ds.Date(*g.To)
}

// userGrantState is whether a grant holds today, has ended or starts
// later.
func userGrantState(state string) ds.Tag {
	switch state {
	case UserGrantEnded:
		return ds.Tag{Label: ds.M(i18n.UserGrantEnded)}
	case UserGrantLater:
		return ds.Tag{Label: ds.M(i18n.UserGrantLater), Tone: ds.Info}
	}
	return ds.Tag{Label: ds.M(i18n.UserGrantHolds), Tone: ds.Success}
}

// userEndCell is the way to a grant's end, the dash where there is none.
func userEndCell(path string) templ.Component {
	if path == "" {
		return none
	}
	return ds.Link{Label: ds.M(i18n.UserEndLink), Href: path}
}
