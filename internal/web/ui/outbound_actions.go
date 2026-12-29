package ui

import (
	"strconv"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// outboundDecisions are the delivery's actions in its status, or why
// there are none: picking and the goods issue (whole, or partial on a
// page of its own), the release of its trade compliance block, its short
// closure and cancellation, the reversal of its goods issue or of a
// partial one, and the customer's receipt. Nothing is drawn for a
// delivery that takes no action.
func outboundDecisions(op OutboundPage) ds.Decisions {
	a := op.Actions
	d := ds.Decisions{Label: ds.M(i18n.OutboundActionsTitle)}
	switch {
	case a.Why != "":
		d.Note = ds.Note{Body: ds.M(a.Why)}
	case a.Partial != "":
		d.Note = ds.Link{Label: ds.M(i18n.OutboundPartialLink), Href: a.Partial, Standalone: true}
	}
	if a.Pick != nil {
		d.Forms = append(d.Forms, outboundPickForm(*a.Pick))
	}
	if a.Issue != nil {
		d.Forms = append(d.Forms, outboundSimpleForm("outbound-issue", *a.Issue, i18n.OutboundIssueHint, i18n.OutboundIssueButton, ""))
	}
	if a.Release != nil {
		d.Forms = append(d.Forms, outboundSimpleForm("outbound-release", *a.Release, i18n.OutboundReleaseHint, i18n.OutboundReleaseButton, ""))
	}
	if a.Proof != nil {
		d.Forms = append(d.Forms, outboundProofForm(*a.Proof))
	}
	if a.Reverse != nil {
		d.Forms = append(d.Forms, outboundSimpleForm("outbound-reverse", *a.Reverse, i18n.OutboundReverseHint, i18n.OutboundReverseButton, ds.DangerKind))
	}
	for _, pi := range op.Partials {
		if pi.Reverse != nil {
			d.Forms = append(d.Forms, outboundReversePartialForm(*pi.Reverse))
		}
	}
	if a.CloseShort != nil {
		d.Forms = append(d.Forms, outboundCloseShortForm(*a.CloseShort))
	}
	if a.Cancel != nil {
		d.Forms = append(d.Forms, outboundCancelForm(*a.Cancel))
	}
	return d
}

// outboundKind is the kind of an action's button: the page's one primary
// action, or the default.
func outboundKind(primary bool) string {
	if primary {
		return ds.Primary
	}
	return ""
}

// outboundSimpleForm is an action that asks for nothing: the goods
// issue, the release, the reversal (a danger: what it posts back is its
// help's).
func outboundSimpleForm(id string, a OutboundAction, hint, button i18n.Key, kind string) ds.ActionForm {
	if kind == "" {
		kind = outboundKind(a.Primary)
	}
	return ds.ActionForm{ID: id, Action: a.Action, CSRF: a.CSRF, Hidden: sentHidden(a.ETag, a.Key), Help: ds.M(hint),
		Submit: ds.Button{Label: ds.M(button), Kind: kind, Attrs: templ.Attributes{"id": id + "-button"}}}
}

// outboundReversePartialForm reverses one partial goods issue, named by
// its number: a danger, its help saying what it gives back.
func outboundReversePartialForm(a OutboundAction) ds.ActionForm {
	no := strconv.Itoa(int(a.IssueNo))
	id := "outbound-reverse-partial-" + no
	return ds.ActionForm{ID: id, Action: a.Action, CSRF: a.CSRF,
		Hidden: append(sentHidden(a.ETag, a.Key), ds.Hidden{Name: FieldOutboundIssueNo, Value: no}), Help: ds.M(i18n.OutboundReversePartialHint),
		Submit: ds.Button{Label: ds.M(i18n.OutboundReversePartialButton, a.IssueNo), Kind: ds.DangerKind, Attrs: templ.Attributes{"id": id + "-button"}}}
}

// outboundCloseShortForm closes the delivery at what its partial goods
// issues issued, with a reason code of the tenant's shortfall reasons and
// a note. The code is required once the tenant configures any, which the
// screen cannot tell (the configuration is another permission's), so it
// is marked neither optional nor required: its help says when it is
// needed, and the API refuses it missing at its field.
func outboundCloseShortForm(a OutboundAction) ds.ActionForm {
	return outboundDangerForm("outbound-close-short", a, i18n.OutboundCloseShortHint, i18n.OutboundCloseShortButton,
		picked(msgError(ds.Field{ID: "outbound-close-short-code", Name: FieldOutboundReasonCode, Label: ds.M(i18n.OutboundShortfallReason),
			Help: ds.M(i18n.OutboundShortfallCodeHint), Value: a.Code, Code: true}, a.CodeError), a.Reasons.Choose(a.Code, false, "")),
		msgError(ds.Field{Kind: ds.TextAreaField, ID: "outbound-close-short-note", Name: FieldComment, Label: ds.M(i18n.OutboundShortfallNote),
			Help: ds.M(i18n.OutboundShortfallNoteHint), Value: a.Text, Optional: true}, a.TextError))
}

// outboundCancelForm cancels the delivery with the reason it requires.
func outboundCancelForm(a OutboundAction) ds.ActionForm {
	return outboundDangerForm("outbound-cancel", a, i18n.OutboundCancelHint, i18n.OutboundCancelButton,
		msgError(ds.Field{Kind: ds.TextAreaField, ID: "outbound-cancel-text", Name: FieldComment, Label: ds.M(i18n.OutboundCancelReason),
			Help: ds.M(i18n.OutboundCancelReasonHint), Value: a.Text, Required: true}, a.TextError))
}

// outboundDangerForm is a destructive action with the fields it asks for,
// its help saying what follows from it.
func outboundDangerForm(id string, a OutboundAction, hint, button i18n.Key, fields ...ds.Field) ds.ActionForm {
	return ds.ActionForm{ID: id, Action: a.Action, CSRF: a.CSRF, Hidden: sentHidden(a.ETag, a.Key), Help: ds.M(hint), Fields: fields,
		Submit: ds.Button{Label: ds.M(button), Kind: ds.DangerKind, Attrs: templ.Attributes{"id": id + "-button"}}}
}

// outboundPickForm records what is picked of each item: a line per item
// holding the quantity picked so far, which the one typed replaces.
func outboundPickForm(f OutboundLinesForm) ds.ActionForm {
	hidden := []ds.Hidden{{Name: FieldIfMatch, Value: f.ETag}, {Name: FieldIdempotency, Value: f.Key}}
	lines := ds.EditLines{ID: "outbound-pick-lines", Title: ds.M(i18n.OutboundPickLines), Help: ds.M(i18n.OutboundPickLinesHint), Error: keyMsg(f.LinesError),
		Columns: columns([]i18n.Key{i18n.LineNo, i18n.OutboundPicked}, i18n.OutboundPicked)}
	for i, l := range f.Lines {
		hidden = append(hidden, outboundLineHidden(l)...)
		lines.Lines = append(lines.Lines, ds.EditLine{Head: outboundLineHead(l), Cells: []ds.EditCell{outboundQuantityCell("outbound-pick-", i, l)}})
	}
	return ds.ActionForm{ID: "outbound-pick", Action: f.Action, CSRF: f.CSRF, Hidden: hidden, Help: ds.M(i18n.OutboundPickHint), Body: lines,
		Submit: ds.Button{Label: ds.M(i18n.OutboundPickButton), Kind: outboundKind(f.Primary), Attrs: templ.Attributes{"id": "outbound-pick-button"}}}
}

// outboundQuantityCell is a line's quantity input.
func outboundQuantityCell(prefix string, i int, l OutboundLine) ds.EditCell {
	return ds.EditCell{ID: prefix + strconv.Itoa(i), Name: FieldDeliveryQuantity, Value: l.Value, Error: keyMsg(l.Error), Numeric: true,
		Attrs: templ.Attributes{"inputmode": "decimal"}}
}

// outboundProofForm records the customer's receipt: the day, who signed,
// and each item received other than as issued, with a box for one
// received damaged (else short).
func outboundProofForm(f OutboundLinesForm) ds.ActionForm {
	hidden := []ds.Hidden{{Name: FieldIfMatch, Value: f.ETag}, {Name: FieldIdempotency, Value: f.Key}}
	lines := ds.EditLines{ID: "outbound-proof-lines", Title: ds.M(i18n.OutboundProofLines), Help: ds.M(i18n.OutboundProofLinesHint),
		Error: keyMsg(f.LinesError), Columns: columns([]i18n.Key{i18n.LineNo, i18n.OutboundReceived, i18n.OutboundDamaged}, i18n.OutboundReceived)}
	for i, l := range f.Lines {
		hidden = append(hidden, outboundLineHidden(l)...)
		damaged := ds.EditCell{ID: "outbound-proof-damaged-" + strconv.Itoa(i), Name: FieldOutboundDamaged, Value: strconv.Itoa(int(l.No)), Check: true}
		if l.Damaged {
			damaged.Attrs = templ.Attributes{"checked": true}
		}
		lines.Lines = append(lines.Lines, ds.EditLine{Head: outboundLineHead(l), Cells: []ds.EditCell{outboundQuantityCell("outbound-proof-", i, l), damaged}})
	}
	return ds.ActionForm{ID: "outbound-proof", Action: f.Action, CSRF: f.CSRF, Hidden: hidden, Help: ds.M(i18n.OutboundProofHint),
		Fields: []ds.Field{
			msgError(ds.Field{Kind: ds.DateField, ID: "outbound-proof-date", Name: FieldDate, Label: ds.M(i18n.OutboundReceivedDate),
				Help: ds.M(i18n.OutboundReceivedDateHint), Value: f.Date, Required: true}, f.DateError),
			msgError(ds.Field{ID: "outbound-proof-signed", Name: FieldOutboundSignedBy, Label: ds.M(i18n.OutboundSignedBy),
				Help: ds.M(i18n.OutboundSignedByHint), Value: f.SignedBy, Optional: true}, f.SignedError),
		},
		Body:   lines,
		Submit: ds.Button{Label: ds.M(i18n.OutboundProofButton), Kind: outboundKind(f.Primary), Attrs: templ.Attributes{"id": "outbound-proof-button"}}}
}
