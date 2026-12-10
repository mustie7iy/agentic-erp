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
- Fonts are not self-hosted yet: the stack names IBM Plex Sans (and Plex
  Sans Arabic, Plex Mono) and falls back to the system's font. Serving
  the font files from this origin is a tracker item.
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
- Reports lane (s-reports, 2026-12-10). Moved: the reports' index
  (dashboard template: a card of the ledger's reports, one of the house
  banks, one of the audit history's form) and the trial balance, an
  account's entries, the supplier open items, the GR/IR positions, the
  ledger reconciliation, the entries behind a difference and the audit
  history (list template: the parameters as the FilterBar, the CSV
  download in the table's Toolbar, the way back as the Breadcrumb, "more
  rows" as the Pagination's next page). A summary above a list (the open
  items' aging, the ledgers' trial balance checks) is a Card in the
  template's Notice. No report has a totals row: the API returns none and
  the workspace computes no figure (ADR-0052 §2), so no table has a foot.
  Amounts follow the design system (a negative one in parentheses, the
  code after it), where the old screens wrote "EUR -119.00"; a quantity
  is `Money(value, unit)`. Added to `ds`: `Data` (another party's text:
  `bdi`, never translated, htmx off in it, the dash when empty); and the
  `Table`'s frame takes the keyboard's focus as a named region when it
  has rows, because a table without a link in it could not be scrolled
  sideways by keyboard at 390 px (axe scrollable-region-focusable, which
  the period list passed only through its row links). Six texts left the
  catalogs with the markup that showed them (reports.back, report.filters,
  report.more, reconentries.back, accountentries.back, audit.show).
  `AuditLinkView` stays in reports.templ for the journal's and the
  period's pages until their lanes move them.

## As built (s-payments, batch 116, 2026-12-10)

- Moved: the payment runs' list (list template; the proposal of a run is
  a form in a card above the filters, its button the list's primary
  action), a payment run (document template: summary as the header's
  facts, then progress, second approval, decisions, payments, what was
  left out, bank files, each a card), its progress and bank files as
  pages of their own for a browser without htmx (document template), and
  the clearing of down payments (form template while a down payment may
  be chosen, document template otherwise). Routes, forms, fields and htmx
  behaviour are unchanged: the progress is still loaded into the run's
  page and polled every two seconds inside its status region.
- Added to `ds`, each in a file of its own: `ActionForm` (one action on a
  document or a row as a small form: CSRF token, hidden fields, a hint,
  its fields, its button), `Progress` (the browser's progress element, so
  no inline style sets a width), `Live` and `Poll` (a status region and
  content htmx asks for again every two seconds) with `Lazy` (the
  attributes of a link htmx follows once the page loaded), `Check` (one
  box of several under a name, for the rows chosen in a table), and
  `Paragraph` and `Hint` (running text in a card).
- `Table`'s frame is a tab stop, and a region named by the table's
  caption: a table wider than its card scrolls sideways in its frame, and
  one without a link in it could not be scrolled by keyboard (axe
  `scrollable-region-focusable`).
- A run's rejection and an operation's cancellation are default buttons,
  not `DangerKind` in a `Dialog`: each is a form of its own with a hint
  (and the rejection a required reason), and the dialog needs script.
- `OperationStatusTag` stays on the sheet (payments.templ) for the
  capture screen, which shows an operation's state until it moves.

## As built (s-invoices, batch 116, 2026-12-10)

- Moved: the supplier invoice queue (list template), the invoice's page,
  its order's page and section and its document's refusal (document
  template), and the parked invoice's change (form template). Their rules
  left `workspace.css`; the sheet's helpers that other screens still use
  stay in `ui/invoices.templ` until those screens move.
- Added to `ds`, each in a file of its name with its exhibit: `Data` and
  `DataLink` (another party's text: never translated, inert to htmx),
  `Frame` (a sandboxed document), `Lazy` (a section htmx loads in place of
  its link), `Region` (a part htmx replaces, or swaps out of band),
  `Radios`, `Check`, `Fieldset` (a form's repeated group of fields: a
  line), `Datalist` and `InlineForm` (an action's small form in a card:
  several share a page, so its buttons do not stick).
- Changed in `ds`: `Amount` is marked `translate="no"` (its digits are
  data; the pseudo-locale tests refuse them otherwise); a `Table` with a
  caption is a region the keyboard reaches (its frame scrolls sideways on
  a phone, and a table without a link had nothing to focus: axe's
  scrollable-region-focusable); a form's action bar wraps.
- An action that stops or undoes an invoice (hold, cancel, reverse) is a
  danger button whose required reason confirms it; there is no dialog,
  which would need a page of its own without script.
- The document is a card under the lines, not beside the invoice: the
  document template's aside holds the approval panel and the history
  alone.
