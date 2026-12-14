package ui

import (
	"strconv"
	"strings"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// ConfigVersions is the configuration versions' list
// (listConfigVersions), the newest first: the active one leads, since
// every activation, a rollback's too, makes a new version. Versions are
// read only: a change request makes the next one.
func ConfigVersions(s Shell, l NumberingVersionList) templ.Component {
	return Screen(s, numberingVersionsPage(l))
}

// numberingVersionsPage fills the list: a filter typed wrong or the
// API's refusal takes the table's place.
func numberingVersionsPage(l NumberingVersionList) ds.ListPage {
	p := ds.ListPage{Header: ds.PageHeader{Title: ds.M(i18n.NumberingVersionsTitle), Sub: ds.M(i18n.NumberingVersionsLead)},
		Filters: numberingVersionFilters(l)}
	switch {
	case l.Invalid:
		p.Notice = ds.Message{Tone: ds.Danger, Title: ds.M(i18n.NumberingVersionsRefused), Body: ds.M(i18n.FilterInvalid)}
	case l.Refusal != nil:
		p.Notice = RefusalMessage(*l.Refusal)
	default:
		p.Table = numberingVersionsTable(l)
	}
	return p
}

// numberingVersionFilters are the list's filters: a version's number and
// whether it is the active one.
func numberingVersionFilters(l NumberingVersionList) ds.FilterBar {
	states := []ds.Option{{Value: "", Label: ds.M(i18n.NumberingStateAll)},
		{Value: NumberingActive, Label: ds.M(i18n.NumberingActive), Selected: l.Active == NumberingActive},
		{Value: NumberingInactive, Label: ds.M(i18n.NumberingInactive), Selected: l.Active == NumberingInactive}}
	return ds.FilterBar{Action: ConfigVersionsPath, Clear: ConfigVersionsPath, Fields: []ds.Field{
		msgError(ds.Field{ID: "versions-number", Name: FieldNumber, Label: ds.M(i18n.NumberingVersionNumber), Value: l.Number,
			Attrs: templ.Attributes{"inputmode": "numeric"}}, l.NumberError),
		{Kind: ds.SelectField, ID: "versions-active", Name: FieldNumberingActive, Label: ds.M(i18n.NumberingState), Options: states},
	}}
}

// numberingVersionsTable is a page of versions, each leading to its page.
func numberingVersionsTable(l NumberingVersionList) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.NumberingVersionsCaption),
		Columns: columns([]i18n.Key{i18n.NumberingVersionNumber, i18n.NumberingSource, i18n.NumberingState, i18n.NumberingActivatedAt,
			i18n.NumberingActivatedBy, i18n.NumberingChange}),
		Empty:      ds.Empty{Icon: "code", Title: ds.M(i18n.NumberingVersionsEmpty)},
		Pagination: ds.Pagination{Next: l.More}}
	for _, r := range l.Rows {
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{number(r.Number), labelMsg(r.Source), numberingActiveTag(r.Active),
			ds.DateTime(r.ActivatedAt.UTC()), principal(r.ActivatedBy), numberingChangeLink(r.Change)}})
	}
	return t
}

// numberingActiveTag says whether a version is the active one.
func numberingActiveTag(active bool) ds.Tag {
	if active {
		return ds.Tag{Label: ds.M(i18n.NumberingActive), Tone: ds.Success}
	}
	return ds.Tag{Label: ds.M(i18n.NumberingInactive)}
}

// numberingChangeLink is the change request behind a version, or the
// dash where there is none or the person does not read them.
func numberingChangeLink(path string) templ.Component {
	if path == "" {
		return none
	}
	return ds.Link{Label: ds.M(i18n.NumberingChangeOpen), Href: path}
}

// ConfigVersion is one configuration version on the document template:
// how it came about and when, its document's sections with how many
// settings each holds, the chosen section's settings a page at a time,
// and, on the active version, the custom fields it declares. Every value
// is shown as the document writes it.
func ConfigVersion(s Shell, vp NumberingVersionPage) templ.Component {
	return Screen(s, numberingVersionDocument(vp))
}

// numberingVersionDocument fills the document.
func numberingVersionDocument(vp NumberingVersionPage) ds.DocumentPage {
	r := vp.Row
	facts := []ds.Fact{
		{Label: ds.M(i18n.NumberingSource), Value: labelMsg(r.Source)},
		{Label: ds.M(i18n.NumberingActivatedAt), Value: ds.DateTime(r.ActivatedAt.UTC())},
		{Label: ds.M(i18n.NumberingActivatedBy), Value: principal(r.ActivatedBy)},
	}
	if r.Change != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.NumberingChange), Value: numberingChangeLink(r.Change)})
	}
	if vp.RestoredFrom != 0 {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.NumberingRestored),
			Value: ds.Link{Label: ds.M(i18n.NumberingVersionOf, vp.RestoredFrom), Href: vp.Restored}})
	}
	header := ds.PageHeader{
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.NumberingNavVersions), Href: ConfigVersionsPath}, {Label: ds.M(i18n.NumberingVersionTitle)}},
		Title:      ds.M(i18n.NumberingVersionTitle), Code: strconv.Itoa(int(r.Number)), Status: numberingActiveTag(r.Active), Facts: ds.Facts{Items: facts},
	}
	cards := []templ.Component{ds.Card{Title: ds.M(i18n.NumberingSections), Body: numberingSectionsTable(vp.Sections)}}
	if vp.Section != "" {
		cards = append(cards, numberingSettingsCard(vp))
	}
	if len(vp.Custom) > 0 {
		cards = append(cards, numberingCustomCard(vp.Custom))
	}
	return ds.DocumentPage{Header: header, Body: ds.Group(cards...)}
}

// numberingSectionsTable is the document's sections by name, each
// leading to its settings.
func numberingSectionsTable(sections []NumberingSection) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.NumberingSections), Columns: columns([]i18n.Key{i18n.NumberingSection, i18n.NumberingSettings}, i18n.NumberingSettings),
		Empty: ds.Empty{Title: ds.M(i18n.NumberingSectionsEmpty)}}
	for _, s := range sections {
		t.Rows = append(t.Rows, ds.Row{Href: s.Path, Selected: s.Current, Cells: []templ.Component{ds.Code(s.Name), ds.Count(s.Settings)}})
	}
	return t
}

// numberingSettingsCard is the chosen section's settings, a page at a
// time: where each is in the document and its value. The values are the
// tenant's configuration, data that htmx reads nothing in.
func numberingSettingsCard(vp NumberingVersionPage) ds.Card {
	t := ds.Table{Caption: ds.M(i18n.NumberingSettingsOf, vp.Section), Density: "compact",
		Columns: columns([]i18n.Key{i18n.NumberingSetting, i18n.NumberingValue}),
		Empty:   ds.Empty{Title: ds.M(i18n.NumberingSettingsEmpty)},
		Pagination: ds.Pagination{Prev: vp.Prev, Next: vp.Next,
			Range: ds.M(i18n.NumberingSettingsRange, vp.At+min(1, len(vp.Settings)), vp.At+len(vp.Settings), vp.Total)}}
	for _, s := range vp.Settings {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{ds.Code(s.Path), ds.Excerpt(s.Value)}})
	}
	return ds.Card{Title: ds.M(i18n.NumberingSettingsOf, vp.Section), Body: ds.Inert(t)}
}

// numberingCustomCard links the custom fields of each entity the active
// version declares them for and the person may read.
func numberingCustomCard(links []NumberingCustomLink) ds.Card {
	items := make(ds.List, 0, len(links))
	for _, l := range links {
		items = append(items, ds.ListItem{Title: ds.Code(l.Entity), Href: l.Path})
	}
	return ds.Card{Title: ds.M(i18n.NumberingCustomTitle), Body: items}
}

// CustomFields is an entity's custom fields as the active configuration
// version declares them (getSchema): each field's name, title, type,
// whether it is required, its privacy class and its limits.
func CustomFields(s Shell, cp NumberingCustomPage) templ.Component {
	return Screen(s, numberingCustomDocument(cp))
}

// numberingCustomDocument fills the document.
func numberingCustomDocument(cp NumberingCustomPage) ds.DocumentPage {
	header := ds.PageHeader{
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.NumberingNavVersions), Href: ConfigVersionsPath}, {Label: ds.M(i18n.NumberingCustomTitle)}},
		Title:      ds.M(i18n.NumberingCustomTitle), Code: cp.Entity, Sub: ds.M(i18n.NumberingCustomLead),
		Facts: ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.NumberingSchemaVersion), Value: number(cp.Version)},
			{Label: ds.M(i18n.NumberingVersionNumber), Value: ds.Link{Label: ds.M(i18n.NumberingVersionOf, cp.ConfigVersion), Href: cp.Versions}}}},
	}
	t := ds.Table{Caption: ds.M(i18n.NumberingCustomTitle),
		Columns: columns([]i18n.Key{i18n.NumberingFieldName, i18n.NumberingFieldTitle, i18n.NumberingFieldType, i18n.NumberingFieldRequired,
			i18n.NumberingFieldPrivacy, i18n.NumberingFieldLimits}),
		Empty: ds.Empty{Title: ds.M(i18n.NumberingCustomEmpty)}}
	for _, f := range cp.Fields {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{ds.Code(f.Name), numberingFieldTitle(f), ds.Code(numberingFieldType(f)),
			yesNoTag(f.Required), numberingPrivacy(f.PII), numberingLimits(f)}})
	}
	return ds.DocumentPage{Header: header, Body: ds.Inert(t)}
}

// numberingFieldTitle is a field's title over its description, as the
// schema writes them, or the dash for none.
func numberingFieldTitle(f NumberingField) templ.Component {
	if f.Title == "" && f.Description == "" {
		return none
	}
	if f.Description == "" {
		return ds.Data(f.Title)
	}
	return ds.Group(ds.Data(f.Title), ds.Excerpt(f.Description))
}

// numberingFieldType is a field's type and format, and what a cost
// object field names.
func numberingFieldType(f NumberingField) string {
	out := f.Type
	if f.Format != "" {
		out += " · " + f.Format
	}
	if f.CostObject != "" {
		out += " · " + f.CostObject
	}
	return out
}

// numberingPrivacies are the words of a field's privacy class.
var numberingPrivacies = map[string]i18n.Key{"none": i18n.NumberingPIINone, "personal": i18n.NumberingPIIPersonal,
	"sensitive": i18n.NumberingPIISensitive}

// numberingPrivacy is a field's privacy class in its words, a class the
// catalog does not know as it is.
func numberingPrivacy(pii string) ds.Tag {
	tone := ds.Neutral
	if pii == "personal" || pii == "sensitive" {
		tone = ds.Warning
	}
	return ds.Tag{Label: labelMsg(Label{Key: numberingPrivacies[pii], Raw: pii}), Tone: tone, Small: true}
}

// numberingLimits are a field's limits in words: its longest length, its
// lowest and highest value and the values it takes; the dash for none.
func numberingLimits(f NumberingField) templ.Component {
	var parts []templ.Component
	if f.MaxLength > 0 {
		parts = append(parts, ds.M(i18n.NumberingMaxLength, f.MaxLength))
	}
	if f.Minimum != "" {
		parts = append(parts, ds.M(i18n.NumberingMinimum, f.Minimum))
	}
	if f.Maximum != "" {
		parts = append(parts, ds.M(i18n.NumberingMaximum, f.Maximum))
	}
	if len(f.Enum) > 0 {
		parts = append(parts, ds.M(i18n.NumberingOneOf, strings.Join(f.Enum, ", ")))
	}
	if len(parts) == 0 {
		return none
	}
	out := []templ.Component{parts[0]}
	for _, p := range parts[1:] {
		out = append(out, ds.Value("; "), p)
	}
	return ds.Group(out...)
}
