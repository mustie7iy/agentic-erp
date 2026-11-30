# ADR-0046: Custom fields and CEL rules

**Status:** accepted (product owner, 2026-10-19). Amends ADR-0009, which it
moves to accepted.

## Context
ADR-0009 decided that custom fields live in one `extensions jsonb` column
per extensible entity, declared per tenant in configuration. It left open
which entities come first, what a schema may say, how custom fields are
classified for privacy, what changing them costs in approval, how they
reach events and agents, and how tenants express rules on them without
writing Go (07 T58: no tenant Go code in Phase 2). Every ERP customer
needs both (SAP key-user extensibility: custom fields and logic); doing
either loosely lets one tenant's settings slow every tenant's writes, leak
personal data, or change postings without the approval a posting change
needs.

## Decision

### Custom fields
- **Entities.** First the supplier invoice, the purchase order and the
  business partner; the purchase requisition and the legal entity follow
  with the same code. A schema for any other entity is refused until its
  write path exists.
- **Storage.** One `extensions jsonb NOT NULL DEFAULT '{}'` column per
  entity (ADR-0009). No entity-attribute-value tables.
- **Schema.** Per entity, in the configuration document's `extensions`
  section, a restricted subset of JSON Schema that we compile ourselves: a
  flat `type: object` with `additionalProperties: false`, `required` and
  `properties`. No `$ref`, no remote fetch, no `patternProperties`, no
  nesting or arrays; an unknown keyword is refused, and so is an unknown
  key in a row (`additionalProperties: false` is mandatory).
- **Types.** string (at most 255 characters), text (at most 2000), integer,
  decimal (a decimal string, never a JSON number), money (`money.Minor`
  with a currency, the API's Money shape, ADR-0005), date, boolean, enum
  (at most 100 values), and a reference to a business partner or a cost
  object, whose existence is checked on write. No floats anywhere. Until
  cost objects exist (T56) the schema compiler refuses a cost object field
  (coordinator, 2026-10-20); T56 lifts the refusal (amended by T56k: a
  cost object field names a cost center or a profit center of the
  document's company, valid on the document's date; see "As built T56k"
  below; T56k2 adds an internal order of the company that takes postings,
  see "As built T56k2").
- **Limits.** At most 50 fields per entity and 16 KiB of extensions per row.
- **Privacy.** Every field declares `x-pii: none | personal | sensitive`.
  Personal and sensitive values are masked in logs, traces and events,
  and in an agent's context unless the tenant's AI policy allows them
  there; they are never extracted to analytics. Declaring a field `sensitive` is a tier 2 change.
- **Versions.** Each entity's schema carries a version number. A version
  is immutable: a changed schema must carry the base version plus one, an
  unchanged one keeps its number, and an entity's schema is never removed
  (its fields are), so a version number always means the same schema.
- **Tiers.** Adding an optional field, widening a field (a longer maximum,
  more enum values, a wider integer range) and changing titles and
  descriptions are tier 1. Adding a required field, making a field
  required, narrowing or retyping a field, removing a field, and any change
  of `x-pii` are tier 2. Any change of the schema of an entity that has
  validation rules, in the base or the proposal, is tier 3, as the rules
  are: it changes what they refuse (T58h).
- **Indexes.** Only by a governed platform operation: an expression index,
  built concurrently per partition. Never from a configuration change.
- **Which schema.** A write validates against the schema of the
  configuration version its transaction reads, and records that schema's
  version with the row (`extensions_schema`) and with the row's events.
  Every create and update of the row checks its extensions as the write
  leaves them; a change request is checked when it is requested, and the
  version it was checked against is applied with it. A tenant without a
  schema for the entity has no custom fields: every key is unknown. A
  captured supplier invoice carries no custom fields, so a field the schema
  requires holds it (naming the field) instead of refusing the document;
  its next update, and its posting, check its extensions against the
  current schema, so they require the field. A migration load is not a
  capture: it refuses an invoice missing a required field, row by row
  (coordinator, 2026-10-20).
- **API.** Resources keep `extensions` free-form in the contract. The
  tenant's schema for an entity is at `GET /v1/schemas/{entity}`, with the
  configuration version as its ETag: `If-None-Match` answers 304 until a
  new version is activated, and an entity without a schema is 404. Whoever
  may read the entity may read its schema, so the operation names a
  permission per entity (`x-entity-permissions`, in place of
  `x-permission`) and the authorizer picks the one of the requested entity;
  an entity it does not list is 404. A GET, it is open to every autonomy
  level. A write that does not match the
  schema is answered 422 `request.invalid_extension` with one field error
  per offending key (`extensions.<key>`).
- **Events.** Events of an extensible entity carry its `extensions` and
  the `extensions_schema` version they were written under, with personal
  and sensitive values masked. They are BusinessPartnerCreated and
  BusinessPartnerUpdated, PurchaseOrderReleased and PurchaseOrderChanged,
  SupplierInvoiceCaptured and SupplierInvoicePosted: the events that carry
  the entity's facts; the others name it by id. Masking reads the active
  schema and shows only fields it declares `x-pii: none`; every other
  value, a key the schema does not declare included (written before it, or
  under an older version), is the string `[MASKED]`, so a value is never
  shown unless the schema classifies it as public. Key names are not
  masked: they are schema identifiers, never personal data. Masking follows
  the active classification, so after an approved reclassification to
  `none` earlier values of the field appear in later events; that is
  intended, and is why any `x-pii` change is tier 2. The fields are optional
  in the contract, an additive change. Webhooks (T50) deliver these events
  and so inherit the masking; they must never read the row's extensions
  in its place. Logs and traces carry no event payloads or extensions, and
  a refusal's messages repeat no value.
- **Not yet.** Custom fields do not join the analytics extraction (T55)
  now; that is a later step, and personal and sensitive fields never will.

### Rules
- **Language.** CEL (cel-go): side-effect free, terminating, with cost
  estimation. Not Go, not JavaScript.
- **Scope in Phase 2.** Validation on write only: a rule that evaluates to
  false refuses the write with its message. No derived defaults, no
  routing.
- **Limits.** A cost limit and a compiled-size limit per rule, a 10 ms
  evaluation timeout through the context, at most 20 rules per entity. No
  `now()`, no randomness, no I/O; the inputs are the row and its
  extensions only.
- **Engine (T58f).** `internal/platform/rules` on cel-go (`cel.dev/cel-go`,
  pinned). Rules sit in the configuration document under
  `rules.<entity>.<name>` with an `expression`, a `message` and unit
  `cases` (an input and `valid: true|false`; at least one of each, at most
  20), run whenever the rule is compiled. The inputs are `row.<field>`, the
  header fields of the entity's create request, and `ext.<key>`, the custom
  fields of the schema in the same document; a field that may be absent is
  a CEL optional (`ext.x.orValue("")`), dates are `YYYY-MM-DD` strings (an
  unquoted date in a case is read as the date) and money is the object
  `rules.Money{amount, currency, minor}`: the API's decimal string, the
  currency, and the amount in the currency's minor units as an integer
  (T58g), so `row.gross_amount.minor >= 1000000` compares sizes exactly
  within a currency. A case gives money as `{amount, currency}` with
  exactly the currency's minor-unit digits, and its minor units are read
  from the reference currencies. No value may be floating-point
  (ADR-0005): amounts compare by size only through `minor`, and decimals
  only as strings (equality, sign). Comprehensions range over lists only:
  a map's iteration order is not fixed, so `map` or `filter` over one would
  not be deterministic. The expression must be boolean;
  any other type (a derived value, a route) is refused. The standard
  library is used without its time functions (`timestamp`, `duration` and
  their accessors), with optional types and nothing else. Limits: 1000
  code points and nesting 32 per expression, a cost of 10 000 per
  evaluation, 10 ms through the context, checked on every comprehension
  step. An input of the wrong type, a failed evaluation or an exceeded
  limit is an error, never a pass.
- **Governance.** Rules are versioned in configuration, compiled when
  proposed (a rule that does not compile is a validation finding), and are
  tier 3 changes, so `:simulate` evidence is mandatory before approval.
- **Simulation (T58h).** A change of an entity's rules, or of the custom
  field schema its rules read, is replayed by `:simulate` (the simulation
  worker) on the entity's recent rows: those changed in the last 30 days,
  newest first, at most 200 per entity, so the evaluations do not grow
  with the tenant's history (the read of the sample does, until
  `updated_at` is indexed, T58j; it runs in the simulation worker, not on
  a request). Each context that owns an entity reads them
  (`rules.Sampler`) as its writes present them to the rules, and marks a
  row no write reaches any more historical (a posted, rejected, cancelled
  or reversed invoice, a closed or cancelled order; a partner never is):
  it is counted apart as unaffected and not judged, since no write of it
  remains for a rule to refuse (coordinator, 2026-10-20). Every other row
  is judged by the active and the proposed rules, each rule on its own; the
  evidence (`detail.rules`) lists per rule the rows it would newly refuse
  and newly pass, with counts and up to 20 examples each, named by id and
  number with their custom fields masked per `x-pii` (header fields are
  left out: a partner's name may be personal). A proposed rule that fails
  or exceeds a limit on a row fails the simulation (reported, like the
  unevaluable write's log line, by the kind of failure, never the
  evaluator's text, which may repeat an input value), so the change cannot
  reach approval; a row the proposed schema does not accept is counted as
  skipped, since the custom field check refuses its next write first. The
  evidence carries the SHA-256 of the proposal it judged, and activation
  refuses a rules change (409 `config.rules_not_simulated`) without a
  passed simulation of that exact proposal: a proposal is fixed once
  submitted, and the check keeps it so should that change. The hash is of
  the whole proposal, so it covers every item a proposed rule reads: the
  rules and the custom field schema of the entities they judge. A change
  of only that schema is a rules change too: tier 3, simulated, and held
  to the same check at activation (coordinator, 2026-10-20). Agents may
  propose and simulate (`x-autonomy: propose`) but never approve or
  activate (`x-agent: false`).
- **On write (T58g).** Every create, update and change request of the
  supplier invoice, purchase order and business partner evaluates the
  entity's active rules after its fields and custom fields pass their own
  checks, against the header as the write leaves it (an update or change
  request: the row with the change applied). Item lines are not inputs in
  Phase 2 (T58i). A refusal is 422 `request.rule_refused` with one field
  error per refusing rule, `rules.<name>` with the rule's message. A
  captured invoice is not refused: it lands held, the hold reason naming
  each refusing rule and its message, like a missing required field; one
  held for a missing required field is judged when a person completes it,
  since its rules may read the field. A rule that fails on a real input,
  or exceeds its cost or its time, fails the write closed: 422
  `request.rule_unevaluable` with a field error `rules.<name>` naming the
  rule, never a pass and not a 500, since the rule, not the system, must
  be fixed. A captured invoice is held instead, the hold reason naming the
  rule and audited `held` with the kind of failure: a captured document is
  never lost (coordinator, 2026-10-20); each one is logged with the tenant,
  rule and configuration version and counted in
  `erp_rules_unevaluable_total` by entity, so operations see it
  (coordinator, 2026-10-20). At posting, an invoice's rules read the
  posting date the post uses (the request's, else the invoice's, else
  today), not only the one stored. Rules compile once
  per tenant, configuration version and entity (versions are immutable),
  in a bounded cache.
- **Audit.** Rule outcomes are audited with `source: rule`, the rule's
  name and the configuration version: rules have no version of their own,
  the configuration version names them. A refusal's record (outcome
  `refused`, on the action the write would have audited) is kept although
  the write rolls back: the unit of work rolls the request back to its
  savepoint and commits only the idempotency key, the stored answer and the
  refusal (`audit.Refuse`), so the refusal is committed apart from the
  write, once, and a retry with the same key gets the stored answer without
  a second record. A captured invoice held by a rule is audited `held` in
  its own transaction, and a person who releases it cannot post it while
  a rule refuses it: posting judges the invoice's header again. Work a
  caller rolls back to its own savepoint and discards (a migration
  rehearsal, or a load with errors) discards its refusals with it; a
  migration run's report names the refusing rule of each refused row.
  Money reads as the object `rules.Money`, no longer a map of strings as
  in T58f: no tenant had activated rules before the change.

### As built T56k: cost object fields (amendment)
- **Declaration.** A cost object field is `type: string`, `format:
  cost_object`, with the keyword `x-cost-object` naming what its value is
  the id of: `cost_center` or `profit_center`, the cost objects ADR-0050
  §6 names ("a cost or profit center, checked on write against the
  ledger"). `x-cost-object` is required on such a field and refused on any
  other; no `enum` or `maxLength` (the value is an id). Internal orders
  (ADR-0064 §2), the second real cost object of the posting, are not a
  value of `x-cost-object` in this step: ADR-0046 and ADR-0050 name the
  centers only (decided by default; listed for the product owner, who
  decided on 30 Nov 2026 to offer them: As built T56k2).
- **Entities.** Only the purchase order and the supplier invoice take one:
  a cost object is valid for a company on a date, and a business partner
  has neither, so the compiler refuses one on `business_partner` (a
  configuration finding, `extensions.business_partner.properties.<key>.format`).
- **Check on write.** The value is the center's id (as a partner
  reference is the partner's id; a cost center code is unique only within
  its company). The ledger judges it in the request's transaction
  (`ledger.CostObjectReferences`, its published API, behind the
  `extensions.CostObjects` port) as a posting judges a center (ADR-0050
  §5): known as a center of the field's kind, active, of the document's
  company (a cost center's legal entity; a profit center assigned to the
  company), with a period covering the document's date. The date is the
  one the document's own item assignments are checked on: a purchase
  order's order date (on create, update and change request), a supplier
  invoice's posting date, else its invoice date, at entry and update, and
  again on the posting date when it posts. Anything else is 422
  `request.invalid_extension` with the field error `extensions.<key>` and
  a code: `invalid_type` (not an id), `not_found`, `not_active`,
  `not_in_company`, `not_valid_on_date`, in that order; a pending profit
  center is not active, not another company's (its companies are assigned
  at its approval). No new problem code: the field errors are those of the
  existing one, which every write of the two entities declares.
- **Locks are not read.** A center's locks for actual costs, revenue or
  plan hold back postings, and a custom field posts nothing; it is a
  statistical reference beside the item's account assignment, which stays
  the first-class field (ADR-0050 §6). The centers are read without row
  locks, as `ledger.CheckAssignments` reads a document's items: a center
  change committed after the write applies from the document's next write
  and, for an invoice, its posting, which checks again.
- **No migration.** The fields live in `extensions` (ADR-0009); masking,
  events, rules (a cost object reads as a string in CEL), tiers (a field's
  other `x-cost-object` is a retyping, tier 2) and `GET
  /v1/schemas/{entity}` treat them as any field. Wiring that gives the
  check no reader, or a document without a company or a date, fails closed
  (500), never passes the reference unchecked.

### As built T56k2: an internal order as a cost object (amendment)
The product owner decided on 30 Nov 2026 (PO 2026-11-30, question 9: "proceed
as recommended") that an internal order is a cost object value.
- **Declaration.** `x-cost-object: internal_order` beside `cost_center` and
  `profit_center`, on the same two entities, with the same rules (an id, no
  `enum` or `maxLength`; another `x-cost-object` on an existing field is a
  retyping, tier 2). The value is the order's id: its code is unique only
  within its company. The contract describes `x-cost-object`'s values as an
  open enumeration in the schema's description; the schema itself is a
  free-form object, so the change is additive and no enum in the contract
  changes.
- **Check on write.** The ledger judges the order as a posting's line
  judges it (`orderState`, ADR-0064 §2), through the port its postings
  already ask the controlling context by (`ledger.CostObjects.Orders`,
  implemented by `controlling.CostObjects`), wired into
  `ledger.CostObjectReferences.Orders`; no new dependency direction and no
  new controlling code. In `orderState`'s order: unknown (`not_found`,
  also a center's id given as an order), another company's
  (`not_in_company`), `closed`, not yet released (`not_released`). The two
  new field error codes are the posting's own reasons for an order
  (`ledger.internal_order_invalid`), so a client reads one vocabulary; the
  problem stays `request.invalid_extension`.
- **Today, not the document's date.** An order has no validity dates: its
  status as it stands decides, whatever the document's date. An order that
  can be posted to now is accepted.
- **Not asked.** The order's budget and availability control (a
  consumption, which a reference does not make) and its responsible cost
  center's period on the document's date (the posting's derivation of the
  line's profit center): a custom field posts nothing and assigns no cost.
  The order is read without a hold, as the centers are: a status change
  committed after the write applies from the document's next write.
- **An existing value.** It stays readable whatever becomes of the order;
  each later write of the document judges every value again, as it judges a
  center that has ended since (T56k): a person clears or changes the field
  on a document whose order has been closed. Closing an order does not
  look for documents naming it.
- **No migration**, no new problem code, no new permission; wiring without
  the port fails closed (500), as for the centers.

### Agents
Agents may propose custom fields and rules as change requests. They never
approve or activate them.

### Delivery
In steps: a this ADR; b field schemas in configuration (compiler, tiers,
immutable versions); c the write path for the first entities; d
`GET /v1/schemas/{entity}`; e events; f the CEL engine; g validation rules
on write; h simulation of rules. No new per-pull-request CI job: the schema
compiler's fuzz target joins `make fuzz`.

## Alternatives
- **Full JSON Schema with a library validator:** `$ref`, remote fetches
  and regular-expression keywords make cost and safety per tenant hard to
  bound; a small subset we compile is enough for flat fields.
- **Entity-attribute-value tables, per-tenant columns:** rejected in
  ADR-0009.
- **Rules in Go or a scripting language:** tenant code in the process
  (07 T58 excludes it in Phase 2); CEL is bounded and analyzable.
- **Rules that derive values or route approvals now:** more power than
  Phase 2 needs; validation alone cannot change what is posted.

## Release note
Rows written before T58c may hold free-form `extensions` keys. A tenant
without a schema for the entity has no custom fields, so every such key is
unknown: the row's next update is refused (422 `request.invalid_extension`)
until the update removes the keys, or the tenant declares them in a schema
first (coordinator, 2026-10-20).

## Consequences
- Writes of the first entities validate extensions against the active
  schema; a schema change never needs a migration.
- Existing rows are never rewritten by a schema change; a narrowed or
  required field applies from the next write of a row, which is why
  narrowing needs tier 2 approval.
- Masking depends on the schema's classification, so a field declared
  `none` that holds personal data is the tenant's misclassification; the
  tier 2 approval of any `x-pii` change is the control.
