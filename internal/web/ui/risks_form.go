package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The forms of the risk register (ADR-0078 §10-§12; ADR-0085's form
// template): a new risk (its title, category, owner, first inherent
// rating and the controls that mitigate it) and a risk's change (its
// title, category, owner and controls; a new rating is the risk page's
// own form). Each is a real form posting the CSRF token and its own
// idempotency key; the change posts the ETag it was opened at as
// If-Match, so a change or a rating made meanwhile is refused (412)
// rather than overwritten unseen. Every rule is the API's: an owner who
// is an active person (grc.invalid_owner), texts without white space
// around them (grc.invalid_text), controls active and named once
// (grc.invalid_control).

// NewRisk is the form of a new risk.
func NewRisk(s Shell, f RiskForm) templ.Component {
	return Screen(s, newRiskPage(f))
}

// newRiskPage fills the page: no form for a person who may not record
// risks.
func newRiskPage(f RiskForm) templ.Component {
	header := ds.PageHeader{
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.RiskTitle), Href: RisksPath}, {Label: ds.M(i18n.RiskNew)}},
		Title:      ds.M(i18n.RiskNew), Sub: ds.M(i18n.RiskNewLead),
	}
	if f.Barred {
		return barredPage(header, i18n.RiskBarredTitle, i18n.RiskBarred)
	}
	fields, wrong := saidWrong(f.Values, f.Errors, append(riskWhatFields("risk-new", f),
		riskLevelFields("risk-new", f.Values[FieldRiskLikelihood], f.Values[FieldRiskImpact], "", "")...))
	form := ds.Form{ID: "risk-new", Action: NewRiskPath, CSRF: f.CSRF, Hidden: []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}},
		Errors: riskErrors(wrong), Sections: []ds.Section{{Title: ds.M(i18n.RiskWhat), Fields: fields}, riskControlSection("risk-new", f)},
		Actions: formActions(i18n.RiskCreate, "risk-create", i18n.RiskBack, RisksPath)}
	return ds.FormPage{Header: header, Notice: riskRefusal(f.Refusal), Form: form}
}

// ChangeRisk is the form that changes a risk.
func ChangeRisk(s Shell, f RiskForm) templ.Component {
	return Screen(s, changeRiskPage(f))
}

// changeRiskPage fills the page under the risk's breadcrumb: no form for
// a person who may not change risks.
func changeRiskPage(f RiskForm) templ.Component {
	header := ds.PageHeader{
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.RiskTitle), Href: RisksPath}, {Label: ds.Raw(f.Name), Href: f.Risk},
			{Label: ds.M(i18n.RiskEditTitle)}},
		Title: ds.M(i18n.RiskEditTitle), Sub: ds.M(i18n.RiskEditLead),
	}
	if f.Barred {
		return barredPage(header, i18n.RiskBarredTitle, i18n.RiskBarredChange)
	}
	fields, wrong := saidWrong(f.Values, f.Errors, riskWhatFields("risk-edit", f))
	form := ds.Form{ID: "risk-form", Action: f.Action, CSRF: f.CSRF, Hidden: sentHidden(f.ETag, f.Key), Errors: riskErrors(wrong),
		Sections: []ds.Section{{Title: ds.M(i18n.RiskWhat), Fields: fields}, riskControlSection("risk-edit", f)},
		Actions:  formActions(i18n.RiskSave, "risk-save", i18n.RiskBackTo, f.Risk)}
	return ds.FormPage{Header: header, Notice: riskRefusal(f.Refusal), Form: form}
}

// riskWhatFields are a risk's title, category and owner, ids after the
// prefix.
func riskWhatFields(prefix string, f RiskForm) []ds.Field {
	return []ds.Field{
		{ID: prefix + "-title", Name: FieldRiskTitle, Label: ds.M(i18n.RiskTitleField), Required: true, Wide: true,
			Attrs: templ.Attributes{"maxlength": "200"}},
		{ID: prefix + "-category", Name: FieldRiskCategory, Label: ds.M(i18n.RiskCategory), Help: ds.M(i18n.RiskCategoryHint), Required: true,
			Attrs: templ.Attributes{"maxlength": "100"}},
		{Kind: ds.SelectField, ID: prefix + "-owner", Name: FieldRiskOwner, Label: ds.M(i18n.RiskOwner), Help: ds.M(i18n.RiskOwnerHint), Required: true,
			Options: append([]ds.Option{{Value: "", Label: ds.M(i18n.RiskOwnerChoose)}}, options(f.Owners)...)},
	}
}

// riskControlSection are the controls to choose, each a checkbox ticked
// as sent; a warning where the library could not be read.
func riskControlSection(prefix string, f RiskForm) ds.Section {
	sec := ds.Section{Title: ds.M(i18n.RiskControls), Help: ds.M(i18n.RiskControlsHint)}
	if f.ControlsUnread {
		sec.Help = ds.M(i18n.RiskControlsUnread)
	}
	for _, c := range f.Controls {
		name := FieldRiskControl + c.ID
		label := ds.M(i18n.RiskControlChoice, c.Code, c.Objective)
		if c.Retired {
			label = ds.M(i18n.RiskControlRetired, c.Code)
		}
		sec.Fields = append(sec.Fields, ds.Field{Kind: ds.CheckboxField, ID: prefix + "-" + name, Name: name, Label: label, Wide: true,
			Checked: f.Values[name] == "true"})
	}
	return sec
}

// riskErrors is a form's summary of what is wrong, each wrong field
// linked; nil when nothing is.
func riskErrors(wrong []ds.Link) *ds.Message {
	if len(wrong) == 0 {
		return nil
	}
	return &ds.Message{ID: "risk-errors", Title: ds.M(i18n.RiskFormErrors), Items: wrong}
}

// riskRefusal is the API's refusal as the page's notice, none without
// one.
func riskRefusal(r *Refusal) templ.Component {
	if r == nil {
		return nil
	}
	return RefusalMessage(*r)
}
