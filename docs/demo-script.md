# The demonstration script, January 2027

This is the script a presenter follows to show the product in the local
try-out, module by module (product owner, 9 December 2026: demonstrations
in January, module by module). It is written for a finance and operations
audience. Each module takes five to ten minutes: what is already there
from the story, one thing done live from start to finish, and what the
audience should notice. Where two people must do two steps, the script
names both, in order, and the refusal the audience sees when one person
tries both.

Everything here comes from the product as it is today: the screens'
own words (quoted in **bold** or "quotes"), the story the try-out tells
(`scripts/walkthrough.sh`) and the people it sets up (docs/try-it.md,
"Who is who"). A line marked *(to verify in the room)* could not be
checked without running the try-out: try it once before the audience
arrives.

## Before you start

**Start the try-out the day before, or at least two hours before.** In
Terminal, in the project folder: `make try-it`. Preparing takes a few
minutes the first time; telling the story takes half an hour to over an
hour, depending on how busy the Mac is. It ends with **The web workspace
is open** and the address, `https://127.0.0.1:39192/login/maple`. Leave
that window open. docs/try-it.md has the details, the certificate warning
included (Chrome: **Advanced**, then **Proceed to 127.0.0.1**).

Starting the day before has one more reason: some rules the story sets
take effect **the day after the story** (who may bind people to the
sign-in service, Administration below). Started the same morning, those
rules show as starting tomorrow. The story cannot start the binding rule
on its own day: Ada's administrator role was given every permission on
the day the story made the tenant, and a permission cannot end on the
day it starts, so Ada still binds people that day and the rule, which
nobody may break on a day it is in force, starts the next.

**Signing in.** The sign-in page, **Sign in to the try-out**, stands in
for a company's sign-in service: click a person's name, no password. To
change person, **Sign out** (account menu, top right) and sign in again.
A second browser (or a private window) lets you keep two people signed
in side by side, which helps for the two-person steps.

**Choose Maple Industries Canada.** The story's company is Maple
Industries Canada. Lists show every company; pick **Maple Industries
Canada** in the **Company** filter and **Apply the filters**. Screens
that show one company at a time (the reports, receivables' aging,
incoming payments to apply, credit blocks, center balances, plan
comparison, plan against actual, profitability, counts due) open on the
first company by name, **Acme Corp US**, which has little in it. Choose
Maple there first. Once chosen, the next screen, reached by a link or
by the side navigation, opens on Maple too; a second step through the
navigation, from a page whose address names no company, goes back to the
first company by name, and so does a fresh sign-in (ADR-0052, the
company a screen opens on). There is no personal default company yet.

**Time of day.** Maple's documents are dated on Toronto's day. The UAE
sister company's are dated on Dubai's day, nine hours ahead in January:
from about 15:00 Toronto time, a UAE document carries the next day's
date. Show UAE documents in the morning. *(This is the only time-of-day
effect found so far.)*

**Over New Year.** A story told in December ends with Maple's number
ranges of the next year taken on and its January opened in each ledger,
so a demonstration on or after 1 January posts in the new year; the new
year's documents carry it in their number (CI2027-1). Only Maple is set
up so: show the UAE sister company's and Acme's documents, and post none
of theirs, until the story is told again in January.
Journey 4 is the exception: its close is that of the story's month,
December, still open, and its accrual posts on 31 December.

**Amounts that keep a demonstration on one approval step.** The story's
configuration sends:

- a requisition or a purchase order's release up to CAD 10,000.00 to
  one approver (the purchasing manager, Priya); above it, to the
  purchasing manager and then a process owner. Priya is a process owner
  too, but nobody approves one request twice, so the second step is
  **Fiona Finance Director**'s, the story's other process owner.
- a manual journal entry above CAD 10,000.00 to the controller (Carla);
  within it, it posts at once.
- a payment run above CAD 4,000.00 to a second approval before release.
- count differences above CAD 50.00 to the controller.

**What you cannot show in the try-out today.**

- **Most agents answering requests.** Only the risk, access, integration,
  count, supplier invoice exceptions and collections agents answer **Ask an agent** in
  the try-out, with canned recommendations (docs/try-it.md); a run of another agent waits for a
  runner (it can be cancelled).
- **Sending UAE e-invoices** to a real provider: the try-out has no
  provider key; the story's sending goes to a stand-in on the Mac.
- **Screens not built yet**: supplier catalogs, sales returns and
  scheduling agreements, warehouse and transport, access reviews,
  privacy (the personal data inventory), asking the agents questions in
  plain words. The story uses them through the system's interface.
- **Reading any scan live.** On the stand-in, a capture always answers
  with Tyrell's invoice TY-7002, whatever the file: capture the sample
  `TY-7002.pdf`, whose page prints just that, and no other (**Journey 1**
  below); capturing a customer's order from its document (**Sales**) is
  refused, since the answer is no order. A real reading needs the real Claude API (docs/try-it.md).
- **Real sign-in and second factor**: the stand-in's second factor is a
  button (**Confirm second factor**). The rule that asks for it is the
  production rule.
- **Real AI**: the story's model is a stand-in at no cost. docs/try-it.md
  says how to switch to the real Claude API afterwards.
- No PDF documents (product owner, 4 November 2026).

**Live actions change the data.** Everything done live stays. To show a
module again from the same starting point, run `make try-it` again,
which starts afresh with a new copy of the company (half an hour or
more); `scripts/try-it.sh reset` deletes the try-out's data. Never run
two demonstrations' live actions on one story unless the second does
not depend on the first.

**Document numbers.** Numbers come from Maple's number ranges and change
with the year and with how far the story got, so this script finds
records by their supplier, customer, description and status rather than
by number. The stable codes are the plant **P100 Toronto plant**, its
**SL01 Main store**, the customer **Northwind Traders**, the supplier
**Tyrell Office Products**, and the accounts **6000** (Office and
administrative expenses) and **100000** (Bank - Operating, migrated from
SAP).

## The navigation, in its order

The side navigation's modules are, in this order: **Finance**,
**Purchasing**, **Sales**, **Stock**, **Controlling** (with
**Analytics** as its last group) and **Administration** (with
**Compliance** and **Monitoring**). **Approvals inbox** sits above them.
Each person sees only the rows their job's role allows, so the same menu
looks different for Ben and for Carla: worth pointing out once.

## 1. Finance

**People:** Alex Payables, Carla Controller, Tom Treasurer, Tara
Treasury Manager, Fiona Finance Director.

**Already there.**

1. Sign in as **Carla Controller**. **Finance** → **Journal entries**:
   parked entries by status, the close agent's proposals among them;
   **Browse the journal of posted entries** lists what was posted.
2. **Finance** → **Reports** → **Trial balance**, choose **Maple
   Industries Canada**, apply: each account by period, in the transaction
   currency and in CAD; click an account for the entries behind it;
   **Download as CSV**.
3. **Finance** → **Close cockpit**: this month's close and its checklist.
   Fiona signed it off; it is open again, because late invoices and the
   close agent's proposals came after (Journey 4). **Period close**: this month open again (the
   story unlocked it so the try-out can post), the previous month closed
   and locked.
4. Sign in as **Alex Payables**. **Finance** → **Supplier invoices**:
   posted, cancelled (the duplicate, which would have made twenty chairs
   invoiced for ten received) and reversed invoices; open one for its match with the
   order and receipt.
5. Sign in as **Tom Treasurer**. **Finance** → **Payment runs**: two
   released (one of CAD 180,108.81 that needed a second approval) and
   two rejected; open one for its payments (bank accounts by their last
   four characters) and its bank file. **Bank**: statements, matched
   lines, the reconciliation.

**Live: a manual entry above the limit, posted with a second person's
approval (Alex, then Carla).**

1. As **Alex Payables**: **Finance** → **Journal entries** → **Enter a
   new entry**. Company **Maple Industries Canada**, posting date today.
   Line 1: account **6000**, amount `12000.00`; line 2: account
   **100000**, amount `-12000.00`. **Park the entry**.
2. On the parked entry's page, **Post the entry**. The page says: "The
   entry is above the company's limit: it waits for another person's
   approval."
3. Open the request (**Approvals inbox** → **Your requests**): Alex
   sees "You asked for this approval. Someone else decides it." and no
   decision buttons.
4. Sign in as **Carla Controller**. **Approvals inbox** → **To decide**:
   the entry's request. Open it, **Approve** with a comment.
5. Back on the journal: the entry is posted, with who approved it.

**What to notice:** the limit is Maple's configuration (CAD 10,000.00),
not a rule in the code; the person who asks never decides; every
decision is recorded with its comment.

**Show only (two people already in the story).**

- **Payment run, four eyes and a third.** Open the CAD 180,108.81 run:
  Tom proposed it; Tara asked for the second approval; Fiona approved;
  Tara released.
- **Live, if time allows (Tom, Tara, Fiona, Tara).** The story ends with
  supplier invoices due and unpaid in Maple: the close's monthly invoices
  of Rideau IT Services and Laurentian Paper, small older ones of Prairie
  Freight and Fundy Chemicals (Journey 4), and two posted for this,
  Tyrell Office Products' TY-6001, CAD 2,730.00, and Cabot
  Components' CC-4410, CAD 1,942.50. As **Tom Treasurer**,
  **Propose a payment run** for Maple, house bank RBC, CAD; then as
  **Tara Treasury Manager**, **Release the run**: "The run is above its
  company's limit: a second person approves its release first. Ask for
  the second approval below."; **Ask for the second approval**; as
  **Fiona Finance Director**, **Approve** in the inbox; as Tara, **Release
  the run** again. A run released live pays them: a second showing needs
  a fresh `make try-it`.
- **Period close sign-off.** Carla completed the close's tasks, so she
  was refused its sign-off; Fiona signed it off.
- **Tax** (Reporting group): the GST/HST returns Carla prepared and
  Fiona approved. Preparing a new return needs its period's ledger
  periods closed first, so it is not done live.

## 2. Purchasing

**People:** Ben Buyer, Priya Purchasing Manager.

**Already there.**

1. Sign in as **Ben Buyer**. **Purchasing** → **Requisitions**: the
   safety glasses (30 at CAD 18.50) wait for approval; the safety
   gloves were approved and ordered.
2. **Purchase orders**, newest first: the gloves' order from Tyrell
   Office Products, 200 ordered, 120 received; under its changes, the
   change to 250 Ben drafted and did not submit. **Match** compares
   ordered, received and invoiced.
3. **RFQs** (quotations in US dollars and yen, compared), **Contracts**,
   **Goods receipts** (with the return to a supplier), **Spend**.

**Live: from the waiting requisition to goods received (Ben, Priya,
Ben).**

1. As **Ben Buyer**, open the safety glasses' requisition, then its
   approval request: "You asked for this approval. Someone else decides
   it."
2. Sign in as **Priya Purchasing Manager**. **Approvals inbox** → **To
   decide**: the glasses' requisition. Open it, **Approve**.
3. Sign in as **Ben Buyer**. Open the requisition (now approved):
   **Create purchase order**. Check the supplier (Tyrell Office
   Products) and **Save the order**.
4. On the order: **Release the order**. Within the approved
   requisition's total it is released at once; above it, the release
   waits for Priya's approval as in step 2 (and, above CAD 10,000.00,
   then for Fiona's).
5. **Post goods receipt**: enter 30, **Post the goods receipt**. The
   order shows 30 received.

**What to notice:** the requester never approves; the order carries the
requisition; the receipt posts to the ledger at once (GR/IR) and shows
on the order's match.

**Optional:** submit Ben's drafted change to 250 gloves (**Purchase
orders** → the gloves' order → its change → submit); it raises the total,
so it waits for Priya.

**Optional, two approvers:** a requisition above CAD 10,000.00 (for
example 600 safety glasses at CAD 18.50, CAD 11,100.00) goes to Priya
first and then to **Fiona Finance Director** as process owner; once
Priya has approved, Priya opening it again sees "You have already
approved this request. The next approval is someone else's." *(To verify
in the room: that wording on the request's page.)*

## 3. Sales

**People:** Sally Sales, Ruth Receivables, Carla Controller.

**Already there.**

1. Sign in as **Sally Sales**. **Sales** → **Quotations** (open ones and
   one accepted); **Sales orders**, newest first: Northwind Traders'
   order blocked for credit and, before it, the draft of 40 brackets
   (changed from 30, its change listed).
2. Sign in as **Ruth Receivables**. **Customer invoices**: two invoices
   to Northwind, dated weeks ago, overdue today. **Dunning**: today's
   run, confirmed, with Northwind's notice. **Disputes**: the case on
   six hours of installation, open, assigned to Ruth. **Credit blocks**
   (choose Maple): the blocked order.

**Live A: apply a customer's payment (Ruth alone).**

1. As **Ruth Receivables**: **Sales** → **Incoming payments**, choose
   Maple: Northwind's 1,200.00 waits to be applied. **Apply**.
2. Choose an open item, **Apply**, but none of the invoices of journey
   2 (its table names them) if that journey is still to be shown. What
   the items do not take stays on Northwind's account as a credit.

**Live B: raise a credit limit (Ruth asks, Carla approves).**

1. As **Ruth Receivables**: **Sales** → **Customers** → **Northwind
   Traders** → **Credit limit**, choose Maple, **Show the limit**,
   **Change the limit** to a higher amount.
2. The page says: "The limit takes the change once another person
   approves it; until it is decided, the limit cannot be changed again."
3. Sign in as **Carla Controller**: **Approvals inbox** → **To decide**
   → the limit's request → **Approve**.

**Live C: a credit block released by the credit manager (Sally's
order, Ruth's release).**

1. As **Sally Sales**, open the story's newest order, Northwind's,
   confirmed over its credit and blocked: "The order was confirmed over
   the customer's credit limit. It takes no delivery and no billing
   until a credit manager releases it, or rejects it, which cancels it."
   Sally has no release button. (Do not count on confirming the
   draft of 40 brackets: the story leaves Northwind near or over its
   limit, so it may block too.)
2. Sign in as **Ruth Receivables** (the story gave her the credit
   manager role): **Credit blocks** → the order → **Release credit
   block**.

**What to notice:** a raise of a limit waits for a second person, a
lowering holds at once; selling and releasing credit are different
people's work.

## 4. Stock and supply

**People:** Ines Inventory, Wade Warehouse, Mira Materials, Priya
Purchasing Manager, Carla Controller.

**Already there.**

1. Sign in as **Wade Warehouse**. **Stock** → **Stock**: Maple's
   materials at **P100 Toronto plant**; tabs for batches and serial
   numbers. **Stock movements**, **Outbound deliveries** with their goods
   issues.
2. Sign in as **Mira Materials**. **Materials**: about twenty materials
   (trading goods at moving average price, batch-managed and
   serial-numbered ones, the installation service). **Material plans**,
   **Planning runs**, **S&OP**.

**Live A: count what is due (Ines; Carla only if the difference is
large).**

1. As **Ines Inventory**: **Stock** → **Counts due**, plant **P100**,
   storage location **SL01 Main store**: the M10 washers, never counted
   there. **Count these materials**.
2. On the count document: **Enter the counts**, type the quantity
   counted (a gain or loss needs a reason code), **Enter the counts**.
3. **Post the differences**. Up to CAD 50.00 of difference they post at
   once; above it, "The differences wait for approval": sign in as
   **Carla Controller** and approve in the inbox.

Counting and posting can be split: **Wade Warehouse** may create a count
and enter counts but not post them; **Ines Inventory** posts. The
product does not refuse one person doing both; the split is by role.

**Live B: a new material, approved (Mira, then Priya).**

1. As **Mira Materials**: **Materials** → **New material**, a trading
   good with a description, **Create the material**. "The material was
   saved as this change, which applies once it is approved in
   Approvals."
2. Sign in as **Priya Purchasing Manager** (process owner): **Approvals
   inbox** → **To decide** → **Approve**. If the description looks like
   an existing material's, the request lists the possible duplicate.

## 5. Controlling

**People:** Carla Controller.

**Already there** (choose **Maple Industries Canada** on each report).

1. Sign in as **Carla Controller**. **Controlling** → **Cost centers**,
   **Profit centers**, **Hierarchies**.
2. **Plan comparison** by profit center: this month's revenue of the
   Montreal and Toronto offices in the budget (PLAN) and the forecast
   (FC, a tenth higher).
3. **Plan/actual**, **Center balances**, **Plan lines**,
   **Profitability**: the year's figures.
4. **Internal orders**, **Settlement runs**, **Allocation cycles** and
   **Allocation runs**: the story's period-end work.

**Live:** a reading module. Change the plan comparison's versions or
company, and click through from a balance to its entries. Nothing here
needs two people in the try-out.

## 6. Analytics (under Controlling)

**People:** Anna Analyst, Ben Buyer, Carla Controller, Pia Process
Analyst.

1. Sign in as **Anna Analyst**. **Controlling** → **Saved reports**: her
   expenses by cost center, run every day; open and run it. **Report
   runs** keeps each day's result.
2. **Explore**: choose a metric (revenue or expenses), a breakdown (cost
   center or month) and Maple; largest first.
3. Sign in as **Ben Buyer**: **Metric watchers**, his three on spend,
   the newest raised an alert. A watcher is its creator's alone.
4. **Live:** sign in as **Carla Controller**: **Alerts** → the open
   alert on this year's spend → **Acknowledge**. "Records that you have
   seen it. The watcher goes on, and its next period's alert is a new
   one."
5. Sign in as **Pia Process Analyst**: **Process maps**, purchase to pay
   drawn from the story's orders, receipts, invoices and payments.

## 7. Administration

**People:** Ada Admin, Ivan Identity, Olive Compliance Officer, Tara
Treasury Manager, Tom Treasurer.

**Already there.**

1. Sign in as **Ada Admin**. **Administration** → **Users**: the
   story's people, its AI agents and Maple's billing system; open a
   person for their roles and companies. **Roles**; **SoD rules** (in
   force today; the tab **All, ended ones too**).
2. **Change requests**: every configuration change by status; under
   draft, Ada's material group for safety equipment (its activation
   would be refused as stale: it was based on an older version).
3. **Connectors**, **Integration messages**, **Webhooks** (group
   reporting's, paused).
4. **AI policy**: AI on, a monthly cap of 100.00 USD; **Usage** at 0.00
   USD (the stand-in model costs nothing). **Agent sessions**,
   **Recommendations**, **Agent runs**.

**Live A: a role granted, with the second factor (Ada).**

1. As **Ada Admin**: **Users** → **Noor Newhire** (no roles yet) →
   **Grant a role**, choose a role (for example a financial analyst's),
   **Grant**.
2. The workspace sends you to sign in again. Choose **Ada Admin**; the
   stand-in shows **Confirm second factor**: click it (a real service
   asks for an authenticator code or a security key).
3. Back on the same form, filled in as you left it: "Sign-in confirmed.
   Check and submit again." Nothing was sent yet. **Grant** again: "The
   role was granted."
4. Within the next 5 minutes, other access changes go through without
   asking again.

**Live B: binding and granting kept apart (Ada, then Ivan).**

1. Still as **Ada Admin**: **Users** → **Ivan Identity** → **Grant a
   role** → **tenant_admin** → **Grant**. Refused: "A segregation-of-duties
   rule bars this: you hold permissions it keeps apart." *(To verify in
   the room: this exact wording on the user's page.)* Ivan binds people
   to the sign-in service; the rule keeps whoever binds apart from
   whoever administers access.
2. **Users** → **Ada Admin** (herself): her own page offers no binding
   button, since nobody changes how they sign in themselves (the story
   shows the API's refusal: "You cannot change how you sign in
   yourself; another administrator must."). From the day after the
   story, no user's page offers Ada a binding button: her role no
   longer binds anyone.
3. Sign in as **Ivan Identity**. **Users** → **Carla Controller** →
   **Replace the binding**: refused, "This person decides approvals:
   only the platform's operators change how they sign in, so that no
   administrator could approve their own requests as a second person."
4. Still as Ivan: **Users** → **Bea Newhire** (no roles) → **Replace
   the binding**: the sign-in service (port 39191, not the stopped one
   on 39188), the subject, **Bind**; the second factor is asked as in
   Live A. Not Noor after Live A: she now holds access Ivan does not,
   and the binding is refused ("This person holds access you may not
   use: only someone who may use all of it can change how they sign
   in.").

**Compliance (Olive Compliance Officer).**

1. Sign in as **Olive Compliance Officer**. **Administration** →
   **Risks**: highest score first. **Controls**: PAY-01, "A payment run
   is released by a person other than the one who proposed it.", owned
   by **Tara Treasury Manager**, tested by Olive; for the story's month
   Tara's first sign-off is withdrawn and her second, "effective with
   exceptions", stands. **Control matrix**.
2. **Live:** **Risks** → **New risk**: its owner is Olive unless she
   chooses another person.
3. **Live: only the control's owner signs it off (Tom, then Tara).**
   Sign in as **Tom Treasurer** (his control owner's role signs off and
   reads the controls, but PAY-01 is Tara's): **Administration** →
   **Controls** → PAY-01 → **Sign off**, a conclusion and a comment,
   **Sign off**: refused, "Only the control's owner signs it off or
   withdraws a sign-off." Sign in as **Tara Treasury Manager**: the
   month the story signed is signed already ("The period is already
   signed off: withdraw that sign-off first."), so she withdraws her
   sign-off with a reason (**Withdraw the sign-off**) and signs the month
   off again. In a month the story did not sign (in January, for a story
   told in December), she signs it off at once.
4. **Retention**, **Legal holds** and **Archiving runs** are **Rhea
   Records Administrator**'s.

**AI and agents.**

1. As **Ada Admin**: **Agent runs** → **Ask an agent**, choose the risk
   agent, **Ask the agent**. The run waits for a runner; the try-out's
   picks it up within seconds, so **Show where it stands now**: **Completed**,
   with what the agent recommended, canned and saying so (it advises on
   the open risks it found clear alone, and none is an answer too). In
   live mode no runner is started unless it was named at the start: the
   run waits, and **Cancel the run** withdraws it.
2. **Recommendations**: what the agents recommended in the story and
   what people decided. An agent never posts, approves or signs: the
   story shows each refusal.

## Separation of duties and the second factor

Each pair below: who acts first, who second, and what the screen says
when the first person tries the second step. "Approve" is in **Approvals
inbox** → **To decide** → the request.

| Step | First | Second | If the first tries the second step |
|---|---|---|---|
| Requisition | Ben Buyer submits | Priya Purchasing Manager approves | "You asked for this approval. Someone else decides it." |
| Purchase order release (when the rules ask) | Ben Buyer releases | Priya Purchasing Manager approves | the same |
| Requisition or release above CAD 10,000.00 | Ben Buyer submits or releases | Priya Purchasing Manager approves, then Fiona Finance Director (process owner) | Priya on the second step: "You have already approved this request. The next approval is someone else's." |
| Manual entry above CAD 10,000.00 | Alex Payables parks and posts | Carla Controller approves | the same; on the entry, Alex sees: "The entry waits for another person's approval in the approvals inbox. You asked for it, so you may not approve it; you may withdraw the request, which parks the entry again." |
| Payment run above CAD 4,000.00 | Tom Treasurer proposes; Tara Treasury Manager asks for the second approval | Fiona Finance Director approves; Tara releases | Tom: "You proposed this run, so another person releases or rejects it." Tara approving: "You asked for this approval…"; Tom approving: "You took part in this work, so segregation of duties keeps you from approving it."; Fiona releasing: "You approved this run's release, so another person releases it. You may still reject it." |
| Bank line matched by hand, above CAD 10,000.00 | Tom Treasurer matches and posts | Carla Controller approves its posting | "You asked for this approval. Someone else decides it." (had another person posted Tom's match, Tom approving would see "You took part in this work, so segregation of duties keeps you from approving it.") |
| Credit limit raise | Ruth Receivables changes | Carla Controller approves | "You asked for this approval. Someone else decides it." |
| New customer | Ruth Receivables requests | Carla Controller approves | the same |
| Supplier change or new supplier | Ben Buyer or Alex Payables requests | Carla Controller approves (supplier master data) | the same |
| New material | Mira Materials creates | Priya Purchasing Manager approves | the same |
| Count differences above CAD 50.00 | Ines Inventory posts | Carla Controller approves | the same |
| Period unlock | Tom Treasurer asks | Carla Controller approves | the same |
| Tax return | Carla Controller prepares | Fiona Finance Director approves; Carla records the filing | "You asked for this approval. Someone else decides it." |
| Period close sign-off | Carla Controller completes the tasks | Fiona Finance Director signs off | "You completed a task of this close, and its company separates sign-off from preparation. Another person signs it off." |
| Binding vs granting access | Ivan Identity binds people to the sign-in service | Ada Admin grants roles | Granting Ivan tenant_admin: "A segregation-of-duties rule bars this: you hold permissions it keeps apart." *(to verify in the room)* |
| Own binding, an approver's binding | (anyone) | another administrator, or the operator for an approver | Own: no binding button on one's own page (the API refuses: "You cannot change how you sign in yourself; another administrator must."); an approver's: "This person decides approvals: only the platform's operators change how they sign in…" |
| Control sign-off | Olive Compliance Officer tests | Tara Treasury Manager (the owner) signs off | Not the tester's step; anyone but the owner (Tom Treasurer, live) is refused: "Only the control's owner signs it off or withdraws a sign-off." |

Split by role only, not refused for one person holding both (say so if
asked): selling and releasing a credit block (Sally Sales, Ruth
Receivables as credit manager); counting and posting a count (Wade
Warehouse, Ines Inventory). The story keeps a small team's overlaps on
purpose (ADR-0052, the try-out's people by job): Ben orders and receives;
Tom proposes runs and also holds the release role, and the product
refuses his release of his own run.

**The second factor (step-up).** Granting a role, ending a role or a
company access, granting or ending a role's permission, making or ending
an SoD rule, blocking someone, changing the AI policy, and binding a
person to the sign-in service or removing the binding each ask for a
sign-in with a second factor within the last 5 minutes. The workspace
keeps the form, sends you to sign in, the stand-in asks you to **Confirm
second factor** (a button; a real service checks an authenticator app or
a security key), and you come back to the form: "Sign-in confirmed.
Check and submit again." Nothing is sent until you submit again.

## What the product owner may overrule

The screen defaults the coordinator decided without asking (ADR-0085's
"Defaults" and "As built" sections, ADR-0052's "As built"), one line
each. Note any you want changed during the demonstration.

**Everywhere**

- Indigo colour scheme; light theme by default (switchable, remembered by
  the browser); no logo yet, the product's name in the header.
- No pie, donut or dual-axis charts.
- Dates as 2026-11-24; an amount is the number then its currency code; a
  negative one in parentheses.
- Lists show "more" (a next page), not total counts; a column empty on
  every row is hidden.
- Reports have no totals row: the workspace never adds up, converts or
  mixes currencies.
- A partner by name, its number on a muted line below; an empty value
  from another party as a dash.
- Decision buttons in one row under the header, the main action first; a
  stop or undo is a form with a required reason, not a pop-up; a
  destructive action is a red button saying what follows.
- A screen opens on the company in the address, else the previous page's,
  else the first company by name; no personal default company.
- Home shows the companies only.
- Analytics is a group under Controlling, not a module.

**Finance**

- Groups in order: General ledger, Payables, Treasury, Close, Assets and
  leases, Revenue recognition, Reporting.
- Suppliers have one row, under Finance; companies stay under Finance.
- Approvals inbox: 25 a page, tabs **To decide**, **Your requests**,
  **All requests**.
- Supplier invoices: status tabs (on hold is the exception queue), latest
  invoice date first.
- Payment runs: cards by status, latest run date first; payments 50 a
  page.
- Bank statements: tabs imported, gap, reconciled; latest closing date
  first.
- A new journal entry is dated today in the company's currency.
- Period close and the trial balance open on the leading ledger and this
  year; supplier open items on today's key date.
- Fixed assets: active first, net book value of the first ledger;
  leases active first; revenue contracts drafts first.
- Cash tiles show every digit of the amount, not a rounded figure.

**Purchasing**

- Groups: Ordering, Sourcing, Receiving, Analysis.
- An order's page shows its ten newest changes and receipts.
- A supplier typed in a form is found by number, else by the one name
  beginning so.

**Sales**

- Groups: Master data, Selling, Invoicing, Receivables, Collections
  management.
- Items, deliveries, billing documents and notices ten at a time.
- An accepted quotation offers making the order in one step.

**Stock and supply**

- Groups: material master (with valuation), warehouse, shipping,
  counting, planning.
- Stock: every plant's current stock; batches and serials as tabs.
- A new material is a trading good by default.
- Counts due open on the previous page's plant, else the company's first.
- S&OP: a new review spans 3 months.

**Controlling and Analytics**

- Cost and profit centers open on active ones; center changes pending
  first.
- Management reports: the company's year, the first plan version by code
  compared with the next.
- Internal orders open on released orders.
- Saved reports: mine, by title; watchers active and alerts open first;
  a new watcher is monthly, "above".
- Explore: largest first, 50 rows, a chart of the first 12; process maps
  open on purchase to pay.

**Administration**

- Groups: Access, Organisation, Configuration, Integration, AI and
  agents, Compliance, Monitoring (service status last).
- Users: people first (agents and services in their own tabs), active
  first, by name.
- Roles by code; SoD rules in force today.
- Change requests: drafts first; configuration versions newest first.
- Integration messages open on the warehouse tab; webhooks not deleted
  first; a signing key shown once.
- AI policy: the month's usage, costliest first; agent runs newest first.
- Risks: highest inherent score first; a new risk's owner is its author.
- Compliance order: Risks, Controls, Control matrix, Retention, Legal
  holds, Archiving runs.
- Background jobs and evidence exports newest first; a new export is the
  previous calendar month.

## Journey 1: a supplier's invoice, from its document to the ledger

**People:** Alex Payables, Priya Purchasing Manager (and Ada Admin to show
the agent's record). **Time:** about ten minutes; five without part A.
Every step is in the browser.

**Already there.** The story ends with two deliveries of Tyrell Office
Products in Maple, both ordered by Ben and fully received, both invoiced
above the agreed price:

| Invoice | Order | Invoice's price | State |
|---|---|---|---|
| **TY-7001**, 24 conference chairs, CAD 1,638.00 with GST | 62.50 each | 65.00 each | captured, held by the match, the agent's recommendation open |
| **TY-7002**, 10 side tables, CAD 1,260.00 with GST | 115.00 each | 120.00 each | not captured: its document is the file `TY-7002.pdf` |

The window that says **The web workspace is open** prints where
`TY-7002.pdf` is. Copy it to the Desktop before the audience arrives, and
open it once: it is a page anyone can read.

**Part A, live: from the document to a held invoice (Alex).**

1. Sign in as **Alex Payables**. **Finance** → **Supplier invoices**
   (`https://127.0.0.1:39192/invoices`), then **Capture an invoice from
   its document** (`/invoices/capture`).
2. Company **Maple Industries Canada**, choose `TY-7002.pdf`, **Upload
   and capture**. The page follows the reading and opens the new invoice.
3. Look at the page: supplier, number, amounts and tax code are filled in,
   the purchase order was found by the number the document prints, and
   **Document** shows the page itself beside them. It is parked: nothing
   is in the ledger.
4. **Run the three-way match**. The invoice goes **On hold**: "The price
   differs from the order beyond the tolerance", with both prices and the
   tolerance. **Purchase order and goods receipts** shows that all ten
   tables came. An approval request was opened for the exception.
5. **Ask the agent**, on the same page. (On Maple Industries Canada's
   invoices only: the story lets this agent read no other company's, and a
   run on another's, such as SI8, ends **Failed**.) The run's page opens: "The run is
   asked for", **Waiting for a runner**. After a few seconds **Show
   where it stands now**: **Completed**, picked up by the invoice exceptions agent, with
   its recommendation under **What the agent recommended**. Open it, and
   from there the invoice: still on hold, the recommendation on it, and
   the button gone until a person has decided. On the stand-in the answer
   is canned and says so ("This is the try-out's canned answer"); with the
   real Claude API it is the model's own, in its own words, and costs real
   money, and the agent's runner is started only when it was named at the
   start (`TRY_IT_LIVE_RUNNERS=ap-agent`) or by hand (docs/try-it.md,
   **Asking an agent in live mode**).

**Part B: what the agent did, and what people decide (Alex, Priya).**

6. **Finance** → **Supplier invoices**, **On hold**
   (`/invoices?status=on_hold`), open Tyrell's **TY-7001**: the same case,
   which Alex asked the agent about in the story. Under **Agents'
   recommendations** it asks for a credit note: it compared the invoice
   with its match, its order and its receipts, gives the difference
   (CAD 60.00 before tax), and drafts the message to the supplier. The
   page says that an agent wrote it. The invoice is still on hold: the
   agent changed nothing.
7. **Open the approval request** on that page: Alex cannot decide it,
   because his match asked for it.
8. Sign in as **Priya Purchasing Manager**. **Approvals inbox**
   (`/approvals`), **To decide**: the exception of TY-7001. Say that Priya
   knows the new price was agreed. **Approve** with that as the comment.
9. As **Alex Payables** again, open TY-7001 (now under **Parked**), then
   **Post the invoice**. **Open the journal entry it was posted as**, on
   the same page, shows what went to the ledger.
10. Back on the invoice, under the recommendation, **I did something
    else**, a comment ("Priya had agreed the new price"), **Record the
    decision**. Had Priya rejected the request, Alex would have sent the
    agent's draft and chosen **I followed it**.
11. Optional, as **Ada Admin**: **Administration** → **Agent sessions**
    (`/agent-sessions`), the invoice exceptions agent's session: every
    read it made, and one recommendation.

**What a controller should notice.** A person asks for the agent, on one
invoice, and only a person whose job may both ask and read all that the
agent reads. The agent has no permission to
approve, release, post or pay, and reads Maple alone. The tolerance is
Maple's configuration. The person who asked for the exception is not the
one who allows it. The invoice's page keeps the document, the match and who
ran it, the recommendation and who decided it, and leads to the approval
(who allowed it, with the comment) and to the journal entry. The story's own
recommendation on TY-7001 was scripted, not a model's: say so.

**To reset.** TY-7001 can be decided once, and `TY-7002.pdf` captured once
(a second time: "This document has already been captured."). For a second
showing run `make try-it` again.

## Journey 2: bank statement lines matched to customer invoices

About ten minutes. **People:** Tom Treasurer, then Ruth Receivables; two
browsers help. **The point for a controller:** rules do the certain part,
an agent proposes the uncertain part with its reason and how sure it is,
and only a person posts. Everything is Maple Industries Canada's, in CAD.

**Already there** (the story made it on its own day). Northwind Traders
has more than twenty open invoices. The newest statement of the bank
`RBC` has four customer payments:

| Line | Payer, and what the payment says | Amount | Left for |
|---|---|---|---|
| 1 | Northwind Traders, "Payment of invoice CI…" | 1,275.00 | Tom to match and post, live |
| 2 | Northwind Traders, "Forklift training, both invoices" | 2,605.50 | Ruth: the agent's proposal, medium |
| 3 | NWT Holdings, "Deposit return unit 14" | 1,390.25 | Ruth: the agent's proposal, low |
| 4 | Northwind Traders, "Inv … and …" | 2,758.75 | a run of the agent by hand (below) |

The agent's two proposals were made during the story, its model the
stand-in. An agent run on a receipt cannot be started from a screen
today: say so if asked.

**Tom: the bank line becomes a receipt.**

1. Sign in as **Tom Treasurer**. **Finance** → **Bank** (`/bank`),
   choose Maple, and open the newest statement of `RBC` (four lines, not
   reconciled): `/bank/statements/{id}`.
2. **Line 1**, **Not matched**: **Payer or payee** and **What the payment
   says** are what the bank sent. Open **Match by hand**, choose **An
   incoming payment, to the bank's incoming payments clearing account**,
   give a reason under **Why**, send it: "The line is matched."
3. **Post the line** (leave the date empty): "The line is posted." The
   money is in the bank's account and waits on clearing account 1015; no
   invoice is touched yet. Lines 2 to 4 are at this point already.

**Ruth: the rules first.**

4. Sign in as **Ruth Receivables**. **Sales** → **Incoming payments**
   (`/receipts`) → **Receipts to apply** (`/receipts/unapplied`), choose
   Maple: the receipts that wait, 1,275.00 among them; two have an **Open
   proposal**.
5. **Propose matches**. It lands on **Receipt proposals**
   (`/receipt-proposals`): "The matching rules ran", with a new
   proposal for 1,275.00 (the rules read every waiting receipt, so there
   may be others), found by **Rule: invoice named in the payment's
   text**, confidence **High**.
6. Open it (`/receipt-proposals/{id}`): the reason, and the one invoice it
   pays. **Accept and apply the receipt**: "The proposal is accepted and
   the receipt applied." **Incoming payment that applied the receipt**
   (`/receipts/{id}`) shows the invoice cleared.

**Ruth: then the agent's proposals.**

7. Back in the list, two are found by **Assistant: an agent, not a
   rule**. Open 2,605.50, **Medium**. Read **Why**: which invoices, and
   why the agent believes it. **Proposed by** names the agent.
8. **What the agent read and did** (`/agent-sessions/{id}`): its two
   calls, one that reads and one that proposes. It holds no permission to
   apply a payment, and a person must accept.
9. Go back and **Accept and apply the receipt**: two invoices cleared by
   one payment that named neither.
10. Open 1,390.25, **Low**. The payer is no customer, and the bank's text
    speaks of a deposit: only the amounts fit. Under **Reject the
    proposal** give the reason, "Our rent deposit back from the landlord,
    not a customer's payment.", and send it: "The proposal is rejected.
    The receipt still waits to be applied." Neither the rules nor the
    agent propose these items for it again.

**What to say.** Three payments, three different answers: certain by
rule, likely by agent, wrong by agent and stopped by a person. Each is on
record with who proposed, why, and who decided.

**The agent run by hand, on the real model.** Only in a try-out started
on the real model (docs/try-it.md), and only when the product owner has
said yes to the cost. Line 4's text shortens its invoices' numbers, which
the rules do not read. In a second Terminal window:

```
D=${TMPDIR:-/tmp}/erp-try-it; cd "$D/work"; . ./receipt-journey.env
export ERP_API_URL=http://127.0.0.1:39180 ERP_ADMIN_URL=http://127.0.0.1:39190
export ERP_AGENT_TOKEN=$("$D/bin/erp" token -tenant "$(jq -r .tenant_id "$D/people.json")" -subject receipt-agent)
"$D/bin/erp" agent receipt-match -legal-entity "$LEGAL_ENTITY" -receipt "$RECEIPT"
```

Then Ruth opens **Receipt proposals** and decides it as in steps 7 to 9.
The agent may also make no proposal and say why; both are right answers.
Its words are its own: do not promise the audience a sentence.

**To play it again.** The decisions are postings and stay. Stop the
try-out (Ctrl-C) and `make try-it` tells the story anew. To rehearse
without using it up, stop before each last button: opening pages and
reading proposals changes nothing; steps 2, 3, 5, 6, 9 and 10 can each be
done once.

## Journey 3: ask an agent who owes us, and check its answer

**Person:** Ruth Receivables, Maple's collections specialist (Ada Admin
to show the agent's limits). **Time:** about six minutes.
Every step is in the browser.

**Already there.** The story leaves Maple's customers with overdue and
disputed invoices. Two weeks after the day the story ran, two customers
are overdue: Northwind Traders with CAD 3,050.00 (240.00 disputed in two
cases) and Harbour Tools with CAD 200.00. Use that day as the key date.
(A key date a month after the story brings seven customers, one of them,
Northwind Holdings, with nothing open after its credit: a longer answer,
and a dearer one on the real model.)

**Ask (Ruth).**

1. Sign in as **Ruth Receivables**. **Administration** → **Agent
   sessions**, the **Agent runs** tab
   (`https://127.0.0.1:39192/agent-runs`), then **Ask an agent**
   (`/agent-runs/new`). Each agent says what it does and what it needs.
2. **Collections worklist** (`/agent-runs/new?agent=collections`).
   Company **3000 Maple Industries Canada**, key date: two weeks after
   the story's day (empty is today). **Ask the agent**.
3. The run's page opens (`/agent-runs/{id}`): **Waiting for a runner**.
   After some seconds **Show where it stands now**: **Picked up** or
   **Running**, with who picked it up, then **Completed**. The page does
   not change by itself. The stand-in takes about ten seconds; the
   real model takes longer, and nobody can promise how long.

**The answer.**

4. **What the agent recommended**: one line per customer, each with the
   next step in words, its overdue amount and the reasons.
5. Open Northwind Traders' (3050.00 CAD, written as the tool returned
   it), by its time (`/recommendations/{id}`): the figures, the reasons and the draft
   of a message. Nothing was sent. **Open the object** leads to the
   customer's page (`/customers/{id}`).

**What the answer rests on.**

6. Back on the run, **See what the agent read**
   (`/agent-sessions/{id}`): every call the agent made, in order, with
   what it asked for.
7. **Collection worklist**, among the first calls: the worklist (`/collections`)
   opens on the same company and key date. Compare the overdue amount and
   the disputed amount with the recommendation's: they are the same.
8. Back, **Customer account statement**: the invoices behind the amount
   (`/receivables/statement`). **Dispute cases** (`/disputes`): the open
   cases it took into account.

**What the person decides.** Ruth reads the draft and writes to the
customer herself, calls, or leaves it. The recommendation stays **Open**:
the workspace has no button yet to record what she did with it, except on
a supplier invoice and on a count proposal (Journey 5). Say so if asked.

9. Optional, as **Ada Admin**: **Administration** → **AI policy**
   (`/ai-policy`), the monthly cap and what each agent used.

**What a controller should notice.** The agent reads the same records,
through the same permissions, as Ruth's screens; she may ask it only
because her job may read all of it. It has no tool that writes to a
customer, starts a dunning run or closes a dispute. A number no tool
returned is refused before it is recorded. A customer whose every
overdue invoice is disputed is never recommended a reminder.

**On the stand-in** the figures are really read from the worklist, and the advice
is one fixed rule, not judgement; each answer says "This is the try-out's
canned answer". **On the real Claude API** the words, and
which step it recommends, are the model's own: compare the figures, do
not promise a sentence. The try-out then starts this agent's runner only
when it was started with its name
(`TRY_IT_LIVE_RUNNERS=collections-agent make try-it`); otherwise the run
waits (docs/try-it.md, **Asking an agent in live mode**). Each question
is a paid call.

**To play it again.** Ask again: nothing was changed, and each run adds
its own recommendations. No reset is needed.

## Journey 4: the close assistant explains a variance and proposes an accrual

About ten minutes. **Person:** Carla Controller, alone. **The point for a
controller:** the agent does the reading a month-end asks for and shows
what it read; nothing it writes is in the ledger or in the report until a
person accepts it. Everything is Maple Industries Canada's, in CAD.

**Already there** (the story made it on its own day). This month's close
was signed off, then late invoices came. The close agent ran twice, and
left two things to decide:

| What waits | The figure | What it rests on |
|---|---|---|
| A comment on **530000 IT Services** against the previous period | 4,200.00, against 0.00 | one journal entry: Rideau IT Services' invoice for a replaced server |
| An accrual on **6200 Rent** for Prairie Freight's pallet storage | 120.00 | its invoices of the three months before, 120.00 each; none for this month |

Both were made with the stand-in for the model, so the words are scripted:
say so. The agent's run cannot be started from a screen today; it was
started by a command. Say so if asked.

**The variance.**

1. Sign in as **Carla Controller**. **Finance** → **Close cockpit**
   (`/closing`), choose Maple, open the close of the story's month
   (`/closing/{id}`; in January, last year's December):
   it is open again.
2. **Variances** (`/closing/{id}/variances`). **Compare with** Previous
   period, **Rows** Not explained, apply. The thresholds are Maple's
   configuration: 500.00 and 10 %. Point at 530000 IT Services: 4,200.00
   against nothing, one agent proposal waiting.
3. Open the row's **Comments** (`/closing/{id}/comments`), then the
   proposed comment (`/variance-comments/{id}`). Read the text: the
   figure, and the one invoice that makes it.
4. **Entries cited**: open the entry (`/journal/entries/{id}`). The
   4,200.00 is there. Go back.
5. **What the agent read and did** (`/agent-sessions/{id}`): the close, the
   variance report, the account's entries, then one proposal. Go back.
6. **Accept the comment**, as it is or with words of your own under **Text
   in its place**: "The comment is accepted: it explains the row." The
   comment keeps who proposed it and who accepted it.

**The accrual.**

7. **Finance** → **Accruals** (`/accruals`), **Proposed**: one line,
   pallet storage, 120.00. Open it (`/accruals/{id}`). Read the reason.
8. Under **What it rests on**, open one of the three invoices (`/invoices/{id}`),
   and go back. **What the agent read and did** is here too.
9. **Open its parked entry** (`/journal/parked/{id}`): expense against
   accrued liabilities, not in the ledger. **Post the entry**: "The entry
   is posted."
10. **Open the journal entry it was posted as** (`/journal/entries/{id}`):
    this is the accrual in the ledger, posted by Carla. The proposal's
    page now reads **Posted**.

**Or say no.** In place of steps 9 and 10, on the proposal's page give a
reason, "We gave the storage up last month.", and reject it: its parked
entry is cancelled, nothing is posted, and the page keeps the reason and
who gave it. One proposal waits, so choose one of the two endings.

**What a controller should notice.** The agent holds no permission to
post, to accept a comment or to sign off a close. The accrual rests on
invoices one can open, the explanation on an entry one can open. The
person may change the entry before posting it, and the proposal then says
so. If the row's figures change after a comment was accepted, the report
says **Comment out of date**: 6000 Office and administrative expenses is
such a row in the same report, and the agent left it to a person. The
close cannot be signed off again until its checks pass.

**The agent run by hand, on the real model.** Only in a try-out started on
the real model (docs/try-it.md), and only when the product owner has said
yes to the cost. Fundy Chemicals' waste collection, 95.00 a month, was
invoiced for the last three months and not for this one, after the agent
had run; and 530000 has no current comment against the same period last year.
In a second Terminal window:

```
D=${TMPDIR:-/tmp}/erp-try-it; . "$D/work/close-journey.env"
export ERP_API_URL=http://127.0.0.1:39180 ERP_ADMIN_URL=http://127.0.0.1:39190
export ERP_AGENT_TOKEN=$("$D/bin/erp" token -tenant "$(jq -r .tenant_id "$D/people.json")" -subject close-agent)
"$D/bin/erp" agent close-accruals -close "$CLOSE"
"$D/bin/erp" agent close-variances -close "$CLOSE" -basis prior_year
```

Run the accruals first and decide them before the second command: an
accrual posted afterwards changes its account's row, and a comment on that
row is then out of date. The agent may propose more than this, or nothing
and say why. Its words are its own: do not promise the audience a
sentence.

**To play it again.** The decisions stay. Stop the try-out (Ctrl-C) and
`make try-it` tells the story anew. To rehearse without using it up, stop
before the last button of steps 6 and 9: opening pages changes nothing.

## Journey 5: the agent proposes what to count, the controller decides

**Person:** Ines Inventory, Maple's inventory controller (Carla Controller
only if a difference is above CAD 50.00; Ada Admin to show the agent's
record). **Time:** about eight minutes. Every step is in the browser.

**Already there.** The story leaves about ten materials due for a count at
the main store (**SL01**) of the plant **P100**, moved this year and never
counted there, from cutting oil and hinges to desk lamps. In the story Ines accepted one earlier proposal, Wade
counted what it named and Ines posted it.

**Ask (Ines).**

1. Sign in as **Ines Inventory**. **Stock** → **Counts due**
   (`https://127.0.0.1:39192/counts/due`). Choose the plant **P100 Toronto
   plant** and **Show results**: the page opens on another plant. The list
   shows what has a counting interval of its own and is due: the M10 washers.
   Say that most of the stock has no interval, so this list is not the
   whole answer.
2. **Ask the agent what to count**. The form (`/agent-runs/new`) opens with
   the agent **Count planning**, company **3000** and plant **P100**
   filled in. **Ask the agent**.
3. The run's page (`/agent-runs/{id}`): **Waiting for a runner**. After a
   few seconds **Show where it stands now**: **Completed**, with its
   recommendation. The page does not change by itself.

**What the agent proposes.**

4. Open the recommendation (`/recommendations/{id}`). **Materials to
   count**: each material by number and description, where it lies, and why it is
   due: its class (A the materials that make up most of the year's
   consumption), its movements over the year, and when it was last
   counted. A number opens the material. Under it **The agent's reasons**.
   The page says that an agent wrote both.
5. Nothing has been counted, blocked or created: **Stock** →
   **Counts** (`/counts`) is as it was.

**What the person decides.**

6. Under **Decision**: **I followed it**, a comment if you like, **Record
   the decision**. (**I did something else** and **I set it aside** end
   here: no count is offered.)
7. The page now shows **Count them**, with one button for each storage
   location. **Count the materials at P100/SL01**: the new count's form
   (`/counts/new`) with the materials filled in. Take out all but two or
   three, so that the audience does not watch ten be counted: a material
   on an open count document cannot move until it is posted. Keep
   **Hinge H20** or **Washer M10**, which take a quantity alone; a
   material kept in batches takes its count batch by batch. **Create the count
   document**.
8. On the count document (`/counts/{id}`) enter the quantities. To show a
   difference type one hinge less than its book and choose the reason
   **Missing on the shelf** (CAD 1.50, which posts at once).
   **Enter the counts**, then **Post the differences**. Above CAD 50.00
   "The differences wait for approval": **Carla Controller** approves in
   **Approvals inbox** (`/approvals`).
9. Optional, as **Ada Admin**: from the recommendation, **Open the
   session** (`/agent-sessions/{id}`): what the agent was asked and each call its
   model made. On the stand-in that is one, the recommendation itself.

**What a controller should notice.** The run, not the model, works out
what is due and ranks it; the agent chooses among those and gives its
reasons. A line it changes, invents or puts out of order is refused, and so
is a number no tool returned. It has no
tool that creates a count, enters a quantity or posts a difference.
Ines may ask it because her job may read all that it reads, and only a
person with her job's permission can record the decision. The decision,
who made it and the count document all stay.

**On the stand-in** the materials, classes, movements and dates are the
company's real ones, and the proposal is all of them in the run's order;
the reasons are canned and say so. **On the real Claude API** the agent may
leave some out and says why in its own words, and reads what earlier
counts found: do not promise a sentence. The try-out then starts this
agent's runner only when it was started with its name
(`TRY_IT_LIVE_RUNNERS=count-agent make try-it`); otherwise the run waits
(docs/try-it.md, **Asking an agent in live mode**). Each question is a
paid call.

**Not shown.** A material with serial numbers (the torque wrench) is named
in the proposal and left out of the count's form, with that said beside
it: the workspace cannot take serial numbers in a count yet.

**To play it again.** Ask again: what was counted and posted is no longer
due, the rest is. Live A of section 5 counts the M10 washers: leave them
for whichever is shown second. To start afresh, `make try-it`.
