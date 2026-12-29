package web

import (
	"net/http"
	"net/url"
	"slices"
	"strconv"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// A count document's page (getPhysicalInventoryDocument; batch 120, lane
// invcounts; SAP MI03): its items with their book quantities, counts,
// earlier counts and, once posted, differences and material documents;
// and, by its status and the person's permissions, the forms that enter
// counts and send counted items for a recount while it is open, and the
// posting of its differences once it is counted. Each form is at the
// version the page read (If-Match) with its own idempotency key.

// invCountDone is the notice of what was just done, by the address's
// word.
var invCountDone = map[string]i18n.Key{"created": i18n.InvCountDoneCreated, "counted": i18n.InvCountDoneCounted,
	"recounted": i18n.InvCountDoneRecounted, "recount_created": i18n.InvCountDoneRecountCreated, "posted": i18n.InvCountDonePosted,
	"pending": i18n.InvCountDonePending}

// invCountSent is what a document's form sent, drawn again with the
// page after it was refused: the entry form's values (nil: a fresh
// form) and what is wrong with them, and the items chosen for a recount.
type invCountSent struct {
	form       url.Values
	quantity   map[int32]i18n.Key
	entryErr   i18n.Key
	chosen     []string
	recountErr i18n.Key
}

// typed is an item's field as the entry form sent it.
func (t invCountSent) typed(prefix string, item int32) string {
	return t.form.Get(ui.InvCountField(prefix, item))
}

// invCountDoc is a count document's page.
func (s *Server) invCountDoc(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showInvCount(w, r, p, m, id, http.StatusOK, invCountSent{}, nil)
}

// readInvCount reads the document and its ETag. ok is false when the
// answer is already written: not found, or the refusal on a page of its
// own with the way back to the list.
func (s *Server) readInvCount(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID) (gen.PhysicalInventoryDocument, string, bool) {
	res, err := s.API.GetPhysicalInventoryDocument(r.Context(), gen.GetPhysicalInventoryDocumentParams{ID: id})
	got, ok := res.(*gen.GetPhysicalInventoryDocumentOKHeaders)
	if ok {
		return got.Response, got.ETag.Or(etag.Format(got.Response.Version)), true
	}
	s.unread(w, r, p, m, unreadable{op: "getPhysicalInventoryDocument", res: res, err: err, title: i18n.InvCountDocTitle, nav: ui.CountsPath,
		heading: i18n.InvCountDocRefused, backText: i18n.InvCountBack})
	return gen.PhysicalInventoryDocument{}, "", false
}

// showInvCount reads the document and renders its page with status: its
// forms fresh (the document's current ETag, new idempotency keys) holding
// what was sent, and the API's refusal of what was asked.
func (s *Server) showInvCount(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, status int, t invCountSent, refused *ui.Refusal) {
	d, tag, ok := s.readInvCount(w, r, p, m, id)
	if !ok {
		return
	}
	cp := invCountPageOf(d, m)
	cp.Done, cp.Refusal = invCountDone[r.URL.Query().Get("done")], refused
	path := invCountPath(id)
	if m.may(permInvCountWrite) && (d.Status == "counting" || d.Status == "counted") {
		cp.Enter = t.entryForm(d, path+"/"+ui.InvCountEnter, p.CSRF, tag)
		cp.Recount = t.recountForm(d, path+"/"+ui.InvCountRecount, p.CSRF, tag)
	}
	if cp.Enter != nil { // a difference's reason is chosen from the movement reasons, typed where none is configured
		cp.Enter.Reasons = listedOrTyped(s.lookupList(r.Context(), m, ui.LookupMovementReason, uuid.Nil))
	}
	if m.may(permInvCountPost) && d.Status == "counted" {
		cp.Post = &ui.InvCountAction{Action: path + "/" + ui.InvCountPost, CSRF: p.CSRF, ETag: tag, Key: uuid.NewString()}
	}
	s.render(w, r, status, ui.InvCount(s.page(i18n.InvCountDocTitle, ui.CountsPath, p, m), cp))
}

// invCountPageOf is the document as its page shows it: a material links
// to its page for a person who may read materials, the approval to its
// page for one who may read approvals.
func invCountPageOf(d gen.PhysicalInventoryDocument, m me) ui.InvCountPage {
	cp := ui.InvCountPage{Number: d.Number, Company: d.CompanyCode, Date: d.DocumentDate, Plant: codeName(d.PlantCode, d.PlantName),
		Location: codeName(d.StorageLocationCode, d.StorageLocationName), Status: labelOf(invCountStatuses, d.Status), State: d.Status,
		RecountOf: d.RecountOfNumber.Or(""), Pending: d.Status == "pending_approval", ApprovalValue: optionalMoneyOf(d.DifferenceValue)}
	if of, ok := d.RecountOfID.Get(); ok {
		cp.RecountOfPath = invCountPath(of)
	}
	if req, ok := d.WorkflowRequestID.Get(); ok && m.may(permReadApprovals) {
		cp.Approval = ui.ApprovalsPath + "/" + req.String()
	}
	for _, it := range d.Items {
		cp.Items = append(cp.Items, invCountItemOf(it, m))
		for _, e := range it.EarlierCounts {
			cp.Earlier = append(cp.Earlier, ui.InvCountEarlier{Item: it.ItemNo, CountNo: e.CountNo, Material: it.MaterialNumber,
				Quantity: ui.InvCountQty{Value: e.CountedQuantity.Value, Unit: e.CountedQuantity.Unit}, Reason: e.ReasonCode.Or(""),
				CountedBy: e.CountedByName.Or(""), RecountedBy: e.RecountedByName, CountedAt: e.CountedAt, RecountedAt: e.RecountedAt})
		}
	}
	return cp
}

// invCountItemOf is an item as the page shows it.
func invCountItemOf(it gen.PhysicalInventoryItem, m me) ui.InvCountItem {
	row := ui.InvCountItem{No: it.ItemNo, Material: it.MaterialNumber, Description: it.MaterialDescription, Batch: it.BatchNumber.Or(""),
		Book: ui.InvCountQty{Value: it.BookQuantity.Value, Unit: it.BookQuantity.Unit}, Counted: invCountQty(it.CountedQuantity), CountNo: it.CountNo,
		CountedBy: it.CountedByName.Or(""), Reason: it.ReasonCode.Or(""), Difference: invCountQty(it.Difference),
		Value: optionalMoneyOf(it.DifferenceValue), Document: it.MaterialDocumentNumber.Or(""), Recount: it.RecountDocumentNumber.Or("")}
	if st := it.StockType.Or("unrestricted"); st != "unrestricted" {
		l := labelOf(stockTypes, st)
		row.StockType = &l
	}
	if m.may(permReadMaterials) {
		row.MaterialPath = ui.MaterialPath(it.MaterialID.String())
	}
	if doc, ok := it.MaterialDocumentID.Get(); ok {
		row.DocumentPath = ui.MovementPath(doc.String())
	}
	if doc, ok := it.RecountDocumentID.Get(); ok {
		row.RecountPath = invCountPath(doc)
	}
	if st, ok := it.RecountDocumentStatus.Get(); ok {
		l := labelOf(invCountStatuses, st)
		row.RecountStatus = &l
	}
	return row
}

// invCountQty is a quantity the API may leave out.
func invCountQty(q gen.OptQuantity) *ui.InvCountQty {
	v, ok := q.Get()
	if !ok {
		return nil
	}
	return &ui.InvCountQty{Value: v.Value, Unit: v.Unit}
}

// invCountOpen reports whether an item takes a count now: not counted yet (its
// first count or its recount), nor handed to a recount document.
func invCountOpen(it gen.PhysicalInventoryItem) bool {
	return !it.CountedQuantity.Set && !it.RecountDocumentID.Set
}

// entryForm is the entry of counts for the items open to be counted,
// with what was typed; nil when none is.
func (t invCountSent) entryForm(d gen.PhysicalInventoryDocument, action, csrf, tag string) *ui.InvCountEntry {
	f := &ui.InvCountEntry{Action: action, CSRF: csrf, ETag: tag, Key: uuid.NewString(), Error: t.entryErr}
	for _, it := range d.Items {
		if !invCountOpen(it) {
			continue
		}
		f.Lines = append(f.Lines, ui.InvCountLine{No: it.ItemNo, Material: it.MaterialNumber, Description: it.MaterialDescription,
			Unit: it.BookQuantity.Unit, Quantity: t.typed(ui.FieldInvCountQuantity, it.ItemNo), Reason: t.typed(ui.FieldInvCountItemWhy, it.ItemNo),
			QuantityError: t.quantity[it.ItemNo]})
	}
	if len(f.Lines) == 0 {
		return nil
	}
	return f
}

// recountForm offers the counted items for a recount, those sent ticked
// again; nil when none is counted.
func (t invCountSent) recountForm(d gen.PhysicalInventoryDocument, action, csrf, tag string) *ui.InvCountRecountForm {
	f := &ui.InvCountRecountForm{Action: action, CSRF: csrf, ETag: tag, Key: uuid.NewString(), Error: t.recountErr}
	for _, it := range d.Items {
		q, counted := it.CountedQuantity.Get()
		if !counted || it.RecountDocumentID.Set {
			continue
		}
		f.Items = append(f.Items, ui.InvCountChoice{No: it.ItemNo, Material: it.MaterialNumber, Description: it.MaterialDescription,
			Counted: ui.InvCountQty{Value: q.Value, Unit: q.Unit}, Chosen: slices.Contains(t.chosen, strconv.FormatInt(int64(it.ItemNo), 10))})
	}
	if len(f.Items) == 0 {
		return nil
	}
	return f
}
