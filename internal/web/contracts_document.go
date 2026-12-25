package web

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// A contract's page (getContract, batch 118): its validity, its target
// and the value released to orders as the API gives them (the workspace
// subtracts nothing), its items, and a scheduling agreement's delivery
// schedule (listScheduleLines, ADR-0070), a page at a time. Its
// decisions are real forms with the form's own idempotency key: a
// draft's release and an active contract's termination with its reason,
// each at the contract's version as If-Match; and a scheduled line's
// call-off as a draft purchase order (callOffScheduleLine) at the line's
// version. Done, the page says so; refused, it is read again and says
// why.

// contractSent is the termination's reason as the person sent it, and
// what is wrong with it.
type contractSent struct {
	reason    string
	reasonErr i18n.Key
	renew     renewTyped   // a renewal as typed (contracts_more.go)
	line      newLineTyped // a new schedule line as typed
}

// contractDoc is a contract's page.
func (s *Server) contractDoc(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showContract(w, r, p, m, id, http.StatusOK, contractSent{}, nil)
}

// showContract reads the contract and renders its page with status: its
// forms fresh (the current versions, new idempotency keys) holding the
// reason the person typed, and the API's refusal of what they asked. A
// contract that is not found, or that the API refuses to show, is said
// on a page of its own.
func (s *Server) showContract(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, status int, t contractSent, refused *ui.Refusal) {
	ctx := r.Context()
	res, err := s.API.GetContract(ctx, gen.GetContractParams{ID: id})
	got, ok := res.(*gen.GetContractOKHeaders)
	if !ok {
		prob, show := s.refusal(w, r, p, "getContract", res, err)
		switch {
		case !show:
		case prob.Status == http.StatusNotFound:
			s.notFound(w, r)
		default:
			s.render(w, r, int(prob.Status), ui.RefusalScreen(s.page(i18n.ContractDocTitle, ui.ContractsPath, p, m), i18n.ContractDocRefusedTitle,
				ui.ContractsPath, i18n.ContractBack, *explainIn(i18n.ContractProblems, i18n.ContractDocRefusedTitle, prob, m)))
		}
		return
	}
	c, tag := got.Response, got.ETag.Or(etag.Format(got.Response.Version))
	cp := contractPage(c, m)
	cp.Company, cp.Done, cp.Refusal = s.companies(ctx, m)[c.LegalEntityID], contractDone[r.URL.Query().Get("done")], refused
	if cp.Supplier = supplierText(s.partnersByID(ctx, m, "a contract's supplier", []gen.OptUUID{gen.NewOptUUID(c.SupplierID)}), c.SupplierID); cp.Supplier != "" {
		cp.SupplierPath = ui.SuppliersPath + "/" + c.SupplierID.String()
	}
	accounts := s.accounts(ctx, m, c.LegalEntityID)
	for i, it := range c.Items {
		cp.Items = append(cp.Items, ui.ContractItemRow{No: it.ItemNo.Or(int32(i + 1)), Key: it.MaterialKey, Description: it.Description,
			Price: moneyOf(it.UnitPrice), Per: it.PriceUnit.Or(1), Unit: it.UomCode, Account: accounts[it.AccountID]})
	}
	if cp.Scheduling {
		listed, ok := s.contractSchedule(w, r, p, m, c, &cp)
		if !ok {
			return
		}
		status = max(status, listed)
	}
	if m.may(permManageContracts) {
		action := ui.ContractAction{CSRF: p.CSRF, ETag: tag, Key: uuid.NewString()}
		switch c.Status {
		case "draft":
			action.Action = contractPath(id) + "/" + ui.ContractRelease
			cp.Release = &action
		case "active":
			action.Action, action.Text, action.TextError = contractPath(id)+"/"+ui.ContractTerminate, t.reason, t.reasonErr
			cp.Terminate = &action
		}
	}
	contractMore(&cp, c, m, p, tag, t)
	s.render(w, r, status, ui.Contract(s.page(i18n.ContractDocTitle, ui.ContractsPath, p, m), cp))
}

// contractPage is what a contract's page shows of the contract itself:
// its figures are the API's, and what it is linked to is linked for a
// person who may read it (advisory: the API decides).
func contractPage(c gen.Contract, m me) ui.ContractPage {
	cp := ui.ContractPage{Number: c.DocumentNumber, Kind: labelOf(contractKinds, c.Kind), Scheduling: c.Kind == kindScheduling,
		Status: labelOf(contractStatuses, c.Status), From: c.ValidFrom, To: c.ValidTo, Target: moneyOf(c.TargetValue), Consumed: moneyOf(c.ConsumedValue),
		RfqNumber: c.RfqDocumentNumber.Or("")}
	if of, ok := c.RenewalOfID.Get(); ok {
		cp.RenewalOf = contractPath(of)
	}
	if by, ok := c.RenewedByID.Get(); ok {
		cp.RenewedBy = contractPath(by)
	}
	if rfq, ok := c.RfqID.Get(); ok && m.may(permReadRfqs) {
		cp.Rfq = ui.RfqPath(rfq.String())
	}
	if day, ok := c.ExpiryAlertedOn.Get(); ok {
		cp.ExpiryAlerted = &day
	}
	return cp
}

// schedulePage is the contract's page at the page of its schedule the
// address names, with more of the query: a call-off posts to the page it
// is on, so its answer shows that page again.
func schedulePage(id uuid.UUID, verb string, r *http.Request, more url.Values) string {
	q := url.Values{ui.FieldSchedulePage: {r.URL.Query().Get(ui.FieldSchedulePage)}}
	for k, v := range more {
		q[k] = v
	}
	return ui.ContractFor(id.String(), verb, q)
}

// contractSchedule reads the page of the agreement's schedule the address
// names into the page: each line with the order it was called off as,
// linked for a person who may read orders, or, while the agreement is
// active and the line scheduled, the form that calls it off for a person
// who may create orders, and its number linking its page, where it is
// changed or deleted, for a person who may manage contracts. A refusal is shown in the schedule's place, its
// status returned; ok is false when the answer is already written.
func (s *Server) contractSchedule(w http.ResponseWriter, r *http.Request, p *person, m me, c gen.Contract, cp *ui.ContractPage) (int, bool) {
	params := gen.ListScheduleLinesParams{ID: c.ID, PageSize: gen.NewOptInt32(contractPageSize)}
	if token := r.URL.Query().Get(ui.FieldSchedulePage); token != "" {
		params.PageToken = gen.NewOptString(token)
	}
	res, err := s.API.ListScheduleLines(r.Context(), params)
	page, ok := res.(*gen.ScheduleLinePage)
	if !ok {
		refusal, shown := s.inPlace(w, r, p, m, i18n.ContractProblems, "listScheduleLines", res, err, i18n.ContractScheduleRefusedTitle, "contract-schedule-refusal")
		if !shown {
			return 0, false
		}
		cp.ScheduleRefusal = refusal
		return refusalStatus(res), true
	}
	callOff := c.Status == "active" && m.may(permCreateOrders)
	change := c.Status == "active" && m.may(permManageContracts)
	for _, l := range page.Items {
		row := ui.ScheduleRow{No: l.LineNo, Item: l.ContractItemNo, Key: l.MaterialKey, Description: l.Description, Date: l.DeliveryDate,
			Quantity: l.Quantity.Value, Unit: l.Quantity.Unit, Amount: moneyOf(l.Amount), Status: labelOf(scheduleStatuses, l.Status),
			OrderNumber: l.PurchaseOrderDocumentNumber.Or("")}
		if order, ok := l.PurchaseOrderID.Get(); ok && m.may(permReadOrders) {
			row.Order = ui.PurchaseOrderPath(order.String())
		}
		if change && l.Status == lineScheduled {
			row.Edit = ui.ScheduleLinePath(c.ID.String(), l.LineNo)
		}
		if callOff && l.Status == lineScheduled {
			row.CallOff = &ui.ContractAction{Action: schedulePage(c.ID, ui.ContractCallOff, r, nil), CSRF: p.CSRF, ETag: etag.Format(l.Version),
				Key: uuid.NewString(), Line: l.LineNo}
		}
		cp.Schedule = append(cp.Schedule, row)
	}
	if next, ok := page.NextPageToken.Get(); ok {
		cp.ScheduleMore = ui.ContractFor(c.ID.String(), "", url.Values{ui.FieldSchedulePage: {next}})
	}
	return 0, true
}

// contractPost reads what every decision's form posts: the contract's id,
// the version as If-Match and the form's idempotency key, and who asks.
// ok is false when the answer is already written.
func (s *Server) contractPost(w http.ResponseWriter, r *http.Request, p *person) (id uuid.UUID, ifMatch, key string, m me, ok bool) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return id, "", "", m, false
	}
	if ifMatch, key, ok = s.formFields(w, r, contractPath(id), i18n.ContractBack); !ok {
		return id, "", "", m, false
	}
	m, ok = s.whoami(w, r, p)
	return id, ifMatch, key, m, ok
}

// contractRefused shows the contract's page again with the API's refusal
// of a decision, in the lane's words; nothing when the answer is already
// written.
func (s *Server) contractRefused(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, operation string, res any, err error, title i18n.Key) {
	if prob, show := s.refusal(w, r, p, operation, res, err); show {
		s.showContract(w, r, p, m, id, int(prob.Status), contractSent{}, explainIn(i18n.ContractProblems, title, prob, m))
	}
}

// contractRelease releases a draft contract at the version the page was
// read at (releaseContract): done, its page says so; refused (no longer
// a draft, a version passed), the page says why.
func (s *Server) contractRelease(w http.ResponseWriter, r *http.Request, p *person) {
	id, ifMatch, key, m, ok := s.contractPost(w, r, p)
	if !ok {
		return
	}
	res, err := s.API.ReleaseContract(r.Context(), gen.ReleaseContractParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	if _, ok := res.(*gen.UpdateContractOKHeaders); ok { // the operation answers the contract, as a change does
		http.Redirect(w, r, contractPath(id)+"?done=released", http.StatusSeeOther)
		return
	}
	s.contractRefused(w, r, p, m, id, "releaseContract", res, err, i18n.ContractReleaseRefusedTitle)
}

// contractTerminate ends an active contract early with the reason the API
// requires and records (terminateContract), at the version the page was
// read at: done, its page says so; without a reason, or refused, the
// page says why and keeps what was typed.
func (s *Server) contractTerminate(w http.ResponseWriter, r *http.Request, p *person) {
	id, ifMatch, key, m, ok := s.contractPost(w, r, p)
	if !ok {
		return
	}
	t := contractSent{reason: r.PostForm.Get(ui.FieldComment)}
	if t.reasonErr = reasonError(t.reason, true); t.reasonErr != "" {
		s.showContract(w, r, p, m, id, http.StatusUnprocessableEntity, t, nil)
		return
	}
	res, err := s.API.TerminateContract(r.Context(), &gen.ReasonInput{Reason: strings.TrimSpace(t.reason)},
		gen.TerminateContractParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	if _, ok := res.(*gen.UpdateContractOKHeaders); ok {
		http.Redirect(w, r, contractPath(id)+"?done=terminated", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "terminateContract", res, err); show {
		s.showContract(w, r, p, m, id, int(prob.Status), t, explainIn(i18n.ContractProblems, i18n.ContractTerminateRefusedTitle, prob, m))
	}
}

// contractCallOff calls a schedule line off as a draft purchase order
// (callOffScheduleLine) at the line's version the page was read at: done,
// the page of the schedule it was on says so and names the order;
// refused (called off meanwhile, the agreement not valid today, what the
// order's own checks refuse), that page says why.
func (s *Server) contractCallOff(w http.ResponseWriter, r *http.Request, p *person) {
	id, ifMatch, key, m, ok := s.contractPost(w, r, p)
	if !ok {
		return
	}
	line, err := strconv.ParseInt(r.PostForm.Get(ui.FieldScheduleLine), 10, 32)
	if err != nil || line < 1 {
		// A line the page does not offer: not the page's form.
		s.render(w, r, http.StatusBadRequest, ui.Problem(s.chrome(r, i18n.RefusedTitle), i18n.RefusedTitle, i18n.ProblemInvoiceBody, contractPath(id), i18n.ContractBack))
		return
	}
	res, err := s.API.CallOffScheduleLine(r.Context(), gen.CallOffScheduleLineParams{ID: id, LineNo: int32(line), IfMatch: ifMatch, IdempotencyKey: key})
	if _, ok := res.(*gen.UpdateScheduleLineOKHeaders); ok {
		http.Redirect(w, r, schedulePage(id, "", r, url.Values{"done": {"called_off"}}), http.StatusSeeOther)
		return
	}
	s.contractRefused(w, r, p, m, id, "callOffScheduleLine", res, err, i18n.ContractCallOffRefusedTitle)
}
