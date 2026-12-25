package web

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"github.com/a-h/templ"
	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// A request's object as it says itself (ADR-0052 §2, T73d2): the request's
// page reads the object with the operation of its type and shows its
// summary, with its page in the workspace where there is one. Two types'
// objects are not read by the request's object id alone (T73d3): an order
// change is read through its order and a bank clearing's match through its
// statement, both placed by the request's object_resource, the API path
// its owning context gives (ADR-0034); a request whose resource does not
// place its object says so.

// objectRead is the read of one type's object: its operation in the
// inventory (hidden by its x-permission), the contract's path of that
// operation where the read follows the request's object_resource ("" for
// a read by the object id), and the call. A call that finds no object
// where the request places it answers nil and no error. linkNeeds is the
// permission the page the summary links to asks beyond the read ("" when
// the read's permission opens it): the link is drawn only for a person
// who holds it.
type objectRead struct {
	op        Operation
	path      string
	call      func(ctx context.Context, api *gen.Client, a gen.ApprovalRequest) (any, error)
	linkNeeds string
}

// shown is the summary as the person may use it: without its link when
// the page it leads to would refuse them.
func (read objectRead) shown(sum *ui.ObjectSummary, m me) *ui.ObjectSummary {
	if read.linkNeeds != "" && !m.may(read.linkNeeds) {
		sum.Link, sum.LinkText = "", ""
	}
	return sum
}

// byObjectID is a read of the object by the request's object id.
func byObjectID(read func(context.Context, *gen.Client, uuid.UUID) (any, error)) func(context.Context, *gen.Client, gen.ApprovalRequest) (any, error) {
	return func(ctx context.Context, c *gen.Client, a gen.ApprovalRequest) (any, error) {
		return read(ctx, c, a.ObjectID)
	}
}

// The contract's paths of the reads that follow object_resource: an order
// change's, through its order, and a statement's, whose line carries a
// bank clearing's match.
const (
	changeResource    = "/v1/purchase-orders/{id}/changes/{change_id}"
	statementResource = "/v1/bank-statements/{id}"
)

// placed are the ids in the request's object_resource when it has the
// shape of the path template, each a UUID in its canonical form where the
// template names a parameter; ok is false for any other resource, or
// none.
func placed(a gen.ApprovalRequest, template string) (ids []uuid.UUID, ok bool) {
	got, want := strings.Split(a.ObjectResource.Or(""), "/"), strings.Split(template, "/")
	if len(got) != len(want) {
		return nil, false
	}
	for i, w := range want {
		if !strings.HasPrefix(w, "{") {
			if got[i] != w {
				return nil, false
			}
			continue
		}
		id, err := uuid.Parse(got[i])
		if err != nil || id.String() != got[i] {
			return nil, false
		}
		ids = append(ids, id)
	}
	return ids, true
}

// readChange reads an order change through the order the request places
// it in; the change must be the request's object.
func readChange(ctx context.Context, c *gen.Client, a gen.ApprovalRequest) (any, error) {
	ids, ok := placed(a, changeResource)
	if !ok || ids[1] != a.ObjectID {
		return nil, nil
	}
	return c.GetPurchaseOrderChange(ctx, gen.GetPurchaseOrderChangeParams{ID: ids[0], ChangeID: ids[1]})
}

// readClearing reads a bank clearing's match among the matches of the
// statement the request places it on: the API reads a match only with
// its statement's.
func readClearing(ctx context.Context, c *gen.Client, a gen.ApprovalRequest) (any, error) {
	ids, ok := placed(a, statementResource)
	if !ok {
		return nil, nil
	}
	res, err := c.ListBankStatementMatches(ctx, gen.ListBankStatementMatchesParams{ID: ids[0]})
	list, ok := res.(*gen.StatementMatchList)
	if !ok {
		return res, err
	}
	for _, m := range list.Items {
		if m.ID == a.ObjectID {
			return &m, nil
		}
	}
	return nil, nil
}

// objectReads are the reads of the object types the workspace summarises.
var objectReads = map[string]objectRead{
	"requisition": {op: Operation{ID: "getRequisition", HiddenBy: "procurement.requisition.read", PerObject: true},
		call: byObjectID(func(ctx context.Context, c *gen.Client, id uuid.UUID) (any, error) {
			return c.GetRequisition(ctx, gen.GetRequisitionParams{ID: id})
		})},
	"partner_change": {op: Operation{ID: "getPartnerChange", HiddenBy: permReadSuppliers, PerObject: true},
		call: byObjectID(func(ctx context.Context, c *gen.Client, id uuid.UUID) (any, error) {
			return c.GetPartnerChange(ctx, gen.GetPartnerChangeParams{ID: id})
		})},
	"config_change": {op: Operation{ID: "getChangeRequest", HiddenBy: permReadConfig, PerObject: true},
		call: byObjectID(func(ctx context.Context, c *gen.Client, id uuid.UUID) (any, error) {
			return c.GetChangeRequest(ctx, gen.GetChangeRequestParams{ID: id})
		})},
	"invoice_exception": {op: Operation{ID: "getSupplierInvoice", HiddenBy: permReadInvoices, PerObject: true},
		call: byObjectID(func(ctx context.Context, c *gen.Client, id uuid.UUID) (any, error) {
			return c.GetSupplierInvoice(ctx, gen.GetSupplierInvoiceParams{ID: id})
		})},
	"period_unlock": {op: Operation{ID: "getFiscalPeriod", HiddenBy: permReadPeriods, PerObject: true},
		call: byObjectID(func(ctx context.Context, c *gen.Client, id uuid.UUID) (any, error) {
			return c.GetFiscalPeriod(ctx, gen.GetFiscalPeriodParams{ID: id})
		})},
	"manual_entry": {op: Operation{ID: "getParkedJournalEntry", HiddenBy: permReadEntries, PerObject: true},
		call: byObjectID(func(ctx context.Context, c *gen.Client, id uuid.UUID) (any, error) {
			return c.GetParkedJournalEntry(ctx, gen.GetParkedJournalEntryParams{ID: id})
		})},
	"purchase_order": {op: Operation{ID: "getPurchaseOrder", HiddenBy: permReadOrders, PerObject: true},
		call: byObjectID(func(ctx context.Context, c *gen.Client, id uuid.UUID) (any, error) {
			return c.GetPurchaseOrder(ctx, gen.GetPurchaseOrderParams{ID: id})
		})},
	"center_change": {op: Operation{ID: "getCenterChange", HiddenBy: permReadCenters, PerObject: true},
		call: byObjectID(func(ctx context.Context, c *gen.Client, id uuid.UUID) (any, error) {
			return c.GetCenterChange(ctx, gen.GetCenterChangeParams{ID: id})
		})},
	"gr_ir_clearing": {op: Operation{ID: "getGrIrClearing", HiddenBy: permReadOrders, PerObject: true},
		call: byObjectID(func(ctx context.Context, c *gen.Client, id uuid.UUID) (any, error) {
			return c.GetGrIrClearing(ctx, gen.GetGrIrClearingParams{ID: id})
		})},
	"payment_run_release": {op: Operation{ID: "getPaymentRun", HiddenBy: permReadRuns, PerObject: true},
		call: byObjectID(func(ctx context.Context, c *gen.Client, id uuid.UUID) (any, error) {
			return c.GetPaymentRun(ctx, gen.GetPaymentRunParams{ID: id})
		})},
	"order_change": {op: Operation{ID: "getPurchaseOrderChange", HiddenBy: permReadOrders, PerObject: true}, path: changeResource, call: readChange},
	"bank_clearing": {op: Operation{ID: "listBankStatementMatches", HiddenBy: permReadStatements, PerObject: true}, path: statementResource,
		call: readClearing},
	"tax_return": {op: Operation{ID: "getTaxReturn", HiddenBy: permReadReturns, PerObject: true},
		call: byObjectID(func(ctx context.Context, c *gen.Client, id uuid.UUID) (any, error) {
			return c.GetTaxReturn(ctx, gen.GetTaxReturnParams{ID: id})
		})},
	"material_change": {op: Operation{ID: "getMaterialChange", HiddenBy: permReadMaterials, PerObject: true},
		call: byObjectID(func(ctx context.Context, c *gen.Client, id uuid.UUID) (any, error) {
			return c.GetMaterialChange(ctx, gen.GetMaterialChangeParams{ID: id})
		})},
	"material_mass_change": {op: Operation{ID: "getMaterialMassChange", HiddenBy: permReadMaterials, PerObject: true},
		call: byObjectID(func(ctx context.Context, c *gen.Client, id uuid.UUID) (any, error) {
			return c.GetMaterialMassChange(ctx, gen.GetMaterialMassChangeParams{ID: id})
		})},
	"credit_limit_change": {op: Operation{ID: "getCreditLimitChange", HiddenBy: permReadCredit, PerObject: true}, linkNeeds: permWriteCredit,
		call: byObjectID(func(ctx context.Context, c *gen.Client, id uuid.UUID) (any, error) {
			return c.GetCreditLimitChange(ctx, gen.GetCreditLimitChangeParams{ID: id})
		})},
	"inventory_difference": {op: Operation{ID: "getPhysicalInventoryDocument", HiddenBy: permReadStock, PerObject: true},
		call: byObjectID(func(ctx context.Context, c *gen.Client, id uuid.UUID) (any, error) {
			return c.GetPhysicalInventoryDocument(ctx, gen.GetPhysicalInventoryDocumentParams{ID: id})
		})},
	"expense_report": {op: Operation{ID: "getExpenseReport", HiddenBy: permReadExpenses, PerObject: true},
		call: byObjectID(func(ctx context.Context, c *gen.Client, id uuid.UUID) (any, error) {
			return c.GetExpenseReport(ctx, gen.GetExpenseReportParams{ID: id})
		})},
	"sop_plan": {op: Operation{ID: "getSopPlan", HiddenBy: permReadSop, PerObject: true},
		call: byObjectID(func(ctx context.Context, c *gen.Client, id uuid.UUID) (any, error) {
			return c.GetSopPlan(ctx, gen.GetSopPlanParams{ID: id})
		})},
}

// amountOf is an amount of an object's summary as every screen writes
// one (ADR-0085): the API's decimal string, then its currency.
func amountOf(m gen.Money) ds.Amount { return ds.Money(m.Amount, m.Currency) }

// creditLimitSummary is a credit limit change as its approver judges it:
// the limit asked for beside the limit before, and the validity asked for,
// which a change may move alone (T77d), linked to the customer's credit
// limit page in the change's company, by the change's own customer_id and
// legal_entity_id: no read more. That page is the form that sets the
// limit, which credit.limit.write opens, so the link is drawn only for a
// person who holds it (objectReads' linkNeeds), as a customer's page and
// a sales order's draw theirs.
func creditLimitSummary(c gen.CreditLimitChange) *ui.ObjectSummary {
	rows := []ui.Row{{Key: i18n.SummaryKind, Value: ds.Code(c.Kind)},
		{Key: i18n.SummaryTitle, Value: ds.Data(c.CustomerNumber + " " + c.CustomerName + ", " + c.CompanyCode)}}
	if before, ok := c.LimitBefore.Get(); ok {
		rows = append(rows, ui.Row{Key: i18n.SummaryTotalBefore, Value: amountOf(before)})
	}
	rows = append(rows, ui.Row{Key: i18n.SummaryTotalAfter, Value: amountOf(c.Limit)})
	if d, ok := c.ValidFrom.Get(); ok {
		rows = append(rows, ui.Row{Key: i18n.SummaryFrom, Value: ds.Date(d)})
	}
	if d, ok := c.ValidTo.Get(); ok {
		rows = append(rows, ui.Row{Key: i18n.SummaryTo, Value: ds.Date(d)})
	}
	return &ui.ObjectSummary{Rows: append(rows, ui.Row{Key: i18n.SummaryStatus, Value: ds.Code(c.Status)}),
		Link: ui.CustomerCreditLimitIn(c.CustomerID.String(), c.LegalEntityID.String()), LinkText: i18n.ObjectOpenCreditLimit}
}

// objectOps are the object reads in the inventory: a request's page calls
// the one of its object's type.
func objectOps() []Operation {
	ops := make([]Operation, 0, len(objectReads))
	for _, r := range objectReads {
		ops = append(ops, r.op)
	}
	return ops
}

// object reads the request's object and fills the page's object section:
// its summary; the API's refusal, in the object's words; or why there is
// none (a type the workspace does not summarise, or an object the person
// may not read). ok is false when the answer was written instead
// (apiFailed).
func (s *Server) object(w http.ResponseWriter, r *http.Request, p *person, m me, a gen.ApprovalRequest, rp *ui.RequestPage) bool {
	read, known := objectReads[a.ObjectType]
	switch {
	case !known:
		rp.ObjectNote = i18n.ObjectNoSummary
		return true
	case !m.may(read.op.HiddenBy):
		rp.ObjectNote = i18n.ObjectHidden
		return true
	}
	res, err := read.call(r.Context(), s.API, a)
	if res == nil && err == nil {
		rp.ObjectNote = i18n.ObjectNotPlaced
		return true
	}
	if sum, ok := summaryOf(res); ok {
		rp.Object = read.shown(sum, m)
		return true
	}
	refused, ok := s.inPlace(w, r, p, m, i18n.ObjectProblems, read.op.ID, res, err, i18n.ObjectRefusedTitle, "object-refusal")
	rp.ObjectRefusal = refused
	return ok
}

// summaryOf is an object's summary from its read's answer; ok is false
// for any answer that is no object.
func summaryOf(res any) (*ui.ObjectSummary, bool) {
	switch v := res.(type) {
	case *gen.GetRequisitionOKHeaders:
		return requisitionSummary(v.Response), true
	case *gen.MaterialChangeHeaders:
		return materialChangeSummary(v.Response), true
	case *gen.GetMaterialMassChangeOKHeaders:
		return materialMassChangeSummary(v.Response), true
	case *gen.CreditLimitChangeHeaders:
		return creditLimitSummary(v.Response), true
	case *gen.GetPhysicalInventoryDocumentOKHeaders:
		return countSummary(v.Response), true
	case *gen.GetSopPlanOKHeaders:
		return sopSummary(v.Response), true
	case *gen.GetExpenseReportOKHeaders:
		return expenseSummary(v.Response), true
	case *gen.GetPartnerChangeOKHeaders:
		return partnerChangeSummary(v.Response), true
	case *gen.GetChangeRequestOKHeaders:
		return changeRequestSummary(v.Response), true
	case *gen.GetSupplierInvoiceOKHeaders:
		return invoiceSummary(v.Response), true
	case *gen.FiscalPeriodHeaders:
		return periodSummary(v.Response), true
	case *gen.GetParkedJournalEntryOKHeaders:
		return entrySummary(v.Response), true
	case *gen.GetPurchaseOrderOKHeaders:
		return purchaseOrderSummary(v.Response), true
	case *gen.CenterChangeHeaders:
		return centerChangeSummary(v.Response), true
	case *gen.GrIrClearingHeaders:
		return grIrSummary(v.Response), true
	case *gen.PaymentRunHeaders:
		return runSummary(v.Response), true
	case *gen.GetTaxReturnOKHeaders:
		return returnSummary(v.Response), true
	case *gen.GetPurchaseOrderChangeOKHeaders:
		return changeSummary(v.Response), true
	case *gen.StatementMatch:
		return clearingSummary(*v), true
	}
	return nil, false
}

// changeRequestSummary is a change request's summary, linked to its page
// (batch 123), where the proposed configuration, its findings and its
// simulation are. The page reads with permReadConfig, as getChangeRequest
// does here, so whoever sees the summary may open it (no linkNeeds).
func changeRequestSummary(c gen.ChangeRequest) *ui.ObjectSummary {
	return &ui.ObjectSummary{Rows: []ui.Row{{Key: i18n.SummaryNumber, Value: ds.Code(c.Number)}, {Key: i18n.SummaryTitle, Value: ds.Data(c.Title)},
		{Key: i18n.SummaryStatus, Value: ds.Code(c.Status)}, {Key: i18n.SummaryTier, Value: ds.Count(c.Tier)}},
		Link: ui.ChangeRequestPath(c.ID.String()), LinkText: i18n.ObjectOpenChangeRequest}
}

// periodSummary is a fiscal period's summary, linked to its page.
func periodSummary(fp gen.FiscalPeriod) *ui.ObjectSummary {
	return &ui.ObjectSummary{Rows: []ui.Row{{Key: i18n.SummaryPeriod, Value: ui.T(i18n.SummaryPeriodOf, fp.Period, strconv.Itoa(int(fp.FiscalYear)))},
		{Key: i18n.SummaryFrom, Value: ds.Date(fp.StartDate)}, {Key: i18n.SummaryTo, Value: ds.Date(fp.EndDate)},
		{Key: i18n.SummaryStatus, Value: ui.StatusTag(labelOf(periodStatuses, fp.Status))}},
		Link: ui.PeriodsBase + "/" + fp.ID.String(), LinkText: i18n.ObjectOpenPeriod}
}

// expenseSummary is an expense report's summary as its approver judges
// it (ADR-0074 As built V111b): its number, employee, date, gross amount,
// lines and status. No screen shows an expense report, so it links
// nowhere.
func expenseSummary(r gen.ExpenseReport) *ui.ObjectSummary {
	return &ui.ObjectSummary{Rows: []ui.Row{{Key: i18n.SummaryNumber, Value: ds.Code(r.DocumentNumber)},
		{Key: i18n.SummaryTitle, Value: ds.Data(r.EmployeeNumber + " " + r.EmployeeName)}, {Key: i18n.SummaryDate, Value: ds.Date(r.ReportDate)},
		{Key: i18n.SummaryTotal, Value: amountOf(r.GrossAmount)}, {Key: i18n.SummaryItems, Value: ds.Count(len(r.Lines))},
		{Key: i18n.SummaryStatus, Value: ds.Code(r.Status)}}}
}

// purchaseOrderSummary is a purchase order's summary.
func purchaseOrderSummary(po gen.PurchaseOrder) *ui.ObjectSummary {
	return &ui.ObjectSummary{Rows: []ui.Row{{Key: i18n.SummaryNumber, Value: ds.Code(po.DocumentNumber)},
		{Key: i18n.SummaryDate, Value: ds.Date(po.OrderDate)}, {Key: i18n.SummaryTotal, Value: amountOf(po.TotalAmount)},
		{Key: i18n.SummaryItems, Value: ds.Count(len(po.Items))}, {Key: i18n.SummaryStatus, Value: ds.Code(po.Status)}}}
}

// centerChangeSummary is a cost or profit center change's, or a
// hierarchy's, summary, linked to the change's own page (batch 121), as a
// material change's is: the values asked for, which the approver judges,
// and the center or hierarchy it changes, one link further. The centers'
// and hierarchies' pages list only the changes waiting, so a decided
// change is reached from its request by this link alone. The page reads
// with ledger.cost_center.read, as getCenterChange does here (and the
// principals' names, which ask for none), so whoever sees the summary
// may open it.
func centerChangeSummary(c gen.CenterChange) *ui.ObjectSummary {
	return &ui.ObjectSummary{Rows: []ui.Row{{Key: i18n.SummaryKind, Value: ds.Code(c.Kind)}, {Key: i18n.SummaryStatus, Value: ds.Code(c.Status)},
		{Key: i18n.SummaryReason, Value: ds.Data(c.Reason)}},
		Link: ui.CenterChangePath(c.ID.String()), LinkText: i18n.CenterChangeOpen}
}

// grIrSummary is a GR/IR clearing's summary.
func grIrSummary(c gen.GrIrClearing) *ui.ObjectSummary {
	return &ui.ObjectSummary{Rows: []ui.Row{{Key: i18n.SummaryOrder, Value: ds.Code(c.PurchaseOrderNumber)},
		{Key: i18n.SummaryPosting, Value: ds.Date(c.PostingDate)}, {Key: i18n.SummaryTotal, Value: amountOf(c.Total)},
		{Key: i18n.SummaryStatus, Value: ds.Code(c.Status)}, {Key: i18n.SummaryReason, Value: ds.Data(c.Reason)}}}
}

// materialChangeSummary is a material change's summary, linked to the
// change's own page (batch 120): the values asked for beside the
// material's and the possible duplicates, which the approver judges, read
// by getMaterialChange as the summary is, so whoever sees it may open it.
// The material's page is one link further, and a material a change
// creates is not active until it is approved.
func materialChangeSummary(c gen.MaterialChange) *ui.ObjectSummary {
	return &ui.ObjectSummary{Rows: []ui.Row{{Key: i18n.SummaryNumber, Value: ds.Code(c.Number)}, {Key: i18n.SummaryKind, Value: ds.Code(c.Kind)},
		{Key: i18n.SummaryTitle, Value: ds.Data(c.MaterialNumber + " " + c.MaterialDescription)}, {Key: i18n.SummaryStatus, Value: ds.Code(c.Status)},
		{Key: i18n.SummaryReason, Value: ds.Data(c.Reason)}},
		Link: ui.MaterialChangePath(c.ID.String()), LinkText: i18n.ObjectOpenMaterialChange}
}

// materialMassChangeSummary is a mass change of materials' summary (ADR-0082
// As built V342): its number, how many materials it changes, its status and
// reason; the workspace has no page of its own for it yet.
func materialMassChangeSummary(c gen.MaterialMassChange) *ui.ObjectSummary {
	return &ui.ObjectSummary{Rows: []ui.Row{{Key: i18n.SummaryNumber, Value: ds.Code(c.Number)},
		{Key: i18n.SummaryItems, Value: ds.Count(c.MaterialsChanged)}, {Key: i18n.SummaryStatus, Value: ds.Code(c.Status)},
		{Key: i18n.SummaryReason, Value: ds.Data(c.Reason)}}}
}

// countSummary is a physical inventory count document's summary, with the
// value of its differences once they wait for approval, linked to the
// count document's page (batch 120), which reads it with
// getPhysicalInventoryDocument as the summary does.
func countSummary(d gen.PhysicalInventoryDocument) *ui.ObjectSummary {
	rows := []ui.Row{{Key: i18n.SummaryNumber, Value: ds.Code(d.Number)},
		{Key: i18n.SummaryTitle, Value: ds.Data(d.CompanyCode + " " + d.PlantCode + "/" + d.StorageLocationCode)}, {Key: i18n.SummaryStatus, Value: ds.Code(d.Status)}}
	if value, ok := d.DifferenceValue.Get(); ok {
		rows = append(rows, ui.Row{Key: i18n.SummaryTotal, Value: amountOf(value)})
	}
	return &ui.ObjectSummary{Rows: rows, Link: invCountPath(d.ID), LinkText: i18n.ObjectOpenCount}
}

// sopSummary is an S&OP plan version's summary: its number in its company,
// the months it plans and how many lines, linked to the version's page
// (batch 120), which reads it with getSopPlan as the summary does. The
// lines' quantities are the page's: a summary sums none.
func sopSummary(v gen.SopPlan) *ui.ObjectSummary {
	return &ui.ObjectSummary{Rows: []ui.Row{{Key: i18n.SummaryNumber, Value: ds.Code(strconv.Itoa(int(v.Number)))},
		{Key: i18n.SummaryTitle, Value: ds.Data(v.CompanyCode)}, {Key: i18n.SummaryFrom, Value: ds.Date(v.FirstDay)},
		{Key: i18n.SummaryTo, Value: ds.Date(v.LastDay)}, {Key: i18n.SummaryLines, Value: ds.Count(len(v.Lines))},
		{Key: i18n.SummaryStatus, Value: ds.Code(v.Status)}},
		Link: sopPlanPath(v.ID), LinkText: i18n.ObjectOpenSop}
}

// requisitionSummary is a requisition's summary.
func requisitionSummary(q gen.Requisition) *ui.ObjectSummary {
	rows := []ui.Row{{Key: i18n.SummaryNumber, Value: ds.Code(q.DocumentNumber)}, {Key: i18n.SummaryDate, Value: ds.Date(q.RequisitionDate)}}
	if d, ok := q.NeededBy.Get(); ok {
		rows = append(rows, ui.Row{Key: i18n.SummaryNeededBy, Value: ds.Date(d)})
	}
	return &ui.ObjectSummary{Rows: append(rows, ui.Row{Key: i18n.SummaryTotal, Value: amountOf(q.TotalAmount)},
		ui.Row{Key: i18n.SummaryItems, Value: ds.Count(len(q.Items))},
		ui.Row{Key: i18n.SummaryStatus, Value: ds.Code(q.Status)})}
}

// invoiceSummary is a supplier invoice's summary, linked to its page.
func invoiceSummary(v gen.SupplierInvoice) *ui.ObjectSummary {
	rows := []ui.Row{{Key: i18n.SummaryNumber, Value: ds.Code(v.DocumentNumber)}, {Key: i18n.SummaryReference, Value: ds.Data(v.SupplierReference)},
		{Key: i18n.SummaryDate, Value: ds.Date(v.InvoiceDate)}, {Key: i18n.SummaryGross, Value: amountOf(v.GrossAmount)},
		{Key: i18n.SummaryStatus, Value: ui.StatusTag(labelOf(invoiceStatuses, v.Status))}}
	if h, ok := v.HoldReason.Get(); ok && h != "" {
		rows = append(rows, ui.Row{Key: i18n.SummaryHold, Value: ds.Data(h)})
	}
	return &ui.ObjectSummary{Rows: rows, Link: invoicePath(v.ID), LinkText: i18n.ObjectOpenInvoice}
}

// entrySummary is a parked journal entry's summary, linked to its page.
func entrySummary(pe gen.ParkedJournalEntry) *ui.ObjectSummary {
	rows := []ui.Row{{Key: i18n.SummaryDocType, Value: ds.Code(pe.DocumentType)}, {Key: i18n.SummaryPosting, Value: ds.Date(pe.PostingDate)},
		{Key: i18n.SummaryCurrency, Value: ds.Code(pe.Currency)}}
	if ref, ok := pe.Reference.Get(); ok && ref != "" {
		rows = append(rows, ui.Row{Key: i18n.SummaryEntryReference, Value: ds.Data(ref)})
	}
	if h, ok := pe.HeaderText.Get(); ok && h != "" {
		rows = append(rows, ui.Row{Key: i18n.SummaryHeader, Value: ds.Data(h)})
	}
	rows = append(rows, ui.Row{Key: i18n.SummaryLines, Value: ds.Count(len(pe.Lines))},
		ui.Row{Key: i18n.SummaryStatus, Value: ui.StatusTag(labelOf(parkedStatuses, pe.Status))})
	return &ui.ObjectSummary{Rows: rows, Link: parkedPath(pe.ID), LinkText: i18n.ObjectOpenEntry}
}

// runSummary is a payment run's summary, linked to its page.
func runSummary(pr gen.PaymentRun) *ui.ObjectSummary {
	return &ui.ObjectSummary{Rows: []ui.Row{{Key: i18n.SummaryNumber, Value: ds.Code(pr.DocumentNumber)}, {Key: i18n.SummaryRunDate, Value: ds.Date(pr.RunDate)},
		{Key: i18n.SummaryDueBy, Value: ds.Date(pr.DueBy)}, {Key: i18n.SummaryTotal, Value: amountOf(pr.TotalAmount)},
		{Key: i18n.SummaryStatus, Value: ui.StatusTag(labelOf(runStatuses, pr.Status))}}, Link: runPath(pr.ID), LinkText: i18n.ObjectOpenRun}
}

// partnerChangeSummary is a partner change's summary, linked to its
// partner's page. The page is read with the permission that read the
// change (objectReads: partner.supplier.read, getBusinessPartner's and
// getPartnerChange's alike), so whoever sees the summary may open it, and
// the link is the change's own partner_id: no read more.
func partnerChangeSummary(c gen.PartnerChange) *ui.ObjectSummary {
	return &ui.ObjectSummary{Rows: []ui.Row{{Key: i18n.SummaryNumber, Value: ds.Code(c.Number)}, {Key: i18n.SummaryKind, Value: ds.Code(c.Kind)},
		{Key: i18n.SummaryStatus, Value: ds.Code(c.Status)}, {Key: i18n.SummaryReason, Value: ds.Data(c.Reason)}},
		Link: supplierPath(c.PartnerID), LinkText: i18n.ObjectOpenSupplier}
}

// returnSummary is a tax return's summary, linked to its page
// (/tax/returns/{id}), which getTaxReturn reads as this summary's read
// does: the permission that shows the summary opens the page.
func returnSummary(tr gen.TaxReturn) *ui.ObjectSummary {
	return &ui.ObjectSummary{Rows: []ui.Row{{Key: i18n.SummaryTitle, Value: ds.Data(tr.ReturnName)},
		{Key: i18n.SummaryRegistration, Value: ds.Code(tr.RegistrationCode)}, {Key: i18n.SummaryReturnKind, Value: ds.Code(tr.Kind)},
		{Key: i18n.SummaryFrom, Value: ds.Date(tr.PeriodStart)}, {Key: i18n.SummaryTo, Value: ds.Date(tr.PeriodEnd)},
		{Key: i18n.SummaryItems, Value: ds.Count(tr.ItemCount)}, {Key: i18n.SummaryStatus, Value: ds.Code(tr.Status)}},
		Link: taxReturnPath(tr.ID), LinkText: i18n.ObjectOpenReturn}
}

// changeSummary is an order change's summary: the order as it is to read
// against what it read; the workspace has no page of its own for an
// order.
func changeSummary(ch gen.PurchaseOrderChange) *ui.ObjectSummary {
	return &ui.ObjectSummary{Rows: []ui.Row{{Key: i18n.SummaryReason, Value: ds.Data(ch.Reason)},
		{Key: i18n.SummaryTotalBefore, Value: amountOf(ch.TotalBefore)}, {Key: i18n.SummaryTotalAfter, Value: amountOf(ch.TotalAfter)},
		{Key: i18n.SummaryDate, Value: ds.Date(ch.OrderDate)}, {Key: i18n.SummaryTerms, Value: ds.Code(ch.PaymentTermCode)},
		{Key: i18n.SummaryItems, Value: ds.Count(len(ch.Items))}, {Key: i18n.SummaryStatus, Value: ds.Code(ch.Status)}}}
}

// clearingSummary is a bank clearing's summary: the statement line's match
// whose posting waits, its reason shown as data (a person's, or the text
// of an agent's proposal a person accepted), linked to the line on its
// statement's page.
func clearingSummary(m gen.StatementMatch) *ui.ObjectSummary {
	rows := []ui.Row{{Key: i18n.LineNo, Value: ds.Count(m.LineNo)}, {Key: i18n.SummaryMatched, Value: ui.Labelled(labelOf(matchKinds, m.Kind))}}
	if rule, ok := m.Rule.Get(); ok {
		rows = append(rows, ui.Row{Key: i18n.MatchRule, Value: ui.Labelled(labelOf(matchRules, rule))})
	}
	rows = append(rows, ui.Row{Key: i18n.SummaryReason, Value: ds.Data(m.Reason)}, ui.Row{Key: i18n.SummaryClears, Value: clears(m.Targets)})
	if d, ok := m.PostingDate.Get(); ok {
		rows = append(rows, ui.Row{Key: i18n.MatchPostingDay, Value: ds.Date(d)})
	}
	if why, ok := m.PostingReason.Get(); ok && why != "" {
		rows = append(rows, ui.Row{Key: i18n.MatchPostingReason, Value: ds.Data(why)})
	}
	return &ui.ObjectSummary{Rows: append(rows, ui.Row{Key: i18n.SummaryStatus, Value: ui.Labelled(labelOf(matchStatuses, m.Status))}),
		Link: statementPath(m.BankStatementID) + "#" + lineAnchor(m.LineNo), LinkText: i18n.ObjectOpenLine}
}

// clears says what a match clears: its payments, a posting rule, the
// incoming payments clearing account, or nothing.
func clears(targets []gen.StatementMatchTarget) templ.Component {
	payments := 0
	for _, t := range targets {
		if _, ok := t.PaymentID.Get(); ok {
			payments++
		}
	}
	switch {
	case payments > 0:
		return ui.T(i18n.SummaryClearsPayments, payments)
	case len(targets) == 0:
		return ui.T(i18n.SummaryClearsNothing)
	case targets[0].Incoming.Or(false):
		return ui.T(i18n.TargetIncoming)
	}
	return ui.T(i18n.SummaryClearsRule, targets[0].PostingRule.Or(""))
}
