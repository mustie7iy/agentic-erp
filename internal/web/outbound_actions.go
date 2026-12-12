package web

import (
	"context"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// A delivery's actions (ADR-0083 §5, S2a–S2s): picking, the goods issue,
// its reversal and a partial one's, a short closure, a cancellation, the
// release of a trade compliance block and the customer's receipt. Each is
// a real form with the delivery's ETag as If-Match and its own
// idempotency key, so a double click or a resubmit replays the first
// answer; done, the page says so; refused, it is read again and rendered
// with the refusal and what was typed. The actions offered follow the
// delivery's status and the person's permissions (advisory, ADR-0052 §7:
// the API decides each call). A goods issue names no batch or serial
// number: a batch-managed or serial-managed material's is refused by the
// API (shipping.tracking_required), which the page explains.

// The most characters a shortfall's note (OutboundDeliveryShortClosureInput)
// and who signed for a delivery (OutboundDeliveryProofOfDeliveryInput)
// have, checked before the API is called so they stay on the page.
const (
	maxOutboundNote   = 2000
	maxOutboundSigned = 80
)

// outboundShortfallCode is a shortfall reason's code as the API takes it:
// 1 to 10 capitals, digits or underscores
// (OutboundDeliveryShortClosureInput.reason_code).
var outboundShortfallCode = regexp.MustCompile(`^[A-Z0-9_]{1,10}$`)

// outboundDoneOf is the notice's parameter of each action done.
var outboundDoneOf = map[string]string{ui.OutboundPick: "picked", ui.OutboundIssue: "issued", ui.OutboundReverse: "reversed",
	ui.OutboundReversePartial: "partial-reversed", ui.OutboundCloseShort: "closed", ui.OutboundCancel: "cancelled", ui.OutboundRelease: "released",
	ui.OutboundProof: "proof"}

// outboundTyped is what the person sent in one of the page's forms (verb),
// and what is wrong with it; the page is rendered again with it.
type outboundTyped struct {
	verb, code, text string
	codeErr, textErr i18n.Key
	lines            *outboundLines
}

// outboundLines is what a form with lines sent: the quantity typed of
// each item, whether it was received damaged, what is wrong with each
// and with the lines as a whole, and a receipt's day and who signed.
type outboundLines struct {
	quantities         map[int32]string
	damaged            map[int32]bool
	errs               map[int32]i18n.Key
	linesErr           i18n.Key
	date, signed       string
	dateErr, signedErr i18n.Key
}

// outboundForm is the form of one action on the delivery, holding what
// was typed in it.
func outboundForm(d gen.OutboundDelivery, p *person, tag, verb string, t outboundTyped) *ui.OutboundAction {
	a := &ui.OutboundAction{Action: outboundPath(d.ID) + "/" + verb, CSRF: p.CSRF, ETag: tag, Key: uuid.NewString()}
	if t.verb == verb {
		a.Code, a.Text, a.CodeError, a.TextError = t.code, t.text, t.codeErr, t.textErr
	}
	return a
}

// outboundActions are the person's actions on the delivery in its status:
// one not yet issued is picked, issued (whole, or in part on a page of its
// own), released from its trade compliance block, closed short once
// something of it is issued in part, or cancelled while nothing is; one
// issued is reversed until the customer's receipt is confirmed, and its
// receipt confirmed; one closed short has its receipt confirmed. Why
// there are none is said to a person who may change none of it.
func outboundActions(d gen.OutboundDelivery, p *person, m me, tag string, t outboundTyped) ui.OutboundActions {
	var a ui.OutboundActions
	may := func(verb string) bool { return m.may(outboundOps[verb].HiddenBy) }
	form := func(verb string) *ui.OutboundAction { return outboundForm(d, p, tag, verb, t) }
	switch d.Status {
	case "created":
		outboundOpenActions(d, p, m, tag, t, &a)
	case "goods_issued":
		if may(ui.OutboundReverse) && !d.ProofOfDelivery.Set {
			a.Reverse = form(ui.OutboundReverse)
		}
		fallthrough
	case "closed_short":
		if may(ui.OutboundProof) {
			a.Proof = outboundLinesForm(d, p, tag, ui.OutboundProof, t)
			a.Proof.Primary = !d.ProofOfDelivery.Set
		}
	default:
		return a
	}
	if a == (ui.OutboundActions{}) && !outboundPartialReversible(d, m) {
		a.Why = i18n.OutboundNotYours
	}
	return a
}

// outboundOpenActions are the actions on a delivery not yet issued.
// Picking is the page's primary action until every item is picked, then
// the goods issue.
func outboundOpenActions(d gen.OutboundDelivery, p *person, m me, tag string, t outboundTyped, a *ui.OutboundActions) {
	form := func(verb string) *ui.OutboundAction { return outboundForm(d, p, tag, verb, t) }
	picked, active := d.PickingStatus != "not_picked", outboundActivePartials(d) > 0
	if tc, ok := d.TradeCompliance.Get(); ok && tc.Status != "released" && m.may(permReleaseOutbound) {
		a.Release = form(ui.OutboundRelease)
	}
	if m.may(permWriteShipping) {
		a.Pick = outboundLinesForm(d, p, tag, ui.OutboundPick, t)
		a.Pick.Primary = d.PickingStatus != "picked"
	}
	if !m.may(permPostOutbound) {
		return
	}
	if picked {
		a.Issue, a.Partial = form(ui.OutboundIssue), ui.OutboundPartialPath(d.ID.String())
		a.Issue.Primary = a.Pick == nil || !a.Pick.Primary
	}
	if active {
		a.CloseShort = form(ui.OutboundCloseShort)
	} else {
		a.Cancel = form(ui.OutboundCancel)
	}
}

// outboundActivePartials counts the delivery's partial goods issues not
// reversed.
func outboundActivePartials(d gen.OutboundDelivery) int {
	n := 0
	for _, pi := range d.PartialGoodsIssues {
		if !pi.ReversalDate.Set {
			n++
		}
	}
	return n
}

// outboundPartialReversible reports whether the person may reverse one of
// the delivery's partial goods issues, a form the page offers beside them.
func outboundPartialReversible(d gen.OutboundDelivery, m me) bool {
	return outboundActivePartials(d) > 0 && !d.ProofOfDelivery.Set && m.may(permPostOutbound)
}

// outboundLinesForm is a form with a line per item of the delivery: the
// picked quantities (each the one recorded, until the person types
// another) or the customer's receipt (each empty: received as issued).
func outboundLinesForm(d gen.OutboundDelivery, p *person, tag, verb string, t outboundTyped) *ui.OutboundLinesForm {
	typed := t.lines
	if t.verb != verb || typed == nil {
		typed = &outboundLines{}
	}
	f := &ui.OutboundLinesForm{Action: outboundPath(d.ID) + "/" + verb, CSRF: p.CSRF, ETag: tag, Key: uuid.NewString(), LinesError: typed.linesErr,
		Date: typed.date, SignedBy: typed.signed, DateError: typed.dateErr, SignedError: typed.signedErr}
	for _, it := range d.Items {
		l := ui.OutboundLine{No: it.ItemNo, Description: it.Description, Unit: it.Quantity.Unit, Damaged: typed.damaged[it.ItemNo], Error: typed.errs[it.ItemNo]}
		switch v, ok := typed.quantities[it.ItemNo]; {
		case ok:
			l.Value = v
		case verb == ui.OutboundPick:
			l.Value = it.PickedQuantity.Value
		}
		f.Lines = append(f.Lines, l)
	}
	return f
}

// outboundAct takes the action verb on the delivery: done, its page says
// so; refused, it is rendered again with the refusal and what was typed.
func (s *Server) outboundAct(verb string) func(http.ResponseWriter, *http.Request, *person) {
	return func(w http.ResponseWriter, r *http.Request, p *person) {
		id, err := uuid.Parse(r.PathValue("id"))
		if err != nil {
			s.notFound(w, r)
			return
		}
		ifMatch, key, ok := s.formFields(w, r, outboundPath(id), i18n.OutboundDocBack)
		if !ok {
			return
		}
		m, ok := s.whoami(w, r, p)
		if !ok {
			return
		}
		t, body := outboundTypedOf(r, verb)
		if verb == ui.OutboundReversePartial && body.issue < 1 {
			// Not the page's form: it always sends the issue's number.
			s.render(w, r, http.StatusBadRequest, ui.Problem(s.chrome(r, i18n.RefusedTitle), i18n.RefusedTitle, i18n.ProblemInvoiceBody, outboundPath(id),
				i18n.OutboundDocBack))
			return
		}
		if t.codeErr != "" || t.textErr != "" || (t.lines != nil && t.lines.wrong()) {
			s.showOutbound(w, r, p, m, id, http.StatusUnprocessableEntity, t, nil)
			return
		}
		res, err := s.sendOutbound(r.Context(), verb, id, ifMatch, key, t, body)
		if _, ok := res.(*gen.CancelOutboundDeliveryOKHeaders); ok {
			http.Redirect(w, r, outboundPath(id)+"?done="+outboundDoneOf[verb], http.StatusSeeOther)
			return
		}
		prob, show := s.refusal(w, r, p, outboundOps[verb].ID, res, err)
		if !show {
			return
		}
		if t.lines != nil {
			t.lines.mark(prob, body.sent)
		}
		s.showOutbound(w, r, p, m, id, int(prob.Status), t, explainIn(i18n.OutboundProblems, i18n.OutboundActionRefused, prob, m))
	}
}

// outboundBody is what a form with lines sends the API: the picked
// quantities or the customer's receipt, and the item numbers of its
// items in their order.
type outboundBody struct {
	pick  *gen.OutboundDeliveryPick
	proof *gen.OutboundDeliveryProofOfDeliveryInput
	issue int32
	sent  []int32
}

// outboundTypedOf is what the verb's form sent, checked before the API is
// called: a cancellation's reason (required), a short closure's reason
// code and note, a partial goods issue's number, the lines of picking or
// of the customer's receipt.
func outboundTypedOf(r *http.Request, verb string) (outboundTyped, outboundBody) {
	t := outboundTyped{verb: verb, code: strings.TrimSpace(r.PostForm.Get(ui.FieldOutboundReasonCode)), text: r.PostForm.Get(ui.FieldComment)}
	var body outboundBody
	switch verb {
	case ui.OutboundCancel:
		t.textErr = reasonError(t.text, true)
	case ui.OutboundCloseShort:
		if t.code != "" && !outboundShortfallCode.MatchString(t.code) {
			t.codeErr = i18n.OutboundShortfallCodeInvalid
		}
		if utf8.RuneCountInString(t.text) > maxOutboundNote {
			t.textErr = i18n.DecideTooLong
		}
	case ui.OutboundReversePartial:
		if no, err := strconv.ParseInt(r.PostForm.Get(ui.FieldOutboundIssueNo), 10, 32); err == nil {
			body.issue = int32(no)
		}
	case ui.OutboundPick:
		t.lines, body = outboundPickOf(r)
	case ui.OutboundProof:
		t.lines, body = outboundProofOf(r)
	}
	return t, body
}

// sendOutbound calls the verb's operation with what it takes.
func (s *Server) sendOutbound(ctx context.Context, verb string, id uuid.UUID, ifMatch, key string, t outboundTyped, b outboundBody) (any, error) {
	switch verb {
	case ui.OutboundPick:
		return s.API.PickOutboundDelivery(ctx, b.pick, gen.PickOutboundDeliveryParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	case ui.OutboundIssue:
		return s.API.PostOutboundDeliveryGoodsIssue(ctx, gen.OptOutboundDeliveryGoodsIssue{},
			gen.PostOutboundDeliveryGoodsIssueParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	case ui.OutboundReverse:
		return s.API.ReverseOutboundDeliveryGoodsIssue(ctx, gen.ReverseOutboundDeliveryGoodsIssueParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	case ui.OutboundReversePartial:
		return s.API.ReverseOutboundDeliveryPartialGoodsIssue(ctx, &gen.OutboundDeliveryPartialGoodsIssueReversal{GoodsIssueNo: b.issue},
			gen.ReverseOutboundDeliveryPartialGoodsIssueParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	case ui.OutboundCloseShort:
		in := gen.OutboundDeliveryShortClosureInput{}
		if t.code != "" {
			in.ReasonCode = gen.NewOptString(t.code)
		}
		if strings.TrimSpace(t.text) != "" {
			in.Note = gen.NewOptString(t.text)
		}
		return s.API.CloseOutboundDeliveryShort(ctx, gen.NewOptOutboundDeliveryShortClosureInput(in),
			gen.CloseOutboundDeliveryShortParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	case ui.OutboundCancel:
		return s.API.CancelOutboundDelivery(ctx, &gen.ReasonInput{Reason: t.text}, gen.CancelOutboundDeliveryParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	case ui.OutboundRelease:
		return s.API.ReleaseOutboundDeliveryTradeComplianceBlock(ctx,
			gen.ReleaseOutboundDeliveryTradeComplianceBlockParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	default: // ui.OutboundProof: the routes are the verbs of outboundOps
		return s.API.ConfirmOutboundDeliveryProofOfDelivery(ctx, b.proof,
			gen.ConfirmOutboundDeliveryProofOfDeliveryParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	}
}

// outboundQuantities reads a form's lines into l: each item's number,
// unit and the quantity typed, in the lines' order, the quantity checked
// as a delivery's (a decimal of at most six places, zero included:
// picking nothing of an item, receiving none of it); each is called for
// every line with a quantity to send.
func outboundQuantities(r *http.Request, l *outboundLines, each func(no int32, q gen.Quantity)) {
	items, units, quantities := r.PostForm[ui.FieldDeliveryItem], r.PostForm[ui.FieldDeliveryUnit], r.PostForm[ui.FieldDeliveryQuantity]
	for i, v := range items {
		no, err := strconv.ParseInt(v, 10, 32)
		if err != nil || i >= len(units) || i >= len(quantities) {
			// Not the page's form: its lines are rendered from the delivery.
			l.linesErr = i18n.OutboundLinesInvalid
			return
		}
		q := strings.TrimSpace(quantities[i])
		l.quantities[int32(no)] = q
		switch {
		case q == "":
		case !deliveryQuantity.MatchString(q):
			l.errs[int32(no)] = i18n.OutboundQuantityInvalid
		default:
			each(int32(no), gen.Quantity{Value: q, Unit: units[i]})
		}
	}
}

// newOutboundLines is an empty record of what a form's lines sent.
func newOutboundLines() *outboundLines {
	return &outboundLines{quantities: map[int32]string{}, damaged: map[int32]bool{}, errs: map[int32]i18n.Key{}}
}

// outboundPickOf is the picking the form sent: every item with a quantity
// typed, zero included.
func outboundPickOf(r *http.Request) (*outboundLines, outboundBody) {
	l, pick := newOutboundLines(), &gen.OutboundDeliveryPick{}
	var sent []int32
	outboundQuantities(r, l, func(no int32, q gen.Quantity) {
		pick.Items = append(pick.Items, gen.OutboundDeliveryPickItem{ItemNo: no, Quantity: q})
		sent = append(sent, no)
	})
	if len(pick.Items) == 0 && l.linesErr == "" && len(l.errs) == 0 {
		l.linesErr = i18n.OutboundPickNone
	}
	return l, outboundBody{pick: pick, sent: sent}
}

// outboundProofOf is the customer's receipt the form sent: its day, who
// signed for it, and each item with a quantity typed (received other than
// as issued), damaged where its box is ticked and else short.
func outboundProofOf(r *http.Request) (*outboundLines, outboundBody) {
	l, proof := newOutboundLines(), &gen.OutboundDeliveryProofOfDeliveryInput{}
	l.date, l.signed = strings.TrimSpace(r.PostForm.Get(ui.FieldDate)), strings.TrimSpace(r.PostForm.Get(ui.FieldOutboundSignedBy))
	proof.ReceivedDate, l.dateErr = requiredDate(l.date)
	switch {
	case utf8.RuneCountInString(l.signed) > maxOutboundSigned:
		l.signedErr = i18n.OutboundSignedTooLong
	case l.signed != "":
		proof.SignedBy = gen.NewOptString(l.signed)
	}
	for _, v := range r.PostForm[ui.FieldOutboundDamaged] {
		if no, err := strconv.ParseInt(v, 10, 32); err == nil {
			l.damaged[int32(no)] = true
		}
	}
	var sent []int32
	outboundQuantities(r, l, func(no int32, q gen.Quantity) {
		reason := "short"
		if l.damaged[no] {
			reason = "damaged"
		}
		proof.Items = append(proof.Items, gen.OutboundDeliveryProofOfDeliveryItemInput{ItemNo: no, ReceivedQuantity: q, DifferenceReason: gen.NewOptString(reason)})
		sent = append(sent, no)
	})
	// A line left empty is received as issued, so a damaged box ticked on it
	// would be dropped and the receipt recorded as whole: the person is asked
	// for the quantity instead (batch 120 review).
	for no := range l.damaged {
		if _, refused := l.errs[no]; !refused && l.quantities[no] == "" {
			l.errs[no] = i18n.OutboundDamagedNoQuantity
		}
	}
	return l, outboundBody{proof: proof, sent: sent}
}

// wrong reports whether something the lines sent is refused before the
// API is called.
func (l *outboundLines) wrong() bool {
	return l.linesErr != "" || len(l.errs) > 0 || l.dateErr != "" || l.signedErr != ""
}

// mark marks the lines the API's refusal names, of the items sent in
// their order, with the problem's own words where the catalog has them.
func (l *outboundLines) mark(prob gen.Problem, sent []int32) {
	for i, fields := range refusedFields(prob, "items", len(sent)) {
		l.errs[sent[i]] = i18n.OutboundLineRefused
		if k, ok := i18n.OutboundProblems[fields[0].reason]; ok {
			l.errs[sent[i]] = k
		}
	}
}
