package ui

import (
	"strconv"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// ProfitCtrFormPage is the request of a new profit center
// (createProfitCenter, SAP KE51): it is created pending with a center
// change that a controller approves (ADR-0050 §11), so the page says the
// request waits. A person who may not request profit centers gets the
// page saying so in place of the form.
func ProfitCtrFormPage(s Shell, f ProfitCtrForm) templ.Component {
	return Screen(s, profitCtrFormPage(f))
}

// profitCtrFormPage fills the page, under the profit centers in the
// breadcrumb.
func profitCtrFormPage(f ProfitCtrForm) templ.Component {
	header := ds.PageHeader{Title: ds.M(i18n.ProfitCtrNewTitle), Sub: ds.M(i18n.ProfitCtrNewLead),
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.ProfitCtrTitle), Href: ProfitCentersPath}, {Label: ds.M(i18n.ProfitCtrNewTitle)}}}
	if f.Barred {
		return barredPage(header, i18n.ProfitCtrBarredTitle, i18n.ProfitCtrBarred)
	}
	fields := []ds.Field{
		{ID: "profitctr-code", Name: FieldProfitCtrCode, Label: ds.M(i18n.ProfitCtrCode), Help: ds.M(i18n.ProfitCtrCodeNewHint), Code: true, Required: true,
			Attrs: templ.Attributes{"autocomplete": "off"}},
		{ID: "profitctr-name", Name: FieldProfitCtrName, Label: ds.M(i18n.ProfitCtrName), Required: true},
		{Kind: ds.TextAreaField, ID: "profitctr-description", Name: FieldProfitCtrDescription, Label: ds.M(i18n.ProfitCtrDescription), Optional: true,
			Wide: true},
		{ID: "profitctr-responsible", Name: FieldProfitCtrResponsible, Label: ds.M(i18n.ProfitCtrResponsible), Help: ds.M(i18n.ProfitCtrResponsibleHint),
			Required: true},
	}
	if f.Segments != nil {
		fields = append(fields, profitCtrSegmentField("profitctr-segment", f.Segments, f.Values[FieldProfitCtrSegment]))
	}
	validity := []ds.Field{
		{Kind: ds.DateField, ID: "profitctr-from", Name: FieldProfitCtrFrom, Label: ds.M(i18n.ProfitCtrFrom), Help: ds.M(i18n.ProfitCtrFromHint), Required: true},
		{Kind: ds.DateField, ID: "profitctr-to", Name: FieldProfitCtrTo, Label: ds.M(i18n.ProfitCtrTo), Help: ds.M(i18n.ProfitCtrToHint), Optional: true},
		profitCtrReasonField(),
	}
	said := profitCtrSaid{values: f.Values, errs: f.Errors}
	form := ds.Form{ID: "profitctr-form", Action: NewProfitCenterPath, CSRF: f.CSRF, Hidden: []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}},
		Sections: []ds.Section{{Title: ds.M(i18n.ProfitCtrFormSection), Help: ds.M(i18n.ProfitCtrFormHelp), Fields: said.fields(fields)},
			{Title: ds.M(i18n.ProfitCtrValiditySection), Fields: said.fields(validity)}},
		Body: profitCtrCompanyBoxes(f.Companies, f.Errors[FieldProfitCtrCompanies], &said),
		Actions: ds.Region{Row: true, Body: ds.Group(
			ds.Button{Label: ds.M(i18n.ProfitCtrRequest), Kind: ds.Primary, Submit: true, Attrs: templ.Attributes{"id": "profitctr-save"}},
			ds.Button{Label: ds.M(i18n.ProfitCtrCancel), Kind: ds.Subtle, Href: ProfitCentersPath})}}
	form.Errors = said.summary()
	return ds.FormPage{Header: header, Notice: orderEntryNotice(false, f.Refusal), Form: form}
}

// profitCtrSaid is a form's values and what it says of its fields, and
// the links its error summary holds to each field in error, in the
// form's order.
type profitCtrSaid struct {
	values map[string]string
	errs   map[string]FormSaid
	wrong  []ds.Link
}

// fields are the fields with their values and errors, each in error
// linked from the summary.
func (s *profitCtrSaid) fields(fields []ds.Field) []ds.Field {
	for i := range fields {
		fields[i] = saidField(s.values, s.errs, fields[i])
		if _, bad := s.errs[fields[i].Name]; bad {
			s.wrong = append(s.wrong, ds.Link{Label: fields[i].Label, Href: "#" + fields[i].ID})
		}
	}
	return fields
}

// summary is the error summary above the form; nil with nothing wrong.
func (s *profitCtrSaid) summary() *ds.Message {
	if len(s.wrong) == 0 {
		return nil
	}
	return &ds.Message{ID: "profitctr-errors", Title: ds.M(i18n.ProfitCtrFormErrors), Items: s.wrong}
}

// profitCtrSegmentField is the choice of a segment, none first; the
// chosen one selected.
func profitCtrSegmentField(id string, segments []Option, chosen string) ds.Field {
	opts := []ds.Option{{Label: ds.M(i18n.ProfitCtrSegmentNone), Selected: chosen == ""}}
	for _, o := range segments {
		opts = append(opts, ds.Option{Value: o.Value, Label: ds.Raw(o.Text), Selected: o.Value == chosen})
	}
	return ds.Field{Kind: ds.SelectField, ID: id, Name: FieldProfitCtrSegment, Label: ds.M(i18n.ProfitCtrSegment), Help: ds.M(i18n.ProfitCtrSegmentHint),
		Options: opts}
}

// profitCtrReasonField is a request's reason, which the approver reads.
func profitCtrReasonField() ds.Field {
	return ds.Field{Kind: ds.TextAreaField, ID: "profitctr-reason", Name: FieldProfitCtrReason, Label: ds.M(i18n.ProfitCtrReason),
		Help: ds.M(i18n.ProfitCtrReasonHint), Required: true, Wide: true}
}

// profitCtrCompanyBoxes are the companies to choose, a box each in a
// table, with what is wrong with the choice; none to choose is said so.
func profitCtrCompanyBoxes(companies []ProfitCtrChoice, wrong FormSaid, said *profitCtrSaid) templ.Component {
	var parts []templ.Component
	if wrong != (FormSaid{}) {
		parts = append(parts, ds.Message{Tone: ds.Danger, ID: "profitctr-companies-error", Title: formSaid(wrong)})
		said.wrong = append(said.wrong, ds.Link{Label: ds.M(i18n.ProfitCtrCompanies), Href: "#profitctr-companies-error"})
	}
	if len(companies) == 0 {
		parts = append(parts, ds.Empty{Icon: "building", Title: ds.M(i18n.ProfitCtrNoCompany), Body: ds.M(i18n.ProfitCtrNoCompanyHint)})
		return ds.Card{Title: ds.M(i18n.ProfitCtrCompanies), Body: ds.Group(parts...)}
	}
	t := ds.Table{Caption: ds.M(i18n.ProfitCtrCompanies), Density: "compact", Columns: columns([]i18n.Key{i18n.ProfitCtrCompany})}
	for i, c := range companies {
		box := ds.Check{ID: "profitctr-company-" + strconv.Itoa(i), Name: FieldProfitCtrCompanies, Value: c.Value, Label: ds.Raw(c.Text), Checked: c.Chosen}
		if wrong != (FormSaid{}) {
			box.DescribedBy = "profitctr-companies-error"
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{box}})
	}
	parts = append(parts, ds.Note{Body: ds.M(i18n.ProfitCtrCompaniesHint), Muted: true}, t)
	return ds.Card{Title: ds.M(i18n.ProfitCtrCompanies), Body: ds.Group(parts...)}
}

// profitCtrVerbs are what each of a profit center's forms says: its
// title, what follows from it, and its button.
var profitCtrVerbs = map[string]struct{ title, help, submit i18n.Key }{
	ProfitCtrEdit:   {i18n.ProfitCtrEditTitle, i18n.ProfitCtrEditHelp, i18n.ProfitCtrEditSubmit},
	ProfitCtrRedate: {i18n.ProfitCtrRedateTitle, i18n.ProfitCtrRedateHelp, i18n.ProfitCtrRedateSubmit},
	ProfitCtrLock:   {i18n.ProfitCtrLockTitle, i18n.ProfitCtrLockHelp, i18n.ProfitCtrLockSubmit},
	ProfitCtrMove:   {i18n.ProfitCtrMoveTitle, i18n.ProfitCtrMoveHelp, i18n.ProfitCtrMoveSubmit},
	ProfitCtrAssign: {i18n.ProfitCtrAssignTitle, i18n.ProfitCtrAssignHelp, i18n.ProfitCtrAssignSubmit},
}

// ProfitCtrTitleOf is the title of a profit center's form verb.
func ProfitCtrTitleOf(verb string) i18n.Key { return profitCtrVerbs[verb].title }

// ProfitCtrRequestPage is one of a profit center's forms: its texts,
// changed at once, or a request of a new validity, a lock, another
// segment or further companies, each of which waits for approval. The
// lock's button is the dangerous kind: postings to the center are refused
// while it holds. A person who may not change profit centers gets the
// page saying so in place of the form.
func ProfitCtrRequestPage(s Shell, f ProfitCtrRequest) templ.Component {
	return Screen(s, profitCtrRequestPage(f))
}

// profitCtrRequestPage fills the page, under the profit center in the
// breadcrumb.
func profitCtrRequestPage(f ProfitCtrRequest) templ.Component {
	v := profitCtrVerbs[f.Verb]
	header := ds.PageHeader{Title: ds.M(v.title), Code: f.Code, Sub: ds.Raw(f.Name), Breadcrumb: ds.Breadcrumb{
		{Label: ds.M(i18n.ProfitCtrTitle), Href: ProfitCentersPath}, {Label: ds.Raw(f.Code), Href: f.Back}, {Label: ds.M(v.title)}}}
	if f.Barred {
		return barredPage(header, i18n.ProfitCtrChangeBarredTitle, i18n.ProfitCtrChangeBarred)
	}
	said := profitCtrSaid{values: f.Values, errs: f.Errors}
	submit := ds.Button{Label: ds.M(v.submit), Kind: ds.Primary, Submit: true, Attrs: templ.Attributes{"id": "profitctr-submit"}}
	if f.Verb == ProfitCtrLock {
		submit.Kind = ds.DangerKind
	}
	form := ds.Form{ID: "profitctr-request", Action: f.Action, CSRF: f.CSRF, Hidden: sentHidden(f.ETag, f.Key),
		Sections: []ds.Section{{Help: ds.M(v.help), Fields: said.fields(profitCtrVerbFields(f))}},
		Actions:  ds.Region{Row: true, Body: ds.Group(submit, ds.Button{Label: ds.M(i18n.ProfitCtrCancel), Kind: ds.Subtle, Href: f.Back})}}
	if f.Verb == ProfitCtrAssign {
		form.Body = profitCtrCompanyBoxes(f.Companies, f.Errors[FieldProfitCtrCompanies], &said)
		header.Facts = ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.ProfitCtrAssigned), Value: profitCtrCompanies(f.Assigned)}}}
	}
	form.Errors = said.summary()
	return ds.FormPage{Header: header, Notice: orderEntryNotice(false, f.Refusal), Form: form}
}

// profitCtrVerbFields are the fields the verb's form asks for.
func profitCtrVerbFields(f ProfitCtrRequest) []ds.Field {
	from := ds.Field{Kind: ds.DateField, ID: "profitctr-from", Name: FieldProfitCtrFrom, Label: ds.M(i18n.ProfitCtrFrom)}
	to := ds.Field{Kind: ds.DateField, ID: "profitctr-to", Name: FieldProfitCtrTo, Label: ds.M(i18n.ProfitCtrTo), Optional: true}
	switch f.Verb {
	case ProfitCtrEdit:
		return []ds.Field{
			{ID: "profitctr-name", Name: FieldProfitCtrName, Label: ds.M(i18n.ProfitCtrName), Required: true},
			{Kind: ds.TextAreaField, ID: "profitctr-description", Name: FieldProfitCtrDescription, Label: ds.M(i18n.ProfitCtrDescription),
				Help: ds.M(i18n.ProfitCtrDescriptionClear), Optional: true, Wide: true},
			{ID: "profitctr-responsible", Name: FieldProfitCtrResponsible, Label: ds.M(i18n.ProfitCtrResponsible), Required: true},
		}
	case ProfitCtrRedate:
		from.Help, from.Optional = ds.M(i18n.ProfitCtrRedateFromHint), true
		to.Help = ds.M(i18n.ProfitCtrRedateToHint)
		return []ds.Field{from, to, profitCtrReasonField()}
	case ProfitCtrLock:
		chosen := f.Values[FieldProfitCtrLocked]
		lock := ds.Field{Kind: ds.SelectField, ID: "profitctr-locked", Name: FieldProfitCtrLocked, Label: ds.M(i18n.ProfitCtrLockChoice), Required: true,
			Options: []ds.Option{{Value: ProfitCtrLockOn, Label: ds.M(i18n.ProfitCtrLockOn), Selected: chosen != ProfitCtrLockOff},
				{Value: ProfitCtrLockOff, Label: ds.M(i18n.ProfitCtrLockOff), Selected: chosen == ProfitCtrLockOff}}}
		from.Help, from.Required = ds.M(i18n.ProfitCtrLockFromHint), true
		to.Help = ds.M(i18n.ProfitCtrLockToHint)
		return []ds.Field{lock, from, to, profitCtrReasonField()}
	case ProfitCtrMove:
		return []ds.Field{profitCtrSegmentField("profitctr-segment", f.Segments, f.Values[FieldProfitCtrSegment]), profitCtrReasonField()}
	}
	return []ds.Field{profitCtrReasonField()} // ProfitCtrAssign: its companies are the form's body
}

// ProfitCtrSegmentFormPage is the form of a new segment (createSegment)
// or of a segment's texts (updateSegment), both made at once: a segment
// changes nothing until a profit center names it, which is an approved
// change. A person who may not change segments gets the page saying so
// in place of the form.
func ProfitCtrSegmentFormPage(s Shell, f ProfitCtrSegmentForm) templ.Component {
	return Screen(s, profitCtrSegmentFormPage(f))
}

// profitCtrSegmentFormPage fills the page, under the segments (and the
// segment) in the breadcrumb.
func profitCtrSegmentFormPage(f ProfitCtrSegmentForm) templ.Component {
	title, submit := i18n.ProfitCtrSegmentNewTitle, i18n.ProfitCtrSegmentCreate
	crumbs := ds.Breadcrumb{{Label: ds.M(i18n.ProfitCtrSegmentsTitle), Href: SegmentsPath}}
	if f.Edit {
		title, submit = i18n.ProfitCtrSegmentEditTitle, i18n.ProfitCtrSegmentSave
		crumbs = append(crumbs, ds.Crumb{Label: ds.Raw(f.Code), Href: f.Back})
	}
	header := ds.PageHeader{Title: ds.M(title), Code: f.Code, Breadcrumb: append(crumbs, ds.Crumb{Label: ds.M(title)})}
	if f.Barred {
		return barredPage(header, i18n.ProfitCtrSegmentBarredTitle, i18n.ProfitCtrSegmentBarred)
	}
	var fields []ds.Field
	hidden := []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}}
	if f.Edit {
		hidden = sentHidden(f.ETag, f.Key)
	} else {
		fields = append(fields, ds.Field{ID: "segment-code", Name: FieldProfitCtrCode, Label: ds.M(i18n.ProfitCtrCode), Help: ds.M(i18n.ProfitCtrCodeNewHint),
			Code: true, Required: true, Attrs: templ.Attributes{"autocomplete": "off"}})
	}
	description := ds.Field{Kind: ds.TextAreaField, ID: "segment-description", Name: FieldProfitCtrDescription, Label: ds.M(i18n.ProfitCtrDescription),
		Optional: true, Wide: true}
	if f.Edit {
		description.Help = ds.M(i18n.ProfitCtrDescriptionClear)
	}
	fields = append(fields, ds.Field{ID: "segment-name", Name: FieldProfitCtrName, Label: ds.M(i18n.ProfitCtrName), Required: true}, description)
	said := profitCtrSaid{values: f.Values, errs: f.Errors}
	form := ds.Form{ID: "segment-form", Action: f.Action, CSRF: f.CSRF, Hidden: hidden,
		Sections: []ds.Section{{Help: ds.M(i18n.ProfitCtrSegmentFormHelp), Fields: said.fields(fields)}},
		Actions: ds.Region{Row: true, Body: ds.Group(ds.Button{Label: ds.M(submit), Kind: ds.Primary, Submit: true, Attrs: templ.Attributes{"id": "segment-save"}},
			ds.Button{Label: ds.M(i18n.ProfitCtrCancel), Kind: ds.Subtle, Href: f.Back})}}
	form.Errors = said.summary()
	return ds.FormPage{Header: header, Notice: orderEntryNotice(false, f.Refusal), Form: form}
}
