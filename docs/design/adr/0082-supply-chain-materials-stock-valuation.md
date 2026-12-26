# ADR-0082: Supply chain: material master, stock and valuation

**Status:** accepted (scm lane, S1a and S1b, 2026-11-17; decided by
default under ADR-0053 d after the product owner's decision of 2026-11-17
that supply chain joins the current plan; `go-reviewer` had no blocking
finding in round 3). It decides the contexts of the supply chain
foundation and the slices S1a-S1f of `docs/design/plan-supply-chain.md`.
Each slice records what it built under "As built". **The SAP behaviour
named here is stated from memory** (no primary source in the repository);
the plan's "Facts for the specialist" lists it for the SAP specialist.

## Context

Supply chain was outside the required scope of the breadth phase (product
owner, 2026-11-10). On 2026-11-17 the product owner put it into the
current plan. The sales and procurement chains built so far name what is
sold and bought by a free-text key and a description (`item_key`,
`material_key`; `plan-breadth-week2.md`, "Boundaries"), and 03 §3.16
foresaw "a shared `material` master in a future `product` context,
referenced by id from procurement, inventory, sales and manufacturing".

What the design already settles:

- Contexts own their schema; no foreign key leaves a schema (02 §2.1);
  a context reads another through a port the composition root wires, in
  the other's published types (ADR-0001, `internal/layout`).
- ADR-0003 (RLS, `tenant_id` leading every key), ADR-0004 (UUIDv7 ids,
  document numbers from the configuration's number ranges, per company,
  document type and fiscal year), ADR-0005 (no floats), ADR-0007
  (outbox), ADR-0008 (row locks, state guards), ADR-0011 (audit).
- Plants and storage locations exist: tenancy's org units of kind `plant`
  and `storage_location`, a storage location under its plant
  (`parent_id`), each in one legal entity (phase 1, 03 §3.3).
- Master data governance exists for business partners (03 §3.6,
  `internal/partner`): a create or change is a partner change applied
  when its approval request is approved, one pending change per kind, a
  duplicate list on the create change, blocking at once.
- Units of measure are `ref.unit_of_measure` (code, name, dimension).
- Financial effects go through the ledger's posting port alone
  (`ledger.Postings`).

## Decision

### 1. Two contexts: `materials` and `inventory`

- **`materials`** (schema `materials`, `internal/materials`; S1a, S1b): the
  material master and its governance. It imports `approvals` (to open
  requests, as `partner` does), `config` (the company's date) and
  `tenancy` (published types) and nothing else. It is not a leaf: from
  S1c on `inventory`, from S1e `procurement` and from S1f `sales` import
  its published API.
- **`inventory`** (schema `inventory`, `internal/inventory`; S1c-S1e and
  the physical inventory of S2): stock by location, goods movements and
  material documents, valuation and inventory postings. It imports
  `materials`, `ledger` (the posting port and calendar, as `leases`
  does), `config` and `tenancy`.

The name is `materials`, not 03 §3.16's `product`: SAP and the tracker
call the object a material (MARA), and a product master in a later sense
(sales catalogues, configurable products) is not decided here. 03 §3.16 is
updated.

### 2. Published APIs

- `materials.Materials` (S1c, S1e, S1f): a material by id with its
  number, description, base unit, type, status and plants, and whether it
  is usable at a plant (`active` and extended to it); a quantity in one of
  its units converted exactly to its base unit (`Convert`, refused when
  the result is not exact in six decimals).
- `inventory.Movements` (S1e, S2b, S2d): post a goods movement of a
  movement type in the caller's transaction and read its material
  document, for procurement's goods receipt, shipping's goods issue and
  physical inventory's differences.

Each is an interface the caller declares in its own package, satisfied by
the callee's type, as `leases.Lessors` is by `partner.Suppliers`.

### 3. Dependency directions

`materials → approvals, config, tenancy`; `inventory → materials, ledger,
config, tenancy`; `procurement → materials, inventory` (S1e) and `sales →
materials` (S1f). No cycle: neither `materials` nor `inventory` imports
procurement, sales or payables. Procurement's dependency on `inventory`
is the one new direction between existing chains; it is decided here, as
CLAUDE.md asks of a new cross-context import.

### 4. Data model (S1a, S1b)

Every table has `tenant_id` leading its primary key and RLS
(`platform.secure_table`); references to tenancy's org units and to
`ref.unit_of_measure` are by key, with no foreign key out of the schema
but `ref`'s (as every context references `ref`).

- `materials.material` (SAP MARA with MAKT's one description): `number`
  unique in the tenant; `description` (1 to 200 characters);
  `base_uom_code` (ref); `material_type`; `material_group`; `status`
  (`pending`, `active`, `blocked`; `pending` only while a create change
  waits, S1b); `version`; who created and changed it.
- `materials.plant_data` (MARC): the material at a plant, with the
  plant's legal entity kept for the companies a caller may act in.
- `materials.storage_location_data` (MARD without stock): the material
  at a storage location of one of its plants (foreign key to its
  `plant_data`).
- `materials.unit_conversion` (MARM): one row per alternative unit,
  `numerator` and `denominator` integers from 1 to 1,000,000: one
  alternative unit is `numerator / denominator` base units (SAP's UMREZ
  and UMREN, from memory). The base unit has no row.
- `materials.material_change` (S1b): the governed change, as
  `partner.partner_change` is: kind, status, payload, reason, possible
  duplicates, the approval request, numbered `MC` and eight digits per
  tenant by the context itself (as partner changes are, ADR-0004 As
  built review:T73g2).

The material types are an open enumeration of SAP's standard types (from
memory): `raw_material` (ROH), `semi_finished` (HALB), `finished_good`
(FERT), `trading_good` (HAWA), `non_stock` (NLAG), `service` (DIEN). The
material group is a code of 1 to 9 capitals, digits, `-` or `_` (SAP
MATKL's length, from memory), not yet a configured list (Later; since
As built S1a4 both are checked against the configuration's lists once
it has them).

### 5. Quantities and units

Quantities are decimal strings in the API and `numeric(20,6)` in the
database, as procurement's are; never floats. A conversion multiplies by
the numerator and divides by the denominator exactly; a quantity whose
converted value has more than six decimals is refused, never rounded.

### 6. Number ranges

A material's number is drawn from the configuration's number range of
document type `material` of the company the request names
(`legal_entity_id`, one the caller may act in) for the fiscal year of
that company's date today, as every document is numbered (ADR-0004). SAP
numbers materials across the client, not per company code (from memory);
this ERP's ranges are per company and year, so a material is numbered by
the company that creates it and keeps that number wherever it is
extended. The number is unique in the tenant (`material_number_once`).
So that two companies' ranges cannot issue the same number, the
configuration refuses a `material` range that can issue a number another
company's or another year's `material` range issues
(`config.RangeRepeats` with `config.NumberedPerTenant`). No country pack
ships a `material` range: the signed-off packs are not changed here, as
for `lease_contract` and `expense_report` (ADR-0073, ADR-0074); a pack
version that brings one is left to the next pack change.

### 7. SAP behaviour followed, and where it is not

Followed (from memory): the material master's split into general data
(MARA), plant data (MARC), storage location data (MARD) and units
(MARM); the base unit and alternative units with numerator and
denominator; the material types' meanings; the material status blocking
use; governed creation and change as SAP MDG does it for materials, with
a duplicate check before approval; from S1c the movement types and their
reversals (101/102, 201/202, 301/302, 311/312, 501/502, 551/552,
561/562), material documents and stock per storage location; from S1d
price control `S` and `V`, the valuation area being the plant, and the
inventory account determination's split by valuation class.

Not followed:

- **Numbers per company and year** (§6), not across the client.
- **No external number assignment** and no number range per material
  type: one range per company.
- **One description**, in no language; MAKT's languages are Later.
- **Base unit and material type fixed once created** (SAP allows a type
  change through MMAM and refuses a base unit change once stock or
  documents exist; here both are refused from the start, the safer
  default, until a slice needs otherwise).
- **Statuses are three** (`pending`, `active`, `blocked`), not SAP's
  configurable cross-plant and plant-specific statuses with their own
  effects per business process.
- **The approver is the `process_owner` role**, fixed, as invoice
  exceptions' is (`approvals.DefaultExceptionRole`); a configurable role
  or policy is Later.

### 8. Inventory account determination (S1d)

The configuration's account determination (`companies[].account_determination`)
gains keys per valuation class for the stock account (SAP BSX), the
offsetting accounts of issues to consumption, scrapping and initial
entries (GBB with its modifiers), price differences (PRD) and
revaluation (UMB); GR/IR stays the existing key (WRX). The mapping is
stated from memory and built as the safer default (S1d As built); the
SAP specialist is to confirm it.

### 9. Governance (S1b)

As for business partners: creating a material makes it `pending` with a
`create` change; approval makes it `active`; rejection or withdrawal
leaves it `pending`, used nowhere, and no duplicate check finds it (as a
business partner whose create change was rejected, `partner.possibleDuplicates`). A change of an active material is an `update` change applied to
the material when approved, at its version then. Blocking applies at once
without approval; unblocking is a change. One pending change per
material. The create change lists the materials with the same
description, white space and case aside (the possible duplicates); a
create with such a match is refused (409) unless the request confirms it.

## Consequences

- Materials are tenant-wide master data with company-scoped plant data,
  as business partners are with their company data.
- A tenant creating materials needs a `material` range in each company
  that creates them, with prefixes or intervals that do not meet.
- Procurement gains a dependency on `inventory` in S1e.

## Alternatives

- **The material numbered by the context itself, as business partners
  are** (`BP` and eight digits). Rejected: the plan asks for numbers from
  the configuration's ranges, which a tenant governs and SAP migrations
  fill, and partner numbering is the exception ADR-0004's As built names.
- **A tenant-wide number range in the configuration.** Rejected for now:
  it changes every range's key (company, type, year) and the
  configuration context's tables, for one document type.
- **One context for materials and stock.** Rejected: the material master
  is read by procurement and sales, which must not depend on stock
  postings and the ledger they bring.

## As built

### Pilot assumption (product owner, 2026-11-18)

The plan's pilot assumption (`plan-supply-chain.md`, "Pilot relevance")
is confirmed and refined: materials are valued by material type, purchased
ones (`raw_material`, `trading_good`) at moving average and own-produced
ones (`semi_finished`, `finished_good`) at standard price, as SAP practice
is; one plant per physical stock site; production stays outside this ERP
(option A), finished goods received by a `501` at a standard price set by
hand (`:changePrice`) and components issued by a `201`; manufacturing comes
after completion. Nothing of S1a-S1d changes: price control stays the
inventory accountant's choice per valuation, which the pilot's settings
follow by type.

### S1a (2026-11-17)

- Migration 000373: schema `materials` with its outbox and inbox,
  `materials.material`, `.plant_data`, `.storage_location_data` and
  `.unit_conversion` with RLS, `tenant_id` first, the rules of 03
  §3.34 with schema tests (`db/materials_test.go`, the triggers also as
  the owner); the permissions `materials.material.read` and `.write`.
  `materials` is in `outbox.Contexts` and in `internal/layout`, importing
  `config` and `tenancy` only.
- **Nothing is deleted** (000011: no delete grant anywhere). A plant,
  storage location or unit a change takes off a material is marked
  `removed_at`/`removed_by`, the only columns of those rows the
  application updates (with a unit's factors); giving it back clears the
  mark. Decided by default from the platform's rule.
- `POST /v1/materials`, `GET /v1/materials` (number, plant, status, type,
  group; by number), `GET /v1/materials/{id}`, `PATCH /v1/materials/{id}`
  (merge patch, `If-Match`; description, group, status `active` or
  `blocked`, plants and units as whole lists). Writes are human-only
  (`x-agent: false`), the safer default until an agent needs them.
- **Plants by company access.** A material is the tenant's, readable by
  anyone with `materials.material.read`; its plants are shown, and
  replaced by a change, only in the companies the caller may act in, as
  a business partner's company data is (`partner.visible`). A plant of a
  company the caller may not act in stays as it is.
- **Number range.** `config.NumberedPerTenant` names `material`;
  `config.RangeRepeats` refuses a `material` range that can issue
  another company's or year's material numbers. The fixture gives each
  company a prefix of its own (`MA1000-`, `MA2000-`); the walkthrough's
  pilot settings add Maple's `MA` range, and step 40's copy of Maple's
  ranges to company 1000 leaves it out. No country pack ships a
  `material` range: one prefix for every company would repeat across
  the tenant's companies (ADR-0048 As built, the pilot's ranges).
- **Base unit and type** are absent from the change's contract (400) and
  fixed by `material_fixed` as well. A change that would leave the
  material as it is is 422 `materials.nothing_to_change`.
- `MaterialChanged` (`created`, `changed`) names the numbering company and
  every plant by id and code, whatever companies the person who changed it
  may act in; the audit record of a change names the fields changed with
  their values before and after.
- tenancy's published API gains `Unit.ParentID` and `Directory.OrgUnits`
  (the org units by id in one read), so a page of materials reads its
  plants and storage locations once.
- Walkthrough step 122, `step_material`.

### S1b (2026-11-17)

- Migrations 000374 and 000375: `materials.material_change` (numbered
  `MC` and eight digits by the context, kind `create`, `update`, `block`
  or `unblock`, status `pending`, `applied`, `rejected` or `cancelled`,
  applied exactly with `applied_at`, its payload an object and its
  possible duplicates an array, a reason of at most 500 characters, one
  pending per material, `material_change_one_pending`, 409
  `materials.change_pending`); the material status `pending`, widened NOT
  VALID and validated by 000375; `platform.normalized_text`, partner's
  name rule for every context (`TestNormalizedText` holds them equal),
  with the index of the description match; the approval permission
  `materials.change.approve`.
- `POST /v1/materials` creates the material `pending` (`pending_change_id`,
  `pending_change_number`) with its `create` change and approval request
  (object type `material_change`, the fixed role `process_owner`,
  `approvals.DefaultMaterialChangeRole`); approved it is `active`.
  `confirm_duplicate` and `reason` on the request.
- **Duplicates.** The materials of the same description, white space and
  case aside, are listed on the create change, whatever their status, but
  a pending one whose create change was rejected or withdrawn; a match is
  refused (409 `materials.duplicate_description`) unless confirmed. The
  description's advisory lock is taken before the check, so two creations
  at once serialize (`TestDuplicatesAtOnce`). Description matches are
  refused, not only listed (partner lists a name match and refuses only a
  tax number's): a material has no other identifier to match by.
- **PATCH answers 200 with the material**, not 202: in this API a 202
  carries a long-running operation (`TestOperations`), so a pending
  change is named by the material's `pending_change_id`. A change that
  only blocks applies at once (an applied `block` change); one that only
  sets `active` is an `unblock`; any other an `update`. A pending material
  takes no change (409 `materials.invalid_status`).
- **Applying.** An update applies to the material as it is when approved;
  its plants replace those of the companies its requester could act in
  when it was requested (`plant_scope`, kept in the payload with each
  plant's company), whatever the approver's access, and are not checked
  again: they were when requested (`TestApprovalAfterPlantBlocked`). Approving, rejecting or withdrawing a
  decided change is 409 `materials.invalid_status`.
- **Locks.** A request locks the material, then writes the change; a
  decision reads the change, locks the material, then the change (the
  same order), so a request and a decision of one material never wait on
  each other in a cycle.
- **A block wins.** A block applies at once even while a change waits (it
  is an applied change, so `material_change_one_pending` does not refuse
  it), and a change keeps only the fields it changes (`Requested.only`),
  so an update approved after the block leaves it in place
  (review round 1 on S1b; `TestBlockWhileChangePending`).
- **Plants by company access on changes too.** A change's requested
  plants are shown only in the companies the caller may act in, each with
  its company's code and its storage locations by code and name; the
  list's `plant_id` filter matches only such plants (review round 1).
- **Only a creation is checked for duplicates**; a change of the
  description is not (its approver sees it). Planned with the fuzzy
  check of the governance variants.
- Numbering a material change moved, with partner's, to
  `internal/platform/numbering` (review round 1: a helper is not copied).
- `GET /v1/material-changes` (material, kind, status; newest first) and
  `/{id}`, naming the material's number and description and the plants'
  codes. `MaterialChangeChanged` at each step; `MaterialChanged` gains
  `activated`, `blocked` and `unblocked`.
- The web workspace names the object type (`object.material_change`) and
  summarises a material change on a request's page, as for every object
  type approvals decide.
- Walkthrough step 122 extended (each create and change approved by
  Priya) and step 123, `step_material_governance`.

### S1c (2026-11-18)

- Migration 000376: schema `inventory` with its outbox and inbox,
  `inventory.material_document` (SAP MKPF), `.movement` (MSEG: one row per
  stock effect, a transfer's issue and receipt apart) and `.stock` (MARD's
  quantity) with RLS, `tenant_id` first, the rules of 03 §3.35 with schema
  tests (`db/inventory_test.go`, the triggers also as the owner); the
  permissions `inventory.movement.post` and `inventory.stock.read` (which
  reads documents too). `inventory` is in `outbox.Contexts` and in
  `internal/layout`, importing `config`, `ledger`, `materials` and
  `tenancy`; it is not a leaf, as procurement will import it (S1e).
- `materials.Materials`, the published API (§2): materials by id with
  their plants, storage locations and units, whatever companies the
  caller may act in; `Material.Stocked` (types other than `non_stock` and
  `service`), `KeptAt` and `Convert` (exact, `ErrUnknownUnit`,
  `ErrInexact`).
- **One movement type per document**, as SAP's MIGO posts one
  transaction's items with one; items up to 100. The forward types are
  posted by `POST /v1/material-documents`, the reversal types only by
  `:reverse` (422 `inventory.unknown_movement_type` otherwise). Decided by
  default.
- **Cost centers.** A `201` and a `551` name an active cost center of the
  document's company in force on the posting date (SAP's scrapping takes
  its cost center as an issue does, from memory); other types name none.
- **Transfers stay in one company**: a `301` to a plant of another
  company is refused (422 `inventory.mixed_companies`); between companies
  is S2i's. Every plant of a document is of one company, whose range
  numbers it.
- **Posting date is the company's date today** (`config.DocumentDay`);
  the request gives none, so a document is never dated before those
  posted ahead of it (but around midnight, when one dated the day before
  may wait for one dated today). Posting into an earlier day waits for S1d's periods
  (Later). SAP allows the current and the previous period.
- **Stock never below zero.** A posting locks the stock rows it moves in
  one order (material, plant, storage location, as PostgreSQL orders
  uuids), writing an empty row for a first movement, then checks the
  quantity left (409 `inventory.insufficient_stock` naming the material,
  the location and both quantities) and the column's 14 integer digits
  (422 `inventory.quantity_too_large`); the database adds each movement to
  its row (`movement_stock`, a security definer, the only writer of the
  quantity) and refuses any line below zero (`stock_not_negative`,
  registered as 409 `inventory.insufficient_stock`), so the check walks
  the lines in their order as the database applies them, and a reversal
  takes the original's lines last first, back through the states the
  original went through (review round 1: a chain's reversal went below
  zero line by line; `TestCircularTransfers`). `TestIssuesAtOnce` holds the
  lock; postings of a company also queue on its number range.
- **The stock list has no totals**: it is a list of locations, each in
  its material's base unit; a total per material or plant is Later (SAP
  MMBE's), never across materials, whose units differ.
- **Reversal** of the whole document, once: a lock named after the
  document serializes reversals (documents are insert-only), as
  procurement's goods receipts do; `If-Match` is the document's
  representation (`etag.Of`), which moves when it is reversed. A
  reversal moves the stock back under the same checks; a material blocked
  since is still reversed (a correction, not a new use).
- `GET /v1/stock` (material, plant, storage location, `as_of`): now from
  `inventory.stock`, as at a day the sum of the movements of documents
  posted up to it; a location with none is left out; in the order its
  stock was first moved. `GET /v1/material-documents` (material, plant,
  movement type; the latest first) and `/{id}`, each line naming its
  material, plant, storage location and cost center by number or code.
- `MaterialDocumentPosted` names the company and every line's material,
  plant, storage location and cost center by id and number or code; the
  header text, a person's free text, is in neither the event nor the
  audit, which says whether there is one (ADR-0079). Writes are
  human-only (`x-agent: false`); no agent's never-list names an inventory
  operation, as no agent posts goods movements.
- Walkthrough step 125, `step_goods_movements` (numbered after S1d's
  step 124, which values its materials first); the pilot's settings add
  Maple's `MD` range (`material_document`), as the fixture's companies
  have theirs (since batch 83 Canada 2026.11 and UAE 2026.8 bring it;
  ADR-0048 As built).
- **The ledger's refusal** (review of batch 80, batch 81): the ledger's
  `reverseJournalEntry` refuses an inventory entry (409
  `ledger.entry_owned_elsewhere`, `requireOwnEntry`) naming where it is
  reversed, as it names the other owners': a material document's entry
  (WE, WA) with `POST /v1/material-documents/{id}:reverse` and the
  document's id (a reversal document is not reversed again); a price
  change's (PR, S1d) names no reversal, since a price change is corrected
  by another price change (SAP's MR21, from memory): the entry does not
  name the valuation, so the detail names the material by its number (the
  entry's reference) and the reads that find its plant's valuation
  (`GET /v1/materials?number=`, `GET /v1/material-valuations?material_id=`)
  before `POST /v1/material-valuations/{id}:changePrice` (review round
  1). Before, the refusal said no reversal path existed.
  `TestReversalBelongsToTheOwner`.

### S1c2: movement reasons (2026-11-28)

The first slice of the plan's "later: goods movement variants" (plan
§S1c2; decided by default where nothing above settles it, each listed for
the product owner).

- **Configuration, tenant-wide** (`inventory.movement_types`, a section of
  the governed document; `config.Inventory`): per movement type, its
  reasons (a code of 1 to 10 capitals, digits or underscores, once in the
  type, and a description of 1 to 80 characters, at most 100) and
  `reason_required`, default false, so a tenant that configures nothing,
  or reasons without requiring them, posts as before. Movement types are
  tenant-wide, as SAP's T157D is per client and movement type (from
  memory), so the section is not per company. Only the types a person
  posts take reasons (201, 301, 311, 501, 551, 561:
  `config.ReasonMovementTypes`, which `TestReasonMovementTypes` holds to
  inventory's `movementType.byPerson`; since S2d3 also a count's 701 and
  702); a reversal type takes none (until S1c5, which gives the
  reversal types of these their own).
  Validated with the document (`validator.inventory`); a required type
  has at least one reason.
- **Governed as the neighbouring lists**: the section is tier 2,
  operational (it posts nothing, as the pricing section), a reason's
  description tier 1. A reason is **never removed once activated**
  (`config.MovementReasonTransitions`, called by configuration's check
  beside `PricingTransitions`), as a condition type and a price group are
  never removed, rather than "once used": documents keep the code and
  their read describes it from the configuration, and the rule needs no
  read of inventory's rows from the configuration context. Its
  description may change; a type may stop or start requiring one, which
  binds documents posted after.
- **On the item, kept by each line** (`reason_code` on
  `createMaterialDocument`'s items; `inventory.movement.reason_code`,
  migration 000507, its format a CHECK, with a schema test and the down's
  refusal): per item rather than per document, as SAP keeps it on MSEG
  (from memory); a transfer's two lines alike. Refused when it is not a
  reason of the document's type (422 `inventory.unknown_movement_reason`,
  a type without reasons included) and when it is missing on a type that
  requires one (422 `inventory.movement_reason_required`), each naming
  `items[i].reason_code`, before anything is locked or posted. The check
  reads the active configuration in the request's transaction, as the
  company's date and valuation classes are read.
- **Read, list and event**: the material document's lines give
  `reason_code` and `reason_description`, the description as the active
  configuration says now (read through configuration's new
  `Settings.Inventory`, none for a tenant without a configuration, and only
  when a line names a reason); `listMaterialDocuments` takes `reason_code`,
  matching a document a line of which names it; MaterialDocumentPosted's
  lines and the audit record carry the code alone (ids and codes, no
  text).
- **A reversal carries its original's reasons** (decided by default: the
  reversal undoes the original, and the list by a reason then finds both;
  SAP's reversal takes the original item's reason over, from memory) and
  names none of its own; a type's `reason_required` does not bind it
  (S1c5 since: a reversal may name its own, which its type may require). Its
  lines' descriptions come from the original type's list
  (`Document.originalType`).
- People only: `createMaterialDocument` is `x-agent: false` already; no
  new operation.
- Walkthrough step 125, `step_goods_movements`, extended
  (`movement_reasons`): the scrapping's reasons configured through a
  governed change and required, a scrapping without one and with one it
  lacks refused, two brackets scrapped as damaged, the reversal carrying
  the reason, the list by it.
- **Not built** (plan §S1c2, Later): reasons on the movements other
  documents post (101 and 122, which procurement's goods movement posts and
  whose non-stock items never reach inventory; 601; 653, whose returns
  order has a reason of its own), a reversal's own reason (S1c5), a reason that
  decides the account, reasons by plant.
- **With S1a4 and S2b5** (batch 100S integration). The configuration's
  `inventory` section sits beside S1a4's `materials` section in
  `config.Config`, `Validate`'s tenant-wide sections, the diff's tier
  rules and list keys and the configuration's transitions; a change of
  one on a document that holds the other is that section's paths alone,
  tier 2, and the document stored keeps the other (`TestSectionsApart`),
  as the walkthrough's steps 122 and 125 change them in turn. A reason
  cannot be configured, nor required, on the goods issue's 601 and 602 or
  any type a person does not post (`ReasonMovementTypes`; a count's 701
  and 702 since S2d3), and
  `IssueForDelivery` checks no reason: a delivery's partial goods issue,
  its reversal and the goods issue of the rest post with no reason while
  every other type a person posts requires one, the 602 carrying its
  601's none (`TestPartialGoodsIssueReasonsRequired`).

### S1c3: stock types (2026-11-28)

The first item of the plan's "later: stock variants" (plan §S1c3; decided
by default where nothing above settles it, each listed for the product
owner; SAP facts from memory, on the specialist list).

- **Columns beside the quantity, not rows by type** (migration 000513):
  `inventory.stock` and `inventory.batch_stock` keep their key (one row
  per material, plant, storage location, and batch) and gain
  `quality_inspection` and `blocked` beside `quantity`, which stays the
  unrestricted stock, as SAP's MARD and MCHB hold LABST, INSME and SPEME
  side by side (from memory). So every read that took `quantity` before
  (sales' availability check and the planning run through `PlantStock`,
  shipping's pick through `Held`, a delivery's and every other goods
  issue through `takeStock`, a count's book quantity, the cycle counts
  due, the SAP takeover's reconciliation of LABST) reads unrestricted
  stock unchanged: only unrestricted stock is available, and none of
  those packages changed. Each column is never below zero, written empty
  (`stock_types_from_movements`) and changed by `movement_stock` alone,
  by the line's `inventory.movement.stock_type` (default `unrestricted`;
  a line in transit is unrestricted, transit stock having no types).
- **Six movement types, each reversed by its pair's other**: 321 (quality
  inspection to unrestricted), 322 (unrestricted to quality inspection),
  343 (blocked to unrestricted), 344 (unrestricted to blocked), 349
  (blocked to quality inspection), 350 (quality inspection to blocked),
  SAP's numbers (from memory). In SAP the even types are the reversals of
  the odd ones and are posted directly too, to move stock the other way
  (from memory); the table's convention (the type after reverses it)
  holds for the odd ones, and an even one posted on its own is reversed
  by the odd one before it (`material_document_reversal`, replaced; the
  reversal check allows the six with or without an original). A person
  posts all six through `createMaterialDocument` (`byPerson`); `Reverse`
  refuses a document that is itself a reversal by its `reversal_of_id`
  rather than its type. A reversal's reasons are described by its
  original's type (`Document.originalType`).
- **The item**: one material at one storage location, two lines there,
  out of the type the movement type moves from and into the one it moves
  to (`betweenTypes`), of the same batch for a batch-managed material
  (the batch's stock by type, `takeBatches`), refused below zero of any
  type with the type named (409 `inventory.insufficient_stock`). No
  receiving location (422 `inventory.transfer_not_allowed`), cost center
  or amount. A serial-managed material is refused (422
  `inventory.serial_not_supported`): where a serial number is held is a
  location, not a stock type, yet. Reasons may be configured for the six
  (`config.ReasonMovementTypes`).
- **Values: none moves.** The stock stays at its location and in its
  valuation, so its lines are valued as a 311's (the receipt at what the
  issue took) and no journal entry is posted, as SAP posts none for them
  (from memory). The valuation's quantity and value count every type, so
  a price change revalues stock in quality inspection and blocked too
  (`TestStockTypesRevalued`), and the analytics' stock metrics, read from
  the valuations, count it as before.
- **Counts: unrestricted only** (decided): a count's book quantity is the
  unrestricted stock, and its differences (701, 702) move unrestricted
  stock; counting per stock type is Later. An open count blocks the six
  at its location, as every movement there.
- **Reads**: `listStock` and `listBatchStock` give `quality_inspection_quantity`
  and `blocked_quantity` beside `quantity`, list a location holding any
  type (`listStock`'s and `listBatchStock`'s `stock_type` filter: the
  locations and batches holding that type), and as at a day sum each type's movements; the material
  document's lines and MaterialDocumentPosted's carry `stock_type`.
- **Agents**: no agent posts goods movements. The count planning and
  demand agents' never lists hold `createMaterialDocument` and
  `reverseMaterialDocument`, through which all six are posted and
  reversed (their TestNever's "MaterialDocument" pattern); no operation
  was added.
- **Not built** (plan §S1c3, Later): receipts into quality inspection or
  blocked stock, returns from blocked stock, issues and scrapping out of
  them, restricted-use stock, special stocks, counts per stock type,
  serial-managed transfers between types, the SAP cutover's INSME and
  SPEME (built as V358), the ABC analysis's "holds stock" (`abc.go` reads `quantity`)
  for a location holding only other types.
- Walkthrough: steps 125 (`stock_types`) and 150.
- **With the batch's other slices** (batch 102S integration): where a
  company confirms later (S2j3), stock in quality inspection or blocked
  is not available on the requested date either: an item is confirmed
  for the unrestricted stock then and the rest on the lead time's end,
  and after the release a change of the quantity confirms it from the
  stock (`TestLaterConfirmationOfUnrestrictedStock`). The planning run's
  stock is unrestricted, its dated receipts unchanged: a material whose
  stock is all in quality inspection is planned as short
  (`TestPlanningRunUnrestrictedStock`). A partial goods issue (S2b5)
  takes unrestricted stock alone
  (`TestPartialGoodsIssueOfUnrestrictedStock`). The ABC analysis's
  consumption takes none of the six (`TestTransfersNotConsumption`), and
  a reason required on 322 is asked for and carried by its reversal
  (`TestStockTypeReversed`). A change request naming one of the
  inventory section and a company's availability leaves the other
  (`TestSectionsApart`).

### S1c4: goods receipts into quality inspection (2026-11-30)

The next item of the plan's "later: stock variants" (plan §S1c4; decided
by default where nothing above settles it, each listed for the product
owner; SAP facts from memory, on the specialist list).

- **The receipt names the stock type** (`GoodsReceiptItemInput.stock_type`):
  `unrestricted`, `quality_inspection` or `blocked`, the three of S1c3
  (SAP's 101 into stock type X or S, from memory). Blocked is accepted as
  well, decided: it is the same value passed to the same line, and the
  release is S1c3's 343. Naming none, a stock item goes into quality
  inspection where its material's plant says so
  (`receipts_to_quality_inspection`, SAP MARC's INSMK, from memory), else
  unrestricted, as before. Inventory decides it (`receiptTypes`, in
  `ReceiveForOrder`) from the material it already reads, and the 101's line
  carries it (`inventory.movement.stock_type`), so `movement_stock` adds the
  quantity to that type's column (000513); nothing else in inventory
  changed.
- **Valued exactly as today.** The line's value, the WE entry against
  GR/IR, the moving price and the invoice's coverage are those of a receipt
  into unrestricted stock: the valuation counts every type (S1c3). No new
  valuation or posting rule.
- **Not available.** The stock in quality inspection is read by none of
  the reads S1c3 holds to unrestricted stock: the availability check and
  the planning run (`PlantStock`), a pick (`Held`), every issue and a
  count's book quantity (`TestOnlyUnrestrictedAvailable`,
  `TestPlanningRunUnrestrictedStock`, `TestLaterConfirmationOfUnrestrictedStock`;
  the receipt's own `TestReceiptIntoQualityInspection` reads `PlantStock`
  and `Held` before and after the release). A receipt also takes the order
  item's quantity out of the planning run's open receipts, as any receipt
  does, so a quantity in inspection is neither a receipt to come nor
  stock to the run (in SAP inspection stock can count as available to MRP
  by a plant setting, from memory: specialist list; no new rule here).
  Releasing it is S1c3's transfer posting (321, or 343 from blocked).
- **The reversal (102)** negates the receipt's lines (`negated`), each
  with its stock type, so it takes the quantity out of the type it went
  into; once that stock has been released or moved, it is refused below
  zero naming the type (409 `inventory.insufficient_stock`), the existing
  rule for a receipt whose stock has gone (S1e). Decided by that rule:
  the person reverses the release (322) first, or returns the goods.
- **Procurement** stores each stock item's type on its goods movement item
  (`goods_movement_item.stock_type`, migration 000530, its check validated
  by 000531), as its material document's line moved it, a reversal's its
  original's (`tracked`), answers it on the receipt and GoodsReceived (an
  open enumeration; null on an item that is no stock item), and refuses a
  stock type on an item that is no stock item (422
  `procurement.not_stock_item`, `items[i].stock_type`) and on a return
  (422 `procurement.stock_type_not_allowed`: a return takes unrestricted
  stock; returns out of quality inspection or blocked stock are Later). A
  stock item received before this version moved unrestricted stock and
  reads `unrestricted` (the read's coalesce, so no insert-only row is
  rewritten); a migration run's receipt, which moved no stock, none.
- **Serial-managed materials**: a receipt into another type than
  unrestricted is refused (422 `inventory.serial_not_supported`), as S1c3
  refuses their transfers between types, and their plants do not send
  receipts into quality inspection (422 `materials.inspection_not_supported`).
  A batch-managed material goes into its batch's stock of that type.
- **The plant field** is governed as its neighbours (S1a5's status): set
  on a creation's plant, or by a change of the plant approved by
  `process_owner`; a change's plant that does not say keeps what it has,
  false stops it; the change and the audit (`plants_receiving_into_quality_inspection`)
  name it, MaterialChanged carries it, and the SAP load keeps it on a plant
  it extends (INSMK is not loaded: Later). `updateMaterial` and
  `createMaterial` are human-only.
- **Who posts receipts**: people (`postGoodsReceipt`). A warehouse
  system's reported receipt (S2q2) names no stock type, so it follows the
  plant's setting; no agent posts a goods receipt (the count planning,
  demand and close agents' never lists hold `postGoodsReceipt`). No
  operation was added.
- Walkthrough step 130 (`stock_receipt_inspection`).
- **Not built** (Later): a supplier return out of quality inspection or
  blocked stock (122 or 161 from a type), receipts into a type by a 501,
  561, a stock transport order's receipt within a company (S2h) or a
  customer return (an intercompany stock transport order's receipt is a
  purchase order's 101 and follows S1c4), quality
  inspection lots and usage decisions, INSMK from the SAP load, and the
  planning run counting inspection stock as available.
- **Integration (batch 106S)**: a material's plant carries its status
  (S1a5), its planned delivery time (S2l2) and whether its receipts go
  into quality inspection, each kept by a change or the SAP load's
  extension that does not name it (`TestPlantFieldsTogether`). A
  batch-managed material received into quality inspection keeps its
  batch's dates; an issue from that stock answers
  `inventory.batch_expired` for an expired batch (S2f3, read before any
  stock) and `inventory.insufficient_stock` otherwise
  (`TestReceiptIntoInspectionKeepsBatchDates`). Stock in quality
  inspection is not the planning run's (`TestPlanningRunUnrestrictedStock`),
  and a proposal for the material still carries its order-by day
  (`TestPlanningRunInspectionStockWithPlannedDelivery`).

### S1c5: a reversal's own reason (2026-11-30)

One item of the plan's "later: goods movement variants" (plan §S1c5;
batch 107S, lane revreason; decided by default where nothing above
settles it, each listed for the product owner; SAP facts from memory, on
the specialist list).

- **Found first.** Inventory's own reversal (`Reverse`,
  `reverseMaterialDocument`) reverses the documents a person posts: 501,
  561, 201, 551, 311, 301 by 502, 562, 202, 552, 312, 302, and the six
  transfers between stock types by the other of their pair (S1c3). The
  others are refused as before (a purchase order's goods receipt and
  return, a delivery's goods issue, a stock transport order's, a
  customer's return, a count's differences): their reversals are posted
  by the documents that own them, and their reasons stay in the leaf. A
  reversal carried its original's reasons line by line (S1c2) and named
  none of its own; the configuration took no reversal type, so a
  "reason required" bound a reversal only through a stock type pair's
  other, and not even then (`TestStockTypeReversed`: a 321's reversal, a
  322, posted without the 322's required reason).
- **The configuration takes the reversal types** of the types a person
  posts (202, 302, 312, 502, 552, 562; `config.ReasonMovementTypes`,
  which `TestReasonMovementTypes` holds to the forward types' reversals),
  by the same rules, section and governance as S1c2's: a reason of a
  reversal type is a reason of that type, as SAP's T157D is per movement
  type, a reversal type included (from memory). A delivery's 602, a
  goods receipt's 102 and a return's 123 take none.
- **The reversal names one of its own** (`reverseMaterialDocument`'s new
  optional body, `MaterialDocumentReversal.reason_code`): a reason of the
  reversal's own movement type (a 322's when it reverses a 321), refused
  otherwise (422 `inventory.unknown_movement_reason`, the original's
  reason included, which is of another type), and required when that
  type requires one (422 `inventory.movement_reason_required`), each
  naming `reason_code`, checked by S1c2's `movementReason` after the
  If-Match and the refusals of what is not reversed here, before the
  stock and valuations are locked. Without one, and none required, the
  reversal names none of its own, and its lines keep their original's
  as before (today's copy kept, on the lines alone). Since S1c5 a
  type pair's other binds the reversal by its `reason_required`: a 321
  is reversed with a 322 reason where 322 requires one (a change from
  S1c3, `TestStockTypeReversed`).
- **Kept by the document, not its lines** (migration 000534:
  `inventory.material_document.reason_code`, its format a CHECK,
  `material_document_reason_code_check`, and only on a reversal,
  `material_document_reason_reversal`, with their schema tests and the
  down's refusal; 03-data-model §3.35). Decided by default: the lines
  keep their original's reasons, as S1c2 built (each line says why the
  stock it reverses moved), and the document says why it was reversed,
  so neither replaces the other and a line's description is always of
  its original type's list (`reasonDescription` takes the type: the
  original's for a line, the reversal's own for the document). SAP keeps
  the reversal item's reason on MSEG (from memory): one reason per
  reversal here, since a document is reversed as a whole.
- **Read, list, event, audit.** `MaterialDocument.reason_code` and
  `reason_description` (the active configuration's description of the
  reversal type's reason); `listMaterialDocuments`' `reason_code` finds
  a reversal by its own reason too; MaterialDocumentPosted carries
  `reason_code` (the code alone, not required, ADR-0041), as does the
  `inventory.material_document.reverse` audit record.
- **It posts nothing.** The reversal's lines are valued and posted as
  without a reason (`TestReversalReasonPostsNothing`: two equal
  scrappings reversed, one naming a reason, post the same entry); a
  reason that decides the account stays in the leaf (a money rule).
- **People only**, as before: `reverseMaterialDocument` is
  `x-agent: false` and the count planning and demand agents' never
  lists name it (`internal/countagent`, `internal/demandagent`); no
  permission is added (`inventory.movement.post`).
- Tests: `TestReversalReason`, `TestReversalReasonRefused`,
  `TestReversalReasonPostsNothing`, `TestReversalReasonFailures`,
  `TestReasonMovementTypes`, `TestMovementReasonsValid`,
  `TestStockTypeReversed`; db `TestMaterialDocumentReasonRules`,
  `TestMaterialDocumentReasonDownRefused`.
- Walkthrough step 125 (`movement_reasons`): the scrapping's reversal
  (552) given 0010 Usable after all, required, in the same governed
  change; the reversal without it refused, with it posted, naming it
  beside its line's 0001; the list by 0010 finds the reversal alone.
- **Not built** (plan §S1c5, Later): a reason on the reversals other
  documents post (a goods receipt's 102 and a return's 123 through
  procurement, a delivery's 602 through shipping), a reason per line of
  a reversal, a reversal's reason changed after posting, a reason that
  decides the account.

### S1d (2026-11-18)

- Migrations 000377 and 000378: `inventory.valuation` (MBEW: price
  control `standard` or `moving_average`, the price per price unit in the
  company's currency, the valuation class, the stock's quantity and value
  in the plant, the valuation area) and `inventory.price_change` (MR21),
  with RLS and the rules of 03 §3.35 under schema tests; `movement.amount`
  and `.difference`; the material document's currency and journal entry.
  The account determination's key check takes
  `inventory_<kind>:<class>` and the journal's source contexts
  `inventory`, widened NOT VALID and validated by 000378. Permissions
  `inventory.valuation.read` and `.write`.
- **The database keeps the valuation.** `movement_stock` adds each line's
  quantity and value to its material's valuation in the plant, which
  must exist (`movement_valuation`), and sets a moving price to the value
  per price unit of the quantity, rounded half away from zero, while there
  is stock; `price_change_valuation` sets the price and adds the
  revaluation, of the price and stock as they are. The application may
  change a valuation's class alone; a standard-priced valuation is worth
  its quantity at its price (`valuation_standard_value`), so a wrong
  amount cannot be written.
- **Valuing a line** (`valueLines`, in line order as the database applies
  them): out of stock, a line takes what the value left leaves (at a
  standard price the rest is worth its quantity at the price; at a moving
  price the value in proportion, an issue of the whole stock its whole
  value), so the rounding of an issue is taken by the value left; into
  stock at a standard price it adds what the stock is then worth at the
  price, at a moving price what it is worth: the receipt's `amount` (501
  and 561 only), what a transfer's issue took, what a reversal's original
  was, or else its quantity at the moving price (422 `inventory.no_price`
  while that is zero). What a line is valued at beyond what its stock
  takes is its price difference.
- **Accounts by valuation class** (`companies[].account_determination.inventory`,
  each class's `stock`, `receipt` (501), `initial_entry` (561),
  `consumption` (201), `scrapping` (551), `price_difference` and
  `revaluation`; the configuration checks them, they are automatic
  accounts, and a company with classes needs `journal_we`, `journal_wa`
  and `journal_pr` ranges with its `material_document` ones). The ledger
  writes them as account determination keys (`config.InventoryKey`);
  inventory reads them through `ledger.Accounts.Determination`. A country
  pack ships none, and applying one keeps a document's classes.
- **One journal entry per document** through `ledger.Postings.Post`
  (source context `inventory`, the material document as source document),
  dated its posting date in the company's currency: each line's value on
  its class's stock account with its quantity, its price difference on
  the price difference account, the rest on its movement type's account
  with the item's cost center; document type `WE` for 501, 561 and their
  reversals, `WA` for the rest. A transfer between plants posts both
  stock lines (SAP's 301 posts BSX twice, from memory); a transfer within
  a plant (311, 312) posts none. A class without an account a line needs
  is refused (422 `inventory.no_inventory_account`) before anything is
  posted; the ledger's refusals (a closed period) refuse the movement.
- **Reversals** value each line at what its original line was, given
  back, its stock's share at the price now, the rest a price difference,
  against the original's accounts; a 312, as a transfer within a plant,
  receives what its issue took, so it leaves the plant's value as it was
  whatever moved since (review round 1, `TestTransferReversalAfterReceipt`),
  and a 302 gives each plant back what the 301 moved, its price
  difference reversed (`TestStandardTransfersAndReversals`).
- **Range.** A value beyond an amount's range is refused (422
  `inventory.amount_too_large`, `money.Sum` of the stock's value); the
  database computes a moving price by integer division of numerics,
  exactly as the application does (review round 1).
- **Valuation** of a stocked material extended to an active plant of a
  company the caller may act in, pending or blocked materials too (their
  accounting view is master data); refused when stock was moved there
  unvalued (409 `inventory.stock_without_valuation`, possible only for S1c
  documents). The class changes while there is no stock (409
  `inventory.valuation_class_with_stock`), as SAP refuses it with stock
  (from memory). Decided by default.
- **Price change** (`:changePrice`, If-Match): checked by `Postable` on the
  company's day (409 `ledger.period_not_open`), the stock revalued at
  quantity × new price / price unit against the class's revaluation
  account (document type `PR`), a moving price too; without stock the
  price is set and nothing posted. It answers the valuation with the
  change as its `last_price_change`, naming the revaluation's journal
  entry (review round 1: a consumer finds the entry it posted).
  `MaterialPriceChanged`. A list of a valuation's price changes is Later.
- **Locks.** A posting locks the valuations of its lines (material,
  plant order), then their stock rows, then draws numbers; a price change
  locks its valuation first. Valuations are read under the lock, so two
  postings value against what the other left.
- `MaterialDocumentPosted` gains the journal entry and each line's
  `amount` and `price_difference`, not required (ADR-0041).
- Walkthrough step 124, `step_valuation`, before step 125; the pilot's
  settings add valuation class 3100 with accounts 1416, 2196, 3996, 5116,
  5126, 5196 and 5197 and the `WA` and `PR` journal ranges (the ranges
  from Canada 2026.11 since batch 83; ADR-0048 As built).
- **Not built** (Later): the material ledger and actual costing, split
  valuation, future and previous period prices, revaluation into a past
  period, below-zero moving prices, small-difference tolerances. Totals
  of the stock list (ADR S1c) stay Later.

### S1e (2026-11-18)

- Migrations 000390 and 000391: `purchase_order_item.plant_id` and
  `.storage_location_id` (`purchase_order_item_stock`, kept by a released
  order's item, `purchase_order_item_identity`); `goods_movement.material_document_id`
  and `_number`; the material document's movement types `101` and `102`
  and its `reference`; `inventory.invoice_difference`. Rules of 03 §3.9 and
  §3.35 under schema tests (`db/stock_receipt_test.go`).
- **A stock item** is an order item naming a plant and a storage location
  with its material; the `material_id` an item could always carry without
  them (000006, unchecked) still makes no stock item, which S1f maps. It is
  checked as it is ordered and as an order change adds it: an active
  material kept in stock at that storage location of a plant of the
  company, no cost center, a unit of the material whose ordered quantity
  converts to the base unit exactly, ordered in the company's currency
  (422 `procurement.invalid_stock_item`). An item a change keeps keeps its
  material and location (`purchase_order_item_identity`) and is checked
  only for its quantity's exact conversion: a material blocked or a
  storage location removed since does not refuse the change, so its open
  quantity can still be brought down to what was received (review round 1).
  Order items and order changes answer the plant's and storage location's
  codes and names beside their ids. Its valuation is not checked
  until a receipt (the acceptance: a receipt without one is refused,
  nothing received, 422 `inventory.no_valuation`). Its `account_id` stays
  required, as the contract has it, and is kept, but is not posted: its
  receipts and invoices post the accounts of its valuation class, as SAP
  determines BSX and PRD for an item without account assignment (from
  memory). Decided by default.
- **One entry per goods movement.** Procurement's WE entry (source context
  `procurement`, which moves GR/IR's positions) carries the stock's value:
  inventory's `ReceiveForOrder` and `ReverseForOrder` lock the valuations
  and stock first, number the material document, have procurement post the
  entry through a callback (`inventory.PostEntry`) with each stock item's
  booking (`ledger.GRIRStock`), then write the document naming that entry,
  dated the goods receipt's posting date. So a receipt takes the locks in
  the order every inventory posting does (valuations, stock, ranges, then
  the ledger's GR/IR lock and periods), and a 501 and a 101 of one material
  never wait on each other in a cycle.
- **Values.** At a moving price a receipt is worth what its GR/IR line moves,
  the order price of its quantity as the ledger keeps a position exact; at a
  standard price its quantity at the price, the rest on the class's price
  difference account. A receipt's reversal (102) is valued as any reversal
  out of stock (S1d), against the original line's value, the rest of what
  its GR/IR line moves on the price difference account; it is refused once
  the stock is gone (409 `inventory.insufficient_stock`). A goods receipt's
  material document is reversed only by reversing the goods receipt (409
  `inventory.reverse_goods_receipt`), and `POST /v1/material-documents`
  posts neither type.
- **Not received into stock** (decided by default; Later): a return to the
  supplier (122) of a stock item (422 `procurement.stock_item_return`, the
  plan's Later; built in S1e2 below), and a stock item of an order valued directly or in another
  currency than the company's, in which a valuation is kept (422
  `procurement.stock_item_not_valued`; foreign-currency stock items are
  Later). A material blocked since the order is not received
  (`inventory.material_not_usable`).
- **The invoice.** Its price difference (what the ledger puts beside GR/IR)
  goes to the stock as far as the valuation's stock in the plant still holds
  the quantity it is spread over, at a moving price; the rest, and all of it
  at a standard price, to the class's price difference account (SAP's
  stock coverage, from memory). Items of one valuation cover the stock in
  turn. The quantity is the invoiced one; a subsequent debit or credit,
  which moves none, spreads over what was received of the item (SAP spreads
  it over the invoiced quantity, from memory: for the specialist). A credit
  memo takes its difference off the stock the same way. What the stock took
  is `inventory.invoice_difference`, which adds it to the valuation's value
  and sets the moving price; a value below zero is refused (409
  `inventory.stock_value_below_zero`). Inventory's `InvoiceDifferences`
  locks the valuations before payables posts (the order items, then the
  valuations, then the ledger's locks, as a goods receipt).
- **An invoice that revalued stock is not reversed** (409
  `payables.invoice_revalued_stock`): the reversal would mirror the stock
  line onto a stock that may have been issued since; a credit memo corrects
  it. The safer default; reversing it as far as the stock holds is Later.
- **Ledger.** `GRIRItem.Stock` divides a stock item's counter line between
  the stock and price difference accounts (`ledger.GRIRStock`: a goods
  movement's amount, an invoice's share), in the company's currency only;
  a divided line is converted at the posting's rates (its group amounts'
  difference an exchange difference), an undivided one kept as the GR/IR
  line's mirror. `Entry.Stock` answers what each item put on either.
- **Dependencies** (§3): procurement imports `materials` and `inventory`;
  payables imports `inventory`'s published API, a new direction, decided
  here (no cycle: inventory imports neither). `materials.Material.Factor`
  is a unit's factor, which `Convert` and the invoice's coverage use.
- `MaterialDocumentPosted` gains `reference`, not required (ADR-0041); the
  goods receipt answers `material_document_id` and `_number`.
- **Not built** (Later, as planned): receipts into quality inspection,
  delivery tolerances beyond the over-delivery percentage, GR-based invoice
  verification by receipt, ERS, returns (122, 161), planned delivery costs.
  A GR/IR clearing (MR11) of a stock item's position still posts its
  difference to the company's price difference account, not to the stock
  (for the specialist).
- Walkthrough step 130, `step_stock_receipt`, after step 125.

### S1e2: returns to the supplier out of stock (2026-11-27)

The first slice of the plan's "later: inventory posting variants" (plan
§S1e2; decided by default where nothing above settles it, each listed for
the product owner).

- Migrations 000502 and 000503 (03 §3.35): the material document's
  movement types `122` (return delivery to the supplier) and `123` (its
  reversal), each naming the goods movement as its `reference`, a 123
  reversing a 122 (`material_document_reversal`, as every type the next);
  under schema tests (`db/supplier_return_test.go`, the down's refusal
  too). The contract's open enumerations of movement types gain both.
- **A return (122) of a stock item takes the goods out of stock**: its
  order item's material out of the storage location the item names, in the
  goods movement's transaction, through inventory's new
  `ReturnForOrder` (one function in its published API), which checks each
  item as a goods issue's (an active material kept there; a blocked
  material is refused, `inventory.material_not_usable`, as a delivery's
  goods issue refuses it), locks the valuations and stock as a 101 does and
  refuses a return beyond the stock there (409
  `inventory.insufficient_stock`) as well as beyond what was received
  (409 `procurement.return_exceeds_receipts`, as before). The stock is
  unrestricted stock: there are no stock types yet.
- **Values: as the receipt's reversal (102), reused, not a second
  valuation.** The line leaves the stock at a standard price at the price,
  at a moving price at the value in proportion (S1d's issue); the WE entry
  debits GR/IR at the order item's valuation price, as a return of any
  item does, and the rest goes to the valuation class's price difference
  account (`ledger.GRIRStock`). So a return of a moving-priced material
  whose price has moved since the receipt leaves its price unchanged and
  books the difference (SAP credits the stock at the receipt's value and
  moves the price, from memory: for the specialist). The returned quantity
  is no longer received: the order item can be received again, by a 101
  at the order price.
- **Its reversal (123) puts back what the return took**: inventory's
  `ReverseForOrder` now reverses a 122 as well as a 101, its lines given
  back at the value the 122's lines took out (at a moving price that value,
  at a standard price the price), the GR/IR line credited at the order
  price, the rest a price difference; reversed once (409
  `procurement.already_reversed`). A 123's lines are given back what the
  122's lines took from the stock alone (`reversedLines`), the price
  difference beside them being the GR/IR line's to take back; a 102 and a
  person's reversal are valued as before.
- **A return after the invoice is refused for a stock item** (409
  `procurement.return_below_invoiced`, decided by default, the simpler and
  safe one; SAP allows it and expects a credit memo, from memory: for the
  specialist): a return may not leave the order item received below what
  posted documents invoiced, net of credit memos, as a receipt's reversal
  may not; the supplier's credit memo comes first. A return of an item that
  is no stock item is not held to it, as before (ADR-0034).
- **Batches and serial numbers**: a batch-managed item's return names the
  batch it gives back by number alone (dates, 422
  `procurement.return_batch_dates`; a number of no batch of the material,
  422 `inventory.batch_invalid`; none, 422 `inventory.batch_required`), and
  a serial-managed item's the serial number of each unit, in stock at the
  location (409 `inventory.serial_not_in_stock`), as a delivery's goods
  issue names them (S2f2, S2g2). Movement types 122 and 123 carry both
  (`tracked`); the reversal gives them back. Inventory's field
  `batch_number` is the request's `batch` in the goods receipt's refusal.
- **An intercompany stock transport order's stock items are still not
  returned** (422 `procurement.stock_item_return`, reworded): the goods
  would leave the receiving company with nothing bringing them back to the
  supplying one (As built S2i); the receipt's reversal (102) puts them back
  in transit.
- **Locks**: a return takes the order items (`FOR UPDATE`, `lockItems`),
  then the valuations, stock, batches and serial numbers, the ranges and
  the ledger's locks, as a receipt does; an invoice takes the order items,
  then the valuations, so a return, a receipt, an issue and an invoice of
  the material post at once without a cycle (`TestSupplierReturnsAtOnce`).
- People only, as the goods receipt: a return is `postGoodsReceipt` with
  movement type 122, already on the never lists of the agents that list
  it; nothing new to list.
- Walkthrough step 130, `step_stock_receipt`, extended: four brackets
  returned, stock and GR/IR down to 96 received, received again; a return
  after the invoice refused.
- **With S2b4's customer returns (653) and the slices before** (batch 98S
  integration). The two lanes rewrote the same three checks: 000504 (S2b4)
  runs after 000503 and lists 122 and 123 beside 653, its down restoring
  000503's lists; `TestMovementTypesOfCountAndShipping` reverts 000505,
  000504, then 000503, 000502, then the older stages, which types each
  takes and refuses, and the checks validated after each, and
  `TestDownsRevert` takes both pairs. One table, `TestMovementTypes`
  (internal), holds every type's direction, poster, reversal and
  tracking; Post's rule is `movementType.byPerson`, so 122, 123 and 653
  are posted by their documents alone. A 122 at the moving price and a 653
  at its goods issue's cost leave the valuation's quantity the stock and
  its value the stock account's balance (`TestReturnsBothWays`, in
  internal/shipping); the availability check confirms the stock on hand
  after both; the counts due are decided by the stock a location holds and
  its last count, not by the movement that put it there, so neither return
  makes a location due by itself; and the ABC analysis (S2c3) counts
  neither as consumption, its movement types being 201, 551 and 601 and
  their reversals. A return of a material blocked since its receipt is
  refused, while the receipt's reversal reverses it: a tracker leaf
  (review:batch98), nothing built. Procurement renames inventory's
  refusal of a return's items onto its own request through
  `problem.Renamed` (`asReceiptItems`), copying the problem rather than
  changing it (S2b4's review backlog).
- **Not built** (plan §S1e2, Later): a return naming the receipt (material
  document) it returns rather than the order item, at that receipt's value;
  returns from quality inspection or blocked stock (161, 122 from stock
  types); a return delivery with its own outbound delivery and shipping
  papers; returns of an intercompany order's stock items.

### S1e3: delivery tolerances (2026-11-29)

The next item of the plan's "later: inventory posting variants" (plan
§S1e3; lane grtol; decided by default where nothing above settles it,
each listed for the product owner).

- **What was there.** A purchase order item already carried an
  over-delivery tolerance (`over_delivery_pct`, 0-100, migration 000006),
  defaulted from the company's `gr_over_delivery_percent` (a whole
  percentage, tier 2), kept by an order change that leaves it out, 0 and
  nothing else on an intercompany order (As built S2i), and enforced at
  the goods receipt twice: by procurement (409 `procurement.over_delivery`,
  `receivedWithin`) and by the database (`check_receipt`). Nothing was
  named delivery completed and there was no under-delivery tolerance: an
  item delivered short stayed open until its order was closed by hand,
  which also ends its invoices' matching (payables matches released
  orders only).
- **Under-delivery tolerance** (migration 000517):
  `purchase_order_item.under_delivery_pct`, a decimal percentage from 0
  to 100 with at most six decimals, the column's (422
  `procurement.invalid_tolerance`, the over-delivery tolerance's code,
  which now refuses a seventh decimal too rather than rounding it; `purchase_order_item_under_delivery_pct_check` in
  the database), defaulted from the company's new
  `gr_under_delivery_percent` (0-100, default 0, tier 2 as the
  over-delivery percentage beside it), set by a person on the order's
  write: the draft's create and update and a released order's change,
  both under If-Match as before. An order change that leaves it out keeps
  the item's (`keptTolerance`); an intercompany order's items take 0 by
  default and may give their own, which changes nothing there, as the
  receipt takes what the issue issued. A change proposed before the
  column existed carries none on its items: its read omits the field and,
  applied, the kept items keep theirs and an added one, or one added
  back under a removed item's number, takes 0 (`writeOrderItems`). The down refuses while any item has one other
  than 0.
- **Delivered completely is derived, never stored** (decided by
  default): an item is `delivery_completed` once something of it is
  received and at least its ordered quantity less its under-delivery
  tolerance (SAP sets the delivery completed indicator, EKPO-ELIKZ, at the
  goods receipt within the under-delivery tolerance, from memory; a
  derived flag cannot drift from the receipts, so a reversal (102) or a
  return (122) that takes the item below opens it again, which SAP leaves
  to the buyer). Its `open_quantity` is then 0, else the ordered less the
  received quantity; the order is `delivery_completed` when every item
  is. With the default 0 an item is complete exactly when its ordered
  quantity is received, as before, so nothing changes for an order that
  gives no tolerance. A person setting the indicator by hand on an item
  delivered short beyond its tolerance is not built (Later).
- **The order's status is unchanged** (decided by default): a completed
  order stays `released`, so its invoices are still matched, until the
  buyer closes it as before; closing it at the receipt would refuse the
  supplier's invoice (payables' match takes released orders only).
- **Receipts and their value are unchanged**: a receipt within the
  over-delivery tolerance is received and valued as any receipt (the
  quantity at the order item's valuation price, through GR/IR or not as
  the order is valued), and the under-delivery tolerance refuses no
  receipt: a receipt after the item is complete is still taken in up to
  the over-delivery tolerance. No new valuation or price rule.
- **Invoice verification still compares with what was received**:
  payables' three-way match holds an invoice's quantity to the order
  item's received quantity (`quantity_exceeds_received`), not to the
  ordered or open one, so an item completed at 95 of 100 is invoiced for
  95. Invoice tolerances (price and quantity variances) are payables'
  own (Later, a money rule).
- **The planning run's open receipts** (batch 103S integration, decided
  by default): procurement's `OpenReceipts` counts an item's ordered
  less received quantity only while it is not delivered completely, as
  `delivery_completed` reads it (something received, and at least its
  quantity × (1 − `under_delivery_pct` / 100)): an item completed short
  is no receipt for the planning run, and a return (122) or a reversal
  that takes it below its tolerance makes its rest a receipt again, on
  its day (`TestPlanningRunUnderDeliveryTolerance`; an item without a
  tolerance counts as before). The liquidity forecast of released orders
  (payables, ordered less invoiced) still expects the rest invoiced
  (Later).
- **Agents**: no agent creates or changes a purchase order: an agent
  calls only the operations its tools list (reads), and the never lists
  of the agents near purchasing name the writes, the replenishment and
  demand forecasting agents' `createPurchaseOrder`, `updatePurchaseOrder`
  and the order change operations, the savings agent's
  `createPurchaseOrder`. An order an agent's proposal leads to is created
  by a person, at the company's defaults unless that person gives others;
  the planning run proposes requisitions, which carry no tolerance.
- Contract (additive): `under_delivery_pct`, `delivery_completed` and
  `open_quantity` on `PurchaseOrderItem` (the last two on an order's read
  only), `delivery_completed` on `PurchaseOrder`; `over_delivery_pct`'s
  description now says its default and refusal.
- Walkthrough step 130, `step_stock_receipt`, extended
  (`stock_receipt_tolerances`): 20 boxes of tape with 10% over and 5%
  under, completed at 19 with the order still released, 3 more taken in
  within the 10% at the order price, a 23rd refused.
- **Not built** (plan §S1e3, Later): an unlimited over-delivery
  (SAP's UEBTK, from memory: it needs the database's receipt check
  rewritten beside procurement's, more than one line); the delivery
  completed indicator set or taken off by hand (built as V381, below); tolerances per material
  or supplier (SAP's purchasing info record, from memory); the liquidity
  forecast's read of a completed item; invoice tolerances.

### S1f (2026-11-19)

Split into S1f1 (sales items) and S1f2 (purchasing items and the
catalog's keys mapped), plan-supply-chain.md §S1f.

- **S1f1, migrations 000395 and 000396:** `sales.quotation_item` and
  `sales.sales_order_item` gain `material_id` (expand: nullable; a material
  item has an item key, `quotation_item_material_key` and
  `sales_order_item_material_key`, added `NOT VALID` and validated by
  000396; schema test `db/sales_material_items_test.go`). Sales imports
  `materials`' published API (§3, as decided).
- **The item key is the material's number** (SAP's item names its material
  by MATNR, from memory): absent, it is taken; another is refused (422
  `sales.item_key_not_material`). So the price records, discounts and
  scales (ADR-0067 §10-§12), the revenue obligations, the profitability
  segments and the sales analytics find a material item by key as they
  find any other: "sales prices found by material as well as by key" is
  met without a material on the price record (decided by default; the
  lane owns no pricing beyond the key lookup).
- **The material** is one of the tenant's (422 `request.reference_not_found`
  naming `items[i].material_id`), `active` on a new item (422
  `sales.material_not_usable` for `pending` or `blocked`), of any type: a
  sales view per sales organisation (MVKE) is Later, so a material needs no
  extension to a plant to be sold. Its description is the item's when the
  item sends none; one sent is the item's own (SAP's item text, from
  memory).
- **The quantity** is in the material's base unit or one of its
  alternative units and converts exactly in six decimals (422
  `sales.invalid_material_quantity` naming `items[i].quantity.unit`). The
  converted quantity is not stored, as S1e's order item does not store it:
  it is taken where stock moves (S2b's goods issue).
- **An item an order change keeps** keeps its material: the column is not
  among the application's grants on `sales.sales_order_item` (000355), and
  a quotation's items are immutable. Its new quantity must still convert
  exactly; a material blocked since does not refuse the change, as S1e's
  kept stock item. An added item is checked as a new one, its refusals
  naming `new_items[i]`.
- **Reads:** every sales item (`SalesItem`: quotation, order and billing
  items) answers `material_id`, its number being `item_key`; a billing
  document's item has its order item's. Delivery confirmations, returns
  and credit memo requests keep naming the item by its key.
- **One check for both contexts:** `materials.Material.ForItem` (the
  published API) checks an item naming a material (active when added, keyed
  by the number, in one of its units, exact) and gives its key and
  description; `UnitRefusal` says why a unit or quantity is refused. Sales,
  procurement and S1e's stock item use them, each with its own problem
  codes; `ByNumber` reads materials by number for the mapping.
- **S1f2, migration 000397:** `procurement.rfq_item.material_id` and
  `procurement.catalog_item.material_id` (expand: nullable); the
  application may update a catalog item's `material_id`, which
  `catalog_item_material_fixed` lets it set once and never change or clear,
  for the tables' owner too; `procurement.requisition_item.material_number`,
  the material's number kept beside its id as SAP's item keeps MATNR
  (`requisition_item_material_number`: only with a material, 1 to 40
  characters; schema tests `db/purchasing_material_items_test.go`). A
  requisition item's `material_id` (000006, unchecked until now) is checked
  as it is entered, and the item answers the number as its `item_key` when
  it has no catalog item's (review round 1: an id with the number a
  consumer needs).
- **Purchasing items** are checked as a sales item is (422
  `request.reference_not_found`, `procurement.material_not_usable`,
  `procurement.key_not_material` naming the RFQ item's `material_key` or the
  catalog item's `item_key`, `procurement.invalid_material_quantity` naming
  the item's unit; a catalog item, having no quantity, needs only its unit
  to be the material's). A requisition item has no key of its own; an RFQ
  item's `material_key` and a catalog item's `item_key` become optional in
  the contract, required without a material. Requisition items are checked
  as new on every write: a draft's material blocked since refuses its next
  change, as a draft's other references do.
- **The material is carried** from a catalog item to a requisition item
  taken from it (which may send that material or none, 422
  `procurement.catalog_item_override` otherwise), from a requisition item
  to the RFQ item created from it, and from an RFQ item to its award's
  contract item and to the purchase order an award creates. An RFQ's keys
  are unique: a requisition item is asked for by its key (its catalog
  item's, or its material's number), and items sharing a key (one material
  twice, or a material whose number an unmapped catalog item's key is)
  are each asked for by the requisition's number and their item number,
  without the material, rather than refused (decided by default; review
  round 1: such a requisition could otherwise never be sourced). A purchase order's item keeps
  answering `material_id` only for a stock item (S1e).
- **The mapping** (`POST /v1/catalog-material-mappings`,
  `procurement.catalog.manage`) maps a company's catalog, the master data
  new items are taken from: each active catalog item without a material
  whose key is the number of an active material, in one of its units,
  takes it, its version raised, audited and published
  (`CatalogItemChanged` gains `material_id` within v1). The items are locked
  in key and id order, so two runs of a company wait for each other; a
  second run maps nothing twice (a test holds the first run's transaction
  and sees the second wait). The report lists every key still without a
  material before the run, `mapped`, `no_material` or `not_mappable` with
  its reason (the status, or every unit that is none of the material's),
  and its items' count, with the items of each outcome totalled. It answers 200 with its report, a
  run as `/v1/accrual-proposals` is, not a collection custom method (those
  answer 202 with an Operation).
- **Documents are not re-keyed** (decided by default): a quotation, sales
  order, billing document, requisition, RFQ or contract already made keeps
  its items, so nothing billed or received changes, and SAP does not re-key
  a document's item either (from memory). Sales prices need no mapping:
  they are found by the material's number (S1f1). Mapping by a table of key
  and material pairs, open documents' items and contracts' items are Later.
- Walkthrough step 135, `step_material_items`, after step 134: the sales
  part (S1f1), then a requisition item by material and the catalog mapped
  (S1f2).

### S2o (2026-11-19)

The SAP migration run (ADR-0012, ADR-0050 §10's pattern, docs/migration.md
"Plants, storage locations and materials") loads the material master. No
migration: the external references are `integration.external_ref`'s.

- **A new dependency direction, `integration → materials`**, through
  `materials.Migration`, the context's import entry point in its published
  API (and `tenancy.OrgUnitMigration`, integration already importing
  tenancy). Materials imports nothing new, so there is no cycle; the
  `internal/layout` row names this section.
- **The run is the approval** (decided by default, as for migrated centers
  and suppliers): a migrated material is created `active` with its create
  change `applied`, no approval request, its reason "Migration run <id>:
  SAP material <MATNR>"; a material an earlier run created is extended to
  the plants and storage locations a later run adds by an `update` change
  applied at once (`materials_extended`), never shrunk. Each is checked as
  a request is (type, units, active plants of companies the run may act
  in) and audited and published (`MaterialChanged`, `MaterialChangeChanged`)
  as the API's changes are. A migrated create lists no possible
  duplicates: the run holds its company's material range from its first
  material on, and the duplicate check's description lock taken after it
  would deadlock with a request taking the two the other way round. A
  material with a pending change is not extended (409
  `materials.change_pending`, a load refusal): applying that change would
  replace its plants and drop the extension.
- **Locks** (ADR-0008, review round 1): a request takes a material or a
  company's material range and then the tenant's material change numbers;
  the run takes the materials it extends, then every new material's number
  (`Migration.Number`, before it writes any change), and the change
  numbers last, so it never waits for a material or a range while holding
  them. It holds the change numbers until it commits, so a material
  request in the tenant waits for the load (a cutover window).
  `TestMaterialLoadAndRequestDoNotDeadlock` (batch 83's integration)
  forces a request holding the range to wait while the run starts: the
  run waits for the request, and both finish.
- **Numbers** come from the `material` range of the company of the
  material's first plant (by WERKS) in the scope; SAP's MATNR is kept as
  the external reference `MARA/<MATNR>` (external numbering stays Later,
  §S1a). Plants are `T001W/<WERKS>`, storage locations
  `T001L/<WERKS>/<LGORT>`.
- **Plants and storage locations** become org units coded as SAP's WERKS
  and LGORT, a plant in the company code T001W names (BUKRS flattened in
  from T001K by BWKEY), a storage location under its plant; an active one
  the company already has with that code (under that plant) is taken
  instead of created, one that is not active refuses its key. Since
  batch 84 a storage location's code is unique under its plant, as SAP
  keys LGORT within its WERKS (below, "Storage location codes"), so one
  LGORT at two plants of a company code loads as two storage locations;
  until then tenancy kept it unique in the company and the run refused it
  (coordinator decision, batch 83).
- **Held back, not refused:** a material whose base or alternative unit is
  none of `ref.unit_of_measure`'s, whose conversion (MARM UMREZ/UMREN) is
  not whole numbers from 1 to 1,000,000 (a value with decimals of zero
  reads), whose base unit's own row is not 1/1, which lists a unit twice,
  whose type is none of ROH, HALB, FERT, HAWA, NLAG and DIEN, whose group
  is no material group or which has no description is a quality warning
  "held back: <reasons>" and is not loaded; the rest loads. A material, or
  its plant or storage location data, flagged for deletion (LVORM) is not
  migrated, a warning. Errors refuse the run: a row twice, plant data of a
  material not in MARA, storage location data without plant data or of a
  storage location not in T001L, a code that is no org unit code, a plant
  or storage location without a name. The description is the English MAKT
  text, else the first other language's (a warning), as centers' texts are.
  SAP's internal unit keys (T006-MSEHI, such as ST) are not mapped onto
  the platform's: an extract must carry the commercial code, or the
  material is held back (specialist question).
- **Reconciliation** per company code: `Plants`, `Storage locations` and
  `Materials` with their differences by SAP key (`plant <WERKS>`, `storage
  location <WERKS>/<LGORT>`, `material <MATNR>`: type, group, base unit,
  status, description, the company's plants with their storage locations,
  alternative units); held-back and deletion-flagged materials are left
  out on SAP's side, as payables' duplicate invoices are.
- **File extract only:** the OData mapping (API_PRODUCT_SRV and the plant
  APIs) is not built; an OData extract carries no material master (tracker
  leaf split from S2o).
- Walkthrough: `migrated_materials` in step 3, `step_migrate`, with the six
  checks among the run's.

### Storage location codes (2026-11-19)

Tracker leaf "Storage location codes unique per plant" (review:batch83):
a storage location's code is unique under its plant (its parent org
unit), as SAP keys LGORT within its WERKS (T001L, from memory), not
within its company; every other org unit's code stays unique in its
legal entity and kind.

- **Expand, contract** (06 §6.4): migrations 000412 and 000413 build
  `org_unit_code_once` (legal entity, kind, code; every kind but storage
  locations) and `storage_location_code_once` (legal entity, parent,
  code; `NULLS NOT DISTINCT`, so a storage location without a plant stays
  unique in its legal entity) concurrently; 000414 then drops 000002's
  key. No row migrates: the company key held every storage location the
  plant key holds. Both map to 409 `tenancy.org_unit_code_taken`, a
  storage location's naming the plant; a move under a plant that has the
  code is refused the same way (`PATCH /v1/org-units/{id}`).
- **Reads by code.** `tenancy.OrgUnitMigration.OrgUnitByCode` takes the
  parent: a storage location is found under the plant SAP names it at.
  Inventory and materials read org units by id only, and every response
  naming a storage location's code names its plant's code beside it, so
  nothing else reads by code (decided by default: no change there).
- **The SAP migration** (S2o) no longer refuses one LGORT at two plants
  of a company code, and no longer refuses a storage location the company
  has under another plant: SAP's is created under its own plant. The
  mock's Laval plant 3200 has a raw materials store 0001, as Mississauga's
  3100 has (`migrated_materials`, step 3).

### S2p (2026-11-19)

The SAP migration run takes the stock over at the cutover (plan-supply-chain.md
§S2p; docs/migration.md "Stock and values"). No migration: the external
references are `integration.external_ref`'s.

- **A new dependency direction, `integration → inventory`**, through
  `inventory.Endpoints.TakeOver` and `TakenOver` (`internal/inventory/takeover.go`,
  the context's published API; integration declares the port `Stock`).
  Inventory imports nothing new, so there is no cycle; the `internal/layout`
  row names this section.
- **What is taken over.** SAP's valuation of a material that loads at one
  of its plants (MBEW: VPRSV S or V as `standard` or `moving_average`, the
  price STPRS or VERPR per price unit PEINH, the valuation class BKLAS,
  which must be one of the company's `companies[].account_determination.inventory`)
  becomes inventory's valuation, created as `POST /v1/material-valuations`
  creates one; its unrestricted stock at the plant's storage locations
  (MARD LABST) one initial entry (561) dated the company's date today as
  the run read it when it locked the company's range (below), its
  header text "Migration run <id>: SAP stock of material <MATNR> at plant
  <WERKS>" (a 561 takes no reference, `material_document_reference`). At a
  moving price each storage location is worth its share of SALK3 by
  quantity (`money.Allocate`, so the shares add up to SAP's value); at a
  standard price the stock is worth its quantity at the price, as every
  standard-priced receipt is. The valuation is kept as `MBEW/<BWKEY>/<MATNR>`,
  the document as `MKPF/<BWKEY>/<MATNR>`; a later run keeps both as they
  are (the stock is taken over once, at the cutover). Report counts
  `material_valuations` and `initial_entries`, extract count `mbew`.
- **The migration clearing account.** The entry posts the stock on the
  class's stock account against its `initial_entry` account (GBB BSA, §8),
  which a tenant names its migration clearing account for the cutover
  (SAP's practice, from memory). SAP's journal brings SAP's G/L balance of
  its stock accounts with it, so the books are right when that balance is
  on the clearing account too: SAP's stock account (as the journal loads
  it) is the class's `initial_entry` account and the class's `stock`
  account another, which the take-over fills; the clearing then nets to
  zero. Decided by default, the safer of the two: the take-over never
  redirects SAP's journal, and a setup that holds the stock twice (the
  class's stock account also SAP's G/L stock account) fails the control
  "Stock accounts" below instead of loading silently.
- **Reconciliation** per company code: `Stock` and `Stock: valuations
  with differences` (each valuation by `stock <BWKEY>/<MATNR>`: class,
  price control, stock, value and stock per storage location), `Stock
  value total` and `Stock accounts: accounts with differences` (per stock
  account of the classes, SAP's values against the account's balance on
  the platform in the run's fiscal year, which is the take-over's: a
  take-over in another fiscal year is refused. The balance is read from
  the year's journal lines, so a reconciliation of a run of a later
  fiscal year, whose opening balance a carry-forward holds outside them
  (ADR-0060 §5), would show the taken-over value as a difference; the
  stock is taken over once, at the cutover, and reading the carried-forward
  balance into the check is Later). The trial balance and the total
  debits leave the initial entries out (`ledger.Reports.EntryTotals`
  taken off `Totals`), as SAP's journal has no document of them: the
  stock controls reconcile them.
- **Refused, an error** (a stock left out would pass a reconciliation that
  leaves it out too): a valuation twice, a valuation area that is not one
  plant's (valuation at company code level), split valuation (BWTAR), a
  price control other than S and V, a class the company lacks, a price
  unit outside 1 to 10,000, a price or value that is no amount, a standard
  price of zero, a stock (LBKUM) that is not the sum of the storage
  locations' LABST (stock in quality inspection, blocked or in transfer is
  not taken over: SAP's INSME, SPEME, UMLME are not extracted; since V358
  INSME and SPEME are, and LBKUM is their sum with LABST), stock at a
  storage location flagged for deletion, a value without stock, MARD stock
  without a valuation, and stock of a material type that keeps none. The
  stock of a material that does not load (held back, flagged for deletion
  or not extended to the plant) is a warning naming what is not taken
  over. The services' refusals (no initial entry account, a valuation the
  plant has already, no `material_document` range) are load refusals, and
  so is a take-over whose entry falls in another fiscal year than the
  run's.
- **Locks** (ADR-0008, review rounds 1 to 3; coordinator's decision of
  19 Nov after round 3). One global order, which every posting's order is a
  part of: order items, `goods_receipt`, `material_document`, an order's
  GR/IR lock, then the journal's ranges (`journal_we` first). It is a goods
  receipt into stock's order (`POST /v1/goods-receipts`: item,
  `goods_receipt`, valuations, `material_document`, GR/IR, `journal_we`); a
  GR/IR clearing takes GR/IR then `journal_we`, a goods movement or count
  `material_document` then the journal, an invoice items, GR/IR, the
  journal. The run follows it: it locks the order items it moves
  (`lockOrderItems`), loads the receipts (`goods_receipt`; a loaded receipt
  posts no entry, `PostLoadedReceipt`, and the invoiced take-over none),
  takes the `material_document` range of each company whose stock it posts
  without drawing a number (`lockStock`: `Stock.LockNumbers`, inventory's
  port over `configuration.Numbers.Lock`, in company code order; it
  answers the company's date today it locked the fiscal year's range for,
  and the run dates that company's take-overs that day, so a run crossing
  midnight into a new fiscal year still draws from the range it holds,
  batch 84 integration), then the
  GR/IR locks of the orders it posts GR/IR lines on (`lockGRIR`, split out
  of `takeOverGRIR`), and only then posts (`stock`, `takeOverGRIR`, the
  invoices, the journal). Taking the range before the GR/IR locks, rather
  than locking every item of the GR/IR orders, also covers an item added on
  the platform and not in the extract. Tests in
  `internal/integration/stocklock_test.go` force each opposite posting to
  hold its first lock while the run starts (a goods receipt on a migrated
  order; a GR/IR clearing; a goods receipt into stock, holding
  `material_document` and then taking the GR/IR lock): the run waits, and
  both finish; each fails on the order it replaced. The valuations and
  stock rows the run writes are new; a valuation the plant has already is
  refused.
- **Mock:** company 3000's steel sheet (moving, 1,200 KG worth 3,000.00 at
  3100/0001), shelving (standard 85.00 at both plants) and hex bolts
  (moving 12.00 per 100, 6,500 PC worth 780.00 at 3200/0001 and 0003), all
  of class 3100; the held-back washer's 300 pieces are a warning.
  Walkthrough `migrated_stock` in step 3.
- **Not built** (Later, plan §S2p): split valuation, valuation at company
  code level, SAP's other stock types (quality inspection, blocked,
  returns, in transfer), special stocks (consignment, sales order and
  project stock), the stock over OData (batches: S2f5; serial numbers:
  S2g4), and
  topping a taken-over stock up to SAP's in a later run.
- **The walkthrough's two-run go-live** (walkyear, review:batch128; no rule
  changed). The story's SAP history is the year before the run's
  (`PREV`), so that it lies in the past on every day of the year, and
  Maple goes live on 1 January of the run's year. Its books of `PREV` load
  in runs of `PREV` from an extract without the material master and the
  stock (MARA, MAKT, MARM, MARC, MARD, MBEW, MCH1, MCHA, MCHB, EQUI, EQBS),
  as the refusal above requires; the material master and stock SAP holds
  at the cutover load in a run of the run's year, whose initial entries
  fall in it, on an extract of SAP's master data without `PREV`'s
  documents (journal, orders, receipts and invoices: a run of a later
  year compares the open GR/IR positions and invoiced quantities of the
  extract's orders with its own year's journal alone). The material master
  goes with the stock, as a material held back for its stock (the laser
  distance meter, S2g4) would otherwise load without it in `PREV`. That
  run reconciles the stock (`Stock`, `Stock value total`, `Stock
  accounts`, `Batch stock`, `Serial numbers`); a second run of the year
  takes none of it over again (S2f5, S2g4). Walkthrough step 3,
  `cutover_extract` and `golive_migration`.

### S2c (2026-11-19)

- Migration 000406: `inventory.count_document` (SAP IKPF) and
  `inventory.count_item` (ISEG), the rules of 03 §3.35 under schema tests
  (`db/physical_inventory_test.go`, the triggers also as the owner); the
  permission `inventory.count.write` (reads under `inventory.stock.read`).
  Fixture companies number count documents `PI`; the walkthrough's pilot
  settings add Maple's `PI` range (`physical_inventory`; since batch 84
  Canada 2026.12 and UAE 2026.9 bring it, ADR-0048 As built).
- `POST /v1/physical-inventory-documents` (SAP MI01), `GET` (plant,
  storage location, material, status; the latest first) and `/{id}`,
  `:enterCount` (MI04, `If-Match`). Writes are human-only
  (`x-agent: false`); no agent's never-list names them, as no agent counts.
- **One storage location per document**, up to 100 items, one per
  material: a stocked material of the tenant, `active` or `blocked` (a
  blocked material's stock is still counted, as a blocked material's
  document is still reversed, S1c), never `pending`; extended to the
  plant, kept at the storage location and valued in the plant, so its
  difference can be posted (422 `inventory.no_valuation` at creation, not
  at posting). Decided by default.
- **The book quantity is frozen** as the document is created: the
  valuations and then the stock rows of its materials are locked in the
  order every posting takes them (S1d's Locks; a row with no quantity
  written for a material never moved there), and each item's book
  quantity is the stock row's quantity under that lock.
- **The posting block is always set** (SAP's MI01 indicator, optional
  there; here the safer default): while an item is `open` no goods
  movement of any kind moves its material at that storage location.
  `takeStock`, which every posting passes (a person's, a reversal, a goods
  receipt, the migration's initial entries, S2b's goods issue), refuses it
  under the stock rows' locks, naming the material, the location and the
  document (409 `inventory.posting_blocked`); the database's
  `count_posting_block` refuses what passes it. A count takes the same
  stock rows' locks before it writes its items, so a posting and a count
  of one location serialize: the posting that came first is in the book
  quantity, one that comes after is refused (`TestCountAndIssueAtOnce`).
  The book quantity frozen is therefore the book quantity when the
  differences are posted (S2d). Counting while goods move, and a book
  quantity frozen at a past date, are Later.
- **One open count per material and storage location** (409
  `inventory.count_open`, naming the open document, checked under the
  same locks; `count_item_one_open`): a recount is a new document once
  the first is closed (posted, rejected or withdrawn, S2d).
- **Counts** are entered by item number, in the material's base unit or
  an alternative unit, converted exactly (`inventory.inexact_quantity`),
  zero included: a zero count is entered as `0`, in any unit of the
  material. An item is counted once (409 `inventory.item_counted`;
  `count_item_once`); entries may come in several calls under the
  document's row lock and `If-Match`; the document is `counted` once every
  item is. A document no longer `counting` takes no count (409
  `inventory.count_invalid_status`).
- **Audited at each step** (`inventory.count_document.create`, `.count`),
  naming its items' materials and quantities; no event, as for credit
  limit changes: the stock moves only by the material documents of S2d,
  which publish `MaterialDocumentPosted`.
- Walkthrough step 141, `step_count`.

### S2d (2026-11-19)

- Migrations 000407 and 000408: the movement types `701` and `702`, the
  account determination key `inventory_difference:<class>` (widened NOT
  VALID, validated by 000408), the count document's approval, value and
  closing, the item's difference, value and material document, the rules
  of 03 §3.35 under schema tests (`TestDifferenceRules`); the permissions
  `inventory.count.post` and `inventory.difference.approve` (an approval
  permission, which agents never hold).
- `POST /v1/physical-inventory-documents/{id}:postDifferences` (SAP MI07,
  `If-Match`), human-only. A document is posted whole, once every item is
  counted (`counted`); posting some items of it is Later.
- **Gains and losses apart:** the gains as one material document of
  `701`, the losses as one of `702`, as one movement type per document
  holds (As built S1c; SAP's MI07 posts both in one, from memory). Their
  item numbers are the count document's; neither is posted by
  `POST /v1/material-documents` (422 `inventory.unknown_movement_type`)
  nor reversed (409 `inventory.reverse_count`): a count is the record of
  what was there, and a new count corrects it (decided by default; SAP
  allows no cancellation of an MI07 posting either, from memory, for the
  specialist).
- **Valued at the material's price** as any receipt or issue is (S1d's
  `valueLines`): a gain at the moving price or what the standard price
  makes of the stock (422 `inventory.no_price` while a moving price is
  zero), a loss at the value it takes from the stock; posted as `WA`
  between the class's stock account and its new `difference` account
  (`companies[].account_determination.inventory[].difference`, an expense
  holding gains and losses alike; SAP's GBB with modifier INV, from
  memory), 422 `inventory.no_inventory_account` without it.
- **Tolerance:** `companies[].inventory_difference_tolerance`, an amount
  in the company's currency, the limit of a document's differences
  valued gains and losses alike (SAP's tolerance group's limit per
  document, OMJ2, from memory; per item and per user group are Later).
  None is zero: every difference of any value is approved (the safer
  default, as a missing manual entry limit, T35). Above it the document
  waits (`pending_approval`) on an approval request of object type
  `inventory_difference` for the fixed role `controller`
  (`approvals.DefaultInventoryDifferenceRole`, as GR/IR clearings, whose
  differences reach profit and loss too), naming the value asked for; the
  requester never approves (the approvals context). Approval posts the
  differences as valued then, in the approver's transaction on the
  company's date then; rejection (`rejected`) or the requester's
  withdrawal (`withdrawn`) posts nothing and closes the document, lifting
  the posting block: the materials are recounted by a new document
  (MI11's link between the two is Later; an item recounted on its own
  document before posting is S2d2's). The posting block holds while the
  differences wait, so the book quantity is still the frozen one.
- **Locks:** the count document's row, then the valuations and stock rows
  of every item with a difference in the order every posting takes them
  (`lockCount`, so the second material document locks nothing new), then
  numbers and the ledger. The document's items are closed before its
  material documents are written, so its own block does not refuse them;
  a posting of another document never locks a count document, so no
  cycle. Two postings of one document at once post once
  (`TestPostDifferencesAtOnce`).
- `inventory` imports `approvals` (its request type and object types), a
  new direction decided here, as `materials` and `credit` do (no cycle:
  approvals imports no context).
- Each material document is published as `MaterialDocumentPosted`, its
  audit naming the count document; the count document's steps are audited
  (`.request`, `.post`, `.reject`, `.withdraw`). The web workspace names
  the object type, headless otherwise.
- Walkthrough step 141 extended: the pilot's settings add account 5198,
  the class's `difference` account, and a tolerance of CAD 50.00.

### S2d2 (2026-11-25)

Recounts with history, the first item of the tracker's "later:
difference posting variants" leaf (plan-supply-chain.md §S2d2), decided
by default from SAP's recount (MI11, ISEG's recount counter ZAEHL and the
recount indicator, all from memory, for the specialist):

- **The same document, not a new one.** SAP's MI11 marks the item and
  creates a new document for the recount, linked to the old (from
  memory); here the recount stays on its item, as the brief and S2c's
  one open count per material and location make simpler: the item keeps
  its book quantity, its posting block and its number, and a second
  document never holds the material while the first waits. Recounting by
  a new document linked to the first is in the leaf's remainder.
- `POST /v1/physical-inventory-documents/{id}:recount`
  (`recountPhysicalInventoryItems`, `If-Match`, permission
  `inventory.count.write`, as entering a count: SAP's MI11 is the
  counting clerk's transaction too, from memory), human-only
  (`x-agent: false`), by item number (422 `inventory.unknown_item`,
  `inventory.duplicate_item`). Each item's count is kept as an **earlier
  count** (`inventory.count_item_recount`, migration 000490), numbered
  from 1 among the item's counts, with what it counted in the base unit
  and as entered, when and by whom, and when and by whom it was sent for
  the recount; the item is then open to be counted again through
  `:enterCount`, its `count_no` one more, and the document is `counting`
  until every item is counted (from `counted`, the one way back the
  status flow allows, and only while an item is uncounted). Only the
  latest count is posted: `:postDifferences` reads the item's count as
  before, and an earlier count is never posted.
- **When.** An item is recounted while its document is `counting` or
  `counted` and the item is counted (409 `inventory.item_not_counted`
  otherwise). A document `pending_approval` is not recounted (409
  `inventory.count_invalid_status`, as `posted`, `rejected`,
  `withdrawn`): its approval request names the value of the counts it was
  asked for, so the approver rejects and a new document counts again, as
  S2d has it; a recount asked while differences wait for approval
  (withdrawing the request) is in the remainder. A posted item is not
  recounted (409).
- **At most 99 counts** of an item (98 recounts, 409
  `inventory.recount_limit`; `count_item_recounts_check`): SAP sets no
  limit that we know of (from memory); a bound keeps a document's history
  finite.
- **The database holds the history** (03 §3.35): an earlier count is
  insert-only and is the open, unposted item's count as it is, numbered
  after the item's earlier ones (`count_item_recount_check`); a count is
  taken off an item only with its recounts one more and that earlier
  count written (`count_item_once`, widened); a counted document goes back
  to `counting` only while an item of it is uncounted
  (`count_document_status_flow`, widened); a count's name goes with the
  count (`count_item_counted_by_name_check`, `count_item_once`); the down
  migration refuses while an earlier count or a count's name exists. Schema tests `TestRecountRules`,
  `TestRecountTriggersAsOwner` (as the owner), `TestRecountDownRefused`
  (as a migrating role held to RLS).
- **Locks.** The count document's row (`FOR UPDATE`), which `:enterCount`
  and `:postDifferences` take first, then its items; the earlier count's
  foreign key takes the item's key share, which the item's own update
  (no key column) does not conflict with. A recount and a posting at once
  are ordered by the document's lock and the second refused at the
  version it read (`TestRecountAndPostAtOnce`).
- **Read.** Each item gives `count_no` and `earlier_counts` (in count
  order, empty when never recounted), so the document shows each item's
  counts in order: its earlier counts, then its latest
  (`counted_quantity`). **Who** counted and who sent an item back are
  given by id and by name as named then (`counted_by_name`,
  `recounted_by_name`, read through the new `People` port, the app's
  `LedgerPeople`, when the count or recount is written, as sales' credit
  release and shipping's trade compliance release keep theirs): a count
  entered from this version on names its counter, an earlier one has no
  name. The audit record and the event carry the ids alone (ADR-0079, PO
  2026-11-05).
- **Audited and published.** `inventory.count_document.recount` names
  the document, each item's count number and the counts set aside
  (`recounted`). Unlike the count's other steps, a recount publishes
  **PhysicalInventoryRecountRequested** (asyncapi, inventory channel):
  whoever counts again (a counting device or a warehouse system) learns
  that an item is open again; it names the document, its company, plant
  and storage location, its status and version, and each item, in the
  request's order, with its material and the count set aside, by person
  id, never a name. Not
  offered to webhooks until a consumer asks.
- **Agents.** `recountPhysicalInventoryItems` is on the never lists of
  the count planning and demand forecasting agents (ADR-0072 As built
  S2e, S2m). The counts due (S2c2) and the count planning agent's last
  count read posted documents only, so a recount changes neither.
- **Personal data** (batch 96S integration): the three names as named
  then, `count_item.counted_by_name`, `count_item_recount.counted_by_name`
  and `recounted_by_name`, are entries of the personal data inventory
  (ADR-0079 §9, `internal/records`), counted for the principal they name
  (`counted_by`, `recounted_by`), as sales' and shipping's names as
  released are; records' `TestInventoryCoversTheDatabase` refused the
  lane's tip without them. No deletion run blanks a principal's name
  (T100c blanks business partners'), so they stay with the count as the
  others stay with theirs.
- Walkthrough step 141, `step_count`, extended: Wade's first count of the
  brackets is sent for a recount by Ines, recounted, both counts shown in
  order, the latest posted; a posted document's item is not recounted.

**Later** (the leaf's remainder): a recount by a new document linked to
the first (SAP MI11's), a recount while differences wait for approval,
difference reasons (S2d3 below), approval tiers by value, a tolerance per
item and per user group, partial posting of a document's items.

### S2d3 (2026-11-29)

Reasons on physical inventory differences, an item of the tracker's
"later: difference posting variants" leaf (plan-supply-chain.md §S2d3),
decided by default from SAP's reason for an inventory difference (MI04
and MI07, ISEG-GRUND, the reasons of T157D per movement type, all from
memory, for the specialist):

- **The movement reasons' list, no second one.** S1c2's configuration
  section `inventory.movement_types` takes `701` (a count's gain) and
  `702` (its loss) beside the types a person posts
  (`config.ReasonMovementTypes`, which `TestReasonMovementTypes` now holds
  to inventory's `byPerson` and `count` types), each with its own reasons
  and `reason_required`, governed as before (tier 2; a reason never
  removed once activated). Gain and loss are separate lists, as the
  section is per movement type and SAP's reasons are (from memory); a
  tenant that configures neither counts and posts as before.
- **Named with the count** (`reason_code` on `:enterCount`'s items),
  not when the differences are posted: the book quantity is frozen when
  the document is created, so the difference, and with it its movement
  type, is known when the count is entered, and the person who counts
  knows why; `:postDifferences` takes no body and posts the document
  whole. Checked by S1c2's check (`movementReason`) against the type the
  difference posts: one of its reasons (422
  `inventory.unknown_movement_reason`, a gain's reason on a loss
  included) and one where the type requires it (422
  `inventory.movement_reason_required`), each naming
  `items[i].reason_code`. A count equal to the book posts nothing and
  names none (422 `inventory.reason_without_difference`, new; the
  database's `count_item_reason_check`).
- **Kept with the count** (`inventory.count_item.reason_code`, migration
  000518): set with it and never changed after; a recount sets it aside
  with the count as the earlier count's (`count_item_recount.reason_code`)
  and the recount is entered with its own (`count_item_once` and
  `count_item_recount_check` widened; schema tests `TestCountReasonRules`,
  `TestCountReasonTriggersAsOwner`, `TestCountReasonDownRefused`; the
  down refuses while a count or an earlier count names one).
- **A rule that changes after the count.** `reason_required` binds what is
  posted after it (S1c2): `:postDifferences` refuses a difference without
  a reason its type now requires (422 `inventory.movement_reason_required`,
  naming the item), and the item is recounted with one. Differences
  already waiting for approval are posted by the approval as they were
  asked for, checking no reason again: the approval's completion is a
  step that must not be refused for good by a later change of the rule.
- **Carried onto the posting**: each line of the 701 or 702 keeps its
  item's reason (`inventory.movement.reason_code`), which the material
  document's read describes, `listMaterialDocuments?reason_code=` finds
  and MaterialDocumentPosted names, as S1c2 built for a person's
  movements. No valuation, posting, tolerance or approval rule changes.
- **Read, list, audit, event**: each item and each earlier count gives
  `reason_code` and `reason_description` (the description as the active
  configuration says now, read only when a count names a reason);
  `listPhysicalInventoryDocuments` takes `reason_code`, matching a
  document an item's latest count of which names it, as its material
  filter matches an item; the count's audit records name each item's
  code, and PhysicalInventoryRecountRequested the code of the count set
  aside (codes, no text).
- **People only**: `enterPhysicalInventoryCount` is human-only
  (`x-agent: false`) and on the never lists of the count planning and
  demand forecasting agents by name (`countagent.Never`,
  `demandagent`'s), so the field adds no agent path; the agents' reads
  gain the fields and the filter.
- **Locks**: none new. The entry and the posting take the document's row
  lock first, as before; the reason is a column of the item they update.
- Walkthrough step 141, `step_count`, extended (`count_reasons`): Ada
  configures 701's and 702's reasons through a governed change, a loss
  requiring one; Wade's loss without one is refused, entered as MISS,
  kept with the first count when Ines sends it for a recount, and named
  again with the recount; the bolts' count equal to the book takes none;
  the 702 keeps MISS, and the list by it finds the document.

**Later** (the leaf's remainder): a reason named or changed when the
differences are posted (SAP MI07's), a reason that decides the account,
reasons by plant, approval tiers by value (product owner: a money rule),
a recount by a new document linked to the first, a recount while
differences wait for approval.

### S2d4 (2026-11-30)

A difference's reason named or changed when the differences are posted,
an item of the tracker's "later: difference posting variants" leaf
(plan-supply-chain.md §S2d4), decided by default from SAP's reason for an
inventory difference entered when the differences are posted (MI07, and
MI20's, from memory, for the specialist):

- **On the posting, not a new operation.** `:postDifferences` takes an
  optional body (`PhysicalInventoryDifferencePosting`, additive): items by
  number, each with a `reason_code`. Without a body, or for an item it does
  not name, the posting is today's. The permission stays
  `inventory.count.post`: whoever posts the differences names their
  reasons, as SAP's MI07 lets the poster (from memory).
- **Named where none, replaced otherwise, never taken off.** A reason the
  posting names is checked as the count's is (`countReason`, S1c2's
  `movementReason`): one of the configured reasons of the type the item's
  difference posts (422 `inventory.unknown_movement_reason`, a gain's
  reason on a loss included), none on an item counted as its book (422
  `inventory.reason_without_difference`), each item of the document once
  (422 `inventory.unknown_item`, `inventory.duplicate_item`), each naming
  `items[i]`. The same list, no second one. A reason is not removed at
  posting: a count that should name none is recounted (S2d2).
- **The rule that requires a reason** (S2d3) reads the final reason: a
  difference without one, from its count or from the posting, while its
  type requires one is refused (422 `inventory.movement_reason_required`,
  the existing code, its detail now saying the posting can name it).
- **Kept with the latest count.** The reason is written to
  `inventory.count_item.reason_code` under the document's row lock before
  the differences are valued, so the material document's line carries it
  (`inventory.movement.reason_code`, MaterialDocumentPosted, the read and
  `listMaterialDocuments?reason_code=`), and so a posting above the
  tolerance keeps it while it waits: the approval posts it, checking
  nothing again (S2d3's rule). Earlier counts keep theirs. A refused
  posting rolls the reasons back with it. The database lets the reason
  change only on an open, counted item whose difference is not posted
  while its document is `counted`, never to none (`count_item_once`,
  migration 000533; schema tests `TestCountReasonAtPostingRules`,
  `TestCountReasonAtPostingAsOwner`, the down's revert in
  `TestDownsRevert`).
- **Audited, with the former value.** Each reason the posting names or
  changes is recorded in one audit record per posting,
  `inventory.count_document.reason` (item, material by id and number, the
  reason and the one it replaced, none where the count named none), whose
  actor is who named it; the posting's own record follows as before. A
  reason named as the count named it changes nothing and is not recorded.
  No event of its own: a count document's steps publish none but a
  recount, and MaterialDocumentPosted names the final reason.
- **People only**: `postPhysicalInventoryDifferences` is human-only
  (`x-agent: false`) and on the never lists of the count planning and
  demand forecasting agents by name (`countagent.Never`, `demandagent`'s),
  so the body adds no agent path.
- **Locks**: none new. The posting takes the document's row lock first, as
  before; the reasons are a column of its items, written before the
  valuations and stock rows are locked in the order every posting takes
  them.
- Walkthrough step 141, `step_count`, extended: in the second count, Wade
  named no reason for the brackets' gain; Ines names FOUND as she posts,
  FOUND on the bolts' loss is refused naming `items[0].reason_code`, the
  differences wait for Carla's approval with FOUND kept, and the approved
  701's line carries FOUND.

**Later** (the leaf's remainder): a posted difference's reason changed
afterwards, a reason changed while the differences wait for approval, a
reason that decides the account (a money rule, product owner), approval
tiers by value, a recount by a new document linked to the first, a recount
while differences wait for approval.

### S2d5 (2026-12-01)

A recount by a new document linked to the first, an item of the
tracker's "later: difference posting variants" leaf (plan-supply-chain.md
§S2d5), decided by default from SAP's recount (MI11 creates a recount
document whose items refer to the original's, and the original's items
are marked as recounted; all from memory, for the specialist):

- **Beside the same-document recount, not in its place.** S2d2's
  `:recount` stays as it is: the plan lists the linked document as a
  separate later item and does not say it replaces it. Which one a
  controller uses is theirs: the same document keeps one history per
  item; a new document gives the recount its own number, date, counter
  and approval.
- **A new operation**, `POST /v1/physical-inventory-documents/{id}:createRecountDocument`
  (`createPhysicalInventoryRecountDocument`, body as `:recount`'s: items
  by number), rather than a flag on `:recount`: it creates a document,
  so it answers 201 with the new document, its `ETag` and `Location`. The
  first's `If-Match` guards it, and the first's version moves by one.
  Permission `inventory.count.write`, as `:recount` (SAP's MI11 is the
  counting clerk's, from memory); human-only (`x-agent: false`), on the
  count planning and demand forecasting agents' never lists
  (`countagent.Never`, `demandagent.Never`, ADR-0072 As built S2e, S2m).
- **When.** As `:recount`: a `counting` or `counted` document, each item
  counted (409 `inventory.item_not_counted`), named once (422
  `inventory.unknown_item`, `inventory.duplicate_item`); a document
  pending approval, posted, rejected or withdrawn is refused (409
  `inventory.count_invalid_status`); a recount while differences wait for
  approval stays in the remainder. The 99-count limit is the same
  document's (S2d2): the new document counts the item from its first
  count, so `inventory.recount_limit` is `:recount`'s alone.
- **The recount document.** Of the same plant and storage location,
  dated the company's date today and numbered from its
  `physical_inventory` range like any count document, `counting`, its
  items numbered from 1 in the first's item order, each with the first's
  material and book quantity, copied, not read again: the posting block
  has kept the stock as the first froze it, so the difference is measured
  against the same book. The materials are not checked again as a new
  document's are (a material blocked since is counted, as on the first).
  It names the first (`recount_of_id`, `recount_of_number`) and is
  counted, recounted (either way) and posted by every rule of a count
  document: the approval above the company's tolerance, reasons (S2d3,
  S2d4). A recount document's items can be handed on to a further one.
- **The first.** Each item handed over keeps its count (no earlier count
  is written: the count stays the item's), names the recount document
  (`recount_document_id`, `_number`, and its `_status` read now) and is
  closed there. It is never posted or recounted there (409
  `inventory.item_under_recount` from `:recount`, `:createRecountDocument`,
  a count entered for it at `:enterCount` and a reason named for it at
  `:postDifferences`). Posting the first
  posts its other items' differences only; an item handed over keeps no
  difference, value or material document, and a first whose every item
  was handed over posts nothing when it is posted, which closes it.
- **Settled by the recount.** The handed item's outcome is the recount
  document's, read through the link: posted by it, or, when its
  differences are rejected or withdrawn, nothing posted, the material free
  and counted again by a new document as S2d has it for any rejected
  count. The first's item is not opened again: no count document is
  deleted (a deletion flag is S2c's Later), and opening a closed item would
  reopen a document that may be posted. The counts due and the count
  calendar (`dueJoins`) and the count planning agent (`reading.counts`)
  read an item handed over as no count of its document, neither posted nor
  open: the recount document's own item holds the location while it is
  open, and its posting is the count, or nothing when it posts none.
- **No gap in the posting block.** In one transaction under the first's
  row lock: the recount document's row, the first's items closed and
  linked, then the recount's items, open. A movement checks the open
  items under its stock rows' locks and the database's
  `count_posting_block` on every movement; at every commit one of the two
  items is open, so none passes between them. The first's items close
  before the recount's open, as `count_item_one_open` asks; no stock row
  is locked, since neither the stock nor the book is read.
- **The database holds the pair** (03 §3.35, migration 000546):
  `count_document.recount_of` of the same location
  (`count_document_recount_of_fkey`, `_check`), never updated (no grant);
  `count_item.recount_document_id` only on a counted, closed item posting
  nothing (`count_item_recount_document_check`), set once while open on a
  counting or counted document, closing it, to a counting document whose
  `recount_of` is its own (`count_item_once`, widened); the items pair by
  material and book at commit (`count_recount_paired`, a deferred
  constraint trigger: the first's item closes before the recount's
  opens). The down refuses while a recount document exists. Schema tests
  `TestRecountDocumentRules`, `TestRecountDocumentTriggersAsOwner`,
  `TestRecountDocumentDownRefused`, and the down's revert in
  `TestDownsRevert`.
- **Locks.** The first document's row (`FOR UPDATE`), which every writer
  of its items takes first; the recount document is the transaction's
  alone until it commits. Its foreign keys take key shares on the
  first's row, which the transaction holds already, and on its own.
  A recount by a new document and the first's posting at once are
  ordered by the row lock and the second refused at the version it read
  (`TestRecountByDocumentAndPostAtOnce`).
- **Audited on both, published once.** The recount document's creation
  (`inventory.count_document.create`) names the first (`recount_of`,
  `recount_of_number`); the first's
  `inventory.count_document.recount_document` names the recount document
  and the items handed over with their counts, and each item's link.
  PhysicalInventoryRecountRequested is published for the first, as a
  recount on the same document is, its items in the request's order with
  the count each keeps, and two new optional fields,
  `recount_document_id` and `recount_document_number` (asyncapi,
  additive, ADR-0041), so whoever counts again learns which document to
  count on.
- Walkthrough step 141, `step_count`, extended (`count_recount_document`):
  a third count of the brackets and bolts, the bolts handed to a recount
  document, the first showing the link and posting the brackets alone,
  the bolts recounted and their 702 posted from the recount document, the
  first's bolts then settled.

**Later** (the leaf's remainder): a recount while differences wait for
approval, approval tiers by value, a posted difference's reason changed
afterwards, a reason changed while the differences wait for approval, a
reason that decides the account.

**S2b1** (ADR-0083, lane ship, 2026-11-19): movement types `601` (goods
issue for a delivery, posted by shipping through
`Endpoints.IssueForDelivery`, its reference the outbound delivery's
number) and `602` (its reversal, in the database's rules, posted by no one
yet); a valuation class's `cost_of_goods_sold` account (SAP GBB VAX, from
memory), an expense, which a 601's value posts against. `Endpoints.Held`
reads a location's stock without a lock for shipping's picking.

### S2h (2026-11-20)

- Migrations 000418 and 000419: the movement type `351` and its
  `reference` (widened NOT VALID, validated by 000419);
  `inventory.movement.in_transit` and `inventory.transit_stock`, which
  `movement_stock` adds a line in transit to instead of the location's
  stock; `count_posting_block` only on lines not in transit;
  `procurement.stock_transport_order` and `_item`; the permissions
  `procurement.stock_transport.read`, `.write` and `.post`. Rules of 03
  §3.8 and §3.35 under schema tests (`db/stock_transport_test.go`, the
  order's trigger also as the owner, the down's refusal).
- **The order is procurement's** (the plan's "order type in procurement";
  SAP's purchasing document type UB, from memory), a table of its own
  rather than a purchase order: it has no supplier, prices, approval or
  GR/IR. It is numbered from the company's own `stock_transport_order`
  range (fixture `TO`; no country pack ships one yet, the walkthrough's
  pilot settings add Maple's), as each new document type is. Decided by
  default.
- **Checked by inventory as its goods issue will be** (`Endpoints.
  TransportQuantities`, published beside `IssueForTransport` and
  `ReceiveForTransport`): both plants active plants of one company the
  caller may act in, the material active, stocked, extended to both and
  kept at both storage locations, its quantity exact in its base unit; a
  material once per order. The stock and valuations are checked only at
  the goods issue.
- **Goods issue (351)**, through `IssueForTransport` in the order's
  transaction, the order's row locked first (nothing locks valuations or
  stock before an order, so no cycle; `TestStockTransportsInOppositeOrder`):
  each item is a transfer between plants (S1c's 301) whose receiving line
  is in transit to the receiving storage location: valued at the
  receiving plant at what the issue took (at a standard price its
  quantity at the price, the rest a price difference), posted as `WA`
  between the plants' stock accounts, so the receiving plant's valuation
  holds the stock in transit (SAP's 351 within a company values it in the
  receiving plant, from memory: for the specialist). A count of the
  supplying location blocks the issue; one of the receiving location
  does not (no count blocks stock in transit).
- **Goods receipt (101)**, through `ReceiveForTransport`: each item's
  quantity leaves the stock in transit (409 `inventory.insufficient_stock`
  when less is in transit, `transit_stock_not_negative` beneath) and
  enters the receiving storage location, a transfer within the receiving
  plant's valuation (as a 311), so nothing is posted. Its movement type is
  SAP's 101 (from memory), named "Goods receipt for a stock transport
  order" on the document, which lines in transit tell from a purchase
  order's 101. A material blocked since the issue is still received (its
  stock is the company's already); a count of the receiving location
  blocks it.
- **The base quantity is fixed at creation** (review round 1): the order
  keeps each item's quantity in the base unit as converted then, and its
  goods issue and receipt move exactly that (`TransportItem.BaseQuantity`),
  the lines showing the unit ordered: an alternative unit's factor a
  material change sets or removes since moves nothing else, so the
  receipt takes out of transit what the issue put in
  (`TestStockTransportUnitChanged`).
- **The order moves whole** (`open`, `in_transit`, `received`), one goods
  issue of every item and then one goods receipt, each step under the
  order's row lock and `If-Match`, guarded by the status and version read
  (409 `procurement.stock_transport_issued`,
  `procurement.stock_transport_not_in_transit`). Neither document is
  reversed (409 `inventory.reverse_stock_transport`); neither is posted by
  `POST /v1/material-documents` (422 `inventory.unknown_movement_type`).
  Audited at each step (`procurement.stock_transport_order.create`,
  `.goods_issue`, `.goods_receipt`); no event of the order, as for count
  documents: its stock moves by the material documents, which publish
  `MaterialDocumentPosted` with each line's `in_transit` (not required,
  ADR-0041). Writes are human-only (`x-agent: false`); no agent's
  never-list names them, as no agent posts goods movements.
- **Stock in transit is no location's stock**: `GET /v1/stock` (now and
  as at a day) leaves its lines out; the order's items answer what is in
  transit (`in_transit_quantity`), and a material document's lines which
  are in transit. A document's `reference` finds its order through
  `GET /v1/stock-transport-orders?number=` (review round 1).
- Walkthrough step 147, `step_stock_transport`.
- **Not built** (Later, plan §S2h): partial issues and receipts,
  reversals (352, 102), a delivery between the
  plants, a list of stock in transit, intercompany transfers (S2i).
- **Cancellation** (batch 93, 2026-11-23; review:batch92): an order
  entered by mistake was open for ever, a planning run counting it as the
  supplying plant's demand and the receiving plant's receipt (ADR-0084 As
  built, stock transport orders). Decided by default, from SAP's deletion
  indicator on a stock transport order's items before their goods issue
  (from memory, for the SAP specialist), and from how a purchase order is
  cancelled (`cancelPurchaseOrder`):
  - `POST /v1/stock-transport-orders/{id}:cancel` cancels an `open`
    order, the whole order (it moves whole, so items are not cancelled
    one by one), at the version read (`If-Match`), under its row lock;
    the update is guarded by the status and version read. An order whose
    goods issue is posted, `in_transit` or `received`, is refused (409
    `procurement.stock_transport_issued`, its stock having moved; undoing
    it is the reversal that is Later), and one already cancelled too (409
    `procurement.stock_transport_cancelled`), which also refuses its goods
    issue; its receipt is refused as for any order not in transit.
  - `cancelled` is final: migrations 000465 (the status and issue checks
    widened NOT VALID, the order's trigger allowing open to cancelled
    alone) and 000466 (validated), under schema tests
    (`db/stock_transport_test.go`, the trigger also as the owner, the
    down's refusal of cancelled orders with row security off). No reason
    or date columns: the audit record and `updated_at`/`updated_by` say
    who cancelled it and when, as for a purchase order.
  - It moves no stock and posts nothing. Planning stops counting it with
    no change of its own: `Orders.TransportsDue`, `TransportsOnOrder` and
    `TransportReceipts` read the orders by status (`TestStockTransportCancel`,
    `TestPlanningRunTransports`, `TestSopSupply`).
  - The permission is `procurement.stock_transport.write`, the one that
    creates the order (its description says so now), as
    `cancelPurchaseOrder` takes the purchase order's create permission.
    Human-only (`x-agent: false`), as the order's other writes; the
    demand forecasting and replenishment agents' never lists name it
    (the replenishment agent's names `createStockTransportOrder` too:
    an order to another plant is supply a run counts, so its `TestNever`
    holds every write named `StockTransportOrder`).
  - Audited (`procurement.stock_transport_order.cancel`) and published as
    `StockTransportOrderCancelled` (procurement, offered to webhooks: no
    personal data), naming the order by id and number, its company,
    plants and items' materials by id and by code or number, the quantity
    ordered and in the base unit. The goods issue and receipt still
    publish no event of the order: their material documents do.
  - Walkthrough: `step_stock_transport` (step 147) refuses cancelling the
    issued order; `step_mrp` (step 152) cancels an order of 30 gaskets
    entered by mistake, refuses cancelling it again, and the runs count
    only the open order of 80.

### S2i (2026-11-21)

Decided by default from SAP's cross-company stock transport order (from
memory, for the specialist) and plan §S2i, which splits it into S2i1
(built), S2i2 and S2i3 (tracker leaves).

- **The order is the receiving company's purchase order** naming the
  plant that supplies it (`supplying_plant_id`; SAP's purchasing
  document with a supplying plant, EKKO-RESWK, type NB between
  companies). S2h kept its order out of purchase orders because it has no
  supplier, prices, approval or GR/IR; between companies the order has
  all four, so it is a purchase order: numbered, released (and approved
  by the release strategy) and received as any, its GR/IR positions the
  ledger's per order item. Migration 000443 adds the supplying plant, set
  at creation, and the goods issue's material document, number and day,
  under `purchase_order_issue` and the trigger `purchase_order_supply_fixed`
  (schema tests in `db/intercompany_transport_test.go`, the trigger also
  as the owner, the down's refusal); 000444 validates the widened checks.
- **Partners.** The order's supplier is the business partner whose group
  company (ADR-0059 §4) is the supplying plant's company (422
  `procurement.intercompany_supplier`; `partner.Supplier.GroupCompanyID`
  added to the published read). SAP assigns that vendor to the supplying
  plant (LFA1-WERKS, from memory); here the group company already says
  which partner a company is. The supplying plant is an active plant of
  another company (422 `procurement.supplying_plant_invalid`,
  `procurement.supplying_plant_own_company`, which points to S2h's order).
  The supplying company bills the business partner that is the receiving
  company (S2i2).
- **Transfer price** is the order item's price in the order's currency,
  entered or from a contract as on any order. S2i2's billing bills it,
  so the billing's price is the order's and S2i3's invoice matches the
  receipt. SAP prices the billing by the supplying side's own conditions
  (PI01, billing type IV, from memory), which can differ: Later.
- **Items are stock items** (422 `procurement.intercompany_item_not_stock`)
  **without an over-delivery tolerance** (422
  `procurement.intercompany_over_delivery`; the company's default is not
  applied): the receipt takes what the issue issued.
- **Goods issue (643)**, `POST /v1/purchase-orders/{id}:postIntercompanyGoodsIssue`
  (`procurement.stock_transport.post`, human-only): a released order's
  every item, its ordered quantity, from the storage location of the
  supplying plant the request names per item (422
  `procurement.issue_items`), once (409 `procurement.intercompany_issued`;
  409 `procurement.not_intercompany` for another order), under the
  order's row lock at the version read, through inventory's
  `IssueForIntercompany` in the request's transaction: checked, valued
  and posted as an outbound delivery's 601 is (`prepare`, `posted`;
  S2f3 gave the 601 an expiry check of its own), in the supplying company, WA Dr cost of goods sold,
  Cr stock (SAP's 643, from memory). The caller acts in both companies:
  the order's and, as inventory checks, the supplying plant's. Audited
  (`procurement.purchase_order.goods_issue`); no event of the order, as
  for S2h: the stock moves are MaterialDocumentPosted. Not reversed (409
  `inventory.reverse_stock_transport`), nor posted by
  `POST /v1/material-documents` (422 `inventory.unknown_movement_type`).
- **Goods receipt** is the order's 101 (S1e), at the order price against
  GR/IR, refused before the issue (409 `procurement.intercompany_not_issued`)
  and beyond it (409 `procurement.over_delivery`).
- **In transit** the goods are in neither company's stock or valuation:
  the issue took them out of the supplying company's books and the
  receipt puts them into the receiving company's (SAP's two-step
  transfer between companies without stock in transit valuation, from
  memory). S2h's `inventory.transit_stock` is not used: it is valued in
  the receiving plant, which between companies would book the receiving
  company's stock before its receipt. Cancelling or closing an order
  whose issue is posted and not all received is refused (409
  `procurement.order_in_transit`); a released intercompany order is not
  changed (409 `procurement.intercompany_order_change`), as its issue
  issues the ordered quantities.
- **A return (122) is refused** as for every stock item (422
  `procurement.stock_item_return`, S1e): it would take the goods out of
  the receiving company with nothing bringing them back to the supplying
  one. The receipt's own reversal (102) puts them back in transit.
- **The receipt's posting date is the receiving company's**, as any
  receipt's: it is not held to the issue's day, which is the supplying
  company's in its own time zone (decided by default: each company books
  its own document on its own day).
- **The supplying company's work list**: `GET /v1/purchase-orders`
  filters by `supplying_plant_id` and by `issued` (review round 1); the
  material document's `reference` names the order's number, in the API
  and in MaterialDocumentPosted, whose movement type lists `643`.
- Walkthrough step 155, `step_intercompany_transport` (after
  `step_count_agent`, before the close).
- **Not built** (Later, plan §S2i): partial and repeated issues, a
  delivery between the companies, the 643's reversal (644), changing a
  released intercompany order, the supplying side's own pricing,
  one-step transfers (645), stock in transit valuation and its list,
  customs (S2s).

### S2i2 (2026-11-22)

Intercompany billing, decided by default from SAP's intercompany billing
of a cross-company stock transport order (billing type IV, from memory,
for the specialist) and S2i's decisions above.

- **A document of its own**, `sales.intercompany_billing` with its items
  (migration 000448, 03 §3.29; schema tests in
  `db/intercompany_billing_test.go`, the insert-only triggers also as the
  owner, the down's refusal). A sales billing document bills a sales
  order's delivered items, which its keys, triggers and readers
  (returns, credit memo requests, revenue) rest on; a goods issue of a
  purchase order has no sales order. Its number is of the supplying
  company's `billing_document` range, as SAP numbers both kinds alike.
- **Billed and posted at once**: `POST /v1/intercompany-billings`
  (`sales.billing.post`, human-only) enters and posts the customer
  invoice through receivables in the request's transaction and writes the
  billing with it, or nothing (SAP releases an IV billing to accounting
  as it is created, from memory). There is no `created` state and the
  billing never changes; cancelling it, a credit memo of it and the
  receiving side's reversal are Later.
- **Once per goods issue**: an order whose goods issue is not posted is
  refused (409 `sales.intercompany_not_issued`), one billed already too
  (409 `sales.intercompany_billed`, read first and, for two racing, the
  unique key `intercompany_billing_once`). An order naming no supplying
  plant is no intercompany one (422 `sales.not_intercompany`).
- **Who bills**: the caller acts in both companies, as for the goods
  issue: the order is read through procurement's published
  `Orders.Issued` (wired by the composition root, as sales does not
  import procurement) for a caller who may act in its company, and the
  supplying plant's company is one the caller acts in too (422
  `request.reference_not_found` naming `purchase_order_id` otherwise).
  Either company's people read the billing (`GET`, the list filtered by
  either company and by order): it is the supplying company's bill and
  the receiving company's invoice to enter (S2i3).
- **Locks**: `Orders.Issued` reads the order `FOR SHARE`, so no change of
  the order (each takes its row `FOR UPDATE`) runs beside the billing;
  the goods issue is fixed already (`purchase_order_supply_fixed`).
  Beyond it the billing takes what a billing document's post takes in
  the supplying company (its number ranges, the invoice, the ledger's
  posting); the receiving company's goods receipt of the order takes the
  order and the receiving company's, so the two meet only on the order's
  row, which the billing never waits for while holding the other's.
- **Customer**: named by the request and checked as S2i1 checks the
  order's supplier: the business partner whose group company is the
  order's company (422 `sales.intercompany_customer`;
  `partner.Customer.GroupCompanyID` added to the published read), set up
  as a customer in the supplying company (receivables' check, 422
  `receivables.customer_not_usable`). Its payment term is the
  customer's in the supplying company.
- **Prices and amounts**: every order item once (422
  `sales.intercompany_items`), its ordered quantity, which the goods
  issue issued, at the order's price; its amount is the order item's
  value as procurement computes it (quantity × price ÷ price unit,
  rounded half away from zero; a stored value out of range fails
  closed), so the billing's net is the order's, the transfer price. An
  intercompany order's item is valued above zero (422
  `procurement.intercompany_item_value` when the order is created or
  changed, review round 1): receivables refuses a customer invoice item
  of zero, and every item of the goods issue is billed, so an order with
  such an item could otherwise never be billed. The
  billing's currency is the order's; the supplying company books it at
  its average rate as any foreign-currency invoice.
- **Account and tax**: each item names the supplying company's revenue
  account and, optionally, its output tax code and jurisdiction, as a
  sales item names them (SAP determines them by account determination,
  key ERL, and the IV conditions, from memory: Later with the supplying
  side's own pricing). An item whose code levies the UAE's emirates and
  that names none takes the supplying plant's region (the seller's side,
  ADR-0049 §11, the rule a sales item's default follows, one helper
  `defaultedTo`). Receivables calculates the tax at the billing date's
  rates and refuses what it refuses for any invoice, named by the
  request's own fields (`asPosting`). Each item keeps the tax its
  invoice item bore, for S2i3.
- **Dates**: the billing date is the one given, else the supplying
  company's date today, never before the goods issue (422
  `sales.billing_before_issue`); it is the invoice and tax date. The
  posting date is the one given, else that company's date today.
- **Records**: audited (`sales.intercompany_billing.create`); no event of
  its own, the invoice publishing CustomerInvoiceChanged and
  CustomerInvoicePosted.
- **The invoice's source**: a customer invoice's `source_document_id` may
  now name an intercompany billing; the contract says so beside the
  billing document it named alone (review round 1). Both are numbered
  from the `billing_document` range, so the id tells them apart.
- Walkthrough step 155, `step_intercompany_transport` (its
  `intercompany_billing` part): Maple Gulf Trading bills Maple the
  lamps it issued, CAD 320.00 zero-rated (Z0), Dr 1200 Cr 4000, once.
- **Not built** (Later): cancelling or crediting a billing, billing a
  partial or repeated issue (with them, plan §S2i), the supplying side's
  own pricing and account determination, an outgoing e-invoice of a UAE
  company's intercompany billing as a step of its own.

### S2i3 (2026-11-22)

The receiving company's supplier invoice from the intercompany billing,
decided by default from SAP's invoice receipt of an intercompany billing
(the IV billing's invoice entered in the receiving company, by EDI or
MIRO against the stock transport order's receipt, from memory, for the
specialist) and S2i's and S2i2's decisions above.

- **Entered from the billing**:
  `POST /v1/intercompany-billings/{id}/supplier-invoices`
  (`enterIntercompanySupplierInvoice`, `payables.invoice.capture`,
  human-only as the goods issue and the billing are): the billing's
  sub-collection, a plain create answering 201 with the invoice (a
  collection custom method would start a job and answer 202, 04 §4.8);
  payables reads the billing through its port `IntercompanyBillings`,
  which the composition root wires to sales' `GetIntercompany` (payables
  does not import sales). A billing billed to a company the caller may
  not act in, or none, is 404, so ids cannot be probed: the supplying
  company's people do not enter the receiving company's invoice.
- **As capture reads a document**: the billing states what a document
  prints, so it goes through capture's code (`capturedInput`,
  `capturedTax`, `capturedExtensions`) rather than a second mapping: the
  order (by its number in the receiving company) gives the supplier, the
  business partner that is the supplying company (S2i1), and the items,
  each order item once at its quantity and the billing item's net; the
  supplier reference is the billing's number, the invoice date the billing
  date, the currency, gross and tax the billing's. Source `edi`, as the
  brief's design asked (an electronic document from the other company);
  the invoice names the billing (`intercompany_billing_id`).
- **Tax**: each item keeps its order item's input code where it charges
  the rate the billing item's output code charges in the supplying
  company on the billing date; else the one input code of the receiving
  company charging it is proposed, and with none or several the invoice
  is held naming the line, as for a captured document (T61d). An item
  billed without a code, or at 0%, whose order item has none stays
  without one: nothing is charged and nothing is recovered (decided by
  default: a 0% line would otherwise hold every zero-rated or exempt
  billing of a company without a 0% input code, as Maple has none); one
  billed without a code whose order item has one states 0%, so that code
  stays only where it charges nothing (review round 1). A
  code the supplying company no longer has on that date holds it, naming
  the line. A stated tax the codes do not bear out holds it with
  `payables.tax_mismatch`'s figures. Whether the receiving company owes
  or recovers tax of its own on the supply under its country's rules (a
  cross-border one, say) is not decided here: the person applies it while
  the invoice is parked; a rule of it is Later, for the specialist.
- **Parked or held, for a person to post**: matched against the order's
  receipts as any order invoice (`:match`, three-way), and posted
  (`:post`) it debits GR/IR at the order price, which is the billing's,
  so the order's GR/IR clears and the receiving company's entry is the
  billing's gross; nothing posts automatically.
- **Once per billing** (409 `payables.intercompany_billing_entered`
  naming the invoice, read first; for two racing the key
  `supplier_invoice_billing_once`): a rejected, cancelled or reversed
  invoice frees the billing, as `supplier_invoice_no_duplicates` frees a
  reference. The key holds whatever the parked invoice's supplier
  reference is changed to, which the duplicate reference check alone
  would not. Migrations 000455 (the column and its check, `edi` alone,
  added NOT VALID), 000456 (validated), 000457 (the key, built
  concurrently); schema tests in `db/supplier_invoice_billing_test.go`,
  the down's refusal too.
- **Locks**: the billing is insert-only and read without a lock; the
  invoice takes what any invoice entry takes (its number range, the
  order's read); the key's wait orders two entries of one billing.
- **Records**: audited (`payables.supplier_invoice.create`) and
  published (SupplierInvoiceCaptured, SupplierInvoiceHeld when held) as
  any entry. No agent's scope covers supplier invoices, so no never list
  changes; the operation is `x-agent: false`.
- Walkthrough step 155, `step_intercompany_transport` (its
  `intercompany_invoice` part): Alex enters Maple Gulf Trading's billing
  as Maple's invoice, CAD 320.00 without tax, once; matched and posted,
  Dr GR/IR, Cr the supplier, the order's GR/IR 0.00.
- **Not built** (Later): entering it automatically when the billing
  posts, a rule of the receiving company's own tax on the supply, a credit memo
  from a cancelled or credited billing (S2i2's Later).

### S2f (2026-11-20)

- Migrations 000428 and 000429 (03 §3.35, S2f): `materials.material.batch_managed`,
  `inventory.batch`, `inventory.batch_stock`, `inventory.movement.batch_id`
  and the stock rows' `batch_managed`, under schema tests
  (`db/batch_test.go`, the batch's trigger also as the owner, the down's
  refusal); the permission `inventory.batch.write` (reads under
  `inventory.stock.read`).
- **Batch management is the material's, fixed once created**
  (`batch_managed` on `POST /v1/materials`, SAP MARA's XCHPF, from
  memory), as its base unit is (§7): SAP refuses changing it once stock
  exists; here it never changes, the safer default. Only a material kept
  in stock is batch-managed (422 `materials.batch_managed_not_stocked`).
  It is on the material's create change for the approver and in
  `MaterialChanged` (not required, ADR-0041). Plant-level batch
  management (MARC's XCHAR) is Later. Decided by default.
- **A batch is unique per material** (SAP's batch level "material", from
  memory, rather than its default "plant"), so a transfer between plants
  keeps its batch. `POST /v1/batches` (SAP MSC1N, human-only): its number
  given by the request (a supplier's lot or the plant's; internal
  numbering from a range is Later), 1 to 10 characters (CHARG, from
  memory), its manufacture date, its expiry date optional (a lot that
  does not expire) and never before it (422 `inventory.batch_dates`); the
  material not pending (422 `inventory.material_not_usable`) and
  batch-managed (422 `inventory.material_not_batch_managed`); a number
  again 409 `inventory.batch_exists`. A batch is the tenant's, as its
  material is, and does not change (dates and batch status Later).
  Audited (`inventory.batch.create`); no event, as a batch moves no stock.
  `GET /v1/batches` (material, number) and `/{id}`.
- **Every movement of a batch-managed material names a batch of it**:
  `POST /v1/material-documents` items take `batch_id` (422
  `inventory.batch_required`, `inventory.batch_invalid`, and
  `inventory.batch_not_allowed` for another material); a transfer (311,
  301) receives the same batch (a transfer to another batch, SAP's 309,
  is Later); a reversal moves its original's batches. The lines and
  `MaterialDocumentPosted` (not required) name the batch by id and number.
  **The flows that carry no batch yet refuse a batch-managed material**
  at the flow's first step, so no document is created that cannot
  complete (review round 1): a purchase order's stock item (422
  `procurement.invalid_stock_item`, as it is created or changed), a new
  quotation or sales order item (422 `sales.material_not_usable`; review
  round 2) and, beneath it, an outbound delivery's item (422
  `shipping.material_not_usable`), a stock
  transport order (at its creation, `TransportQuantities`) and a count
  document (at its creation; both 422 `inventory.batch_not_supported`,
  which the goods receipt and goods issue also answer beneath), and the
  SAP stock take-over (561 without a batch, `inventory.batch_required`),
  each Later; a batch-managed material is created once no pre-S2f
  version serves (a stock row an earlier version writes is not
  batch-managed); the plan's slice names the
  batch on movements and stock, which the person's goods movements
  carry. Decided by default. S2f1 lifted the purchase order's refusal,
  and S2f2 the quotation's, the sales order's and the delivery's: a
  delivery's goods issue (601) and its reversal (602) carry the batch
  (ADR-0083 As built S2f2).
- **Stock by batch beside the location's**, not a wider stock key:
  `inventory.batch_stock` (SAP MCHB beside MARD), rather than the plan's
  "stock key extended, expand-migrate-contract", so `inventory.stock` and
  every reader of it (`GET /v1/stock`, `Held`, the counts, ATP's read)
  stay as they are. The database adds a batch's movement to both rows
  and refuses a movement whose batch does not match its stock row's
  `batch_managed`, so the batches at a location add up to its stock
  (`movement_batch`). The stock row carries the flag, written from the
  material by the application as it writes the row, so the database
  needs no read of the materials schema (02 §2.1).
- **Locks:** a posting locks the valuations, then the locations' stock
  rows, then the batch stock rows it moves (material, plant, storage
  location, batch, as PostgreSQL orders uuids), writing an empty row for
  a batch's first movement there, then checks each batch never goes below
  zero in line order (409 `inventory.insufficient_stock` naming the
  batch; `batch_stock_not_negative` beneath). The location's lock comes
  first, so two postings of one location serialize as before
  (`TestBatchIssuesAtOnce`).
- `GET /v1/batch-stock` (material, plant, storage location, batch): each
  batch's stock at a location now, with its dates; as at a date is Later.
- Walkthrough step 149, `step_batches`.
- **Not built** (Later, plan §S2f): batches in the purchase order's
  goods receipt, the delivery's goods issue, stock transport orders,
  counts and the SAP take-over; a batch created at goods receipt; internal
  batch numbers; changing a batch's dates; batch status (restricted
  stock); stock by batch as at a date; transfer to another batch (309);
  expiry checks and batch determination (FEFO), classification,
  where-used and recall.

### S2f3: an expired batch's check at goods issue (2026-11-29)

One item of the tracker's "later: batch variants" (plan-supply-chain
§S2f3; no migration). Decided by default, for the product owner's review
(SAP's shelf life expiration date check, its activation per plant and per
movement type, from memory, for the SAP specialist):

- **Found first**: a batch carries a manufacture date and an optional
  expiry date, not before it (S2f), given at its creation or by the
  purchase order's goods receipt that creates it (S2f1), and never
  changed; nothing read the expiry date but the batch's own reads. No
  movement checked it: a delivery's goods issue and its parts (S2f2,
  S2b5) and a person's issue checked the batch's material and stock only.
- **Off by default, per company**: the configuration's
  `companies[].batches.expiry_check` (tier 2, operational: it posts
  nothing and decides which batches an issue may take, as later
  confirmation decides what an order promises). Decided off because the
  tests and the walkthrough hold batches with fixed expiry dates
  (2027-05-01, 2027-11-02) that steps 143 and 149 and tests issue from: a check
  on by default would start refusing them once those days pass. Off,
  every movement is as before.
- **Which movements**: an issue to a customer or to consumption, the
  movement types marked `expiry`: a delivery's goods issue (601), its
  partial goods issues being 601s too, and a person's issue to a cost
  center (201), the only consumption issue posted today. Never a
  scrapping (551), a transfer (311, 301, or to blocked stock, 344, and
  the other transfers between stock types), a return to the supplier
  (122), a count (701, 702), a reversal (102, 502, 562 and the others) or
  a receipt (a receipt of an expired batch, 501 or 101, is a goods
  receipt check, Later): expired stock must always be able to leave.
  `TestExpiryMovementTypes` holds the list.
- **The rule**: refused when the batch's expiry date is before the
  posting's day, the company's day the document is dated (the expiry
  date is the last day a batch is used: one expiring today is issued);
  a batch with no expiry date is never refused. 422
  `inventory.batch_expired` naming the item's field (`batch_id` of a
  person's item, `batch_number` of a delivery's entry, which shipping
  renames to the request's entry), the batch's number, its expiry date
  and the day. The first such item in the items' order is named.
- **Where it runs**: in `Post` and `IssueForDelivery`, after the company's
  day is read and before the posting's locks: a batch's dates never
  change, so nothing the check reads can change under the locks
  (ADR-0008 holds). Not in `prepare`, which the 643 and a customer's
  return (653) share, so their operations declare no code they cannot
  answer.
- **Agents**: the check is deterministic, in inventory's posting path, so
  every caller meets it: the two goods issue operations and
  `createMaterialDocument` are human-only (`x-agent: false`), and the
  agents that read stock and propose deliveries' or orders' work
  (demand, count planning) hold them on their never lists
  (`TestNever`, internal/demandagent and internal/countagent); a delivery
  made by anyone reaches stock only through them
  (`TestGoodsIssueBatchExpiry`).
- `TestExpiredBatches`, `TestExpiryMovementTypes`,
  `TestBatchExpiryAtIssue`, `TestBatchExpiryOff`,
  `TestDeliveryBatchExpiry` (inventory), `TestGoodsIssueBatchExpiry`
  (shipping). Walkthrough step 149 (`step_batches`, `batch_expiry`):
  Maple checks batch expiry; 5 tubes of a lot that expired a month ago
  are refused to maintenance and the same 5 leave from a good lot.
- **Integration (batch 105S)**: with reasons required on the 201
  (S1c2), an item without one is refused for it first
  (`inventory.movement_reason_required`), then for the expiry. The check
  reads the batch's dates before the posting's locks and its stock, so an
  expired batch answers `inventory.batch_expired` whichever stock type
  holds it, and a batch that has not expired, held in blocked or quality
  inspection stock alone, answers `inventory.insufficient_stock` (S1c3);
  expired stock moves between every pair of stock types
  (`TestExpiredStockBetweenStockTypes`) and goes back to the supplier,
  122, with its reversal (`TestExpiredBatchReturnedToSupplier`). Each
  part of a delivery's goods issue is its own `IssueForDelivery`, dated
  and checked on the company's day it is posted. A count carries no
  batch yet (a count of a batch-managed material is refused), and 701
  and 702 are not marked `expiry`. Walkthrough step 149 switches the
  check off again after `batch_expiry`, its default.
- **Later**: a minimum remaining shelf life per customer, a shelf life
  check at goods receipt, batch status, batch determination (FEFO), and
  the check on a stock transport order's issue once it carries batches
  (S2f4 adds it).

### S2f4: batches in stock transport orders (2026-12-01)

One item of the tracker's "later: batch variants" (plan-supply-chain
§S2f4; migration 000545). Decided by default, for the product owner's
review (SAP's 351, 101 and 643 with a batch, the batch in the stock in
transit and the cross-company receipt under the issuing batch, from
memory, for the SAP specialist):

- **Found first**: a delivery's goods issue names its batches by number
  (S2f2, `deliveryBatches`) and refuses an expired one where the company
  checks expiry (S2f3); a purchase order's goods receipt names its batch
  by number, creating a new one with its dates (S2f1); a person's
  transfer keeps the batch on both its lines. A stock transport order
  (S2h) and an intercompany one (S2i1) refused a batch-managed material
  at creation (`inventory.batch_not_supported`, the order's check of its
  items; `procurement.invalid_stock_item` for an intercompany order), and
  the database refused a batch on a line in transit
  (`movement_batch_not_in_transit`). Neither side of either order is
  reversed yet (409 `inventory.reverse_stock_transport`; the 644, 352
  and the 351's 101 reversal are S2h/S2i Later), so "reversals give the
  batch back" applies to the one reversal that exists: the intercompany
  order's receipt is a purchase order's 101, whose 102 takes its batch
  back out of the receiving store (S2f1, `TestIntercompanyBatches`).
- **Where the batch is named**: at the goods issue, not on the order (the
  order is created without one: `TransportQuantities` checks its items
  as the issue will, the batch aside, `batchLater`), by number, one batch
  per item: within a company in an optional body of `:postGoodsIssue`,
  `items[{item_no, batch_number}]`, each item once and only the order's
  (422 `procurement.stock_transport_batch_item`); between companies as
  `batch_number` on the 643's items. Inventory checks it as a delivery's
  (`deliveryBatches`: required for a batch-managed material, none for
  another, one of the material's batches) and moves it under the stock's
  locks (`takeBatches`). A batch split per item is Later.
- **Expiry**: the 351 and the 643 are marked `expiry`: an order's goods
  issue ships the goods to another plant or company for use there, as a
  delivery ships them to a customer, so a company checking batch expiry
  refuses an expired batch at both (422 `inventory.batch_expired` naming
  the request's `batch_number`). Expired stock still moves between plants
  by a person's transfer (301), which is not marked.
- **In transit**: the 351's line in transit carries the batch, and adds
  to `inventory.transit_batch_stock` beside `inventory.transit_stock`, as
  `inventory.batch_stock` is beside `inventory.stock` (S2f's shape, so the
  stock in transit and its readers stay as they are); the database adds a
  batch's line in transit to it and refuses one that would leave them
  apart, so the batches in transit add up to the stock in transit
  (`TestTransitBatchRules`). Its rows are locked after the batches at
  locations, in the same key order (`batchKey.compare`, transit last, as
  `stockKey.compare`). `GET /v1/batch-stock?in_transit=true` lists it,
  `in_transit` on each row; the default list is as before. Between
  companies nothing is in transit as stock (S2i): the 643's lines name
  the batch issued.
- **The receipt**: within a company the goods receipt names its batches
  as the issue does (same body, required for a batch-managed item), takes
  the batch out of transit and into the receiving store under the same
  batch. A batch is the material's, not a plant's (`inventory.batch` is
  keyed by material and number, SAP's batch level material, from memory),
  so it is the same batch with the same dates at both plants and in both
  companies; nothing is copied. Between companies the receiving company's
  goods receipt names the batch by number as any receipt does (S2f1),
  which finds the existing batch; dates it gives must be the batch's
  (`inventory.batch_dates_differ`).
- **Another batch than issued**: refused, 422
  `procurement.batch_not_issued` naming the receipt's batch field and
  both batches, before inventory moves anything. Procurement checks it,
  which knows the order: inventory's `IssuedBatches` reads the batch each
  item of the goods issue's material document took out of stock, by the
  document's item number, which is the item's position among the order's
  items as the issue listed them (a stock transport order's items are
  never changed; an intercompany order's are not once released,
  `procurement.intercompany_order_change`). The read is by id within the
  tenant, whichever company the caller acts in: the receiving company's
  clerk learns the batch numbers the goods carry, no more. A receipt
  naming no batch is inventory's `inventory.batch_required`.
- **Valuation unchanged**: a batch has no price of its own; the 351, 101
  and 643 value and post exactly as before (no split valuation).
- **People and agents**: the operations are the existing ones, under the
  same permissions (`procurement.stock_transport.post`,
  `procurement.receipt.post`), human-only as before (`x-agent: false`); no
  operation is new, so no never list changes. Serial numbers in stock
  transport orders stay refused (`carriesSerials` excludes them; the
  serial leaf).
- `TestTransitBatchRules`, `TestTransitBatchDown` (db),
  `TestStockTransportBatches`, `TestStockTransportBatchExpiry`,
  `TestIntercompanyBatches`, `TestStockTransportBatchDatabaseFailures`,
  `TestIntercompanyBatchDatabaseFailures` (inventory). Walkthrough step
  149 (`step_batches`, `batch_transport`): the sealant, kept in Montreal
  too, goes there under lot L2611A, a receipt naming L2611B refused; step
  155 (`step_intercompany_transport`): the desk lamp, batch-managed,
  issued by Maple Gulf Trading from lot DL2611 and received under it, a
  receipt naming DL2612 refused.
- **Later**: a batch split in an item, the reversals of either side with
  their batches (with the reversals themselves, S2h/S2i Later), serial
  numbers in stock transport orders, batch determination (FEFO).

### S2f5: batch stock taken over from SAP (2026-12-03)

One item of the tracker's "later: batch variants" (the SAP stock
take-over; product owner's approved list, V398, po:2026-12-02). No
migration; additive contract change only where the stock take-over has
its counterpart (no new operation). Decided by default, for the product
owner's review:

- **Found first**: the stock take-over (S2p) loaded a material's
  unrestricted stock at its storage locations (MARD LABST) as one 561
  without a batch, so `inventory.TakeOver` refused a batch-managed
  material (422 `inventory.batch_required`), and the material master's
  migration (S2o) never set `batch_managed`: a material SAP manages in
  batches loaded as an ordinary one. A 561 carries batches already
  (`tracked`, S2f); a purchase order's goods receipt names its batch by
  number and creates a new one with its dates (S2f1, `receiptBatches`).
- **The material**: batch-managed when SAP's batch management
  requirement is set at client level (MARA XCHPF) or at one of the
  material's plants of the scope (MARC XCHPF); the platform's flag is
  the material's (S2f), so plants that differ hold the material back
  unless MARA's is set. A type that keeps no stock is held back too.
- **The batches**: one item of the initial entry per batch and storage
  location (MCHB CLABS), naming the batch by number; `TakeOver` finds
  or creates it as a goods receipt does (`receiptBatches`), with SAP's
  date of manufacture (HSDAT) and expiry date (VFDAT; empty or 00000000
  none): from MCHA at the plant (SAP's standard batch level, plant),
  else from MCH1 (batch level material or client). At a moving price
  each batch at each location is worth its share of SALK3 by quantity
  (`money.Allocate` over the items, so the shares add up to SAP's
  value); at a standard price the quantity at the price, as S2p. **No new
  money rule**: the platform values a material per plant, never a batch
  (split valuation by batch, MBEW BWTAR, stays refused, an error, as
  S2p refuses every split valuation).
- **Held back, a warning, the rest loading** (the brief's rule for a
  count that does not match: that material refused with its reason, the
  others loaded; a material held back is S2o's way of refusing one
  material): the batches at a storage location not adding up to its
  unrestricted stock (MARD LABST), batch stock of a batch with no
  master, a batch number that is not the platform's (1 to 10 capitals,
  digits, - or _), no date of manufacture (the platform's batch has
  one), an expiry before it or no date, a restricted batch (ZUSTD: the
  platform holds no batch status, so its stock would become
  unrestricted), the same batch with other dates at another plant, batch
  stock of a material SAP does not manage in batches, a stock quantity
  that is no plain quantity. A batch master or batch stock row listed
  twice, and batch stock of a material without plant data at its plant,
  refuse the run (errors), as MARD's rows do. The material's stock is
  then the S2p warning "not taken over". The batches' other stock types
  (CINSM, CEINM, CSPEM, CUMLM, CRETM) are not extracted, as MARD's are
  not: a batch's stock in them leaves the location's LBKUM short of its
  LABST, which S2p refuses.
- **Re-run**: the valuation is kept as `MBEW/<BWKEY>/<MATNR>`, so a later
  run takes nothing over again and creates no batch. The batches are
  created before the take-over (S2g4, Locks); a refused take-over refuses
  the load, which rolls back, so none stays.
- **Reconciliation** per company code: `Batch stock` and `Batch stock:
  batches with differences` (each batch's stock at a storage location by
  `batch <BWKEY>/<MATNR>/<LGORT>/<CHARG>`: quantity, date of
  manufacture, expiry date), beside S2p's controls; a material's text in
  `Materials` says "in batches". `inventory.TakenOver` reads each
  valuation's batches at its storage locations (`HeldStock.Batches`).
- **Contract**: report counts `batch_stocks` (OpenAPI
  `MigrationLoadedCounts`, AsyncAPI's run summary), extract counts
  `mch1`, `mcha`, `mchb`. Locks: see S2g4 (the batches are created
  before the run takes the company's range, by material and number, as
  `createBatches` writes a goods receipt's).
- **SAP facts and their sources** (third-party where SAP's own help has
  no table reference; the SAP specialist confirms on the pilot's
  release): MARA-XCHPF and MARC-XCHPF, the batch management requirement
  indicator (leanx.eu, tables MARA and MARC, third-party); setting
  MARA's sets the plant's (SAP KBA 2784550, "S/4HANA: Batch Management
  Indicator (Plant) set by default", preview); batch levels plant,
  material and client, plant SAP's standard (SAP Help R/3 4.6C, "Specify
  Batch Level and Activate Status Management"; TCUCH-KZDCH per leanx.eu,
  third-party); MCH1 "Batches (if Batch Management Cross-Plant)" and MCHA
  (plant level) with HSDAT date of manufacture, VFDAT shelf life
  expiration or best-before date, ZUSTD batch in restricted-use stock
  (leanx.eu, tables MCH1 and MCHA, third-party; their keys inferred from
  field order); MCHB "Batch Stocks" with CLABS valuated unrestricted-use
  stock beside CINSM, CEINM, CSPEM, CUMLM and CRETM (leanx.eu, table
  MCHB, third-party); a restricted batch's stock is restricted-use stock,
  moved only by a status change (SAP Help R/3 4.70, "Batch Status
  Management"); SAP's own stock migration posts movement type 561 by
  default (SAP KBA 3688181, preview) and carries batches (KBA 3752726,
  preview); 561 is the initial entry of stock balances (SAP Help ERP 6.0,
  "Initial Entry of Stock Balances", read through a search engine's
  extract). **From memory**: that the batches at a storage location add
  up to MARD's stock of the same type; that VFDAT 00000000 is "none".
- **Mock and walkthrough**: company 3000's threadlocker (HAWA, PC,
  XCHPF), batches L25091 (40 at 3200/0001, 120 at 3200/0003) and L25110
  (80 at 3200/0003), 240 pieces worth 1,080.00 at a moving 4.50; step 3,
  `migrated_batches` and the delta run (`delta_migration`).
- **Not built**: batch stock over OData, the batches' other stock types,
  a restricted batch status, batch classification and characteristics,
  vendor batch numbers (LICHA), and a batch's dates changed by a later
  run.

### S2g3: serial numbers in stock transport orders (2026-12-02)

One item of the tracker's "later: serial number variants" (plan-supply-chain
§S2g, S2g3; migration 000559), the same slice as S2f4 for serial-managed
materials, file by file. Decided by default, for the product owner's
review (SAP's 351, 101 and 643 with serial numbers and a serial number
in transit, from memory, for the SAP specialist):

- **Found first**: a serial number's status is where it is in stock
  (`inventory.serial`: a plant's storage location, or none) and its
  history is `inventory.movement_serial`; receipts (501, 561, a purchase
  order's 101, a customer's 653), issues (201, 551, a delivery's 601, a
  return's 122), transfers (311, 301) and their reversals move it. A
  stock transport order and its goods issue refused a serial-managed
  material (`carriesSerials` excluded them, `inventory.serial_not_supported`),
  an intercompany order its stock item (`procurement.invalid_stock_item`),
  and the database refused a serial number on a line in transit. A
  material may be both batch-managed and serial-managed (As built S2g):
  its stock transport order names both, each rule on its own
  (`TestStockTransportBatchAndSerial`).
- **Where the serial numbers are named**: at the goods issue and the goods
  receipt, as S2f4 names the batch: `serial_numbers` beside `batch_number`
  on the entries of the optional body of `:postGoodsIssue` and
  `:postGoodsReceipt` (`batch_number` no longer required there: an entry
  names a batch, serial numbers or both; additive), and on the 643's
  items. The order is created without them, in whole units of the base
  unit (422 `inventory.serial_quantity` at creation, `trackedLater`). The
  same entry rules hold (each item once and only the order's, 422
  `procurement.stock_transport_batch_item`: one list of entries, one
  rule, so one code). Inventory checks the units as any issue's: one per
  unit (`inventory.serial_required`), each once (`inventory.serial_repeated`),
  each in stock at the supplying location (409 `inventory.serial_not_in_stock`).
- **In transit**: a unit issued by a 351 (its line in transit names it) or
  a 643 (its line issues it via transit, `movement_serial.via_transit`)
  is in transit (`inventory.serial.in_transit`): in no stock, at neither
  plant (`plant_id` empty, `serial_transit_in_no_stock`). The 351 keeps
  the receiving location on its line in transit; the serial number itself
  holds no location while in transit, so the within-company and the
  intercompany cases are one state. It is in transit by the goods issue
  that put it there (`inventory.serial.transit_document_id`, review round
  1): a line taking it out of transit names that goods issue
  (`movement_serial.transit_document_id`; the 101's line in transit the
  order's 351, an intercompany receipt the order's 643), refused for any
  other (`serial_from_transit`), so a unit an intercompany order received
  and a later stock transport order put in transit again is taken in by
  that order's receipt alone. No movement but the one taking it out
  of transit moves it: a receipt elsewhere is refused (409
  `inventory.serial_in_transit`, database `serial_held_in_transit`), an
  issue too (the posting answers `inventory.serial_in_transit`; the
  database's `serial_issued_from_stock`).
- **The receipt**: within a company the 101's line in transit takes the
  units out of transit and its line at the receiving location takes them
  in; the receipt receives the whole order, so it names exactly the units
  issued (count equal to the quantity, each issued). Between companies the
  receiving company's purchase order receipt takes them out of transit via
  transit (`OrderItem.FromTransit` for an intercompany order's items); it
  may be partial and names which units. That a receipt names units its
  goods issue put in transit and no receipt took out yet is procurement's
  check, which knows the order (422 `procurement.serial_not_issued` naming
  `items[j].serial_numbers[i]`, its detail the units still in transit;
  inventory's `SerialsInTransit`, read as `IssuedBatches` is); inventory
  refuses taking out of transit a unit not in transit by the goods issue
  the receipt names (409 `inventory.serial_not_in_transit`, database
  `serial_from_transit`).
- **What the receiving company reads**: the supplying company's goods
  issue and serial numbers are not the receiving company's to read
  (`getMaterialDocument`, `listSerialNumbers` by company), yet its receipt
  names the units. The intercompany order's items show them
  (`serial_numbers_in_transit`, derived from `SerialsInTransit` on every
  read of an issued intercompany order, as its supplying plant's names
  are), shrinking as receipts take them in (review round 1). The
  transit refusals' details name no read the receiving caller may not
  make.
- **Reversals**: the 351, the transport 101 and the 643 are not reversed
  yet (409 `inventory.reverse_stock_transport`; S2h/S2i Later), so a
  reversal giving the units back applies to the one that exists: the
  intercompany receipt's 102 issues its units via transit, back in
  transit by the 643 its receipt took them from (the reversal's lines
  name it, as the receipt's did), to be received again
  (`TestIntercompanySerials`). The database holds it (batch 111S
  integration): a 102's line via transit names, for each unit, the goods
  issue the 101 it reverses took that unit out of, else
  `movement_serial_of_movement`.
- **History**: `getSerialNumber`'s history names each line's
  `in_transit` and who posted its document (`posted_by`,
  `posted_by_name`, by the identity context's names, as a count names who
  counted): the transfer reads 351 issued at the supplying store, 351
  received in transit to the receiving store, 101 issued in transit, 101
  received there. `listSerialNumbers` and the serial number show
  `in_transit` and filter by it.
- **Locks**: unchanged: the serial numbers are written and locked after
  the stock and batch rows, in (material, number) order, as every posting
  locks them; the receipt's order row lock comes first, as before.
- **Valuation unchanged**: a serial number carries no value (no amount on
  `inventory.serial` or `inventory.movement_serial`, no valuation per
  serial number anywhere); the 351, 101 and 643 value and post as before.
- **People and agents**: the operations are the existing ones under the
  same permissions, human-only (`x-agent: false`); the agents that list
  them in their never lists (count, demand, close agents) keep them; no
  operation is new, so no list changes.
- `TestTransitSerialRules`, `TestTransitSerialDown` (db),
  `TestStockTransportSerials`, `TestStockTransportBatchAndSerial`,
  `TestIntercompanySerials` (with a receiving-company clerk),
  `TestSerialsOfAnotherTransit`, `TestTransportSerialDatabaseFailures`
  (inventory). Walkthrough step 151 (`step_serial_numbers`,
  `serial_transport`): the gauge PG-1002 goes from Toronto's main store
  to Montreal, a goods issue naming PG-1001 refused, in transit and a
  receipt of it in Toronto refused, a goods receipt naming PG-1001
  refused, received in Montreal; its history with who posted each. At
  batch 112 S's integration the step's count (`serial_count`, S2c6)
  runs first and writes PG-1001 off, so the transfer moves PG-1002, the
  one the count brought back, and its history holds the count's 701.
- **Later**: the reversals of either side of either order (with the
  reversals themselves), a WMS-reported receipt or issue, serial number
  profiles (serial numbers in counts are S2c6, the SAP stock take-over
  S2g4; a unit in transit counted is refused as elsewhere, S2c6).

### S2g (2026-11-21)

- Migration 000435 (03 §3.35, S2g): `materials.material.serial_managed`,
  the stock rows' `serial_managed`, `inventory.serial` and
  `inventory.movement_serial` with their triggers, under schema tests
  (`db/serial_test.go`, the insert-only triggers also as the owner, the
  down's refusal). No permission: serial numbers are moved by the goods
  movements that name them (`inventory.movement.post`) and read with the
  stock (`inventory.stock.read`).
- **A serial number profile is the material's, fixed once created**
  (`serial_managed` on `POST /v1/materials`; SAP keeps the profile per
  plant, MARC's SERNP, from memory), as batch management is (As built
  S2f): one profile, "a serial number for every unit on every goods
  movement" (SAP's serializing procedure MMSL with serial number usage
  obligatory, from memory); other usages and per-plant profiles are
  Later. Only a material kept in stock has one (422
  `materials.serial_managed_not_stocked`). On the create change and in
  `MaterialChanged` (not required, ADR-0041). A material may be both
  batch-managed and serial-managed; each rule applies on its own.
  Decided by default.
- **A serial number is unique per material** (SAP's serial number per
  material, from memory): 1 to 18 capitals, digits, `-` or `_` (SERNR's
  length, from memory). **The first receipt that names one creates it**
  (SAP MIGO's automatic creation, from memory), so there is no serial
  number master endpoint to keep apart from stock; it is never deleted.
  Decided by default.
- **Every goods movement of a serial-managed material names the serial
  number of each unit it moves**: `serial_numbers` on the items of `POST
  /v1/material-documents`, the item's quantity a whole number of base
  units (422 `inventory.serial_quantity`) and its serial numbers as many
  (422 `inventory.serial_required`), each once in the document (422
  `inventory.serial_repeated`), another material's none (422
  `inventory.serial_not_allowed`); a transfer (311, 301) receives the same
  serial numbers, a reversal moves its original's back. The lines, the
  audit and `MaterialDocumentPosted` (not required) name them, sorted by
  number.
- **A serial number is in stock at most once, database-enforced**:
  `inventory.serial` holds where it is now (a plant's storage location, or
  none); only `inventory.movement_serial`, its history, moves it
  (`movement_serial_moves`: a receipt of one in stock is refused,
  `serial_in_stock_once`; an issue of one not at the line's location,
  `serial_issued_from_stock`); at commit a line of a serial-managed stock
  row names one per unit and any other line none (`movement_serials` on
  the line, `movement_serial_counted` on each serial number added to a
  line written before, so one added later to a committed line is refused
  too; each line is counted once at commit, review rounds 1 and 2;
  `TestSerialManyUnits` posts an item of 1000).
  The posting checks both first and answers 409
  `inventory.serial_in_stock` (naming the serial number and where to read
  it) and `inventory.serial_not_in_stock` (naming the location).
- **Locks:** after the locations' and the batches' stock rows, a posting
  writes the serial numbers its receipts name for the first time (`ON
  CONFLICT DO NOTHING`) and then locks every serial number it moves, both
  in (material, number) order, bytewise as PostgreSQL's C collation orders
  them; every write precedes every lock, and `FOR UPDATE` does not wait on
  a row not yet committed, so two postings never wait on each other in a
  cycle (`TestSerialMovementsAtOnce`: receipts at two locations, so under
  no common stock row, of the same serial numbers named in opposite
  order, issued ones and new ones, post one each time; review round 1).
- **The flows that carry no serial numbers yet refuse a serial-managed
  material** where they refuse a batch-managed one: a purchase order's
  stock item (422 `procurement.invalid_stock_item`), an outbound
  delivery's item (422 `shipping.material_not_usable`), a stock transport
  order and a count document (422 `inventory.serial_not_supported`, which
  the goods receipt and goods issue also answer beneath) and the SAP stock
  take-over (561 without serial numbers, `inventory.serial_required`).
  A new quotation or sales order item of a serial-managed material is
  refused as a batch-managed one is (422 `sales.material_not_usable`
  naming `items[i].material_id`, `TestMaterialItemRefusals`), added
  beside S2f's refusal at batch 87's integration (the sales order's code
  was another lane's); the delivery's own refusal stays as a second
  guard. S2g2 lifted both, as S2f2 lifted a batch-managed material's: a
  delivery's goods issue names its units' serial numbers (ADR-0083 As
  built S2f2).
- `GET /v1/serial-numbers` (material, number, plant, storage location,
  in stock) and `/{id}` with its history (each movement's material
  document, movement type, location and whether it received or issued the
  unit), filtered by the company of the serial number's last movement
  and its movements' companies (SAP IQ09 and IQ03, from memory).
- Walkthrough step 151, `step_serial_numbers`.
- **Not built** (Later, plan §S2g): serial numbers in the purchase
  order's goods receipt, the delivery's goods issue, stock transport
  orders, counts and the SAP take-over (built: S2g4); profiles per plant and other
  serial number usages (optional, automatic); equipment master data and
  serial numbers in maintenance and service (phase 6); a serial number's
  history as at a date.

### S2g4: serial numbers taken over from SAP (2026-12-03)

One item of the tracker's "later: serial number variants" (the SAP
stock take-over; product owner's approved list, V413, po:2026-12-02).
S2g3 is taken by another branch, hence S2g4. No migration; additive
contract change only (no new operation). Decided by default, for the
product owner's review:

- **Found first**: S2p's take-over posted a location's stock as one item
  without serial numbers, so `inventory.TakeOver` refused a
  serial-managed material (`inventory.serial_required`), and S2o never
  set `serial_managed`. A 561 is `tracked` (S2g) and writes the units as
  a 501 does (`serialsOf`, `takeSerials`, `writeSerials`), the unit's
  history being its `inventory.movement_serial` rows.
- **The material**: serial-managed when it has a serial number profile
  at its plants of the scope (MARC SERNP not empty). The platform's flag
  is the material's, so a profile at some plants only holds it back, as
  does a profile on a type that keeps no stock, and units in stock of a
  material without a profile.
- **The units**: each unit in stock is equipment of the material (EQUI
  SERNR) with a stock segment saying where it is (EQBS B_WERK, B_LAGER,
  and B_CHARGE for a material in batches too). One item per storage
  location (or, managed in batches too, per batch there, S2f5) names the
  serial numbers of the units there in number order; `TakeOver` passes
  them to the 561 (`TakeOverItem.SerialNumbers`), which writes each unit
  and puts it in stock at the location, its history starting with the
  take-over (the serial numbers written first, out of stock, Locks).
  Valued as S2p and S2f5: no new money rule.
- **Held back, a warning, the rest loading** (the brief's mismatch rule):
  the count of units at a storage location not equal to its unrestricted
  stock (MARD LABST), or of a batch there not equal to the batch's
  (MCHB CLABS); a unit of a batch that holds no stock there; a batch
  named for a material not in batches; a serial number that is not the
  platform's (1 to 18 capitals, digits, - or _). The material's stock is
  then S2p's warning "not taken over". Units in special stock (EQBS
  SOBKZ not empty: consignment and the like) are not the plant's own and
  are left out, a warning, as S2p leaves special stocks out. Equipment,
  a serial number or a stock segment listed twice, a stock segment of
  equipment EQUI lacks, and a unit at a plant where its material has no
  plant data refuse the run (errors), as MARD's rows do.
- **Re-run**: the valuation's reference `MBEW/<BWKEY>/<MATNR>` makes a
  later run take nothing over again and write no unit.
- **Reconciliation** per company code: `Serial numbers` and `Serial
  numbers: serial numbers with differences` (each unit by `serial number
  <BWKEY>/<MATNR>/<SERNR>`, with the storage location it is at), beside
  S2p's and S2f5's controls; a material's text in `Materials` says "with
  serial numbers". `inventory.TakenOver` reads the units in stock at
  each location (`HeldStock.Serials`, from `inventory.serial`).
- **Contract**: report count `serial_numbers` (OpenAPI
  `MigrationLoadedCounts`, AsyncAPI's run summary), extract counts
  `equi`, `eqbs`.
- **Locks** (found in review, two rounds): a goods receipt inserts all
  its new batches in one statement by material and number, then all its
  serial numbers in one statement by material and number (under its
  stock rows), then takes the company's material_document range; the run
  takes the range first (`LockNumbers`, S2p). Inserting the batches and
  serial numbers inside each `TakeOver`, or one take-over after another,
  would let a receipt naming two new numbers the run names too hold one
  and wait for the other while the run does the opposite: a deadlock.
  So the run prepares the take-overs that name batches or serial numbers
  before it takes the ranges, all in one call (`inventory.PrepareTakeOver`,
  from `prepareTracked` in `lockStock`; a material may be kept at plants
  of several companies, so the run's batches and serial numbers are not
  split by company): it
  checks the items as `TakeOver` does, creates every batch in one
  statement (`receiptBatches`) and then writes every serial number, out
  of stock, in one statement (`newSerials`), both by material and number,
  as a receipt does; `TakeOver` then finds them and locks the serial
  numbers as a 501 does, each serial number of the company of its
  take-over's plant. A refused preparation (key `MBEW batches and serial
  numbers`) or take-over is an
  error refusal, so the run's load rolls back and nothing it prepared
  stays.
- **SAP facts and their sources**: EQUI (equipment master data: EQUNR,
  MATNR, SERNR) and EQBS (serial number stock segment: B_WERK, B_LAGER,
  B_CHARGE, SOBKZ) per leanx.eu's table reference (third-party); MARC
  SERNP, the serial number profile at the plant (leanx.eu, table MARC,
  third-party; SAP Help R/3 4.6C, "Serial Number Profile": the profile is
  assigned per material and plant); stock information kept per serial
  number (plant, storage location, batch, stock type, special stock) and
  the stock check (SAP Help R/3 4.6C, "Serial Numbers in Inventory
  Management"). Which profile procedure (MMSL, goods receipt and issue)
  makes serial numbers required, and whether T377 or T377P holds it,
  differ between sources; the take-over does not read it. **From
  memory or community sources only**: that every unit in unrestricted
  stock has an EQBS row (it depends on the profile's stock check), and
  that SOBKZ empty means the plant's own stock.
- **Mock and walkthrough**: company 3000's digital multimeter (HAWA, EA,
  profile 0001), units MM1001 to MM1003 at 3100/0002 worth 360.00 at a
  moving 120.00, and its laser distance meter, five in stock with four
  serial numbers, held back; step 3, `migrated_serials`, the held-back
  counts in `migrated_materials` and `migrated_stock`, and the delta run.
- **Not built**: serial numbers over OData, units in other stock types
  or special stocks, serial number profiles per plant, equipment data
  beyond the serial number, and a unit moved by a later run.

### S2f1 and S2g1: batches and serial numbers in the purchase order's goods receipt (2026-11-24)

- Migrations 000473 and 000474 (03 §3.9): `procurement.goods_movement_item`'s
  `batch_id`, `batch_number` and `serial_numbers`, what the item's material
  document line moved (a reversal's item its original's), under schema
  tests (`db/goods_receipt_tracking_test.go`: a batch by id and number
  together, one to 1000 serial numbers, the down's refusal). The batch is
  inventory's, by id and number: no foreign key leaves a schema (02 §2.1).
- **A purchase order's stock item may be of a batch-managed or a
  serial-managed material** (S2f and S2g refused one at ordering); an
  intercompany stock transport order's still refuses it (422
  `procurement.invalid_stock_item`), as its goods issue (643) carries
  neither yet.
- **A batch-managed stock item's goods receipt names its batch by number**
  (`batch` on the items of `POST /v1/goods-receipts`; 422
  `inventory.batch_required`; another item's, 422
  `inventory.batch_not_allowed`, and on an item that is no stock item, 422
  `procurement.not_stock_item`). **A new number creates the batch at the
  receipt** (SAP MIGO creating a batch, from memory) with the manufacture
  date the item gives (422 `inventory.batch_manufacture_date_required`
  without one: the batch's date is the supplier's, never defaulted to the
  receipt's) and its optional expiry date (422 `inventory.batch_dates`
  before it), audited as `createBatch` is (`inventory.batch.create`), with
  no permission of its own: the receipt's (`procurement.receipt.post`)
  creates it, as a 501 creates a serial number. **Dates given for an
  existing batch are its own** (422 `inventory.batch_dates_differ`): a
  batch's dates do not change (Later, plan §S2f), so a receipt never
  changes them quietly; giving none names it by number alone. Decided by
  default.
- **A serial-managed stock item's goods receipt names the serial number of
  each unit** (`serial_numbers`), checked and created as a 501's are (As
  built S2g: 422 `inventory.serial_required`, `inventory.serial_quantity`,
  `inventory.serial_repeated`, `inventory.serial_not_allowed`; 409
  `inventory.serial_in_stock`).
- Movement types 101 and 102 carry batches and serial numbers (`tracked`);
  a stock transport order's receipt, its own kind, still does not. The
  goods receipt's items, `GoodsReceived` and `GoodsReceiptReversed` (not
  required) name the batch by id and number and the serial numbers, sorted;
  the material document's lines and `MaterialDocumentPosted` do as before.
  **The reversal (102) takes the batch's stock and the serial numbers back**
  through its original's lines (409 `inventory.insufficient_stock` naming
  the batch once it is issued, `inventory.serial_not_in_stock` once a unit
  is). A refusal of inventory's names the goods receipt's own item
  (`items[i]`), not the material document's, and `inventory.serial_repeated`'s
  detail names no item number (review round 1).
- **Locks:** a receipt reads the batches it names, then creates the new ones
  in one statement in (material, number) order, bytewise, `ON CONFLICT DO
  NOTHING`, so receipts creating the same batches named either way round
  never wait on each other in a cycle; a batch another receipt creates
  meanwhile is read once that one commits and its dates checked as an
  existing batch's (`TestReceiptBatchesAtOnce`); the re-read sees it because
  a goods receipt runs at READ COMMITTED (it is no snapshot read). A batch row is never
  updated or locked otherwise; the valuations, stock, batch stock and
  serial numbers are locked after it as every posting locks them.
- Walkthrough step 130, `step_stock_receipt`, extended.
- **Not built** (Later, plan §S2f, §S2g): a WMS-reported goods receipt
  naming a batch or serial numbers (it is refused with
  `inventory.batch_required` or `inventory.serial_required` and recorded
  so); batches and serial numbers in the delivery's goods issue, stock
  transport orders, counts and the SAP take-over; the other variants the
  two leaves name.

### S2j (2026-11-20)

- Migration 000430: `sales.sales_order.plant_id`,
  `sales.sales_order_item.confirmed_quantity` with their rules and
  `sales.delivery_assignment.plant_id` (the existing assignments take
  their delivery's) (03
  §3.16; schema tests in `db/sales_availability_test.go`, the trigger
  also as the owner).
- **The plant is the order's, optional** (decided by default): a sales
  order names the plant it delivers from (`plant_id` of
  `createSalesOrder`, an active plant of its company, 422
  `sales.plant_invalid`), with or without a quotation, kept as entered.
  SAP determines a delivering plant per item (VBAP-WERKS, from the
  customer-material info, the customer or the material, from memory);
  one plant per order is enough for the pilot's one plant per stock site,
  and per-item plants and their determination are Later. An order
  without a plant is not checked and is delivered as before, so
  existing orders, quotations and order capture are unchanged. What its
  outbound deliveries hold at a plant counts in that plant's
  availability (review round 1): each delivery assignment names the
  plant its delivery ships from (`ShipInput.PlantID`,
  `GoodsIssue.PlantID`, required; the column stays nullable until a
  contract step), and the check counts the held quantities of orders
  without a plant there, read from the items something is in delivery of
  (`sales_order_item_in_delivery_held`). Their confirmed but undelivered
  quantities are not counted, having no plant (for the product owner:
  whether a plant should be required for orders of stock materials;
  answered 2026-11-21, "S2j: the plant required" below).
- **What is available** at confirmation (`confirmSalesOrder`), for each
  item of a material kept in stock: the plant's stock at its storage
  locations in the base unit (`inventory.Endpoints.PlantStock`, a read
  published for this; stock in transit is not counted) less what the
  plant's other confirmed orders confirmed and have not delivered
  (`confirmed_quantity − delivered_quantity` of their standing items, at
  the material's factor now) and what deliveries from the plant hold of
  orders without a plant, read in one statement. What an order with a
  plant has in delivery is inside its confirmed quantity. Cancelled orders
  and removed items promise nothing. The items are confirmed in item
  order, each as far as is left, rounded down to six decimals in the
  item's unit: in full, in part or not at all; a shortage refuses
  nothing (SAP's one-time delivery confirms what is there, from memory).
  The check is of stock on hand, so it confirms the same for the
  requested delivery date as for today; nothing stores a confirmed date
  (checking rules with replenishment lead time are Later). An order
  blocked for credit keeps its confirmation, which counts.
- **Two orders racing for the last quantity confirm it once**: the check
  takes a transaction advisory lock per material and plant
  (`sales.availability:<tenant>:<plant>:<material>`, through
  `database.LockTenant`, the platform's helper since batch 86's
  integration), in the materials'
  uuid order, after the order's row lock and the credit check's customer
  lock, which every caller takes in that order; a goods issue takes none
  of them, so no cycle (`TestChangeAndConfirmationRace` proves a change
  takes the same lock). It reads the demand before the stock: a goods
  issue committed between the two reads counts out of the stock but
  still in the demand, so it promises less, never more
  (`TestTwoOrdersRaceForTheLastQuantity`, through
  `apitest.Serialized`). The reasoning holds while delivered quantities
  only rise: a goods issue reversal (602, Later) that lowers one must
  take the check's lock or count its stock first.
- **Deliveries take at most what is confirmed** (`OrderItem.open`): an
  item with a confirmed quantity has that, not its ordered quantity,
  open for delivery, less what is delivered and in delivery (422
  `sales.exceeds_open_quantity` names what is confirmed); the database
  keeps delivered and in delivery within it. A delivery of an order with
  a plant ships from that plant (422 `shipping.plant_mismatch`), so its
  goods issue takes the stock the check counted.
- **A change of a confirmed order checks again** the items it adds and
  those whose quantity it changes, in the same way: an item keeps what it
  had confirmed, up to its new quantity, and has more confirmed as far as
  the plant has it available, so a lowered quantity frees stock and a
  raised one is confirmed as stock arrives (decided by default; SAP
  rechecks a changed item, from memory). Re-confirming items no change
  touched is back-order processing, Later: until then an item confirmed
  short is confirmed again only by a change of its quantity (a change to
  the same quantity is `sales.nothing_changed`), for the product owner.
  A change that touches no stock item's quantity takes no lock and reads
  nothing. Confirmed quantities are rounded down to six decimals in the
  item's unit (`money.FloorQuantity`), so a part of a pack can be
  confirmed.
- **Not valued, nothing more promised**: a promise whose unit the
  material no longer has (a unit removed since) cannot be put in the
  base unit; the material then has nothing more available at the plant,
  and an item in such a unit keeps what it had (`unvalued` in its audit
  detail).
- Audited in the confirmation's and the change's records (`availability`:
  the plant and each item checked, with its material, quantity, unit and
  confirmed quantity before and after); no new event or permission:
  confirming stays `sales.order.confirm`, human-only.
- Walkthrough step 150, `step_available_to_promise`.
- **Not built** (Later, plan §S2j): checking rules with replenishment
  lead time (first slice S2j2, below) and planned receipts, back-order processing, product
  allocation, global ATP across plants, per-item plants.
- **Contract step** (lane salesfix, batch 92; leaf src review:batch86):
  migrations 000458 and 000459 make `sales.delivery_assignment.plant_id`
  NOT NULL, as 06 §6.4 adds a NOT NULL column: every server writes it
  since S2j (sales' `assign` refuses a delivery without a plant), so 000458
  gives an assignment that lacks it (one a server of the release before
  S2j wrote during the rolling upgrade) its delivery's plant, as 000430's
  backfill did, and adds `delivery_assignment_plant_required` NOT VALID;
  000459 validates it, sets the column NOT NULL (the validated check
  spares the scan) and drops the check. Decided by default: a backfill
  rather than a guard that stops the migration, since the delivery always
  names the plant and stopping the release would need a person to run the
  same update. `TestDeliveryAssignmentPlantRequired`,
  `TestDeliveryAssignmentRules` (an assignment without a plant) (db).
  `delivery_assignment_by_plant` keeps its `plant_id IS NOT NULL`
  predicate, which every row now meets.

### S2j: the plant required, and the emirate from it (2026-11-21)

The product owner's answer of 2026-11-21 to S2j's question above
(src `po:2026-11-21`): an order of stock materials names its plant.
- **The only plant by default**: an order created without `plant_id`
  delivers from its company's only active plant when the company has
  exactly one (`tenancy.Directory.OnlyPlant`; `plant_defaulted` in its
  audit record), whatever its items, so an item a change adds later has
  its plant too; with none or several it has none. Decided by default:
  the default does not wait for a stock item, since the plant of a
  one-plant company is not in doubt and an order of services alone is
  checked for nothing; an order from a quotation takes it as one entered
  directly does.
- **Confirming needs it**: `confirmSalesOrder` refuses an order without a
  plant that has a standing item of a material kept in stock (422
  `sales.plant_required` naming `plant_id`, the item and its material in
  the message), before the credit check and without a lock: its
  availability could not be checked. Service and non-stock items need
  none. Decided by default: the plant stays as entered (the column has no
  update grant, 000430), so such a draft is cancelled and created again
  with its plant; a plant set on a draft by a change is Later, with
  per-item plants and their determination from customer and material
  data (SAP's VBAP-WERKS, from memory; product owner: Later). A
  confirmed order without a plant (of services alone, or one confirmed
  before this step) takes no stock item unchecked: `changeSalesOrder`
  refuses one that adds a stock item or changes a stock item's quantity
  (422 `sales.plant_required`, review round 1).
- **A plant's region** (migration 000431, `tenancy.org_unit.region`;
  `org_unit_region`, `TestOrgUnitRegion`): the country subdivision of the
  plant's address (ISO 3166-2, a UAE plant's emirate), on
  `createOrgUnit`/`updateOrgUnit` for a plant only and of its company's
  country (422 `tenancy.invalid_region`), as SAP keeps a plant's region
  on its address (from memory). Nothing else had one: a plant had no
  address. A UAE sales item of a material kept in stock defaults its
  emirate to its order's plant's (ADR-0063 As built, the emirate's
  default); a change of the region changes no item entered before it.
- Walkthrough: step 148 (`step_einvoice_billing`) creates the UAE
  company's one plant, Sharjah's, and its stock item defaults its emirate
  there; step 150 (`step_available_to_promise`) has an order of the hinge
  without a plant refused on confirm in the Canadian company, which has
  two, and a UAE order without one delivering from its only plant.

### S2j2: checking with the replenishment lead time (2026-11-25)

The first item of the tracker's "later: ATP variants" (plan-supply-chain
§S2j2; migrations 000492, 000493). Decided by default, for the product
owner's review (SAP's check with the replenishment lead time, from
memory, for the SAP specialist):

- **The lead time** is the material's at the plant, on its planning data
  (`replenishment_lead_time_days` of `createMaterialPlan` and
  `updateMaterialPlan`, 1 to 999 calendar days, optional; why there:
  ADR-0084 As built, replenishment lead time). None, the default: the
  check counts the stock alone, as S2j. Calendar days, as the company's
  dates are; working-day calendars are Later.
- **When it counts**: for an order asked for on or after the company's
  date today (`config.DocumentDay`, the confirmation's or the change's
  day) plus the lead time. An order asked for sooner, or for no date
  (read as today, as SAP defaults the requested date, from memory), is
  checked against the stock alone: the plant could not replenish in time.
- **What it confirms**: such an item in full, the stock first, as far as
  S2j's check reaches, and the rest on the lead time (the alternative,
  an order beyond the lead time taking no stock so that nearer orders
  keep it, was not taken: the stock is then left idle while more is
  ordered, and SAP's cumulative ATP gives the stock to the first check,
  from memory). The item names that rest (`lead_time_quantity`, in its
  unit) and the day the lead time ends (`lead_time_date`). All it
  confirms counts as promised for later checks, so the stock is never
  promised twice: a later order asked for sooner gets what is left.
- **Checked again** (a change that adds an item or changes its quantity,
  S2j): an order asked for in time, as changed, has the item confirmed in
  full again, the rest on the lead time from the change's day; one asked
  for sooner keeps what it had confirmed (a promise is never taken back)
  with as much of it on the lead time as rested on it before, less the
  stock that arrived since, until the day it did; a check of stock alone
  never moves a promise onto the lead time (since S2j5 a change of
  quantity keeps the promise and checks only the rest, below). A change of the requested
  date alone checks nothing again (S2j); a recheck on it is Later (built
  as S2j4, below), with confirmation on a later date than asked for
  (schedule lines at the lead time's end, S2j3) and planned receipts in
  the check.
- **Locks**: unchanged. The materials' locks (`database.LockTenant`
  `sales.availability`) are taken before the demand and stock are read
  (the lead times are read before them since S2j4: its Locks, below);
  the goods issue reversal takes the same lock (S2b3). The planning data
  is read without a lock (ADR-0084 As built).
- **What a delivery takes**: at most what is confirmed (S2j); its goods
  issue still needs the stock (inventory refuses a shortage), so a part on
  the lead time is shipped once the stock has arrived.
- Audited in the confirmation's and the change's `availability` detail:
  each item of a material with a lead time names `lead_time_days`,
  `lead_time` (what rests on it now and until when) and
  `lead_time_before`. No event, permission or never-list change: no new
  operation.
- `TestConfirmOnTheLeadTime`, `TestJudged` (sales),
  `TestConfirmationOnTheLeadTime`, `TestLeadTimeOnAChange`,
  `TestLeadTimeDatabaseFailures` (shipping, on an injected clock),
  `TestLeadTimeRules` (db). Walkthrough step 150
  (`step_available_to_promise`, `lead_time_check`): a door latch with 20
  in stock and 10 days' lead time; an order of 50 asked for in two weeks
  is confirmed 50, 30 on the lead time; one of 5 asked for in three days
  is confirmed none.

### S2j3: confirmation on a later date than asked for (2026-11-28)

The second item of the tracker's "later: ATP variants" (plan-supply-chain
§S2j3; migration 000516). Decided by default, for the product owner's
review (SAP's schedule lines VBEP, their material availability date, the
delivery due list's selection by it and MD04's sales requirements by
schedule line, all from memory, for the SAP specialist):

- **Found first**: S2j2 confirms an order asked for on or after the
  company's date today plus the material's lead time in full, the rest on
  the lead time (`lead_time_quantity`, `lead_time_date`, the day on or
  before the requested date); one asked for sooner gets the stock alone,
  the rest unconfirmed; nothing confirms on a later date, no read shows
  lines by day, deliveries take all that is confirmed at once and the
  planning run's demand (`PlantRequirementsDue`) dates every item by its
  requested date.
- **Off by default, per company**: the configuration's
  `companies[].availability.later_confirmation` (tier 2, operational:
  it posts nothing and decides what new confirmations promise and when,
  as the ABC shares decide what an analysis proposes). Off, every answer
  is S2j2's.
- **What it confirms**: on, an item of a material with a lead time at the
  order's plant whose order asks for delivery before the lead time ends
  is confirmed in full, as S2j2 confirms one asked for in time: what the
  stock covers on the requested date and the rest on the day the lead
  time ends (the earliest later date the existing rule gives; planned
  receipts in the check, which could give an earlier one, are Later).
  The rest is the item's part on the lead time, marked
  `lead_time_later`; it counts as promised for later checks, as S2j2's
  part does. An order asked for no date, a material without a lead time
  and an item in a unit the material lacks keep S2j2's answer: the stock
  alone (decided: no date is read as today, which a later line would
  need to state, and S2j2 left such orders to the stock).
- **Schedule lines** (`SalesOrderItem.schedule_lines`): read from the
  stored columns, not kept as rows (decided: the rule computes at most
  two lines, both already stored, so a table would repeat them and have
  to be kept consistent with them; planned receipts, which could give
  more lines, bring the table with them). Line 1 is what is confirmed
  less a later part, on the requested date; line 2 the later part on its
  day; a line of nothing is left out, so an item confirmed nothing has
  none, and the lines add up to `confirmed_quantity`. A later part whose
  day the requested date has since reached (a change of the date alone
  checks nothing again, S2j; since S2j4 it checks the item again while
  its material has a lead time at the plant) is on the requested date's
  line; so is an
  S2j2 part on the lead time that is not later, even where such a change
  asked for a date before its `lead_time_date`: deliveries take it at
  once, as S2j2's do (review round 1).
- **Deliveries take a later line from its day**: an outbound delivery is
  made on the company's date today (`Ship` reads it only for an order
  with a later part); before the later day what is open of the item is
  the first line's (422 `sales.exceeds_open_quantity` names the part and
  its day; without items, 422 `sales.nothing_to_deliver` when nothing
  else is open); from that day, all. Stock that arrives sooner does not
  bring the line forward: that is a recheck, Later. A delivery confirmed
  by hand is of items no check confirmed, so it is unchanged.
- **The planning run's demand** (`PlantRequirementsDue`, decided: by the
  confirmed date): an item with a later part is due in its two lines, the
  later part on its day and the rest on the requested date, what is
  delivered taken from the earlier line first; every other item as
  before, by its requested date, unconfirmed quantities included. The
  run then proposes the same quantity as before; a period lot sizes the
  later line into its day's period, and the run's dated receipts (batch
  101S, in flight) count a receipt due by that day as covering it, so the
  run does not ask for the part sooner than the plant promised it (the
  alternative, the requested date, would have the run chase a date the
  lead time cannot reach). internal/mrp is unchanged.
- **Checked again** (a change that adds an item or changes its
  quantity): an order still asked for before the lead time ends has the
  item confirmed in full again, the later part from the change's day, as
  S2j2 dates its full confirmation on a change (since S2j5 the promise
  keeps its lines and only the rest is checked, below). With the setting turned
  off since, the check of stock alone keeps what rested on the lead time
  as S2j2 does, still later; a part confirmed later stays so until the
  item is checked again (the flag is the check's, not the setting's).
- **Locks, events, permissions**: unchanged (S2j, S2j2). Audited in the
  confirmation's and change's `availability` detail: the item's
  `lead_time` names `later: true`. No new operation, so no never list
  changes; confirming stays human-only.
- **Rollout**: 000516 adds `sales.sales_order_item.lead_time_later`
  (false on every row) with `sales_order_item_lead_time_later` (only
  beside a part on the lead time); a company that turns the setting on
  during the rollout may meet one refusal of a previous server, which
  clears the part of an item confirmed later without the flag (a 500).
  The down refuses while any item is confirmed later.
- `TestConfirmOnTheLeadTime`, `TestScheduleLines` (sales),
  `TestConfirmationOnALaterDate`, `TestLaterLineDelivered`,
  `TestLaterLineOnAChange`, `TestLaterConfirmationOff`,
  `TestLaterConfirmationDatabaseFailures` (shipping, on injected clocks),
  `TestLeadTimeRules`, `TestLeadTimeDownsRefused`, `TestDownsRevert` (db).
  Walkthrough step 150 (`step_available_to_promise`, `lead_time_check`):
  Maple confirms later; an order of 12 latches asked for in three days,
  with 8 in stock, is confirmed in two lines, 8 then and 4 on the lead
  time's end, and its delivery takes the 8.
- **With the batch's other slices** (batch 102S integration): the
  stock the check confirms on the requested date is unrestricted stock
  (S1c3; `TestLaterConfirmationOfUnrestrictedStock`). The planning run's
  demand dated by schedule line meets batch 101S's receipts dated by
  their delivery dates: a purchase order due before the later line's day
  covers it, one due after it leaves it short and is reported late
  (`TestPlanningRunLaterLine`). A delivery of the first line is
  goods-issued and confirmed as received (S2a2) and the later line is
  delivered on its day (`TestProofOfFirstScheduleLine`).
- **Later**: planned receipts in the check (earlier later lines, more
  than two), a recheck when only the requested date changes or stock
  arrives sooner (back-order processing), an order without a requested
  date confirmed later, delivery creation by a due list of schedule
  lines, the lines on the order's output and events.

### S2j4: a recheck on a changed requested date (2026-11-29)

The third item of the tracker's "later: ATP variants" (plan-supply-chain
§S2j4; no migration, no new contract field). Decided by default, for
the product owner's review (SAP's new availability check when VA02
changes the requested delivery date, from memory, for the SAP
specialist):

- **Found first**: an availability check runs at `confirmSalesOrder`
  (every standing item of a material kept in stock) and at
  `changeSalesOrder` for the items a change adds or changes the quantity
  of (S2j); nothing else checks again (a price, a removal, the payment
  term, a credit release, a goods movement). A change of the requested
  delivery date alone checked nothing: an item kept its confirmation and
  its part on the lead time, a later line whose day the new date reached
  was read onto the requested date's line (S2j3), and an item confirmed
  the stock alone stayed short though the new date reached the lead time.
- **What a date change checks again**: a change of a confirmed order
  with a plant that changes the requested delivery date (to another day;
  the same day is `sales.nothing_changed`) checks again, in its
  transaction and by the existing rules (S2j, S2j2, S2j3) for the new
  date, the standing items of a material with a replenishment lead time
  at the plant, besides the items it adds or changes the quantity of
  (`rechecked`). Decided: those items only, since they are the only ones
  whose confirmation the rules make depend on the date; an item of a
  material without a lead time is confirmed from the stock alone on any
  date, so checking it again would only confirm stock that arrived since,
  which is back-order processing (Later), and it keeps what it has. A
  cleared date checks nothing again: an order asked for no date is
  checked against the stock alone (S2j2), so its items keep what they
  have. The confirmation, the part on the lead time and the schedule
  lines are replaced as a change of quantity replaces them.
- **What is delivered keeps its confirmation** (decided by the change of
  quantity's rule, S2j): an item checked again keeps at least what it
  had confirmed, so what is delivered or in an outbound delivery stays
  confirmed; the stock the check counts adds to what is delivered, and
  the part on the lead time is at most the open rest. Only the open part
  is checked again: an item with its first line delivered, its date moved
  past the lead time, is confirmed in one line on the new date, and moved
  sooner, where the company confirms later, in two again.
- **A promise is never moved later by a date change** (review round 1):
  the lead time is counted from the change's day, as every check counts
  it, so days after the confirmation it may end after the day the item's
  part on the lead time rests on. An item checked again for its date
  alone keeps that part on its day where that day is sooner and what
  would rest on the lead time is no more than the part
  (`leadTime.held`): the date is judged reached, or later, against that
  day, so an item moved to a date after it is confirmed in one line on
  the new date rather than moved to a later line. A part that would grow
  (stock left the plant since) is judged from the change's day, as any
  check judges it. A change of quantity keeps S2j3's rule (the rest on
  the lead time's end from the change's day; since S2j5 it keeps the
  promise and checks only the rest, below).
- **A date moved sooner** keeps what the item was promised, with as much
  of it on the lead time as rested on it (S2j2's rule of a promise never
  taken back): where the company does not confirm later, that part is on
  the requested date's line though the lead time ends after it, as a
  change of quantity leaves it today (where it confirms later, the part
  is on a later line, `TestRecheckOfALaterLine`). Taking such a promise
  back where the company does not confirm later would be a new
  allocation rule: for the product owner, Later.
- **Refusals**: unchanged. A date before the order's date stays refused
  (422 `sales.invalid_requested_delivery_date`, nothing checked, the
  version unchanged), a cancelled order 409 `sales.invalid_status`; a
  shortage refuses nothing.
- **Locks**: as a change of quantity takes them: the order's row lock
  (`changeableOrder`), then the materials' advisory locks at the plant
  (`database.LockTenant` `sales.availability`) in uuid order; no credit
  lock, since a date changes no value. The lead times are now read before
  the materials' locks (the planning data is read without a lock either
  way, ADR-0084 As built), so a change of the date of an order with no
  item of a material with a lead time takes no lock and reads no demand
  or stock (`plan.narrowed`). `TestDateChangeAndConfirmationRace`.
- **Audit, event, permission**: the change's audit record names each item
  checked in its `availability` detail, as a change of quantity's does;
  SalesOrderChanged is published as for every change (payload
  unchanged); If-Match as every change. No new operation or field:
  `changeSalesOrder`'s description says what a date change checks. It
  stays human-only (`x-agent: false`), and the demand forecast agent's
  never list names `changeSalesOrder` (`TestNever`, internal/demandagent).
- `TestRecheckOnADateChange`, `TestRecheckOfALaterLine`,
  `TestRecheckOnALaterDay`, `TestHeld`, `TestDateChangeAndConfirmationRace`,
  `TestRecheckOnADateChangeDatabaseFailures` (shipping, on the injected
  clock); `TestLaterLineOnAChange` now reads its date change as a recheck.
  Walkthrough step 150 (`step_available_to_promise`, `date_recheck`):
  Northwind's two latch orders asked for in three days are moved to two
  weeks: the order of 12, 8 of them in delivery, is confirmed in one
  line of 12 on the new date, and the order of 5, confirmed none, in
  full, all 5 on the lead time.
- **Integration (batch 105S)**: a material status refusing sales at the
  plant (S1a5) refuses new items alone, so an item confirmed before the
  status is checked again on a date change and confirmed by the rules
  above, as a change of its quantity is (`TestDateRecheckOfABlockedMaterial`,
  shipping). The stock the check counts is every batch's, an expired
  one's too (S2f3 refuses its goods issue, not its promise): an order can
  be confirmed from stock the delivery's goods issue then may not take
  where the company checks batch expiry (`TestPromiseOnExpiredStock`);
  leaving expired batches out of the check is Later, with the ATP
  variants.
- **Later**: a recheck when stock arrives sooner (back-order
  processing), planned receipts in the check, a promise taken back when
  the date moves sooner where the company does not confirm later,
  expired batches left out of the stock the check counts.

### S2j5: a quantity change keeps the promise (2026-11-30)

The fourth item of the tracker's "later: ATP variants" (plan-supply-chain
§S2j5; no migration, no new contract field). The rule is the product
owner's (PO 2026-11-30, question 13: when an item's quantity is raised,
the quantity already promised keeps its promised date and only the
added quantity is checked, with a schedule line of its own); the rest
is decided by default, for the product owner's review (SAP's new
availability check on a changed quantity in VA02 and its "fixed date and
quantity" confirmation, from memory, for the SAP specialist):

- **Found first**: a change that adds an item or changes its quantity
  checked the item again in full from the change's day (S2j): it kept at
  least what it had confirmed, but where the lead time decided (S2j2,
  S2j3) everything the stock no longer reached went onto the lead time's
  end from the change's day. So a later line confirmed for 11 January,
  the item raised on the 9th, moved to the 19th with the added quantity;
  and where stock had left the plant since (a goods issue, a move into
  quality inspection), quantity promised on the requested date moved onto
  the later line. A cut kept what it had up to the new quantity but
  checked the item again in full, so a later line could move the same
  way, or come forward as stock arrived. S2j4's change of the date alone
  never moves a promise later (`leadTime.held`); a change of quantity kept
  S2j3's rule.
- **A raise keeps the promise** (`keptPromise`): the item keeps what it
  confirmed and its part on the lead time with its day, so each schedule
  line stays as it was. Only the rest is checked (`rest`): the quantity
  added and, decided, what the item's last check left unconfirmed, which
  a change of its quantity checked before too (a first confirmation is
  the same rule with nothing kept). The kept promise takes the stock
  first, all of it, its part on the lead time too (decided: the rest gets
  only stock beyond what was promised, so a raise never takes stock a
  promise counts on); the rest is confirmed from what is left and, where
  the lead time decides, in full on it from the change's day, by S2j2's
  and S2j3's rules unchanged.
- **One part on the lead time** (`joined`): the rest on the lead time
  joins the item's part on it where the item has none, where both are in
  time (on the requested date's line; the part's day becomes the later of
  the two), or where both are later on the same day (one later line).
  Otherwise, decided, it is left unconfirmed, as a shortage is: an item
  later on 11 January raised on the 9th, whose rest the lead time would
  confirm for the 19th, keeps its two lines and the added quantity stays
  open. The item stores one part on the lead time
  (`sales_order_item_lead_time`) and the contract shows at most two lines
  (`schedule_lines` `maxItems: 2`, `line_no` at most 2), so a third line
  is a migration and a contract change beyond an additive one (Later);
  folding the earlier part into the first line instead would misstate
  `lead_time_quantity`.
- **A cut takes the latest line first** (best practice, the earliest
  promises kept): what a lower quantity takes off comes off the part on
  the lead time first, the later line when it is later, then the
  requested date's line. The quantity is never below what is delivered
  and in delivery (422 `sales.quantity_below_delivered`, unchanged), and
  what is delivered is taken from the earliest line (S2j3), so it stays
  confirmed. A part in time (not later) still rests on the lead time only
  as far as the stock does not reach what is kept (S2j2's "less the stock
  that arrived since": its line does not move); a later line is not
  brought forward as stock arrives, which is a recheck (Later).
  `TestLaterConfirmationOfUnrestrictedStock` (batch 102S) now reads its
  cut that way: 4 boxes on the requested date and 6 later, not 10 at
  once.
- **Quantity and date in one request** (decided by S2j4's rule, a
  promise never moved later): an item whose quantity changes keeps its
  promise as above, its first line on the new requested date and a later
  line on its day (on the requested date's line once the date reaches
  it), and its rest is checked for the new date. A later part whose day
  the requested date has reached is read as the schedule lines read it
  (`OrderItem.later`): not later, so the stock takes its place as for a
  part in time, a rest in time joins it, and it is written back without
  `lead_time_later` (review round 1: on the 9th, an order moved to the
  20th and raised by one box is confirmed in full, 3 on the lead time
  until the 19th, `TestRaiseAndRedate`). A change of the date alone
  keeps S2j4's rule (`redated`).
- **Unchanged**: the check itself (what counts as stock, the lead time,
  later confirmation, the materials' locks and their order, item order),
  the demand it counts, the refusals, the audit record (`availability`
  detail: `confirmed_before`, `lead_time_before` and what each item
  confirms after), SalesOrderChanged, If-Match and the permission. No
  contract field: the item's `schedule_lines` show the added quantity's
  line, and the change (`listSalesOrderChanges`) and its audit record the
  quantities before and after. `changeSalesOrder` stays human-only
  (`x-agent: false`) and on the demand forecast agent's never list
  (`TestNever`, internal/demandagent); no agent changes orders, so no
  agent path takes another rule. Deliveries and billing read the lines
  as before: `TestRaiseKeepsThePromise` delivers the first line after a
  raise, refuses the later line before its day and counts the planning
  run's demand by line.
- `TestQuantityChangeKeepsThePromise`, `TestKeptPromiseInAUnitTheMaterialLacks`,
  `TestConfirmOnTheLeadTime` (two cases now S2j5's), `TestConfirm`
  (sales); `TestRaiseKeepsThePromise`, `TestRaiseOnALaterDay`,
  `TestRaiseAndRedate`, `TestLaterLineOnAChange`, `TestLeadTimeOnAChange`,
  `TestLaterConfirmationOfUnrestrictedStock` (shipping, on the injected
  clocks). Walkthrough step 150 (`step_available_to_promise`,
  `quantity_kept`): an order of 6 latches confirmed from the stock for
  three days ahead, 2 latches moved into quality inspection, raised to 8:
  6 on the day asked for and 2 on the lead time's end; cut to 7: 1 later.
- **Later**: a third schedule line (more than one part on the lead time
  per item: an added quantity confirmed later on another day than the
  item's later line, or later beside a part in time), a later line
  brought forward as stock arrives (back-order processing), planned
  receipts in the check.

### Planning (2026-11-21)

Material requirements planning (S2k onward) is the leaf context `mrp`,
decided by ADR-0084; it reads inventory's `PlantStock` and a new
`PlantPrices` and adds no direction to this ADR's §3.

### S2e (2026-11-21)

The count planning agent (ADR-0072 As built S2e, `internal/countagent`)
proposes the materials of a plant to count this period, for an inventory
controller to decide; it reads stock, materials, material documents and
count documents through this ADR's published reads only, adds no
direction to §3 and never creates a count document (x-agent: false).
The rule of a count due, decided by default from SAP's cycle counting
(the ABC analysis MIBC and the cycle counting indicator's intervals,
OMCO, from memory) and computed by the agent's run, not by the model:

- **The year** is the 365 days to the run's day, the company's date.
- **ABC class** by consumption value at the plant over the year (SAP's
  ABC indicator is a plant's, MARC-ABCIN): a material's consumption is
  the value of its issues to a cost center (201), scrappings (551) and
  deliveries' goods issues (601), less their reversals (202, 552, 602),
  as their lines' amounts give it, in the company's currency (an amount
  in another is refused, never added). Transfers, receipts and count
  differences are no consumption. In the order of consumption value,
  the greatest first, a material is A while the materials before it make
  up less than 80 percent of the plant's total, B while less than 95, C
  otherwise; one with no consumption is C. (Since S2e2 the percentages
  are the company's ABC shares, by default these.)
- **Intervals**: A every 90 days, B every 180, C every 365 (four, two and
  one counts a year). A material is due at a storage location when it
  was never counted there (a rejected or withdrawn count is none) or its
  last posted count there is the interval or more before the day.
- **Candidates** are the materials in stock at a storage location of the
  plant (`listStock`) that a count document takes: `active` or `blocked`,
  neither batch- nor serial-managed (which counts refuse, As built S2f,
  S2g), and not held by an open count there (`counting`, `counted`,
  `pending_approval`, or a status this version does not know).
- **Movements** are the lines of the year's material documents (by
  posting date) moving the material at that storage location; lines in
  transit are not counted;
  they rank a class's materials, the most first, then the last count,
  never first, then the oldest.

**Later** (the plan's): materials with no stock counted, counts on a
calendar, counting by risk learned from differences. The tenant's own
shares of the ABC analysis are S2e2's; cycle counting indicators on the
plant data are S2c2's, which the agent reads.

### S2c2 (2026-11-24)

Cycle counting indicators, the first item of the tracker's "later: count
variants" leaf (plan-supply-chain.md §S2c2), decided by default from
SAP's cycle counting (T159C, MARC-ABCIN and MICN, all from memory, for
the specialist):

- **Indicators are a plant's** (`inventory.cycle_count_indicator`, as
  SAP's T159C is keyed by plant): a code of one to four capitals or
  digits (A, B, C, D or the tenant's own; SAP's is one character) once at
  the plant, and an interval of 1 to 366 days: a material that carries
  one is counted at least once a year, the safer bound for an annual
  inventory by cycle counting. None is created for a plant by itself;
  the controller creates the plant's (SAP delivers A to D per plant in
  customizing, from memory). The interval changes at the indicator's
  version (`PATCH`, If-Match); the code and plant do not (column grants).
- **A material's indicator at a plant** (`inventory.cycle_count_material`,
  SAP MARC-ABCIN): one per material and plant, of that plant's
  indicators (a foreign key naming the plant with the indicator), changed
  to another of the plant at its version. The material is one a count
  document takes there (the checks are the count's, `refs.countable`):
  the tenant's, not pending, kept in stock, extended to the plant,
  neither batch- nor serial-managed. Taking an indicator off a material
  was Later, as removing a material's MRP data is (ADR-0084 §4); S2c3
  built it.
- **The counts due** (`GET /v1/cycle-counts-due`, computed, not stored):
  on the plant's company's date today, each material with an indicator
  at each storage location of the plant where it has stock now (as
  `listStock` and the count planning agent read it), not held by an open
  count there, never counted there (a posted count: a rejected or
  withdrawn one is none, as S2e reads it) or last counted there (the
  latest posted count by its date) its interval or more days before
  today; `due_on` is that count's date plus the interval. Never counted
  first, then the longest due, paged by the day (never counted as
  `-infinity`) and the stock row. Creating a count is the normal
  `POST /v1/physical-inventory-documents` with a storage location's
  materials as listed (at most 100 a document); the count's open items
  take them off the list until it is posted.
- **The count planning agent reads them** (decided: an indicator the
  controller set governs over the class the run computes, as SAP's MICN
  plans by MARC-ABCIN): `listCycleCountMaterials` before its session; a
  material with an indicator at the plant is due by its interval, its
  line names the indicator, and it keeps its computed class for the
  rank; the others are as S2e. ADR-0072 As built S2e.
- **Permissions and agents.** `inventory.count_plan.write` maintains
  both (`x-agent: false`), on the never lists of the count planning and
  demand forecasting agents; reads are `inventory.stock.read`'s. Audited
  (`inventory.cycle_count_indicator.create`/`.change`,
  `inventory.cycle_count_material.create`/`.change`, the change with the
  values before and after); no event, as no other context reads them.
- **Locks.** A change takes its row `FOR NO KEY UPDATE`; a material given
  an indicator, or moved to one, takes the indicator's key share through
  the foreign key, which that leaves free: no writer waits for another
  (`TestCycleCountLocks`, both orders).

**Later:** an indicator taken off a material, indicators set from the
ABC analysis (SAP MIBC; both S2c3), float time and a share of counts per
period, counts due per storage location's own indicator, a calendar of
planned counts; the tracker's "later: count variants".

### S2c3 (2026-11-27)

Two items of the tracker's "later: count variants" leaf
(plan-supply-chain.md §S2c3): an indicator taken off a material, and
indicators set from the ABC analysis. Decided by default from SAP's
cycle counting (MM02 clearing MARC-ABCIN and MIBC, both from memory, for
the specialist) and from S2e's rule, which the count planning agent
already applies:

- **Taken off** (`POST /v1/cycle-count-materials/{id}:remove`, If-Match):
  04 §4.3 has no hard deletes, so a material's indicator is kept as
  `removed` (`status`, migration 000496; `updated_at`/`updated_by` say
  when and by whom) and never changes again (trigger
  `cycle_count_material_removed`, which holds the owner too). A material
  has one *active* indicator at a plant: `cycle_count_material_once`
  becomes a partial unique index of the same name, so a material may be
  given one again, a new row, and the constraint's problem stays 409
  `inventory.cycle_count_material_exists`. A removed one is 409
  `inventory.cycle_count_material_removed` to `:remove` and `PATCH`. The
  counts due read active indicators only; `listCycleCountMaterials`
  lists both, filtered by `status`; the count planning agent reads
  `status=active`, so a material whose indicator was taken off is due by
  its class's interval again, as before S2c2. Audited
  (`inventory.cycle_count_material.remove`), no event.
- **The ABC analysis** (`GET /v1/cycle-count-abc-analysis?plant_id=&from=&to=`,
  `x-snapshot`, computed in SQL, stored nowhere): a material's
  consumption value at the plant is S2e's, the window's material
  documents of `201`, `551` and `601` less `202`, `552` and `602` by
  posting date, and a net return is none; in the order of that value,
  the greatest first, ties by material id, a material is A while those
  before it make up less than `a` percent of the plant's consumption
  value, B while less than `a` + `b`, else C, as is one with none (S2e's
  comparison, exact in numeric). The shares are the company's
  `cycle_count_abc_shares` (`a`, `b`; each at least 1, together at most
  99, so C keeps a share; tier 2, operational: nothing is posted), by
  default 80 and 15, S2e's. The materials listed are those a count
  document takes at the plant (`refs.countable`) with stock there now or
  consumption in the window; the others' consumption is reported as
  excluded and stays in the total, so the classes' shares are of the
  whole plant, as the agent's are. Materials neither stocked nor consumed
  are not listed and keep whatever indicator they have. Each line
  proposes the plant's indicator whose code is its class's (A, B or C);
  a class with lines and no such indicator is 422
  `inventory.abc_indicator_missing` (indicators are the controller's,
  S2c2). The window ends on or before the company's date today and spans
  at most 366 days (422 `inventory.abc_window_invalid`); at most 1,000
  materials are listed (422 `inventory.abc_too_many_materials`, the
  answer's `maxItems`). The answer carries the plant's total, the
  classes' and the excluded consumption in the company's currency (they
  add up to the total), each line's change (`create`, `change`, `none`)
  against the material's active indicator, and `preview_token`.
- **Previewed, then applied as previewed**
  (`POST /v1/cycle-count-abc-applications`, a create: 04 §4.3's
  collection custom methods answer 202 with an Operation, and the apply
  is short and synchronous). No preview is stored; the token is a
  SHA-256 of everything the analysis shows that applying it depends on
  (plant, window, shares, currency, totals, and per line the material,
  value, class, proposed indicator, change and the active indicator's
  id, indicator and version). The apply takes the plant's advisory lock
  (`inventory.cycle_count_abc`, so applies of a plant wait for each
  other), locks the listed materials' active indicators by themselves in
  id order (`FOR NO KEY UPDATE`), computes the analysis again and, only
  when its digest is the token, gives or changes each line's indicator
  through the same code as `createCycleCountMaterial` and
  `updateCycleCountMaterial`, audited as they are with `abc_analysis`
  (the application, window, token, class, consumption) in the detail;
  otherwise 409 `inventory.abc_preview_stale` and nothing is applied. An
  analysis whose lines change nothing is 422
  `inventory.abc_nothing_to_apply`, nothing kept (batch 97S integration,
  review nit: a record of no change would say nothing the audit of the
  indicators does not). An apply never takes an indicator off. A concurrent
  `createCycleCountMaterial` of a listed material is refused by the
  unique index (409 `inventory.cycle_count_material_exists`). The
  application is kept, insert-only (`inventory.cycle_count_abc_application`
  with its `cycle_count_abc_change` rows, migration 000496; audited
  `inventory.cycle_count_abc_application.create`): plant, window, shares,
  total, token, who applied it and when, and each change in the
  analysis's order with the indicator before and the material's
  indicator row it made or changed; read by id with its changes and
  listed by plant, the latest first, each counting its changes
  (`change_count`) rather than listing them, so a page of 500 holds no
  500,000 changes (batch 97S integration), the person's name as it is
  now (identity's People port, stored nowhere).
- **Locks.** A row lock is taken by itself before the read that joins the
  indicator (`loadCycleMaterial`, and the apply's): a `FOR NO KEY UPDATE
  OF m` in the join, after waiting for a writer that moved the row to
  another indicator, rechecked it against the indicator read before and
  found no row (404); `TestABCLocks` covers an apply and a removal in
  either order and two applies.
- **People only.** Both operations are `inventory.count_plan.write`'s
  and `x-agent: false`, on the never lists of the count planning and
  demand forecasting agents (ADR-0072 As built S2e, S2m).
- **With recounts (S2d2) and the counts due (S2c2)** (batch 97S
  integration). An indicator is the material's at the plant and a count
  document a count of its stock; neither waits for the other. An apply
  while the material's count document is counted moves its indicator and
  leaves the document as it is; the indicator then taken off, the
  document is still sent back for a recount, counted again and posted at
  the latest count (`TestABCWithAnOpenCount`). A removed indicator is not
  due by it (`TestCycleCountRemove`). Nothing of S1a3 meets S2c3: no
  table, code path or problem code is shared between them.

**Later:** float time and a share of counts per period, counts due per
storage location's own indicator, a calendar of planned counts; the
tracker's "later: count variants". The count planning agent's own
classes from `cycle_count_abc_shares` are S2e2's.

### S2e2 (2026-11-28)

The count planning agent's classes from the company's ABC shares, an item
of the tracker's "later: count variants" leaf (S2e's Later, S2c3's
Later; plan-supply-chain.md §S2e2). Decided by default from S2c3 and SAP's
ABC analysis for cycle counting (MIBC's percentages per class, from
memory, for the specialist):

- **One rule classes a material whoever asks.** The agent no longer
  classes by S2e's fixed 80 and 95 percent: the run reads the plant's
  shares before its session and classes the plant's consumption by them
  exactly as `getCycleCountAbcAnalysis` does (A while the materials
  before make up less than `a` percent of the plant's consumption value,
  B while less than `a` + `b`, else C, as is one with none; ties by
  material id; compared exactly in whole minor units). With no shares
  configured they are the defaults, 80 and 15, which are S2e's 80 and
  95, so a company that names none sees no change. The consumption is
  S2e's, the year S2e's 365 days to the run's day (the analysis takes
  any window up to 366 days; the walkthrough previews it over the
  agent's year).
- **Read through inventory's published API**
  (`GET /v1/cycle-count-abc-shares?plant_id=`, `getCycleCountAbcShares`,
  `inventory.stock.read`, a read the agent may call; additive): the
  plant's company and code, `share_a`, `share_b` and `configured`
  (whether the company names its own), read from the active configuration
  (`config.Company.ABC`, the analysis's own source), stored nowhere; the
  plant an active plant of a company the caller may act in (422
  `inventory.plant_invalid`). A read of its own rather than the
  analysis: the analysis refuses a plant that lacks an indicator of each
  class its lines need (422 `inventory.abc_indicator_missing`) and lists
  at most 1,000 materials, and the agent runs on plants without
  indicators; nor does the agent read the configuration document, whose
  permission it does not hold.
- **Shares that leave a class none** (each at least 1, together at most
  99, the configuration's validation) stop the run before a session,
  never classed by. The prompt names the shares and whether they are the
  company's own; a material with an indicator is still due by its
  indicator's interval (S2c2) and keeps its computed class for the rank.
- **Agents.** The agent gains a read only: its never list is unchanged.
  Its evaluation suite rises to version 2: company 3000 names shares A 85
  and B 10, and a case shows a hinge of the plant's next 15 percent after
  the first 80 classed A (the defaults would class it B); the other
  cases' materials have no consumption and are C by any shares.
- **Walkthrough** (step 154): Wade issues 20 hinges to maintenance; the
  analysis by the defaults classes the hinge one way, Ada sets Maple's
  shares to A 95 and B 4 (tier 2, operational), the shares read and the
  analysis follow them, the hinge in another class, and the agent's line
  gives it the analysis's class; the issue is then reversed (202), so the
  hinge's issues in step 158 are as before.
- **Beside movement reasons and partial goods issues** (batch 101S
  integration, on the merged tree): step 154's 201 and its 202 name no
  reason, and the walkthrough requires one only on scrappings (551, step
  125), so both post. The consumption the analysis and the agent class by
  counts each posted movement once: an issue naming a reason as any
  other, a delivery's partial goods issues (S2b5), each its own 601,
  once each, and a part's reversal (602) takes it out
  (`TestABCConsumptionReasonsAndParts`).

**Later:** the tracker's "later: count variants" (sampling, counts by bin
or handling unit, a book quantity frozen at a past date, float time and
counts per period, counts due by a storage location's own indicator, a
calendar of planned counts, S2c4's).

### S2c4 (2026-11-29)

The count calendar, an item of the tracker's "later: count variants" leaf
(S2c2's, S2c3's and S2e2's Later; plan-supply-chain.md §S2c4). Decided by
default from S2c2's counts due and SAP's cycle counting (MICN's planned
count date, from memory, for the specialist):

- **One rule.** `GET /v1/cycle-count-calendar?plant_id=&from=&to=`
  (`listCycleCountCalendar`, `inventory.stock.read`, the counts due's
  permission; filtered by `storage_location_id` and `indicator_id` as
  they are) reads the counts due's rows: the same SQL fragments
  (`dueColumns`, `dueJoins`, `dueWhere` in cyclecount.go), so the list and
  the calendar never disagree on what is counted where. It is computed on
  read and stored nowhere, writes nothing and changes no rule.
- **The days.** A material's next count is planned on its last posted
  count's date there plus its indicator's interval as it is now (`due_on`,
  as the counts due give it), or on the company's date today when that
  day has passed or it was never counted there: an overdue count is
  planned today, never on a day gone by, and its entry's `due_on` before
  `planned_on` shows it overdue. The following counts are each an
  interval after the one before, as many as the range holds (computed in
  SQL: `generate_series` over the interval's multiples in the range).
  Calendar days in the company's date: there is no working-day or factory
  calendar (SAP shifts a planned date to a working day, from memory), so
  a count may be planned on a weekend; Later.
- **An open count document** (decided, the brief's best practice): a
  material an open count holds at the storage location is shown once, on
  its next count's day, as `count_open` with the document's id and number,
  and not planned again: its next count follows from that count's posting
  date, which is not known yet. When the day is outside the range, the
  entry is not shown. The counts due leave such a material out; the
  calendar shows it, so the controller sees the plan is in hand.
- **The range** starts on or after the company's date today (days gone by
  hold posted counts, not planned ones), ends on or after its start, and
  spans at most 92 days, a quarter (422
  `inventory.count_calendar_range_invalid`, naming `from` or `to`, and
  today's date when it refuses `from`). With an interval of at least one
  day a stock row has at most 92 entries, and the page (50 by default,
  500 at most) is the keyset's, by `planned_on`, then the stock row
  (`id`), one entry a day per row.
- **Agents.** The count planning agent's tools are a fixed list
  (internal/countagent); reading the calendar would add one, so it does
  not, and its never list and evaluation suite are unchanged; the agent's
  own scheduling of counts on a calendar is its variants leaf. No event,
  no migration.
- **Integration (batch 104S).** The counts due's query, put together from
  the shared fragments, is the one before them (TestDueSelectUnchanged).
  "Holds stock" is the counts due's rule for both reads: unrestricted
  stock (`inventory.stock.quantity`) other than zero, so a material held
  only in quality inspection or blocked (S1c3) is in neither. A count
  posted with a difference and its reason (S2d3) moves the next planned
  count as any posted count does (TestCountCalendarAfterAReason). A page
  token belongs to the company's day it was given on, which its keyset
  scope names: the entries' days depend on it (an overdue count is
  planned today), so after the company's midnight the token is refused
  (400 `request.invalid_page_token`) rather than skipping or repeating
  entries (TestCountCalendarTokenOfADay). The tests run on a stopped
  clock (calendarSetup), so a run across midnight UTC passes; the ABC
  analysis reads its plant and company through the calendar's
  `plantCompany`.

**Later:** working days and a factory calendar for the planned day, float
time and counts per period, the count planning agent reading the
calendar; the tracker's "later: count variants".

### S2c5 Physical count of batch-managed materials (2026-12-03)

A count document counts a batch-managed material by batch, an item of
the tracker's "later: batch variants" leaf taken by the product owner's
must-have list (V397, 2026-12-02: the pilot uses batches). Decided by
default from SAP's physical inventory of batches (a document item per
batch, MI01/MI04; a batch found added at count entry, MI04/MI09's new
item; differences posted per batch, MI07; all from memory, for the
specialist; no primary source was read for this slice):

- **An item per batch.** Creating a document for a batch-managed material
  takes one item per batch with unrestricted stock above zero at the
  storage location (`inventory.batch_stock.quantity`), in batch-number
  order, each frozen at that batch's quantity, as a material's item is at
  its stock's; the stock rows are locked as before, and the batch rows
  are read under those locks (no movement of the material at the location
  passes them). A batch-managed material with no batch in stock there is
  refused (422 `inventory.no_batch_stock`, naming the material's entry)
  rather than given an empty item: a count of what the book does not
  hold is a batch found. A document holds at most 100 items (422
  `inventory.too_many_items`), the bound a material's batches could pass.
- **A batch found** is entered on `:enterCount` beside the items, by
  `material_id` and `batch_number` instead of `item_no` (422
  `inventory.item_required` for both or neither): of a material the
  document counts and has not handed to a recount document (422
  `inventory.material_not_counted`), batch-managed (422
  `inventory.batch_not_allowed`), one of the material's batches (422
  `inventory.batch_invalid`; a count creates no batch, it is created with
  `POST /v1/batches` first), not an item already (422
  `inventory.batch_counted`) and named once (`inventory.duplicate_item`).
  It becomes an item numbered after the last, of book zero, `added`
  true, counted in the same entry; the entry's audit names it. Its gain
  posts as a 701 into that batch.
- **Posting** is by item as before: each item's 701 or 702 carries its
  batch, so the batch's stock moves with the material's. A batch has no
  value of its own (valuation is the material's at the plant, S2f1):
  each difference is valued at the material's price there, so no new
  money rule.
- **One open count per batch** in the database (`count_item_one_open`
  now on the batch as well, `count_item_material_once` per batch, NULLS
  NOT DISTINCT so a material without batches keeps its rule); the batch
  and `added` are not updatable (no column grant). The application still
  refuses a second open document for a material at the location (409
  `inventory.count_open`), as the posting block is the material's.
- **Recount documents** (S2d5) take all of a batch-managed material's
  items together (422 `inventory.batches_together`, naming an item
  left): with the block the material's, one document at a time holds it.
  The recount document's items keep their batches and whether the count
  added them; `count_recount_paired` pairs items by batch too and lets a
  batch the recount document adds pair with none. The recount event's
  items name their batch (`batch_id`, `batch_number`, optional).
- **Left as they were:** cycle counting by indicator refuses a
  batch-managed material (422 `inventory.batch_not_supported`, "cycle
  counting by batch is not built yet"), and the ABC analysis leaves it
  out, as cycle counting plans are not this slice's; the count planning
  agent proposes it, as the document now counts it. A material both
  batch- and serial-managed is refused (S2c6 counts serial numbers, but
  no serial number names its batch).
- **Migration 000572**: `count_item.batch_id` (to `inventory.batch`,
  of the item's material) and `added`; its down refuses while a count
  item names a batch.

**Later:** cycle counting and the ABC analysis of batch-managed
materials, a count of a batch with no stock at the location by item
rather than as found, batch stock as at a past date; the tracker's
"later: batch variants" and "later: count variants".

### S2c6 Physical count of serial-numbered materials (2026-12-03)

A count document counts a serial-managed material by serial number, an
item of the tracker's "later: serial number variants" leaf taken by the
product owner's must-have list (V412, 2026-12-02: the pilot uses serial
numbers). Decided by default from SAP's physical inventory of serialized
material (the serial numbers of the units counted entered with the count,
MI04; the units the book lists against those found; differences posted
per unit, MI07; all from memory, for the specialist; no primary source
was read for this slice):

- **The book's units.** A serial-managed material's item lists the units
  in stock at the storage location as the document is created, by serial
  number (`inventory.count_serial`, `book`); its book quantity is still
  the unrestricted stock, their number (serial-managed stock is only
  unrestricted, S1c4). The units are read under the stock rows' locks.
- **The count** names the serial number of each unit found
  (`serial_numbers` on the entry): one per whole unit counted (422
  `inventory.serial_required`, `inventory.serial_quantity`), each once
  (422 `inventory.serial_repeated`), one of the material's (422
  `inventory.serial_unknown`, new: a count creates no serial number, a
  receipt does), in stock at the document's location or in none (409
  `inventory.serial_elsewhere`, new: a unit the book has at another
  location is counted there; moving it is a transfer once both counts are
  posted, as SAP's count does not move stock between locations; a unit
  in transit by a stock transport order's goods issue, S2g3, is refused
  the same way, as it is on its way to the receiving plant, whose goods
  receipt alone takes it in: decided by default at batch 112 S's
  integration, `TestCountBySerialInTransit`); none for another material
  (`inventory.serial_not_allowed`). A unit of the book
  not named is not found; one named that the book does not hold is listed
  as found besides it (typically one issued and brought back without a
  document).
- **Posting** takes each unit of the book not found out of stock (702)
  and puts each found besides the book into it (701), each line naming
  its units, so an item whose units differ from its book posts both even
  though its quantity matches. The item keeps its difference (counted
  less book), the sum of its lines' values and the material document of
  the line moving its difference's way (none when it is zero); each unit
  moved names its own document. Values are the material's price at the
  plant, as before. The tolerance counts both lines' values, gains and
  losses alike, as it does across items.
- **Reasons** (S2d3) are checked against the movement types the item
  posts, both for an exchange: a reason is required where either type
  requires one (so an exchange of units at Maple, whose 702 requires a
  reason, names one though the quantity matches), it must be a reason of
  a type the item posts and of each that requires one, and each line
  carries it where it is a reason of the line's type. A count matching
  the book unit by unit names none. The database's rule that a count
  equal to its book names no reason (`count_item_reason_check`, 000518)
  is widened for an item whose units moved, checked at commit by
  `count_item_reason_exchange`. The item still has one reason: where both
  types required one and no reason is in both lists, the exchange cannot
  be entered; a second reason per item is Later.
- **Recounts.** Sending an item for a recount (S2d2) clears what its
  count found (the book's units not counted yet, a unit found besides
  them no longer found); its earlier count keeps its quantity but not its
  units, and the recount event names the units it had found. A recount
  document (S2d5) lists the book's units again.
- **Not changed:** cycle counting by indicator refuses a serial-managed
  material (422 `inventory.serial_not_supported`) and the ABC analysis
  leaves it out; the count planning agent proposes it. A material managed
  both in batches and by serial number is refused by counts.
- **Migration 000573**: `inventory.count_serial` (the item's material,
  once per document, `found` and the document the only changes, nothing
  deleted) and the widened reason rule; its down refuses while a row
  exists.
- **Integration note:** this slice knows a unit as in stock at a
  storage location or in none. Should serial numbers in stock transport
  orders (built beside it) leave a unit in transit in none, a count would
  take it as found and its 701 put it into stock; `countedSerials` is
  where such a unit is refused.

**Later:** cycle counting and the ABC analysis of serial-managed
materials, a material managed both ways, the units of earlier counts, a
unit found that was never received; the tracker's "later: serial number
variants" and "later: count variants".

### S2m (2026-11-22)

The demand forecasting agent (ADR-0072 As built S2m,
`internal/demandagent`) forecasts a material's demand at each plant of a
company it is extended to, for a planner to decide; it reads material
documents through this ADR's published read and the confirmed sales
orders through sales' (`listSalesOrders`, which gains `plant_id` and
`material_id`), adds no direction to §3 and moves no stock
(x-agent: false). The method, decided by default from the analytics
context's moving average (ADR-0077 §7, "an arithmetic projection, not a
statistical forecast"), the cash forecast's accuracy (ADR-0051 §11, 100
less WAPE, product owner 2026-11-04) and S2k's demand (ADR-0084 §2), and
computed by the agent's run, not by the model:

- **Weeks** of seven days, the latest ending on the run's day, the
  company's date, which has passed as a cash forecast's value date has;
  17 are read (13 for the average, 4 more for its accuracy). The horizon
  is the 8 weeks from the day after. Weeks, not fiscal months: a run on
  any day has whole buckets, and S2n's monthly view is its own.
- **Demand** at a plant is its goods issues of the material: to a cost
  center (201), a delivery's (601) and an intercompany one (643), less
  their reversals (202, 602), the lines' base quantities negated, by
  posting date; scrapping (551), transfers, receipts and count
  differences are no demand (SAP's consumption, from memory), nor are
  lines in transit.
- **The moving average** of the last 13 weeks' demand, never below
  nothing; a week before the material's first document counts as none.
- **Open orders** are what the plant's confirmed sales orders ordered of
  the material and have not delivered (ordered less delivered, per
  standing item, in the base unit by the material's conversion: S2k's
  demand), in the week of the horizon it is due: the day the customer
  asked for, else the order's date; one due before the horizon in its
  first week, one due after it left out.
- **The forecast** of each week of the horizon is the greater of the
  moving average and the open orders due that week: the orders consume
  the forecast (SAP's planning strategy with consumption, from memory).
- **Accuracy** is 100 less WAPE over the last 4 weeks, each forecast by
  the moving average of the 13 weeks before it: Σ|issued − forecast| /
  Σ|forecast|, the percentage rounded to two decimals half away from
  zero (as `money.AbsPercentOf`) and taken from 100, so it is negative
  when the error exceeds the forecast; none when nothing was forecast.
  The open orders of the past are not known again, so the accuracy is the
  statistical part's.
- Quantities stay exact (`big.Rat`); a line writes them to three
  decimals, half away from zero.

**Later** (the plan's S2m and S2n Later): statistical models beyond the
moving average (exponential smoothing, trend and seasonal models, SAP's
forecast models from memory), the forecast kept per material and plant
and read by planning, forecast versions and their accuracy over time,
promotions and collaborative forecasts; reading only orders with a
quantity still open (a sales order stays `confirmed` once delivered in
full, so the run pages a material's delivered orders too, at a cost that
grows with its history).

### S2n (2026-11-22)

A planner reviews a company's demand forecast against supply by
material group and month and fixes a consensus plan version (plan
§S2n). Decided by default (SAP IBP's S&OP from memory, for the SAP
specialist; ADR-0084 As built S2n has the API and schema):

- **Where it lives**: the planning context `mrp` (ADR-0084 decides
  §S2k–S2n), not controlling's planning versions (T93a, ADR-0050 §8):
  those plan amounts by cost element and account for the budget; S&OP
  plans quantities by material group, unit and month, from the planning
  context's own data (the materials it plans, MRP's proposals). A plan
  version is `mrp.sop_plan`, numbered per company; the consensus plan is
  the company's fixed version with the highest number. Capacity is not
  reviewed (no production context, plan S2n).
- **Scope**: the materials the company plans (planning data at a plant,
  whatever its MRP type) that are active, kept in stock and extended to
  the plant, at those plants; one line per material group, base unit
  (quantities of different units are never added) and calendar month.
- **Horizon**: 1 to 12 calendar months, 3 by default, from the day after
  the company's day (`config.DocumentDay`), the first month from that
  day: SAP IBP's S&OP buckets are months (from memory); S2m's weeks are
  its own.
- **Forecast** of a month at a plant: S2m's rule in months, computed by
  the review, not read from the agent's recommendations (its forecast is
  a recommendation's text for a planner, and the forecast kept per
  material and plant is S2m's Later): the greater of the moving average
  of the plant's goods issues over the 13 weeks (91 days) to the
  company's day, never below nothing, spread over the month's days, and
  the orders due in the month: the confirmed sales orders' undelivered
  quantity (due the day the customer asked for, else the order's date)
  and the intercompany orders the plant supplies and has not issued (due
  on their items' delivery dates, else the order's date); one due before
  the horizon in its first month, one due after it left out. The orders
  consume the forecast, so a line's forecast is never below its orders
  (`sop_plan_line_forecast_covers_orders`). An intercompany order is an
  order, not a negative receipt: its goods issue (643) is in the history
  the moving average is of, so taking it off the supply as well would
  count it twice (review round 1). In this S2n differs from S2m's agent,
  whose open orders are sales orders alone. The agent's recommendation on
  each material stays beside it for the planner (`listRecommendations`).
- **Supply**, all in the first month (receipts carry no date, as a
  planning run counts them, ADR-0084 §6): the stock at the plants'
  storage locations (not in transit), the purchase orders' open
  quantities (intercompany orders received included), stock transport
  orders within the company in transit to the plants (one not yet issued
  moves stock between its plants only) and the requisitions planning runs
  proposed that are not ordered, cancelled or rejected.
- **Projected stock** of a month: its opening stock (the first month's
  the plants' stock, after it the month before's projected stock) and
  receipts less the consensus; computed on read, not stored.
- **Consensus**: starts as the forecast; the planner sets it per line
  while the version is a draft; fixed, the version and its lines change
  no more (database triggers); every step audited. People only
  (x-agent: false): no ADR lets an agent fix a plan.

**Later** (the plan's S2n Later, and the tracker's S&OP variants):
capacity and supply optimisation, scenario comparison, approval of the
consensus plan, receipts and requisitions by their dates, a review per
plant or material, the consensus released to planning (the reorder
point or a forecast MRP reads), disaggregation of a group's consensus to
its materials.

### S2q (2026-11-22)

The WMS connector (S2q1, plan-supply-chain.md §S2q) is the integration
context's connector pattern, as the e-invoicing provider's and the
treasury channel's are; no new ADR, and no import between contexts is
added: integration declares the port it posts through
(`integration.WMSDeliveries`), which the composition root wires to
shipping's published `Pick` and `PostGoodsIssue` (`app.wmsDeliveries`),
so shipping stays a leaf (ADR-0083 §1). Decided by default, from SAP's
decentralised WMS (the delivery distributed by IDoc SHP_OBDLV_SAVE_REPLICA
and confirmed by SHP_OBDLV_CONFIRM_DECENTRAL, from memory, for the
specialist):

- **Which plants.** A `wms` connector names the plants its warehouse
  system manages, by company code and plant code (`settings.plants`); a
  plant is managed by at most one active `wms` connector (409
  `integration.plant_has_wms` on create, change or enable, under a
  per-tenant advisory lock so two writes cannot both take a plant). No
  plant is managed until a connector names it; the pilot has no external
  warehouse (Pilot assumption above).
- **The port.** `integration.Warehouse` is provider-neutral: send a
  message by its id, list the confirmations not yet acknowledged, read
  one (at most 1 MiB), acknowledge it. Its one adapter is the stand-in
  (`wmstest`, its own protocol: `PUT /messages/{id}`, `GET
  /confirmations`, `GET /confirmations/{id}`, `POST
  /confirmations/{id}/acknowledge`), refused in production
  (`integration.adapter_not_certified`), called through the egress client
  (public addresses only, no redirects, 30 s a call; the walkthrough's
  stand-in alone by `ERP_WALKTHROUGH_WMS` in development). Credentials are
  the connector's `secret_ref`, resolved under the tenant's own vault
  namespace with no transaction open (PO 2026-11-16), sent as a bearer
  token. The ERP polls; it opens no endpoint for the warehouse system to
  call (as for e-invoicing, PO 2026-11-09).
- **Outbound, through the outbox.** Shipping publishes
  OutboundDeliveryChanged (ADR-0007); the bus consumer `wms-outbound`
  reads a delivery's first event (its creation, version 1) and, when an
  active connector manages its plant, writes the message
  (`integration.wms_message`, outbound, `pending`) in the tenant's
  transaction, once per delivery (`wms_message_once`, so the event read
  twice adds nothing): the outbox of the call. Its body, message type
  `outbound_delivery` schema version 1, is built from the event alone: the
  message id, the company, plant and storage location codes, the
  delivery's id and number, the order's and customer's numbers (never
  the customer's name, PO 2026-11-05) and each item's number, material
  number, quantity and unit. The exchange (`integration.WMSExchange`,
  modelled on the cash exporter) claims a due message `FOR UPDATE SKIP
  LOCKED`, reads its connector, sends with no transaction open and
  records the outcome guarded by the version its claim wrote; a failed
  call is tried after 1, 5, 15 minutes, 1 and 4 hours, and so is one the
  connector cannot make now (disabled, its secret or settings not
  resolving, of another kind, the stand-in in production), which its
  administrator may put right meanwhile; the sixth failure, the WMS's
  refusal (a 4xx but 408 and 429, `integration.wms_refused`) or a lapsed
  last claim (`integration.wms_outcome_unknown`) fails it, a worklist
  (`GET /v1/wms-messages?status=failed`), not sent again (Later: by
  hand). The message id is
  the WMS's deduplication key, so a lapsed claim's resend is no second
  delivery. A delivery created before its plant had a WMS is not sent.
- **Inbound, posted once by the message's id.** Each poll (every 10 s,
  per active connector with a secret) lists the WMS's confirmations and
  records each under an advisory lock of its connector and message id,
  in the transaction that posts it: an inbound row, unique per connector
  and message id, the inbox. A confirmation of type `goods_issue` (its
  own `message_id`, the `outbound_delivery_id` it was sent and the
  quantity picked of each item in the item's unit; an item it was sent
  and does not name is picked at nothing, whatever a person picked of it
  before) posts, for a delivery
  this connector was sent alone (`integration.wms_unknown_delivery`
  otherwise), the picked quantities and the goods issue through
  shipping's API as the exchange's system principal acting for the
  delivery's company, at the delivery's version as it is, in a savepoint:
  shipping's refusal (or an unreadable, too large or other message, or one jsonb cannot
  keep as received, holding `\u0000`, kept as its text:
  `integration.wms_message_unreadable`, `integration.wms_message_too_large`)
  is recorded `refused` with its problem, nothing of it kept; a failure of
  the machinery records nothing and the next poll takes it again, the
  others taken still (an id over 200 characters, which no row holds, is
  reported and never taken). After that commit the WMS is told
  (`acknowledged_at`); one listed again is acknowledged again, not posted
  twice.
- **What a message is never changes** (`wms_message_kept`): its
  connector, direction, id, kind, delivery, plant and body; an inbound
  one's outcome; its acknowledgement once set; a sent or failed
  outbound one's status. Every change is audited
  (`integration.wms_message.queue`, `.send`, `.retry`, `.fail`, `.post`,
  `.refuse`); no event is published (nothing inside the platform reacts
  to one, and none is offered as a webhook until a consumer asks).
- **Locks** (ADR-0008): a connector's create, change or enable takes its
  row (`FOR NO KEY UPDATE`, but on create; S2q2 lowered it from `FOR
  UPDATE`, so a change of its settings or status does not hold up the
  queue's insert, which takes the connector's key share; its `UPDATE`
  names `name` only on a rename, since under the touch trigger an
  `UPDATE` naming a column of a unique key takes the key lock whatever the
  value, so only a rename holds the queue up) and then the
  tenant's wms advisory lock; the queue's insert takes the connector's
  key share (its foreign key) and nothing else; a send's claim and its record take the message's
  row alone (`FOR UPDATE`, `SKIP LOCKED` to claim); a confirmation's
  record takes the advisory lock of its connector and message id, then
  shipping's locks in shipping's order (the delivery, the valuations and
  stock, the sales order), as a person's goods issue takes them without
  the advisory lock. No two writers take two of these in opposite orders.
- **Read:** `GET /v1/wms-messages` (`integration.connector.read`), newest
  first, by connector, direction, status and delivery, of the companies
  the caller may act in (an inbound message refused before its delivery
  was known, to a caller of every company).

- Migrations 000449_wms_connector (the table, the kind check widened
  NOT VALID) and 000450_validate_wms_connector_kind; schema tests
  `db/wms_message_test.go`. Walkthrough step 160, `step_wms`.

**Split:** S2q2, inbound receipts and their goods receipt reported back,
is its own leaf on this connector, table, port and exchange (below); the
plan's §S2q lists what is Later.

### S2q2 (2026-11-22)

Inbound receipts to the warehouse system and their goods receipt
reported back (plan-supply-chain.md §S2q2), on S2q1's connector,
`integration.wms_message` (its kinds widened by 000453, validated by
000454), queue, exchange, port and stand-in. No new ADR and no import
between contexts: integration declares `integration.WMSOrders`, which
the composition root wires to procurement's published order read
(`procurement.Orders.Order`) and goods receipt (`PostReceipt`), with
materials' numbers and tenancy's org unit codes (`app.WMSOrders`).
Decided by default, from SAP's decentralised WMS (the inbound delivery
distributed to the warehouse and its goods receipt confirmed back, from
memory, for the specialist):

- **Which event sends receipts.** A purchase order's release
  (PurchaseOrderReleased, by `releasePurchaseOrder` or its release
  approval, and a migration run's loaded order): the moment the ERP
  expects the goods, as SAP's inbound delivery is created against the
  released order. The bus consumer `wms-outbound` now reads procurement's
  stream beside shipping's. It reads the order as it is when the event is
  read: no longer released (closed, cancelled) or not found, nothing is
  sent. Its stock items (material, plant and storage location) with a
  quantity still to receive (ordered less received; the over-delivery
  tolerance aside) are what the WMS can put away; non-stock items are
  never sent. Intercompany stock transport orders are purchase orders and
  are sent alike (their receipt waits for the issue, as procurement
  refuses it before). Stock transport orders within a company
  (`procurement.stock_transport_order`, S2h) are not sent (Later).
- **One message per order.** `wms_message_once` (000449) keeps a
  document's outbound message once per kind, so the order is sent once,
  to the WMS managing the plant of its first stock item (by item number)
  at a plant an active WMS manages, with its stock items at that plant;
  items at other plants are not sent (received by a person; the queue's
  audit record names their plants). A message per plant needs that
  index's contract (06 §6.4: no drop while a running version reads it),
  so it is Later. The pilot keeps a company's stock at one plant.
- **The message**, type `inbound_receipt` schema version 1, built from
  the order as read: the message id, the company and plant codes, the
  order's id and number, the supplier's number (from the event, never
  its name, PO 2026-11-05), and each item's number, material number,
  storage location code, open quantity, unit and delivery date. Sent,
  retried and failed exactly as a delivery (S2q above).
- **The goods receipt reported back**, type `goods_receipt`: its own
  `message_id`, the `purchase_order_id` it was sent, and each item it
  names by `item_no` with the quantity received in the item's unit; an
  item it does not name receives nothing. Recorded once per connector and
  message id under S2q1's advisory lock, in the transaction that posts
  it: a goods receipt (101) of those items through procurement as the
  exchange's system principal acting for the order's company, dated the
  company's date (`config.EntityDay`), its reference the message id when
  it fits the 40 characters a reference holds, in a savepoint. Refused,
  nothing kept: an order the connector was not sent
  (`integration.wms_unknown_order`), an item it was not sent
  (`integration.wms_item_not_sent`), an item made a non-stock item since
  (`integration.wms_not_stock`), procurement's refusals
  (`procurement.over_delivery`, `procurement.unit_mismatch`,
  `procurement.order_not_released`, ...), and S2q1's unreadable ones. A
  message whose type is neither `goods_issue` nor `goods_receipt` is
  recorded as a `goods_issue`, refused. The inbound row names the order
  (`document_id`, `document_number`) and the material document.
- **Locks.** The queue's insert as for a delivery (the connector's key
  share); a goods receipt's record takes the advisory lock of its
  connector and message id, then procurement's locks in procurement's
  order (the order items `FOR UPDATE` in item order, then the ledger's
  and inventory's), as a person's goods receipt takes them without the
  advisory lock: no two writers take two of these in opposite orders.
- **Read.** `GET /v1/wms-messages` names a receipt message's order
  (`purchase_order_id`, `purchase_order_number`) and filters by it;
  `outbound_delivery_id` is a delivery's alone.
- **Audit** as S2q1, the document's number under its kind's name
  (`outbound_delivery_number` or `purchase_order_number`) and the kind.

**Later for receipts:** a message per plant; stock transport orders
within a company; changes and cancellations of a sent order; a goods
receipt's own document date, delivery note, batches and serial numbers
from the WMS; returns (122) reported by the WMS.

### S2r (2026-11-23)

The TMS connector (plan-supply-chain.md §S2r): an external transport
management system plans the outbound deliveries of the plants its
connector names and returns the shipment it planned each in, with its
carrier and freight cost. It is S2q's connector pattern again, and runs
on S2q's machinery: the settings, the port and its stand-in, the queue,
the exchange and `integration.wms_message`, a message kind each way
(000462, validated by 000463), as S2q2's receipts are. No new ADR and no
import between contexts: integration declares `integration.TMSDeliveries`,
which the composition root wires to shipping's published
`RecordShipment` (`app.tmsDeliveries`), so shipping stays a leaf
(ADR-0083 §1). Decided by default, from SAP TM's freight order and LE-TRA's
shipment (VTTK) with its shipment cost document (VFKK), from memory, for
the specialist:

- **Which plants and deliveries.** A `tms` connector takes a `wms`
  connector's settings (`adapter` `standin`, `base_url`, `plants` by
  company code) and a `secret_ref`; a plant is planned by one active
  `tms` connector at most (409 `integration.plant_has_tms`, under the
  tenant's tms advisory lock, as for a WMS), and may have a `wms` one
  beside it. A delivery is sent when it is created (OutboundDeliveryChanged
  version 1, read from the bus by `wms-outbound`) at a plant an active
  `tms` connector names, once (`wms_message_once`, its kind
  `transport_request`), beside its WMS message when a `wms` connector
  manages the plant too. A delivery created before its plant had a TMS, or
  while its connector is disabled, is not sent (Later: by hand). The pilot
  has no external transport system (Pilot assumption above).
- **The request**, message type `transport_request` schema version 1: the
  same body as a WMS's delivery (S2q), its type aside: the message id, the
  company, plant and storage location codes, the delivery's id and number,
  the order's and customer's numbers (never the customer's name, PO
  2026-11-05) and each item's number, material number, quantity and unit.
  The ship-to address, weights and volumes and the planned dates are
  Later: the event does not carry them, and a TMS that plans by customer
  number holds the customer's master data (SAP TM's replicated business
  partner, from memory). Sent, retried and failed as a WMS message is.
- **What is returned**, message type `shipment`: its own `message_id`, the
  `outbound_delivery_id` it was sent, `shipment_number` and `carrier_code`
  (1 to 40 characters each, as the transport system names them) and
  `freight_cost` (`amount`, a decimal with exactly its currency's
  minor-unit digits, and `currency`, any ISO 4217 code `ref.currency`
  holds, not converted). Recorded on the delivery (`shipment`: number,
  carrier, freight cost in `money.Minor` with its currency, and when) once
  per connector and message id under S2q1's advisory lock, through
  shipping as the exchange's system principal acting for the delivery's
  company, in a savepoint; the inbound row is `recorded`, never `posted`,
  and names no material document. Refused, nothing recorded: a delivery
  the connector was not sent (`integration.tms_unknown_delivery`), a
  delivery with a shipment already (`shipping.shipment_recorded`, 409: a
  delivery is planned in one shipment, and a change of a reported shipment
  is Later), a number or carrier empty or too long, an unknown currency or
  a negative cost (`shipping.invalid_shipment`), an amount without its
  currency's decimals (`request.invalid_amount`), and a message that is
  not a `shipment` of its own id naming a delivery (S2q1's
  `integration.wms_message_unreadable`, recorded as a `shipment`). The
  exchange's own codes stay the WMS's for both kinds
  (`integration.wms_refused`, `integration.wms_outcome_unknown`,
  `integration.wms_message_unreadable`, `integration.wms_message_too_large`);
  a message whose connector is no longer a `tms` one is a failed attempt
  (`integration.not_a_tms`).
- **When.** A shipment is recorded whatever the delivery's status: a
  transport system plans before the goods issue, but its report may come
  after it, and a freight cost often does (SAP's shipment cost document
  follows the shipment's completion, from memory). The trigger that keeps
  a goods-issued delivery fixed lets its shipment alone be set, once
  (`outbound_delivery_issued_fixed`), and a recorded shipment never
  changes (`outbound_delivery_shipment_kept`).
- **Nothing is posted** (SAP's practice, from memory: freight is settled
  from the shipment cost document to the carrier as a supplier, and
  planned delivery costs may go onto the stock's value at the goods
  receipt; both are "later" in the plan): no journal entry, accrual or
  supplier invoice, and the carrier is not matched to a supplier. Freight
  settlement, carrier selection and shipment costs on the stock value are
  the tracker's "later: transport variants" leaf.
- **The published write.** `shipping.Endpoints.RecordShipment` reads the
  delivery under its row lock (ADR-0008), of a company the caller may act
  in, takes no If-Match (the transport system's report is not a change of
  what its caller read), moves the version, audits
  `shipping.outbound_delivery.record_shipment` and publishes
  OutboundDeliveryChanged, whose payload now carries `shipment` (null
  before; asyncapi). No API operation calls it, so no agent's never list
  changes; a person's entry of a shipment is Later.
- **Locks.** The queue's insert of a transport request takes its
  connector's key share, as a WMS message's; a shipment's record takes the
  advisory lock of its connector and message id, then the delivery's row
  (`FOR UPDATE`), as a person's pick or goods issue takes the delivery
  without the advisory lock; no two writers take two of these in opposite
  orders.
- **Read.** `GET /v1/tms-messages` (`integration.connector.read`) lists a
  transport system's messages as `GET /v1/wms-messages` lists a warehouse
  system's, by connector, direction, status and delivery; each list holds
  its own kinds alone. `GET /v1/outbound-deliveries/{id}` gives the
  delivery's `shipment`.
- **Audit** as S2q1, `integration.wms_message.record` for a recorded
  shipment.

**Later for the TMS connector:** a vendor's adapter; the ship-to address,
weights, volumes and dates in the request; a shipment of several
deliveries and stages; changes and cancellations of a sent delivery or a
reported shipment; a shipment entered by a person; freight settlement,
carrier selection and shipment costs on the stock value (the tracker's
"later: transport variants").

### S2s (2026-11-23)

The trade compliance connector (plan-supply-chain.md §S2s): an external
trade compliance service screens the parties and materials of the
outbound deliveries of the plants its connector names (sanctioned party
lists, export classification) and blocks a delivery it refuses. It is
S2q's connector pattern a third time, on S2q's machinery: the settings,
the port and its stand-in, the queue, the exchange and
`integration.wms_message`, a message kind each way (000467, validated by
000468). No new ADR and no import between contexts: shipping declares the
port it asks whether a plant is screened through (`shipping.Screening`,
wired to `integration.TradeScreening`), and integration the port it
records answers through (`integration.GTSDeliveries`, wired to shipping's
published `RecordScreening` by `app.gtsDeliveries`). Decided by default,
from SAP GTS's compliance management (sanctioned party list screening and
the legal control of export classifications, a delivery blocked in the
feeder system until GTS releases it), from memory, for the specialist:

- **Which deliveries are screened.** Every outbound delivery created at a
  plant an active `gts` connector names (`settings.plants`, a `wms`
  connector's settings; one active `gts` connector a plant, 409
  `integration.plant_has_gts`), screened at its creation: shipping writes
  it with `trade_compliance` `pending` in the request's transaction, and
  its creation's event (OutboundDeliveryChanged, version 1, carrying
  `trade_compliance`) queues the screening request once
  (`screening_request`, `wms_message_once`) for the connector screening
  the plant when the event is read. A delivery created before its plant
  was screened is not screened (Later: by hand). The pilot screens
  nothing (Pilot assumption above).
- **It waits for the answer.** A screened delivery's goods issue is
  refused while its screening is `pending` or `blocked` (409
  `shipping.trade_compliance_block`, naming the service's reason code),
  whether a person posts it or a WMS reports it (S2q1's confirmation is
  recorded refused). Best practice and SAP GTS's: nothing leaves the stock
  unscreened; the goods issue is where the goods leave the company, so it
  is the legal control's point. Picking is not blocked: the warehouse may
  prepare a delivery the service has not answered yet; billing follows
  the goods issue, so it waits with it.
- **The request**, message type `screening_request` schema version 1: the
  same body as a WMS's delivery (S2q), its type aside: the company, plant
  and storage location codes, the delivery's id and number, the order's
  and customer's numbers and each item's number, material number,
  quantity and unit. The parties' names and addresses are not sent (no
  customer name leaves in a message, PO 2026-11-05) and neither are the
  materials' classifications: the service holds the business partners'
  and products' master data by those numbers (SAP GTS's replicated
  business partners and classified products, from memory). A service
  that holds no master data is Later. Sent, retried and failed as a WMS
  message is.
- **The answer**, message type `screening`: its own `message_id`, the
  `outbound_delivery_id` it was sent, `result` `released` or `blocked`,
  optionally `reason_code` (1 to 40 characters, the service's own code,
  such as its list hit), and `screened_at` (RFC 3339, required: when the
  service screened). Recorded on the delivery (`status`, `reason_code`,
  `screened_at` as the service reports it) once per connector and message
  id under
  S2q1's advisory lock, through shipping as the exchange's system
  principal acting for the delivery's company, in a savepoint; the
  inbound row is `recorded`, never `posted`. The service's latest answer
  counts, by `screened_at`, not by when it is read: answers are polled
  one by one, a failed read is taken again at the next poll and two
  replicas may record two answers at once, so an answer screened no later
  than the one the delivery holds is refused under the delivery's row
  lock (409 `shipping.screening_superseded`, recorded refused), and a
  release read late cannot undo a later block. Answers are ordered to the
  microsecond the column keeps (the API shows the time to the second); a
  `screened_at` more than 5 minutes past the ERP's clock is refused
  (`shipping.invalid_screening`), so a service's bad clock cannot date a
  release in the future and supersede every later block. The other side of
  that default: a block from a service whose clock runs more than 5
  minutes fast is refused too, for good (its message id is recorded
  once), and the delivery keeps its earlier answer; the refusal is listed
  (`listGTSMessages?status=refused`, `shipping.invalid_screening`) for an
  operator to act on (the alternative, a block always taken with its time
  capped at the ERP's clock, is the product owner's to choose). While the delivery is not
  goods-issued: a later `released` releases a
  block (SAP GTS's release of a blocked document, in the service), a
  later `blocked` blocks it again, a person's release included. Refused,
  nothing recorded: a delivery the connector was not sent
  (`integration.gts_unknown_delivery`), one whose goods issue is posted
  (`shipping.goods_issued`), another result or a reason code too long
  (`shipping.invalid_screening`), and a message that is not a `screening`
  of its own id naming a delivery (`integration.wms_message_unreadable`,
  recorded as a `screening_result`); a message whose connector is no
  longer a `gts` one is a failed attempt (`integration.not_a_gts`).
- **Released by hand.** A person holding `shipping.trade_compliance.release`
  releases a `pending` or `blocked` delivery
  (`releaseOutboundDeliveryTradeComplianceBlock`, If-Match, once: 409
  `shipping.not_trade_compliance_blocked` for one not screened or released
  already), named with the time (`released_by`, and `released_by_name`
  as the person was named then, as a credit release keeps it; `released_at`), the
  service's reason code and time kept; audited
  (`shipping.outbound_delivery.release_trade_compliance_block`) and
  published. The permission is a trade compliance officer's, apart from
  posting the goods issue, and no seeded role holds it (as
  `sales.order.credit_release`). It covers what the service cannot answer:
  a request that failed for good, or a delivery queued after its
  connector was disabled, which would otherwise wait for ever. SAP GTS
  releases a block in GTS, not in the feeder system (from memory); a
  release in the ERP is the default for a service the ERP cannot reach,
  and a later answer of the service still counts. Human-only
  (`x-agent: false`), and on the demand forecasting agent's never list,
  which holds every write of deliveries (ADR-0072; added in batch 93's
  integration, its TestNever checking every delivery operation).
- **Nothing is posted**: no journal entry, no stock moved. Screening of
  sales orders, purchase orders and business partners, customs
  declarations, preference calculation and licences are Later (the
  tracker's "later: trade variants").
- **Locks** (ADR-0008). A delivery's creation reads the active `gts`
  connectors (no lock: a connector enabled at the same moment screens the
  next delivery); the queue's insert takes the connector's key share, as
  a WMS message's; an answer's record takes the advisory lock of its
  connector and message id, then the delivery's row (`FOR UPDATE`), as a
  person's pick, goods issue or release takes the delivery without the
  advisory lock; the goods issue checks the screening under the
  delivery's row lock, so an answer and a goods issue are serialised (no
  check before the lock that guards it). No two writers take two of these
  in opposite orders.
- **Read.** `GET /v1/gts-messages` (`integration.connector.read`) lists a
  trade compliance service's messages as `GET /v1/tms-messages` lists a
  transport system's; `GET /v1/outbound-deliveries/{id}` gives the
  delivery's `trade_compliance`, and `GET
  /v1/outbound-deliveries?trade_compliance_status=blocked` (or `pending`)
  finds the deliveries waiting.
- **Audit** as S2q1, `integration.wms_message.record` for a recorded
  answer; shipping's `shipping.outbound_delivery.record_screening` names
  the status before.

**Later for the trade compliance connector:** a vendor's adapter; the
parties' names and addresses and the materials' classifications in the
request; screening of sales orders, purchase orders and business
partners; a delivery sent again by hand; customs declarations,
preference calculation and licences.

### S1a2 Descriptions by language (2026-11-24)

The first item of "later: material master variants" (plan-supply-chain.md
§S1a2, lane matdesc): a material's description is its default one, and it
may have one further description per other language (SAP MAKT, one text
per material and language, from memory), Arabic for the UAE pilot.

- **Data (migrations 000484, 000485).** `materials.material` gains
  `description_language`, added with the constant default `en` (no
  rewrite; every material created before was described in English, and
  the previous version's inserts, naming none, take it) and its check
  NOT VALID, validated by 000485 (06 §6.4); it does not change
  (`material_language_fixed`, a trigger of its own, so `material_fixed`
  stays as 000435 left it). `materials.material_description` holds the
  further descriptions, removed by their mark and given back as a unit is
  (nothing is deleted, 000011); none is in the default's language
  (`material_description_not_default`), which holds without a lock on the
  material because that language never changes. The down migration
  refuses, rather than drops, a further description (a removed one too)
  and a default in another language than `en` (06 §6.4; batch 95S
  integration, `TestMaterialDescriptionDownRefused`). **Nothing is
  contracted:** `description` stays the default description's text, so
  today's field, the duplicate check, items by material (S1f) and every
  reader of the published API keep working unchanged.
- **Language tags (decided by default).** A BCP 47 tag of a language with
  an optional script and region in canonical form (`ar`, `ar-AE`,
  `zh-Hant`, `es-419`; the contract's and the database's pattern), its
  subtags known as `golang.org/x/text/language` holds the IANA registry
  (`internal/platform/langtag`, new: no helper checked tags before; the web
  workspace's `i18n` matches locales for its own pages only). A tag not
  in canonical form is refused naming it (`iw` is written `he`; 422
  `materials.unknown_language`), as is an unknown subtag. A business
  partner's ISO 639-1 `language` is such a tag. Alternative: any
  well-formed BCP 47 tag with extensions; refused as a key for a text no
  reader would ask for.
- **Reads (decided by default).** `getMaterial` and `listMaterials` take
  the query parameter `language`: the API has no `Accept-Language`
  convention (only the web workspace reads that header, for its own
  texts), and a parameter keeps a response cacheable by its URL and
  visible in the contract. The description is found by RFC 4647 §3.4
  lookup (`ar-AE`, then `ar`), else the default; `description` answers
  it, `description_language` names its language, `default_language` and
  `descriptions` (the default first, then the others by language, byte
  order) give the rest. A read without `language` is answered as before.
  Responses to `createMaterial` and `updateMaterial`, and a material
  change's `material_description`, give the default.
- **Writes (decided by default).** `createMaterial` takes
  `description_language` (`en` when absent) and `descriptions`;
  `updateMaterial` takes `descriptions`, replacing the further
  descriptions as a whole, an empty list removing them, as
  `alternative_units` does; each language once and none the default's
  (422 `materials.duplicate_language`). The change is governed as the
  other fields are (S1b): pending until approved, audited with the texts
  before and after by language, and `MaterialChangeRequested` carries
  `description_language` (a create's) and `descriptions`. The default's
  language does not change in this slice. The texts are master data, not
  personal data, so the audit records them (ADR-0079 concerns free text
  about people). The duplicate check stays on the default description.
- **Events.** MaterialChanged carries `description_language` and
  `descriptions` (the further ones), not required (ADR-0041).
- **SAP (S2o's load).** MAKT-SPRAS is mapped to a tag: SAP's
  one-character keys E, D, F, S, I, P, N, A, R, T, J and 1 (en, de, fr,
  es, it, pt, nl, ar, ru, tr, ja, zh; T002, from memory, on the
  specialist list), and a two-letter key as its ISO 639-1 code. The text
  the load picked before (English, else the first other key) stays the
  default, in its language (`und`, undetermined, with a warning, for a
  key with no tag); the material's other MAKT texts become its further
  descriptions, a key with no tag or a second key of one language left
  out with a warning. The reconciliation compares every description with
  its language. A later run does not change the descriptions of a
  material an earlier run created (the leaf's remainder).
- **Walkthrough:** step 122 (`step_material`): the bracket in Arabic, read
  in `ar`, `ar-AE` and French, the zinc-plated change carrying Arabic and
  French texts, a further English description refused; `step_migrate`
  shows the steel sheet's German MAKT text as a further description.

**Later for descriptions by language:** changing a material's default
language; documents and outputs (sales and purchasing items, e-invoices)
taking the description in their partner's language; the duplicate check
across languages; a later SAP run's new or changed descriptions of a
material an earlier run created.

### S1a3 Dimensions, weights and GTINs (2026-11-26)

The next item of "later: material master variants" (plan-supply-chain.md
§S1a3, lane matdims): each unit of measure a material is kept in carries
its dimensions, weights and GTIN, as SAP keeps them per unit in MARM
(from memory).

- **Per unit, base and alternative (decided by default).** SAP holds the
  measures per unit of measure (MARM: BRGEW, GEWEI, VOLUM, VOLEH, LAENG,
  BREIT, HOEHE, MEABM, EAN11; MARA's copy of the base unit's, with NTGEW,
  from memory), because a box of 20 weighs and measures otherwise than
  20 brackets and has a GTIN of its own (GS1's packaging levels). The
  platform does the same: `base_unit_measures` on the material and
  `measures` on each alternative unit. The net weight is kept on any
  unit, not only the base unit as SAP does: one shape for every unit,
  and a box's net weight is meaningful. Alternative: the base unit only
  (MARA); refused, as shipping and warehouse consumers need the
  packaging level's.
- **Values (decided by default).** Decimal strings above zero of up to
  ten digits and three decimals (`numeric(13,3)`; SAP's QUAN 13,3, from
  memory), never floats, so a value is stored as given and never rounded
  (a fourth decimal is a 400 of the contract, refused by the application
  for the migration's path); answered without trailing zeros
  (`trim_scale`), and a request's `2.50` compares equal to `2.5`. One
  unit per kind, as SAP's GEWEI, VOLEH and MEABM: the weights in a unit of
  mass, the volume in one of volume, the length, width and height in one
  of length (`ref.unit_of_measure.dimension`); a unit is given with a
  value and only then; the net weight is no more than the gross (SAP's
  check, from memory). No unit is added to `ref.unit_of_measure`: kg, l
  and m with three decimals hold grams, millilitres and millimetres; the
  tenant's own units are the leaf "later: units of measure variants"
  (since 2026-12-05: As built V336).
- **GTIN (decided by default).** 8, 12, 13 or 14 digits ending in the GS1
  mod 10 check digit (`internal/platform/gtin`, new: no helper checked one;
  GS1 General Specifications, from memory), stored as given and compared
  as GS1 compares them, right-justified in 14 digits, so a GTIN-12 and its
  GTIN-13 with a leading zero are one number. A GTIN names one unit of one
  material in the tenant (`unit_measure_gtin_once`, 409
  `materials.gtin_taken`), whatever that material's status: a blocked
  material still is the item its GTIN names, and GS1 does not reuse a
  GTIN for another item; a material whose create change is rejected or
  withdrawn never came to be, so its GTINs are freed: its measures are
  marked removed and its version moves, audited
  (`materials.material.release`) and published as MaterialChanged, so a
  reader holding its ETag or event sees them go. The brief's "among active materials" is read as "among
  materials that exist": a pending create holds its GTIN while it waits,
  so two requests cannot both take one. SAP makes a second EAN of a
  material a warning by default (from memory); the platform refuses,
  since a scanner or an e-invoice line resolving a GTIN must find one
  unit. Alternative: unique among active materials only; refused, a
  blocked material's GTIN would then name two items.
- **Governed (S1b).** A change of `base_unit_measures`, or of an
  alternative unit's `measures` with `alternative_units`, is an `update`
  change waiting for its approval, audited with the measures before and
  after (`base_unit_measures`, `alternative_unit_measures`). A GTIN is
  checked against other materials, and against the material's units the
  change keeps (422 `materials.duplicate_gtin`), when the change is
  requested and,
  by the unique index, when it is applied: of two changes asking for one
  GTIN, the second's approval is refused 409 `materials.gtin_taken` and
  the material stays as it was. A change replaces the measures in scope
  as a whole: those are marked removed before any is written again, so a
  GTIN moved between two units of the material in one change is never on
  two at once. **Locks (ADR-0008):** every writer takes the advisory locks
  of the GTINs it removes and writes, at once and in key order, before it
  touches any row (`lockGTINs`); the SAP run takes all its GTINs after its
  material numbers (`Migration.LockGTINs`), as a request draws its number
  before it writes its measures. Two writers taking GTINs in opposite
  orders then wait in one order instead of deadlocking
  (`TestGTINsInOppositeOrder`).
- **Data (migration 000495).** `materials.unit_measure`, one row per
  unit with measures, of the base unit or an alternative unit the
  material has (`unit_measure_of_unit`), each unit of its kind
  (`unit_measure_dimension`); the checks above in the database too. The
  previous version neither reads nor writes it; an alternative unit it
  removes takes its measures with it (`unit_conversion_measures_removed`),
  so no GTIN stays held by a unit no material has. The down migration
  refuses while any row exists, removed ones too (06 §6.4).
- **Reads.** `getMaterial` and `listMaterials` give every unit's measures
  with the units' names (`weight_unit_name`, …); `listMaterials?gtin=`
  finds the material whose unit carries a GTIN. MaterialChanged carries
  `base_unit_measures` and each alternative unit's `measures`, not
  required (ADR-0041).
- **SAP (S2o's load).** MARA's BRGEW, NTGEW, GEWEI, VOLUM, VOLEH and
  EAN11 become the base unit's, with its own MARM row's LAENG, BREIT,
  HOEHE and MEABM; each alternative unit takes its MARM row's (no net
  weight). Measures are optional master data, so what the platform
  cannot hold is left out with a warning and never holds the material
  back: a quantity of more than three decimals or ten digits, a unit that
  is none of the platform's of its kind (SAP's CM and MM were, until
  V329 made them standard), weights
  whose net is above the gross, an EAN that is no GTIN, a GTIN two units
  of the extract share (left out of both: which is right is SAP's to
  settle). Zero is SAP's none. A GTIN another material of the tenant
  carries refuses the material, as a request is refused. The
  reconciliation compares each unit's measures. A later run does not
  change the measures of a material an earlier run created (the leaf's
  remainder).
- **Walkthrough:** step 122 (`step_material`): the bracket's and the
  box's GTINs, weights, volume and size approved, the bracket found by
  its GTIN in 13 digits; a GTIN taken, a net weight above the gross and a
  wrong check digit refused.

- **With descriptions by language (S1a2) and the delivery's batches
  (S2f2)** (batch 97S integration). Descriptions and measures are fields
  of the same change: one naming the descriptions leaves every unit's
  measures, and one naming the measures leaves the descriptions, each
  recording only its own field (`TestDescriptionsAndMeasures`). A
  batch-managed material with a GTIN and weights is found by its GTIN,
  ordered, confirmed, delivered and issued from its batch as any
  batch-managed material is: nothing in the order, the delivery or the
  goods issue reads the measures yet (the material master variants'
  remainder; `TestMeasuredBatchIssued`).

**Later for dimensions, weights and GTINs:** units the tenant adds (cm,
mm, lb; As built V336 since 2026-12-05; cm and mm standard since V329) and conversion between units of one
kind; a delivery's or shipment's gross weight and volume computed from
its items' units (shipping); GTINs on documents and e-invoice lines and
the purchase order's or the sales order's item found by GTIN; GTIN types
beyond GS1's four lengths (SAP's NUMTP, internal EAN ranges); several
GTINs per unit (SAP's MEAN); a later SAP run's new or changed measures of
a material an earlier run created.

### S1a4 Material types and groups from configuration (2026-11-27)

The next item of "later: material master variants" (plan-supply-chain.md
§S1a4, lane matgroups): a material's type and group are checked against
lists the tenant configures, as SAP's material types (T134) and material
groups (T023) are customizing (from memory). No migration: the lists are
the configuration document's; the material keeps its columns and their
checks (§4).

- **The section (decided by default).** `materials.material_types` and
  `materials.material_groups`, each entry a `code` and a `name` (at most 60
  characters), each code once, as the neighbouring lists are (price
  groups, ADR-0067 §13; cost center categories, ADR-0050 §4). A
  configured type is one of the platform's six (§4), whose behaviour
  (stock, valuation by type) the platform knows: the list says which the
  tenant uses and what it calls them. A tenant's own types with their
  attributes (SAP T134's quantity and value updating, account category
  reference, number range per type, from memory) are Later. A group is a
  code of the material's form (1 to 9 capitals, digits, `-` or `_`); at
  most 1,000 groups, since the document is read whole on each material
  request. `internal/config/materials.go` holds the six types
  (`config.MaterialTypeCodes`), which the materials context now reads
  instead of a copy of its own.
- **Tier 2, operational.** The lists post nothing: they decide which type
  and group a new or changed material may take, as price groups decide a
  customer's; a name is cosmetic (tier 1). Entries are compared by code.
- **Existing materials keep working (decided by default).** A list left
  empty checks nothing, so a tenant that has configured none, and every
  material created before, keeps what it has: every platform type and any
  well-formed group. Alternative: a default type or group configured for
  every tenant; refused, it would invent a tenant's customizing and
  change the behaviour of every tenant at once. Once a list has an entry,
  a create takes only a type and a group it lists (422
  `materials.unknown_material_type`, the message naming the configured
  types; 422 `materials.unknown_material_group`, new), and so does a
  change that sets the group. A change that leaves the group as it is,
  a change of the description for one, is not checked, so a material
  created before the list keeps its group; SAP likewise keeps a material's
  group when its table changes (from memory).
- **Never removed once activated** (`config.MaterialsTransitions`), as a
  price group is: materials name them, and a list that became empty again
  would silently stop the check. Names may change and entries be added.
  Retiring a group for new materials while existing ones keep it is
  Later.
- **When it is checked.** At the request: a create, whose material is
  written pending with its type and group, and a change, whose group is
  checked when it is requested. A change requested before the list
  existed applies as approved, as a material created before it keeps its
  group: an entry once listed is never removed, so the only change of
  the answer between request and approval is a first list, which is the
  same case. The configuration is read in the request's transaction
  without the activation lock (`configuration.Settings.Hold`): an
  activation of a first list racing a create lets that create through as
  if it came first, the same outcome; no removal can race, so no write
  skew follows.
- **SAP (S2o's load).** MTART maps onto the platform's six as before
  (ROH, HALB, FERT, HAWA, NLAG, DIEN, from memory); once the configuration
  lists types or groups, a material whose mapped type or whose MATKL it
  does not list is held back with the reason (`material type "DIEN"
  (service) is not one of the configuration's material types`, `material
  group "WOOD" is not one of the configuration's material groups`), a
  quality warning, and left out of the reconciliation on SAP's side as
  every held-back material is. A material an earlier run loaded (its
  `MARA/<MATNR>` reference) is not checked against the lists: it keeps its
  type and group as a material created before them does, so a later run
  still extends it, takes over its stock and reconciles it (review round
  1; `TestMaterialListsAfterARun`). The run's target reads the lists from
  the active configuration with its other settings (`target.configure`).
  SAP's own types (Z…, from memory) mapped onto a platform type, and the
  groups' texts taken from T023T into the configuration, are Later.
- **Walkthrough:** step 122 (`step_material`): Ada configures five types
  (every one but `service`) and Maple's eleven groups through a change
  request of tier 2 that Priya approves; a service and the group WIDGETS
  are refused naming their fields. Every later step's material uses a
  configured type and group: the lane's ten, and NUTS, which batch 99S's
  integration adds for step 152's N10 nut (mrpperiod, merged beside it).

**Later for material types and groups:** a tenant's own material types
with their attributes (T134); SAP's own types mapped onto the platform's
by the load; T023T's texts loaded into the configuration; a group retired
for new materials; a hierarchy of groups; the type's and group's names on
a material's read; changing a material's type once used (§7, the leaf's
remainder).

### S1a5 A material's status at a plant (2026-11-29)

The next item of "later: material master variants" (plan-supply-chain.md
§S1a5, lane matstatus, batch 103S): a material carries a status at a
plant, one the tenant configures, that refuses new documents of the
material there, as SAP's plant-specific material status (MARC-MMSTA, valid
from MMSTD) with its per-function messages in T141 does (from memory:
specialist list). Found before building: a material had only its overall
status (`pending`, `active`, `blocked`, §7) and the plant assignment
itself; nothing per plant refused a document. Migration 000519.

- **The section (decided by default).** `materials.plant_statuses[]`,
  beside S1a4's lists: a `code` of a material group's form (1 to 9
  capitals, digits, `-` or `_`; SAP's two characters fit), a
  `description` (at most 60 characters) and, per function, `purchasing`,
  `sales` and `planning`, each `refuse` or absent; at most 100 statuses.
  Tier 2, operational, as the lists; a description is cosmetic. A status
  is never removed once activated (`config.MaterialsTransitions`), since
  plants name it; what it refuses may change, and then applies to every
  material with it at once, as a T141 entry does (from memory).
- **Refuse only (decided by default).** A warning (SAP's message type W,
  from memory) needs a warnings channel on the purchase order, the sales
  order and the run line, which none has; a status refuses or leaves a
  function alone, and `warn` is refused by the validation, so adding it
  later is additive. Goods movements are not a function of this slice:
  batch 102S changes inventory's movement files; they stay in the leaf.
- **On the plant (decided by default).** `materials.plant_data.status` and
  `.status_valid_from` (000519; `plant_data_status_check`,
  `plant_data_status_valid_from_check`): the code, checked against the
  configuration by the application as a group is (422
  `materials.unknown_plant_status` naming `plants[i].status`), and the
  day it is in force from, given only with a status (422
  `materials.invalid_plant_status` naming `plants[i].status_valid_from`),
  absent: at once. The day is the plant company's day; a check compares
  it with the company's day today (purchasing and sales) or the run's day
  (planning), never the host's.
- **Governed as the plant's other fields.** A status is set and lifted
  through `plants[]` of the material change (`MaterialPlantInput.status`,
  `.status_valid_from`), approved by the process owner as the plant's
  storage locations are (§9, S1b); the change shows it
  (`MaterialChangePlant.status`), the audit names the plants' statuses
  before and after (`plant_statuses`), MaterialChanged carries each
  plant's code and day. `plants` replaces the plants whole, but a plant
  sent without `status` keeps the status it has, with its day, so a change
  of a plant's storage locations never lifts one unseen; only `status`
  null lifts it, and that change shows the plant without a status for the
  approver (coordinator, batch 103S: an omission must not unblock). A
  valid-from day comes only with a status value. Alternative: a status that refuses applied at
  once, as a material's block is; refused for this slice, since a status
  may also lift a refusal or change what it refuses, which the approver
  should see; the material's block stays the at-once path.
- **The read.** `Material.plants[].status` (`MaterialPlantStatus`):
  the code, the active configuration's description, `valid_from` and
  `blocks` (what it refuses), so an agent or a person reads what a status
  does without the configuration.
- **The checks, through the published API.** `Material.Blocks(plant,
  function, day, lists)` and `materials.Blocking`, which reads the
  configuration and the day only when the material has a status at the
  plant. Each caller makes one check:
  - purchasing: a new purchase order stock item (created, or added by an
    order change; a stock transport order's item too) at its plant (422
    `procurement.material_blocked_at_plant` naming `items[i].plant_id`,
    `internal/procurement/plantstatus.go`, called from `usableAt`); an
    item a released order keeps is not judged.
  - sales: a new sales order item of an order with a plant, entered
    directly or added by a change (422 `sales.material_blocked_at_plant`
    naming `items[i].material_id` or `new_items[i].material_id`), and
    the items an order takes from a quotation once its plant is known
    (naming `quotation_id`); a quotation has no plant and is not judged,
    nor is an order without one.
  - planning: the run's material selection (`prepare`) leaves the
    material out as it leaves an inactive one: no line and no proposal;
    an earlier run's open proposal of it is withdrawn by the run's settle
    step as any is. Naming the material left out with its reason on the
    run is Later (it needs a run line or list of its own, and batch 101S
    changes the run's lines). Whatever its dated receipts or lot size
    (batch 103S integration, `TestPlanningRunPlantStatusDated`). A
    material refused for purchasing alone is planned as any, its weekly
    lots and their days unchanged, and its requisition proposed: the
    purchase order made of it is what the status refuses (decided by
    default; a line reason saying so is in the same Later item).
- **Locks.** A new document and the planning run read the plant status
  without a lock, as they read the material's own status: approving a
  status writes `plant_data` and reads no document, so a document that
  commits beside the approval is one made just before it, which the next
  bullet keeps. Statuses change only through a material change, which the
  material's row lock and its one pending change serialise; the SAP load's
  extension locks the material and refuses while a change is pending.
- **Documents made before keep the material (decided by default, as SAP
  checks a status when a document is created, from memory).** An open
  purchase order item is still received, returned and invoiced; an open
  sales order item is still delivered and issued; so stock already
  ordered arrives. A change of such a document keeps its items as they
  are.
- **Agents.** The replenishment agent's check reads the proposal's
  material itself (`getMaterial`) and refuses a recommendation, order or
  source_needed, on a proposal whose material's status at the run's plant
  refuses purchasing on the run's day (`ErrBlocked`): a buyer could not
  order it there. Its evaluation suite rises to version 5 with a case of
  the hinge given NP at P100 after the run proposed it: no
  recommendation. The planning run leaves a planning-refused material out
  in code. No operation is added, so no never list changes; the material
  change stays human-only (`x-agent: false`).
- **SAP.** MMSTA and MMSTD are not loaded yet (Later); the status is
  the platform's own until then. (Loaded since V335: As built V335.)
- **Walkthrough:** step 122 (`step_material`) configures NP (refusing
  purchasing) and PH (refusing all three) with the material lists; step
  123 (`step_material_governance`) gives the bracket NP at Toronto,
  approved by Priya; Ben's order of it into the main store is refused
  naming the item's plant; Mira lifts it with `status` null, Priya
  approves, and step 130
  orders the bracket as before.

**Later for a material's status at a plant:** warnings beside refusals;
a status across plants (MARA-MSTAE) and per distribution chain
(MVKE-VMSTA); requisitions, RFQs and catalog items judged by it; the
planning run naming a material it left out with the reason. Its block
of goods movements: As built V330; the SAP load taking MMSTA and MMSTD:
As built V335.

### V330 A material's plant status blocks goods movements (2026-12-05)

An item of "later: material master variants" the product owner approved
on 2026-12-02 (V330, plan-supply-chain.md §V330, lane matstatus). Found
before building: S1a5's statuses refused purchasing, sales and planning
but no goods movement; every goods movement, of whatever document, is
written by inventory's `write` or, for a purchase order's goods receipt,
its return and their reversals, `writeOrder` through `lock`.

- **The function (decided by default).** `materials.plant_statuses[]`
  gains `goods_movements` (`refuse` or absent), beside `purchasing`,
  `sales` and `planning`, tier 2 as they are; `MaterialPlantStatus.blocks`
  names `goods_movements` (an open enumeration, additive). SAP's
  counterpart is T141's inventory management message (field DBEST,
  "Message if material is used in Inventory Management"; error M7092
  "Material has status … in plant …", from the data dictionary reference
  sapdatasheet.org/abap/tabl/t141.html and help.sap.com's material status
  page, help.sap.com/saphelp_me60/helpdata/en/34/15c453f57eb44ce10000000a174cb4/content.htm:
  a plant status blocks the plant material for inventory management and
  for purchasing alike). Refuse only, as S1a5 decided: no movement has a
  warnings channel.
- **One decision for every entry point.** `movable`
  (`internal/inventory/plantstatus.go`), asked first by `write` and by
  `lock`, judges every line of a posting: its material's status at the
  line's plant, in force on the posting's day (`materials.Blocking`,
  which reads the configuration only when the material has a status
  there), refusing with 422 `inventory.material_blocked_at_plant` naming
  the material's number, the status's code and description and the
  plant's code. The entry points it covers: a person's movement
  (`createMaterialDocument`: 501, 561, 201, 551, 311, 301 and the
  transfers between stock types), a purchase order's goods receipt (101,
  `postGoodsReceipt`, also a warehouse system's reported receipt, which
  posts through it) and return to the supplier (122), an outbound
  delivery's goods issue and partial goods issue (601), a stock transport
  order's goods issue (351) and receipt, an intercompany one's 643, a
  customer's return into stock (653) and an SAP migration's initial
  entry (`TakeOver`, 561).
- **Every plant a line moves at (decided by default).** A transfer's
  receiving line is judged at its plant too, and a stock transport
  order's issue at the receiving plant's transit line: stock is not sent
  towards a plant where it may not arrive. Stock already in transit when
  a status at the receiving plant takes effect waits there until the
  status is lifted (a 351 has no reversal; SAP's M7092 refuses the
  receipt alike, from memory), unlike a material blocked as a whole
  since the issue, which is still received (S2h).
- **The posting's day (decided by default).** The status is in force from
  its valid-from day, the plant company's day; a movement is judged on
  its own posting date (the company's day today, or a goods receipt's
  posting date), so a receipt dated before the day is posted.
- **Allowed under the status (decided by default, common practice: stock
  must stay correctable).** A reversal (`reversalOf`: 102, 123, 202, 302,
  312, 502, 552, 562, 602 and the stock types' pairs reversing each
  other) takes back what was posted before; a count's differences (701,
  702) record what is there. Stock already at the plant stays valued and
  visible; nothing is revalued.
- **The SAP migration's initial entry is judged (decided by default).**
  MMSTA is not loaded (S1a5, Later), so a migrated material has no status
  at its take-over unless someone gave it one; one that has a status
  refusing movements is refused as a person's 561 is. (Since V335 the
  load gives a material SAP's status at a plant, so one SAP itself
  blocks for movements there, in force at the take-over, has its stock
  refused alike.)
- **Documents made before.** Unlike purchasing and sales, which judge a
  new item only, a status refusing goods movements refuses the receipts
  and issues of documents made before it (that is its purpose: nothing
  moves); a status that refuses purchasing alone still lets an order made
  before be received, as before.
- **Locks.** The status is read unlocked, as S1a5's checks read it: a
  movement that commits beside the status's approval is one made just
  before it. `movable` runs before the valuations and stock are locked,
  so a refused posting waits for no lock.
- **Agents.** No agent posts a goods movement: the count planning agent
  proposes counts (whose differences stay allowed) and the replenishment
  agent recommends orders (its check of purchasing is unchanged; a
  status refusing goods movements but not purchasing lets the order be
  made and refuses its receipt). Their never lists are unchanged, and no
  operation is added.
- **Walkthrough:** step 122 configures NM (refusing goods movements); step
  125 (`material_movement_status`) gives the bracket NM at Toronto from
  tomorrow, approved by Priya; Wade's issue today is posted; NM brought
  forward to today and approved, his next issue is refused naming the
  bracket, P100 and NM, and the morning's issue is reversed under it;
  the status is lifted and approved.

### V336 The tenant's own units of measure (2026-12-05)

An item of "later: units of measure variants" the product owner approved
on 2026-12-02 (V336, plan-supply-chain.md §V336, lane matstatus). Found
before building: every column naming a unit (about 35: a material's base
and alternative units and measures, documents' items, journal lines,
statistical key figures) had a foreign key to the global
`ref.unit_of_measure`, which a tenant's row cannot be in.

- **Where a tenant's unit lives (decided by default).**
  `materials.unit_of_measure` (migration 000584), tenant-scoped under
  row-level security, beside the standard list, which stays global and
  unchanged. SAP keeps units in T006, maintained per client in CUNI, with
  an ISO code (T006-ISOCODE) per unit (from memory). The materials
  context owns it, as the material master is where a unit is first
  given; the five operations (`listUnitsOfMeasure`, `createUnitOfMeasure`,
  `getUnitOfMeasure`, `updateUnitOfMeasure`, `removeUnitOfMeasure`) take
  `materials.material.read` and `.write`, and the writes are
  human-only. No event: nothing subscribes to units.
- **A code names one unit in the tenant.** A tenant's code has the
  standard units' form and is no standard unit's
  (`unit_of_measure_not_standard`) nor another of its own, a removed
  one's included (`unit_of_measure_code_once`, 409
  `materials.unit_taken`): a document's unit code is never ambiguous, now
  or in its history. A standard unit added later with a tenant's code is
  the platform's to rename first.
- **The foreign keys became triggers under the same name.** Each foreign
  key to `ref.unit_of_measure` was replaced by a trigger named `RI_` and
  its name (so it fires first among the table's AFTER triggers, where the
  foreign key's own did), running `materials.unit_known(constraint,
  column)`, which takes a standard unit
  or one of the row's tenant's own not removed and locks its row as the
  foreign key did: a standard one `FOR KEY SHARE`, the lock PostgreSQL's
  referential integrity check takes (so integration's
  TestMaterialLoadAndRequestDoNotDeadlock, which holds a unit's row to
  force its interleaving, still waits there), a tenant's `FOR SHARE`, as
  its removal is an update of `removed_at` that `KEY SHARE` would let
  pass; it raises `foreign_key_violation` under
  the old constraint's name, so every context's existing problem mapping
  (`ledger.unknown_unit`, `procurement.unknown_unit`, …) answers as
  before. A context reads the units it validates through
  `internal/platform/uom` (`Lookup`), over the view
  `ref.unit_of_measure_all` (security invoker: the standard units and the
  tenant's own not removed, retired ones flagged): materials, sales and
  controlling now do, and so does the SAP material load (batch 114 S
  integration, decided by default: `knownUnits` reads the units the
  extract's MARA and MARM name through `uom.Lookup`, so a material in a
  tenant's unit loads with its stock, batches and serial numbers; a
  unit the tenant retired holds back a material no earlier run loaded,
  "retired by the tenant", as the materials context refuses a retired
  unit given anew, and not one an earlier run loaded; a stock at a
  storage location, or of a batch there, with more decimals than the
  material's base unit allows is refused in the plan, as the initial
  entry would refuse it at load: the check reads a quantity only after
  the plain-quantity check the stock and batch plans always made, so a
  quantity that is no plain one is reported as before, whatever the
  unit; TestMaterialUnitsOfTheTenant, TestStockInTenantUnitDecimals,
  TestStockMalformedQuantities, TestMigratedBatchMaterialInTenantUnit).
  As the functions read a tenant's units under its row-level security, a
  write naming one from a session without the tenant set (a future data
  migration, a test fixture: `fixture.Env.TenantUnit`) is refused as "not
  a unit of the tenant": such a write sets each tenant's session first.
- **The dependency direction (decided by default).** Ledger,
  procurement, payables, sales, inventory, shipping, controlling and mrp
  tables now depend on two database objects of the materials schema, the
  trigger function `materials.unit_known` and, through the view, the
  table `materials.unit_of_measure`; no Go package imports materials for
  units (the lookup is a platform package, as `internal/platform/currency`
  is for currencies). The table is not in `ref`, which is global and
  without row-level security, nor in `platform`, which holds no business
  data: a unit is master data kept with the material master, as SAP keeps
  T006 with the material master's customizing (from memory). The
  functions run as erp_owner under the table's forced row-level security,
  `search_path` pinned; `unit_known` is executable by no role (a trigger's
  function needs no grant), `unit_in_use` by erp_app alone.
- **Dimension, decimals, external code (decided by default).** A unit
  measures one of the standard dimensions or none (a carton counted on
  its own: SAP's dimensionless AAAADL, from memory); its decimals, 0 to
  6, bound a quantity in it and a base quantity in a base unit of the
  tenant's (`Material.Convert`, refused as inexact, never rounded: SAP's
  T006-DECAN and ANDEC round, from memory; refusing keeps quantities
  exact, the guard rail of §5). A quantity that names no material (a
  plan line's, a statistical key figure's, a journal line's own) is not
  held to a unit's decimals: only six, as before (a gap reported to the
  product owner, 2026-12-06). The standard units keep six. Its optional
  `external_code` is its UN/ECE Recommendation 20 code (Recommendation 21's
  package types prefixed X, such as XCT for a carton; UN/CEFACT
  Recommendation No. 20, digitallibrary.un.org/record/635432; the X
  prefix from memory and a national shortlist, SFTI's units of measure
  shortlist): kept for an external format that needs one. None reads it
  yet: the outgoing e-invoice gives every line in C62 (one) and the WMS
  messages carry the ERP's own codes; a format that maps units is a later
  step, which then refuses a unit without one.
- **The referenced side held as the foreign key held it (decided by
  default, matfinish 2026-12-06).** A foreign key also refused, for every
  role, deleting or recoding a row still referenced; the triggers alone
  did not, so the owner or a migration could orphan a row. Now a
  tenant's unit is deleted only while nothing names it
  (`unit_of_measure_referenced`, raised as `foreign_key_violation`, so
  `platform.erase_tenant`, which retries a table refused so, erases it
  after the rows naming it); its code, tenant, dimension and decimals
  never change and a removed unit changes no more
  (`unit_of_measure_fixed`); a standard unit is never deleted or recoded
  (`standard_unit_fixed`: a migration retiring one drops that trigger
  knowingly), and one added takes no tenant's code (read with row
  security off, so only a role bypassing it, as a migration does, adds
  one). `unit_known` fires on a change of the row's `tenant_id` too.
  `unit_in_use` refuses (`insufficient_privilege`) for any tenant but
  the session's, as its definer reads under the session's row-level
  security and would otherwise answer "not in use" from rows it cannot
  see; a removal or delete runs at READ COMMITTED only
  (`serialization_failure` above it), where its read under the unit's row
  lock takes a fresh snapshot (PostgreSQL's own check uses a crosscheck
  snapshot for this). TestTenantUnitColumnsGuarded fails for a text
  column named like a unit in a tenant's table that carries no
  `unit_known` trigger, so a future table's author adds it. Neither list
  is truncated (`unit_of_measure_not_truncated`), as a referenced table
  was not. Cost: the check adds about 1.7 to 3 times what the foreign
  key's added per row naming a unit (inserting 50,000 to 100,000 rows,
  2026-12-06: about 3-4 µs added by the foreign key, 5-7 µs by the
  trigger on a standard unit, 9-11 µs on a tenant's); a row naming none
  pays nothing (the trigger's WHEN).
- **Retire, remove, nothing deleted (decided by default).** Code,
  dimension and decimals never change (column grants): what a document in
  the unit means stays. Retired, a unit stays where it is named and no
  material is given it anew as a base or alternative unit (422
  `materials.unit_retired`; a change keeping it is accepted). Removed
  (marked, not deleted) only while no row of the tenant names it in any
  guarded column, now or before (`unit_of_measure_in_use`, which reads
  the columns from the triggers themselves, under the unit's row lock;
  409 `materials.unit_in_use`). The in-use check scans each guarded
  table's rows of the tenant for the code, unindexed (journal lines
  included): bounded by the tenant's volume and run only on a removal,
  which is rare; an index per column is a later step if it is ever slow.
  A pending material change asking for a unit is checked again when it
  is approved (`unitsStillUsable`): its payload is no guarded column, so
  a unit removed or retired meanwhile is refused then
  (`materials.unknown_unit`, `materials.unit_retired`). At most 500 units
  per tenant, removed ones included as their codes stay taken, counted
  under a per-tenant advisory lock, so the list is answered whole.
- **Measures take a tenant's unit of their kind.** `unit_measure_of_unit`
  reads a tenant's unit's dimension too: a weight in a tenant's pound of
  mass is accepted, in a dimensionless carton refused.

### S2l2 A planned delivery time on the plant data (2026-11-30)

(plan-supply-chain.md §S2l, lane plandeliv, batch 106S; the planning
side is ADR-0084 As built S2l2.) A material's plant data carries its
planned delivery time there, `planned_delivery_days`, one to 999
calendar days or none (SAP MARC-PLIFZ, **from memory**), governed as the
plant's status is (As built S1a5): given with the plant in a creation or
a change, a change of the plant approved through the material change;
absent in a change keeps the plant's, null removes it, and the change
shows it for its approval (`MaterialChangePlant.planned_delivery_days`).
`getMaterial` gives it on the plant, `MaterialChanged` on each plant
(null for none), and a change's audit names the plants' days before and
after (`plant_planned_delivery_days`) when it changes the plants. The SAP
load's extension of a material keeps a plant's days, as it keeps its
status; the SAP load takes PLIFZ (from memory) for a plant it extends a material to
(As built V474). Only the planning run reads it.

### S1b2 Similar descriptions in the duplicate check (2026-11-29)

The first item of "later: material governance variants" (plan-supply-chain.md
§S1b2, lane matdup): a new material's create change lists, beside the
materials of its very description (§9, As built S1b), those whose
description is similar, and a person confirms the new material is none
of them before its approval. SAP MDG's duplicate check with its match
profiles is the reference (from memory). Migrations 000522 to 000524.

- **What was there.** A create change lists the materials of the same
  default description, white space and case aside, whatever their
  language and status, but a rejected or withdrawn create; such a create
  is refused (409 `materials.duplicate_description`) unless it sets
  `confirm_duplicate`; the description's advisory lock serializes two of
  one description. A GTIN names one unit of one material in the tenant
  (409 `materials.gtin_taken`, As built S1a3), a refusal rather than a
  listing, and stays so. A material has no manufacturer part number. A
  change of the description, and the SAP load's materials, are not
  checked. Unchanged.
- **Similarity by pg_trgm (decided by default).** Two descriptions are as
  similar as the share of their three-letter groups they have in common
  (pg_trgm's `similarity`, PostgreSQL's own contrib extension), which
  ignores case, punctuation and white space by construction and forgives
  a typo or a reordered word; the score is that share in whole percent,
  rounded down. pg_trgm is trusted (a database owner creates it, as
  btree_gist since 000001) and in the PostgreSQL 17 images the cells (RDS
  for PostgreSQL, which lists it among its extensions, from memory) and
  the tests run; ADR-0002 and the migrations' rules allow extensions.
  Alternative: words normalised and compared in SQL or Go without an
  extension; refused, it forgives no typo and has no index for
  similarity, so it reads every material of the tenant.
- **By language (decided by default).** The new material's default
  description is compared with other materials' descriptions in its
  language (`description_language`): their default ones and their further
  ones not removed (S1a2), each material by its most similar. The new
  material's further descriptions are not compared, as the equality check
  stays on the default description (As built S1a2); across languages is
  Later.
- **The setting (decided by default).** `materials.duplicate_check.similarity_threshold`,
  a whole percent from 30 to 100, tenant-wide as materials are (§4), tier
  2 as the material lists beside it (`materials.*`); absent, the default,
  the check is off and nothing is read beyond what S1b read. Below 30,
  pg_trgm's own default limit (`SHOW pg_trgm.similarity_threshold`: 0.3),
  descriptions sharing a word match; at 100 it still finds descriptions
  that differ only in punctuation, which the equality check does not.
- **Listed, not refused.** The change lists the materials of the same
  description first (`reason` `same_description`, `score` 100), then the
  similar ones (`similar_description`) by score, highest first, then
  number, at most 20 in all (`MaxPossibleDuplicates`), each with the
  description that matched (`matched_description`); a change listed
  before S1b2 reads as `same_description`, 100, its default description.
  A rejected or withdrawn create's material is left out, as by the
  equality check. A create whose list fills with equal descriptions
  looks for no similar ones.
- **The confirmation (decided by default).** A create change listing a
  similar material requires its material confirmed no duplicate
  (`duplicate_confirmation_required`): `POST
  /v1/material-changes/{id}:confirmNotDuplicate` (If-Match, once: 409
  `materials.nothing_to_confirm` when there is nothing, or nothing left,
  to confirm; 409 `materials.invalid_status` once decided) by its
  requester or a holder of `materials.change.approve` (403
  `materials.confirmation_not_allowed` for anyone else), keeping who and
  when (`duplicates_confirmed_by`, `_at`); until then approving its
  request is refused (409 `materials.duplicate_unconfirmed`, `Approvals.Approved`),
  rejecting or withdrawing it is not. The operation's permission is
  `materials.material.read`, which both requester and approver hold; who
  may confirm is checked by the change, since the two hold different
  permissions. Equal descriptions stay confirmed at the request
  (`confirm_duplicate`), as before, and need no second confirmation.
  Audited (`materials.change.confirm_not_duplicate`, with
  `confirmed_as` requester or approver and the number of duplicates; the
  create's audit names whether a confirmation is required) and published
  (`MaterialChangeChanged.duplicate_confirmation`: `none`, `required`,
  `confirmed`, on every step). Alternatives: refusing the create until
  confirmed, as equal descriptions are (refused: the brief and SAP MDG
  list candidates for a decision rather than block the request), or the
  approval itself as the confirmation (refused: it would not be explicit).
- **People only.** The operation is `x-agent: false`, as every material
  write: no agent creates, changes or confirms a material, and no agent's
  tools reach the material master's writes, so no never list gains it.
- **Concurrency.** While the check is on, a create takes the tenant's
  similarity lock (`pg_advisory_xact_lock` on `materials.similar:` and
  the tenant) after the description's, every request in that order, so of
  two similar materials requested at once the second waits and finds the
  first (`TestSimilarAtOnce`); off, no lock beyond S1b's. A confirmation
  locks as a decision does: the material, then the change.
- **Bounded.** GiST trigram indexes led by `tenant_id` (btree_gist): 000523
  on materials' default descriptions, 000524 on further descriptions not
  removed, by language, each built concurrently in its own migration (06
  §6.4). pg_trgm's limit is set for the transaction one percent below the
  threshold, so the index never drops a description the rounded-down
  score keeps; the candidates are scored, sorted and limited in one
  statement. At 100,000 materials of a tenant (beside another tenant's
  100,000) with deliberately repetitive descriptions, the index scan
  found 1,212 candidates in 24 ms at 70 percent and 10,318 in 69 ms at
  30 percent (lane measurement, 29 Nov 2026; no response-time budget).
  With the check off the create runs no further statement; each material
  written costs the index about 17 microseconds more.
- **Down.** 000522's refuses while a change requires a confirmation;
  000523's and 000524's drop their indexes concurrently, and 000522's
  any left before it drops the extension.

- **Integration (batch 104S).** The approval checks the change's
  confirmation as `decided` reads the change under its locks
  (`Approvals.Approved`, then `applyDecided`), not by a read before them,
  so an approval made while a confirmation is held uncommitted waits for
  it and applies the change (TestConfirmWhileApproving); a change no
  approval is needed for is applied as before (`Apply`). pg_trgm is
  created `WITH SCHEMA public`: the check names `public.similarity` and
  `OPERATOR(public.%)`, so its schema is not left to the migrating role's
  search_path; btree_gist (000001) is created without one and is used only
  through its operator classes. The migrations run as the database's
  owner (the Helm release's migrate hook with the RDS master URL), which
  creates either trusted extension; that RDS offers pg_trgm is from memory
  and a tracker leaf (review:batch104). With the check off and on, the
  equal-description refusal and `materials.gtin_taken` are as before
  (TestExactChecksWithSimilarity); a change of a material's status at a
  plant (S1a5) asks for no confirmation and its approval is not refused
  (TestPlantStatusChangeNeedsNoConfirmation); the configuration keeps
  `plant_statuses` and `duplicate_check` apart (TestSectionsApart).

**Later** (the tracker's "later: material governance variants"): the check
on a change of the description; across languages; the new material's
further descriptions compared too; a manufacturer part number on the
material and its match; match profiles with weighted fields (SAP MDG,
from memory); the SAP load's materials checked; merging duplicates.

### S2l1: suppliers' delivery performance (2026-11-24)

The replenishment agent's supplier choice by lead time and reliability
(plan-supply-chain.md §S2l, S2l1; the agent is ADR-0072 As built S2l1)
reads the suppliers' delivery performance from procurement, which
measures it in SQL from posted documents at the moment of the read,
never by a model: `GET /v1/supplier-delivery-performance`
(`getSupplierDeliveryPerformance`, `procurement.order.read`, published
in Go as `procurement.Endpoints.DeliveryPerformance`). It adds no
direction to §3: procurement reads its own orders and receipts, tenancy's
plant and partner's names, as it did. Decided by default (SAP's vendor
evaluation scores on-time delivery from the goods receipt's date against
the schedule line's delivery date, EKET-EINDT, per receipt, from memory;
the specialist list):

- **A delivery** is a goods receipt item (101) of a released or closed
  order's item of the material that no reversal (102) names, at the plant
  the order item names, or else the one the receipt's header names (an
  item without a storage location names none). A return (122) is no
  delivery and is not netted; a reversed receipt is left out whole, as
  its reversal is of the whole receipt. Each item of a receipt counts
  once: an order item delivered in two receipts is two deliveries, as
  SAP's per-receipt score counts it (from memory).
- **On time** is the receipt's posting date on or before the order
  item's delivery date (`delivery_date`, as it is at the read; a change
  of the date by an order change moves it), as the brief states it. A
  receipt whose item has no delivery date is neither on time nor late:
  `dated_receipts` counts those that have one, and the on-time share is
  of them (absent when none is).
- **Lead times** are calendar days: the planned one the item's delivery
  date less the order date, the observed one the receipt's posting date
  less the order date; each the average over the supplier's receipts (the
  planned over the dated ones), rounded half away from zero to a whole
  day by numeric's `round`, never through a float. The on-time share is a
  whole percent, rounded the same way.
- **The window** is a range of posting dates, both ends counted, by
  default the 365 days ending on the plant's company's date (its time
  zone, T72n): long enough to hold a year's seasons, short enough that an
  old supplier's record does not hide a recent change. A window that ends
  before it starts, or is longer than 1,096 days (three years, a leap day
  among them), is 400 `request.invalid_parameter`, so a read stays
  bounded. The replenishment agent's check asks for the year ending on
  its run's day (`from`, `to`), not the default, so a run reviewed on a
  later day is held to the year it was planned in (ADR-0072 As built
  S2l1).
- **Thin history.** A supplier with fewer than `min_receipts` (3)
  receipts in the window is `thin`; with 3 or more `measured`; with none
  it has no row. The agent prefers a measured supplier over a thin one or
  one with none (ADR-0072 As built S2l1): three receipts are the fewest
  from which an on-time share is more than one or two events. The
  threshold is a constant of the read, stated in every answer, so a
  consumer need not know it.
- **Answer.** Per supplier its number and name (partner's `Names`, the
  name masked as everywhere for a blocked person), in the order of the
  supplier number, then the id; `totals` sum every row (ROLLUP in the
  same statement, so the totals and the rows are one snapshot). A
  report, not paged: one row per supplier that delivered the material to
  the plant in the window; `supplier_id` narrows it to one, and the
  answer echoes it. The totals give the lead times averaged over every
  receipt too, which the rows' rounded figures cannot give. A plant that
  does not exist, an org unit that is no plant, or a plant of a company
  the caller cannot act in is 422 `request.reference_not_found`, as a
  legal entity is (`tenancy.Accessible`).
- **Indexes.** Migration 000487 indexes order items by material
  (`purchase_order_item_by_material`, which listPurchaseOrders'
  `material_id` filter uses too) and 000488 goods movements by the one
  they reverse (`goods_movement_by_reversal`, which a receipt's
  `reversed_by` uses too), both partial and built concurrently.

**Later** (the tracker's replenishment agent variants): a planned
delivery time kept as master data (SAP's info record or the material's
plant data, from memory) and the order dated back from the need by it;
a weighted supplier score with price, quantity reliability and quality.

### V354 Scrapping out of quality inspection or blocked stock (2026-12-20)

An item of "later: stock variants" the product owner approved on
2026-12-02 and released for building on 2026-12-20 (V354, lane qstock;
plan-supply-chain.md §S1c3 Later: "scrapping or issues out of quality
inspection and blocked stock (553, 555)"). Found before building:
`movement_stock` (000513, 000545) already adds a line of any stock type
to its column, and `takeStock` and `takeBatches` already refuse a line
below zero of its type naming it; only the transfers between stock types
wrote such lines, and only a 551 scrapped, out of unrestricted stock.

- **Two movement types of their own, SAP's (from memory, specialist
  list):** 553 scraps stock in quality inspection and 555 blocked stock,
  each a 551 in everything but the stock type its one line takes
  (`movementType.from`, which `checkItem` gives the line), so a cost
  center is required, the item is checked, valued and refused as a 551's
  is, a batch-managed material's line names its batch and takes that
  batch's stock of the type. Each is reversed by the type after it (554,
  556) through `reverseMaterialDocument`, the reversal giving the stock
  back into the type it left (`negated` keeps each line's type) and
  taking its own reason when the configuration gives 554 or 556 one
  (S1c5). A type per stock type, not a stock type on the 551's item,
  follows S1c3, which gave each move between types a type of its own;
  the "return" of V354 is the supplier return out of those types, V377.
- **Values (no new rule):** the line is valued as a 551's, the value the
  stock leaves at the material's price in the plant (the valuation
  counts every stock type, S1c3), posted `WA` from the class's stock
  account to its scrapping account (`config.InventoryScrapping`, SAP's
  VNG, from memory) with the item's cost center, as a 551 is.
- **Serial-managed materials** hold no stock in quality inspection or
  blocked (S1c3, S1c4 refuse it), so 553 and 555 refuse them (422
  `inventory.serial_not_supported`): `carriesSerials` is now false for
  every type that moves a stock type other than unrestricted.
- **Where scrapping counts as consumption, these do too:** the ABC
  analysis's consumption (`abcConsumes`), the count planning agent's
  (`countagent.consumes`) and the analytics' movement kind `scrapping`
  (V552) take 553 to 556 as they take 551 and 552. Reasons may be
  configured for the four (`config.ReasonMovementTypes`).
- **Database:** migration 000590 widens `material_document_movement_type_check`
  and `material_document_reversal_check` NOT VALID (000591 validates);
  000513's reversal trigger already pairs a type with the one after it.
  000590's down refuses while a 553 to 556 exists.
- **Agents:** none posts goods movements (S1c3); `createMaterialDocument`
  and `reverseMaterialDocument` stay on the count planning and demand
  agents' never lists; no operation was added.
- Tests: `TestScrappingFromStockTypes`, `TestScrappingFromStockTypesRefused`,
  `TestScrappingBatchFromStockTypes`, `TestMovementTypes`,
  `TestScrappingFromStockTypesRules` (db). Walkthrough step 125
  (`scrap_types`).

### V377 Returns to the supplier out of quality inspection or blocked stock (2026-12-20)

An item of "later: inventory posting variants" the product owner approved
on 2026-12-02 and released for building on 2026-12-20 (V377, lane qstock;
the "return" half of plan-supply-chain.md §S1c3 Later's "returns and
issues out of blocked or quality inspection stock"). It replaces S1c4's
refusal of a stock type on a return (422
`procurement.stock_type_not_allowed`, which no operation answers any
more; the value stays in the open enumeration of problem codes).

- **A return names the stock type it takes its goods out of:** a stock
  item of a return (122) may name `stock_type`, absent meaning
  unrestricted (not the material's plant's receipt default, which is a
  receipt's rule); procurement passes each stock item's type to
  inventory's published `ReturnForOrder` (`OrderReturn.StockTypes`),
  which checks it as a receipt's is (`typeFor`: one of the three, 422
  `inventory.unknown_stock_type`; a serial-managed material's unrestricted
  alone, 422 `inventory.serial_not_supported`) and takes the line out of
  that type, refused below zero of it naming it (409
  `inventory.insufficient_stock`, `takeStock`/`takeBatches`). The same
  movement type, as SAP's 122 names the stock type on the item (from
  memory); 161 belongs to returns purchase order items, not built.
- **Values (no new rule):** valued and posted exactly as a return out of
  unrestricted stock (S1e2): the valuation counts every stock type (S1c3),
  so the value the goods leave at and the GR/IR and price difference
  lines do not depend on the type. The received quantity falls and the
  return's reversal (123) negates the return's lines, each keeping its
  type, so the goods go back where they came from; the return and its
  reversal store and answer each item's type (`goods_movement_item.stock_type`,
  000530), as receipts do.
- **No migration, no operation added.** Tests:
  `TestSupplierReturnFromStockTypes`, `TestSupplierReturnFromStockTypesRefused`,
  `TestReceiptStockTypeRefused`. Walkthrough step 130
  (`stock_receipt_quality_return`).

### V356 Counts of quality inspection and blocked stock (2026-12-20)

An item of "later: stock variants" the product owner approved on
2026-12-02 and released for building on 2026-12-20 (V356, lane qstock;
plan-supply-chain.md §S1c3 Later: "counts per stock type"). Before it a
count's book was the unrestricted stock alone (S2c), so stock in quality
inspection or blocked had to be released before a year-end count.

- **An item per stock type, SAP's (from memory: a physical inventory
  item names its stock type):** each item of the create request may name
  `stock_type` (absent: unrestricted, so every existing caller, the cycle
  counting list and the count agent's included, counts as before). A
  material is named once in each type, so one document counts a
  location's unrestricted, quality inspection and blocked stock together,
  as a year-end count wants. The item's book is that type's stock as the
  document is created; a batch-managed material's items are its batches
  holding stock of that type (422 `inventory.no_batch_stock` naming the
  type when none does); a serial-managed material is counted in
  unrestricted stock alone (422 `inventory.serial_not_supported`), its
  serial numbers not being held by stock type (S1c3). An unknown type is
  422 `inventory.unknown_stock_type`.
- **Values (no new rule):** an item's difference posts as every count's
  (S2d: 701 gain, 702 loss, at the material's price in the plant, against
  the inventory difference account, within the tolerance or approved),
  its line taking the item's stock type, so that type's stock becomes the
  count; the valuation counts every type (S1c3), so the value does not
  depend on it.
- **Batches found** in a type are entered naming `stock_type` (absent:
  unrestricted): the document must count the material in that type (422
  `inventory.material_not_counted`), and the added item counts it. An
  entry of an item names no type (422 `inventory.stock_type_not_allowed`).
  A recount, on the document or by a recount document (S2d5), keeps each
  item's type, and a recount document takes all of a material's items,
  of every type as of every batch (422 `inventory.batches_together`).
- **Cycle counting stays the unrestricted stock's:** only a posted item of
  unrestricted stock is a material's last cycle count, so a count of its
  blocked stock alone leaves it due (decided by default: cycle counting
  plans the available stock, S2c2); the calendar shows an open count of a
  material in several types once.
- **One open count per material at a location stays:** the posting block
  is still the material's at the location whatever type an open item
  counts (decided by default: a count of one type of a material blocks
  its other types' movements there too, as a movement between types would
  change the book of the type counted).
- **Database:** migration 000592 adds `count_item.stock_type` (default
  unrestricted, its check NOT VALID, validated by 000593), and widens
  `count_item_material_once`, `count_item_one_open` and
  `count_recount_paired` by it; the down refuses while an item counts
  another type. The audit's items, the API's items and
  PhysicalInventoryRecountRequested's items name the type (added within
  v1). No operation added.
- Tests: `TestCountByStockType`, `TestCountByStockTypeRefused`,
  `TestCountBatchByStockType`, `TestCountStockTypeRules` and
  `TestCountStockTypeDownRefused` (db). Walkthrough step 141
  (`count_stock_types`).

### V358 The cutover takes over quality inspection and blocked stock (2026-12-20)

An item of "later: stock variants" the product owner approved on
2026-12-02 and released for building on 2026-12-20 (V358, lane qstock;
plan-supply-chain.md §S1c3 Later: "the SAP cutover's INSME and SPEME").
Before it a run refused a valuation whose stock (MBEW LBKUM) was not the
sum of its storage locations' unrestricted stock (S2p), so such stock had
to be moved to unrestricted in SAP before the cutover.

- **Extract (field names from memory, for the SAP specialist):** MARD
  gains INSME (stock in quality inspection) and SPEME (blocked stock),
  MCHB CINSM and CSPEM, each a plain decimal, empty for none. Restricted
  stock, stock in transfer and returns (EINME, UMLME, RETME; CEINM,
  CUMLM, CRETM) are still not extracted, so a stock holding them is still
  refused: LBKUM must be the sum of LABST, INSME and SPEME.
- **Taken into the same types:** a storage location's stock of each type
  is an item of the material's one initial entry (561) naming the type
  (`inventory.TakeOverItem.StockType`, unrestricted when empty), its line
  carrying it, so the stock lands in `quality_inspection` and `blocked`
  as S1c3 holds them. Decided by default: one 561 with typed items rather
  than SAP's 563 and 565 (from memory, SAP's initial entries into quality
  inspection and blocked stock), which the platform does not have; the
  movement type does not decide the value or the account.
- **Values (no new rule):** MBEW's value (SALK3) is the value of all of
  LBKUM, every type included, as the platform's valuation counts every
  type (S1c3); so at a moving price each location's stock of a type, or
  each batch's stock of a type, is its share of SALK3 by quantity, and
  at a standard price the quantity at the price, as S2p and S2f5 value
  the unrestricted stock. The entry posts the class's stock account
  against its initial entry account as before.
- **Batches:** a batch's stock of a type at a storage location is an item
  naming the batch and the type; the batches' stock of each type must add
  up to the location's (MCHB CINSM to MARD INSME, CSPEM to SPEME) or the
  material is held back, a warning, as for unrestricted stock (S2f5).
- **Serial numbers:** a serial-managed material holding stock in quality
  inspection or blocked stock is held back, a warning: its units are
  held in unrestricted stock alone (S1c3, `typeFor`), which the take-over
  checks as well (422 `inventory.serial_not_supported`, and
  `inventory.unknown_stock_type` for a type none of the three).
- **Reconciliation:** `inventory.HeldStock` reads each location's stock
  in quality inspection and blocked stock beside its unrestricted stock,
  and a batch's stock by type (`HeldBatch.StockType`); the stock text
  names each type ("0001 5 in quality inspection", "0001 2 blocked"), and
  the batch stock check keys a batch's stock of a type by
  `<BWKEY>/<MATNR>/<LGORT>/<CHARG>` followed by the type unless
  unrestricted. Both sides' locations are listed in text order.
- No migration, no contract change, no operation added.
- Tests: `TestStockTypesPlanned`, `TestStockTypesRefused`,
  `TestBatchStockTypesPlanned`, `TestBatchStockTypesHeldBack`,
  `TestSerialStockTypesHeldBack`, `TestHeldStockTypesText`,
  `TestMigratedStockTypes` (integration), `TestTakeOverStockTypes`,
  `TestTakeOverStockTypesRefused` (inventory). Walkthrough step 3's
  go-live run (`migrated_stock_types`).

### V376 A return to the supplier at its goods receipt's value (2026-12-20)

An item of "later: inventory posting variants" the product owner approved
on 2026-12-02 and released for building on 2026-12-20 (V376, lane retval;
S1e2's Later: "a return naming the receipt (material document) it returns
rather than the order item, at that receipt's value"). Before it a return
(122) left the stock at what the stock held the goods at (S1e2's issue),
so a moving-priced material whose price had moved since its receipt was
returned at today's price, the rest of GR/IR's order price going to the
price difference account, which S1e2 listed for the specialist.

- **A return's stock item may name the goods receipt item it gives goods
  back of** (`returned_receipt`: the goods receipt's id and item number;
  SAP's 122 with reference to the material document in MIGO, from
  memory): an item of a goods receipt (101) of the same order item that
  moved its stock (422 `procurement.invalid_returned_receipt`: none, of
  another order item, a return, or one a migration run recorded), not
  reversed (409 `procurement.returned_receipt_reversed`), giving back with
  the returns that named it before, net of their reversals, and the items
  before it in the same return, no more than it received (409
  `procurement.return_exceeds_goods_receipt`). A receipt (101) and an item
  that is no stock item name none (422
  `procurement.returned_receipt_not_allowed`). Not naming one keeps S1e2's
  rule: the field is optional, so nothing a consumer posts today changes.
- **Values: the receipt's value, the common practice (for the
  specialist).** The item's goods leave the stock at their share by
  quantity of what the receipt's material document line was valued at (its
  stock amount and price difference together: what GR/IR took), the
  returns naming the receipt taking theirs in turn, each share rounded half
  away from zero once, so that returns of the whole receipt take back
  exactly the line's value (`inventory.receiptWorth`, `share`, as S2b4's
  `issuedCosts` shares a goods issue's cost). A return reversed after a
  later one was posted gives back what it took, which may differ by a
  minor unit from the share its quantity takes next, so the returns after
  it may take a minor unit more or less in all, which the price
  difference account takes (decided by default; `TestShare`). At a **moving price** the stock gives up that
  value and the price follows (ADR-0082 §8's moving price, the value per
  price unit of the stock left); GR/IR is debited at the order item's
  valuation price as before, so a return at its receipt's price leaves no
  price difference. Where the stock cannot absorb it the goods leave as
  without it (S1e2), the rest to the class's price difference account: a
  return of the whole stock left gives up its whole value, and one whose
  receipt value is not less than the stock's value (the stock revalued
  down since) would leave stock worth nothing, so it is valued as any
  issue. At a **standard price** the stock leaves at the price, as every
  movement of a standard-priced material does (S1d), and GR/IR's order
  price beyond it goes to the price difference account: naming the receipt
  changes nothing there. SAP values a 122 with reference at the receipt's
  value and posts what the stock does not cover as a price difference
  (from memory; specialist list).
- **The reversal (123)** names the receipt as its return did and puts the
  goods back at what the return took out (S1e2's `reversedLines`); the
  items naming a receipt item add up to what is still returned of it.
- **A goods receipt is not reversed (102) while returns naming it still
  take goods back of it** (409 `procurement.goods_receipt_returned`): the
  goods left at its value, which the reversal would take again; the
  returns' reversals come first. Decided by default.
- **Database** (migrations 000621, 000622; 03 §3.9):
  `goods_movement_item.receipt_movement_id` and `receipt_item_no`, both or
  neither (`goods_movement_item_receipt_pair`), a foreign key to the
  named item (`goods_movement_item_receipt_fkey`), and the trigger
  `goods_movement_item_returned_receipt`: only a 122 or 123 names a
  receipt item, of a 101 of its own order item, and the items naming it
  move between nothing and what it received, serialized by the order
  item's lock `check_receipt` takes first. 000621's down refuses while a
  return names a receipt.
- **Contract:** `GoodsReceiptItemInput.returned_receipt`
  (`ReturnedGoodsReceiptInput`), `GoodsReceiptItem.returned_receipt`
  (`ReturnedGoodsReceipt`, with the receipt's `document_number` beside its
  id), and GoodsReturned's and GoodsReceiptReversed's items'
  `returned_receipt`, added within v1. No operation added.
- **Locks:** as S1e2's: the order items, then the valuations, stock, ranges
  and the ledger's locks. The receipt's material document is insert-only
  and read without a lock; the returns naming a receipt item are read
  under its order item's lock, which every return, reversal and receipt of
  it takes first.
- Tests: `TestSupplierReturnAtReceiptValue`,
  `TestSupplierReturnAtReceiptValueEdges`,
  `TestSupplierReturnAtReceiptValueRefused`,
  `TestSupplierReturnAtReceiptValueDatabaseFailures`, `TestShare`,
  `TestReturnsNameTheirReceipt` and `TestReturnsNameTheirReceiptDownRefused`
  (db). Walkthrough step 130 (`stock_receipt_named_return`).

### V381 The delivery completed indicator set by hand (2026-12-21)

The approved variant V381 (product owner 2026-12-02, 2026-12-20; S1e3's
Later): a buyer sets a released order item delivery completed by hand
when the supplier will not deliver the rest, and may take the setting
off again. No valuation or price rule is involved: nothing is posted.

- **Operation** `setPurchaseOrderItemDeliveryCompleted`
  (`POST /v1/purchase-orders/{id}/items/{item_no}:setDeliveryCompleted`,
  `{"delivery_completed": true|false}`, If-Match on the order's version;
  one operation added). Permission `procurement.order.release`, the
  buyer's who releases and closes the order (decided by default: the
  setting closes part of what the release committed); `x-agent: false`,
  as every write of a purchase order.
- **What it changes**: set, the item is `delivery_completed` whatever was
  received (SAP's EKPO-ELIKZ set in ME22N, from memory), its
  `open_quantity` 0, and the planning run's open receipts
  (`OpenReceipts`) leave its rest out, as an item received within its
  under-delivery tolerance (S1e3); the order is `delivery_completed` when
  every item is. Taken off, the item is complete again only as its
  receipts make it. The item shows the setting
  (`delivery_completed_by_hand`) beside the derived flag.
- **What it does not change** (as S1e3, decided by default): receipts
  are still taken in up to the over-delivery tolerance (SAP warns but
  takes them, from memory), so a late delivery the buyer accepts is not
  refused; invoice verification still compares with what was received;
  the order stays `released` until the buyer closes it; a reversal or a
  return does not take the setting off (a person's setting stands until a
  person changes it, unlike the derived completion).
- **Refusals**: an order not released (409 `procurement.invalid_status`;
  a draft's item is changed by the draft's update, a closed or cancelled
  order expects nothing); an item the order does not have (404); a
  setting that changes nothing (409
  `procurement.delivery_completed_unchanged`, decided by default so a
  repeated call is not audited twice; an idempotency key replays); an
  intercompany order's item (409
  `procurement.intercompany_delivery_completed`, decided by default,
  review round 1): the supplying plant's planning counts the whole order
  as its demand (`IntercompanyDue`) and its goods issue ships it whole, so
  a setting would plan the rest on both sides before the issue, and leave
  goods in transit unplanned after it. A released intercompany order is
  not changed either (`procurement.intercompany_order_change`): before
  its goods issue the buyer closes it, which leaves it out of both
  plants' planning; after it, what was issued is received. The indicator
  on an intercompany order is Later.
- **An order change** (decided by default, review round 1): one that
  removes an item takes its setting off (a setting row of its own,
  written with the change's audit record), so an item added back under
  its number is a new item, not completed by the old one's setting; one
  that raises an item's quantity keeps the setting, its open quantity
  still 0 (the buyer takes it off).
- **The warehouse system is not told** of a setting: expected receipts
  are sent at the release only (`queueOrder`), as for an order change
  (Later).
- **Database** (migration 000626; 03 §3.9):
  `procurement.purchase_order_item_completion`, insert-only, each setting
  numbered after the one before and changing it
  (`purchase_order_item_completion_changes`); the order's read takes the
  latest. Its down refuses while a setting exists.
- **Locks**: the order's row lock (`loadOrder`, FOR UPDATE, ADR-0008),
  which every change and close of it takes, so settings of one order are
  serialized and numbered without a gap. A receipt locks the order's
  items (`lockItems`); the setting's insert takes a key share lock on its
  item through `purchase_order_item_completion_item_fkey`, so the two are
  serialized too.
- **Audit and event**: `procurement.purchase_order.item_delivery_completed`
  and PurchaseOrderItemDeliveryCompleted (asyncapi, not a webhook event),
  in the request's transaction (ADR-0007, ADR-0011).
- Tests: `TestDeliveryCompletedByHand`,
  `TestDeliveryCompletedByHandFailures`,
  `TestPlanningRunUnderDeliveryTolerance` (mrp, extended),
  `TestItemCompletionSettings`, `TestItemCompletionDownRefused` (db).
  Walkthrough step 130 (`stock_receipt_completed_by_hand`).
- **Later**: the liquidity forecast leaving out a completed item's rest
  (as S1e3's Later); a web screen's button.

### V445 Planned receipts in the availability check (2026-12-21)

An item of "later: ATP variants" the product owner approved on
2026-12-02 and released for building on 2026-12-20 (V445, lane mrp;
plan-supply-chain.md §S2j, Later: "planned receipts"). Before it the
check counted the plant's stock alone (S2j), so an order could be
promised nothing although a purchase order would bring the goods before
its requested date. Decided by default, for the product owner's review
(SAP's checking rule, which names the receipt elements an availability
check includes, purchase orders among them, and its cumulative ATP,
**from memory**, for the SAP specialist):

- **Off by default, per company**: the configuration's
  `companies[].availability.planned_receipts` (tier 2, operational, as
  `later_confirmation` is: it posts nothing and decides what new
  confirmations promise). Off, every answer is as before; a company
  turns it on when its buyers' dates can be relied on.
- **What counts**: what the plant's purchase orders not closed or
  cancelled still have to receive of the material, draft, pending and
  released alike, as the planning run counts them (ADR-0084 §2; the
  query is the planning run's, `procurement.Orders.OpenReceipts`, shared
  as `openItemsSQL`), due on or before the date the check is for: each
  item by its delivery date, else its order's date, overdue ones
  included. The date is the day the sales order's item is asked for, its
  own or its order's requested delivery date (V253, ADR-0067 As built
  V253; review:batch145), or the company's date today for one asked for
  no date (S2j2 reads no date as today): the receipts are read once per
  such day, and an item counts those due by its own day beside what is
  left of the stock, so one asked for sooner than its order's other items
  never counts a receipt due only for them. A receipt due later is not
  counted: what is confirmed is available on the requested date. An intercompany order the plant
  receives is a purchase order (S2h) and counts, as in the planning
  run. Requisitions and stock transport orders within the company
  (`TransportReceipts`) are not counted (the item names purchase orders;
  Later). A receipt in a unit the material no longer has is not
  counted.
- **How it counts** (cumulative, never more than is there): the
  receipts are added to the stock, and what every other confirmed order
  promised and has not delivered is taken off, whatever its date, as
  S2j counts promises. An order asked for sooner therefore gets nothing
  that an order asked for later was promised out of the stock, even
  where the later order could have waited for the receipt (SAP's
  backward consumption of later receipts, from memory, which would give
  it more): the check can promise less than the cumulative ATP, never
  more, so at the check every promise is covered by stock and receipts
  due by its date. Everything after the count is S2j-S2j5's: the lead time, a later
  schedule line and a kept promise work on what the stock and receipts
  reach.
- **A delivery still takes stock, whenever it is made**: a goods issue
  needs the stock, so an item confirmed on a receipt is delivered from
  stock (normally once the goods receipt is posted). A delivery is not
  checked against other orders' promises (S2j): an order confirmed on a
  later receipt can be delivered early from stock that an order asked
  for sooner was promised, leaving that promise short until the receipt
  arrives, as an order confirmed on S2j2's lead time already can (found
  in review). Holding a receipt-backed confirmation back from delivery
  until its date, or checking deliveries against promises, is Later
  (review:V445). A buyer who moves or cancels the purchase order
  afterwards leaves the promise as it is: a recheck when a receipt moves
  is back-order processing (Later).
- **Locks** (ADR-0008): `procurement.Orders.ReceiptsDueBy` takes a share
  lock on each purchase order item it counts (`FOR SHARE OF i SKIP
  LOCKED`, in the order a goods receipt's `lockItems` takes its locks,
  order and item number) and counts only the items it locked; the check
  reads it after the promises and before the stock, under the materials'
  advisory locks. A goods receipt, its reversal or a return to the
  supplier of a counted item waits for the check's transaction, so its
  stock cannot be counted both as a receipt and as stock; one already
  in flight holds its item, which `SKIP LOCKED` leaves out uncounted, so
  the check never waits for a writer of purchase orders and no cycle can
  form (the writer never waits for a sales lock); a receipt whose item
  was not counted and that is posted before the stock is read counts as
  stock once. Leaving a held item out promises less for that moment,
  never more. Two checks share the locks (`FOR SHARE`) and are
  serialized by the materials' advisory locks as before.
- Audited in the confirmation's and the change's `availability` detail:
  each item checked where the company counts receipts names
  `planned_receipts` (the quantity counted for its material, in the base
  unit, and the day the receipts are due by). No migration, no new
  operation, event, permission or problem code; `confirmSalesOrder`'s
  description says what is counted.
- Tests: `TestConfirmationOnPlannedReceipts`, `TestPlannedReceiptsOff`,
  `TestPlannedReceiptsHeld` (a goods receipt's lock waits for the check;
  an item held by one is not counted), `TestRaiseCountsPlannedReceipts`
  (a raised quantity's check, a purchase order in boxes counted in the
  base unit), `TestPlannedReceiptsDatabaseFailures` (shipping);
  `TestPlannedReceiptsCompletedByHand` (shipping, batch 144's cross
  check: an item set delivery completed by hand, V381, is no planned
  receipt, as for the planning run); `TestPublishedReadsOutsideARequest`
  (mrp); the setting's default and tier in `TestInventoryAccounts`
  (config). Walkthrough
  `step_atp_receipts` (step 200): Maple counts planned receipts; an order
  of 60 brackets asked for in two weeks is confirmed 50 on a purchase
  order due in ten days, one asked for in five days none.
- Left in the tracker's "later: ATP variants": a later schedule line on
  a receipt's day (a confirmation on the date a receipt arrives rather
  than the lead time's end), requisitions and stock transport orders as
  receipts, back-order processing when a receipt moves, beside the items
  left before.

### V373 Write-down of inventories to net realisable value, slice 1: values and a computed run (2026-12-21)

An item of "later: valuation variants" (the lowest value principle) the
product owner approved on 2026-12-02 and decided on 2026-12-21 (PO
2026-12-21: "approved, raise the ceiling and proceed with all seven
recommendations"; V373, lane nrv). **The decision is the product
owner's:** an IAS 2 year-end run, item by item (material and valuation
area), comparing the carrying value with a net realisable value a person
enters or loads per item; the write-down posts to an inventory allowance
account against expense; the material's price and stock value are NOT
touched; the next run reverses the previous allowance and posts the new
one. This slice builds the values and a computed run; posting and the
reversal are slice 2. **The IAS 2 paragraphs below are cited from
memory and are to be confirmed by the accounting specialist:** ¶6 (net
realisable value is the estimated selling price in the ordinary course
of business less the estimated costs of completion and the estimated
costs necessary to make the sale), ¶9 (inventories are measured at the
lower of cost and net realisable value), ¶29 (written down item by item,
or by groups of similar items), ¶33 (a new assessment at each subsequent
period end).

- **An item is a valuation:** a material in a plant, the valuation area
  (§7). Its net realisable value is entered per the valuation's price unit
  of the base unit in its company's currency, as its price is, for a key
  date (`inventory.net_realizable_value`, migration 000660), never derived
  by the system: estimating the selling price and the costs to sell is the
  person's (PO 2026-12-21). `POST /v1/net-realizable-values`
  (`loadNetRealizableValues`, `inventory.valuation.write`, human-only)
  enters one item or up to 1,000 at once, so a value is entered and a
  list is loaded by the same operation; every item is checked first and
  any wrong one refuses the whole load naming each field (422
  `inventory.nrv_load_invalid`, at most 100 fields, as a plan batch names
  its lines): the material and plant of a valuation of a company the
  caller may act in, the company's currency, not negative, the currency's
  decimals, each item once. A value entered again replaces the item's
  value for the key date at a new version; one given unchanged is left at
  its version and not audited. Values are kept, never deleted (04 §4.3).
  `GET /v1/net-realizable-values` lists them by key date, company,
  material and plant (`inventory.valuation.read`).
- **The carrying value is the stock's value as at the end of the key
  date** (decided by default, following ADR-0044 As built V549): the
  valuation's quantity and value now less what its material documents'
  lines posted after the key date moved and what its price changes and
  invoice differences posted after it added; documents created before the
  valuation, which it never held (S1c), are left out. So a run computed in
  January for 31 December values the stock as it stood that evening, not
  as later receipts and issues left it. The carrying value is the
  valuation's whole stock, every stock type (S1c3) and stock in transit
  (S2h) included, as the stock account carries it.
- **A run** (`POST /v1/net-realizable-value-runs`, `createNetRealizableValueRun`,
  `inventory.valuation.write`, human-only) is of one company the caller
  may act in (422 `request.reference_not_found`) and a key date not after
  the company's date today (422 `inventory.nrv_key_date_invalid`: a value
  as at a day to come is not a carrying value yet). Decided by default:
  any such day, not only a fiscal year's last, as IAS 2 ¶33 asks a new
  assessment at every period end and interim reports (IAS 34) measure
  inventories the same way; the year end is the run the product owner
  named. A line for each of the company's valuations with stock as at the
  key date, in the order they were created; the net realisable value of
  the line's stock is its quantity at the value per price unit, rounded
  half away from zero once (as `valuation_standard_value` values a
  standard-priced stock), and its write-down is what the carrying value
  exceeds it by, zero when it does not (IAS 2 ¶9: the lower of the two).
  **An item without a value is not written down** and is counted
  (`without_value`): a valuation the person gave no value is taken as
  worth its cost, as nothing says otherwise (decided by default; the
  person sees the count and the lines). A company with no stock as at the
  key date had nothing to compute (422 `inventory.nrv_nothing_to_value`),
  withdrawn by slice 2: it gets a run of no lines, which releases the
  allowance when posted;
  a value beyond the range of an amount is 422 `inventory.amount_too_large`.
  **Stock at a price of zero** (a moving average may be zero) is computed
  and worth nothing, and so may a whole run be. **Stock worth less than
  nothing as at the key date** is kept as a line with its negative
  carrying value, is not written down, and is counted (`negative_value`)
  for the person to look into (decided by default): an invoice's price
  difference posted on a day before the key date to stock received after
  it can leave one so (V549: a revaluation applies to the stock as it
  is). Refusing the run instead would block the company's run for that
  key date for good, as no correction can be dated on or before a past
  key date (a price change posts on the company's today); a write-down
  needs a positive carrying value above the net realisable value, so
  none is due on such a line. The run's carrying value is the sum of its
  lines', of any sign.
  The run keeps its lines and totals as computed (`inventory.nrv_run`,
  `inventory.nrv_run_line`, insert-only in this slice) and is audited
  (`inventory.nrv_run.create`); it changes no valuation and posts nothing,
  so the material's price and stock value stay as they are (PO
  2026-12-21). `GET /v1/net-realizable-value-runs` lists runs the latest
  first, `GET /v1/net-realizable-value-runs/{id}` reads one and
  `GET /v1/net-realizable-value-runs/{id}/lines` its lines in order,
  filtered to those written down or not.
- **Groups of similar items** (IAS 2 ¶29's alternative) are not built:
  the product owner decided item by item.
- **Locks.** A load locks the values it may change in the valuations'
  order before it writes them (`FOR UPDATE`, then an insert that updates
  on conflict, in the same order), so two loads of the same items wait for
  each other; it locks no valuation, so it never waits on a goods movement.
  A run reads the stock as at the key date in one statement, one snapshot,
  and locks nothing: it writes only its own rows.
- Six operations added (`loadNetRealizableValues`, `listNetRealizableValues`,
  `createNetRealizableValueRun`, `listNetRealizableValueRuns`,
  `getNetRealizableValueRun`, `listNetRealizableValueRunLines`), no event.
- Tests: `TestNetRealizableValues`, `TestNetRealizableValuesRefused`,
  `TestNetRealizableValueRun`, `TestNetRealizableValueRunAsAt` (a price
  change after the key date, a document older than its valuation, stock
  worth nothing and less than nothing), `TestNetRealizableValueRunsListed`,
  `TestNetRealizableValueRunRefused`, `TestNetRealizableValueDatabaseFailures`,
  `TestNRVTotalBeyondRange` (inventory); `TestNetRealizableValueRules`,
  `TestNetRealizableValueDownRefused` (db). Walkthrough step 210
  (`step_nrv`).

### V373 Write-down of inventories to net realisable value, slice 2: posting and reversal (2026-12-23)

The second slice of the product owner's decision of 2026-12-21 (PO
2026-12-21): the write-down posts to an inventory allowance account
against expense, the material's price and stock value untouched, and the
next run reverses the previous allowance and posts the new one. IAS 2
¶34 (a write-down an expense of the period it occurs in, its reversal
recognised as a reduction of the expense) is cited from memory, **to be
confirmed by the specialist**.

- **Accounts.** A valuation class gains two account kinds,
  `write_down` (an expense) and `write_down_allowance` (an asset: the
  stock's contra account, which carries a credit balance), in
  `companies[].account_determination.inventory[]` and as the keys
  `inventory_write_down:<class>` and `inventory_write_down_allowance:<class>`
  (migrations 000661, 000662 widen and validate
  `account_determination_key_check`). Both are automatic accounts, as the
  class's others are: nothing posts to them by hand. A class lacking one
  refuses the post (422 `inventory.no_inventory_account`), as a movement
  does. The allowance's account type, an asset, is **decided by default**
  (SAP keeps it as a G/L adjustment to stock outside the material ledger,
  from memory); the specialist confirms it.
- **Posting.** `POST /v1/net-realizable-value-runs/{id}:post` at the
  run's version (`If-Match`) posts one journal entry on the run's key date
  (document date and posting date; document type SA, decided by default:
  it is a general G/L adjustment, not a goods movement or a price change),
  each valuation class with a write-down debiting its write-down account
  and crediting its allowance by the class's write-down, in class order.
  A run writing nothing down posts no entry and is posted still: it
  replaces the run in force all the same. The run becomes `posted`, its
  version moves on, and it names who posted it, when and its entry.
- **Reverse and re-post.** The company's run in force (its one `posted`
  run, read `FOR UPDATE`) is reversed in the same transaction: its entry,
  if it had one, through the ledger's reversal on the **new run's key
  date** (decided by default: the allowance on the books on any day is
  the latest run's, and a period between the two key dates keeps the
  earlier allowance), and the run marked `reversed`, naming the run that
  reversed it and the reversal. A run as at a key date before the run in
  force's is refused (409 `inventory.nrv_run_out_of_order`): the
  allowance is never set back to an earlier year's; one as at the same
  key date replaces it (a correction of the same year-end). A posted run
  is not posted again (409 `inventory.nrv_run_not_computed`). There is no
  separate reversal operation (decided by default): the allowance is
  released by posting a run that writes nothing down. **A company with no
  stock as at the key date gets a run of no lines** (`line_count` 0,
  000661 widening `nrv_run_line_count_check`; slice 1's 422
  `inventory.nrv_nothing_to_value` withdrawn, decided by default), so a
  company that sold or scrapped all its stock releases its allowance by
  computing and posting that run, as a company whose items carry no
  write-down does. The posted run names the run it replaced
  (`replaced_run_id`, read through `nrv_run_by_reversed_by`). Two runs of a company
  posted at once: the second's update waits on `nrv_run_posted_once` (a
  partial unique index) and fails once the first commits and is answered 409
  `inventory.nrv_run_posted_meanwhile`; it is posted again.
- **Locks.** The run, then the run in force, `FOR UPDATE`, then the
  ledger's own locks; the caller's version is checked on the locked run,
  and the database trigger moves each run one version at a time.
- **The entry is the run's.** The ledger refuses a manual reversal of the
  SA entry (409 `ledger.entry_owned_elsewhere`), naming the run and the
  way its allowance is reversed: posting the company's next run.
- **Audit, no event.** `inventory.nrv_run.post` names the entry and the
  run replaced, `inventory.nrv_run.reverse` the run that reversed it and
  the reversal; the ledger's entries publish what the ledger publishes. No
  inventory event: nothing consumes one yet.
- One operation added (`postNetRealizableValueRun`).
- Tests: `TestNetRealizableValueRunPosted`, `TestNetRealizableValueRunPostRefused`,
  `TestNetRealizableValuePostDatabaseFailures`, `TestNRVPostedMeanwhile`
  (inventory); `TestNRVPostingRules`, `TestNRVPostingDownRefused`,
  `TestInventoryKeys`, `TestDownsRevert` (db); `TestInventoryAccounts`
  (config); `TestReversalBelongsToTheOwner`'s inventory SA row (ledger). Walkthrough
  step 210 (`step_nrv`) posts the run, then a second, which reverses the
  first; Maple's class 3100 names 5199 (write-down) and 1418 (allowance).

### V342 Mass changes of materials (2026-12-21)

An item of "later: material master variants" the product owner approved
on 2026-12-02 and released on 2026-12-20 (V342, lane matmaster). SAP
changes many materials at once with MM17 (mass maintenance), and SAP MDG
governs such a change as one change request for many objects under one
approval (both from memory). Here a planner changed materials one by one,
each with its own approval request.

- **What a mass change sets (decided by default).** The same material
  group, the same status at one plant (with its valid-from day, or none,
  removing it), or both, on up to 500 materials
  (`materials.MaxMassMaterials`: a planner's selection of a group or a
  plant's range, and what one transaction locks and writes). These are
  the fields a range decision changes together. Descriptions, units and
  measures are a material's own and stay single changes. A price is a
  valuation's (S1d) and not changed here: a mass price change revalues
  stock and posts, a money rule (listed for the product owner). A block
  or unblock of many materials stays per material (backlog).
- **Governed as a single change is.** `POST /v1/material-mass-changes`
  (`createMaterialMassChange`, `materials.material.write`, human-only)
  checks the fields once, as `updateMaterial` does. It then locks each
  material in id order (ADR-0008: two mass changes of the same materials
  take their locks in one order) and checks each as `updateMaterial`
  checks a change of it. A refusal names the material by its index:
  `material_ids[i]` as the field of an unknown material
  (`request.reference_not_found`), or leading the detail of a pending
  one, one with a pending change, or one not at the plant
  (`materials.not_at_plant`). The plant's other fields and the
  material's other plants are kept (`PlantInput`'s Keep fields). A
  material already as asked is left out and listed in `unchanged`; when
  every one is, it is refused (422 `materials.nothing_to_change`). The
  request is all or nothing otherwise, as a single request is.
- **One approval, a change per material.** Each material it changes gets
  a pending `update` material change naming it (`mass_change_id`), as
  `updateMaterial` opens one, so that the material takes no other change
  but a block meanwhile (`material_change_one_pending`) and its history
  reads as before. One approval request of the new object type
  `material_mass_change` decides them all. It is decided by
  `materials.change.approve` and the role `process_owner`, as a single
  change is. Approved, each change is applied to its material as it is
  then; rejected or withdrawn, each is closed alike. The decision locks
  the materials in id order, then the mass change, then each change:
  material before change, as everywhere (ADR-0008).
- **Records and events.** `materials.material_mass_change` (migration
  000664), numbered `MM` and eight digits. Its request and decision are
  audited (`materials.mass_change.request`, `.apply`, `.reject`,
  `.cancel`). It publishes no event of its own: each material change
  publishes MaterialChangeChanged, and each material changed publishes
  MaterialChanged. Those are what consumers act on, and a new event would
  repeat them. MaterialChangeChanged gains `mass_change_id` (additive,
  ADR-0041), so a consumer finds the approval request that decides a
  member change, whose own `workflow_request_id` stays null.
- **Known limits (listed).** Each member is checked as its single change
  is, over all of its plants in the caller's companies: a material whose
  other plant no longer passes the plant checks (a storage location
  deactivated since) refuses the request, as its single change would.
  The approval applies up to 500 members in one request; no budget test
  measures it at the ceiling yet (backlog). The workspace shows the
  mass change's approval request with a summary but no page of its own
  (screens, January).
- **Reads.** `getMaterialMassChange` and `listMaterialMassChanges`
  (newest first, by status). `MaterialChange.mass_change_id` and
  `listMaterialChanges?mass_change_id=` give its material changes. A
  plant of a company the caller may not act in is not shown.
- Tests: `TestMassChange`, `TestMassChangeRejected`,
  `TestMassChangeRefusals`, `TestMassChangeRemovesStatus`,
  `TestMassChangesConcurrent`, `TestMassChangeFailures` (materials);
  `TestMaterialMassChangeRules`, `TestMaterialMassChangeDownRefused` (db). Walkthrough step 123
  (`material_mass_change`).

### V329 Dimensions in centimetres and millimetres (2026-12-23)

An item of "later: material master variants" the product owner approved
on 2026-12-02 and released on 2026-12-20 (V329, lane matmaster). SAP
keeps a unit's length, width and height (MARM's LAENG, BREIT and HOEHE)
in the unit of dimension MEABM, very often CM or MM (T006's commercial
codes; ISO CMT and MMT; from memory). The standard list had the metre
alone as a unit of length, so S2o's load left such dimensions out with a
warning (S1a3 above), and a request had to convert them to metres.

- **Two standard units (decided by default).** `CM` (Centimetre) and
  `MM` (Millimetre) join `ref.unit_of_measure`, of dimension `length`
  (migration 000665). Every tenant names them as it names the metre,
  without a unit of its own; T006's codes are kept as SAP writes them,
  so the load needs no mapping. A dimension is kept in the unit given,
  unconverted, as a request's is: the load leaves 120 CM as 120 CM.
- **A tenant's own CM or MM (as built 2026-12-25, replacing the
  operator's procedure first written here).** Since V336 a tenant may
  have made a unit of its own under either code. The product owner
  decided on 2026-12-25: "amend the unit migration 000665 in place, as a
  recorded exception to the rule that merged migrations never change, so
  that a tenant's own CM/MM unit is adopted when identical to the
  standard one (same code, dimension length, six decimals; name and
  external code do not count) and the upgrade is refused with a clear
  message when it differs. Adoption removes the tenant's own row; the
  down migration does not recreate it. Record the exception in ADR-0082.
  This exception covers this one migration only."
  - **Adopted.** A tenant's unit `CM` or `MM` of dimension `length` and
    `decimals` 6 (what a quantity in a standard unit may have,
    `money.QuantityDecimals`) is deleted by the migration before the
    standard rows are inserted. Units are named by code alone: every
    column naming one is guarded by `materials.unit_known` (32 triggers
    on 28 tables), which reads the standard list first; no foreign key
    references `materials.unit_of_measure`, and no column holds a unit's
    `id` (checked in the migrated schema, 2026-12-25). So no material,
    conversion, measure or document row is touched, and each names the
    standard unit from then on. `unit_of_measure_fixed`, which refuses
    deleting a unit a row names, is set aside for that delete alone.
  - **Refused.** One that differs, in its dimension (none included) or
    its decimals, refuses the migration: `standard_units_of_length_adopt`
    (`unique_violation`), "a tenant's own unit differs from the standard
    unit of its code and is not adopted: tenant … 's unit CM (of
    dimension count, not length and of 2 decimals, not 6); 000665 is not
    applied", listing every such unit of every tenant in one message,
    which goes on to say what the operator does (in the message, not a
    hint: the migrator shows an error's message alone): settle each with
    its tenant and migrate again. A unit no row names is removed by the tenant
    (`removeUnitOfMeasure`), and the migration then deletes it; one in
    use cannot be recoded (a unit's code, dimension and decimals stay as
    created), so its documents keep it and the migration waits for the
    product owner's decision.
  - **Decided by default.** A *retired* unit that is otherwise identical
    is adopted (the decision counts code, dimension and decimals; the
    standard unit is in use for every tenant, so the tenant's retirement
    ends with its row). A *removed* unit of either code is deleted
    whatever it was: no row names it, it can change no more, and its row
    alone would refuse the standard one (`standard_unit_fixed` reads
    removed rows too, which the procedure first written here overlooked).
    The tenant's name and external code of an adopted unit are not kept
    anywhere.
  - **No audit record (ADR-0011, decided by existing practice).** The
    audit trail is the application's hash chain (`audit.Write`); no
    migration writes to it, and this one does not. Each row deleted is a
    `WARNING` naming the tenant and the unit, which PostgreSQL's own log
    keeps (`log_min_messages` is `warning` unless the server lowers it).
    The migrator itself shows no server message but an error's, so the
    record is the database server's log, not the application's; the
    unit's earlier audit records (its creation) stay in the chain.
  - **The exception, and why no later migration can do this.** 06 §6.4
    keeps a merged migration as it is (fix forward). A database holding a
    tenant's CM or MM stops *at* 000665, so no later migration runs to
    adopt it; a database past 000665 holds none
    (`unit_of_measure_not_standard` refuses the code, 409
    `materials.unit_taken`), so the amended file does there exactly what
    the first did, and no database had such a unit on 2026-12-25 (no
    pilot data). The exception covers migration 000665 alone; no guard
    was changed for it (the repository checks migrations' numbering and
    reversibility, not their content).
  - **Down.** It does not make the tenant's unit again: the up keeps
    nothing of it, and while a row names the code the down is refused
    anyway (below). After a down the tenant may create the unit anew.
- **Units a tenant adds (V336) beside them.** V336 let a tenant add cm
  and mm itself, which the load then keeps. Standard ones spare every
  tenant that set-up, as SAP's T006 ships them; a tenant's own of
  either code is adopted or refuses the migration as above, never
  recoded.
- **Down.** Refused (`standard_units_of_length_down`, `object_in_use`)
  while any column that names a unit (those `materials.unit_known`
  guards, read from its triggers) names CM or MM in any tenant's row, so
  nothing is left naming a unit the list no longer has (06 §6.4); it
  reads with row-level security off, so a migrating role held to it
  fails rather than finding none. Otherwise it deletes the two rows with
  `standard_unit_fixed` set aside for that delete alone.
- **Locks (ADR-0008, as 000585 locks what its guard reads).** The up
  holds the tenants' own units `SHARE ROW EXCLUSIVE` from the guard to
  the insert, so a tenant's CM or MM written meanwhile cannot slip past
  both triggers. A request naming a tenant's CM or MM holds that row
  `FOR SHARE` (`unit_known`), so the adopting delete waits for it to
  commit; one arriving after the delete waits for the migration and
  fails once on the unit gone, and names the standard unit when sent
  again. The down locks the two rows `FOR UPDATE` before its guard, so a
  request naming either (which holds it `FOR KEY SHARE`) commits first
  and is seen, and one after fails on the unit gone. Each migration's
  own waits end after 5 s (`lock_timeout`); a request waits as its
  session is set. The up reads with row-level security off, as the
  down does, so a migrating role held to it fails rather than adopting
  or refusing from no rows.
- **Contract.** No change: units are named by code, read from
  `listUnitsOfMeasure`, and both are units of the list a client reads.
- Tests: `TestStandardUnitsOfLength`,
  `TestStandardUnitsOfLengthDownRefused`,
  `TestStandardUnitsOfLengthRevert`, `TestStandardUnitsOfLengthAdopted`,
  `TestStandardUnitsOfLengthAdoptedInUse`,
  `TestStandardUnitsOfLengthUpRefused`,
  `TestStandardUnitsOfLengthUpAsMigrator`,
  `TestStandardUnitsOfLengthAdoptedByTheMigrator` (db); `TestUnitsOfMeasure`
  (materials); `TestMigratedMeasures` (integration: the box's 120 CM
  kept). Walkthrough step 122 (the bracket box's dimensions given as
  30 by 20 by 20 CM).

### V335 The SAP load takes a material's plant status (2026-12-23)

An item of "later: material master variants" the product owner approved
on 2026-12-02 and released on 2026-12-20 (V335, lane matmaster). SAP
keeps a material's plant-specific status in MARC-MMSTA (a code of T141)
and the day it is valid from in MARC-MMSTD (both from memory; to be
confirmed with the pilot's extract, `docs/migration.md`). S2o's load
extended a material to its plants without them (As built S1a5: "the
status is the platform's own until then").

- **What the load takes (decided by default).** Each plant the load
  extends a material to takes MMSTA as its `status` and MMSTD as its
  `status_valid_from` (YYYYMMDD as YYYY-MM-DD; empty or SAP's zeros for
  none), as a request gives a plant's (S1a5), on a material the run
  creates and on a plant a later run adds. A plant an earlier run
  already extended the material to keeps its status (Known limits).
- **Left out, not held back.** A status is optional master data, as the
  measures are (S1a3). A code the tenant's configuration does not list
  (`materials.plant_statuses`), or a day that is no date, is a warning
  naming MARC's key, and the material is extended to the plant without
  the status. The material is not held back: which of SAP's statuses the
  platform keeps, and what each refuses, is the tenant's to configure
  before the run; SAP's T141 codes are not mapped or created by the load.
- **What follows.** A status refusing goods movements in force at the
  take-over refuses the material's initial stock entry there, as a
  person's is (As built V330). One refusing purchasing, sales or
  planning acts from its day as any status does.
- **Reconciliation.** Each plant of a material shows its status and day
  beside its storage locations, on both sides: a status changed on the
  platform since, or a later SAP status the configuration lists that a
  plant an earlier run extended does not carry, is a difference. A
  status the load left out with a warning is left out on SAP's side too:
  it is reported in the run's quality, not as a difference, as a MAKT
  text left out is.
- **Known limits (listed).** A later run does not change the status of
  a plant an earlier run extended the material to (as with measures and
  descriptions: SAP's later changes are a later slice); its
  reconciliation then shows the difference when the configuration lists
  SAP's later status. MARA-MSTAE (across plants)
  and MVKE-VMSTA stay Later.
- **Contract.** No change: `plants[].status` and `status_valid_from`
  are S1a5's; the extract's MARC gains two optional fields.
- Tests: `TestMigratedPlantStatuses` (integration: a listed status with
  its day loaded; one not listed and a day that is no date left out with
  their warnings; reconciled without differences; a second run gives the
  plant it adds its status, keeps the first run's plant's, and its
  reconciliation shows that one difference); `TestPlantStatusOfSAP`
  (each case of MMSTA and MMSTD, and the plant as a difference shows
  it). Walkthrough step 3 (`cutover_plant_status`, `migrated_materials`):
  SAP's status 02 of the steel sheet at Mississauga, which the go-live
  configuration does not list yet, is left out with its warning. The
  walkthrough shows only that path: it runs the go-live migration once,
  at step 3, before Maple configures its plant statuses at step 122, and
  the story has no second go-live run. A listed status taken over, with its day,
  is proven by `TestMigratedPlantStatuses` through the public API (the
  run started, its materials read with `getMaterial`, reconciled).
  docs/migration.md warns the operator that a listed status refusing
  goods movements holds back the plant's initial stock.

### V474 The SAP load takes a material's planned delivery time (2026-12-25)

An item of "later: replenishment agent variants" the product owner
approved on 2026-12-02 and released on 2026-12-20 (V474, lane
mrpresched; half a slice: the planned delivery time itself is As built
S2l2). SAP keeps a material's planned delivery time at a plant in
MARC-PLIFZ, in calendar days. **The field's name, that it is kept per
plant in calendar days and that zero means none are from memory**: no
primary source is in the repository and none was fetched (for the SAP
specialist, with the pilot's extract, `docs/migration.md`). S2o's load
extended a material to its plants without it (As built S2l2: "loading
PLIFZ from SAP is Later").

- **What the load takes (decided by default).** Each plant the load
  extends a material to takes PLIFZ as its `planned_delivery_days`, as a
  request gives a plant's (S2l2), on a material the run creates and on a
  plant a later run adds: a whole number from 1 to 999, as an extract
  writes one (`14`, `014`, `14.000`). Empty or zero is none: SAP's field
  is a number, zero when it was never maintained, and a plant takes at
  least one day.
- **Left out, not held back.** The time is optional master data, as the
  plant's status is (V335). A value that is no whole number, or is more
  than the 999 days a plant takes (the contract's bound and
  `plant_data_planned_delivery_days_check`), is a warning naming MARC's
  key, and the material is extended to the plant without it. Nothing is
  rounded or capped: a time the platform cannot keep is the operator's
  to give after the run.
- **What follows.** The planning run dates the material's proposals at
  the plant back by it from the first run after the take-over (ADR-0084
  As built S2l2), with no one entering it. Nothing else reads it.
- **Reconciliation.** Each plant of a material shows its planned
  delivery time beside its storage locations and status, on both sides
  (`planned delivery <n> days`): a time changed on the platform since,
  or SAP's later time that a plant an earlier run extended does not
  carry, is a difference. A time the load left out with a warning is
  left out on SAP's side too: it is reported in the run's quality, not
  as a difference, as a status left out is.
- **Known limits (listed).** A later run does not change the time of a
  plant an earlier run extended the material to (as with its status:
  SAP's later changes are a later slice). A time a person gave on the
  platform to a material SAP keeps none for is a difference of a later
  run's reconciliation, as a status given so is. A plant a run before
  V474 extended a material to carries no time, so a later run's
  reconciliation shows SAP's time for it as a difference, and no run
  settles it: the operator gives the plant its days by a material
  change. The supplier's own time
  from a purchasing info record (EINE-APLFZ), the goods receipt
  processing time (MARC-WEBAZ) and the in-house production time
  (MARC-DZEIT) are not read (all three names from memory): the platform
  keeps none of them.
- **Contract.** No change: `plants[].planned_delivery_days` is S2l2's;
  the extract's MARC gains one optional field. No migration, no
  operation, no permission.
- Tests: `TestMigratedPlannedDeliveryTimes` (integration, through the
  public API: a time loaded; zero taken as none without a warning; one
  beyond 999 days left out with its warning; reconciled without
  differences; a second run gives the plant it adds its time, the
  longest, leaves out one that is no whole number, keeps the first
  run's plant's, and its reconciliation shows that one difference);
  `TestPlannedDeliveryOfSAP` (each form of PLIFZ) and
  `TestPlantStatusText` (the plant as a difference shows it).
  Walkthrough step 3 (`cutover_delivery_time`, `migrated_materials`):
  SAP's 14 days of the steel sheet at Mississauga come over with it.
