package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// SodRuleFormPage is a new segregation-of-duties rule's form
// (createSodRule): its two permissions, each searched in the API's
// catalog as a grant's is, why holding both is a conflict, and its validity. A
// person who may not manage access gets the page saying so.
func SodRuleFormPage(s Shell, f SodRuleForm) templ.Component { return Screen(s, sodRuleFormPage(f)) }

// sodRuleFormPage fills the page, under the rules in the breadcrumb.
func sodRuleFormPage(f SodRuleForm) templ.Component {
	header := ds.PageHeader{Title: ds.M(i18n.SodRuleNewTitle), Sub: ds.M(i18n.SodRuleNewLead),
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.SodRuleTitle), Href: SodRulesPath}, {Label: ds.M(i18n.SodRuleNewTitle)}}}
	if f.Barred {
		return barredPage(header, i18n.AccessRoleBarredTitle, i18n.AccessRoleBarred)
	}
	fields := []ds.Field{
		accessRolePermField("sodrule-a", FieldSodRuleA, i18n.SodRuleA, f.Permissions),
		accessRolePermField("sodrule-b", FieldSodRuleB, i18n.SodRuleB, f.Permissions),
		{Kind: ds.TextAreaField, ID: "sodrule-why", Name: FieldAccessRoleText, Label: ds.M(i18n.SodRuleWhy), Help: ds.M(i18n.SodRuleWhyHint),
			Required: true, Wide: true},
		{Kind: ds.DateField, ID: "sodrule-from", Name: FieldValidFrom, Label: ds.M(i18n.AccessRoleFrom), Help: ds.M(i18n.AccessRoleFromHint), Optional: true},
		{Kind: ds.DateField, ID: "sodrule-to", Name: FieldValidTo, Label: ds.M(i18n.AccessRoleTo), Help: ds.M(i18n.AccessRoleToHint), Optional: true},
	}
	for i := range fields {
		fields[i] = centerSaid(f.Values, f.Errors, fields[i])
	}
	sections := []ds.Section{{Fields: fields}}
	form := ds.Form{ID: "sodrule-form", Action: NewSodRulePath, CSRF: f.CSRF, Hidden: []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}},
		Sections: sections, Errors: centerErrors(sections, f.Errors),
		Body:    suggestionsUnless(f.Permissions, accessRoleSuggestions(f.Suggested)),
		Actions: formActions(i18n.SodRuleSave, "sodrule-save", i18n.SodRuleBack, SodRulesPath)}
	return ds.FormPage{Header: header, Notice: keptNotice(f.Kept, "sodrule-kept", accessRoleRefusal(f.Refusal)), Form: form}
}

// SodRule is a segregation-of-duties rule's page (getSodRule): its two
// permissions, why they conflict, its validity, who made it and who
// ended it; what was just done or the API's refusal; and, for a person
// who may manage access while it is not ended, its end: a day, today or
// later, from which the rule no longer holds, the dangerous kind.
func SodRule(s Shell, rp SodRulePage) templ.Component { return Screen(s, sodRuleDocument(rp)) }

// sodRuleDocument fills the document.
func sodRuleDocument(rp SodRulePage) ds.DocumentPage {
	facts := []ds.Fact{{Label: ds.M(i18n.SodRuleA), Value: ds.Code(rp.A)}, {Label: ds.M(i18n.SodRuleB), Value: ds.Code(rp.B)},
		{Label: ds.M(i18n.SodRuleWhy), Value: ds.Data(rp.Description)}, {Label: ds.M(i18n.AccessRoleFrom), Value: ds.Date(rp.From)},
		{Label: ds.M(i18n.AccessRoleTo), Value: accessRoleEnd(rp.To)}, {Label: ds.M(i18n.SodRuleCreated), Value: ds.DateTime(rp.Created)},
		{Label: ds.M(i18n.SodRuleCreatedBy), Value: principal(rp.CreatedBy)}}
	if !rp.Ended.IsZero() {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.SodRuleEnded), Value: ds.DateTime(rp.Ended)},
			ds.Fact{Label: ds.M(i18n.SodRuleEndedBy), Value: principal(rp.EndedBy)})
	}
	body := []templ.Component{ds.Card{Title: ds.M(i18n.SodRuleFactsTitle), Body: ds.Facts{Rows: true, Items: facts}}}
	if rp.End != nil {
		body = append([]templ.Component{sodRuleEnd(*rp.End)}, body...)
	}
	p := ds.DocumentPage{
		Header: ds.PageHeader{
			Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.SodRuleTitle), Href: SodRulesPath}, {Label: ds.M(i18n.SodRuleOne)}},
			Title:      ds.M(i18n.SodRuleOne), Sub: ds.Raw(rp.A + " / " + rp.B),
		},
		Notice: keptNotice(rp.Kept, "sodrule-end-kept", doneOrRefused("sodrule-done", rp.Done, rp.Refusal)),
		Body:   ds.Group(body...),
	}
	if rp.Audit != "" {
		p.Header.Actions = ds.Button{Label: ds.M(i18n.AuditLink), Href: rp.Audit, Icon: "history"}
	}
	return p
}

// sodRuleEnd is the rule's end as one decision: the day, and what
// follows from it said beside its dangerous button.
func sodRuleEnd(e SodRuleEnd) ds.Decisions {
	day := msgError(ds.Field{Kind: ds.DateField, ID: "sodrule-end-to", Name: FieldValidTo, Label: ds.M(i18n.AccessRoleEndOn),
		Help: ds.M(i18n.AccessRoleEndOnHint), Required: true, Value: e.To}, e.Error)
	return ds.Decisions{Label: ds.M(i18n.AccessRoleActions), Forms: []ds.ActionForm{{ID: "sodrule-end", Action: e.Action, CSRF: e.CSRF,
		Hidden: sentHidden(e.ETag, e.Key), Help: ds.M(i18n.SodRuleEndHint), Fields: []ds.Field{day},
		Submit: ds.Button{Label: ds.M(i18n.SodRuleEndSubmit), Kind: ds.DangerKind, Attrs: templ.Attributes{"id": "sodrule-end-save"}}}}}
}
