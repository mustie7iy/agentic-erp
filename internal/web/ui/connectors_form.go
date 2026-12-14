package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The connector's forms (createConnector, updateConnector; ADR-0017,
// ADR-0085's form template): a new connector, its kind chosen first (a
// plain GET form) as its settings are the kind's, and a connector's name,
// vault reference and settings. Each is a real form posting the CSRF
// token and its own idempotency key; a connector's posts the ETag it was
// opened at as If-Match, so a change made meanwhile is refused (412)
// rather than overwritten unseen. The vault reference names where the
// credentials are kept, never the credentials, and every rule is the
// API's: what it refuses is said beside the field it names.

// ConnectorForm is the new connector's form or a connector's.
func ConnectorForm(s Shell, f ConnForm) templ.Component {
	return Screen(s, connFormPage(f))
}

// connFormPage fills the page: no form for a person who may not manage
// connectors, the choice of a kind before a new connector's form.
func connFormPage(f ConnForm) templ.Component {
	header := connFormHeader(f)
	switch {
	case f.Barred:
		return barredPage(header, i18n.ConnBarredTitle, i18n.ConnBarred)
	case f.Kind == "":
		return ds.FormPage{Header: header, Form: connKindForm(f)}
	}
	form := ds.Form{ID: "conn-form", Action: f.Action, CSRF: f.CSRF, Hidden: connFormHidden(f),
		Actions: formActions(connSubmit(f.Edit), "conn-submit", i18n.ConnBack, f.Back)}
	about := connTyped([]ds.Field{
		{ID: "conn-name", Name: FieldConnName, Label: ds.M(i18n.ConnName), Required: true, Wide: true, Attrs: templ.Attributes{"maxlength": "100"}},
		{ID: "conn-vault-ref", Name: FieldConnVaultRef, Label: ds.M(i18n.ConnRef), Help: ds.M(i18n.ConnRefHint), Optional: true, Wide: true, Code: true,
			Attrs: templ.Attributes{"maxlength": "500", "autocomplete": "off", "spellcheck": "false", "translate": "no"}},
	}, f)
	settings := connTyped(connSettingFields(f), f)
	form.Sections = []ds.Section{{Title: ds.M(i18n.ConnAbout), Fields: about},
		{Title: ds.M(i18n.ConnSettingsTitle), Help: ds.M(i18n.ConnSettingsHint), Fields: settings}}
	form.Errors = connFormErrors(append(append([]ds.Field{}, about...), settings...), f.Errors)
	return ds.FormPage{Header: header, Notice: intOrderRefusal(f.Refusal), Form: form}
}

// connFormHeader is the form's header: under the connector's breadcrumb
// for its own form, the list's for a new one, with the kind once chosen.
func connFormHeader(f ConnForm) ds.PageHeader {
	h := ds.PageHeader{Title: ds.M(i18n.ConnNew), Sub: ds.M(i18n.ConnNewLead),
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.ConnTitle), Href: ConnectorsPath}, {Label: ds.M(i18n.ConnNew)}}}
	if f.Edit {
		h.Title, h.Sub = ds.M(i18n.ConnEditTitle), ds.M(i18n.ConnEditLead)
		h.Breadcrumb = ds.Breadcrumb{{Label: ds.M(i18n.ConnTitle), Href: ConnectorsPath}, {Label: ds.Raw(f.Name), Href: f.Back},
			{Label: ds.M(i18n.ConnEditTitle)}}
	}
	if f.Kind != "" {
		h.Facts = ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.ConnKind), Value: labelMsg(f.KindName)}}}
	}
	return h
}

// connSubmit is the form's button: create a new connector, save one.
func connSubmit(edit bool) i18n.Key {
	if edit {
		return i18n.ConnSave
	}
	return i18n.ConnCreate
}

// connKindForm asks for the new connector's kind: a GET form that opens
// the kind's form.
func connKindForm(f ConnForm) ds.Form {
	return ds.Form{ID: "conn-kind-form", Action: NewConnectorPath, Get: true,
		Sections: []ds.Section{{Fields: []ds.Field{{Kind: ds.SelectField, ID: "conn-new-kind", Name: FieldConnKind, Label: ds.M(i18n.ConnKind),
			Help: ds.M(i18n.ConnKindHint), Required: true, Options: labelOptions(i18n.ConnKindChoose, f.Kinds)}}}},
		Actions: formActions(i18n.ConnContinue, "conn-kind-submit", i18n.ConnBack, f.Back)}
}

// connFormHidden are the form's hidden fields: its idempotency key (and
// for a connector's, its ETag first, as If-Match), its kind, and its mode
// where its settings are JSON.
func connFormHidden(f ConnForm) []ds.Hidden {
	hidden := []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}}
	if f.Edit {
		hidden = sentHidden(f.ETag, f.Key)
	}
	hidden = append(hidden, ds.Hidden{Name: FieldConnKind, Value: f.Kind})
	if f.Settings == nil {
		hidden = append(hidden, ds.Hidden{Name: FieldConnMode, Value: ConnJSON})
	}
	return hidden
}

// connSettingFields are the kind's settings, a field each, or the JSON
// of them where the form has no fields for the kind.
func connSettingFields(f ConnForm) []ds.Field {
	if f.Settings == nil {
		return []ds.Field{{Kind: ds.TextAreaField, ID: "conn-settings", Name: FieldConnJSON, Label: ds.M(i18n.ConnSettingsJSON),
			Help: ds.M(i18n.ConnSettingsJSONHint), Wide: true, Code: true, Attrs: templ.Attributes{"spellcheck": "false", "translate": "no", "rows": "8"}}}
	}
	out := make([]ds.Field, 0, len(f.Settings))
	for _, s := range f.Settings {
		out = append(out, connSettingField(s))
	}
	return out
}

// connSettingField is one setting's field, by its shape.
func connSettingField(s ConnSetting) ds.Field {
	fd := ds.Field{ID: "conn-set-" + s.Key, Name: FieldConnSetting + s.Key, Label: ds.M(s.Label), Help: keyMsg(s.Help), Code: true,
		Attrs: templ.Attributes{"spellcheck": "false", "translate": "no"}}
	switch s.Shape {
	case ConnLong, ConnPairs, ConnLists:
		fd.Kind, fd.Wide = ds.TextAreaField, true
	case ConnNumber:
		fd.Attrs["inputmode"] = "numeric"
	case ConnChoice:
		fd.Kind, fd.Code = ds.SelectField, false
		fd.Options = []ds.Option{{Value: "", Label: ds.M(i18n.ConnChoiceNone)}}
		for _, c := range s.Choices {
			fd.Options = append(fd.Options, ds.Option{Value: c, Label: ds.Raw(c)})
		}
	}
	return fd
}

// connTyped are the fields holding what was typed (a choice selected),
// each with what is wrong with it.
func connTyped(fields []ds.Field, f ConnForm) []ds.Field {
	for i := range fields {
		fd := &fields[i]
		v := f.Values[fd.Name]
		if fd.Kind == ds.SelectField {
			for j := range fd.Options {
				fd.Options[j].Selected = fd.Options[j].Value == v
			}
		} else {
			fd.Value = v
		}
		if said, wrong := f.Errors[fd.Name]; wrong {
			fd.Error = connSaid(said)
		}
	}
	return fields
}

// connSaid is what the form says of a field: the API's own words where
// it refused it, else the catalog's.
func connSaid(s ConnSaid) ds.Msg {
	if s.API != "" {
		return ds.M(i18n.ConnFieldRefused, s.API)
	}
	return ds.M(s.Key)
}

// connFormErrors is the summary of what is wrong, each wrong field
// linked; nil when nothing is.
func connFormErrors(fields []ds.Field, errs map[string]ConnSaid) *ds.Message {
	var wrong []ds.Link
	for _, fd := range fields {
		if _, bad := errs[fd.Name]; bad {
			wrong = append(wrong, ds.Link{Label: fd.Label, Href: "#" + fd.ID})
		}
	}
	if len(wrong) == 0 {
		return nil
	}
	return &ds.Message{ID: "conn-errors", Title: ds.M(i18n.ConnFormErrors), Items: wrong}
}
