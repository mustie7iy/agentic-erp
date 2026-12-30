package ui

import (
	"strconv"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// Invoice is one supplier invoice (ADR-0052 §2, T73e): its summary and
// lines, the document it was captured from, the latest three-way match,
// its purchase order and receipts, the agents' recommendations and what
// the person may do. It is a document of the design system
// (ds.DocumentPage, ADR-0085): the number, status and facts in the
// header, then a card for each part.
func Invoice(s Shell, ip InvoicePage) templ.Component {
	return Screen(s, invoiceDocument(ip))
}

// invoiceDocument fills the document.
func invoiceDocument(ip InvoicePage) ds.DocumentPage {
	return ds.DocumentPage{
		Header: ds.PageHeader{
			Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.InvoicesTitle), Href: InvoicesPath}, {Label: ds.M(i18n.InvoiceTitle)}},
			Title:      ds.M(i18n.InvoiceTitle), Code: ip.Number, Status: invoiceStatus(ip.Header.Status),
			Actions: invoiceLinks(ip), Facts: invoiceFacts(ip.Header),
		},
		Notice: invoiceNotices(ip),
		Body:   ds.Group(invoiceCards(ip)...),
	}
}

// invoiceLinks are the ways on from the invoice: its change while it is
// parked, and the clearing of down payments once it is posted (T73e4);
// nil when the person has neither.
func invoiceLinks(ip InvoicePage) templ.Component {
	var links []templ.Component
	if ip.Edit != "" {
		links = append(links, ds.Button{Label: ds.M(i18n.InvoiceEdit), Href: ip.Edit, Icon: "edit"})
	}
	if ip.DownPayments != "" {
		links = append(links, ds.Button{Label: ds.M(i18n.InvoiceDownPayments), Href: ip.DownPayments})
	}
	if links == nil {
		return nil
	}
	return ds.Group(links...)
}

// invoiceNotices are the page's messages: that an agent entered the
// invoice (a proposal for a person to check), what was just done, and the
// API's refusal of what was asked.
func invoiceNotices(ip InvoicePage) templ.Component {
	var out []templ.Component
	if ip.Done != "" {
		out = append(out, ds.Message{Tone: ds.Success, ID: "invoice-done", Title: ds.M(i18n.InvoiceDoneTitle), Body: ds.M(ip.Done)})
	}
	if ip.Refusal != nil {
		out = append(out, invoiceRefusal(*ip.Refusal))
	}
	if ip.AgentMade {
		out = append(out, ds.Message{Tone: ds.Warning, Body: ds.M(i18n.InvoiceAgentMade)})
	}
	return ds.Group(out...)
}

// invoiceFacts are an invoice's summary. Its texts are data.
func invoiceFacts(h InvoiceHeader) ds.Facts {
	items := []ds.Fact{{Label: ds.M(i18n.InvoiceGross), Value: ds.Amount{Value: h.Gross.Amount, Currency: h.Gross.Currency, Large: true}},
		{Label: ds.M(i18n.InvoiceTax), Value: ds.Money(h.Tax.Amount, h.Tax.Currency)}}
	if h.HoldReason != "" {
		items = append(items, ds.Fact{Label: ds.M(i18n.InvoiceHold), Value: ds.Data(h.HoldReason)})
	}
	items = append(items, ds.Fact{Label: ds.M(i18n.InvoiceSupplier), Value: supplierValue(h.Supplier)},
		ds.Fact{Label: ds.M(i18n.InvoiceReference), Value: ds.Data(h.Reference)})
	if h.Company != "" {
		items = append(items, ds.Fact{Label: ds.M(i18n.InvoiceCompany), Value: ds.Data(h.Company)})
	}
	items = append(items, ds.Fact{Label: ds.M(i18n.InvoiceKind), Value: Labelled(h.Kind)}, ds.Fact{Label: ds.M(i18n.InvoiceDate), Value: ds.Date(h.Date)})
	if h.NoOrder {
		items = append(items, ds.Fact{Label: ds.M(i18n.InvoiceOrder), Value: ds.M(i18n.InvoiceNoOrder)})
	}
	if h.PostingDay != nil {
		items = append(items, ds.Fact{Label: ds.M(i18n.InvoicePosting), Value: ds.Date(*h.PostingDay)})
	}
	if h.TaxDay != nil {
		items = append(items, ds.Fact{Label: ds.M(i18n.InvoiceTaxDate), Value: ds.Date(*h.TaxDay)})
	}
	items = append(items, ds.Fact{Label: ds.M(i18n.InvoiceSource), Value: Labelled(h.Source)},
		ds.Fact{Label: ds.M(i18n.InvoiceEnteredBy), Value: principal(h.EnteredBy)})
	if h.Exception != "" {
		items = append(items, ds.Fact{Label: ds.M(i18n.InvoiceException), Value: ds.Link{Label: ds.M(i18n.InvoiceExceptionOpen), Href: h.Exception, Standalone: true}})
	}
	if h.Entry != "" {
		items = append(items, ds.Fact{Label: ds.M(i18n.EntryTitle), Value: ds.Link{Label: ds.M(i18n.ParkedJournalLink), Href: h.Entry, Standalone: true}})
	}
	return ds.Facts{Items: items}
}

// invoiceCards are the parts of the invoice, each a card: its lines, the
// tax per code, the document, the match with the way to the order, the
// recommendations; the actions first, as the row of decisions.
func invoiceCards(ip InvoicePage) []templ.Component {
	cards := []templ.Component{invoiceActions(ip), ds.Card{Title: ds.M(i18n.LinesTitle), Body: ds.LineItems{Table: invoiceLines(ip.Lines)}}}
	if ip.Tax != nil {
		cards = append(cards, ds.Card{Title: ds.M(i18n.InvoiceTaxTitle), Body: invoiceTax(*ip.Tax)})
	}
	cards = append(cards, invoiceScan(ip.Document), ds.Card{Title: ds.M(i18n.MatchTitle), Body: invoiceMatch(ip)})
	if ip.Order != "" {
		cards = append(cards, ds.Live{Get: ip.Order, Body: ds.Link{Label: ds.M(i18n.OrderShow), Href: ip.Order, Standalone: true}})
	}
	if ip.RecsShown {
		cards = append(cards, invoiceRecs(ip)...)
	}
	return cards
}

// invoiceNo is a line's or an item's number.
func invoiceNo(n int32) templ.Component { return ds.Code(strconv.Itoa(int(n))) }

// invoiceLines are the invoice's lines; a quantity carries its unit as an
// amount its currency.
func invoiceLines(lines []Line) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.LinesLabel),
		Columns: []ds.Column{{Label: ds.M(i18n.LineNo)}, {Label: ds.M(i18n.LineOrderItem)}, {Label: ds.M(i18n.LineDescription)},
			{Label: ds.M(i18n.LineQuantity), Numeric: true}, {Label: ds.M(i18n.LineAmount), Numeric: true}, {Label: ds.M(i18n.LineTaxCode)}}}
	for _, l := range lines {
		item := templ.Component(ds.M(i18n.LineNone))
		if l.OrderItem != 0 {
			item = invoiceNo(l.OrderItem)
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{invoiceNo(l.No), item, ds.Data(l.Description), ds.Money(l.Quantity, l.Unit),
			ds.Money(l.Amount.Amount, l.Amount.Currency), codeOrNone(l.TaxCode)}})
	}
	return t
}

// invoiceScan is the document the invoice was captured from (ADR-0052
// §7), in a sandboxed frame served with its own sandboxing policy, and a
// link to it alone; an invoice not captured from a document says it has
// none.
func invoiceScan(path string) ds.Card {
	c := ds.Card{Title: ds.M(i18n.DocumentTitle), Body: ds.M(i18n.DocumentNone)}
	if path != "" {
		c.Body = ds.Frame{Src: path, Title: ds.M(i18n.DocumentFrame)}
		c.Foot = ds.Link{Label: ds.M(i18n.DocumentOpen), Href: path, Standalone: true}
	}
	return c
}

// invoiceMatch is the invoice's latest three-way match, or why there is
// none: when, by whom and with which tolerances, and its issues, whose
// explanations are the API's.
func invoiceMatch(ip InvoicePage) templ.Component {
	switch {
	case !ip.HasOrder:
		return ds.M(i18n.MatchNoOrder)
	case ip.MatchError != nil:
		return RefusalMessage(*ip.MatchError)
	case ip.Match == nil:
		return ds.M(i18n.MatchNone)
	}
	m := *ip.Match
	facts := ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.MatchWhen), Value: ds.Date(m.When.UTC())},
		{Label: ds.M(i18n.MatchBy), Value: principal(m.By)}, {Label: ds.M(i18n.MatchConfig), Value: invoiceNo(m.Config)}}}
	if m.Clean {
		return ds.Group(facts, ds.Status{Label: ds.M(i18n.MatchClean), Tone: ds.Success})
	}
	return ds.Group(facts, ds.Status{Label: ds.M(i18n.MatchIssues, len(m.Issues)), Tone: ds.Warning}, invoiceIssues(m.Issues))
}

// invoiceRecs are the agents' recommendations on the invoice: each
// shown, never applied (ADR-0052 §7), with the decision form while it is
// open. The first card says what a recommendation is, or why there is
// none to show.
func invoiceRecs(ip InvoicePage) []templ.Component {
	head := ds.Card{Title: ds.M(i18n.RecsTitle)}
	switch {
	case ip.RecsError != nil:
		head.Body = RefusalMessage(*ip.RecsError)
		return []templ.Component{head}
	case len(ip.Recs) == 0:
		head.Body = ds.M(i18n.RecsNone)
		return []templ.Component{head}
	}
	notes := []templ.Component{ds.M(i18n.RecsHint)}
	if ip.RecsWhy != "" {
		notes = append(notes, ds.Message{Tone: ds.Warning, Body: ds.M(ip.RecsWhy)})
	}
	head.Body = ds.Group(notes...)
	cards := []templ.Component{head}
	for _, r := range ip.Recs {
		cards = append(cards, invoiceRec(r))
	}
	return cards
}

// invoiceRec is one recommendation: what the agent recommends, its text
// as plain data, and what people decided.
func invoiceRec(r RecommendationView) ds.Card {
	outcome := ds.Tag{Label: labelMsg(r.Outcome)}
	switch r.Outcome.Key {
	case i18n.RecAccepted:
		outcome.Tone = ds.Success
	case i18n.RecOpen:
		outcome.Tone = ds.Info
	default: // decided otherwise, or a value the catalog does not name: no tone
	}
	facts := ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.RecBy), Value: principal(r.Agent)},
		{Label: ds.M(i18n.RecAt), Value: ds.Date(r.At.UTC())}, {Label: ds.M(i18n.RecOutcome), Value: outcome}}}
	if r.DecidedBy != nil {
		facts.Items = append(facts.Items, ds.Fact{Label: ds.M(i18n.RecDecidedBy), Value: principal(*r.DecidedBy)})
	}
	body := []templ.Component{ds.Message{Tone: ds.Warning, Body: ds.M(i18n.AgentText)}, facts, ds.Data(r.Content)}
	if r.Decide != nil {
		body = append(body, invoiceRecForm(*r.Decide))
	}
	return ds.Card{Title: labelMsg(r.Kind), Body: ds.Group(body...)}
}

// invoiceRecForm records what the person did with a recommendation
// (decideRecommendation, human-only): one choice, an optional comment.
func invoiceRecForm(f RecommendationForm) ds.ActionForm {
	choice := ds.Choices{ID: f.ID, Name: FieldOutcome, Legend: ds.M(i18n.RecDecideLegend), Error: keyMsg(f.OutcomeError)}
	for _, o := range RecommendationOutcomes {
		choice.Items = append(choice.Items, ds.Choice{Value: o.Value, Label: ds.M(outcomeText[o.Value]), Checked: o.Value == f.Outcome})
	}
	comment := ds.Field{Kind: ds.TextAreaField, ID: f.ID + "-comment", Name: FieldComment, Label: ds.M(i18n.ActionReleaseComment),
		Help: ds.M(i18n.ActionCommentHint), Value: f.Comment, Error: keyMsg(f.CommentError)}
	return ds.ActionForm{Action: f.Action, CSRF: f.CSRF, Hidden: sentHidden(f.ETag, f.Key), Body: ds.Group(choice, comment),
		Submit: ds.Button{Label: ds.M(i18n.RecDecideSubmit)}}
}

// invoiceActions is what the person may do with the invoice in its
// status, or why there is nothing. The first action that takes the
// invoice on is the page's primary button; one that stops or undoes it
// is a danger button, and its reason is what confirms it.
func invoiceActions(ip InvoicePage) ds.Decisions {
	d := ds.Decisions{Label: ds.M(i18n.ActionsTitle)}
	var notes []templ.Component
	if ip.Pending {
		notes = append(notes, ds.Message{Body: ds.M(i18n.ActionsPending)})
	}
	if len(ip.Actions) == 0 && ip.Ask == nil {
		notes = append(notes, ds.Note{Body: ds.M(ip.Why)})
	}
	if notes != nil {
		d.Note = ds.Group(notes...)
	}
	primary := true
	for _, a := range ip.Actions {
		d.Forms = append(d.Forms, invoiceActionForm(a, primary))
		primary = primary && actionSpecs[a.Verb].Warning
	}
	if ip.Ask != nil {
		d.Forms = append(d.Forms, invoiceAsk(*ip.Ask))
	}
	return d
}

// invoiceAsk asks the exceptions agent to look into the invoice: one
// button, sent as the form that asks an agent for a run is.
func invoiceAsk(a AgentAsk) ds.ActionForm {
	return ds.ActionForm{ID: "act-ask-agent", Action: NewAgentRunPath, CSRF: a.CSRF, Help: ds.M(i18n.InvoiceAskAgentHint),
		Hidden: []ds.Hidden{{Name: FieldAgentRunAgent, Value: a.Agent}, {Name: FieldAgentRunParam + a.Param, Value: a.Value},
			{Name: FieldIdempotency, Value: a.Key}},
		Submit: ds.Button{Label: ds.M(i18n.AgentRunAskButton), Icon: "sparkle", Submit: true}}
}

// invoiceActionForm is one action: a real form posting the CSRF token,
// the invoice's ETag as If-Match and the form's own idempotency key, with
// its reason or comment and its date where it takes them.
func invoiceActionForm(a ActionForm, primary bool) ds.ActionForm {
	spec := actionSpecs[a.Verb]
	var fields []ds.Field
	if spec.Text != "" {
		fields = append(fields, ds.Field{Kind: ds.TextAreaField, ID: "act-" + a.Verb + "-text", Name: FieldComment, Label: ds.M(spec.Text),
			Help: ds.M(spec.TextHint), Value: a.Text, Error: keyMsg(a.TextError), Required: spec.Required})
	}
	if spec.Date != "" {
		fields = append(fields, ds.Field{Kind: ds.DateField, ID: "act-" + a.Verb + "-date", Name: FieldDate, Label: ds.M(spec.Date),
			Help: ds.M(spec.DateHint), Value: a.Date, Error: keyMsg(a.DateError), Attrs: invoiceTyped()})
	}
	button := ds.Button{Label: ds.M(spec.Button), Submit: true}
	switch {
	case spec.Warning:
		button.Kind = ds.DangerKind
	case primary:
		button.Kind = ds.Primary
	}
	return ds.ActionForm{ID: "act-" + a.Verb, Action: a.Action, CSRF: a.CSRF, Hidden: sentHidden(a.ETag, a.Key), Fields: fields, Help: keyMsg(spec.Hint),
		Submit: button}
}

// OrderPage is an invoice's purchase order and receipts as a page of its
// own, for a browser without htmx.
func OrderPage(s Shell, o OrderView) templ.Component {
	return Screen(s, ds.DocumentPage{
		Header: ds.PageHeader{
			Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.InvoicesTitle), Href: InvoicesPath}, {Label: ds.M(i18n.InvoiceTitle), Href: o.Back}, {Label: ds.M(i18n.OrderTitle)}},
			Title:      ds.M(i18n.OrderTitle), Actions: ds.Button{Label: ds.M(i18n.OrderBack), Href: o.Back, Icon: "arrow-left"},
		},
		Body: ds.Group(invoiceOrder(o, false)...),
	})
}

// OrderSection is the purchase order and receipts in the invoice's page:
// what htmx puts in the place of the link to them.
func OrderSection(o OrderView) templ.Component {
	return ds.Region{ID: "invoice-order", Stack: true, Body: ds.Group(invoiceOrder(o, true)...)}
}

// invoiceOrder are the order's cards: its summary, titled in the
// invoice's page (its own page's header says it), its items (ordered,
// price, received) and its goods receipts, one row per receipt item; or
// the API's refusal to show them.
func invoiceOrder(o OrderView, titled bool) []templ.Component {
	head := ds.Card{}
	if titled {
		head.Title = ds.M(i18n.OrderTitle)
	}
	if o.Refusal != nil {
		head.Body = RefusalMessage(*o.Refusal)
		return []templ.Component{head}
	}
	head.Body = ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.OrderNumber), Value: ds.Code(o.Header.Number)},
		{Label: ds.M(i18n.OrderStatus), Value: Labelled(o.Header.Status)}, {Label: ds.M(i18n.OrderDate), Value: ds.Date(o.Header.Date)},
		{Label: ds.M(i18n.OrderTotal), Value: ds.Money(o.Header.Total.Amount, o.Header.Total.Currency)}}}
	items := ds.Table{Caption: ds.M(i18n.OrderItems),
		Columns: []ds.Column{{Label: ds.M(i18n.OrderItem)}, {Label: ds.M(i18n.LineDescription)}, {Label: ds.M(i18n.OrderOrdered), Numeric: true},
			{Label: ds.M(i18n.OrderPrice), Numeric: true}, {Label: ds.M(i18n.OrderReceived), Numeric: true}, {Label: ds.M(i18n.LineTaxCode)}}}
	for _, it := range o.Items {
		items.Rows = append(items.Rows, ds.Row{Cells: []templ.Component{invoiceNo(it.No), ds.Data(it.Description), ds.Money(it.Ordered, it.Unit),
			ds.Money(it.Price.Amount, it.Price.Currency), ds.Money(it.Received, it.Unit), codeOrNone(it.TaxCode)}})
	}
	receipts := ds.Table{Caption: ds.M(i18n.ReceiptsLabel), Empty: ds.Empty{Icon: "box", Title: ds.M(i18n.ReceiptsNone)},
		Columns: []ds.Column{{Label: ds.M(i18n.ReceiptNumber)}, {Label: ds.M(i18n.ReceiptDate)}, {Label: ds.M(i18n.OrderItem)},
			{Label: ds.M(i18n.LineQuantity), Numeric: true}}}
	for _, rc := range o.Receipts {
		receipts.Rows = append(receipts.Rows, ds.Row{Cells: []templ.Component{ds.Code(rc.Number), ds.Date(rc.Date), invoiceNo(rc.OrderItem),
			ds.Money(rc.Quantity, rc.Unit)}})
	}
	return []templ.Component{head, ds.Card{Title: ds.M(i18n.OrderItems), Body: ds.LineItems{Table: items}},
		ds.Card{Title: ds.M(i18n.ReceiptsTitle), Body: ds.LineItems{Table: receipts}}}
}

// InvoiceRefused is a page of the API's refusal of something of an
// invoice alone (its document), with the way back to the invoice.
func InvoiceRefused(s Shell, heading i18n.Key, back string, r Refusal) templ.Component {
	return Screen(s, ds.DocumentPage{
		Header: ds.PageHeader{Title: ds.M(heading), Actions: ds.Button{Label: ds.M(i18n.OrderBack), Href: back, Icon: "arrow-left"}},
		Notice: invoiceRefusal(r),
	})
}
