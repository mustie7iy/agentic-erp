# How to build a screen

Every screen of the web workspace is built from the design system
(ADR-0085): the components of `internal/web/ui/ds` inside one of four page
templates. A screen writes no class, colour, size or script of its own.
See every component with sample data at `/dev/design-system`
(`ERP_ENV=development` only); its source, `ds/gallery.go`, is the usage
reference.

## The steps

1. **Pick the template**: `ds.ListPage` (a filterable table),
   `ds.DocumentPage` (one document: header, facts, lines, approval,
   timeline), `ds.FormPage` (create or edit) or `ds.DashboardPage` (tiles
   and cards).
2. **Write the view as a Go function** in `internal/web/ui` that fills the
   template and wraps it in the shell. No `.templ` file is needed:

   ```go
   func Periods(s Shell, l PeriodList) templ.Component {
       return Screen(s, ds.ListPage{
           Header:  ds.PageHeader{Title: ds.M(i18n.CloseTitle), Sub: ds.M(i18n.CloseLead)},
           Filters: periodFilters(l.Filters), // a ds.FilterBar: a plain GET form
           Table:   periodsTable(l),          // a ds.Table
       })
   }
   ```

   `Screen` is for a screen built this way; `Layout` is only for the
   pages not yet moved (the status, sign-in, not-found and problem pages
   and `RefusalPage`: it puts them on the legacy sheet).
3. **Add the screen's row to `Navigation`** in `nav.go`, under its module,
   with its icon and the permissions any one of which lets a person read
   it. A module's placeholder row (no path) goes when its first screen
   arrives. `Group` names the row's group within a long module (a rule is
   drawn where it changes); a row marked `Planned: true` is a screen being
   built, shown by its name and not linked: delete the word with the
   screen's route.
4. **Add the texts** to `i18n/keys.go` and to both catalogs
   (`i18n/locales/en.json`, `fr-CA.json`).
5. **Test** the view in `internal/web/ui` (add it to `components()`, or
   to your lane's `<lane>Components()` that it takes in, so every write's
   error path runs) and the handler in `internal/web`; add
   the address to the browser smoke test in `internal/web/e2e`.

Worked examples: `home.go` (dashboard) and `close_list.go` (list).

## The rules

- **Text** is a `ds.Msg`: `ds.M(key, args...)` for a catalog message,
  `ds.Raw(s)` for a value shown as it is (a name, a number). Both are
  escaped. Never concatenate translated fragments.
- **Money** is the API's decimal string: `ds.Money(value, currency)` or
  `ds.Number(value)` in a column whose header names the currency. Never a
  float, never arithmetic on amounts in the workspace. Numeric columns set
  `Column.Numeric`.
- **Dates**: `ds.Date(t)`, `ds.DateTime(t)`. **Codes** (document numbers,
  accounts, IBANs): `ds.Code(s)`. **People and agents**: `ds.Principal`;
  an agent always shows the bot. **Another party's text** (a reference, a
  line's text, a reason someone wrote): `ds.Data(s)`, never translated.
- **Status** is a `ds.Tag` or `ds.Status` with a tone (`ds.Success`,
  `ds.Warning`, `ds.Danger`, …) and always its word: never colour alone.
- **Icons**: `ds.Icon("name")`; `ds.IconNames()` lists the set. An unknown
  name fails the render and the tests. On a page an icon is a reference
  to the set's file, not its drawing, so one costs about 125 bytes.
- **Links and state live in the address**: tabs, sorting (`Column.Sort`),
  pagination (`Pagination.Prev/Next`) and filters (`FilterBar`, a GET
  form) are links, so a view can be kept or shared and works without
  script.
- **Forms** are `ds.Form` with `ds.Field`s; give `CSRF` (the person's
  token) and it posts with the hidden field. A field's `Error` is the
  message beside it; `Form.Errors` is the summary linking to each field.
- **One primary button** per page (`Kind: ds.Primary`); destructive
  actions are `ds.DangerKind` (see below: a danger `ds.ActionForm` whose
  text says what follows, not a dialog).
- **Empty and refused states**: `Table.Empty` (a `ds.Empty` saying what to
  do next), `ds.Message` for notices, `RefusalMessage` for an API refusal.
- **Charts**: `ds.Chart` with `ds.BarChart` or `ds.LineChart` and integer
  points; give `Exact` when the value is an amount. `ds.SignedChart` for
  one series that goes below zero. The second set (ds/figure.go) where
  its shape fits the data better: `ds.Sankey` (flows from stages to
  stages), `ds.Treemap` (many parts of a whole), `ds.Donut` (a whole in
  at most five parts), `ds.Funnel` (a process's steps), `ds.Bullet` (a
  measure against its target), `ds.Scatter` (two measures of each
  thing), `ds.Gantt` (when things run) and `ds.BoxPlot` (a spread the
  API computed). All take whole units and the exact amount beside them;
  none is a pie or has two value axes.
- **Width**: a page never scrolls sideways, whatever font the browser
  shows (none is served: Linux's is wider than macOS's). The components
  wrap or scroll inside their own box; a screen adds nothing that holds
  a line together. In a table only long text wraps: identifiers
  (`Code`), dates, amounts, numbers, tags and statuses keep to one line,
  a name column is at least 12rem, and a table wider than its card
  scrolls in the card. Stored free text that may hold raw ids is
  `ds.Excerpt` (two lines, its whole text as a title); a partner is
  `ds.Party` (name, its number on a muted line). A column empty on every
  row of a page is left out by `ds.Table` itself (not the first, a
  numeric, a sortable or a footed one). A filter bar's and a form's
  fields share their rows: labels on one line, inputs on the next, a
  help under its own input (none under a date); four filters and the
  buttons fit one line from 1200px.
- **Weight**: a page is at most 100 KB of HTML at its largest (ADR-0052
  §10; `TestReportBudgets`, which the screens' gate runs). A table of a
  hundred rows spends it on its cells: write a value once, with the
  helper for its kind, and nothing around it. The navigation is on every
  page, a hundred rows and more: a row is its link, its icon as the bare
  svg (`navGlyph`) and its name in a plain span, and nothing more.
- **No inline style, script or handler** (the Content Security Policy
  refuses them) and no physical direction in CSS (`TestLogicalProperties`).

## The components

All of `ds`; `/dev/design-system` shows each with sample data.

- **Pages**: `ListPage`, `DocumentPage`, `FormPage`, `DashboardPage`, in
  the `Shell` (through `Screen`).
- **Page parts**: `PageHeader`, `Breadcrumb`, `Tabs`, `Toolbar`,
  `FilterBar`, `Card`, `Stat`, `Accordion`, `Dialog`, `Region` (a part
  with an id that a link goes to or htmx replaces), `Live` (a part the
  server draws again: loaded in place, or polled), `Frame` (a sandboxed
  document).
- **Data**: `Table` with `Column`, `Row` and `Pagination`, `LineItems`,
  `Facts`, `List`, `Timeline`, `Approval`, `Chart`, `SignedChart` (one
  series whose values may be below zero: a balance by period), `Sankey`,
  `Treemap`, `Donut`, `Funnel`, `Bullet`, `Scatter`, `Gantt`, `BoxPlot`,
  `Statement` (a financial statement: sections, indented lines,
  subtotals and totals as given), `Progress`.
- **Forms**: `Form` with `Section` and `Field` (text, amount, date,
  select, checkbox, text area, search; `File(field, accept)` for an
  upload), `Fieldset` (a repeated group of fields), `EditLines` (lines
  as a table of inputs), `Choices` (radio buttons), `Check` (one box of
  several under a name), `Suggestions` (a text input's list), `Pick`
  (a pick list on a `Field` or an `EditCell`, ADR-0087: a drop-down of
  "CODE Name" for a short list, a search of `GET /lookups/{kind}` for a
  long one, a typed field with a hint for a person who may not read the
  list; `ui.Lookup` builds it, `TestFixedFieldsArePickLists` refuses a
  new typed field of a known list), and
  `ActionForm`: one action on a document as a small form of its own,
  where a page offers several. A document's decisions are
  `ds.Decisions`, one row of `ActionForm`s first in the page's body: a
  decision with fields, a body or a danger opens under its button.
- **Actions and state**: `Button`, `Link`, `Actions` (a row's links,
  set apart), `Tag`, `Status`, `Message`, `Empty`.
- **Values**: `Money`/`Number`/`Amount`, `Date`, `DateTime`, `Code`,
  `Principal`, `Count`, `Compact`, `Data` and `DataLink` (another party's
  text), `Excerpt` (long stored text, cut to two lines), `Party` (a
  partner's name and number), `Inert` (a block of another party's values), `Note` (a
  paragraph), `Icon`, `Group` (several components in a row of a slot).

The values every screen writes the same way have one helper each in
`values.go` (`money`, `optionalMoney`, `principal`, `party`, `code`,
`codeOrNone`, `number`, `keyMsg`, `labelTag`, `statusTabs`, `sentHidden`,
`columns`, `codeLink`: a number linked to its page, or the number alone
when the person may not open it); `labelMsg` and `RefusalMessage` are in
`close_list.go`, `instantOf` and `optionalDay` (an instant or a date the
API may leave out) in `closing.go`. A form's own words are `FormSaid` and
a line's refusal `LineRefusal` (`orderform.go`). A
form's page for a person without the write's permission is `barredPage`
(the handler answers 403 and reads nothing more), the button that adds a
line to a `ds.EditLines` form is `addLineButton`, and a list by status
tabs and company is `statusList`. Use them before writing another.

A destructive action is a `ds.ActionForm` with a `ds.DangerKind` button
and a help text that says what follows from it, with a required reason
where the API takes one; no box to tick.

## When a component is missing

Add it to `ds` (struct + `view()` template + CSS in
`static/css/erpds.css`, tokens only), add an exhibit to `ds/gallery.go`,
run `make generate`, and keep `ds` at 100% coverage. Do not style it in
the screen.
