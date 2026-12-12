package ui

import (
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// MaterialChangeList is a page of the material changes: the statuses as
// tabs (pending first), the kind chosen, the changes with the next
// page's way, the API's refusal, or that a filter is no valid value.
type MaterialChangeList struct {
	Tabs    []StatusTab
	Status  string
	Kinds   []LabelOption
	Rows    []MaterialChangeRow
	More    string
	Invalid bool
	Refusal *Refusal
}

// MaterialChanges is the material changes' list (ADR-0082 §9, ADR-0085):
// the governed creations, changes, blocks and unblocks of materials by
// status, the pending ones first, each linked to its page.
func MaterialChanges(s Shell, l MaterialChangeList) templ.Component {
	return Screen(s, materialChangesPage(l))
}

// materialChangesPage fills the list.
func materialChangesPage(l MaterialChangeList) ds.ListPage {
	p := ds.ListPage{
		Header: ds.PageHeader{Breadcrumb: materialCrumbs(ds.M(i18n.MaterialChangesNav)), Title: ds.M(i18n.MaterialChangesNav),
			Sub: ds.M(i18n.MaterialChangesLead), Tabs: statusTabs(i18n.MaterialChangeStatusNav, l.Tabs)},
		Filters: ds.FilterBar{Action: MaterialChangesPath, Hidden: []ds.Hidden{{Name: FieldStatus, Value: l.Status}},
			Fields: []ds.Field{{Kind: ds.SelectField, ID: "changes-kind", Name: FieldMaterialKind, Label: ds.M(i18n.MaterialChangeKind),
				Options: labelOptions(i18n.MaterialChangeKindAll, l.Kinds)}}},
	}
	if chosen(l.Kinds) {
		p.Filters.Clear = MaterialChangesFor(statusOnly(l.Status))
	}
	switch {
	case l.Invalid:
		p.Notice = ds.Message{Tone: ds.Danger, Title: ds.M(i18n.MaterialChangesRefused), Body: ds.M(i18n.FilterInvalid)}
	case l.Refusal != nil:
		p.Notice = RefusalMessage(*l.Refusal)
	default:
		p.Table = materialChanges(l.Rows, l.More, true)
	}
	return p
}

// materialChanges are a page of material changes, each linked to its
// page; in the changes' list (list) with its material and who asked for
// it, on a material's page without.
func materialChanges(rows []MaterialChangeRow, more string, list bool) ds.Table {
	labels := []i18n.Key{i18n.MaterialChangeNumber, i18n.MaterialChangeKind, i18n.MaterialStatus, i18n.MaterialChangeReason,
		i18n.MaterialChangeCreated, i18n.MaterialChangeApplied}
	if list {
		labels = []i18n.Key{i18n.MaterialChangeNumber, i18n.MaterialOne, i18n.MaterialChangeKind, i18n.MaterialStatus, i18n.MaterialChangeReason,
			i18n.MaterialChangeBy, i18n.MaterialChangeCreated, i18n.MaterialChangeApplied}
	}
	t := ds.Table{
		Caption:    ds.M(i18n.MaterialChangesTitle),
		Columns:    columns(labels),
		Empty:      ds.Empty{Icon: "history", Title: ds.M(i18n.MaterialChangesNone)},
		Pagination: ds.Pagination{Next: more},
	}
	if !list {
		t.Density = "compact"
	}
	for _, c := range rows {
		cells := []templ.Component{ds.Code(c.Number)}
		if list {
			cells = append(cells, partyCell(c.Material))
		}
		cells = append(cells, labelMsg(c.Kind), changeState(c))
		cells = append(cells, ds.Excerpt(c.Reason))
		if list {
			cells = append(cells, principal(c.By))
		}
		t.Rows = append(t.Rows, ds.Row{Href: c.Path, Cells: append(cells, ds.Date(c.Created), optionalDate(c.Applied))})
	}
	return t
}

// changeTones are the tones of a material change's statuses.
var changeTones = map[i18n.Key]string{i18n.MaterialChangePending: ds.Warning, i18n.MaterialChangeAppliedStatus: ds.Success,
	i18n.MaterialChangeRejected: ds.Danger}

// changeState is a change's status in words and, while its material
// waits to be confirmed no duplicate, that it does.
func changeState(c MaterialChangeRow) templ.Component {
	tag := labelTag(c.Status, changeTones[c.Status.Key])
	if !c.Unconfirmed {
		return tag
	}
	return ds.Group(tag, ds.Value(" "), ds.Tag{Label: ds.M(i18n.MaterialChangeUnconfirmed), Tone: ds.Warning, Small: true})
}

// MaterialRequested is what a change asks for, each field absent ("" or
// nil) when it leaves it as it is: a create's names the whole material.
type MaterialRequested struct {
	Description, Language, Unit, Group string
	Type, Status                       Label
	Batch, Serial                      *bool
	Texts                              []MaterialText
	Plants                             []MaterialPlantRow
	Units                              []MaterialUnitRow
}

// MaterialDuplicate is a material the new one may duplicate: its number
// linked to its page, its description and the one that matched, why it
// is listed and how similar it is.
type MaterialDuplicate struct {
	Path, Number, Description, Matched string
	Reason                             Label
	Score                              int
}

// MaterialConfirm is the form that confirms a new material is no
// duplicate: posted with the change's ETag and its own idempotency key.
type MaterialConfirm struct{ Action, CSRF, ETag, Key string }

// MaterialChangePage is one material change: its header, what it asks
// for, the materials it may duplicate, who asked for it, confirmed it no
// duplicate and decided it and when, its approval request ("" for a
// person who may not read it, or none), the confirmation's form for a
// person who may confirm it, a notice of what was just done and the
// API's refusal of the confirmation.
type MaterialChangePage struct {
	Change      MaterialChangeRow
	Requested   MaterialRequested
	Duplicates  []MaterialDuplicate
	Required    bool
	Confirmed   *time.Time
	ConfirmedBy Name
	Decided     *time.Time
	DecidedBy   Name
	Request     string
	Confirm     *MaterialConfirm
	Done        i18n.Key
	Refusal     *Refusal
}

// MaterialChangeDocument is one material change on the document template
// (ADR-0085): its number, status and material in the header, the
// confirmation first when it waits for one, what it asks for, the
// possible duplicates and its history.
func MaterialChangeDocument(s Shell, cp MaterialChangePage) templ.Component {
	return Screen(s, materialChangeDocument(cp))
}

// materialChangeDocument fills the document.
func materialChangeDocument(cp MaterialChangePage) ds.DocumentPage {
	c := cp.Change
	facts := []ds.Fact{{Label: ds.M(i18n.MaterialChangeKind), Value: labelMsg(c.Kind)},
		{Label: ds.M(i18n.MaterialOne), Value: materialLink(c.Material, c.MaterialPath)}, {Label: ds.M(i18n.MaterialChangeBy), Value: principal(c.By)},
		{Label: ds.M(i18n.MaterialChangeCreated), Value: ds.Date(c.Created)}}
	if cp.Request != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.MaterialChangeRequest), Value: ds.Link{Label: ds.M(i18n.MaterialChangeRequestOpen), Href: cp.Request}})
	}
	p := ds.DocumentPage{
		Header: ds.PageHeader{Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.MaterialTitle), Href: MaterialsPath},
			{Label: ds.M(i18n.MaterialChangesNav), Href: MaterialChangesPath}, {Label: ds.Raw(c.Number)}}, Title: ds.M(i18n.MaterialChangeOne),
			Code: c.Number, Status: changeState(c), Facts: ds.Facts{Items: facts}},
		Timeline: changeTimeline(cp),
		History:  ds.M(i18n.MaterialChangeHistory),
	}
	switch {
	case cp.Refusal != nil:
		p.Notice = RefusalMessage(*cp.Refusal)
	case cp.Done != "":
		p.Notice = ds.Message{Tone: ds.Success, Title: ds.M(i18n.InvoiceDoneTitle), Body: ds.M(cp.Done)}
	}
	var body []templ.Component
	if cp.Confirm != nil {
		body = append(body, ds.Decisions{Label: ds.M(i18n.MaterialChangeDecisions), Forms: []ds.ActionForm{confirmForm(*cp.Confirm)}})
	}
	if c.Reason != "" {
		body = append(body, ds.Card{Title: ds.M(i18n.MaterialChangeReason), Body: ds.Data(c.Reason)})
	}
	body = append(body, ds.Card{Title: ds.M(i18n.MaterialChangeAsked), Body: requestedFacts(cp.Requested)})
	if r := cp.Requested; len(r.Texts) > 0 {
		body = append(body, ds.Card{Title: ds.M(i18n.MaterialTextsTitle), Body: materialTexts(r.Texts)})
	}
	if r := cp.Requested; len(r.Plants) > 0 {
		body = append(body, ds.Card{Title: ds.M(i18n.MaterialPlantsTitle), Body: materialPlants(r.Plants)})
	}
	if r := cp.Requested; len(r.Units) > 0 {
		body = append(body, ds.Card{Title: ds.M(i18n.MaterialUnitsTitle), Body: materialUnits(r.Units)})
	}
	if c.Kind.Raw == "create" {
		body = append(body, ds.Card{Title: ds.M(i18n.MaterialDuplicatesTitle), Body: materialDuplicates(cp.Duplicates)})
	}
	p.Body = ds.Group(body...)
	return p
}

// materialLink is a material by number and description, linked to its
// page.
func materialLink(m PartyName, path string) templ.Component {
	return ds.Group(ds.Link{Label: ds.Raw(m.Number), Href: path, Code: true}, ds.Value(" "), ds.Data(m.Name))
}

// confirmForm is the confirmation that the new material is no duplicate
// of the similar ones listed: the approval waits for it.
func confirmForm(c MaterialConfirm) ds.ActionForm {
	return ds.ActionForm{ID: "change-confirm", Action: c.Action, CSRF: c.CSRF, Hidden: sentHidden(c.ETag, c.Key), Help: ds.M(i18n.MaterialConfirmHint),
		Submit: ds.Button{Label: ds.M(i18n.MaterialConfirmButton), Kind: ds.Primary, Attrs: templ.Attributes{"id": "change-confirm-button"}}}
}

// requestedFacts are the fields the change sets, each as asked; that it
// sets none of them (a change of plants or units alone) is said.
func requestedFacts(r MaterialRequested) templ.Component {
	var facts []ds.Fact
	add := func(label i18n.Key, set bool, value templ.Component) {
		if set {
			facts = append(facts, ds.Fact{Label: ds.M(label), Value: value})
		}
	}
	add(i18n.MaterialDescription, r.Description != "", ds.Data(r.Description))
	add(i18n.MaterialLanguage, r.Language != "", ds.Code(r.Language))
	add(i18n.MaterialType, r.Type.Raw != "", labelMsg(r.Type))
	add(i18n.MaterialGroup, r.Group != "", ds.Code(r.Group))
	add(i18n.MaterialBaseUnit, r.Unit != "", ds.Code(r.Unit))
	add(i18n.MaterialStatus, r.Status.Raw != "", labelTag(r.Status, materialTones[r.Status.Key]))
	if r.Batch != nil {
		add(i18n.MaterialBatch, true, yesNo(*r.Batch))
	}
	if r.Serial != nil {
		add(i18n.MaterialSerial, true, yesNo(*r.Serial))
	}
	if len(facts) == 0 {
		return ds.Note{Body: ds.M(i18n.MaterialChangeNoFields), Muted: true}
	}
	return ds.Facts{Rows: true, Items: facts}
}

// materialDuplicates are the materials a new one may duplicate, as they
// were when it was asked for, each linked to its page.
func materialDuplicates(rows []MaterialDuplicate) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.MaterialDuplicatesTitle),
		Columns: columns([]i18n.Key{i18n.MaterialNumber, i18n.MaterialDescription, i18n.MaterialDuplicateReason, i18n.MaterialDuplicateScore,
			i18n.MaterialDuplicateMatched}, i18n.MaterialDuplicateScore),
		Empty:   ds.Empty{Icon: "checkmark", Title: ds.M(i18n.MaterialDuplicatesNone)},
		Density: "compact",
	}
	for _, d := range rows {
		t.Rows = append(t.Rows, ds.Row{Href: d.Path, Cells: []templ.Component{ds.Code(d.Number), ds.Data(d.Description), labelMsg(d.Reason),
			ds.M(i18n.MaterialDuplicateScoreOf, d.Score), ds.Data(d.Matched)}})
	}
	return t
}

// changeTimeline is the change's history: asked for, confirmed no
// duplicate, then applied, or rejected or withdrawn.
func changeTimeline(cp MaterialChangePage) ds.Timeline {
	c := cp.Change
	t := ds.Timeline{{Icon: "add", Tone: ds.Info, Who: ds.Raw(c.By.Text), Agent: c.By.Agent, What: ds.M(i18n.MaterialEventAsked), At: c.Created}}
	if cp.Confirmed != nil {
		t = append(t, ds.Event{Icon: "checkmark", Tone: ds.Success, Who: ds.Raw(cp.ConfirmedBy.Text), Agent: cp.ConfirmedBy.Agent,
			What: ds.M(i18n.MaterialEventConfirmed), At: *cp.Confirmed})
	}
	switch {
	case c.Applied != nil:
		t = append(t, ds.Event{Icon: "checkmark", Tone: ds.Success, What: ds.M(i18n.MaterialEventApplied), At: *c.Applied})
	case cp.Decided != nil:
		t = append(t, ds.Event{Tone: ds.Danger, Who: ds.Raw(cp.DecidedBy.Text), Agent: cp.DecidedBy.Agent, What: labelMsg(c.Status), At: *cp.Decided})
	case c.Status.Key == i18n.MaterialChangePending:
		t = append(t, ds.Event{Tone: "pending", What: ds.M(i18n.MaterialEventWaiting)})
	}
	return t
}
