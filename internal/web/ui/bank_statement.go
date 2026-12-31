package ui

import (
	"strconv"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// Statement is one bank statement (ADR-0052 §2, T73g), a document of the
// design system (ADR-0085): its summary in the header, a gap before it,
// and each line as a card with the bank's booking, its match and the
// person's decisions on it, folded until opened.
func Statement(s Shell, sp StatementPage) templ.Component {
	return Screen(s, statementDocument(sp))
}

// statementDocument fills the document.
func statementDocument(sp StatementPage) ds.DocumentPage {
	actions := []templ.Component{ds.Button{Label: ds.M(i18n.StatementReport), Href: sp.Report}}
	if sp.File != "" {
		actions = append(actions, ds.Button{Label: ds.M(i18n.StatementFile), Icon: "arrow-download", Href: sp.File, Attrs: templ.Attributes{"download": true}})
	}
	var body []templ.Component
	if sp.AcceptGap != nil {
		body = append(body, ds.Card{Body: gapForm(*sp.AcceptGap)})
	}
	if sp.Rules != nil {
		body = append(body, ds.Card{Body: rulesForm(*sp.Rules)})
	}
	if len(sp.Lines) == 0 {
		body = append(body, ds.Empty{Title: ds.M(i18n.StatementNoLines)})
	}
	for _, l := range sp.Lines {
		body = append(body, lineCard(l))
	}
	h := sp.Header
	return ds.DocumentPage{
		Header: ds.PageHeader{
			Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.BankTitle), Href: BankPath}, {Label: ds.Raw(h.Ref)}},
			Title:      ds.M(i18n.StatementTitle), Code: h.Ref, Status: statementTag(h.Status),
			Actions: ds.Group(actions...), Facts: ds.Facts{Items: statementFacts(h)},
		},
		Notice: ds.Group(statementMessages(sp)...),
		Body:   ds.Group(body...),
	}
}

// statementMessages say what was just done, with the way to its line,
// what the API refused, that a statement is missing before this one, and
// why the lines offer no decision.
func statementMessages(sp StatementPage) []templ.Component {
	var out []templ.Component
	if sp.Done != "" {
		done := ds.Message{Tone: ds.Success, ID: "statement-done", Title: ds.M(i18n.InvoiceDoneTitle), Body: ds.M(sp.Done)}
		if sp.DoneLine > 0 {
			done.Actions = ds.Button{Label: ds.M(i18n.LineGoTo, sp.DoneLine), Size: "xs", Href: "#line-" + strconv.Itoa(int(sp.DoneLine))}
		}
		out = append(out, done)
	}
	if sp.Refusal != nil {
		out = append(out, RefusalMessage(*sp.Refusal))
	}
	if sp.Gap {
		out = append(out, ds.Message{Tone: ds.Warning, ID: "statement-gap", Title: ds.M(i18n.StatementGapTitle), Body: ds.M(i18n.StatementGapBody)})
	}
	if a := sp.GapAccepted; a != nil {
		out = append(out, ds.Message{ID: "statement-gap-accepted", Title: ds.M(i18n.GapAcceptedTitle),
			Body: ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.GapAcceptedBy), Value: principal(a.By)}, {Label: ds.M(i18n.GapAcceptedAt), Value: ds.Date(a.At.UTC())},
				{Label: ds.M(i18n.GapAcceptedReason), Value: ds.Data(a.Reason)}}}})
	}
	if sp.Why != "" {
		out = append(out, ds.Message{Body: ds.M(sp.Why)})
	}
	return out
}

// statementFacts are a statement's summary. The account is masked; the
// day it was reconciled is the day in UTC, as no screen states a time's
// zone yet.
func statementFacts(h StatementHeader) []ds.Fact {
	facts := []ds.Fact{
		{Label: ds.M(i18n.StatementBank), Value: ds.Code(headerBank(h.Bank, h.Account))},
		{Label: ds.M(i18n.StatementSequence), Value: code(h.Sequence)},
		{Label: ds.M(i18n.StatementFormat), Value: ds.Code(h.Format)},
		{Label: ds.M(i18n.StatementOpening), Value: balanceOn(h.Opening, h.OpeningDay)},
		{Label: ds.M(i18n.StatementClosing), Value: balanceOn(h.Closing, h.ClosingDay)},
		{Label: ds.M(i18n.StatementLineCount), Value: number(h.Lines)},
	}
	if h.Previous != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.StatementPrevious), Value: ds.Link{Label: ds.M(i18n.StatementPreviousOpen), Href: h.Previous}})
	}
	if h.ReconciledAt != nil {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.StatementReconciledAt), Value: ds.Date(h.ReconciledAt.UTC())})
	}
	if h.ReconciledBy != nil {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.StatementReconciledBy), Value: principal(*h.ReconciledBy)})
	}
	return facts
}

// rulesForm runs the company's matching rules on the statement again:
// one button, with the statement's ETag and its own key.
func rulesForm(f LineForm) ds.Form {
	return ds.Form{Action: f.Action, CSRF: f.CSRF, Hidden: sentHidden(f.ETag, f.Key),
		Body:    ds.Note{Body: ds.M(i18n.StatementRulesHint)},
		Actions: ds.Button{Label: ds.M(i18n.StatementRules), Submit: true}}
}

// lineCard is one line, the target of the links to it: the bank's
// booking, its match, and the person's decisions on it.
func lineCard(l LineView) ds.Region {
	body := []templ.Component{ds.Facts{Items: lineFacts(l)}}
	if l.Match != nil {
		body = append(body, matchCard(*l.Match))
	}
	body = append(body, lineDecisions(l))
	return ds.Region{ID: l.Anchor, Stack: true, Body: ds.Card{Title: ds.M(i18n.LineTitle, l.No), Aside: lineTag(l.Status), Body: ds.Group(body...)}}
}

// lineFacts are the bank's booking: its references and text are the
// bank's own, shown as they are.
func lineFacts(l LineView) []ds.Fact {
	facts := []ds.Fact{
		{Label: ds.M(i18n.LineAmountLabel), Value: money(l.Amount)},
		{Label: ds.M(i18n.LineBooked), Value: ds.Date(l.BookingDay)},
		{Label: ds.M(i18n.LineValue), Value: ds.Date(l.ValueDay)},
		{Label: ds.M(i18n.LineCode), Value: code(l.Code)},
	}
	if l.Reversal {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.LineReversal), Value: ds.M(i18n.LineReversalYes)})
	}
	facts = append(facts, ds.Fact{Label: ds.M(i18n.LineBankRef), Value: code(l.BankRef)}, ds.Fact{Label: ds.M(i18n.LineOwnerRef), Value: code(l.OwnerRef)})
	if l.Text != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.LineText), Value: ds.Note{Body: ds.Raw(l.Text), Data: true}})
	}
	facts = append(facts, paymentFacts(l)...)
	if l.LastOutcome != nil {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.LineLastProposal), Value: labelMsg(*l.LastOutcome)})
	}
	return facts
}

// paymentFacts are who paid or was paid by a line, and what each payment
// says, which is what a person matches a customer's payment by; then how
// many payments of a batch booking are not shown. Of several payments
// each has both facts, a dash where the bank gave none, so that no
// payment's text stands under another's payer.
func paymentFacts(l LineView) []ds.Fact {
	var facts []ds.Fact
	several := len(l.Payments)+l.More > 1
	for _, p := range l.Payments {
		if p.Party != "" || several {
			facts = append(facts, ds.Fact{Label: ds.M(i18n.LineParty), Value: party(p.Party)})
		}
		switch {
		case p.Remittance != "":
			facts = append(facts, ds.Fact{Label: ds.M(i18n.LineRemittance), Value: ds.Note{Body: ds.Raw(p.Remittance), Data: true}})
		case several:
			facts = append(facts, ds.Fact{Label: ds.M(i18n.LineRemittance), Value: none})
		}
	}
	if l.More > 0 {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.LineMorePayments), Value: number(l.More)})
	}
	return facts
}

// lineTag is a line's status: posted is done, a proposal and a posting
// that waits ask for someone; the word says it.
func lineTag(l Label) ds.Tag { return ds.Tag{Label: labelMsg(l), Tone: lineTone(l)} }

// lineTone is the tone of a line's status.
func lineTone(l Label) string {
	switch l.Key {
	case i18n.LineStatusPosted:
		return ds.Success
	case i18n.LineStatusPending, i18n.LineStatusProposed:
		return ds.Warning
	default:
		return ds.Neutral
	}
}

// matchCard is a line's live match: who made it and why, what it clears
// (an open match's candidates by number), and its posting. The reason is
// another party's text, shown as it is; an agent's proposal carries the
// bot and says it is the agent's.
func matchCard(m MatchInfo) ds.Card {
	card := ds.Card{Title: labelMsg(m.Kind)}
	var body []templ.Component
	if m.Agent {
		card.Aside = ds.Tag{Label: ds.M(i18n.TagAgent), Tone: ds.Info}
		body = append(body, ds.Note{Body: ds.M(i18n.MatchAgentHint), Muted: true})
	}
	body = append(body, ds.Facts{Items: matchFacts(m)})
	if m.Reason != "" {
		body = append(body, ds.Note{Body: ds.Raw(m.Reason), Data: true})
	}
	var targets ds.List
	for _, t := range m.Targets {
		targets = append(targets, ds.ListItem{Title: targetText(t, m.Open)})
	}
	body = append(body, targets)
	if m.Approval != "" {
		body = append(body, ds.Note{Body: ds.M(i18n.MatchApprovalHint)})
		card.Foot = ds.Link{Label: ds.M(i18n.MatchApprovalOpen), Href: m.Approval, Standalone: true}
	}
	card.Body = ds.Group(body...)
	return card
}

// matchFacts are a match's state, rule and posting.
func matchFacts(m MatchInfo) []ds.Fact {
	facts := []ds.Fact{{Label: ds.M(i18n.MatchStatus), Value: labelMsg(m.Status)}}
	if m.Rule != nil {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.MatchRule), Value: labelMsg(*m.Rule)})
	}
	if m.Agent {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.MatchProposal), Value: labelMsg(m.Proposal)})
	}
	facts = append(facts, ds.Fact{Label: ds.M(i18n.MatchBy), Value: principal(m.By)})
	if m.PostingDay != nil {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.MatchPostingDay), Value: ds.Date(*m.PostingDay)})
	}
	if m.PostingReason != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.MatchPostingReason), Value: ds.Note{Body: ds.Raw(m.PostingReason), Data: true}})
	}
	if m.Entry != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.MatchEntry), Value: ds.Code(m.Entry)})
	}
	return facts
}

// targetText is one thing a match clears; an open match's under its
// candidate's number.
func targetText(t Target, open bool) templ.Component {
	var parts []templ.Component
	if open {
		parts = append(parts, ds.M(i18n.TargetCandidate, t.Candidate), ds.Value(" "))
	}
	switch {
	case t.Payment != "":
		parts = append(parts, ds.M(i18n.TargetPayment), ds.Value(" "), ds.Code(t.Payment))
		if t.BankFile != "" {
			parts = append(parts, ds.Value(" "), ds.M(i18n.TargetBankFile), ds.Value(" "), ds.Code(t.BankFile))
		}
	case t.Rule != "":
		parts = append(parts, ds.M(i18n.TargetRule), ds.Value(" "), ds.Code(t.Rule))
		if t.RuleText != "" {
			parts = append(parts, ds.Value(" "), ds.Data(t.RuleText))
		}
	case t.Incoming:
		parts = append(parts, ds.M(i18n.TargetIncoming))
	}
	return ds.Group(parts...)
}

// lineDecisions are the decisions the line offers, each folded until
// opened: a real form posting the CSRF token, the statement's ETag as
// If-Match, the line and the form's own idempotency key.
func lineDecisions(l LineView) ds.Accordion {
	var folds ds.Accordion
	for _, f := range []*LineForm{l.Accept, l.Reject} {
		if f != nil {
			folds = append(folds, lineFold(*f))
		}
	}
	if l.Manual != nil {
		folds = append(folds, matchFold(*l.Manual))
	}
	for _, f := range []*LineForm{l.Exclude, l.Post} {
		if f != nil {
			folds = append(folds, lineFold(*f))
		}
	}
	return folds
}

// lineFold is one decision on a line with its text and, where it takes
// one, its date; open when it holds what the person typed, so a refusal
// or an error is in view.
func lineFold(f LineForm) ds.Fold {
	spec := lineSpecs[f.Verb]
	fields := []templ.Component{ds.Note{Body: ds.M(spec.Hint)}}
	if spec.Date != "" {
		fields = append(fields, ds.Field{Kind: ds.DateField, ID: f.ID + "-date", Name: FieldDate, Label: ds.M(spec.Date), Help: ds.M(spec.DateHint),
			Value: f.Date, Error: keyMsg(f.DateError)})
	}
	fields = append(fields, reasonField(f))
	return ds.Fold{Summary: ds.M(spec.Button), Open: f.Open, Body: decisionForm(f, ds.Group(fields...))}
}

// decisionForm is a decision's form around its fields.
func decisionForm(f LineForm, fields templ.Component) ds.Form {
	return ds.Form{Action: f.Action, CSRF: f.CSRF,
		Hidden:  append(sentHidden(f.ETag, f.Key), ds.Hidden{Name: FieldLine, Value: strconv.Itoa(int(f.Line))}),
		Body:    fields,
		Actions: ds.Button{Label: ds.M(lineSpecs[f.Verb].Button), Submit: true}}
}

// reasonField is a decision's text: a comment, or the reason it needs.
func reasonField(f LineForm) ds.Field {
	spec := lineSpecs[f.Verb]
	return ds.Field{Kind: ds.TextAreaField, ID: f.ID + "-text", Name: FieldComment, Label: ds.M(spec.Text), Help: ds.M(spec.TextHint),
		Value: f.Text, Error: keyMsg(f.TextError), Required: spec.Required}
}

// matchFold is a line's manual match: one choice of what it clears, and
// the reason; the line's search finds a payment the rules did not. A
// line with nothing to choose offers the search alone.
func matchFold(f MatchForm) ds.Fold {
	var body []templ.Component
	if f.Search != "" {
		body = append(body, ds.Link{Label: ds.M(i18n.LineSearchPayments), Href: f.Search, Standalone: true})
	}
	if len(f.Choices) > 0 {
		body = append(body, matchForm(f))
	}
	return ds.Fold{Summary: ds.M(lineSpecs[LineMatch].Button), Open: f.Open, Body: ds.Group(body...)}
}

// matchForm is the form of a line's manual match.
func matchForm(f MatchForm) ds.Form {
	choices := ds.Choices{ID: f.ID + "-choice", Name: FieldChoice, Legend: ds.M(i18n.LineMatchLegend), Error: keyMsg(f.ChoiceError)}
	for _, c := range f.Choices {
		choices.Items = append(choices.Items, ds.Choice{Value: c.Value, Label: choiceText(c), Checked: c.Value == f.Choice})
	}
	return decisionForm(f.LineForm, ds.Group(ds.Note{Body: ds.M(lineSpecs[LineMatch].Hint)}, choices, reasonField(f.LineForm)))
}

// choiceText is one thing to match a line to.
func choiceText(c Choice) templ.Component {
	switch c.Kind {
	case ChoicePayments:
		return ds.Group(ds.M(i18n.ChoicePayments, c.Number), codes(c.Payments))
	case ChoiceRule:
		parts := []templ.Component{ds.M(i18n.TargetRule), ds.Value(" "), ds.Code(c.Rule)}
		if c.RuleText != "" {
			parts = append(parts, ds.Value(" "), ds.Data(c.RuleText))
		}
		return ds.Group(parts...)
	case ChoiceFound:
		return foundText(c)
	default:
		return ds.M(i18n.TargetIncoming)
	}
}

// codes are payments by their ids, each after a space.
func codes(ids []string) templ.Component {
	var parts []templ.Component
	for _, id := range ids {
		parts = append(parts, ds.Value(" "), ds.Code(id))
	}
	return ds.Group(parts...)
}

// foundText is a payment found by searching: by its payee, account and
// amount, or by its id when only that is known.
func foundText(c Choice) templ.Component {
	if c.Found == nil {
		return ds.Group(ds.M(i18n.ChoiceFound), codes(c.Payments))
	}
	parts := []templ.Component{ds.Code(c.Found.EndToEnd), ds.Value(" "), party(c.Found.Supplier), ds.Value(" "), money(c.Found.Amount)}
	if c.Found.Account != "" {
		parts = append(parts, ds.Value(" "), ds.M(i18n.FoundAccount, c.Found.Account))
	}
	if c.Found.Entry != "" {
		parts = append(parts, ds.Value(" "), ds.M(i18n.FoundEntry, c.Found.Entry))
	}
	return ds.Group(parts...)
}
