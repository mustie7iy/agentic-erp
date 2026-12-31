# ADR-0087: Pick lists: one lookup operation

**Status:** accepted once `go-reviewer` had no blocking finding on the
first slice (lane lka). The product owner asked for it on 2026-12-27 and
approved the plan the same day ("fix this issue as per plan"); the
permission design is his decision D1 of that plan, a security posture
decision.

## Context

On 27 December 2026, on `/expense-reports/new`, the product owner wrote:
"there many input fields similar to the screen through the system that
requires to memorize an input filed such as tax code, cost center,...etc.
this must be a list. User is not expected to type fixed fields."

The inventory of that day counted 328 form fields of the web workspace
that take a code, a number or an identifier and are typed (252 plain
text, 76 with a browser suggestion list), in 131 forms and filter bars.
Two things stood in the way of turning them into lists:

- **No read for 107 of them.** The codes of the configuration (tax
  codes, expense types, payment terms and methods, reasons, material
  groups and the like) are only in the configuration document, which
  `getConfigVersion` returns whole under `config.version.read`, an
  administrator's permission. The permission catalog has no read at all.
- **The permission trap.** Every operation carries one permission, and a
  role is a tenant's own set of permissions. A person who may fill a
  form often may not read its lists: an employee submitting an own
  expense report (`payables.expense.submit`) reads no cost center, tax
  code or expense type today. The existing suggestion lists fail
  silently for such a person, and a drop-down built the same way would
  be empty on a required field, which is worse than a text box.

## Decision

### 1. One operation serves every pick list

`listLookupEntries`, `GET /v1/lookups/{kind}`, answers the entries of the
pick list `kind`: each entry its `code` and `name`, an `id` where the form
sends an id in place of the code, and `inactive: true` for an entry that
is no longer chosen anew but is still named by what exists. Nothing else
of the record behind an entry is returned, whatever the kind. The entries
are ordered by code and paged with a cursor as every list is
(`page_size`, `page_token`, `next_page_token`; 04 §4.5); the token is
bound to the kind, the company and the search. `q` keeps the entries
whose code or name starts with it, whatever the case. `legal_entity_id`
names the company whose list is read.

`kind` is an open enumeration: kinds are added within `/v1`. One
operation, not one per kind, keeps the operation count under the metric
label ceiling (ADR-0043 As built: 896) and gives the workspace one route
to build its two components on.

### 2. Each context publishes its kinds as providers

`internal/platform/lookup` holds the shape, and nothing else that two
lanes could disagree on:

    type Entry struct { ID string; Code string; Name string; Inactive bool }
    type Query struct { Company string; Prefix string; After string; Limit int }
    type Provider func(ctx context.Context, q Query) ([]Entry, error)

A provider runs in the request's unit of work (`reqctx.Request`), so
tenant isolation is row-level security as everywhere (ADR-0003). It
matches `Prefix` against the start of the code or of the name, case
aside, orders by code and returns at most `Limit` entries after `After`,
the last code of the page before. `Company` is the legal entity's id as
text, empty for none. `lookup.Page` does this for a list held whole (a
section of the configuration document, a fixed code list); a provider
reading a table reads its page through `lookup.Rows` (As built, batch
151).

The operation and its registry are `internal/lookups`, which imports no
context. The composition root registers every kind at start-up
(`app.LookupKinds`): kind, provider, `Party` and `NeedsCompany`.

### 3. Two permissions of its own, and no other

Product owner, decision D1: "a narrow lookup read, code and name only,
granted with the permission to fill the form".

- `lookup.code.read`: code lists and non-personal master data. It is the
  operation's `x-permission`.
- `lookup.party.read`: kinds whose entries name persons or trading
  partners (`customer`, `supplier`, `business_partner`, `employee`,
  `user`). The contract allows one permission per operation, so the
  handler requires this one besides for a party kind (`authz.Require`,
  which holds it to the segregation-of-duties rules as the operation's
  own is held).

A holder of a kind's full read permission is **not** implicitly allowed:
the operation checks the lookup permissions alone, which is simple to
reason about and to audit. Nor is the kind's own permission asked: a
holder of `lookup.code.read` reads a company's tax codes without
`config.version.read`. A tenant grants the two with the roles that fill
forms; migration 000691 seeds them and grants them to no role. Neither
is an approval permission, so agents and services may hold them.

The party kinds are declared in `internal/lookups` (`partyKinds`) and not
only where a provider is registered: registering one of them without the
`Party` flag, or flagging a kind the list does not name, fails the start,
so persons' names cannot come to be served under the permission for
codes by a wiring mistake. A party kind no provider serves yet refuses a
caller without `lookup.party.read` before it says that it is not served.

`x-entity-permissions` (the permission by an `{entity}` path parameter,
`getCustomFieldSchema`) was considered for the two permissions and not
taken: it would list every kind in the contract's authorization map, a
party kind would need `lookup.party.read` alone rather than both, and an
unknown kind would be a plain 404 before the handler could say more.

### 4. The kinds of the first slice

Read from the tenant's **active** configuration version, never a draft's
(`configuration.CodeLists`), code and name only:

| Kind | Per company | Read from |
|---|---|---|
| `tax_code`, `input_tax_code`, `output_tax_code` | yes | `companies[].tax_codes` (all, or one direction; a code without a direction is an input code) |
| `tax_jurisdiction` | yes | the jurisdictions and subdivisions of `companies[].tax_codes[].components` |
| `expense_type` | yes | `companies[].expense_types` |
| `payment_method` | yes | `companies[].payment_methods` |
| `internal_order_type` | yes | `companies[].internal_order_types` |
| `valuation_class` | yes | `companies[].account_determination.inventory` |
| `journal_document_type` | yes | the company's `number_ranges` of a `journal_` document type |
| `payment_term` | no | `payment_terms` |
| `cost_center_category` | no | `controlling.cost_center_categories` |
| `liquidity_item` | no | `cash.liquidity_items` |
| `material_group`, `plant_status` | no | `materials.material_groups`, `materials.plant_statuses` |
| `price_group`, `condition_type` | no | `pricing.price_groups`, `pricing.condition_types` |
| `delivery_block` | no | `sales.delivery_blocks` |
| `contact_outcome` | no | `collections.contact_outcomes`, or the defaults of a tenant configuring none |
| `movement_reason` | no | `inventory.movement_types[].reasons`, each code once |
| `shortfall_reason` | no | `shipping.shortfall_reasons` |

Besides: `credit_note_reason`, the fixed list a UAE tax credit note's
reason is checked against (`einvoicing.CreditReasons`), and `permission`,
the permission catalog (`ref.permission`) with each permission's
description (`identity.Catalog.PermissionList`).

A kind kept per company needs `legal_entity_id` (422
`lookup.company_required`); a tenant-wide kind takes it and answers the
same list. A legal entity the tenant does not have, another tenant's
(which row-level security hides) or one the caller may not act in is
answered as missing, all three alike (422 `request.reference_not_found`),
so ids cannot be probed (04 §4.9). A kind nobody serves is 404
`lookup.unknown_kind`; a tenant without a configuration is 409
`config.not_bootstrapped`.

### 5. A read is not audited

No list operation of the API writes an audit record (ADR-0011 audits
state changes), and this one writes none: it changes nothing and
publishes nothing.

### 6. The steps

The plan of 27 December has four steps, one tracker item with four
leaves ("Pick lists instead of typed codes"):

0. The design system's drop-down and search picker, a lookup route per
   kind in the workspace, and a guard test whose shrinking allow-list is
   the 328 typed fields.
1. The backend reads that were missing: this operation, its permissions,
   the kinds above, and the master data kinds (accounts, centers,
   materials, units, org units, partners, users and the others that have
   a list operation today), searched by the start of code or name.
2. The forms converted module by module.
3. The allow-list empty but for the agreed exceptions.

Static lists (country, language) need no kind: the workspace ships the
ISO lists, named in the person's language. Currencies were planned so
too; the product owner decided on 27 December 2026 that the backend
serves them from the system's own table (the kind `currency`, As built,
batch 151). The 14 document reference fields are out of the
programme (a document search is another component).

## Consequences

- A person filling a form can be offered its lists with two narrow
  permissions, whatever else their role lacks; a tenant that grants
  neither sees no list and types as before.
- What a holder of `lookup.code.read` learns is every code and name of
  the code lists of every company they may act in, and the names of the
  permissions. That is the price of the narrow read and why the party
  kinds are apart.
- A new kind is a provider in its own context, one line in
  `app.LookupKinds` and one value of the contract's enumeration
  (`TestLookupKinds` holds the two together).
- The lists follow the active configuration at once: a code added by an
  activated change request is offered by the next read.

## Defaults taken (for the product owner's digest)

1. The company is named `legal_entity_id`, and paging is `page_size` and
   `page_token`, as on every other list of the contract, where the plan's
   sketch wrote `company`, `cursor` and `limit`.
2. A party kind needs both permissions, not `lookup.party.read` alone:
   the operation's own permission is asked of every call.
3. Tax codes are offered as three kinds, all, input and output, so a
   purchase form does not offer the codes of sales.
4. Tax jurisdictions are read from the company's active configuration
   (its tax codes' components), not from the country pack's files: the
   configuration is what a line's jurisdiction is checked against, and it
   holds what the pack gave when it was applied and what the tenant
   changed since. No pack is read or changed.
5. Where the source holds no name (a tax jurisdiction, a valuation
   class, a journal document type, a credit note reason code), an entry's
   name is its code. No names were invented: an emirate's or a province's
   name, and the words of a reason of Art. 61(1), are not facts this
   slice may state from memory.
6. A movement reason is listed once across the movement types, with the
   description of the first type that has it: the query names no
   movement type.
7. A legal entity the active configuration has no company for (one
   created since the version was activated) has empty lists, not an
   error.
8. The try-out's job roles all hold both permissions (the walkthrough's
   `JOB_BASE`).

## As built (lane lka, the first slice)

- Contract: `listLookupEntries`, `LookupEntry`, `LookupEntryPage`; the
  problem codes `lookup.unknown_kind` and `lookup.company_required`.
  Operation 860 of the ceiling's 896.
- Migration 000691: the two permissions; the down removes them with the
  grants and segregation-of-duties rules that name them.
- `internal/platform/lookup` (the shape, `Page`), `internal/lookups` (the
  operation, `Registry`), `configuration.CodeLists`,
  `einvoicing.CreditNoteReasons`, `identity.Catalog.PermissionList`,
  `app.LookupKinds`.
- Not built in this slice, and why:
  - `tax_number_scheme`: no list of schemes exists anywhere in the
    backend. A scheme is any text of the form `CC_NAME`
    (`TaxIdentifier.scheme`); neither the configuration nor a country
    pack names the schemes of a country.
  - The fiscal years and periods of a company: `listFiscalPeriods`
    serves a drop-down as it is; a provider under the lookup permissions
    belongs with the master data kinds, which have list operations too.
  - The master data kinds: their contexts publish the providers (lane
    lkb); `app.LookupKinds` registers them at integration.
  - The reasons no typed field of the inventory names (a payment
    difference's, a rejection's, a dunning block's) and the withholding
    tax codes.
- Review round 1 (a response bound its source does not guarantee): the
  operation, not each provider, keeps the contract's promise on a name.
  An entry whose source holds no name is answered with its code, and a
  name longer than the contract's 500 characters is cut to them
  (`shownName`): the configuration requires no description of a tax code
  or a payment term and bounds none, and a page that broke its own
  schema would be refused whole by a client that validates what it
  reads. The configuration's validation is not tightened for it.
- Review round 2 (the same class, the code): a code is never cut, since
  it is what the form sends and the page's cursor. `journal_document_type`
  lists only the types a journal entry can carry (two capitals or
  digits): a number range's document type is any lower-case text of any
  length, and a range `journal_` with another tail numbers nothing an
  entry is posted with. Every other kind's code is bounded by the
  configuration's validation; the operation refuses (500) an entry whose
  code is empty or past the contract's 100 characters, so a later
  provider fails loudly and not in its consumer's validation.
- Walkthrough step 223 (`step_pick_lists`): a service holding
  `lookup.code.read` alone reads Maple's tax codes, searches and pages
  them, reads its expense types, tax jurisdictions and payment terms, and
  is refused the customers' list and the configuration document.

## As built (batch 151: lanes lka, lkb and lk0 integrated)

- **One lookup package.** `internal/platform/lookup` holds the shape
  (`Entry`, `Query`, `Provider`) and the one reading of a page:
  `lookup.Rows` for every kind read from a table (the prefix, the
  caller's company access, the cursor and the order, both in the C
  collation, in one statement around the kind's own `Select`) and
  `lookup.Page` for a list held whole (the configuration's code lists,
  the credit note reasons), which compares codes as bytes too. The
  permission catalog, which lane lka read with a statement of its own,
  reads through `Rows`. The batch and serial number lists alone repeat
  the cursor, the order and the limit inside their own grouped query
  (lane lkb, step 9): the planner does not push them into a GROUP BY,
  and without them it read every number for a page; `Rows` still applies
  them around the query, so the rule is one. The refusals are one pair, `lookup.NeedsCompany`
  (422 `lookup.company_required` on `legal_entity_id`) and
  `lookup.NoCompany` (422 `request.reference_not_found`), used by the
  operation before a provider is asked and by `Rows` for a provider
  called another way; lane lkb's 400 `request.invalid_parameter` on
  `company` is gone.
- **The master data kinds** (lane lkb's providers, registered in
  `app.LookupKinds`, named by the contract): per company `account`,
  `cost_center`, `fiscal_year`, `fiscal_period`, `internal_order`,
  `asset`, `house_bank`, `plant`, `purchasing_org`, `sales_org`,
  `storage_location`; narrowed by a company when one is given
  `profit_center`, `legal_entity`, `serial_number`, `tax_authority`; for
  the tenant `material`, `unit_of_measure`, `batch`, `segment`,
  `plan_category`, `role`. The party kinds: `business_partner`,
  `customer`, `supplier`, `employee`, `user`. Every kind the contract
  names is served (`TestLookupKinds` holds the two lists equal), 49 in
  all.
- **Decisions by default of the integration:**
  1. `employee` is the list of business partners in the supplier role
     (the same provider as `supplier`): an expense report names and pays
     such a partner (`payables.expense_employee.employee_id`), and no
     other record of an employee exists. A list of only the partners
     already named someone's expense employee would hide the partner an
     accountant is about to name.
  2. `storage_location` answers the plant's and the location's code as
     one (`P100/FG01`), since a location's code is unique in its plant
     only. A form that sends the location's own code must split it; no
     form is converted to this kind yet.
  3. `user` answers the person's id as the code (a person has no code of
     the tenant's) and neither shows nor searches the e-mail address.
  4. A kind is flagged `NeedsCompany` exactly where its provider refuses
     a query without a company; `TestEveryKindIsServed` holds the flags
     against the per-company kinds written out in the test, as the
     contract's description names them.
  5. `currency` (product owner 2026-12-27) is read from `ref.currency`
     with its name by `ledger.LookupCurrencies`, tenant-wide, under
     `lookup.code.read`: what a document's currency is checked against,
     so a form offers no currency the API then refuses. The workspace's
     list from golang.org/x/text is removed.
- **Migrations.** 000691 (lane lka, the two permissions) and lane lkb's
  twelve renumbered 000692 to 000703: the prefix indexes of batch and
  serial numbers and of a partner's number and name, the capitals of a
  material's and an asset's number and description stored by trigger
  with their prefix indexes, and the order indexes of material and
  asset numbers. No table is added: `erase_tenant` and the row-level
  security policies are untouched.
- **The workspace** (lane lk0, switched at integration): `GET
  /lookups/{kind}` reads `listLookupEntries` for every kind but country
  and language, under the lookup's two permissions and never a record's
  own read (`internal/web/lookups_sources.go`, a row a kind). A search
  is one call answered its first 20 matches; a drop-down is one call of
  500 entries, and the log says when a list is longer. A person who may
  not read a list types the field, which says so. The picker is the
  browser's own suggestion list (accepted by the product owner on 27
  December 2026); an inactive entry is offered as any other, unmarked,
  and the API refuses it where the document's rule does.
- **What was picked is sent under the same permissions** (review round
  1 of the integration, the permission trap of the Context): the expense
  forms find the id of the employee and of the cost center picked by
  their codes through `listLookupEntries` (`pickedFinder`: the entry's
  `id`), not through the suppliers' or the cost centers' own lists, so a
  person holding the lookup's permissions and neither
  `partner.supplier.read` nor `ledger.cost_center.read` enters a report.
  A person without the lookup's permissions types the codes, which are
  found by the records' own reads as before.
- **The expense forms** (`/expense-reports/new`,
  `/my-expense-reports/new`): employee, cost center, expense type, tax
  code (the company's input tax codes), currency and paid-in currency
  are lists; no code is typed. The guard's list of typed fields went
  from 345 to 343 (`typedFieldsCeiling`).
- **Who holds the permissions.** Migration 000691 grants them to no
  role: a tenant's administrator grants `lookup.code.read` to every role
  that fills a form and `lookup.party.read` to those that pick a person
  or a trading partner. Until then the forms show typed fields with
  their hint. In the try-out every job role holds both (`JOB_BASE`); the
  external auditor's and the risk reviewer's roles, which fill no
  converted form, hold neither.
- Operation count 860 of the ceiling's 896, unchanged by the
  integration.

## As built (batch 152: the roll-out to Finance, lanes lf1, lf2 and lf3)

- **Finance's forms and filter bars pick.** Ledger and close (journal
  entry form, exchange rates, periods, closes and their calendar,
  year-end and carry-forwards, ledger reports, open items, clearings, tax
  registrations), payables, bank and cash (supplier invoices new and
  changed, down payment requests, payment runs, cash filters and memo
  records, new suppliers and customers, a partner's change forms) and
  receivables and collections (customer invoices, e-invoice reason,
  collections' forms, dunning addresses, receipts, the account statement).
  The guard's list went from 343 to 242 fields.
- **A search picker is no free-text box** (product owner 2026-12-28).
  What a search picker's field holds is an entry of the list it offered,
  read again with the form's own company and the kind the list was
  filled from, under the lookup's permissions; anything else is refused
  at the field with "Choose an entry from the list." and nothing is sent
  to the API. An entry marked `inactive` is refused the same way on a
  form and found by a filter. The rule is one function
  (`internal/web/lookups_sources.go` `pickedEntry`), which every finder
  and check of a picked value goes through; a person who may not read a
  list keeps the typed field, judged as before.
- **The expense form's employees are the form's company's** (decided at
  integration): the list is searched and what was picked is found with
  the company chosen on the form. The suppliers' and the customers'
  pickers of the other forms are still the tenant's.
- **A refused partner says its real reason** (product owner
  2026-12-28). The API refuses a partner that cannot be named under one
  code for four reasons and says which in the problem's detail; the
  workspace reads it (`internal/web/partner_reason.go`) for
  `payables.supplier_not_usable`, `procurement.supplier_not_usable`,
  `leases.lessor_not_usable`, `receivables.customer_not_usable` and
  `sales.customer_not_usable`, and shows the reason's own sentence. The
  workspace matches the detail's English wording: a contract field for
  the reason would be the durable form, and is not in this batch (a
  screens-only change).
- **The lookup's reads are outside a page's six reads** (ADR-0052 §10).
  A form reads one list for each of its drop-downs, so the pick lists
  cannot be one of a page's six calls. The screens' inventory names the
  read once, `opPickList` (`listLookupEntries`, a lookup:
  `Operation.Lookup`), for the lists a page reads and for the lookup that
  finds what was picked; `TestScreensAgainstTheContract` counts it with a
  send's lookups, within 40 calls for a route. The three lanes had three
  names for it (`opPickList` among the six, `opPickLists` and `opPicked`
  outside); one is kept. The inventory names the operation, not how many
  lists a page reads: a page's number of lists is bounded by its form's
  drop-downs, not by a test.
- **A filter bar's field of a person who may not read the list** stays
  the plain field it was, without the words that say so: the hint breaks
  the bar's one line (`TestFilterBarsInTheBrowser`). A form keeps the
  typed field with its hint.
- **Left typed in Finance:** the consolidation's fiscal year and period
  (five fields: the fiscal kinds are a company's, a group has none) and
  its group account (no kind), a partner's tax number scheme (two fields,
  no kind), the employee on the expense employees' assignment form (the
  kind exists; the form was in no lane), and the document references
  (out of the programme, §6).

## As built (batch 153: Stock and supply, Purchasing and Sales, lanes lst, lp and ls)

A screens-only change: no contract, API, migration or session change.
116 fields became pick lists (Stock and supply 35, Purchasing 50, Sales
31); 126 are still typed (`internal/web/ui/testdata/typed_fields.txt`).

- **An entry no longer chosen anew is left out of a form's lists**
  (decided at integration). The workspace's read of a list dropped the
  API's `inactive` flag, so drop-downs offered retired units and
  reasons. The flag is now kept (`ds.Entry.Inactive`): a form's
  drop-down and a column's list leave such an entry out, and keep the
  one the field holds, shown as its own option; a filter's drop-down
  keeps every entry (`ds.Choose`, `ds.Among`, `Lookup.Filter`). The same
  holds for a search: a form's picker says it is a form's (`form=1`,
  `ds.PickForm`) and is answered the entries still chosen; a filter's
  picker (`ds.Pick.Filter`, set by `inBar` and `Lookup.Among`) leaves
  the flag out and is answered every entry. What a form sends is still
  refused by `pickedEntry` either way.
- **A fiscal year without an open period is still chosen** (decided at
  integration). The API flags such a year `inactive`, and it is the year
  a year-end close and a carry-forward are started for; the workspace
  does not treat the flag of `fiscal_year` as "retired"
  (`lookupSource.closed`).
- **An id in a picker's field is held to the picker's rule** (product
  owner 2026-12-28: a picker is never a free-text box). A form shows an
  id where it could not name what a document holds, and sends it back.
  On a form an id is taken when the document the form changes names it
  (`withHeld`, set by the sends of an order's, a requisition's and a
  contract's draft, an invoice's change and a parked entry's change), or
  when it is the id of an entry of the kind's list, read with the form's
  company, that is still chosen anew (`pickedID`, the list's first
  page); any other id is refused with "Choose an entry from the list."
  and nothing is sent. A filter takes an id as it is: links name what
  they filter by so, and a filter sends nothing. A person who may not
  read the list sends an id as before. In a form's lines the id is
  judged by the code's finder within the send's twenty lookups
  (`lookups.named`); past them an id is refused as one code too many,
  where it was taken before.
- **A draft names its supplier from the company's list** for a person
  who reads the pick list and not the suppliers: the API expands a
  supplier only under the suppliers' own read, so an order's and a
  requisition's draft showed the supplier's id, which the picker then
  refused, and a contract's draft showed none (`supplierNumber`). A
  draft's cost center no longer chosen is shown by its code.
- **Accounts on the purchasing and sales forms are found in the pick
  list** for a person who reads it, whatever the chart's own page holds
  (`pickedAccounts`, `pickedOf`, both `pickedCodes`): an account blocked
  for posting in the company is on the chart's page and is no entry to
  choose.
- **The mass price change selects among what exists**: its condition
  type, price group and customer are a filter's lists and offer the
  entries no longer chosen anew (lane ls's judgement, kept).
- **A movement's reasons are every movement type's.** The API's kind
  `movement_reason` answers each code once, with no movement type, so
  the movement form's list cannot be narrowed to its type without a
  contract change (a movement type parameter on the kind). The API
  refuses a reason of another type.
- **Party pickers are a company's** on every form that has one
  (supplier, customer, bill-to, payer): searched and found with the
  form's company. Consequence, for the product owner: the API's list of
  a company holds only the partners set up in it, so a customer without
  company data, which the API accepts on a quotation, on a price record
  and as a bill-to party, is neither offered nor accepted there.
- **Left typed in the three modules:** item keys (seven fields: the
  catalog's, the contract's, the RFQ's, the sales order's, the price
  form's, the quotation's and the sales prices' filter; a kind of the
  item keys in use would be needed), serial numbers (four fields that
  hold several codes at once: the kind `serial_number` exists, the
  field would have to repeat), the material form's two language tags
  with a region (the shipped list of languages has none; a kind of
  language tags would be needed), and outside the guard's list the
  codes held several in one text area (a count's and a mass change's
  materials, an RFQ's invited suppliers, the mass price change's item
  keys) and the order form's contract and contract item (document
  references, §6).

## As built (batch 154: Controlling, Administration, assets, leases, revenue and Analytics, lanes lc, la and las; the roll-out closed)

A screens-only change: no contract, API, migration or session change.
95 fields became pick lists (Controlling 48, Administration 16, assets,
leases, revenue and Analytics 30, and at integration the employee on the
expense employees' assignment form); one field left the guard (below);
30 are still typed, the agreed exceptions
(`internal/web/ui/testdata/typed_fields.txt`).

- **What is a list now.** Controlling: an allocation cycle's account,
  sender and receivers, a key figure's unit, the allocations' and the
  settlements' fiscal year and period, a plan's batch, copy and file
  forms and the plan lines' filters (year, period, cost center, profit
  center, account), an internal order's cost center, order type, budget
  years and the order a budget moves to, the orders' filter by type, a
  cost center's category, the Controlling reports' year, periods, account
  and customer. Administration: a permission on a role's grant, on a
  segregation-of-duties rule and on a control's link, a new company's
  country and local currency, an org unit's region (the company's tax
  jurisdictions), an agent's budget currency, a legal hold's and an
  archiving run's fiscal year and a hold's partner, the number ranges'
  and the country packs' filters, and on the form that asks an agent for
  a run its company, role, plan category, customer and material. Assets,
  leases, revenue and Analytics: an asset by its number (the list's
  filter, an acquisition, a retirement's and a transfer's asset and
  receiver), an acquisition's offset account and currency, a new asset's
  and a transfer's cost and profit center, an asset's views' and its
  change's year and period, the depreciation, lease and revenue
  recognition runs' year and period, a lease's lessor and cost center and
  the leases' filter by lessor, a metric watcher's plan category and
  currency, the explorer's fiscal year.
- **Kinds added to the workspace's sources**, each one the API served
  already: `permission`, `legal_entity`, `role`, `asset`, `plan_category`,
  `internal_order`, `internal_order_type`, `cost_center_category`. Two
  lanes had a constant each for `plan_category`; one is kept
  (`ui.LookupPlanVersion`), as one `yearFilter`.
- **The order a budget moves to may be one not released** (lane lc,
  kept: an agreed exception to "no inactive entries on forms"). The
  API's list flags an internal order `inactive` unless it is released,
  and the order a budget moves to need not be released: the transfer
  form's receiving order is searched and found as a filter's is
  (`soughtIn`, `intOrderByCode`), so it offers and takes an order of any
  status. The API judges the transfer.
- **A legal hold's partner may be one the list leaves out** (decided at
  integration: an agreed exception to "a picker is never a free-text
  box"). The API's list of business partners leaves out a partner whose
  personal data is blocked and flags one that is not active; a hold is
  placed on exactly such partners, and it is what keeps a blocked
  partner's records from the deletion run. Lane la's picker refused them.
  A number that is no entry of the list is taken when the partners' own
  read (`listBusinessPartners` by number, under the person's own
  permission) has a partner under exactly that number
  (`recordsPartnerKept`); the start of a number, a name or a number of
  no partner is refused as on every picker. A person who holds the
  lookup's permissions and may not read partners cannot name such a
  partner: the durable form is a flag on the kind that includes them,
  a contract change.
- **The employee on the expense employees' assignment form is a list**
  (integration; the kind existed and the form was in no lane): searched
  in the form's company and found there as on the expense report
  (`expEmployee`).
- **A control's sign-off period left the guard.** It is a control
  period, written as the control's frequency has it (`2026-12`,
  `2026-Q4`, `2026`), not a company's fiscal period; the guard knew it
  by the name `period` alone. It is named in the guard's `otherMeaning`
  and is not counted as typed.
- **An agent run's parameters are the tenant's lists.** The form names
  its company by code, not by the id a company's list is read with, so
  its customer and material are searched tenant-wide, and its plant,
  whose list is a company's, stays typed (outside the guard's list: the
  form draws its parameters by name).
- **A lease's correction sends back what the contract holds**: a lessor
  or a cost center left unchanged is sent by the contract's own id,
  whatever its list says of it today (a lessor since blocked does not
  stop a correction of the cost center).
- **Step 3: the guard is closed.** `TestFixedFieldsArePickLists` refuses
  a typed field of a known kind that is not one of the exceptions
  listed; the list holds exactly `typedFieldsCeiling` fields (30), which
  is never raised; and every exception stands in a group that opens with
  the reason it stays typed.
- **The fields left typed across the product, and what each needs:**
  1. Item keys, 8 fields (the catalog's, the contract's, the RFQ's, the
     sales order's and its price form's, the quotation's, the sales
     prices' filter and the plan/actual report's filter): a kind of the
     item keys in use.
  2. Serial numbers, 4 fields (a purchase order's issue, a return's
     receipt, a stock transport order's goods issue and receipt): the
     kind `serial_number` exists; the field holds several numbers and
     would have to repeat.
  3. An allocation cycle's basis accounts, 1 field: the kind `account`
     exists; the field holds several accounts and would have to repeat.
  4. The consolidation's fiscal year and period, 5 fields: the fiscal
     kinds are a company's; a kind of a group's years and periods.
  5. The consolidation's group account, 1 field: a kind of a group's
     chart.
  6. An analytics metric, 4 fields (the explorer, the forecast, the
     metric watchers' filter and form): chosen from the governed model
     where the person may read it, typed otherwise; a kind of metrics
     under the lookup's permissions.
  7. The asset history sheet's asset class, 1 field: a kind of asset
     classes.
  8. The number ranges' filter by document type, 1 field: a kind of the
     document types number ranges exist for (`journal_document_type`
     lists a journal entry's alone).
  9. A partner's tax number scheme, 2 fields: a list of schemes, which
     exists nowhere in the backend.
  10. A material's two language tags with a region, 2 fields: a kind of
      language tags.
  11. An agent's model alias on the user form, 1 field: a kind of the
      models an agent may run on.
  Outside the guard's list, as before: the document references (§6),
  the codes held several in one text area (batch 153), the movement
  reasons of every movement type (a movement type parameter on the
  kind), and an agent run's plant.
- **A list that holds nothing leaves its field typed** (review of the
  batch): a new org unit's region in a company whose tax codes name no
  jurisdiction, and a hold's and an archiving run's fiscal year in a
  company without one, are typed as before the lists, as the change
  form's region already was (`listedOrTyped`); a drop-down of nothing
  could name no value.
- **A period's drop-down offers closed periods too.** The workspace's
  period numbers drop the API's flag (`periodNumbers`, since batch 152),
  as a fiscal year's does; the API refuses a posting in a closed period.
- **Not done, and still the tracker's:** the crawl and the walk through
  the portal with the product owner that close the roll-out's leaf.

## As built (batch 155: lists for the 30 fields left typed, lanes lkk, lks and lrep)

Product owner, 29 December 2026: "for the 30 remaining fix it and create
list". Of the thirty exceptions of batch 154, twenty-five lacked a list
to choose from and five held several codes in one field. After the
batch the guard's list (`internal/web/ui/testdata/typed_fields.txt`)
holds 2 fields, its ceiling 2: 23 fields are pick lists, and 5 leave the
guard (`otherMeaning`), each under its reason below: 2 typed by nature
and 3 that suggest their list and take a value it does not hold.

| The 30 fields | Now |
|---|---|
| Item key, 8 | 4 pick lists (the quotation's and the sales order's held to the keys in use, 2 filters not held); the request for quotation's and the contract's suggested, taking a key not in use yet, out of the guard; the catalog item's and the sales price's own key typed by nature, out of the guard |
| Serial numbers, 4 | a line a number, searched; 3 held to the list, a returns receipt's takes a number the list does not hold and is out of the guard |
| An allocation cycle's basis accounts, 1 | a line an account, searched and held to the list |
| A consolidation's fiscal year and period, 5 | drop-downs of the group's years and periods |
| Group account, 1 | searched in the group chart |
| Analytics metric, 4 | the model's choice, else the pick list |
| Asset class, number range document type, model alias, 3 | drop-downs |
| A material's language tags, 2 | searched in the workspace's own list |
| A partner's tax number scheme, 2 | **typed**, with the schemes in use suggested: the guard's two lines |

### The kinds (lane lkk)

Ten kinds are added to `listLookupEntries`, all under
`lookup.code.read`, none a party kind; no operation is added (860 of the
ceiling's 896), and no permission: a role that reads the code lists
reads these.

| Kind | Scope | Read from | Owner |
|---|---|---|---|
| `item_key` | the tenant, narrowed by a company | the materials' numbers, the active catalog items' keys, the price records' keys, each once | `materials`, `procurement`, `sales`, merged by `lookup.Merged` |
| `group_fiscal_year`, `group_fiscal_period` | a consolidation group (`group_code`) | the parent's years and regular periods in the leading ledger | `consolidation.Endpoints.LookupOfParent` over `ledger.LookupLeadingFiscalYears` and `LookupLeadingFiscalPeriods` |
| `group_account` | the tenant | `consolidation.accounts` of the active configuration | `configuration.CodeLists` |
| `asset_class` | the tenant | `asset_classes` of the active configuration | `configuration.CodeLists` |
| `analytics_metric` | the tenant, the caller | the governed model of the active configuration | `analytics/endpoint.Endpoints.LookupMetrics` |
| `number_range_document_type` | the tenant, narrowed by a company | `config.number_range` | `configuration.LookupNumberRangeTypes` |
| `tax_number_scheme` | the tenant | `partner.tax_number_scheme` since ADR-0088 (before: `partner.tax_identifier`, and `AE_TRN`) | `partner.LookupTaxNumberSchemes` |
| `language_tag` | the tenant | the shipped languages and the tags of the tenant's materials | `materials.LookupLanguageTags` |
| `model_alias` | every tenant | `modelalias.Aliases` | `identity.LookupModelAliases` |

- **A scope besides the company: `group_code`.** A consolidation group
  has no id and no legal entity: it is a code of the configuration
  (ADR-0059 §3). The operation takes `group_code` (the pattern of a
  group's code), a kind kept per group is flagged `NeedsGroup` and
  refused without one (422 `lookup.group_required` naming `group_code`,
  a new problem code), `lookup.Query.Group` carries it to the provider
  and a page token is bound to it. A group the active document does not
  have and one whose parent and members the caller may not all act in
  are answered alike, 422 `request.reference_not_found` on `group_code`,
  as `getConsolidationGroup` answers both with one 404. Every other kind
  ignores the parameter.
- **A group's years and periods are its parent's in the leading
  ledger**, the periods 1 to 12 alone: exactly what `targetOf` checks a
  run's period against (`consolidation.period_unknown`,
  `consolidation.special_period`). They are coded and named as
  `fiscal_year` and `fiscal_period` are (`2026`, `2026-03`), so the
  workspace reads a period's number as it does a company's. None is
  flagged inactive: a run consolidates a closed period. The list does
  not promise a run: the rates, the members' calendars and a run in
  progress are judged when it is created.
- **The group chart is the tenant's**, one for every group (ADR-0059
  §3), so `group_account` asks no group. It is the active chart: a run
  names its accounts from the configuration version it recorded, so an
  account an old run used and the chart has since lost is not listed.
- **An item key is free text**, and no table holds the keys: `item_key`
  lists those in use where a key is master data. A material's number is
  a key every item key field takes, named by the material's description
  and flagged inactive when the material is blocked; an active catalog
  item's key and a price record's key are named by themselves (a price
  record holds no name, and suppliers describe one key each in their own
  words). The keys of documents (a contract's, an RFQ's, an order's
  items) are not read: they are what was entered, not what may be chosen.
  One kind serves the sales and the purchasing forms; a form of either
  sees the other's keys too. A key not yet used anywhere is not in the
  list, though the API takes it.
- **A metric is listed only to a caller who may read its data**: every
  permission a query of the metric alone reads with
  (`Endpoints.Permissions`: its datasets', `tenancy.org.read`, those of
  the names it shows) must be usable, a permission barred by a
  segregation-of-duties rule counting as not held (`authz.Effective`).
  That is the rule that refuses the query, so the list names no metric of
  data its reader cannot see. `analytics.query.run` is not asked: a
  metric watcher is set without it. `getAnalyticsModel` still lists every
  metric to a holder of `analytics.query.run`; it is not changed.
- **`asset_class` is the tenant's classes**, not narrowed by a company:
  the history sheet shows a class a company has since dropped its
  accounts for.
- **`number_range_document_type` reads the ranges' table**, as
  `listNumberRanges` does, for the companies the caller may act in, so
  the list is what that filter finds. A type the filter's pattern cannot
  name (the table allows a digit) is left out.
- **Tax number schemes: none invented** (superseded by ADR-0088, the
  product owner's list of 2026-12-30). Nothing in the backend defines
  the schemes of a country: `TaxIdentifier.scheme` is any text of the
  form `CC_NAME`, and neither the configuration nor a country pack lists
  them (no pack is read or changed). The list is the distinct schemes
  the tenant's partners hold, and the one scheme the system itself reads
  by name, `AE_TRN`. Its source, checked at integration: the constant
  `partner.UAETaxRegistration` (`internal/partner/ports.go`), on main
  before this batch and read by name by
  `receivables.registeredRecipient` (a reverse-charge recipient must
  hold it),
  the UAE e-invoice's buyer (`app/einvoicesales.go`), the tax audit file
  (`app/taxaudit.go`) and the SAP customer import
  (`integration/customers.go`). It is a fact of the code, not of a pack
  and not invented for the list, so it stays. A scheme no partner
  holds yet is not offered. **For the product owner and the tax
  adviser:** whether a country's schemes should be a list of the country
  pack (which would be tax content, signed), and which they are.
- **Language tags: shipped and in use.** A material's description takes
  any well-formed BCP 47 tag of a language with an optional script and
  region (`langtag.Canonical`), which no list can hold. `language_tag`
  is the languages the workspace ships in (`en`, `fr-CA`;
  `TestShippedLanguages` holds the list to the catalogs' files) and the
  tags the tenant's materials carry, a removed description's left out.
  An entry's name is its code: a tag's name depends on the reader's
  language, which the workspace knows and the API does not. No table is
  added. The kind is what an API consumer is offered (the tags in use);
  the screens do not read it (the screens, below).
- **Model aliases are the platform's four** (`modelalias.Aliases`), what
  `identity.unknown_model_alias` checks: the AI policy routes every alias
  and can switch none off. A known alias can still be refused for an
  agent above level 0 not certified on the routed model
  (`identity.autonomy_uncertified`), which depends on the agent and is
  not a list's rule.
- **Migrations 000704 to 000711**, since the lists were measured at
  100,000 rows before and after: `item_key_norm`, the capitals of a
  price record's and a catalog item's key, nullable columns a trigger
  writes on entry (no table is rewritten, 06 §6.4; the backfill, a
  migration of its own (000711) so that reads go on while it runs, holds
  `price_immutable` off for its one statement and writes nothing that
  was recorded, and moves no catalog item's version), their prefix
  indexes and the keys' order indexes with the
  company beside the key, and the two indexes the languages of the
  materials' descriptions are found by. The tax number schemes use the
  existing `tax_identifier_fingerprint`. `lookup.Distinct` reads a
  column's few values among many rows by one index probe a value.
- **Walkthrough step 224** (`step_pick_lists_remaining`): the claims app
  of step 223 reads the MAPLE group's years and periods, the group
  chart, the asset classes, the number ranges' document types, item
  keys, tax number schemes, language tags and model aliases, is refused
  a group's list without a group, and is listed no metric; Carla is
  listed the journal's.
- **The backfill is one statement a table** (000711), not batches: the
  two tables are master data, and a write to either waits until the
  migration has committed, since disabling a trigger locks out writers;
  reads go on.
- **For the January backlog, not this batch's:** migrations 000696 and
  000697 (batch 151, on main) backfill inside the transaction that adds
  their column, which this batch's 000704 and 000711 avoid; they are
  immutable and are not touched.

### The screens of the fields that waited for a kind (lane lks)

On the ten kinds, in the workspace alone.

- **Item key (2 held to the list, 2 suggested, 2 filters, 2 typed by
  nature).** The contract's, the request for quotation's, the
  quotation's and the sales order's item key is a search of the keys in
  use (`item_key`, in the form's company). The quotation's and the sales
  order's are held to the list (`keysPicked`, on `pickedEntry`): a key
  that is no material's number, no active catalog item's key and no
  price record's key is refused on its field with nothing sent, and a
  key is sent as the list spells it, since the API compares a key
  exactly. Two keys that differ in case alone are two keys: the entry
  spelled exactly as typed decides (sent, or refused when it is no
  longer chosen anew), and only without one the entry that differs in
  case (`pickedEntry`; review of the batch, where the first match
  whatever its case sent the other key). **A request for quotation's
  and a purchasing contract's key is suggested, not held** (review of
  the batch; lane lks had held them): they ask for or agree on what may
  be no material, no catalog item and no priced key yet, the API
  requires the key and takes any, and held to the list such a document
  could not be written at all. The key is sent as the list spells it
  when it is one (a key typed small names the key in use, so no
  `chair-01` comes into being beside `CHAIR-01`), else as typed
  (`keysSuggested`), also when the list cannot be read, the items' hint
  says so, and the two fields leave the guard (`otherMeaning`). For the
  product owner to overrule: the quotation's and the sales order's key
  stay held, so a line for something with no material and no price
  record needs its price record or material first. The sales prices' and
  the segment margin's filters search the same list and are not held to
  it: a filter finds what was recorded under a key. The catalog item's
  form and the sales price's form stay typed and leave the guard
  (`otherMeaning`): they bring a key into being, which no list can hold
  before. A person without `lookup.code.read` types the key as before,
  and the API judges it.
- **A consolidation's fiscal year and period (5).** The runs' filters,
  the new run's form and the group's asset history sheet choose the year
  from the group's years (`group_fiscal_year`) and the period from the
  numbers of its regular periods (`group_fiscal_period`); the workspace's
  lookup takes the group under `group_code`, a code of the API's pattern
  or 400, and answers nothing without one. The new run's year is asked
  for again when the group changes, and so is its period (integration):
  the workspace's lookup answers a group's periods as the numbers the
  field holds, each once (`lookupSource.numbers`, on `periodNumbers`),
  so the drop-down asked with another group gets that group's numbers.
  The API's kind keeps the shape of `fiscal_period` (`2026-03`). With no
  group chosen (a filter of every group) the lists are those of the
  groups offered, each year and number once and the years unnamed, as a
  filter of every company does it (batch 152); with more than eight
  groups, or none that has periods, the fields stay typed.
- **The group account of a run's balances (1)** searches the group chart
  (`group_account`) and is not held to it: a run of an earlier year may
  hold an account today's chart lacks.
- **An analytics metric (4): the model's choice kept, the kind the
  fallback.** Where the analytics model is read its own choice of
  metrics stays (the page reads the model for its dimensions anyway and
  it names every metric the person may query). Where it cannot be read,
  the watcher's form, the explorer and the forecast choose the metric
  from `analytics_metric`; the watchers' filter, which never read the
  model, always does. A person who reads neither types the name.
- **The asset history sheet's class, the number ranges' document type,
  an agent's model alias (3)** are drop-downs of `asset_class`,
  `number_range_document_type` (the company's when one is chosen) and
  `model_alias`; a list that holds nothing leaves the field typed
  (`listedOrTyped`). The model aliases are read where the form shows an
  agent's fields, as its currencies are.
- **A material's language tags (2): the workspace's own list**
  (integration; lane lks had merged the API's kind with the Unicode
  CLDR's tags). One place holds the list a person chooses from: the
  workspace ships the CLDR's locales that fit a material's language (a
  language with an optional script and region), by code, named and
  searched in the person's language (`languageTags`), exactly as it
  ships the languages and the countries (`lookups_static.go`, batch
  151). The API takes any well-formed tag, so no list of its own can be
  the set, and its kind `language_tag` (the tags in use) would stop the
  first description in a new language; the screens do not read it, and
  the list needs no permission. The fields are held to the list
  (`languagesPicked`); a tag the material holds already, written through
  the API in a form the CLDR does not list, is sent back as it is. For
  the product owner to overrule: the kind `language_tag` stays in the
  contract for API consumers though no screen reads it.
- **A partner's tax number scheme (2) stays typed** (a list since
  ADR-0088), the guard's two
  lines (coordinator, 2026-12-29): a closed list would stop the first number of a scheme
  from being entered, and the schemes of a country are tax content the
  product owner and the tax adviser give. The field suggests the schemes
  the tenant's partners hold (`tax_number_scheme`) and sends whatever is
  typed. Open for the product owner: a defined set of schemes per
  country, after which the two fields become a list.
- **Tests.** The guard (`TestFixedFieldsArePickLists`) on the samples of
  `ui/lookups_lks_test.go`; one test a family under the lookup's
  permission alone (`lookups_lks_test.go` and the earlier lanes' tests,
  extended); in a browser the sales order's item key
  (`TestSalesOrderPickListsInTheBrowser`) and a material's language
  (`TestMaterialLanguagePickListInTheBrowser`).

### The repeating fields (lane lrep)

No new kind and no new script: the five fields that held several codes
in one text field are a line a code, each a search picker.

- **A repeating field is the document lines the design system has**
  (`ds.EditLines`), one column, a line a value: those sent, then one
  empty line. A line left empty names nothing, so a value is taken out
  by clearing its line. The values go to the API in the list it took
  when one field held them all (`serial_numbers`, `basis_account_ids`),
  in the lines' order.
- **More lines are asked for by a button that sends nothing to the
  API** (a submit, `op=add`; the basis accounts' `op=add-basis`, since
  the cycle's form has the receivers' button already): the form is
  drawn again as sent, nothing judged, no list read, under the same
  idempotency key where the form keeps one. It stands beside the form's
  own button and after it (`ds.ActionForm.Also`), so the form's own
  button stays its first, the one Enter presses.
- **Serial numbers** (a purchase order's intercompany goods issue, a
  stock transport order's goods issue and goods receipt, a returns
  order's receipt): the workspace's kind `serial-number` is the API's
  `serial_number`, read under `lookup.code.read`. Each item has its own
  field name (`serial_numbers_<item>`), a field a number, written in
  capitals. A stock transport order's numbers are searched and checked
  in the order's company, which travels with the form (a company the
  person may not act in reads no list, so nothing is sent), a returns
  order's are searched in its company; an intercompany goods issue's in
  every company the person may act in, since the order names its supplying company by code
  alone. An item shows one empty line; asked for more, an item that
  names a number already gets five, as its material has serial numbers,
  one a unit.
- **The picker's rule holds for each number of the three postings out
  of stock** (a purchase order's issue, a stock transport order's goods
  issue and goods receipt; `pickedOnce` over `pickedEntry`): one that is
  no entry of the list is said on its line
  and nothing is sent. Within the form's 20 lookups, shared with its
  batches; past them the API judges a number as before. A person who
  may not read the list types the numbers, a field a number, with the
  hint said once.
- **A returns receipt takes a serial number the list does not hold**
  (coordinator, 2026-12-29; lane lrep had held it to the list). A unit
  sold before the company kept its stock here was never recorded, and it
  must still come back: the API writes a serial number a receipt names
  for the first time. The field suggests the company's serial numbers
  as the person types and says that the whole number of another unit
  may be typed (`SerialPicks.Open`); nothing is asked of the list when
  the receipt is sent. It leaves the guard through `otherMeaning` under
  that reason; `TestReturnsReceiptSerialsUnderTheLookupAlone` proves an
  unknown number is sent.
- **A goods receipt against a purchase order keeps its text area**
  (`serials_<item>`, outside the guard's list as before): it names new
  serial numbers, which no list can hold.
- **An allocation cycle's basis accounts** are searched in the
  company's accounts and found through the lookup with the ids the
  cycle takes, as its assessment account is; an account the list does
  not hold is said on its line, what the API says of them as a whole
  over the lines. A person who may not read the list types each with
  the form's suggestions, as before.
- **Not done:** the API's refusal of one basis account
  (`basis_account_ids[1]`) is said in the page's notice and not on the
  account's line, as before the lines; a field for each unit of an
  item at once would need the item to say that its material has serial
  numbers, which an order's item does not.
- **The form ledger no longer waives the refusal** of a stock transport
  order's goods issue and goods receipt: a serial number the list does
  not hold is a wrong input the page refuses, and
  `TestRoundTripsOfSerialNumbers` shows it against the real API.
- **The typed fallback takes a field a number**: a comma no longer
  splits one field into several numbers, since a line is a number.

### Still typed, and why

- **The guard's list (2; none since ADR-0088):** the customer's and the
  supplier's tax number scheme. The list waits for a defined set of schemes per country, tax
  content the product owner and the tax adviser give; none is invented.
- **Out of the guard (`otherMeaning`), 5 of the 30:** typed by nature, a
  new catalog item's and a new sales price's item key (they bring the
  key into being); suggested from their list and taking a value it does
  not hold, a returns receipt's serial numbers (a unit never recorded)
  and a request for quotation's and a purchasing contract's item key (a
  key not in use yet). Since batch 154, a control's sign-off period.
- **The try-out's roles** need nothing new: the kinds are read under
  `lookup.code.read`, which the story's job roles hold since batch 151
  (`JOB_BASE` in `scripts/walkthrough.sh`).
