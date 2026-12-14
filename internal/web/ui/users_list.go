package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// userStatuses are a principal's statuses in their words and tones; a
// status the API adds later is shown as it wrote it.
var userStatuses = map[string]struct {
	key  i18n.Key
	tone string
}{
	"active": {i18n.UserStatusActive, ds.Success}, "blocked": {i18n.UserStatusBlocked, ds.Danger},
	"deprovisioned": {i18n.UserStatusDeprovisioned, ds.Neutral},
}

// userStatus is a status as a tag, in its word.
func userStatus(status string) ds.Tag {
	if s, ok := userStatuses[status]; ok {
		return ds.Tag{Label: ds.M(s.key), Tone: s.tone}
	}
	return ds.Tag{Label: ds.Raw(status)}
}

// userKind is a principal's kind in words; one the API adds later as it
// wrote it.
func userKind(kind string) ds.Msg {
	switch kind {
	case "human":
		return ds.M(i18n.UserKindHuman)
	case "agent":
		return ds.M(i18n.UserKindAgent)
	case "service":
		return ds.M(i18n.UserKindService)
	}
	return ds.Raw(kind)
}

// userCompanies says whether a principal acts in every company or in
// those granted to it.
func userCompanies(all bool) ds.Msg {
	if all {
		return ds.M(i18n.UserCompaniesAll)
	}
	return ds.M(i18n.UserCompaniesGranted)
}

// Users is the principals' list (listPrincipals; SAP's user maintenance,
// SU01's list): one kind's principals by name, in one status or every
// one, each with its e-mail, companies, status and creation.
func Users(s Shell, l UserList) templ.Component {
	return Screen(s, usersPage(l))
}

// usersPage fills the list: a new principal is its primary action; a
// filter that is not one or the API's refusal takes the table's place.
func usersPage(l UserList) ds.ListPage {
	header := ds.PageHeader{Title: ds.M(i18n.UserTitle), Sub: ds.M(i18n.UserLead), Tabs: statusTabs(i18n.UserTabs, l.Tabs)}
	if l.New != "" {
		header.Actions = ds.Button{Label: ds.M(i18n.UserNew), Kind: ds.Primary, Icon: "add", Href: l.New}
	}
	options := []ds.Option{}
	for _, st := range []struct {
		value string
		label i18n.Key
	}{{"active", i18n.UserStatusActive}, {"blocked", i18n.UserStatusBlocked}, {"deprovisioned", i18n.UserStatusDeprovisioned},
		{UserAll, i18n.UserStatusAll}} {
		options = append(options, ds.Option{Value: st.value, Label: ds.M(st.label), Selected: st.value == l.Status})
	}
	p := ds.ListPage{Header: header, Filters: ds.FilterBar{Action: UsersPath, Clear: UsersFor(nil),
		Hidden: []ds.Hidden{{Name: FieldUserKind, Value: l.Kind}},
		Fields: []ds.Field{{Kind: ds.SelectField, ID: "user-status", Name: FieldStatus, Label: ds.M(i18n.UserStatus), Options: options}}}}
	switch {
	case l.Invalid:
		p.Notice = ds.Message{Tone: ds.Danger, Title: ds.M(i18n.UserRefused), Body: ds.M(i18n.FilterInvalid)}
	case l.Refusal != nil:
		p.Notice = RefusalMessage(*l.Refusal)
	default:
		p.Table = usersTable(l)
	}
	return p
}

// usersTable is a page of principals, each leading to its page; an
// agent's name shows the bot.
func usersTable(l UserList) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.UserCaption),
		Columns:    columns([]i18n.Key{i18n.UserName, i18n.UserEmail, i18n.UserCompanies, i18n.UserStatus, i18n.UserCreated}),
		Empty:      ds.Empty{Icon: "people", Title: ds.M(i18n.UserEmpty), Body: ds.M(i18n.UserEmptyHint)},
		Pagination: ds.Pagination{Next: l.More}}
	for _, r := range l.Rows {
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{ds.Principal{Name: r.Name, Agent: r.Kind == "agent"},
			userData(r.Email), userCompanies(r.AllCompanies), userStatus(r.Status), ds.Date(r.Created)}})
	}
	return t
}

// userData is another party's text as it was written, the dash for none.
func userData(s string) templ.Component {
	if s == "" {
		return none
	}
	return ds.Data(s)
}
