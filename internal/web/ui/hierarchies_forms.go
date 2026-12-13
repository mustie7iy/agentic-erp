package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// HierNewForm is the form of a new hierarchy (createHierarchy): its kind,
// code and name, and whether it is its kind's standard one; what was
// typed, what is wrong with each field and the API's refusal. A person
// who may not request center changes gets the page saying so (Barred).
type HierNewForm struct {
	CSRF, Key string
	Values    map[string]string
	Errors    map[string]FormSaid
	Refusal   *Refusal
	Barred    bool
}

// HierNewPage is the new hierarchy's form (ADR-0050 §3): an empty tree
// with its root, which takes the hierarchy's code and name. It changes no
// center, so it is created at once; its nodes and centers are added by
// center changes, each waiting for approval.
func HierNewPage(s Shell, f HierNewForm) templ.Component {
	return Screen(s, hierNewPage(f))
}

// hierNewPage fills the page, under the hierarchies in the breadcrumb.
func hierNewPage(f HierNewForm) templ.Component {
	header := ds.PageHeader{Title: ds.M(i18n.HierNewTitle), Sub: ds.M(i18n.HierNewLead),
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.HierTitle), Href: HierarchiesPath}, {Label: ds.M(i18n.HierNewTitle)}}}
	if f.Barred {
		return barredPage(header, i18n.HierBarredTitle, i18n.HierBarred)
	}
	fields := []ds.Field{
		{Kind: ds.SelectField, ID: "hier-kind", Name: FieldHierKind, Label: ds.M(i18n.HierKind), Required: true,
			Options: hierKindOptions(f.Values[FieldHierKind])},
		{ID: "hier-code", Name: FieldHierCode, Label: ds.M(i18n.HierCode), Help: ds.M(i18n.HierCodeHint), Code: true, Required: true,
			Attrs: templ.Attributes{"autocomplete": "off", "maxlength": "24"}},
		{ID: "hier-name", Name: FieldHierName, Label: ds.M(i18n.HierName), Required: true, Attrs: templ.Attributes{"maxlength": "100"}},
	}
	fields, wrong := hierSaid(f.Values, f.Errors, fields)
	fields = append(fields, ds.Field{Kind: ds.CheckboxField, ID: "hier-standard", Name: FieldHierIsStandard, Value: "true",
		Label: ds.M(i18n.HierIsStandard), Help: ds.M(i18n.HierIsStandardHint), Checked: f.Values[FieldHierIsStandard] == "true"})
	form := ds.Form{ID: "hier-new", Action: NewHierarchyPath, CSRF: f.CSRF, Hidden: []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}},
		Sections: []ds.Section{{Title: ds.M(i18n.HierNewSection), Help: ds.M(i18n.HierNewHelp), Fields: fields}},
		Actions: ds.Region{Row: true, Body: ds.Group(
			ds.Button{Label: ds.M(i18n.HierNewSubmit), Kind: ds.Primary, Submit: true, Attrs: templ.Attributes{"id": "hier-new-submit"}},
			ds.Button{Label: ds.M(i18n.HierCancel), Kind: ds.Subtle, Href: HierarchiesPath})}}
	form.Errors = hierErrors(wrong)
	return ds.FormPage{Header: header, Notice: orderEntryNotice(false, f.Refusal), Form: form}
}

// hierKindOptions are the kinds of center a hierarchy holds, the chosen
// one (else cost centers, the first) selected.
func hierKindOptions(chosen string) []ds.Option {
	return []ds.Option{{Value: "cost_center", Label: ds.M(i18n.HierKindCost), Selected: chosen == "cost_center"},
		{Value: "profit_center", Label: ds.M(i18n.HierKindProfit), Selected: chosen == "profit_center"}}
}

// hierSaid are the fields with what was typed and what is wrong with
// each, and the way to each wrong one for the summary.
func hierSaid(values map[string]string, errs map[string]FormSaid, fields []ds.Field) ([]ds.Field, []ds.Link) {
	var wrong []ds.Link
	for i := range fields {
		fields[i] = saidField(values, errs, fields[i])
		if _, bad := errs[fields[i].Name]; bad {
			wrong = append(wrong, ds.Link{Label: fields[i].Label, Href: "#" + fields[i].ID})
		}
	}
	return fields, wrong
}

// hierErrors is the summary of what is wrong, first in the form; none
// when nothing is.
func hierErrors(wrong []ds.Link) *ds.Message {
	if len(wrong) == 0 {
		return nil
	}
	return &ds.Message{ID: "hier-errors", Title: ds.M(i18n.HierFormErrors), Items: wrong}
}

// HierForm is one of a hierarchy's request forms (Verb: HierNodeAdd,
// HierNodeRename, HierNodeMove, HierNodeRemove of the node, or HierPlace):
// posted with the hierarchy's ETag and the form's own idempotency key;
// the node (its code and name, none for a place) and the page it came
// from; the nodes a moved node may go below, or a placed center's nodes
// and centers, with the way out of an alternative hierarchy; what was
// typed, what is wrong with each field and the API's refusal. A person
// who may not request center changes gets the page saying so (Barred).
type HierForm struct {
	Verb, Action, CSRF, ETag, Key string
	Header                        HierHeader
	NodeCode, NodeName, Back      string
	Values                        map[string]string
	Errors                        map[string]FormSaid
	Parents, Nodes, Centers       []Option
	Outside                       bool
	Refusal                       *Refusal
	Barred                        bool
}

// hierVerb is what a request form says: its title, what it does, its
// button and the button's kind (a removal's is a danger).
type hierVerb struct {
	Title, Lead, Submit i18n.Key
	Kind                string
}

// hierVerbs are the request forms' texts by verb.
var hierVerbs = map[string]hierVerb{
	HierNodeAdd:    {i18n.HierAddTitle, i18n.HierAddLead, i18n.HierAddSubmit, ds.Primary},
	HierNodeRename: {i18n.HierRenameTitle, i18n.HierRenameLead, i18n.HierRenameSubmit, ds.Primary},
	HierNodeMove:   {i18n.HierMoveTitle, i18n.HierMoveLead, i18n.HierMoveSubmit, ds.Primary},
	HierNodeRemove: {i18n.HierRemoveTitle, i18n.HierRemoveLead, i18n.HierRemoveSubmit, ds.DangerKind},
	HierPlace:      {i18n.HierPlaceTitle, i18n.HierPlaceLead, i18n.HierPlaceSubmit, ds.Primary},
}

// HierFormPage is a request form of the hierarchy's tree (ADR-0050 §11):
// what is asked opens a center change, which a controller approves; the
// tree changes then, not when the form is sent.
func HierFormPage(s Shell, f HierForm) templ.Component {
	return Screen(s, hierFormPage(f))
}

// hierFormPage fills the page, under the hierarchy (and the node) in the
// breadcrumb.
func hierFormPage(f HierForm) templ.Component {
	v := hierVerbs[f.Verb]
	crumbs := ds.Breadcrumb{{Label: ds.M(i18n.HierTitle), Href: HierarchiesPath}, {Label: ds.Raw(f.Header.Code), Href: f.Header.Path}}
	if f.NodeCode != "" {
		crumbs = append(crumbs, ds.Crumb{Label: ds.Raw(f.NodeCode), Href: f.Back})
	}
	header := ds.PageHeader{Title: ds.M(v.Title), Sub: ds.M(v.Lead), Breadcrumb: append(crumbs, ds.Crumb{Label: ds.M(v.Title)})}
	if f.Barred {
		return barredPage(header, i18n.HierBarredTitle, i18n.HierBarred)
	}
	if f.NodeCode != "" {
		header.Facts = ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.HierNodeOne), Value: hierCodeName(f.NodeCode, f.NodeName)}}}
	}
	fields, wrong := hierSaid(f.Values, f.Errors, append(hierVerbFields(f), ds.Field{Kind: ds.TextAreaField, ID: "hier-reason",
		Name: FieldHierReason, Label: ds.M(i18n.HierReason), Help: ds.M(i18n.HierReasonHint), Required: true, Wide: true,
		Attrs: templ.Attributes{"maxlength": "2000"}}))
	form := ds.Form{ID: "hier-" + f.Verb, Action: f.Action, CSRF: f.CSRF, Hidden: sentHidden(f.ETag, f.Key),
		Sections: []ds.Section{{Title: ds.M(i18n.HierRequestSection), Help: ds.M(i18n.HierRequestHelp), Fields: fields}},
		Actions: ds.Region{Row: true, Body: ds.Group(
			ds.Button{Label: ds.M(v.Submit), Kind: v.Kind, Submit: true, Attrs: templ.Attributes{"id": "hier-" + f.Verb + "-submit"}},
			ds.Button{Label: ds.M(i18n.HierCancel), Kind: ds.Subtle, Href: f.Back})}}
	form.Errors = hierErrors(wrong)
	return ds.FormPage{Header: header, Notice: orderEntryNotice(false, f.Refusal), Form: form}
}

// hierVerbFields are the fields a request form asks for besides the
// reason.
func hierVerbFields(f HierForm) []ds.Field {
	position := ds.Field{ID: "hier-position", Name: FieldHierPosition, Label: ds.M(i18n.HierPosition), Help: ds.M(i18n.HierPositionHint),
		Optional: true, Attrs: templ.Attributes{"inputmode": "numeric", "autocomplete": "off"}}
	name := ds.Field{ID: "hier-name", Name: FieldHierName, Label: ds.M(i18n.HierName), Required: true, Attrs: templ.Attributes{"maxlength": "100"}}
	switch f.Verb {
	case HierNodeAdd:
		return []ds.Field{{ID: "hier-code", Name: FieldHierCode, Label: ds.M(i18n.HierNodeCode), Help: ds.M(i18n.HierCodeHint), Code: true,
			Required: true, Attrs: templ.Attributes{"autocomplete": "off", "maxlength": "24"}}, name, position}
	case HierNodeRename:
		return []ds.Field{name}
	case HierNodeMove:
		return []ds.Field{{Kind: ds.SelectField, ID: "hier-parent", Name: FieldHierParent, Label: ds.M(i18n.HierNewParent),
			Help: ds.M(i18n.HierNewParentHint), Required: true, Options: hierChoices(f.Parents, f.Values[FieldHierParent], false)}, position}
	case HierPlace:
		return []ds.Field{
			{Kind: ds.SelectField, ID: "hier-center", Name: FieldHierCenter, Label: ds.M(i18n.HierCenter), Help: ds.M(i18n.HierCenterHint),
				Required: true, Options: hierChoices(f.Centers, f.Values[FieldHierCenter], false)},
			{Kind: ds.SelectField, ID: "hier-node", Name: FieldHierNode, Label: ds.M(i18n.HierPlaceNode), Help: ds.M(i18n.HierPlaceNodeHint),
				Required: true, Options: hierChoices(f.Nodes, f.Values[FieldHierNode], f.Outside)},
		}
	}
	return nil // a removal asks for its reason alone
}

// hierChoices are a select's options, the chosen one selected, after a
// first empty choice and, where a center may leave an alternative
// hierarchy, the choice of none.
func hierChoices(in []Option, chosen string, outside bool) []ds.Option {
	out := []ds.Option{{Label: ds.M(i18n.HierChoose)}}
	if outside {
		out = append(out, ds.Option{Value: HierOutside, Label: ds.M(i18n.HierOutside), Selected: chosen == HierOutside})
	}
	for _, o := range in {
		out = append(out, ds.Option{Value: o.Value, Label: ds.Raw(o.Text), Selected: o.Value == chosen})
	}
	return out
}
