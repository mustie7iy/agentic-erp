package ds

import (
	"slices"
	"time"

	"github.com/a-h/templ"
)

// Exhibit is one entry of the gallery: a component by its name, as a
// screen would use it.
type Exhibit struct {
	Name string
	View templ.Component
}

// Gallery is every component and page template with sample data: the
// developer page of the workspace (development only) and what the
// package's tests render. Its sample texts are English values, not
// catalog messages: no person's screen shows them.
func Gallery() []Exhibit {
	s := newSamples()
	return slices.Concat(s.basics(), s.parts(), s.pages(), s.actions(),
		[]Exhibit{editLinesExhibit(), regionExhibit(), suggestionsExhibit(), pickExhibit(), progressExhibit(), checkExhibit(), signedChartExhibit(), statementExhibit()},
		complexCharts())
}

// samples are the sample data the exhibits share.
type samples struct {
	day        time.Time
	table      Table
	lines      LineItems
	timeline   Timeline
	approval   Approval
	header     PageHeader
	form       Form
	filters    FilterBar
	toolbar    Toolbar
	tiles      []Stat
	bars, line Chart
	waiting    Card
	empty      Empty
	dialog     Dialog
}

// newSamples are the samples: a supplier invoice waiting for approval.
func newSamples() samples {
	day := time.Date(2026, 11, 24, 9, 14, 0, 0, time.UTC)
	table := sampleTable()
	lines := LineItems{Table: sampleLines(), Totals: []Total{{Label: Raw("Net"), Value: Number("12480.00")},
		{Label: Raw("VAT 5% on 9,600.00"), Value: Number("480.00")}, {Label: Raw("Total AED"), Value: Number("12960.00"), Grand: true}},
		Below: Button{Label: Raw("Add line"), Icon: "add", Kind: Subtle}}
	timeline := Timeline{
		{Icon: "add", Tone: Info, Who: Raw("Amira Accountant"), What: Raw("created the invoice"), At: day},
		{Tone: Info, Who: Raw("Matching agent"), Agent: true, What: Raw("matched 2 of 2 lines to the purchase order"), At: day, Note: Raw("Quantity and price within tolerance.")},
		{Icon: "dismiss", Tone: Danger, Who: Raw("Carla Controller"), What: Raw("rejected"), At: day.Add(6 * time.Hour), Quote: Raw("Cost centre on line 2 belongs to another company.")},
		{Tone: Success, Who: Raw("Carla Controller"), What: Raw("approved"), At: day.Add(25 * time.Hour)},
		{Tone: "pending", What: Raw("Payment, due 2026-12-24")},
	}
	amount := Money("12960.00", "AED")
	approval := Approval{Title: Raw("Your approval"), Due: Tag{Label: Raw("Due tomorrow"), Tone: Warning}, Requester: Raw("Amira Accountant asks you to approve"),
		Subject: Raw("Supplier invoice 5100000482 · step 1 of 2"), Amount: &amount,
		Checks: []Status{{Label: Raw("Matched to purchase order and goods receipt"), Tone: Success}, {Label: Raw("Supplier bank account changed 6 days ago"), Tone: Warning}},
		Note:   &AgentNote{Agent: Raw("Risk agent suggests:"), Text: Raw("confirm the new bank account with the supplier by phone before approving."), Basis: Raw("Based on the bank change on 2026-12-03.")},
		Actions: Group(Button{Label: Raw("Approve invoice"), Kind: Primary, Submit: true}, Button{Label: Raw("Reject invoice"), Submit: true},
			Button{Label: Raw("Reverse entry"), Kind: DangerKind, Attrs: Opens("gallery-dialog")})}
	header := PageHeader{
		Breadcrumb: Breadcrumb{{Label: Raw("Finance"), Href: "#"}, {Label: Raw("Supplier invoices"), Href: "#"}, {Label: Raw("5100000482")}},
		Title:      Raw("Supplier invoice"), Code: "5100000482", Status: Tag{Label: Raw("Awaiting approval"), Tone: Info}, Sub: Raw("Gulf Star Retail · 100482"),
		Actions: Group(Button{Label: Raw("Post invoice"), Kind: Primary}, Button{Label: Raw("More actions"), Icon: "more-horizontal", IconOnly: true}),
		Facts: Facts{Items: []Fact{{Label: Raw("Gross amount"), Value: Amount{Value: "12960.00", Currency: "AED", Large: true}},
			{Label: Raw("Invoice date"), Value: Date(day)}, {Label: Raw("Purchase order"), Value: Link{Label: Raw("4500001207"), Href: "#", Code: true}},
			{Label: Raw("Matching"), Value: Status{Label: Raw("2 of 2 lines"), Tone: Success}}}},
		Tabs: Tabs{Label: Raw("Sections"), Items: []Tab{{Label: Raw("Overview"), Href: "#", Current: true}, {Label: Raw("Line items"), Href: "#", Count: "2"}, {Label: Raw("History"), Href: "#"}}},
	}
	form := sampleForm()
	filters := FilterBar{Action: "#", Clear: "#", Summary: Raw("37 of 1,284 invoices"),
		Hidden: []Hidden{{Name: "view", Value: "all"}},
		Fields: []Field{{Kind: SearchField, ID: "gallery-search", Label: Raw("Search"), Placeholder: Raw("Number, supplier or reference")},
			{Kind: SelectField, ID: "gallery-status", Label: Raw("Status"), Options: []Option{{Value: "overdue", Label: Raw("Overdue"), Selected: true}, {Value: "", Label: Raw("All")}}},
			// A help under one input and a label of two lines beside one of
			// one: the inputs stay on one line (erpds.css, Filter bar).
			{ID: "gallery-name", Label: Raw("Supplier's name starts with, as the supplier registered it"), Help: Raw("At least 2 characters.")}},
		Chips: []Chip{{Label: Raw("Status: Overdue"), Remove: "#"}}}
	toolbar := Toolbar{Start: Group(Button{Label: Raw("Create payment proposal"), Kind: Subtle}), End: Button{Label: Raw("Export"), Icon: "arrow-download", IconOnly: true, Kind: Subtle}}
	tiles := []Stat{
		{Label: Raw("Cash, all accounts"), Value: Raw(Compact(1_130_000)), Unit: Raw("AED"), Exact: "AED 1,130,000.00", Delta: Raw("6.6%"), Note: Raw("vs. November"), Tone: "good", Href: "#", Featured: true},
		{Label: Raw("Open payables"), Value: Raw(Compact(1_204_718)), Unit: Raw("AED"), Delta: Raw("42"), Note: Raw("due this week")},
		{Label: Raw("Overdue receivables"), Value: Raw(Compact(84_310)), Unit: Raw("AED"), Delta: Raw("12.6%"), Note: Raw("vs. November"), Tone: "bad", Href: "#"},
		{Label: Raw("Invoices matched automatically"), Value: Raw("86%")},
	}
	bars, line := sampleCharts()
	waiting := Card{Title: Raw("Waiting for you"), Aside: badge("2"), Span: 4, Foot: Link{Label: Raw("All approvals"), Href: "#", Standalone: true},
		Body: List{{Title: Group(Raw("Invoice "), Code("5100000482")), Sub: Raw("Gulf Star Retail"), End: Number("12960.00"), Href: "#"},
			{Title: Raw("Journal entry"), End: Number("-24000.00")}}}
	empty := Empty{Icon: "building-bank", Title: Raw("No bank statements yet"), Body: Raw("Import a statement file to start reconciling this account."),
		Actions: Button{Label: Raw("Import statement"), Icon: "arrow-upload", Kind: Primary}}
	dialog := Dialog{ID: "gallery-dialog", Title: Raw("Reverse journal entry 1900000317?"), Body: Raw("A reversal document is posted. This cannot be undone."),
		Actions: Group(Button{Label: Raw("Reverse entry"), Kind: DangerKind, Submit: true}, Button{Label: Raw("Cancel"), Attrs: Closes()})}
	return samples{day: day, table: table, lines: lines, timeline: timeline, approval: approval, header: header, form: form, filters: filters,
		toolbar: toolbar, tiles: tiles, bars: bars, line: line, waiting: waiting, empty: empty, dialog: dialog}
}

// basics are the single components.
func (s samples) basics() []Exhibit {
	day := s.day
	return []Exhibit{
		{"Button", Group(Button{Label: Raw("Post invoice"), Kind: Primary}, Button{Label: Raw("Save draft")}, Button{Label: Raw("Import"), Icon: "arrow-upload", Kind: Subtle},
			Button{Label: Raw("Delete line"), Kind: DangerKind, Size: "xs", Icon: "delete"}, Button{Label: Raw("Show invoices"), Kind: LinkKind, Href: "#"},
			Button{Label: Raw("Blocked"), Disabled: true, Name: "action", Value: "block", Submit: true})},
		{"Link", Group(Link{Label: Raw("5100000482"), Href: "#", Code: true}, Value(" "), Link{Label: Raw("All approvals"), Href: "#", Standalone: true})},
		{"Tag", Group(Tag{Label: Raw("Paid")}, Tag{Label: Raw("Awaiting approval"), Tone: Info}, Tag{Label: Raw("Approved"), Tone: Success},
			Tag{Label: Raw("Due tomorrow"), Tone: Warning}, Tag{Label: Raw("Overdue 7 days"), Tone: Severe}, Tag{Label: Raw("Blocked"), Tone: Danger, Small: true})},
		{"StatusIndicator", Group(Status{Label: Raw("Not started")}, Status{Label: Raw("Matched"), Tone: Success}, Status{Label: Raw("Rates missing"), Tone: Severe},
			Status{Label: Raw("Failed"), Tone: Danger}, Status{Label: Raw("Unknown tone"), Tone: "other"})},
		{"Icon", Group(Icon("receipt"), Glyph{Name: "home", Filled: true}, Glyph{Name: "arrow-right", Flip: true, Small: true},
			Glyph{Name: "bot", Large: true, Label: Raw("Automated")})},
		{"Amount, Date, Code, Principal", Facts{Rows: true, Items: []Fact{{Label: Raw("Amount"), Value: Money("1284330.00", "AED")}, {Label: Raw("Credit"), Value: Money("-1200.00", "AED")},
			{Label: Raw("Date"), Value: Date(day)}, {Label: Raw("Time"), Value: DateTime(day)}, {Label: Raw("Not yet"), Value: Date(time.Time{})},
			{Label: Raw("IBAN"), Value: Code("AE07 0331 2345 6789 0123 456")}, {Label: Raw("Empty"), Value: OrDash("")}, {Label: Raw("Reference"), Value: OrDash("INV-2026-0931")},
			{Label: Raw("Person"), Value: Principal{Name: "Carla Controller"}}, {Label: Raw("Agent"), Value: Principal{Name: "Matching agent", Agent: true}}, {Label: Raw("No name"), Value: Principal{}}}}},
		{"MessageBar", Group(Message{Body: Raw("Period 11/2026 closes on 2026-12-12.")},
			Message{Tone: Success, Title: Raw("Payment run released."), Body: Raw("42 payments were sent to the bank."), Actions: Button{Label: Raw("View bank file"), Size: "xs"}},
			Message{Tone: Warning, Body: Raw("3 invoices lose their cash discount if they are not paid today."), Page: true},
			Message{Tone: Danger, ID: "gallery-errors", Title: Raw("The invoice cannot be posted."), Body: Raw("Fix 2 problems:"),
				Items: []Link{{Label: Raw("Line 2: enter a cost centre of this company"), Href: "#form-cc", Standalone: true}, {Label: Raw("Posting date: enter a date in an open period"), Href: "#form-posting"}}})},
	}
}

// parts are the components a page is composed of.
func (s samples) parts() []Exhibit {
	table, lines, timeline, approval, header, form := s.table, s.lines, s.timeline, s.approval, s.header, s.form
	filters, toolbar, tiles, bars, line, waiting, empty, dialog := s.filters, s.toolbar, s.tiles, s.bars, s.line, s.waiting, s.empty, s.dialog
	return []Exhibit{
		{"EmptyState", Group(empty, Empty{Title: Raw("No invoices match these filters")})},
		{"Card", Group(waiting, Card{Body: Raw("A card without a title.")})},
		{"StatTile", Group(tiles[0], tiles[1])},
		{"Breadcrumb", Group(header.Breadcrumb, Breadcrumb{})},
		{"Tabs", Group(header.Tabs, Tabs{})},
		{"Toolbar", Group(toolbar, Toolbar{Start: Button{Label: Raw("Import")}}, Toolbar{})},
		{"FilterBar", Group(filters, FilterBar{Action: "#", Fields: filters.Fields[:1]}, FilterBar{})},
		{"DataTable", Group(table, Table{Columns: table.Columns, Empty: empty, Zebra: true}, Table{})},
		{"Pagination", Group(Pagination{Range: Raw("26–50 of 1,284"), Prev: "#", Next: "#"}, Pagination{Next: "#"}, Pagination{})},
		{"DescriptionList", Group(header.Facts, Facts{})},
		{"LineItems", Group(lines, LineItems{Table: sampleLines()})},
		{"Timeline", Group(timeline, Timeline{})},
		{"ApprovalPanel", Group(approval, Approval{Title: Raw("Your approval"), Requester: Raw("Amira Accountant"), Subject: Raw("Journal entry")})},
		{"Dialog", Group(dialog, Dialog{ID: "gallery-wide", Title: Raw("Change the posting date?"), Wide: true})},
		{"FormLayout", Group(form, Form{Action: "#", Get: true, Multipart: true})},
		{"Chart", Group(bars, line, Chart{})},
		{"List", Group(waiting.Body, List{})},
		{"PageHeader", Group(header, PageHeader{Title: Raw("Supplier invoices")})},
		{"Accordion", Group(Accordion{{Summary: Raw("Reject the proposal"), Body: Note{Body: Raw("The line goes back to matching.")}, Open: true},
			{Summary: Raw("Exclude from reconciliation"), Body: Note{Body: Raw("The line is left out of the difference."), Muted: true}}}, Accordion{})},
		{"Choices", Group(Choices{ID: "gallery-choice", Name: "target", Legend: Raw("What the line clears"), Error: Raw("Choose what the line clears."),
			Items: []Choice{{Value: "payments:1", Label: Group(Raw("Payment "), Code("2000-PY1-000001")), Checked: true}, {Value: "incoming", Label: Raw("An incoming payment")}}},
			Choices{ID: "gallery-outcome", Legend: Raw("Outcome"), Items: []Choice{{Value: "accept", Label: Raw("Accept")}}})},
		{"Note", Group(Note{Body: Raw("Posting the line books it on the date below.")}, Note{Body: Raw("Shown in the company's currency."), Muted: true},
			Note{Body: Raw("CHARGES Q4 REF 4711"), Data: true})},
		{"Frame", Frame{Src: "#", Title: Raw("The document the invoice was captured from")}},
		{"Fieldset", Group(Fieldset{Legend: Raw("Line 1"), Hidden: []Hidden{{Name: "item_from", Value: "1"}},
			Fields: []Field{{ID: "gallery-line-account", Label: Raw("G/L account"), Value: "400100", Code: true, Attrs: templ.Attributes{"list": "gallery-accounts"}},
				{Kind: AmountField, ID: "gallery-line-amount", Label: Raw("Net amount"), Value: "9,600.00", Unit: "AED"}},
			Below: Check{ID: "gallery-line-remove", Name: "item_remove", Value: "1", Label: Raw("Leave this line out")}},
			Fieldset{Legend: Raw("Line 2")})},
		{"EditLines", EditLines{ID: "gallery-edit-lines", Title: Raw("Items received"), Help: Raw("Leave an item's quantity empty to leave it out."),
			Columns: []Column{{Label: Raw("Item")}, {Label: Raw("Quantity"), Numeric: true}, {Label: Raw("Storage location")}},
			Lines: []EditLine{{Head: Raw("1 Bracket (EA)"), Cells: []EditCell{{ID: "gallery-edit-qty", Name: "quantity", Value: "2", Numeric: true},
				{ID: "gallery-edit-loc", Name: "storage_location_id", Options: []Option{{Value: "", Label: Raw("None")},
					{Value: "sl1", Label: Raw("0001 Main store"), Selected: true}}}}}}}},
	}
}

// pages are the four page templates.
func (s samples) pages() []Exhibit {
	table, lines, timeline, approval, header, form := s.table, s.lines, s.timeline, s.approval, s.header, s.form
	filters, toolbar, tiles, line, waiting := s.filters, s.toolbar, s.tiles, s.line, s.waiting
	return []Exhibit{
		{"List page", ListPage{Header: PageHeader{Title: Raw("Supplier invoices"), Sub: Raw("1,284"), Actions: Button{Label: Raw("New invoice"), Icon: "add", Kind: Primary}},
			Notice: Message{Body: Raw("The list shows company 1000.")}, Filters: filters, Toolbar: toolbar, Table: table}},
		{"Document page", Group(DocumentPage{Header: header, Notice: Message{Tone: Warning, Body: Raw("The supplier's bank account changed 6 days ago.")},
			Body: Card{Title: Raw("Overview"), Body: header.Facts}, Lines: &lines, Approval: &approval, Timeline: timeline, History: Raw("History")},
			DocumentPage{Header: PageHeader{Title: Raw("Journal entry")}})},
		{"List page, wide", ListPage{Header: PageHeader{Title: Raw("Supplier invoices")}, Filters: laptopFilters(), Table: laptopTable(s.day)}},
		{"Form page", FormPage{Header: PageHeader{Title: Raw("New supplier invoice")}, Notice: Message{Body: Raw("Draft saved 10:42.")}, Form: form}},
		{"Dashboard page", DashboardPage{Header: PageHeader{Title: Raw("Finance overview")}, Notice: Message{Body: Raw("Figures as of today.")},
			Tiles: tiles, Cards: []templ.Component{waiting, Chart{Kind: LineChart, Title: line.Title, Sub: line.Sub, Category: line.Category, Series: line.Series, Points: line.Points, Span: 8}, nil}}},
	}
}

// sampleTable is a list's table: sorted, with a selected row and totals.
func sampleTable() Table {
	return Table{
		Caption: Raw("Supplier invoices"),
		Columns: []Column{{Label: Raw("Document"), Sort: "#", Sorted: Descending}, {Label: Raw("Supplier"), Sort: "#", Sorted: Ascending}, {Label: Raw("Due date"), Sort: "#"},
			{Label: Raw("Status")}, {Label: Raw("Amount (AED)"), Numeric: true}, {Label: Raw("Actions"), Hidden: true}},
		Rows: []Row{
			{Href: "#", Selected: true, Cells: []templ.Component{Code("5100000482"), Principal{Name: "Gulf Star Retail"}, Date(time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)),
				Tag{Label: Raw("Awaiting approval"), Tone: Info}, Number("12480.00"), Button{Label: Raw("More actions for 5100000482"), Icon: "more-horizontal", IconOnly: true, Kind: Subtle}}},
			{Cells: []templ.Component{Code("5100000479"), Raw("Cedar & Sons"), Date(time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)), Tag{Label: Raw("Blocked"), Tone: Danger}, Number("-1200.00"), nil}},
		},
		Foot:       []templ.Component{Raw("Total"), nil, nil, nil, Number("11280.00"), nil},
		Density:    "relaxed",
		Pagination: Pagination{Range: Raw("1–2 of 2"), Next: "#"},
	}
}

// laptopFilters are a list's four filters: a company, a number and two
// dates, on one line with the buttons on a desktop (polish 2).
func laptopFilters() FilterBar {
	return FilterBar{Action: "#", Clear: "#", Fields: []Field{
		{Kind: SelectField, ID: "gallery-wide-company", Label: Raw("Company"), Options: []Option{{Label: Raw("All companies")}, {Value: "1", Label: Raw("Maple Industries Canada")}}},
		{ID: "gallery-wide-number", Label: Raw("Document number"), Help: Raw("For example SI100001.")},
		{Kind: DateField, ID: "gallery-wide-from", Label: Raw("From")}, {Kind: DateField, ID: "gallery-wide-to", Label: Raw("To")}}}
}

// laptopTable is a list's table wider than a laptop's page: identifiers,
// dates, amounts and statuses on one line, names at least 12rem, a
// party's number under its name, a long text cut after two lines, and
// two columns empty on every row, which the table leaves out (polish 2).
func laptopTable(day time.Time) Table {
	row := func(no, supplier, number, header string) Row {
		return Row{Href: "#", Cells: []templ.Component{Code(no), Tag{Label: Raw("Awaiting approval"), Tone: Info}, Money("1234567.80", "CAD"),
			Party{Name: supplier, Number: number, Href: "#"}, Data("TY-INV-2026-0042"), Date(day), Principal{Name: "Maple Industries Canada"},
			Excerpt(header), Data(""), nil}}
	}
	return Table{Caption: Raw("Supplier invoices, wide"),
		Columns: []Column{{Label: Raw("Document number")}, {Label: Raw("Status")}, {Label: Raw("Gross amount"), Numeric: true}, {Label: Raw("Supplier")},
			{Label: Raw("Supplier's reference")}, {Label: Raw("Invoice date")}, {Label: Raw("Company")}, {Label: Raw("Header text")},
			{Label: Raw("Why it is on hold")}, {Label: Raw("Entered by")}},
		Rows: []Row{row("SI100001", "Tyrell Office Products", "BP00000001", "Accrual proposal 01a26559-7a07-7269-9a3c-5f1c2e0b7d44 for the December rent"),
			row("SI100002", "Cedar & Sons", "BP00000002", "Office chairs")}}
}

// sampleLines are a document's lines.
func sampleLines() Table {
	return Table{
		Caption: Raw("Line items"),
		Columns: []Column{{Label: Raw("#")}, {Label: Raw("G/L account")}, {Label: Raw("Description")}, {Label: Raw("Amount (AED)"), Numeric: true}},
		Rows: []Row{{Cells: []templ.Component{Raw("1"), Code("400100"), Raw("Packaging material"), Number("9600.00")}},
			{Cells: []templ.Component{Raw("2"), Code("400250"), Raw("Freight"), Number("2880.00")}}},
	}
}

// sampleForm is a form with every kind of field, one of them in error.
func sampleForm() Form {
	return Form{
		ID: "gallery-form", Action: "#", CSRF: "sample-token", Hidden: []Hidden{{Name: "if_match", Value: `"3"`}}, Note: Raw("Draft saved 10:42"),
		Errors: &Message{Title: Raw("The invoice cannot be posted."), Items: []Link{{Label: Raw("Posting date: enter a date in an open period"), Href: "#form-posting"}}},
		Sections: []Section{
			{Title: Raw("Invoice"), Help: Raw("As printed on the supplier's document."), Fields: []Field{
				{ID: "form-reference", Label: Raw("Supplier reference"), Value: "INV-2026-0931", Required: true, Help: Raw("The number printed on the supplier's invoice."), Wide: true},
				{Kind: DateField, ID: "form-posting", Name: "posting_date", Label: Raw("Posting date"), Value: "2026-11-31", Required: true, Help: Raw("Period 12 / 2026"),
					Error: Raw("Enter a posting date in an open period.")},
				{Kind: AmountField, ID: "form-gross", Label: Raw("Gross amount"), Value: "12,960.00", Unit: "AED", Required: true},
				{Kind: AmountField, ID: "form-tax", Label: Raw("Tax amount"), Value: "642.00", Error: Raw("Enter 5% of the net amount: 624.00.")},
				{ID: "form-cc", Label: Raw("Cost centre"), Value: "CC-4100", Code: true, ReadOnly: true},
			}},
			{Title: Raw("Payment"), Fields: []Field{
				{Kind: SelectField, ID: "form-terms", Label: Raw("Payment terms"), Options: []Option{{Value: "n30", Label: Raw("Net 30"), Selected: true}, {Value: "n45", Label: Raw("Net 45")}}},
				{Kind: CheckboxField, ID: "form-block", Label: Raw("Block for payment"), Checked: true, Help: Raw("Released by the treasurer.")},
				{Kind: CheckboxField, ID: "form-dunning", Label: Raw("Block for dunning"), Disabled: true},
				{Kind: TextAreaField, ID: "form-note", Label: Raw("Note for the approver"), Optional: true, Wide: true, Value: "Second delivery.", Placeholder: Raw("What the approver should know")},
			}},
		},
		Body:    Message{Body: Raw("Lines follow the sections.")},
		Actions: Group(Button{Label: Raw("Post invoice"), Kind: Primary, Submit: true}, Button{Label: Raw("Save draft"), Submit: true}, Button{Label: Raw("Cancel"), Kind: Subtle, Href: "#"}),
		Attrs:   templ.Attributes{"data-sample": "form"},
	}
}

// sampleCharts are a bar and a line chart of a year by month.
func sampleCharts() (bars, line Chart) {
	months := []string{"Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"}
	revenue := []int64{318_000, 342_000, 365_000, 351_000, 388_000, 412_000, 396_000, 431_000, 468_000, 452_000, 489_000, 521_000}
	var points []Point
	for i, m := range months {
		points = append(points, Point{Label: m, Value: revenue[i]})
	}
	bars = Chart{Title: Raw("Revenue by month"), Sub: Raw("2026, AED"), Category: Raw("Month"), Series: Raw("Revenue"), Points: points, Span: 6}
	line = Chart{Kind: LineChart, Title: Raw("Cash balance at month end"), Sub: Raw("2026, AED"), Category: Raw("Month"), Series: Raw("Cash"),
		Points: append([]Point{{Label: "Dec 2025", Value: 820_000, Exact: "820,000.00"}}, points...), Span: 6}
	return bars, line
}

// complexCharts are the design system's second set of charts (figure.go).
func complexCharts() []Exhibit {
	return []Exhibit{sankeyExhibit(), treemapExhibit(), donutExhibit(), funnelExhibit(), bulletExhibit(), scatterExhibit(), ganttExhibit(), boxPlotExhibit()}
}
