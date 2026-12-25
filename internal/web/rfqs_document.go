package web

import (
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// A request for quotation's page (getRfq, ADR-0069; batch 118): what it
// asks for and of whom, the quotations recorded against it
// (listSupplierQuotations), what its award created, linked, and the
// decisions of a person who may manage requests: a draft's publication
// (publishRfq), a published one's closing without an award (closeRfq)
// and the cancellation of either (cancelRfq), the last two with a reason.
// Each is a real form with the request's ETag as If-Match and the form's
// own idempotency key. Which status takes which decision is the API's
// rule; the page offers a decision by the status it read (advisory,
// ADR-0052 §7) and shows the API's refusal otherwise.

// maxRfqQuotations is how many quotations a request's page lists: the
// most a request can have, one for each of the 100 suppliers it can
// invite, the API's bound of the comparison too.
const maxRfqQuotations = 100

// maxRfqReason is the most characters of a reason (RfqClosing.reason,
// RfqAward.reason).
const maxRfqReason = 500

// rfqRefusedTitles are the titles of a decision's refusal.
var rfqRefusedTitles = map[string]i18n.Key{ui.RfqPublish: i18n.RfqPublishRefusedTitle, ui.RfqClose: i18n.RfqCloseRefusedTitle,
	ui.RfqCancel: i18n.RfqCancelRefusedTitle}

// rfqTyped is the decision a person sent that was refused or not valid:
// its verb, the reason typed and what is wrong with it.
type rfqTyped struct {
	verb, reason string
	reasonErr    i18n.Key
}

// rfqDoc is a request's page.
func (s *Server) rfqDoc(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showRfq(w, r, p, m, id, http.StatusOK, rfqTyped{}, nil)
}

// readRfq reads the request with its ETag; ok is false when the answer is
// already written: not found, or the refusal on a page of its own.
func (s *Server) readRfq(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID) (gen.Rfq, string, bool) {
	res, err := s.API.GetRfq(r.Context(), gen.GetRfqParams{ID: id})
	got, ok := res.(*gen.GetRfqOKHeaders)
	if !ok {
		s.docRefused(w, r, p, m, "getRfq", res, err, ui.RfqsPath, i18n.RfqDocTitle, i18n.RfqDocRefusedTitle, i18n.RfqBack)
		return gen.Rfq{}, "", false
	}
	return got.Response, got.ETag.Or(etag.Format(got.Response.Version)), true
}

// showRfq reads the request and renders its page with status: the forms
// fresh (the request's current ETag, new idempotency keys) holding what
// the person typed, and the API's refusal of what they asked.
func (s *Server) showRfq(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, status int, t rfqTyped, refused *ui.Refusal) {
	rfq, tag, ok := s.readRfq(w, r, p, m, id)
	if !ok {
		return
	}
	rp := ui.RfqPage{Number: rfq.DocumentNumber, Status: labelOf(rfqStatuses, rfq.Status), Company: rfq.CompanyName, Currency: rfq.Currency,
		Due: rfq.DueDate, ClosingReason: rfq.ClosingReason.Or(""), AwardReason: rfq.AwardReason.Or(""), Items: rfqItems(rfq.Items),
		Comparison: ui.RfqComparisonPath(id.String()), Done: rfqDone[r.URL.Query().Get("done")], Refusal: refused}
	rp.Contract = rfqLink(rfq.ContractID, rfq.ContractDocumentNumber, ui.ContractPath, m.may(permReadContracts))
	rp.Order = rfqLink(rfq.PurchaseOrderID, rfq.PurchaseOrderDocumentNumber, ui.PurchaseOrderPath, m.may(permReadOrders))
	rp.Requisition = rfqLink(rfq.RequisitionID, rfq.RequisitionDocumentNumber, ui.RequisitionPath, m.may(permReadRequisitions))
	for _, sup := range rfq.Suppliers {
		link := ui.RfqLink{Number: sup.SupplierNumber, Name: sup.SupplierName}
		if m.may(permReadSuppliers) {
			link.Path = ui.SuppliersPath + "/" + sup.SupplierID.String()
		}
		rp.Suppliers = append(rp.Suppliers, link)
	}
	if rp.Quotations, rp.Unread, ok = s.rfqQuotations(w, r, p, m, id); !ok {
		return
	}
	if m.may(permManageRfqs) {
		action := func(verb string) *ui.RfqAction {
			a := &ui.RfqAction{Action: ui.RfqActionPath(id.String(), verb), CSRF: p.CSRF, ETag: tag, Key: uuid.NewString()}
			if t.verb == verb {
				a.Reason, a.ReasonError = t.reason, t.reasonErr
			}
			return a
		}
		switch rfq.Status {
		case "draft":
			rp.Publish, rp.Cancel = action(ui.RfqPublish), action(ui.RfqCancel)
		case "published":
			rp.NewQuotation = ui.NewRfqQuotationPath(id.String())
			rp.Close, rp.Cancel = action(ui.RfqClose), action(ui.RfqCancel)
		}
	}
	rfqWithdrawal(&rp, rfq, m, p, tag, t)
	s.render(w, r, status, ui.Rfq(s.page(i18n.RfqDocTitle, ui.RfqsPath, p, m), rp))
}

// rfqLink is a document the request names, nil without one; linked to its
// page for a person who may read it.
func rfqLink(id gen.OptUUID, number gen.OptString, path func(string) string, may bool) *ui.RfqLink {
	v, ok := id.Get()
	if !ok {
		return nil
	}
	link := &ui.RfqLink{Number: number.Or("")}
	if may {
		link.Path = path(v.String())
	}
	return link
}

// rfqQuotations are the quotations recorded against the request, the
// oldest first, or the refusal to list them, shown in their place. ok is
// false when the answer is already written.
func (s *Server) rfqQuotations(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID) ([]ui.RfqQuotation, *ui.Refusal, bool) {
	res, err := s.API.ListSupplierQuotations(r.Context(), gen.ListSupplierQuotationsParams{ID: id, PageSize: gen.NewOptInt32(maxRfqQuotations)})
	page, ok := res.(*gen.SupplierQuotationPage)
	if !ok {
		refusal, shown := s.inPlace(w, r, p, m, i18n.RfqProblems, "listSupplierQuotations", res, err, i18n.RfqQuotationsRefusedTitle, "rfq-quotations-refusal")
		return nil, refusal, shown
	}
	out := make([]ui.RfqQuotation, 0, len(page.Items))
	for _, q := range page.Items {
		out = append(out, ui.RfqQuotation{Supplier: q.SupplierNumber + " " + q.SupplierName, Reference: q.SupplierReference, Until: q.ValidUntil,
			Status: labelOf(rfqQuoteState, q.Status), Unquoted: q.UnquotedItemNos, Total: moneyOf(q.Total)})
	}
	return out, nil, true
}

// rfqReason is a reason as typed, trimmed, and what is wrong with it: it
// is required when needed, and of at most maxRfqReason characters.
func rfqReason(typed string, needed bool) (string, i18n.Key) {
	reason := strings.TrimSpace(typed)
	switch {
	case reason == "" && needed:
		return reason, i18n.RfqReasonNeeded
	case utf8.RuneCountInString(reason) > maxRfqReason:
		return reason, i18n.RfqReasonTooLong
	}
	return reason, ""
}

// rfqDecide takes the decision verb on the request at the version its
// page was read at: done, the page says so; refused (another status, a
// supplier blocked since, a due date passed, a version passed), the page
// says why and keeps the reason typed.
func (s *Server) rfqDecide(verb string) func(http.ResponseWriter, *http.Request, *person) {
	return func(w http.ResponseWriter, r *http.Request, p *person) {
		id, err := uuid.Parse(r.PathValue("id"))
		if err != nil {
			s.notFound(w, r)
			return
		}
		ifMatch, key, ok := s.formFields(w, r, rfqPath(id), i18n.RfqBack)
		if !ok {
			return
		}
		m, ok := s.whoami(w, r, p)
		if !ok {
			return
		}
		t := rfqTyped{verb: verb}
		if t.reason, t.reasonErr = rfqReason(r.PostForm.Get(ui.FieldComment), verb != ui.RfqPublish); t.reasonErr != "" {
			s.showRfq(w, r, p, m, id, http.StatusUnprocessableEntity, t, nil)
			return
		}
		var res any
		ctx, body := r.Context(), &gen.RfqClosing{Reason: t.reason}
		switch verb {
		case ui.RfqPublish:
			res, err = s.API.PublishRfq(ctx, gen.PublishRfqParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
		case ui.RfqClose:
			res, err = s.API.CloseRfq(ctx, body, gen.CloseRfqParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
		default:
			res, err = s.API.CancelRfq(ctx, body, gen.CancelRfqParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
		}
		if _, ok := res.(*gen.AwardRfqOKHeaders); ok { // the decisions answer the request, as the award does
			http.Redirect(w, r, rfqPath(id)+"?done="+verb, http.StatusSeeOther)
			return
		}
		if prob, show := s.refusal(w, r, p, rfqVerbs[verb], res, err); show {
			s.showRfq(w, r, p, m, id, int(prob.Status), t, explainIn(i18n.RfqProblems, rfqRefusedTitles[verb], prob, m))
		}
	}
}
