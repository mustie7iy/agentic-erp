# ADR-0085: Design system (Carbon × Fluent) binds the web workspace

**Status:** accepted (product owner 2026-12-09: "the UI/UX will be bound by
that"; lane dsfound built the foundation). It changes ADR-0052 §4 ("the
pages") and its statement that htmx is the workspace's only script; the
rest of ADR-0052 (sessions, sign-in, CSRF, the Content Security Policy,
the API as the only way to the data) stands unchanged.

## Context

The workspace's twelve screens (T73) were built on a stylesheet of their
own (`workspace.css`), each screen writing its markup by hand. The product
owner supplied a design system on 2026-12-09, a blend of IBM Carbon and
Microsoft Fluent: tokens, a component stylesheet, a script and a README of
rules per component. Every screen from now on is to look and behave as it
says, and the lanes that build screens in parallel need one set of parts
so that two screens of two lanes are the same product.

What the design already settles:

- The Content Security Policy allows scripts only with the response's
  nonce and styles only from this origin (ADR-0052 §8): no inline script,
  handler or style attribute.
- Static files are embedded, served under content-hashed paths and cached
  for a year (ADR-0052 §4); erp-web makes no request to another origin.
- Text comes from the catalogs, the page states its language and
  direction, and styles use logical properties only (ADR-0052 §9).
- Amounts are the API's decimal strings; nothing computes money in
  floating point (ADR-0005).
- Generated templ code counts in the 100% coverage gate (06 §6.2).

## Decision

1. **The design system binds every screen.** A screen is built from the
   components of `internal/web/ui/ds` inside one of its four page
   templates (list, document, form, dashboard). A screen writes no class,
   colour or size of its own. A need the components do not meet is met by
   adding to `ds` (and its gallery), not beside it.
2. **It is files of this repository.** `internal/web/static/css/tokens.css`
   (the tokens, light and dark), `css/erpds.css` (the components) and
   `js/erpds.js` (the behaviours), embedded and served as the other static
   files are. The supplied files were changed only where the workspace's
   rules required: the web-font import removed (no request to another
   origin), physical directions replaced by logical ones, inline styles of
   the previews made classes, and the icon data moved out of the script.
3. **A second first-party script.** `erpds.js` joins htmx: the theme
   switch, the navigation rail, dialogs, menus and chart tooltips. It is
   loaded with the response's nonce, as htmx is; the policy is unchanged.
   It runs before the first paint so the stored theme is there at once.
   Without script every screen still works: tabs, sorting, pagination and
   filters are links and forms, and the narrow navigation opens by
   `:target`.
4. **Icons are a set embedded in the binary**, rendered as inline SVG by
   `ds.Icon(name)` (Fluent UI System Icons, MIT; the licence text is
   `internal/web/ui/ds/fluent-icons.LICENSE`). A name the set does not
   hold fails the render, and a test holds the navigation's icons to it.
5. **The shell.** A header (the product, the company in context, the
   theme switch, the account menu with sign-out) and a side navigation
   grouped by module: Home, Finance, Purchasing, Sales, Stock,
   Controlling, Administration. The navigation is one table
   (`ui.Navigation`): a lane that adds a screen adds a row with its
   permissions. Only rows whose screen exists are links; a module without
   screens is named and marked as planned.
6. **Charts are server-rendered SVG**: a bar chart and a line chart, drawn
   with integers, each with its numbers as a table. No chart library.
7. **The screens not yet moved keep working.** Their content is put on a
   sheet (`.ws`) inside the new shell, where `workspace.css`, scoped to
   it, styles them as before. A moved screen does not load that file.
   When the last screen has moved, `workspace.css` and `ui.Layout` go.
8. **A developer page** at `/dev/design-system` shows every component and
   template with sample data. erp-web registers it only when
   `ERP_ENV=development`.

## Defaults, for the product owner to overrule

- The brand colour is the design system's blue (`#0f62fe`) until there is
  a brand; there is no logo, the product's name stands in the header.
- No pie, donut or dual-axis chart.
- The fonts are IBM Plex Sans, Plex Sans Arabic and Plex Mono, served
  from this origin since 2026-12-22 (As built, fonts); the system's font
  follows them in each stack.
- The theme is the person's choice, light by default, kept in the
  browser's local storage (`erp-theme`), as is the navigation rail
  (`erp-nav`); the operating system's preference is not followed.
- The navigation is dark in both themes; the screens not yet moved stay
  on a white sheet in both.
- Dates stay ISO 8601 (`2026-11-24`), as the workspace wrote them before;
  amounts are the number then the ISO code, a negative one in parentheses.
- Modules without a screen (Purchasing, Sales, Stock, Controlling) are
  shown in the navigation with a "Planned" tag; the service's status page
  is under Administration.

## Consequences

- Lanes build screens from the recipe in `internal/web/ui/README.md` and
  check them on the developer page in both themes and directions.
- ADR-0052's "the only script is htmx" becomes "htmx and the design
  system's script, both first-party, both with the nonce"; the tests that
  held the first (`TestScripts`, `TestOnlyFirstPartyScripts`) hold the second.
- A component's markup is tested once, in `ds`; a screen's tests check its
  content.
- Ten screens remain on the sheet until their lanes move them.

## As built (dsfound, 2026-12-09)

- `internal/web/ui/ds`: AppShell (`Shell`), PageHeader, Breadcrumb, Tabs,
  Toolbar, FilterBar, DataTable (`Table`), Pagination, DescriptionList
  (`Facts`), LineItems, FormLayout (`Form`, `Section`, `Field`: text,
  amount, date, select, checkbox, text area, search), Button, Link, Tag,
  StatusIndicator (`Status`), MessageBar (`Message`), EmptyState
  (`Empty`), Card, StatTile (`Stat`), Timeline, ApprovalPanel
  (`Approval`), Dialog, List, Chart, the helpers `Amount`/`Money`/
  `Number`, `Date`, `DateTime`, `Code`, `Principal`, `Compact`, and the
  templates `ListPage`, `DocumentPage`, `FormPage`, `DashboardPage`.
- Moved: the home page (dashboard template) and the period close list
  (list template). The other ten screens render on the sheet.
- The sign-out form moved from the old header into the shell's account
  menu; it posts to `/logout` with the CSRF field as before.
- **From memory, to verify:** the copyright line of the icons' licence
  file ("Copyright (c) 2020 Microsoft Corporation") was written without
  the upstream file at hand (no network in the lane); the tracker item on
  fonts and licences checks it against
  github.com/microsoft/fluentui-system-icons.

## As built (batch 116, 2026-12-10)

Six lanes moved the existing finance screens; integration made one
component of each thing several lanes had added.

- **Moved** (routes, forms, fields, permissions, API calls and htmx
  behaviour unchanged):
  - approvals: the inbox (list) and a request (document), the invoice
    capture and its wait (form, document);
  - period close: a period's page, its checks, the revaluation and a
    revaluation run (document; the checks are still loaded into the page);
  - journal: the parked entries and the entries (list), an entry and a
    parked entry (document), the entry form with its lines (form);
  - reports: the index (dashboard) and the trial balance, an account's
    entries, the supplier open items, the GR/IR positions, the ledger
    reconciliation, the entries behind a difference and the audit history
    (list: the parameters as the FilterBar, the CSV download in the
    Toolbar, "more rows" as the Pagination's next page; a summary above a
    list is a Card in the template's Notice). No report has a totals row:
    the API returns none and the workspace computes no figure (ADR-0052
    §2);
  - bank: the statements with the upload (list), a statement and its
    lines' decisions, the payment search and the reconciliation report
    (document);
  - payments: the runs with the proposal (list), a run, its progress and
    its bank files (document; the progress is still polled every two
    seconds inside its status region), the clearing of down payments
    (form while one may be chosen, document otherwise);
  - supplier invoices: the queue (list), an invoice, its order's page and
    section and its document's refusal (document), the parked invoice's
    change (form).
- **Added to `ds`**, one component each, with its exhibit and tests:
  `Data`, `DataLink`, `Inert` and `Count` (another party's text and
  values: escaped, never translated, htmx off in them; an empty text is
  the dash), `Note` (a paragraph; muted, or data), `ActionForm` (one
  action on a document as a form of its own: CSRF token, hidden fields,
  title, help, fields, a body, one button), `File` (a field that chooses
  a file), `Check` (one box of several under a name), `Choices` (radio
  buttons under a legend, named by position), `Fieldset` (a form's
  repeated group of fields), `EditLines` (a form's lines as a table of
  inputs), `Suggestions` (a text input's datalist), `Accordion`, `Region`
  (a part with an id that a link goes to or htmx replaces, also out of
  band; `Live` says its changes, `Row` and `Stack` lay it out), `Live` (a
  part the server draws again: asked for once when the page has loaded,
  or every few seconds, in a status region when `Status`), `Progress`
  (the browser's progress element: no inline style) and `Frame` (a
  sandboxed document).
- **Changed in `ds`**: an `Amount` and the required mark of a `Field` are
  `translate="no"`; a `Table`'s frame takes the keyboard's focus when it
  has rows and is a region named by the caption when it has one (a table
  without a link in it could not be scrolled sideways by keyboard: axe's
  scrollable-region-focusable); a form's action bar wraps on a phone; the
  `Pagination`'s step without a page is an element that is no link.
- **Decided at integration** where the lanes differed: an empty value of
  another party is the dash on every screen (the invoice lane had drawn
  nothing); a section loaded in place is a `Live` whose link stays for a
  browser without script (the lanes' `Lazy` and `Poll` are gone, as are
  `InlineForm`, `Radios`, `Datalist`, `Paragraph` and `Hint`); the
  payment search pages with the `Pagination` in place of a "more
  payments" link.
- Amounts follow the design system on every moved screen (a negative one
  in parentheses, the code after it), where the old screens wrote
  "EUR -119.00"; the approval request's object card still writes its
  amount the old way (`approval_draft_test.go`, a guarded test, holds it).
- An action that stops or undoes a document (an invoice's hold, cancel
  and reverse; a run's rejection; an operation's cancellation) is a form
  of its own whose required reason confirms it, not a `Dialog`, which
  needs script.
- An invoice's document is a card under the lines, not beside the
  invoice: the document template's aside holds the approval panel and
  the history alone.
- The values every screen writes the same way have one helper each in
  `internal/web/ui/values.go`.
- **Still on the sheet** (`ui.Layout`, `workspace.css`, which keeps only
  their rules): the status, sign-in, not-found, problem and continue
  pages, and `ui.RefusalPage`, the page of a refusal alone that the
  journal entry, the payment run, the bank statement and its payment
  search and the reports' downloads answer with. The tracker's leaf for
  them removes `workspace.css` and `ui.Layout`.
- Not built, for the backlog: a side slot of the document template for
  something other than the approval and the history; `Tag`, `Breadcrumb`
  and a header's `Sub` taking a component, not only a message; a
  `Dialog` that confirms without script.
- No page's width depends on the font's metrics (fix forward, pull
  request 194's `screens` job): the fonts are named, not served, so
  Linux's Chrome showed DejaVu Sans, wider than macOS's system font, and
  at 390 px a filter bar's two buttons, a card's footer button and an
  action form's paragraph were wider than the page in French and the
  pseudo-locale. The stylesheet's last section holds the rules for every
  screen: words break anywhere (in a box's smallest width too); a button,
  a tag and a status wrap inside their box and keep one line only in a
  table, which scrolls in its own frame; rows of buttons wrap; the
  templates' slots and the grids' columns shrink to the page. A form's
  sticky action bar is above the form's body (`--z-sticky`: a table's
  sticky header was painted over its button, which took no click), the
  controls of a form scroll clear of it, and at a phone's width it is the
  form's last row, not sticky. Checked by the browser suite on Debian's
  Chromium with DejaVu Sans and with a forced wider font (Verdana,
  letter-spacing 0.15em), not committed.

## As built (batch 117 scaffold, 2026-12-10)

- The navigation table's rows gained two fields (`ds.NavRow`). `Group`
  names a row's group within its module and is never shown: the shell
  draws a rule (`erp-sidenav-rule`) where it changes between two rows of
  one module that the person sees, so Finance, some twenty rows once
  batch 117's screens exist, reads as the ledger and its master data,
  payables, bank and cash, the closes, tax, consolidation and reports.
  Headed sub-groups were not built: three of the seven groups are one
  row. `Planned` marks a screen whose route does not exist yet: the row
  has its path and permissions (held to the contract by
  `TestNavigationAgainstTheContract`) and is shown by its name with the
  "Planned" tag to the people who will read it, never as a link, as a
  module without screens is, and the home page's list of work leaves it
  out. The lane that builds the screen deletes the word.
- Each Finance lane of batch 117 has its own files, which the central
  ones already call: its routes and inventory (`internal/web/<lane>.go`,
  called by `routes.go` and merged into `operations.go`'s `Screens`),
  its views and their paths (`internal/web/ui/<lane>.go`), its
  components for `TestComponentsRender` (`ui/<lane>_test.go`) and a block
  of keys under its prefix in `i18n/keys.go`.

## As built (batch 117, 2026-12-10)

New Finance screens, each built from the page templates and calling only
operations that exist; a figure, a count and a status shown are the
API's, the workspace adds no amounts up and converts none.

- **Ledger and master data.** Clearings: `/clearings`, `/clearings/{id}`
  and the form that clears open items, `/clearings/new` (the API alone
  decides whether the items balance; its refusal keeps the choice).
  Recurring entries: `/templates`, `/templates/{id}`, an entry parked
  from a template and its retirement. Chart of accounts: `/accounts`,
  `/accounts/{id}` with the account's period totals. Exchange rates:
  `/exchange-rates` and `/exchange-rates/new` (a rate is the API's
  decimal string from the form to the API and back). Companies:
  `/companies`, `/companies/{id}`, read only.
- **Payables.** Suppliers: `/suppliers`, `/suppliers/{id}` (company
  data, addresses, tax identifiers and bank accounts as the API masks
  them, changes, block and the request to unblock) and `/suppliers/new`
  (an identifier's value and an account number are never written back
  into the page).
- **Bank and cash.** `/cash` (the position, a dashboard),
  `/cash/forecast` and `/cash/forecast/flows`; two currencies never
  share a figure.
- **Closes.** The close cockpit: `/closing`, `/closing/tasks`,
  `/closing/{id}` (one task at a time, its check's result, the sign-off)
  and `/closing/{id}/variances`; accrual proposals `/accruals`,
  `/accruals/{id}` (the API has no operation that accepts one: a person
  accepts it by posting its parked entry, and the page leads there).
  Year-end: `/year-end`, `/year-end/{id}`, and the balance
  carry-forwards `/carry-forwards`, `/carry-forwards/{id}`.
- **Tax.** `/tax`, `/tax/registrations/{id}`, its period's draft
  (`…/draft`) and preparation, `/tax/returns/{id}` with its filing and
  withdrawal; a prepared return is approved in the approvals inbox.
- **Consolidation.** `/consolidation` (the runs and the start of one),
  `/consolidation/{id}` (a run's companies, translated balances and
  elimination entries, its finalization and discarding),
  `/consolidation/{id}/differences` (the intercompany differences and
  the acceptance of an open one at its version) and
  `/consolidation/{id}/statements/{statement}` (the group's balance
  sheet and profit and loss from `getConsolidatedStatement`, in sections
  with the API's totals).

Decisions of the integration:

- Two components were added, each in the gallery: `ds.SignedChart`, a
  bar chart of one series whose values may be below zero (a balance by
  period), bars from a zero line, the exact amounts in the tooltips and
  the table; and `ds.Statement`, a financial statement as one table:
  sections with a heading row, lines indented under them, subtotal and
  total rows as given (no arithmetic), scrolling in its own frame.
- A cash tile shows the amount as the API wrote it, every digit and its
  sign, not a compact figure (the review: a compact figure showed -0.75
  as 0, and a tile's title is not read on a phone). `ds.Stat`'s compact
  figure stays for counts.
- A form's page is not drawn for a person who may not send it: the
  clearing form answers 403 with a notice, as the exchange rate's does,
  and so does the supplier's (b117guard, below). The older entry form
  (`/journal/new`) still draws and leaves the refusal to the API
  (January).
- Navigation: the rows keep one permission each where the row's page is
  read with it alone. The Cash row leads to `/cash`, which
  `cash.position.read` reads, so `cash.forecast.read` was not added to
  it; the Year-end row leads to `/year-end`, which `closing.close.read`
  reads, so `ledger.entry.read` (the carry-forwards') was not added. A
  row shown to a person whose page then refuses them would be worse than
  no row; the tracker holds the leaf for rows of their own.
- Screens lead to one another only where no read more is needed: a
  supplier invoice's page links its supplier's name to the supplier's
  page for a holder of `partner.supplier.read`; the open items' report
  offers the clearing form to a holder of `ledger.clearing.post`; a
  close's ledgers lead to their periods' pages under `/close`.
- What two lanes wrote alike is one helper each: a list's next page
  (`nextList`), a filter that is an id (`idParam`), a list's choice of
  company (`companyChoice`), a select's choices from an enumeration
  (`choices`), and what an action on a close asks, a period's or a
  year's (`taskSpec`). The two closes' pages themselves stay different
  (one task at a time, and every task folded): not redesigned.
- French: a company is a *société*, a ledger a *grand livre*, a close a
  *clôture* (a period is *fermée*), a close's checklist a *liste de
  tâches*, a sign-off an *approbation*, a clearing a *lettrage*, an
  accrual a *régularisation*, a carry-forward a *report*, a house bank
  the *banque de la société*, a currency a *devise*, a consolidation
  run a *cycle*.
- Done in the change with the full gate that followed (b117guard,
  guarded files):
  - The lanes' eight problem maps are in `operations_test.go`'s list.
    The test reported nothing: every code each map explains is answered
    by an operation its own screens call. A code the screens' operations
    answer that no map explains is still shown with the API's own title
    (ADR-0052 §8).
  - An approval request's object leads to the new pages: a tax return's
    summary to `/tax/returns/{id}`, a partner change's to its partner's
    page, `/suppliers/{id}`. Each page is read with the permission that
    read the object, so the summary's reader may open it and nothing
    more is read. The object card's amounts are `ds.Money`
    (`12,000.00 EUR`), as on every other screen.
  - A log line about an API call that did not answer as expected names
    the operation, the problem's status, code and trace id (the type
    alone of any other answer) and the transport's error
    (`unanswered`, `refusal.go`), never the answer: a problem's detail
    and an answer of another shape can hold a party's name, an identity
    number or a bank account. The transport's error is logged without
    the query of the address it names, which holds what the person
    typed (the review's finding). Every such line of `internal/web`
    uses it, the older handlers' and `apiFailed`'s included.
  - `/suppliers/new` answers 403 with a notice and no form to a person
    without `partner.supplier.create`, on GET and on POST, and reads
    nothing for it. The other forms batch 117 added are actions on
    pages that draw them only with their permission.
  - Test data is `internal/platform/fixture`'s, built through the API:
    `NextYear`, `CloseYear` and `CarryForward` (a carry-forward is run
    and read against the API and in the browser), `TaxFiling`,
    `TaxSale` and `TaxReturn` (a return with figures), `CloseCockpit`,
    `PeriodClose`, `AccrualProposal`, `YearTasks`, `YearClose`,
    `OpenItem`, `PaidByHand`, `ClearedInvoice` and `EntryTemplate`.

## As built (b117guard, page weight, 2026-12-10)

`make ci-local`'s budgets step failed on the reports' pages: the trial
balance 102,849 bytes, the open items 110,298 and the ledger
reconciliation 102,593 against ADR-0052 §10's 100 KB of HTML. Batch 116
had moved them to `ds.Table` and batch 117 added the navigation's rows;
the screens' gate ran no budget test, so only the full gate saw it. What
changed, each in `ds` so every screen is lighter, and nothing a page
shows:

- **Icons are references on a page** (decision 4 stands: the set is
  embedded in the binary). The server serves the set as one SVG file of
  symbols (`ds.IconSprite`, `/static/img/icons.<hash>.svg`, cached for a
  year like the stylesheets, built from the set and not read from the
  static tree, whose rule of stylesheets and scripts alone stands) and
  gives every request its path (`ds.WithIconSprite`, `Server.iconed`);
  an icon is then `<svg><use href="…#name"/></svg>`, about 125 bytes
  where its drawing was about 500. The Content Security Policy is
  unchanged: the file is this origin's (`default-src 'self'`), it is
  served under the same headers, and no script is involved. A component
  rendered outside a request still draws inline. The browser suite's
  audit waits on every page for an icon drawn from the file, so a
  reference the browser or the policy refuses fails it. A navigation row
  is about 230 bytes (was about 780), and the shell with all 24 rows
  8.5 KB (was 14.6 KB with 13).
- **A table names its numeric columns once** (`data-num="4 5"`,
  `ds.NumericColumns` places) and `erpds.css` aligns each by its place;
  a body cell carries no class. `ds.Table` writes one cell per column
  and no spanning cell, which is what makes the place reliable;
  `EditLines` and `Statement`, which span cells, keep `erp-num` on
  theirs.
- **An amount's currency inherits `translate="no"`** from the amount
  instead of repeating it, and **a date the API gives as a date** (UTC's
  midnight) is a `time` element without `datetime`: its text is the
  machine-readable value. A day of an instant and `ds.DateTime` keep
  the instant.
- `TestReportBudgets` now measures a person who may read every screen,
  so the shell is at its largest: 83,815, 85,995 and 86,657 bytes for
  the three pages (a table row 718, 706 and 741 bytes; was 842, 880 and
  834). The twenty rows Purchasing and Sales will add cost about 4.6 KB.
- The screens' gate runs `internal/web`'s budget tests
  (`scripts/budgets.sh of internal/web`, locally and in the `screens`
  job; 06 §6.5).

For the product owner to overrule: the icons' file is a new kind of
static file (an SVG document of this origin); the alternative that keeps
every drawing inline costs about 550 bytes more per navigation row on
every page.

## As built (batch 118 scaffold, 2026-12-10)

- Purchasing's screens are built by eight lanes as Finance's were
  (batch 117 scaffold above): each has its own files, which the central
  ones already call: `internal/web/<stem>.go` (an empty routes function
  that `routes.go` calls and an empty inventory that `operations.go`
  merges), `internal/web/ui/<stem>.go` (its paths),
  `ui/<stem>_test.go` (its components) and a block of keys under its
  prefix in `i18n/keys.go`. The stems are `purchaseorders`, `orderform`,
  `goodsreceipts`, `requisitions`, `rfqs`, `contracts`, `orderchanges`
  and `spend`; every page is under `/purchasing/`.
- The module's placeholder row is replaced by seven rows, all `Planned`
  until their lanes build them, in four groups: ordering (requisitions,
  purchase orders), sourcing (requests for quotation, contracts),
  receiving (goods receipts) and analysis (spend, delivery performance).
  Each is shown by the x-permission of its list's operation; the spend's
  is `analytics.query.run`, the delivery performance's
  `procurement.order.read`.
- The suppliers' page keeps its one row, under Finance. A second row to
  the same path under Purchasing was not added: the path of a row is
  what marks it current, so the table holds a path once (`TestNavFor`).
- The pages three lanes link to each other by have their paths in one
  place from the start (`ui/purchaseorders.go`): an order's page, its
  form, its match, its document's download and its changes; the receipt
  and the return for an order are in `ui/goodsreceipts.go`.
- The spend's dashboard reads through `runAnalyticsQuery`, a POST that
  changes nothing (`x-autonomy: read`). The inventory lists an operation
  by its id and permission, not by its method, so a GET page lists it as
  any other read, one of its six for each query it runs; the page sends a
  new `Idempotency-Key` with each query, as the operation requires.

## As built (batch 118, 2026-12-10)

Purchasing's screens, all under `/purchasing/`, each built from the page
templates and calling only operations that exist; an amount, a quantity
and a status shown are the API's, and the workspace computes none (the
match, a contract's released value and an order's open quantities are
read, never subtracted).

- **Ordering.** Requisitions: `/requisitions` by status and company,
  `/requisitions/new`, `/requisitions/{id}` with its approval, its
  submission and cancellation, `/requisitions/{id}/edit` for a draft.
  Purchase orders: `/orders` (status, company, number, dates),
  `/orders/{id}` (items, goods movements, down payment requests, the ten
  newest changes; release, close, cancel), `/orders/{id}/match` (ordered,
  received and invoiced per item with the GR/IR position and the
  invoices), `/orders/{id}/document` (the order's text as a download),
  `/orders/new` and `/orders/{id}/edit` (the form, with
  `/orders/new/suggestions` for its lists), and an order's changes:
  `/orders/{id}/changes`, `/changes/new`, `/changes/{change}` with its
  form, submission and cancellation.
- **Sourcing.** Requests for quotation: `/rfqs`, `/rfqs/new` (from
  scratch or from an approved requisition), `/rfqs/{id}` with its
  quotations and its publication, closing and cancellation,
  `/rfqs/{id}/quotations/new`, `/rfqs/{id}/comparison` with the award
  (`awardRfq` is `x-agent: false`: `HumanOnly`). Contracts: `/contracts`,
  `/contracts/new`, `/contracts/{id}` with release, termination and a
  scheduling agreement's lines called off as orders.
- **Receiving.** Goods receipts: `/receipts` (company, order, number,
  dates), `/receipts/new?order=` and `/receipts/return?order=` (movement
  122 with its reason), `/receipts/{id}` and its reversal.
- **Analysis.** `/spend` (three analytics queries: totals, suppliers,
  fiscal months, each per currency and never added across) and
  `/delivery-performance` (a material at a plant, by supplier).

Decided at integration:

- **One name each.** The permissions and the read of one order that the
  lanes declared under their own names are one constant each
  (`permCreateOrders`, `permReleaseOrders`, `permReadRequisitions`,
  `permReadRfqs`, `permReadContracts`, `permPostReceipts`,
  `permReadMaterials`, `opReadOrder`). An order's page lists its changes
  with the changes lane's row, statuses and tones.
- **One helper each.** A supplier typed in a form is found by its
  number, else as the one supplier whose name begins so
  (`typedSupplier`: the order's, the requisition's and the contract's
  form, with one set of texts; a request for quotation takes a list of
  numbers through the journal's `lookUp`). The accounts and cost centers
  a form's lines name are looked up by `accountsAndCenters` (order,
  requisition, an order change's added items). A read that fails without
  failing its page is logged by `warnUnread`: the operation, the status,
  the problem's code and whether the API answered, never the answer or
  the error. In `ui`: `barredPage` (a form's page for a person without
  the write's permission: 403, the notice, no form, nothing read; the
  clearings' form uses it too), `addLineButton` (one more line of a
  `ds.EditLines` form by drawing it again, nothing sent to the API) and
  `statusList` (a list by status tabs and company).
- **A destructive action** is a `ds.ActionForm` with a `ds.DangerKind`
  button whose help text says what follows and that it cannot be undone,
  with a required reason where the API takes one (a contract's
  termination, a request's cancellation, a return). The order's close
  and cancellation had a box to tick besides; it is gone: no other
  screen has one, the API takes no confirmation, and the box protected
  nothing the text and the API's own rules do not.
- **Links between the lanes' screens**, each shown by the target's read
  permission and without a read more: an order to its form, match,
  document, changes, new change, receipt, return and its movements in
  the receipts' list (`?order=`); a requisition to the new order's form
  (`?requisition=`), to the request sourcing it and, approved and not
  yet sourced, to the new request's form (`ui.NewRfqFor`, for
  `procurement.rfq.manage`); a request to its requisition and to the
  order or contract its award created; a contract to the request that
  awarded it and to its call-off orders; a goods movement to its order;
  a supplier's spend to `/suppliers?number=`.
- **Spend below zero.** A supplier's or a month's spend is negative when
  credit memos exceed invoices; `ds.Chart` draws that as zero, so both
  charts are `ds.SignedChart`.
- **Page weight.** `TestPurchasingPagesWeigh` renders every list at its
  25 rows and every document with 25 lines in the fullest navigation and
  holds each under 80 KB (the heaviest, an order's page, at 65 KB with
  ten receipts and ten changes; it asked for 25 receipts a page and
  weighed 78 KB, so it reads ten, the rest by its own paging or in the
  receipts' list).
- **French.** A purchase order is a *bon de commande*, a requisition a
  *demande d'achat*, a request for quotation a *demande de prix*, a
  quotation an *offre*, a contract a *contrat* (a scheduling agreement a
  *programme de livraison*), a goods receipt a *réception de
  marchandises*, a return a *retour au fournisseur*, an order change a
  *modification*, a call-off an *appel* (a line is *appelée*), spend
  *dépenses*, a plant an *usine*, a company a *société*.
- **Left for a change with the full gate** (guarded files): the lanes'
  problem maps (`i18n.POProblems`, `POFormProblems`, `POChangeProblems`,
  `GRProblems`, `RequisitionProblems`, `RfqProblems`,
  `ContractProblems`, `SpendProblems`, `SpendDeliveryProblems`) in
  `operations_test.go`'s list.
- **What the API does not offer** (no screen invents it): a goods
  movement does not say whether it was reversed; a receipt takes no
  storage location of its own; an order change holds the values after
  and the totals before and after, not each value before; materials are
  found by exact number in a plant only; an order's document is plain
  text; `order_by` is documented as a comma-separated list but every
  keyset list takes one field (`internal/platform/pagination`).

## As built (batch 119 scaffold, 2026-12-10)

- Sales' screens (order to cash) are built by nine lanes as Purchasing's
  were (batch 118 scaffold above), each with its own files, which the
  central ones already call. The stems are `customers`, `quotations`,
  `salesorders`, `orderentry`, `billing`, `arinvoices`, `arreceipts`,
  `receivables` and `collections`. Their pages are at the top level
  (`/customers`, `/quotations`, `/sales-orders`, `/credit-blocks`,
  `/sales-prices`, `/billing`, `/customer-invoices`, `/receipts`,
  `/receivables/…`, `/collections`, `/dunning`, `/disputes`), beside
  payables' `/suppliers`, `/invoices` and `/payments`.
- The incoming payments' lane is named `arreceipts`, with the key prefix
  `ArReceipt` (`arreceipt.`) and the paths `ArReceipt…`, although its
  pages are under `/receipts`: `Receipt…` and `receipts.` are already the
  goods receipts' on a supplier's invoice, `goodsreceipts` and `GR`
  Purchasing's lane. The customer invoices' names begin with `ArInvoice`
  for the same reason (`Invoice…` is the suppliers').
- The module's placeholder row is replaced by thirteen rows, all
  `Planned` until their lanes build them, in five groups: master
  (customers), orders (quotations, sales orders, credit blocks, prices),
  billing (billing documents, customer invoices), receivables (incoming
  payments, aging, account statement) and collections (the worklist,
  dunning, disputes). Each is shown by the x-permission of its list's
  operation. The customers' is `partner.supplier.read`, which the
  contract gives `listBusinessPartners` in either role, so a person who
  reads suppliers is shown both rows.
- The pages the lanes link to each other by have their paths from the
  start, each in its own lane's `ui/<stem>.go` (`TestSalesPaths`): a
  customer and the form of its credit limit, a quotation, an order and
  its form, the billing of an order (`/billing/new?order=`), a billing
  document, a customer invoice, an incoming payment, a customer's
  account statement (`/receivables/statement?customer=`), a dunning run
  and a dispute.

## As built (batch 119, 2026-12-11)

Sales' screens, order to cash, each built from the page templates and
calling only operations that exist; an amount, a quantity, a charge, an
interest and a status shown are the API's, and the workspace computes
none (an order's open, delivered and billed quantities, a run's totals,
an aging's buckets and a statement's balances are read, never added).

- **Customers.** `/customers` (the partners' list in the customer role),
  `/customers/new`, `/customers/{id}` (company data, exposure, credit
  limits, sales data and price group; links to its orders, invoices and
  statement) and `/customers/{id}/credit-limit` (a first limit, a raise
  or a new validity waits for another person's approval, its request
  linked). Suppliers' and customers' list, form and page are one set of
  role-parameterised helpers.
- **Orders.** Quotations: `/quotations`, `/quotations/new`,
  `/quotations/{id}` (items, revisions and orders by ten; accept,
  decline, make the order), `/quotations/{id}/revise`. Sales orders:
  `/sales-orders` (status, company, credit block, number, customer),
  `/sales-orders/{id}` (items with confirmed, delivered and billed
  quantities, the customer's exposure while blocked, deliveries and
  billing documents by ten; confirm, cancel, release and reject the
  credit block, confirm a delivery), `/sales-orders/{id}/changes`,
  `/sales-orders/new` and `/sales-orders/{id}/edit` (the form, with
  `/sales-orders/new/suggestions`), `/credit-blocks` (the worklist) and
  `/sales-prices` with `/sales-prices/new`.
- **Billing.** `/billing` (status, company, number, one order),
  `/billing/new?order=`, `/billing/{id}` (post, cancel). Customer
  invoices: `/customer-invoices`, `/customer-invoices/new` (an invoice,
  a credit or a debit memo), `/customer-invoices/{id}` (post, reverse,
  the UAE e-invoice: made, sent, its content downloaded).
- **Receivables.** Incoming payments: `/receipts`, `/receipts/unapplied`,
  `/receipts/new` (a receipt applied to the open items ticked),
  `/receipts/{id}` (reset with a reason) and `/receipts/{id}/apply`
  (credit on account). `/receivables/aging` with its CSV and
  `/receivables/statement?customer=`.
- **Collections.** `/collections` (the worklist on a key date),
  `/dunning` with a new run, `/dunning/{id}` (notices by ten, their
  items and the disputed items; confirm, cancel), `/disputes` and
  `/disputes/{id}` (resolve by credit memo or write-off, close).

Decided at integration:

- **One name each.** `permReadSalesOrders`, `permWriteSalesOrders`,
  `permReadQuotations`, `permReadBilling`, `permWriteBilling`,
  `permReadCredit`, `permWriteCredit`, `permReadReceivables`,
  `permReadMaterials`; the operations `opSalesOrders`, `opSalesOrder`,
  `opBillingDocuments`, `opGetQuotation`, `opExposure`, and `opSupplier`
  for any read of a business partner. The customer filter of the orders'
  and the invoices' lists is `ui.CustomerFilter` (`customer_id`).
- **One helper each.** A customer typed in a form is found by
  `typedCustomer` (by number, else the one customer whose name begins
  so, the customer role on both reads), the order's, the invoice's, the
  quotation's and the statement's alike; `typedSupplier` shares its
  `typedPartner`. The order entry takes batch 118's form helpers
  (`formSaid`, `lineRefusedText`, `saidField`, `orderButtons`,
  `barredPage`, `addLineButton`, `option`, `materialFinder`), now named
  for any form (`ui.FormSaid`, `ui.LineRefusal`, `ui.OpStay`). An
  optional date is `optionalDay` beside `instantOf`. A read that fails
  without failing its page is logged by `warnUnread` or `lookupUnread`
  (operation, status, problem code, whether the API answered), the
  quotation's customers and the invoice's e-invoice connectors included.
- **A destructive action** is a `ds.ActionForm` with a `ds.DangerKind`
  button, as in batch 118: the dunning run's cancellation and the dispute
  case's closing, which the collections lane drew in a dialog opened by a
  button, are forms on the page, and a refused one keeps the reason typed.
- **Links between the lanes' screens**, each shown by the target's read
  permission and without a read more: a customer to its orders,
  invoices, statement and credit limit; a quotation to the orders made
  from it and, accepted with none yet, the order made from it in one step
  (`POST /quotations/{id}/order`: `createSalesOrder` with the quotation
  alone, human-only; refused, the quotation's page says why) instead of
  an empty order form; an order to its quotation, billing, the new
  billing document and its customer's credit limit; a billing document
  to its order, invoice, entries and credit memo; a dispute case to its
  customer and credit memos, a dunning notice to its debit memo, a
  disputed item to its case; anything else is shown as its number
  (`ui.codeLink`).
- **Page weight.** `TestSalesPagesWeigh` renders every list at 25 rows,
  every document with 25 items, and every new document's form at ten
  lines, as served (icons by reference), in the fullest navigation, and
  holds each under 80 KB; the heaviest is an order's page at 54 KB. An
  order's deliveries and billing documents and a run's notices are read
  ten at a time (the billing beyond them in `/billing?order=`): at 25 an
  order weighed 93 KB and a run 92 KB drawn inline. A quotation's
  revision opens with no new item and reads the chart only once one is
  added: 41 KB at 50 items where it weighed 88 KB. A form's line weighs
  2.6–2.9 KB, so the order's and the quotation's forms reach 91–95 KB
  at 25 lines: the design system's `ds.EditLines`, left for January.
- **French.** A quotation is a *soumission* (a supplier's in
  Purchasing stays an *offre*), a sales order a *commande client*, a
  billing document a *document de facturation*, a customer invoice a
  *facture client*, an incoming payment a *paiement* and the bank's
  receipt an *encaissement*, a dunning run a *relance*, a dispute a
  *litige*, a credit limit a *limite de crédit*, a credit memo a *note
  de crédit*, aging the *âge des comptes*, payment terms *conditions de
  paiement*.
- **Left for a change with the full gate** (guarded files): the lanes'
  problem maps (`i18n.CustomerProblems`, `QuotationProblems`,
  `SalesOrderProblems`, `OrderEntryProblems`, `BillingProblems`,
  `ArInvoiceProblems`, `ArReceiptProblems`, `ReceivableProblems`,
  `CollectionProblems`) in `operations_test.go`'s list.
- **What the API does not offer** (no screen invents it): a dunning
  run's disputed items come whole in `getDunningRun`, without paging, so
  a run of many weighs with them; `listDunningRuns` and
  `listDunningNotices` take no customer, so a customer's page cannot
  lead to its dunning.
- **Later** (no lane built them): a dispute case's creation
  (`createDisputeCase`) and the customer's disputes from its page
  (`listDisputeCases?customer_id=`), a customer's change and blocking,
  credit limit changes' approval from the screens, a sales order's
  outbound delivery and goods issue for stocked items, bad debt relief.


## As built (guarded1, 2026-12-11)

The full-gate follow-up of batches 118 and 119 (guarded files):

- **Problem maps held to the contract.** Purchasing's (`i18n.POProblems`,
  `POFormProblems`, `POChangeProblems`, `GRProblems`,
  `RequisitionProblems`, `RfqProblems`, `ContractProblems`,
  `SpendProblems`, `SpendDeliveryProblems`) and Sales' (`CustomerProblems`,
  `QuotationProblems`, `SalesOrderProblems`, `OrderEntryProblems`,
  `BillingProblems`, `ArInvoiceProblems`, `ArReceiptProblems`,
  `ReceivableProblems`, `CollectionProblems`) are in
  `operations_test.go`'s list; every code they explain is one an
  operation the screens call answers (no gap).
- **A credit limit change's request leads to its page.** Its summary
  links to `/customers/{id}/credit-limit?company=<legal entity>`, the
  change's own `customer_id` and `legal_entity_id`, with no read more.
  That page is the form that sets the limit, which `credit.limit.write`
  opens, so the link is drawn only for a person who holds it (an
  object read's `linkNeeds`), as a customer's page and a sales order's
  draw theirs; an approver who reads limits alone sees the summary
  without it.


## As built (guarded2, 2026-12-12)

The full-gate follow-up of batch 120 (guarded files):

- **Home shows the companies only** (polish 2's step, merged here with
  the full gate since `home.go`'s handler is guarded): the "screens are
  coming" banner, the "Coming to the workspace" tile and card, the "Your
  work" list, their texts and `ui.Jobs` are gone; nothing batch 120
  added refers to them.
- **Problem maps held to the contract.** Stock and supply's
  (`i18n.OutboundProblems`, `MaterialProblems`, `MaterialFormProblems`,
  `MovementProblems`, `InvCountProblems`, `ValuationProblems`,
  `MrpProblems`, `SopProblems`) are in `operations_test.go`'s list;
  every code they explain is one an operation the screens call answers
  (no gap).
- **The approvals lead to Stock and supply's pages**, each the most
  specific page of the request's object, read by the operation that
  read the summary, so whoever sees the summary may open it (no
  `linkNeeds`): a material change's summary links to the change's own
  page (`ui.MaterialChangePath`), where the values asked for, the
  material's and the possible duplicates are, rather than the
  material's (`ui.MaterialPath`, one link further; a material a change
  creates is pending until approved); an inventory difference's to its
  count document (`ui.CountPath`).
- **An S&OP plan's request is summarised** (found here): `sop_plan` was
  read (`getSopPlan`) but had no summary, so its request's page failed
  as if the API had (the API's answer was no refusal). Its summary is
  the version's number, company code, first and last day, number of
  lines and status, linked to the version's page (`ui.SopPlanPath`);
  no quantity is summed.

## As built (guarded3, 2026-12-13)

The full-gate follow-up of batch 121 (guarded files):

- **Problem maps held to the contract.** Controlling's
  (`i18n.CenterProblems`, `HierProblems`, `IntOrderProblems`,
  `CoReportProblems`, `ProfitCtrProblems`, `CostPlanProblems`,
  `SettleProblems`, `AllocProblems`) are in `operations_test.go`'s list;
  every code they explain is one an operation the screens call answers
  (no gap, no code dropped).
- **The approvals lead from a center change to the change's own page**
  (`ui.CenterChangePath`, link text `center.change.open`, "Open the
  change"), as a material change's summary does: there are the values
  asked for, which the approver judges, and the cost center, profit
  center or hierarchy it changes, one link further. The centers' and
  hierarchies' pages list only the changes waiting, so a decided
  change is reached from its request by this link alone (review round
  1's nit, applied at the coordinator's request; the first cut linked
  the hierarchy's or center's page by the change's kind). The page
  reads with `ledger.cost_center.read`, the permission `getCenterChange`
  hides the summary by, and the principals' names, which ask for none,
  so whoever sees the summary may open it (no `linkNeeds`).

## As built (guarded4, 2026-12-14)

The full-gate follow-up of batch 123 (guarded files):

- **Problem maps held to the contract.** Administration's
  (`i18n.UserProblems`, `AccessRoleProblems`, `OrgUnitProblems`,
  `AgentAdminProblems`, `ConnProblems`, `HookProblems`,
  `ChangeReqProblems`; the numbering's screens have none) are in
  `operations_test.go`'s list; every code they explain is one an
  operation the screens call answers (no gap, no code dropped).
- **The approvals lead from a configuration change to the change
  request's page** (`ui.ChangeRequestPath`, link text
  `object.open.change_request`, "Open the change request"), where the
  proposed configuration, its findings and its simulation are. The page
  reads with `config.change.read`, the permission
  `getChangeRequest` hides the summary by, so whoever sees the summary
  may open it (no `linkNeeds`).
- **Batch 122's problem maps held to the contract** too
  (`i18n.FixedAssetProblems`, `AssetPostProblems`, `DeprRunProblems`,
  `LeaseProblems`, `SavedRepProblems`, `RevRecProblems`,
  `AssetRetProblems`, `MetricProblems`, `ExploreProblems`,
  `ExploreDrillProblems`, `ExploreForecastProblems`,
  `ExploreProcessProblems`). The stricter test found one code no
  operation answers: `analytics.watcher_metric_removed`, which is a
  failed watcher's `failure_code` (ADR-0077), never a refusal. It moved
  from `MetricProblems` to its own `i18n.MetricFailures`, which the
  watcher's page explains its failure by; the text is unchanged and
  every refusal code stays.

## As built (screens polish 1, 2026-12-10)

From the product owner's try-out (desktop Chrome, 1500–2500 px), fixed
in the design system once for every screen (`erpds.css`, the blocks
marked polish1):

- A filter bar is a grid whose fields share its rows (CSS subgrid):
  labels on one row, set on their inputs, inputs on the next, a help or
  an error under its own input; in a list's bar the buttons take the
  last two columns of the first line, in its inputs' row, where the
  window gives the bar three columns (a media query: a query of the
  bar's own width would make it a size container, which collapses in a
  box sized by its content); elsewhere (a bar in a card, a phone) they
  follow the fields. A field with help no longer stands higher than one without, and
  a label that wraps in French or a wider font moves no input. A form's grid of
  fields shares its rows the same way. `e2e/layout_test.go` holds fourteen
  lists with a filter bar, and the gallery's, to it in English and French
  at 1280 px.
- A table's text wraps between its words (never inside a word), a
  tag's and a status's too; figures, dates and buttons keep to one
  line; a column of text
  is at least 6rem wide, so a name never stands one word a line; cells
  have 12px of padding instead of 16. The lists fit a 1440 px window and
  scroll in their frame only below their narrowest width (the rule
  "keep to one line only in a table" of batch 116 is replaced).
- A form inside a card (start a close, propose a payment run) ends in a
  plain row of its buttons, not in a form page's bar.
- The navigation's "Manual journal entries" and the posted entries'
  title "Journal" are one name: "Journal entries" (*Écritures de
  journal*) for the row and the parked entries' list, "Posted entries"
  (*Écritures comptabilisées*) for the journal of posted entries.

## As built (screens polish 2, 2026-12-11)

From the product owner's try-out of 11 December 2026 (a laptop,
1200–1512 px, light and dark), fixed once in the design system
(`erpds.css`, the blocks marked polish2, and `internal/web/ui/ds`):

- **Tables wrap only long text.** An identifier (`erp-code`), a date
  (`time`), an amount, a number (`data-num`), a tag and a status keep to
  one line, and so does a first column's link; a column of names or text
  is at least 12rem wide; a table wider than its card scrolls in the
  card, never the page. Stored free text that may hold raw ids (a
  journal header, a reason, a note, a description) is `ds.Excerpt`: two
  lines at most, cut with an ellipsis, broken anywhere, its whole text
  in a title. A partner is `ds.Party`: its name (a link where it has a
  page), its number on a muted line under it, the number alone when the
  API gives no name (it replaces "name (number)").
- **A column empty on every row of the page is left out** (`ds.Table`
  renders each cell first, a cell is empty when it holds no text but a
  dash and no control or picture). Never left out: the first column, a
  numeric column, a sortable column and one the foot fills, so a total
  keeps its place and a sort its header. The rule is per page of a list,
  so a column may come and go between pages; the product owner's ask was
  a quieter table, and a header with nothing under it says nothing.
- **Row actions** are `ds.Actions`: links set apart by a rule, on one
  line (the house banks' list and the reports' bank reconciliation).
- **Filter bars**: no help under a date (the browser's picker says the
  format; the help is still under a text filter). A bar's columns are at
  least 9.5rem and its buttons take one column, the submit in the inputs'
  row and "Clear filters", a link-styled small button, under it: four
  filters and the buttons stand on one line from 1200 px with the
  navigation open. From 1400 px a select takes two columns, and in a
  form's grid at least 30rem wide always, so its choice is read whole.
  The file input is a dashed picker with a design-system button.
- **Navigation**: every group has a heading (Finance: General ledger,
  Payables, Treasury, Close, Reporting; Purchasing: Ordering, Sourcing,
  Receiving, Analysis), in both locales. From 900 px the navigation is
  sticky, as tall as the window, scrolls on its own and opens scrolled
  to the current row (`scroll-initial-target`, a third down; a browser
  without it shows the top, as before).
- **Decisions** on an object page (a purchase order, a supplier invoice,
  a payment run, a consolidation run, a supplier, a period, a tax
  return) are `ds.Decisions`: one compact row of buttons first in the
  page's body, under its header, in the same order everywhere (primary
  first). A decision without fields is its button; one with fields, a
  consequence to read or a danger opens under its button (a `details`
  disclosure, no script), the danger form keeping its consequence and
  its required reason, open again when the server refuses a field. One
  primary button per page: an opened decision's submit is plain.
- **Home** shows the companies only: the "screens are coming" banner,
  the "Coming to the workspace" tile and card and the "Your work" list
  (the navigation again) are gone; counts per screen would need reads
  the home handler (a guarded file) does not make, so none is shown.
- `e2e/layout_test.go`'s `TestWideListInTheBrowser` holds the gallery's
  wide list to it at 1200 and 1512 px: inputs and button on one line,
  no one-line value on two, no excerpt over two lines, the empty
  columns gone, no sideways scroll of the page.
- Left as they are: `TestFilterBarsInTheBrowser`'s 1280 px check of the
  fourteen lists is unchanged; a list's column that a person filters on
  is still left out when every row of the page is empty in it.
- **The Sales screens** (batch 119, merged in) follow the same rules: a
  customer in a list or a header fact is `ds.Party` (`ui.PartyName`);
  reasons and a receipt's text are `ds.Excerpt`; the quotation, sales
  order, customer invoice, billing document, incoming payment, dunning
  run and dispute case put their decisions in `ds.Decisions`; a
  customer's companies' and limits' links, a receipt's apply and a
  blocked order's limit are `ds.Actions`; no format help under a date
  (a key date's meaning stays); navigation headings Master data,
  Selling, Invoicing, Receivables, Collections management.


## As built (batch 120 scaffold, 2026-12-11)

- Stock and supply's screens are built by nine lanes as Sales' were
  (batch 119 scaffold above), each with its own files, which the central
  ones already call. The stems are `outbound`, `stock`, `materials`,
  `materialform`, `movements`, `invcounts`, `valuation`, `mrp` and `sop`,
  their key prefixes `Outbound`, `Stock`, `Material`, `MaterialForm`,
  `Movement`, `InvCount`, `Valuation`, `Mrp` and `Sop`. Their pages are at
  the top level (`/outbound-deliveries`, `/stock`, `/materials`,
  `/stock-movements`, `/counts`, `/valuations`) but for planning's, under
  `/planning/` (`plans`, `runs`, `sop`). The physical inventory's names
  begin with `InvCount` (`Count…` is the bank statements'), the
  valuation's never with `Revaluation` (the foreign currency
  revaluation's).
- The module's placeholder row is replaced by ten rows, all `Planned`
  until their lanes build them, in five groups: the material master
  (materials and their valuation), the warehouse (stock, stock
  movements), shipping (outbound deliveries), counting (count documents,
  counts due) and planning (material plans, planning runs, S&OP). The
  plan had the valuation as a group of its own; it joins the material
  master's (SAP keeps it a view of the material master), so that no group
  heading names its one row. Each row is shown by the x-permission of its
  list's operation (`materials.material.read`,
  `inventory.valuation.read`, `inventory.stock.read`,
  `shipping.delivery.read`, `mrp.plan.read`, `mrp.sop.read`).
- The pages the lanes and the sales order link to each other by have
  their paths from the start, each in its own lane's `ui/<stem>.go`
  (`TestStockPaths`). A list filtered by a material and a plant takes the
  material by its number (`material`, what a person types) and the plant
  by its id (`plant_id`), the delivery performance's `FieldMaterial` and
  `FieldPlant`: the stock of a material, its material documents and the
  form that values it. The form of an outbound delivery takes the sales
  order's id in `order`, as the billing's does; the form of a movement
  its type in `type`.
- A sales order's page links to the form that delivers it from stock
  ("Deliver from stock") for a person who may `shipping.delivery.write`,
  when the order is confirmed, neither blocked for credit nor complete,
  and an item that stands is of a material the availability check
  confirmed (it checks only a material kept in stock), or, on an order
  without a plant, of any material: the API decides, and the form says
  why it refuses. Its deliveries link a goods issue's outbound delivery
  (for `shipping.delivery.read`) and its material document and its
  reversal's (for `inventory.stock.read`, a new column) to their pages.
- The approvals' summaries of a material change and of an inventory
  difference are not linked to the material's and the count's pages in
  the scaffold: their test is `approval_draft_test.go`, a guarded file, so
  the change would not be screens-only. It is left for a step under the
  full gates.

## As built (batch 120, 2026-12-12)

Stock and supply's screens, nine lanes on the page templates, each
calling only operations that exist; a quantity, a value, a price and a
status shown are the API's, and the workspace adds none to another (a
location's stocks, a count's differences, a run's lines and a plan's
consensus are read, never summed).

- **Outbound deliveries** (outbound). `/outbound-deliveries` (status tabs,
  company, delivery and sales order number), `/outbound-deliveries/new?order=`
  (a confirmed sales order delivered from a storage location),
  `/outbound-deliveries/{id}` (items with the stock at their location,
  partial goods issues, trade compliance, closure, proof of delivery,
  timeline) with `POST …/{id}/pick`, `goods-issue`, `reverse`,
  `reverse-partial`, `close-short`, `cancel`, `release`,
  `proof-of-delivery`, and `/outbound-deliveries/{id}/partial` (GET, POST).
- **Stock** (stock). `/stock` (by material, plant, storage location,
  stock type and day), `/stock/batches` and `/stock/batches/{id}`,
  `/stock/serial-numbers` and `/stock/serial-numbers/{id}`: three tabs of
  one page under the Stock row, read only.
- **Materials** (materials). `/materials` (status, plant, type, group,
  number, GTIN), `/materials/{id}` by tab (plants and descriptions,
  units, stock, valuation, planning, changes, each behind its
  permission), `/material-changes`, `/material-changes/{id}` and
  `POST /material-changes/{id}/confirm-not-duplicate`.
- **The material's forms** (materialform). `/materials/new` and
  `/materials/{id}/edit` (GET, POST; `createMaterial`, `updateMaterial`
  at the form's ETag).
- **Stock movements** (movements). `/stock-movements` (plant, material,
  type, reason), `/stock-movements/new?type=` (GET, POST; 561, 501, 201,
  551, 311, 301 and the stock type transfers 321–350),
  `/stock-movements/{id}` and `POST /stock-movements/{id}/reverse`.
- **Physical inventory** (invcounts). `/counts`, `/counts/due`,
  `/counts/new` (GET, POST), `/counts/{id}` with `POST …/{id}/count`,
  `recount` and `post`.
- **Valuation** (valuation). `/valuations` (material, plant),
  `/valuations/new` (GET, POST), `/valuations/{id}` with
  `POST …/{id}/price` (danger: posts the difference) and `…/{id}/class`.
- **Material planning** (mrp). `/planning/plans`, `/planning/plans/new`,
  `/planning/plans/{id}` and `/planning/plans/{id}/edit` (GET, POST; a
  merge patch of what differs); `/planning/runs`, `/planning/runs/new`
  (GET, POST) and `/planning/runs/{id}` (with `?part=status`, which a
  queued run's page asks for every 2 s).
- **S&OP** (sop). `/planning/sop`, `/planning/sop/new` (GET, POST),
  `/planning/sop/{id}` with `POST …/{id}/submit` and `…/{id}/fix`, and
  `/planning/sop/{id}/edit` (GET, POST: only the lines changed, at the
  version read).

Decided at integration:

- **Material changes at `/material-changes`** (`ui.MaterialChangesPath`),
  not under `/materials`: there a change's page `/materials/changes/{id}`
  and a material's form `/materials/{id}/edit` both matched
  `/materials/changes/edit`, and the mux refused to start. The routes
  are a table of the lanes' routes functions (`screenRoutes`), the
  warehouse group's constant `NavGroupStorage`, a material's stock and
  valuation rows `materialStockRows` and `materialValuationRows`.
- **One lookup of plants and storage locations** (`storage_lookup.go`):
  `listOrgUnits` filters by no parent, so `orgUnitsBy` reads one page
  (500, by code) of a kind and a status and says why not, `unitsUnder`
  keeps a plant's storage locations and `unitOptions` offers them by code
  and name. The stock's, the counts', the movements' and the valuation
  form's lookups and the filters' `plantOptions` call it; the filters
  now offer up to 500 plants (were 100). The outbound form keeps its own
  wrapper on the company's `orgUnits`: it reads the order's company, keeps
  active plants' locations under the order's plant and offers each as
  plant/location.
- **One constant per permission**: `permValuationRead`/`Write`
  (`inventory.valuation.*`), `permMrpPlanRead` (`mrp.plan.read`),
  `permMaterialWrite` (`materials.material.write`, the form's too).
- **A save says so**: the material form's 303 carries `done=saved`; the
  material's page says it was saved (unless a change waits, whose notice
  stays), the change's page that it was saved as that change, which
  applies once approved.
- **One copy less**: a delivery's and an S&OP version's first read with
  its ETag are `readTagged` with their `docRead` (the whole-tree lint's
  one duplicate).

The lanes' defaults, for the product owner to overrule in January:

- outbound: every status first (tabs: created, goods issued, reversed,
  closed short, cancelled); an order's only storage location is chosen.
- stock: every plant's stock as it is now (no day typed); a storage
  location is offered once a plant is chosen; batches and serial numbers
  are the same page's tabs.
- materials: 25 a page; the changes' list opens on the waiting ones; a
  tab the person may not read opens the first.
- materialform: a new material is a trading good; ticking a storage
  location ticks its plant.
- movements: 25 documents a page, 40 lines a document's page; the unit
  is the material's base unit unless typed; a reversal is offered only on
  a type the form posts.
- invcounts: the counts due open on the first plant; a new document
  takes up to 100 material numbers.
- valuation: the plant is chosen before the form, which then asks the
  price in its company's currency.
- mrp: plans and runs 25 a page, the newest run first; a queued run's
  page asks again every 2 s.
- sop: every status first; a new review spans 3 months (the API's
  default); submitting is the draft's primary decision, fixing the second.

What the API does not offer (no screen invents it): `listOrgUnits` has no
parent, kind-by-company or company filter for a plant's storage
locations; no text search of materials (number and GTIN alone); no list
of valuation classes (typed); `createMaterialValuation` does not pad an
amount to the currency's decimals (the form sends what is typed);
`listMaterialDocuments` has no date, location or reference filter;
`listBatchStock` takes one `batch_id`; the duplicate description's 409
names the duplicates only in its detail; a `SopPlan` carries no company
name; `listSopPlans` returns every version with all its lines; an
`MrpRun` has no advice per line; the goods issue sends no batches or
serial numbers.

Left for a change with the full gate (guarded files; done in guarded2,
below): the lanes' problem
maps (`i18n.OutboundProblems`, `MaterialProblems`, `MaterialFormProblems`,
`MovementProblems`, `InvCountProblems`, `ValuationProblems`,
`MrpProblems`, `SopProblems`) in `operations_test.go`'s list; the
approvals' links from a material change's and an inventory difference's
summaries to `ui.MaterialPath` and `ui.CountPath`
(`approval_draft_test.go`).

## As built (theme1, design system 2.2, 2026-12-12)

The product owner's design system moved to version 2.2 (versions 2 and 2.1
on 11 December, 2.2 on 12 December); the workspace follows it.

- **Tokens regenerated.** `tokens.css` is the design system's own
  `tokens.css` (generated by its `tools/tokens.py` from `tokens.json`)
  under this file's header: the Paper, Stone, Slate, Graphite and Indigo
  ramps as primitives, every semantic token mapped onto them in both
  themes (brand indigo-600, info cyan, chart series 1 and the sequential
  ramp indigo, `chart-range-1` … `-3`), the `gradient-*-start`/`-end`
  stops and `on-gradient-brand`. The font stacks are the design system's
  (Segoe UI, Menlo and Consolas named after IBM Plex; still no font file).
  This supersedes the Defaults' "brand colour is the design system's blue"
  and "the navigation is dark in both themes".
- **Stylesheet merged, not replaced.** `erpds.css` is a three-way merge of
  the design system's `bundle.css` (version 1 the base, 2.2 theirs, this
  file ours), so every workspace change to the bundle (logical
  directions, no font import, `data-num` columns, the switch and option
  marks) and the workspace's additions stay. From 2.1/2.2 it takes: the
  square search box (`.erp-input-group--search` in place of `--pill`,
  which nothing rendered), the filter bar's flex rules and labelled
  search (`.erp-field--search`; the workspace's own grid filter bar of
  polish 1 and 2 still lays the bar out, so these rules have no effect on
  its screens), the side navigation's edge, the generated palette rules
  and the gradient fill, the surfaces and the chart marks' ink. Left out,
  as no screen draws them: the complex charts (Sankey, treemap, donut,
  funnel, bullet, scatter, Gantt, box plot), the colour and gradient
  foundations' gallery classes, the palettes' side-by-side gallery grid
  and the banner.
- **The shell.** The shell renders no palette attribute, so it is the
  Indigo palette, header and side navigation, in both themes. Graphite
  and Stone work from the attribute alone
  (`data-erp-sidebar="graphite|stone"` on `.erp-shell`, with
  `data-erp-topbar` for the header), as does the solid fill
  (`data-erp-sidebar-fill="solid"`); `prefers-contrast: more` draws the
  solid fill whatever the page says. From 900px the navigation is as
  tall as the window (polish 2 already capped it there and stuck it to
  the top), so its gradient reaches the window's foot on a short list and
  while it sticks; a page shorter than the window scrolls by the header's
  height, as before, and the navigation's last entry is always reachable
  (a clip that saved those 48px hid it, the review found, and was
  dropped).
- **Surfaces.** `.erp-surface--brand`, `.erp-surface--tint` and
  `.erp-stat--featured` are in the stylesheet; `ds.Stat` has `Featured`
  for the one tile a dashboard leads with (the gallery shows it). No
  screen takes a brand surface yet.
- **Contrast checked in the browser.** `TestShellPalettesInTheBrowser`
  sets each palette, fill and theme on a page and checks the navigation
  is a two-stop gradient unless solid (or asked for more contrast) and
  that its text and the header's read at 4.5:1 or more as the design
  system checks them: the primary text on both stops and through the
  hover and current item's layers, the secondary text on the stops. The
  lowest measured is 5.34:1 (Stone, light: the secondary text on
  stone-200, the gradient's end stop and the solid fill), the design
  system's own figure.
- **A person's palette is not built.** Choosing Graphite or Stone per
  person needs a stored preference (a user setting in the API or the
  session's store), read with the session and rendered as the shell's
  attributes, and a control to change it: outside the screens-only
  paths, a tracker item for a step under the full gate (po:2026-12-12).
  Decided by default, for the product owner to overrule: the deployment
  shows Indigo until then.

## As built (batch 121 scaffold, 2026-12-13)

- Controlling's screens are built by eight lanes as Stock and supply's
  were (batch 120 scaffold above), each with its own files, which the
  central ones already call: `internal/web/<stem>.go` with an empty
  routes function in `screenRoutes`' table and an empty inventory in
  `Screens`, `ui/<stem>.go` with its paths, `ui/<stem>_test.go` with an
  empty components function in `components()`, and a block of keys under
  its prefix. The stems are `centers`, `profitcenters`, `hierarchies`,
  `costplans`, `coreports`, `intorders`, `settlements` and `allocations`,
  their prefixes `Center`, `ProfitCtr`, `Hier`, `CostPlan`, `CoReport`,
  `IntOrder`, `Settle` and `Alloc` (`ProfitCenter…` are the journal's and
  the invoices' fields, `Order…` Purchasing's and Sales').
- The module's placeholder row is replaced by seventeen rows, all
  `Planned` until their lanes build them, in five groups: master data
  (cost centers, profit centers, segments, hierarchies, center changes),
  cost planning (plan versions, plan lines), internal orders (the orders,
  settlement runs), period-end (allocation cycles, allocation runs,
  statistical key figures) and management reporting (plan/actual, plan
  comparison, center balances, margin, profitability). Each row is shown
  by the x-permission of its list's operation (`ledger.cost_center.read`,
  `controlling.plan.read`, `controlling.order.read`,
  `controlling.allocation.read`, `controlling.key_figure.read`,
  `controlling.margin.read`, `controlling.profitability.read`).
- Every page is at the top level (`/cost-centers`, `/profit-centers`,
  `/segments`, `/hierarchies`, `/center-changes`, `/plan-categories`,
  `/plan-lines`, `/plan-actual`, `/plan-comparison`, `/center-balances`,
  `/margin-report`, `/profitability`, `/internal-orders`,
  `/settlement-runs`, `/allocation-cycles`, `/allocation-runs`,
  `/key-figures`); a second list of a resource is never under the first
  (`/internal-orders/runs/{id}` beside `/internal-orders/{id}/settle`
  would both match `/internal-orders/runs/settle`, the mux's panic of
  batch 120). The paths the lanes link to each other by are there from
  the start (`TestControllingPaths`): the center change's page
  (`CenterChangePath`, built by the hierarchies' lane, linked from the
  centers'), an internal order's settlement and its settlements
  (`IntOrderSettlePath`, `IntOrderSettlementsPath`, built by the
  settlements' lane, linked from the order's page). The reports' query
  fields besides the existing ones are declared once in `ui/coreports.go`:
  `period_from`, `period_to`, `plan_category_id`, `hierarchy_node_id`.
- The permissions the lanes share are declared once in `operations.go`:
  `permChangeCenters` (`ledger.cost_center.change`), `permReadIntOrders`
  (`controlling.order.read`) and `permReadPlans`
  (`controlling.plan.read`); `TestControllingPermissions` holds them to
  the contract's operations until the lanes use them.
- The Purchasing pages' weight test renders its pages as served, icons by
  reference to the sprite, as the Sales pages' does: with every icon
  drawn inline, Controlling's seventeen rows took five of its pages over
  its 80 KB (a purchase order from 78 to 90 KB in the test, not as
  served). The budget is unchanged.
- No screen outside Controlling links to it yet: the journal entry's
  lines carry a center's code only, not its id, and the approvals'
  center change summary's link waits for a step under the full gates
  (its test, `approval_draft_test.go`, is guarded; built in guarded3).

## As built (batch 121, 2026-12-13)

Controlling's screens, eight lanes on the page templates, each calling
only operations that exist; an amount, a variance, a margin and a status
shown are the API's, per currency, never summed across currencies or
computed in the workspace. Every write but a center's texts and the
segments' and hierarchies' own is the person's (x-agent false, human
only), and every request about a center waits in Approvals as a center
change, which the screens say and link.

- **Cost centers** (centers). `/cost-centers` (company, code; tabs
  active, pending, rejected, all), `/cost-centers/{id}` (company, texts,
  periods with category, profit center and locks, hierarchy paths, its
  changes with the waiting one on top), `/cost-centers/new` (GET, POST),
  `/cost-centers/{id}/edit` (texts, saved at once at the center's ETag),
  `/redate`, `/lock` (danger) and `/move` (GET, POST each, a request).
- **Profit centers and segments** (profitcenters). `/profit-centers`
  (status tabs, company, segment, code), `/profit-centers/{id}`,
  `/profit-centers/new`, `/{id}/edit`, `/redate`, `/lock` (danger),
  `/move`, `/assign` (GET, POST each); `/segments`, `/segments/{id}` with
  its profit centers, `/segments/new` and `/segments/{id}/edit`.
- **Hierarchies and center changes** (hierarchies). `/hierarchies` (kind
  tabs, code, standard or alternative), `/hierarchies/new`,
  `/hierarchies/{id}` (the tree as an accordion),
  `/hierarchies/{id}/nodes/{node}` with `…/add`, `rename`, `move`,
  `remove` and `/hierarchies/{id}/place` (GET, POST each, a center
  change at the tree's ETag); `/center-changes` (pending first) and
  `/center-changes/{id}` with its approval request linked.
- **Cost planning** (costplans). `/plan-categories`, `/plan-categories/new`,
  `/plan-categories/{id}` (its first 25 lines of a company's year) with
  `POST …/lock` and `…/unlock` (danger), `/plan-categories/{id}/copy`
  (GET, POST; replacing a planned target asked on a danger button);
  `/plan-lines` (company, year, version, center, account, batch),
  `/plan-lines/new` (a batch typed in lines) and `/plan-lines/upload` (a
  CSV within the API's 1 MB), each with a batch key made once per form.
- **Management reports** (coreports), reads alone: `/plan-actual` and
  `/plan-comparison` (`?by=cost|profit`, the comparison also
  `account`), `/center-balances` (`?by=cost|profit`), `/margin-report`
  and `/profitability`; one filter bar (company, year, periods, plan
  versions, center, hierarchy node, account, customer by number) and a
  signed chart of the API's variance or margin per currency beside each
  table.
- **Internal orders** (intorders). `/internal-orders` (status tabs,
  company, responsible cost center, code, type), `/internal-orders/new`,
  `/internal-orders/{id}` (six reads: budget against actual costs, the
  settlement rule, actual costs by account and period, budget changes)
  with `POST …/release` and `…/close`, and `…/budget`, `…/budget-change`,
  `…/budget-transfer`, `…/settlement-rule` (GET, POST each).
- **Settlement** (settlements), posting: `/internal-orders/{id}/settlements`
  with `POST …/settlements/{settlement}/reverse` (danger),
  `/internal-orders/{id}/settle` (GET, POST; danger); `/settlement-runs`,
  `/settlement-runs/new` (the preview, a POST used as a read, then the
  start: 202), `/settlement-runs/{id}` (polling `?part=status` every 2 s
  while the run or its reversal runs) with `POST …/reverse` (danger).
- **Allocations** (allocations), posting: `/allocation-cycles`,
  `/allocation-cycles/new`, `/allocation-cycles/{id}` (segments and
  runs), `/allocation-cycles/{id}/run` (GET, POST; danger);
  `/allocation-runs` (all, in force, reversed), `/allocation-runs/{id}`
  with `POST …/reverse` (danger); `/key-figures`, `/key-figures/new`,
  `/key-figures/{id}` (values in a period with the API's total) and
  `/key-figures/{id}/post` (GET, POST: values per cost center).

Decided at integration:

- **One rule for a form's key** (`keptOrNew`, `entry_form.go`): a form the
  screen's own checks refuse is drawn again with the key it was sent with
  (nothing was sent under it, so a resubmit stays one request); one the
  API refuses with a fresh key (the API keeps its refusal under the key,
  so the corrected form is another request). The internal order's create
  form kept its key after the API's refusal, so a corrected order was
  answered with the first refusal; the hierarchies', profit centers',
  segments', an order's four forms and the plan forms drew a fresh key
  after the screen's own refusal. Each form's test says both. The
  posting forms (settle, settlement run and reversals, allocation run and
  reversal, key figure posting, plan batch and upload with their batch
  key) already did, with a resubmit test against the real API.
- **One constant per permission**: `controlling.order.settle` is
  `permSettlePost` (settlements.go), which the order's close uses too.
- **One helper where two lanes wrote the same**: `ui.ChosenText`; the
  reports read and offer the plan versions through the plan lane's
  `costPlanVersions` and `costPlanOptions`; a form's fields with the
  links to the wrong ones are `saidWrong` and a form's actions
  `formActions` (`ui/values.go`; the whole-tree lint's one duplicate).
  The center and profit center lookups stay per lane: each reads other
  statuses, companies or orders and refuses differently.
- **Links across lanes, no further read**: an order's responsible cost
  center and its rule's receiver, an allocation cycle's receivers and a
  run's sender lead to the cost center's page for a person who may read
  cost centers (`centerLink`). The lanes' own links stand: an order to its
  settle form and settlements, a center to its hierarchies and changes, a
  profit center to its segment and back, the reports' rows to their
  centers, settlements and runs to their orders and entries.

The lanes' defaults, for the product owner to overrule in January:

- centers: the list opens on active, 25 rows; a center's page puts the
  waiting change on top; a new center is asked its company first, its
  validity from the company's today, its profit centers the active ones,
  its place one of the standard hierarchy's nodes.
- profitcenters: active first; a profit center's changes newest first; a
  person who sees one company has it ticked.
- hierarchies: the kind's tabs, cost centers first; the center changes
  pending first, then the latest.
- costplans: versions by code; a version's page shows a company's year
  of lines, the first company until chosen; a copy is 100% until typed;
  a batch's company is chosen before its lines (its currency).
- coreports: the company's year (the workspace clock's year on the
  reports by center), periods open, the first version by code and the
  next one compared.
- intorders: the list opens on released, by code; an order's costs are of
  the workspace's year until chosen.
- settlements: the settle form and a new run in the company's year
  today; the preview before the start; a run's page asks again every 2 s.
- allocations: a key figure's posting in the company's year; runs of
  every kind first (all, in force, reversed).

What the API does not offer (no screen invents it): no reason on a
settlement's or an allocation run's reversal (the operations take no
body); no text search of centers or orders (codes alone); no flat list of
a hierarchy's nodes (`getHierarchy` returns the tree); plan/actual and
balances of one company and year; no list of order types, allocation
kinds or settlement receivers' kinds (typed, explained by code); no
product costing.

Left for a change with the full gate (guarded files, guarded3; done
there, see As built (guarded3)): the
lanes' problem maps (`i18n.CenterProblems`, `HierProblems`,
`IntOrderProblems`, `CoReportProblems`, `ProfitCtrProblems`,
`CostPlanProblems`, `SettleProblems`, `AllocProblems`) in
`operations_test.go`'s list; the approvals' center change summary's link
to the change's page (`ui.CenterChangePath`) or its center or hierarchy
(`approval_draft_test.go`). For January: a multi-segment cycle's form
(the form creates one segment; the page shows several), the plan
versions' page defaulting to the first company, the reversals' missing
reason (above).

## As built (batch 122 scaffold, 2026-12-13)

- Finance's fixed assets, leases and revenue recognition and
  Controlling's analytics are built by nine lanes as Controlling's were
  (batch 121 scaffold above), each with its own files, which the central
  ones already call. The stems are `fixedassets`, `assetpostings`,
  `deprruns`, `leases`, `savedreports`, `revrec`, `assetretire`,
  `metrics` and `explore`, their prefixes `FixedAsset`, `AssetPost`,
  `DeprRun`, `Lease`, `SavedRep`, `RevRec`, `AssetRet`, `Metric` and
  `Explore`. No stem is `assets` (`internal/web/assets.go` is the static
  files', a guarded file) and none begins with `report` (`Report…` are
  Finance's reports): the saved reports are `SavedRep…`.
- Finance gains two groups after the closes, each a heading: assets and
  leases (fixed assets, asset acquisitions, the asset clearing account's
  items, retirements, transfers, depreciation runs, the asset history
  sheet, leases, lease runs) and revenue recognition (revenue contracts,
  recognition runs). Controlling gains analytics (saved reports, report
  runs, metric watchers, alerts, explore, process maps): analytics is no
  module of its own, the modules being fixed (Home to Administration).
  The seventeen rows are `Planned` until their lanes build them, each
  shown by the x-permission of its list's operation
  (`assets.asset.read`, `leases.contract.read`, `revenue.contract.read`,
  `analytics.report.read`, `analytics.watcher.read`,
  `analytics.alert.read`), the asset history sheet's by
  `getAssetHistorySheet`'s (`assets.asset.read`), the explorer's by
  `getAnalyticsModel`'s (`analytics.query.run`, so the explorer shows
  beside Purchasing's spend analysis) and the process maps' by
  `getProcessMap`'s (`processmining.log.read`). The assets' group key is
  `NavGroupFixedAssets`, not `NavGroupAssets`: gosec's G101 reads
  "GrouPASSets" as a password, as it read "GrouPWarehouse" (batch 121).
- Every page is at the top level (`/fixed-assets`, `/asset-acquisitions`,
  `/asset-clearing-items`, `/asset-impairments`, `/asset-retirements`,
  `/asset-transfers`, `/depreciation-runs`, `/asset-history-sheet`,
  `/leases`, `/lease-runs`, `/revenue-contracts`, `/revenue-runs`,
  `/saved-reports`, `/report-runs`, `/metric-watchers`, `/metric-alerts`,
  `/analytics`, `/process-maps`). The paths the lanes link to each other
  by are there from the start (`TestAssetPaths`, `TestAnalyticsPaths`):
  an asset's page to the forms that acquire, impair, retire and transfer
  it (`NewAcquisitionForAsset`, `NewImpairmentFor`, `NewRetirementFor`,
  `NewTransferFor`, each taking the asset in `ui.FieldAsset`, `asset`),
  a clearing item to its acquisition (`NewAcquisitionFor`, the line in
  `ui.FieldSource`), the explorer to a new saved report holding its
  query (`NewSavedReportFor` takes the explorer's form values as they
  are, "" values left out: the saved reports' form reads the same fields).
- The permissions the lanes share are declared once in `operations.go`:
  `permReadAssets` (`assets.asset.read`), `permPostAssets`
  (`assets.asset.post`), `permWriteRevenue` (`revenue.contract.write`)
  and `permWriteReports` (`analytics.report.write`); the analytics
  query's is `spend.go`'s `permSpendAnalytics`.
  `TestAssetAndAnalyticsPermissions` holds them to the contract.
- A confirmed sales order's page links "Revenue contract" to
  `ui.NewRevenueContractFor(order)` for a person who may create one
  (`revenue.contract.write`). The API creates an order's contract by
  itself once it is confirmed and refuses a second
  (`revenue.contract_exists`), so the revenue lane's form is to find the
  order's contract first (`listRevenueContracts?sales_order_id=`) and
  lead to it rather than offer a form the API refuses (decided by
  default for the lane, listed for January).

## As built (batch 122, 2026-12-13)

Finance's fixed assets, leases and revenue recognition and Controlling's
analytics, nine lanes on the page templates, each calling only
operations that exist; every amount is the API's with its currency,
never summed across currencies or computed in the workspace (the
explorer's chart is one per currency), and every posting is the
person's (human only) under a once-only Idempotency-Key.

- **Fixed assets** (fixedassets). `/fixed-assets` (active first; tabs
  planned, retired, cancelled, all; company, class, cost center,
  number), `/fixed-assets/{id}` (overview, `?view=schedule`,
  `?view=movements`), `/fixed-assets/new`, `/fixed-assets/{id}/edit`
  (only what differs is sent) and `POST …/cancel` (danger).
- **Asset postings** (assetpostings). `/asset-clearing-items` (what is
  left first), `/asset-acquisitions` with `/new` and `/{id}` with
  `POST …/reverse` (danger), `/asset-impairments` with `/new` (an
  asset's, at its version) and `/{id}`.
- **Depreciation runs** (deprruns). `/depreciation-runs`,
  `/depreciation-runs/new` (a GET form answered by the preview, then the
  start's danger form), `/depreciation-runs/{id}` (polling every 2 s),
  `/asset-history-sheet` with its CSV and `/asset-order-expenses`.
- **Leases** (leases). `/leases` (active first), `/leases/new`,
  `/leases/{id}` (payments or schedule by tab) with `/edit` and
  `POST …/activate` (danger), `/lease-runs` with `/new` (danger) and
  `/{id}`, `/lease-liability-split`.
- **Revenue recognition** (revrec). `/revenue-contracts` (drafts first),
  `/revenue-contracts/new?order=` (leads to the order's contract),
  `/revenue-contracts/{id}` with `/edit` (a draft's obligations) and
  `POST …/activate`, `/revenue-runs` with `/new` and `/{id}`.
- **Retirements and transfers** (assetretire). `/asset-retirements` and
  `/asset-transfers` (each also by `?asset=`), `/new` (an asset's form, or
  the company and the asset's number first), `/{id}` with
  `POST …/reverse` (danger, a reason).
- **Saved reports** (savedreports). `/saved-reports` (mine; shared with
  me; removed), `/saved-reports/new` (prefilled from the explorer),
  `/saved-reports/{id}` (run on current data, schedule, shares to its
  owner alone, removal) with `/schedule`, `/shares/new` and
  `POST …/shares/{share}/end`; `/report-runs` and `/report-runs/{id}`
  with the API's CSV.
- **Metric watchers** (metrics). `/metric-watchers` (active first),
  `/metric-watchers/new`, `/metric-watchers/{id}` with evaluate, pause,
  snooze, resume and remove; `/metric-alerts` (open first) and
  `/metric-alerts/{id}` with `POST …/acknowledge`.
- **Explore** (explore). `/analytics` (one metric by up to three
  dimensions, a company and a year, at most 50 rows),
  `/analytics/documents`, `/analytics/forecast`, `/process-maps` and its
  event log as one CSV.

Decided at integration:

- **Keys**: every form keeps its key after the screen's own refusal and
  takes a fresh one after the API's (`keptOrNew`). Every money-posting
  write has a resubmit test against the real API; the integration added
  the acquisition's reversal, the impairment, the transfer and both
  reversals of retirements and transfers (sent twice, posted once).
- **No permission value has two constants**; the lanes' own
  (`permFixedAssetChange`, `permDeprRunStart`, `permLease…`,
  `permRevRec…`, `permSavedRep…`, `permMetric…`, `permExploreProcess`)
  name values the scaffold's do not.
- **One helper where lanes wrote the same**: `companyNames`,
  `modelSection` (the analytics model's metrics or dimensions, for the
  watchers, the explorer and the saved reports), `statusTabsOf`,
  `neededNumber`, `assetByNumber`, `ui.journalNotice`,
  `ui.dangerActions` beside `formActions`, `ui.settleErrors`.
- **Links, no further read**: an asset's page lists its acquisitions,
  impairments, retirements and transfers (by `?asset=`) and its
  company's depreciation runs (the runs have no asset filter); a lease
  its company's lease runs (no contract filter); a revenue contract its
  sales order (`ui.SalesOrderPath`, for a reader of orders); a saved
  report its runs; the explorer "Save as report"; entries their journal
  pages for a reader of entries (an asset's movements were not gated).
- **A sales order's revenue contract**: the API creates it once the order
  is confirmed, so the order's link leads to it; the link is offered to
  a reader of contracts too, who is led to the contract, or told they
  may not create one when there is none yet.
- **gosec G710** at the contract's two redirects: a fixed path and the
  contract's typed UUID (`#nosec`, as the other screens say).
- **The components' render test** refuses a write only when it is made
  from a line no earlier refusal has passed through (`writeSitesOf`,
  `ui_test.go`) rather than every write of every page in turn, which
  grew with the square of a page's size.

The lanes' defaults, for the product owner to overrule in January:

- fixedassets: active first; the schedule in the leading ledger and the
  workspace's year; each list row's net book value in its first ledger.
- assetpostings: the clearing items of the company's year, what is left
  first; acquisitions and impairments latest posting first; an
  impairment a loss until chosen.
- deprruns: the preview before the start; a run's page asks again every
  2 s; the history sheet by class.
- leases: active first; 25 payments or schedule lines a page; a run in
  the company's year today.
- revrec: drafts first; a run in the company's year today.
- assetretire: latest posting first, 25 a page; a share as a percentage.
- savedreports: my active reports by title; a run on current data drawn
  at once, nothing kept.
- metrics: active watchers and open alerts first; a new watcher monthly,
  "above".
- explore: largest first, 50 rows, the chart of the first 12; documents
  25 a page; process maps purchase to pay.

Done with the full gate in guarded4 (As built (guarded4)): the batch's
problem maps (`i18n.FixedAssetProblems`, `AssetPostProblems`,
`DeprRunProblems`, `LeaseProblems`, `SavedRepProblems`,
`RevRecProblems`, `AssetRetProblems`, `MetricProblems`,
`ExploreProblems`, `ExploreDrillProblems`, `ExploreForecastProblems`,
`ExploreProcessProblems`) in `operations_test.go`'s list.

For January, not built: lease payment amounts typed with their decimals
(no source of a currency's digits); an asset's `held_for_sale_from`;
metric watchers with more than one filter; the forecast's scenarios;
saved reports in Excel, as charts and edited; cancelling a depreciation
run. And the review's backlog (batch 122, none blocking): the schedule
and share forms are drawn for a non-owner or a removed report, the API
refusing the write (`savedreports_forms.go:55`); a removed report's
shares still offer "End" (`savedreports_page.go:168`); "Save as report"
drops the explorer's year and company (`explore.go:144`); after the
screen's own refusal an acquisition's reversal takes the ETag read again
where retirements keep the one sent (`assetpostings_acq.go:142`); no
`etag.Format(version)` fallback when an answer has no ETag
(`assetretire_docs.go:186`, `assetpostings_acq.go:142`,
`assetpostings_imp.go:123`, `revrec_contracts.go:88`); the history
sheet's CSV refusal names the reports' way back (`deprruns_sheet.go:183`).

## As built (batch 123 scaffold, 2026-12-14)

- Administration is built by eight lanes as Controlling's and Finance's
  were (batch 121 and 122 scaffolds above), each with its own files,
  which the central ones already call. The stems are `users`, `roles`,
  `orgunits`, `agents`, `connectors`, `webhooks`, `changereqs` and
  `numbering`, their prefixes `User`, `AccessRole`, `OrgUnit`,
  `AgentAdmin`, `Conn`, `Hook`, `ChangeReq` and `Numbering`. No stem
  begins like a guarded file of `internal/web` (`config…`, `session…`,
  `auth…`, `security…`, …): the change requests are `changereqs`, the
  batch stays screens-only. `Role…` are the consolidation's fields and
  `agent.` keys exist, hence `AccessRole` and `AgentAdmin`; `Hook…` and no
  name holding "secret" or "token", which gosec's G101 reads as a
  credential. The second wave's lanes (oversight, controls, risks,
  records) are not in this scaffold.
- Administration's one built row, the service's status (`/health`,
  public), moves into a group of its own, monitoring. Fifteen `Planned`
  rows join it in five groups before it, each shown by the x-permission
  of its list's operation: access (users `listPrincipals`, roles
  `listRoles`, SoD rules `listSodRules`: `identity.access.read`), the
  organisation (org units `listOrgUnits`: `tenancy.org.read`; number
  ranges `listNumberRanges`: `config.version.read`), configuration
  (change requests `listChangeRequests` and regression suites
  `listRegressionSuites`: `config.change.read`; configuration versions
  `listConfigVersions`: `config.version.read`; country packs
  `listCountryPacks`: `config.change.read`), integration (connectors and
  integration messages `listConnectors`, `listWMSMessages`:
  `integration.connector.read`; webhooks `listWebhookSubscriptions`:
  `integration.webhook.read`) and AI and agents (agent sessions
  `listAgentSessions` and recommendations `listRecommendations`:
  `agents.session.read`; AI policy `getAiPolicy`:
  `agents.ai_policy.read`). The companies stay under Finance (a path is
  in the table once). The group keys (`NavGroupAccess`,
  `NavGroupOrganisation`, `NavGroupConfiguration`, `NavGroupIntegration`,
  `NavGroupAI`, `NavGroupMonitoring`) are declared in the batch's block at
  the end of `i18n/keys.go`, not beside the other groups, so the long
  aligned block of the design system's words is not rewritten.
- Every page is at the top level. The paths the lanes link to each other
  and to Finance's companies by are there from the start
  (`TestAdminPaths`). A company's page has a builder at last,
  `ui.CompanyPath(id)` (the companies' list links by it; the org units'
  lane adds `NewCompanyPath` and `CompanyEditPath` under it). By the mux
  rule a role assignment's and a company access's end are top level
  (`/role-assignments/{id}/end`, `/company-access/{id}/end`), and the
  connectors' messages are `/integration-messages`, never
  `/connectors/messages` beside `/connectors/{id}/edit`.
- The permissions the lanes share are declared once in `operations.go`:
  `permManageAccess` (`identity.access.manage`), `permManageOrg`
  (`tenancy.org.manage`), `permReadConfig` (`config.change.read`, which
  the approvals' config_change summary now hides its read by,
  `approval_object.go`) and `permReadWebhooks`
  (`integration.webhook.read`); `permReadAccess`, `permReadCompanies`,
  `permReadConnectors`, `permReadRecommendations`, `permReadOperations`
  and `permCancelOperations` existed. `TestAdminPermissions` holds them to
  the contract.
- The plan's operations checked against the contract: all exist. What
  differs from the plan's words: the end operations are `endCompanyAccess`
  and `endSodRule`; a regression suite's page reads `getRegressionSuite`;
  `listConfigVersions` filters by `is_active`, not `active`;
  `listTMSMessages` and `listGTSMessages` have no `purchase_order_id`
  filter (WMS's alone); `getSchema` asks for no permission;
  `listPrincipalNames` asks for `identity.self.read`. x-agent:false (so
  human-only routes): every write of principals, role assignments,
  company access, roles, grants and SoD rules, every webhook write, the AI
  policy's read, usage and change, `activateChangeRequest` and
  `decideRecommendation`; the tenancy, connector, other change-request
  and regression-suite writes are not.
- Decided by default, listed for January: the icons (people, person-key,
  scales, organization, number-symbol, wrench, beaker, code, globe,
  puzzle-piece, mail-inbox, plug-connected, bot, sparkle, shield, server);
  number ranges in the organisation's group though their read is the
  configuration versions'; the monitoring group holding the status row
  alone until the second wave's background jobs and audit evidence join
  it.

## As built (batch 123, 2026-12-14)

Administration, eight lanes on the page templates, each calling only
operations that exist. Who may do what, what leaves the system and how
the books are configured change here, so every write is the person's:
human-only where the contract says x-agent:false, hidden without its
operation's x-permission and answered 403 with no form, sent at the
document's ETag under the form's once-only Idempotency-Key, and refused
only by the API, whose code is shown, never pre-empted.

- **Users** (users). `/users` (people first, a tab each for agents and
  services; active first; 25 by name), `/users/new`, `/users/{id}` (who
  it is, how a person made here comes to sign in, an agent's profile,
  its roles and companies with their periods), `/users/{id}/edit`,
  `POST /users/{id}/block` (danger, a reason), `/users/{id}/roles/new`,
  `/users/{id}/companies/new`, `POST /role-assignments/{id}/end` and
  `POST /company-access/{id}/end` (danger).
- **Roles** (roles). `/roles` (by code; active, inactive, all),
  `/roles/new`, `/roles/{id}` (its grants valid today or all, its holders
  today linked to their user's page), `/roles/{id}/edit`,
  `/roles/{id}/permissions/new` (a typed code with suggestions that say
  they are not the API's catalog), `POST …/permissions/{grant}/end`
  (danger); `/sod-rules` (in force today, or all), `/sod-rules/new`,
  `/sod-rules/{id}` with `POST …/end` (danger).
- **Org units and companies** (orgunits). `/org-units` (company, kind,
  status), `/org-units/new`, `/org-units/{id}` (its parent and the units
  under it) with `/edit` (a merge patch) and `POST …/activate`,
  `…/block` (danger, a reason), `…/unblock`. On Finance's pages, for
  `tenancy.org.manage` alone: `/companies/new`, `/companies/{id}/edit` and
  the same three decisions; a company's page links its units.
- **Agents** (agents). `/agent-sessions` (every status first),
  `/agent-sessions/{id}` (its tool calls, inputs in their fields' order,
  and its recommendations), `/recommendations` (open first, newest first)
  and `/recommendations/{id}` (its object linked by kind: a supplier
  invoice, where it is decided, a change request, a purchase order, each
  for a reader of it), `/ai-policy` with the month's usage (the most
  costly principals first) and `/ai-policy/edit` (only what differs sent;
  a change that widens routes, models or documents to models is the
  dangerous kind, confirmed before it is sent).
- **Connectors** (connectors). `/connectors` (by kind),
  `/connectors/new?kind=` (the kind's fields; a vault reference, never a
  secret), `/connectors/{id}` with `/edit` (settings replaced as a whole;
  a kind without fields typed as JSON), `POST …/enable` and `…/disable`
  (danger, a reason); `/integration-messages` with a tab each for WMS,
  TMS and GTS, linked to their connector, delivery and material document.
- **Webhooks** (webhooks). `/webhooks` (not deleted first; an endpoint
  shown without its query), `/webhooks/new` and `/webhooks/{id}/edit`
  (HTTPS endpoint, event types by context as the AsyncAPI contract names
  them, `TestHookEventTypes`), `/webhooks/{id}` with ping, pause, resume,
  replay from a day, rotate and delete (the last three danger), its
  deliveries by status and day, `/webhooks/{id}/deliveries/{delivery}`
  with `POST …/redeliver`. The signing key is drawn once, on the create's
  or rotation's own POST answer: no redirect, address, cookie or log
  carries it, and a replayed request says it was shown already.
- **Change requests** (changereqs). `/change-requests` (drafts first),
  `/change-requests/new` (from the active configuration version; the
  document sent value by value as typed, never decoded into floats) and
  `/{id}/edit` (a merge patch), both multipart; `/change-requests/{id}`
  with simulate (followed on its progress page every 2 s), submit,
  withdraw (danger, a reason) and activate (`config.change.activate`,
  human-only, danger: every company's configuration changes);
  `/regression-suites` by version, `/regression-suites/new` and
  `/regression-suites/{id}`.
- **Numbering** (numbering), read only. `/number-ranges` (company,
  document type, fiscal year) and `/number-ranges/{id}`;
  `/config-versions` (newest first) and `/config-versions/{id}` (the
  document by section, a change request linked for its reader);
  `/custom-fields/{entity}`; `/country-packs` and
  `/country-packs/{country}/{version}` (the packs are read only, PO).

Decided at integration:

- **One helper where lanes wrote the same**: `ui.dangerFieldForm` (a
  danger with its one field: the user's block, the webhook's replay) and
  `unreadIn` (`doc_read.go`: a read the API did not give, not found or
  its refusal on a page of its own, explained by the screen's codes),
  which the users', SoD rules', agents' and webhooks' lanes each wrote
  and `docRefused` now calls; `docRead.to` is a way back other than the
  list (a delivery's leads to its subscription).
- **No permission value has two constants**: `permReadConfigVersions`
  (`config.version.read`) in `operations.go` replaces the change
  requests' and the numbering's copies; the lanes' own
  (`permAgentAdminPolicyRead/Manage`, `permConnManage`, `permHookManage`,
  `permChangeReqPropose/Activate/Suites`) name values no other constant
  does, and `TestAdminPermissions` holds each to the contract.
- **A grant's period** (`identity.backdated_grant`,
  `invalid_validity`, `invalid_end`) is refused by the same rules on a
  person's role or company and on a role's permission: the users' pages
  say it in the roles' words. The agent-approval, overlap and version
  refusals keep each screen's words, which say what to do there.
- **Links checked at both ends**: a role's holders to `ui.UserPath`;
  the number ranges and versions to the change requests (for a reader
  of them); a recommendation to its change request or purchase order
  (for a reader of it); the org units and the companies both ways.
- **Every write** names its `HiddenBy` and, where the contract says
  x-agent:false, `HumanOnly` (`TestScreensAgainstTheContract`); every
  write's form carries its key (`formKey`, `formFields`), kept after the
  screen's own refusal and fresh after the API's (`keptOrNew`). The org
  units', companies', connectors' and other change-request writes are
  not x-agent:false in the contract: the web still offers them to people
  only (no agent signs in to it), hidden by their permission.
- **The navigation's weight**: Administration's rows took every page
  3.6 KB heavier, and the reports' fullest pages (open items, ledger
  reconciliation) over ADR-0052 §10's 100 KB. The limit stays; a row is
  lighter: its icon is the bare svg with the icon's class (`navGlyph`)
  and its name a plain span, which the rail hides by
  `.erp-sidenav-item > span:not(.erp-tag)`. Every page is now some 320
  bytes lighter than before the batch.
- **The agents' tests' model price** (`ref.model_price`, the default
  model's) is inserted `ON CONFLICT DO NOTHING` in the package's own
  database, the same row every time and immutable; no test of the
  package needs it absent, so `-shuffle` cannot reorder it into a
  failure.
- **A form sent again** (a new connector, a new or changed change
  request) may be refused `request.idempotency_key_reused` rather than
  replayed: the generated client writes a free-form object in map order
  and the API hashed the raw body. Nothing was created twice and the
  screen said the form was already sent. Fixed in the API by the step
  canon (ADR-0008 As built, review:batch123): a JSON body is compared
  in its canonical form, so the form, the AI policy's too, is replayed.

The lanes' defaults, for the product owner to overrule in January:
users open on people, active first; roles by code, a role's grants valid
today; SoD rules in force today; org units by code; agent sessions of
every status, recommendations open first, usage of the current month;
connectors by kind, messages on WMS; webhooks not deleted first, the
key shown once in a read-only field under a warning (no copy button:
the plan's, left for January); change requests drafts first, a new
one from the active version, a simulation polled every 2 s; number
ranges by document type, versions newest first.

For the product owner (not decided by a lane): company and org unit
writes are not x-agent:false in the contract (hidden by
`tenancy.org.manage` alone); no operation lists the fiscal calendars
(the new company's form offers those the companies keep), the permission
codes (the grant form takes a typed code) or the webhook event types
(typed from the AsyncAPI contract); a change request's activation is
tested against a stub only. Two security questions wait for him: a person made on
the users' page cannot sign in until the operator binds them to the
tenant's identity provider (the control plane's operation, not the
tenant API's); and access administration asks for no fresh sign-in
(step-up) before a grant, a block or an AI policy change.
**Answered 2026-12-15 (product owner): yes to both.** The Users page now
binds a person to one of the tenant's active identity providers, replaces
and removes the binding, under `identity.principal.bind` (idpbind,
ADR-0031 As built (idpbind)). The API now asks for a sign-in with a
second factor within 5 minutes before a role grant, a block, an AI policy
change, a binding or its removal (ADR-0031 As built: step-up), and the
workspace keeps the form across that sign-in (ADR-0052 As built: step-up);
the try-out's sign-in stand-in asks for the second factor on a page of its
own (ADR-0031 As built: step-up, step 3). Since 2026-12-17 (product owner)
the access forms that end a person's role or company access, grant or end
a role's permission, and make or end a segregation-of-duties rule ask for
it too, and keep the form the same way (ADR-0052 As built: step-up, six
more forms); binding is kept apart from administering access by a rule
the tenant makes (ADR-0031 As built: binding apart from access).

Done with the full gate in guarded4 (As built (guarded4)): the batch's
problem maps (`i18n.UserProblems`, `AccessRoleProblems`,
`OrgUnitProblems`, `AgentAdminProblems`, `ConnProblems`, `HookProblems`,
`ChangeReqProblems`) in `operations_test.go`'s list, and the approvals'
config_change summary's link to the change request's page. Not built,
as planned: personal data, migration runs, applying a country pack, a
richer status page, and the second wave (background jobs, audit
evidence, controls, risks, records).

## As built (batch 135, risks, 2026-12-19)

Administration's second wave, lane risks: the risk register (ADR-0078
§10-§12, §15) on the page templates, calling `listRisks`, `createRisk`,
`getRisk`, `updateRisk`, `closeRisk`, `listRiskRatings` and
`createRiskRating` (the plan's seven, as the contract names them on
main), and `listControls` and `listPrincipals` as the forms' choices.
None of the seven is x-agent:false, so none is human-only; every write
is hidden without `grc.risk.write` and answered 403 with no form.

- `/risks`: the register as the API orders it (the inherent score
  first, highest first), filtered by status, category (its exact text),
  a least inherent score (4, 8, 12, 16 or 20) and ordered by the
  residual score instead; 25 to a page. Each row shows both scores as
  "score (likelihood × impact)", the dash where a risk was never rated
  residually.
- `/risks/{id}`: its category, owner, who rated it before and after its
  controls, its controls (a retired one said so) and its ratings, the
  latest first, 25 to a page (`?ratings=` the next). While it is open,
  for a writer: "Change the risk", a new rating (a fold: kind, likelihood,
  impact; its own key and no If-Match, which the contract does not take)
  and closing for good (danger, with the reason the API keeps, at the
  version read). A closed risk, or one of a status the workspace does not
  know, offers nothing.
- `/risks/new` and `/risks/{id}/edit`: the owner among the tenant's
  active people for a person holding `identity.access.read`, else the
  person themselves (named by `listPrincipalNames`) and the risk's owner;
  the controls among the library's active ones for a person holding
  `grc.control.read` (else the page says it could not be read), each a
  checkbox, with those the risk names already (a retired one offered to
  untick). The change sends a merge patch of what differs, the controls
  as a whole when the set differs (an empty list when every one is
  unticked); a rating is never changed there.
- Defaults decided (for January): the register opens on every status,
  as the API lists it; the new risk's owner is the person themselves;
  the least-score choices are the 5 × 5 matrix's band edges; open is a
  warning tag, closed neutral; the nav row sits in a new Compliance group
  (`NavGroupCompliance`, icon warning) before Monitoring, which the
  controls' and records' lanes share.

## As built (batch 135, lane oversight, 2026-12-19)

The second wave's background jobs and audit evidence (oversight.go and
its ui/, i18n and e2e files; no scaffold: the lane added its own rows
to routes.go, the inventory, the navigation and the locale files). Two
rows in the monitoring group: Background jobs (`/operations`, under
`platform.operation.read`) and Audit evidence (`/audit-exports`, under
`audit.evidence.export`).

- **Background jobs**: the list (listOperations) by status tab and kind,
  newest first, the kind in words over its code (one the workspace has
  no words for by its code); a job's page (getOperation) with its
  progress, who started it, its result member by member and the problem
  that failed it. A queued or running job's page asks for its status
  every 2 s (204 while it runs, the page again once it ends: never
  slept on) and offers its cancellation (cancelOperation) to a holder
  of `platform.operation.cancel`, sent with the ETag read when it is
  sent, because a job's version moves with its progress. A check of
  the audit chain shows its verdict: verified or not, the last number,
  the events and anchors checked and the first number not verified.
- **Audit evidence**: the exports' list (listAuditEvidenceExports) by
  status and company; the form (createAuditEvidenceExport) of the
  companies, chosen from those the person may see, the default company
  ticked, and the company's previous calendar month; an export's page
  (getAuditEvidenceExport), polled while queued, with what it holds, the
  chain's check, and its files, the manifest first, each with its
  SHA-256. A file (getAuditEvidenceExportFile) is downloaded as the API
  answers it: `application/octet-stream`, `Cache-Control: no-store`,
  the page's CSP, an attachment named by the export's id and the file's
  name when the name is safe. The API's refusal
  (`audit.client_addresses_withheld`, `audit.evidence_changed`,
  `audit.evidence_not_completed`) is a page of its own with the way back.
  The workspace shows every file and lets the API decide.
- **Checking the chain** (verifyAuditChain) has a form of its own,
  `/audit-exports/verify`, linked from the exports' list for a holder of
  `audit.chain.verify`, with an optional first and last number, and
  leads to the check's job.

Where the contract differed from the plan: the check of the chain needs
`audit.chain.verify`, not the export's permission, and runs at once
(its 202 names a job already succeeded); listOperations, cancelOperation
and verifyAuditChain are not x-agent:false (the exports are, and are
human-only on the screens). `i18n.OversightProblems` is not yet in
`operations_test.go`'s list (a guarded file): the batch's full-gate
step adds it.

The lane's defaults, for the product owner to overrule in January: both
lists newest first, 25 to a page, every status first; the export form on
the default company and the previous calendar month; the manifest first
among the files; the note on client addresses informative only.

## As built (batch 135, integration, 2026-12-19)

The four lanes of the second wave merged into one Compliance group
(`NavGroupCompliance`, one key and one label per language), placed after
AI and agents and before Monitoring, so the service's status stays
Administration's last row. Its order follows the officer's work from
what could go wrong to what is kept: Risks, Controls, Control matrix,
Retention, Legal holds, Archiving runs. The oversight lane's Background
jobs and Audit evidence stay in Monitoring, before Status. The
`grc.control.read` permission is one constant (`permGrcControlRead`,
controls.go) for the controls' and the risks' screens. The records'
lane (retention, legal holds, archiving runs, human-only writes,
downloads never cached) and the controls' lane (the control library,
its tests, sign-offs and matrix) recorded their pages in the tracker's
leaves rather than here. Every GRC operation now has a screen, and the
uGRC reason left the coverage map with them.

## As built (batch 135, the navigation's weight, 2026-12-19)

The Compliance group's eight rows took the reports' fullest page, the
ledger reconciliation, to 102,434 bytes, over ADR-0052 §10's 100 KB
(open items 101,635, trial balance 99,592). The limit stays, as in
batch 123, and the test's data and pages stay as they were: the
navigation, drawn on every page and growing with every screen, is drawn
lighter instead. A row is a link without a class (`.erp-sidenav > a`,
the close link apart, in the stylesheet, `navAttrs`), its icon the svg
without the icon's class (`.erp-sidenav > :is(a, span) > svg` sized as
`.erp-icon`, `navGlyph`), and a group's heading a plain `p`
(`.erp-sidenav > p:not(.erp-sidenav-head)`); the rail hides the names
and headings by the same structure. Nothing a person sees, reaches or
hears changed: the icons stay `aria-hidden`, the names stay in the
links, the current row keeps `aria-current="page"`, a planned row keeps
its classes. The navigation went from 22,037 to 16,575 bytes (a row
about 141 bytes, 183 before), every page 5,462 bytes lighter: 96,972,
96,173 and 94,130 bytes for the three pages, 5.3, 6.1 and 8.1 KB under
the limit. A row's floor is now its sprite reference (some 80 bytes of
the 141, the path being the assets' wiring and not a screen's); the
tables' cells are at the floor batch 123 set.

## As built (dsrest, the second set of charts and the fonts, 2026-12-21)

The product owner's requests of 11–12 December that had not reached the
app (PO 21 Dec 2026, "proceed as recommended as part of the UI fixes and
enhancments").

- **The second set of charts** (`ds/figure.go`): `Sankey`, `Treemap`,
  `Donut`, `Funnel`, `Bullet`, `Scatter`, `Gantt` and `BoxPlot`, each in
  the gallery and drawn by the server as SVG like `Chart`: whole units
  only (geometry by integer arithmetic, `math/bits` where a product could
  overflow; the donut's segments are dashes along a circle whose
  `pathLength` is 1000, so no angle is computed), every mark a tab stop
  whose label and tooltip name it with its exact value, a word beside
  every colour (labels, legends), and the same numbers as a table one
  click away, with a share column where the chart shows shares (the
  catalog's `ds.chart.percent`, the figure in the locale's digits). A
  value at or below zero is not drawn by the part-of-whole and flow
  charts and stays in their table. The design system's v2.1/v2.2 sources
  for these charts (`40-charts-complex.css`, the gallery) were not on
  this machine (the coordinator's `designsystem/` holds version 1 and
  the `ds2` copy is gone), so they follow version 1's chart rules and
  tokens (the categorical, positive, negative, total and track colours,
  and theme1's `ink-*` label colours), with eleven rules added to
  `erpds.css` for their marks; their details may differ from the
  artifact's gallery and are listed for the product owner.
- **Fonts not served yet.** The design system's sources hold no font
  file. On this machine only IBM Plex Sans 3.005 (TTF, four weights,
  with its OFL licence) exists, inside an unrelated Go module's cache;
  Plex Sans Arabic and Plex Mono are not here. Nothing was downloaded
  (the lane's brief: a download needs the product owner's yes), so the
  font stacks stay as they were and the tracker's leaf stays open
  (served since: As built (fonts, 2026-12-22) below).
- **Where each chart stands** (decided by default, listed for the
  product owner; a chart only where the screen already has its data, no
  API change):
  - Sankey, on the liquidity forecast (`/cash/forecast`, the coordinator's default for the cash flow view): per currency, the opening balance and the top liquidity items (level 0, which add up to the total, so nothing counts twice) that bring cash in, through the periods' flows, to the items that take it out and the balance at the last period's end; a negative opening balance stands with what goes out, a negative closing balance with what comes in.
  - Treemap, on the spend analysis (`/purchasing/spend`): every supplier of the answer by its number and name with its share of the currency's spend, per currency, in place of the bar chart of the eight largest.
  - Donut, on the spend analysis (`/purchasing/spend`): each currency's spend under and off contract, the two parts the API divides it into, with their shares (contract compliance).
  - Bullet, on the delivery performance (`/purchasing/delivery-performance`): each supplier's observed lead time against the planned one, in whole days.
  - Funnel, on the process maps (`/process-maps`): the cases at each step of the most frequent variant (each activity's case count, whatever the variant), with the share of the first step.
  - Scatter, on the profitability report (`/profitability`): the page's segments (customer and item key) by net revenue across and margin up.
  - Gantt, on the lease contracts' list (`/leases`): the page's contracts from commencement to end on one time axis, their status in the tooltip and table; without today's line, as the list reads no company date.
  - BoxPlot: on no screen; no API answer gives a spread (quartiles), and the workspace computes no statistic.
- **The batch's review and budgets (dsrest integration, 2026-12-22).** A
  mark sized by whole units the drawing adds up, which is no figure of
  the API's, says its name alone and no value (`SankeyNode.Unvalued`,
  `SankeyLink.Note`): the forecast Sankey's periods node, and its "other
  items in" and "other items out" nodes, which stand for the top items
  beyond the six largest by their whole units without their sign (each
  item and its exact amount stay in the page's items table). A share is
  of the whole the API gives when the screen has it (`Donut.Whole`,
  `Treemap.Whole`): the spend donut's of the currency's spend, drawn only
  when neither part is below zero; the supplier treemap's of the
  currency's spend, since the answer may hold only the 25 suppliers with
  the most (its sub-title then says so), and no share without that
  total. The delivery performance's bullet chart draws the first 20
  suppliers of its table and says so. `TestChartBudgets` holds the six
  pages to a page's 100 KB and 30 ms at their largest; the Sankey of every
  item and the bullet of every supplier went over (133 KB each).

## As built (fonts, 2026-12-22)

The product owner's "yes, download the IBM Plex fonts" (PO 2026-12-22,
asked 11–12 Dec): the workspace serves IBM Plex itself. Decided by
default, for the product owner to overrule:

- **The files.** IBM's own WOFF2 files of github.com/IBM/plex, as the
  coordinator downloaded them (Plex Sans 1.3.6, Plex Mono 2.5.0, Plex Sans
  Arabic 1.1.0), byte for byte, in `internal/web/static/fonts`, with
  their licence, the SIL Open Font License 1.1 with IBM's copyright and
  reserved font name, beside them (`IBM-Plex.LICENSE`, the three
  families' licence files being one text; line ends made Unix). Like
  htmx's, the licence is in the repository beside the files it covers
  and is not served; the font files keep IBM's own name and licence
  fields. The repository has no third-party notices file to name it in.
- **Only what is drawn.** Weights 400 and 600, the only two the
  stylesheets set (a `b` or `strong`, 700, is drawn with 600, the
  nearest); no italic, which no stylesheet or component asks for (a
  browser slants the regular face if one ever does). Mono has 600 too: a
  code (`ds.Code`) stands in table heads, totals and titles, which are
  600. Sans and Mono are IBM's split subsets Latin1 (English, French and
  the western European languages, the euro), Latin2 (central European
  letters, more currency signs) and Pi (spaces such as French's narrow
  no-break space, arrows, maths), each with IBM's `unicode-range`, so a
  page fetches only the files its text needs, usually the two Latin1
  files. Cyrillic, Greek and Vietnamese (Latin3) are left out: their
  characters fall to the system font. Arabic is one file a weight
  (IBM ships no split), its range the Arabic blocks alone (U+0600–06FF,
  0750–077F, 0870–08FF, FB50–FDFF, FE70–FEFF), so a page without Arabic
  text never fetches it. Fourteen files, 331,676 bytes in all; a Latin
  page fetches about 44 KB (Sans 400 and 600, Latin1).
- **Served as the other static files.** `fonts/fonts.css` holds the
  fourteen `@font-face` rules (`font-display: swap`: the text shows in
  the system's font at once and changes when the font arrives; no
  `local()`, so every machine draws the same files). It is not a file of
  its own on a page: `loadAssets` serves it at the head of the tokens'
  stylesheet, each `url()` rewritten to the font's content-hashed path,
  so no template changed and a page makes no extra request before the
  fonts. A `url()` naming anything but a WOFF2 file beside it fails
  start-up, as does a `.woff2` file that is not WOFF2. The fonts are
  `font/woff2`, `public, max-age=31536000, immutable`, with every
  response's security headers. The Content Security Policy is
  unchanged: `default-src 'self'` covers fonts. The stacks in
  `tokens.css` are unchanged.
- **Tests.** `TestFontsServed` walks the served tokens' stylesheet: every
  face's family, weight, style, `swap` and range, every url served as
  the embedded file with its headers, every embedded font named.
  `TestFontFacesRefused`, `TestLoadAssetsRefuses` (a missing face file,
  a missing font, a file that is not WOFF2), `TestNoFontHost` (no font
  service named by the served files or any template or component),
  `TestNoExternalRequests` (the faces' file too) and `TestFontLicence`;
  in the browser, `TestFontsInTheBrowser`: the body's stack starts with
  IBM Plex Sans, `document.fonts.check` holds, its 400 face loaded and
  no Arabic face on a Latin page.
- **What a person notices.** Every design-system page is drawn in IBM
  Plex on every machine, as the design system shows it, rather than the
  machine's own font (DejaVu Sans on Linux, the system font on macOS and
  Windows); screens not yet moved keep `workspace.css`'s system fonts.
- **Not done here:** the tracker's leaf also asked to check the Fluent
  icons' licence copyright line (above, batch dsfound: from memory)
  against the upstream repository; that needs the upstream file, which
  is not on this machine, and is a leaf of its own.

## As built (shellnav, the side bar, 2026-12-21)

The product owner approved the side bar's rework on 21 Dec 2026 ("proceed
as recommended as part of the UI fixes and enhancements"). Screens-only
part:

- **Modules as an accordion.** Each module of the side bar is a
  `<details>` sharing the name `erp-nav-module`, so the browser keeps one
  open at a time without script; the page's module is drawn open (the
  module of its row, or of the area's row of a pruned screen), the others
  closed. The groups inside a module stay plain headings: no second
  level. The summary is the module's name with a chevron that turns when
  open; it is a button for the keyboard and exposes its expanded state
  itself. In the rail the chevron alone stays. Rows of no module (home,
  approvals) stay above the modules.
- **Pruning.** A row whose screen belongs to a document or is a run, a
  report or a setting of one area names that area's row in
  `NavRow.Under` and has no line in the side bar. It stays in
  `ui.Navigation` (so `NavFor` filters it, the search finds it and its
  pages still mark where they are): on its page the area's row is marked
  (`aria-current="true"`, the icon filled) and its module open, and over
  the content of the area's page and of every screen reached from it the
  shell draws the area's links (`.erp-subnav`: the area's page first, the
  page's own marked `aria-current="page"`). `TestNavPruning` holds each
  moved row to an area row of its own module that is itself in the side
  bar, whose `Any` holds every permission of the moved row's `Any` and
  whose `All` the moved row's `All` holds, so whoever could reach the
  screen before reaches its area's page and its link. Thirty-three of
  110 rows moved:
  Finance: recurring entries (under journal entries); accruals, year-end
  close (under the period-end close); acquisitions, the asset clearing
  account's items, retirements, transfers, depreciation runs, the asset
  history sheet (under fixed assets); lease runs (under leases);
  recognition runs (under revenue contracts). Purchasing: delivery
  performance (under purchase orders). Sales: orders blocked for credit
  (under sales orders); aging and account statement (under customer
  invoices). Stock: counts due (under count documents); planning runs
  (under material plans). Controlling: segments (under profit centers);
  hierarchies, center changes, center balances (under cost centers);
  plan lines, plan comparison (under plan categories); settlement runs
  (under internal orders); allocation runs (under allocation cycles);
  report runs (under saved reports). Administration: segregation-of-
  duties rules (under roles); regression suites (under change requests);
  integration messages (under connectors); recommendations, agent runs
  (under agent sessions); the control matrix (under controls); legal
  holds (under retention).
  Rows not moved because their permissions differ from the would-be
  area's (exchange rates, valuation, dunning, disputes, metric alerts,
  archiving runs, country packs, audit evidence) stay in the side bar.
- **Search.** The header has a search field for a signed-in person: a
  plain GET form to `/screens?q=…`. The words are matched, case and
  accents aside, against each screen's name, its module's and its
  group's names in the person's language; words that find one screen, or
  are exactly one screen's name, go on to it (303), others list the
  screens found (`ds.ListPage`), and no words list every screen the
  person may open, which the shell's foot links as "All screens" (so the
  crawl reaches it). The search's field takes "/" or Ctrl/Cmd+K, and the
  module last opened is opened again on the home page, by the script
  (`erpds.js`, its own step: a guarded path). The rows searched are `NavFor`'s, the side bar's
  own, so the search shows no one a screen the side bar would not; it
  calls getCurrentPrincipal alone.
- Defaults decided for the product owner's demonstrations: no module is
  open on a page of no module; the area's links are text without icons;
  the search jumps on one match or one exact name.

Stored part (a slice of its own: contract, migration 000655, identity,
walkthrough step 206):

- **A person's preferences** are the API's: `getMyPreferences` (the
  pinned screens in the person's order, at most twelve; the five opened
  last, newest first; the side bar's colour, indigo by default; a
  version, 0 until the first change), `updateMyPreferences` (merge patch
  at If-Match, audited `identity.workspace_preference.update` with the
  fields changed, not their values; a colour other than the three is
  refused 422 `request.invalid_value`) and `recordScreenVisit` (`POST
  /v1/me/recent-screens`: the screen goes to the front, once; no
  version, no audit, as a session's last use). Each acts on the caller
  alone (the principal of the request, never an id from it), under
  `identity.self.read`, which every principal holds; the two writes are
  `x-agent: false`. Paths are opaque to the API (a screen path's shape,
  200 characters at most, never `//`).
- **Stored** in `identity.workspace_preference` (one row a person, from
  the first change: pinned, sidebar, version) and `identity.recent_screen`
  (one row a person: at most five paths), both led by `tenant_id`, under
  row-level security, referencing the principal; neither is deleted by the
  application, and whose row it is never changes.
- **Never wider than the side bar.** A signed-in person's page holds
  placeholders and a form it sends once loaded (htmx, `POST
  /preferences/quick?at=<the page's screen>` with the CSRF token) for the
  fragment of their preferences, so a page's own calls and markup stay its own
  (ADR-0052 §10's six reads unchanged). The fragment records the visit
  when `at` is a screen of the person's navigation (`NavFor`) other than
  the home page, else reads the preferences, and draws a pinned or
  recent path only as a row of that navigation: neither block offers a
  screen the side bar would not, and a path no longer offered is left
  out. A failed call leaves the placeholders empty. Without script there
  are no pinned or recent screens (the accordion and the search still
  work).
- **The pin** is a switch in the header on a page of a screen of the
  navigation (not the home page): a POST with the CSRF token, read at
  the current version and sent at it, that comes back to the screen.
  Pins the person may no longer open take no place among the twelve and
  are dropped by the next change; a thirteenth pin changes nothing and sends no change; a
  change refused as stale is dropped. **The side bar's colour** is
  chosen in the account menu (Indigo, Stone, Graphite); the script sets
  the shell's `data-erp-sidebar` from the fragment and keeps it on the
  browser for the next page.
- A visit is a write (one idempotency record) the browser makes on each
  page of a screen; it only moves the person's own recent screens among
  those they may open. Listed for the product owner to overrule. The three routes are
  round-tripped in the browser suite's form ledger (TestRoundTripsOfPreferences).

## As built (recentrm, removing a screen opened last, 2026-12-25)

The product owner, 25 Dec 2026: "in the opened last on the side bar,
there must be an option to remove/delete X or Bin icon to remove the
noise from the list". Stored part (a slice of its own: contract,
identity, walkthrough step 206 extended; no migration, `erp_app` already
updates `recent_screen.paths`):

- **No new operation.** `updateMyPreferences` takes `recent_removed`, at
  most five screen paths: the screens named leave the caller's recent
  screens, the others keep their order. It is the caller's own row alone
  (the principal of the request, row-level security), under
  `identity.self.read`, refused to agents as the operation is.
- **Named removals, not the list replaced.** `pinned` is replaced as a
  whole because it has a version; the recent screens have none (a visit
  moves no version), so a list sent whole would undo a visit another tab
  recorded meanwhile. The field therefore names what to remove and the
  removal is one statement on the row. It can only shorten the list: no
  call puts a path among the recent screens but a visit.
- **Idempotent.** A path that is not among them, or a person who has
  opened no screen, is no error and changes nothing.
- **Version.** If-Match is required and checked as for every change of
  the preferences, but the version is the pins' and the colour's: a
  patch of `recent_removed` alone moves none and creates no
  `workspace_preference` row; with `pinned` or `sidebar` beside it the
  version moves for those.
- **Audited** as the other changes are, `identity.workspace_preference.update`
  with `changed_fields: ["recent_removed"]` (the fields, not the paths),
  also when the path was not there: the call is the person's act. The
  record's object is the person's preferences as a whole
  (`identity.workspace_preference`, the principal's id), not the table
  written, at the version the preferences have (0 before a first change).
- **It returns.** `recordScreenVisit` puts a removed screen back at the
  front when the person opens it again; nothing remembers a removal.
  The time of the last visit is not changed by a removal.
- Defaults listed for the product owner to overrule: the field's name;
  no "remove all" (the API takes up to five paths at once, the screen
  offers one at a time); a removed screen is not kept out of the list.

Screen part (screens-only):

- **The button.** In the side bar's "Opened last" block each screen has
  a small button with the design system's dismiss glyph (16px in a 24px
  target), at the row's end, named after the screen ("Remove Dunning
  runs from opened last"; `aria-label` and `title`, en and fr-CA). It is
  drawn when the row is pointed at or the button has the keyboard's
  focus, and always where nothing can hover (`@media (hover: none)`);
  hidden it stays in the tab order, after its screen's link. Logical
  properties place it, so it mirrors right to left; its colours are the
  side bar's own (`--shell-text-secondary`, `--shell-hover`), so the
  three side bars and both themes hold.
- **One form.** The block is one `<form>` (`POST
  /preferences/recent/remove`, routed in `prefRoutes`) with the CSRF
  token and the page's screen to come back to; each button sends its
  screen (`screen`). The handler takes only a screen of the person's own
  navigation (else 400, as the pin's), reads the preferences for their
  version and sends `recent_removed` with that one path; a stale version
  is dropped as the pin's is, a failed call shown as the pin's is. No
  confirmation: opening the screen puts it back. With the last screen
  gone the heading goes too (no block is drawn for an empty list).
- Defaults listed for the product owner to overrule: the page's own
  screen has no button (the page the removal comes back to is a visit
  of it, which would put it back at once; it is removed from any other
  page); the rail (the folded side bar) shows no button, for want of
  room; the removal comes back to the page's screen, as the pin and the
  colour do (from a document's page, to its list); no "remove all".

Integration (batch 148): `updateMyPreferences`'s description said that
services change their own preferences. They never could: the operation
is `x-agent: false`, and the authorizer refuses every principal that is
not a person for such an operation (403 `identity.agent_not_allowed`,
`internal/platform/authz`), a service as an agent. The description now
says what the code does; nothing but the text changed (oasdiff: no
breaking change).
