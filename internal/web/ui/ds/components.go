package ds

import (
	"context"
	"io"
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// Kinds of button: one Primary per page; Danger for the confirming button
// of something that cannot be undone; Subtle for toolbars; LinkKind for an
// action that reads as a link.
const (
	Primary     = "primary"
	DangerKind  = "danger"
	Subtle      = "subtle"
	LinkKind    = "link"
	defaultKind = ""
)

// Button is a button, or with Href a link that looks like one (a
// navigation that is the page's action). Its label is a verb and its
// object ("Post invoice"). IconOnly keeps the label as the accessible name
// alone.
type Button struct {
	Label    Msg
	Kind     string // "", Primary, DangerKind, Subtle, LinkKind
	Size     string // "", "xs", "md"
	Icon     string // an icon before the label
	IconOnly bool
	Href     string // a link, not a button
	Submit   bool   // submits its form; otherwise type="button"
	Name     string
	Value    string
	Disabled bool
	Attrs    templ.Attributes // more attributes: Opens(id), Closes(), hx-*
}

// Render draws the button.
func (b Button) Render(ctx context.Context, w io.Writer) error { return draw(ctx, w, b.view()) }

func (b Button) attrs(ctx context.Context) templ.Attributes {
	icon := ""
	if b.IconOnly {
		icon = "erp-btn--icon"
	}
	a := class("erp-btn", mod("erp-btn", b.Kind), mod("erp-btn", b.Size), icon)
	if b.IconOnly {
		a["aria-label"] = b.Label.String(ctx)
	}
	if b.Href != "" {
		a["href"] = href(b.Href)
		return merge(a, b.Attrs)
	}
	a["type"] = "button"
	if b.Submit {
		a["type"] = "submit"
	}
	if b.Name != "" {
		a["name"], a["value"] = b.Name, b.Value
	}
	a["disabled"] = b.Disabled
	return merge(a, b.Attrs)
}

func (b Button) content() templ.Component {
	return Group(when(b.Icon != "", Glyph{Name: b.Icon, Small: b.Size == "xs"}), when(!b.IconOnly, b.Label))
}

// Opens are the attributes of a button that opens the dialog with the id.
func Opens(id string) templ.Attributes { return templ.Attributes{"data-erp-open": id} }

// Closes are the attributes of a button that closes the dialog it is in.
func Closes() templ.Attributes { return templ.Attributes{"data-erp-close": true} }

// Link is a link in text: a document number (Code), or the standalone
// link under a card ("All approvals", with its arrow).
type Link struct {
	Label      Msg
	Href       string
	Code       bool
	Standalone bool
	Inline     bool // underlined, inside a sentence or a message
}

// Render draws the link.
func (l Link) Render(ctx context.Context, w io.Writer) error { return draw(ctx, w, l.view()) }

func (l Link) attrs() templ.Attributes {
	code, alone := "", ""
	if l.Code {
		code = "erp-code"
	}
	if l.Standalone {
		alone = "erp-link--standalone"
	}
	if l.Inline {
		alone = "erp-link--inline"
	}
	a := class("erp-link", code, alone)
	a["href"] = href(l.Href)
	if l.Code {
		a["translate"] = "no"
	}
	return a
}

func (l Link) arrow() templ.Component {
	return when(l.Standalone, Glyph{Name: "arrow-right", Small: true, Flip: true})
}

// Tag is a state in words on a tinted ground: one per row.
type Tag struct {
	Label Msg
	Tone  string // Neutral, Info, Success, Warning, Severe, Danger
	Small bool
}

// Render draws the tag.
func (t Tag) Render(ctx context.Context, w io.Writer) error { return draw(ctx, w, t.view()) }

func (t Tag) attrs() templ.Attributes {
	small := ""
	if t.Small {
		small = "erp-tag--sm"
	}
	return class("erp-tag", mod("erp-tag", t.Tone), small)
}

// Status is a state as an icon and words, where a tag would be too heavy
// (a fact of a header, a check of an approval).
type Status struct {
	Label Msg
	Tone  string
}

// Render draws the status.
func (s Status) Render(ctx context.Context, w io.Writer) error { return draw(ctx, w, s.view()) }

func (s Status) attrs() templ.Attributes {
	tone := s.Tone
	if tone == Neutral {
		tone = "neutral"
	}
	return class("erp-status", mod("erp-status", tone))
}

// Message is a message bar: what happened and what to do next, plainly.
// A Danger message is an alert; any other a status. Items list what to
// fix, each a link to its field (a form's error summary).
type Message struct {
	Tone    string // Info (the default), Success, Warning, Severe, Danger
	Title   Msg
	Body    templ.Component
	Items   []Link
	Actions templ.Component
	Page    bool   // across the page, under its header
	ID      string // an id, to focus or describe by
}

// Render draws the message.
func (m Message) Render(ctx context.Context, w io.Writer) error { return draw(ctx, w, m.view()) }

func (m Message) tone() string {
	if m.Tone == Neutral {
		return Info
	}
	return m.Tone
}

func (m Message) attrs() templ.Attributes {
	page := ""
	if m.Page {
		page = "erp-message--page"
	}
	a := class("erp-message", mod("erp-message", m.tone()), page)
	a["role"] = "status"
	if m.Tone == Danger {
		a["role"] = "alert"
	}
	if m.ID != "" {
		a["id"], a["tabindex"] = m.ID, "-1"
	}
	return a
}

// inline is the link as it reads inside a message.
func inline(l Link) Link {
	l.Inline, l.Standalone = true, false
	return l
}

// Empty is what a list or a panel shows instead of nothing: what is
// missing, why, and the way on.
type Empty struct {
	Icon    string // default "document-search"
	Title   Msg
	Body    Msg
	Actions templ.Component
}

// Render draws the empty state.
func (e Empty) Render(ctx context.Context, w io.Writer) error { return draw(ctx, w, e.view()) }

func (e Empty) icon() templ.Component {
	if e.Icon == "" {
		return Glyph{Name: "document-search"}
	}
	return Glyph{Name: e.Icon}
}

// Card is a panel that floats on the page: a title, its content, a foot.
// Span is its width in a dashboard's twelve columns (3, 4, 6, 8 or 12).
type Card struct {
	Title Msg
	Aside templ.Component // beside the title: a count, a tag
	Body  templ.Component
	Foot  templ.Component
	Span  int
}

// Render draws the card.
func (c Card) Render(ctx context.Context, w io.Writer) error { return draw(ctx, w, c.view()) }

// span is a dashboard column class; a width the grid does not have is the
// whole row.
func span(n int) string {
	switch n {
	case 0:
		return ""
	case 3:
		return "erp-col-3"
	case 4:
		return "erp-col-4"
	case 6:
		return "erp-col-6"
	case 8:
		return "erp-col-8"
	}
	return "erp-col-12"
}

// Stat is a stat tile: one number that matters, compact, with the exact
// value one hover away (Exact) and what it changed by.
type Stat struct {
	Label Msg
	Value Msg    // the figure, compact ("1.2M", Compact)
	Unit  Msg    // after the figure: a currency code, "days"
	Exact string // the exact value, the figure's title
	Delta Msg    // the change ("6.6%"), strong
	Note  Msg    // what it compares with ("vs. November")
	Tone  string // "good", "bad" or "": colours the change, which the words say too
	Href  string // the tile is a link to the list behind the number
	Span  int
	// Featured fills the tile with the tint gradient (design system 2.2):
	// the one number a dashboard leads with, at most one per screen.
	Featured bool
}

// Render draws the tile.
func (s Stat) Render(ctx context.Context, w io.Writer) error {
	if s.Href == "" {
		return draw(ctx, w, s.tile())
	}
	return draw(ctx, w, s.link())
}

func (s Stat) attrs() templ.Attributes {
	featured := ""
	if s.Featured {
		featured = "erp-stat--featured"
	}
	a := class("erp-card", "erp-stat", featured, span(s.Span))
	if s.Href != "" {
		a["href"] = href(s.Href)
	}
	return a
}

func (s Stat) valueAttrs() templ.Attributes {
	a := class("erp-stat-value")
	if s.Exact != "" {
		a["title"] = s.Exact
	}
	return a
}

func (s Stat) deltaAttrs() templ.Attributes {
	a := class("erp-stat-delta")
	if s.Tone != "" {
		a["data-tone"] = s.Tone
	}
	return a
}

// Crumb is one step of a breadcrumb.
type Crumb struct {
	Label Msg
	Href  string
}

// Breadcrumb is where the page is: the module, the list, the document.
// The last step is the page itself and is not a link.
type Breadcrumb []Crumb

// Render draws the breadcrumb; none draws nothing.
func (b Breadcrumb) Render(ctx context.Context, w io.Writer) error {
	if len(b) == 0 {
		return nil
	}
	return draw(ctx, w, b.view())
}

func (b Breadcrumb) crumb(i int) templ.Component {
	if i == len(b)-1 {
		return currentCrumb(b[i].Label)
	}
	return crumbLink(Link{Label: b[i].Label, Href: b[i].Href})
}

// Tab is one tab: a link to the page's other section or view.
type Tab struct {
	Label   Msg
	Href    string
	Current bool
	Count   string // a count beside the label; "": none
}

// Tabs are the sections of a document or the views of a list, as links:
// the server renders the chosen one, so they work without script.
type Tabs struct {
	Label Msg // what the tabs choose between, for assistive technology
	Items []Tab
}

// Render draws the tabs; none draws nothing.
func (t Tabs) Render(ctx context.Context, w io.Writer) error {
	if len(t.Items) == 0 {
		return nil
	}
	return draw(ctx, w, t.view())
}

func (t Tabs) label(ctx context.Context) templ.Attributes {
	return templ.Attributes{"aria-label": t.Label.String(ctx)}
}

func (t Tab) attrs() templ.Attributes {
	a := templ.Attributes{"class": "erp-tab", "href": href(t.Href)}
	if t.Current {
		a["aria-current"] = "page"
	}
	return a
}

func (t Tab) count() templ.Component {
	return when(t.Count != "", badge(t.Count))
}

// Toolbar holds the actions of the table or document below it: the
// actions from the start, the view controls at the end.
type Toolbar struct {
	Start templ.Component
	End   templ.Component
}

// Render draws the toolbar; without content, nothing.
func (t Toolbar) Render(ctx context.Context, w io.Writer) error {
	if t.Start == nil && t.End == nil {
		return nil
	}
	return draw(ctx, w, t.view())
}

// Pagination is the bar under a table: the range shown and the way to the
// previous and next page. The API pages by cursor, so there is no page
// number; Range says what is shown ("1–25 of 1,284" where the total is
// known).
type Pagination struct {
	Range Msg
	Prev  string // the previous page's address; "": this is the first
	Next  string // the next page's address; "": this is the last
}

// Render draws the bar; without a range or a page to go to, nothing.
func (p Pagination) Render(ctx context.Context, w io.Writer) error {
	if p.Range.Empty() && p.Prev == "" && p.Next == "" {
		return nil
	}
	return draw(ctx, w, p.view())
}

// pageLink are the attributes of the way to the previous or next page:
// a link's, or where there is none a disabled one's in name only.
func pageLink(ctx context.Context, to string, label i18n.Key) templ.Attributes {
	a := templ.Attributes{"class": "erp-btn erp-btn--icon erp-btn--subtle", "aria-label": i18n.T(ctx, label)}
	if to == "" {
		a["role"], a["aria-disabled"] = "link", "true"
		return a
	}
	a["href"] = href(to)
	return a
}

// Fact is one labelled value.
type Fact struct {
	Label Msg
	Value templ.Component
}

// Facts is a description list: the key facts of a document as a grid, or
// with Rows as label and value pairs under each other.
type Facts struct {
	Items []Fact
	Rows  bool
}

// Render draws the list; none draws nothing.
func (f Facts) Render(ctx context.Context, w io.Writer) error {
	if len(f.Items) == 0 {
		return nil
	}
	return draw(ctx, w, f.view())
}

func (f Facts) attrs() templ.Attributes {
	rows := ""
	if f.Rows {
		rows = "erp-dl--rows"
	}
	return class("erp-dl", rows)
}

// Event is one entry of a timeline: who did what, when. An agent's entry
// says "Automated" and carries the bot (Agent). Who is a name and Quote
// what someone wrote: another party's text, never translated, in which
// htmx reads no attribute (ADR-0052 §7).
type Event struct {
	Icon  string // default "circle"; an agent's is the bot
	Tone  string // Info, Success, Danger, "pending" or Neutral
	Who   Msg
	Agent bool
	What  templ.Component
	At    time.Time // zero: not yet (a pending step)
	Note  Msg       // a detail after the time
	Quote Msg       // a comment, quoted
}

// Timeline is a document's history, oldest first.
type Timeline []Event

// Render draws the timeline; none draws nothing.
func (t Timeline) Render(ctx context.Context, w io.Writer) error {
	if len(t) == 0 {
		return nil
	}
	return draw(ctx, w, t.view())
}

func (e Event) dot() templ.Attributes {
	a := class("erp-timeline-dot")
	if e.Tone != Neutral {
		a["data-tone"] = e.Tone
	}
	return a
}

func (e Event) icon() templ.Component {
	switch {
	case e.Tone == "pending":
		return templ.NopComponent
	case e.Agent:
		return Icon("bot")
	case e.Icon == "":
		return Icon("circle")
	}
	return Icon(e.Icon)
}

func (e Event) when() templ.Component { return when(!e.At.IsZero(), DateTime(e.At)) }

// AgentNote is what an agent suggests: always named by its role, always
// marked automated, with what it is based on.
type AgentNote struct {
	Agent Msg // the agent's role: "Risk agent"
	Text  Msg
	Basis Msg
}

// Approval is the approval panel beside a document: who asks, for what,
// the checks made, what an agent suggests, and the decision's actions.
type Approval struct {
	Title     Msg
	Due       templ.Component // a tag: "Due tomorrow"
	Requester Msg
	Subject   Msg
	Amount    *Amount
	Checks    []Status
	Note      *AgentNote
	Actions   templ.Component
}

// Render draws the panel.
func (a Approval) Render(ctx context.Context, w io.Writer) error { return draw(ctx, w, a.view()) }

func (a Approval) amount() templ.Component {
	if a.Amount == nil {
		return templ.NopComponent
	}
	amount := *a.Amount
	amount.Large = true
	return amount
}

func (a Approval) note() templ.Component {
	if a.Note == nil {
		return templ.NopComponent
	}
	return agentNote(*a.Note)
}

// Dialog is a modal dialog for a decision that needs a confirmation. Its
// title asks the question and its confirming button repeats the verb. A
// button with Opens(ID) opens it and one with Closes() closes it; both
// need the design system's script, so what it confirms must also be
// reachable without it (a page of its own).
type Dialog struct {
	ID      string
	Title   Msg
	Body    templ.Component
	Actions templ.Component
	Wide    bool
}

// Render draws the dialog, closed.
func (d Dialog) Render(ctx context.Context, w io.Writer) error { return draw(ctx, w, d.view()) }

func (d Dialog) attrs() templ.Attributes {
	wide := ""
	if d.Wide {
		wide = "erp-dialog--wide"
	}
	return merge(class("erp-dialog", wide), templ.Attributes{"id": d.ID, "aria-labelledby": d.ID + "-title"})
}

func (d Dialog) closeButton() templ.Component {
	return Button{Label: M(i18n.DSClose), Icon: "dismiss", IconOnly: true, Kind: Subtle, Attrs: Closes()}
}

// PageHeader is the top of every page inside the shell: where the page is,
// what it is, its state and its actions, then a document's key facts and
// its tabs.
type PageHeader struct {
	Breadcrumb Breadcrumb
	Title      Msg
	Code       string          // a document's number, after its type
	Status     templ.Component // a document's status tag
	Sub        Msg             // a document's partner; a list's count
	Actions    templ.Component // one primary button, the rest default
	Facts      Facts
	Tabs       Tabs
}

// Render draws the header.
func (p PageHeader) Render(ctx context.Context, w io.Writer) error { return draw(ctx, w, p.view()) }

func (p PageHeader) code() templ.Component { return when(p.Code != "", Code(p.Code)) }

func (p PageHeader) sub() templ.Component { return when(!p.Sub.Empty(), small(p.Sub)) }

func (p PageHeader) actions() templ.Component {
	return when(p.Actions != nil, pageActions(slot(p.Actions)))
}

// ListItem is one entry of a list in a card: what it is, a second line,
// and a value at the end.
type ListItem struct {
	Title templ.Component
	Sub   Msg
	End   templ.Component
	Href  string
}

// List is a short list in a card or a panel: what waits for the person,
// the companies they work in. A long or sortable list is a Table.
type List []ListItem

// Render draws the list; none draws nothing.
func (l List) Render(ctx context.Context, w io.Writer) error {
	if len(l) == 0 {
		return nil
	}
	return draw(ctx, w, l.view())
}

func (i ListItem) item() templ.Component {
	if i.Href == "" {
		return listText(i)
	}
	return listLink(i)
}

func (i ListItem) sub() templ.Component { return when(!i.Sub.Empty(), small(i.Sub)) }

func (i ListItem) end() templ.Component { return when(i.End != nil, span1(slot(i.End))) }

// Principal is who did something, by name: a person, or an agent, which
// carries the bot and is named by its role (automation is visible). The
// name is another party's text: never translated, and htmx reads no
// attribute in it. A name the API did not give says so.
type Principal struct {
	Name  string
	Agent bool
}

// Render draws the name.
func (p Principal) Render(ctx context.Context, w io.Writer) error {
	if p.Name == "" {
		return draw(ctx, w, M(i18n.NameUnknown))
	}
	if p.Agent {
		return draw(ctx, w, agentName(p.Name))
	}
	return draw(ctx, w, personName(p.Name))
}
