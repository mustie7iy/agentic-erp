package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// GrcControl is a control's page on the document template (getControl;
// ADR-0078 §2-§3, §14): its code, objective, process, owner, how and how
// often it is performed, its framework references and its current
// sign-off period; what was just done or the API's refusal; its
// decisions (the withdrawal of its latest sign-off that stands, with a
// reason, and its retirement, both the dangerous kind); the ways to its
// forms for a person who may use each; and its tests and sign-offs,
// latest first. Its links are the matrix's, filtered by its process.
func GrcControl(s Shell, cp GrcControlPage) templ.Component { return Screen(s, grcControlDocument(cp)) }

// grcControlDocument fills the document.
func grcControlDocument(cp GrcControlPage) ds.DocumentPage {
	body := []templ.Component{}
	if d := grcControlDecisions(cp); len(d.Forms) > 0 {
		body = append(body, d)
	}
	body = append(body, grcControlWays(cp), ds.Card{Title: ds.M(i18n.GrcControlTestsTitle), Body: grcControlTests(cp)},
		ds.Card{Title: ds.M(i18n.GrcControlSignOffsTitle), Body: grcControlSignOffs(cp)})
	p := ds.DocumentPage{
		Header: ds.PageHeader{
			Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.GrcControlTitle), Href: GrcControlsPath}, {Label: ds.Raw(cp.Code)}},
			Title:      ds.M(i18n.GrcControlOne), Code: cp.Code, Sub: ds.Raw(cp.Objective), Status: grcControlTag(cp.Status, cp.State),
			Facts: grcControlFacts(cp),
		},
		Notice: doneOrRefused("grccontrol-done", cp.Done, cp.Refusal),
		Body:   ds.Group(body...),
	}
	if cp.Audit != "" {
		p.Header.Actions = ds.Button{Label: ds.M(i18n.AuditLink), Href: cp.Audit, Icon: "history"}
	}
	return p
}

// grcControlFacts are the control's key facts; its process, objective
// and references are the tenant's own words, data.
func grcControlFacts(cp GrcControlPage) ds.Facts {
	refs := none
	if len(cp.References) > 0 {
		items := make([]templ.Component, 0, len(cp.References))
		for _, r := range cp.References {
			items = append(items, ds.Data(r))
		}
		refs = ds.Group(items...)
	}
	return ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.GrcControlProcess), Value: ds.Data(cp.Process)},
		{Label: ds.M(i18n.GrcControlOwner), Value: principal(cp.Owner)}, {Label: ds.M(i18n.GrcControlFrequency), Value: labelMsg(cp.Frequency)},
		{Label: ds.M(i18n.GrcControlNature), Value: labelMsg(cp.Nature)}, {Label: ds.M(i18n.GrcControlRefsLabel), Value: refs},
		{Label: ds.M(i18n.GrcControlPeriod), Value: grcControlSigned(cp.Period, cp.SignedOff)}}}
}

// grcControlDecisions are the control's decisions, each nothing undoes:
// the withdrawal of its latest sign-off that stands, with the reason it
// requires, and its retirement.
func grcControlDecisions(cp GrcControlPage) ds.Decisions {
	d := ds.Decisions{Label: ds.M(i18n.GrcControlActions)}
	if w := cp.Withdraw; w != nil {
		reason := msgError(ds.Field{Kind: ds.TextAreaField, ID: "grccontrol-withdraw-reason", Name: FieldGrcControlReason,
			Label: ds.M(i18n.GrcControlWithdrawReason), Help: ds.M(i18n.ActionReasonHint), Value: w.Reason, Required: true}, w.Error)
		f := dangerFieldForm("grccontrol-withdraw", w.Action, w.CSRF, sentHidden(w.ETag, w.Key), i18n.GrcControlWithdrawHint,
			i18n.GrcControlWithdrawButton, reason)
		f.Title = ds.M(i18n.GrcControlWithdrawTitle, w.Period)
		d.Forms = append(d.Forms, f)
	}
	if a := cp.Retire; a != nil {
		d.Forms = append(d.Forms, ds.ActionForm{ID: "grccontrol-retire", Action: a.Action, CSRF: a.CSRF, Hidden: sentHidden(a.ETag, a.Key),
			Help: ds.M(i18n.GrcControlRetireHint), Submit: ds.Button{Label: ds.M(i18n.GrcControlRetireButton), Kind: ds.DangerKind,
				Attrs: templ.Attributes{"id": "grccontrol-retire-button"}}})
	}
	return d
}

// grcControlWays are the ways to the control's forms, each for a person
// who may use it, and to its links in the matrix; or why there are no
// forms.
func grcControlWays(cp GrcControlPage) templ.Component {
	var buttons []templ.Component
	add := func(href string, label i18n.Key, id, icon string) {
		if href != "" {
			buttons = append(buttons, ds.Button{Label: ds.M(label), Href: href, Icon: icon, Attrs: templ.Attributes{"id": id}})
		}
	}
	add(cp.Test, i18n.GrcControlTestButton, "grccontrol-test", "beaker")
	add(cp.SignOff, i18n.GrcControlSignOffButton, "grccontrol-sign-off", "signature")
	add(cp.Edit, i18n.GrcControlEditButton, "grccontrol-edit", "edit")
	add(cp.Link, i18n.GrcControlLinkButton, "grccontrol-link", "link")
	if len(buttons) == 0 {
		buttons = append(buttons, ds.Note{Body: ds.M(i18n.GrcControlNotYours), Muted: true})
	}
	add(cp.Matrix, i18n.GrcControlMatrixLinks, "grccontrol-matrix", "table")
	return ds.Region{Row: true, Body: ds.Group(buttons...)}
}

// grcControlTests are the control's tests, latest first, a page at a
// time; the API's refusal in their place.
func grcControlTests(cp GrcControlPage) templ.Component {
	if cp.TestsError != nil {
		return RefusalMessage(*cp.TestsError)
	}
	t := ds.Table{Caption: ds.M(i18n.GrcControlTestsTitle), Density: "compact",
		Columns:    columns([]i18n.Key{i18n.GrcControlTestedOn, i18n.GrcControlResult, i18n.GrcControlNote, i18n.GrcControlTestedBy}),
		Empty:      ds.Empty{Icon: "beaker", Title: ds.M(i18n.GrcControlTestsNone), Body: ds.M(i18n.GrcControlTestsNoneHint)},
		Pagination: ds.Pagination{Next: cp.TestsMore}}
	for _, r := range cp.Tests {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{ds.Date(r.On), grcControlResult(r.Result, r.State), ds.Excerpt(r.Note), principal(r.By)}})
	}
	return t
}

// grcControlSignOffs are the control's sign-offs, the latest period
// first, a withdrawn one with why, by whom and when; a page at a time,
// the API's refusal in their place.
func grcControlSignOffs(cp GrcControlPage) templ.Component {
	if cp.SignOffsError != nil {
		return RefusalMessage(*cp.SignOffsError)
	}
	t := ds.Table{Caption: ds.M(i18n.GrcControlSignOffsTitle), Density: "compact",
		Columns: columns([]i18n.Key{i18n.GrcControlPeriodOne, i18n.GrcControlConclusion, i18n.GrcControlComment, i18n.GrcControlSignedBy,
			i18n.GrcControlSignedAt, i18n.GrcControlStatus, i18n.GrcControlWithdrawn}),
		Empty:      ds.Empty{Icon: "signature", Title: ds.M(i18n.GrcControlSignOffsNone), Body: ds.M(i18n.GrcControlSignOffsNoneHint)},
		Pagination: ds.Pagination{Next: cp.SignOffsMore}}
	for _, r := range cp.SignOffs {
		withdrawn := none
		if !r.WithdrawnAt.IsZero() {
			withdrawn = ds.Group(ds.Excerpt(r.Reason), principal(r.WithdrawnBy), ds.DateTime(r.WithdrawnAt))
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{ds.Code(r.Period), grcControlConclusion(r.Conclusion, r.Concluded),
			ds.Excerpt(r.Comment), principal(r.By), ds.DateTime(r.At), grcControlSignOffTag(r.Status, r.State), withdrawn}})
	}
	return t
}

// grcControlConclusion is an owner's conclusion in words: effective in
// the success tone, with exceptions in the warning tone, not effective
// in the danger tone, any other neutral.
func grcControlConclusion(l Label, concluded string) ds.Tag {
	switch concluded {
	case "effective":
		return labelTag(l, ds.Success)
	case "effective_with_exceptions":
		return labelTag(l, ds.Warning)
	case "not_effective":
		return labelTag(l, ds.Danger)
	default:
		return labelTag(l, ds.Neutral)
	}
}

// grcControlSignOffTag is a sign-off's status in words: signed in the
// success tone, any other neutral.
func grcControlSignOffTag(l Label, state string) ds.Tag {
	if state == "signed" {
		return labelTag(l, ds.Success)
	}
	return labelTag(l, ds.Neutral)
}
