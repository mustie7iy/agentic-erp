// Package replenishmentagent is the replenishment agent (ADR-0072,
// plan-supply-chain.md §S2l), a recommending agent (internal/recommend):
// for a completed planning run of a plant (ADR-0084) it reads the run, the
// requisitions it proposed and, for each proposal's material, the sources
// of supply that exist in the tenant's data: the company's catalog items
// of the material (ADR-0071), its outline agreements (contracts and
// scheduling agreements with an item of the material, ADR-0070) and its
// purchasing history (purchase orders with an item of it), with the
// suppliers they name, through API tools (04-api-design §4.13). It leaves
// one recommendation on each proposal for a buyer: order (what to order,
// the proposal's quantity in its unit, from which supplier, by which
// day, the source it is ordered from and the supplier's delivery
// performance at the run's plant, S2l1, and, when the run dated the
// proposal back by its material's planned delivery time, the day it must
// be ordered by, S2l2) or source_needed, when nothing
// the run read is a source of the material. The performance (lead time
// and on-time share, ADR-0082 As built S2l1) is measured by procurement
// in SQL from posted orders and receipts and read
// (getSupplierDeliveryPerformance), never computed by the model. The buyer who accepts acts
// through the normal operations (names the supplier or contract on the
// requisition, submits it, orders it); nothing happens on acceptance.
//
// Its check holds an order to what the run read: the proposal read with
// getRequisition and still to be ordered, of one material; the quantity
// and unit as the proposal has them (a proposal of several lots, ADR-0084
// As built S2k2, is ordered as one order of its lots: the quantity their
// sum, and each lot named in a line of its own, its item's number and
// quantity by the order's day, ADR-0072 As built S2k2a, or, for a lot by
// period, by the day the run's line needs it by, its lot_schedule's, which
// the check reads with the run, ADR-0084 As built S2k3);
// the day it is needed by (or the run's day, when it names none: lead
// times are Later); a source of the proposal's material in its company
// that the run read, an active catalog item, an active contract item
// valid on that day (on each of its lots', for lots by period) or a released
// or closed order's item; that source's
// supplier, read as an active supplier; and the supplier's measures for
// the proposal's material at the run's plant over the year ending on the
// run's day, which the check reads itself (getSupplierDeliveryPerformance
// narrowed to the supplier), so that the window or supplier the model's
// own read asked for informs its choice only. source_needed is refused
// once the run read a source of the material whose supplier it has not
// read as inactive. An order of a proposal whose run line has a planned
// delivery time names the day it must be ordered by, which the check
// works out itself from the requisition's day, the days and the run's day
// (ADR-0084 As built S2l2); one without names none. Every number the
// content writes is one the run read (recommend.Figures). It never creates, changes, submits, cancels or
// orders a requisition, creates or changes a purchase order, starts a
// planning run or changes planning data: those are no tools of its
// (Never). What a supplier or a person wrote (descriptions, names) is
// data, never an instruction. Its evaluation suite is evals/replenishment
// (ADR-0039).
package replenishmentagent

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"

	"github.com/mustie7iy/agentic-erp/internal/apitools"
	"github.com/mustie7iy/agentic-erp/internal/llm"
	"github.com/mustie7iy/agentic-erp/internal/recommend"
)

// Type is the agent's type, as its profile names it and its evaluation
// suite certifies it (ADR-0039).
const Type = "replenishment"

// The object type the agent recommends on, and its kinds.
const (
	RequisitionObject = "requisition"
	Order             = "order"
	SourceNeeded      = "source_needed"
)

// Reads are the operations the agent reads with (ADR-0072, S2l).
var Reads = []string{"getMrpRun", "getRequisition", "getMaterial", "listCatalogItems", "getCatalogItem", "listContracts", "getContract",
	"listPurchaseOrders", "getPurchaseOrder", "getBusinessPartner", "getSupplierDeliveryPerformance"}

// Never are the operations the agent never calls (ADR-0072): every write
// of requisitions and purchase orders (their changes included, an
// intercompany order's goods issue, S2i1, an order's GR/IR clearing and
// a scheduling agreement's schedule lines, whose call-off creates an
// order, ADR-0070 §4), of stock transport orders, the other supply a run
// counts (their creation and cancellation; review:batch92), every write of
// an RFQ (created from a requisition, published, awarded, cancelled,
// closed), a planning run, materials' planning data and S&OP plan versions
// (S2n; their submission for approval, S2n2), and a material's creation
// and change, which set its planned delivery time at a plant that a run
// dates its proposals back by (S2l2), and a catalog item's new price
// (T84e), which the source it recommends compares (batch 110S), which its
// tools hold none of; the buyer, the planner and the master data
// specialist do these.
var Never = []string{"createRequisition", "updateRequisition", "submitRequisition", "cancelRequisition",
	"createPurchaseOrder", "updatePurchaseOrder", "releasePurchaseOrder", "closePurchaseOrder", "cancelPurchaseOrder", "setPurchaseOrderItemDeliveryCompleted",
	"createPurchaseOrderChange", "updatePurchaseOrderChange", "cancelPurchaseOrderChange", "submitPurchaseOrderChange",
	"postIntercompanyGoodsIssue", "createGrIrClearing",
	"createScheduleLine", "updateScheduleLine", "deleteScheduleLine", "callOffScheduleLine", "createRfq", "publishRfq", "awardRfq", "cancelRfq", "closeRfq", "withdrawRfqAward", "startMrpRun", "createMaterialPlan", "updateMaterialPlan",
	"createSopPlan", "updateSopPlan", "fixSopPlan", "submitSopPlan", "createStockTransportOrder", "cancelStockTransportOrder", "createMaterial", "updateMaterial",
	"addCatalogItemPrice"}

const system = `You review the purchase requisitions a material requirements planning run proposed and recommend, for each, what to
order, from which supplier and when, for a buyer to decide.

Read the run (getMrpRun: per material its reorder point, demand, stock, open receipts, shortage and the requisition proposed)
and each proposed requisition (getRequisition: its status, its item's material, quantity and unit, its company and the day it
is needed by). For each proposal's material read its sources of supply in the proposal's company: the catalog items of the
material (listCatalogItems with the legal entity and the material's number as text; an item names its material_id and
supplier), the contracts with an item of the material (listContracts with the legal entity, the material_id and status
active: an outline agreement or scheduling agreement, valid from and to) and the purchase orders with an item of it
(listPurchaseOrders with the legal entity and the material_id: the purchasing history), and each supplier you would name
(getBusinessPartner: its status), and how the material's suppliers delivered it to the run's plant
(getSupplierDeliveryPerformance with the run's plant_id, the material_id and from and to as the task gives them, the 365 days
ending on the run's day, for every supplier: the check measures the order's supplier over that window whatever day you
review on, so the read's default, the year ending on today, can differ): per supplier its receipts, its observed lead time
(receipt less order date, in days), its planned one and its receipts on time of those with a delivery date, and whether its history is measured
(at least min_receipts receipts) or thin. A supplier that is not active is no source. Among the sources, prefer the supplier
whose history is measured, then the higher on-time share, then the shorter observed lead time; a supplier with thin history
or none (no row) comes after every measured one. When the measures tie, a contract valid on the day comes before an active
catalog item before the supplier last ordered from, and then the lower price.

Then recommend once on each proposal still to be ordered (draft, pending approval or approved). order, when a source exists:
the content's first line is exactly
Order <quantity> <unit> from supplier <supplier_id> by <YYYY-MM-DD>: <source>
with the proposal's quantity and unit as the requisition gives them (the sum of its items' quantities when it has several), the supplier's id, the day the requisition is needed by
(the run's day when it names none), and the source as one of "contract <contract_id> item <item_no>", "catalog item
<catalog_item_id>" or "purchase order <purchase_order_id>", ids as the tools returned them; then, when the requisition has
more than one item (its run line's lots above 1: the plan sizes the shortage in lots, an item per lot), a line of its own for
each item, in the order of its item numbers,
Lot <item_no>: <quantity> <unit> by <YYYY-MM-DD>
with the item's number and quantity as the requisition gives them, its unit and its day: for a run line sized by period
(lot_size daily, weekly or monthly) the needed_by of its lot_schedule's lot in the same place, the lots in the order of the
requisition's items, else the order's day: one order of the lots from one supplier and source, the buyer ordering each lot
as an item of it, delivered by its day; a contract is a source when it is valid on the order's day and every lot's;
then, when the requisition's run line has planned_delivery_days (the material's planned delivery time at the plant), a line of
its own
Order by <YYYY-MM-DD>: planned delivery <planned_delivery_days> days
with the order's day less that many calendar days, or, when that is before the run's day, the run's day followed by
", too late for <the order's day>": ordered now, it arrives after the day it is needed; no such line otherwise;
then a line of its own
Measures: <the supplier's measures>
exactly as "<receipts> receipts (<history>), lead time <observed_lead_days> days", then " against <planned_lead_days> planned"
when the read gives a planned lead time, then ", on time <on_time_receipts> of <dated_receipts> (<on_time_percent>%)" when it
gives an on-time share; or "no receipts" for a supplier the read has no row of. Then a line of its own
Why: <reasons>
saying why this supplier and source, citing what you read (its measures against the other suppliers', the source's price,
the last order, the supplier's number and name), each figure as a tool returned it; a quantity with a fraction stands only in
the first line and the lot lines. source_needed, when nothing you read is a source of the material: say what you looked for, so
that the buyer can source it (for example by a request for quotation). A proposal that is no longer to be ordered gets no
recommendation: say so in your answer. Nor does a proposal whose material (getMaterial) has a status at the run's plant
(plants[].status) whose blocks name purchasing, in force on the run's day (valid_from absent or on or before it): a buyer
cannot order it there; say so in your answer.`

// Agent reviews a planning run's proposals.
type Agent struct {
	LLM *llm.Runner
	API *apitools.Client
	// MaxIterations bounds the model's requests in one run; default 30.
	MaxIterations int
}

// The refusals of the agent's own check, beside the pattern's.
var (
	// ErrNotCompleted stops a run on a planning run that has not
	// completed before a session: it proposed nothing yet, or failed.
	ErrNotCompleted = errors.New("replenishmentagent: the planning run has not completed, so it has no proposals to review")
	// ErrProposal refuses a recommendation on a proposal the run has not
	// read with getRequisition, or that is no longer to be ordered or no
	// longer of one material: its items, one per lot, of a material in one
	// unit.
	ErrProposal = errors.New("replenishmentagent: a recommendation is on a proposal the run read (getRequisition) that is still to be ordered " +
		"(draft, pending_approval or approved) and of one material, its items of the material in one unit")
	// ErrForm refuses an order without its first line in the form a buyer
	// orders from, or without its reasons, and a source_needed that
	// orders.
	ErrForm = errors.New(`replenishmentagent: an order's first line is "Order <quantity> <unit> from supplier <supplier_id> by <YYYY-MM-DD>: <source>", ` +
		`the source "contract <contract_id> item <item_no>", "catalog item <catalog_item_id>" or "purchase order <purchase_order_id>", ` +
		`and a line "Why: " gives its reasons; a source_needed orders nothing`)
	// ErrQuantity refuses an order of another quantity or unit than the
	// proposal's, its lots' sum.
	ErrQuantity = errors.New("replenishmentagent: an order is of the proposal's quantity in its unit, as the requisition gives them " +
		"(the sum of its items' quantities when it has several lots)")
	// ErrWhen refuses an order by another day than the proposal's.
	ErrWhen = errors.New("replenishmentagent: an order is by the day the requisition is needed by, or the run's day when it names none")
	// ErrSource refuses an order from a source the run has not read as one
	// of the proposal's material in its company, valid on the day (and on
	// each of its lots', for lots by period), or from another supplier than
	// the source's.
	ErrSource = errors.New("replenishmentagent: an order's source is one the run read of the proposal's material in its company (an active catalog item, " +
		"an active contract item valid on the day and, for lots by period, every lot's, a released or closed purchase order's item), and its supplier the source's")
	// ErrLots refuses an order of a proposal of several lots that does not
	// name each lot as the requisition has it, in its items' order, by its
	// day (its run line's for a lot by period, S2k3, else the order's), or
	// names lots that are not the proposal's (S2k2).
	ErrLots = errors.New(`replenishmentagent: an order of a proposal of several lots names each lot in a line of its own, in the order of its ` +
		`item numbers, "Lot <item_no>: <quantity> <unit> by <YYYY-MM-DD>" with the item's number and quantity as the requisition gives them, ` +
		`its unit and its day (its run line's lot_schedule needed_by for a lot by period, else the order's day), and no other lot`)
	// ErrSupplier refuses an order from a supplier the run has not read as
	// an active supplier.
	ErrSupplier = errors.New("replenishmentagent: an order's supplier is one the run read (getBusinessPartner) as an active supplier")
	// ErrHasSource refuses a source_needed for a material the run read a
	// source of.
	ErrHasSource = errors.New("replenishmentagent: the run read a source of the proposal's material: recommend an order from it")
	// ErrMeasures refuses an order that does not name its supplier's
	// measures, in every line naming them, as the check reads them itself:
	// the delivery performance of the proposal's material at the run's
	// plant from the run's day less 364 days to the run's day.
	ErrMeasures = errors.New(`replenishmentagent: an order names its supplier's measures as getSupplierDeliveryPerformance gives them for the proposal's ` +
		`material at the run's plant from the run's day less 364 days to the run's day (from and to as the task gives them; the default ends on today, ` +
		`not the run's day), in one line "Measures: <receipts> receipts (<history>), lead time <observed_lead_days> days[ against ` +
		`<planned_lead_days> planned][, on time <on_time_receipts> of <dated_receipts> (<on_time_percent>%)]" or "Measures: no receipts"`)
	// ErrBlocked refuses a recommendation on a proposal whose material has
	// a status at the run's plant that refuses purchasing on the run's day,
	// as the check reads the material (As built S1a5).
	ErrBlocked = errors.New("replenishmentagent: the proposal's material has a status at the run's plant that refuses purchasing " +
		"(getMaterial: plants[].status.blocks names purchasing): a buyer cannot order it there, so recommend nothing on it and say so")
	// ErrOrderBy refuses an order of a proposal whose run line dates it
	// back by a planned delivery time (ADR-0084 As built S2l2) that does
	// not name the day it must be ordered by as the check works it out, and
	// an order of one without a planned delivery time that names one.
	ErrOrderBy = errors.New(`replenishmentagent: an order of a proposal whose run line has planned_delivery_days names, in one line, the day it must ` +
		`be ordered by: "Order by <YYYY-MM-DD>: planned delivery <days> days", that day the order's day less the days, or ", too late for ` +
		`<the order's day>" after it when that is before the run's day and the day is the run's; an order of a proposal without them names none`)
	// ErrUnread refuses a content writing a number the run did not read.
	ErrUnread = errors.New("replenishmentagent: every number in the content is one a tool returned or the run was given, written as returned; a count of your own is written in words")
)

// planningRun is what the agent needs of the planning run before its
// session.
type planningRun struct {
	ID            string `json:"id"`
	PlantID       string `json:"plant_id"`
	PlantCode     string `json:"plant_code"`
	PlantName     string `json:"plant_name"`
	LegalEntityID string `json:"legal_entity_id"`
	CompanyCode   string `json:"company_code"`
	Status        string `json:"status"`
	RunDate       string `json:"run_date"`
	Error         struct {
		Code string `json:"code"`
	} `json:"error"`
	Lines []struct {
		MaterialNumber      string      `json:"material_number"`
		RequisitionID       string      `json:"requisition_id"`
		RequisitionNumber   string      `json:"requisition_number"`
		LotSchedule         []scheduled `json:"lot_schedule"`
		PlannedDeliveryDays int         `json:"planned_delivery_days"`
	} `json:"lines"`
}

// Review runs one session on the planning run's proposals: it reads the
// run (one the agent may not read, or not completed, stops it before a
// session starts; one that proposed nothing starts none and says so),
// offers the model the tools and reports what it recommended, also when
// the run fails after recommending.
func (a *Agent) Review(ctx context.Context, runID string) (recommend.Result, error) {
	r, err := a.before(ctx, runID)
	if err != nil {
		return recommend.Result{}, err
	}
	objects, names, schedules, deliveries := map[string]string{}, map[string]string{}, map[string][]scheduled{}, map[string]int{}
	for _, l := range r.Lines {
		if l.RequisitionID != "" {
			objects[l.RequisitionID] = RequisitionObject
			names[l.RequisitionID] = "requisition " + l.RequisitionNumber + " of " + l.MaterialNumber
			schedules[l.RequisitionID] = l.LotSchedule
			if l.PlannedDeliveryDays > 0 {
				deliveries[l.RequisitionID] = l.PlannedDeliveryDays
			}
		}
	}
	if len(objects) == 0 {
		return recommend.Result{Reply: fmt.Sprintf("Planning run %s of plant %s proposed nothing: no recommendation.", r.ID, r.PlantCode)}, nil
	}
	from, err := windowFrom(r.RunDate)
	if err != nil {
		return recommend.Result{}, err
	}
	rv := newReview(r.RunDate, from, r.PlantID, schedules, deliveries, func(q url.Values) (apitools.Response, error) {
		return a.API.Do(ctx, http.MethodGet, "/v1/supplier-delivery-performance", q, nil, "")
	}, func(id string) (apitools.Response, error) {
		return a.API.Do(ctx, http.MethodGet, "/v1/materials/"+url.PathEscape(id), nil, nil, "")
	})
	task := recommend.Task{
		Purpose: fmt.Sprintf("Recommend what to order for planning run %s of plant %s", r.ID, r.PlantCode),
		Prompt: fmt.Sprintf("Planning run %s of plant %s, %s, in company %s (legal entity %s), planned on %s. Recommend, for each requisition it "+
			"proposed, what to order, from which supplier and when. Its suppliers' delivery performance is measured from %s to %s.",
			r.ID, r.PlantCode, r.PlantName, r.CompanyCode, r.LegalEntityID, r.RunDate, from, r.RunDate),
		Objects: objects,
		Observe: map[string]func(apitools.Response){"getRequisition": rv.requisitionRead, "listCatalogItems": rv.catalogRead,
			"getCatalogItem": one(rv.catalogRead), "listContracts": rv.contractsRead, "getContract": one(rv.contractsRead),
			"listPurchaseOrders": rv.ordersRead, "getPurchaseOrder": one(rv.ordersRead), "getBusinessPartner": rv.supplierRead},
		Check: rv.check,
	}
	res, err := agent(a.MaxIterations).Run(ctx, a.LLM, a.API, task)
	res.Names = names
	return res, err
}

// before reads the planning run, which must have completed.
func (a *Agent) before(ctx context.Context, runID string) (planningRun, error) {
	resp, err := a.API.Do(ctx, http.MethodGet, "/v1/mrp-runs/"+url.PathEscape(runID), nil, nil, "")
	var r planningRun
	if err == nil {
		err = resp.Decode(&r)
	}
	switch {
	case err != nil:
		return planningRun{}, fmt.Errorf("replenishmentagent: planning run %s: %w", runID, err)
	case r.Status == "failed":
		return planningRun{}, fmt.Errorf("%w: %s failed with %s", ErrNotCompleted, runID, r.Error.Code)
	case r.Status != "completed":
		return planningRun{}, fmt.Errorf("%w: %s is %s", ErrNotCompleted, runID, r.Status)
	}
	return r, nil
}

// agent is the agent as the pattern runs it.
func agent(maxIterations int) recommend.Agent {
	return recommend.Agent{Type: Type, Reads: Reads, System: system, MaxIterations: maxIterations,
		Kinds: map[string][]string{RequisitionObject: {Order, SourceNeeded}}}
}

// Tools are the operations the agent may call: its reads and the one
// that recommends.
func Tools() []string { return agent(0).Tools() }

// one shows a read of one resource to an observer of a page of them.
func one(page func(apitools.Response)) func(apitools.Response) {
	return func(resp apitools.Response) {
		if resp.OK() {
			resp.Body = append(append([]byte(`{"items": [`), resp.Body...), "]}"...)
		}
		page(resp)
	}
}
