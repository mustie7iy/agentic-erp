package web

import (
	"io"
	"net/http"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The e-invoice of a posted customer invoice or credit memo of a UAE
// company (ADR-0061 §9, As built E2-E4): the document's page reads it by
// the document (listOutgoingEInvoices?customer_invoice_id=, at most one),
// renders it (createOutgoingEInvoice; again while it is invalid), sends a
// valid one through a provider connector (sendOutgoingEInvoice, with the
// e-invoice's own ETag) while it is not sent or its submission failed,
// and lets a person who may read it download its XML
// (getOutgoingEInvoiceContent, human-only). Which documents can be
// rendered and what makes one valid are the API's rules; the panel only
// shows what the API reports and offers what it allows.

// The e-invoice's statuses, kinds, submission statuses, delivery
// outcomes and business types as the catalog names them.
var (
	arEInvoiceStatuses = map[string]i18n.Key{"valid": i18n.ArInvoiceEInvoiceValid, "invalid": i18n.ArInvoiceEInvoiceInvalid}
	arEInvoiceKinds    = map[string]i18n.Key{"invoice": i18n.ArInvoiceEInvoiceKindInvoice, "credit_note": i18n.ArInvoiceEInvoiceKindNote}
	arSendStatuses     = map[string]i18n.Key{"queued": i18n.ArInvoiceSendStatusQueued, "sending": i18n.ArInvoiceSendStatusSending,
		"submitted": i18n.ArInvoiceSendStatusSubmitted, "completed": i18n.ArInvoiceSendStatusCompleted, "failed": i18n.ArInvoiceSendStatusFailed}
	arOutcomes = map[string]i18n.Key{"pending": i18n.ArInvoiceOutcomePending, "accepted": i18n.ArInvoiceOutcomeAccepted,
		"rejected": i18n.ArInvoiceOutcomeRejected, "corrected": i18n.ArInvoiceOutcomeCorrected, "undelivered": i18n.ArInvoiceOutcomeUndelivered}
	arBusinessTypes = []ui.EnumValue{{Value: "B2B", Label: i18n.ArInvoiceBusinessB2B}, {Value: "B2G", Label: i18n.ArInvoiceBusinessB2G}}
)

// The shapes the API takes, checked before it is called so what was typed
// stays on the page: a credit note reason's code and text
// (CreditNoteReason).
var arReasonCode = regexp.MustCompile(`^[A-Za-z0-9._-]{1,20}$`)

const (
	maxArReasonText  = 500
	maxArConnectors  = 50
	uaeCountry       = "AE" // the API renders e-invoices of UAE companies alone (einvoicing.not_a_uae_company)
	arEInvoiceAnchor = "#arinvoice-einvoice"
)

// arEInvoicePanel is the document's e-invoice panel, nil where none is
// shown: to a person who may not read e-invoices, on a draft, a debit
// memo (the API renders invoices and credit memos), or a document of a
// company known not to be in the UAE. ok is false when the answer is
// already written (apiFailed).
func (s *Server) arEInvoicePanel(w http.ResponseWriter, r *http.Request, p *person, m me, inv gen.CustomerInvoice, t arTyped) (*ui.ArEInvoicePanel, bool) {
	ctx := r.Context()
	if !m.may(permReadEInvoices) || inv.Status == "draft" || (inv.Kind != "invoice" && inv.Kind != "credit_memo") {
		return nil, true
	}
	if e, known := s.entities(ctx, m)[inv.LegalEntityID]; known && e.CountryCode != uaeCountry {
		return nil, true
	}
	res, err := s.API.ListOutgoingEInvoices(ctx, gen.ListOutgoingEInvoicesParams{CustomerInvoiceID: gen.NewOptUUID(inv.ID)})
	page, ok := res.(*gen.OutgoingEInvoicePage)
	if !ok {
		refused, shown := s.inPlace(w, r, p, m, i18n.ArInvoiceProblems, "listOutgoingEInvoices", res, err, i18n.ArInvoiceEInvoiceRefused, "arinvoice-einvoice-refusal")
		return &ui.ArEInvoicePanel{Refusal: refused}, shown
	}
	pn := &ui.ArEInvoicePanel{}
	var doc *gen.OutgoingEInvoice
	if len(page.Items) > 0 {
		doc = &page.Items[0]
		pn.Doc = arEInvoiceOf(*doc)
	}
	id := inv.ID.String()
	switch {
	case doc != nil && doc.Status == "valid":
		pn.Download = ui.ArInvoiceActionPath(id, ui.ArInvoiceEInvoiceContent)
		s.arSendForm(r, p, m, pn, *doc, t)
	case inv.Status != "posted":
	case m.may(permRenderEInvoices):
		pn.Render = &ui.ArEInvoiceRenderForm{Action: ui.ArInvoiceActionPath(id, ui.ArInvoiceEInvoice), CSRF: p.CSRF, Key: uuid.NewString(),
			CreditNote: inv.Kind == "credit_memo", Again: doc != nil, Code: t.code, Text: t.text, CodeError: t.codeErr, TextError: t.textErr}
		// Searched, not read with the page: its six reads are taken
		// (ADR-0052 §10), and the field asks the lookup when it is come to.
		pn.Render.Reasons = s.lookupOf(m, ui.LookupCreditNoteReason)
		if doc != nil && t.code == "" && t.text == "" {
			if reason, ok := doc.CreditNoteReason.Get(); ok {
				pn.Render.Code, pn.Render.Text = reason.Code, reason.Text
			}
		}
	default:
		pn.Why = i18n.ArInvoiceEInvoiceNoRender
	}
	return pn, true
}

// arEInvoiceOf is an e-invoice as the panel shows it.
func arEInvoiceOf(e gen.OutgoingEInvoice) *ui.ArEInvoice {
	out := &ui.ArEInvoice{Status: labelOf(arEInvoiceStatuses, e.Status), Kind: labelOf(arEInvoiceKinds, e.Kind), TypeCode: e.TypeCode,
		Spec: e.Specification, Issue: e.IssueDate, Rendered: e.RenderedAt, Net: moneyOf(e.NetAmount), Tax: moneyOf(e.TaxAmount),
		Gross: moneyOf(e.GrossAmount), Reference: e.ReferenceInvoiceNumber.Or("")}
	if reason, ok := e.CreditNoteReason.Get(); ok {
		out.ReasonCode, out.ReasonText = reason.Code, reason.Text
	}
	for _, pr := range e.Problems {
		out.Problems = append(out.Problems, ui.ArEInvoiceProblem{Rule: pr.Rule, Term: pr.Term, Message: pr.Message})
	}
	if tr, ok := e.Transmission.Get(); ok {
		out.Transmission = arTransmissionOf(tr)
	}
	return out
}

// arTransmissionOf is a submission as the panel shows it: the provider's
// statuses as they are.
func arTransmissionOf(tr gen.OutgoingEInvoiceTransmission) *ui.ArEInvoiceTransmission {
	out := &ui.ArEInvoiceTransmission{Status: labelOf(arSendStatuses, tr.Status), Connector: tr.ConnectorName, BusinessType: tr.BusinessType,
		ProviderStatus: tr.ProviderStatus.Or(""), Tracking: tr.TrackingID.Or(""), DeliveryStatus: tr.DeliveryStatus.Or(""),
		TaxDataStatus: tr.TaxDataStatus.Or(""), Attempts: tr.Attempts}
	if v, ok := tr.DeliveryOutcome.Get(); ok {
		outcome := labelOf(arOutcomes, v)
		out.Outcome = &outcome
	}
	if pr, ok := tr.Problem.Get(); ok {
		out.ProblemCode, out.ProblemDetail = pr.Code, pr.Detail
	}
	if at, ok := tr.SubmittedAt.Get(); ok {
		out.Submitted = &at
	}
	if at, ok := tr.CompletedAt.Get(); ok {
		out.Completed = &at
	}
	return out
}

// arSendForm is a valid e-invoice's sending, while it is not sent or its
// submission failed, through one of the provider connectors
// (listConnectors kind einvoice_provider); why there is none when the
// connectors cannot be read or none is configured.
func (s *Server) arSendForm(r *http.Request, p *person, m me, pn *ui.ArEInvoicePanel, doc gen.OutgoingEInvoice, t arTyped) {
	tr, sent := doc.Transmission.Get()
	if sent && tr.Status != "failed" || !m.may(permSendEInvoices) {
		return
	}
	if !m.may(permReadConnectors) {
		pn.Why = i18n.ArInvoiceSendNoConnectorRead
		return
	}
	ctx := r.Context()
	res, err := s.API.ListConnectors(ctx, gen.ListConnectorsParams{Kind: gen.NewOptString("einvoice_provider"), PageSize: gen.NewOptInt32(maxArConnectors)})
	page, ok := res.(*gen.ConnectorPage)
	if !ok {
		s.warnUnread(ctx, "web: a read could not be answered", "listConnectors", res, err)
		pn.Why = i18n.ArInvoiceSendConnectorsUnread
		return
	}
	if len(page.Items) == 0 {
		pn.Why = i18n.ArInvoiceSendNoConnector
		return
	}
	f := &ui.ArEInvoiceSendForm{Action: ui.ArInvoiceActionPath(doc.CustomerInvoiceID.String(), ui.ArInvoiceEInvoiceSend), CSRF: p.CSRF, ETag: doc.Etag,
		Key: uuid.NewString(), EInvoice: doc.ID.String(), BusinessTypes: arBusinessTypes, BusinessType: t.businessType, ConnectorError: t.connectorErr,
		TypeError: t.typeErr, Again: sent}
	for _, c := range page.Items {
		f.Connectors = append(f.Connectors, ui.Option{Value: c.ID.String(), Text: c.Name, Selected: c.ID.String() == t.connector})
	}
	sortOptions(f.Connectors)
	pn.Send = f
}

// renderArEInvoice renders the posted document as its e-invoice
// (createOutgoingEInvoice), a credit memo's with the reason typed: done
// (created, or rendered again), its page says so; refused, it is drawn
// again with the refusal and the reason.
func (s *Server) renderArEInvoice(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	key, ok := s.formKey(w, r, arInvoicePath(id), i18n.ArInvoiceBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	body := &gen.OutgoingEInvoiceRender{CustomerInvoiceID: id}
	t := arTyped{code: strings.TrimSpace(r.PostForm.Get(ui.FieldArInvoiceReasonCode)), text: r.PostForm.Get(ui.FieldArInvoiceReasonText)}
	if r.PostForm.Has(ui.FieldArInvoiceReasonCode) {
		// A credit memo's form: its credit note's reason, as the API takes it.
		if !arReasonCode.MatchString(t.code) {
			t.codeErr = i18n.ArInvoiceReasonCodeInvalid
		} else {
			// The code is a search picker's: an entry of its list or refused.
			t.codeErr = s.pickedCode(r.Context(), m, ui.LookupCreditNoteReason, uuid.Nil, t.code, false)
		}
		switch {
		case strings.TrimSpace(t.text) == "":
			t.textErr = i18n.ArInvoiceReasonTextNeeded
		case utf8.RuneCountInString(t.text) > maxArReasonText:
			t.textErr = i18n.ArInvoiceReasonTooLong
		}
		if t.codeErr != "" || t.textErr != "" {
			s.showArInvoice(w, r, p, m, id, http.StatusUnprocessableEntity, t, nil)
			return
		}
		body.CreditNoteReason = gen.NewOptCreditNoteReason(gen.CreditNoteReason{Code: t.code, Text: t.text})
	}
	res, err := s.API.CreateOutgoingEInvoice(r.Context(), body, gen.CreateOutgoingEInvoiceParams{IdempotencyKey: key})
	switch res.(type) {
	case *gen.OutgoingEInvoiceHeaders, *gen.CreateOutgoingEInvoiceCreatedHeaders:
		http.Redirect(w, r, arInvoicePath(id)+"?done=rendered"+arEInvoiceAnchor, http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "createOutgoingEInvoice", res, err); show {
		s.showArInvoice(w, r, p, m, id, int(prob.Status), t, explainIn(i18n.ArInvoiceProblems, i18n.ArInvoiceEInvoiceActionRefused, prob, m))
	}
}

// sendArEInvoice sends the valid e-invoice through the connector chosen
// as the business type chosen (sendOutgoingEInvoice): accepted, the page
// says so and shows the submission as the API reports it; refused, it is
// drawn again with the refusal and the choice.
func (s *Server) sendArEInvoice(w http.ResponseWriter, r *http.Request, p *person) {
	id, ifMatch, key, m, ok := s.arAction(w, r, p)
	if !ok {
		return
	}
	einvoice, err := uuid.Parse(r.PostForm.Get(ui.FieldArInvoiceEInvoice))
	if err != nil {
		// Not the page's form: nothing to keep or explain.
		s.render(w, r, http.StatusBadRequest, ui.Problem(s.chrome(r, i18n.RefusedTitle), i18n.RefusedTitle, i18n.ProblemInvoiceBody, arInvoicePath(id),
			i18n.ArInvoiceBack))
		return
	}
	t := arTyped{connector: r.PostForm.Get(ui.FieldArInvoiceConnector), businessType: r.PostForm.Get(ui.FieldArInvoiceBusinessType)}
	connector, err := uuid.Parse(t.connector)
	if err != nil {
		t.connectorErr = i18n.ArInvoiceConnectorNeeded
	}
	if t.businessType == "" {
		t.typeErr = i18n.ArInvoiceBusinessTypeNeeded
	}
	if t.connectorErr != "" || t.typeErr != "" {
		s.showArInvoice(w, r, p, m, id, http.StatusUnprocessableEntity, t, nil)
		return
	}
	res, err := s.API.SendOutgoingEInvoice(r.Context(), &gen.OutgoingEInvoiceSend{ConnectorID: connector, BusinessType: t.businessType},
		gen.SendOutgoingEInvoiceParams{ID: einvoice, IfMatch: ifMatch, IdempotencyKey: key})
	if _, ok := res.(*gen.OperationHeaders); ok {
		http.Redirect(w, r, arInvoicePath(id)+"?done=sent"+arEInvoiceAnchor, http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "sendOutgoingEInvoice", res, err); show {
		s.showArInvoice(w, r, p, m, id, int(prob.Status), t, explainIn(i18n.ArInvoiceProblems, i18n.ArInvoiceEInvoiceActionRefused, prob, m))
	}
}

// arFileName keeps a document number to the characters a file's name
// takes as they are; another document's number is the e-invoice's id.
var arFileName = regexp.MustCompile(`^[A-Za-z0-9._-]{1,60}$`)

// arEInvoiceContent downloads the document's valid e-invoice's XML as
// rendered (getOutgoingEInvoiceContent), named by the document's number;
// the API's refusal (an invalid or changed document, no storage) on a
// page of its own.
func (s *Server) arEInvoiceContent(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx := r.Context()
	res, err := s.API.ListOutgoingEInvoices(ctx, gen.ListOutgoingEInvoicesParams{CustomerInvoiceID: gen.NewOptUUID(id)})
	page, ok := res.(*gen.OutgoingEInvoicePage)
	if !ok {
		s.arContentRefused(w, r, p, m, id, "listOutgoingEInvoices", res, err)
		return
	}
	if len(page.Items) == 0 {
		s.notFound(w, r)
		return
	}
	doc := page.Items[0]
	got, err := s.API.GetOutgoingEInvoiceContent(ctx, gen.GetOutgoingEInvoiceContentParams{ID: doc.ID})
	content, ok := got.(*gen.GetOutgoingEInvoiceContentOK)
	if !ok {
		s.arContentRefused(w, r, p, m, id, "getOutgoingEInvoiceContent", got, err)
		return
	}
	name := doc.ID.String()
	if arFileName.MatchString(doc.CustomerInvoiceNumber) {
		name = doc.CustomerInvoiceNumber
	}
	h := w.Header()
	h.Set("Content-Security-Policy", documentCSP)
	h.Set("Cache-Control", "no-store")
	h.Set("Content-Type", "application/xml")
	h.Set("Content-Disposition", `attachment; filename="`+name+`.xml"`)
	_, _ = io.Copy(w, content.Data) // the headers are sent: a failed write is the browser gone, with no one left to tell
}

// arContentRefused answers a download the API refused: not found, or the
// refusal on a page of its own, with the way back to the document.
func (s *Server) arContentRefused(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, op string, res any, err error) {
	prob, show := s.refusal(w, r, p, op, res, err)
	switch {
	case !show:
	case prob.Status == http.StatusNotFound:
		s.notFound(w, r)
	default:
		s.render(w, r, int(prob.Status), ui.RefusalScreen(s.page(i18n.ArInvoiceNav, ui.ArInvoicesPath, p, m), i18n.ArInvoiceEInvoiceDownload,
			arInvoicePath(id), i18n.ArInvoiceBack, *explainIn(i18n.ArInvoiceProblems, i18n.ArInvoiceEInvoiceDownload, prob, m)))
	}
}
