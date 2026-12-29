package web

import (
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// A material document's page and its reversal (getMaterialDocument,
// reverseMaterialDocument; batch 120). A document is posted once and never
// changed: what corrects it is its reversal, a document of its own, posted
// at the version the person read with the form's own idempotency key. The
// reversal is offered on a document of a type the form posts that is
// neither a reversal nor reversed; a goods receipt's, a delivery's and a
// count's documents are reversed where they were posted, and the API
// says so for any other it refuses.

// movementDone is the notice of what was just done, by the address's
// word.
var movementDone = map[string]i18n.Key{"posted": i18n.MovementDonePosted, "reversed": i18n.MovementDoneReversed}

// movementReason is the shape of a reason's code
// (MaterialDocumentItemInput.reason_code, MaterialDocumentReversal's),
// checked before the API is called so what was typed stays on the page.
var movementReason = regexp.MustCompile(`^[A-Z0-9_]{1,10}$`)

// movementReceipts are the movement types a goods receipt against a
// purchase order posts: their document's reference is the goods
// movement's number.
var movementReceipts = []string{"101", "102", "122", "123"}

// movementLinesPage is how many lines a page of a document shows: a
// transfer of the API's most items (100, two lines each) is shown in
// pages, each under the page's budget of 100 KB (ADR-0052 §10).
const movementLinesPage = 40

// movementDoc is a material document's page.
func (s *Server) movementDoc(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showMovement(w, r, p, m, id, http.StatusOK, nil, nil)
}

// showMovement renders the document's page with status: the document as
// it is now, the reversal's form fresh (its current ETag, a new key)
// holding what was typed in it, and the API's refusal of the reversal.
func (s *Server) showMovement(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, status int, typed *ui.MovementReverseForm,
	refused *ui.Refusal) {
	ctx := r.Context()
	res, err := s.API.GetMaterialDocument(ctx, gen.GetMaterialDocumentParams{ID: id})
	got, ok := res.(*gen.GetMaterialDocumentOKHeaders)
	if !ok {
		s.docRefused(w, r, p, m, "getMaterialDocument", res, err, ui.MovementsPath, i18n.MovementDocTitle, i18n.MovementDocRefusedTitle, i18n.MovementNav)
		return
	}
	d := got.Response
	mp := movementPage(d, m, movementPart(r, len(d.Lines)))
	mp.By = s.names(ctx, p, []uuid.UUID{d.CreatedBy})[d.CreatedBy]
	mp.Done, mp.Refusal = movementDone[r.URL.Query().Get("done")], refused
	if tag, ok := got.ETag.Get(); ok && reversible(d) && m.may(permMovementPost) {
		mp.Reverse = &ui.MovementReverseForm{Action: movementPath(id) + "/" + ui.MovementReverse, CSRF: p.CSRF, ETag: tag, Key: uuid.NewString(),
			Reasons: listedOrTyped(s.lookupList(ctx, m, ui.LookupMovementReason, uuid.Nil))}
		if typed != nil {
			mp.Reverse.Reason, mp.Reverse.ReasonError = typed.Reason, typed.ReasonError
		}
	}
	s.render(w, r, status, ui.Movement(s.page(i18n.MovementDocTitle, ui.MovementsPath, p, m), mp))
}

// reversible reports whether the document is one the form posts that is
// neither a reversal nor reversed.
func reversible(d gen.MaterialDocument) bool {
	return slices.Contains(ui.MovementPostable, d.MovementType) && !d.ReversalOfID.Set && !d.ReversedByID.Set
}

// movementPart is the page of a document's lines asked for: the first
// when none is named or the one named is not a page of them.
func movementPart(r *http.Request, lines int) int {
	part, err := strconv.Atoi(r.URL.Query().Get(ui.MovementLines))
	if err != nil || part < 1 || (part-1)*movementLinesPage >= lines {
		return 1
	}
	return part
}

// movementPage is a document as its page shows it: what the API says of
// it, the part of its lines asked for and the pages it leads to, each
// where the person may open it.
func movementPage(d gen.MaterialDocument, m me, part int) ui.MovementPage {
	mp := ui.MovementPage{Number: d.Number, Movement: movementLabel(d.MovementType, d.MovementTypeName), Reversal: d.ReversalOfID.Set,
		Company: d.CompanyCode, Year: d.FiscalYear, Posting: d.PostingDate, Text: d.HeaderText.Or(""), Reason: codeName(d.ReasonCode.Or(""),
			d.ReasonDescription.Or("")), Reference: d.Reference.Or(""), At: d.CreatedAt, EntryNumber: d.JournalEntryNumber.Or(""),
		OfNumber: d.ReversalOfNumber.Or(""), ByNumber: d.ReversedByNumber.Or(""), Audit: auditLink(m, d.ID)}
	if entry, ok := d.JournalEntryID.Get(); ok && m.may(permReadEntries) {
		mp.Entry = entryPath(entry)
	}
	if of, ok := d.ReversalOfID.Get(); ok {
		mp.ReversalOf = movementPath(of)
	}
	if by, ok := d.ReversedByID.Get(); ok {
		mp.ReversedBy = movementPath(by)
	}
	if mp.Reference != "" && slices.Contains(movementReceipts, d.MovementType) && m.may(permReadReceipts) {
		mp.Source = ui.GoodsReceiptsFor(url.Values{ui.FieldNumber: {mp.Reference}})
	}
	from := (part - 1) * movementLinesPage
	for _, l := range d.Lines[from:min(from+movementLinesPage, len(d.Lines))] {
		mp.Lines = append(mp.Lines, movementLineOf(l, m))
	}
	mp.LinePages = ui.MovementLinePages{From: from + 1, Total: len(d.Lines)}
	if part > 1 {
		mp.LinePages.Prev = movementLinePath(d.ID, part-1)
	}
	if from+movementLinesPage < len(d.Lines) {
		mp.LinePages.Next = movementLinePath(d.ID, part+1)
	}
	return mp
}

// movementLinePath is the page of a document showing the part of its
// lines named.
func movementLinePath(id uuid.UUID, part int) string {
	return movementPath(id) + "?" + url.Values{ui.MovementLines: {strconv.Itoa(part)}}.Encode()
}

// movementLineOf is a line as the document's page shows it.
func movementLineOf(l gen.MaterialDocumentLine, m me) ui.MovementLine {
	line := ui.MovementLine{No: l.LineNo, Item: l.ItemNo, Material: l.MaterialNumber, Description: l.MaterialDescription,
		Plant: codeName(l.PlantCode, l.PlantName), Location: codeName(l.StorageLocationCode, l.StorageLocationName),
		StockType: labelOf(stockTypes, l.StockType), InTransit: l.InTransit, Quantity: ui.MovementQuantity{Value: l.Quantity.Value, Unit: l.Quantity.Unit},
		Entered: ui.MovementQuantity{Value: l.EntryQuantity.Value, Unit: l.EntryQuantity.Unit}, Center: l.CostCenterCode.Or(""),
		Batch: l.BatchNumber.Or(""), Reason: codeName(l.ReasonCode.Or(""), l.ReasonDescription.Or(""))}
	if m.may(permReadMaterials) {
		line.MaterialRef = ui.MaterialPath(l.MaterialID.String())
	}
	if a, ok := l.Amount.Get(); ok {
		amount := moneyOf(a)
		line.Amount = &amount
	}
	if a, ok := l.PriceDifference.Get(); ok {
		difference := moneyOf(a)
		line.Difference = &difference
	}
	return line
}

// movementReverse reverses the document (reverseMaterialDocument): done,
// the person goes to the reversal's page, which says so; refused, the
// document's page says why with the reason kept.
func (s *Server) movementReverse(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	ifMatch, key, ok := s.formFields(w, r, movementPath(id), i18n.MovementDocTitle)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	typed := &ui.MovementReverseForm{Reason: strings.ToUpper(strings.TrimSpace(r.PostForm.Get(ui.FieldMovementReason)))}
	var body gen.OptMaterialDocumentReversal
	if typed.Reason != "" {
		if !movementReason.MatchString(typed.Reason) {
			typed.ReasonError = i18n.MovementReasonInvalid
			s.showMovement(w, r, p, m, id, http.StatusUnprocessableEntity, typed, nil)
			return
		}
		body = gen.NewOptMaterialDocumentReversal(gen.MaterialDocumentReversal{ReasonCode: gen.NewOptString(typed.Reason)})
	}
	res, err := s.API.ReverseMaterialDocument(r.Context(), body, gen.ReverseMaterialDocumentParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	if got, ok := res.(*gen.ReverseMaterialDocumentOKHeaders); ok {
		http.Redirect(w, r, movementPath(got.Response.ID)+"?done=reversed", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "reverseMaterialDocument", res, err); show {
		s.showMovement(w, r, p, m, id, int(prob.Status), typed, explainIn(i18n.MovementProblems, i18n.MovementReverseRefusedTitle, prob, m))
	}
}
