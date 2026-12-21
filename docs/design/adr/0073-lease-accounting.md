# ADR-0073: Lease accounting

**Status:** accepted (T88a, 2026-11-13; decided by default under ADR-0053 d,
with the product owner's decisions of 2026-11-12; `go-reviewer` had no
blocking finding in round 1 on T88a and T88b, 2026-11-13). It decides the leases context and
the slices T88a-T88c (`docs/design/plan-breadth-week3.md`, Lane A). Each
slice records what it built under "As built"; T88a's, T88b's and T88c's
are there now. **The six statements about
IFRS 16 this ADR rests on (§2) are not yet confirmed by the accounting
specialist.**

## Context

The product owner asked for a first usable version of every capability in
scope by 2026-12-01, the main path only (2026-11-10, breadth first). The
tracker's group Finance › Lease accounting (IFRS 16) has two placeholders,
Lease contracts and Right-of-use asset and liability schedules.
`plan-breadth-week3.md` splits them into the slices T88a (the lease
contract with its payment schedule), T88b (the schedule read and the
contract activated) and T88c (the lease run posted), and asks T88a to
write this ADR.

What the design already settles:

- A leaf context reads others through ports and nothing imports it
  (ADR-0051 §2, as `cash`, `assets`, `collections`, `revenue` and `grc`
  are built). Financial effects go through `ledger.Postings` alone.
- ADR-0003 (RLS), ADR-0005 (money in minor units, exact arithmetic,
  `money.Allocate` for shares that add up), ADR-0008 (state guards),
  ADR-0011 (audit), ADR-0053 (slices, headless first). Events name a
  business partner by id and number, never by name (product owner,
  2026-11-05). Documents are numbered from the company's number ranges.
- The plan's defaults 6 and 7 (`plan-breadth-week3.md`, "Defaults
  chosen"): a period's rate is the annual rate divided by the payments a
  year; a payment on the commencement date is not part of the measured
  liability; a lease posts through the ledger with five accounts of the
  account determination, and the right-of-use asset is not an asset
  record.

The product owner decided on 2026-11-12 (the plan's question 10, "as
recommended"): leases are built now on the plan's six statements about
IFRS 16 as planning defaults, each marked not yet confirmed here; the
accounting specialist's answers may overrule them.

## Decision

### 1. A leaf context `leases`

A new bounded context `leases` (schema `leases`, package `internal/leases`)
with its own outbox and inbox, registered in `outbox.Contexts`. It is a
leaf (`internal/layout`): no context imports it. It reads

- tenancy's legal entities (`tenancy.Directory`),
- the partner context's suppliers and names (`partner.Suppliers`,
  `partner.Payees`),
- the ledger's cost centers and calendar (`ledger.AssignmentBalances`,
  `ledger.Calendar`) and, from T88b, its account determination and
  postings,
- the configuration's number ranges and company dates
  (`configuration.Numbers`, `configuration.Settings`)

through ports it declares, which the composition root wires
(`app.Leases`). It imports those contexts' published types
(`tenancy.Entity`, `partner.Supplier`, `partner.Named`,
`ledger.CostCenterRef`, `config.Config`). It posts, from T88b, through
`ledger.Postings` with `source_context` `leases`.

### 2. What the standard is taken to say, and who judges

The primary source is IFRS 16 *Leases* (IASB). **Every statement below is
from memory**: no lane has network access and the repository holds no
copy of the standard, so none was checked against its text. The paragraph
numbers are from memory too. The accounting specialist was asked to
confirm each (`plan-breadth-week3.md`, question 1 for the accounting
specialist).

| # | What the standard is taken to say | Paragraph (from memory) | Status |
|---|---|---|---|
| 1 | At the commencement date a lessee recognizes a right-of-use asset and a lease liability. | 22 | not yet confirmed by the accounting specialist |
| 2 | The lease liability is measured at the present value of the lease payments not paid at that date, discounted at the interest rate implicit in the lease if it can be readily determined, otherwise at the lessee's incremental borrowing rate. | 26 | not yet confirmed by the accounting specialist |
| 3 | The right-of-use asset is measured at cost: the initial amount of the lease liability, plus payments made at or before commencement less incentives received, initial direct costs and an estimate of restoration costs. | 23, 24 | not yet confirmed by the accounting specialist |
| 4 | After commencement the liability is increased by interest on it and reduced by the payments made. | 36 | not yet confirmed by the accounting specialist |
| 5 | The right-of-use asset is carried at cost less accumulated depreciation and impairment, and depreciated from commencement to the earlier of the end of its useful life and the end of the lease term, unless ownership transfers. | 29, 30, 31, 32 | not yet confirmed by the accounting specialist |
| 6 | A lessee may elect not to apply this to short-term leases and leases of low-value assets, expensing their payments on a straight line. | 5, 6 | not yet confirmed by the accounting specialist |

Nothing else about IFRS 16 is assumed. A slice that finds it needs a rule
these six statements and the plan do not give stops that part and reports
it (BRIEF-RULES rule 8); it does not add one.

**The person makes every judgement; the system only does the
arithmetic.**

- The **person** decides that a contract is a lease, its term and its
  discount rate (the rate implicit in the lease or the incremental
  borrowing rate of statement 2), and enters the payments (T88a). The
  system judges none of it and applies no exemption of statement 6: a
  contract entered is capitalized when it is activated.
- The **system** does the arithmetic: the present value of statement 2
  (T88b); the right-of-use asset at the liability's initial amount plus
  a payment made on the commencement date, the other parts of statement
  3 (incentives, initial direct costs, restoration) being left to later;
  the interest of statement 4 and the straight-line depreciation over
  the lease term of statement 5 (T88b's schedule, T88c's run).
- The **postings** are the plan's reading of those statements, not a
  quotation: at activation the right-of-use asset against the lease
  liability (T88b); in each run interest expense against the liability
  and depreciation expense against accumulated depreciation (T88c); the
  lessor's invoice, posted by a person, against the liability.

### 3. The lease contract (T88a)

A lease contract (`leases.contract`) is entered by a person for a company
as **lessee**: the lessor, the commencement date, the term in whole
months, the payment amount, how often it is due (monthly, quarterly or
yearly), whether in advance or in arrears, the annual discount rate and
the cost center its expenses will be posted on.

- **Company**: one the caller may act in.
- **Lessor**: a business partner that is active, a supplier and set up
  and not blocked for posting in the company, the check procurement and
  payables make of a supplier (`partner.Supplier.Usable`): the lessor's
  invoices are supplier invoices.
- **Term**: 1 to 600 months (fifty years). The frequency divides it into
  whole intervals (`contract_frequency_divides_term`).
- **Payment**: more than zero, in the company's **local currency**;
  leases in a foreign currency are left for later, as the plan says.
  Every payment of the first version is this amount.
- **Discount rate**: a percentage above zero and at most 100 with up to
  six decimals, sent and kept as a **decimal string**, never a float
  (`numeric(9, 6)`, read back without trailing zeros).
- **Cost center**: an active cost center of the company in force on the
  commencement date.

The contract is numbered from the company's `lease_contract` number range
of the fiscal year of the company's date today (in its time zone, as
every document is dated), unique per company. It is created `draft` and
posts nothing. The first version does not change a contract.

### 4. The payment schedule (T88a)

The payments are written with the contract (`leases.payment`), one per
interval of the term, numbered from 1 in date order. The **n-th interval
starts n-1 intervals after the commencement date**, on its day of the
month, or the month's last day when the month has fewer days
(`clock.AddMonths`), each counted from the commencement date and never
from the interval before, so a lease from the 31st does not drift to the
28th; an interval ends the day before the next starts. A payment **in
advance** is due on its interval's first day, the first on the
commencement date; one **in arrears** on its last day. The term's last
day is the day before the date the term's months after the commencement
date. One payment a day per contract (`payment_date_once`).

### 5. Events and audit

Every change of a contract writes an audit record (ADR-0011) and publishes
`LeaseContractChanged` in the same transaction (ADR-0007): the contract
by id and number, its company by id and code, its lessor by id and
number, never by name, its commencement date, term, payment amount,
frequency, timing and number of payments, its status and the status
before. It is not offered to webhooks until a consumer asks (the plan's
rule for week 3's events).

### 6. Permissions and agents

`leases.contract.read` and `leases.contract.write` (T88a),
`leases.contract.activate` (T88b), `leases.run.post` (T88c) and
`leases.contract.modify` (V093, §12). Reads
follow the caller's company access; a contract of another company is not
found. Every write is human-only (`x-agent: false`): it records a
person's judgement (§2) or posts it.

### 7. Activation and the lease accounts (T88b)

Activating a `draft` contract (`:activate`, with the caller's version)
moves it to `active` once, under its row lock, and posts **one entry on
the commencement date** through `ledger.Postings` (document type `SA`,
`source_context` `leases`, the contract as its source document): the
right-of-use amount debited to the company's `right_of_use_asset`
account and credited to its `lease_liability` account (the plan's
default 7). The right-of-use amount is the lease liability at
commencement and a payment due on the commencement date (statement 3, as
§2 reads it): the liability account holds that payment until a person
posts the lessor's invoice for it against the liability that day.

The two accounts are new keys of a company's account determination
(`companies[].account_determination.right_of_use_asset`, an asset, and
`.lease_liability`, a liability; neither a reconciliation account),
optional in the configuration and among the accounts the system posts to
(`config.Company.AutomaticAccounts`); a company without both activates
no lease (422 `leases.no_lease_accounts`). The commencement date must be
in an open period of a set-up fiscal year (the ledger's own refusals). An
active contract names the liability, the right-of-use amount and the
entry, and is fixed (`lease_contract_fixed_once_active`). The
right-of-use asset is **not an asset of asset accounting** (the plan's
boundary; the accounting specialist's question 3): it lives on its own
account and schedule.

### 8. The schedule (T88b)

One line per payment interval, numbered as its payment, from the
contract's stored payments (§4) and its rate (default 6 and the plan's
acceptance, statements 2, 4 and 5):

- The **period's rate** r is the annual rate divided by the payments a
  year (12, 4 or 1). Whether it should be the effective rate instead is
  the accounting specialist's question 2.
- From the last interval back, the **exact present value** at each
  interval's end of the payments still to come is a rational
  (`math/big.Rat`): (the next one + its payment) / (1 + r) in arrears,
  its payment + the next one / (1 + r) in advance, a payment due at an
  interval's start being still to come at the end of the interval
  before. Each is **rounded once**, half away from zero to the minor unit
  (`money.Round`, as `money.Scale` rounds): these are the closing
  liabilities, the last zero by construction.
- The present value at commencement, rounded, is the first **opening
  liability**. In advance it holds the payment due on the commencement
  date, which is **not part of the lease liability** (statement 2) and
  bears no interest; the lease liability is the opening liability less
  that payment. The **right-of-use asset** is the opening liability.
- A line's **interest** is its closing liability less its opening plus
  its payment: the period's rate × the balance outstanding during it
  (the opening balance in arrears, the opening balance less the payment
  in advance), to within the rounding of the two balances, which is never
  carried forward, so the liability ends at exactly zero with no
  remainder absorbed by a last line.
- The **depreciation** is the right-of-use asset on a straight line over
  the intervals, shared out with `money.Allocate` so the shares add up to
  it exactly (a minor unit left by the rounding going to the earliest
  lines); each line shows the asset's carrying amount at its end.

A draft's schedule is **computed on read**; activation stores it
(`leases.schedule_line`) and an active contract's is the stored one, so
what T88c's runs post is what was shown. The totals are the payments,
the interest (the payments less the right-of-use asset) and the
depreciation (the right-of-use asset).

### 9. The lease run (T88c)

Per company and regular fiscal period (`POST /v1/lease-runs`), each
active contract posts its stored lines whose interval ends on or before
the period's last day and that no earlier run posted: in the usual course
the one line whose interval ends in the period, none in a period that a
quarterly or yearly interval does not end in. One entry per contract,
dated the period's last day (document type `SA`, `source_context`
`leases`, the contract's number as its reference): the lines' interest
debited to `lease_interest` and credited to `lease_liability`, their
depreciation debited to `right_of_use_depreciation` and credited to
`right_of_use_accumulated_depreciation`, the expenses on the contract's
cost center. The run posts no lease payment of a contract whose payments
the lessor's invoice posts: a person posts the invoice against the lease
liability (the plan's default 7); a contract may have the run post them
instead (§13, V102).

One run per company and period, each for a later period than the
company's last, under the company's advisory lock, as a revenue
recognition run (ADR-0068 §9); a line is posted once; a run is not
reversed. A run reads at most 2,000 active contracts, as a recognition
run does. The three accounts are new keys of the account determination:
two expenses and an asset (contra) that reconcile nothing; a company
without them, or without the lease liability, runs no lease accounting
(422 `leases.no_lease_accounts`).

### 10. A contract entered wrong is corrected (V092)

The product owner approved correcting a lease contract after entry
(2026-12-02, V092, "good"). A correction is of an **entry error**: the
contract was entered otherwise than agreed. It is not a lease
modification, which IFRS 16 Appendix A defines as "A change in the scope
of a lease, or the consideration for a lease, that was not part of the
original terms and conditions of the lease" (Commission Regulation (EU)
2017/1986, Annex, read 2026-12-05); modifications and reassessments
stay with V093 and V105.

- `PATCH /v1/lease-contracts/{id}` (merge patch, `If-Match`, idempotent,
  human-only, `leases.contract.write`), under the contract's row lock.
  A field sent with the value the contract has changes nothing; a request
  that changes nothing answers the contract unchanged.
- A **draft** has posted nothing, so each of its terms is corrected,
  checked as its entry checks it. When the payments follow from a changed
  field (commencement date, term, payment, frequency, timing), they are
  written again from the corrected terms as the contract's next
  **revision** (`payments_revision`); the earlier revision is kept,
  superseded and no longer read, since no row of the context is deleted.
  The reason is optional.
- An **active** contract's activation and runs posted from its figures.
  It takes only the fields no figure follows from: the lessor (the
  lessor's invoices are posted by a person, §2) and the cost center the
  runs post the expenses on, in force on the company's date today; what
  was posted stays. The reason is required (422
  `leases.reason_required`).
- A figure of an active contract (commencement date, term, payment,
  frequency, timing, rate) is **not corrected**: 409
  `leases.terms_fixed_once_active` names the field. Correcting an entry
  error once posted is IAS 8's correction of an error (IAS 8.5, 41, 42:
  material prior period errors are corrected retrospectively), and how
  the system would do it (reversing the activation and runs in open
  periods and posting again, a catch-up in the first open period for
  closed ones, or re-entering the contract) is a money rule that neither
  the plan nor this ADR settles: it waits for the product owner.
- The company is never corrected: the contract's number is its
  company's; a contract entered in the wrong company is entered again.
- Audited with each field's value before and the reason; published as
  LeaseContractChanged with the names of the fields corrected and the
  cost center (both added within v1, not required), never the reason.

### 11. The lease liability split into current and non-current (V103)

The product owner approved the split (2026-12-02, V103, "good"). IAS 1.60
has an entity "present current and non-current assets, and current and
non-current liabilities, as separate classifications"; IAS 1.69 (as
amended, Commission Regulation (EU) 2023/2822) classifies a liability as
current when, among others, "(c) the liability is due to be settled within
12 months after the reporting period", and "all other liabilities as
non-current"; IAS 1.61 asks for "the amount expected to be recovered or
settled after more than twelve months"; IAS 1.71 names "the current
portion of non-current financial liabilities". IFRS 16.47(b) has a lessee
present or disclose "lease liabilities separately from other
liabilities" (Commission Regulations (EU) 2023/1803 and 2017/1986, read
2026-12-05 on EUR-Lex).

- `GET /v1/lease-liability-split` (`leases.contract.read`, a report read
  from one snapshot) gives, for a company, a key date and a ledger (the
  leading one by default), each active contract commenced by the key date
  with its liability, current and non-current part, and their totals.
- **Method.** A contract's liability on a day is what its stored schedule
  leaves outstanding at the end of it: the right-of-use amount its
  activation credited to the lease liability account (the liability at
  commencement and the payment due that day), plus the interest of the
  schedule lines whose interval ended by the day, less the payments due
  by the day. The liability at the key date is split by the schedule:
  **non-current** is the liability the schedule leaves at the end of the
  twelve months after the key date (the last day of the twelfth month
  after it: a month's end reaches the same month's end a year later);
  **current** is the liability less it, which is the principal of the
  payments due within the twelve months (their amount less the interest of
  the intervals ending within them, which is not yet a liability at the
  key date). Current is computed as the remainder, so current plus
  non-current is the liability to the minor unit for every contract and
  for the totals; no amount is rounded, the schedule's being already in
  minor units (§8). Interest accrued within an interval not yet ended at
  the key date is in neither, as the schedule accrues interest per
  interval. This method is the agent's reading of IAS 1.69(c) and 1.61
  on the schedule of §8; like §2's statements it awaits the accounting
  specialist.
- **Reconciliation.** The split is reconciled to the ledger's balance of
  the company's lease liability account at the key date (every line
  posted by then, in local currency, shown as a credit). The interest of
  lines due by the key date that no run dated by then posted is shown
  (`interest_not_posted`); the liability less it is what the lease
  postings and the payments due leave on the account
  (`posted_liability`), and the account's balance less that is the
  `difference`: the payments due whose lessor's invoice is not posted
  against the account (§2: a person posts it), and anything else posted
  there. Lease postings go to every ledger the company keeps (§9), so the
  split is the same in each; the ledger asked for selects the balance.
- **No reclassification is posted.** Neither the plan nor this ADR gives
  a current lease liability account or a reclassification entry, so the
  split is a read only; whether one is posted, and on which accounts,
  waits for the product owner.
- At most `MaxRunContracts` (2,000) active contracts commenced by the key
  date are read, as a run reads (422 `leases.split_too_large` beyond);
  sums beyond an amount are 422 `leases.amount_too_large`.

### 12. Modifications and reassessments, and the schedule remeasured (V093, V105)

The product owner approved lease modifications and reassessments (rent
change, term change; V093) and the remeasured schedules that post them
(V105) on 2026-12-02 ("good"), asking for the primary sources (IFRS 16.39-46
and its illustrative examples) to be researched, best practice followed and
the paragraph each decision rests on logged here. IFRS 16 was read on
2026-12-21 at ifrs.org (the issued standard's HTML, 2026 edition); the
illustrative examples are a separate document that was not reachable, so
nothing below rests on them. What the text says, in close paraphrase:

| IFRS 16 | What it says | Used for |
|---|---|---|
| Appendix A | A lease modification is "a change in the scope of a lease, or the consideration for a lease, that was not part of the original terms and conditions", for example extending or shortening the contractual lease term; its effective date is "the date when both parties agree to a lease modification". | `kind` `modification` |
| 39 | After commencement the lessee remeasures the liability for changes in the lease payments (40-43) and adjusts the right-of-use asset by the same amount; once the asset is reduced to zero, a further reduction of the liability goes to profit or loss. | the adjustment; the floor at zero |
| 40(a), 41 | A change in the lease term (20-21) remeasures the liability with the revised payments at a revised discount rate: the rate implicit for the remainder of the term, else the incremental borrowing rate at the date of reassessment. | `reassessment` of the term: rate required |
| 42(b), 43 | A change in future payments from a change in an index or rate (market rent reviews included) remeasures, when the cash flows change, at an unchanged rate (unless floating interest rates change). | `reassessment` of the payments: the contract's rate |
| 44 | A modification is a separate lease when it adds the right to use one or more underlying assets at a price commensurate with their stand-alone price. | not built: a contract here has no assets to add; a further asset is entered as a contract of its own |
| 45(b), 45(c) | Otherwise, at the effective date, the lessee determines the modified term and remeasures the liability with the revised payments at a revised discount rate (implicit rate for the remaining term, else the incremental borrowing rate at the effective date). | `modification`: rate required |
| 46(a), 46(b) | A modification that decreases the scope reduces the asset's carrying amount for the partial or full termination, the gain or loss in profit or loss; any other modification adjusts the asset by the remeasurement. | the term cut; rent changes and extensions |

- `POST /v1/lease-contracts/{id}/modifications` (`createLeaseModification`,
  `If-Match`, idempotent, human-only, the new permission
  `leases.contract.modify`) with `kind`, `effective_date`, `term_months`
  and/or `payment_amount`, the revised `annual_discount_rate_percent` and a
  required `reason`; `GET /v1/lease-contracts/{id}/modifications` lists
  them (cursor paging by schedule version, filter by it). The person judges
  the kind, the dates and the rate (§2); the system does the arithmetic.
- **The dates.** `effective_date` is the day both parties agreed the
  modification, or the reassessment was made (Appendix A, 45): on or after
  the commencement date, and the day the remeasurement is posted, in an
  open period. `changes_from` (the effective date when left out) is the
  first day of the payment interval the changed terms apply from, on or
  after the effective date, one after the first and one no lease run posted:
  posted lines are never changed (409 `leases.modification_before_posted`).
  The remeasurement is measured at the start of that interval, from the
  stored schedule's line, and posted on the effective date, without
  discounting the change back over the days between (decided by default:
  the schedule's lines are measured on interval boundaries; for the
  specialist). Separating the two dates lets an agreement in December
  change the rent from January before next year is set up.
- **The remeasurement** (§8's arithmetic, from the line of `changes_from`
  on): the liability before is the stored schedule's opening liability of
  that line, the asset before its carrying amount at the end of the line
  before; the liability after is the present value of the revised payments
  from that line on at the rate after, rounded once per balance as §8
  does. The asset after is the asset before plus the liability's change
  (39, 46(b)), not below zero (39). A `modification` that shortens the term
  is a decrease in scope (46(a)): first the asset and the liability are
  each reduced by the share of payment intervals taken away in those that
  remained, rounded half away from zero, the difference a gain or a loss;
  the remeasurement of what is left then adjusts the asset. The asset after
  is depreciated on a straight line over the remaining intervals
  (`money.Allocate`, as §8).
- **The schedule's versions.** The contract reads one version of its
  stored schedule (`schedule_version`, 1 from its activation): a
  modification writes the next, which repeats the earlier lines as they
  were and holds the remeasured ones, and the contract's payments as their
  next revision (V092's mechanism). Superseded versions and revisions are
  kept, no longer read. Lease runs post the lines of the version the
  contract reads; the liability split adds the remeasurements effective by
  its dates (by effective date, as posted) to what the activation credited.
- **Postings.** One entry dated the effective date (`SA`, `leases`, the
  modification as its source document): the asset's change on
  `right_of_use_asset`, the liability's on `lease_liability`, a gain on the
  new key `lease_modification_gain` (a revenue, on no cost center: a cost
  center takes no revenue) or a loss on `lease_modification_loss` (an
  expense, on the contract's cost center). A
  remeasurement that moves nothing posts no entry. The asset's reduction is
  posted to the right-of-use asset account net, not split between its cost
  and its accumulated depreciation (for the specialist).
- **Not built** (remainder): a separate lease (44), purchase options (40(b)),
  residual value guarantees (42(a)), floating rates (43's exception), a
  change of the payment frequency or timing, early termination (a term
  ending before the interval of `changes_from` is refused, 422
  `leases.term_ends_before_changes`), a change from a posted interval or
  mid-interval.

### 13. Payments posted by the run (V102)

A lessor often sends no invoice for each rent payment: the contract is
the document the lessee pays by. A contract says how its payments reach
the lessor's account (`payment_posting`): `invoice`, the default and the
behaviour before V102, where a person posts the lessor's invoice against
the lease liability; or `run`, where the lease run posts them. It is
corrected on a draft and fixed once the contract is active, as its other
terms are (§10).

- **What a run posts.** For a `run` contract, each run posts, besides
  §9's entry, the contract's payments of the version it reads whose due
  date is on or before the period's last day and that no earlier run
  posted, as one entry per contract: document type `KR` (a vendor
  invoice), `source_context` `leases`, the contract's number as its
  reference, the lease liability (`lease_liability`) debited and the
  lessor's reconciliation account credited with the lessor as partner,
  by the payments' sum. The entry is dated the last payment's due date,
  or the period's first day when that falls in an earlier period (a first
  run that catches up): the period's own payments keep their day, and
  nothing is posted in a period the run does not post. Its open item
  carries the payment terms `LEASE` with the posting date as baseline and
  no days: it is due on that date, so a payment run on or after it pays
  it (the ledger's payable items, ADR-0037).
- **Payment numbers.** A payment is numbered as its schedule line (one
  line per payment, §8), so a payment posting names its payments as a
  range of the stored lines (`leases.payment_posting`), each posted once
  under the company's runs' lock (as §9's lines are).
- **A lessor not usable** (blocked for posting in the company, or not a
  supplier of it) refuses the whole run (422 `leases.lessor_not_usable`,
  naming the contract): the payment would otherwise be due and unposted
  without anyone being told.
- **Modifications.** §12's change from a posted interval is refused also
  when the run posted that interval's payment: a payment in advance is
  posted before the interval's line is (409
  `leases.modification_before_posted`, naming the next interval).
- **Tax.** The entry carries no tax line and no withholding: rent posted
  by the run is posted gross of tax, as the contract's payment is
  entered. A taxed rent needs the specialist (the batch digest lists what
  it would need).
- **Not built**: matching a lessor's invoice to the payment it bills
  (V102's second half), reversing a payment posting, a payment posted in
  a foreign currency.

## Consequences

- A lease is a document of its own beside the ledger, as a revenue
  contract is; the ledger sees its postings only (T88b, T88c).
- A contract is capitalized whatever its term or value (statement 6 is
  not applied), until the accounting specialist answers question 5.
- What the plan leaves for after 1 December stays out: changing a
  contract, modifications and reassessments, options, variable and
  index-linked payments, initial direct costs, incentives and
  restoration costs, the exemptions, non-lease components, leases in a
  foreign currency, lessor accounting and taking contracts over from SAP
  RE-FX.

## Alternatives

- **Payments derived on read instead of stored.** The plan writes them at
  creation, so a later change of how dates are counted cannot move the
  dates of a contract already entered.
- **The rate as a binary float or a JSON number.** Refused by ADR-0005's
  rule for amounts, which the plan extends to the rate: a decimal string
  and an exact `numeric`.
- **A contract numbered by the commencement date's fiscal year.** A
  commencement date can lie in a year that is not set up yet; the date
  today always is, as for every other document.

## As built

### T88a (2026-11-13)

- Migration 000326: schema `leases` with its outbox and inbox,
  `leases.contract` and `leases.payment` with RLS, `tenant_id` first, the
  rules of §3 and §4 as checks (`contract_term_months_check`,
  `contract_frequency_divides_term`, `contract_annual_rate_check`,
  `contract_number_once`, `payment_date_once`, …), the contract not
  updated or deleted by the application and the payments insert-only; the
  permissions `leases.contract.read` and `.write`.
- `POST /v1/lease-contracts` (human-only, idempotent by its key),
  `GET /v1/lease-contracts` (company, lessor, status; cursor paging by
  number; without the payments, with their number and total) and
  `GET /v1/lease-contracts/{id}` with the payments. Every response names
  the company by code and name, the lessor by number and name and the cost
  center by code, and gives the payments' number and total.
- Refusals, each 422 naming the request's field: `leases.unknown_frequency`,
  `leases.unknown_timing`, `leases.frequency_not_dividing_term`,
  `leases.invalid_discount_rate`, `leases.foreign_currency`,
  `leases.payment_not_positive`, `leases.amount_too_large` (the payments'
  sum beyond an amount's range), `leases.lessor_not_usable`,
  `leases.cost_center_invalid`; `request.reference_not_found` for a
  company the caller cannot act in; `config.no_number_range` without a
  `lease_contract` range.
- `addMonths` moved from the cash context to `clock.AddMonths`, which both
  use (CLAUDE.md: a helper is moved, never copied).
- Walkthrough step 96, `step_lease`: a three-year lease of office space,
  5,000.00 CAD a month in advance at 6 percent, read back with its 36
  payments; a foreign currency and a term the frequency does not divide
  refused; nothing posted. The pilot's settings add the company's
  `lease_contract` range, which no country pack shipped until Canada
  2026.11 and UAE 2026.8 (batch 83; ADR-0048 As built).

### T88b (2026-11-13)

- Migrations 000327 and 000328: `leases.contract` gains `active` and what
  activation measured and posted (`lease_liability`, `right_of_use_amount`,
  the entry's id, year and number; all present exactly when active,
  `contract_activation_check`; the asset not below the liability,
  `contract_right_of_use_covers_liability`), fixed once active
  (`lease_contract_fixed_once_active`, a trigger, so the table's owner is
  held too); `leases.schedule_line`, insert-only, its liability moving by
  its interest and payment alone (`schedule_line_balance_check`); the
  account determination keys `right_of_use_asset` and `lease_liability`
  and the journal's source context `leases`, both checks widened NOT VALID
  and validated by 000328, the journal's partition by partition; the
  permission `leases.contract.activate`. The down refuses while an active
  contract exists.
- `GET /v1/lease-contracts/{id}/schedule` (computed for a draft, stored
  for an active contract; the company by code and name, every amount with
  its currency, the totals) and `POST /v1/lease-contracts/{id}:activate`
  (human-only, `If-Match`, idempotent by its key; 409
  `leases.invalid_status`, 422 `leases.no_lease_accounts` and the
  ledger's refusals). The contract and LeaseContractChanged carry the
  liability, the right-of-use amount and the entry once active.
- Decided by default: the entry is dated the **commencement date**,
  whatever the date of the request (statement 1), and an activation
  before that date is not refused: it posts into the commencement
  date's period if that period is open. The contract's row is locked FOR
  NO KEY UPDATE: its schedule lines' foreign key takes FOR KEY SHARE,
  which does not wait for it, and no other writer locks a contract, so
  two writers cannot meet in opposite order; of two activations at once,
  one posts and the other meets the version it moved (412).
- Three intervals of 100.00 a year at 10 percent are worked by hand in
  `TestScheduleByHand`; thirty years of monthly payments in
  `TestScheduleOf360Periods` (the liability in arrears 166,791.61, the
  annuity's present value); `TestScheduleBudget` reads the schedule of a
  contract of 600 payments, computed and stored, within 3 s at p95.
- Walkthrough step 96 extended: the schedule read (the liability below
  the payments' sum, the first interval's interest half a percent of the
  liability alone, the last closing liability zero), the contract
  activated and its entry's two lines read back, a second activation
  refused. The pilot's settings add the accounts 1660 and 2650 and name
  them in the account determination.

### T88c (2026-11-15)

- Migrations 000332 and 000333: `leases.run`, once per company and period
  (`lease_run_once`), each for a later posting date than the company's
  last (`lease_run_in_order`, a trigger under the company's advisory
  lock), insert-only; `leases.run_posting`, per run and contract the
  stored lines it posted (`first_line_no` to `last_line_no`, both
  foreign keys to the contract's schedule lines), each line posted once
  (`lease_line_posted_once`, a trigger), the interest and depreciation and
  the entry, insert-only; the account determination keys
  `lease_interest`, `right_of_use_depreciation` and
  `right_of_use_accumulated_depreciation`, widened NOT VALID and
  validated by 000333; the index `contract_by_company`; the permission
  `leases.run.post`. The down refuses while a run exists. Schema tests for
  each rule, the two triggers at owner level and the guard.
- `POST /v1/lease-runs` (human-only, idempotent by its key: a replay
  answers the run), `GET /v1/lease-runs` (company, fiscal year and period;
  cursor paging, latest first; without the postings) and
  `GET /v1/lease-runs/{id}`. The run names its company by code and name and
  gives its counts, the interest and depreciation it posted (its totals)
  and per posting the contract, its lessor by number and name, its cost
  center by code, the lines and the entry. Refusals: 409
  `leases.run_exists`, 409 `leases.run_period_not_later`, 422
  `leases.no_lease_accounts`, 422 `leases.run_too_large`, 422
  `leases.amount_too_large`, 422 `request.reference_not_found`, the
  ledger's 422 `ledger.no_fiscal_period` and the new 422
  `ledger.period_not_regular` (`ledger.Calendar.RegularPeriod`, which the
  run reads its period through), 409 `ledger.period_not_open` and what
  the ledger refuses of an entry. Audited, and published as
  `LeaseRunPosted` (not offered to webhooks).
- Config: the three keys (two expenses and an asset that reconcile
  nothing), among the automatic accounts; `ledger.Setup` applies them.
  `leaseAccounts` reads any of the context's keys, the activation's two
  and the run's four, and names the missing ones.
- Decided by default: a run posts the lines whose interval ends **on or
  before** the period's last day and that no run posted yet, not only
  those ending in the period: a contract activated after the period of
  its first lines was run, or a period a company skipped, is caught up by
  the next run instead of never being posted (established ERP practice,
  as SAP RE-FX's periodic posting posts every due item not yet posted, and
  as this repository's revenue recognition run catches up; the entry is
  dated the run's period). In the usual course this is the plan's "a
  contract whose schedule has no line in the period posts nothing". The
  entry is dated the period's last day, not the interval's end. Both
  expense lines carry the contract's cost center; the ledger refuses a
  cost center that is no longer valid on that day.
- The active contracts are counted and their lines due read in one
  statement, so the count and the postings are of one state at read
  committed (review round 1).
- Locks: the run holds the company's advisory lock (`leases.run:` tenant
  and company), reads active contracts and their stored lines unlocked
  (both fixed once active), and its postings take FOR KEY SHARE on the
  contract, its two lines and the run through their foreign keys. An
  activation locks only a draft (FOR NO KEY UPDATE), which no run reads
  or references, and takes no advisory lock, so a run and an activation
  cannot wait on each other in opposite order; two runs of one company
  meet at the advisory lock (`TestRunTwiceAtOnce`).
- Walkthrough step 96 extended (`lease_run`): the run of the commencement
  period posts the contract's first line, interest to 6720 against 2650
  and depreciation to 6730 against 1669 on CC-1100, read back and listed;
  a second run of the period refused. The pilot's settings add the three
  accounts.

### V092 (2026-12-05)

- Migration 000580: `leases.contract.payments_revision` (1 or more,
  `contract_payments_revision_check`) and `leases.payment.revision`,
  the payments' key and their one-a-day rule taken per revision
  (`payment_pkey`, `payment_date_once`); payments written for a draft's
  current revision alone (`lease_payment_of_current_draft`, a trigger,
  which the owner meets too); an active contract changes its lessor and
  cost center alone (`lease_contract_fixed_once_active` rewritten to
  compare the row without them); column grants for the terms. Expand
  only. The down refuses while a revision above 1 exists.
- `PATCH /v1/lease-contracts/{id}` (`updateLeaseContract`) as §10 says;
  every read of a contract, its payments and its stored schedule reads
  the current revision. The activation's answer shares its generated
  response type with the correction's (ogen merges equal shapes); the
  wire is unchanged.
- Decided by default: an active contract's new cost center must be in
  force on the company's date today (the runs to come post on it; the
  ledger checks each posting's day again), a draft's on the commencement
  date as at entry; a field sent with its current value is no change
  (a client may send back what it read); a rate is compared as a number
  ("6" and "6.0" are one).
- An active contract's correction checks its terms as entry does before
  refusing a figure (422 `leases.invalid_discount_rate` for a rate that
  is no rate, as a draft's), so a malformed value is named as such
  (found in V103's review).
- Not built, for the product owner: the correction of a figure of an
  active contract (above); a description or reference on the contract,
  which it does not have.
- Walkthrough step 96 extended: the draft entered with the offer's
  5,500.00 and corrected to 5,000.00 with a reason (its 36 payments
  written again), the active contract's cost center corrected to CC-1300
  after the run, and a correction of its payment refused naming
  `payment_amount`.

### V103 (2026-12-05)

- `GET /v1/lease-liability-split` (`getLeaseLiabilitySplit`) as §11
  says; no migration. A new ledger port, `ledger.Accounts.LedgerBalance`,
  reads one account's balance in one ledger the company keeps (the
  leading one by default; 422 `ledger.ledger_not_kept` otherwise) from
  every line posted on or before a day, in local currency, with the
  account's number and name; leases' `Accounts` port gained it.
- Decided by default: the key date is read at its end; the twelve months
  after a month's last day end on the same month's last day a year later
  (28 February 2027 reaches 29 February 2028), after any other day on the
  same day a year later (28 February 2028 reaches 28 February 2029); a
  contract whose liability
  is zero and whose interest is all posted has no line; the interest not
  posted counts a contract's lines up to the last line a run dated by the
  key date posted.
- Known limit: the split reads at most 2,000 active contracts of a
  company, without paging, the bound a lease run has (422
  `leases.split_too_large`); a larger company waits for the run as a
  workflow, as the run does.
- Not built, for the product owner: a reclassification posting of the
  current part (no accounts given); a maturity analysis (IFRS 16.58),
  which stays in the later schedule-variants leaf.
- Walkthrough step 96 extended (`lease_split`): at the run's period end
  the contract's liability is its first closing liability, its
  non-current part line 13's, current the rest exactly; the account's
  balance is the activation's and the run's credits to the cent, and the
  difference is the 5,000.00 due on the commencement date, Tyrell's
  invoice for it not being posted against 2650 in the story.

### V093 and V105 (2026-12-21)

- Built as one slice: the modification (V093) is not usable without the
  remeasured schedule and its entry (V105). `POST` and `GET
  /v1/lease-contracts/{id}/modifications` as §12 says; migrations 000632
  (versions of the schedule, `leases.modification`, the permission, the
  two keys NOT VALID) and 000633 (validates them). `ledger.PeriodRuns`
  gained `Hold`, the company's run lock alone, which a modification takes
  after the contract's row lock; a run takes no contract row lock, so the
  two never wait in opposite order (TestModifyHoldsRuns), and the run
  posting's trigger refuses lines of a superseded version.
- Problem codes: 422 `leases.unknown_modification_kind`,
  `leases.modification_changes_nothing`, `leases.effective_date_before_commencement`,
  `leases.changes_before_effective_date`, `leases.changes_not_from_interval_start`,
  `leases.term_ends_before_changes`, `leases.revised_rate_required`,
  `leases.rate_unchanged_on_reassessment`; 409
  `leases.modification_before_posted`.
- Decided by default (each for the product owner to overrule; the
  accounting ones also for the specialist, not confirmed): the kinds and
  the rate rule rest on IFRS 16.40-43 and 45(c); a term cut under
  `modification` is a decrease in scope (46(a)) measured by the share of
  intervals removed in those remaining (46(a) gives no measure: an
  inference); the floor at zero of 39 is applied to 46(b) adjustments too;
  a term extension, and a cut entered as a `reassessment` (an option not
  exercised, 40(a)), adjust the asset alone; the remeasurement is measured
  at the start of the interval of `changes_from` and posted on the
  effective date undiscounted between them; the asset's reduction is
  credited to the right-of-use asset account net, not split between cost
  and accumulated depreciation; the contract keeps its activation's
  `lease_liability` and `right_of_use_amount`, the schedule its current
  version's figures. A contract's payment from the changed interval on is
  its `payment_amount`; the earlier payments stay as they were in its
  payments.
- Not built (§12): a separate lease (44), purchase options, residual value
  guarantees, floating rates, a change of frequency or timing, early
  termination; a screen (listed for January).
- Walkthrough step 96 extended (`lease_modified`): today Tyrell's market
  rent review raises the rent to 5,250.00 CAD from the second interval; a
  mid-interval start and another rate are refused naming their fields;
  the reassessment remeasures the liability at the start of line 2, the
  asset takes the difference, one entry dated today debits 1660 and
  credits 2650 by it, the schedule's version 2 keeps line 1 and closes at
  zero, and the split at the period's end reads the remeasured liability
  with the same 5,000.00 difference. (From V102 the story's contract has
  its payments posted by the run, and the difference is 0.00.)

### V102 part 1 (2026-12-21)

- Built: §13's `run` half as one slice. Migration 000634 adds
  `leases.contract.payment_posting` (`invoice` for every contract
  entered before), the run's `payment_count` and `payment_amount`, and
  `leases.payment_posting` with its trigger (`lease_payment_posted_by_run`,
  `lease_schedule_of_current_version`, `lease_payment_posted_once`, under
  the runs' advisory lock as the run posting's trigger). Its down refuses
  while any contract is a `run` one, a payment posting is kept or a run
  counted payments. No new operation: `payment_posting` on the contract's
  create, correction and read; the contract's payments' `posting` (the
  run and the entry); the run's `payment_count`, `payment_amount` and
  `payments`; `LeaseContractChanged.payment_posting`,
  `LeaseRunPosted.payment_count` and `.payment_amount` (optional, additive).
- Problem codes: 422 `leases.unknown_payment_posting`,
  `leases.lessor_not_usable`.
- Improved on the previous lane's proposal: the payment postings are a
  table of their own, not columns of `run_posting`, so a run posting stays
  what it was and a payment range needs no line columns made nullable.
- Decided by default (each for the product owner to overrule; the
  accounting and payment ones for the specialist, not confirmed): one
  open item per contract and run, dated as §13 says and due that day
  (terms key `LEASE`, net 0: a convention of SAP RE-FX's periodic posting
  as remembered, not checked against its documentation); document type
  `KR`; a lessor not usable refuses the run rather than skipping the
  contract; the way of posting is fixed once active; a payment posting
  keeps the lessor it credited, as an active contract's lessor may be
  corrected afterwards. Posting rent with no tax line is a tax rule: built
  so, as the contract's payment is entered, and put to the product owner
  and the tax specialist (a taxed rent would need a tax code on the
  contract, the input tax split out of the payment, the lessor's tax
  invoice as the evidence for the deduction, and the UAE and Canadian
  rules for commercial and residential rent).
- Not built: matching the lessor's invoice to the payment (V102's second
  half): payables' published API (`payables.Invoices.Sources`) gives an
  invoice's supplier and status but not its amount, entry or open item,
  so the match needs a new port in payables and a new operation, more
  than this slice holds. A screen (listed for January).
- Walkthrough step 96 extended (`lease_run_payment`): the story's
  contract is entered with `payment_posting` `run`; its first run posts
  payment 1 (5,000.00 CAD) as Tyrell's open item, a `KR` entry dated the
  commencement date debiting 2650, due that day; the contract's payment 1
  names the run and the entry. The liability split's difference is 0.00.
