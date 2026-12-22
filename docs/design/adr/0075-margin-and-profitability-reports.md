# ADR-0075: Margin and profitability reports

**Status:** accepted (T92b, 2026-11-12; decided by default under ADR-0053 d;
`go-reviewer` had no blocking finding on T92b's last commit). It decides
the two reports of the tracker's group Controlling › Profitability and
margin analysis that `docs/design/plan-breadth-week3.md` details, the
margin report from the general ledger (T92b, built first) and net revenue
by profitability segment (T92a). Each slice records what it built under
"As built". The defaults taken and the questions left are listed at the
end for the product owner's digest.

## Context

The product owner asked for a first usable version of every capability in
scope by 2026-12-01, the main path only (2026-11-10, breadth first).
`plan-breadth-week3.md` details the group as two slices and asks T92b,
the first built, to write this ADR.

What the design already settles:

- Profit centers are the ledger's master data, and every profit and loss
  line of a company with profit center accounting carries one, entered or
  derived at posting (ADR-0050 §5). The ledger keeps balances by account
  (`ledger.period_balance`) and by assignment
  (`ledger.assignment_balance`, ADR-0050 §7), and its reports add the
  lines of entries the projector has not reached yet, so they are exact at
  the read.
- The controlling context reads the ledger only through the ledger's
  published port `ledger.AssignmentBalances`, in the request's transaction
  under row-level security (ADR-0050 §2, §8; ADR-0003).
- An account has a type (asset, liability, equity, revenue, expense) in
  the configuration's chart, one chart per company, named after the
  company's code (03 §3.5, §3.7).
- No stock is kept and nothing posts a cost of goods sold: cost of sales
  is posted by a person, by journal entry, at period end (planning
  default, product owner 2026-11-12; `plan-breadth-week3.md`,
  Boundaries). The margin report shows what the ledger holds.
- A report read has a budget of 3 s at p95; no segregation-of-duties rule
  is added; no event is offered as a webhook (`plan-breadth-week3.md`,
  What every slice reuses). ADR-0005 (money in minor units), ADR-0053
  (slices, headless first), REVIEW.md's API-consumer classes (an amount
  with its currency, a report with its totals, paging where rows grow).
- The plan's default 8: profitability is net revenue by customer and item
  key from posted billing and credit memos; the margin report takes
  revenue and the named cost of sales accounts from the ledger by profit
  center.

Nothing settles how the cost of sales accounts are named, what exactly
the report adds up, what happens to lines without a profit center, and
who may read it. This ADR decides them at the level the slices need.

## Decision

### 1. Two reports of the controlling context, computed on read

Both reports are the controlling context's (`internal/controlling`) and
store nothing.

- **The margin report** (`GET /v1/margin-report`, T92b) is from the
  general ledger: a company's revenue, cost of sales and margin by profit
  center over a range of periods of a fiscal year. It is the report with
  a cost side.
- **Net revenue by profitability segment**
  (`GET /v1/profitability-report`, T92a) is from the sales documents: per
  customer and item key the billed gross value, discounts, credit memos
  and net revenue. It has no cost side (no cost of goods sold is posted
  per item), and says so.

The two are not reconciled line by line: the first reads what was posted
to revenue accounts, whatever its source, the second what was billed.

### 2. The cost of sales accounts are configuration

Revenue needs no setting: it is the balance of the chart's accounts of
type `revenue`. Which expense accounts are cost of sales is the tenant's
choice, in the configuration document's controlling section:

```yaml
controlling:
  margin_report:
    - chart: "3000"                 # a company's code: one chart per company
      cost_of_sales_accounts:
        - from: "5000"              # one account
        - from: "5100"              # or a range, inclusive
          to: "5199"
```

- A chart is named at most once and is a company of the document. It
  names at least one account or range.
- `from` and `to` are account numbers compared as the cash derivation's
  account ranges are (`config.AccountDerivation.Covers`: all-digit
  numbers padded to ten places); `to` is not before `from`.
- Each account or range covers at least one account of the chart, and
  every account it covers is of type `expense`: a revenue account would
  count on both sides of the margin, and a balance sheet account is no
  cost. Both are validation errors, so a mistyped number does not
  silently report a cost of sales of zero.
- A change of the section is tier 2 (operational): it posts nothing and
  changes what a report says, as a metric's definition does. The rest of
  the controlling section stays tier 3.
- A chart the section does not name has no cost of sales accounts: the
  report shows the revenue, a cost of sales of zero and
  `cost_of_sales_named: false`.

No country pack ships the section: which accounts are cost of sales
depends on the company's own chart.

### 3. What the report adds up

For one legal entity, one fiscal year and a range of fiscal periods
(1 to 16 by default, the special periods included), in the leading
ledger, in the legal entity's local currency:

- **revenue**: credits less debits on the accounts of type `revenue`;
- **cost of sales**: debits less credits on the named accounts;
- **margin**: revenue less cost of sales.

A row per profit center with a revenue or a cost of sales that is not
zero, by the profit center's code, with its id, code and name. The profit
center of a line is the one the profit center report shows it on
(`GET /v1/profit-center-balances`): entered, or derived at posting.

The lines that carry no profit center (a company without profit center
accounting, or lines posted before it was turned on) are **one last row,
`unassigned`**, present when its revenue or cost of sales is not zero. It
is the company's figures less every profit center's, so the rows add up
to the **totals**, the company's revenue, cost of sales and margin, which
every page carries.

The figures are integers of minor units added and subtracted, so they are
exact (ADR-0005). The company's balances (as the trial balance reads
them), the profit centers' (as the profit center report reads them) and
the unassigned row are read in **one statement**
(`ledger.AssignmentBalances.Margin`), so they are of one database state:
a posting committed between two statements cannot make the rows and the
totals differ. A sum beyond a 64-bit amount fails the read; it is never
shown wrapped.

Amounts are in the company's local currency alone. The report in the
group's currency and across companies is later (the plan's "Later").

### 4. The read

`GET /v1/margin-report` takes `legal_entity_id`, `fiscal_year`,
`fiscal_period_from`, `fiscal_period_to`, `page_size` and `page_token`.
The answer carries the selection, the currency, `cost_of_sales_named`,
the numbers of the chart's accounts counted as cost of sales, the totals
and one page of rows. Profit centers are master data that grows, so the
rows are cursor-paged (04 §4.5) by code; the unassigned row is the last
row of the last page, and no page holds more rows than asked for.

A legal entity that does not exist or that the caller may not act in is
answered as missing (422 `request.reference_not_found`), as a plan batch
answers it. A tenant without a leading ledger has no figures.

### 5. Permissions and agents

- `controlling.margin.read` reads the margin report;
  `controlling.profitability.read` the profitability report (T92a).
  Neither is an approval permission, and no role holds either until it is
  granted.
- The margin report's figures are ledger amounts, so the caller also
  needs `ledger.entry.read`, as for the trial balance and the order
  balances (`x-also-permissions`).
- Both are reads and so agent tools, as the other reports are. Nothing in
  this ADR writes, so no event is published and nothing is audited.
- No segregation-of-duties rule is added (product owner, 2026-11-12).

### 6. Net revenue by profitability segment (T92a)

Decided by default while building T92a (ADR-0053 d), where §1 left the
report's detail open:

- **Segments.** A segment is a customer and an item key, the key of the
  sales order item a billing item bills. The items without a key are one
  segment of their customer, with no `item_key`.
- **What is counted.** A posted billing document counts in the period its
  posting date falls in, a posted credit memo request (T85d) in the
  period of its own posting date, in the billing item's segment. A
  billing document not yet posted, an approved request not yet posted and
  a returns order count nothing. Regular periods only (the sales
  documents carry dates, not special periods): `fiscal_period_from` and
  `fiscal_period_to` default to the year's first and last, and a number
  that is no regular period is 422 `controlling.period_not_regular`.
- **Gross value and discounts.** An order item's gross value is its price
  condition, the first of its conditions (ADR-0067 §11), and its discount
  that less its net value; an item priced without a procedure has no
  discount. A billing item that bills the order item in one part takes
  the whole; parts share it as billing shares the net value (`billable`):
  the discount × the net billed so far, the part included, ÷ the item's
  net value, rounded half away from zero, less the same for the parts
  before it in the order the documents were created. The parts of a fully
  billed item add up to its discount to the minor unit, and a part's
  share never changes once billed. Net revenue is gross value less
  discounts less credit memos, so the rows add up to the net of the
  period's posted billing documents less its posted credit memos.
- **Currency.** Amounts are in the company's local currency. A billing
  document or credit memo in another currency is not converted (no rate
  is stored on the sales documents, and revenue recognition refuses them
  likewise, ADR-0068): it is left out, and `foreign_currency_documents`
  counts what was left out, so nothing is dropped silently.
- **The read.** The sales context adds the segments up in its published
  port (`sales.Orders.Segments`, in the request's transaction), the
  partner context names the customers (`partner.Payees.Names`); the
  controlling context, which declares both ports, orders the rows by the
  customer's number, its id, the row without a key first and then the
  key, and pages them by that key; `totals` are on every page and
  `includes_cost` is always false. A sum beyond a 64-bit amount fails the
  read.
- **Permissions.** Besides `controlling.profitability.read` the caller
  needs `sales.billing.read` (`x-also-permissions`): the figures are the
  billing documents' amounts, as the margin report's need
  `ledger.entry.read`.

## Alternatives

- **Cost of sales by account type or cost element.** Rejected: a chart
  has many expense accounts that are no cost of sales, and nothing in the
  chart tells them apart; a new account attribute would be a structural
  change of every chart for one report.
- **A financial statement version with margin levels.** That is the
  plan's "Later" (several margin levels and their account groups). One
  list of accounts per chart is the first version, and the section's list
  form leaves room for further keys per chart.
- **The margin in the semantic layer** (a governed metric). Rejected for
  the first version: `revenue` as a governed metric stays the ledger's,
  and the rows adding up to totals with an unassigned row is a report's
  shape, not a metric's. Nothing prevents a metric later.
- **Reading the profit centers' rows and the company's totals in two
  statements.** Rejected: under read committed a posting between them
  would make the unassigned row wrong by its amount.
- **The unassigned row always present.** Rejected: a company with profit
  center accounting has none, and a row of zeros on every report is noise;
  `unassigned` is a flag on the row, so a consumer finds it without
  relying on its position.

## Consequences

- The report is as good as the postings: a period without a posted cost
  of sales shows a margin equal to the revenue. Automatic cost of goods
  sold needs stock valuation, which is outside the required scope.
- The cost of sales accounts are read from the active configuration at
  each read; a change applies to every period from then on, the past
  included, since nothing is stored.
- A read computes every profit center's figures to page them; the budget
  test holds it to 3 s at p95 at the trial balance's volume.

## Defaults chosen (for the product owner's digest)

1. The cost of sales accounts are a list per chart under
   `controlling.margin_report`, each entry one account (`from`) or a
   range (`from`, `to`); a chart is named by its company's code.
2. An account or range that covers no account of the chart, or a
   non-expense account, is a validation error, not a warning.
3. A change of the section is tier 2.
4. The report reads the leading ledger, in the company's local currency,
   every period of the year by default, the special periods included.
5. The unassigned row is shown only when it is not zero; a profit center
   with neither revenue nor cost of sales has no row.
6. Rows are paged by the profit center's code, the totals on every page.
7. An inaccessible legal entity is answered as missing (422), not as an
   empty report: the report's heading needs the company's currency.
8. The margin report needs `ledger.entry.read` beside its own permission.

9. (T92a) Net revenue by segment counts documents in the local currency
   alone and counts those left out; an item's discount is shared over its
   billed parts by their net value; regular periods only; the caller also
   needs `sales.billing.read` (§6).

## Questions

None for the product owner. For the accounting specialist, not blocking:
whether the first version's single margin (revenue less cost of sales)
should be labelled gross margin in the pilot's reports, and which of the
pilot chart's accounts are its cost of sales (the pilot's own
configuration, not shipped).

## As built

### T92b Margin report from the general ledger (migration 000308)

- **Configuration** `controlling.margin_report` (`config.MarginChart`,
  `config.AccountRange`; `internal/config/margin.go`): validated as §2
  says (`validator.marginReport`), tier 2
  (`^controlling\.margin_report`), its charts compared by `chart`
  (`listKeys`). `Config.CostOfSalesAccounts(company)` gives the numbers
  of the company's accounts the section covers, in number order, and
  whether the chart is named.
- **The ledger's port** `ledger.AssignmentBalances.Margin`
  (`internal/ledger/marginbalances.go`): one statement over
  `ledger.period_balance` and `ledger.assignment_balance`, each with the
  lines still queued for projection, the profit centers' rows through the
  profit center report's own query (`profitCenterBalances.rows`), planned
  per call. It returns a page of profit centers after a key, the
  company's figures and the unassigned figures.
- **`GET /v1/margin-report`** (`getMarginReport`,
  `internal/controlling/margin.go`; `x-slo-class: report`): §3 and §4.
  Problems: 400 `request.invalid_parameter` (periods), 400
  `request.invalid_page_size`, `request.invalid_page_token`, 422
  `request.reference_not_found` (`legal_entity_id`), 409
  `config.not_bootstrapped`.
- **Permission** `controlling.margin.read` (migration 000308; not an
  approval permission; `TestMarginReadPermission`). No table.
- **Tests:** `TestMarginReport` (projected and queued entries, a credit
  note, expenses that are no cost of sales, a period range, a profit
  center netting to zero), `TestMarginReportPages`,
  `TestMarginReportWithoutNamedAccounts`, `TestMarginReportRefusals`,
  `TestMarginReportIsExactOrFails`, `TestPlanDatabaseFailures` (every
  statement failing in turn), `TestMarginReportValid`,
  `TestMarginReportRules`, `TestMarginReportTier`.
- **Budget:** `TestMarginReportBudget`: 100 profit centers and the
  unassigned row over 360,000 balances by account and 360,000 by
  assignment (5,000 accounts, three years, two currencies) with 100
  entries still queued, in pages of 50: median 0.60 s, p95 0.74 s at
  scale 1 and median 0.56 s, p95 0.61 s at scale 2 on a development
  machine under load (2026-11-12), against 3 s.
- **Walkthrough** step 78 (`step_margin`): the report without named
  accounts says so; account 5000 named through a governed tier 2 change;
  the revenue equals the trial balance's revenue accounts; a cost of
  sales of CAD 700.00 posted by journal entry on a cost center of PC-MTL
  shows at once in PC-MTL's row; the rows add up to the totals; a reader
  without the permission is refused.
- **Not built** (the plan's "Later"): several margin levels (V163,
  below), the report by segment and by hierarchy node, comparison with the plan and the
  previous year, the group's currency, drill-down to journal entries,
  export.

### T92a Net revenue by profitability segment (migration 000331)

- **The sales context's port** `sales.Orders.Segments`
  (`internal/sales/segments.go`): one statement adding up the posted
  billing items and credit memo request items of the selection by
  customer and item key, as §6 says, and one counting the documents in
  another currency.
- **`GET /v1/profitability-report`** (`getProfitabilityReport`,
  `internal/controlling/profitability.go`; `x-slo-class: report`): the
  controlling context declares the ports `Sales` and `Partners`, wired by
  the composition root to `sales.Orders` and `partner.Payees`; controlling
  now imports `sales` and `partner` (`internal/layout`), as revenue does.
  Problems: 400 `request.invalid_parameter` (periods),
  `request.invalid_page_size`, `request.invalid_page_token`; 422
  `controlling.period_not_regular`, `ledger.no_fiscal_period`,
  `request.reference_not_found` (`legal_entity_id`).
- **Permission** `controlling.profitability.read` (migration 000331; not
  an approval permission; `TestMarginReadPermission`). No table.
- **Tests:** `TestProfitabilityReport` (an item billed in two parts with
  its discount shared, an item without a key, a credit memo, a billing
  document not posted, one in US dollars), `TestProfitabilityReportSelections`,
  `TestProfitabilityReportPages`, `TestProfitabilityReportRefusals`,
  `TestProfitabilityReportFails`, `TestProfitabilityDatabaseFailures`.
- **Budget:** `TestProfitabilityReportBudget`: a page of 100 of 21,000
  segments over 100,000 posted billing documents of 200,000 items, 5,000
  credit memos and 20,000 documents of the year before: median 1.66 s,
  p95 2.20 s at scale 1 on a development machine under load (load
  average 10, 2026-11-15), against 3 s.
- **Walkthrough** step 98 (`step_profitability`): Carla reads Northwind's
  segments, the brackets carrying step 85's credit memo; Sally sells
  Northwind 250 brackets at its price of step 65 less its five percent
  discount, Ruth bills and posts them; the brackets' segment grows by
  2,937.48 gross, 146.87 discount and 2,790.61 net; the rows add up to the
  totals, and Northwind's net revenue is its posted billing documents' net
  less its posted credit memos; a reader without the permissions is
  refused.
- **Not built** (the plan's "Later"): cost of sales and contribution
  margins per segment, segments on journal lines (V158, below), further
  characteristics, overhead allocation, plan against actual per segment,
  segments from SAP CO-PA; documents in a foreign currency converted.

**S2b2** (ADR-0083 §6, lane ship, 2026-11-19): net revenue by profitability
segment shows each segment's `cost_of_sales`, the cost of goods sold of the
goods issues of its order items posted in the selection (on the goods
issue's date, for an order in the local currency; one in another currency
counted in `foreign_currency_documents`), and its `margin`, net revenue
less it, in the rows and the totals; `includes_cost` is true. "Cost of
sales per segment" leaves the list of what is not built; contribution
margins beyond it stay there.

### V158 Profitability segments derived on journal lines (migrations 000599-000603)

Lane profseg, 2026-12-20 (product owner 2026-12-02 and 2026-12-20,
approved variant V158). Decided by default, for the product owner's
digest:

- **A segment is a row of its own.** `ledger.profitability_segment`
  holds one row per combination of characteristics in the tenant, today
  the customer and the item key (§6's segment), insert-only
  (`profitability_segment_kept`), the combination unique
  (`profitability_segment_values`, NULL counted as a value). A journal
  line names one by `profitability_segment_id` (SAP's CO-PA
  `PAOBJNR` on the line). More characteristics (V159) are columns of this
  table, part of the combination; a line keeps naming one row.
- **Which accounts' lines carry one is configuration.** The section
  `controlling.profitability_segments` names, per chart of accounts, the
  ranges `segment_accounts` (revenue or expense accounts only, as the
  margin report's cost of sales accounts, §2); setup flags them on
  `gl_account.profitability_segment`. It decides what every posted line
  holds, so it is tier 3 (posting-related): replayed and approved as
  every posting rule is. No section: no line carries one.
- **Derived at posting, in the posting transaction.** For each line on a
  flagged account, each characteristic is the first of: what the line
  enters (a manual journal entry's `profitability_segment`), what the
  posting document gives, the entry's
  customer (the one customer its customer reconciliation lines all name).
  A line deriving neither carries none, which is not refused: the
  ledger never stops a posting for a reporting characteristic. What a
  document gives for a line on an account that carries none is dropped;
  what a person enters there is refused (422
  `ledger.profitability_segment_invalid`, `not_on_account`), as is an
  empty segment and a customer that is not one the company may post to.
  The row is found or written in the same transaction (read first; the
  missing ones `INSERT … ON CONFLICT DO NOTHING` in key order, then read),
  so concurrent postings of a new combination take one row. The derivation
  and the entered segment's checks use the accounts the posting's own
  checks read (review round 3). The key order holds within one
  posting; a transaction posting several entries (a revenue recognition
  run) writes each entry's new segments in turn, so two such runs first
  writing the same combinations in opposite orders can deadlock: one is
  ended and answered 503 (retryable), nothing written twice or wrong.
- **What the documents give.** A customer invoice item: its invoice's
  customer and, for one billed from a sales order, the order item's
  `item_key`, now kept on `receivables.customer_invoice_item.item_key`
  (billing documents, their cancellations and credit memo requests). A
  delivery's goods issue (601, partial ones too): the delivery's customer
  and the order item's key, kept on `shipping.outbound_delivery_item.item_key`
  from the delivery's creation, on its cost of goods sold line. A
  customer's return into stock (653): the returns order's customer and
  item's key. A revenue recognition run: the contract's customer and the
  obligation's order item's key, on its revenue lines. A material
  document's line keeps the customer and key its counter line was posted
  with (`inventory.movement.customer_id`, `item_key`), so its reversal
  (602) posts the same segment. Contract asset and liability, tax and
  receivable lines are on accounts the configuration would not name.
- **Reversals copy each line's segment**, as they copy its centers; the
  derivation does not run again.
- **History is not rewritten.** Lines posted before an account was
  flagged, or before this release, keep no segment; flagging or
  unflagging an account applies to postings from the activation on.
  Restating earlier periods is a later variant (a settlement-style
  repost), not a silent update of posted lines (ADR-0005, journal lines
  are immutable).
- **Not parkable.** A parked entry, an entry template and an
  integration's entry parked above its limit refuse a segment (422
  `ledger.profitability_segment_not_parkable`): their tables do not hold
  one, and a person posting from them enters it then.
- **Read and published.** `JournalLine.profitability_segment` gives the
  id, the customer (with its number and name to a caller who may read
  business partners, as trading partners are named) and the item key;
  `JournalEntryPosted` carries the id, the customer id and the item key,
  never the name (product owner 2026-11-05).
- **Not built here:** the read model per segment (V157); further
  characteristics (V159, below); a delivery created before this release, whose
  item has no key, gives its goods issue the customer alone.

What V157, V159 and V164 can rely on: every line on a flagged account
posted from the activation on names a segment whenever the document or
the entry names a customer or an item key; `journal_line.profitability_segment_id`
is validated on every partition; a segment's characteristics never
change, so a report may group by the id and read the characteristics
once.

### V157 Contribution margin by profitability segment (migration 000604)

`GET /v1/segment-margin-report` (`getSegmentMarginReport`) gives a
company's revenue, cost of sales and contribution margin per
profitability segment over a range of periods, from the leading ledger.
Decided by default, for the product owner's digest:

- **The margin report's accounts and amounts, by segment.** Revenue is the
  credits less the debits on the accounts of type `revenue`, the cost of
  sales the debits less the credits on the chart's
  `controlling.margin_report` accounts, and the contribution margin their
  difference, as §3 defines the margin; the rows are what the lines
  carrying each segment add. So the totals are the margin report's, and
  the lines without a segment (on an account that carries none, posted
  before the activation that named the account, or deriving neither
  characteristic) are one last `unassigned` row. A segment's cost of sales
  is what the ledger holds for it: the cost of goods sold of its goods
  issues, reversals and returns (V158) and what a person posts with a
  segment. One margin level only: several levels and account groups are
  V163's, report layouts by segment and by hierarchy node V164's.
- **Read from a projection.** `ledger.profitability_segment_balance` holds
  the local currency debits and credits per ledger, company, account,
  segment, year, period and transaction currency, kept by a trigger on
  `balance_projection` as `trading_partner_balance` is (000219); the read
  adds the lines the projector has not reached, so it is exact at the
  moment of the read, in one statement with the company's totals. The
  migration adds the lines projected since 000599 once, after creating
  the trigger, whose lock orders it against a concurrent projection.
- **Rows by segment id**, a version 7 uuid, so about the order the segments
  were first posted in, with the page after the last segment holding the
  unassigned row, as the margin report pages. A segment with neither
  revenue nor cost of sales in the periods has no row.
- **Selected by customer or item key.** `customer_id` and `item_key`
  select the segments of a customer or an item key, as the profitability
  report selects by customer; `totals` are then the selected segments'
  sum, the selection's as that report's are, and there is no
  `unassigned` row, which belongs to no customer or item key. A customer
  the tenant does not have selects nothing (no refusal: the report reads,
  and row-level security keeps other tenants' segments out).
- **Customers named as the profitability report names them**
  (`partner.Payees`), to a caller with `controlling.profitability.read`;
  the figures are ledger amounts, so the caller also needs
  `ledger.entry.read`, as for the margin report.

- **Budget:** `TestSegmentMarginReportBudget`: a page of 100 of 21,000
  segments (the profitability report's count) over 1,008,000 segment
  balances, the margin report's 360,000 period balances and 100 queued
  entries: p95 0.38 s on a development machine under load (2026-12-20),
  within the 3 s of a report read (01-requirements §1.3). Every page
  computes every segment and the totals.
- **Rows by id, not by customer number** (review: challenged, kept): the
  ledger holds the customer's id, not its number, and may not read the
  partner context's tables (02 §2.1); `customer_id` finds a customer's
  rows instead. Ordering by number is a layout's (V164).

What V163 and V164 can rely on: `AssignmentBalances.SegmentMargin` reads
per segment and account class, each row with its five characteristics, in one statement from
`profitability_segment_balance` plus the queued lines, with the company's
totals from `period_balance`; a further level or layout reads the same
balance table by account.

### V159 Further characteristics of a profitability segment (migrations 000605-000608)

Lane margin, 2026-12-20 (product owner 2026-12-02 and 2026-12-20,
approved variant V159). Decided by default, for the product owner's
digest:

- **Three more characteristics, part of the combination.**
  `ledger.profitability_segment` gains `region`, `sales_organization_id`
  and `product_group`; the unique key is the five
  (`profitability_segment_combination`, built concurrently, then 000599's
  two-column key dropped), so a customer's sales in two regions are two
  segments. A row still never changes: a later change of a customer's
  address, a company's sales organizations or a material's group changes
  no posted line's segment, as V158 keeps history.
- **Derived at posting, after the customer and the item key**, each
  unless the line enters it:
  - *region*: the customer's country and, when its legal address valid on
    the posting date is in that country and names a subdivision code (one
    to three letters or digits), that subdivision: an ISO 3166 code, `CA`
    or `CA-ON`; an address abroad gives the country alone. SAP's
    margin analysis takes the region from the customer master (KNA1-REGIO
    with LAND1; from memory, for the specialist). A customer who is a
    **person gives none**: a segment is kept for good and its region would
    be a copy of a person's address that blocking and erasure
    (ADR-0079 §11) do not reach (question for the product owner below);
  - *sales organization*: the company's only active org unit of kind
    `sales_org`. Sales documents name no sales organization in this
    product, so a company with several derives none (a gap: a sales order's
    sales organization would be the sales context's change);
  - *product group*: the material group of the material whose number is
    the item key (a material item's key is its number, ADR-0082), as SAP
    derives the material group (MARA-MATKL; from memory).
  The ledger reads them through ports, `Partners.Regions` (partner
  context), `Organizations` (tenancy) and `MaterialGroups` (materials),
  once per posting; a posting that derives a segment without the two new
  ports wired fails (`ledger.ErrNoSources`) rather than leaving them out.
- **They refine a segment, never make one**: a line deriving neither a
  customer nor an item key and entering nothing still carries none, so
  V158's unassigned lines stay unassigned. A manual line may enter any of
  the five; at least one makes a segment.
- **Entered characteristics are checked**: the region an ISO 3166 code
  of a country of `ref.country`, the product group a material group's form, the sales organization an
  active `sales_org` of the entry's company (422
  `ledger.profitability_segment_invalid`, fields `region`,
  `product_group`, `sales_organization_id`). The contract's patterns
  refuse the first two before the ledger does.
- **Shown and published.** `ProfitabilitySegment` on a journal line adds
  the three and the sales organization's code as it is now;
  `JournalEntryPosted` the three by value and id; the segment margin
  report's rows the three and the sales organization's code (V157's read
  selects them with the segment; controlling names the code through
  `LegalEntities.OrgUnits`, once per page).
- **History**: segments written before keep no further characteristic,
  and the lines posted with them keep those segments (V158's rule).

Question for the product owner (privacy posture): should a customer who
is a person give a region (country and province), knowing the segment row
keeps it after the person's data are blocked or erased? Built: no
derivation for a person. A manual line may still enter a region beside a
person's id: it is what the person posting chooses, as a line's text is,
and refusing it would need the customer's kind read on every manual line;
the same question decides whether to refuse it.

### V163 Margin levels and account groups (no migration)

Lane margin, 2026-12-20 (product owner 2026-12-02 and 2026-12-20,
approved variant V163). `GET /v1/margin-level-report`
(`getMarginLevelReport`) gives a company's margin by levels over a range
of periods, from the leading ledger. Decided by default, for the product
owner's digest:

- **Account groups in the margin report's section.** A chart's entry of
  `controlling.margin_report` may list `account_groups`, in order: each a
  code, a name and accounts (single numbers or ranges, as
  `cost_of_sales_accounts`), all revenue accounts or all expense accounts
  of the chart, and optionally the `level` it closes (a code and a name).
  An account is in one group at most; codes of groups and levels are
  each once; the last group closes a level, so every group counts in one;
  at most 30 groups. The setting changes what a report says and posts
  nothing, so it is tier 2, as the section is (§2). This is SAP's
  contribution margin scheme in the form of a financial statement
  version's nodes (from memory, for the specialist).
- **Signs as the margin report's.** A revenue group is its accounts'
  credits less debits, an expense group its debits less credits, a level
  the revenue groups less the expense groups up to and including the
  group that closes it. So a chart whose groups are the revenue accounts
  and the cost of sales accounts, closing one level, gives the margin
  report's margin.
- **Nothing dropped silently.** `not_grouped` is the credits less the
  debits on the company's revenue and expense accounts no group holds, and
  `period_result` those on all of them, so the last level plus
  `not_grouped` is the period's result. A chart without groups answers
  `levels_named: false`, no lines, and the result.
- **Read in one statement** (`ledger.AssignmentBalances.GroupBalances`):
  the trial balance's figures of the company (`period_balance` plus the
  lines still queued, as the margin report's totals), every sum and level
  a bigint in the statement, so a figure beyond it fails the read rather
  than wrap. No page: a chart has at most 30 groups.
- **Permissions as the margin report's**: `controlling.margin.read` and
  `ledger.entry.read`. Company level only: levels by profitability
  segment and by hierarchy node are V164's (below), against plan and the
  previous year V165's.

### V164 Margin levels by profitability segment and by hierarchy node (no migration)

Lane margin2, 2026-12-21 (product owner 2026-12-02 and 2026-12-20,
approved variant V164). Two reads give V163's account groups and margin
levels in two layouts: `GET /v1/segment-margin-level-report`
(`getSegmentMarginLevelReport`) per profitability segment and
`GET /v1/hierarchy-margin-level-report`
(`getHierarchyMarginLevelReport`) per node of a profit center hierarchy.
Decided by default, for the product owner's digest:

- **V163's groups and signs, per row.** Each row has every group's amount
  and every level's margin by code, in the order of the report's `lines`,
  with what no group holds and the result of its lines, as V163 adds them
  up for the company. The report's `lines`, `not_grouped` and
  `period_result` are the selection's figures: the company's, as V163
  gives them, or, by segment with `customer_id` or `item_key`, the
  selected segments' sum. A chart without groups answers
  `levels_named: false`, empty lines and each row's result.
- **By segment, as V157 reads segments**: the lines' segments from
  `profitability_segment_balance` and the queued lines, on every income
  statement account (V163's accounts, not V157's revenue and cost of
  sales only); a segment whose income statement accounts all net to zero
  has no row; rows by the segment's id, the unassigned row last (present
  when one of its figures is not zero), paged and named as V157's
  (`segmentSelect`, `segmentNaming`, shared). The permissions are V157's,
  `controlling.profitability.read` and `ledger.entry.read`, since a row
  names its customer.
- **By node, as the profit center report reads a node.** A node's figures
  are the lines of the profit centers placed at it and below it under
  today's tree (hierarchies are not time-dependent, ADR-0050 decision P7),
  the profit center each line carries (`assignment_balance` and the queued
  lines, `profitCenterBalances`). The rows are the node asked for
  (`hierarchy_node_id`, the root by default) and every node below it in
  tree order, each with its parent and level; every node has a row, with
  zeros when nothing is posted below it, since the tree is the layout. A
  node holds its children, so the rows do not add up: `outside_node` is
  what the node asked for does not hold (the lines without a profit
  center and the profit centers outside it), and the node's row plus it
  is the company. `hierarchy_id` is required: a tenant may have
  alternative hierarchies beside the standard one, and the layout is the
  caller's choice; one that is no profit center hierarchy of the tenant,
  or a node outside it, is 422 `request.reference_not_found` on its
  field. Permissions as V163's, `controlling.margin.read` and
  `ledger.entry.read`.
- **Pages of a tree by path.** Nodes come in the order of their paths
  from the root, each step a node's position and code (codes are unique
  in a hierarchy), siblings at one position by code in byte order, not
  the database's collation, which ignores `-` and `_` and would let a
  page's cursor skip or repeat a sibling (review round 1); a page token holds the last
  node's path, so a page starts after it even when the tree changed
  between two pages (`TestHierarchyMarginLevelReportPages`), and no
  token is refused because a node moved.
- **One statement each** (`ledger.AssignmentBalances.SegmentGroupBalances`,
  `NodeGroupBalances`): the rows, what they leave and the whole are of one
  database state; V163's statement end (`groupFigures`) adds up every
  set, every sum and margin a bigint, so a figure beyond it fails the
  read. The segments' characteristics are read by a second statement:
  a segment never changes (V158).
- **Budget:** `TestSegmentMarginLevelReportBudget` (a page of 100 of
  21,000 segments over V157's 1,008,000 segment balances, 360,000 period
  balances and 100 queued entries) and `TestHierarchyMarginLevelReportBudget`
  (a page of 100 of 111 nodes over 100 profit centers and 720,000
  balances): p95 2.34 s and 1.86 s on a development machine under load
  (2026-12-21), within the 3 s of the other margin reports.
- **Not built:** the profit centers themselves as rows below their nodes
  (the margin report by profit center gives them), cost center
  hierarchies (revenue is not on cost centers), comparison by segment or
  by node (V165 compares the company's levels), the group's currency,
  drill-down to journal entries, export.

### V165 Margin levels compared with the plan and the year before (no migration)

Lane margin2, 2026-12-21 (product owner 2026-12-02 and 2026-12-20,
approved variant V165). `GET /v1/margin-level-report` takes
`compare_with`: `previous_year` or `plan` (with `plan_category_id` and
`plan_centers`). Each line then has `comparison_amount`, `variance` and
`variance_percent`, and the report has `comparison` (the basis, the year
compared with, the category and the comparison's `not_grouped` and
`period_result`). No new operation. Decided by default, for the product
owner's digest:

- **The year before: the same period numbers of the fiscal year before**,
  read as the year's own figures (projected balances and queued lines of
  the leading ledger) in the same statement
  (`ledger.AssignmentBalances.ComparedGroupBalances`, which replaces
  V163's `GroupBalances`; `companyNets` builds both years' reads), as a
  close's `prior_year` basis compares a period (ADR-0058 §9). A year the
  company has no figures in compares as zero.
- **The plan: one kind of line, named by the caller.** A plan category is
  a version (ADR-0050 §8); its current lines (`replaced_by_batch_id IS
  NULL`) of the company, year and periods are summed per account, debit
  positive, and the ledger adds them up into the same groups, a credit
  plan as revenue. `plan_centers` (`cost`, `profit`, `account`) chooses the
  lines on cost centers, on profit centers or without a center, as a
  close's plan basis does (`plan_centers`, ADR-0058 §9, `linesOfKind`), since
  a category may plan an amount in more than one kind and summing them
  would count it twice; the close's read and this one share one query
  (`planAmounts`, a range of periods). It is a parameter, not configuration: the margin
  report has no plan basis configured, and the caller picks the version
  per read. The parameter is required with a plan rather than defaulted,
  so that no kind is preferred silently.
- **Variance as the close's variance report gives it:** the line's
  amount less the comparison, both signed as the line is (an expense
  group's debits less credits, so a positive variance there is more
  cost); in percent of the comparison's absolute value, two places,
  computed exactly and rounded half away from zero
  (`money.PercentOfMagnitude`), absent on a zero comparison. A variance
  beyond what an amount holds fails the read.
- **Refusals.** An unknown `compare_with` or `plan_centers`, a plan
  without its category or kind of line, or either given without a plan is
  400 `request.invalid_parameter`, naming every field refused in the
  parameters' order, before the company is read; a category the tenant does
  not have is 422 `request.reference_not_found` on `plan_category_id`
  (the report always answers lines, so an unknown version cannot answer
  none, as the plan comparisons' rows do). Reading a plan also needs
  `controlling.plan.read` (403 `identity.permission_missing`,
  `authz.Require`), checked only with a plan, so a reader of margins
  without it still compares with the year before.
- **Budget:** `TestMarginLevelReportComparedBudget` (V163's volume, 5,000
  accounts over 360,000 period balances of three years and 100 queued
  entries, compared with the year before): p95 0.21 s on a development
  machine under load (2026-12-21), within V163's 3 s. The statement is
  planned per call (`pagination.PlanPerCall`): with a generic plan the
  year before's read took 2.27 s (review round 1).
- **Not built:** comparison by segment or by node, a plan's quantities,
  plans in another currency (plans are in local currency, ADR-0050 §8),
  more than one comparison at a time.
