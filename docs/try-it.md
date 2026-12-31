# Try it: a guided tour of the product

This guide is for the product owner. It shows the product working on your
own Mac: a realistic company, **Maple Industries Canada**, moves off SAP,
and its staff buy, pay, bank, sell, chase customers, report and close the
month. You then sign in to the web workspace in your browser as one of
its people and look at the result.

To present the product to others, module by module, with what to do
live and which two people to use where one person may not do both
steps, follow [the demonstration script](demo-script.md).

## Before you start (once)

Someone on the team sets these up once on your Mac:

- Docker Desktop running, and the database started: `make db-up`
- Homebrew's bash, Go and jq installed (`brew install bash go jq`); curl
  and openssl come with macOS

## Start and stop

Open Terminal in the project folder and type:

```
make try-it
```

First it prepares everything (a few minutes the first time). Then it tells
the company's story: every step is done for real by the product, as the
person named, and the system's answer is shown. This takes half an hour to
over an hour, depending on how busy the Mac is. The story's text is
also kept in a file, so you can read it later (part 2 below).

When the story has ended, the window shows:

```
━━ The web workspace is open
   In your browser, open   https://127.0.0.1:39192/login/maple
```

Leave that window open while you look around. To stop, press **Ctrl-C** in
it, or type `scripts/try-it.sh stop` in another Terminal window.
`scripts/try-it.sh status` says whether it runs. Each `make try-it` starts
afresh with a new copy of the company; `scripts/try-it.sh reset` deletes
the try-out's data.

## Who is who

Each person of the story holds the role of their job, so each sees the
screens of their own work and is refused the rest. Everyone also reads
the companies, the business partners, the chart of accounts and the
approval requests.

| Sign in as | Job role | What they can do |
|---|---|---|
| Ada Admin | tenant_admin | everything: people, roles, the organisation, configuration |
| Ben Buyer | buyer | requisitions, purchase orders, receipts, RFQs, contracts, suppliers, planning runs, spend |
| Priya Purchasing Manager | purchasing_manager | reads purchasing, keeps catalogs; approves requisitions, orders, invoice exceptions, material and configuration changes |
| Alex Payables | ap_accountant | supplier invoices, scans, e-invoices received, down payments, expense reports, GR/IR clearing, journal entries |
| Ruth Receivables | ar_accountant | customer invoices, billing, incoming payments, dunning, collections, disputes, credit limits, e-invoices sent |
| Tom Treasurer | treasurer | proposes payment runs, bank statements and matching, cash position and forecast, exchange rates; releases runs |
| Tara Treasury Manager | treasury_manager | reads payments, bank and cash, treasury risks; releases payment runs |
| Carla Controller | financial_controller | journal, period close, controlling, fixed assets, consolidation, tax returns, reports; approves what the controller approves, credit memo requests among them |
| Fiona Finance Director | finance_director | reads across finance, signs closes off, locks periods; approves tax returns and releases payment runs; as a process owner, gives a purchase above CAD 10,000.00 its second approval |
| Sam Solution Architect | configuration_architect | configuration changes, connectors, webhooks, cost and profit centers; approves configuration changes |
| Sally Sales | sales_representative | quotations, sales orders, deliveries, returns, credit memo requests, billing |
| Paula Pricing | pricing_analyst | sales prices |
| Nora Revenue | revenue_accountant | revenue contracts and recognition |
| Lena Leases | lease_accountant | leases and their postings |
| Anna Analyst, Vera Viewer | financial_analyst | questions and reports on the figures |
| Pia Process Analyst | process_analyst | process mining |
| Olive Compliance Officer | compliance_officer | controls, risks and their tests |
| Rhea Records Administrator | records_officer | retention and archiving; legal holds (records_administrator) |
| Petra Privacy Officer | privacy_analyst | the personal data inventory; blocking and deleting personal data (privacy_officer) |
| Mira Materials | master_data_specialist | the material master, material plans, sales and operations plans |
| Ines Inventory | inventory_accountant | stock, valuations, physical inventory counts |
| Wade Warehouse | warehouse_clerk | stock movements, batches, transfers, deliveries and goods issues |
| Pablo Planner | supply_planner | stock transport orders between plants |
| Aldo Auditor | external_auditor | reads the journal and the audit trail, exports evidence |
| Rita Reporting, Cory Reporting | cash_reporting | the cash forecast and its analytics |

Deciding approvals and releasing payments go with the approver roles
the configuration names (Z_PURCH_MGR, process_owner, controller,
solution_architect, vendor_master_approver, tax_manager,
Z_TREASURY_MGR), and the story gives a few duties roles of their own
when it reaches them (credit_manager, control_owner, sales_master_data,
records_administrator, privacy_officer and the trade compliance
officer's).

## Part 1: the screens (about sixteen stops)

### 1. Sign in as Carla Controller

Open `https://127.0.0.1:39192/login/maple`. The browser first warns that
the connection is not private: the certificate was made on your Mac for
this try-out, and no outside authority vouches for it. Continue anyway
(Chrome: **Advanced**, then **Proceed to 127.0.0.1**; Safari: **Show
Details**, then **visit this website**).

You arrive at a page titled **Sign in to the try-out**. It stands in for
your company's sign-in service (Microsoft, Okta, Google and the like):
choose **Carla Controller**. You land in the workspace, signed in as Carla.

### 2. Home

**What it shows:** Carla's companies (Maple Industries Canada and the
others the story set up). The side navigation holds the screens, by
module: **Approvals inbox** above **Finance**, **Purchasing**,
**Sales**, **Stock**, **Controlling** (its last group **Analytics**) and
**Administration** (with **Compliance** and **Monitoring**). Each person
sees only the rows their job allows.

Most screens list every company at once; pick **Maple Industries
Canada** in the **Company** filter and click **Apply the filters** to see
the story's main company alone. Screens that show one company at a time
(the reports, receivables' aging, incoming payments not yet applied,
credit blocks, center balances, plan against actual, plan comparison,
plan lines, profitability) open on the first company by name, Acme Corp
US, which has little in it: choose **Maple Industries Canada** there
first.

### 3. Approvals inbox

Click **Approvals inbox**. **To decide** is empty for Carla: what the
story left waiting there is for others (stop 11); the close agent's two
proposals wait for her in the **Close cockpit**, not here. Click **All requests**. **What it shows:** every approval
request of the story, newest first: what was asked (a purchase order's
release, a configuration change, a payment run), by whom, for how much,
and its status. Open one to see its steps and who decided each.

### 4. Journal entries and the posted entries

Click **Finance**, then **Journal entries**. **What it shows:** entries parked
before posting, by status, including the close agent's proposals, which a
person must post. **Browse the journal of posted entries** lists what was
posted, latest first; open an entry to see its lines.

### 5. Trial balance

Under **Finance**, click **Reports**, then **Trial balance**; choose Maple Industries Canada
and apply. **What it shows:** each account's debits and credits by
period, in the transaction currency and in Canadian dollars. Click an
account to see the entries behind it; **Download as CSV** gives the same
for Excel.

### 6. Supplier open items and GR/IR

In **Reports**: **Supplier open items** lists what Maple owes its
suppliers; **GR/IR positions** shows goods received not yet invoiced and
invoices for goods not yet received.

### 7. Period close

Under **Finance**, click **Period close**, choose Maple Industries Canada and the year.
**What it shows:** the posting periods, which are closed and by whom, the
checks to run before closing, and the foreign-currency revaluation.

Then **Sign out** (top right) and sign in again as the next person.

### 8. Supplier invoices, as Alex Payables

Sign in as **Alex Payables** and click **Finance**, then **Supplier
invoices**. **What it shows:** the story's supplier invoices, latest
first: posted, cancelled (the same ten chairs invoiced again under
another number: posting it would have made twenty chairs invoiced for
ten received, so it was refused, held and cancelled) and reversed.
Open one to see its lines, its match with the order and the goods
receipt, and, for the scanned one, the scan beside it. **Capture an
invoice from its document** is where Alex uploads the next one. The
story leaves him one: `TY-7002.pdf` in the try-out's `work` folder (the
window that says **The web workspace is open** prints its path), Tyrell's
invoice of ten side tables, priced above their order, so its match holds
it. The stand-in model does not read a document: it answers every capture
with what that page prints, so capture no other file on the stand-in, and no customer's order (it is
refused: the answer is no order). A
real reading needs the real Claude API (below). The same document is
captured once; again it is refused as captured before.

**TY-7001**, under **On hold**, is the same case one step further: the
invoice exceptions agent has recommended what to do, and the exception
waits for Priya. docs/demo-script.md, **Journey 1**, plays both. That
agent is started by **Ask the agent** on a held invoice's page, for that
invoice alone; on the stand-in it answers with a canned text that says so
(`scripts/try-it/agents/invoices.json`).

### 9. Payment runs, as Tom Treasurer

Sign in as **Tom Treasurer** and click **Finance**, then **Payment
runs**. **What it shows:** the story's runs for Maple Industries Canada:
two released (one of CAD 180,108.81, which needed two approvals besides
Tom's) and two rejected. Open a run to see its payments by supplier, bank
accounts shown by their last four characters only, and the bank file it
produced. The story ends with supplier invoices due and unpaid: most of
the close's monthly invoices of Rideau IT Services and Laurentian Paper,
small older ones of Prairie Freight and Fundy Chemicals, and two it posts
for this, Tyrell's TY-6001 (CAD 2,730.00) and Cabot Components' CC-4410
(CAD 1,942.50), so Tom can propose a run for Maple from RBC in CAD; above
CAD 4,000.00 its release needs a second person's approval first.

### 10. The bank

Still as Tom, under **Finance**, click **Bank**. **What it shows:** the house banks, their
imported statements line by line and what each line was matched to, and
each bank's reconciliation with its account in the ledger.

### 11. Purchasing, as Ben Buyer and Priya Purchasing Manager

Sign in as **Ben Buyer**, who buys for Maple, and open **Purchasing**.
**Requisitions** lists his requests: the safety glasses wait for approval,
the safety gloves were approved and ordered. **Purchase orders** lists the
orders, newest first; open the gloves' order: 200 ordered, 120 received,
and under its changes the 250 Ben drafted and has not submitted yet. Its
**Match** compares what was ordered, received and invoiced. **RFQs** has
the story's requests for quotation with their quotations (one in US
dollars, one in yen) and the comparison; **Contracts** the contracts their
awards created; **Goods receipts** every receipt and the return to a
supplier; **Spend** what Maple bought by supplier and month.

Then sign in as **Priya Purchasing Manager**: the glasses' requisition is
in her **Approvals inbox** under **To decide**. Ben cannot approve his own
request; Priya can. Above CAD 10,000.00 a requisition or an order's
release needs a second approval after Priya's, by a process owner other
than her: **Fiona Finance Director**.

### 12. Sales, as Sally Sales and Ruth Receivables

Sign in as **Sally Sales**, who sells, and open **Sales**. **Quotations** has open quotations and one
accepted; **Sales orders** the orders, one of them blocked for credit
(**Credit blocks** lists it, for Maple Industries Canada); an order's page
shows what was delivered and billed, and its outbound deliveries and goods
issues. The two newest are Northwind's: one blocked for credit, and before
it a draft of 40 brackets, changed from 30 when they called back, whose
**Changes** show the change. **Billing** lists
the billing documents, posted ones with their customer invoices.

Then sign in as **Ruth Receivables**, who looks after credit and chases
customers. **Customer invoices** lists Maple's invoices: two to Northwind
Traders were dated weeks ago and are overdue today. Among the **Incoming payments**
not yet applied, Northwind's 1,200.00 waits to be applied.
**Collections** is her worklist; **Dunning** has today's run, confirmed,
with Northwind's notice; **Disputes** has the case on six hours of
installation, open and assigned to her. A customer's page shows its credit
limit and sales data; a raise of a credit limit waits for **Carla
Controller**'s approval (the story's were decided).

### 13. Stock, as Wade Warehouse and Mira Materials

Open **Stock**. The story leaves Maple's Toronto plant
with its stores, about twenty materials (trading goods valued at moving
average price, batch-managed and serial-numbered ones, and an installation
service), their stock, goods movements, physical inventory counts and
outbound deliveries with their goods issues. **Wade Warehouse** works the
warehouse, **Ines Inventory** counts, and **Mira Materials** keeps the
material master. **Counts due** has the M10 washers at the Toronto
plant's main store, given their counting indicator at the end of the story
and never counted there.

**This month stays open in Maple.** The story closes and signs off
today's month for Maple Industries Canada, as a real close does, then
unlocks it again through an approved unlock request and closes and locks
the previous month instead. So you can post today in Maple (goods
receipts, billing, invoices), while **Period close** still shows a closed,
locked month. The **Close cockpit** shows today's close open again: after
its sign-off late invoices arrived, and the close agent proposed an
accrual and a comment on a variance that wait for **Carla Controller**
(docs/demo-script.md, **Journey 4**). The group MAPLE's
final run for this month reads as stale, and in January the locked month
is last year's December. Everything the story made can be looked at.

### 14. Fixed assets and leases, as Carla Controller and Lena Leases

Sign in as **Carla Controller**, open **Finance** and look under
**Assets and leases**. **Fixed assets** lists Maple's machines: the
milling machine, the lathe and the others active, one retired and the
copy entered twice, cancelled. Open one to see its cost, its depreciation
in each ledger and its history. **Asset acquisitions** shows how the
supplier's invoice for two machines was split onto them; **Clearing
items** is what is still waiting to be put on an asset. **Retirements**
has the press, part sold and the rest scrapped; **Transfers** the milling
machine moved to another cost center and part of it to a tool.
**Depreciation runs** lists the monthly runs, and the **Asset history
sheet** gives the year's movements per asset class (also as a download).

Then sign in as **Lena Leases**. **Leases** has two contracts: the office
floor rented from Tyrell for three years, active, and the sales office's
delivery van, a draft waiting for the signed contract. Open the floor's
contract for its 36 payments and its schedule of interest and
depreciation. **Lease runs** has the run of the floor's first month. The
list of leases links to the lease liability's split: what is due within
a year and what later, reconciled to the ledger.

### 15. Analytics, as Anna Analyst, Ben Buyer and Carla Controller

Sign in as **Anna Analyst**, open **Controlling** and look under
**Analytics**. **Saved reports** has her report of expenses by cost
center this year, run every day; open it and run it to see the figures.
**Report runs** lists its daily runs, kept with their results (the first
appears a minute or so after it was scheduled). **Explore** asks the
figures a question of your own: choose a metric such as revenue or
expenses, a breakdown such as cost center or month, and the company.

Then sign in as **Ben Buyer**: **Metric watchers** has his three
watchers on spend, the newest on this year's spend above a limit, which
raised an alert. A watcher belongs to the person who set it, so each
person sees only their own.

Sign in as **Carla Controller**: **Alerts** lists two alerts on Ben's
watchers, one she acknowledged during the story and this year's, still
open, and one on Ada's watcher of this year's revenue, open too. Under
**Controlling**, choose Maple Industries Canada: **Plan comparison** by
profit center compares this month's revenue of the Montreal and Toronto
offices in the budget (PLAN) and the forecast (FC), and by cost center
and on accounts the story's other plan lines; **Plan against actual**,
**Center balances**, **Plan lines** and **Profitability** show the
year's figures. **Saved reports** has her revenue reports, one shared
with Vera Viewer. Process maps are **Pia Process Analyst**'s: the
purchase-to-pay process drawn from the story's orders, receipts,
invoices and payments.

### 16. Administration, as Ada Admin

Sign in as **Ada Admin** and open **Administration**.

- **Access**: **Users** lists the story's people, its AI agents and Maple's
  billing system; open a person to see their roles and the companies
  they may act in. Open Bea Newhire, whom the story bound to the sign-in
  service: **Replace the binding** binds her again with another subject,
  and **Remove the binding** takes it away with a reason, after which she
  cannot sign in (nobody changes their own). The form also lists the
  walkthrough's stopped stand-in (port 39188); choose the sign-in service
  (port 39191). From the day after the story, binding is **Ivan
  Identity**'s, not Ada's: a rule keeps whoever binds people apart from
  whoever administers access, so sign in as Ivan to bind Bea or Noor
  Newhire, who hold no roles yet (people holding more are bound by the
  operator). The rule cannot start on the story's own day: Ada's
  administrator role was given every permission that day, when the
  tenant was made, and a grant cannot end on the day it starts, so Ada
  still binds people on that day and the rule starts the next.
- **A fresh sign-in before an access change.** Granting a role, blocking
  someone, changing the AI policy and binding a person to the sign-in
  service or removing the binding each ask for a sign-in with a second
  factor within the last 5 minutes, as they would with your company's own
  service. Try it: open a person, choose **Grant a role**, pick a role and
  select **Grant**. The workspace sends you to sign in again: choose Ada
  Admin, and the sign-in service asks you to **Confirm second factor**
  (a real one would ask for a code from an authenticator app or a security
  key; here you just confirm). You come back to the same form, filled in
  as you left it, saying **Sign-in confirmed. Check and submit again.**:
  nothing was sent yet. Select **Grant** once more and the role is
  granted. Within the next 5 minutes, other such changes go through
  without asking again. Ending a role or a company access, granting or
  ending a role's permission, and making or ending an SoD rule ask the
  same.
  **Roles** lists the job roles and the approver roles,
  each with its permissions and holders. **SoD rules** has the rule that
  whoever administers access does not release payment runs, the rule
  that whoever binds people to the sign-in service does not administer
  access (from the day after the story), a second one, on managing the
  organisation, which the story gave an end date, and the step-up
  step's trial rule, in force for the day after the story only.
- **Organisation**: **Org units** lists the plants of Maple and its UAE
  sister company and their stores; the companies themselves are under
  Finance. **Number ranges** shows how each company numbers its
  documents.
- **Configuration**: **Change requests** lists every configuration change
  of the story by status: under **Draft**, the material group for safety
  equipment Ada drafted at the end and has not submitted (it is
  based on the configuration version active then, and the close
  activated newer ones after it: its activation would be refused as
  stale; before submitting it, edit it onto the active version: its
  base set to that version and its proposed configuration taken from it
  with the safety group added again, since changing the base alone would
  undo what the close activated); nearly all the
  others approved and active, one waiting for approval and a few
  withdrawn; open one to see its changes, its evidence and who
  approved it. **Regression suites**, **Configuration versions** and
  **Country packs** are the replays, versions and countries' rules behind
  them.
- **Integration**: **Connectors** has SAP's file, the treasury system,
  the UAE company's two e-invoicing services (one of them Evatra) and the
  Toronto warehouse, transport and trade compliance systems (the last
  three switched off).
  **Integration messages** lists what went to and came from them.
  **Webhooks** has the treasury system's subscription, active, with its
  deliveries, and group reporting's, paused until its endpoint has the
  secret, holding the close's sign-off for it; the tab of deleted ones
  has the tax analytics' and the supplier portal's.
- **AI and agents**: **Agent sessions** lists what each agent did and
  the tools it called; **Recommendations** what the agents recommended
  and what people decided. **AI policy**, which only Ada may change, has
  AI on, the platform's models and a monthly cap of 100.00 USD on model
  spending that Ada set just before the close (the cap is always in US
  dollars, the currency of the models' prices). Under it, **Usage** shows
  the month's model calls per agent or person, beside the cap (the
  current month; pick the month the story ran if it was another); their
  cost is 0.00 USD, because the try-out's stand-in model is priced at
  nothing. With the real Claude API switched on (below), what you do
  after the story shows here at its real cost.
  **Agent runs** lists the runs people asked agents for, newest first,
  and **Ask an agent** (there, for a person whose role may request agent
  runs) asks one of the seventeen recommending agents for a run with its
  parameters as plain fields. Eight of them answer in the try-out (see
  **Asking an agent in the try-out** below): their runner picks the run
  up within seconds, and its page names the agent that picked it up and
  shows the recommendation it made, a canned answer of the try-out, not
  a model's. A run of any other agent stays **Waiting for a runner**; the
  person who asked may cancel it on its page.
- **Ada's own analytics**: saved reports and metric watchers belong to
  the person who made them, so Ada keeps her own: **Saved reports** has
  her revenue by month this year, run every day (**Report runs** lists
  its runs, the first a minute or so after it was scheduled), and
  **Metric watchers** her watcher on this year's revenue above nine
  tenths of what it was, which raised an alert, open on its page.

## Part 2: the story in the terminal

Everything the screens show was made by the story. To read it, open the
file named at the start (`…/erp-try-it/story.log`) or scroll up in the
Terminal window. Each step starts with a line beginning `━━ Step`; plain
sentences tell what happens; `(as Carla Controller)` says who acts;
indented lines are the system's answers; `refused:` is the system saying
no, with the reason; each step ends with "passed", or "skipped" with the
reason when that part is not built yet. Lines starting with `$ erp call`
are the exact requests sent; you can skip them. To watch it live instead,
start with `TRY_IT_PAUSE=tour make try-it`: it then waits for **Enter** at
each of these steps.

1. **Step 1, a company brought over from SAP.** Maple kept last year's
   books in SAP and goes live on 1 January of this year. SAP does not say
   the time zone, so the first draft is refused; with it, the company is
   set up and its people get their roles. Step 3 then migrates last year's
   books, and the material master and stock at go-live in a run of this
   year.
2. **Step 4, a purchase.** Ben cannot approve his own request, Priya does;
   a price above the approved one needs a release; the chairs arrive.
3. **Step 5, an invoice exception.** The same invoice sent twice under two
   numbers: posting the second is refused (it would make twenty chairs
   invoiced for ten received), and it is cancelled.
4. **Step 7, a payment run.** Above CAD 4,000 it needs two people besides
   Tom: Tara asks Fiona for a second approval, then releases it.
5. **Step 8, the bank statement.** A missing earlier statement is noticed;
   payments are matched to the statement lines, large ones wait for Carla.
6. **Step 14, reports.** Trial balance, a drill-down, revenue by year,
   expenses by month as an Excel workbook.
7. **Step 18, a scanned invoice** read into a draft invoice.
8. **Step 57, dunning.** A dunning run proposes a notice for a late
   customer; nothing is sent until it is confirmed.
9. **Step 63, a customer order** delivered in two shipments; delivering
   more than ordered is refused.
10. **Step 170, work in progress for the screens.** A requisition left
    waiting for approval, an order part received with a change drafted,
    invoices overdue today, a dispute left open, a receipt left to apply,
    a lease drafted, a report scheduled, an alert left open, a webhook
    paused and a monthly cap on AI spending; then revenue planned by
    profit center, a count due, a configuration change drafted, Ada's own
    report and watcher, a sales order changed and an order blocked for
    credit. None of it posts.
11. **The final step, the close.** The checklist, the checks the system
    runs, Carla refused as the preparer and Fiona's sign-off; then this month is unlocked again for
    the try-out and the previous month closed and locked.

At the end the story lists every step, passed or skipped.

## What has a screen, and what you cannot see in the browser yet

The web workspace covers finance, purchasing, sales, stock and supply,
controlling and administration. These have screens:

- **Approvals**: requests waiting for a decision, and their history
- **Supplier invoices**: list, detail, edit, scanned-invoice capture,
  down payments
- **Payment runs**: propose, approve and release, payments, bank files
- **Bank**: statements, matching lines to payments, reconciliation
- **Journal**: posted and parked entries, new entries (also from a file)
- **Close**: periods, close checks, foreign-currency revaluation
- **Tax returns**: registrations, draft returns, preparing and filing
- **Consolidation**: the group's runs, intercompany differences and
  consolidated statements
- **Year-end**: year closes and balance carry-forwards
- **Reports**: trial balance, supplier open items, GR/IR, ledger
  reconciliation (each also as a download), a document's audit history
- **Purchasing**: requisitions, purchase orders and their changes,
  requests for quotation, contracts, goods receipts, spend
- **Fixed assets and leases**: assets, acquisitions, retirements,
  transfers, depreciation runs, the asset history sheet, lease contracts,
  lease runs and the lease liability's split
- **Analytics**: saved reports and their runs, metric watchers and
  alerts, questions on the figures, process maps
- **Administration**: users, roles, segregation of duties, org units,
  number ranges, configuration changes, connectors, webhooks, the AI
  agents' sessions, runs and recommendations, the AI policy; compliance
  (risks, controls and their tests and sign-offs, the control matrix,
  retention, legal holds, archiving runs); monitoring (background jobs,
  evidence exports)
- **Sales and customers**: customers and their credit limits, quotations,
  sales orders, orders blocked for credit, prices, billing documents,
  customer invoices and credit memos (with e-invoices), incoming
  payments, aging and account statements, collections, dunning, disputes
- **Stock and supply chain**: materials and their valuation, stock,
  batches and serial numbers, stock movements, outbound deliveries,
  counts, material plans, planning runs, sales and operations plans
- **Cash**: the cash position, the liquidity forecast and its flows
- **Controlling**: cost centers, profit centers, segments, hierarchies,
  cost plans, internal orders and their settlement, allocations,
  plan/actual and plan comparison, center balances, margin,
  profitability

These are built and work, as the story shows, but have **no screen yet**
(they are used through the system's interface, by other systems and by
the story):

- Purchasing: supplier catalogs
- Sales: returns, sales scheduling agreements
- Stock and supply chain: warehouse and transport
- Access reviews and privacy (the personal data inventory)
- Asking the AI agents questions in plain words

## Checking every screen as every person (the crawl)

With the workspace open, type in another Terminal window:

```
scripts/try-it.sh crawl
```

It signs in as each of the story's people in turn, through the same
sign-in page you use, and follows every link the workspace shows them,
from the home page on, at most three of each kind of page. It only reads:
it never sends a form, so the company's data stays as it is. It checks
that no page fails, that no link or menu row leads to a missing page or to
one the person may not use, that every page has a way on, that an empty
list says it is empty, and that every form goes to a real page and carries
its security field. It takes a few minutes; what it found is in
`crawl.txt` in the try-out's folder, one line per finding (the page, the
person, the kind, where it was seen), and the command fails when there is
any. The tests run the same crawl on every change, with test data and one
person per job (ADR-0052, the crawl).

## Asking an agent in the try-out

Once the story has ended, the try-out starts a runner (`erp agent serve`,
ADR-0086) for each agent below, with the agent's own pass, so a run a
person asks for on **Administration**, **Agent runs**, **Ask an agent**
(Ada may ask for any of them, Ruth Receivables for the collections agent),
or Alex on a held supplier invoice's page (**Ask the agent**), or Ines on
**Counts due** (**Ask the agent what to count**), is picked up within seconds and ends with a
recommendation. The answers are **canned**: the model stand-in answers
each of these agents from a script of the try-out
(`scripts/try-it/agents`), never a model, and every answer says so. They
are honest whatever you ask about, because they repeat only what the
agent's own code computed before asking the model or what a tool returned
to the run, or recommend nothing beyond "a person reviews it":

| Agent | What it answers |
|---|---|
| Risk (`risk`) | keep the ratings of each open risk the run found with every control passing its last test and no exception; the other risks get no recommendation, left for their owners |
| Access: a role's permissions (`access-roles`) | remove the permissions the run found unused in the period, or keep, as the run computed |
| Access: segregation of duties (`access-sod`) | the conflicts the run computed, or none |
| Access: access review (`access-review`) | for each principal the kind and first line the run computed |
| Integration monitoring (`integration-monitor`) | investigate each failing connector, subscription or bank file the run found; when nothing is failing, the run fails saying so |
| Supplier invoice exceptions (`invoices`) | on the one held invoice asked about: the reason the match held it, for a person to review; an invoice not on hold, or with a recommendation still open, is refused before a run starts |
| Count planning (`count-plan`) | count every material the run listed as due at the plant, in its order; the inventory controller decides on the recommendation's page and counts from there (docs/demo-script.md, **Journey 5**); when nothing is due, the run fails saying so |
| Collections (`collections`) | reads the company's worklist on the key date and each customer's open items, then per customer: its overdue amount, oldest due date, dunning level and disputed amount as the worklist returned them, and one fixed rule: wait for the dispute when every overdue item is disputed, else a reminder with a draft message; when nothing is overdue, the run fails saying so (docs/demo-script.md, **Journey 3**) |

The other nine agents get no runner in the try-out, so their runs stay
**Waiting for a runner** (cancel them on their page): their answer is
the model's own judgement on figures it reads with its tools, which a
canned answer cannot honestly give. They are credit scoring
(`credit-score`), bid comparison (`bid-compare`), support diagnosis (`support-diagnose`), savings
(`savings`), control monitoring (`control-monitor`: its "no exception"
says the audit trail was checked, which the stand-in cannot do), planning
(`plan`), replenishment (`replenish`), demand forecasting
(`demand-forecast`) and process documentation (`enablement-docs`).

The runners' logs are in the try-out's `runners` folder;
`scripts/try-it.sh status` says whether each runs, and `stop` stops them
with everything else. A runner's pass lasts an hour, so the try-out mints
a new one and starts the runner again before it ends (after the run in
hand). With the real Claude API switched on, no runner is started unless you name its agent (see
**Asking an agent in live mode** below).

## What is different from the real thing

- **Signing in.** A real company signs in through its own sign-in service.
  Here a stand-in on your Mac plays that part, and lets you choose who you
  are without a password. It is registered for the try-out's company the
  same way a company's real service is, and it is reachable from this Mac
  only. Its second factor, asked before an access change, is a button to
  confirm, where a real service checks an authenticator app or a
  security key; the rule that asks for it is the production rule. It is a
  tool of the try-out and the tests; it is never part of what is
  delivered.
- **The certificate warning.** A real workspace has a certificate from a
  public authority; here one is made on your Mac, so the browser warns.
- **Outside systems** (the bank, the e-invoicing service, the warehouse
  system, the reading assistant) are stand-ins on your Mac too: nothing
  leaves it, unless you switch the reading assistant to the real Claude
  API as the next section says.

## Using the real Claude API

The story always runs on the stand-in model, so loading Maple's data
costs nothing and goes the same way every time. If you want what you do
**afterwards** to use the real Claude model, at its real price, give the
try-out an API key (product owner, 16 December 2026):

1. Create a key in the Claude Console and, while you are there, set the
   **spending limit** of the key's organization or workspace. That limit
   is the hard one: Anthropic stops the calls there. Maple's monthly cap
   of 100.00 USD (Administration, AI policy) and the agents' budgets are
   the product's own limits **on top of** it, not instead of it.
2. Copy the key, then in Terminal (the key goes from the clipboard to the
   file, never onto the screen or into the shell's history):

   ```
   mkdir -p ~/.config/erp-try-it
   (umask 077 && pbpaste > ~/.config/erp-try-it/model-api-key)
   chmod 600 ~/.config/erp-try-it/model-api-key
   ```

   The file must be yours, readable by you alone (mode 600), a single
   file (no link), and outside the project folder, any git repository and
   the try-out's folder; otherwise the try-out
   refuses to start and says why. Another place can be named with
   `TRY_IT_MODEL_KEY_FILE`.
3. `make try-it` as usual. It says **LIVE MODE** at the start, tells the
   story on the stand-in, then records the model's price, starts the
   server again on the same data with the real API, and says
   **The try-out is now LIVE**, naming the file the key was read from.
   The try-out never reads, prints or logs the key itself: the server
   reads it from the file and sends it to Anthropic alone.

**What goes live and what stays on the stand-in.** The story's own model
calls stay on the stand-in and are recorded at 0.00 USD.
After the switch, **Capture an invoice from its document** (stop 8) is a
real call, and so is an agent's run from the terminal, for example, from
the try-out's `work` folder:
`ERP_AGENT_TOKEN=$(cat tokens/support-agent) ../bin/erp agent support-ask "How do I release a blocked invoice?"`
with `ERP_API_URL` set to the server's address (`scripts/try-it.sh
status` shows it). The passes in `tokens` are made at the switch and last
an hour; a new one (the admin address is the API's port plus 10,
39190 by default): `ERP_ADMIN_URL=http://127.0.0.1:39190 ../bin/erp token
-tenant $(cat tokens/support-agent.tenant) -subject support-agent >
tokens/support-agent`. **Usage**, under the AI policy, shows the real cost.
The other outside systems stay stand-ins.

**Asking an agent in live mode.** In live mode the try-out starts no
agent runner of its own accord: each run a runner picks up is a real, paid
call. Name the agents whose runner it shall start when you start it, for
example `TRY_IT_LIVE_RUNNERS=collections-agent make try-it` (several with
spaces between, in quotes; those whose runner the stand-in has:
`risk-agent`, `access-agent`, `integration-agent`, `count-agent`, `ap-agent`
(the invoice exceptions agent) and `collections-agent`): a run asked of them on
**Ask an agent**, with **Ask the agent** on a held invoice's page, or with **Ask the agent what
to count** on **Counts due**, is then picked up and answered by the model. A run of any other agent waits, **Waiting for a
runner**, until you start the agent's runner yourself; the window that
says **The try-out is now LIVE** prints the command. For the risk agent,
from the try-out's `work` folder:
`ERP_AGENT_TOKEN=$(ERP_ADMIN_URL=http://127.0.0.1:39190 ../bin/erp token -tenant $(cat tokens/risk-agent.tenant) -subject risk-agent) ERP_API_URL=http://127.0.0.1:39180 ../bin/erp agent serve`.
It claims the oldest run asked for of its agent, runs the agent as
`erp agent risk` does, at the real price, and the run ends with the
agent's session; it says what it does on the terminal and stops with
Ctrl-C after the run in hand. Its pass lasts an hour: when it ends the
runner stops and says so; start it again with the same command.

**What is sent.** Only what a call needs: Maple's fictional data that the
document or the agent's tools bring in, and what you type or upload. The
AI policy's redaction applies as it does in production.

**The price** recorded is Claude Opus 5.5's (model `claude-opus-5-5`),
per million tokens, as published at
<https://platform.claude.com/docs/en/about-claude/pricing> on
16 December 2026 and confirmed by the product owner that day:

| Input | Output | Cache write (5 minutes) | Cache write (1 hour) | Cache read |
|---|---|---|---|---|
| 4.00 USD | 20.00 USD | 5.00 USD | 8.00 USD | 0.20 USD |

The product's price table holds one cache-write rate; it records the
5-minute one, the only one the product's requests use (the 1-hour rate is
never charged). The price applies from the day of the switch (UTC); the
story's calls keep the 0.00 USD they were recorded at. The prices are in
`scripts/try-it/model-prices.json`.

**The agents' budgets.** The story gives each agent a monthly budget of
2.00 USD (the forecast, the close and the receipt matching
agent 5.00). Before each call the product holds
what the call could cost at most (all 16,000 output tokens it may ask
for, about 0.32 USD, plus its input), and settles it at the real cost
after; so an agent is refused once its month's real spending leaves less
than that hold, at about 1.60 USD. The terminal then says **Model budget
exhausted** and when the budget renews (the first of next month). Ada can
raise an agent's budget: **Users**, the agent, **Edit**, **Monthly
budget**. Capturing an invoice is a person's call: only Maple's cap
applies to it.

**Back to the stand-in.** Remove the file
(`rm ~/.config/erp-try-it/model-api-key`), then `scripts/try-it.sh stop`
and `make try-it` again. Each `make try-it` tells the story afresh on the
stand-in before it switches, so a restart costs nothing until you use the
model by hand.
