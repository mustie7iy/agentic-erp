# ADR-0083: Shipping: outbound delivery, picking and goods issue

**Status:** accepted (ship lane, S2a and S2b, 2026-11-19; decided by
default under ADR-0053 d, as `docs/design/plan-supply-chain.md` asks:
"Shipping … decided by its own ADR when built"). It decides the context
of the slices S2a, S2b1 and S2b2 of the supply chain plan. **The SAP
behaviour named here is stated from memory** (no primary source in the
repository); the plan's "Facts for the specialist" lists it.

## Context

The sales chain confirms a delivery by hand (T78c, ADR-0067 §8): a
person records that quantities of a confirmed order's items were
delivered on a date, in the sales context (`sales.delivery`); it moves no
stock and posts nothing, and billing bills what is delivered and not yet
billed (ADR-0067 §9). Since S1f1 an order item may name a material, and
since S1c-S1e materials are kept in stock, valued (ADR-0082 §7-§8) and
moved by material documents posted through the inventory context.

`internal/delivery` is not shipping: it holds the implementation
delivery agents (`configagent`, `migrationagent`, `testagent`) and the
SAP customizing generator (`sapconfig`), the delivery of the ERP to a
client, not of goods to a customer. Nothing in the repository builds
outbound deliveries.

What the design already settles: contexts own their schema and read one
another through ports the composition root wires, in the callee's
published types (ADR-0001, `internal/layout`); RLS with `tenant_id`
leading every key (ADR-0003); numbers from the configuration's ranges per
company, document type and fiscal year (ADR-0004); no floats (ADR-0005);
the outbox (ADR-0007), row locks and state guards (ADR-0008), audit
(ADR-0011); financial effects through the ledger's posting port alone;
stock moved only by inventory's material documents, valued by inventory
(ADR-0082 §2: `inventory.Movements` is the port "shipping's goods issue"
posts through).

## Decision

### 1. A new leaf context `shipping`

`shipping` (schema `shipping`, `internal/shipping`) owns outbound
deliveries, their picking and their goods issue. It imports the
published APIs of `sales` (the order, and the order's delivery bookkeeping,
§4), `inventory` (the goods issue and the stock a pick checks, §5),
`materials` (a material's number, plants, storage locations and unit
conversions), `partner` (its customers' names), `config` and `tenancy`,
through ports the composition root
wires, and the ledger's fiscal calendar through a port in its own types.
It is a leaf: no context imports it. It does not import the ledger's
posting port: the goods issue's value is posted by inventory as every
material document's is (ADR-0082 §8), so shipping posts nothing itself.

The new directions are `shipping → sales`, `shipping → inventory`,
`shipping → materials`, `shipping → partner`. No cycle: sales,
inventory, materials and partner import nothing of shipping.

### 2. Data model

- `shipping.outbound_delivery` (SAP LIKP, from memory): the company, its
  number from the company's `outbound_delivery` range of the fiscal year
  of its creation day, the sales order by id and number, the customer by
  id and number, the plant and storage location it ships from, its
  status (`created`, `goods_issued`), once issued the goods issue date,
  the material document by id and number and the costs' currency, a
  version, who created and changed it.
- Its picking status (`not_picked`, `partly_picked`, `picked`; KOSTK A,
  B, C) is computed from its items.
- `shipping.outbound_delivery_item` (LIPS): the order item it delivers,
  its material, description, quantity and unit (the order item's), the
  picked quantity (0 up to the quantity) and, once issued, the cost of
  the quantity issued in the company's currency.
- A delivery is never deleted and changes only while `created`: picking
  sets picked quantities; the goods issue sets its status once; a
  database rule refuses anything else.

### 3. What a delivery takes

A delivery is of one sales order that is `confirmed` and not blocked for
credit, from one active plant of the order's company and an active
storage location under it. Its items are the order's items not removed
that name a material kept in stock (`materials.Material.Stocked`)
extended to the plant and kept at the storage location, each once, with a
positive quantity in the order item's unit of at most what is open:
ordered less delivered less what other deliveries not yet issued hold.
Without items the delivery takes every such item's open quantity.

### 4. Sales keeps what deliveries hold

So that an order change cannot take an item below what a delivery holds,
sales keeps it: `sales.delivery_assignment` (insert-only, signed rows per
outbound delivery and order item) adds to
`sales.sales_order_item.in_delivery_quantity`, and
`delivered_quantity + in_delivery_quantity <= quantity`. A delivery's
creation assigns its quantities; its goods issue gives them all back and
delivers what was issued, in one transaction. An order change refuses a
quantity below delivered plus in delivery, the removal of an item a
delivery holds, and the cancellation of an order a delivery holds (the
codes of T78d and T78e, their messages naming the quantity in delivery).
Sales publishes this as methods of its endpoints (`Ship`, `Issue`), which
lock the order `FOR UPDATE` as T78c's confirmation does.

### 5. Picking and goods issue

- **Picking** (`:pick`, `If-Match`) sets each named item's picked
  quantity, in its unit, at most its delivery quantity and, converted to
  the base unit, at most what the storage location holds of the material
  now (inventory's stock). Picking reserves nothing (SAP without WM or
  EWM, from memory); the goods issue checks the stock again under
  inventory's locks.
- **Goods issue** (`:postGoodsIssue`, `If-Match`) posts movement type
  601 (goods issue for a delivery) for each item's picked quantity as one
  material document, through `inventory.Endpoints.IssueForDelivery`, on
  the company's date today, with the delivery's number as the document's
  reference. Inventory values it as every issue (ADR-0082 §8: at a
  standard price the stock left at the price, at a moving price the value
  in proportion) and posts it in one WA entry: the class's stock account
  credited, its `cost_of_goods_sold` account (SAP GBB VAX, from memory)
  debited. Each item's cost is what its line took from the stock. The
  sales order's items are delivered by it: sales writes its delivery
  (T78c's record) naming the outbound delivery and the material document,
  with each item's issued quantity and cost, and billing, unchanged, bills
  what is delivered and not billed. The goods issue issues what is
  picked; the delivery keeps its delivery quantity, and what was not
  picked goes back to the order, open for another delivery (where SAP
  would have the delivery quantity changed to the picked one before the
  goods issue, from memory); a delivery with nothing picked is refused.
  It posts once: the delivery's row lock and status.
- **T78c for stock**: a person no longer confirms the delivery of an
  item of a material kept in stock (422 `sales.delivery_by_goods_issue`):
  its delivery is a goods issue. Service and free-text items, and items
  of a material kept in no stock (`non_stock`, `service`), keep T78c.
- 601 is posted only by shipping and not reversed by a person (409
  `inventory.reverse_goods_issue`): its reversal (602) with the billing
  cancelled is Later.

### 6. Cost of sales by profitability segment (S2b2)

Sales' delivery items carry the goods issue's cost, so `Orders.Segments`
adds each segment's cost of sales from the goods issues posted in the
period, by the order item's customer and item key; the report gains
`cost_of_sales` and `margin` per row and in its totals and
`includes_cost` becomes true. A goods issue counts on its posting date,
the date its cost is posted; one of an order in a currency other than the
company's is left out and counted, as its revenue is (ADR-0075 §6).

### 7. SAP behaviour followed, and where it is not

Followed (from memory): the delivery as its own document after the
order, with picking and a goods issue that posts movement 601 against the
cost of goods sold; billing from the goods-issued delivery; the picking
status A/B/C.

Not followed: the delivery quantity is not changed to the picked one
before the goods issue (SAP VL02N, from memory): the delivery keeps it,
issues what is picked and gives the rest back to the order. Nor are
shipping points, routes, delivery split and grouping, packing and
handling units, proof of delivery and delivery notes;
deliveries from several plants in one document; an availability check or
reservation of stock (S2j); goods issue reversal (602), returns
deliveries and partial goods issue: all Later in the plan (the 602
came with S2b3, a customer's return into stock, 653, with S2b4).

## Consequences

- The sales order's delivered quantity of a stock item now moves only by
  a goods issue, so billing a stock item needs its stock: what the
  walkthrough and a pilot used to confirm by hand now ships.
- Every stock company names a `cost_of_goods_sold` account for its
  valuation classes before it ships (422 `inventory.no_inventory_account`
  otherwise).
- Shipping depends on sales' and inventory's published APIs; a change of
  either is a change of shipping's port.

## Alternatives

- **Deliveries inside sales.** Rejected: sales would import inventory,
  and the delivery, picking and goods issue are a context of their own in
  every reference ERP (SAP LE-SHP). The order's bookkeeping of what is in
  delivery stays in sales, which owns the order.
- **Shipping reads open quantities from its own deliveries.** Rejected:
  an order change could then take an item below what a delivery holds,
  since sales cannot read shipping (a cycle).
- **Shipping posts the cost of goods sold through the ledger's port.**
  Rejected: the material document's value is inventory's (ADR-0082 §8);
  two entries would split one movement.

## As built

**S2a** (lane ship, 2026-11-19; migration 000409, walkthrough step 142,
`step_outbound_delivery`). Decided by default while building:

- **Ports.** `shipping` imports `config`, `inventory` (from S2b1, for its
  goods issue's types), `materials`, `partner` (its customers' names, read
  at the response as a sales document's are, through `partner.Payees`),
  `sales` and `tenancy`
  (`internal/layout`, a leaf); the ledger's fiscal calendar and the
  configuration's ranges and company dates are ports in its own types.
  Sales' published API is `sales.Orders` (the order, read without a lock
  to find its company and items' materials) and `Endpoints.Ship`, which
  takes the quantities under the order's row lock and answers the order
  as read with its customer's number. Each item a request names is judged
  eligible on that locked order, so an item an order change added after
  the first read is checked as any other.
- **Customer and order by number.** The delivery stores the order's and
  customer's numbers, which never change; plants, storage locations and
  materials are named at the read.
- **Picking status is computed** from the items, not stored, so it cannot
  disagree with them.
- **Items without a request's items** are every standing order item of an
  active material kept in stock at the location with something open; a
  named item is refused when it names no material, a material kept in no
  stock (`shipping.item_not_stocked`), a material not active
  (`shipping.material_not_usable`) or not kept at the location
  (`shipping.material_not_at_location`); an item the order lacks or has
  removed is sales' refusal.
- **Picking replaces** an item's picked quantity (zero allowed: the pick is
  put back, `money.QuantityOrZero`); the check against the stock adds the
  delivery's items of one material in the base unit and reads
  `inventory.stock` without a lock (`inventory.Endpoints.Held`).
- **What deliveries hold** is checked by the database only while above
  zero (`sales_order_item_in_delivery`), so with nothing in delivery the
  order's own rule (`sales_order_item_quantities`) answers as before.
- **Refusals reuse sales' codes** for the order (`sales.order_not_confirmed`,
  `sales.order_credit_blocked`, `sales.exceeds_open_quantity`,
  `sales.unknown_order_item`, `sales.item_repeated`, `sales.unit_mismatch`,
  `sales.order_item_removed`), adding `sales.nothing_to_deliver`; an order
  change's refusals (`sales.quantity_below_delivered`,
  `sales.order_item_delivered`, `sales.order_delivered`) name what is in
  outbound deliveries beside what is delivered.
- **The range.** The walkthrough's pilot settings added Maple's
  `outbound_delivery` range (`OD`); since batch 84 Canada 2026.12 and UAE
  2026.9 bring it (ADR-0048 As built, count documents and deliveries).

**S2b1** (migrations 000410, 000411; walkthrough step 143,
`step_goods_issue`, and step 135, which now ships its stock item):

- **Movement types 601 and 602** in inventory (`movementType.delivery`):
  601 posted by `inventory.Endpoints.IssueForDelivery` alone, valued and
  posted as any issue in one WA entry against the class's
  `cost_of_goods_sold` account (`config.InventoryCostOfGoodsSold`, an
  expense; `inventory_cost_of_goods_sold:<class>`); 602 is in the
  database's rules for the Later reversal and posted by no one;
  `reverseMaterialDocument` refuses a 601 (409
  `inventory.reverse_goods_issue`).
- **The goods issue** locks the delivery, then inventory's valuations and
  stock, then the order (sales' `Endpoints.Issue`); nothing takes them in
  another order. An item picked at nothing issues nothing and costs
  nothing; a delivery with nothing picked is 409 `shipping.nothing_picked`.
  An order blocked for credit since the delivery was made is refused
  (409 `sales.order_credit_blocked`).
- **The sales delivery** a goods issue writes is T78c's record with the
  outbound delivery, the material document and each item's cost (in the
  company's currency); `SalesOrderDelivered` carries them (not required,
  ADR-0041). T78c refuses an item of a material kept in stock (422
  `sales.delivery_by_goods_issue`).
- **The delivery's cost** is each item's and their sum
  (`cost_of_goods_sold`), in the currency the delivery keeps with its goods
  issue.
- **A count blocks the goods issue** (batch 83's integration with S2c):
  the 601 is posted through inventory's `takeStock`, so while an open
  physical inventory count document counts a delivery's material at its
  storage location the goods issue is refused (409
  `inventory.posting_blocked`, naming the document) and nothing is posted
  (`TestGoodsIssueBlockedByCount`). Picking moves no stock and is not
  blocked. The database's checks list 601 and 602 beside S2d's 701 and
  702, and both key patterns (000410; `TestMovementTypesOfCountAndShipping`).

**S2b2**: `sales.Orders.Segments` adds each segment's goods issues' cost
(`Segment.Cost`, `Margin`); the report's rows and totals carry
`cost_of_sales` and `margin`, `includes_cost` is true (ADR-0075 As
built), and a goods issue of an order in another currency counts in
`foreign_currency_documents`.

**Delivery number filter** (lane salesfix, batch 92; leaf src
review:batch85): `GET /v1/outbound-deliveries?number=` lists the delivery
with that number, so a material document's or billing document's
reference finds its delivery as `GET /v1/stock-transport-orders?number=`
finds its order (ADR-0082 As built S2h). Each company numbers its own
deliveries per fiscal year (`outbound_delivery_number_once`), so
`legal_entity_id` narrows it to one per fiscal year; the filter combines
with the others and is part of the page token's scope. Additive: no
existing parameter or response changed.

**S2b3** (lane gireverse, 2026-11-24; migrations 000471, 000472;
walkthrough step 143, `step_goods_issue`'s `goods_issue_reversal`): the
goods issue reversal of a delivery not billed (SAP VL09, from memory),
`POST /v1/outbound-deliveries/{id}:reverseGoodsIssue` (`If-Match`,
human-only). Decided by default while building (listed for the product
owner):

- **What it posts.** Inventory's `Endpoints.ReverseForDelivery` posts the
  601's reversal, a 602 naming it (`reversal_of_id`) and the delivery's
  number as its reference, through the reversal inventory already had
  (`reversal`, shared with `reverseMaterialDocument` and the goods
  receipt's 102): each line, last first, gives back what its 601 line
  took. At a moving price that is the stock's value as before the issue;
  at a standard price changed since, the stock comes back at the new
  price and the rest is posted on the class's price difference account,
  so the cost of goods sold is always credited with what the goods issue
  debited. It posts on the company's date today, as the goods issue does;
  a count document open on the material blocks it (409
  `inventory.posting_blocked`), as it blocks any movement.
  `reverseMaterialDocument` still refuses a 601 (409
  `inventory.reverse_goods_issue`), now naming this operation.
- **The delivery ends reversed.** It becomes `goods_issue_reversed`,
  keeping its goods issue's day, 601 and costs and naming the reversal's
  day and 602 (`goods_issue_reversal_date`,
  `reversal_material_document_id`, `_number`), and changes no more but
  for its shipment (409 `shipping.goods_issue_reversed` to picking, a
  goods issue, a second reversal and a screening;
  `shipping.goods_issue_not_posted` for a delivery not issued). SAP takes
  the delivery back to before its goods issue, to be issued again or
  deleted (from memory); this version has no deletion of a delivery, so a
  delivery taken back would hold its quantities on the order for good.
  Instead the order's quantities are open again for a new delivery.
  Reversible later by a slice that adds deletion and lets the reversal
  reopen the delivery.
- **Sales.** `Endpoints.ReverseIssue` records the reversal of the goods
  issue's sales delivery (`sales.delivery_reversal`, once per delivery,
  never changed, on or after the delivery's day, naming the 602); the
  database takes the delivery's quantities off the order items'
  `delivered_quantity` and moves the order's version (as T78c's delivery
  adds them). The order's deliveries show the reversal
  (`listSalesDeliveries`: `reversal_date`, `reversal_material_document_*`);
  `SalesOrderDeliveryReversed` (a webhook event) is published with each
  item's quantity, cost and delivered quantity after.
- **Billed.** Billing bills an order item's delivered quantity, not a
  delivery's, so a delivery counts as billed when reversing it would leave
  an item billed beyond what stays delivered (409 `sales.delivery_billed`,
  checked under the order's row lock; `sales_order_item_quantities` is the
  database's answer): its billing document is cancelled first (T79c). A
  delivery whose items stay covered by other deliveries is reversed with
  the billing standing.
- **Locks** (the leaf src review:batch86). The reversal locks the
  delivery, then (inventory) the valuations and stock, then the order,
  then the availability check's locks of the delivery's materials at its
  plant (`database.LockTenant` `sales.availability`, in the materials'
  order), as the goods issue takes the first three and as a check takes
  the order before the materials. The check reads the demand before the
  stock, assuming a delivered quantity only rises; holding its lock until
  commit, the reversal's stock and demand become visible to a check
  together (`TestReversalTakesTheAvailabilityLock`).
- **Periods.** The reversal counts in the period of its date:
  profitability's cost of sales by segment falls by its cost there
  (`Orders.Segments`; in another currency, counted in
  `foreign_currency_documents`), and an order item's deliveries
  (`sales.Orders`, which revenue recognition reads) give the reversal on
  its date with its quantity negated, so a point-in-time obligation
  scheduled by deliveries loses its share in that period, earlier periods
  unchanged.
- **Unchanged.** Trade compliance is not asked again (the stock comes
  back). The permission is the goods issue's (`shipping.goods_issue.post`):
  the warehouse clerk who posts it reverses it (no separation of duties
  for the pilot, product owner 2026-11-04). The count planning and demand
  forecasting agents' never lists hold the operation (the demand agent's
  added in batch 94S's integration: its `TestNever` checks every write
  named `GoodsIssue`).
- **With S2f1, S2g1 and S2c2** (batch 94S integration). A batch- or
  serial-managed material never reaches a delivery's goods issue: a
  delivery refuses one at creation (422 `shipping.material_not_usable`),
  a material's batch and serial management is fixed once created, and
  the 601 is not a tracked movement type; so no 602 carries a batch or a
  serial number, and none needs refusing. S2f1 lifted the refusal for the
  purchase order's goods receipt (101/102) only. A reversal is a movement,
  not a count: a location it gives stock back to is due for a count again
  by cycle counting's indicators, with its last posted count unchanged
  (`TestReversalCountsDue`); an open count of the material there blocks
  the reversal (409 `inventory.posting_blocked`).
  S2f2 and S2g2 (below) carry batches and serial numbers to the goods
  issue and its reversal, so the 602 does carry them now.

**S2f2, S2g2** (lane gibatch, 2026-11-25; migration 000491; walkthrough
step 143, `step_goods_issue`'s `goods_issue_tracked`): batches and serial
numbers in the delivery's goods issue and its reversal, the next items of
the batch and serial number variants (plan-supply-chain.md §S2f2, §S2g2).
Decided by default while building (listed for the product owner):

- **Sold and delivered as any.** A quotation's and a sales order's new
  item of a batch-managed or serial-managed material is no longer refused
  (`sales.material_not_usable` keeps its other reasons), nor is a
  delivery's item (`shipping.material_not_usable` likewise). An
  intercompany stock transport order still refuses one (procurement's
  `usableAt`; its 643 is not a tracked movement type), and so does a
  stock transport order, a count and the SAP take-over (ADR-0082 As built
  S2f, S2g).
- **Named at the goods issue, not at picking.** `POST
  /v1/outbound-deliveries/{id}:postGoodsIssue` takes an optional body
  (`OutboundDeliveryGoodsIssue`): for each picked item of such a
  material, one entry per batch its picked quantity leaves from (SAP's
  batch split items, from memory), each with its quantity in the item's
  unit, the batch by number (as the clerk reads it off the goods; the
  batch master and stock lists give it), and the serial numbers of its
  units. The entries of an item add up to its picked quantity exactly
  (422 `shipping.issue_quantity_mismatch`); a picked item of such a
  material not named is refused (422 `shipping.tracking_required`), an
  item of another material named too (422 `shipping.item_not_tracked`),
  so a delivery of untracked materials posts as before, with no body.
  SAP assigns batches and serial numbers to the delivery before its goods
  issue (from memory); here picking records quantities alone, and naming
  at the goods issue needs no delivery state that a pick could leave
  stale. Batches named at picking are Later.
- **Checked by inventory, under its locks.** Each entry is an item of the
  601 (`inventory.DeliveryItem.Batch`, `SerialNumbers`; 601 and 602 are
  tracked movement types now): inventory finds the batch by number among
  the material's (`deliveryBatches`; 422 `inventory.batch_invalid`,
  `batch_required`, `batch_not_allowed`, naming `items[j].batch_number`),
  then checks and moves it as a person's goods movement's batch
  (`batchOf`, `takeBatches`: 409 `inventory.insufficient_stock` naming the
  batch when it holds less at the storage location), and the serial
  numbers as any issue's (`serialsOf`, `takeSerials`: one per unit, each
  once, in stock at the delivery's storage location, 409
  `inventory.serial_not_in_stock`). Inventory's refusals of an entry name
  the request's own field (`problem.Renamed`; its quantity's `value`, its
  `item_no` for the material's); one of an item the request does not name
  carries no field, as the request has none.
- **No expiry check, no determination.** Inventory has no rule on an
  expired batch at issue, so none is added: an expired batch is issued
  as any (SAP's shelf life check at goods issue and FEFO determination,
  from memory, are Later; the person names the batch).
- **The delivery shows what was issued.** Each item of such a material
  gains `issue_lines` (`shipping.outbound_delivery_issue_line`): the 601's
  line, its quantity in the item's unit, the batch by id and number and
  the serial numbers, sorted, as the material document's line has them;
  an item's cost is the sum of its lines'. `OutboundDeliveryChanged`
  carries them (not required). The lines stay after a reversal: the 602
  names its 601 and gives the same back.
- **The reversal gives them back.** `ReverseForDelivery` negates the
  601's lines, batch and serial numbers included: each batch gets back
  what it issued at the storage location (whatever was taken from it
  since: a receipt is never short), each serial number comes back into
  stock there, unless it is in stock again since, received by another
  document (409 `inventory.serial_in_stock`, naming it; nothing is
  posted; `TestGoodsIssueReversalTracked`), which is the refusal S2b3
  said was not needed until deliveries carried serial numbers.
- **A warehouse system's goods issue** (S2q) names no batch or serial
  number yet: such an item is refused there (`shipping.tracking_required`)
  until the WMS message carries them (Later).
- **Unchanged.** The permission, the locks (delivery, valuations, stock,
  batch stock, serial numbers, then order) and the agents' never lists:
  no operation is added, and the goods issue was on them already.
- **With S2j2 and the counts** (batch 96S integration). A batch-managed
  item confirmed in part on the replenishment lead time is delivered and
  issued by batch as any, and the reversal of its goods issue holds the
  availability check's lock of the material at the plant until it
  commits and gives each batch back (`TestTrackedOnTheLeadTime`): the
  reversal's path is unchanged by S2f2, and S2f2's change to sales'
  material checks removed only the tracked materials' refusal, which the
  lead time check never read. A reversal's "due for a count again"
  (S2c2) and a count's book quantity after a tracked issue do not arise:
  a batch- or serial-managed material takes neither a cycle counting
  indicator nor a count document (`inventory.batch_not_supported`,
  `inventory.serial_not_supported`; `TestCycleCountMaterials`,
  `TestBatchRefusals`, `TestSerialRefusals`), counts by batch and serial
  number being in the variants' remainder.


**S2b4** (lane custret, 2026-11-27; migrations 000504, 000505;
walkthrough step 166, `step_return_into_stock`): a customer's return
received into stock, the first item of the leaf "later: delivery
variants: … returns deliveries" (plan-supply-chain.md §S2b4). T85b's
return receipt moved no stock; now its items of materials kept in stock
go back into stock. Decided by default while building (listed for the
product owner):

- **Where it is posted.** The receipt stays sales' one operation
  (`confirmReturnReceipt`, its permission `sales.return.receive`,
  human-only): no returns delivery document of shipping's is added, and
  the person who confirms the parcel names, per item of a material kept
  in stock, the `storage_location_id` it goes back into (422
  `sales.storage_location_required`), a storage location of the returns
  order's company (422 `sales.storage_location_invalid`), its plant the
  location's, with the batch and serial numbers of a tracked material;
  an item of no material kept in stock names none of them (422
  `sales.return_not_stocked`) and moves nothing, as before. SAP's
  returns delivery (VL01N on a returns order, LR, from memory) with its
  own goods receipt is Later.
- **What is posted.** Inventory's `Endpoints.ReceiveForReturn` posts
  the receipt's stock items as one material document of movement type
  `653` (SAP's return delivery into unrestricted-use stock, from memory;
  specialist list), dated the receipt's `receipt_date`, its `reference`
  the returns order's number, its WA entry from the valuation class's
  cost of goods sold account (`inventory_cost_of_goods_sold:<class>`, as
  the 601) to its stock account. There are no stock types yet, so the
  goods are in the location's one stock, unrestricted, at once available
  to an order's availability check (S2j reads the stock on hand:
  `TestCustomerReturnAvailable`); returns into blocked or quality
  inspection stock (SAP's 651, 655, 657, from memory) wait for stock
  types. A person does not post a 653 (422
  `inventory.unknown_movement_type`) and `reverseMaterialDocument`
  refuses one (409 `inventory.reverse_customer_return`): its reversal is
  Later, as the receipt is never changed.
- **At what cost.** The returns order always names its billing
  document, whose item names the sales order item; that item's goods
  issues not reversed (sales' deliveries naming an outbound delivery,
  with `delivery_item.cost_amount`, less `delivery_reversal`) give what
  the goods took out. Each received item takes its share by quantity of
  what those goods issues cost less what earlier receipts into stock of
  the same order item took back (`return_receipt_item_cost`), the last
  share taking the remainder, rounded half away from zero once
  (`issuedCosts`), so the cost of goods sold gets back exactly what the
  goods issues debited, never more (`TestCustomerReturnCosts`). A receipt
  beyond what the goods issues delivered and is not back in stock is
  refused (422 `sales.exceeds_issued_quantity`). An order item no goods
  issue delivered (delivered by hand before S2b1) goes back as ADR-0082
  §8 values a receipt that names no amount: at a standard price the
  stock after it at the price, at a moving price its quantity at the
  moving price (422 `inventory.no_price` when that is zero). At a
  standard price the line's value is its quantity at the price and the
  rest of the cost goes to the class's price difference account, as the
  602 does. The order item's average is used, not a delivery's own cost:
  the returns order names the billing document, not a delivery
  (SAP's return delivery takes the original's cost when it references
  the outbound delivery, from memory: specialist list); a receipt naming
  its delivery is Later.
- **Locks.** The receipt locks the returns order (ADR-0008), then the
  sales order's receipts into stock (`database.LockTenant`
  `sales.return_stock` on the order's id, review round 1: two receipts
  of one order item into two plants share no valuation lock), then
  inventory the valuations of the materials at their plants, the lock
  every goods issue and its reversal of them take first; only then does
  sales read what the goods issues took and earlier receipts took back
  (`ReceiveForReturn` asks `Costs`), so two receipts of one order, in
  one plant or two, or a receipt and a goods issue's reversal, wait for
  one another and the second is judged on what the first left
  (`TestCustomerReturnsAtOnce`, `TestCustomerReturnsAtOnceInTwoPlants`);
  then the stock, batch stock and serial numbers, as any posting. The
  sales order's row is not locked: a goods issue of the same order holds
  the valuations and then waits for it, and nothing the receipt reads of
  it changes once it is billed. No lock is taken the other way round:
  the goods issue and its reversal take delivery, valuations, stock,
  then order and never the receipts' lock; the receipt returns order,
  receipts' lock, valuations, stock.
- **The receipt's date** stays T85b's: any day up to the company's
  today, also one before the goods issue (T85b default 3); the 653 posts
  on it, so its cost of sales counts in that period. Refusing a date
  before the goods issue is not built (listed for the product owner).
- **Delivered partly by hand.** An order item delivered in part by a
  goods issue and in part by hand (before S2b1) takes back at most what
  the goods issue delivered; its hand-delivered rest is refused (422
  `sales.exceeds_issued_quantity`) rather than valued at the price,
  which would mix two bases in one item. Such items predate goods
  issues; accepted, listed for the product owner.
- **The movement type list** of the contract's open enumerations gains
  `653` at its end, after `702`, so the values listed before keep their
  places (an open enumeration, ADR-0041); the order carries no meaning.
- **What is recorded.** `sales.return_receipt_posting` names the 653,
  once per receipt and once per document, with the company's currency;
  `sales.return_receipt_item_cost` each stock item's cost (both
  insert-only, as the receipt is). The receipt (`ReturnReceipt`) gains
  `material_document_id`, `_number` and each item's `cost`;
  ReturnReceived carries them (null for a receipt of other items), and
  MaterialDocumentPosted is published for the 653.
- **Cost of sales by segment.** `Orders.Segments` takes each received
  item's cost off its order item's segment on the receipt's date, as a
  reversal's on its own (S2b3); one of an order in another currency is
  left out and counted in `foreign_currency_documents`
  (`TestProfitabilityCostOfSalesReturned`).
- **Unchanged.** The credit memo for the return is the credit memo
  request's, as before (T85c, T85d): revenue and receivables are not
  touched by the receipt, and a point-in-time revenue obligation keeps
  its deliveries. The consumption the demand forecasting and count
  planning agents read (201, 601, 643 and their reversals) does not
  count a 653 (whether SAP's consumption statistics count a customer
  return is on the specialist list). The count planning agent's never
  list gains `confirmReturnReceipt`, which now posts a goods movement;
  the demand forecasting agent's held it already.
- **Tracked materials**, as supret's return to the supplier (S1e2) and
  the goods issue (S2f2, S2g2): a batch-managed material's item names
  the batch it goes back to by number, one of the material's (422
  `inventory.batch_required`, `inventory.batch_invalid`), and a
  serial-managed one the serial number of each unit, none in stock (409
  `inventory.serial_in_stock`); that a serial number was delivered to
  this customer is not checked (Later).
- **With S1e2's returns to the supplier** (batch 98S integration). The
  two lanes widened the same checks on `inventory.material_document`:
  000504 runs after S1e2's 000502 and 000503 and lists 122 and 123 beside
  653 in every check it rewrites, and its down restores 000503's lists,
  validated, so reverting S2b4 leaves a 122 taken
  (`TestMovementTypesOfCountAndShipping`). The contract's enumerations
  list 122 and 123 where S1e2 put them and 653 last. A serial number a
  customer returned is in stock again and issued again by the next
  delivery (`TestReturnedSerialIssuedAgain`); one S1e2 returned to the
  supplier is out of stock until its 123 (`TestSupplierReturnTracked`).
  The valuation, availability, counts due and ABC analysis after both
  returns: ADR-0082 As built S1e2 (`TestReturnsBothWays`). The
  walkthrough step takes step 147's washer as `M10_WASHER`, since step
  152 (S2k2a's) sets `WASHER` to its own washer.

**S2b5** (lane partgi, 2026-11-28; migration 000508; walkthrough step
143, `goods_issue_partial`): a partial goods issue of a delivery, the
first item of the leaf "later: goods issue variants" left by S2b3
(plan-supply-chain.md §S2b5). Decided by default while building (listed
for the product owner):

- **Its own operation.** `postOutboundDeliveryPartialGoodsIssue` names
  what it issues of each item (any material; a batch-managed one once
  per batch, a serial-managed one with its units' serial numbers, as
  S2f2 and S2g2's body does), at most what is picked of the item and no
  earlier partial goods issue took (422 `shipping.exceeds_picked_quantity`).
  `postOutboundDeliveryGoodsIssue` is unchanged for a delivery without
  partial goods issues; after them it issues what is picked and they did
  not take (a tracked item's entries add up to that) and closes the
  delivery, so the delivery's `material_document_id`, `goods_issue_date`,
  `cost_of_goods_sold` and its items' `cost` stay that goods issue's,
  and each partial goods issue's are its own (`partial_goods_issues`).
  One refusal's order changed: every entry is checked for its item,
  quantity and unit before an entry of an item managed in no batches is
  refused (`shipping.item_not_tracked`), so an entry with both faults is
  now answered `shipping.invalid_quantity`.
  SAP posts a delivery's goods issue once, a partial shipment being a
  delivery split or a changed delivery quantity (from memory; specialist
  list): the closing goods issue keeps that shape for a consumer reading
  the delivery as before.
- **How the rest ends.** By the goods issue, which also gives back to
  the order what is not picked, as S2b1 does. A partial goods issue that
  would issue all that is picked and not issued is refused (422
  `shipping.issues_whole_delivery`), so something picked is always left
  for the goods issue, which can close the delivery as it could before
  (review round 1). Closing a delivery short when nothing
  picked is left to issue (the goods issue answers 409
  `shipping.nothing_picked`) is S2b6's (below); deleting a delivery
  stays Later (S2b3 As built).
- **Postings.** Each partial goods issue is a 601 of its own through
  `inventory.Endpoints.IssueForDelivery`, at the valuation's price as any
  goods issue (no new money rule), and a sales delivery of its own
  through `sales.Endpoints.Issue`, which gives what it issued back from
  the delivery's hold and delivers it with its cost; `sales.delivery`
  names a material document once (`delivery_material_document_once`,
  in place of one goods issue per outbound delivery). Billing is
  unchanged: it bills what is delivered and not billed, so a bill after
  the first partial goods issue bills that issue's quantity; cost of
  sales by profitability segment and the customer returns' cost (S2b4)
  read each issue's sales delivery as before.
- **Reversal.** `reverseOutboundDeliveryPartialGoodsIssue` names the
  issue (`goods_issue_no`; 422 `shipping.unknown_goods_issue`) and
  reverses it once (409 `shipping.goods_issue_reversed`) by a 602 through
  `ReverseForDelivery`, and its sales delivery through
  `sales.Endpoints.ReverseIssue`, which now finds the sales delivery by
  the 601 it reverses (`IssueReversal.IssueDocumentID`; 409
  `sales.delivery_billed` as before). Its quantity is open on the order
  again, not held by the delivery again, as S2b3's reversal gives the
  whole delivery's back: the delivery's `open_quantity` counts every
  partial goods issue, reversed ones included. It is allowed whatever
  the delivery's status, before or after its goods issue and that
  issue's reversal, and moves the delivery's version alone
  (`outbound_delivery_issued_fixed` admits a version-only move).
  `reverseOutboundDeliveryGoodsIssue` reverses the closing goods issue
  alone. Locks are taken as the goods issue and its reversal take them:
  the delivery, the valuations and stock, the order, then the
  availability locks.
- **Picking after a partial goods issue.** An item is picked at least
  what partial goods issues took of it (422
  `shipping.below_issued_quantity`); what is picked and not issued is
  what the pick holds against the stock. Picking back down to what the
  partial goods issues took can still leave nothing for the goods issue
  to issue: closing short (S2b6) is the remedy. A warehouse system's
  confirmation picks every item it does not report at 0, so after a
  partial goods issue by hand it is refused for such an item (with the
  WMS-reported partial goods issue, Later).
- **Reversing a 601 by hand.** `reverseMaterialDocument`'s refusal of a
  delivery's 601 (409 `inventory.reverse_goods_issue`) names both
  reversals, the goods issue's and a partial goods issue's by its number
  (review round 1).
- **Limits.** A delivery takes 999 partial goods issues (409
  `shipping.partial_issues_exhausted`). Trade compliance holds a partial
  goods issue as the goods issue (S2s); an order blocked for credit since
  is refused by sales as before.
- **People only.** Both operations are human-only with the goods issue's
  permission; the count planning and demand forecasting agents' never
  lists gain both. A warehouse system's confirmation (S2q) still reports
  the whole goods issue: a WMS-reported partial goods issue is Later.
- **With S1c2, S2b4 and S2k3** (batch 100S integration). A partial goods
  issue names no movement reason and is not refused for one when the
  tenant requires reasons (ADR-0082 As built S1c2). A customer's return
  of a delivery issued in parts takes back what the parts issued and were
  not reversed, at their cost (S2b4's `issueBases` reads each partial
  goods issue's sales delivery; `TestReturnAfterPartialGoodsIssues`). The
  planning run's demand by day (sales' `PlantRequirementsDue`, ADR-0084
  As built) counts what is still to be delivered after a partial goods
  issue and the whole order again after its reversal
  (`TestDemandAfterPartialGoodsIssue`). A partial goods issue of a
  batch- or serial-managed material names its batches and serial numbers
  per part, and its reversal gives them back
  (`TestPartialGoodsIssueTracked`). A warehouse system's confirmation
  that leaves out an item a partial goods issue took from is a tracker
  fix (src review:batch100).

**S2a2** (lane podproof, 2026-11-28; migration 000515; walkthrough step
143, `goods_issue_partial`): a proof of delivery confirmed by a person,
one item of the leaf "later: delivery variants" (plan-supply-chain.md
§S2a2). What a delivery recorded after its goods issue before: its
status (`goods_issued`, or `goods_issue_reversed`), the goods issue's day
and 601, its partial goods issues, a transport system's shipment (S2r:
number, carrier, freight cost) and its trade compliance; nothing named
received or delivered, and no carrier's confirmation of delivery.
Decided by default while building (listed for the product owner):

- **Its own operation.** `confirmOutboundDeliveryProofOfDelivery`
  (`If-Match`; SAP VLPOD, from memory, specialist list) names the day the
  customer received the delivery, from its goods issue's day to the
  company's date today (422 `shipping.invalid_received_date`), who signed
  for it if given (1 to 80 characters, not white space alone: 422
  `request.validation_failed`, batch 102S integration), and the items
  received other than as issued; an item not named is received as
  issued. A second call
  corrects it, replacing it in full (audit action
  `correct_proof_of_delivery`, keeping `proof_of_delivery_before`); the
  proof names who recorded it last and when, their name as then. The
  delivery's write permission (`shipping.delivery.write`): a sales or
  shipping clerk's record, not a posting, so no permission of its own.
- **As a whole.** Only a goods-issued delivery is confirmed (409
  `shipping.goods_issue_not_posted` while `created`, its partial goods
  issues included; `shipping.goods_issue_reversed` once reversed): the
  customer's receipt is of the delivery, as SAP confirms a delivery's
  proof of delivery (from memory). An item's issued quantity is what the
  goods issue and the partial goods issues not reversed issued of it,
  stored with the proof (`issued_quantity`).
- **Quantities and reasons.** Received from zero to what was issued (422
  `shipping.exceeds_issued_quantity`; a surplus is not a proof of
  delivery); a reason exactly when less (422
  `shipping.difference_reason_required`,
  `shipping.unexpected_difference_reason`) from a small fixed open list,
  `short` and `damaged` (422 `shipping.unknown_difference_reason`), not
  S1c2's configured movement reasons: those are per movement type, and a
  proof of delivery is no goods movement. The database holds the same
  rules (`outbound_delivery_proof_item_received_check`,
  `_reason_check`, `_difference`).
- **Names at rest.** The signer's name is kept
  (`outbound_delivery_proof.signed_by_name`), declared in the personal
  data inventory as the customer's personal data, linked by the proof's
  `customer_id` (the delivery's, `outbound_delivery_proof_delivery_fkey`
  on the delivery's new key `outbound_delivery_customer_once`), as
  collections' contact names are; the recorder's as the other names
  kept as acted (`recorded_by_name`). Neither is on the event or the
  audit record: OutboundDeliveryChanged's `proof_of_delivery` gives the
  day, `recorded_by` by id and the items. A deletion run blanks the
  partner context's data only, so the signer's name stays, as a
  collections contact's does (for the product owner).
- **Nothing posted.** No stock moves, no journal entry, no return, credit
  memo or claim; billing bills what is delivered as before and revenue
  recognition is untouched. Billing or revenue held until the proof of
  delivery is a money rule, left to the product owner (Later).
- **Reversals after it.** Once a proof is recorded, the goods issue's
  reversal and every partial goods issue's are refused (409
  `shipping.proof_of_delivery_recorded`), under the delivery's row lock
  both take first, and by the database (`outbound_delivery_proof_kept`):
  what the customer sends back after confirming receipt is a return
  (S2b4). There is no way to remove a proof; a correction changes it.
- **People only.** Human-only; the demand forecasting agent's never list
  gains the operation (it holds every write of deliveries); the count
  planning agent's covers goods movements, which this is not.
- **Later** (the leaf): a proof reported by a carrier or transport
  system, billing and revenue by proof of delivery, a difference raising
  a return, credit memo or claim, proof of delivery required per
  customer.
- **With the batch's other slices** (batch 102S integration, decided
  by default): a delivery taking an order's first schedule line (S2j3)
  is confirmed as any other, and the later line is delivered on its day
  all the same (`TestProofOfFirstScheduleLine`). A customer's return
  against a delivery issued in parts and confirmed received short is of
  what was issued and billed, the reported shortfall not limiting it
  (`TestReturnAfterProofOfPartialGoodsIssues`): the difference is the
  customer's report, and turning it into a return, credit memo or claim
  is Later (the leaf). A list of deliveries filtered by whether a proof
  is recorded is Later too (src review:batch102).

**S2b6** (lane delshort, 2026-11-30; migrations 000528, 000529;
walkthrough step 143, `goods_issue_short`): closing a delivery short,
one item of the leaf "later: goods issue variants" left by S2b5
(plan-supply-chain.md §S2b6). What was there: after partial goods
issues a delivery stayed `created` holding the rest on the order until
its goods issue issued what was picked and gave back what was not; a
delivery picked down to what its partial goods issues took had nothing
for the goods issue (409 `shipping.nothing_picked`) and held the rest on
the order for good. Nothing cancelled, deleted or reduced a delivery,
and deliveries carry no reason. Decided by default while building
(listed for the product owner):

- **Its own operation and status.** `closeOutboundDeliveryShort`
  (`If-Match`; SAP's delivery quantity reduced to what was picked and
  issued, VL02N, from memory, specialist list) ends the delivery
  `closed_short` on the company's date today (`closed_short_date`), not
  `goods_issued`: it has no goods issue, material document or cost of
  its own, so `goods_issue_date`, `material_document_id` and
  `cost_of_goods_sold` stay absent (the read now gives them when a goods
  issue was posted, not for any status other than `created`). Its items'
  quantities are kept as delivered; `open_quantity` is zero. The goods
  issue's permission (`shipping.goods_issue.post`): closing short ends
  the delivery in the goods issue's place.
- **When.** Only a delivery `created` (409 `shipping.goods_issued`,
  `shipping.goods_issue_reversed`, `shipping.closed_short`), with
  something issued by a partial goods issue not reversed (409
  `shipping.nothing_issued`: a delivery nothing was issued of is not
  closed short; cancelling or deleting one is Later), and nothing picked
  that its partial goods issues did not take (409
  `shipping.picked_not_issued`, naming the first such item: its goods
  issue issues that, or the clerk picks down to what was issued first, as
  SAP reduces the delivery quantity to the picked quantity, from memory).
  Picking down and closing in one call is Later.
- **The rest back to the order.** By the rule a goods issue gives back
  what is not picked (S2b1): `sales.Endpoints.CloseShort` writes, under
  the order's lock, a negated `sales.delivery_assignment` per order item
  for what the delivery still held (its quantity less what its partial
  goods issues took, reversed ones included, whose quantity went back to
  the order when reversed), so the item's `in_delivery_quantity` falls by
  it and it is open again for another delivery. No new allocation,
  confirmation or billing rule: the confirmation and schedule lines are
  unchanged, the availability check reads the order as it reads it after
  a goods issue's give-back, and a credit block does not stop it (it
  ships nothing). Billing bills what was delivered, the partial goods
  issues' sales deliveries, as before (`TestCloseShort`). Audited on the
  order (`sales.sales_order.close_delivery_short`, naming the delivery
  and the quantities) as the delivery's taking is (`ship`); no sales
  event, as none is for a delivery's taking.
- **Postings.** None: no stock moves and no journal entry; the partial
  goods issues' 601s stay as posted.
- **After it.** The delivery changes no more (pick, goods issue, partial
  goods issue, trade compliance release, the goods issue's reversal and
  closing again: 409 `shipping.closed_short`), but for its shipment, its
  partial goods issues' reversals (each quantity open on the order again,
  as S2b5 decided, the delivery staying `closed_short`) and its proof of
  delivery, confirmed as a goods-issued delivery's (S2a2), received on
  or after its last partial goods issue's day not reversed, the goods of
  a reversed one having come back (`lastIssued`; the database's
  `outbound_delivery_proof_issued` widened), and refused once every
  partial goods issue is reversed (409 `shipping.nothing_issued`: nothing
  issued is received; review round 1). The database
  holds the status and day together (`outbound_delivery_closed_short`)
  and, through the existing triggers, the delivery, its items and its
  partial goods issues fixed once it is no longer `created`.
- **No reason.** Deliveries carry no reason code or text, and closing
  short posts no goods movement, so S1c2's movement reasons do not
  apply; a reason for the shortfall is Later. The audit record names the
  quantities returned to the order.
- **Locks.** The delivery's row lock, then the order's (sales' `order`
  FOR UPDATE), as the goods issue takes them; the assignments' foreign
  key to the order item takes its key share after the order's lock, as
  a goods issue's give-back does. An order change takes the order's lock
  and no delivery's, so no writer takes them the other way round.
- **People only.** Human-only; the demand forecasting agent's never list
  gains it (it holds every write of deliveries); the count planning
  agent's covers goods movements, which this is not. A warehouse system
  reporting a delivery closed short is Later.
- **Integration (batch 106S)**: a delivery whose rest cannot be issued
  because its batch expired (ADR-0082 As built S2f3) is closed short as
  any other: the clerk picks it down to what was issued, then closes it
  (`TestCloseShortOfAnExpiredRest`). The rest back on the order keeps the
  confirmation it had, as what a goods issue gives back keeps it, and a
  later change of the requested date checks it again as any open item,
  never moving the promise later (`TestRecheckAfterCloseShort`). Billing
  and the proof of delivery as the lane's tests state them
  (`TestCloseShort`, `TestCloseShortProofOfDelivery`).

**S2b7** (lane delcancel, 2026-12-01; migrations 000547, 000548;
walkthrough step 143, `goods_issue_cancel`): cancelling a delivery
nothing stands issued of, one item of the leaf "later: goods issue
variants" left by S2b6 (plan-supply-chain.md §S2b7). What was there: a
delivery created by mistake, or no longer wanted, held its quantities on
the order until its goods issue; closing short needed something issued
(409 `shipping.nothing_issued`), and a goods issue's reversal leaves the
delivery `goods_issue_reversed`, its quantities already back on the
order. Decided by default while building (listed for the product owner):

- **Its own operation and status.** `cancelOutboundDelivery` (`If-Match`,
  a required reason in `ReasonInput`; SAP's delivery deleted before its
  goods issue, VL02N, or after the goods issue's reversal, VL09, from
  memory, specialist list) ends the delivery `cancelled` on the
  company's date today (`cancelled_date`) with the reason
  (`cancellation_reason`). It is kept, never deleted, for its audit trail
  and document flow (the sales order's audit names it); deleting a
  delivery is Later. The goods issue's permission
  (`shipping.goods_issue.post`), as closing short and the goods issue's
  reversal, the delivery's other state changes, use it.
- **What "nothing issued" is.** A delivery `created` with no partial goods
  issue not reversed (409 `shipping.partly_issued`, naming the first: it
  is reversed first, or the delivery is closed short). A goods-issued
  delivery is refused (409 `shipping.goods_issued`: its goods issue is
  reversed instead), and one whose goods issue is reversed too (409
  `shipping.goods_issue_reversed`): the reversal already gave its
  quantities back to the order and it changes no more, so it needs no
  cancellation. A delivery closed short (409 `shipping.closed_short`) or
  cancelled (409 `shipping.cancelled`) is refused. Billed: billing bills
  what goods issues delivered, and a partial goods issue billed is not
  reversed (409 `sales.delivery_billed`), so a delivery nothing stands
  issued of has nothing billed (`TestCancelAfterPartialGoodsIssues`).
- **The reason.** Free text, as a sales order's cancellation's: deliveries
  have no configured reason list and the plan asks for none. Not white
  space, at most 2000 characters (`ReasonInput`; the database's
  `outbound_delivery_cancellation_reason_check`). It is on the read, the
  event and the audit record, as the order's cancellation reason is,
  and, as that one is, it is not an entry of the personal data inventory
  (`records.Inventory`, ADR-0079 §9), the order's cancellation reason's
  treatment (batch 109S's integration).
- **The quantities back to the order.** As closing short gives them back
  (S2b6): `sales.Endpoints.CancelDelivery` (sharing `giveBack` with
  `CloseShort`) writes, under the order's lock, a negated
  `sales.delivery_assignment` per order item for what the delivery held
  (its quantity less what its partial goods issues took, reversed ones
  included, whose quantity went back to the order when reversed), so the
  item's `in_delivery_quantity` falls by it and it is open for another
  delivery. No new availability rule: a delivery's taking changed no
  confirmation or schedule line, so they stand as before it
  (`TestCancel`); a credit block does not stop it, as it ships nothing.
  Audited on the order (`sales.sales_order.cancel_delivery`); no sales
  event, as none is for a delivery's taking.
- **Picked and reserved.** Picking reserves nothing (S2a), so nothing is
  released; the picked quantities stay on the cancelled delivery as
  recorded.
- **Postings.** None: no stock moves and no journal entry; reversed
  partial goods issues stay as posted.
- **After it.** The delivery changes no more: pick, goods issue, partial
  goods issue and its reversal, closing short, the goods issue's
  reversal, the trade compliance release, a trade compliance service's
  answer and the proof of delivery are refused (409
  `shipping.cancelled`); a transport system's shipment is still recorded
  (S2r: whatever the status, freight may be due), as for a delivery
  closed short. `listOutboundDeliveries` with `status=created`, the open
  deliveries, leaves it out; the warehouse exchange sends a delivery
  once, at its first version, so nothing is sent on its cancellation (a
  warehouse system's cancellation is Later). The database holds the
  status, day and reason together (`outbound_delivery_cancelled`),
  refuses the status while a partial goods issue stands
  (`outbound_delivery_cancelled_unissued`), and, through the existing
  triggers, the delivery, its items and its partial goods issues fixed
  once it is no longer `created`.
- **Locks.** The delivery's row lock, then the order's, as closing short
  and the goods issue take them; no new lock order
  (`TestCancelRacesGoodsIssue`: a cancellation and a goods issue at once,
  the second refused on what the first left).
- **People only.** Human-only (`x-agent: false`); the demand forecasting
  agent's never list gains it (it holds every write of deliveries, its
  test's `OutboundDelivery` pattern requires it); every other agent's
  tools are reads and its own proposal.
- **Published.** OutboundDeliveryChanged gains `cancelled_date` and
  `cancellation_reason` (not required, ADR-0041), its status `cancelled`.

**S2b8** (lane shortreason, 2026-12-02; migration 000560; walkthrough
step 143, `goods_issue_short` with `shortfall_reasons`): closing a
delivery short with a reason for the shortfall, one item of the leaf
"later: goods issue variants" (plan-supply-chain.md §S2b8). Decided by
default while building (listed for the product owner):

- **The list.** The nearer of the two neighbours is sales' rejection
  reasons (T78f), a configured list, rather than the cancellation's free
  text (S2b7): a shortfall, like a rejected rest, is a reason a report
  groups by. So the tenant's configuration gains
  `shipping.shortfall_reasons` (`config.Shipping`), each a code (1 to 10
  capitals, digits or underscores) and a description (1 to 80
  characters), checked by the rejection reasons' own validation
  (`validator.reason`), at most 100, changed by a governed change request
  at tier 2 (a description at tier 1), as rejection reasons are. As
  batch 108F's contact outcomes do (T76k, in flight), a reason is never
  removed once activated: it is retired (`active: false`), keeps its code
  on the deliveries closed short with it and may be made active again; a
  configured list keeps at least one active reason. None is shipped (SAP
  ships none either, from memory, specialist list).
- **Required or not.** As the cancellation requires its reason, a tenant
  that configures shortfall reasons names one when closing short (422
  `shipping.shortfall_reason_required`); a tenant that configures none
  closes short as before S2b8, without a reason, so no behaviour changes
  without configuration, and any code it sends is unknown. An unknown
  code is 422 `shipping.unknown_shortfall_reason`, a retired one 422
  `shipping.shortfall_reason_retired`, each naming `reason_code`; the
  reasons are read from the active configuration before the delivery's
  lock, as a rejection reads its reasons.
- **The note.** Optional free text, not white space (422
  `request.validation_failed` naming `note`), at most 2000 characters, as
  the cancellation's reason; a tenant without reasons may give a note
  alone. It has the cancellation reason's personal data treatment
  (batch 109S): kept with the delivery and its audit record, not an
  entry of the personal data inventory, and it is on no event.
- **What is kept.** The delivery keeps the code, the description as it
  was then and the note (`shortfall_reason_code`, `shortfall_reason`,
  `shortfall_note`; the database's `outbound_delivery_shortfall_reason`,
  only on a delivery `closed_short`), so a later change of the
  configuration changes no delivery closed before; they change no more
  after (000508's `outbound_delivery_open` compares the whole row). The
  read gives all three, `listOutboundDeliveries` filters by
  `shortfall_reason_code`.
- **Audit and event.** The delivery's audit record names the code, the
  description and the note; the order's (`close_delivery_short`) names the
  code and description, where the cancellation's names the delivery's
  end, as why its rest came back (`sales.ShortClosure`'s two new fields,
  nil for a cancellation). OutboundDeliveryChanged, which carries the
  cancellation's reason text, gains `shortfall_reason_code` alone (not
  required, ADR-0041): the description, which the configuration can
  change, and the note stay on the delivery's read.
- **People only.** No new operation: `closeOutboundDeliveryShort` takes
  an optional body, so the demand forecasting agent's never list, which
  names it, is unchanged. No warehouse system closes a delivery short
  today (S2b6's Later), so no integration field is added.
- **Later:** reasons analysed in analytics; a warehouse system's closing
  short with a reason.

### V433 A return receipt valued at the delivery it returns (2026-12-20)

**V433** (lane retval, 2026-12-20; migration 000623; product owner's
approved variants, 2026-12-02 and 2026-12-20). Closes "a receipt naming
the delivery it returns, at that delivery's cost" of S2b4's Later.

- **What it adds.** A return receipt's item received into stock may name
  the delivery it returns (`ReturnReceiptItemCreate.delivery_id`, the
  sales order's delivery as `listSalesDeliveries` gives it); the receipt's
  item gives it back with its number (`delivery_id`, `delivery_no`), and
  ReturnReceived's item `delivery_id` (not required, ADR-0041). An item
  naming none is valued as S2b4 values it.
- **Valuation (settled by S2b4, decided by default).** S2b4 values a
  return at what its goods issue took out, the cost of goods sold getting
  back what it was debited; with the delivery named, "its goods issue" is
  that delivery's: the item takes its share by quantity of what that goods
  issue took of the order item, less what earlier receipts naming it took
  back, rounded half away from zero, the last the remainder, as S2b4
  shares an order item's goods issues. The 653 values the line at that
  cost as before (at a moving price the stock takes it, at a standard
  price the rest goes to the price difference account), so no new
  valuation rule: what changes is which goods issue's cost. SAP values a
  returns delivery with reference to the outbound delivery at that
  delivery's cost of goods sold, from memory (specialist list).
- **Two pools kept in step (decided by default; a money rule, for the
  product owner and the specialist).** A named item counts as given back
  of its order item too, so an item naming none afterwards takes its
  share of what is left of the order item's goods issues together. An
  unnamed item takes the average, a named one its delivery's actual cost,
  so the two pools part: a named item therefore takes at most what is
  left of its order item's cost, and the order item's last returned
  quantity, named or not, takes all that is left of it. The order item's
  cost of goods sold so gets back exactly what it was debited, never more;
  a named item after unnamed ones may take less than its delivery's cost
  (review round 1 found the uncapped rule could credit the cost of goods
  sold more than it was debited).
- **Refusals.** A delivery of another order or order item, or one a
  person confirmed (no goods issue, so no cost), is 422
  `sales.invalid_returned_delivery` naming `items[i].delivery_id`; one
  whose goods issue is reversed, 409 `sales.returned_delivery_reversed`;
  beyond what it delivered and is not back, 422
  `sales.exceeds_delivered_quantity` naming `items[i].quantity.value`,
  after the order item's own check (422 `sales.exceeds_issued_quantity`);
  on an item not received into stock, 422 `sales.return_not_stocked`
  naming `items[i].delivery_id`. The database keeps the same rule
  (000623's trigger).
- **Its goods issue stays (decided by default).** A goods issue a return
  receipt names is not reversed (409 `sales.delivery_returned`, on both
  `reverseOutboundDeliveryGoodsIssue` and the partial goods issue's
  reversal): its goods came back at its cost, and the receipt has no
  reversal yet (V432), as procurement refuses a receipt's reversal while
  returns naming it stand (V376).
- **Locks.** A receipt naming a delivery and a reversal of its goods
  issue wait for one another on the outbound delivery's returns' lock (an
  advisory lock, `sales.returned_delivery`; the delivery's row is
  insert-only and takes no row lock). Both take it before anything of
  inventory's: the receipt right after its sales order's receipts' lock
  (`holdNamed`), the reversal through sales' `HoldReturns`, which shipping
  calls before inventory's 602 locks valuations and stock and numbers its
  document and entry. Taken after those, a receipt into another plant
  than the delivery's held the delivery and waited for the number range
  the reversal held, which waited for the delivery (review round 1); now
  neither holds anything the other waits for before it, and
  `TestCustomerReturnOfADeliveryRacesItsReversal` runs the two at once.
  `ReverseIssue` takes it again (`notReturned`) before it reads the
  receipts naming the delivery.
- **Operations:** none added. **Walkthrough:** step 166
  (`return_into_stock_of_delivery`).
- **Later:** naming the delivery when the returns order is created; a
  warehouse system's return receipt naming it.

### V432 A return receipt reversed (2026-12-21)

**V432** (lane retval, 2026-12-21; migrations 000624 and 000625; product
owner's approved variants, 2026-12-02 and 2026-12-20). Closes "the 653's
reversal" of S2b4's Later.

- **What it adds.** `reverseReturnReceipt` (`POST
  /v1/returns-orders/{id}/receipts/{receipt_id}:reverse`, permission
  `sales.return.receive`, human-only) reverses a wrong return receipt,
  once, at the returns order's version the caller read (`If-Match`): what
  it received is no longer received of the returns order's items (the
  database takes it off and moves the returns order's version, 000624's
  trigger, as 000307's adds it), so a new receipt takes it again. The
  receipt gives back `reversal_date` and, of one into stock,
  `reversal_material_document_id` and `_number`; the answer's `ETag` is
  the returns order's new version. Audited
  (`sales.return_receipt.reverse`), published as ReturnReceiptReversed
  (new, not a webhook event) and, for one into stock, MaterialDocumentPosted.
  The reversal is a row of its own (`sales.return_receipt_reversal`,
  insert-only); the receipt is never changed.
- **Valuation (settled by ADR-0082 §7; no new rule).** A receipt into
  stock is reversed by a material document of movement type `654`
  reversing its `653` (inventory's `ReverseForReturn`), posted as every
  reversal is: on the company's date today, its lines the 653's negated,
  each taking out of stock the value its 653 line put in (at a standard
  price changed since, the difference on the price difference account;
  at a moving price the stock gives up that value), in one WA entry
  debiting the cost of goods sold again; the stock must still hold it
  (409 `inventory.insufficient_stock`). The 654 is mapped to the cost of
  goods sold as the 653 is. The cost the receipt took back is then no
  longer given back of its order item or of the delivery it names
  (`issueBases`, `deliveryBases` and 000624's version of 000623's trigger
  leave reversed receipts out), so a later receipt takes it back again
  and the pools stay as V433 keeps them. SAP reverses a 653 by a 654,
  from memory (specialist list).
- **Refusals.** A receipt reversed already is refused (409
  `sales.receipt_reversed`); one of another returns order is not found.
  A receipt whose quantities credit memo requests neither rejected nor
  cancelled (V307, since batch 145) credit beyond what then stays
  received is refused (409 `sales.receipt_credited`, decided by default:
  the credit is declined, or once posted cancelled, first, as a billed goods issue is cancelled before its reversal, S2b3);
  so that a request and a reversal never both pass, `RequestCredit` now
  reads the returns order under its row lock, which the reversal takes
  too (`TestReturnReceiptReversalRacesACredit`), before the sales
  order's: receipts take the returns order's lock before inventory's, and
  goods issues inventory's before the sales order's, so taking it after
  the sales order's would close a cycle (review round 1).
  The 654 is no person's to reverse (409
  `inventory.cannot_reverse_reversal`), and the 653 is reversed only
  through its receipt (409 `inventory.reverse_customer_return`).
- **Its delivery.** A goods issue a reversed receipt named is no longer
  held by it (`notReturned` leaves reversed receipts out), so it may be
  reversed when nothing else stops it.
- **Locks.** The returns order's row, then, for a receipt into stock, the
  sales order's receipts-into-stock lock (`sales.return_stock`), then
  inventory's, the order a receipt takes them in; the reversal takes no
  outbound delivery's lock, as it only frees a delivery.
- **Operations:** one added (`reverseReturnReceipt`). **Walkthrough:**
  `return_receipt_reversed` in `step_return_into_stock`.
- **Later:** a reversal of part of a receipt; a reversal dated other than
  today; a warehouse system's reversal.


**V400** (lane picking, 2026-12-21; migration 000639; walkthrough step
196, `step_picking_tracked`): batches named at picking, the item
"batches named at picking" of the leaf "later: batch variants" (approved
list V400, product owner 2026-12-02 and 2026-12-20). S2f2 named a
delivery's batches at its goods issue only, saying picking records
quantities alone so that no pick could leave delivery state stale; this
adds the naming at picking as an option and keeps that property by
numbering each pick. Decided by default while building (listed for the
product owner):

- **An option of the pick, not a requirement.** `pickOutboundDelivery`'s
  item takes optional `lines`: for an item of a batch-managed material,
  one line per batch (SAP's batch split items of a delivery, from
  memory), each a quantity in the item's unit and the batch by number.
  An item picked without lines is named at the goods issue as before
  (S2f2), so no client changes. Lines on an item of another material are
  refused (422 `shipping.item_not_tracked`, the code the goods issue uses
  for the same fault), and so are lines on an item of a material with a
  serial number profile as well as batches (review round 1): its goods
  issue names its units' serial numbers too, which a line does not carry
  until V415, so the pick stores nothing its goods issue could not use.
  A warehouse system's reported goods issue re-picks each item it reports
  without lines, dropping any a person named, so such an item is refused
  there as before (S2q).
- **What the lines name.** What the pick leaves to issue: the item's
  picked quantity less what its partial goods issues took (S2b5), which
  is what the goods issue issues of it; they add up to that exactly (422
  `shipping.pick_quantity_mismatch`). Each line is more than zero in the
  item's unit (`shipping.invalid_quantity`, `shipping.unit_mismatch`),
  an exact quantity of the base unit (`shipping.inexact_quantity`), of
  a batch of the material (`shipping.unknown_batch`), each batch once per
  item (`shipping.batch_repeated`).
- **Checked as a pick is, reserving nothing.** With the delivery's other
  items' lines naming the batch, a line is at most what the storage
  location holds of the batch now, unrestricted
  (`inventory.Endpoints.HeldBatches`, a read without locks; 422
  `shipping.insufficient_batch_stock`), as a pick's quantities are held
  against the location's stock (§5). Quality inspection and blocked
  stock are not picked (S1c3). The goods issue checks each batch again
  under inventory's locks, so a batch emptied since is refused there (409
  `inventory.insufficient_stock`, naming no field of the request, which
  does not name the item; `TestPickBatchesGoneAtIssue`). An expired batch
  is not refused at picking: the expiry check (S2f3) is a posting rule,
  applied at the goods issue where the company checks expiry.
- **The goods issue issues them.** An item whose latest pick named its
  batches and that the goods issue's body does not name issues them, each
  line an entry of the 601 checked as a named entry is (`pickedEntries`).
  The body may still name the item, and then issues what it names: the
  person at the goods issue has the last word, as SAP lets a delivery's
  batch split be changed until the goods issue (from memory). No new code
  is added to the goods issue.
- **Picks numbered, nothing deleted.** The application deletes no row
  (000001's `secure_table`), so the lines are insert-only and each pick
  of an item numbers them anew (`outbound_delivery_item.pick_no`): the
  item's lines are its current pick's. A pick of the item without lines
  drops them (the batches are named at the goods issue again); a partial
  goods issue of the item drops them too (`dropPicked`), since it issued
  part of what they named, and they no longer add up to the rest: the
  rest is named again by a pick or at the goods issue. A partial goods
  issue of another item, and a partial goods issue's reversal, leave them
  (the reversal changes neither the picked quantity nor what the partial
  goods issues took, S2b5). The goods issue keeps them: `picked_lines`
  then says what the pick named, `issue_lines` what was issued.
- **Read and event.** The delivery's item gains `picked_lines` (line,
  quantity in the item's unit, batch by id and number), absent when its
  current pick named none; OutboundDeliveryChanged carries them (not
  required, ADR-0041) and so the pick's audit record. No operation is
  added; the pick stays human-only, and the agents' never lists, which
  name it, are unchanged.
- **Locks.** Unchanged: the pick holds the delivery's row lock and reads
  the stock without locks; the goods issue's order (delivery, valuations,
  stock, batch stock, serial numbers, then order) is unchanged, and a
  partial goods issue moves its items' pick numbers under the delivery's
  lock it already holds.
- **Later:** batch determination (FEFO) proposing the lines; serial
  numbers named at picking (built as V415, below).

**V415** (lane picking, 2026-12-21; migrations 000640 and 000641;
walkthrough step 196, `step_picking_tracked`, extended; approved list
V415, product owner 2026-12-02 and 2026-12-20). V400's lines extend to
serial numbers, as SAP assigns serial numbers to a delivery item at
picking (from memory). Decided by default:

- **One line shape.** A pick line names its quantity, its batch for a
  batch-managed material (422 `shipping.batch_required`; refused for
  another, `shipping.batch_not_allowed`) and its units' serial numbers
  for a serial-managed one (refused for another,
  `shipping.serial_not_allowed`), as a goods issue entry does (S2f2,
  S2g2). A material without batches may take one or more lines without a
  batch. V400's refusal of a batch- and serial-managed material
  (`shipping.item_not_tracked`) is lifted: such an item's lines name both.
- **Whole units, one serial number each.** A line of a serial-managed
  material picks a whole number of units of the base unit and names one
  serial number for each (422 `shipping.serial_count_mismatch`, at the
  quantity for a part of a unit and at the serial numbers otherwise), as
  inventory's posting checks (`inventory.serial_quantity`,
  `inventory.serial_required`); the pick gives one code, as the request
  names both on one line.
- **Checked as a pick is, reserving nothing.** Each serial number is in
  stock at the delivery's storage location now (422
  `shipping.serial_not_in_stock`; inventory's `HeldSerials`, a read
  without locks: one in transit, issued or elsewhere is not) and is named
  once in the delivery's picks: twice in the request, or by the current
  lines of an item the request does not name, is refused (422
  `shipping.serial_repeated`); an item picked anew frees its own. A unit
  issued since the pick, by another document, is refused at the goods
  issue under inventory's lock (409 `inventory.serial_not_in_stock`, no
  field of the request), as a batch emptied since is (V400). Serial
  numbers carry no batch (S2g2), so a line's serial numbers are not
  checked against its batch, as the goods issue does not.
- **Stored sorted.** The line's serial numbers are kept sorted
  (`serial_numbers`, 1 to 1000, a text array as the issue lines'); the
  batch columns become nullable, by id and number together, and a line
  names at least one of the two (checks added NOT VALID in 000640,
  validated in 000641; 000640's down refuses while any line names serial
  numbers). V400's code reads every line's batch, so V400 and V415 ship
  together, never V400 alone on 000640's schema.
- **Unchanged.** The goods issue issues the lines with their serial
  numbers unless its body names the item (`pickedEntries`); a pick
  without lines, or a partial goods issue of the item, drops them; locks,
  the never lists and the operation count are unchanged (no operation
  added). `picked_lines` and OutboundDeliveryChanged gain
  `serial_numbers` (not required, ADR-0041).
- **Later:** serial numbers proposed at picking (oldest first, or by a
  WMS); a WMS-reported pick still names no lines (V400).
