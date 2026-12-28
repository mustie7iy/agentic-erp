package ui

import (
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The e-invoice of a posted customer document (ADR-0061 §9): its status,
// figures and problems as the API rendered them, its submission to the
// provider as the API reports it, its rendering and sending as the API
// allows them, and its XML for a person who may read it. Every tax figure
// and every rule is the API's: the panel adds none.

// arEInvoicePanel is the panel's parts: the read's refusal, or the
// e-invoice (none rendered yet said so), then its forms or why the person
// may not use them.
func arEInvoicePanel(pn ArEInvoicePanel) []templ.Component {
	if pn.Refusal != nil {
		return []templ.Component{RefusalMessage(*pn.Refusal)}
	}
	var out []templ.Component
	if pn.Doc == nil {
		out = append(out, ds.Note{Body: ds.M(i18n.ArInvoiceEInvoiceNone), Muted: true})
	} else {
		out = append(out, arEInvoiceFacts(*pn.Doc))
		out = append(out, arEInvoiceProblems(pn.Doc.Problems)...)
		if tr := pn.Doc.Transmission; tr != nil {
			out = append(out, arEInvoiceTransmission(*tr))
		}
	}
	if pn.Download != "" {
		out = append(out, ds.Button{Label: ds.M(i18n.ArInvoiceEInvoiceDownload), Icon: "arrow-download", Href: pn.Download,
			Attrs: templ.Attributes{"id": "arinvoice-einvoice-download", "download": true}})
	}
	if pn.Render != nil {
		out = append(out, arEInvoiceRenderForm(*pn.Render))
	}
	if pn.Send != nil {
		out = append(out, arEInvoiceSendForm(*pn.Send))
	}
	if pn.Why != "" {
		out = append(out, ds.Message{ID: "arinvoice-einvoice-why", Body: ds.M(pn.Why)})
	}
	return out
}

// arEInvoiceFacts are the e-invoice's status, type code, dates and
// figures as the API rendered them; a credit note's reason is data.
func arEInvoiceFacts(e ArEInvoice) ds.Facts {
	facts := []ds.Fact{
		{Label: ds.M(i18n.PeriodStatus), Value: arEInvoiceStatus(e.Status)},
		{Label: ds.M(i18n.ArInvoiceEInvoiceKind), Value: labelMsg(e.Kind)},
		{Label: ds.M(i18n.ArInvoiceEInvoiceType), Value: ds.Code(e.TypeCode)},
		{Label: ds.M(i18n.ArInvoiceEInvoiceIssue), Value: ds.Date(e.Issue)},
		{Label: ds.M(i18n.ArInvoiceNet), Value: money(e.Net)},
		{Label: ds.M(i18n.ArInvoiceTax), Value: money(e.Tax)},
		{Label: ds.M(i18n.ArInvoiceGross), Value: money(e.Gross)},
	}
	if e.Reference != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.ArInvoiceReference), Value: ds.Code(e.Reference)})
	}
	if e.ReasonCode != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.ArInvoiceEInvoiceReason), Value: ds.Group(ds.Code(e.ReasonCode), ds.Value(" "), ds.Data(e.ReasonText))})
	}
	return ds.Facts{Rows: true, Items: append(facts,
		ds.Fact{Label: ds.M(i18n.ArInvoiceEInvoiceSpec), Value: ds.Code(e.Spec)},
		ds.Fact{Label: ds.M(i18n.ArInvoiceEInvoiceRendered), Value: ds.Date(e.Rendered.UTC())})}
}

// arEInvoiceStatus is an e-invoice's status in words.
func arEInvoiceStatus(l Label) ds.Tag {
	switch l.Key {
	case i18n.ArInvoiceEInvoiceValid:
		return labelTag(l, ds.Success)
	case i18n.ArInvoiceEInvoiceInvalid:
		return labelTag(l, ds.Danger)
	default:
		return labelTag(l, ds.Neutral)
	}
}

// arEInvoiceProblems are what the last render found missing or wrong, in
// the API's own words: data.
func arEInvoiceProblems(problems []ArEInvoiceProblem) []templ.Component {
	if len(problems) == 0 {
		return nil
	}
	t := ds.Table{Caption: ds.M(i18n.ArInvoiceEInvoiceProblems), Density: "compact",
		Columns: columns([]i18n.Key{i18n.ArInvoiceEInvoiceTerm, i18n.ArInvoiceEInvoiceProblem, i18n.ArInvoiceEInvoiceRule})}
	for _, pr := range problems {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{ds.Code(pr.Term), ds.Data(pr.Message), ds.Code(pr.Rule)}})
	}
	return []templ.Component{ds.Message{Tone: ds.Warning, ID: "arinvoice-einvoice-problems", Title: ds.M(i18n.ArInvoiceEInvoiceProblems), Body: t}}
}

// arEInvoiceTransmission is the submission to the provider as the API
// reports it: its status, the provider's own statuses as they are, and
// why it failed.
func arEInvoiceTransmission(tr ArEInvoiceTransmission) templ.Component {
	facts := []ds.Fact{
		{Label: ds.M(i18n.ArInvoiceSendStatus), Value: labelTag(tr.Status, arSendTone(tr.Status))},
		{Label: ds.M(i18n.ArInvoiceSendConnector), Value: ds.Data(tr.Connector)},
		{Label: ds.M(i18n.ArInvoiceSendBusinessType), Value: ds.Code(tr.BusinessType)},
		{Label: ds.M(i18n.ArInvoiceSendProvider), Value: code(tr.ProviderStatus)},
		{Label: ds.M(i18n.ArInvoiceSendTracking), Value: code(tr.Tracking)},
		{Label: ds.M(i18n.ArInvoiceSendAttempts), Value: number(tr.Attempts)},
		{Label: ds.M(i18n.ArInvoiceSendSubmitted), Value: arInstant(tr.Submitted)},
		{Label: ds.M(i18n.ArInvoiceSendCompleted), Value: arInstant(tr.Completed)},
	}
	if tr.Outcome != nil {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.ArInvoiceSendOutcome), Value: labelMsg(*tr.Outcome)})
	}
	facts = append(facts, ds.Fact{Label: ds.M(i18n.ArInvoiceSendDelivery), Value: code(tr.DeliveryStatus)},
		ds.Fact{Label: ds.M(i18n.ArInvoiceSendTaxData), Value: code(tr.TaxDataStatus)})
	if tr.ProblemCode != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.ArInvoiceSendProblem), Value: ds.Group(ds.Code(tr.ProblemCode), ds.Value(" "), ds.Data(tr.ProblemDetail))})
	}
	return ds.Card{Title: ds.M(i18n.ArInvoiceSendTitle), Body: ds.Facts{Rows: true, Items: facts}}
}

// arInstant is an instant's day in UTC, or the dash.
func arInstant(t *time.Time) templ.Component {
	if t == nil {
		return none
	}
	return ds.Date(t.UTC())
}

// arSendTone is the tone of a submission's status; the word says it.
func arSendTone(l Label) string {
	switch l.Key {
	case i18n.ArInvoiceSendStatusCompleted:
		return ds.Success
	case i18n.ArInvoiceSendStatusFailed:
		return ds.Danger
	default:
		return ds.Info
	}
}

// arEInvoiceRenderForm renders the document as its e-invoice, or renders
// it again once what made it invalid is corrected; a credit memo's asks
// for the reason its credit note gives, its code searched among the codes
// a tax credit note may name, which the field offers when it is come to
// (typed by a person who may not read that list; the API checks it).
func arEInvoiceRenderForm(f ArEInvoiceRenderForm) ds.ActionForm {
	form := ds.ActionForm{ID: "arinvoice-render", Action: f.Action, CSRF: f.CSRF, Hidden: []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}},
		Help: ds.M(i18n.ArInvoiceRenderHint), Submit: ds.Button{Label: ds.M(i18n.ArInvoiceRenderButton), Kind: ds.Primary,
			Attrs: templ.Attributes{"id": "arinvoice-render-button"}}}
	if f.Again {
		form.Help, form.Submit.Label = ds.M(i18n.ArInvoiceRenderAgainHint), ds.M(i18n.ArInvoiceRenderAgain)
	}
	if f.CreditNote {
		form.Fields = []ds.Field{
			msgError(ds.Field{ID: "arinvoice-reason-code", Name: FieldArInvoiceReasonCode, Label: ds.M(i18n.ArInvoiceReasonCode),
				Help: ds.M(i18n.ArInvoiceReasonCodeHint), Value: f.Code, Code: true, Required: true, Attrs: templ.Attributes{"translate": "no", "autocomplete": "off"},
				Pick: f.Reasons.Search("")},
				f.CodeError),
			msgError(ds.Field{Kind: ds.TextAreaField, ID: "arinvoice-reason-text", Name: FieldArInvoiceReasonText, Label: ds.M(i18n.ArInvoiceReasonText),
				Help: ds.M(i18n.ArInvoiceReasonTextHint), Value: f.Text, Required: true}, f.TextError),
		}
	}
	return form
}

// arEInvoiceSendForm sends the valid e-invoice to the provider through
// the connector chosen, as the business type chosen: the e-invoice's
// ETag as If-Match, the form's own idempotency key.
func arEInvoiceSendForm(f ArEInvoiceSendForm) ds.ActionForm {
	label := i18n.ArInvoiceSendButton
	if f.Again {
		label = i18n.ArInvoiceSendAgain
	}
	return ds.ActionForm{ID: "arinvoice-send", Action: f.Action, CSRF: f.CSRF,
		Hidden: append(sentHidden(f.ETag, f.Key), ds.Hidden{Name: FieldArInvoiceEInvoice, Value: f.EInvoice}),
		Help:   ds.M(i18n.ArInvoiceSendHint),
		Fields: []ds.Field{
			msgError(ds.Field{Kind: ds.SelectField, ID: "arinvoice-connector", Name: FieldArInvoiceConnector, Label: ds.M(i18n.ArInvoiceSendConnector),
				Options: options(f.Connectors), Required: true}, f.ConnectorError),
			msgError(ds.Field{Kind: ds.SelectField, ID: "arinvoice-business-type", Name: FieldArInvoiceBusinessType, Label: ds.M(i18n.ArInvoiceSendBusinessType),
				Options: choices("", f.BusinessTypes, f.BusinessType), Required: true}, f.TypeError),
		},
		Submit: ds.Button{Label: ds.M(label), Kind: ds.Primary, Attrs: templ.Attributes{"id": "arinvoice-send-button"}}}
}
