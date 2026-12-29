package ui

import (
	"net/url"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// MaterialFilters are the materials' list's filters as the person chose
// them: the status (the tabs), the plant, the material type and group,
// the exact number and the exact GTIN of one of its units.
type MaterialFilters struct {
	Status, Number, Group, Gtin string
	Plants                      []Option
	Types                       []LabelOption
	Materials, Groups           Lookup // the pick lists the number is searched in and the group chosen from
	NumberError                 i18n.Key
}

// MaterialRow is a material of the list as the API gives it: its plants
// by code, and whether a change of it waits for approval.
type MaterialRow struct {
	Path, Number, Description, Group, Unit, Plants string
	Type, Status                                   Label
	Pending                                        bool
}

// MaterialList is a page of the materials' list, the API's refusal, or
// that a filter is no valid value; New is the new material's form for a
// person who may request one.
type MaterialList struct {
	Tabs    []StatusTab
	Filters MaterialFilters
	Rows    []MaterialRow
	More    string
	New     bool
	Invalid bool
	Refusal *Refusal
}

// Materials is the material master's list (ADR-0082, ADR-0085): the
// statuses as tabs, filtered by plant, type, group, number and GTIN,
// each material linked to its page; the material changes, and the new
// material's form for a person who may request one.
func Materials(s Shell, l MaterialList) templ.Component {
	return Screen(s, materialsPage(l))
}

// materialsPage fills the list.
func materialsPage(l MaterialList) ds.ListPage {
	actions := []templ.Component{ds.Button{Label: ds.M(i18n.MaterialChangesNav), Href: MaterialChangesPath, Icon: "history"}}
	if l.New {
		actions = append(actions, ds.Button{Label: ds.M(i18n.MaterialFormNew), Kind: ds.Primary, Href: NewMaterialPath, Icon: "add"})
	}
	p := ds.ListPage{
		Header: ds.PageHeader{Title: ds.M(i18n.MaterialTitle), Sub: ds.M(i18n.MaterialLead), Tabs: statusTabs(i18n.MaterialStatusNav, l.Tabs),
			Actions: ds.Group(actions...)},
		Filters: materialFilters(l.Filters),
	}
	switch {
	case l.Invalid:
		p.Notice = ds.Message{Tone: ds.Danger, Title: ds.M(i18n.MaterialRefused), Body: ds.M(i18n.MaterialFilterInvalid)}
	case l.Refusal != nil:
		p.Notice = RefusalMessage(*l.Refusal)
	case l.Filters.NumberError == "": // a number that is no entry of the list is said on its filter, and nothing is listed
		p.Table = materialsTable(l)
	}
	return p
}

// materialFilters are the list's filters, a plain GET form keeping the
// status. The plants are not offered when they could not be listed.
func materialFilters(f MaterialFilters) ds.FilterBar {
	bar := ds.FilterBar{Action: MaterialsPath, Hidden: []ds.Hidden{{Name: FieldStatus, Value: f.Status}},
		Clear: MaterialsFor(url.Values{FieldStatus: {f.Status}})}
	if f.Plants != nil {
		all := []ds.Option{{Label: ds.M(i18n.MaterialPlantAll)}}
		bar.Fields = append(bar.Fields, ds.Field{Kind: ds.SelectField, ID: "materials-plant", Name: FieldPlant, Label: ds.M(i18n.MaterialPlant),
			Options: append(all, options(f.Plants)...)})
	}
	bar.Fields = append(bar.Fields,
		ds.Field{Kind: ds.SelectField, ID: "materials-type", Name: FieldMaterialType, Label: ds.M(i18n.MaterialType),
			Options: labelOptions(i18n.MaterialTypeAll, f.Types)},
		filtered(ds.Field{ID: "materials-group", Name: FieldMaterialGroup, Label: ds.M(i18n.MaterialGroup), Value: f.Group, Code: true},
			f.Groups.Filter(f.Group, i18n.InvoicesStatusAll)),
		materialFilter(msgError(ds.Field{ID: "materials-number", Name: FieldMaterial, Label: ds.M(i18n.MaterialNumberFilter),
			Help: ds.M(i18n.MaterialNumberHint), Value: f.Number, Code: true}, f.NumberError), f.Materials),
		ds.Field{ID: "materials-gtin", Name: FieldMaterialGtin, Label: ds.M(i18n.MaterialGtin), Value: f.Gtin, Code: true,
			Attrs: templ.Attributes{"inputmode": "numeric"}})
	return bar
}

// materialsTable is a page of materials. A description is the tenant's
// text, shown as data.
func materialsTable(l MaterialList) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.MaterialTitle),
		Columns: columns([]i18n.Key{i18n.MaterialNumber, i18n.MaterialDescription, i18n.MaterialType, i18n.MaterialGroup, i18n.MaterialBaseUnit,
			i18n.MaterialPlants, i18n.MaterialStatus}),
		Empty:      ds.Empty{Icon: "barcode-scanner", Title: ds.M(i18n.MaterialEmpty), Body: ds.M(i18n.MaterialEmptyBody)},
		Pagination: ds.Pagination{Next: l.More},
	}
	for _, r := range l.Rows {
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{ds.Code(r.Number), ds.Excerpt(r.Description), labelMsg(r.Type),
			code(r.Group), code(r.Unit), dataOrNone(r.Plants), materialState(r.Status, r.Pending)}})
	}
	return t
}

// dataOrNone is another party's text, or the dash where there is none.
func dataOrNone(s string) templ.Component {
	if s == "" {
		return none
	}
	return ds.Data(s)
}

// materialTones are the tones of a material's statuses: active is
// usable, pending waits, blocked is kept but not used; any other is
// neutral.
var materialTones = map[i18n.Key]string{i18n.MaterialStatusActive: ds.Success, i18n.MaterialStatusPending: ds.Warning,
	i18n.MaterialStatusBlocked: ds.Danger}

// materialState is a material's status in words and, while one waits,
// that a change of it waits for approval.
func materialState(status Label, pending bool) templ.Component {
	tag := labelTag(status, materialTones[status.Key])
	if !pending {
		return tag
	}
	return ds.Group(tag, ds.Value(" "), ds.Tag{Label: ds.M(i18n.MaterialChangeWaiting), Tone: ds.Warning, Small: true})
}
