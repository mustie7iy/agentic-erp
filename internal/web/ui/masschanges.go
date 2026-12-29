package ui

import (
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// A mass change of materials (V342; ADR-0082 As built V342; lane
// scr147): the mass changes by status, each leading to its approval
// request, and the form that requests one for materials typed by number.

// The screens' addresses and the form's fields.
const (
	MassChangesPath      = "/material-mass-changes"
	NewMassChangePath    = MassChangesPath + "/new"
	FieldMassMaterials   = "materials"
	FieldMassStatus      = "plant_status"
	FieldMassValidFrom   = "status_valid_from"
	FieldMassReason      = "reason"
	MassChangeMaxNumbers = 100
)

// MassChangeRow is one mass change of the list.
type MassChangeRow struct {
	Number      string
	Status      Label
	Group       string
	Plant       templ.Component // the status it sets at a plant, nil for none
	Changed     int32
	Unchanged   int32
	RequestedBy Name
	At          time.Time
	Approval    string // its approval request, "" when it needed none
}

// MassChangeList is a page of mass changes under their status tabs.
type MassChangeList struct {
	Tabs    []StatusTab
	Rows    []MassChangeRow
	More    string
	New     bool // the person may request one
	Done    bool
	Invalid bool
	Refusal *Refusal
}

// MassChangeForm requests a mass change: what was typed, and what is
// wrong with it.
type MassChangeForm struct {
	Barred                                 bool
	CSRF, Key                              string
	Materials, Group, Status, From, Reason string
	Plants                                 []Option
	MaterialsError, GroupError, PlantError i18n.Key
	MaterialsArg                           string // the numbers MaterialsError names
	StatusError, FromError                 i18n.Key
	Refusal                                *Refusal
	Groups, Statuses                       Lookup // the tenant's material groups and plant statuses, chosen from
}

// MassChangePlant is the status a mass change sets at a plant: removed
// when status is "", from a day when one is given.
func MassChangePlant(plant, status string, from *time.Time) templ.Component {
	switch {
	case status == "":
		return ds.M(i18n.MassChangeRemoved, plant)
	case from == nil:
		return ds.M(i18n.MassChangeAtOnce, plant, status)
	}
	return ds.M(i18n.MassChangeFrom, plant, status, from.Format(time.DateOnly))
}

// MassChanges is the mass changes' list (listMaterialMassChanges), the
// newest first, with the way to request one for a person who may.
func MassChanges(s Shell, l MassChangeList) templ.Component { return Screen(s, massChangesPage(l)) }

// massChangesPage fills the list.
func massChangesPage(l MassChangeList) ds.ListPage {
	p := ds.ListPage{Header: ds.PageHeader{Title: ds.M(i18n.MassChangeTitle), Sub: ds.M(i18n.MassChangeLead), Tabs: statusTabs(i18n.MassChangeTabs, l.Tabs)}}
	if l.New {
		p.Header.Actions = ds.Button{Label: ds.M(i18n.MassChangeNew), Kind: ds.Primary, Href: NewMassChangePath, Icon: "add",
			Attrs: templ.Attributes{"id": "mass-change-new"}}
	}
	var notices []templ.Component
	if l.Done {
		notices = append(notices, ds.Message{Tone: ds.Success, ID: "mass-change-done", Title: ds.M(i18n.InvoiceDoneTitle), Body: ds.M(i18n.MassChangeDone)})
	}
	switch {
	case l.Invalid:
		notices = append(notices, ds.Message{Tone: ds.Danger, Title: ds.M(i18n.MassChangeRefused), Body: ds.M(i18n.FilterInvalid)})
	case l.Refusal != nil:
		notices = append(notices, RefusalMessage(*l.Refusal))
	default:
		p.Table = massChangesTable(l)
	}
	p.Notice = noticeGroup(notices)
	return p
}

// massChangesTable is a page of mass changes.
func massChangesTable(l MassChangeList) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.MassChangeTitle),
		Columns: columns([]i18n.Key{i18n.MassChangeNumber, i18n.MassChangeStatus, i18n.MassChangeGroup, i18n.MassChangePlantStatus, i18n.MassChangeChanged,
			i18n.MassChangeUnchanged, i18n.MassChangeRequestedBy, i18n.MassChangeRequestedAt, i18n.MassChangeApproval}, i18n.MassChangeChanged,
			i18n.MassChangeUnchanged),
		Empty:      ds.Empty{Icon: "barcode-scanner", Title: ds.M(i18n.MassChangeEmpty), Body: ds.M(i18n.MassChangeEmptyHint)},
		Pagination: ds.Pagination{Next: l.More}}
	for _, r := range l.Rows {
		plant, approval := templ.Component(none), templ.Component(none)
		if r.Plant != nil {
			plant = r.Plant
		}
		if r.Approval != "" {
			approval = ds.Link{Label: ds.M(i18n.MassChangeOpenApproval), Href: r.Approval}
		}
		group := templ.Component(none)
		if r.Group != "" {
			group = code(r.Group)
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{code(r.Number), massChangeStatus(r.Status), group, plant, number(r.Changed),
			number(r.Unchanged), principal(r.RequestedBy), ds.DateTime(r.At), approval}})
	}
	return t
}

// massChangeStatus is a mass change's status in its words.
func massChangeStatus(l Label) ds.Tag {
	switch l.Key {
	case i18n.MassChangeStatusApplied:
		return labelTag(l, ds.Success)
	case i18n.MassChangeStatusPending:
		return labelTag(l, ds.Info)
	case i18n.MassChangeStatusRejected:
		return labelTag(l, ds.Danger)
	default:
		return labelTag(l, ds.Neutral)
	}
}

// NewMassChange is the form that requests a mass change
// (createMaterialMassChange).
func NewMassChange(s Shell, f MassChangeForm) templ.Component { return Screen(s, newMassChangePage(f)) }

// newMassChangePage fills the form: the materials, the group, the plant
// status and why.
func newMassChangePage(f MassChangeForm) templ.Component {
	header := ds.PageHeader{Title: ds.M(i18n.MassChangeNew), Sub: ds.M(i18n.MassChangeFormLead),
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.MassChangeTitle), Href: MassChangesPath}, {Label: ds.M(i18n.MassChangeNew)}}}
	if f.Barred {
		return barredPage(header, i18n.MassChangeBarredTitle, i18n.MassChangeBarred)
	}
	materials := ds.Field{Kind: ds.TextAreaField, ID: "mass-materials", Name: FieldMassMaterials, Label: ds.M(i18n.MassChangeMaterials),
		Help: ds.M(i18n.MassChangeMaterialsHint), Value: f.Materials, Required: true, Wide: true}
	if f.MaterialsError != "" {
		materials.Error = ds.M(f.MaterialsError, f.MaterialsArg)
	}
	plants := append([]ds.Option{{Value: "", Label: ds.M(i18n.MassChangePlantNone)}}, options(f.Plants)...)
	what := []ds.Field{
		msgError(ds.Field{ID: "mass-group", Name: FieldMaterialGroup, Label: ds.M(i18n.MassChangeGroup), Help: ds.M(i18n.MassChangeGroupHint), Value: f.Group,
			Code: true, Optional: true, Pick: f.Groups.Choose(f.Group, true, "")}, f.GroupError),
		msgError(ds.Field{Kind: ds.SelectField, ID: "mass-plant", Name: FieldPlant, Label: ds.M(i18n.MassChangePlant), Options: plants, Optional: true},
			f.PlantError),
		msgError(ds.Field{ID: "mass-status", Name: FieldMassStatus, Label: ds.M(i18n.MassChangeStatusCode), Help: ds.M(i18n.MassChangeStatusCodeHint),
			Value: f.Status, Code: true, Optional: true, Pick: f.Statuses.Choose(f.Status, true, "")}, f.StatusError),
		msgError(ds.Field{Kind: ds.DateField, ID: "mass-from", Name: FieldMassValidFrom, Label: ds.M(i18n.MassChangeValidFrom),
			Help: ds.M(i18n.MassChangeValidFromHint), Value: f.From, Optional: true}, f.FromError),
		{Kind: ds.TextAreaField, ID: "mass-reason", Name: FieldMassReason, Label: ds.M(i18n.MassChangeReason), Value: f.Reason, Optional: true, Wide: true},
	}
	form := ds.Form{ID: "mass-change-form", Action: NewMassChangePath, CSRF: f.CSRF, Hidden: []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}},
		Sections: []ds.Section{{Fields: []ds.Field{materials}}, {Fields: what}},
		Actions:  formActions(i18n.MassChangeSubmit, "mass-change-save", i18n.MassChangeBack, MassChangesPath)}
	return ds.FormPage{Header: header, Notice: orderEntryNotice(false, f.Refusal), Form: form}
}
