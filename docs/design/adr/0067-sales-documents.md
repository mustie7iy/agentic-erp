# ADR-0067: Sales documents

**Status:** accepted (T78a, 2026-11-12; decided by default under ADR-0053 d;
`go-reviewer` had no blocking finding on T78a's last commit). It decides
the sales context and the documents of T78a-T79b
(`docs/design/plan-breadth-week2.md`, Lane A): quotation, sales order,
delivery confirmation and billing document. Prices (T80a, T80b) and the
order credit block (T77b) record what they build here too. Each slice
records what it built under "As built"; T78a's to T79b's, T80a's and T80b's are there now, with T80c's change of §11 (an entered price is the final net price) and T80d's of default 12 (a price unit without a unit price is refused), both the product owner's of 2026-11-12. Returns orders and their receipts (T85a, T85b; `docs/design/plan-breadth-week3.md`, Lane A) have no section of the decision: the plan decides them by default and they are recorded under "As built" alone. The defaults
taken and the questions left are listed at the end for the product owner's
digest.

## Context
The product owner asked for a first usable version of every capability in
scope by 2026-12-01, the main path only (2026-11-10, breadth first). The
tracker's group Sales and service › Quotations and sales orders has three
placeholders (Quotations, Sales orders, Order-to-delivery flow) and
Billing two (Billing documents, Revenue and receivable postings).
`plan-breadth-week2.md` splits them into the slices T78a-T79b and asks
T78a to write this ADR.

What the design already settles:

- 02 §2.2 names `sales` among the later contexts, "with the same rules"
  as the built ones. 03 §3.16 gives the patterns: documents as a header
  and items with a `document_number` from the number ranges; financial
  effects only through ledger postings; partners through partner roles
  (`customer` joins `supplier`); a shared `material` master in a future
  `product` context.
- ADR-0063 built `receivables` and says of itself "it is not a leaf: week
  2's billing posts through it" (§1). A customer invoice is items by
  revenue account with a net amount and an output tax code, taxed at the
  invoice date (§4), posted as the customer's open item with its payment
  terms (§5).
- T74a gave a customer its data in a company: the reconciliation account
  and the payment term (`partner.Customers`).
- Purchasing documents (`internal/procurement`) hold an item as a quantity
  (a decimal string, `numeric(20,6)`) in a unit of measure at a unit price
  per price unit, extended with `money.Scale` and summed with `money.Sum`.
- ADR-0005 (money in minor units), ADR-0003 (RLS), ADR-0007 (outbox),
  ADR-0008 (row locks and state guards), ADR-0011 (audit), ADR-0053
  (slices, headless first); the company's date in its time zone for a
  document dated today (product owner, 2026-10-31); events name a customer
  by id and number, never by name (product owner, 2026-11-05).

What nothing settles, and the plan decides by default (its "Defaults
chosen" 1-7): net amounts, the item without a material master, the
quotation's and the order's statuses, the delivery as a confirmation, and
billing of delivered quantities through receivables.

## Decision

### 1. A context `sales`, built as receivables is
A new bounded context `sales` (schema `sales`, package `internal/sales`)
with its own outbox and inbox. It imports `config`, `ledger`, `partner`
and `tenancy`, and from T79b `receivables`, and reads them through ports
it declares, as receivables reads its own. It is not a leaf: `revenue`
(ADR-0068) reads it through `sales.Orders`. It posts nothing itself:
billing posts through receivables (§9). No foreign key leaves the schema
(02 §2.1).

### 2. The quotation (T78a)
A quotation is what the company offers a customer: a header (company,
customer, the day it was made, the last day it is valid, currency, net
value, status) and items (§3). It is numbered from the company's
`quotation` number range of its date's fiscal year and dated the
company's date today in its time zone; a person cannot set another date
in the first version. `valid_until` is not before that date.

Its statuses are `open`, `accepted` and `rejected`. The customer's answer
is recorded once, by a person, at the version they read (`If-Match`),
under the quotation's row lock: `POST /v1/quotations/{id}:accept` and
`:decline`. The plan names the second `:reject`; the contract keeps
`:approve` and `:reject` for approval decisions, made on approval requests
alone (04 §4.9, `api` `TestOperations`), and a quotation has no approval,
so the action that records the customer's rejection is `:decline` and the
status it gives stays `rejected`. A quotation whose validity ended before the company's date
today is not accepted (409 `sales.quotation_expired`): it is made again.
It may still be rejected, which only records the customer's answer. There
is no `expired` status and no job that sets one: whether a quotation can
still be accepted is read from `valid_until`. A quotation is not changed
and not deleted; the database allows the answer as its one update.

No document is produced for the customer (output management, later).

### 3. Items, net amounts and the price
One item shape serves the quotation and the sales order: what is sold by a
description and an optional free-text `item_key` (there is no material
master: plan, "Boundaries"; T80a finds prices by the key), a quantity
more than zero in a unit of measure of the reference data, a unit price
per price unit, the revenue account its billing credits and, optionally,
an output tax code.

- **Net amounts.** Sales documents carry net amounts (plan default 1). An
  item keeps its output tax code; the tax is calculated when the order is
  billed, at the invoice date, which is the tax date (ADR-0049 §4,
  ADR-0063 §4). The code is checked when the document is created: an
  output tax code of the company with a rate in force on the document's
  date, and not one that levies the subdivision its lines name, which a
  customer invoice refuses (ADR-0063 §4), so that an item never waits for
  a billing that cannot post.
- **An item's value** is quantity × unit price ÷ price unit, rounded half
  away from zero to the currency's minor unit (`money.Scale`), more than
  zero; the document's net value is the sum of its items' (`money.Sum`),
  exactly. Quantities are decimal strings held as `numeric(20,6)`, never
  floats.
- **One pricing function.** The item's price and value are set in one
  function for both documents (`internal/sales/pricing.go`, `price`). In
  T78a and T78b the price is the one entered with the item; price
  determination (T80a, T80b; §10) changes that function and nothing else
  of the documents.
- **The account.** Any account that can be posted in the company may
  carry an item, as on a customer invoice (ADR-0063, default 2). Revenue
  account determination comes later.

### 4. The customer
The customer is a business partner with the customer role. A quotation
checks it as receivables checks a customer at entry
(`partner.Postings.PostingBlock` with kind `customer`: active, the role,
not blocked for posting in the company). A sales order needs the
customer's data in the company (`partner.Customers.Customer`, `Usable`),
as a receivables document does when it posts: the order is what billing
posts from, and its payment term defaults from that data (§5).

### 5. The sales order (T78b)
A sales order is created from an accepted quotation, whose customer,
currency and items it copies, or directly from items. One accepted
quotation gives one order. Its payment term is the one given with it,
else the customer's in the company. Its statuses are `draft` and
`confirmed`; confirming is by permission, without approval, once, under
the order's row lock. An order is not changed or cancelled in the first
version (plan default 4). Each item shows its ordered, delivered and
billed quantities. The quotation's items are copied as they were offered,
prices included; items given directly are checked and priced as a
quotation's (§3). The order needs the customer's data in the company
(§4). `sales.Orders` is the context's published read of an
order with its items, as `procurement.Orders` is for payables.

### 6. Events and audit
Each change of a document's status writes an audit record and publishes
an event from the context's outbox in the same transaction (ADR-0007,
ADR-0011): `QuotationChanged`, `SalesOrderChanged`, and the later
slices' own. Events carry the document's net value, not its items, and
name the customer by id and number, never by name.

### 7. Permissions and agents
`sales.quotation.read` and `.write` (creating, and recording the
customer's answer); `sales.order.read`, `.write` and `.confirm`;
`sales.price.read` and `.write` (§10); `sales.customer_sales_data.read` and `.write` (§13, As built
"Customer sales data under its own permission"); the later slices add theirs. None is an approval permission. Every write of the
context is human-only (`x-agent: false`) in the first version, as
receivables' are (ADR-0063 §8): no ADR gives an agent a sales action, and
the order capture agent is a leaf of its own.

### 8. The delivery confirmation (T78c)
A delivery is a confirmation by a person, kept in the sales context
(plan default 5): quantities of a confirmed order's items were delivered,
or a service made available, on a date. It moves no stock and posts
nothing; billing and revenue recognition read it.

Only a confirmed order takes one. The order is read under its row lock
(ADR-0008), as a goods receipt reads its purchase order's items, so two
confirmations of one order wait for one another; an item's quantity is
at most what is open of it, what was ordered less what earlier
deliveries confirmed, with no tolerance. The date is not after the
company's date today in its time zone. A delivery is written once,
numbered within its order, and is not changed or reversed in the first
version. The order item's delivered quantity is the sum of its
deliveries, kept by the database, and each delivery moves the order's
version, since the order's representation shows what is delivered.

### 9. Billing (T79a, T79b)
A billing document bills an order's delivered quantities not yet billed,
at the order's prices, one order per document (plan default 6). Posting
it enters and posts one customer invoice in receivables in the same
transaction, with the billing date as invoice and tax date; the customer
invoice is the accounting record, not the legal tax invoice (plan
default 7; ADR-0063 §2).

Billing is cumulative. Under the order's row lock (ADR-0008), each item
of a document bills what is delivered of an order item less what earlier
documents of the order billed; its amount is the order item's net value
× the quantity billed so far, this document included, ÷ the quantity
ordered, rounded half away from zero, less the amounts earlier documents
billed of it. The documents of an item billed in full therefore add up
to its net value to the minor unit, the last taking the remainder, and
no quantity is billed twice. A created billing document holds its
quantities and is not changed or cancelled in the first version.

**An order whose item has lapsed cannot be billed (a caveat for T79b).**
An order's items were checked when they were entered (§3; a quotation's
when it was made) and an order is not changed in the first version (§5).
If an item's account can no longer be posted in the company, or its tax
code is no output tax code of the company with a rate on the billing
date, the order cannot be billed on that date and cannot be corrected:
T79a refuses the billing document (422 `sales.order_item_not_billable`)
rather than create one that could never post. Another billing date may
help for a tax code; nothing does for an account until orders can be
changed (later). T79b still meets what T79a cannot see when the
document is created: a refusal by receivables at posting (a blocked
customer, a closed period, an account or code that lapsed after the
document was created) leaves the document unposted, and a created
document is not cancelled in the first version.

**Posting (T79b).** `POST /v1/billing-documents/{id}:post` moves a
created document to posted once, under its row lock with a state guard
(ADR-0008). In the same transaction sales enters a customer invoice
through receivables' published API (`CreateInvoice`) and posts it
(`PostInvoice`), in process, through a port it declares: the document's
company, customer and currency, the billing date as invoice date, the
order's payment term, an item per item of the document with its
description, account, amount and tax code, and the document as the
invoice's source. Receivables calculates the tax and posts the entry
(ADR-0063 §4, §5); sales posts nothing itself. The invoice's net amount
is the document's to the minor unit and its gross is net and tax
exactly. The document then names the invoice and the invoice's entry.
Revenue is recognized as billed (plan default 11; revenue contracts are
ADR-0068's). What receivables or the ledger refuses fails the whole
transaction and is answered as a refusal of the document's post, with
the refusing context's code, the document's number and the document's
own fields. A posted document is not reversed or cancelled in the first
version.

### 10. Prices and their determination (T80a)
A price record is the net price of an item key in a company: for every
customer, or for one; per a price unit of a unit of measure, in a
currency; valid from a day and, when it has a last day, until it (plan
default 8). Records are insert-only: a price is never changed or
deleted, and a new price is a new record. A pricing analyst records
them (`POST /v1/sales-prices`, `sales.price.write`, human-only as every
write of the context, §7).

An item that gives a `unit_price` keeps it, whatever the records say:
the price sent with the item overrides the price list, and the item
reads `price_source` `manual`. An item without one takes the record of
its `item_key` in the document's company that is valid on the document's
date (the company's date, §2), in the item's unit of measure and the
document's currency; it reads `price_source` `price_list`. Among the
records that qualify:

1. the customer's price wins over the general one;
2. then the latest `valid_from`;
3. then, of two with the same `valid_from`, the one recorded last
   (`created_at`, then `id`), so that a price typed wrong is corrected by
   recording it again, and the choice never depends on the order rows
   are read in.

A record in another unit or another currency is not converted and does
not count: the unit and the currency must be the item's (V274 converts
one in the company's currency when the document's has none; As built
V274). An item with
neither a price nor such a record, or without an item key to look one
up by, is refused naming the price it lacks (422 `sales.no_price`,
`items[i].unit_price`). An item that sends a `price_unit` without a
`unit_price` is refused naming it (422 `request.validation_failed`,
`items[i].price_unit`; product owner 2026-11-12, T80d): the record's
price comes with its own price unit. The item key is compared exactly, as it is
stored.

The price is fixed on the item when it is created: the item stores the
unit price, the price unit and the net value, and a later record changes
no item. An order created from a quotation copies the quotation's items
with their prices and their sources (§5); it is not priced again. The
item's value is computed as before (§3): quantity × unit price ÷ price
unit, half away from zero at the minor unit, more than zero.

### 11. Condition types and the pricing procedure (T80b)
How an item is priced is the tenant's configuration (plan default 9):
the section `pricing` of the configuration document holds the
**condition types**, each a code, a name and a kind, `price` or
`discount_percent`, and one **procedure**, the condition types in the
order they apply. None is shipped in a country pack. The procedure names
each type once, a price first and no second price: one price is what the
discounts are taken from. A condition type is never removed once
activated and keeps its kind, as a payment term is never removed: price
records name it. Its name may change and it may leave the procedure. The
section posts nothing, so its changes are tier 2 (operational), a type's
name tier 1.

A price record (§10) may name a condition type. A record of a type of
kind `discount_percent` is a **discount**: for an item key in a company,
for every customer or for one, valid as a price is, a percentage more
than 0 and less than 100 of at most six decimals, with no unit, currency
or price. A record of a type of kind `price`, or without a type, is a
price. A record naming a type the active configuration does not have is
refused.

A tenant **without a procedure** prices as §10 says: the item has its
price, entered or recorded without a type, and no conditions. With a
procedure, an item is priced in its order:

1. **The price.** The price entered with the item or, without one, the
   record that applies (§10) among those without a type and those of the
   procedure's price type.
2. **Each discount type**, in the procedure's order: the record of that
   type for the item's key that applies, chosen as a price is (the
   customer's before the general one, then the latest `valid_from`, then
   the one recorded last). Its discount is its percentage of the value
   before it, the item's value less the discounts already taken, rounded
   half away from zero to the currency's minor unit (`money.Scale`). A
   type without such a record is passed over.

The item's net value is its value less its discounts, exact in minor
units, and stays more than zero (422 `sales.amount_not_positive`). The
item keeps the conditions applied, each with its type, the type's name
then, its rate (a price's unit price per price unit, a discount's
percent) and its amount, a discount's negative: the amounts add up to
the net value. They are fixed with the price when the item is created
and copied to the order a quotation gives. A price entered with the
item is its final net price (product owner 2026-11-12, T80c): no
discount is taken off it, its price is its only condition and its net
value is its value. As T80b built it, a discount applied to an entered
price as to a recorded one; that was default 15, which the product
owner overruled. An item without an item key has no discount either,
since discounts are recorded by key.

### 12. Scales on a price record (T80e)
A price or a discount may have a **scale** (`docs/design/plan-depth-3.md`
§T80e; SAP's scales on a condition record, from memory): a basis and up
to 20 levels. The basis is `quantity`, the item's quantity, or `value`,
the item's value before the condition, which only a discount has: a
price's value would be read from the price it is to give. A level
starts at a quantity in the scale's unit or a value in the scale's
currency, above zero and above the level before, and gives the rate of
the record's kind: a price per the record's price unit in its currency,
or a percent. An item takes the rate of the level with the highest
start its basis reaches ("from" scale), compared exactly (a quantity as
a decimal, a value in minor units); below the first level the record's
own rate applies, so a record always prices the items it finds.

A price's scale is in its own unit. A discount's states its unit or its
currency, and an item in another unit, or a document in another
currency, does not take the record: nothing is converted (§10), and the
determination passes on to the next record that applies. The level is
read when the item is priced and fixed with the price: the condition
keeps its `scale` (basis, level reached, its start), and an order from a
quotation copies it. A tenant without a procedure has no conditions
(§11): its items take a scaled price's level all the same.

### 13. Prices per customer price group (T80f)
A configuration administrator defines **customer price groups**
(`pricing.price_groups`, a code and a name; `docs/design/plan-depth-3.md`
§T80f; SAP's customer price group of the sales area data, from memory).
None is shipped; a group is never removed once activated, since records
and customers name it, and its name may change; tier 2, a name tier 1,
as condition types (§11). A customer's **sales data** in a company
(`sales.customer_sales_data`, one per customer and company, versioned)
holds its group, or none. A price record (§10, §11) may be for a group
instead of for one customer, never both.

The records of an item key are found by a fixed **access sequence**: the
customer's own record, then the record for the customer's group in the
document's company, then the general one, for prices and discounts
alike; within a step the latest `valid_from`, then the one recorded last
(§10). A customer without sales data in the company, or without a group,
goes from its own records to the general ones. The group is read when
the item is priced: a change of group holds for the items priced after
it, and the items priced before keep their prices (§10). Each condition
says which step found its record (`access`: `customer`, `price_group`
with the group, `general`). Configurable access sequences stay in
"later: pricing configuration variants".

## Alternatives
- **Discounts in a table of their own, with their own endpoint**: the
  plan puts `condition_type` and `percent` on `sales.price` and adds no
  endpoint; a discount is found as a price is, by the same key and
  dates.
- **The conditions in a table per item table**: two more tables to hold
  what is written once with the item and only read with it. A JSON
  array on the item keeps the snapshot with what it explains.
- **An entered price as the final net value, with no discount**: it
  would make the entered price a way round the customer's discount in
  one direction and deny the customer its discount in the other. Not
  taken in T80b (default 15); the product owner chose it on 2026-11-12
  (T80c, §11).
- **A price record changed in place, with versions**: the items priced
  from it would point at a row that no longer says what they took. An
  insert-only record with a validity is what the plan names, and the
  later record wins.
- **One record per key, customer, unit, currency and `valid_from`
  (a unique rule)**: a wrong price could then not be corrected for its
  first day. Not taken: the record written last wins.
- **Converting a price from another unit or currency**: needs unit
  conversions per item and a rate date; the plan lists currency
  conversion of a price for later.
- **Quotations and orders in `receivables`**: not taken. 02 §2.2 and 03
  §3.16 name `sales` as a context of its own, and receivables' documents
  post while sales' do not.
- **A leaf context** (as assets, cash, closing): not taken. Billing calls
  receivables in process and revenue recognition reads sales, which a
  leaf allows in neither direction.
- **Gross amounts with tax on the quotation**: the tax would be
  calculated at the quotation's date and again, perhaps differently, at
  the invoice date, which is the tax date. Net amounts leave one
  calculation, where receivables already makes it. Showing the tax on a
  quotation is listed for later.
- **An `expired` status set by a job**: a state that only repeats what
  `valid_until` and the date say, with a job to keep it true. Not taken.
- **One table for quotations and orders with a kind**: their statuses,
  their changes and what later slices hang on the order (deliveries,
  billing) differ; only the item shape is shared, and it is, in code.

## Consequences
- A new schema, its permissions and the document types `quotation` and,
  from T78b, `sales_order` for number ranges; a company without the range
  cannot create the document (422 `config.no_number_range`). The country
  packs bring them from Canada 2026.9 and UAE 2026.6 (ADR-0048 As
  built); a company on an earlier version adds them by applying one of
  them or by a change request.
- No cost of goods sold is posted by the sales chain (plan question 3).
- An item's account and tax code are checked when the document is
  created; billing checks again when it posts, through receivables.

## Defaults chosen (for the product owner's digest)
Plan defaults 1-7 above. Taken in T78a beside them:

1. A quotation is dated the company's date today; a person cannot set
   another date.
2. A quotation past its validity can still be rejected, not accepted.
3. An item's tax code is optional (an item without one bears no tax, as
   on a customer invoice) and is checked at the document's date.
4. An item's value is more than zero, so a price of zero is refused: a
   customer invoice item is more than zero (ADR-0063, default 3), and a
   free item could not be billed.
5. Every write is human-only (§7).
6. A code that levies its lines' subdivision is refused (§3).
7. The response names what it references: the company by code and name,
   the customer by number and name, each item's account by number and
   name (REVIEW.md, API-consumer classes).
8. The customer's rejection is recorded by `:decline`, not the plan's
   `:reject` (§2): the contract's rule on approval decisions decides it.

Taken in T80a beside plan default 8:

9. A price record names its unit and currency, and only an item in that
   unit on a document in that currency takes it; nothing is converted
   (amended by V274: a record in the company's currency is converted when
   the document's currency has none).
10. Of two records with the same `valid_from` the one recorded last
    wins; there is no uniqueness rule on a record's key and dates.
11. A record's customer is checked as a quotation's is (active, the
    customer role, not blocked for posting in the company); `valid_from`
    may be any day, past or to come.
12. `price_unit` sent without a `unit_price` is not read: a recorded
    price comes with its own. Overruled by the product owner on
    2026-11-12: it is refused naming the field (T80d).
13. Recording prices is human-only, as every sales write (§7).

Taken in T80b beside plan default 9:

14. A discount is recorded for an item key, general or for one customer,
    as a price is; there is no discount for a customer on every item
    (an access sequence, which the plan leaves for later).
15. With a procedure, the discounts found for an item's key are taken
    off an entered price too; an item without a key has none.
    Overruled by the product owner on 2026-11-12: an entered price is
    the final net price and has no discount (T80c).
16. A discount is more than 0 and less than 100 percent: one of 100
    would leave an item no value, which no item may have (default 4).
17. A price recorded without a condition type counts as the procedure's
    price, so the records made before a procedure was activated keep
    pricing; a record of a type applies only through a procedure that
    names its type.
18. The procedure has exactly one price, its first step; a condition
    type keeps its kind once activated.
19. Changes to the `pricing` section are tier 2, a type's name tier 1.
20. An item's conditions are kept as a JSON array on the item, with the
    condition type's name when the item was priced.

Taken in T80e (§12):

21. The record's own rate applies below its first level, rather than the
    record not applying there: every record prices the items it finds.
22. Only a discount has a value scale; a price's scale is by quantity, in
    its own unit.
23. A scaled discount in another unit or currency than the item's does
    not count, and the next record that applies is taken, as a price in
    another unit is passed over (default 9).
24. A record has at most 20 levels, each above the one before; the rates
    need not fall as the levels rise.
25. Without a pricing procedure the level reached is not shown on the
    item (it has no conditions); the unit price is the level's.

Taken in T80f (§13):

26. The customer's sales data lives in the sales context, keyed by
    customer and company, not on the partner context's customer data:
    only pricing reads it, and the partner context is another lane's.
27. The sales data is read and written with `sales.price.read` and
    `.write`: it holds the price group alone, which decides nothing but
    prices; a later field with another owner gets its own permission.
    Overruled by the product owner on 2026-11-18: the sales data has its
    own permissions, `sales.customer_sales_data.read` and `.write`, so
    price maintenance and price group assignment can be held apart (As
    built, "Customer sales data under its own permission").
28. The access sequence is fixed (customer, price group, general); a
    customer's own record beats its group's even when the group's is
    later.
29. A customer is checked as a price record's customer is (active, the
    customer role, not blocked for posting in the company); its company
    data is not required.
30. Changing a group changes no item; there is no repricing (it stays in
    the placeholder).

## Questions
- Plan questions 2 and 3 (accounting specialist, product owner): when
  control passes, and cost of goods sold without stock.
- **Discounts on an entered price** (product owner; a money rule):
  default 15 takes the customer's discount off a price the sales
  representative enters. Should an entered price be the final net value
  instead? Answered 2026-11-12: yes (T80c).
- **Billing at the order's prices** (product owner, T79a): once an item
  has discounts its net value is less than quantity × unit price ÷ price
  unit, so a billing document must take its share of the item's net
  value (net value × billed quantity ÷ ordered quantity), not the unit
  price times the billed quantity.
- **The emirate on a sales item** (product owner; scope): as on a customer
  invoice (ADR-0063, Questions), the UAE's one-code-for-every-emirate
  output codes are refused; selling under them needs a jurisdiction per
  item. Built in batch 85 (review:batch84): As built, the emirate on a
  sales item.

## As built

### T78a Quotation to a customer (migration 000290)
- `internal/sales` (`sales.go`, `items.go`, `pricing.go`, `quotations.go`,
  `quotation_api.go`), wired by `app.Sales`; `internal/layout` allows its
  imports of `config`, `ledger`, `partner` and `tenancy`; `sales` is in
  `outbox.Contexts` and among the tenant schemas `db/schema_test.go` holds
  to the design rules; the fixture's number ranges include `quotation`.
- Migration 000290: the schema with its outbox and inbox;
  `sales.quotation` (`quotation_number_once` per company;
  `quotation_validity`, valid until a day not before its date;
  `quotation_net_positive`; statuses `open`, `accepted`, `rejected`; the
  answer its one update, once, by `quotation_answered_once` and a column
  grant of `status`, `version` and `updated_by`; no delete) and
  `sales.quotation_item` (a positive quantity in a unit of the reference
  data, a positive price per a positive price unit, a positive net value;
  insert-only by `platform.forbid_mutation`); the permissions
  `sales.quotation.read` and `.write`. Schema tests in `db/sales_test.go`.
- `POST /v1/quotations` (201 with `Location` and `ETag`, idempotent by
  `Idempotency-Key`, human-only), `GET /v1/quotations` (the companies the
  caller may act in; filters `legal_entity_id`, `customer_id`, `status`,
  `document_number`; sortable by `quotation_date` and `document_number`;
  cursor paging), `GET /v1/quotations/{id}` (404 for another company's),
  `POST /v1/quotations/{id}:accept` and `:decline` (`If-Match`, idempotent,
  human-only; the two answer with the same representation).
- Refusals, each naming the request's own field where one caused it: an
  unknown customer 422 `request.reference_not_found` (`customer_id`); one
  that is not active, has no customer role or is blocked for posting in
  the company `sales.customer_not_usable`; a description or an item key
  of white space alone `request.validation_failed`
  (`items[i].description`, `items[i].item_key`; the columns check the
  trimmed text too); `valid_until` before the
  company's date `sales.invalid_validity`; a quantity that is not a plain
  decimal above zero `sales.invalid_quantity`
  (`items[i].quantity.value`); an unknown unit `sales.unknown_unit`
  (`items[i].quantity.unit`); a price in another currency
  `sales.currency_mismatch`; a value of zero or less
  `sales.amount_not_positive` (`items[i].unit_price.amount`); an account
  that cannot be posted `sales.account_not_postable`
  (`items[i].account_id`); a tax code that is no output code of the
  company with a rate on the quotation's date `sales.unknown_tax_code`
  (`items[i].tax_code`); one levying its lines' subdivision
  `sales.tax_jurisdiction_not_supported` (until migration 000420: As
  built, the emirate on a sales item); an unknown currency
  `sales.unknown_currency`; values out of range `sales.amount_too_large`
  (`items`); no fiscal year for the date `ledger.no_fiscal_period`; no
  number range `config.no_number_range`. Answering: 409
  `sales.invalid_status` for a quotation that is not open, 409
  `sales.quotation_expired` for accepting one past its validity.
  `sales.items_required` guards the port against a quotation without
  items, which the contract refuses first.
- The unit of measure is checked against `ref.unit_of_measure` before the
  insert, so the refusal names the item's field; the foreign key stays as
  the database's rule.
- `QuotationChanged` (`x-webhook`; created, accepted, rejected) and the
  audit records `sales.quotation.create`, `.accept` and `.decline`, in the
  change's transaction.
- Walkthrough `step_quotation` (step 62): Sally, the sales
  representative, makes a quotation to the customer of `step_customer`,
  reads it back with its net value, is refused an input tax code naming
  its field, and records that the customer accepted it; a second answer
  is refused and nothing is posted. The pilot's settings (step 2) add the
  `quotation` number range.
- **Decided by default:** the eight defaults above. Not built, by the
  plan: changing a quotation and its versions, the quotation as a
  document, the tax shown on it, alternative items, follow-up, CRM and CPQ
  connectors, approval below a margin.

### T78b Sales order confirmed (migration 000291)
- `internal/sales/orders.go`, `order_api.go`; `app.Sales` wires
  `partner.Customers` (the customer's company data) and
  `partner.Suppliers` (the tenant's payment terms, for customers as for
  suppliers) beside T78a's ports; the fixture's number ranges include
  `sales_order`.
- Migration 000291: `sales.sales_order` (`sales_order_number_once` per
  company; `sales_order_net_positive`; a payment term; statuses `draft`
  and `confirmed`; from a quotation only an accepted one of its company,
  customer and currency, `sales_order_quotation_accepted`, and one order
  per quotation, `sales_order_one_per_quotation`; confirming its one
  update, once, by `sales_order_confirmed_once` and a column grant of
  `status`, `version` and `updated_by`; no delete) and
  `sales.sales_order_item` (a quotation item's shape with
  `delivered_quantity` and `billed_quantity`, 0 when created and never
  above what was ordered and delivered, `sales_order_item_quantities`; no
  update or delete for the application until T78c and T79a are granted
  theirs); the permissions `sales.order.read`, `.write` and `.confirm`.
  Schema tests in `db/sales_test.go`.
- `POST /v1/sales-orders` (201 with `Location` and `ETag`, idempotent,
  human-only; `quotation_id` alone or `legal_entity_id`, `customer_id`,
  `currency` and `items`; `payment_term_code` with either),
  `GET /v1/sales-orders` (the companies the caller may act in; filters
  `legal_entity_id`, `customer_id`, `status`, `document_number`,
  `quotation_id`; sortable by `order_date` and `document_number`; cursor
  paging), `GET /v1/sales-orders/{id}` (404 for another company's),
  `POST /v1/sales-orders/{id}:confirm` (`If-Match`, idempotent,
  human-only). The order names its quotation by id and number and each
  item its ordered, delivered and billed quantities.
- From a quotation the order is created under the quotation's row lock:
  two requests wait for one another and the second is refused, 409
  `sales.quotation_ordered`; the unique index answers the same. The
  quotation's items are copied as they were offered, prices included:
  they are not priced or checked again (the offer stands; billing checks
  the account and the tax code when it posts). Items given directly go
  through T78a's checks and its one pricing function, on the order's
  date.
- Refusals: a quotation the caller cannot read 422
  `request.reference_not_found` (`quotation_id`); one not accepted 409
  `sales.quotation_not_accepted`; a mix of a quotation and the request's
  own company, customer, currency or items, or none of the two, 422
  `sales.quotation_or_items` naming the field given or missing; a
  customer without data in the company, not active, without the role or
  blocked for posting 422 `sales.customer_not_usable` naming
  `customer_id` or, for a quotation's customer, `quotation_id`; a payment
  term that is not configured 422 `sales.unknown_payment_term`; T78a's
  item refusals; confirming an order that is not a draft 409
  `sales.invalid_status`.
- `SalesOrderChanged` (`x-webhook`; created, confirmed; `quotation_id`
  null for an order created directly) and the audit records
  `sales.sales_order.create` and `.confirm`, in the change's transaction.
- `sales.Orders.Order` is the published read (an order with its items,
  company access left to the caller), for T81a.
- Walkthrough `step_sales_order` (step 63): Sally creates the order from
  the quotation of step 62, on Northwind's term NT30, with its items'
  ordered, delivered and billed quantities; a second order from the
  quotation is refused; she confirms it, once; nothing is posted. The
  pilot's settings (step 2) add the `sales_order` number range.
- **Decided by default:** the payment term is resolved and stored when
  the order is created (the customer's then, if none is given), so the
  order shows the term it will be billed with; a quotation's items are
  copied, not priced again; confirming checks nothing but the status (the
  credit check joins it with T77b); `delivered_quantity <= quantity` and
  `billed_quantity <= delivered_quantity` are database rules now, since
  T78c refuses a delivery above the open quantity and T79a bills
  delivered quantities only. Not built, by the plan: changing or
  cancelling an order, sales areas, partner functions, order types,
  schedule lines, incompletion checks, approval, the order confirmation
  as a document.

### T78c Delivery confirmed against the order (migration 000292)
- `internal/sales/deliveries.go`, `delivery_api.go`; nothing new is
  wired.
- Migration 000292: `sales.delivery` (numbered once within its order,
  `delivery_no_once`; only of a confirmed order,
  `delivery_order_confirmed`; insert-only) and `sales.delivery_item` (a
  quantity above zero of an item of the delivery's own order, an order
  item once per delivery; insert-only); the permission
  `sales.delivery.confirm`. Two triggers that run as the tables' owner,
  as procurement's `check_receipt` does, keep what the application may
  not change itself: each delivery item adds its quantity to the order
  item's `delivered_quantity`, which `sales_order_item_quantities`
  (000291) holds to what was ordered, and each delivery moves the
  order's `version` once and sets its `updated_by`. The order's change
  rule (`sales.check_sales_order_change`) admits a confirmed order's
  version moved from a trigger alone; for the application, confirming
  stays the order's one update. Schema tests in `db/sales_test.go`.
- `POST /v1/sales-orders/{id}/deliveries` (201, idempotent by
  `Idempotency-Key`, human-only; `delivery_date` and `items`, each the
  order item's number and a quantity in its unit) and
  `GET /v1/sales-orders/{id}/deliveries` (by `delivery_date`, cursor
  paging; `sales.order.read`). A delivery names its order by id and
  number and each item by the order item's number, key and description.
  It has no `Location`: there is no read of one delivery, the response
  is the delivery and the list gives it again.
- The order's row lock is taken by a statement of its own and the order
  with its items read by the next (`loadOrder`): at read committed, a
  statement that waited for the lock would still see the items as they
  were when it began, and a second delivery would be judged on what was
  open before the first (review round 1).
- The order's items show `delivered_quantity` (in the representation
  since T78b); what is open is `quantity` less it. The order's `version`
  and `ETag` move with each delivery.
- Refusals: an order that is not confirmed 409
  `sales.order_not_confirmed`; a date after the company's today 422
  `sales.delivery_date_in_future` (`delivery_date`, naming the company's
  date and zone); an item the order does not have
  `sales.unknown_order_item` (`items[i].item_no`); an order item named
  twice `sales.item_repeated`; a quantity that is not a plain decimal
  above zero `sales.invalid_quantity` (`items[i].quantity.value`);
  another unit than the order item's `sales.unit_mismatch`
  (`items[i].quantity.unit`); more than is open
  `sales.exceeds_open_quantity` (`items[i].quantity.value`, the message
  naming the item, what is open, ordered and delivered). An order of
  another company is not found (404). `sales.items_required` guards the
  port.
- `SalesOrderDelivered` (`x-webhook`; subject the order's id): the
  delivery's id, number and date, the items delivered with what is
  delivered of each order item after it, the customer by id and number,
  the order's version after it. The audit record
  `sales.delivery.confirm` is on the delivery (`sales.delivery`), in the
  change's transaction.
- `sales.Orders.Order` gives each item's deliveries (`ItemDelivery`: date
  and quantity, by date and then in the order they were confirmed), for
  T81c; the API's own reads of an order do not read them.
- Walkthrough `step_sales_order` (step 63) extended: Sally confirms 100
  of the 120 brackets as delivered and the order shows 100 delivered at a
  new version; 21 more and a date after today are refused naming their
  fields; a second delivery brings the last 20 and the installation's
  2.5 hours; the order reads as fully delivered and lists its two
  deliveries; a further delivery is refused; nothing is posted.
- **Decided by default:** a delivery has no document number and no
  number range (the plan names none): it is numbered within its order;
  it is read with the order's permission (`sales.order.read`), the plan
  adding `sales.delivery.confirm` alone; the delivery date is required
  and may be any day up to the company's today, also one before the
  order's date (nothing says an order is entered before its delivery);
  an order item is named once per delivery; the quantity's unit is the
  order item's and is checked, as a goods receipt's is; there is no
  over-delivery tolerance; the order's version moves with a delivery and
  no `SalesOrderChanged` is published for it (its status did not
  change; `SalesOrderDelivered` carries the version); the delivered
  quantity and the version are moved by the database's triggers rather
  than by an update granted to the application, so the quantity cannot
  differ from the sum of the deliveries. Not built, by the plan: the
  outbound delivery document, picking, packing and goods issue with
  stock and cost of goods sold, availability check, delivery blocks,
  tolerances, reversing a confirmation, proof of delivery, delivery
  notes.

### T79a Billing document created (migration 000293)
- `internal/sales/billing.go`, `billing_api.go`; nothing new is wired;
  the fixture's number ranges include `billing_document`.
- Migration 000293: `sales.billing_document` (`billing_document_number_once`
  per company; `billing_document_net_positive`; the status `created`; of
  a confirmed order of its company, customer and currency,
  `billing_document_order_confirmed`; no update or delete for the
  application until T79b is granted what posting sets) and
  `sales.billing_document_item` (a quantity and an amount above zero of
  an item of the document's own order, once per document; insert-only);
  the permissions `sales.billing.read`, `.write` and `.post`, the last
  used from T79b. As for deliveries (000292), two triggers running as
  the tables' owner add each item's quantity to the order item's
  `billed_quantity`, which `sales_order_item_quantities` (000291) holds
  to what is delivered, and move the order's `version` once per
  document; the item's trigger also holds the amounts billed of an order
  item to its net value, and to exactly that once it is billed in full
  (`billing_document_item_amounts`). Schema tests in `db/sales_test.go`.
- `POST /v1/billing-documents` (`sales_order_id`, optional
  `billing_date`; 201 with `Location` and `ETag`, idempotent by
  `Idempotency-Key`, human-only), `GET /v1/billing-documents` (the
  companies the caller may act in; filters `legal_entity_id`,
  `customer_id`, `sales_order_id`, `status`, `document_number`; sortable
  by `billing_date` and `document_number`; cursor paging),
  `GET /v1/billing-documents/{id}` (404 for another company's). The
  document names its company by code and name, its customer by number
  and name, its order by id and number with the order's payment term,
  and each item the order item it bills, with the quantity billed, the
  order's unit price, the amount, the account's number and name and the
  tax code.
- The amounts are calculated in exact rationals from the order item's
  net value (`billable`), so the function that prices an item
  (`pricing.go`) is not involved and a discount it gives from T80b is in
  the net value billed.
- The order's items show `billed_quantity` (in the representation since
  T78b); the order's `version` and `ETag` move with each billing
  document.
- Refusals: an order the caller cannot read 422
  `request.reference_not_found` (`sales_order_id`); nothing delivered
  that is not billed (a draft order included) 422
  `sales.nothing_to_bill` (`sales_order_id`); an item whose account can
  no longer be posted or whose tax code has no rate as an output code on
  the billing date 422 `sales.order_item_not_billable`
  (`sales_order_id`, the message naming the item, the date and which of
  the two); no fiscal year for the billing date
  `ledger.no_fiscal_period`; no number range `config.no_number_range`.
- `BillingDocumentChanged` (`x-webhook`; created) and the audit record
  `sales.billing_document.create`, in the change's transaction.
- Walkthrough `step_billing` (step 64): Ruth creates the billing
  document for the delivered order of step 63; its items and net value
  are the order's; the order shows everything billed at a new version; a
  second document is refused; nothing is posted. The pilot's settings
  (step 2) add the `billing_document` number range.
- **Decided by default:** the billing date is optional and defaults to
  the company's date today; no rule ties it to the deliveries' dates
  (posting checks the period, T79b); a quantity whose amount in a
  document would round to zero is left for a later document, so every
  item and every document has an amount above zero and posts one for one
  as a customer invoice item (T79b); for an item worth less than half a
  minor unit per quantity delivered this can leave a last quantity
  unbilled, at an amount of zero, the item's whole net value being
  billed by then; a draft order is refused as having nothing to bill,
  not by a status check of its own; the order's lapsed items are refused
  at creation (§9); a billing document copies nothing from the order's
  items but the quantity and the amount, since an order is not changed;
  the order's payment term is shown on the document, read from the
  order. Not built, by the plan: posting (T79b), cancelling a billing
  document, collective billing and invoice splits, billing plans and
  down payment requests, pro forma invoices, billing without delivery,
  intercompany billing, the billing due list, the invoice as a document
  or an e-invoice.

### T79b Billing posted through receivables (migration 000296)
- `internal/sales/billing_post.go` (`PostBilling`, `asBilling`),
  `billing_api.go` (`PostBillingDocument`); `app.Sales` wires
  `Invoices` to `app.Receivables` (receivables' `CreateInvoice` and
  `PostInvoice`, in process) and `Entries` to `ledger.OpenItems` (an
  entry's number); `internal/layout` allows sales to import
  `receivables`, which does not import sales.
- In `internal/receivables`, only the invoice's input and its source:
  `Input.Source` (`Source{ID, Number}`, nil for an invoice a person
  enters), written with the invoice in `CreateInvoice`
  (`invoices.go`); `Invoice.SourceDocumentID` and
  `SourceDocumentNumber`, read by `invoiceSelect` (`receivables.go`);
  `source_document_id` and `source_document_number` on the
  `CustomerInvoice` representation (`api.go`), absent for an invoice a
  person entered. `createCustomerInvoice`'s request takes no source,
  and the invoice's events are unchanged. Its tests are unchanged;
  `source_test.go` is new.
- Migration 000296: on `receivables.customer_invoice`
  `source_document_id` and `source_document_number`, both or neither
  (`customer_invoice_source`), a document invoiced once
  (`customer_invoice_source_once`); on `sales.billing_document` the
  status `posted` with `posting_date`, `customer_invoice_id`,
  `customer_invoice_number`, `journal_entry_year` and
  `journal_entry_id`, all of them when posted and none before
  (`billing_document_posted`), a customer invoice one document's
  (`billing_document_invoice_once`), the trigger
  `billing_document_posted_once` (only a created document changes, and
  only by being posted) and the update grant on the columns posting
  sets. No new table. Schema tests in `db/sales_test.go`
  (`TestBillingPostingRules`) and `db/receivables_test.go`
  (`TestCustomerInvoiceSource`).
- `POST /v1/billing-documents/{id}:post` (`sales.billing.post`,
  `If-Match`, idempotent by `Idempotency-Key`, human-only; optional
  `posting_date`): 200 with the document `posted` at version 2, naming
  `posting_date`, `customer_invoice_id`, `customer_invoice_number`,
  `journal_entry_id`, `journal_entry_year` and `journal_entry_number`.
  The entry is receivables' (`DR`, `source_context` `receivables`, the
  invoice as its source document): Dr the customer's reconciliation
  account with the gross, Cr each item's account with its amount and
  tax code, Cr output tax per code. The open item keeps the order's
  payment term, counted from the billing date.
- The document's lock is taken by a statement of its own and the
  document read by the next (`billing`), as the order's is. Of two
  posts of one document the second waits and then meets version 2: 412
  `request.version_mismatch`, or 409 `sales.invalid_status` at the new
  version. A replay with the same `Idempotency-Key` answers the posted
  document.
- **The refusals a post can still meet**, T79a having checked the
  account and the tax code when the document was created (§9): the
  customer not active, no longer a customer or blocked for posting
  since (422 `receivables.customer_not_usable`, `customer_id`; without
  a field when its data in the company is gone, which receivables
  finds only as it posts); an item's account
  that can no longer be posted (422 `receivables.account_not_postable`,
  `items[i].account_id`) or that asks for a center the item does not
  carry (the ledger's assignment refusals, `items[i].account_id`); a
  tax code that is no longer an output tax code of the company with a
  rate on the billing date (422 `receivables.unknown_tax_code`,
  `items[i].tax_code`); a posting date in a period that is not open
  (409 `ledger.period_not_open`); the customer's reconciliation account
  or an output tax account blocked (422 `ledger.account_not_postable`,
  `customer_id` or `items`); no `customer_invoice` or `journal_dr`
  number range (422 `config.no_number_range`). Receivables checks the
  customer, the accounts and the tax codes when the invoice is entered,
  before the ledger sees an entry, so a lapsed account or code is
  answered by receivables' refusal naming the item, not by a ledger
  error about a line. The invoice's fields are the document's, its
  items one for one, so its field errors stand; `asBilling` leads the
  detail with the document's number, turns an item's center into its
  account and the ledger's lines into what they are to the document
  (line 0 the customer, lines 1 to n the items with the field refused
  of them, the rest the output tax), and copies the problem rather than change it. Each refusal
  rolls the invoice entered back with everything else: the document
  stays `created` at version 1.
- `BillingDocumentPosted` (`x-webhook`): the document's net value, the
  invoice's tax and gross, the customer by id and number, the order,
  the invoice and its entry by id and number, the billing and posting
  dates. The audit record `sales.billing_document.post`. Receivables'
  own `CustomerInvoiceChanged` and `CustomerInvoicePosted` and its two
  audit records are written in the same transaction.
- `sales.Orders.Order` gives each item's posted billings
  (`ItemBilling`: the billing document by id and number, its posting
  date, the amount billed of the item, the customer invoice and its
  entry; by posting date, then document number), for T81d; a document
  not yet posted is not among them, and the API's own reads of an order
  do not read them. Posting does not move the order's version: nothing
  the order's representation shows changes.
- Walkthrough `step_billing` (step 64) extended: Ruth posts the
  document; the customer invoice names it, dated the billing date on
  NT30, net 1,737.53, tax 86.88, gross 1,824.41; the entry moves 1200,
  4000 and 2300 by exactly those amounts; Northwind's open item shows
  1,824.41; a second post (412, then 409) and the ledger's `:reverse`
  are refused; Tom imports RBC's next statement with Northwind's
  1,824.41, matches it as incoming and posts it, and Ruth applies it to
  the invoice. The step compares Northwind's open items and the
  unapplied receipts at its end with what it found at its start, and
  reads the statement's sequence and opening balance from RBC's latest
  statement, so it holds whatever earlier steps left open or imported.
- **Decided by default:** (1) the posting date is the request's, else
  the company's date today in its time zone, as for a customer invoice
  a person posts (ADR-0063 §5): the billing date is the invoice and tax
  date, not the posting date, so a document billed in a period closed
  since still posts; (2) `:post` takes `If-Match`, as confirming an
  order does; (3) a refusal keeps the refusing context's code, which
  the operation lists, rather than a sales code of its own, and sales
  does not check before receivables what receivables checks; (4)
  posting emits `BillingDocumentPosted` alone, not also
  `BillingDocumentChanged`, as a customer invoice's posting does; (5)
  the tax and the gross stay the customer invoice's: the billing
  document shows its net value and names the invoice, and the event
  carries all three; (6) the invoice's source is an id and a number
  without a type: billing documents are its only source today; it is
  set in process only, and is unique, so the database too refuses a
  second invoice of one document; (7) an invoice item's description is
  the order item's, and it carries no cost center or profit center
  (plan, "Later"): the account's default applies, and an account that
  needs one without a default cannot be billed; (8) `sales.billing.post`
  alone posts: the clerk needs none of receivables' permissions, the
  invoice being entered in process; (9) the order's version does not
  move. Not built, by the plan: revenue account determination, reversal
  or cancellation of a posted billing document, credit and debit memos
  from billing, posting to a profit center or segment, cost of goods
  sold, rebate accruals, a tax date other than the billing date.

### T80a Prices and their determination (migration 000294)
- `internal/sales/prices.go`, `price_api.go`; `pricing.go`'s `price`
  now takes the transaction and the document's customer
  (`document.customer`, set where a document is made in `quotations.go`
  and `orders.go`), and returns where the price came from. `items.go`
  stores and reads `price_source`; `ItemInput.UnitPrice` is optional.
  `quotations.go`'s `parties` is split into `company` and `customer`,
  which a price record's checks reuse. No new port and no new wiring.
- Migration 000294: `sales.price` (`price_item_key_check`,
  `price_positive`, `price_unit_positive`, `price_validity`; a unit and
  a currency of the reference data; insert-only by
  `platform.forbid_mutation`; `price_by_item_key`, `price_by_customer`);
  `price_source` on `sales.quotation_item` and `sales.sales_order_item`
  (`manual` by default, so the rows there and the previous version's
  writes are entered prices; `quotation_item_price_source_check`,
  `sales_order_item_price_source_check`); the permissions
  `sales.price.read` and `.write`. Schema tests in
  `db/sales_price_test.go`.
- `POST /v1/sales-prices` (201 with `Location` and `ETag`, idempotent,
  human-only), `GET /v1/sales-prices` (the companies the caller may act
  in; filters `legal_entity_id`, `item_key`, `customer_id`, `valid_on`;
  sortable by `item_key` and `valid_from`; cursor paging),
  `GET /v1/sales-prices/{id}` (404 for another company's). A record's
  `version` is 1: it is written once. It names its company by code and
  name and its customer by number and name.
- `unit_price` of `SalesItemCreate` is optional (a request that was
  valid stays valid); `SalesItem` and `SalesOrderItem` gain
  `price_source`.
- Refusals of a price record, each naming the request's own field: an
  item key of white space `request.validation_failed` (`item_key`); an
  unknown customer `request.reference_not_found`, one that cannot be
  sold to `sales.customer_not_usable` (`customer_id`); an unknown unit
  `sales.unknown_unit` (`unit`); an unknown currency
  `sales.unknown_currency` (`unit_price.currency`); an amount that is
  not the currency's `request.invalid_amount`, one of zero or less
  `sales.amount_not_positive` (`unit_price.amount`); `valid_to` before
  `valid_from` `sales.invalid_validity` (`valid_to`). Of an item: no
  price and no valid record, or no key, 422 `sales.no_price`
  (`items[i].unit_price`); a determined price whose value rounds to
  zero `sales.amount_not_positive` naming `items[i].quantity.value`,
  since the price was not the request's.
- `SalesPriceChanged` (`x-webhook`; the customer by id and number, both
  null for a general price) and the audit record `sales.price.create`,
  in the record's transaction.
- T78a's and T78b's tests pass as they were, but for what the contract's
  change forces: three literals in `quotations_test.go`,
  `orders_test.go` and `failures_test.go` give the now optional price as
  an optional value, and the tests' permission list names the two new
  permissions. Walkthrough steps 62 and 63 are unchanged.
- Walkthrough `step_price_list` (step 65): Paula, the pricing analyst,
  records the general price of BRACKET-M8 and Northwind's own per 100;
  Sally's quotation item without a price takes Northwind's (250 at
  1174.99 per 100: 2937.48, rounded half away from zero) beside an item
  at a price she enters; the same item for Contoso, a second customer,
  takes the general price; a key without a record and an item without a
  key are refused naming the price; a later general price changes no
  item priced before.
- **Decided by default:** defaults 9-13 above. Not built, by the plan:
  scales, prices per customer group, price list type or sales
  organization, surcharges and freight, minimum prices and approval,
  currency conversion of a price, repricing a document, mass changes
  and uploads, prices taken over from SAP.

### T80b Condition types and the pricing procedure (migration 000295)
- `internal/config/pricing.go`: the section `pricing` (`Pricing`,
  `ConditionType`, `ProcedureStep`), its validation (`validate.go` calls
  it), `PricingTransitions` (a type is never removed and keeps its kind;
  `internal/configuration` calls it beside the other transitions) and
  its tiers and list key in `diff.go`.
- `internal/sales/pricing.go`: `price` applies the procedure
  (`conditioned`), and one query shape (`validRecord`) picks the record
  that applies for prices and discounts alike; `document` carries the
  procedure, read from the active configuration where a document is
  made. `prices.go` records a discount or a price by the condition
  type's kind; `items.go` stores and reads `conditions`.
- Migration 000295: `condition_type` and `percent` on `sales.price`
  (`price_condition_type_check`, `price_percent_range`), a price's
  columns nullable, `price_or_percent`, `price_by_condition`;
  `conditions` on `sales.quotation_item` and `sales.sales_order_item`
  (`quotation_item_conditions_array`,
  `sales_order_item_conditions_array`, empty by default). Schema tests
  in `db/sales_condition_test.go`.
- No new endpoint. `SalesPriceCreate` gains `condition_type` and
  `percent`, and `unit` and `unit_price` are required of a price only;
  `SalesPrice` gains `kind`, `condition_type` and `percent`, and a
  discount has no `unit`, `unit_price` or `price_unit`;
  `GET /v1/sales-prices` filters by `condition_type`; `SalesItem` and
  `SalesOrderItem` gain `conditions[]` (`SalesCondition`: type, name,
  kind, the rate as `unit_price` per `price_unit` or `percent`, and
  `amount`). `SalesPriceChanged` gains `kind`, `condition_type` and
  `percent`; a discount's `unit`, `unit_price` and `price_unit` are
  null.
- Refusals of a record: a condition type the configuration does not
  have 422 `sales.unknown_condition_type` (`condition_type`); a field of
  the other kind given, or one of its own missing,
  `sales.price_or_percent` naming it; a percent that is not a plain
  decimal above 0 and below 100 of at most six decimals
  `sales.invalid_percent` (`percent`). Of an item: discounts that leave
  no value `sales.amount_not_positive`.
- Walkthrough `step_price_list` (step 65) extended: Ada's pricing
  procedure, PR00 and K007, is approved as a tier 2 change and
  activated; Paula records Northwind's discount of five percent on
  BRACKET-M8, and a record of an unknown type is refused; Sally's new
  quotation item shows the price, 2937.48, the discount, 146.87 (five
  percent of it, 146.874, rounded half away from zero), and the net
  value, 2790.61.
- **Decided by default:** defaults 14-20 above. Not built, by the plan:
  several procedures chosen by customer and document type, access
  sequences, fixed-amount and quantity-based conditions, header
  conditions, condition exclusion, statistical conditions, tax as a
  condition, rebates, pricing configuration generated from SAP's
  condition tables.

### T80c An entered price is the final net price (no migration)
- **Decision (product owner, 2026-11-12, row 2):** a price entered with
  a quotation or order item is the item's final net price. The pricing
  procedure takes no discount off it; a price determined from the price
  records has its discounts as before. This overrules default 15.
- `internal/sales/pricing.go`: `conditioned` stops after the price for
  an item whose source is `manual`, as it does for an item without a
  key. With a procedure the item's `conditions` are its price alone,
  whose amount is the net value; without one they are empty, as before.
- `price_source` keeps its two values: `manual` is the entered price,
  `price_list` the determined one. No new value, no schema change.
- Items priced before the change keep the conditions and net value they
  were stored with: an item is priced once, when it is created (§10),
  and an order from a quotation copies the quotation's items.
- Billing is unchanged: a billing document shares out the order item's
  net value (§9), which for an entered price is now quantity × unit
  price ÷ price unit, and shows the order item's conditions
  (`TestBillingAnEnteredPrice`, beside
  `TestBillingSharesOutTheDiscountedNet` for a determined price).
- Contract: descriptions only (`createQuotation`, `createSalesPrice`,
  `SalesItemCreate.unit_price`, `SalesItem.conditions`).
- Walkthrough `step_price_list` (step 65) extended: after Northwind's
  discount is recorded, Sally quotes the bracket at a price she enters,
  11.00; the item reads `manual`, lists the price alone and keeps
  2750.00, beside the item priced from the price list with its discount.

### T80d A price unit without a unit price is refused (no migration)
- **Decision (product owner, 2026-11-12, row 3):** `price_unit` sent
  without `unit_price` is refused with a field error; it was silently
  ignored (default 12), so an item could be priced per another quantity
  than its request said.
- `internal/sales/pricing.go`: `unitPrice` refuses the item, 422
  `request.validation_failed` naming `items[i].price_unit`, before it
  looks for a price record, whatever the price unit sent, 1 included.
  `itemInputs` passes a price unit the request did not give as 0, and an
  entered price without one is per 1, as before.
- It applies wherever the pair is accepted: `SalesItemCreate`, the item
  of `POST /v1/quotations` and of `POST /v1/sales-orders` with `items`.
  No operation changes an item afterwards, and an order from a
  quotation sends no items.
- Contract: `SalesItemCreate.price_unit` loses its `default: 1`. With
  it the generated decoder set the field on every request, so one sent
  could not be told from one absent; the description says 1 when absent.
  A request that sends no `price_unit` is read as before.
- **Decided by default:** the code is `request.validation_failed`, as
  procurement refuses a requisition item without the `unit_price` it
  must send, not a new `sales.*` code: the request's shape is wrong, not
  a rule of the sales context broken. Procurement's endpoints with the
  pair were left alone and need no change: a purchase order, contract,
  catalog, requisition and supplier quotation item require `unit_price`, and a
  requisition item from the catalog refuses a `price_unit` sent (422
  `procurement.catalog_item_override`).
- Walkthrough `step_price_list` (step 65) extended: Sally's item with a
  price unit of 100 and no price is refused naming
  `items[0].price_unit`.

### T77b Order credit block (migration 000300)

The credit check joins the confirmation, as T78b left it to
(`docs/design/plan-breadth-week2.md`, T77b; ADR-0066, As built T77b,
which records what the check compares, the exposure and the lock).

- `internal/sales/credit.go`: the ports `Credit` (the check, answered by
  the credit context through the composition root, since credit is a
  leaf) and `Rates` (`ledger.Rates`); the valuation of an order (net plus
  output tax on the order's date, its pricing date from T77g, ADR-0066
  As built T77g, in the company's currency);
  `Endpoints.OpenOrders`, the context's published read of a customer's
  confirmed orders not yet billed, for the credit exposure;
  `ReleaseCreditBlock`. `orders.go` checks at confirmation,
  `deliveries.go` refuses a blocked order, `order_api.go` shows the
  block, filters by it and releases it.
- Migration 000300: on `sales.sales_order`, `credit_block` (`none`,
  `blocked`, `released`; `sales_order_credit_block_check`),
  `credit_released_by`, `credit_released_by_name` (the releaser's name
  as it was then, as a close's sign-off keeps its signer's, with no
  rule of its own beside identity's for a display name: review round 2)
  and
  `credit_released_at`, set exactly when it is released
  (`sales_order_credit_release`); a draft has no block
  (`sales_order_credit_block_confirmed`). The order's change rule
  (`sales_order_confirmed_once`) admits a draft confirmed with or without
  a block, never already released, and a blocked order released, once;
  the application is granted the four columns. The delivery's trigger
  refuses a blocked order (`delivery_order_confirmed`). The permission
  `sales.order.credit_release`. Schema tests in `db/sales_test.go`.
- `POST /v1/sales-orders/{id}:confirm` answers the order with its
  `credit_block`: `none`, or `blocked` for an order over the customer's
  limit. It is confirmed either way (200). It refuses an order whose
  value cannot be calculated: 422 `sales.unknown_tax_code` (a tax code no
  longer an output code on the order's date), 422
  `ledger.no_exchange_rate` (another currency without a rate on the
  order's date; the refusal is worded here, naming the order, since the
  ledger's names a document field the confirmation does not have), 422 `sales.amount_too_large`.
- `POST /v1/sales-orders/{id}/deliveries` refuses a blocked order, 409
  `sales.order_credit_blocked` (the plan's status; a state the order is
  in, as 409 `sales.order_not_confirmed` is). Billing bills what is
  delivered, so a blocked order has nothing to bill (422
  `sales.nothing_to_bill`).
- `POST /v1/sales-orders/{id}:releaseCreditBlock`
  (`sales.order.credit_release`, `If-Match`, idempotent, human-only):
  `blocked` to `released`, once, under the order's row lock, with who
  released it and when; 409 `sales.order_not_credit_blocked` for an order
  without a block or already released. Nothing is checked again.
- `GET /v1/sales-orders?credit_block=` filters by the block; the order
  shows `credit_block`, `credit_released_by`, `credit_released_by_name`
  and `credit_released_at`. The releaser's name is read from the
  identity context through the port `People` (`app.LedgerPeople`);
  events carry the id alone, as a sign-off's do.
- Events and audit: `SalesOrderChanged` carries `credit_block`;
  `SalesOrderCreditBlocked` (`x-webhook`; the order's gross value, the
  amount checked, the limit and the exposure it was checked against) is
  published with it when the order is blocked; the confirmation's audit
  record holds the amount checked and, for a customer with a limit, the
  limit and the exposure. `SalesOrderCreditReleased` (`x-webhook`; who
  and when) and the audit record `sales.sales_order.release_credit_block`
  for the release. Events name the customer by id and number.
- Walkthrough `step_credit_block` (step 68): with Northwind's limit of
  step 59, Sally confirms an order within what is available, without a
  block, and a larger one, blocked; its delivery is refused; Sally may
  not release it; Ruth, who holds the credit manager's role, releases
  it, once, and the delivery is confirmed; the exposure shows the open
  orders beside the open items throughout.
- **Decided by default:** the action is `:releaseCreditBlock`, the
  contract's form of an action's name (`:signOff`, `:acceptProposal`;
  `api/spec_test.go`), where the plan wrote `:release-credit-block`; the
  refusal of a delivery is 409, the plan's
  status and the status of the order's other state refusals; `none` is
  stored for an unblocked order and a draft rather than a null; the
  release takes the caller's version (`If-Match`) as the confirmation
  does; `SalesOrderChanged` gains `credit_block` rather than the
  confirmation publishing a second kind of change event for an unblocked
  order. Not built, by the plan's "Later": see ADR-0066, As built T77b.

### T85a Returns order created and confirmed (migration 000306)

`docs/design/plan-breadth-week3.md`, T85a and its default 1: a returns
order is for a posted billing document's items, up to the billed
quantity; no stock, no posting.

- `internal/sales/returns.go` (`MakeReturns`, `ConfirmReturns`,
  `GetReturns`, `returnsOrder`), `returns_api.go`; nothing new is wired;
  the fixture's number ranges include `returns_order`.
  `quantities.go` holds the one check of the quantities a request takes
  of a document's items (`taking`: an item named once, a plain quantity
  above zero in the item's unit, at most what is open), which the
  delivery confirmation now uses too, and `sales.go` the one read of a
  document by id under its row lock for a caller's companies
  (`stored`), which billing documents use too.
- Migration 000306: `sales.returns_order` (`returns_order_number_once`
  per company; a reason of the four, `returns_order_reason_check`, and
  an optional text; statuses `draft` and `confirmed`; of a posted
  billing document of its company and customer with that document's
  sales order, `returns_order_document_posted` and
  `returns_order_billing_document_fkey`; confirming its one update,
  once, by `returns_order_confirmed_once` and a column grant of
  `status`, `version` and `updated_by`; no delete) and
  `sales.returns_order_item` (a quantity above zero of an item of the
  returns order's own billing document, a billing item once per returns
  order; no update or delete for the application);
  `returned_quantity` on `sales.sales_order_item`, at most what is
  billed (`sales_order_item_returned`); the permissions
  `sales.return.read`, `.write` and `.confirm`. As for deliveries
  (000292), two triggers running as the tables' owner add each item's
  quantity to the order item's `returned_quantity`, hold the returns
  orders of a billing document to what each of its items billed
  (`returns_order_item_quantities`) and move the sales order's
  `version` once per returns order. Schema tests in
  `db/sales_returns_test.go`.
- `POST /v1/returns-orders` (`billing_document_id`, `reason`, optional
  `reason_text`, `items` each a `billing_item_no` and a quantity; 201
  with `Location` and `ETag`, idempotent by `Idempotency-Key`,
  human-only), `GET /v1/returns-orders` (the companies the caller may
  act in; filters `legal_entity_id`, `customer_id`,
  `billing_document_id`, `sales_order_id`, `status`, `document_number`;
  sortable by `returns_date` and `document_number`; cursor paging),
  `GET /v1/returns-orders/{id}` (404 for another company's),
  `POST /v1/returns-orders/{id}:confirm` (`If-Match`, idempotent,
  human-only). The returns order names its company by code and name,
  its customer by number and name, its billing document and its sales
  order by id and number, and each item the billing item and the order
  item by number with the item key, the description, the quantity
  billed and the quantity returned. It carries no amounts.
- The billing document is read first, then its sales order's row is
  locked by a statement of its own and what the document's returns
  orders took is read by the next (as `loadOrder` reads an order's
  items after the lock): the second of two requests is judged on what
  the first took. Billing takes the same lock to count quantities, so
  returns orders and billing documents of one order wait for one
  another.
- The sales order's items show `returned_quantity` (required in the
  `SalesOrderItem` representation, 0 for an item nothing is returned
  of); the order's `version` and `ETag` move with each returns order
  created. Its delivered and billed quantities do not change.
- Refusals: a billing document the caller cannot read 422
  `request.reference_not_found` (`billing_document_id`); one that is
  not posted 409 `sales.billing_document_not_posted`; a reason that is
  not one of the four 422 `sales.unknown_return_reason` (`reason`); a
  reason text of white space `request.validation_failed`
  (`reason_text`); an item the billing document does not have
  `sales.unknown_billing_item` (`items[i].billing_item_no`); a billing
  item named twice `sales.item_repeated`; a quantity that is not a
  plain decimal above zero `sales.invalid_quantity`
  (`items[i].quantity.value`); another unit than the billed item's
  `sales.unit_mismatch` (`items[i].quantity.unit`); more than can still
  be returned `sales.exceeds_returnable_quantity`
  (`items[i].quantity.value`, the message naming the item, what was
  billed and what the document's returns orders took); no fiscal year
  for the date `ledger.no_fiscal_period`; no number range
  `config.no_number_range`. Confirming one that is not a draft 409
  `sales.invalid_status`. `sales.items_required` guards the port.
- `ReturnsOrderChanged` (created, confirmed; the reason, the customer
  by id and number, the billing document and the sales order by id and
  number; not `x-webhook`: product owner 2026-11-12, no webhook event
  until a consumer asks) and the audit records
  `sales.returns_order.create` and `.confirm`, the first with the
  quantities returned, in the change's transaction.
- **Credit exposure and revenue contract.** A returns order, confirmed
  or not, counts nowhere in the customer's credit exposure: the
  exposure is the customer's open items and its confirmed sales orders
  not yet billed (`Endpoints.OpenOrders`, which reads `sales_order`
  alone), and a return changes neither until its credit memo posts in
  receivables (T85d). It gets no revenue contract and changes none: the
  `revenue-contracts` consumer reads `SalesOrderChanged` alone, and a
  returns order publishes `ReturnsOrderChanged`; the sales order's
  version moves by the database's trigger without a
  `SalesOrderChanged`, as with a delivery. The return in the revenue
  contract (right of return, refund liability) is the plan's "Later".
  `TestReturnsOrderLeavesCreditAndRevenueAlone` (sales) and the
  consumer's `TestConsumerSkipsAndRefuses` case for the event (revenue)
  hold both.
- Walkthrough `step_returns` (step 74): Sally creates a returns order
  for 20 of the 120 brackets of step 64's billing document, as
  defective; the item shows 120 billed and 20 returned and the sales
  order 20 returned at a new version; 101 more and an unknown reason
  are refused naming their fields; she confirms it, once; Northwind's
  open items and credit exposure are as they were. The pilot's settings
  (step 2) add the `returns_order` number range; since batch 83 Canada
  2026.11 brings it, and the `credit_memo_request` range (ADR-0048 As
  built, the pilot's ranges).
- **Decided by default:** (1) every returns order of a billing
  document takes its quantity when it is created, a draft included,
  since a returns order is not changed or cancelled in the first
  version: "what the document's other returns orders took" (plan) is
  all of them; (2) `returned_quantity` on the sales order's item is
  that same sum over the order's billing documents, kept by the
  database's trigger on a column, as the delivered and billed
  quantities are, and the order's version moves with it; (3) a
  returns order is dated the company's date today, as a quotation and
  an order are; a person cannot set another date; (4) the reason's free
  text is optional with every reason, `other` included, at most 500
  characters; a reason outside the enumeration is refused, the
  enumeration being open for values added later; (5) the request names
  a billing document's item by `billing_item_no` and gives the
  quantity in the billed item's unit, which is checked, as a
  delivery's is; (6) confirming takes the caller's version
  (`If-Match`) and checks nothing but the status; no rule sets the
  person who confirms apart from the one who created it (product owner
  2026-11-12); (7) a returns order carries no amounts and no currency:
  what is credited is the credit memo request's, at the billed amount
  in full (product owner 2026-11-12), so nothing stored here says
  otherwise; (8) every write is human-only (§7); (9) a returns order
  counts neither in the credit exposure nor in a revenue contract
  (above). Not built, by the plan's "Later": a return before billing or
  without a billing document, the return delivery, goods receipt,
  inspection and stock posting, replacement deliveries, changing or
  cancelling a returns order, approval of a return, return reasons from
  configuration, the return in the revenue contract.

### T85b Returned quantities confirmed as received (migration 000307)

`docs/design/plan-breadth-week3.md`, T85b, its default 1 and its
boundary "A return moves no stock": a confirmation in the sales context
that returned quantities arrived, as T78c's is for a delivery.

- `internal/sales/receipts.go` (`ConfirmReceipt`), `receipt_api.go`;
  nothing new is wired. `returns.go` reads each item's
  `received_quantity` and `open_quantity`; the delivery's check of its
  date against the company's today is shared (`afterToday`).
- Migration 000307: `received_quantity` on `sales.returns_order_item`,
  0 by default and at most what is returned
  (`returns_order_item_received`); `sales.return_receipt` (numbered
  once within its returns order, `return_receipt_no_once`; only of a
  confirmed returns order, `return_receipt_order_confirmed`;
  insert-only) and `sales.return_receipt_item` (a quantity above zero
  of an item of the receipt's own returns order, a returns order item
  once per receipt; insert-only); the permission
  `sales.return.receive`. As for deliveries (000292), two triggers
  running as the tables' owner add each item's quantity to the returns
  order item's `received_quantity` and move the returns order's
  `version` once per receipt and set its `updated_by`; the returns
  order's change rule (`sales.check_returns_order_change`) admits a
  confirmed returns order changed from within a trigger alone, which
  the receipt's trigger is the only one to do, moving the version; for
  the application confirming stays its one update. Schema tests in
  `db/sales_returns_test.go` (`TestReturnReceiptRules`).
- `POST /v1/returns-orders/{id}/receipts` (201, idempotent by
  `Idempotency-Key`, human-only; `receipt_date` and `items`, each the
  returns order item's number and a quantity in its unit) and
  `GET /v1/returns-orders/{id}/receipts` (by `receipt_date`, cursor
  paging; `sales.return.read`). A receipt names its returns order by id
  and number and each item by the returns order item's number, the
  billing item's number, the item key and the description. It has no
  `Location`: there is no read of one receipt, the response is the
  receipt and the list gives it again, as for a delivery.
- The returns order's items show `received_quantity` and
  `open_quantity`, what is returned less what is received (both
  required in the `ReturnsOrderItem` representation); a returns order
  whose items all have an open quantity of 0 is fully received. Its
  `version` and `ETag` move with each receipt. The sales order is not
  touched: its delivered, billed and returned quantities and its
  version stay.
- Refusals: a returns order that is not confirmed 409
  `sales.returns_order_not_confirmed`; a date after the company's today
  422 `sales.receipt_date_in_future` (`receipt_date`, naming the
  company's date and zone); an item the returns order does not have
  `sales.unknown_returns_item` (`items[i].item_no`); an item named
  twice `sales.item_repeated`; a quantity that is not a plain decimal
  above zero `sales.invalid_quantity` (`items[i].quantity.value`);
  another unit than the item's `sales.unit_mismatch`
  (`items[i].quantity.unit`); more than is still expected
  `sales.exceeds_open_quantity` (`items[i].quantity.value`, the message
  naming the item, what is still expected, returned and received). A
  returns order of another company is not found (404).
  `sales.items_required` guards the port.
- `ReturnReceived` (subject the returns order's id; not `x-webhook`):
  the receipt's id, number and date, the items received with what is
  received of each returns order item after it, the customer by id and
  number, the billing document and the sales order by id and number,
  the returns order's version after it. The audit record
  `sales.return_receipt.confirm` is on the receipt
  (`sales.return_receipt`), in the change's transaction.
- **What T85c reads.** `returnsOrder` (`returns.go`), the read of a
  returns order for the caller's companies, under its row lock when
  asked: each `ReturnsItem` has the billing document's item
  (`BillingItemNo`), the sales order's item (`OrderItemNo`), the
  quantity that billing item billed (`Billed`), the quantity returned
  (`Quantity`), received (`Received`) and still expected (`Open`), as
  decimal strings in `Unit`. Through the API it is
  `GET /v1/returns-orders/{id}`. Nothing yet records what a credit memo
  request took of the received quantities: that is T85c's.
- Walkthrough `step_return_receipt` (step 75): Sally confirms 15 of the
  20 brackets of step 74's returns order as received and the returns
  order shows 15 received and 5 still expected at a new version; 6 more
  and a date after today are refused naming their fields; a second
  receipt brings the last 5 and the returns order reads as fully
  received; a further receipt is refused; the sales order and
  Northwind's open items are as they were.
- **Decided by default:** (1) a receipt has no document number and no
  number range (the plan names none): it is numbered within its returns
  order, as a delivery is within its order; (2) it is read with the
  returns order's permission (`sales.return.read`), the plan adding
  `sales.return.receive` alone; (3) the receipt date is required and
  may be any day up to the company's today, also one before the returns
  order's date (nothing says a returns order is entered before the
  goods arrive); (4) a returns order item is named once per receipt, by
  its number in the returns order, and the quantity's unit is the
  item's and is checked; there is no over-receipt tolerance; (5) the
  returns order's version moves with a receipt and no
  `ReturnsOrderChanged` is published for it (its status did not change;
  `ReturnReceived` carries the version); (6) the received quantity and
  the version are moved by the database's triggers, so the quantity
  cannot differ from the sum of the receipts; (7) `open_quantity` is
  shown per item rather than a status of the returns order: "fully
  received" is every item's open quantity at 0, and the returns order
  keeps its two statuses; (8) a receipt was built as a second
  walkthrough step (75) rather than as an extension of step 74, each
  slice having its own step; (9) a receipt, like the returns order,
  counts neither in the credit exposure nor in a revenue contract. Not
  built, by the plan's "Later": the return delivery, goods receipt,
  inspection and stock posting (Supply chain, outside the required
  scope), reversing a receipt, replacement deliveries.
- **Into stock (S2b4, 2026-11-27; ADR-0083 As built S2b4).** Supply
  chain came into scope (product owner 2026-11-17): a receipt's items of
  materials kept in stock now name the storage location they go back
  into and are posted into stock by inventory as one 653 at the cost
  their goods issues took, the cost of goods sold taken back
  (`internal/sales/return_stock.go`: `stockLines`, `receiveStock`,
  `issuedCosts`; the port `ReturnStock`, which the composition root
  answers with inventory's `ReceiveForReturn`). Each `ReturnsItem`
  carries its order item's `MaterialID`. The receipt names the 653 and
  each such item's cost (`sales.return_receipt_posting`,
  `sales.return_receipt_item_cost`, migration 000504); its other items
  move nothing, as above. The credit for the return is unchanged: the
  credit memo request's. Reversing a receipt, the returns delivery
  document, inspection and replacement deliveries stay Later. Batch 98S's
  integration numbered its migrations 000504 and 000505, after S1e2's
  returns to the supplier, and its walkthrough step 166; a serial number
  received back is issued again (`TestReturnedSerialIssuedAgain`).

### T85c Credit memo request created and decided (migration 000313)

`docs/design/plan-breadth-week3.md`, T85c, its default 2 and the
product owner's decisions of 2026-11-12: returned goods are credited at
the billed amount of the quantity received, in full, with no restocking
charge; the request is approved by one permission with no amount tier;
nothing sets the approver apart from the creator; an entered price is
final, so what is credited is what was billed, shared out with
`money.Allocate` when a part is credited.

- `internal/sales/credit_memo.go` (`RequestCredit`, `ApproveCredit`,
  `RejectCredit`, `GetCreditMemoRequest`, `creditRequest`, `share`),
  `credit_memo_api.go`; nothing new is wired; the fixture's number
  ranges include `credit_memo_request`.
- Migration 000313: `sales.credit_memo_request` and
  `sales.credit_memo_request_item` (03 §3.29 lists every rule), the
  permissions `sales.credit_memo_request.read`, `.write` and
  `.approve`. The two triggers that hold what a request may ask for only
  read, so they run as the caller; the decision's rule
  (`credit_memo_request_decided_once`) holds for the tables' owner too.
  Schema tests in `db/sales_credit_test.go`
  (`TestCreditMemoRequestRules`), with a case run as the tables' owner
  for each trigger.
- `POST /v1/credit-memo-requests` (`billing_document_id` and either
  `returns_order_id` or `items` each a `billing_item_no` and a
  `net_amount`, with `reason`; 201 with `Location` and `ETag`,
  idempotent by `Idempotency-Key`, human-only), `GET
  /v1/credit-memo-requests` (the companies the caller may act in;
  filters `legal_entity_id`, `customer_id`, `billing_document_id`,
  `sales_order_id`, `returns_order_id`, `status`, `document_number`;
  sortable by `request_date` and `document_number`; cursor paging), `GET
  /v1/credit-memo-requests/{id}` (404 for another company's), `POST
  …/{id}:release` (approve) and `…/{id}:decline` (reject, with
  `reason`), each with
  `If-Match`, idempotent, human-only, both by
  `sales.credit_memo_request.approve`. A request names its company by
  code and name, its customer by number and name, its billing document,
  sales order and returns order by id and number; it carries its
  currency (the billing document's) and net value, and each item the
  billing and order items by number, the item key and description, the
  quantity credited (a request for a returns order), the billed
  quantity and amount, the amount credited and the account (id, number,
  name) and tax code the credit memo will post with.
- **The amount of a quantity.** For each item of the returns order, the
  request takes what was received less what that returns order's
  requests not rejected took. Its amount is the share of the billing
  item's amount that the quantity requested of the item so far by
  requests for quantities (all returns orders, this request included)
  is of the billed quantity, shared out with `money.Allocate` against
  the rest (`share`), less what those requests took: the requests for
  an item's whole billed quantity add up to its billed amount to the
  minor unit, the last taking the remainder (T79a's rule, which the plan
  names). A quantity whose amount comes to zero is left for a later
  request, as billing leaves one; a returns order with nothing left to
  credit is 422 `sales.nothing_to_credit`.
- **The limit.** Under the sales order's row lock (`loadOrder(..., true)`,
  the lock returns orders and billing take), the requests of a billing
  document that are not rejected never ask for more of an item than it
  billed (422 `sales.exceeds_billed_amount` naming
  `items[i].net_amount.amount`, or `returns_order_id`, with the item,
  what it billed and what the other requests ask for); the database
  holds the same and that no returns order item is credited above what
  was received. A rejection frees what its request asked for.
- Refusals beside those: a billing document the caller cannot read 422
  `request.reference_not_found`, one not posted 409
  `sales.billing_document_not_posted`; both or neither basis 422
  `sales.credit_memo_request_basis` (`returns_order_id`); `items`
  without `reason`, a reason of white space 422
  `request.validation_failed` (`reason`); a returns order the caller
  cannot read 422 `request.reference_not_found`, another billing
  document's 422 `sales.returns_order_of_other_document`; an unknown
  billing item `sales.unknown_billing_item`, one named twice
  `sales.item_repeated`, another currency `sales.currency_mismatch`, an
  amount of zero `sales.amount_not_positive`, the wrong decimals 400
  `request.invalid_amount`. Deciding one that is not open 409
  `sales.invalid_status`.
- `CreditMemoRequestChanged` (created, approved, rejected; the net value,
  the customer by id and number, the billing document, sales order and
  returns order by id and number; not `x-webhook`) and the audit records
  `sales.credit_memo_request.create`, `.approve` and `.reject`, the
  first with the items' amounts and quantities, in the change's
  transaction.
- **Credit exposure and revenue contract.** A request, whatever its
  status, posts nothing, so the customer's open items and credit
  exposure do not change until T85d posts it. It touches no revenue
  contract: the `revenue-contracts` consumer reads `SalesOrderChanged`
  alone (`TestConsumerSkipsAndRefuses`' case for the event). How a
  return enters a revenue contract is the accounting specialist's open
  question 4 (plan); revenue is not touched by this slice or by T85d.
- Walkthrough `step_credit_memo_request` (step 85): Sally requests the
  credit for step 74's returns order, all 20 brackets received in step
  75: 20 of 120 at the billing item's amount in full; a second request
  finds nothing to credit and one by amount for the whole billed amount
  is refused naming the item; Carla approves it, once; Northwind's open
  items are as they were. The pilot's settings (step 2) add the
  `credit_memo_request` number range.
- **Decided by default:** (1) a request for a returns order takes
  everything received and not yet requested of every item, without a
  choice of items or quantities (the plan: "takes its received
  quantities not yet requested"); (2) the returns order may be a draft
  or confirmed, but only a confirmed one has receipts, so only it has
  anything to credit; (3) the reason is required with `items`, optional
  with a returns order, which has its own; it is at most 500 characters,
  as a return's; (4) a request is dated the company's date today and
  numbered from `credit_memo_request` (prefix `CR` in the pilot); (5)
  amounts are net: the tax is the customer credit memo's, at posting
  (T85d); (6) requests by amount and for quantities share one limit per
  billing item, its billed amount; the amount of a quantity is computed
  from what earlier requests for quantities took, so a request by amount
  does not shift what a later quantity is worth; (7) rejecting takes the
  approving permission and a reason; (8) approving and rejecting take
  the caller's version (`If-Match`), as confirming a returns order does;
  (9) every write is human-only; (10) the plan's `:approve` and
  `:reject` are named `:release` and `:decline`: the contract keeps
  `:approve` and `:reject` for approval requests (04 §4.9,
  `TestOperations`), and no approval request is made here, approval
  being one permission (product owner 2026-11-12); the statuses stay
  `approved` and `rejected`, the permission
  `sales.credit_memo_request.approve`. Not built, by the plan's "Later": debit
  memo requests, a request without a billing document, approval tiers
  and a separate approver, restocking and handling charges, the credited
  amounts in the revenue contract and in rebates.

### T85d Credit memo posted through receivables (migration 000314)

`docs/design/plan-breadth-week3.md`, T85d, its default 3 and the
product owner's decision of 2026-11-12 that what was billed is what is
credited; T79b's posting is the pattern.

- `internal/sales/credit_post.go` (`PostCredit`, `creditMemo`,
  `creditTax`, `ItemCredit`), `credit_memo_api.go`
  (`PostCreditMemoRequest`); `billing_post.go`'s refusal mapping is
  shared (`asPosting`, with `asBilling` as the billing document's).
  Nothing new is wired: the request posts through the `Invoices` port
  T79b gave sales, which gained `Invoice` (receivables'
  `Endpoints.Invoice`, its `GetInvoice`) to read the tax the billed
  invoice's items bore.
- Migration 000314: on `sales.credit_memo_request` the status `posted`
  with `posting_date`, `customer_invoice_id`, `customer_invoice_number`,
  `journal_entry_year` and `journal_entry_id`, all of them once posted
  and none before (`credit_memo_request_posted`), a credit memo one
  request's (`credit_memo_request_invoice_once`), the change rule
  admitting an approved request posted once (it holds for the owner too)
  and the update grant on the columns posting sets. No new table. Schema
  cases in `TestCreditMemoRequestRules`.
- `POST /v1/credit-memo-requests/{id}:post` (`sales.billing.post`,
  `If-Match`, idempotent, human-only; optional `posting_date`): 200 with
  the request `posted` at version 3, naming `posting_date`,
  `customer_invoice_id`, `customer_invoice_number`, `journal_entry_id`,
  `journal_entry_year` and `journal_entry_number`. The credit memo is
  receivables' (ADR-0063 §7, As built T85d): kind `credit_memo`,
  `reference_invoice_id` the billing document's invoice, the request as
  its source, the request's items one for one with the billing item's
  description, revenue account and tax code; its DG entry credits the
  customer's reconciliation account with the gross and debits each
  item's account and output tax. Its date (the tax date) and posting
  date are the request's `posting_date`, else the company's today; it
  has no payment term of its own, so it keeps the invoice's from the
  invoice's date, as T75d built.
- **The tax.** Of each billing item, the posted credits so far, this
  one included, bear the share of the tax the invoice's item bore that
  their net amounts are of the item's (`share`, `money.Allocate`), less
  what the earlier posted credits bore: the credits of an item's whole
  billed amount give back its net and its tax to the minor unit, in one
  request or in parts (`TestCreditsGiveBackWhatWasBilled`). Receivables
  posts the tax it is given (ADR-0063, As built T85d); the ledger holds
  it to the code's rate on the credit memo's date within a minor unit
  per line, so a rate changed between billing and crediting refuses the
  post (422 `ledger.output_tax_mismatch`).
- The request's lock is taken first, then the sales order's (the lock
  creation, returns and billing take), so the credits of one order's
  billing items are counted one post after the other
  (`TestCreditMemoRequestPostsRacing`); no path takes them the other way
  round. A refusal by receivables or the ledger leaves the request
  `approved`, leads the detail with the request's number and names its
  own fields (`items[i]`, `customer_id`; the invoice limit's
  `gross_amount` as the request's `net_amount`).
- `CreditMemoRequestPosted` (not `x-webhook`): the request's net value,
  the credit memo's tax and gross (positive), the customer by id and
  number, the billing document, sales order, returns order, credit memo,
  credited invoice and entry by id and number. The audit record
  `sales.credit_memo_request.post`. Receivables' own events and audit
  records are written in the same transaction.
- The billing document's items show `credited_amount` (required in
  `BillingDocumentItem`), what the posted requests credited of them; the
  billing document's version does not move. `sales.Orders.Order` gives
  each order item its posted credits (`ItemCredit`: the request, its
  billing document, posting date, net amount, credit memo and entry; by
  posting date, then number), for net revenue by segment (T92a).
- **Credit exposure and revenue contract.** The credit memo's credit
  line is an open item of the customer, so the exposure
  (`getCreditExposure`, open items plus open orders) falls by its gross
  as receivables already computes it; nothing in credit changed. Revenue
  is not touched: the `revenue-contracts` consumer does not read the
  event, and how a return enters a revenue contract stays the
  accounting specialist's question 4.
- Walkthrough `step_credit_memo_posting` (step 86): Ruth posts step 85's
  request; the credit memo names the request and the invoice, net the
  request's, tax the item's share of the GST billed; the DG entry moves
  1200, 4000 and 2300 back by exactly its amounts; Northwind's open
  amount falls by its gross; the billing item shows the amount credited;
  a second post is refused.
- **Decided by default:** (1) `:post` takes `sales.billing.post`, the
  billing clerk's permission (the plan adds none); (2) the credit memo's
  date is its posting date, the plan's "the company's date today unless
  given"; (3) the tax is what was billed, shared out, not recalculated
  (product owner 2026-11-12), which needed `ItemInput.Tax` in
  receivables; (4) the credit memo is not cleared against the invoice
  by the post: it stands as the customer's open credit item and clears
  by the ledger's clearing or nets with a payment (ADR-0063 §7 as
  built); (5) the request's version moves to 3 with the post; neither
  the billing document's nor the order's moves; (6) the request is the
  credit memo's source document (id and number), as the billing
  document is its invoice's. Not built, by the plan's "Later": a credit
  paid out to the customer, cancelling a posted request, the credit memo
  as a document or an e-invoice, the credited amounts in the revenue
  contract and in rebates.

### T90a Order capture into a draft sales order (migrations 000334, 000335)

`docs/design/plan-breadth-week3.md`, T90a, and its rule 17: order
capture creates a draft order at the printed price; a person confirms.

- `POST /v1/sales-orders:capture` (`sales.order.capture`, `x-agent:
  false`, idempotent by its key) takes a direct upload of purpose
  `sales_order` (ADR-0020; a PDF or plain text, started with
  `POST /v1/sales-order-uploads`), the company, and the
  revenue account and optional output tax code every item takes, and
  answers an Operation completed within the request whose `resource` is
  the draft order, as an invoice's capture does. `internal/capture`
  gained the order's extraction (`OrderExtractor`, `ExtractOrder`, its
  own schema beside the invoice's, the document as a PDF or a plain-text
  document block, the prompt treating it as data); the server's
  `ClaudeExtractor` serves both through the cell's model gateway and its
  budget (ADR-0036), whose refusals pass through as they are.
- `internal/sales/capture.go`: the customer is the one business partner
  whose number or tax registration number (any scheme, by the
  identifiers' keyed hash, `partner.Payees.FindCustomers`) the document
  prints; none is 422 `sales.capture_customer_unknown`, more than one
  422 `sales.capture_customer_ambiguous`. Each document item is an order
  item through `MakeOrder`'s own path (T78b's checks, T80a's price
  determination, unchanged): a printed price as entered (`manual`), else
  the item key's price record (`price_list`), else 422 `sales.no_price`
  naming `items[i].unit_price`; the account's and tax code's refusals
  name the request's `account_id` and `tax_code`. A document the model
  does not read, or that prints no items, is 422
  `sales.unreadable_document`. The order keeps `capture` and
  `capture_upload_id`; the upload is closed as used by the order. The
  same upload captured again into the same company answers its order
  without reading the document again; into another company it is
  refused as used (422 `payables.upload_used`) and names no order
  (review round 1). A tax registration number is found by its keyed hash
  alone through the index `tax_identifier_by_fingerprint` (migration
  000334). `capture.Refusal` passes the gateway's refusals through for
  both captures.
- The upload is taken through a port (`sales.Uploads`), which
  `payables.Uploads` answers with `Take` and `Used`, so sales does not
  import payables; the take now checks the upload's purpose for both
  captures (422 `payables.upload_purpose`). An upload that does not
  exist is 404 `request.not_found`, which `captureSalesOrder` declares
  since hnames (review:batch74), as `captureSupplierInvoice` did.
- `erp capture -order` uploads and captures an order; the evaluation
  suite `evals/order_capture` (three cases: an order captured, a
  document asking for an action that changes nothing, an unknown
  customer refused) runs in replay in `TestEvalSuites`.
- Walkthrough step 98 (`step_order_capture`): Northwind's text purchase
  order uploaded and captured through the model stand-in into a draft
  of two items (price list and manual), the same upload answering the
  same order, and the draft confirmed by Sally.
- Decided by default: a document names no revenue account or tax code,
  so the capture request gives one of each for every item, as the person
  who captures decides them (an item needing another is entered by hand
  in the first version); the currency is the one printed, else the
  company's; the tax registration number read is not stored on the order
  (the partner context keeps tax numbers sealed), only that it found the
  customer; the operation is `x-agent: false`, which also closes it to
  services: the plan says "closed to agents as payables' capture is",
  but the contract leaves the invoice's capture open to services and to
  agents at autonomy level 2, so the order's is closed more strictly than
  that.
- Decided by default (coordinator, 2026-11-15; ERP practice, least
  privilege): an upload's permission follows its purpose. A customer's
  purchase order is uploaded with `POST /v1/sales-order-uploads`
  (`createSalesOrderUpload`, `sales.order.capture`, `x-agent: false`,
  a PDF or plain text), and `createUpload` (`payables.invoice.capture`)
  refuses purpose `sales_order` (422 `payables.unknown_upload_purpose`):
  a sales representative needs no accounts payable permission, and an
  invoice clerk uploads no orders (`TestUploadPermissionFollowsPurpose`
  tests the refusals). Reading follows it too: an order's upload is
  read with `GET /v1/sales-order-uploads/{id}` (`getSalesOrderUpload`,
  `sales.order.capture`) and an invoice's with `getUpload`, each answering
  404 for an upload of the other purpose.


### T78d Sales order changed and cancelled (migration 000355)

`docs/design/plan-depth-1.md` §T78d (product owner 2026-11-17: the
variants start). It lifts §5's "an order is not changed or cancelled in
the first version" for what the slice names; SAP's VA02 change in place
with its change documents, and its cancellation of an order with nothing
delivered, are the reference.

- `internal/sales/order_change.go` (`ChangeOrder`, `CancelOrder`,
  `changeItems`, `planItems`, `writeChange`), `order_change_api.go`
  (`changeSalesOrder`, `cancelSalesOrder`, `listSalesOrderChanges`);
  `credit.go`'s `increaseCheck`; `orders.go` reads and writes the new
  columns and `createSalesOrder` takes `requested_delivery_date`.
- Migration 000355: on `sales.sales_order` the status `cancelled` with
  its reason, who and when (`sales_order_cancelled`), an optional
  `requested_delivery_date` on the order's date or later, and `changes`,
  the number of changes kept; the change rule admits an order that is not
  cancelled changed with a change kept under its next number, its status
  kept and, when confirmed, its block set to `blocked`, and cancelled
  once while nothing is delivered (`sales_order_confirmed_once`); the
  trigger `sales_order_item_change` keeps an item with anything billed,
  or of a cancelled order, as it is; table `sales.sales_order_change`,
  insert-only. Schema tests in `db/sales_change_test.go`
  (`TestSalesOrderChangeRules`).
- `POST /v1/sales-orders/{id}:change` (`sales.order.write`, `If-Match`,
  idempotent, human-only): items by number with a new quantity and/or
  unit price, and `requested_delivery_date` (`null` clears it). Each
  item changed is checked and priced again by T78a's `itemCheck.item` on
  the order's date; an item that comes out as it was is no change, and a
  request that changes nothing is 422 `sales.nothing_changed`. Refusals:
  a cancelled order 409 `sales.invalid_status`; an unknown or repeated
  item 422 `sales.unknown_order_item`, `sales.item_repeated`; another
  unit `sales.unit_mismatch`; an item with anything billed 422
  `sales.order_item_billed` naming `items[i]`; a quantity below what is
  delivered 422 `sales.quantity_below_delivered`; a requested delivery
  date before the order's date 422 `sales.invalid_requested_delivery_date`
  (on `createSalesOrder` too); a confirmed order with a revenue contract
  changing an item's quantity or price 409 `sales.revenue_contract_exists`
  (its requested delivery date still changes); T78a's item refusals. The
  kept change lists its items by item number.
- `POST /v1/sales-orders/{id}:cancel` (`sales.order.write`, `If-Match`,
  idempotent, human-only, a `reason`): 409 `sales.invalid_status` for an
  order already cancelled, 409 `sales.order_delivered` for one with a
  quantity delivered, 409 `sales.revenue_contract_exists` for a confirmed
  one with a revenue contract. A cancelled order takes no change,
  confirmation, delivery, billing document or credit release (409
  `sales.invalid_status`; it keeps the block it had) and leaves the
  customer's open orders (`OpenOrders` reads confirmed ones), with who
  cancelled it by id and by name then (`cancelled_by_name`, as a credit
  release keeps its releaser's).
- **The revenue contract** (lifted by T81e, ADR-0068 As built T81e: the
  contract follows the order's change and cancellation through its
  event, and sales lost the port and the refusal below; kept here as it
  was built). A contract holds the order items' net values
  as its obligations' (ADR-0068 §3) and follows no change of them, so a
  changed price or quantity, or a cancellation, would leave what is
  recognized and what is billed never meeting. Sales declares the port
  `RevenueContracts` (`HasContract`), the revenue context answers it
  (`revenue.OrderContracts`) and `app.Sales` wires it: revenue already
  imports sales, so the dependency's direction does not change. A
  confirmed order with a contract, draft or active, keeps its items'
  quantities and prices and is not cancelled (money rule, decided by
  default as the safer one and listed for the product owner); a draft
  order has none. Since a contract is made for every confirmed order in
  its company's currency shortly after its confirmation, an item's
  quantity or price in practice changes while the order is a draft, or
  in the moments before its contract is made. The check is serialized
  with the contract's making (ADR-0008): revenue reads the order under a
  share lock (`sales.Orders.Shared`, revenue's `basisOf`) before it
  inserts the contract, and a change or cancellation holds the order FOR
  UPDATE before it asks, so one waits for the other and sees what it
  committed (`TestOrderChangeRacingContract`).
- `GET /v1/sales-orders/{id}/changes`: the changes by number, each with
  the order's version after it, its reason, who and when, and its net
  value, requested delivery date, credit block and items changed before
  and after.
- The order is read under its row lock (ADR-0008) before anything else
  of it; the change is inserted before the order's update, which the
  change rule finds, and the items are updated under the same lock. A
  change and a delivery of one order wait for one another
  (`TestOrderChangeRacingDelivery`).
- `SalesOrderChanged` for a change (status kept, `status_before` the
  same) and for a cancellation (`cancelled`), with `changes` and
  `requested_delivery_date` added to the payload (optional, ADR-0041);
  the audit records `sales.sales_order.change` (change number, reason,
  items changed, net value before) and `sales.sales_order.cancel`
  (reason).
- Walkthrough step 113 (`step_sales_order_change`): Ruth sets
  Northwind's limit 1,000.00 above its exposure; Sally creates an order,
  changes its quantity, price and requested delivery date while it is a
  draft and reads the change back; a stale version is refused; she
  confirms it and changes its delivery date again (the revenue contract
  made on confirmation, asynchronously, keeps its values, so the step
  changes none); a second order is cancelled once, by name; step 63's
  delivered order refuses a cancellation. The credit check of an
  increase (blocked again, then released) is shown by
  `TestOrderChangeCreditCheck`, where no contract is made.
- **Decided by default:** (1) a change is a custom method (`:change`),
  not `PATCH`, since a confirmed order is no draft (04 §4.3); (2) only an
  item's quantity and price and the requested delivery date (a header
  date, SAP's VBAK-VDATU; per item dates stay with schedule lines) change;
  items are not added or removed and the payment term stays; (3) an item
  with anything billed keeps its quantity and price, so billed amounts
  never need working out again (cancel the billing document first,
  T79c); (4) a changed item is priced again on the order's date: an
  entered price stays entered, a price-list price is determined again
  with the procedure's discounts, and its account and tax code are
  checked again; (5) a change that raises a confirmed, unblocked order's
  value checks the increase of its gross value against the limit, the
  exposure already holding the order as it was, and blocks the order
  again over it, clearing an earlier release (the audit trail keeps
  it); a blocked order is not checked again (lifted by V063, ADR-0066
  As built V063: a change moving a blocked order's value checks it again
  whole, lifting the block within the limit); (6) `:change` and `:cancel`
  take `sales.order.write` (no new permission); (7) a cancelled order's
  quotation stays ordered; (8) a confirmed order with a revenue contract
  keeps its items' values and is not cancelled (above); a contract that
  follows an order's change is later.

### T79c Billing document cancelled (migration 000356)

`docs/design/plan-depth-1.md` §T79c (product owner 2026-11-17). It lifts
§9's "a posted document is not reversed or cancelled in the first
version"; SAP's billing cancellation (VF11, a cancellation document of
its own whose accounting document reverses the invoice) is the reference.

- `internal/sales/billing_cancel.go` (`CancelBilling`, `cancellable`,
  `cancellation`, `reversal`, `insertCancellation`), `billing_api.go`
  (`cancelBillingDocument`, the document's `cancellation`); `billing.go`
  bills over the documents not cancelled and reads an item's pricing as
  billed; `billing_post.go`'s published billings and `segments.go`'s net
  revenue count a cancellation.
- Migration 000356: table `sales.billing_cancellation` (one per document,
  numbered once per company from the `billing_document` range, a date, a
  reason, and a credit memo with its entry exactly when the document was
  posted; insert-only); its trigger cancels the document (created or
  posted, never anything else), takes the document's quantities off the
  order items' `billed_quantity` and moves the order's version, as the
  tables' owner; the status `cancelled`, a cancelled document keeping
  what it posted with (`billing_document_posted` widened,
  `billing_document_posted_once` admitting the cancellation's trigger
  alone); `billing_document_item` keeps the unit price, price unit,
  price source, conditions and the order item's net value it was billed
  at, filled by a trigger from the order item (existing rows backfilled);
  `billing_document_item_amounts` counts the documents not cancelled.
  Schema tests in `db/sales_cancel_test.go` (`TestBillingCancellationRules`).
- `POST /v1/billing-documents/{id}:cancel` (`sales.billing.post`,
  `If-Match`, idempotent, human-only; `reason`, optional
  `cancellation_date`). A posted document's invoice is reversed by a
  receivables credit memo (kind `credit_memo`, DG) naming the invoice and
  the cancellation as its source, the invoice's items one for one with
  the tax each bore (`ItemInput.Tax`, as T85d gives it), so its net, tax
  and gross are the invoice's to the minor unit; it is dated, and posts
  on, the cancellation's date. Refusals: a cancelled document 409
  `sales.invalid_status`; one a returns order or a credit memo request
  not rejected names 409 `sales.billing_document_referenced`; a date
  before the billing or posting date 422 `sales.invalid_cancellation_date`;
  a blank reason 422 `request.validation_failed`; what receivables or the
  ledger refuses, with their code, the document's number leading the
  detail and its fields named (`asPosting`).
- Locks (ADR-0008): the document FOR UPDATE, then its order FOR UPDATE,
  the order the returns order and credit memo request creations lock
  before they read the document, so a follow-on document and a
  cancellation are serialized; PostCredit locks its request, then the
  order. Two cancellations of one document: one cancels, the other gets
  412 (`TestBillingCancelsRacing`).
- `BillingDocumentCancelled` (not `x-webhook`, product owner 2026-11-12):
  the cancellation by id and number, its date and reason, the net value
  and, for a posted document, the credit memo's tax and gross, the credit
  memo, the invoice it credits (id and number) and its entry. The audit record
  `sales.billing_document.cancel`.
- `sales.Orders.Order`: a cancelled posted document stays among an
  item's billings, and its cancellation is one more, negative, on its
  date (number, credit memo and entry its own), so revenue recognition's
  billed-to-date (T81d) falls by it on that day. Net revenue by segment
  (T92a) takes the document's gross and discount off on the
  cancellation's date; a document's discount share leaves out documents
  cancelled before it was created.
- Walkthrough step 114 (`step_billing_cancellation`): step 113's order
  delivered, billed, posted and cancelled; the credit memo reverses 1200,
  4000 and 2300 by the invoice's 735.00, 700.00 and 35.00; Northwind's
  open amount is back where it was; a new document bills the 50 brackets
  again while the cancelled one reads as it was billed; a second
  cancellation is refused. `TestCancelledBillingKeepsItsPrice` shows a
  price corrected between (an order without a revenue contract).
- **Decided by default:** (1) `:cancel` serves a created and a posted
  document alike (SAP's VF11 for both), a custom method creating a new
  document as 04 §4.3's corrections do; (2) the cancellation takes its
  number from the `billing_document` range, as SAP's S1 does, so no new
  range is configured; (3) the credit memo is not cleared against the
  invoice: both stay open until cleared (`createClearing`) or paid, as
  T85d's credit memo; (4) the tax given back is what the invoice bore
  (product owner 2026-11-12, what was billed is credited), held by the
  ledger to the code's rate on the cancellation's date; (5) a document a
  returns order or an unrejected credit memo request names is not
  cancelled; (6) cancelling takes `sales.billing.post`; (7) the revenue
  contract is not changed, its run reading the negative billing; (8) the
  analytical store's `sales_lines` (ADR-0044, the analytics context's
  extract) lists posted documents only, so a cancelled one leaves it.

### T78e Sales order items added and removed, payment term changed (migration 000368)

`docs/design/plan-depth-2.md` §T78e (product owner 2026-11-17). It lifts
T78d's default (2) for adding and removing items and the payment term;
SAP's VA02 (an item added to an open order, one without follow-on
documents deleted, the header's terms of payment changed, each in the
change documents) is the reference.

- `internal/sales/order_items.go` (`changedTerm`, `changeCheck`,
  `removeItems`, `addItems`, `asNewItem`, `writeItemsAddedRemoved`);
  `order_change.go`'s `changeItems` and `writeChange` take them;
  `standing` (`orders.go`) is the order's items that are not removed, which
  its net value, the confirmation's and a change's credit check
  (`credit.go`) and a delivery (`deliveries.go`) take; the open orders of
  credit exposure and the analytics extract's sales lines leave removed
  items out.
- Migration 000368: `sales.sales_order_item.removed_in_change` with its
  rules, the insert rule for items added, the payment term's rule and
  grant, and on `sales.sales_order_change` the payment term before and
  after (03-data-model §3.29). Schema tests in `db/sales_items_test.go`.
- `POST /v1/sales-orders/{id}:change` takes `new_items` (as
  `createSalesOrder`'s items, checked and priced on the order's date,
  refusals naming `new_items[i]`, numbered after the highest; at most 999
  items an order, 422 `sales.too_many_items`), `removed_items` (each once,
  not also changed, 422 `sales.item_repeated`; known,
  `sales.unknown_order_item`; not removed already,
  `sales.order_item_removed`; nothing delivered,
  `sales.order_item_delivered`; not the last, `sales.order_needs_item`)
  and `payment_term_code` (configured, `sales.unknown_payment_term`; no
  billing document standing, 422 `sales.order_billed`). A removed item is
  not changed or delivered (422 `sales.order_item_removed`, the delivery's
  `items[i].item_no`). The kept change lists each item's `change` and the
  payment term before and after; the order's items show
  `removed_in_change`.
- A change that raises a confirmed order's value is checked for credit as
  T78d's change is; adding an item is such a change.
- The revenue contract follows (ADR-0068 As built T81e): an added item
  gets an obligation, a removed item's obligation ends.
- Walkthrough step 121 (`step_sales_order_items`): step 120's order
  loses its installation, gains 120 wall anchors and changes its term to
  NT14 in one change (1380.00); the change reads back with each item's
  kind; the installation takes no delivery; the contract follows, 1314.29
  and 65.71 allocated and the installation's obligation ended.
- **Decided by default:** (1) a removed item stays on the order, marked
  with its change, since the application deletes no business data
  (000011); SAP deletes the row; (2) only an item with nothing delivered
  is removed (nothing billed follows, as only what is delivered is billed);
  an item with deliveries keeps waiting for the reason for rejection
  (later); (3) the payment term changes only while no billing document
  stands that is not cancelled, since a billing document reads its
  order's term; (4) an added item is numbered after the order's highest
  item, removed ones included, so a number is never reused (an
  obligation names it); (5) an order keeps at most 999 items, removed ones
  included, as a new order takes.

### T80e Scales on a price record (migration 000383)
- `internal/sales/scales.go`: a record's scale checked (`scale`,
  `scaleCheck`), written (`insertScale`), read with the records
  (`withScales`) and the level an item reaches (`reached`), §12.
  `prices.go` records and reads a record's scale and publishes it;
  `pricing.go`'s `determined` takes a scaled price's level and
  `discount` (split out of `conditioned`) a scaled discount's, passing
  over one whose scale is in another unit or currency; `Condition`
  keeps its `scale`. No new port, no new wiring.
- Migration 000383: `scale_basis`, `scale_uom_code`, `scale_currency` on
  `sales.price` (`price_scale_basis_check`, `price_scale_stated`,
  `price_scale_unit`); `sales.price_scale` (`price_scale_level_check`,
  `price_scale_from`, `price_scale_rate` and their range checks,
  `price_scale_by_quantity`, `price_scale_by_amount`; insert-only). Down
  deletes the scaled records, which the previous version would price at
  their own rate. Schema tests in `db/sales_price_scale_test.go`.
- Contract: `SalesPriceCreate` gains `scale_basis` and `scale[]`
  (`SalesPriceScaleLevelCreate`: `from_quantity` or `from_amount`,
  `unit_price` or `percent`); `SalesPrice` gains `scale_basis` and
  `scale[]` (`SalesPriceScaleLevel`, with its `level`), always present,
  empty without a scale; `SalesCondition` gains `scale`
  (`SalesConditionScale`: `basis`, `level`, `from_quantity` or
  `from_amount`). `SalesPriceChanged` gains `scale_basis` and `scale`;
  the audit record `sales.price.create` carries them too. No new
  endpoint, permission or problem code beyond `sales.invalid_scale`.
- Refusals, each naming the request's field: a basis without levels,
  levels without a basis, an unknown basis, a price by value, a level
  from the other basis's field or from nowhere, from zero or less, not
  above the level before, in another unit than a price's or than the
  first level's, in another currency than the first level's, a level's
  rate of the other kind or missing, 422 `sales.invalid_scale`; a level's
  price in another currency than the record's `sales.currency_mismatch`,
  of zero or less `sales.amount_not_positive`, a percent out of range
  `sales.invalid_percent`, an unknown unit or currency of a discount's
  scale `sales.unknown_unit`, `sales.unknown_currency`; an amount that is
  not its currency's 400 `request.invalid_amount`.
- Walkthrough `step_price_scales` (step 128): Paula records BOLT-M10 at
  0.80 CAD, 0.70 from 1000 and 0.60 from 5000, and Northwind's K007 of
  one percent, two from 1000.00 CAD and three from 5000.00 by value;
  levels that do not rise and a price scaled by value are refused
  naming the field; Sally's 6000 bolts take 0.60 (level 2), 3600.00, and
  two percent (level 1), 72.00 off, 3528.00; 500 take the record's own
  rates, 400.00 less 4.00.
- **Decided by default:** defaults 21-25 above.

### T80f Prices per customer price group (migration 000384)
- `internal/config/pricing.go`: `pricing.price_groups` (`PriceGroup`,
  `Pricing.PriceGroup`), validated (a code as a condition type's, unique,
  a name, at most 100) and never removed (`PricingTransitions`);
  `diff.go` lists them by code, a name tier 1.
- `internal/sales/sales_data.go`, `sales_data_api.go`: a customer's sales
  data set up (`SetUpSalesData`), changed with its version under its row
  lock (`ChangeSalesData`), read and listed; `customerGroup` gives the
  document its customer's group where it is made (`quotations.go`'s
  `document`, also for an order's added items). `pricing.go`'s
  `validRecord` reads the access sequence and says which step found the
  record; `Condition` keeps `access` and `price_group`. `prices.go`
  records a group's record. No new port, no new wiring.
- Migration 000384: `sales.customer_sales_data`
  (`customer_sales_data_once`, `customer_sales_data_price_group_check`,
  `customer_sales_data_customer_number_check`,
  `customer_sales_data_version_check`; the application may update the
  group, version and `updated_by` alone and delete nothing); `price_group`
  on `sales.price` (`price_price_group_check`, `price_customer_or_group`).
  Down deletes the group records, which the previous version would read
  as general ones. Schema tests in `db/sales_price_group_test.go`.
- Contract: `POST /v1/customer-sales-data` (201, `Location`, `ETag`,
  idempotent), `GET /v1/customer-sales-data` (filters `legal_entity_id`,
  `customer_id`, `price_group`; by `customer_number`; cursor paging),
  `GET /v1/customer-sales-data/{id}`, `PATCH /v1/customer-sales-data/{id}`
  (`If-Match`, merge patch of `price_group`, null for none), all
  human-only; `CustomerSalesData` names its company by code and name, its
  customer by number and name and its group by code and name.
  `SalesPriceCreate` and `SalesPrice` gain `price_group` (and
  `SalesPrice` its `price_group_name`), `GET /v1/sales-prices` filters by
  it; `SalesCondition` gains `access`, `price_group` and
  `price_group_name`, the group's name when the item was priced, kept as
  the condition type's `name` is. Event `CustomerSalesDataChanged` (`x-webhook`; the
  customer by id and number, the group before and after) with the audit
  records `sales.customer_sales_data.create` and `.change`;
  `SalesPriceChanged` gains `price_group`.
- Refusals: an unknown customer `request.reference_not_found`, one that
  cannot be sold to `sales.customer_not_usable` (`customer_id`); a group
  the configuration does not have 422 `sales.unknown_price_group`
  (`price_group`); a second sales data 409
  `sales.customer_sales_data_exists` (the unique key, so two set-ups
  racing end with one); a change to the group it has 422
  `sales.nothing_to_change`; a stale `If-Match` 412; a record for a
  customer and a group 422 `sales.customer_or_group` (`price_group`).
- Walkthrough `step_price_groups` (step 129): Ada's price groups 01 and 02
  through a tier 2 change; Paula puts Contoso and Northwind in 01 and
  records 01's bracket price, 11.75; Contoso's item takes it (`access`
  `price_group` 01), Northwind's its own price and discount (`customer`);
  Contoso moved to 02, which has no record, takes the general 13.25; a
  second sales data, a record for a customer and a group, an unknown
  group and a stale version are refused.
- **Decided by default:** defaults 26-30 above.

### Customer sales data under its own permission (migration 000394)
The product owner, 2026-11-18 (`plan-depth-3.md` §packperm): a
customer's price group decides its prices, so who assigns it is kept
apart from who maintains prices (segregation of duties). Default 27 is
overruled.
- Contract: `listCustomerSalesData` and `getCustomerSalesData` take
  `sales.customer_sales_data.read`, `createCustomerSalesData` and
  `updateCustomerSalesData` `sales.customer_sales_data.write`, in place
  of `sales.price.read` and `.write`; the set-up's description says so.
  No handler changes: the operation's `x-permission` is the check
  (`internal/platform/authz`). Pricing a quotation or sales order item
  reads the customer's group in the sales context itself, so order
  entry needs neither permission.
- Migration 000394 (expand, 06 §6.4): the two permissions, neither an
  approval one; every role grant of `sales.price.read` or `.write` in
  force today or from a later day, in every tenant, copied to the new
  read or write for the same days from today at the earliest, in the
  name of whoever made the grant it copies (row-level security off for
  the migration, the grants read under a SHARE lock so none made
  meanwhile is missed). An ended grant is not copied. Down removes the
  grants, the segregation-of-duties rules naming the new permissions and
  the permissions. A new tenant's administrator holds both, as every
  permission (`GrantEveryPermission`). Tests: `TestCustomerSalesDataPermission`,
  `TestCustomerSalesDataPermissionExpand` (db), `TestSalesDataPermissions`
  (the price permissions give neither).
- Walkthrough step 129: finance_staff no longer holds
  `sales.customer_sales_data.write`; Ada creates the role
  `sales_master_data` holding it and gives it to Sally, who sets up and
  changes the sales data; Paula, the pricing analyst, is refused setting
  one up (403 `identity.permission_missing`) and reads them.
- **Decided by default:** (1) the expand copies the write to every role
  that held `sales.price.write`, pricing roles included: a role's purpose
  is not recorded, so the migration cannot tell a pricing role from a
  master data one, and taking access away on the day of a release is
  what expand → contract avoids. The contract half is the tenant's:
  it ends the write on its pricing roles (`endRolePermission`), or adds
  the segregation-of-duties rule `sales.customer_sales_data.write` /
  `sales.price.write` (`createSodRule`), which no migration seeds (rules
  are the tenant's, ADR-0010); a new tenant's roles are its own from the
  start. Listed for the product owner's digest. PO 2026-11-19: kept
  (tenants end the write per role). (2) The copied
  grants write no audit record and publish no event, as no permission
  seed has: they repeat grants already audited, and the migration runs
  outside any request. (3) Read stays with every role that read prices,
  pricing analysts among them: they see which group a customer is in.

### A006 The segregation-of-duties rules carried over (migration 000576)
Migration 000394 copied the grants but not the tenants'
segregation-of-duties rules, and a rule is judged on the operation's
permission (`authz.Require`, `barredBy`): a person a rule on
`sales.price.write` barred from setting up customers' sales data could
do it from the day 000394 shipped (review of T98e, 2 Dec 2026). The
product owner, 2026-12-04 (approved item A006): copy the rules in a
later migration, as 000555 does for `grc.control.sign_off` (ADR-0078 As
built T98e).
- Migration 000576, for every tenant (row-level security off, the rules
  read under a SHARE lock): each rule naming `sales.price.read` (or
  `.write`) in force today or from a later day is copied with
  `sales.customer_sales_data.read` (or `.write`) in that permission's
  place beside the rule's other permission, the pair in its canonical
  order, the description, end day and maker kept, from today at the
  earliest. An ended rule is not copied. Whoever a rule barred from the
  customer sales data before 000394 is barred again; nobody loses a
  grant: a person holding both permissions of a copy is barred from both
  (403 `identity.sod_conflict`) and shown so (`getCurrentPrincipal`'s
  barred permissions, `authz.Effective`), and identity refuses the next
  grant that would make such a pair, as under any rule made while grants
  were in place. The copies write no audit record and publish no event,
  as 000555's.
- Where it differs from 000555, and why: 000555's permission was new, so
  no rule could name it; these permissions have existed since 000394, so
  a tenant may already have a copy's pair (this section's default (1)
  advised one). A copy overlapping a rule on its pair for any of its days
  is not added (`ON CONFLICT DO NOTHING` on the exclusion constraint): the
  tenant's own rule stands as made, also when it covers fewer days than
  the copy would, and a second run adds nothing. A copy's id is derived
  from its rule's id and its permission (md5, as migrations 000054 and
  000163 derive ids), not drawn at random, so the down removes exactly
  the copies and leaves every rule a tenant made on the new permissions;
  000555's down removes every rule naming its permission because it
  drops the permission, which 000576's down does not.
- **Decided by default** (for the product owner's digest; the precedent's
  rule, whoever a rule bars today is barred tomorrow, settles each):
  (1) a rule naming both price permissions is copied once for each, the
  other kept (`customer_sales_data.read` + `price.write`,
  `customer_sales_data.write` + `price.read`), so its holders stay barred
  and nobody else is; (2) a rule pairing a price permission with a
  customer sales data one is not copied: it was made after 000394, under
  the split, and a copy would pair a permission with itself or bar
  holders of both customer sales data permissions whom no rule barred;
  (3) a copy a tenant later deleted on purpose cannot be told from one
  never copied, so it is copied again; a rule a tenant made on a price
  permission alone after 000394 (meaning the prices only) is copied as
  the rest, as 000555 copies every rule whatever its day: no record says
  why a rule was made, though its `created_at` could date it against
  000394 (a question listed for the product owner). (4) A tenant's own
  rule on a copy's pair overlapping the copy's days keeps the copy out
  whole, also when the tenant's rule ends sooner: after it ends, a person
  the price rule barred from the customer sales data before 000394 is no
  longer barred from them (the brief: a tenant that already has the rule
  gets nothing added; a question listed for the product owner, the
  alternative being to add the copy for the days the tenant's rule
  leaves).
- Tests: `TestCustomerSalesDataSoDRules` (db: what is copied, the
  skipped cases, a second up, the down) and
  `TestCustomerSalesDataBarredAfterTheCopy` (db, through
  `authz.Require` and `authz.Effective`: allowed before, 403
  `identity.sod_conflict` after, the grants kept). No contract change;
  no walkthrough step (a fix: a new database has no rule when the
  migration runs).

### S1f1 Items by material (migrations 000395, 000396)

ADR-0082 As built S1f decides it; here what it changes of the sales
documents. An item of a quotation, a sales order or an order change's new
items may name a material (`material_id`); its `item_key` is then the
material's number, so §10's price records, §11's discounts, §12's scales,
ADR-0068's obligations, ADR-0075's segments and the analytics read it by
key unchanged, and no price record names a material. Its description is
the material's unless the item gives one. The quantity's unit is one of
the material's and converts to its base unit exactly; the converted
quantity is not stored. The order from a quotation takes its items'
materials, an order change keeps a kept item's (the column is not among
the application's grants), and a billing document's item answers its
order item's. Delivery confirmations, returns and credit memo requests
name the item by its key, as before.

**S2a, S2b1** (ADR-0083, lane ship, 2026-11-19): an order item of a material
kept in stock is delivered by an outbound delivery's goods issue, not
confirmed by hand (422 `sales.delivery_by_goods_issue`); the goods issue
writes the order's delivery, naming the outbound delivery and its material
document, each item with its cost. What outbound deliveries hold of an
item (`in_delivery_quantity`) is open to no other delivery, and an order
change, an item's removal and the order's cancellation are refused below
or while it holds it.

### The emirate on a sales item (review:batch84; migration 000420)

A UAE company sells through sales orders under its standard-rated code
`S5`, whose component levies each line's emirate (ADR-0049 §7: one code
for every emirate, the VAT 201's boxes 1a-1g), so its billing documents
post and E2 renders them (ADR-0061 As built E2, Gaps found, closed).
- An item of a quotation, a sales order, an order change's new items or
  a captured order (the request's, for every item, as its `tax_code` is)
  names `tax_jurisdiction` (ISO 3166-2, `AE-DU`), held to its tax code by
  the ledger's rule (`ledger.TaxCode.RefuseItemJurisdiction`, which
  receivables' customer invoice items now share; ADR-0063 As built, the
  emirate on the item): required with a code whose component levies its
  lines' subdivision (422 `sales.tax_jurisdiction_required`), a
  subdivision of the component's country and, where the component lists
  the subdivisions it accepts (the emirate guard), one of them; refused
  with any other code or none (422 `sales.tax_jurisdiction_not_levied`).
  Both name `items[i].tax_jurisdiction` (`new_items[i]…` for an order
  change, `tax_jurisdiction` for a capture); the contract's pattern
  refuses another form, 400 `request.invalid_body`.
  `sales.tax_jurisdiction_not_supported` is gone with the refusal it
  named.
- Migration 000420: `sales.quotation_item.tax_jurisdiction` and
  `sales.sales_order_item.tax_jurisdiction`, nullable, only with a tax
  code and in the form of a subdivision's code
  (`quotation_item_tax_jurisdiction`,
  `sales_order_item_tax_jurisdiction`; `TestSalesItemJurisdictionRules`).
  An order item keeps it as it keeps its tax code (the column is not
  among the application's grants, 000355); an order from a quotation
  takes its items', an order change keeps a kept item's and checks it
  again on the order's date, and a billing document's and a credit memo
  request's items read it from the order item.
- Billing: `createBillingDocument` holds each item's jurisdiction to its
  code again on the billing date, the configuration having possibly
  changed since the order's (422 `sales.order_item_not_billable` naming
  the order and its item). Posting enters the customer invoice's items
  with it, so the item's revenue line and its tax line in the ledger name
  the emirate and the VAT 201 reads the sale there; a credit memo
  request's credit memo names the order item's, a cancellation's credit
  memo the cancelled invoice's item's.
- **Decided by default:** (1) the jurisdiction is entered on the item,
  not defaulted from an address. The lane brief asked for a default from
  the ship-to address (ADR-0049's calculator port names one); no ship-to
  address exists (a partner's address purposes are legal, remit_to,
  order_from and ship_from), and ADR-0049 §11 As built, signed off on
  2026-11-09, reads boxes 1a-1g by the emirate of the fixed establishment
  that made the supply, which whoever posts it states; ADR-0063 As built
  (decided by default 2) entered it on a customer invoice's item for that
  reason. A default from the customer's address would report a sale in
  the customer's emirate. Which emirate a sales item defaults to, if any,
  is a question for the tax specialist and the product owner. (Answered
  by the product owner on 2026-11-21: the seller's emirate, the plant's
  for a stock item, else the company's establishment; ADR-0063 As built,
  the emirate's default on a sales item.) (2) One
  jurisdiction per item, as on a customer invoice: the order has no
  header default. (3) The events carry totals, not items (§9), so none
  names the jurisdiction.
- Rolling upgrade (06 §6.4): 000420 is additive. An instance of the
  previous release still refuses such a code at entry (422
  `sales.tax_jurisdiction_not_supported`), shows no `tax_jurisdiction`,
  and would bill an order item of such a code only for receivables to
  refuse the posting (422 `receivables.tax_jurisdiction_required`):
  nothing posts without its emirate. The down migration drops the
  columns; a posted billing document keeps its jurisdictions on its
  customer invoice and journal lines.
- Tests: `TestSalesItemJurisdiction`, `TestOrderChangeKeepsJurisdiction`,
  `TestCaptureOrderJurisdiction`, `TestBillingJurisdictionRechecked`,
  `TestQuotationRefusals`, `TestCaptureOrderRefusals` (sales);
  `TestSalesItemJurisdictionRules` (db). Walkthrough step 148,
  `step_einvoice_billing`: Sally orders desks for step 145's Dubai
  customer under S5, refused without its emirate and ordered with AE-DU;
  the delivery is billed and posted, the customer invoice's item and its
  entry's revenue and tax lines naming AE-DU, and the invoice renders as
  a valid PINT AE tax invoice 380.

**An order from a quotation checks its items again** (lane salesfix,
batch 92; leaf src review:batch85). `fromQuotation` copied the
quotation's items as they were checked on the quotation's date, so an
order made later could carry an account no longer postable, a tax code
without a rate that day or an emirate its code no longer levies, found
only when the order was billed. `createSalesOrder` with `quotation_id`
now holds each item, on the order's date, to the rules an item entered
directly meets there (§4; `itemCheck`'s account and output tax code, and
the jurisdiction rule), through the check billing uses on the billing
date (`recheck`, shared by `billableOn` and `orderableOn`). An item that
fails refuses the order, 422 `sales.quotation_item_not_orderable` naming
`quotation_id`, with the item, the date and the reason in the message;
nothing is written and the quotation stays accepted, ordered once the
configuration allows it. Decided by default: (1) a refusal rather than an
order with the failing item corrected or left out: SAP's copy control
from a quotation (VA01 with reference) copies the items and runs the
order's own checks on them, so an item that fails is the user's to fix in
the quotation's master data (from memory, for the specialist); (2) prices
and emirates stay as offered (a quotation keeps its emirates; the
emirate on a sales item above): an item that names no emirate where its
code now levies one is refused, not defaulted from the order's plant; (3)
the item's material, unit and quantity are not checked again: the leaf
names the account, tax code and jurisdiction, and a material's status
since is the delivery's and the availability check's concern (S2j).
Tests: `TestOrderFromQuotationRechecked` (sales), reproducing the stale
check first.

### T78f An order item's undelivered rest rejected with a reason (migration 000541)

`docs/design/plan-breadth-week2.md` §T78b, Later ("cancelling an order
with deliveries (a reason for rejection per item)"), taken in the depth
phase (lane itemreject, batch 108S). SAP's VA02, where an item's reason
for rejection (VBAP-ABGRU, reasons in TVAG) closes what is left of it, is
the reference (from memory, for the specialist).

- `internal/sales/rejection.go` (`rejectItems`, `toReject`,
  `rejectable`, `rejected`, `writeRejected`, `rejectedDetail`,
  `Order.Complete`); `order_change.go`'s `change`, `writeChange`,
  `planItems` and `quantityChanged` take them; `billing.go`'s
  `OrderItem.valueOf` is the one rule for what a quantity of an item is
  worth, which `billable` and a rejection share (since batch 106F it
  calls `money.Share`, which the analytics' open order value takes
  through `money.Remainder`: one rule, ADR-0044 As built, open orders);
  the configuration's
  `sales.rejection_reasons` (`internal/config/sales.go`, checked as
  movement reasons are by `validator.reason`, never removed once
  activated, `SalesTransitions`; tier 2, a description tier 1).
- Migration 000541: `sales.sales_order_item.rejected_in_change`,
  `rejected_quantity`, `rejection_reason_code` and `rejection_reason`
  with their rules (03-data-model §3.29). Schema tests in
  `db/sales_item_rejection_test.go`.
- `POST /v1/sales-orders/{id}:change` takes `rejected_items` (each an
  item named once and not also changed or removed,
  `sales.item_repeated`; known, `sales.unknown_order_item`; not removed,
  `sales.order_item_removed`; not rejected already,
  `sales.order_item_rejected`; with something delivered, something open,
  nothing in an outbound delivery and a delivered part worth at least a
  minor unit, `sales.order_item_not_rejectable`; a configured reason,
  `sales.unknown_rejection_reason`). The item keeps what is delivered as
  its `quantity` and the value of that as its `net_amount`, and shows
  `rejected_quantity`, `rejection_reason_code`, `rejection_reason` and
  `rejected_in_change`; the change lists it `rejected` with its reason;
  the audit record lists the rejections; a rejected item is not changed
  or removed again (422 `sales.order_item_rejected` naming
  `items[i].item_no` or `removed_items[i]`). The
  order shows `complete`: confirmed, and each item that stands delivered
  as far as it is ordered.
- Nothing has a rule of its own for the rejected rest: it leaves the
  item's quantity and value as a lower quantity does, so delivery and
  billing take what stays ordered (a billing document bills the delivered
  part at the value the item keeps, to the minor unit), the customer's
  credit exposure and the liquidity forecast (`openOrdersOf`: net value
  less what is posted) leave it out, the availability check cuts the
  item's confirmation to what is delivered (`quantityChanged`), MRP's
  demand reads the lower quantity, the analytics extract's sales lines
  the lower net value, and the revenue contract follows the lower net
  value (ADR-0068 As built T81e).
- Walkthrough step 121 (`step_sales_order_items`, `rejected_rest`): Ada
  configures two reasons through a governed change (tier 2, Priya
  approves); the order's brackets and 80 of its 120 anchors are
  delivered; Sally rejects the anchors' rest for `PRICE`: the item keeps
  80 at 40.00, the order is complete at 1360.00 and takes no more
  anchors; the contract follows, 1295.24 and 64.76 allocated; Ruth bills
  1360.00 and nothing is left to bill.
- **Decided by default:** (1) a rejection is a change of the order
  (`rejected_items` of `changeSalesOrder`, If-Match, kept, audited,
  published as SalesOrderChanged), as SAP sets the reason in VA02; people
  only, as every change (`x-agent: false`; the demand agent's never list
  names `changeSalesOrder`); (2) the rest leaves the item's quantity and
  net value, what was ordered being `quantity` and `rejected_quantity`
  together, so every reader follows by the rule a lower quantity follows
  and none gains one of its own; SAP keeps the ordered quantity and
  leaves the rejected item out by its status (from memory); (3) only an
  item with something delivered is rejected: one with nothing delivered
  is removed (T78e), one delivered in full has nothing open; (4) not
  while an outbound delivery holds part of it: its goods issue would
  deliver beyond what the item keeps, so the delivery is issued or closed
  short first; (5) something billed does not stop it, since what is
  billed is at most what is delivered, which stays; (6) a delivered part
  worth less than a minor unit is refused, since an item's net value is
  above zero; (7) the reasons are the tenant's, as SAP's are the client's,
  not a company's; the item keeps the reason's description as it was, so
  an order's read reads no configuration; (8) `complete` is read from the
  items, not a status of its own, so nothing that reads `confirmed`
  changes; (9) a goods issue reversed after a rejection makes the
  reversed quantity open again within what stays ordered, as a reversal
  does today, to deliver again; (10) withdrawing a rejection is not built
  (remainder): it would raise the quantity of an item that may be billed,
  which a change refuses today, and needs the availability check for the
  rest again; (11) an order blocked for credit is rejected as any change,
  its value falling: nothing new is checked (rejecting the rest of a
  blocked order with deliveries as the credit manager's decision stays in
  the credit block variants' leaf).
- **Batch 108S's integration** (cross-lane checks): with S2j5's kept
  promise (batch 107S) a rejection cuts the item's confirmation as a
  lower quantity does, its later schedule line first, and promises
  nothing for the rejected rest, which the planning run's demand
  (`PlantRequirementsDue`, which S2n3's plan consumption reads too) no
  longer holds (`TestRejectionCutsTheLaterLineFirst`, internal/shipping);
  the revenue contract of an active contract follows a rejection as a
  lower quantity (`TestContractFollowsRejectedRest`, internal/revenue).
  A confirmed order without a plant refuses a rejection of a stock item's
  rest as it refuses a lower quantity (422 `sales.plant_required`,
  pre-existing; tracker leaf, src review:batch108). With batch 105F's
  credit block worklist and rejection (T77e, T77f): an order blocked again
  by a raise after a delivery can have an item's rest rejected; it stays
  blocked, as a lower value leaves a block as it is, and the worklist
  still shows the gross value its block recorded; rejecting the blocked
  order is refused as its cancellation is, something of it being
  delivered (409 `sales.order_delivered`)
  (`TestRejectedRestOfABlockedOrder`, internal/sales).

### T78g The rejection of an item's rest withdrawn (migration 000550)

`docs/design/plan-breadth-week2.md` §T78b, Later ("withdrawing a
rejection of an item's rest", the remainder of T78f's decision 10),
taken in the depth phase (lane unreject, batch 110S). SAP's VA02, where
an item's reason for rejection is cleared and the item is open again, is
the reference (from memory, for the specialist).

- `internal/sales/rejection_withdrawal.go` (`WithdrawRejection`,
  `withdrawable`, `rejectionOf`, `withdrawnItem`, `writeWithdrawn`,
  `withdrawnDetail`, `rejectionWithdrawn`); `order_change.go`'s
  `ChangeOrder` is split into `change`, `valued` (the net value and the
  credit check of an increase) and `keep` (the plant rule, the kept
  change, the availability check again, the audit and the event), which
  the withdrawal shares; `quantityChanged` counts a withdrawal as a
  quantity changed; `rejectionStands` is what "rejected" means to a
  change, a removal and a rejection (`planItems`, `removeItems`,
  `toReject`).
- Migration 000550: `sales.sales_order_item.rejection_withdrawn_in_change`,
  `rejection_withdrawn_at`, `rejection_withdrawn_by`,
  `rejection_withdrawn_by_name` and `rejection_withdrawal_reason` with
  their rules (03-data-model §3.29). Schema tests in
  `db/sales_item_rejection_withdrawal_test.go`.
- `POST /v1/sales-orders/{id}:withdrawItemRejection`
  (`withdrawSalesOrderItemRejection`; `item_no`, a required `reason`;
  If-Match; `sales.order.write`, the permission a rejection takes): the
  item named (`sales.unknown_order_item`), not removed
  (`sales.order_item_removed`), with its rest rejected
  (`sales.order_item_not_rejected`) and the rejection not withdrawn
  (`sales.order_item_rejection_withdrawn`), of an order not cancelled
  (`sales.invalid_status`), takes back the quantity and the net value the
  rejecting change kept as before; the order's `complete` follows; the
  change is listed `rejection_withdrawn`; audited as
  `sales.sales_order.withdraw_item_rejection` with the rejections it
  withdrew; published as SalesOrderChanged with the net value after,
  and SalesOrderCreditBlocked when the credit check blocks the order
  again. The item shows the withdrawal beside the rejection, which stays.
  A withdrawn item's rest is not rejected again (422
  `sales.order_item_rejection_withdrawn` naming
  `rejected_items[i].item_no`).
- Tests: `TestOrderItemRejectionWithdrawn`,
  `TestOrderItemRejectionWithdrawalRefused`,
  `TestRejectionWithdrawalChecksCredit`, `TestWithdrawnItemChangesAsAnyOther`,
  `TestRejectionWithdrawalConstraint`,
  `TestOrderItemRejectionWithdrawalFailures` (internal/sales),
  `TestWithdrawnRejectionChecksTheRestOnly` (internal/shipping),
  `TestContractFollowsWithdrawnRejection` (internal/revenue),
  `TestSalesOrderItemRejectionWithdrawalRules`,
  `TestSalesOrderItemRejectionWithdrawalRevert` (db).
- Walkthrough step 121 (`step_sales_order_items`, `rejection_withdrawn`):
  after Ruth's billing, Sally withdraws the anchors' rejection: the item
  has its 120 at 60.00 again, the order 1380.00 and is no longer
  complete; the change reads `rejection_withdrawn` 80 > 120, 40.00 >
  60.00; a second withdrawal is refused.
- **Decided by default:** (1) the withdrawal is an operation of its own,
  not a field of `changeSalesOrder`: one item, a required reason, its own
  audit action and never-list entry (the demand agent's;
  `RefusalsAudited` audits its refusals), while it is kept, numbered,
  versioned and published as every change is (`keep`), so the change
  history shows the rejection and its withdrawal in order; (2) the
  quantity and the net value given back are those the rejecting change's
  entry kept as before (`quantity_before`, `net_amount_before`;
  `sales.sales_order_change` is insert-only), never the item's quantity
  plus its rest or a price determined again: what the record holds,
  which nothing can move; (3) "an item changed since the rejection in a
  way that makes the old figures wrong" is an item whose quantity, net
  value, unit price or price unit is not what the rejecting change left
  it (`quantity_after`, `net_amount_after`, `unit_price_after`,
  `price_unit_after`): the database's rule
  (`sales_order_item_rejection_withdrawn_figures`) refuses its
  withdrawal, answered as 409 `sales.order_item_changed_since_rejection`.
  The item rule fixes a rejected item's quantity and price
  (`sales_order_item_rejected_fixed`), so through the application this
  is a guard only. What moves after a rejection, its delivered, billed and
  returned quantities (a goods issue reversed, a billing document
  cancelled, a return), leaves the ordered figures right and does not
  stop a withdrawal; (4) something billed does not stop it, as it does not
  stop a rejection: a billing document values what is delivered at the
  item's net value × delivered ÷ ordered (`valueOf`), which is the same
  share of the same value before and after (the rejection kept that
  share as the net value), so the billed part keeps its value and the
  rest is billed at the remainder (the test bills 60.00 after 40.00 of
  100.00); (5) an order `complete` only by the rejected rest is not
  refused: `complete` is read from the items (T78f decision 8), so a
  withdrawal is what makes it open again, as SAP's overall status reopens
  when the reason is cleared (from memory). A rejected item's order cannot
  be cancelled or rejected as a whole, something of it being delivered,
  and a cancelled one is refused as every change (409
  `sales.invalid_status`); (6) the rejection stays on the item as it was
  made, with the withdrawal beside it (the change, who by id and by name
  as it was then, as a cancellation keeps its canceller's, when and why);
  both stay as they were made, so a withdrawn item's rest is not rejected
  again (Later: it needs the rejections of an item as a list). A
  withdrawn item with something billed keeps its quantity until that
  billing is cancelled, as any billed item does
  (`TestWithdrawnItemChangesAsAnyOther`); (7) the
  returned quantity is a raise to the existing rules, with nothing of its
  own: the credit check of an increase (an order no longer within the
  limit is blocked again, `TestRejectionWithdrawalChecksCredit`), the
  plant rule and the availability check of a raised quantity, which
  keeps what the item had confirmed and checks only the quantity it takes
  back (S2j5, `TestWithdrawnRejectionChecksTheRestOnly`); the revenue
  contract follows the higher value (`TestContractFollowsWithdrawnRejection`);
  (8) no new event: SalesOrderChanged carries the net value after, as it
  carries a rejection's; (9) people only (`x-agent: false`).
- Later (remainder of the leaf): a rejection changed (another reason), a
  partial withdrawal, a rest rejected again after its rejection was
  withdrawn. Checking credit again when a value drops is a product owner
  question (2 December 2026), not built: its own later slice (tracker
  leaf, po:2026-12-02).
- **Integration (batch 110S).** The rejection (`rejected`) and the
  withdrawal (`withdrawnItem`) build their change entries with T78a2's
  `changedRecord` (`items.go`), setting only their kind and, for the
  rejection, its reason, so an order change, a rejection, a withdrawal
  and a quotation revision keep their items in one shape
  (`TestWithdrawnRejectionOnARevisedQuotationsOrder`, on an order made
  from a revised quotation, its items numbered from 1). A withdrawal is
  allowed while an outbound delivery of the item is open (a goods issue
  reversed after the rejection, the rest delivered again): it raises the
  quantity, as a raise is allowed with a delivery open, whereas a
  rejection lowers it below what a delivery holds and so waits for it
  (`TestWithdrawalWithAnOpenDelivery`); that delivery cancelled (S2b7)
  gives its quantity back to the order through `giveBack`, and a
  cancelled delivery is not open. An order still blocked for
  credit stays blocked when a withdrawal raises it, with the block it
  recorded; one whose block was released is checked for the increase and
  blocked again (`TestWithdrawalOfABlockedOrReleasedOrder`).
  A withdrawn rejection puts the rest back into the open order value and
  the backlog (T91c), which read the order again on the
  SalesOrderChanged the withdrawal publishes; `valueOf` stays on
  `money.Share` (`TestOpenOrdersAfterAWithdrawnRejection`).
- **Personal data (batch 110S integration).** The withdrawer's name as
  named then, `sales_order_item.rejection_withdrawn_by_name`, is an entry
  of the personal data inventory (ADR-0079 §9, `internal/records`),
  counted for the principal it names (`rejection_withdrawn_by`), as an
  order's canceller's and credit releaser's are; records'
  `TestInventoryCoversTheDatabase` refused the batch's ship gate without
  it, and `TestPersonalDataSubjectOfSalesNames` counts it. No deletion
  run blanks a principal's name (T100c blanks business partners'), so it
  stays with the item. The withdrawal's reason is free text kept with the
  item, as the rejection's is, and is no entry.

### T78a2 A quotation revised while it is open (migration 000551)

`docs/design/plan-breadth-week2.md` §T78a, Later ("changing a quotation
and its versions"), taken in the depth phase (lane quotechange, batch
110S). SAP's VA22, which changes a quotation in place and keeps each
change as a change document, is the reference (from memory, for the
specialist). §2's "a quotation is not changed" now reads: not changed
once answered.

- `internal/sales/quotation_revision.go` (`ReviseQuotation`, `revise`,
  `reviseItems`, `quotationPlans`, `addQuotationItems`, `writeRevision`,
  `renumbered`) and `quotation_revision_api.go` (`ChangeQuotation`,
  `ListQuotationRevisions`). Shared with the order's change, moved to
  `items.go` rather than copied: `keptCheck` (the item check of a change,
  which `order_items.go`'s `changeCheck` now calls), `repriceItems` (the
  update of repriced items, which `order_change.go`'s `updateItems` now
  calls) and `itemsJSONWhere` (`itemsJSON` with a condition). `orders.go`'s
  `fromQuotation` copies `renumbered(q.Items)`; the change records
  `changedRecord`, `removedRecord`, `addedRecord` and the add loop
  `priceAdded` are shared with the order's change in `items.go` too; `quotations.go`'s
  `openQuotation` says what is refused, `validOn` is `stillValid`'s rule
  on a given day, and `recordQuotation` takes the action's audit detail.
- Migration 000551: `sales.quotation.revision` (1 as made),
  `sales.quotation_revision` and `sales.quotation_item.removed_in_revision`
  with their rules (03-data-model §3.29): the quotation's change rule
  admits a revision with its row kept, the items' rules an item changed,
  removed or added only with the open quotation's next revision kept.
  Schema tests in `db/sales_quotation_revision_test.go`; two cases of
  `TestQuotationRules` now fail on the rules rather than the grants.
- `POST /v1/quotations/{id}:change` (`If-Match`, idempotent, human-only,
  `sales.quotation.write`): `items` (a new quantity in the item's unit),
  `new_items`, `removed_items`, `valid_until` and an optional `reason`;
  `GET /v1/quotations/{id}/revisions` (`sales.quotation.read`, paged by
  `revision`); `Quotation.revision`; `QuotationChanged.revision`
  (additive, not required). Refusals: 409 `sales.invalid_status` (not
  open), `sales.quotation_expired` (past its validity on the company's
  date); 422 `sales.unknown_quotation_item` (an item the quotation does
  not have, or no longer has), `sales.item_repeated`,
  `sales.unit_mismatch`, `sales.invalid_validity`,
  `sales.items_required` (none left), `sales.too_many_items`,
  `sales.nothing_changed`, and the item check's own, an added item's
  naming `new_items[i]`.
- Walkthrough step 62 (`step_quotation`): after Northwind accepts the
  first quotation, Sally makes a second one for 40 brackets and revises
  it to 60 and a week more: revision 2, version 2, net 750.00, the
  revision listed with item 1 changed from 40 to 60 and 500.00 to 750.00
  and its validity before and after; the accepted quotation's revision is
  refused (409 `sales.invalid_status`) and it stays as it was.
- **Decided by default:** (1) a revision changes the quotation in place
  and keeps what it changed, before and after, in a sales order change's
  shape, as an order change does (T78d, T78e), rather than a copy of the
  whole quotation per version: the quotation read is the current
  version, the revisions are its history; (2) it is called a revision
  and numbered from 2, the quotation as made being revision 1, because
  `version` is already the concurrency version, which an answer moves
  too; (3) the revisions are a list of their own
  (`listQuotationRevisions`), as an order's changes are, not embedded in
  the read, whose size it would leave unbounded; (4) only an open
  quotation still valid on the company's date is revised: one past its
  validity is made again, as §2 has it for its acceptance, so its
  validity is not moved after the fact; (5) a changed item is priced
  again on the quotation's own date, the date its prices were determined
  on, as an order change prices on the order's date: an entered price
  stays entered, a price from the records is determined again with the
  scale its new quantity reaches; an item not named keeps its price; (6)
  what a revision changes is what the plan names: quantities, items added
  and removed, and the validity; a new price entered on an item, the
  customer and the currency are not (remainder for the price; a quotation
  for another customer or currency is made again); (7) a quotation has no
  requested delivery date (§2), so none is changed: a requested date on
  the quotation is remainder, as the order takes its own at creation; (8)
  a removed item stays, marked with its revision, out of the quotation's
  items and net value, as the application deletes nothing (000011);
  unlike an order's removed item, which an order shows, the quotation
  shows only what it offers, since that is what an order copies, and the
  revision keeps what the item was: what it named (description, item key,
  material) with its quantity, price and value; (9) an added item is numbered after
  the highest, removed ones included, so a number names one item for
  good; (10) an order from the accepted quotation copies its items as
  they stand, numbered from 1, since an order's items are numbered
  without a gap (`addItems`); the quotation's item numbers are not kept on
  the order (an order item's reference to its quotation item is
  remainder); (11) the customer is not checked again, as an order change
  does not; (12) people only (`x-agent: false`): no agent writes
  quotations and no never list names a quotation write, so none changes;
  (13) the reason is optional, as an order change's.
- **Integration (batch 110S).** A revision names who made it by id and
  by name as it was then (`created_by_name`, `sales.quotation_revision`
  in 000551), so a consumer of the revisions list needs no call per
  revision (review:batch110, round 1). A revision's items and an order's
  change entries are built by the same record helpers (`items.go`).
- **Personal data (batch 110S integration).** `created_by_name` is an
  entry of the personal data inventory (ADR-0079 §9, `internal/records`),
  counted for the principal it names (`created_by`), as the order's names
  are (`TestPersonalDataSubjectOfSalesNames`); no deletion run blanks a
  principal's name, so it stays with the revision, which never changes.
  A revision's items hold numbers, quantities and amounts, no name, and
  its reason is free text, as an order change's is: neither is an entry.

### V265 Fixed-amount conditions (migration 000609)
The product owner's approved list of 2026-12-02 (V265, "fixed-amount
conditions (e.g. a flat fee)"), started on 2026-12-20. A condition type
may now be of kind `discount_amount` or `surcharge_amount`: a fixed
amount an item of the item key takes off its value or adds to it once,
whatever its quantity (SAP's calculation type B, "fixed amount", of a
condition type with the plus/minus sign negative or positive; from
memory, for the specialist list).
- `internal/config/pricing.go`: the two kinds (`ConditionDiscountAmount`,
  `ConditionSurchargeAmount`, `FixedAmount`); the procedure's rules are
  unchanged (a price first, no second price, each type once), so a fixed
  amount may stand at any step after the price, before or after the
  percentage discounts. A type keeps its kind once activated
  (`PricingTransitions`), as before.
- `internal/sales/prices.go`: a record of a fixed-amount type gives
  `amount` (a Money, more than zero, in a known currency) and nothing of
  a price or a discount (`ratesGiven`, `fixedRate`); `Price.Kind` reads a
  fixed amount's kind from its type in the configuration, which never
  removes a type or changes its kind. `scales.go` refuses a scale on a
  fixed amount. `pricing.go`: `conditioned` applies a fixed-amount step
  through `fixedAmount` (the record found by the access of §13 in the
  document's currency, `validRecord`), its amount negative for a
  discount; the net value is summed with `money.Sum` and refused at the
  first step that leaves it at nothing or less (422
  `sales.amount_not_positive`, the field as before), so no percentage is
  ever taken of a value of nothing or less. `Condition` keeps the
  record's amount as `fixed_amount`.
- Migration 000609: `amount` on `sales.price` (`price_amount_positive`);
  `price_or_percent` rewritten for the three shapes (a price, a
  discount, a fixed amount: a type, a currency and an amount);
  `price_amount_unscaled`; `price_by_amount`. Down is refused while a
  fixed amount is recorded (`price_fixed_amounts_kept`): records are
  never deleted, and the previous version would read one as a price
  without a price (review round 2). Schema tests in
  `db/sales_price_fixed_amount_test.go`.
- Contract: `SalesPriceCreate.amount`, `SalesPrice.amount`,
  `SalesCondition.fixed_amount`, the kinds `discount_amount` and
  `surcharge_amount` in the open enumerations; `SalesPriceChanged`
  gains `amount` (optional, ADR-0041), as does the audit record
  `sales.price.create`. No new operation, permission or problem code.
- Refusals, each naming the request's field: a fixed amount without an
  amount or with a unit, a price, a price unit or a percent, and a price
  or a discount with an amount, 422 `sales.price_or_percent`; an amount
  of nothing or less `sales.amount_not_positive` (`amount.amount`); an
  unknown currency `sales.unknown_currency` (`amount.currency`); a scale
  `sales.invalid_scale` (`scale_basis`).
- Walkthrough `step_fixed_amounts` (step 181): Ada adds KF00 (fixed
  discount) and ZHND (handling fee) after K007 through a tier-2 change;
  Paula records the flange at 40.00 CAD, Northwind's 25.00 off and a
  general fee of 7.50; a fixed amount with a percent and one of 0.00 are
  refused; Sally's 10 flanges for Northwind are 400.00 - 25.00 + 7.50 =
  382.50, 40 flanges 1600.00 - 25.00 + 7.50, and Contoso's 10 take the
  fee alone, 407.50.
- **Decided by default:** (1) a fixed amount applies once per item,
  whatever its quantity (calculation type B); an amount per unit of
  quantity (type C) stays later; (2) a fixed amount has no scale (the
  scales of §12 give a price or a percent per level); (3) a record in
  another currency than the document's does not count and nothing is
  converted (§10); (4) as a percentage discount, a fixed amount is
  applied only to an item priced from the price records: an entered
  price is the final net price (T80c); (5) a fixed amount is part of the
  item's net value, so billing bills it with the item, in proportion to
  the quantity billed (§9, `money.Share`), on the item's revenue account
  and with its tax code, as a discount is: a surcharge's own revenue
  account (SAP's account key) stays later; (6) an item whose value a
  step leaves at nothing or less is refused at that step, not at the
  end, though a later surcharge would bring it back above zero.

### V266 Header conditions (migration 000610)
The product owner's approved list of 2026-12-02 (V266, header
conditions: an order-level discount distributed to the items), started
on 2026-12-20. A condition type may be a header type (`header: true`,
kind `discount_percent` or `discount_amount`): it has no price records;
its rate is entered on a quotation or a sales order made directly
(`header_conditions`) and applied to the document's items (SAP's header
conditions with group condition off: a percentage passed to each item,
an absolute amount distributed by item net value; from memory, for the
specialist list).
- `internal/config/pricing.go`: `ConditionType.Header`; a header type is
  a discount; the header steps follow every item step of the procedure;
  whether a type is a header type never changes once activated
  (`PricingTransitions`).
- `internal/sales/header_conditions.go`: `headerConditions` checks the
  entered conditions against the procedure and orders them by it;
  `applyHeaders` applies them once the items are priced, in the
  procedure's order: a percentage to each item's value before it, rounded
  half away from zero (`money.Scale`), an amount shared out by the items'
  values before it, largest remainder first (`money.ShareOut`), so the
  shares add up to it exactly. Each item keeps its part as a condition
  marked `header`, so its net value, and the tax and revenue billing
  takes from it in proportion to the quantity billed (§9), stay exact in
  minor units. `reheaded` applies them again to an item a change prices
  again (order change, quotation revision): the percentage to its new
  value, and the share of the amount it took before; an added item takes
  the percentage alone. `conditioned` skips the header steps. A price
  record of a header type is refused.
- Migration 000610: `header_conditions` on `sales.quotation` and
  `sales.sales_order` (a list, as entered). Down is refused while a
  document holds header conditions (`header_conditions_kept`, review
  round 4). Schema tests in `db/sales_header_conditions_test.go`.
- Contract: `header_conditions` on `QuotationCreate`, `SalesOrderCreate`,
  `Quotation` and `SalesOrder` (`SalesHeaderConditionCreate`,
  `SalesHeaderCondition` with its `total` over the standing items),
  `SalesCondition.header`. New problem codes
  `sales.header_condition_unapplied` (createQuotation, createSalesOrder)
  and `sales.header_condition_type` (createSalesPrice). No new operation,
  permission or event field (the documents' events carry no items).
- Refusals, each naming the request's field: an unknown or non-header
  type `sales.unknown_condition_type`; a type twice
  `request.validation_failed`; the other kind's rate or none
  `sales.price_or_percent`; a percent out of range `sales.invalid_percent`;
  an amount in another currency `sales.currency_mismatch` or of nothing
  `sales.amount_not_positive`; a condition with no item priced from the
  price records `sales.header_condition_unapplied`; one that leaves an
  item at nothing or less `sales.amount_not_positive` naming
  `header_conditions[i]` (on a change, the item); header conditions with
  `quotation_id` `sales.quotation_or_items`.
- **Decided by default:** (1) header conditions apply only to items
  priced from the price records: an entered price is the final net price
  (T80c), as for item conditions and V265's fixed amounts; a header
  condition no item takes is refused rather than ignored; (2) an amount
  is shared by the items' net values before its step, largest remainder
  first, ties to the earlier item in item-number order, the rule
  `money.ShareOut` already applies to tax (ADR-0005); (3)
  the shares are fixed when the document is made: a changed item keeps
  its share, an added item takes none, a removed item's share goes
  with it and an item a change gives an entered price drops its header
  parts (T80c), so a change never moves an amount between items already
  billed or confirmed; the document shows each condition's `total`, the
  sum of its standing items' parts as priced (an item whose rest is
  rejected keeps its conditions as priced, as item conditions do, so the
  total moves with a rejection as the item's parts do, and back with its
  withdrawal: As built, the rejected rest's conditions), and a change
  that would take a total out of range is refused (`sales.amount_too_large`); (4) header conditions are entered when the document is made and
  are not changed afterwards (changing them on a document stays later);
  (5) header conditions are discounts only in this slice; header
  surcharges and freight are V272's.

### V275 Repricing a sales document (migration 000611)
The product owner's approved list of 2026-12-02 (V275, reprice a sales
document), started on 2026-12-20. A change of a quotation
(`changeQuotation`) or of a sales order (`changeSalesOrder`) with
`reprice` determines the document's prices again on the company's date
today, which becomes its pricing date (SAP's "update prices", pricing
type B on a new pricing date; from memory, for the specialist list).
- `internal/sales/reprice.go`: `repricedOn` is the pricing date a change
  leaves (today, never before the document's date, for a repricing; else
  the one kept); `pricedOn` the day items are priced on (the pricing
  date, else the document's date); `orderRepriced` and
  `quotationRepriced` add to the request an unchanged item change for
  each item priced from the price records that the change may price
  again and the request does not name, so it is priced exactly as a
  changed item is (`changedInput`, `itemCheck.item`, `reheaded`).
  `changeCheck` and `revise` price every change's items on `pricedOn`,
  which before V275 was the document's own date.
- Migration 000611: `pricing_date` on `sales.quotation` and
  `sales.sales_order`, null for the document's date, never before it
  (`quotation_pricing_date_check`, `sales_order_pricing_date_check`), and
  changed only with a kept revision or change, also in an update the
  documents' own rules allow otherwise, as an acceptance or a
  confirmation (triggers `quotation_pricing_date_kept` and
  `sales_order_pricing_date_kept`). Schema tests in
  `db/sales_pricing_date_test.go`.
- Contract: `reprice` on `QuotationChangeRequest` and
  `SalesOrderChangeRequest`; `pricing_date` on `Quotation` and
  `SalesOrder` (the document's date until a repricing). No new
  operation, problem code, permission or event field. The audit detail
  of a change or revision that moves the pricing date carries
  `repriced_on`; the change's items before and after are kept in the
  change or revision as for any change.
- **Decided by default:** (1) a repricing re-determines only items priced
  from the price records: an entered price is the final net price
  (T80c) and stays; (2) on an order it skips items removed, whose rest is
  rejected or of which something is billed, which a change refuses to
  price again, rather than refusing the whole repricing; (3) the new
  pricing date is the company's date today and every later change prices
  its items on it, so a later quantity change does not take back what a
  repricing gave (SAP keeps the pricing date on the document alike); the
  account, tax code and jurisdiction of an item priced again are checked
  on that day too, as on the document's date before; (4) an item a
  repricing prices that is refused (no price on the day, a material
  blocked) refuses the change naming `reprice`, since the request has no
  such item; (5) a repricing that moves neither a price nor the pricing
  date is refused as changing nothing (`sales.nothing_changed`); (6) an
  item priced again keeps its share of a header amount (V266 decision
  3); (7) an order made from a quotation keeps a null pricing date: its
  items as copied stand until a change prices them on the order's date,
  as before V275; (8) the change or revision a repricing keeps shows its
  items' prices before and after, and the pricing date it moved to is on
  the document and in the audit detail (`repriced_on`); the pricing date
  before and after on the change and revision records themselves stays
  later.

### The rejected rest's conditions (review:batch-pricing; migration 000612)
Found by lane pricing (20 Dec 2026) and fixed by lane prices2: an order
item whose undelivered rest a change rejects (T78f) kept what is
delivered as its quantity and the value of that as its net value, but
its conditions as priced, so they no longer added up to its net value,
as the contract says they do; a header condition's total and the
profitability report's discount (`segmentsSQL`, the price condition less
the net value) read those conditions.

- `internal/sales/rejection.go`: `OrderItem.rejected` gives the item
  `keptConditions(delivered)`: each condition's amount × delivered ÷
  ordered, the shares rounded together by largest remainder, ties to the
  earlier condition (`money.Allocate`), so they add up to `valueOf`, the
  net value kept, to the minor unit; rates (a unit price, a percent, a
  fixed amount, a scale level) stay as priced. The rejection's change
  entry keeps the conditions as priced (`ItemChange.ConditionsBefore`,
  `conditions_before` in `sales.sales_order_change.items`; not in the
  API), and a withdrawal (`withdrawnItem`) gives them back; an entry
  without it, a rejection made before this fix, leaves the conditions as
  they are, which then are the ones priced.
- Migration 000612: `sales.conditions_shared` and the item rule
  replaced, as 03-data-model §3.29 says: the rule goes by the change's
  entry, so an entry with `conditions_before` (which must be the item's
  conditions) takes the shares and a withdrawal gives them back, and one
  without, as the previous version keeps it, leaves the conditions as
  they are (review round 1); down refused while a rejection with shared
  conditions stands. Schema tests in
  `db/sales_rejected_rest_conditions_test.go`.
- **Decided by default:** (1) the conditions are shared in proportion to
  the quantity kept, the rule the net value already follows (`valueOf`,
  T78f), so a fixed amount is shared too rather than kept whole, as the
  net value it entered already is; (2) a header condition's total
  follows its items' parts and so drops with a rejection (V266 decision
  3 amended); (3) rejections made before the fix keep their conditions
  as priced: no migration rewrites them, and nothing posted changes,
  since billing posts net values, not conditions.

### V274 A list price converted into the document's currency (migration 000613)
The product owner's approved list of 2026-12-02 (V274, convert a list
price into the order's currency), started on 2026-12-20. An item of a
quotation or a sales order without a price entered, whose item key has
no record valid in the document's currency, takes the record valid in
the company's currency converted into the document's.
- **Rate type and day, settled by existing decisions:** the ledger's
  `average` rate (ADR-0005: a rate carries its type and validity date;
  ADR-0069 As built T82k: a foreign quotation is converted at the
  average rate valid on the document's day, as a posting finds it, in
  either direction, the reciprocal when only the reverse pair is
  recorded), valid on the day the item is priced: the document's pricing
  date (V275), else its date. No product owner or specialist decision
  was needed for either.
- `internal/sales/conversion.go`: `determined` tries the document's
  currency, then the company's (`recorded`), and `converted` converts the
  record's unit price once with `ledger.Conversion.Convert` (half away
  from zero to the document currency's minor unit); the item is then
  priced as if the converted price were the record's: quantity × price ÷
  price unit, then its discounts and fixed amounts. Without a rate the
  item is refused (422 `sales.no_exchange_rate`, `items[i].unit_price`);
  a converted price out of range is `sales.amount_too_large`. A repricing
  (V275) converts again on the new pricing date and keeps the new rate,
  also when the price comes out the same.
- Migration 000613: `price_conversion` on both item tables, as 03-data-model
  §3.29 says; down refused while an item keeps one
  (`price_conversions_kept`). Schema tests in
  `db/sales_price_conversion_test.go`.
- Contract: `price_conversion` on `SalesItem` (and so `SalesOrderItem`),
  schemas `SalesPriceConversion` and `SalesExchangeRate`; problem code
  `sales.no_exchange_rate` on `createQuotation`, `changeQuotation`,
  `createSalesOrder`, `captureSalesOrder` and `changeSalesOrder`. No new
  operation, permission or event field.
- **Decided by default:** (1) the record in the document's currency wins
  over a conversion, and only the company's currency is converted from:
  a record in a third currency is not, as no rule says which of several
  to take; (2) an order made from a quotation keeps the quotation's
  converted price and rate until a change prices the item again; (3)
  billing takes the order's prices as they are: the conversion is not
  repeated at the billing date.
- **For the specialist (a money rule, built provisionally, not decided):**
  (a) the unit price is converted and rounded once, and the item's value
  is then quantity × converted price ÷ price unit; converting the value
  instead (SAP keeps a condition's rate in the record's currency and
  converts its value, from memory, unverified) can differ by up to
  quantity × half a minor unit: the walkthrough's 10 × 4.99 CAD at 1.60
  CAD per CHF gives 31.20 CHF as built and 31.19 CHF by value. (b) A
  fixed amount or a discount scale by value recorded in the company's
  currency does not apply to a converted item (as for any record in
  another currency since V265), while a percentage discount does. Either
  answer changes `converted` and `conditioned` only; documents already
  priced keep their figures.

### V276 Mass price changes and price uploads (migration 000614)
The product owner's approved list of 2026-12-02 (V276, mass price
changes and price uploads: "yearly price updates touch thousands of
prices"), started on 2026-12-21. A pricing analyst records many price
records of a company at once, either changed from the records valid on a
day or loaded from a CSV file, previewed first and recorded in one
transaction as a **price batch**.
- **Settled by existing decisions:** records stay insert-only (§10): a
  mass change is new records valid from its day, which determination
  prefers by their later `valid_from`; items priced before keep their
  prices. Each record is checked exactly as `createSalesPrice` checks one
  (`checkPrice`, split out of `RecordPrice`), audited as
  `sales.price.create` and published as `SalesPriceChanged`, as the brief
  asks ("the outbox event the price records already publish"). The file
  follows every upload of the product (`csvupload.DefaultLimits`: UTF-8,
  1 MB, 5,000 rows, header in any order, `rows[N].column` field errors,
  at most 100, one wrong row writes nothing; ADR-0050 §8 As built V175,
  ADR-0051 §7). The preview is an operation of its own that writes
  nothing (`/preview`, as `previewRevaluation`, `previewDepreciationRun`),
  under the read permission with `x-autonomy: read`; the recording ones
  are human-only under `sales.price.write`, as every write of the context
  (§7).
- `internal/sales/price_batch.go` (`PriceChange`, `planChange`,
  `checkChange`, `changedRecords`, `change.changed`, `recordBatch`),
  `price_upload.go` (`planUpload`, `uploadRow`), `price_batch_api.go`;
  `prices.go`'s `RecordPrice` is now `checkPrice` then `insertPrice`, the
  latter naming the batch. A customer in a file is found by its number
  through the existing `CustomerFinder` port (order capture's). No new
  port or wiring. `internal/platform/fixture`'s `UploadPlan` now posts
  through a shared `PostForm`, which the sales tests use too.
- **Mass change.** Selects the company's records valid on `valid_from` of
  `condition_type` (none: the prices recorded without a type), a price's
  or a fixed amount's type (a percentage discount's or a header type's
  refused, 422 `sales.price_change_kind`), narrowed by `item_keys`,
  `customer_id`, `price_group` and `currency`, and of each key (item key,
  customer, price group, type, unit, currency) the one record a
  determination takes (latest `valid_from`, then the one recorded last),
  so a superseded record is never raised. Each becomes a record of the
  same key valid from the day until the request's `valid_to` or the
  record's own last day, its price (and a scaled price's levels' prices)
  or fixed amount changed by `percent` (times (100 + percent) / 100, half
  away from zero at the currency's minor unit, `money.Scale`) or by a
  signed `amount` in the records' currency. One change selects one
  condition type, so each source is the only candidate of its key and
  no two new records compete; they are recorded (with their audit
  records and events) in item order. Refusals: rate
  missing, doubled or zero `sales.price_change_rate`; percent at or below
  -100, above 1000 or of more than six decimals `sales.invalid_percent`;
  an amount's currency other than the filter's `sales.currency_mismatch`;
  nothing selected `sales.price_change_empty`; more than 5,000
  `sales.price_batch_too_large`; a new record that `checkPrice` refuses
  (a price at zero or less, a customer no longer sold to)
  `sales.price_change_invalid`, naming `prices[<id>].<field>`.
- **Upload.** Columns `item_key`, `valid_from` required; `valid_to`,
  `customer_number`, `price_group`, `condition_type`, `unit`,
  `unit_price`, `price_unit`, `percent`, `amount`, `currency` (of
  `unit_price` or `amount`). Records in the file's order. Refusal
  `sales.price_upload_invalid` (and `request.validation_failed` for the
  reason).
- Migration 000614: `sales.price_batch` and `batch_id` on `sales.price`,
  as 03-data-model §3.29 says; down refused while a batch is recorded
  (`price_batches_kept`). Schema tests in
  `db/sales_price_batch_test.go`. Migration 000611's down is now guarded
  too (`pricing_dates_kept`, review:batch-pricing), with
  `TestSalesPricingDateDown`.
- Contract: four operations, `previewSalesPriceChange`,
  `changeSalesPrices`, `previewSalesPriceUpload`, `uploadSalesPrices`;
  schemas `SalesPriceChangeCreate`, `SalesPriceUpload`,
  `SalesPriceBatchPreview`, `SalesPriceProposal`,
  `SalesPriceChangeSource`, `SalesPriceBatch`; `batch_id` on
  `SalesPrice`, the `listSalesPrices` filter `batch_id`, and the optional
  `batch_id` of `SalesPriceChanged`. No new permission.
- Walkthrough `step_price_batches` (step 185).
- **Decided by default:** (1) a batch answers 200 with its id, origin,
  reason and count, and its records are read by `listSalesPrices`
  `batch_id` (no read of a batch by id: the plan upload's precedent);
  (2) a retry is the platform's `Idempotency-Key` replay, no batch key,
  since records are added, never replaced; (3) an upload carries no
  scale (a scaled record is recorded alone); (4) a mass change does not
  change percentage discounts (a percent of a percent is not what a
  yearly increase means); (5) the bound of 5,000 records holds for a
  change as for a file; (6) a record whose customer can no longer be
  sold to refuses the change rather than being passed over silently.
  None is a money, tax or legal rule: the rounding is §11's.

### As built V306: a posted credit memo request's credit paid out (po:2026-12-02 · po:2026-12-20)

- `POST /v1/credit-memo-requests/{id}:refund` (`refundCreditMemoRequest`)
  pays the credit a posted request gave the customer out to it instead of
  leaving it to be cleared: the request's credit memo is refunded as
  `refundCustomerCreditMemo` (V015, ADR-0063 As built V015) refunds one,
  and the refund is answered. It is an entry point only, as the approved
  variant says: the refund, its hold on the memo's credit and its payment
  by a run are V011's.
- Sales reads receivables through the port `sales.Refunds`
  (`RefundCreditMemo`, `RefundAnswer`), wired to receivables' endpoints in
  `internal/app`; sales imports receivables' published types only, as the
  `Invoices` port already does.
- Decided by default: the request's version (`If-Match`) is the one the
  caller names; the request is not changed and stays `posted`. The
  permission is accounts receivable's `receivables.refund.request`, not
  the billing clerk's `sales.billing.post`: paying money out is
  receivables' act, so a tenant can keep posting a credit and paying it
  out apart (the walkthrough's Ruth holds both). A request not posted is refused (409 `sales.invalid_status`).
- Tests: sales' `TestCreditMemoRequestRefund`,
  `TestCreditMemoRequestRefundFailures`. Walkthrough step 191
  (`step_credit_memo_request_refund`).

### V277 Prices taken over from SAP at cutover (migration 000635)
The product owner's approved list of 2026-12-02 (V277, take prices over
from SAP at cutover), started on 2026-12-21 (po:2026-12-20). A migration
run takes SAP's sales condition records over as the company's price
records, in the extract-and-convert pattern of the customers (V235), the
material master (S2o) and the credit data (A008): the same run records,
quality gate, rehearsal first, load, external references and
reconciliation (docs/migration.md, Sales prices).
- **Settled by existing decisions:** records are recorded through V276's
  batches (`recordBatch`), each checked as `createSalesPrice` checks one
  (`checkPrice`), audited as `sales.price.create`, published as
  `SalesPriceChanged` with the batch's id, and the batch audited with its
  reason ("Migration run <id>: SAP's condition records"), so a take-over
  is listed by `listSalesPrices` `batch_id`. Records stay insert-only
  (§10); the item key of a material is its platform number (S1f1). A
  record the platform cannot hold is a quality warning naming the record
  and every reason, never guessed, as every migrated master's; a record
  the extract does not describe whole refuses the run.
- `internal/sap/prices.go` (A004, A005, A305, KONP, KONM, KONW,
  `ConditionKeys`, `filterPrices`); `internal/integration/prices.go`
  (`pricesOf`: the plan and its issues), `pricesload.go` (`l.prices`,
  last in the load order), `pricesreconcile.go`; the integration port
  `Prices` with integration's own types, adapted in
  `internal/app/prices.go` to `sales.PriceMigration` (integration does
  not import sales, as `creditMigration`); `sales.PriceMigration`
  (`TakeOver`, `Prices`) in `internal/sales/price_migration.go`.
- **What is taken over.** Access tables A004 (material), A005 (customer
  and material) and A305 (customer and material with release status) of
  application V, with each record's item (KONP); KONH is not read, since
  the access row carries the validity and the record number. The company
  is the one TVKO assigns the sales organization to; the condition type
  is the configuration's of the same code (`pricing.condition_types`,
  never mapped to another code); the kind of that type says what KONP must
  be: a price KRECH C, a rate above zero in KONWA per KPEIN (blank 1) of
  KMEIN, read in the extract's amount form; a percentage discount KRECH A,
  a negative rate in tenths of a percent of at most two decimals (KBETR
  −50.00 is 5 percent), less than 100 percent, read from an extract in
  internal form only: one in external form holds its percentages back
  (decided by default (7), until the specialist confirms the external
  form); a fixed
  discount KRECH B below zero, a surcharge KRECH B above zero, kept
  without its sign. Valid from DATAB until DATBI, open for 9999-12-31.
  The material is the one the run or an earlier one migrated
  (`MARA/<MATNR>`), the customer the partner of `KNA1/<KUNNR>`. Each
  record is kept as `KONP/<KNUMH>`; a later run skips it.
- **Left out silently:** an item flagged for deletion (KONP-LOEVM_KO) and
  a record valid until a day before the run's day in the company, which
  SAP no longer applies.
- **Held back (warning per record):** application other than V; a
  release status other than released (A305-KFRST); more than one item; a
  scale (KONM, KONW: the platform's scale is recorded by hand,
  §12); a condition type the configuration lacks or a header type; a
  calculation type, sign, currency, pricing unit or unit that does not
  fit the kind; a material not taken over; a customer this run's plan
  does not take over into the company (one an earlier run took over is
  planned again while the extract carries it), without sales data there,
  or blocked for posting there (KNB1-SPERR, KNA1-SPERR), which
  `checkPrice` would refuse; and records the platform would hold as one: the same company,
  material, customer, condition type, unit and currency from more than
  one sales area (a platform price is the company's) or valid from the
  same day.
- **Refused (error):** a record of no item, named by two access rows, of
  a sales organization TVKO does not assign, whose DATAB or DATBI is no
  date or DATBI before DATAB; an item listed twice. A record `checkPrice` refuses at the load
  (an earlier run's customer blocked on the platform since) refuses the
  load (422 `sales.price_takeover_invalid`, its fields named
  `KONP/<KNUMH>.<field>`, as an issue of the step `KONP <company code>`),
  and the run's load is rolled back as any refused record's is.
- **Reconciliation:** per company, "Prices" (count) and "Prices: records
  with differences", by condition record: material, customer, condition
  type, rate and validity, SAP's planned records against the records runs
  took over in the company. A record that expired after the load shows
  as a difference in a later reconciliation, SAP's side leaving it out.
- Migration 000635 widens `sales.price_batch.origin` to `sap`; its down is
  refused while a batch of origin sap is recorded
  (`sap_price_batches_kept`), with `TestSalesPriceBatchSAPDown` and the
  `TestDownsRevert` entry.
- Contract: no new operation. `MigrationRunReport.price_batches`
  (`MigrationPriceBatch`), `MigrationLoadedCounts.prices`, the extract
  counts `a004`, `a005`, `a305`, `konp`, `konm`, `konw`, `sap` added to
  `SalesPriceBatch.origin` (an open enumeration) and the `batch_id`
  descriptions; one new problem code, `sales.price_takeover_invalid`,
  listed with the price checks the load reaches on `startMigrationRun`.
  Event contract: `prices` in `MigrationLoadedCounts` of
  MigrationRunCompletedV1's summary (added within v1).
- Walkthrough: step 3 (`step_migrate`) extended: the go-live run takes
  the pilot's prices over; see `scripts/walkthrough.sh`.
- **Decided by default:** (1) one batch per company of the run (a batch
  belongs to one legal entity), and a company's records beyond 5,000 in
  further batches of the same run: the brief's "one batch per run" is
  kept per company, the bound of a batch being the database's; (2)
  records from more than one distribution channel of a key are held
  back, never one chosen; (3) a scaled record is held back rather than
  taken over without its scale; (4) a customer without sales data in the
  company is held back; (5) A304 and access tables by price group (KONDA)
  or other keys are not read: their records are not taken over and the
  extract does not carry them (listed for the SAP specialist); (6) the
  file extract alone carries the tables, as the customers'; (7)
  percentages of an extract in external form are held back.
- **For the SAP specialist** (stated from memory or a single source):
  KONP-KBETR keeps a percentage in tenths (SAP knowledge base article
  2131049, read 2026-12-21), and how an export in external form shows
  it; discounts are kept with a negative sign; KONW
  is the value scale as KONM the quantity scale; A305-KFRST blank is
  released and A, B, C are blocked or simulation only (leanx.eu's table
  pages, read 2026-12-21); which other access tables (A304, A007 by
  price group) a pilot uses.

### V259 Delivery blocks on sales orders (migration 000637)

Approved list V259 (product owner 2026-12-02, 2026-12-20; "later:
order-to-delivery variants", delivery blocks). SAP's VA01 and VA02 set
an order's header delivery block (VBAK-LIFSK) from the blocks configured
in TVLS, which keeps the order out of delivery until a person removes it
(from memory, for the specialist).

- `internal/sales/delivery_block.go` (`heldBlock`, `blockOf`,
  `deliveryBlock`, `notDeliveryBlocked`); `orders.go` (`Order`'s
  `DeliveryBlockCode` and `DeliveryBlock`, `OrderInput.DeliveryBlockCode`,
  `makeOrder` writes the block, `recordOrder` publishes it);
  `order_change.go` (`OrderChangeInput.DeliveryBlockSet` and
  `DeliveryBlockCode`, `changedBlock`, `writeChange` keeps the block
  before and after, `changeDetail` audits the block before);
  `deliveries.go` (`ConfirmDelivery`), `shipments.go` (`shippable` for
  `Ship`, and `Issue`) refuse a blocked order; `rejection.go`'s settings
  reader is `salesSettings`, shared. Configuration: `sales.delivery_blocks`
  (`internal/config/sales.go`, a code once with a description of 1 to 80
  characters, at most 100, never removed once activated, tier 2, a
  description tier 3, as `sales.rejection_reasons`).
- Migration 000637: `sales.sales_order.delivery_block_code` and
  `delivery_block`; `sales.sales_order_change.delivery_block_changed` and
  the block's code and description before and after; the trigger
  `sales_order_delivery_block_changed` (a block changes only with a kept
  change); `sales.record_delivery` refuses a blocked order's delivery as
  it refuses one blocked for credit; the index
  `sales_order_delivery_blocked` (03-data-model §3.29). Schema tests in
  `db/sales_delivery_block_test.go`; the down refuses while an order is
  blocked or a change changed a block.
- Contract, additive, no new operation: `delivery_block_code` on
  `createSalesOrder` and (nullable, `null` removes it) on
  `changeSalesOrder`; `SalesOrder.delivery_block_code` and
  `delivery_block`; `SalesOrderChange.delivery_block_changed` and the
  block before and after; `listSalesOrders?delivery_blocked=`;
  `SalesOrderChanged.delivery_block_code` (not required, ADR-0041).
  Refusals: 409 `sales.order_delivery_blocked` on
  `confirmSalesDelivery`, `createOutboundDelivery`,
  `postOutboundDeliveryGoodsIssue` and
  `postOutboundDeliveryPartialGoodsIssue`, naming the block; 422
  `sales.unknown_delivery_block` naming `delivery_block_code` on
  `createSalesOrder` and `changeSalesOrder`.
- Walkthrough `step_order_delivery_block`: Ada configures the blocks
  (tier 2, Priya approves); Sally takes an order awaiting prepayment
  blocked; its delivery is refused naming the block; the list finds it;
  Sally removes the block when the prepayment is in, the change keeping
  the block before; the delivery is confirmed.
- **Decided by default:** (1) a block on the order's header alone, as
  the item named ("delivery blocks on sales orders"); a block per item
  or schedule line (SAP's VBEP-LIFSP) is remainder; (2) set when the
  order is created or by a change, and removed by a change
  (`changeSalesOrder`), each kept as a numbered change with the block
  before and after, rather than operations of their own: the order's
  change is where its requested date and payment term change, and the
  item adds no operation; (3) under `sales.order.write`, the change's
  permission, with no permission of its own (see the question below);
  (4) what a block stops is what a credit block stops (T77b, S2a, S2b1):
  a delivery confirmed by hand, an outbound delivery, and the goods issue
  of an outbound delivery made before the block; not the order's
  confirmation, its credit or availability check, its change or
  cancellation, the picking of a delivery already made, nor billing what
  was delivered before (a billing block is another variant); (5) the
  blocks are configured, never removed once activated, since orders and
  their changes keep a block's code, and the order keeps the block's
  description as it was when set, as a rejection keeps its reason's
  (T78f); (6) a change naming the block the order already has, or none
  on an order without one, changes nothing (422 `sales.nothing_changed`
  when it is all the change does); (7) a draft may carry a block, and an
  order from a quotation may be created with one; order capture (T90a)
  sets none; (8) the database holds the rule for a delivery (the
  delivery's trigger) as it does for a credit block; an outbound
  delivery's assignment is refused by the application under the order's
  lock, as a credit block's is; (9) `SalesOrderChanged` carries the
  block after each change, so a warehouse or a shop following the event
  sees an order blocked or released without a new event type.
- **For the product owner:** whether removing a delivery block, in
  particular one set awaiting prepayment, needs a permission of its own
  apart from changing the order (as releasing a credit block does,
  `sales.order.credit_release`): a security posture question, built
  without one.

### V260 Partial delivery rules per customer (migration 000638)

Approved list V260 (product owner 2026-12-02, 2026-12-20; "later:
order-to-delivery variants", partial delivery rules and tolerances). SAP
keeps a customer's partial delivery rule per item in its sales area data
(KNVV-KZTLF), copied into the order's items, and the delivery takes no
less than it allows (from memory, for the specialist).

- `internal/sales/partial_delivery.go` (`PartialAllowed`, `PartialItem`,
  `partialRule`, `whole`, `wholeOpen`, `wholeIssue`, `wholeChange`);
  `sales_data.go` (`SalesData.Partial`, `SetUpSalesData` takes a rule,
  `SalesDataChange` and `salesDataAfter` for `ChangeSalesData`,
  `recordSalesData` audits and publishes the rule before and after);
  `orders.go` (`Order.Partial`; `makeOrder` writes the customer's rule
  in the company, `allowed` without sales data); `deliveries.go`
  (`ConfirmDelivery`), `shipments.go` (`Ship`, `Issue`) and
  `order_change.go` (one call of `wholeChange`) refuse what the rule
  does not allow; `sales_data_migration.go` sets up migrated sales data
  `allowed`.
- Migration 000638: `sales.customer_sales_data.partial_delivery` (granted
  to the application) and `sales.sales_order.partial_delivery` (not
  granted: an order keeps the rule it was created with), each `allowed`
  or `complete_item`, `allowed` by default (03-data-model §3.29). Schema
  tests in `db/sales_partial_delivery_test.go`; the down refuses while a
  rule other than `allowed` is held.
- Contract, additive, no new operation: `partial_delivery` on
  `createCustomerSalesData` and `updateCustomerSalesData` (whose
  `price_group` is no longer required: a merge patch changes either or
  both), on `CustomerSalesData` and on `SalesOrder`;
  `CustomerSalesDataChanged.partial_delivery` and
  `partial_delivery_before` (not required, ADR-0041). Refusals: 422
  `sales.unknown_partial_delivery` naming `partial_delivery`; 422
  `sales.partial_delivery_not_allowed` naming `items[i].quantity.value`
  on `confirmSalesDelivery`, `createOutboundDelivery` and
  `changeSalesOrder`; 409 `sales.partial_delivery_not_allowed` on
  `postOutboundDeliveryGoodsIssue` and
  `postOutboundDeliveryPartialGoodsIssue`.
- Walkthrough `step_order_partial_delivery`: Sally sets Contoso's rule to
  `complete_item` (an unknown rule refused); Contoso's order of an
  installation and two days of training takes it; a delivery of one day
  is refused, the installation alone is delivered, then both days; Sally
  sets the rule back to `allowed`, and the order keeps `complete_item`.
- **Decided by default:** (1) two rules, `allowed` (as before V260) and
  `complete_item` (each item in full in one delivery, items apart);
  SAP's complete delivery of the whole order (VBAK-AUTLF) is not built:
  here a service is delivered by a confirmation by hand and a stock item
  by an outbound delivery from one storage location, so no one document
  takes every item of a mixed order, and such an order could never be
  delivered (round 1 of the review); it is remainder with SAP's "one
  delivery, the rest closed" (KZTLF B); (2) the rule is the customer's in
  a company, on its sales data (ADR-0067 §13), and an order takes it when
  it is created and keeps it: a change of the customer's rule holds for
  its later orders; an order's own rule set when it is taken is
  remainder; (3) the rule is checked where a delivery is made: a
  delivery confirmed by hand and an outbound delivery take all of an
  item, none of it delivered or held before; an outbound delivery of
  what is open takes the items open in full and leaves the others; a
  goods issue issues all its delivery holds of each item at once (no
  partial goods issue, nothing picked short); an outbound delivery
  closed short or cancelled gives back what it held, as before, so the
  item is delivered whole later; (4) an item that cannot be delivered in
  full yet, because its availability check confirmed less or confirmed a
  part for a later day, waits: no delivery takes part of it; (5) a
  change does not alter the quantity of an item something of which is
  delivered or held, whose rest would be a second delivery; an added
  item is delivered on its own; (6) a draft and the order's confirmation
  are not checked; (7) the rule is held by the application under the
  order's lock: the database keeps the rule on the order fixed, not each
  delivery's quantities; (8) migrated sales data (V235) take `allowed`;
  SAP's rule is not read yet.
- **Not built, for the product owner:** the delivery tolerances (SAP's
  under- and over-delivery tolerances, KNVV-UNTTO and UEBTO). An
  over-delivery delivers and bills more than the order's quantity and
  net value, and an under-delivery within tolerance closes the item's
  rest, which the order's open value, the customer's credit exposure
  (credit `OpenOrders`) and its revenue contract count today: both are
  money rules (what is billed, what counts as exposure), so they wait
  for the product owner's answer: (a) is an over-delivered quantity
  billed at the item's price beyond the order's value, and (b) does an
  item closed within its under-delivery tolerance leave the credit
  exposure and the open order value at once?

### V287 Billing without a delivery: services and charges billed as ordered (migrations 000642, 000643)
Approved list item V287 (product owner 2026-12-02, 2026-12-20): "Service
and charge lines need invoicing". §9 billed only what is delivered, so a
service or a charge had to be confirmed as delivered by hand
(`confirmSalesDelivery`) before it could be billed.
- **The billing basis of an item.** A quotation or sales order item
  names `billing_basis`: `delivery`, the default and every earlier
  item's, billed as delivered (§9), or `order`, billed as ordered with no
  delivery. It is SAP's billing relevance of the item category (`A`
  delivery-related, `B` order-related, as the service item category TAD
  carries; from memory, not confirmed in the repository) and Odoo's
  invoicing policy (ordered or delivered quantities), kept on the item
  rather than on a configured item category, which the product has not:
  an item without a material, the usual service or charge, has nothing
  else to carry it.
- `internal/sales/items.go` (`ItemInput.BillingBasis`,
  `Item.BillingBasis`, `itemCheck.billingBasis`, `insertItems`,
  `itemsJSONWhere`), `billing.go` (`billable`, `billableUpTo`, the
  document item's `billing_basis` in `billingSelect`), `order_change.go`
  (`changedInput` keeps it; `taken` words what is billed beyond what is
  delivered), `rejection.go` (`rejectable`), `quotation_api.go`.
- Migration 000642: `billing_basis` on `sales.quotation_item` and
  `sales.sales_order_item` (`delivery` by default; `quotation_item_billing_basis`,
  `sales_order_item_billing_basis`), no update grant, so it is fixed once
  written; `sales_order_item_quantities` widened: an item billed as
  ordered may have more billed than delivered, never more than ordered;
  the trigger `sales_order_cancelled_unbilled` refuses cancelling an
  order with anything billed (beside 000355's rule, which it leaves as it
  is). The rules are added `NOT VALID` and validated by 000643 (06
  §6.4). The down refuses while an item is billed as ordered. Schema
  tests `db/sales_billing_basis_test.go`.
- Contract: `billing_basis` on `SalesItemCreate` (quotations, orders,
  order changes' new items, revisions' added items) and on `SalesItem`
  (quotations, orders and billing documents' items, the latter their
  order item's). `createBillingDocument`'s, `cancelSalesOrder`'s and
  `rejectSalesOrderCreditBlock`'s descriptions say what changed. No new
  operation, event or permission.
- Refusals: another value 422 `request.validation_failed`
  (`items[i].billing_basis`); `order` for a new item of a material kept
  in stock 422 `sales.billed_by_delivery` (`items[i].billing_basis`): its
  delivery is an outbound delivery's goods issue (ADR-0083 §5), so what
  is billed of it is what that delivers; an order whose credit block
  holds back an item billed as ordered, with nothing else to bill, 409
  `sales.order_credit_blocked`. An item with more billed than delivered
  is not removed (422 `sales.order_item_delivered`), its rest is not
  rejected (422 `sales.order_item_not_rejectable`) and its order is not
  cancelled or rejected for credit (409 `sales.order_delivered`), with
  the quantity billed in the message.
- Walkthrough `step_billing_without_delivery` (step 197): Sally's order
  of ten brackets billed as delivered with a site survey and freight
  billed as ordered; a stocked material's item refused as ordered; Ruth
  bills the survey and the freight with nothing delivered (releasing the
  order's credit block first, should Northwind's limit be reached, which
  refuses the billing until then) and posts them, 330.00 CAD and GST of
  16.50; the order is not cancelled; the brackets delivered, a second
  document bills them alone.
- **Decided by default:** (1) the basis is the item's, entered with it,
  `delivery` when absent, so every existing item and client keeps §9;
  (2) `order` is refused only for a material kept in stock: a free-text
  item and one of a material kept in no stock (a service, a non-stock
  material) may take it; (3) an item billed as ordered is billed for its
  whole open quantity by the next document: billing it in parts by date
  or milestone is a billing plan, not built; (4) only a confirmed order's
  items billed as ordered are billed: a draft has nothing to bill, as
  before (`sales.nothing_to_bill`); (5) a credit block holds them back as
  it holds a delivery (ADR-0066, As built T77b; the confirmation's
  contract says a blocked order takes "no delivery, and so no billing"),
  while delivered items of a blocked order bill as before; (6) such an
  item may still be confirmed as delivered: revenue recognition reads
  deliveries for an obligation satisfied at a point in time (ADR-0068
  §8), so billing ahead of the delivery shows as a contract liability
  until then, as the revenue run already computes from what is billed and
  recognized; (7) the order's completeness stays by delivery (T78f);
  (8) the basis is copied from the quotation to the order, kept by an
  order change and a quotation revision, and taken by an item they add;
  a captured order's items (T90a) are billed as delivered; (9) what is
  billed of such an item beyond what is delivered holds it as a delivery
  does (not removed, not cancelled, its rest not rejected), so no billed
  quantity is ever left above an item's quantity; (10) tax follows the
  existing determination: the billing date is the tax date (ADR-0063 §4),
  nothing new.

### V294 The tax date of a billing document: the date of supply (migrations 000653, 000654)
Approved list item V294 (product owner 2026-12-02, 2026-12-20), built as
the product owner decided on 2026-12-21 ("approved ... proceed with all
seven recommendations"): a tax date on the billing document. UAE: the
earliest of goods issue or service completion, payment received, invoice
date; a warning when the invoice is more than 14 days after it. Canada:
the invoice date; a warning when the invoice is issued after the end of
the month following delivery. Until V294 the billing date was the tax
date (As built V287 (10); ADR-0063 §4).
- **The rule is the country pack's, unsigned.** `config.TaxSettings.TaxDate`
  (`tax_settings.tax_date`: `basis` `earliest_supply` or `invoice_date`,
  `late_invoice` `within_days` or `by_end_of_month_after`, `source`,
  `pending_sign_off`; validated, tier 3 as every tax setting) is brought
  by UAE pack 2026.17 (`earliest_supply`, 14 days) and Canada 2026.16
  (`invoice_date`, the end of the month after), both without `sign_off`
  (packs/ae/TAX-PENDING-V294.md, packs/ca/TAX-PENDING-V294.md): production
  refuses to apply them until the tax adviser signs. Their legal
  references (UAE Decree-Law No. 8 of 2017 Art. 25 and 67(1), Executive
  Regulation Art. 59(13); Canada's Excise Tax Act s. 168) were the
  coordinator's from memory, not read again for V294 (Art. 67(1) and
  59(13) were read for A005): every one is to be confirmed by the tax
  adviser. A company without a rule, every company on an earlier pack,
  keeps the billing date as the tax date and has no warning.
- **The document's dating** (`internal/sales/taxdate.go`): when a billing
  document is created, its `supply_date` is the first goods issue or
  confirmed delivery of what it bills: per order item, its deliveries not
  reversed taken first in, first billed by date and number, the quantity
  earlier documents billed covering the earliest (`firstSupply`); its
  `tax_date` is, under `earliest_supply`, the earlier of that and the
  billing date, else the billing date (`dated`); a billing date after the
  rule's last day for the supply (`config.LateInvoice.DueBy`) adds a
  `tax_date_warnings` entry `invoice_late` with the supply date, the last
  day, the rule's source and whether it is pending sign-off. A warning
  never refuses. All three are kept with the document (migration 000653;
  none is updated by the application) and shown on `BillingDocument`; a
  document created before shows its billing date, no supply date and no
  warning. The items are checked as billable on the tax date too, when it
  is earlier (`billableOn`, 422 `sales.order_item_not_billable`).
- **The invoice takes it.** `PostBilling` enters the customer invoice with
  `receivables.Input.TaxDate`, which only an invoice entered from a source
  document may give and never after its invoice date (a caller's error
  otherwise; `customer_invoice_tax_date`); receivables calculates the tax
  at that date's rates when the invoice is entered and posted, and the
  ledger posting's `TaxDate` is it, so the tax items carry it into that
  date's return period. It is the document's date, not a person's choice,
  so a date in a period whose return is prepared or filed is not refused:
  the tax is that period's late item, for its amendment or the next
  return (ADR-0049 P7), as an invoice's is. `CustomerInvoice.tax_date`
  shows it (the invoice date when none was given). The PINT AE rendering
  reads the lines' categories and rates at the tax date
  (`internal/app/einvoicesales.go`).
- Contract: `tax_date`, `supply_date`, `tax_date_warnings`
  (`TaxDateWarning`) on `BillingDocument`; `tax_date` on
  `CustomerInvoice`; `createBillingDocument`'s and `postBillingDocument`'s
  descriptions. No new operation, permission, event or problem code; the
  audit record of the creation carries the tax date and the number of
  warnings; BillingDocumentChanged is unchanged.
- Walkthrough `step_billing_tax_date` (step 205): Ada applies UAE 2026.17
  and Canada 2026.16 as governed changes; Desert Rose's installation
  completed twenty days ago and billed today has that day as its tax
  date, is warned `invoice_late`, and its customer invoice and entry
  carry the tax date; Northwind's delivery of seventy days ago billed in
  Canada keeps the billing date, warned `invoice_late`.
- **Decided by default:** (1) "payment received" moves no billing
  document's tax date: a payment received before the invoice is a
  customer advance, taxed at its own receipt (ADR-0063 As built V005,
  A005), and no other payment reaches a sales order before its invoice;
  (2) "service completion" is the service's confirmed delivery
  (`confirmSalesDelivery`); an item billed as ordered (V287) beyond what
  is delivered has none, so its tax date is the billing date; (3) one tax
  date per document, its earliest supply's, as the ledger keeps one per
  entry (several deliveries billed together take the earliest; billing
  them apart gives each its own); (4) the rule is read when the document
  is created and kept, so a later change of the company's rule does not
  re-date a created document; (5) a billing date given before the supply
  is the tax date, with no warning; (6) 14 days are calendar days;
  (7) intercompany billing (S2i2), credit memos and cancellations keep
  their dates as before (a cancellation's credit memo gives back the tax
  the invoice bore, at its own date). Open for the tax adviser: the
  questions in the two TAX-PENDING-V294 files, and whether the e-invoice
  must state the tax point date (PINT AE IBT-007), which is not sent,
  and whether a foreign-currency invoice's VAT is converted to AED at the
  date of supply's rate (the ledger converts at the posting date's, as
  for every entry with its own tax date; review:taxdate). Default (1) is
  listed for the product owner to overrule.

### V230 A customer's ship-to, bill-to and payer parties (migration 000657)

Approved list V230 (product owner 2026-12-02, functional work resumed
2026-12-20), first of its two slices: the partner functions kept on a
customer's sales data in a company (§13). SAP's partner functions of the
sales area data (KNVP: WE ship-to, RE bill-to, RG payer, with the sold-to
AG the customer itself) are the reference, from memory, for the
specialist. The second slice takes them over from SAP's KNVP.

- `internal/sales/partner_functions.go` (`partnerFunctions`,
  `functionShape`, `functionParty`, `readFunctions`, `writeFunctions`,
  `sameFunctions`, `functionsPayload`); `sales_data.go`'s
  `SetUpSalesData` takes the set and `ChangeSalesData` a
  `SalesDataChanges` merge patch (`salesDataChange`);
  `SalesDataMigration.SetUp` sets up none.
- Migration 000657: `sales.customer_partner_function` with its rules
  (03-data-model §3.29); schema tests in
  `db/sales_partner_function_test.go`.
- Contract: `partner_functions` on `CustomerSalesDataCreate` and
  `CustomerSalesDataUpdate` (a list of `function`, `partner_id` and
  `default`), and on `CustomerSalesData` with each party's number and
  current name; `CustomerSalesDataUpdate.price_group` is now optional, so
  a change may name the functions alone (non-breaking: a request property
  no longer required). `CustomerSalesDataChanged.partner_functions`
  (additive, not required) carries the set after the change by id and
  number. No new operation.

Decisions by default (for the product owner's digest):

1. The functions are held by the sales data (per customer and company),
   as SAP holds them per sales area, not by the business partner: a
   customer's delivery sites differ between the group's companies.
2. A function the sales data does not name is the customer itself, as
   SAP proposes the sold-to for each mandatory function; the customer may
   also be named, e.g. as one of several ship-to parties.
3. Several ship-to parties, one of them the default (sent, or the sole
   one); one bill-to party and one payer at most, each its function's
   default. A set with several ship-to parties and no default, or two
   defaults, is refused rather than defaulted, so that a sales order
   never takes an arbitrary one (V251).
4. Each party is an active business partner with the customer role. A
   payer must also be set up in the company and not blocked for posting
   there (`partner.Customer.Usable`), since the invoices become its open
   items; goods are shipped and invoices addressed to customers the
   company does not post to, so a ship-to or bill-to party needs no
   company data, as in SAP (from memory).
5. A change sends the whole set (a list in a merge patch replaces, RFC
   7396); an empty list returns every function to the customer. The
   rows replaced are ended at the sales data's new version
   (`until_version`) and kept, never deleted, so each version's set can
   be read back.
6. The response names each party by its current name, masked as the
   customer's is (`partner.Payees.Names`, ADR-0079 §11); the audit record
   and the event name the parties by id and number alone (product owner,
   2026-11-05). The event carries the set after the change, not before
   (the version before is the previous event); the audit record carries
   both, so that one record shows a change. A refused set's field error
   says why in its code (`unsupported`, `duplicate`, `one_at_most`,
   `second_default`, `default_required`; 04 §4.6).
7. A party's status is checked when the set is named, not afterwards: a
   party blocked later stays named, and a sales order checks the parties
   it takes when it is created (V251).

Not built: the parties on sales orders (since built: V251, below) and on
billing; further
functions (contact person, sales employee, forwarding agent); functions
by division or distribution channel, which the model does not have.

Tests: `TestPartnerFunctions`, `TestPartnerFunctionRefusals`, the two
partner function calls of `TestSalesDataDatabaseFailures`,
`TestCustomerPartnerFunctionRules`,
`TestCustomerPartnerFunctionDownRefused` and `TestDownsRevert`.
Walkthrough: `step_partner_functions` (step 208).

Second slice (V230, 2 of 2): the parties taken over from SAP. The
customer migration (ADR-0063 As built V235) reads SAP's partner
functions of the sales areas (KNVP) and gives each customer's sales data
in a company the ship-to (WE), bill-to (RE) and payer (RG) parties its
sales areas there name, once every customer of the run is loaded and
before the customers are blocked (`load.go`).

- `internal/integration/customerfunctions.go` (`planFunctions`,
  `functionsIn`, `functionParty`, `singleParty`, `customerFunctions`,
  `functionParties`); `customers.go`'s `partnerFunctions` now warns only
  of the functions not held; `sales.SalesDataMigration.TakeOverFunctions`
  locks the sales data and sets the parties through `ChangeSalesData`,
  so its rules, audit record and event apply. No migration, contract or
  operation change.

Decisions by default (for the product owner's digest):

8. A function naming a customer is taken over when the party is a
   customer this run or an earlier one takes over; one naming a vendor,
   an employee or a contact person, or another function than WE, RE and
   RG, stays a warning, as before. A function naming the customer itself
   needs no row (decision 2).
9. The sales areas of a company are one sales data (decision 1): the
   functions of the sales areas it keeps are taken over (one flagged for
   deletion, or with no sales area data, is a warning), their ship-to
   parties merged, and a bill-to party or payer that differs
   between them is a warning and none is taken over, so the function is
   the customer itself rather than an arbitrary one.
10. The default ship-to party is the customer itself when SAP lists it
    among the ship-to parties, else the first by sales area and counter
    (PARZA), with a warning: the extract carries no default flag (SAP's
    KNVP-DEFPA, from memory, for the specialist).
11. A payer this run takes over must have company data in the company
    (KNB1), else a warning and the customer pays its own invoices. A set
    the platform refuses (a payer an earlier run blocked for posting, a
    party no longer an active customer) is a KNVP warning of the load,
    not a failure: the customer loads without its parties, which a user
    sets.
12. Parties are taken over only into sales data whose partner functions
    were never set, so a later run never overwrites what was kept on the
    platform since, an emptied set included.

Not built: the reconciliation of the parties taken over (it compares
customers, their company data and credit, not partner functions).

The sales data is locked in a statement of its own and its functions
read in the next, whose snapshot sees a change that held the lock first.

Tests: `TestTakeOverFunctions` (with a change kept while it waits),
`TestMigratedPartnerFunctions`, `TestMigratedFunctionsOfACustomerNotLoaded`,
`TestMigratedPayerBlockedEarlier`, `TestMigratedCustomers`.
Walkthrough: `migrated_customers` (Fundy's ship-to party Hudson
Outfitters).

### V251 Ship-to, bill-to and payer parties on sales orders (migration 000658)

Approved list V251 (product owner 2026-12-02, functional work resumed
2026-12-20), following V230: a sales order names the party its goods go
to, the party its invoices are addressed to and the party that pays them,
as SAP's order partners take them from the customer's partner functions
of the sales area (from memory, for the specialist).

- `internal/sales/order_parties.go` (`orderParties`, `choose`,
  `customerFunctions`); `MakeOrder` takes them after the customer and the
  payment term; `functionParty` takes the request's field, which the
  sales data's set and the order both name.
- Migration 000658: `ship_to_id`, `bill_to_id` and `payer_id` on
  `sales.sales_order` (03-data-model §3.29); schema tests in
  `db/sales_order_parties_test.go`.
- Contract: `ship_to_id`, `bill_to_id` and `payer_id` on
  `SalesOrderCreate`; `ship_to`, `bill_to` and `payer`
  (`SalesOrderParty`: id, number, current name) on `SalesOrder`;
  `SalesOrderChanged.ship_to_id`, `bill_to_id` and `payer_id` (additive,
  not required). No new operation, no new problem code.

Decisions by default (for the product owner's digest):

1. The parties are taken when the order is created and kept as created,
   as the order's payment term is: a later change of the customer's
   sales data does not move an order's goods or invoices. A change of an
   order's parties (`changeSalesOrder`) is not built.
2. A party the request does not name is its function's default in the
   customer's sales data in the order's company: the default ship-to
   party, the bill-to party, the payer; the customer itself where the
   sales data name none or the customer has none there (V230 decision 2).
3. A party the request names must be one of the sales data's parties of
   the function, or the customer itself when they name none: any other,
   the customer itself among them when the sales data name others, is
   refused (422 `request.validation_failed`, field code `not_a_party`,
   naming `ship_to_id`, `bill_to_id` or `payer_id`), so an order never
   goes to a party the customer's master data do not hold.
4. A party other than the customer, named or the default, is checked
   when the order is created, as the sales data check it (V230 decision
   4): an active customer, a payer also set up in the company and not
   blocked for posting there (422 `sales.customer_not_usable` naming the
   field, even one the request left out, and the party's number, a
   default called so). An order, or its capture, waits for the sales data
   to be put right rather than going to another party than the master
   data say. The customer itself is checked as before.
5. An order created before V251 has no parties stored; each of its
   parties is its customer, which is what it was billed to. The columns
   are all three set or none (`sales_order_parties_check`); the down
   refuses an order whose parties are not its customer.
6. The response names each party by number and current name, as it
   names the customer; the audit record and the event name them by id
   alone (product owner 2026-11-05: no names in events), a consumer
   reading the order's numbers from `getSalesOrder` as it reads its
   items, so that every SalesOrderChanged of the order (confirm, change,
   cancel) carries them without reading the partners again.
7. Billing is unchanged: the billing document is addressed to the
   order's customer and its open item is the customer's. Billing the
   bill-to party and posting the open item to the payer change
   receivables, the credit exposure and dunning, so they are a slice of
   their own (tracker), which the credit lane's work touches (since
   built: As built V251 billing, below).

The customer's sales data are read without a lock: an order created
while the set changes takes the set before or after the change, and its
parties are checked as they are then.

Tests: `TestOrderParties`, `TestOrderPartyRefusals`, the order calls of
`TestDatabaseFailures`, `TestSalesOrderPartyRules`,
`TestSalesOrderPartiesDownRefused` and `TestDownsRevert`.
Walkthrough: `step_order_parties` (step 209).

### V258 Open sales orders taken over from SAP at cutover, part 1 (migration 000659)
The product owner's approved list of 2026-12-02 (V258, take open sales
orders over from SAP at cutover), decided on 2026-12-21 (PO 2026-12-21,
"approved, raise the ceiling and proceed with all seven
recommendations"): only the open quantities of open sales orders are
taken over; the SAP order number is kept as reference; agreed prices are
taken as they are, no repricing; the customer's credit exposure is
recalculated after the load; loads run in batches of at most 5,000
orders; records that cannot be mapped are held back with a reason, never
guessed. Built without the pilot's volume fact. Part 1 takes the orders
over; part 2 (the batches, the exposure and the reconciliation) follows.
In the extract-and-convert pattern of the prices (V277) and the
customers (V235): the same run records, quality gate, load, external
references (docs/migration.md, Open sales orders).
- `internal/sap/orders.go` (VBAK, VBAP, VBUP, LIPS, VBKD, VBEP, KONV,
  `filterOrders`); `internal/integration/salesorders.go` (`ordersOf`: the
  plan and its issues), `salesordersload.go` (`l.salesOrders`, last in
  the load order, after the stock the availability check reads); the
  integration port `SalesOrders` with integration's own types, adapted in
  `internal/app/salesorders.go` to `sales.OrderMigration`
  (`internal/sales/order_migration.go`), as the prices are.
- **The order (PO 2026-12-21).** A confirmed order of the company for the
  customer's migrated partner, made through `MakeOrder`'s own checks
  (`takenOver`, the insert shared as `insertOrder`) and confirmed as
  `ConfirmOrder` confirms, with two differences the decision makes: its
  items keep SAP's agreed net price per pricing unit (NETPR, KPEIN) as an
  entered price (`manual`), the pricing procedure and header conditions
  not applied (no repricing; `document.procedure` emptied); and no credit
  check, the exposure being read after the load (part 2). Availability at
  the plant is checked as for any confirmation (S2j), so the order can be
  delivered. Dated the run's day, numbered from the company's
  `sales_order` range; the SAP number, without leading zeros, is kept in
  `sales_order.source_document_number` (migration 000659: not blank, at
  most 35 characters, unique per company, not granted for update; the
  down refused while one is kept) and as the external reference
  `VBAK/<VBELN>`. Audited as `sales.sales_order.take_over` (its detail
  names the SAP number and the plant), published as SalesOrderChanged.
- **Only what is open.** An item rejected (ABGRU) or completely processed
  (VBUP-GBSTA C) is not taken over; an item's quantity is KWMENG less its
  delivery items' LFIMG. An order with nothing open is left out.
- **Decided by default (listed for the product owner):**
  - The revenue account. SAP determines it at billing (account
    determination), so an order names none, and the product has no
    revenue account determination on this base (V291 is lane billing's):
    the run's scope names one per company (`scope.revenue_accounts`,
    `erp migrate -revenue-accounts`), as order capture's request names one
    for every item (As built T90a). A company with open orders and none
    named, or a named account that is not a revenue account of its
    chart, has its orders held back with that reason.
  - The tax code is the one MWSK1 of the item's active tax conditions
    (KONV, class D), mapped by the same code as the down payments' MWSKZ
    are; none, several, or a code that is not an output code of the
    company holds the order back. No tax rule is added: the tax is
    calculated when the item is billed, as for every order.
  - A requested delivery date before the cutover day is not kept (an
    order is asked for no earlier than its own date, T78d), a warning
    saying so; the order is taken over.
  - The whole order is held back when one of its open items cannot be
    held: a partial order would misstate what the customer ordered.
  - What the cutover would lose holds an order back: an open item's
    delivery not goods-issued or not billed in full, an item billed by
    order (FKSAA B or C). They are done in SAP before the cutover.
  - Payment terms: VBKD's header ZTERM when SAP has one, refused when not
    configured, else the customer's.
  - Not taken over (held back): a bill of material's sub-items (UEPOS), a
    price per another unit than the sales unit, items of one order
    delivering from several plants (a platform order delivers from one).
  - An order SAP blocks for delivery or billing (VBAK-LIFSK, FAKSK; an
    open item's VBAP-FAKSP, or its schedule lines' VBEP-LIFSP) is held back: the platform has no such block
    on an order, and a confirmed order would be delivered (review round 1).
  - Only an order with an open item is read further: a closed order's
    dates raise nothing, and SAP's initial date 00000000 is no date.
  - `listSalesOrders` filters by `source_document_number` and `taken_over`
    (as V277's batches are listed by `batch_id`), so a consumer finds an
    SAP order's platform order without paging every order. A taken-over
    order also gets its revenue contract as any confirmed order does
    (ADR-0068, product owner 2026-11-12).
- **For the SAP specialist (from memory):** VBTYP C, VBKD's header item
  000000, KOAID D for tax, the blocks VBAK-LIFSK/FAKSK, VBAP-FAKSP and
  VBEP-LIFSP, VBUP-WBSTA and FKSAA, S/4HANA's statuses in
  VBAP and pricing in PRCD_ELEMENTS, NETPR as the price after every
  condition, and orders SAP holds blocked for credit, taken over unblocked
  (docs/migration.md, What to check on a real SAP system).
- Contract: `SalesOrder.source_document_number`,
  `MigrationScope.revenue_accounts` (`MigrationRevenueAccount`),
  `MigrationLoadedCounts.sales_orders` (and MigrationRunCompletedV1's
  summary), `MigrationExtractCounts` vbak, vbap, vbup, lips, vbkd, vbep, konv,
  `listSalesOrders` `source_document_number` and `taken_over`.
  No new operation and no new problem code: a refusal names the field of
  `createSalesOrder`'s request, reported per order in the run's load.

### V258 Open sales orders taken over from SAP at cutover, part 2 (batches, exposure, reconciliation)
The rest of the product owner's decision of 2026-12-21 (PO 2026-12-21,
part 1 above): loads in batches of at most 5,000 orders, the customer's
credit exposure recalculated after the load, and the reconciliation of
the orders taken over. No migration, no new operation, no new problem
code.
- **Batches.** A run takes at most 5,000 open orders over
  (`orderBatch`, `internal/integration/salesordersload.go`), the lowest
  SAP numbers first, as each order loads in a savepoint of the run's one
  transaction; the rest wait for the next run of the extract, which
  takes over only what no run took over (`VBAK/<VBELN>`). The run's
  report counts them (`sales_orders_remaining`) and a load `warning`
  names the first one left. Decided by default: the batch is a run, not
  a commit inside one run: a run is one transaction, all or nothing, and
  a run of 5,000 orders is what the decision bounds.
- **Exposure.** After its orders, the load reads each of their
  customers' credit exposure in the order's company again through the
  `CreditLimits` port's `Exposure` (credit's `ExposureOf` with no amount,
  adapted in `internal/app/salesorders.go`): the report lists it
  (`customer_exposures`: exposure, the limit in effect, within), by
  company code and customer number. Credit stores no exposure, it
  computes one on every read, so "recalculated" is this read and the
  report. Decided by default: a customer over its limit after the orders
  is a load `warning` for a person to decide on, the orders kept
  confirmed and not blocked for credit afterwards: the product owner's
  decision takes the orders over as SAP agreed them, and a block added at
  the cutover would stop deliveries SAP had released. An exposure credit
  cannot compute (an order in a currency with no average rate to the
  company's on its date, an amount out of range) is a load `warning`
  naming why, read in a savepoint, the orders kept (review round 1). A
  rehearsal reads and reports them before its rollback.
- **Reconciliation.** "Open sales orders" and "Open sales orders: orders
  with differences" per company (`salesordersreconcile.go`, as the
  prices' `priceControls`): SAP's open orders taken over (held-back and
  left-out ones not) against the orders runs took over (`SalesOrders`
  port's `Orders`, read back by `sales.OrderMigration.Orders`), each by
  customer number, currency, plant and its standing items' material,
  open quantity and unit, price per pricing unit and tax code. Decided by
  default (review rounds 1 and 2): SAP's open orders no run took over are
  counted apart, "Open sales orders: waiting for the next run", and are
  not differences. The check passes only in a rehearsal's reconciliation,
  and only for as many as its load left for the next run in the company:
  a rehearsal of more than 5,000 orders reconciles what its batch loaded,
  which it could not otherwise (a rehearsal keeps no batch), and
  `sales_orders_remaining` and the load's warning say the rest wait. A
  go-live's reconciliation (`ReconcileRun`) fails on any waiting order,
  so it passes, and the run completes, only once runs took every open
  order over: an order left for the next run, opened in SAP since the
  last run, or never taken over is not a false pass. The payment term
  and requested delivery date are not compared: SAP's blank ZTERM is the
  customer's term, which the platform resolves at the take-over.
- Contract: `MigrationRunReport.sales_orders_remaining` and
  `customer_exposures` (`MigrationCustomerExposure`).
- **Parties, partial delivery rule and delivery block (batch 145's
  integration, with V251, V259 and V260).** Decided by default: SAP's
  partners of the order (VBPA) are not taken over. An order taken over is
  created as one created through the API naming none
  (`OrderMigration.TakeOver` passes `orderParties` an empty request): it
  goes to the default ship-to party, bill-to party and payer of the
  customer's sales data in the company, which the same run sets from
  SAP's KNVP before it takes orders over (`load.go`: customerFunctions
  before salesOrders; V230), else the customer itself; a default party
  no longer usable refuses the order naming `ship_to_id`, `bill_to_id`
  or `payer_id`, as `createSalesOrder` does. It takes the customer's
  partial delivery rule (V260) and no delivery block (V259): an order SAP
  blocks for delivery is held back (part 1), so none is taken over
  blocked. `TestOrdersTakenOver` proves the three; docs/migration.md
  tells the operator. Taking VBPA over is a later variant, not built.

### As built V307: a posted credit memo request cancelled (migrations 000668, 000669; po:2026-12-02 · po:2026-12-20)

T85d's "a posted request is not reversed or cancelled in the first
version" is lifted. SAP cancels the credit memo (VF11 on the billing
document of type G2, from memory), whose accounting document reverses the
credit; here the request itself is cancelled and receivables reverses its
credit memo, as T79c cancels a billing document and reverses its invoice.

- `POST /v1/credit-memo-requests/{id}:cancel` (`cancelCreditMemoRequest`,
  `sales.billing.post`, `If-Match`, idempotent, human-only; `reason` of 1
  to 200 characters, optional `posting_date`). `internal/sales/credit_cancel.go`
  (`CancelCredit`, `recordCreditCancelled`). The request moves from
  `posted` to `cancelled` once and names `cancellation_reason`,
  `cancellation_date` (the reversal's posting date) and the reversal's
  entry (`reversal_journal_entry_id`, `_year`, `_number`); it keeps its
  posting, credit memo and entry. Audited (`sales.credit_memo_request.cancel`,
  with the reason) and published as CreditMemoRequestCancelled (without
  the reason, ADR-0079), beside the memo's CustomerInvoiceReversed.
- The credit memo is reversed through the `Invoices` port's new
  `ReverseSourced`, receivables' published reversal for the context that
  entered a memo from its document (T76i), widened from a dunning
  notice's debit memo to any memo whose source the caller names: the
  ledger reversal of its entry with the tax taken back on the memo's tax
  date, its open item cleared against the reversal's, on the date given,
  else the memo's own posting date (ADR-0063 As built T75k). Migration
  000668 widens `customer_invoice_reversed` accordingly, on batch 145's
  integration together with V001's (000615): a document a person entered,
  an invoice too, or a memo another context entered is reversed; an
  invoice another context entered still is not, and `ReverseSourced`
  refuses one as an error (`TestReverseSourced`). A refusal of the
  reversal comes back with the request leading its detail
  (`problem.Led`) and keeps its field error on `posting_date`, which the
  cancel's body names the same (`Led`'s new `keep` fields; review round 1).
- A refunded credit (decided by the existing reversal rules, as the brief
  asks): the reversal is refused while the credit is not open, so a
  cancellation is refused too, with the reversal's code and the request
  leading the detail. A refund requested and not yet paid (V015, V306)
  holds the memo's credit items, so the ledger refuses with 409
  `ledger.item_reserved`; cancelling the refund (`cancelCustomerRefund`)
  frees them, and the request can then be cancelled. A refund paid, a
  payment applied that netted the credit or a clearing against the
  invoice clears the memo's item: 409 `receivables.document_cleared`
  (undo that clearing first). No refund is reversed or reclaimed by the
  cancellation: money paid out stays paid, as a supplier credit memo's
  reversal leaves a payment alone.
- Locks: the request FOR UPDATE, then its sales order FOR UPDATE (the
  lock under which PostCredit counts an order's posted credits for
  creditTax), then receivables takes the memo's row and the ledger the
  entry's lock. A refund locks the memo and its items in the same order,
  and nothing locks a memo before its request, so no cycle forms.
  `TestCreditMemoRequestCancelsRacing`.
- A cancelled request is freed as a rejected one is (`freed` in
  `credit_memo.go`): it no longer counts against its billing items'
  amounts (`creditedSoFar`, migration 000668's
  `check_credit_memo_request_item`) or its returns order's received
  quantities, it no longer holds its billing document from cancellation
  (`cancellable`), and the billing items' `credited_amount` and
  `creditTax`'s earlier credits count posted requests alone. Decided by
  default: the published order item credits (`itemPostedMemos`) and net
  revenue by profitability segment (`segments.go`) keep the credit on its
  posting date and take it back on `cancellation_date`, as T79c's
  cancellation is shown, so a report of a closed period does not change.
- Migration 000668 (expand): the status `cancelled`, four nullable
  columns, `credit_memo_request_posted` widened to a cancelled request and
  `credit_memo_request_cancelled` added, both NOT VALID, the change
  trigger admitting posted → cancelled keeping what posted, the grants;
  000669 validates. The down is refused while a request is cancelled or a
  sales credit memo reversed. Schema tests `db/sales_credit_cancel_test.go`
  (`TestCreditMemoRequestCancellation`, `TestCreditMemoRequestCancellationRevert`),
  `db/receivables_test.go`'s `TestCustomerMemoReversal`.
- Tax: the reversal takes back the output tax the credit memo gave back,
  on the memo's own tax date, as every memo reversal does; no tax document
  of its own is issued. The product owner answered on 2026-12-23 (to be
  confirmed by the tax adviser) that a tax credit note issued or reported
  is kept and an additional tax invoice gives its tax back: built as
  V307b, under a company's memo rules (UAE 2026.18, Canada 2026.17). A
  company whose pack version carries no memo rules is cancelled as here.
- Tests: sales' `TestCreditMemoRequestCancelled`,
  `TestCreditMemoRequestCancelRefusals`, `TestCreditMemoRequestCancelInClosedPeriod`,
  `TestCancelledCreditFreesItsDocument`, `TestCreditMemoRequestCancelsRacing`,
  `TestCreditMemoRequestCancelFailures`; receivables' `TestReverseSourced`.
  Walkthrough step 212 (`step_credit_memo_request_cancel`).

### As built V303: a credit memo request without a billing document (migrations 000670, 000671; po:2026-12-02 · po:2026-12-20)

- A goodwill credit for a customer that no billing document's item
  names: `createCreditMemoRequest` without `billing_document_id` names
  the company (`legal_entity_id`, one the caller may act in), the
  customer (`customer_id`, one that may be posted to as a customer in the
  company, `customer` as quotations check it), the `currency`, the
  `reason` and `items`, each with its own `description`, revenue
  `account_id`, output `tax_code` and `tax_jurisdiction` and `net_amount`.
  No new operation: the request is one resource with two kinds, as SAP's
  credit memo request (G2) may be entered with or without reference.
- Decided by default: the items are checked when the request is created
  exactly as a sales order's items are (`itemCheck.account`,
  `itemCheck.tax`): a postable account, an output code with a rate on the
  company's date today, no reverse-charge supply code, the jurisdiction
  the code levies, a UAE item defaulting to the seller's emirate
  (product owner 2026-11-21). Receivables checks them again when the
  request posts, and its refusal names the request's items (`asPosting`).
- Decided by default: no amount limits such a request; its approval
  does, as a manual credit memo is limited by its approver. It names no
  returns order and no billing item, and a request against a billing
  document names none of the fields of the other kind: each is refused
  naming the field (422 `sales.credit_memo_request_basis`), what the kind
  needs is required (422 `request.validation_failed`; `creditKind`).
- Posting: the credit memo names no invoice it credits; receivables
  calculates its tax from each item's code at its rate on the credit
  memo's date, as for a credit memo a person enters (no billed tax to
  share out, ADR-0063 §4), and the customer's payment term applies. No
  sales order is locked, the request having none; the request's own row
  lock orders its posting and cancellation. Cancelling (V307) works the
  same, the order lock skipped.
- Reporting: net revenue by profitability segment counts such a credit,
  and its cancellation, in the customer's segment without an item key;
  an order item's credits (`itemPostedMemos`) do not show it, it being of
  no order item.
- Contract: the request's `billing_document_id`, `billing_document_number`,
  `sales_order_id`, `sales_order_number` and the items' `billing_item_no`,
  `order_item_no`, `billed_quantity` and `billed_amount` became optional,
  absent on such a request: a breaking change of the responses, accepted
  in `api/breaking-accepted.txt` (decided by default under ADR-0053 d, for
  the product owner to overrule). Events: CreditMemoRequestChanged and
  CreditMemoRequestPosted `.v2`, whose billing document, sales order and
  credited invoice are null without one, published for every request;
  `.v1` goes on beside them for a request against a billing document
  until 2027-12-22 (ADR-0041, as AllocationCycleChanged did in T60j).
  CreditMemoRequestCancelled, new in V307, names them nullable from the
  start.
- Migration 000670 (expand): `billing_document_id` and `sales_order_id`
  nullable with the request's own `currency`, `credit_memo_request_document`
  holding a request to one kind; the items' `billing_document_id` and
  `billing_item_no` nullable with `description`, `account_id`, `tax_code`
  and `tax_jurisdiction`, `credit_memo_request_item_basis` holding an item
  to one kind, a foreign key from an item to its request by id
  (`credit_memo_request_item_request_id_fkey`: the composite one holds
  nothing of a row with a null), all NOT VALID and validated by 000671;
  the insert trigger asks a posted billing document only of a request
  that names one, and the item trigger holds an item to its request's
  billing document (`credit_memo_request_item_of_document`) and judges
  billed amounts and received quantities only of a billing request. The
  down is refused while a request without a billing document exists.
  Schema tests `db/sales_credit_free_test.go`.
- Tax: without memo rules the credit memo's tax is the code's, as for a
  credit memo a person enters. The product owner answered on 2026-12-23
  (to be confirmed by the tax adviser) that a goodwill credit naming no
  invoice has no tax effect: built as V303b, under a company's memo rules
  (UAE 2026.18, Canada 2026.17), where a tax code is refused and the
  goodwill expense account is the default. Walkthrough step 213 runs under
  Canada 2026.17's rules.
- Tests: sales' `TestCreditMemoRequestWithoutBillingDocument`,
  `TestCreditMemoRequestKinds`, `TestCreditMemoRequestWithoutBillingDocumentFailures`.
  Walkthrough step 213 (`step_credit_memo_request_goodwill`).

### As built V302: a debit memo request (migrations 000672, 000673; po:2026-12-02 · po:2026-12-20)

- A billing clerk charges a customer more, for a price corrected upward
  after billing, by a credit memo request of the kind `debit_memo`
  (`kind` on `createCreditMemoRequest`, `credit_memo` when not given): no
  new operation, as SAP's debit memo request (L2) is the credit memo
  request's counterpart on one document flow. Decided by default: one
  resource, one number range (`credit_memo_request`), one permission and
  one approval, the kind told apart by `kind`.
- A debit memo request names a posted billing document's items by amount
  with a reason, or, as V303's, no billing document and its own items. It
  is never for a returns order (422 `sales.credit_memo_request_basis`
  naming `returns_order_id`; `credit_memo_request_debit`): what is
  returned is credited.
- Decided by default: nothing billed limits a debit memo request: it is
  not part of what was billed. A billing item's `credited_amount`, the
  amounts its credit memo requests may still ask for (`creditedSoFar`,
  the item trigger), the tax a credit gives back of it (`creditedNets`)
  and an order item's `credits` count credit memo requests alone; its
  approval is its limit.
- Posting: a customer debit memo (receivables `debit_memo`, document type
  DD, T75j), naming no invoice, which receivables refuses on a debit memo;
  its tax is calculated from each item's code, the billing item's or its
  own, at its rate on the memo's date, and the customer's payment term
  applies, as for a debit memo a person enters (T75j), where the
  company's pack version carries no memo rules. The product owner
  answered on 2026-12-23 (to be confirmed by the tax adviser) which date
  sets an upward correction's rate and that it is an additional (tax)
  invoice naming the original: built as V302b, under a company's memo
  rules (UAE 2026.18, Canada 2026.17). The customer's open item is a
  debit.
- Cancelling (V307) reverses the debit memo as it does a credit memo, the
  reversal's own rules unchanged; receivables names a debit memo entered
  from a sales request by that request in its refusal (`sourceOf`, the
  dunning notice's debit memo told apart by its source number, the
  notice's id). A debit memo request is never paid out: `:refund` refuses
  it (409 `sales.not_a_credit`).
- Reporting, decided by default: net revenue by profitability segment
  counts a posted debit memo request as a negative credit (net revenue
  up), its cancellation taking it back; the profitability report's
  `credit_memos` and `net_revenue` say so (`getProfitabilityReport`), a
  separate debit figure being left for the product owner to ask for.
- `listCreditMemoRequests` takes `kind` (open enumeration), the list now
  holding both kinds.
- Events: `kind` is required on CreditMemoRequestChanged and
  CreditMemoRequestPosted `.v2` (V303, not yet released) and on
  CreditMemoRequestCancelled, optional on the `.v1`s, which are published
  for credit memo requests against a billing document alone.
- Tax: nothing new is decided here; the product owner's answers of
  2026-12-23 on the rate date of an upward correction and on a UAE debit
  memo's tax invoice and e-invoice are built as V302b (unsigned).
  Walkthrough step 214 runs under Canada 2026.17's rules.
- Migration 000672 (expand): `kind`, `credit_memo` by default, with
  `credit_memo_request_kind` and `credit_memo_request_debit` NOT VALID,
  validated by 000673, and the item trigger counting credit memo requests
  alone against a billing item; the down is refused while a debit memo
  request exists. Schema tests `db/sales_credit_debit_test.go`.
- Tests: sales' `TestDebitMemoRequest`, `TestDebitMemoRequestKinds`.
  Walkthrough step 214 (`step_debit_memo_request`).

### V253 Requested delivery date per order item (migration 000674)

Approved list V253 (product owner 2026-12-02, 2026-12-20; "later: sales
order variants", requested delivery date and schedule lines per item).
SAP keeps a requested delivery date on each item's schedule line
(VBEP-EDATU), which VA01 proposes from the header's (VBAK-VDATU) and a
person may change per item (from memory, for the specialist).

- `internal/sales/item_dates.go` (`itemDates`, `noItemDates`,
  `ItemChangeInput.datesOnly`, `redateItems`, `redatedRecord`,
  `writeItemDates`, `dateMoved`, `ItemRedated`); `orders.go`
  (`OrderItem.Requested`, `Order.requestedOf`, `makeOrder` writes the
  items' dates); `items.go` (`ItemInput.Requested`, `insertItems` writes
  an order's items' dates); `order_items.go` (`addItems`,
  `writeItemsAddedRemoved`: an item added asks for its own);
  `order_change.go` (`ItemChangeInput.DateSet` and `Date`,
  `ItemChange.DateChanged`, `RequestedBefore`, `RequestedAfter`;
  `planItems` and `itemChangeable`: a date alone is no pricing;
  `writeChange` writes the dates; `recheck` and `rechecked` check again
  the items whose day changes); `leadtime.go` (`leadDays`, `leadDays.of`:
  a lead time judged per item); `availability.go` (`allocate` per item);
  `schedule.go`, `deliveries.go`, `shipments.go` (an item's later line on
  its own day); `demand.go` (the planning run's demand due on the item's
  day); `quotations.go`, `quotation_revision.go` (a quotation's item asks
  for none). Outside the context, the readers that date an order's item
  date it by its own day too: the demand agent's forecast
  (`internal/demandagent/forecast.go`, the week an item is due in) and
  the open orders of analytics, on the API path
  (`internal/analytics/sales.go`) and in the store's extract
  (`internal/analytics/extract/openorders.go`, `due_date` and
  `past_due`); the fixture's `SalesItem.Requested` writes one.
- Migration 000674: `sales.sales_order_item.requested_delivery_date`; the
  trigger `sales_order_item_requested_delivery` (the order's date or
  later, `sales_order_item_requested_delivery`; changed only with the
  order's next change kept, of an order not cancelled,
  `sales_order_item_requested_delivery_changed`, for the tables' owner
  too); the grant of its update (03-data-model §3.29). Schema tests in
  `db/sales_item_requested_delivery_test.go`; the down refuses while an
  item has its own date.
- Contract, additive, no new operation: `requested_delivery_date` on
  `SalesItemCreate` (a sales order's item, on `createSalesOrder` and
  `changeSalesOrder`'s `new_items`), on `SalesOrderItem` (read-only) and,
  nullable, on `SalesOrderItemChange`; `SalesOrderChangeItem`'s
  `requested_delivery_date_changed`, `_before` and `_after`, and the kind
  `redated` (open enumeration). Refusals: 422
  `sales.invalid_requested_delivery_date` naming
  `items[i].requested_delivery_date` or `new_items[i]...` on
  `createSalesOrder` and `changeSalesOrder`, and on `createQuotation` and
  `changeQuotation`, whose items ask for none (the code added to both).
- Walkthrough step 215 (`step_order_item_dates`).
- **Decided by default:** (1) an item asks for one day of its own, or
  takes the order's (`Order.requestedOf`); the order's
  `requested_delivery_date` stays, and a change of it moves the items
  without a day of their own. Items wanted on different days are items of
  their own; several requested days for one item (SAP's several schedule
  lines asked for, each with its quantity) is remainder: the schedule
  lines stay the availability check's, at most two, read from the item
  (S2j3), now on the item's day; (2) the item's day is the one its
  availability check, its schedule lines, what its outbound deliveries
  take of a later line and the planning run's demand go by, by the
  existing rules (S2j2-S2j5): nothing else reads a requested date to
  refuse or allow a delivery, as before; (3) set when the order is created
  directly or a change adds the item; an order from a quotation, or
  captured (T90a), has items without, and a quotation's item asks for
  none (refused rather than ignored): dates on quotation items copied to
  the order are remainder; (4) changed or cleared by `changeSalesOrder`
  per item, kept in the change's items with the date before and after; a
  date alone is no pricing (the item is not priced again, its price
  record not re-read) and is taken by an item something of which is
  billed or delivered, while a removed item and one whose rest is
  rejected are refused as for any change of them; a date the item has
  already changes nothing (422 `sales.nothing_changed` when it is all the
  change does); (5) a confirmed order with a plant checks again, by the
  rules of a change of the order's date (S2j4), the items whose day
  changes, their own or the order's: those of a material with a lead
  time at the plant; (6) the database holds the day to the order's date
  and to a kept change, as it holds the order's own date and the
  delivery block (V259); (7) `SalesOrderChanged` carries no items and is
  unchanged; the change's audit record counts the items it changed,
  `redated` ones included; (8) the liquidity forecast (ADR-0051, As built
  T53l1) still dates an open order's receipt from the order's requested
  delivery date, one flow per order: splitting it by the items' own days
  is remainder (listed for the product owner); (9) no web screen (January).
- **Fixes after the batch 145 review (review:batch145):** (a) a
  repricing (V275) prices again an item the same change names for its
  date alone, as it prices one the change does not name: the item's
  change is marked (`ItemChangeInput.repriced`, set by `orderRepriced`)
  rather than skipped as no pricing; its refusal names `reprice`
  (`TestOrderRepriced`, items named for their date alone).
  (b) where the company counts planned receipts (V445, ADR-0082 As
  built V445), each item counts those due by its own day, its own date
  or its order's, not by its order's: `addReceipts` reads them once per
  day the checked items are asked for (`receiptDays`), and
  `stockLeft.free` adds to what is left of the stock those due by the
  item's day, its audit record naming that day; before, an item asked
  for sooner than its order's date counted receipts due after its day
  and was promised more than the plant could deliver on it
  (`TestPlannedReceiptsByItemDay`).

### V244 Output tax shown on a quotation (migration 000675)

Approved list V244 (product owner 2026-12-02, 2026-12-20; "later:
quotation variants", the tax shown on it). SAP's VA21 shows a quotation's
tax beside its net value, from the pricing procedure's tax condition
(from memory, for the specialist).

- `internal/sales/quotation_tax.go` (`quotationTax`); `credit.go`
  (`openOrder.Kind`, `openOrder.kind`: the valuation's refusals and
  errors name a quotation as they name a sales order); `quotations.go`
  (`Quotation.Tax`, `MakeQuotation` writes it, the audit detail's
  `tax_amount`, `eventAmount`); `quotation_revision.go` (`revised.tax`,
  `revise` calculates it again, `writeRevision` writes it, the audit
  detail's `tax_amount_before`); `quotation_api.go` (`tax_amount`,
  `gross_amount`).
- Migration 000675: `sales.quotation.tax_amount` (none or not negative,
  `quotation_tax_not_negative`) and `tax_revision`, the revision it was
  calculated at (set with it, not after `revision`,
  `quotation_tax_revision`); the tax is read only while `tax_revision` is
  the quotation's `revision` (`quotationSelect`), so a revision the
  previous version writes during a rolling release, which leaves the tax
  as it was, hides it until the next revision rather than showing it
  beside a net value it was not calculated on (review:V244 round 1);
  `check_quotation_change` re-created so
  the customer's answer leaves it as it was (`quotation_answered_once`,
  for the tables' owner too) while a revision kept may calculate it
  again; the grant of its update (03-data-model §3.29). Schema tests in
  `db/sales_quotation_tax_test.go`; the down refuses while a quotation
  shows its tax and restores 000551's rule.
- Contract, additive, no new operation and no new code:
  `Quotation.tax_amount` and `gross_amount` (read-only, absent together);
  `createQuotation` and `changeQuotation` say how they are calculated and
  that `sales.amount_too_large` and `sales.unknown_tax_code` (both listed
  already) refuse a value with its tax out of range and a code no longer
  an output code on the quotation's date.
- Walkthrough `step_quotation` (Step 62) extended: the GST of the
  quotation as made (86.88 on 1,737.53 at GO5) and as revised (37.50 on
  750.00).
- **Decided by default (no tax rule, rate or legal reference of its
  own):** (1) the tax is the one the product already calculates for a
  sales order's value with its tax (`valuation.gross`, ADR-0066 As built
  T77b): the calculator's (`internal/tax`) over the items that carry an
  output tax code, on the day its items are priced and their codes
  checked (its pricing date, V275, else its date; fix below), rounded as
  the company's tax settings say, which is how receivables calculates an
  invoice's (ADR-0063 §4); that day stands in for the invoice date as
  the order's date did for the credit check (its pricing date since
  T77g, ADR-0066 As built T77g), and the invoice calculates
  its tax again at its own date; (2) kept on the quotation as calculated
  when it was made and at each revision (a revision of the validity alone
  included), not calculated on each read: the quotation shows what the
  customer was given even after a tax code's configuration changes, and a
  list reads no tax codes; (3) a quotation made before V244 shows none
  (`tax_amount` and `gross_amount` absent) until a revision calculates it;
  no backfill, and none either after a revision of the previous version
  until the next; (4) one tax amount for the quotation, in its currency,
  never converted; the tax per item and per tax code, and the tax in
  `QuotationChanged` (whose contract is unchanged), are remainder, listed
  in the quotation variants' later leaf; the audit records carry it; (5)
  a revision does not keep the tax before and after in
  `quotation_revision` (its net values do): the revision's audit record
  has `tax_amount_before`; (6) no web screen (January).
- **Fix after the batch 145 review (review:batch145):** the tax is
  calculated on the day the quotation's items are priced and their tax
  codes checked, its pricing date (V275) else its date
  (`doc.date`, `pricedOn`), where a revision calculated it on the
  quotation's date while it checked the codes on the pricing date, so a
  repricing across a rate change showed the old rate. **Decided by
  default, to be confirmed by the tax adviser:** no tax rule of its own;
  the quotation is checked and taxed on one day, as main's V275 already
  checks its codes, and default (1) reads "on that day" for "on the
  quotation's date" (`TestQuotationTaxOnThePricingDate`). The invoice's
  tax date stays the billing document's (V294).

### As built V307b: a cancelled tax credit note given its tax back by an additional tax invoice (migrations 000676, 000677; po:2026-12-23)

The product owner's direction of 2026-12-23 (UAE VAT and federal GST/HST),
to be confirmed by the tax adviser: unsigned behaviour, in unsigned pack
versions only (UAE 2026.18, Canada 2026.17; `packs/ae/TAX-PENDING-memos.md`,
`packs/ca/TAX-PENDING-memos.md`). No legal text was read for it and none
is cited. A tax credit note only reduces output tax; cancelling one raises
it again, which a new tax invoice does, reported in the period of the
cancellation, the credit note never deleted or changed.

- The rules are a country pack setting, `tax_settings.memos`
  (`config.MemoTax`: `price_reduction` mandatory or optional,
  `credit_note_days`, `increase_rate_date` original_supply or paid_or_due,
  `additional_document` tax_invoice or additional_invoice, `manual_review`
  jurisdictions, `source`, `pending_sign_off`), merged into the company
  as `down_payments` is (V005); a signed pack refuses one pending sign-off.
  A company without them is unchanged: V307 as built.
- `cancelCreditMemoRequest` (`CancelCredit`, `takeBack`, `restores`,
  `restore` in `internal/sales/credit_restore.go`): under the rules a
  credit memo request's credit memo that bore tax and was issued or
  reported is kept, and an additional tax invoice gives its tax back: a
  customer debit memo (document type DD) entered from the request (a fresh
  source id, the request's number), naming the credit memo
  (`reference_invoice_id`), its items the credit memo's one for one
  (description, account, code, jurisdiction, goods type, GTIN, centers),
  each with the net and the tax the credit memo's item bore (given tax),
  dated and posted on `posting_date`, else the company's date today, never
  before the credit memo posted (422 `sales.cancellation_before_posting`).
  Its tax date is its posting date, so the tax is reported in the period of
  the cancellation at the credit's rate. Its open item and the credit
  memo's then clear each other (`receivables.ClearLinked`, through the new
  `ledger.Postings.ClearItems`, a person's clearing held by the clearing
  guard), so the credit is neither paid out nor cleared again. The request
  shows `cancellation_document` (`reversal` or `tax_invoice`),
  `cancellation_invoice_id` and `_number`; `reversal_journal_entry_*` name
  the tax invoice's entry in that case. The event and audit record carry
  the same three fields.
- Decided: "issued" is a valid e-invoice rendered for the credit memo
  (`einvoicing.Documents.Rendered`), or the canceller saying it was given to
  the customer otherwise (`issued_to_customer`; the ERP records no other
  issue). "Reported" is a tax return prepared, approved or filed claiming
  one of its tax items (`ledger.tax_item.reported_in`, released when a
  return is withdrawn or rejected; `ledger.TaxItemReports.Reported`). A
  credit memo neither issued nor reported is reversed with its audit
  record, and one that bore no tax is reversed without a tax document.
  A debit memo request's cancellation stays a reversal (a question below).
- A credit issued or reported and taxed in a jurisdiction the rules leave
  to a person (Canada: CA-QC, CA-BC, CA-SK, CA-MB), by an item's
  jurisdiction or a component of its code, is refused for a person to
  handle (409 `sales.memo_tax_manual_review`); never issued nor reported
  it is reversed as V307 built, a reversal needing no memo rule.
- The credit memo is read under its row lock before the decision, and
  e-invoicing reads a document it renders under a share lock, so a
  rendering and a cancellation run one after the other (ADR-0008): a
  credit note is never reversed beside a valid e-invoice of it.
- Receivables: a debit memo another context enters from its document may
  name the posted invoice or credit memo it corrects (`documentKind`;
  migration 000676 widens `customer_invoice_reference_on_credit`), gives
  every coded item's tax (`givenTax`, `given`), and credits nothing
  against the referenced document's limit (`creditedInvoice`). The API's
  request still cannot name a reference on a debit memo.
- E-invoicing (ADR-0061): a posted debit memo naming the document it
  corrects renders as a PINT AE tax invoice (380) citing it (IBT-025); one
  naming none stays refused (`einvoicing.unsupported_document`).
- Limits, decided by default and listed for the product owner: the ledger
  couples a tax date's rate and its reporting period, so a cancellation
  after the rate changed is refused (422 `ledger.output_tax_mismatch`);
  the clearing of a foreign-currency pair whose rates moved is refused
  (422 `ledger.clearing_not_balanced`); the credited invoice's credit limit
  still counts the restored credit.
- Migration 000676 (expand): `cancellation_invoice_id` and
  `cancellation_invoice_number` with `credit_memo_request_cancellation_invoice`
  (both or neither, a cancelled request alone) and the widened reference
  check, NOT VALID; 000677 validates. The down is refused while a request
  names such an invoice or a debit memo names a reference. Schema tests
  `TestCreditMemoRequestCancellationInvoice`,
  `TestCreditMemoRequestCancellationInvoiceRevert`, `TestCustomerCreditMemoRules`.
- Tests: sales' `TestCreditCancelledByTaxInvoice`,
  `TestCreditCancelIssuedOrReported`, `TestCreditCancelLeftToAPerson`,
  `TestCreditRestoreFailures`; receivables' `TestClearLinked`,
  `TestCreditMemoWithGivenTax`; einvoicing's `TestRenderAdditionalTaxInvoice`;
  countrypack's `TestMemoPacks`, `TestValidateMemoRules`; config's
  `TestMemoTax`. Walkthrough step 216 (`step_credit_memo_tax_invoice`).
- Questions for the tax adviser: whether a credit note given outside the
  e-invoicing system counts as issued; the rate when it changed between
  the credit and its cancellation; whether a cancelled debit (an additional
  tax invoice already issued) needs a tax credit note.

### As built V303b: a goodwill credit without tax, a credit's tax optional where the rules say so, and the tax credit note's date (migrations 000678, 000679; po:2026-12-23)

The product owner's direction of 2026-12-23, to be confirmed by the tax
adviser (packs/ae/TAX-PENDING-memos.md, packs/ca/TAX-PENDING-memos.md);
no legal text was read and none is cited. It applies only where the
company's tax settings carry memo rules (`tax_settings.memos`, V307b).

- A credit memo request naming no billing document is a goodwill credit:
  an item naming a tax code is refused (422 `sales.goodwill_without_tax`
  naming `items[n].tax_code`), and one naming no account takes the
  company's goodwill expense account, the new account determination key
  `goodwill_expense`, which configuration requires with memo rules
  (`config` `accountDetermination`, an expense account) and the packs
  name (6850 Goodwill and customer relations, added to ae/2026.18 and
  ca/2026.17). A credit that reduces the price of a supply names its
  billing document and is a tax credit note, as before. Without memo
  rules the account stays required.
- `credit_tax` (`with_tax`, the default, or `without_tax`) is the
  supplier's choice on a credit memo request against a billing document
  where the rules leave the tax of a price reduction optional (Canada,
  `price_reduction: optional`); `without_tax` posts the credit memo's items
  naming no tax code. Elsewhere it is refused (422
  `sales.credit_tax_not_optional`), and on a request without a billing
  document as the basis's (422 `sales.credit_memo_request_basis`).
  Interpretation: the default for a linked credit is with tax in both
  countries; "without tax" is the default only of the unlinked goodwill
  credit.
- `event_date` (not after the request date, 422
  `sales.event_after_request`) dates the event a request answers. Posted
  under rules with a day count (UAE: 14) a request bearing tax names
  `tax_document_deadline`, its event date or else its request date plus
  the days, and `tax_document_late` when it posted after it: a warning,
  never a refusal. Canada counts no days (a reasonable time); the
  two- and four-year limits are recorded in Canada's TAX-PENDING file only.
- Migration 000678 (expand): the key check widened by `goodwill_expense`;
  `credit_tax`, `event_date`, `tax_document_deadline` with their checks
  (`credit_memo_request_credit_tax`, `_event_date`,
  `_tax_document_deadline`), NOT VALID; 000679 validates. The down is
  refused while a company names the key or a request the columns. Schema
  tests `TestMemoTaxRules`, `TestMemoTaxRevert`.
- Tests: sales' `TestGoodwillCreditUnderMemoRules`, `TestCreditTaxChoice`,
  `TestTaxDocumentDeadline`, `TestGoodwillAccountMissing`; config's
  `TestMemoTax`; countrypack's `TestMemoPacks`. Walkthrough steps 217
  (`step_goodwill_without_tax`, UAE) and 213
  (`step_credit_memo_request_goodwill`, Canada 2026.17 applied there; its
  6850 meets the walkthrough company's own 6850, which is kept, with a
  note, and named as the goodwill expense account).
- **Maple's own 6850 (product owner, 2026-12-25).** "Maple's own account
  6850 is kept, with its note, as the goodwill account against the
  Canadian pack's 6850." So the walkthrough company keeps its 6850
  Customer payment differences (T75f) under its own name when Canada
  2026.17 is applied, the proposal's note on `chart_of_accounts[6850]`
  says so, and `goodwill_expense` names that account: its goodwill
  credits and its payment differences post to one account. This is kept
  by the product owner's decision, not a default awaiting one; nothing
  was changed for it.

### As built V302b: a debit memo's tax dates and the UAE additional tax invoice (migrations 000680, 000681; po:2026-12-23)

The product owner's direction of 2026-12-23, to be confirmed by the tax
adviser; unsigned, as V303b.

- Under memo rules a debit memo request against a billing document posts
  a debit memo naming that document's invoice (`reference_invoice_id`),
  each coded item bearing the tax of its code at the rate date, which
  sales calculates (`taxesOn`, the calculator and the company's rounding)
  and gives to receivables. The rate date is the original supply's, the
  billing document's posting date, where the rules say
  `increase_rate_date: original_supply` (UAE), and the debit's own
  document date where they say `paid_or_due` (Canada). Interpretation:
  the date the extra amount is paid or falls due, whichever is earlier,
  is taken as the debit's document date, since its due date is never
  earlier and its payment is unknown when it posts.
- The request records, once posted, `original_supply_date`,
  `tax_rate_date` and `tax_reporting_period` (the month of its posting
  date, whose return reports it), and returns `document_date`, its posting
  date. A debit naming no billing document is a new supply: its own date,
  no original supply, no reference, receivables calculating its tax as
  before.
- The ledger holds output tax to the rate on the posting date, so a debit
  whose original rate differs from today's is refused (422
  `ledger.output_tax_mismatch`): an accepted limit, listed for the
  product owner.
- E-invoicing: a linked debit memo bearing VAT renders as a PINT AE tax
  invoice (380) citing the invoice (V307b); one adding no VAT is no tax
  invoice and is refused (`einvoicing.unsupported_document`). Canada
  renders nothing, and calls it an additional invoice. No e-invoicing
  start date is coded (the UAE dates are recorded in its TAX-PENDING file).
- A linked debit dated before the supply it corrects is refused (422
  `sales.debit_before_supply` naming `posting_date`).
- Debits carry the 14-day date and warning of V303b.
- A linked debit, and a credit choosing `without_tax`, taxed in a
  jurisdiction the rules leave to a person (Canada: CA-QC, CA-BC, CA-SK,
  CA-MB) is refused at posting (409 `sales.memo_tax_manual_review`), as a
  cancellation is (V307b).
- Migration 000680 (expand): the three columns with
  `credit_memo_request_tax_dates`, NOT VALID; 000681 validates; the down is
  refused while a request names them (`TestMemoTaxRules`,
  `TestMemoTaxRevert`).
- Tests: sales' `TestDebitTaxDates`; einvoicing's
  `TestRenderAdditionalTaxInvoice`. Walkthrough steps 218
  (`step_debit_memo_tax_invoice`, UAE) and 214 (`step_debit_memo_request`,
  Canada: the rate of the debit's own date, the invoice named).

### As built: no agent touches memos (po:2026-12-23)

No agent creates, posts or cancels a credit or debit memo request or a
customer invoice, credit or debit memo: the collections agent's Never list
names `createCreditMemoRequest`, `postCreditMemoRequest`,
`cancelCreditMemoRequest`, `createCustomerInvoice` and
`postCustomerInvoice` (`TestNever`), and the operations are `x-agent:
false` in the contract.

### As built V251 billing: addressed to the bill-to party, posted to the payer (migrations 000682, 000683; po:2026-12-02 · po:2026-12-20 · po:2026-12-24)

The product owner's decision of 2026-12-24: "the invoice is addressed to
the order's bill-to party, and the open item (and so the credit limit
used) sits on the payer". It closes V251's decision 7 above.

- A billing document records its order's bill-to party and payer when it
  is created (`bill_to_id`, `payer_id`), and the response names them
  (`bill_to`, `payer`, `SalesOrderParty`) beside the customer, who stays
  the party sold to. Posting enters the customer invoice to the payer
  (`receivables.Input.CustomerID`): its open item, and so the payer's
  receivables, statements, dunning, promises, disputes, clearing and
  refunds, are the payer's with no special case. The invoice keeps the
  customer as its sold-to party (`receivables.customer_invoice.sold_to_id`,
  `Invoice.SoldTo`), null when the payer is the customer.
- Follow-on documents go to the same parties: a cancellation's credit
  memo reverses to the customer and sold-to party of the invoice it
  reverses (a document posted before this slice reverses to its
  customer); a credit or debit memo request reads its billing document's
  bill-to party and payer (`bill_to`, `payer` on `CreditMemoRequest`) and
  posts its memo to the customer and sold-to party of the document's
  invoice (`againstInvoice`), which are the payer and the customer unless
  an old server posted the document during the rolling deploy. Receivables'
  own credit memos of an invoice (a payment difference's, V012) and a
  dispute's credit memo (collections, T86d) keep its sold-to party too,
  as does the additional tax invoice that gives a cancelled credit memo's
  tax back (V307b; `restore`, `TestTaxInvoiceKeepsTheParties`, integration
  batch 146). A request without a billing document
  (V303) has no order: its payer is its customer. No order-related down
  payment exists to clear (down payments are receivables' own, ADR-0063).
- Credit (ADR-0066): an order's credit check at confirmation, change,
  release and after a payment (V064) asks for the limit and exposure of
  its payer; the exposure's open orders are the confirmed orders the
  partner pays (`coalesce(payer_id, customer_id)`, index
  `sales_order_by_payer`), its open items the payer's, which billing now
  posts there. A payment by the payer checks again the blocked orders it
  pays for; the lifted order's SalesOrderChanged names its own customer.
  An order whose payer is its customer behaves as before.
- Decided by default: the credit block worklist shows each order's payer
  (`payer_id`, `payer_number`, `payer_name`) beside its customer and is
  filtered by payer (`payer_id`, its page token bound to it); SalesOrderCreditBlocked adds `payer_id` (ids only, as
  SalesOrderChanged, decision 6 above); BillingDocumentChanged, Posted and
  Cancelled add `bill_to_id`, `bill_to_number`, `payer_id`,
  `payer_number` (numbers, never names: PO 2026-11-05), all optional.
  The liquidity forecast's open orders (`cashOrders`) stay by customer:
  cash planning is not credit, and it is left for the product owner.
  Intercompany billing (S2i2) is unchanged: its documents have
  no order parties.
- Tax, kept as it was (no tax rule changes): the recipient whose UAE TRN
  a supply under the reverse charge needs, the e-invoice's buyer, the FTA
  audit file's customer and the e-invoice worklist's customer are the
  party sold to, and revenue is analysed by it (the profitability
  segment's customer), so every tax result is today's. To be confirmed
  by the tax adviser: whose registration counts for the reverse charge,
  and which party the tax invoice and e-invoice name as buyer (sold-to,
  bill-to or payer), when they differ. The bill-to party is not yet on
  the customer invoice or its e-invoice: its address is the billing
  document's. A customer invoice shows its sold-to party (`sold_to_id`,
  `sold_to_number`, `sold_to_name` on `CustomerInvoice`), its
  `customer_id` being the payer. Bad debt relief (ADR-0049 As built batch
  90) stays on the invoice's customer, the debtor that did not pay;
  whether its notice goes to the party sold to is also the tax adviser's
  question.
- Migration 000682 (expand): `sales.billing_document.bill_to_id`,
  `payer_id`, both or neither (`billing_document_parties`), the order's
  when set (`billing_document_parties_of_order`, an insert trigger);
  `receivables.customer_invoice.sold_to_id`, another than the customer
  and only on an invoice from a source document
  (`customer_invoice_sold_to`); the backfill gives a created document its
  order's parties and a posted or cancelled one its customer, to whom its
  invoice posted. A row written without parties during a rolling deploy
  reads as its customer's. The down is refused while a document names
  another party or an invoice a sold-to party. 000683 validates the two
  checks. Schema tests `db/billing_parties_test.go`.
- Tests: sales' `TestBillingToBillToAndPayer`,
  `TestBillingOfAnOrderWithoutOtherParties`, `TestCreditFollowsThePayer`,
  `TestPayerPaymentLiftsTheBlock`; receivables' `TestInvoiceSoldTo`,
  `TestReverseChargeToTheSoldToParty`, `TestDifferenceMemoKeepsTheSoldToParty`;
  collections' `TestResolveKeepsTheSoldToParty`. Walkthrough step 219
  (`step_bill_to_payer`).
