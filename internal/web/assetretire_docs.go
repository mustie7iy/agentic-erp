package web

import (
	"context"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// A retirement's and a transfer's page (ADR-0057 §8): what it took or
// moved in each ledger, in local and in group currency, its journal
// entries and their reversals, and, while it is posted, its reversal for
// a person who may post: a danger, with the reason the API requires and
// an optional posting date, sent with the document's ETag. The API
// reverses only an asset's latest posting and says so
// (assets.later_movements): the page offers the reversal and shows the
// refusal, never guesses.

// assetRetReversing is a reversal as typed: the reason and the posting
// date, the form's key and the ETag it was sent with, and what is wrong.
type assetRetReversing struct {
	key, etag string
	v         map[string]string
	errs      map[string]ui.FormSaid
}

// assetRetReversingOf reads the reversal's form: the reason required and
// at most 2,000 characters, the date one when typed.
func assetRetReversingOf(r *http.Request, key, etag string) (assetRetReversing, gen.OptDate) {
	t := assetRetReversing{key: key, etag: etag, v: map[string]string{ui.FieldAssetRetReason: r.PostForm.Get(ui.FieldAssetRetReason),
		ui.FieldAssetRetPostingDate: strings.TrimSpace(r.PostForm.Get(ui.FieldAssetRetPostingDate))}, errs: map[string]ui.FormSaid{}}
	if k := reasonError(t.v[ui.FieldAssetRetReason], true); k != "" {
		t.errs[ui.FieldAssetRetReason] = ui.FormSaid{Key: k}
	}
	date, bad := dateParam(t.v[ui.FieldAssetRetPostingDate])
	if bad != "" {
		t.errs[ui.FieldAssetRetPostingDate] = ui.FormSaid{Key: i18n.AssetRetDateInvalid}
	}
	return t, date
}

// assetRetReverseForm is the reversal's form for a posted document and a
// person who may post, holding what was typed; nil otherwise.
func assetRetReverseForm(p *person, m me, status, action, tag string, t assetRetReversing) *ui.AssetRetReverseForm {
	if status != "posted" || !m.may(permPostAssets) {
		return nil
	}
	if t.etag == "" {
		t.etag = tag
	}
	return &ui.AssetRetReverseForm{Action: action, CSRF: p.CSRF, ETag: t.etag, Key: keptOrNew(t.key), Values: t.v, Errors: t.errs}
}

// assetRetDocGot is what a document's read gives besides the page's
// fill: its status, its ETag and who posted it; ok is false when the
// answer was no document.
type assetRetDocGot struct {
	status, etag string
	by           uuid.UUID
	ok           bool
}

// assetRetDocKind is one of the two documents: what its pages go back
// to, its operations, its addresses, the words of its form's way back,
// how it is read into a page and how it is reversed.
type assetRetDocKind struct {
	back              assetRetBack
	readOp, reverseOp string
	path, reversePath func(string) string
	backText          i18n.Key
	read              func(ctx context.Context, m me, id uuid.UUID, d *ui.AssetRetDoc) (assetRetDocGot, any, error)
	undo              func(ctx context.Context, id uuid.UUID, ifMatch, key, reason string, date gen.OptDate) (bool, any, error)
}

// assetRetRetireKind is the retirement.
func (s *Server) assetRetRetireKind() assetRetDocKind {
	return assetRetDocKind{back: assetRetRetireBack, readOp: "getAssetRetirement", reverseOp: "reverseAssetRetirement", path: ui.RetirementPath,
		reversePath: ui.RetirementReversePath, backText: i18n.AssetRetBackRetirement, read: s.assetRetRetireRead, undo: s.assetRetRetireUndo}
}

// assetRetMoveKind is the transfer.
func (s *Server) assetRetMoveKind() assetRetDocKind {
	return assetRetDocKind{back: assetRetMoveBack, readOp: "getAssetTransfer", reverseOp: "reverseAssetTransfer", path: ui.TransferPath,
		reversePath: ui.TransferReversePath, backText: i18n.AssetRetBackTransfer, read: s.assetRetMoveRead, undo: s.assetRetMoveUndo}
}

// assetRetRetirement is a retirement's page, with what was just done.
func (s *Server) assetRetRetirement(w http.ResponseWriter, r *http.Request, p *person) {
	s.assetRetDoc(w, r, p, s.assetRetRetireKind())
}

// assetRetTransfer is a transfer's page, with what was just done.
func (s *Server) assetRetTransfer(w http.ResponseWriter, r *http.Request, p *person) {
	s.assetRetDoc(w, r, p, s.assetRetMoveKind())
}

// assetRetRetireReverse reverses the retirement (reverseAssetRetirement).
func (s *Server) assetRetRetireReverse(w http.ResponseWriter, r *http.Request, p *person) {
	s.assetRetReverse(w, r, p, s.assetRetRetireKind())
}

// assetRetMoveReverse reverses the transfer (reverseAssetTransfer).
func (s *Server) assetRetMoveReverse(w http.ResponseWriter, r *http.Request, p *person) {
	s.assetRetReverse(w, r, p, s.assetRetMoveKind())
}

// assetRetDoc is the document's page, with what was just done.
func (s *Server) assetRetDoc(w http.ResponseWriter, r *http.Request, p *person, k assetRetDocKind) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showAssetRetDoc(w, r, p, m, k, id, http.StatusOK, ui.AssetRetDoc{Done: assetRetDone[r.URL.Query().Get("done")]}, assetRetReversing{})
}

// showAssetRetDoc renders the document's page with status, its
// reversal's form holding what was typed (a fresh key and the read's
// ETag when t has none), and who posted it by name.
func (s *Server) showAssetRetDoc(w http.ResponseWriter, r *http.Request, p *person, m me, k assetRetDocKind, id uuid.UUID, status int,
	d ui.AssetRetDoc, t assetRetReversing) {
	got, res, err := k.read(r.Context(), m, id, &d)
	if !got.ok {
		s.assetRetReadRefused(w, r, p, m, k.readOp, res, err, k.back)
		return
	}
	d.Reverse = assetRetReverseForm(p, m, got.status, k.reversePath(d.ID), got.etag, t)
	d.By = s.names(r.Context(), p, []uuid.UUID{got.by})[got.by]
	s.render(w, r, status, ui.AssetRetDocument(s.page(k.back.title, k.back.list, p, m), d))
}

// assetRetReverse reverses the document at the page's ETag: done, its
// page says so; a reason or a date the screen refuses is said on its
// field, the key and ETag kept; the API's refusal is said above the page
// read again, what was typed kept, with a fresh key and the ETag read.
func (s *Server) assetRetReverse(w http.ResponseWriter, r *http.Request, p *person, k assetRetDocKind) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	ifMatch, key, ok := s.formFields(w, r, k.path(id.String()), k.backText)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	t, date := assetRetReversingOf(r, key, ifMatch)
	if len(t.errs) > 0 {
		s.showAssetRetDoc(w, r, p, m, k, id, http.StatusUnprocessableEntity, ui.AssetRetDoc{}, t)
		return
	}
	done, res, err := k.undo(r.Context(), id, ifMatch, key, t.v[ui.FieldAssetRetReason], date)
	if done {
		http.Redirect(w, r, k.path(id.String())+"?done=reversed", http.StatusSeeOther)
		return
	}
	prob, show := s.refusal(w, r, p, k.reverseOp, res, err)
	if !show {
		return
	}
	t.key, t.etag = "", ""
	s.showAssetRetDoc(w, r, p, m, k, id, int(prob.Status),
		ui.AssetRetDoc{Refusal: explainIn(i18n.AssetRetProblems, i18n.AssetRetReverseRefused, prob, m)}, t)
}

// assetRetRetireRead reads the retirement into the page.
func (s *Server) assetRetRetireRead(ctx context.Context, m me, id uuid.UUID, d *ui.AssetRetDoc) (assetRetDocGot, any, error) {
	res, err := s.API.GetAssetRetirement(ctx, gen.GetAssetRetirementParams{ID: id})
	got, ok := res.(*gen.GetAssetRetirementOKHeaders)
	if !ok {
		return assetRetDocGot{}, res, err
	}
	assetRetRetirementOf(m, got.Response, d)
	return assetRetDocGot{status: got.Response.Status, etag: got.ETag.Or(""), by: got.Response.CreatedBy, ok: true}, res, err
}

// assetRetRetireUndo sends the retirement's reversal; done when the API
// reversed it.
func (s *Server) assetRetRetireUndo(ctx context.Context, id uuid.UUID, ifMatch, key, reason string, date gen.OptDate) (bool, any, error) {
	res, err := s.API.ReverseAssetRetirement(ctx, &gen.AssetRetirementReverse{Reason: reason, PostingDate: date},
		gen.ReverseAssetRetirementParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	_, done := res.(*gen.ReverseAssetRetirementOKHeaders)
	return done, res, err
}

// assetRetMoveRead reads the transfer into the page.
func (s *Server) assetRetMoveRead(ctx context.Context, m me, id uuid.UUID, d *ui.AssetRetDoc) (assetRetDocGot, any, error) {
	res, err := s.API.GetAssetTransfer(ctx, gen.GetAssetTransferParams{ID: id})
	got, ok := res.(*gen.GetAssetTransferOKHeaders)
	if !ok {
		return assetRetDocGot{}, res, err
	}
	assetRetTransferOf(m, got.Response, d)
	return assetRetDocGot{status: got.Response.Status, etag: got.ETag.Or(""), by: got.Response.CreatedBy, ok: true}, res, err
}

// assetRetMoveUndo sends the transfer's reversal; done when the API
// reversed it.
func (s *Server) assetRetMoveUndo(ctx context.Context, id uuid.UUID, ifMatch, key, reason string, date gen.OptDate) (bool, any, error) {
	res, err := s.API.ReverseAssetTransfer(ctx, &gen.AssetTransferReverse{Reason: reason, PostingDate: date},
		gen.ReverseAssetTransferParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	_, done := res.(*gen.ReverseAssetTransferOKHeaders)
	return done, res, err
}

// assetRetRetirementOf fills the page from the retirement: its asset,
// kind, share and proceeds (in local and group currency), its dates, its
// ledgers, its entries and its reversal.
func assetRetRetirementOf(m me, q gen.AssetRetirement, d *ui.AssetRetDoc) {
	share := assetRetShareOf(q.Full, q.SharePercent, q.ShareCost)
	proceeds, group := moneyOf(q.Proceeds), moneyOf(q.ProceedsGc)
	d.ID, d.Company, d.Asset, d.Kind, d.Status = q.ID.String(), q.CompanyCode, assetRetAssetOf(q.AssetID, q.AssetNumber, q.AssetDescription),
		labelOf(assetRetRetireKinds, q.Kind), labelOf(assetRetStatuses, q.Status)
	d.Share, d.Proceeds, d.ProceedsGroup = &share, &proceeds, &group
	d.ValueDate, d.Posted, d.Year, d.Period, d.Text, d.At = q.ValueDate, q.PostingDate, q.FiscalYear, q.Period, q.Text.Or(""), q.CreatedAt
	for _, l := range q.Ledgers {
		gain, gainGroup := moneyOf(l.Gain), moneyOf(l.GainGc)
		d.Ledgers = append(d.Ledgers, ui.AssetRetLedger{Code: l.LedgerCode, Name: l.LedgerName, Share: l.Share, CatchUp: moneyOf(l.CatchUp),
			Cost: moneyOf(l.Cost), Accumulated: moneyOf(l.Accumulated), Residual: moneyOf(l.Residual), NetBook: moneyOf(l.NetBookValue), Gain: &gain,
			Group: ui.AssetRetGroup{CatchUp: moneyOf(l.CatchUpGc), Cost: moneyOf(l.CostGc), Accumulated: moneyOf(l.AccumulatedGc),
				NetBook: moneyOf(l.NetBookValueGc), Gain: &gainGroup}})
	}
	d.Entries = assetRetEntries(m, q.Entries)
	if rv, ok := q.Reversal.Get(); ok {
		d.ReversedOn, d.ReversalReason = &rv.PostingDate, rv.Reason
	}
}

// assetRetTransferOf fills the page from the transfer: its asset and
// kind, a center transfer's centers before and after, an asset
// transfer's receiver and share, its dates, its ledgers, its entries and
// its reversal.
func assetRetTransferOf(m me, q gen.AssetTransfer, d *ui.AssetRetDoc) {
	d.Transfer = true
	d.ID, d.Company, d.Asset, d.Kind, d.Status = q.ID.String(), q.CompanyCode, assetRetAssetOf(q.AssetID, q.AssetNumber, q.AssetDescription),
		labelOf(assetRetMoveKinds, q.Kind), labelOf(assetRetStatuses, q.Status)
	d.ValueDate, d.Posted, d.Year, d.Period, d.Text, d.At = q.ValueDate, q.PostingDate, q.FiscalYear, q.Period, q.Text.Or(""), q.CreatedAt
	if to, ok := q.ToAssetID.Get(); ok {
		receiver := assetRetAssetOf(to, q.ToAssetNumber.Or(""), q.ToAssetDescription.Or(""))
		share := assetRetShareOf(q.Full.Or(false), q.SharePercent, q.ShareCost)
		d.Receiver, d.ReceiverClass, d.Share = &receiver, q.ToClassCode.Or(""), &share
	}
	if from, ok := q.From.Get(); ok {
		d.From = assetRetCentersOf(m, from)
	}
	if to, ok := q.To.Get(); ok {
		d.To = assetRetCentersOf(m, to)
	}
	if changed, ok := q.ProfitCenterChange.Get(); ok {
		d.ProfitCenterChange = &changed
	}
	for _, l := range q.Ledgers {
		date := l.CatchUpPostingDate
		d.Ledgers = append(d.Ledgers, ui.AssetRetLedger{Code: l.LedgerCode, Name: l.LedgerName, Share: l.Share.Or(""), CatchUp: moneyOf(l.CatchUp),
			CatchUpDate: &date, Cost: moneyOf(l.Cost), Accumulated: moneyOf(l.Accumulated), Residual: moneyOf(l.Residual),
			NetBook: moneyOf(l.NetBookValue), Group: ui.AssetRetGroup{CatchUp: moneyOf(l.CatchUpGc), Cost: moneyOf(l.CostGc),
				Accumulated: moneyOf(l.AccumulatedGc), NetBook: moneyOf(l.NetBookValueGc)}})
	}
	d.Entries = assetRetEntries(m, q.Entries)
	if rv, ok := q.Reversal.Get(); ok {
		d.ReversedOn, d.ReversalReason = &rv.PostingDate, rv.Reason
	}
}

// assetRetCentersOf are a center transfer's centers on one side: the
// codes and names the API gives a person who may read centers, each
// linked to its page.
func assetRetCentersOf(m me, c gen.AssetTransferCenters) *ui.AssetRetCenters {
	out := &ui.AssetRetCenters{CostCenter: c.CostCenterCode.Or(""), CostCenterName: c.CostCenterName.Or(""),
		ProfitCenter: c.ProfitCenterCode.Or(""), ProfitCenterName: c.ProfitCenterName.Or("")}
	if id, ok := c.CostCenterID.Get(); ok {
		out.CostCenterPath = centerLink(m, id)
	}
	if id, ok := c.ProfitCenterID.Get(); ok && m.may(permReadCenters) {
		out.ProfitCenterPath = ui.ProfitCenterPath(id.String())
	}
	return out
}
