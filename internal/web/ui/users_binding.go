package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// A person's binding to one of the tenant's identity providers
// (bindPrincipal, unbindPrincipal; ADR-0031 As built (idpbind)): the
// person's page says how they sign in, with the way to bind them anew and
// the binding's removal, a danger with its reason; the binding's form
// chooses an active provider (listIdentityProviders) and types the
// person's subject there.

// UserBindingPath is the form that binds a person, UserUnbindPath the
// action that removes the binding.
func UserBindingPath(id string) string { return UserPath(id) + "/binding" }

func UserUnbindPath(id string) string { return UserPath(id) + "/unbind" }

// The binding form's fields, by the API's names.
const (
	FieldUserProvider    = "identity_provider_id"
	FieldUserBindSubject = "subject"
)

// UserSignIn is how a person signs in, on their page: bound (a subject
// at an issuer) or not, the way to the binding's form and the removal's
// form ("" and nil for a person who may not bind people).
type UserSignIn struct {
	Bound  bool
	Bind   string
	Unbind *UserBlockForm
}

// UserBindingForm is the binding's form: a person who may not bind people
// is Barred; otherwise the person's name and page, how they are bound now,
// where it posts, the CSRF token, the person's ETag and the form's key,
// the tenant's active providers (nil when they could not be read, empty
// when it has none), what was typed and what is wrong with it, whether it
// came back filled in after a step-up sign-in (Kept), and the API's
// refusal.
type UserBindingForm struct {
	Barred, Kept            bool
	Person, Back            string
	Issuer, Subject         string
	Action, CSRF, ETag, Key string
	Options                 []Option
	Values                  map[string]string
	Errors                  map[string]FormSaid
	Refusal                 *Refusal
}

// userSignInCard is how a person signs in, with the ways to change it.
func userSignInCard(s UserSignIn) templ.Component {
	body, label := i18n.UserSignInUnbound, i18n.UserBindButton
	if s.Bound {
		body, label = i18n.UserSignInBound, i18n.UserRebindButton
	}
	parts := []templ.Component{ds.Message{ID: "user-sign-in", Title: ds.M(i18n.UserSignInTitle), Body: ds.M(body)}}
	if s.Bind != "" {
		parts = append(parts, ds.Button{Label: ds.M(label), Href: s.Bind, Icon: "person-key", Attrs: templ.Attributes{"id": "user-bind"}})
	}
	if u := s.Unbind; u != nil {
		parts = append(parts, ds.Decisions{Label: ds.M(i18n.UserSignInTitle), Forms: []ds.ActionForm{dangerFieldForm("user-unbind", u.Action, u.CSRF,
			sentHidden(u.ETag, u.Key), i18n.UserUnbindHint, i18n.UserUnbindButton, msgError(ds.Field{Kind: ds.TextAreaField, ID: "user-unbind-reason",
				Name: FieldUserReason, Label: ds.M(i18n.UserReason), Value: u.Reason, Required: true}, u.ReasonError))}})
	}
	return ds.Card{Title: ds.M(i18n.UserSignInTitle), Body: ds.Group(parts...)}
}

// UserBindingFormPage is the binding's form. A person who may not bind
// people gets the page saying so in place of the form; a tenant without
// an active provider gets the page saying so.
func UserBindingFormPage(s Shell, f UserBindingForm) templ.Component {
	return Screen(s, userBindingFormPage(f))
}

// userBindingFormPage fills the page: how the person is bound now, then
// the form.
func userBindingFormPage(f UserBindingForm) templ.Component {
	header := ds.PageHeader{Title: ds.M(i18n.UserBindTitle), Sub: ds.M(i18n.UserBindLead), Breadcrumb: userGrantCrumbs(f.Person, f.Back, i18n.UserBindTitle)}
	if f.Barred {
		return barredPage(header, i18n.UserBindBarredTitle, i18n.UserBindBarred)
	}
	header.Sub = ds.Raw(f.Person)
	header.Facts = ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.UserIssuer), Value: codeOrNone(f.Issuer)},
		{Label: ds.M(i18n.UserSubject), Value: codeOrNone(f.Subject)}}}
	if f.Options != nil && len(f.Options) == 0 {
		return ds.DocumentPage{Header: header, Notice: orderEntryNotice(false, f.Refusal),
			Body: ds.Message{Tone: ds.Warning, ID: "user-no-provider", Title: ds.M(i18n.UserNoProviderTitle), Body: ds.M(i18n.UserNoProvider)}}
	}
	provider := ds.Field{Kind: ds.SelectField, ID: "user-bind-provider", Name: FieldUserProvider, Label: ds.M(i18n.UserIssuer), Required: true}
	if f.Options == nil {
		provider.Kind, provider.Help, provider.Code = ds.TextField, ds.M(i18n.UserProviderTyped), true
	} else {
		provider.Options = []ds.Option{{Label: ds.M(i18n.UserProviderChoose)}}
		for _, o := range f.Options {
			provider.Options = append(provider.Options, ds.Option{Value: o.Value, Label: ds.Raw(o.Text), Selected: o.Selected})
		}
	}
	fields, wrong := saidWrong(f.Values, f.Errors, []ds.Field{provider,
		{ID: "user-bind-subject", Name: FieldUserBindSubject, Label: ds.M(i18n.UserSubject), Help: ds.M(i18n.UserBindSubjectHelp), Required: true,
			Code: true, Attrs: templ.Attributes{"autocomplete": "off", "maxlength": "255"}}})
	form := ds.Form{ID: "user-bind-form", Action: f.Action, CSRF: f.CSRF, Hidden: sentHidden(f.ETag, f.Key),
		Sections: []ds.Section{{Title: ds.M(i18n.UserBindTitle), Help: ds.M(i18n.UserBindHint), Fields: fields}},
		Actions:  formActions(i18n.UserBindSave, "user-bind-save", i18n.UserBackOne, f.Back)}
	if len(wrong) > 0 {
		form.Errors = &ds.Message{ID: "user-bind-errors", Title: ds.M(i18n.UserFormErrors), Items: wrong}
	}
	return ds.FormPage{Header: header, Notice: keptNotice(f.Kept, "user-bind-kept", orderEntryNotice(false, f.Refusal)), Form: form}
}
