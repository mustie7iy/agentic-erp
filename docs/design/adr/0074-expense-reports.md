# ADR-0074: Expense reports

**Status:** accepted (T87a, 2026-11-13; decided by default under ADR-0053 d;
`go-reviewer` had no blocking finding on T87a's last commit). It decides
how an employee's expenses are entered and posted in the first version
(`docs/design/plan-breadth-week3.md` §T87a, Lane A) and records what was
built under "As built". The defaults taken and the questions left are
listed at the end for the product owner's digest.

## Context

The product owner asked for a first usable version of every capability in
scope by 2026-12-01, the main path only (2026-11-10, breadth first). The
tracker's leaf Expense postings is detailed by the plan as T87a: an
accountant enters an employee's expense report and posts it; the
employee's open item is paid by the payment run.

What the design already settles:

- An employee is a business partner with the role supplier (the plan's
  boundaries; human capital's employee master is outside the required
  scope, question 6).
- The posting is a supplier invoice's without an order (03 §3.9,
  `internal/payables/post.go`, `tax.go`): Dr expense per line, input tax
  on the code's account, Cr the supplier's reconciliation account with
  the partner, document type KR, `source_context` `payables`, the open
  item kept with its payment terms (T36b) for the payment run (ADR-0038).
- The tax a gross amount holds is the calculator's inclusive split
  (`internal/tax`, ADR-0049 §8), rounded as the company's tax settings
  say.
- ADR-0003 (RLS), ADR-0005 (money), ADR-0007 (outbox), ADR-0008 (changes
  with the caller's version, rows locked), ADR-0011 (audit), ADR-0050 §6
  (a document item's assignment checked as its posting will check it).
- Week 3's rules (product owner, 2026-11-12): events go to the context's
  outbox and none is offered as a webhook event until a consumer asks;
  no supplier or person name in an event (product owner 2026-11-05).

Nothing settles where the expense types live, what a report's dates
mean, or what happens when the tax changes between entry and posting.

## Decision

1. **A document of payables.** `payables.expense_report` and
   `expense_report_line` (03 §3.9). A report is `entered`, then `posted`
   once; it is not changed, cancelled or reversed in the first version.
   Its entry is not reversed through the ledger either (409
   `ledger.entry_owned_elsewhere`, which names the supplier invoice's
   path and says an expense report's entry is not reversed).
2. **Expense types are configuration.** `companies[].expense_types[]`:
   a code (1-20 capital letters, digits or underscores), a name and an
   expense account of the company's chart that reconciles nothing; at
   most 100; none shipped in a pack. A type's name is cosmetic, the rest
   posting-related (tier 3). A line keeps the account its type named
   when the report was entered.
3. **The report's date and each line's tax date.** `report_date` is
   the company's date in its time zone when the report is entered: the
   entry's document date and the baseline of the open item's payment
   term. A line's `expense_date` is when the money was spent, on or
   before the report date, and it is the line's tax date: its tax code is
   read, its rate chosen and its tax calculated on it, and its tax items
   are dated by it, so its tax is reported in that date's period
   (decided by the product owner 2026-11-13, src po:2026-11-13; the
   first build used the report date for every line).
4. **Gross amounts in the company's currency.** A line's amount is what
   was spent, tax included, above zero. Its tax code, optional, is an
   input code of the company on the line's date; the tax it holds is
   calculated when the report is entered and kept on the line. At posting
   it is calculated again, each line at its date; a line whose code now
   gives another tax is
   refused (409 `payables.tax_changed`) and the report is entered again,
   as a customer invoice is (ADR-0063 §5).
5. **The posting.** Each line debits its account with its net amount and
   the tax its code does not let the company recover, on its cost center
   (the account's default when it names none); the recovered tax goes to
   the codes' accounts, one line per code, component and expense date
   (decision 3), as a supplier
   invoice's does; the employee's reconciliation account is credited with
   the gross, naming the employee, kept with the employee's payment term
   in the company. No withholding tax is deducted.
6. **Permissions** `payables.expense.read`, `.write`, `.post`; entering
   and posting are human-only (`x-agent: false`). Each change is audited
   and publishes `ExpenseReportChanged`, naming the employee by id and
   number.
7. **Number range** `expense_report`, per company and fiscal year.

## Consequences

- An employee is paid by the ordinary payment run, from the open item
  the report posts; nothing new in payments.
- A report a line of which has its rate on its date changed after entry
  must be entered again; there is no edit in the first version.
- A report's tax may fall in several tax periods: an expense dated in a
  period whose return is already prepared is that period's late item,
  for its amendment or the next return (ADR-0049 P7), as a supplier
  invoice dated there is.

## As built

- **T87a (2026-11-13).** Migration 000329; `internal/payables`
  (`expenses.go`, `expensepost.go`, `expenses_api.go`), the configuration
  section in `internal/config/expenses.go`; `POST /v1/expense-reports`,
  `GET /v1/expense-reports`, `GET /v1/expense-reports/{id}`,
  `POST /v1/expense-reports/{id}:post`; walkthrough step 97
  (`step_expense_report`). The employee is checked as a supplier invoice's
  supplier is (`payables.supplier_not_usable` naming `employee_id`). The
  representation names the company, employee, account and cost center by
  number or code and name as they are now, and a line's expense type by
  its name in the configuration while it is configured. The Canada and
  UAE packs bring no `expense_report` range: the walkthrough's pilot
  settings add one, as they add the returns orders'. Since batch 83
  Canada 2026.11 and UAE 2026.8 bring it (ADR-0048 As built, the pilot's
  ranges).
- **Each line's tax date (product owner 2026-11-13).** The lines' tax is
  calculated per expense date, one calculation per date with that date's
  rates and the company's rounding (`calculateExpenses`), on entry and
  again at posting (`payables.tax_changed` per line). The ledger takes a
  tax item's own date (`ledger.PostingTaxItem.TaxDate`, nil for the
  entry's): it writes the item with the rate in force on it and checks
  the code on each date its items carry (`checkTaxCodes`); the entry's
  own tax date stays the report date. A report spanning a rate change
  posts each side at its own rate, tested with two dated rates
  (`TestExpenseReportLinesTaxedAtTheirOwnDates`).

- **V111a, employees submit their own reports (2026-12-21, approved
  list V111, po:2026-12-02 · po:2026-12-20).** Migrations 000648 and
  000649; `internal/payables` (`expense_employees.go`,
  `expense_submit.go`); `POST /v1/expense-employees`,
  `GET /v1/expense-employees`, `POST /v1/expense-employees/{id}:remove`,
  `POST /v1/me/expense-reports` (`submitExpenseReport`),
  `GET /v1/me/expense-reports`; permissions `payables.expense.submit` and
  `payables.expense.employee.assign`; walkthrough step 203
  (`step_expense_submission`). Decided by default, as the collector
  assignment of ADR-0065 (T76j) decides who works a customer: an
  administrator names, per company, the person who is an employee
  (`payables.expense_employee`): an active person who may act in the
  company and use `payables.expense.submit`, and an employee usable as an
  expense report's is; one employee per person and one person per
  employee in force (409 `payables.person_assigned`,
  `payables.employee_assigned`); removed once and kept (409
  `payables.expense_employee_removed`). Human capital's employee master
  stays outside the scope (question 6 of the week-3 plan): the person is
  not linked to the business partner itself, whose changes are governed
  by partner changes, but in payables, the only context that reads the
  link. A person submits only as that employee: the report names no
  employee (422 `payables.not_an_employee` without an assignment in
  force, also for a company the caller may not act in). The report is
  checked, numbered and dated as an entered one, created `submitted` and
  marked `submitted_by_employee` for good (the column is not the
  application's to update, and the lifecycle trigger refuses its change
  to the tables' owner too), and posted once by an accountant as an
  entered one (`postExpenseReport` takes `entered` or
  `submitted`). The employee reads the reports of the employees they are
  in force as, whoever entered them (`listMyExpenseReports`), and no
  other; `payables.expense.read` still reads every report of the
  companies one may act in. The submission reads the caller's assignment
  `FOR SHARE`, so a removal running at the same time waits for it, or
  runs first and the submission is refused. Audit action
  `payables.expense_report.submit`; ExpenseReportChanged's status names
  `submitted`.

- **V111b, a manager approves what employees submit (2026-12-21,
  approved list V111, po:2026-12-02 · po:2026-12-20).** Migrations 000650
  and 000651; `internal/payables` (`expense_approval.go`,
  `ExpenseApprovals`), `internal/approvals` (object type
  `expense_report`, permission `payables.expense.approve`, an approval
  permission agents never hold), `internal/config`
  (`companies[].expense_approval_tiers`); no new operation; walkthrough
  steps 97 (the tiers, in the expense types' governed change) and 203.
  Decided by default, as a matched bank statement line's posting is
  routed (ADR-0047): a report its employee submits opens an approval
  request routed by its gross amount in the company's currency through
  the company's `expense_approval_tiers`; a tier without steps approves
  it at once (created `approved`, no request), and a company without
  tiers has the `controller` role approve every one, so no report is
  posted unapproved for want of a setting. "A manager" is the role the
  tier names: the product has no reporting lines (human capital stays
  outside the scope), so no person's own manager is found. The report
  waits `submitted`, naming its request (`workflow_request_id`, kept
  once decided); approval makes it `approved`, rejection `rejected`, and
  its employee's withdrawal of the request (`cancelApprovalRequest`)
  `withdrawn`, each at its row lock, audited
  (`payables.expense_report.approve`, `.reject`, `.withdraw`) and
  published with its status before. The employee, as the requester,
  never decides it. Only an `entered` or an `approved` report is posted
  (409 `payables.invalid_status` for one `submitted`); a rejected or
  withdrawn one never is, and the employee submits a new one. The
  decision reads the report as every other read does, so an approver
  must be able to act in the report's company. The tiers' change is
  posting-related (tier 3), the default for a path the change tiers do
  not name, as for the bank statements' tiers. The database refuses any
  other transition, a change of the request named, and a submitted
  report without one (`expense_report_request_check`); the down of 000650
  refuses rather than changes any report approved, rejected, withdrawn
  or waiting.

- **V115, expenses paid in another currency (2026-12-25, approved list
  V115, po:2026-12-02 · po:2026-12-20).** Migration 000687;
  `internal/payables` (`expense_currency.go`); no new operation: a
  line's `amount` of `createExpenseReport` and `submitExpenseReport` may
  be in another currency, and a line answers `paid_amount` and
  `exchange_rate`; walkthrough step 220
  (`step_expense_foreign_currency`). Decided by default, from what the
  ADRs settle for documents in a foreign currency:
  - **The report stays in the company's currency** (decision 4 kept for
    the document): a line paid in another currency keeps what was paid
    (`paid_amount`, `paid_currency`) and the rate (`exchange_rate`, units
    of the company's currency per unit of it), and its `amount` is that
    converted, rounded once, half away from zero (ADR-0005). Totals, the
    approval's routing amount (V111b), the posting and the employee's
    open item are in the company's currency, so the ordinary payment run
    reimburses the employee in it; a report may mix currencies line by
    line, as a trip does. The supplier invoice's way, the whole document
    and its open item in the foreign currency, was not taken: an
    employee is reimbursed in the currency of the company, and one
    report holds receipts of several currencies.
  - **Which rate and which date.** The average rate valid on the line's
    `expense_date`, the rate a posting dated that day converts at
    (`ledger.Rates.Conversion`: the latest rate of the pair in either
    direction, the exact reciprocal when only the reverse pair is
    recorded, ADR-0005 F19). The expense's date is already the line's tax
    date (decision 3). Without a rate: 422 `ledger.no_exchange_rate`
    naming `lines[i].amount.currency`; a reciprocal that is zero to 12
    decimals: 422 `ledger.rate_not_recordable`; an amount that converts
    to nothing or out of range: 422 `payables.invalid_amount`,
    `payables.amount_too_large`.
  - **Converted once, when the report is entered** (ADR-0005:
    conversions are done once and stored, never recomputed), not at
    posting: the amount the approver saw and the tier routed is the
    amount posted and owed. A rate recorded afterwards for the date
    changes nothing. The entry is in the company's currency, so the
    ledger keeps no transaction-currency amount of the line; the report
    is where what was paid is read.
  - **Tax.** A line's tax code is, as before, an input tax code of the
    company on the line's date, chosen by whoever enters the report; the
    tax is taken out of what was paid, in the currency paid in, at the
    code's rates on the expense date (decision 3), and converted as a
    supplier invoice's tax is: at the rate type the company's tax
    settings name, valid on the tax date (ADR-0049 §8). For the
    `average` type that is the line's own stored rate; for another type
    (a bank's selling rate) the tax and the tax item's base are converted
    at that type's rate, the gross stays at the average, and the expense
    debit is what is left of the gross, so the entry balances on what the
    employee is owed. Lines are calculated per date and currency paid in,
    one tax line per code, component, date and currency. At posting the
    tax is calculated again as before: a line whose tax now converts to
    another amount (a rate of the settings' type recorded since) is
    refused with 409 `payables.tax_changed`, and without a rate of that
    type with 422 `ledger.no_exchange_rate`, which at posting names no
    field: the post request has no lines (batch 149's integration; on
    entry it names `lines[i].amount.currency`). Rates so far apart that the
    converted tax is not below the converted gross are refused on entry
    (422 `payables.invalid_amount`, `tax_not_below_amount`). A foreign
    receipt's foreign tax (a hotel's UAE VAT for the Canadian company) is
    no input tax of the company: the line names no tax code and its
    gross is the expense, as every line without a code posts. No rule was
    added; the tax part stays unsigned (for the specialist, below).
  - The database keeps the three columns together or not at all
    (`expense_report_line_paid`); the down of 000687 refuses rather than
    strips a line paid in another currency.

- **V115b, the country of supply, the receipt's tax and the date of
  supply (2026-12-26, the V115 correction slice, po:2026-12-25).
  UNSIGNED.** Migration 000690; `internal/payables`
  (`expense_supply.go`), `internal/tax` (`Conversion.Exact`, `Restate`);
  no new operation: a line of `createExpenseReport` and
  `submitExpenseReport` may name `supply_country`, `supply_region`,
  `supply_date` and `receipt_tax`, and a line answers them with
  `warnings`; walkthrough step 220. The only source of the tax rules
  below is the product owner's research of 2026-12-25, unsigned
  (`coordinator/state/musto-questions-2026-12-25.md`): it is research,
  not the tax specialist's sign-off, it marks several points as its own
  reading, and nothing here is stated as a rule of law. What was built:
  - **Country of supply.** The currency a line was paid in does not say
    whose tax its receipt shows, so a line names the country the supply
    was made in (`supply_country`, a country the platform knows, 422
    `payables.unknown_country`; the company's when absent) and,
    optionally, a subdivision of it in ISO 3166-2's form
    (`supply_region`, a Canadian province; 422
    `payables.invalid_supply_region`). A tax code, which is a code of
    the company's country, is refused on a line whose country of supply
    is another (422 `payables.tax_code_foreign_supply` naming
    `lines[i].tax_code`), whatever it was paid in: the line is entered
    without a code and its whole amount is the expense. A supply in the
    company's country paid in another currency keeps its code and
    answers the warning `tax_code_in_foreign_currency`
    (`lines[].warnings`, a warning on the document as a supplier
    invoice's `documentary_warnings` are; derived when the report is
    read, not stored). The region is recorded only: which code a line
    carries stays the caller's choice. The line keeps a country only
    when it is another than the company's or has a region; the read
    answers the company's country otherwise.
  - **The receipt's tax.** `receipt_tax` states the tax the receipt
    shows for each component its code charges (the tax engine's
    components: `gst` and `qst` of one code), all in one currency: the
    one the line was paid in, or the company's when the receipt states
    its tax there. ADR-0049 §6's rule for a supplier's stated tax is
    followed, not a new one: each stated amount is held to the
    calculated tax of its component, and the stated amounts together
    to the code's calculated tax, within
    `companies[].invoice_tolerance.tax_units_per_code` minor units of
    the stated currency (1 by default), then posted in the calculated
    tax's place, the recoverable part the code's share of the stated
    amount, so never more input tax than stated; beyond the tolerance
    422 `payables.tax_mismatch` names the stated amount
    (`lines[i].receipt_tax[k].amount.amount`; `lines[i].receipt_tax`
    when it is the components together) and both figures. A tax stated in the company's currency on a line paid in
    another is compared with the calculated tax as converted and kept
    as stated, not converted; one stated in the currency paid in is
    converted once, from the amount as stated. A structure the rule
    cannot take is 422 `payables.invalid_receipt_tax` naming the entry
    (no tax code, a component the code does not charge, one named twice
    or left out, a third currency, an amount below zero). The check
    runs again at posting with the calculation, so a report whose
    stated tax the rates no longer bear out is refused there and
    entered again.
  - **Date of supply.** `supply_date`, not after the company's date
    today (422 `payables.supply_date_in_future`), is the line's tax
    date in place of its expense date (decision 3): the code is read,
    its rates taken and the tax converted on it, and the line's tax
    items are dated by it, as the ledger writes an item with the rate
    in force on its date. The gross stays converted at the average rate
    of the expense date, as V115 built it. Lines are calculated per tax
    date and currency paid in; a line naming a date of supply of its
    own has its tax converted at the rate read on that date, whatever
    the rate type, and is refused at posting if that rate has changed
    since (409 `payables.tax_changed`).
  - **One rounding.** The tax of a line paid in another currency is
    kept unrounded through its conversion and rounded once, half away
    from zero, in the company's currency (`tax.Conversion.Exact`,
    ADR-0005); the expense debit is the converted gross less that tax,
    so tax plus expense is the converted gross. V115 rounded the tax in
    the currency paid in first and converted the rounded amount.
  - **The tax rate type.** Unchanged, verified: the tax is converted at
    `companies[].tax_settings.rate_type`, the gross at the average
    (`TestExpenseForeignTaxAtTheTaxSettingsRateType`,
    `TestExpenseDateOfSupply`). Both countries' packs name `average`;
    no pack was changed.
  - **The database** holds what it can check on its own: a country and
    a currency the platform knows, a region of the line's country, the
    receipt's tax all there or not at all, only with a tax code, one to
    ten components with as many amounts, none below zero
    (`expense_report_line_supply_region`,
    `expense_report_line_receipt_tax`); the down of 000690 refuses
    rather than strips a line naming any of them.
    That a receipt's tax is in the report's currency or the one the
    line was paid in it cannot check, the report's currency being on
    another table: entering a report writes no other, and a report
    read with one is an error of the read (`receiptCurrenciesHold`,
    batch 150), not a figure shown without its currency's digits.
  - **The ten answers of the research, as built** (all unsigned):
    1 and 5, foreign tax is not claimed: built as the refusal above;
    the research's manual review of tax paid in another GCC
    implementing state is NOT built, such a supply is refused like any
    foreign one. 2 and 6, which rate and date: the date of supply is
    built; which rate source a company records under its tax rate type
    is the company's, and no pack names a central bank's type (listed
    below). 3 and 8, rounding: built as one rounding. 4, Canada's
    simplified factors: not built. 7, the stated figure wins: built,
    with ADR-0049 §6's configurable tolerance in place of the
    research's fixed one. 9, the rate recorded: unchanged; reimbursing
    what a card actually charged is not built. 10, the credit check's
    pricing date: unchanged (T77g).
  - **Not built, on the later list:** Canada's simplified factors;
    reimbursement of what the card charged with an exchange
    difference; Quebec's shared GST and QST base; recovery limits
    (meals and entertainment, cash purchases).

## Defaults for the product owner's digest

- Each expense's own date is its tax date; the report date is the
  document date and the payment term's baseline (decision 3, decided by
  the product owner 2026-11-13, no longer a default).
- No withholding tax is deducted from an employee (decision 5).
- An expense type posts to an expense account only (decision 2).
- A pack version that brings the `expense_report` range is left to the
  next pack change (the signed-off packs are not changed here).
- V111a: the person who is an employee is named per company in payables
  by `payables.expense.employee.assign`, a permission of its own granted
  to no role by the migration; whoever holds it decides whose open item a
  person's submitted report credits (security posture, listed for the
  product owner).
- V111a: until V111b puts a submitted report through a manager's
  approval, a person who holds both `payables.expense.submit` and
  `payables.expense.post` can post their own report; no
  segregation-of-duties rule is added here (security posture, listed for
  the product owner). Since V111b a report its employee submits is
  posted only once someone else approved it, except where the company's
  `expense_approval_tiers` give its amount a tier without steps: such a
  report is approved at once, and an employee who also holds
  `payables.expense.post` can post it (the company chose that amount).
- V111b: "a manager" is the role the company's tier names, since the
  product has no reporting lines; a company without tiers has the
  `controller` role approve every report its employees submit.
- V115: an expense paid in another currency is converted at the average
  rate of its expense date when the report is entered and reimbursed in
  the company's currency; the rate an employee's card statement actually
  charged cannot be entered (a gap, not built). For the tax specialist,
  unsigned: that domestic input tax on a receipt paid in a foreign
  currency is recovered at the tax settings' rate type on the expense's
  date (ADR-0049 §8 as built for supplier invoices), and that foreign tax
  on a foreign receipt is a cost, entered without a tax code.
- V115b (unsigned, product owner's research of 2026-12-25): a receipt's
  tax is stated for every component its code charges or for none, in
  one currency, and each component is held to its own calculated figure,
  and the components together to the code's (review round 1), within the
  company's invoice tax tolerance (ADR-0049 §6's setting,
  not the research's fixed AED 0.01 per line); the date of supply is
  the whole tax date of the line, so its tax is also reported in that
  date's period; a region of supply is optional and recorded only, for
  any country and not Canada alone; a receipt whose gross holds a tip
  is entered as two lines, the tip without a tax code; a supply in
  another GCC implementing state is refused like any foreign supply.
  For the tax specialist: all of the above, and whether the UAE
  company's tax rate type should be one that holds the Central Bank's
  rates only (the packs name `average`).
