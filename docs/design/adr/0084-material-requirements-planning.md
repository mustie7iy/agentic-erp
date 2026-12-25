# ADR-0084: Material requirements planning

**Status:** accepted (lane mrp, S2k, 2026-11-21; decided by default under
ADR-0053 d, ADR-0082 leaving planning to its own ADR, plan-supply-chain.md
"New contexts"; accepted once `go-reviewer` had no blocking finding). It
decides the planning context of `docs/design/plan-supply-chain.md` §S2k-S2n
and builds S2k. **The SAP behaviour named here is stated from memory** (no
primary source in the repository); it is listed for the SAP specialist.

## Context

The supply chain plan (§S2k) asks for "a planning run per plant [that]
computes net requirements (demand from open sales orders and a reorder
point against stock and open receipts) and proposes purchase
requisitions", accepted when "a rerun replaces its own open proposals and
never a person's requisition". S2l (a replenishment agent), S2m (demand
forecasting) and S2n (S&OP) build on its runs. ADR-0082 decided the
`materials` and `inventory` contexts and left planning to an ADR of its
own; ADR-0012 names "MRP and costing runs" among the work Temporal runs.

What the design already settles:

- A context reads another only through its published API, in a port the
  composition root wires (ADR-0001, `internal/layout`); a new arrow into
  an existing context needs an ADR.
- Plants are tenancy's org units (ADR-0082 §1); quantities exact decimals
  in the base unit with exact unit conversions (ADR-0082 §5).
- Sales orders name the plant they deliver from and confirm what is
  available there (S2j, ADR-0082 As built S2j); purchase order stock items
  name their plant and storage location (S1e); requisitions are drafts of
  their requester, submitted for approval by amount.
- Long-running work is an Operation carried out as a workflow, or in
  process without an engine, with idempotent steps acting as the
  requester (ADR-0012 and its As built).

## Decision

### 1. A leaf context `mrp`

Material requirements planning is the context `mrp` (schema `mrp`,
`internal/mrp`), a **leaf** that no context imports: it imports the
published types of `materials` and `tenancy` and the configuration's
company day (`config`), and reaches tenancy's plants, the ledger's
accounts, sales, inventory and procurement through ports the composition
root wires (`internal/app/mrp.go`). The name is `mrp`, not `planning`: the
tenant's cost and budget planning is controlling's (ADR-0050 §8) and its
agent is `planningagent`. No dependency direction between existing
contexts changes; the new reads below are additions to their published
APIs, which `app` adapts into mrp's own types.

### 2. What it reads and writes

- **Demand** (sales, `sales.Orders.PlantRequirements`, by day since
  period lot sizes: `PlantRequirementsDue`, As built): per material and
  unit, each standing item's ordered quantity less what is delivered of
  the plant's **confirmed** orders. Ordered, not confirmed: an item the
  availability check could confirm only in part (S2j) still demands the
  rest, which planning is to procure (SAP counts a sales order's open
  quantity as its requirement, from memory). Draft and cancelled orders,
  removed items and orders naming no plant demand nothing. Since the
  plant is required (ADR-0082 As built, S2j: the plant required,
  po:2026-11-21) an order confirmed with a stock item always names its
  plant (entered, or the company's only one), so an order naming none is
  one of services alone or one confirmed before that rule. Besides, the
  intercompany orders the plant supplies and has not issued
  (procurement, `Orders.IntercompanyDue`; As built, batch 91) and the
  stock transport orders within the company it supplies and has not
  issued (`Orders.TransportsDue`; As built, stock transport orders).
- **Stock** (inventory, `PlantStock`, S2j's read): what the plant's
  storage locations hold; stock in transit is not counted as stock, but
  as a receipt of the plant it goes to (below).
- **Prices** (inventory, `PlantPrices`, new): the material's valuation
  price at the plant, which a proposal is estimated at.
- **Receipts** (procurement, `Orders.OpenReceipts`, new; by the day each
  item is due since dated receipts, As built): the open
  quantity (ordered less received) of stock items at the plant of
  purchase orders not closed or cancelled, draft and pending orders
  included (SAP counts a purchase order item whatever its release, from
  memory); and the items of the requisitions earlier runs proposed that a
  person took over and that are not ordered, cancelled or rejected
  (`Orders.Requisitions`, new). A requisition a person raised names no
  plant (requisition items have none), so it is not counted. Besides,
  the stock transport orders within the company to the plant not yet
  received, open or in transit (`Orders.TransportsOnOrder`; As built,
  stock transport orders).
- **Requisitions** are written through procurement's published API:
  `ProposeRequisition` creates a draft as `createRequisition` does (its
  checks, number, audit) for the run's requester; `WithdrawProposal`
  cancels one under its row lock only while it is a draft at the version
  the run created it in, audited and published as a cancellation is.
  Procurement keeps no mark of a proposal; mrp records them
  (`mrp.proposal`).

### 3. The planning run

A run of one plant (`POST /v1/mrp-runs`, 202 with its Operation, kind
`mrp.run`) is queued with the Operation, one per plant at a time, and
carried out by the workflow `MrpRun` (ADR-0012), or by the in-process
`Planner` without an engine, as the person who started it, refused once
they are no longer active (PO 2026-11-03). Its one step, `PlanRun`, is
**one transaction**, so a run proposes and cancels everything or nothing:

1. the run under its row lock; a run no longer queued is left alone
   (idempotent); one whose Operation was cancelled fails with 409
   `mrp.run_cancelled`;
2. the company's day (`config.DocumentDay`) and the plant's plans by
   reorder point under a share lock, of materials still active, kept in
   stock and extended to the plant, by material;
3. **settling the plant's earlier proposals**, in requisition order (the
   order their row locks are taken in): an open one still a draft at its
   proposed version is withdrawn (cancelled) and marked `replaced` by this
   run; one a person changed or submitted since is `taken_over`, theirs
   from then on and never touched again; a taken-over one still to be
   ordered (draft, pending approval, approved, in sourcing) counts its
   items as receipts; one ordered, cancelled or rejected is `closed`;
4. per material, in its base unit: available = stock + receipts −
   demand; below the reorder point, the **shortage** is what brings it
   back there (or, when more, the demand the stock and the receipts due
   by its day do not cover: As built, dated receipts), rounded up to six decimals (`money.CeilQuantity`), sized by
   the plan's lot sizing procedure (As built S2k2), and is
   proposed as a draft requisition of the material in its base unit, in
   the company's currency at its valuation price at the plant (zero when
   it is not valued there; such a proposal, submitted unchanged, routes
   as an amount of zero, the lowest approval tier: for the product
   owner), naming the plan's account and needed by the run's day; one
   requisition per material (SAP's MRP creates one
   purchase requisition per material and date, from memory);
5. the lines, the proposals and the run `completed` with its counts; the
   Operation succeeded; audited (`mrp.run.complete`).

A business problem (a number range exhausted, an account no longer
postable, a quantity in a unit the material no longer has, 409
`mrp.unit_not_convertible`) fails the run and its Operation through
`FailRun`, nothing proposed or cancelled; a failure of the machinery
outlasting its five tries fails it as `platform.internal`. The failure is
recorded until it is (ADR-0012 As built), so the plant is always freed.

**Locks.** The run row (FOR UPDATE), the plans (FOR SHARE), the earlier
proposals (FOR UPDATE, by requisition id), each requisition withdrawn
(FOR UPDATE, by requisition id), then what `createRequisition` takes (the
number range). A person changing a requisition locks that requisition
alone, a planner changing a plan that plan alone; neither then waits for
a run, so there is no cycle. A change of a proposal racing a run either
commits first, moving its version, and the run, which finds it so under
the withdrawal's lock, reads it again as the person left it (changed:
taken over and counted as it is now; cancelled: closed), or waits for the
run and finds the proposal cancelled (412 on its stale version).

### 4. Planning data

`mrp.material_plan` holds a material's planning data at a plant (SAP
MARC's MRP view; plan-supply-chain.md's "plant-specific MRP data (MARC
fields beyond the assignment, S2k)"), in the planning context rather than
on materials' governed plant data: it changes with the planner's work,
not through a master data approval, and keeps `materials` free of
planning. It holds the MRP type, `reorder_point` (SAP VB: reorder point
planning) or `no_planning` (ND), the reorder point in the base unit and
the account its proposals name (procurement requires an account on every
requisition item; a stock item's receipt posts its valuation class's
accounts, ADR-0082 As built S1e). Created once per material and plant
(`POST /v1/material-plans`), changed at its version (`PATCH`), audited.

### 5. Permissions and agents

`mrp.plan.read` (plans and runs), `mrp.plan.write` (plans) and
`mrp.run.start`. Every write is human-only (`x-agent: false`): S2l's
replenishment agent will recommend from the runs' proposals, never start
runs or change plans.

### 6. SAP behaviour followed, and where it is not

Followed (from memory): planning per plant; MRP types VB (reorder point)
and ND; net requirements of stock plus fixed receipts (purchase orders,
purchase requisitions, stock transport orders) against sales
requirements and the release orders of stock transport orders (As built,
stock transport orders); a rerun deleting its
own planned proposals that nobody firmed and keeping the firmed ones; one
purchase requisition per material proposed at its valuation price.

Not followed (Later, plan §S2l "Later"): lot sizing procedures (the
shortage is ordered exactly; lot for lot, fixed and replenish to maximum
built since, As built S2k2), safety stock, MRP areas, planned orders for
production, scheduling with lead times and calendars (a proposal is
needed by the run's day), the planning time fence and firming by date,
net change planning (every run plans every material of the plant), a run over
several plants, exception messages, and source determination (a
proposal names no supplier). A requisition a person raised is not counted
as a receipt, having no plant.

## Consequences

- A tenant plans a material by creating its planning data; nothing is
  planned by default.
- Each run cancels and recreates its open proposals, so their numbers
  move from run to run; a buyer who wants a proposal to stay changes or
  submits it.
- `sales`, `inventory` and `procurement` each gain a read (and
  procurement two writes) in their published APIs; no context imports
  `mrp`.

## Alternatives

- **MRP data on `materials.plant_data`**: rejected for now: every change
  of a reorder point would be a governed material change with an
  approval, and materials would carry planning fields its readers do not
  need.
- **A mark on the requisition** (`procurement.requisition.source`):
  rejected: procurement would know of planning; the proposal table keeps
  the direction one way and lets a person's change make a proposal
  theirs by its version alone.
- **Deleting replaced proposals**: rejected: nothing is deleted (04-api-design, Methods); a
  cancellation is audited and published.
- **Chunked runs (a step per material)**: rejected for S2k: a pilot
  plant plans few materials, and one transaction makes the replacement
  all or nothing; chunking is for when a plant's run outgrows a
  transaction.

## As built

### S2k (2026-11-21)

- Migration 000436 (03 §3.37; schema tests `db/mrp_test.go`, the
  triggers also as the owner).
- API: `createMaterialPlan`, `listMaterialPlans`, `getMaterialPlan`,
  `updateMaterialPlan`, `startMrpRun`, `listMrpRuns`, `getMrpRun`.
  Problems `mrp.plant_invalid`, `mrp.material_invalid`,
  `mrp.invalid_mrp_type`, `mrp.invalid_quantity`,
  `mrp.account_not_postable`, `mrp.material_plan_exists`,
  `mrp.nothing_to_change`, `mrp.run_in_progress`, `mrp.run_cancelled`,
  `mrp.unit_not_convertible`; `MrpRunError` lists the codes a run
  fails with, which are not the request's.
- Workflow `MrpRun` (`{tenant}-mrp_run-{run}`) with the activities
  `PlanMrpRun` and `FailMrpRun`; the in-process `Planner`. Its first
  version's histories (a run planned, and one whose plan fails with a
  problem and goes to `FailMrpRun`) are recorded in
  `internal/workflows/testdata/mrp_run_v1.json` and
  `mrp_run_problem_v1.json`, which `TestMrpRunReplay` replays (batch 87's
  integration).
- No event: the run publishes none until a consumer asks
  (plan-supply-chain.md, "What every slice reuses"); the requisitions'
  cancellations are procurement's `RequisitionCancelled`.
- Walkthrough step 152, `step_mrp`.
- **Batches and serial numbers** (batch 87's integration, decided by
  default): a material managed in batches (S2f) or by serial number
  (S2g) is planned as any stock material; its proposed requisition waits,
  as a person's would, until a purchase order's goods receipt carries
  batches and serial numbers (`procurement.invalid_stock_item` refuses
  such a stock item for now).

### S2l (2026-11-21)

- The replenishment agent (ADR-0072 As built S2l, `erp agent replenish
  -run ID`) reviews a completed run's proposals through the API, as §5
  foresaw: it reads `getMrpRun` and each proposal, never starts a run or
  changes a plan or a requisition. It finds a proposal's supplier in the
  sources the tenant's data has (catalog items of the material, contracts
  with an item of it, purchase orders with an item of it); proposals
  still name no supplier (§6: source determination Later), and a buyer
  who names one on the requisition takes the proposal over.
- `listPurchaseOrders` and `listContracts` take an optional
  `material_id` (procurement's API, additive): the orders and contracts
  with an item of the material that no change removed. No index is
  added: the filter tests each order or contract of the page's scan by
  its items' key, so a selective material reads the company's orders
  page by page; an index of items by material waits for a budget that
  needs it (no budget test covers these lists).

### S2n (2026-11-22)

S&OP plan versions live in this context (decided by default, ADR-0082
As built S2n, which records why not controlling's planning versions):

- Migration 000447 (03 §3.37; schema tests `db/sop_test.go`, the
  triggers also as the owner): `mrp.sop_plan` and `mrp.sop_plan_line`;
  permissions `mrp.sop.read` and `mrp.sop.write`.
- API: `createSopPlan`, `listSopPlans`, `getSopPlan`, `updateSopPlan`
  (the consensus by line key, JSON Merge Patch over a map, so a key not
  named stays), `fixSopPlan`; every write human-only (`x-agent: false`),
  in the demand forecasting and replenishment agents' never lists.
  Problems `mrp.company_invalid`, `mrp.invalid_horizon`,
  `mrp.sop_plan_empty`, `mrp.sop_plan_concurrent` (two reviews of a
  company numbered at once, `sop_plan_number_once`; retry),
  `mrp.sop_line_unknown`, `mrp.sop_plan_fixed`, with
  `mrp.invalid_quantity`, `mrp.nothing_to_change` and
  `mrp.unit_not_convertible` of S2k.
- **Reads** (additions to published APIs, §2's direction): inventory's
  `PlantIssues` (a plant's goods issues 201, 601, 643 less 202, 602 of
  days, not in transit), sales' `PlantRequirementsDue` (§2's demand by
  the day each order is due), procurement's `TransportReceipts` (stock
  transport orders within the company in transit to the plant) and
  `IntercompanyDue` (the intercompany orders the plant supplies and has
  not issued, by the day each item is due). The review reads the plant's stock,
  purchase orders' receipts and the run's proposals as a run does, and
  counts a proposal open or taken over while its requisition is still to
  be ordered (`counted`); the run's unit check (`inBase`) is shared.
- **Database rules**: a fixed version and its lines change no more and a
  fixed version gains no line (`sop_plan_fixed`, `sop_plan_line_fixed`,
  on insert, update and delete); only a line's consensus changes.
- **Locks.** A review reads everything as it is and locks nothing: it is
  a snapshot of the company's day, and the next review counts what moved
  since. Setting the consensus and fixing take the version's row lock
  (FOR UPDATE) and then update its lines; nothing else writes them, so
  there is no second order to deadlock with.
- No event (the plan's "What every slice reuses": none until a consumer
  asks); audited `mrp.sop_plan.create`, `.consensus` (each line's key
  and consensus before and after) and `.fix`.
- Walkthrough step 159, `step_sop_review`.

### Intercompany demand (batch 91, 2026-11-22; review:batch90)

A run counted only the plant's confirmed sales orders as demand, so a
plant that supplies another company's plant (S2i) proposed too little.
Decided by default:

- A run's demand at the plant is also what the intercompany orders it
  supplies (purchase orders of the receiving company naming the plant
  as `supplying_plant_id`) order and it has not issued, through
  procurement's `Orders.IntercompanyDue`, the read S2n's review uses (no
  new query; its days are not needed, as a sales order's due day is
  not). The line's `demand` holds both; the contract says so
  (`startMrpRun`, `MrpRunLine.demand`).
- Draft and pending orders count, as they count at the receiving plant
  (§2's receipts: a purchase order item whatever its release), so one
  order is counted once on each side: a receipt of the receiving plant,
  a demand of the supplying one. Once issued (643) the stock has left
  the supplying plant and the order demands nothing more there; the
  receiving plant counts it until received. Closed and cancelled orders
  and removed items demand nothing.
- No double counting with S2h: a stock transport order within the
  company is counted by a run on neither side (§6, not followed: stock
  transport orders as receipts; the issuing plant's requirement of such
  an order waits with them), and an intercompany order is a purchase
  order, never a stock transport order, so no order is in both reads
  (`TestPlanningRunIntercompany`). SAP's MRP counts a stock transport
  order's requirement at the supplying plant (its release order), from
  memory, for the SAP specialist.
  Superseded for stock transport orders within the company by the next
  section.

### Stock transport orders (batch 92, 2026-11-23; review:batch91)

A run counted a stock transport order within the company (S2h) on
neither side (§6, not followed), so a plant that supplies another plant
of its company proposed too little for what it must issue, and the
receiving plant proposed again what the order brings. Decided by
default (SAP's MRP, from memory, for the SAP specialist: a stock
transport order is a release order requirement at the supplying plant
and a receipt at the receiving plant until its goods receipt):

- **Demand at the supplying plant**: what the orders it supplies order
  while open (not issued), through procurement's `Orders.TransportsDue`.
  Once issued (351) the stock has left the plant, so the order demands
  nothing more there.
- **Receipts at the receiving plant**: what the orders to it bring
  until received, open or in transit, through `Orders.TransportsOnOrder`;
  stock in transit is no plant's stock (§2), so it is counted once, as
  the receipt. Received, the stock is the receiving plant's.
- Both reads are siblings of `TransportReceipts` (S2n), one query by the
  plant's side and the orders' statuses; S2n's review keeps counting the
  stock in transit alone, since a company's review sums its plants, where
  an open order's demand and receipt cancel out.
- **No double counting**: an order is a demand of one plant and a
  receipt of another, never of one plant twice (the order's plants
  differ, `stock_transport_order_plants`); an intercompany order is a
  purchase order (§2's receipts and `IntercompanyDue`), never a stock
  transport order, so no order is in both pairs of reads. Sales orders,
  intercompany orders and stock transport orders counted together in one
  run of each plant: `TestPlanningRunTransports`.
- No contract shape changes: the run's line's `demand` and `receipts`
  hold them, and their descriptions say so (`startMrpRun`,
  `MrpRunLine`). No migration.
- Walkthrough: `step_mrp` (step 152) plans the G20 gasket at Toronto
  and Montreal; an open order of 80 from Toronto to Montreal is Toronto's
  demand and Montreal's receipt, so neither run proposes.
- **A cancelled order counts on neither side** (batch 93; review:batch92):
  an order cancelled before its goods issue (ADR-0082 As built S2h,
  cancellation) is in none of the reads' statuses, so a run stops
  counting it once cancelled, and an S&OP review never counts it
  (`TestPlanningRunTransports`, `TestSopSupply`,
  `TestStockTransportCancel` through the API). `step_mrp` cancels an
  order of 30 entered by mistake before the runs. The gasket has
  a group of its own (`SEALS`), so step 159's S&OP figures of the hinge's
  group stay as they were.

### S2k2 lot sizing (batch 95, 2026-11-24; the first item of "later: MRP variants")

A run proposed every shortage exactly (§6, not followed). Decided by
default (SAP's lot sizing procedures, MARC-DISLS EX, FX and HB with
BSTFE, MABST, BSTMI, BSTMA and BSTRF, **from memory**, for the SAP
specialist):

- **Planning data** (migration 000486): `lot_size` `lot_for_lot` (EX,
  the default, what every run did before), `fixed` (FX, `fixed_lot_size`)
  or `replenish_to_maximum` (HB, `maximum_stock_level`, not below the
  reorder point); `minimum_lot_size`, `maximum_lot_size` and
  `rounding_value` with the other two. All in the base unit, exact
  decimals of a quantity's scale, more than zero.
  Its down migration refuses, rather than drops, a plan sized otherwise
  than lot for lot (or bounded or rounded) and a run line that proposed
  other than its shortage in one lot (06 §6.4; batch 95S integration,
  `TestMRPLotSizingDownRefused`).
- **Sizing** (`internal/mrp/lotsize.go`), when there is a shortage: a
  fixed lot proposes as many lots of its size as cover the shortage;
  lot for lot sizes the shortage and replenishing to the maximum sizes
  what brings the available quantity (stock plus receipts less demand) up
  to the level, then both raise it to the minimum, round it up to a
  multiple of the rounding value and split it into lots of the maximum
  and a last lot of the rest, raised to the minimum. The reorder point
  still decides whether there is a shortage.
- **A fixed lot is not bounded or rounded**: its size is the order
  quantity, so minimum, maximum and rounding are refused with it (422
  `mrp.invalid_lot_size`) rather than kept and ignored, as SAP ignores
  them (from memory). The minimum and maximum are multiples of the
  rounding value, so a rounded lot never leaves the bounds and the split
  keeps every lot a multiple of it; SAP does not require it (from
  memory), and a planner who needs both sets them so.
- **A lot is an item of the material's one requisition**: §3's one
  requisition per material and run stays, its items one per lot, which a
  buyer orders as purchase order items (SAP creates a proposal per lot,
  from memory: not followed, so a run line keeps one requisition and the
  proposals' settling is unchanged). The run line names the procedure,
  `proposed` (what the lots add up to) and `lots`.
- **At most 100 lots** (`MaxLots`) of a material in a run: a fixed or
  maximum lot size so small that the shortage needs more fails the run
  with 409 `mrp.too_many_lots`, naming the material, as any business
  problem of §3 does, rather than raise a requisition of thousands of
  items.
- **Rolling upgrade** (expand only): a plan written by a server before
  is lot for lot (the column's default); a run line it wrote names no
  `proposed` or `lots`, read as its shortage in one lot.
- **The replenishment agent** read a proposal of one item (ADR-0072 As
  built S2l), so it refused to recommend on a proposal of several lots
  and left it to the buyer; since S2k2a (ADR-0072 As built S2k2a) it
  recommends one order of the lots, each named by its item. On batch
  98S's merged tree the run's stock reads the 122 and 653 as every
  movement (stock on hand): neither changes step 152's washer, which no
  return moves (ADR-0072 As built S2k2a).
- API (additive): `MaterialPlan`, `MaterialPlanCreate` and
  `MaterialPlanUpdate` (merge patch; `null` removes a quantity) gain the
  six fields, `MrpRunLine` `lot_size`, `proposed` and `lots`; problems
  `mrp.invalid_lot_size` and `mrp.too_many_lots` (`MrpRunError`). The
  plan's audit records hold the lot sizing before and after.
- Tests: `TestLots` by hand per procedure (rounding to a fraction of the
  base unit included), `TestLotSizingChecks`, `TestTooManyLots`,
  `TestPlanningRunLotSizing` through the API, schema
  `TestMRPLotSizing`. Walkthrough `step_mrp` (step 152) plans a washer at
  Montreal in fixed lots of 40.
- Left in the tracker's "later: MRP variants": period lot sizes (daily,
  weekly, monthly), optimising procedures (part period, least unit cost,
  Groff), scrap and firming in a planning time fence, beside the leaf's
  safety stock, MRP areas, planned orders and calendars.

### Period lot sizes (batch 99, 2026-11-27; an item of "later: MRP variants")

A run sized a material's whole shortage at once, needed by the run's
day (S2k2), so a plant whose demand falls over weeks ordered it all for
today. Decided by default (SAP's period lot sizes TB, WB and MB on
MARC-DISLS, their bounds BSTMI, BSTMA and BSTRF, and the availability
date of a period's receipt, **from memory**, for the SAP specialist):

- **Planning data** (migration 000506): `lot_size` `daily`, `weekly` or
  `monthly`, with the minimum and maximum lot sizes and the rounding
  value lot for lot takes and, as for it, no fixed lot size or maximum
  stock level (422 `mrp.invalid_lot_size`; `material_plan_lot_size_fields`
  unchanged). Contract additive: the three values appended to the open
  enumerations of `MaterialPlan*.lot_size` and `MrpRunLine.lot_size`.
- **Sizing** (`internal/mrp/period.go`): the run projects what the plant
  has (stock and receipts) down by each demand on the day it is due; the
  period's needs are what the projection falls below the reorder point
  by, one lot per period, raised to the minimum, rounded up to the
  rounding value and split by the maximum as lot for lot (`bounded`,
  shared), what it brings counted towards the later periods. The reorder
  point stays the threshold: it is the only planning type there is
  (reorder point planning), so it plays the part SAP's safety stock plays
  in deterministic planning (from memory: whether SAP's VB combines with
  a period lot size this way is for the specialist). The line's shortage
  is the reorder point's as before, so `proposed` is the shortage or more
  (`run_line_lots` holds) and a material that does not fall below its
  reorder point proposes nothing.
- **Periods** are calendar periods of the company's days: a day, an ISO
  8601 week from Monday to Sunday, or a calendar month, of dates as every
  date is held (the run's day is the company's, `config.DocumentDay`, in
  its time zone; demand days are dates). No factory calendar: a period
  is not moved to working days (Later).
- **A lot is needed by its period's first requirement date**, the first
  day in it the projection falls below the reorder point, not the
  period's start: a week's or month's start may lie before the run's day
  or well before the demand, and SAP's default for period lot sizes
  schedules the receipt at the first requirement date of the period
  (from memory; its customising also offers the period's start or end,
  Later). Demand overdue is due on the run's day, as is the first lot of
  a plant already below its reorder point before any demand.
- **Demand by day**: the run now reads sales' `PlantRequirementsDue`
  (the requested delivery date, else the order's date), the query S2n's
  review reads, instead of `PlantRequirements`, which was the same query
  without the day and is removed (a run reading both could count two
  different moments in one transaction); intercompany orders by their
  items' delivery dates, else the order's date (`IntercompanyDue`, whose
  days the run now uses); stock transport orders it supplies on the
  run's day, since `TransportsDue` carries no date (their delivery date
  in the read is Later). Lot for lot, fixed and replenish to maximum add
  the days up as before. Receipts carry no date in their reads, so they
  count from the run's day, as the reorder point counts them (receipts by
  their delivery dates, Later; purchase orders' and taken-over
  proposals' since batch 101, As built, dated receipts).
- **The requisition**: still one per material and run, an item per lot
  (§3, As built S2k2); it is needed by the first lot's day, and the run
  keeps each lot with its day (`mrp.run_line_lot`, insert-only, only of
  a period-sized line, numbered within its lots: `run_line_lot_of_period_line`),
  since a requisition's items carry no date of their own. `MrpRunLine`
  gains `lot_schedule` (each lot's quantity and `needed_by`, in item
  order), absent for the other procedures, whose lots are all needed by
  the run's day.
- **At most 100 lots** over the periods (`MaxLots`), 409
  `mrp.too_many_lots` naming the material and its procedure, as for a
  small fixed or maximum lot size.
- **Locks and writes**: nothing new is locked; the lots are inserted
  after their lines in the run's one transaction (their foreign key to
  the line it just wrote), and read with the lines (`withSchedules`).
- **The replenishment agent** (not changed by the lane; batch 98S's
  repllots teaches it proposals of several lots) sees a period-lot
  proposal as a requisition of several items needed by the first lot's
  day, and the run line's `lot_size` (`daily`, `weekly`, `monthly`),
  `lots` and `lot_schedule` with each lot's own day. Batch 99S's
  integration makes its check read each lot's day from `lot_schedule`,
  not from the requisition's one need date, and hold a contract source to
  every lot's day (ADR-0072 As built "S2k3 in the agent").
- **Rolling upgrade** (expand only): the checks are widened and a table
  added, which a server before never writes; its worker sizes a period
  plan it meets lot for lot (a line naming the period procedure, with no
  `lot_schedule`, needed by the run's day) and refuses a change of such a
  plan (422) until the upgrade ends, when the next run plans by period. The down refuses
  while a plan or line is sized by period or a lot is kept
  (`TestMRPPeriodLotsDownRefused`), and otherwise drops what the up added
  (`TestDownsRevert`).
- Tests: `TestPeriodLots` by hand per procedure (ISO weeks across a year
  end, the surplus of rounding counted next period, overdue demand),
  `TestPeriodTooManyLots`, `TestPeriodStart`, `TestLotSizingChecks`,
  `TestPlanningRunPeriodLots` through the API, schema `TestMRPPeriodLots`
  and `TestMRPPeriodLotsAsOwner`. Walkthrough `step_mrp` (step 152): an
  N10 nut planned at Montreal in weekly lots with orders due in two weeks
  gets two lots, each needed by its order's day.
- Left in the tracker's "later: MRP variants": optimising procedures
  (part period, least unit cost, Groff), the period's start or end as a
  lot's date, a factory calendar for periods and dates, receipts and
  stock transport orders by their delivery dates, scrap, firming in a
  planning time fence, beside safety stock, MRP areas and planned orders.
- **One state per read** (batch 103S, a fix; review:batch103): a run's
  lots were read in a statement after its lines; at READ COMMITTED a run
  its worker completed between the two gave lots of lines the read did
  not hold, and the read failed (index out of range: a 500 seen once in
  the replenishment suite's weekly lots case). Each line's lots are now
  read in the line's own statement (`withDetails`), and `getMrpRun`,
  `listMrpRuns`, `getSopPlan` and `listSopPlans` are `x-snapshot`
  (ADR-0051 §6: REPEATABLE READ, as the consolidation runs' reads), so a
  run's status, lines, lots and replacements, and a version's status and
  lines, are of one database state. `TestRunReadOneState` commits the run
  between the read's statements at both levels; `TestSnapshotOperations`
  names the four reads.

### Dated receipts (batch 101, 2026-11-28; an item of "later: MRP variants")

A run counted every open receipt as available from its day, whatever
its delivery date (period lot sizes, above: "receipts carry no date"),
so a requirement due before an order arrived counted that order and the
plant proposed nothing for it. Decided by default (SAP's MD04 dated
receipts, its exception messages to bring a receipt forward or postpone
it, and its reorder point planning counting fixed receipts against the
reorder point, **from memory**, for the SAP specialist):

- **The receipts' days**: procurement's `Orders.OpenReceipts` now gives
  each purchase order item's open quantity by the day it is due, its
  delivery date, else its order's date (as `IntercompanyDue` dates the
  other side), by material, unit and day; `Orders.Requisitions` gives a
  requisition's `needed_by`, so a proposal a person took over is due on
  the day it is needed by (the run's day when it has none). A stock
  transport order carries no delivery date (its order date alone), so
  its receipt, and its demand at the supplying plant, still count on the
  run's day (Later). Overdue receipts count on the run's day.
- **Covering a requirement** (`internal/mrp/dated.go`): the run projects
  the stock through the receipts and the demand on their days, a day's
  receipts before its demand (a receipt due on a requirement's day covers
  it); what the projection falls below zero by at its lowest is the
  demand the stock and the receipts due in time do not cover.
- **The reorder point keeps its meaning**: it is compared, as before,
  with the stock and every open receipt less the demand, whenever the
  receipts are due. Reorder point planning counts what is on order
  against the reorder point (the replenishment it waits for), so a plant
  below its reorder point waiting for an order due next month does not
  order again every run. The shortage is the greater of the two: what
  brings that back to the reorder point, and the uncovered demand
  (`shortage`). Without a receipt due after a requirement the two give
  what every run gave before. The alternative, the reorder point as the
  floor of the dated projection (a safety stock held physically every
  day), would propose again on every run while an order is on its way,
  until it arrives: for the product owner, reversible in `projection.need`.
- **Sizing**: lot for lot and fixed lots size the shortage; replenishing
  to the maximum proposes up to the level or, when more, the shortage
  (an uncovered demand with late receipts above the level); their lots
  are still needed by the run's day. A period procedure sizes over both
  projections at once (`projection.need`): a period's lot is the most
  either lacks in it, needed by the first day it lacks anything, and
  what it brings counts in both towards the later periods.
- **A receipt due late is left on order and reported**: the run proposes
  for the earlier need, and the line's `receipts_late` (migration 000511,
  `MrpRunLine.receipts_late`) is what of its receipts is due after the
  first day the demand is not covered, which a buyer could bring forward
  to it; absent when none is. Nothing else is proposed for it: no
  rescheduling proposal (built since as V462, below), no change to the
  order. Since the run
  replaces its own open proposals every time, a buyer who brings the
  order forward sees the next run propose less or nothing.
- **The S&OP review** (S2n) reads the same receipts and still counts its
  purchase orders in its first month, whatever their days.
- **The replenishment agent's suite** (`evals/replenishment` version 4):
  every case's purchase orders are received in full before its run, so
  no case has an open receipt and each plans what it says; the version
  stays 4. The agent reads the line's new field as any other, unchanged.
- **Locks and writes**: nothing new is locked; the reads lock nothing, as
  before. `run_line_receipts_late` holds a reported quantity above zero,
  not above the line's receipts and only with a shortage (`TestMRPReceiptsLate`).
- **Rolling upgrade** (expand only): a nullable column the release
  before neither writes nor reads; its worker counts every receipt from
  the run's day as it always did. The down refuses while a line reports
  receipts due late (`TestMRPReceiptsLateDownRefused`) and otherwise
  drops the column (`TestDownsRevert`).
- Tests: `TestTimeline`, `TestCover`, `TestShortage` and `TestPeriodLots`
  by hand (receipts before, on and after a requirement's day, within a
  week, overdue, the reorder point counting a later receipt),
  `TestLots` (to the maximum with a late receipt), `TestPlanningRunDatedReceipts`
  through the API (an order due late, a taken-over proposal needed late,
  an order due in time). Walkthrough `step_mrp` (step 152): a draft order
  of 50 N10 nuts due after both weekly requirements covers neither, the
  two lots are proposed again and the 50 reported due late.
- **Beside the other lanes** (batch 101S integration, on the merged
  tree): a sales order partly goods-issued (S2b5) demands on its day only
  what is still open, and a receipt due before that day covers it, one
  due after it does not (`TestPlanningRunAfterPartialGoodsIssue`: 190
  open of 250 against 140 in stock; 100 due a week before cover the 50
  short, due a week after they are reported due late). A return to the
  supplier (122) leaves the item's quantity to be received again, as
  S1e2 decided (`TestPlanningRunAfterReturns`); it is due on the item's
  delivery date, so a reopened quantity whose date has passed counts on
  the run's day. Period lots meet dated receipts in `TestPeriodLots`
  ("a receipt within the week, its earlier demand uncovered": one lot of
  what the receipt does not cover, not a second). A stock transport
  order counts on the run's day on both sides, the receiving plant's
  receipt and the supplying plant's demand (`TestPlanningRunTransports`),
  so the two agree until it carries a date.
- Left in the tracker's "later: MRP variants": a stock transport order's
  delivery date, rescheduling proposals, reorder point planning and the
  S&OP review with receipts by their dates, beside the items left before.

### A period lot's date (batch 104, 2026-11-29; an item of "later: MRP variants")

A period lot was needed by its period's first requirement date (period
lot sizes, above), so a plant whose supplier delivers at the start of
each week could not ask for the week's need on its Monday. Decided by
default (SAP's scheduling of a period lot size in the lot-sizing
procedure's customising, T439A, the receipt at the period's start, its
end or the first requirement date, **from memory**, for the SAP
specialist):

- **Where the setting lives**: on the material's planning data
  (`mrp.material_plan.period_lot_date`, migration 000521), beside the
  lot sizing procedure and its quantities, which are kept there rather
  than in a table of procedures (there is no customising table of lot
  sizing procedures here; the procedure is a fixed list). Values
  `first_requirement`, the default, so every plan dates its lots as
  before, and `period_start`; an open enumeration in the contract.
  Governed as the other planning fields: `createMaterialPlan`,
  `updateMaterialPlan` at the plan's version (If-Match), audited before
  and after (`period_lot_date` in every plan's audit record from now
  on), human-only (both operations are on the replenishment agent's
  never list already).
- **With a period procedure alone**: `period_start` with `lot_for_lot`,
  `fixed` or `replenish_to_maximum` is refused (422
  `mrp.invalid_lot_size` naming `period_lot_date`), their lots being
  needed by the run's day; a change to such a procedure sends
  `first_requirement` in the same patch, as a change of procedure
  removes the quantities it does not take
  (`material_plan_period_lot_date_fields`). With `daily` the period's
  first day is the requirement's day, so both values date alike.
- **The period's first day, not before the run's day**: the day itself,
  the Monday of its ISO week or the first of its month (`periodStart`,
  as the periods are cut), and the run's day for the period the run
  falls in once its first day has passed: no lot is needed in the past,
  as overdue demand is needed on the run's day.
- **Only the day moves**: the period's quantity is the one the first
  requirement date gives (`period`), and the receipts due in the period
  cover its demand as before; a lot dated earlier than its first need
  changes no quantity in this run or the next (the run replaces its own
  proposals). The requisition is needed by the first lot's day.
- **The run line** names the day its period lots were dated by
  (`mrp.run_line.period_lot_date`, `MrpRunLine.period_lot_date`), so a
  run read later says why its lots fall on Mondays though the plan may
  have changed since; null on the other procedures' lines and on lines
  before 000521 (`run_line_period_lot_date_fields`).
- **The replenishment agent** reads each lot's day from the line's
  `lot_schedule` (ADR-0072 As built "S2k3 in the agent"), so its check
  follows the setting with no change (`TestReviewPeriodLots`, a line
  dated at the period's start); its suite is not changed.
- **Not offered**: the period's last day, which falls after the demand
  it covers and without a lead time offset or factory calendar would
  leave the period's first requirements uncovered (Later), and a factory
  calendar.
- **Locks and writes**: nothing new is locked; the plan's column is
  written by the existing insert and update under the plan's row lock,
  the line's by the run's one insert.
- **Rolling upgrade** (expand only): a column with a default and a
  nullable one, which the release before neither writes nor reads; its
  worker dates every period lot by the first requirement date, and a
  change of a plan dated at the period's start to a procedure not by
  period fails on the check there until the upgrade ends. The down
  refuses while a plan or line is dated at the period's start
  (`TestMRPPeriodLotDateDownRefused`) and otherwise drops what the up
  added (`TestDownsRevert`).
- Tests: `TestPeriodLotsAtPeriodStart` by hand (weeks, the run's own
  week, a plant below its reorder point, rounding, a year end, a receipt
  within the week, days, months), `TestLotSizingChecks`,
  `TestLotSizingSame`, `TestPlanningRunPeriodLotsAtStart` through the
  API, schema `TestMRPPeriodLotDate`, `TestMRPPeriodLotDateDefault`.
  Walkthrough `step_mrp` (step 152): the N10 nut's weekly lots dated at
  their weeks' start, needed by the Mondays of the orders' weeks.
- Left in the tracker's "later: MRP variants": the period's end as a
  lot's date and a factory calendar, beside the items left before.
- Integration (batch 104S): migration 000521. The run's read gives a
  line's `period_lot_date` in the statement that reads the line and its
  lots (batch 103S's one-statement read, `withDetails`), so the line, its
  day and its lots are of one state (`TestRunReadOneState`). Where the
  company confirms later (S2j3), the later schedule line's quantity is a
  lot of its own week, needed by that week's Monday, never before the
  run's day, and a receipt due before the line's day covers it either way;
  a material a plant status refuses for planning (S1a5) is left out, its
  lots with it (`TestPlanningRunLaterLineAtPeriodStart`). An order item
  delivered completely within its under-delivery tolerance (S1e3) is no
  open receipt, and the period lot's quantity is the same whatever its
  day (`TestPlanningRunUnderDeliveryToleranceAtPeriodStart`).

### A planned delivery time (S2l2, batch 106, 2026-11-30; an item of "later: replenishment agent variants")

A run's proposal was needed by the day of its need and said nothing of
when it had to be ordered, so a buyer could not tell a proposal due next
month from one already too late to arrive. Found first: no lead time
reached the run. The material's planning data carries a replenishment
lead time (S2j2, `mrp.material_plan.replenishment_lead_time_days`, SAP
MARC-WZEIT **from memory**), which the availability check alone reads
(sales' `lead_time_later` and schedule lines, S2j2/S2j3); the supplier's
observed and planned lead times are measured per supplier from posted
orders and receipts (S2l1, `getSupplierDeliveryPerformance`) and inform
the agent's choice of supplier only; there was no planned delivery time
on the material. Decided by default (SAP's planned delivery time,
MARC-PLIFZ, and the backward scheduling of a purchase requisition's
release date from its delivery date, **from memory**, for the SAP
specialist):

- **Master data, on the material's plant data**
  (`materials.plant_data.planned_delivery_days`, migration 000527): one
  to 999 calendar days, or none, set and changed as the plant's status
  is (ADR-0082 As built S2l2): through the plant in `createMaterial` and
  `updateMaterial`, a material change approved as the plant's other
  fields are; absent in a change keeps it, null removes it. Not on the
  planning data beside WZEIT: SAP keeps PLIFZ on the plant view of the
  material master (from memory), and the brief places it there.
- **A day is a calendar day**: the run has no factory calendar (period
  lots, a period lot's date, Later), so the days are counted as a
  period's are; working days stay Later with the factory calendar.
- **Dating back, never before the run's day**: each lot the run proposes
  is to be ordered by the day it is needed less the planned delivery
  time (`dateBack`); a lot whose day is nearer than that is to be
  ordered on the run's day and counts as late. The line names the days
  it dated by (`planned_delivery_days`), the day its first lot is to be
  ordered by, the requisition's (`order_by`), and what of the proposal
  is late (`proposed_late`, a quantity, as `receipts_late` marks receipts
  due after the need); a period line's lots each name their own
  `order_by`. A procedure whose lots are all needed by the run's day
  (lot for lot, fixed, to a maximum) is late in full whenever the
  material has a planned delivery time: the run cannot bring it sooner,
  and forward scheduling (a delivery date of the run's day plus the
  time, SAP's for a reorder point proposal, from memory) is Later.
- **Only the dating**: the requisition is still needed by its first
  lot's day, of the same lots and quantities; what is short, what is
  proposed and what covers it are as before. The requisition carries no
  order-by day of its own: it is the run line's (the procurement
  context's requisition is not changed in this slice; Later).
- **None without one**: a material with no planned delivery time at the
  plant plans exactly as before, its line naming none of the three. A
  line without a shortage names the days and no order-by day.
- **The database** holds the form: the days 1 to 999 on the plant and
  the line (`plant_data_planned_delivery_days_check`,
  `run_line_planned_delivery_days_check`), an order-by day exactly on a
  line that proposed with the days (`run_line_order_by`), a late
  quantity above zero, no more than proposed and only with an order-by
  day (`run_line_proposed_late`), a lot's order-by day not after its day
  (`run_line_lot_order_by`) and given exactly when its line has the days
  (`run_line_lot_of_period_line`, the 000506 trigger extended).
- **The replenishment agent** names the day in its order (ADR-0072 As
  built S2l2).
- **Locks and writes**: nothing new is locked; the plant's column is
  written by the material change's existing upsert under the material's
  row lock, the line's and lots' by the run's existing inserts.
- **Rolling upgrade** (expand only): nullable columns the release before
  neither writes nor reads; its worker plans as before and its approval
  of a material change leaves the plant's days as they are. The down
  refuses while a plant or a run line has a planned delivery time
  (`TestPlannedDeliveryDownRefused`) and otherwise reverts the up
  (`TestDownsRevert`).
- Tests: `TestDateBack` by hand, `TestPlanningRunPlannedDelivery` and
  `TestPlanningRunPlannedDeliveryWithoutShortage` through the API,
  schema `TestPlannedDeliveryRules`. Walkthrough `step_mrp` (step 152):
  the N10 nut given 8 days at Montreal, its first weekly lot too late,
  to be ordered today, its second 8 days before its Monday.
- Left in the tracker's "later: replenishment agent variants": a
  supplier's own delivery time from a purchasing info record (EINE-APLFZ,
  from memory), goods receipt processing and purchasing processing
  times, working days by a factory calendar, forward scheduling of a
  proposal needed now, the order-by day on the requisition itself, and the
  availability check's and sales' confirmation by it (S2j's "later").
  The planned delivery time loaded from SAP (MARC-PLIFZ, from memory) is built as
  V474 (ADR-0082 As built V474).
- **Integration (batch 106S)**: a period lot dated at its period's start
  (S2k4) is ordered by its own day less the planned delivery time, never
  before the run's day, and what is then late is the line's
  (`TestPlanningRunPeriodStartPlannedDelivery`). Sales reads no planned
  delivery time: the availability check's lead time and its recheck on
  a changed date (ADR-0082 As built S2j2, S2j4) are unchanged
  (`TestRecheckOnADateChange`). Quality inspection stock is not counted
  and the proposal keeps its dating
  (`TestPlanningRunInspectionStockWithPlannedDelivery`).

### Replenishment lead time (S2j2, 2026-11-25)

A material's planning data at a plant gains its replenishment lead time
(`replenishment_lead_time_days`, 1 to 999 calendar days, optional;
migration 000492; SAP MARC-WZEIT, from memory), which the sales
context's availability check reads (ADR-0082 As built S2j2). Decided by
default:

- **Where it lives**: on the planning data, not on a new master nor on
  the material's plant data (`materials.plant_data`, SAP MARC's key):
  SAP keeps the total replenishment lead time on the material's MRP view
  at the plant (from memory), the planner who maintains the reorder
  point maintains it, and the planning data is already versioned,
  audited and changed by merge patch; the material master's plant data
  holds no field a person maintains, and adding one would bring it under
  the material's governed change requests (ADR-0082 §9) for a planning
  figure.
- **Whatever the MRP type**: a `no_planning` material may have one, as
  SAP's lead time does not depend on the MRP type; planning runs do not
  read it (scheduling with lead times and calendars is Later).
- **Read by sales through a port** (`sales.LeadTimes`, answered by
  `mrp.Plans.LeadTimes`, wired by the composition root): sales does not
  import mrp, so mrp stays a leaf (§1) and no import direction is added
  (`internal/layout`); it is the reverse of mrp's ports of sales, data
  read in the request's transaction, as §2's are.
- **Without a lock**: a lead time is one input of a check, and no rule
  spans it and what the check writes, so a change committed after the
  check's read orders after the check.
- Audited only when set: a plan without one is recorded as before.
  `createMaterialPlan`/`updateMaterialPlan` (`null` removes it; 422
  `mrp.invalid_lead_time` for the context's other callers, the contract
  bounding it); `TestLeadTimes`, `TestLeadTimeChecks`,
  `TestLeadTimesFailures`, `TestLeadTimeRules` (db).
- **With lot sizing (S2k2)**: the planning data carries both, each its
  own fields of the merge patch, so a change naming the lot sizing leaves
  the lead time as it is and one naming the lead time leaves the lot
  sizing; a planning run sizes by the lot sizing and does not read the
  lead time (batch 96S integration, `TestPlanLotSizingAndLeadTime`).
- **Down migrations refuse** (batch 96S integration; 06 §6.4): the downs
  of 000493 and 000492 refuse, reading every tenant's rows with
  `row_security = off`, while an order item is confirmed in part on the
  lead time or a plan names a lead time, rather than drop them
  (`TestLeadTimeDownsRefused`); with neither they drop what their ups
  added (`TestDownsRevert`).

### S2n2 approval of the consensus plan (batch 97, 2026-11-26; an item of "later: S&OP variants")

A planner fixed a company's S&OP plan version alone (S2n). Decided by
default (SAP IBP approves a consensus version in its S&OP process steps,
**from memory**, for the SAP specialist; this platform's approval engine
as requisitions, material changes and inventory differences use it):

- **Off by default per company.** `companies[].sop_approval.steps` (each a
  role and the number of distinct people holding it who approve, in
  order; config's `approvalSteps` checks them, `RoleNames` names their
  roles) is operational configuration, tier 2, as purchasing's approval
  tiers are: it routes approval and posts nothing. A company without
  steps fixes its versions as before; `submitSopPlan` fixes one at once
  there, as the engine approves at once an object whose policy asks no
  step, so a client may always submit.
- **Submitted** (`submitSopPlan`, If-Match, audited `mrp.sop_plan.submit`):
  the engine opens a request of object type `sop_plan` (the approval
  permission `mrp.sop.approve`, migration 000494, which agents never hold;
  the step's role; never the requester; a person once per request), and
  the version is `submitted`, naming it (`approval_request_id`). While it
  waits, its consensus, its fix and a second submission are 409
  `mrp.sop_plan_submitted` (the database refuses a change too:
  `sop_plan_fixed`, `sop_plan_line_fixed`); a planner's fix where the
  company has steps is 409 `mrp.sop_approval_required`.
- **Decided** (`mrp.SopApprovals`, the engine's handler and locator):
  approved at its last step, the version is `fixed`, `fixed_by` the
  approver of that step (who decided it), audited `.fix` naming the
  request; rejected (`.reject`, the reason in the request and the audit)
  or withdrawn by its requester (`.withdraw`), it is a `draft` again, its
  request kept as its latest, to change and submit anew; fixed later
  without approval (its company's steps removed meanwhile), it keeps
  naming that request, whose status says it was not approved. A version not
  waiting for the request called back is a fault (500), not a refusal.
- **An approved plan is frozen.** Fixed, it changes no more, as S2n's
  fixed versions do; a change is a new review (`createSopPlan`), the next
  version. No reopening: a version is a snapshot of its company's day,
  and the next review counts what moved since (S2n's locks).
- **Not linked to planning runs.** A planning run does not read the
  consensus plan today (S2k: a run's demand is the plant's confirmed
  sales, intercompany and stock transport orders), so no run reads only
  approved plans; that link waits for a run that plans by forecast,
  which no tracker leaf asks for yet (listed for the product owner).
  Since S2n3 (below) a run started with `sop_plan_demand` reads the
  approved version.
- **Imports.** mrp imports approvals (`layout`), as inventory and credit
  do: the engine is the workflow context's published API, which imports
  only config, so no cycle and no new direction.
- **Locks.** Submitting locks the version, then inserts its request; a
  decision locks the request, then the version (the engine's order). No
  path locks a version and then an existing request, so the orders do not
  meet. The configuration's steps are read when the request opens; a
  later change of them does not move a pending request, as for every
  object type.
- **People only.** `submitSopPlan` is `x-agent: false` and in the demand
  forecasting, replenishment and planning agents' never lists; deciding
  is the engine's, human only.
- Migration 000494 (its down refuses a submitted version or one naming a
  request; `TestSopPlanApprovalDownRefused`); a version is never created
  submitted or naming a request (trigger `sop_plan_created`, added at the
  batch 97S integration, review nit: only `submitSopPlan` names one);
  schema tests in
  `db/sop_test.go`; `TestSopApproval`, `TestSopSubmitWithoutApproval`,
  `TestSopApprovalRefusals`. Walkthrough step 159: Maple's versions are
  approved by the process owner, then the controller.
- **What it does not change** (batch 97S integration, on the merged tree
  with lot sizing S2k2 and the lead time S2j2): no planning run reads an
  S&OP plan (`run.go`, `runwork.go`, `net.go` and `plan.go` read no
  `mrp.sop_plan`), so approving a version fixes the consensus and changes
  nothing a run plans; whether a run takes the approved plan as demand is
  a question for the product owner, nothing built. The approval engine's
  rules apply to `sop_plan` as to every object type: the worklist
  (`decidable_by=me`) ranges over every object type's approval
  permission, and the tests that range over `approvals.ObjectPermissions`
  (internal/app's handler test, internal/web's `x-object-permissions`
  check) include it. The engine has no delegation, and the rule for a
  deactivated requester (product owner 2026-11-03) is the long-running
  jobs', not the approvals'.
- Left in the tracker's "later: S&OP variants": capacity and supply
  optimisation, scenario comparison.

### S2n3 the approved S&OP plan as a planning run's demand (batch 108S, 2026-12-01; product owner 2026-11-30)

The product owner decided on 30 November (question 8) that a planning
run takes the approved S&OP consensus plan as demand, the first slice of
the depth phase. Decided by default (SAP's planned independent
requirements from a released demand plan, consumed by customer
requirements under strategy 40, and their reduction at goods issue,
**from memory**, for the SAP specialist):

- **An option of the run** (`MrpRunStart.sop_plan_demand`, false by
  default): a run without it, or of a company that fixed no version,
  plans exactly as before (`TestPlanningRunSopDemandWithoutPlan`; every
  earlier run test unchanged). Human-only as `startMrpRun` is; the agents'
  never lists hold `startMrpRun` already.
- **The approved plan** is the company's version fixed last
  (`fixed_at`, then number), when the run is started: fixed by a planner
  where the company approves nothing, approved by its last step where it
  does (S2n2); a draft or submitted version is never read. The run names
  it (`mrp.run.sop_plan_id`, a fixed version of its own company: trigger
  `run_sop_plan`, `run_sop_plan_fkey`; `MrpRun.sop_plan_id`,
  `sop_plan_number`; the start's audit record). A version fixed later
  does not change a queued or finished run (fixed versions change no
  more; the run's lines keep the quantities).
- **The split.** A version's consensus is by material group, unit and
  month for the company; a run plans materials at a plant. Every review
  now keeps, per line, the forecast it counted of each material at each
  plant (`mrp.sop_plan_split`, migration 000540), and a run splits the
  line's consensus by those shares, evenly where the line's forecast is
  nothing (a planner's consensus with no history behind it), rounded up to
  six decimals in the material's base unit (as a shortage is, so the plan
  is never planned short). This is the plan's own disaggregation, the
  proportional factors the review computed; other splits (by history, by
  fixed proportions, by hand) are left in the leaf. A version reviewed
  before 000540 has no split: a run asking for it is refused at the start
  (409 `mrp.sop_plan_not_split`, start a new review) rather than plan it
  as nothing.
- **Dated at the month's start.** Each month of the plan not ended on the
  run's day is due on its first day in the plan's horizon, or the run's
  day when that is later, as a period lot dated at its period's start is
  (As built, a period lot's date); a month that has ended is past, what it
  did not sell is no need (SAP's PIRs in the past are reorganised, from
  memory).
- **Consumption, within the month, never below nothing** (the product
  owner's default to review): the plant's confirmed sales orders and the
  intercompany orders it supplies consume the plan month they are due in,
  as the run dates them (overdue on the run's day; one due before the
  plan's first day in its first month, as the review counted it into the
  forecast); and in the month of the run's day, the plant's goods issues
  of the material since the month's first day in the horizon (inventory's
  `PlantIssues`, the issues the forecast is of: 201, 601, 643, less their
  reversals), so what was sold and shipped this month is not planned
  again; every line of a version holds the horizon's months, so the
  month's first day read for the issues is the same for each material
  (batch 108S's integration). Orders beyond a month's plan, and stock transport orders (which
  the review's forecast does not hold), are demand as before. The run's
  line gives `plan_quantity`, `plan_demand` (part of `demand`) and
  `order_demand` (`demand` less `plan_demand`); `run_line_plan_demand`
  holds them together.
- **Lot sizing and dated receipts** take the plan's months as any other
  dated demand: a period procedure sizes a month's plan into its period,
  lot for lot proposes it with the rest on the run's day, and a receipt
  due before a month's first day covers it.
- **The replenishment agent** reads the run as before (`getMrpRun`): its
  recommendation is per proposal and names no share of plan or orders, so
  it is unchanged; the line's new fields are in what it reads, and its
  suite is not changed.
- **Locks and writes.** Starting reads the fixed version without a lock
  (a fixed version changes no more; the run's foreign key takes its key
  share); the review writes the splits in its insert with its lines; the
  run reads them in its transaction. Nothing new is locked.
- **Rolling upgrade** (expand only): a table, nullable columns, a column
  with a default and a unique key; the release before writes no split and
  starts no run with the option. The down refuses while a run was started
  with the option, a line holds plan quantities or a split exists
  (`TestMRPSopPlanDemandDownRefused`), and otherwise drops what the up
  added (`TestDownsRevert`).
- Tests: `TestPlanningRunSopDemand` (the split by forecast and evenly, an
  order consuming part of a month, a version fixed later, the next run's
  version, a run without the option), `TestPlanningRunSopDemandWithoutPlan`
  (none fixed; a plan of another plant), `TestPlanningRunSopDemandConsumption`
  (an ended month, the month's goods issues), `TestPlanningRunSopDemandRefused`,
  `TestConsumed`, `TestSopDemandDatabaseFailures`; schema
  `TestMRPSopPlanDemand`, `TestMRPSopPlanDemandAsOwner`. Walkthrough step
  159 (`step_sop_review`): Toronto's run with Maple's approved plan, Sally's
  order of 50 consuming 50 of the hinge's first month's 80.
- **Batch 108S's integration** (cross-lane checks): a rejected rest of a
  sales order item (T78f) leaves the order's quantity, so it neither
  consumes a plan month nor is demand (`TestRejectionCutsTheLaterLineFirst`,
  internal/shipping, reads `PlantRequirementsDue`, which the run's order
  demand and the plan's consumption read). The plan's months are dated
  demand like the orders', so batches 99S–106S's period lot sizes, planned
  delivery time and order-by day, and plant status apply to them
  unchanged: a month's plan short of stock is a weekly lot on the run's
  day, the next month's a lot on its first day, each with its order-by
  day, and a material whose status refuses planning at the plant has no
  plan demand, as it has no line (`TestPlanningRunSopDemandLotsAndDelivery`,
  internal/mrp). The replenishment agent reads such a line's proposal as
  any other (the bullet above).
- Left in the tracker's "later: S&OP variants": consumption across periods
  (backward and forward), plan demand per customer, planning strategies
  (make-to-order, without final assembly), other splits of a group's plan,
  beside capacity and supply optimisation and scenario comparison.

### V311 planning settings per plant on the material (2026-12-21; approved list, product owner 2026-12-02 and 2026-12-20)

The approved item "Planning (MRP) settings per plant on the material"
(the tracker's "plant-specific MRP data" of "later: material master
variants"). Found built in substance: since S2k a material's planning data
is kept per plant and material (`mrp.material_plan`, §4), and a planner
already plans each plant differently (`createMaterialPlan` per plant).
What was missing is the material showing them: a reader of a material had
to list `listMaterialPlans?material_id=` to see how each of its plants
plans it.

- **Decided by default (§4 settles it):** the planning data stay in the
  planning context, changed by a planner at the plan's version without a
  master data approval, not moved onto `materials.plant_data` (§4's
  rejected alternative stands). The material's read shows them, plant by
  plant, in `Material.plants[].planning` (`MaterialPlantPlanning`): the
  plan's id and version (the plan's `If-Match`), its MRP type, reorder
  point in the base unit, lot sizing procedure and replenishment lead
  time; `getMaterialPlan` gives the lot size quantities and the account.
  `getMaterial`, `listMaterials` and the responses of `createMaterial` and
  `updateMaterial` show them alike, through the one representation.
- **Direction (§1 unchanged):** mrp still imports materials and nothing
  imports mrp. materials reads the plans through its port `Planning`,
  which `mrp.Plans.PlantPlans` (the published read beside `LeadTimes`)
  implements and the composition root wires (`app.Materials`), as sales
  reads lead times. The read is one statement per page of materials, by
  the new index `material_plan_by_material` (migration 000663, built
  concurrently; expand only), without a lock, as any read of plans is.
- **Permissions and companies:** a material's plants show their planning
  data only to a caller who may use `mrp.plan.read` (`authz.MayUse`; an
  embedded copy never crosses permissions, 04 §4.4); another caller reads
  the material as before. Only the plants of the companies the caller may
  act in are shown, as before, so a plan of another company's plant is
  never shown.
- No event, audit or behaviour changes: a plan's changes are audited as
  before (`mrp.material_plan.*`), and `MaterialChanged` does not carry
  planning data, which is not the material's.
- Tests: `TestMaterialShowsPlanning` (two plants planned differently and
  one not, the read and the list, a plan's change shown at once with its
  version, a caller without `mrp.plan.read`), `TestPlantPlansFailures`
  (internal/mrp). Walkthrough step 152 (`step_mrp`): the G20 gasket's read
  shows Toronto's reorder point of 10 and Montreal's of 50.
- Left out, none of them asked for by an approved item: SAP's MRP view
  fields the planning context does not hold (MRP controller DISPO,
  procurement type BESKZ, safety stock EISBE, GR processing time WEBAZ;
  field names from memory, for the specialist), and loading MARC's MRP
  view from SAP into the plans.

### V462 rescheduling proposals (2026-12-25; approved list, product owner 2026-12-02 and 2026-12-20)

The approved item "Rescheduling proposals for receipts due late or
early" (the tracker's "rescheduling proposals" of "later: MRP
variants"). Since dated receipts a line reports the quantity of its
receipts due late (`receipts_late`); a buyer still had to find which
order that is and to when it should move. Decided by default (SAP MD04's
exception messages to bring a process forward (10) and to postpone it
(15), its tolerance values for both in the plant's and MRP group's
rescheduling settings, and reorder point planning raising no such
message for a material planned by reorder point alone, all **from
memory**, for the SAP specialist):

- **Which receipts**: the open receipts the run already counts that carry
  a date of their own: a purchase order item (its delivery date, else its
  order's date) and a requisition a run proposed and a person took over,
  by its `needed_by`. A requisition has one day for all its items, so its
  items of the material are one receipt and the proposal is for the
  requisition. A stock transport order and a taken-over requisition
  without `needed_by` carry no date (both count on the run's day): there
  is nothing to move, so they are counted and never proposed for. The
  run's own new proposals are dated by the run and are not rescheduled.
- **The day a receipt is needed** (`internal/mrp/reschedule.go`,
  `needs`): the run walks the material's timeline (dated receipts,
  above) with the receipts held back and takes them one after the other,
  in the order of the days they are due (procurement's read gives a
  day's items by document number and item), each on the day the stock and
  the receipts taken before it fall below a floor. That day and the kind
  of the demand due on it are the requirement that sets the proposal.
- **Two floors, on purpose**: a receipt is proposed **brought forward**
  when it is due after the day the stock and the earlier receipts fall
  below nothing (a demand would go unserved), and **pushed out** when it
  is due more than the tolerance before the day they fall below the
  reorder point. So a buyer is told to chase an order only for demand
  that is not covered, the case `receipts_late` reports (a line with a
  proposal to bring forward always reports receipts due late), and is
  told to push one out only as far as the reorder point allows: a
  proposal never has the plant run below the level it replenishes to,
  and an order placed because the plant is below its reorder point on
  the run's day is needed that day and is left alone. The reorder point
  comparison of the shortage itself is unchanged (it still counts every
  open receipt whenever due), so following a proposal never makes the
  next run propose more.
- **The tolerance is planning data**: `MaterialPlan.push_out_tolerance_days`
  (1 to 999 calendar days, as the lead time is bounded; absent by
  default), kept with the plan's other parameters (§4) and changed by a
  planner at the plan's version, audited with them. **Absent means
  none**: every receipt due before the day it is needed is proposed
  pushed out, which is SAP's behaviour with no tolerance value set (from
  memory); a number would have been invented. A receipt due late is
  proposed whatever the tolerance: the brief and SAP's separate value for
  bringing forward allow one there too, left out until a buyer asks
  (Later). Days are calendar days, as the run counts every day (no
  factory calendar, Later). The line keeps the days it proposed by
  (`MrpRunLine.push_out_tolerance_days`), as it keeps the planned
  delivery time it dated by.
- **A receipt nothing needs gets no proposal**: SAP's message to cancel a
  process (20, from memory) is not built; cancelling an order is a
  buyer's decision the approved item does not ask the run to propose
  (Later). An overdue receipt counts on the run's day, so it is never
  proposed brought forward (it is late already), and is proposed pushed
  out when its requirement is later, with the day it was due as
  `present_date`.
- **The requirement is named by kind and day, not by document**: the run
  reads demand by material, unit and day (sales' and procurement's
  published reads, §2), so the proposal gives `proposed_date` (the
  requirement's day, never before the run's day) and `requirement_kind`
  (`sales_order`, `intercompany_order`, `stock_transport_order`,
  `sop_plan`; `stock` when the stock is below nothing on the run's day
  before any demand). Naming the one sales order would need the reads to
  give demand per document: Later.
- **Proposals inform only**: nothing changes a purchase order or a
  requisition; the run still proposes a requisition for an uncovered
  need (`shortage`), as dated receipts decided, and the next run reads
  the documents as they are then. They are the run's record:
  `mrp.run_line_reschedule` (migration 000686), insert-only, read with
  the run's line in its statement (`MrpRunLine.rescheduling`,
  `MrpRunReschedule`: action, kind of document, its id, number and item,
  what it still brings in the base unit rounded down to six decimals,
  the present and the proposed day, the requirement's kind). No new
  operation, permission, event or agent tool: who reads a run reads its
  proposals (`mrp.plan.read`), and the replenishment agent reads the
  line's new fields as any other, unchanged (its suite's cases have no
  open receipt, so the version stays).
- **Procurement's read** `Orders.OpenReceipts` now gives the open items
  one by one with their order's id and number (it summed them by
  material, unit and day); the run and the S&OP review add them up as
  before. It locks nothing, as before.
- **Locks and writes**: nothing new is locked. The line's rows are
  written in the run's transaction after its lines.
- **Rolling upgrade** (expand only): nullable columns and a table the
  release before neither writes nor reads; its worker proposes none. The
  down refuses while a plan or a line has a tolerance or a proposal
  exists (`TestMRPReschedulingDownRefused`).
- Tests: `TestReschedule` by hand (late, on time, early with and without
  a tolerance, the reorder point's floor, overdue, a requisition's items
  together, undated receipts, rounding), `TestPlanningRunRescheduling`
  and `TestPlanningRunPushOut` through the API (an order and a
  taken-over requisition brought forward and neither changed, an undated
  requisition, the earlier run read again, the tolerance created,
  changed, removed and audited), `TestPushOutToleranceChecks`,
  `TestReschedulingDatabaseFailures`, `TestMRPRescheduling`,
  `TestMRPReschedulingAsOwner` (db). Walkthrough `step_mrp` (step 152):
  the draft order of 50 N10 nuts due after both weekly requirements is
  proposed brought forward to the first week's day, named with its item.
- Left in the tracker's "later: MRP variants": a proposal to cancel a
  receipt nothing needs, a tolerance for bringing forward, the
  requirement's document, rescheduling a stock transport order (with its
  delivery date), beside the items left before.

