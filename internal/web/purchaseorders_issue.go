package web

import (
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The goods issue of an intercompany stock transport order (lane scrpur;
// ADR-0082 As built S2i, ADR-0052 §2, ADR-0085): a page of its own under
// the order, linked from a released order that names a supplying plant
// (the order's page is at its six reads, and the form reads the
// supplying plant's storage locations besides). It shows the material
// document once posted and, until then, for a person who may post stock
// transports, the form (postIntercompanyGoodsIssue, human-only): for
// each item the storage location of the supplying plant it leaves, by
// its code, and the batch and serial numbers a material managed in them
// needs. The whole order is issued, once, at the version read; every
// quantity and every rule is the API's.

// poIssueRoutes routes the page; scrpur.go lists it.
func (s *Server) poIssueRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.PurchaseOrdersPath+"/{id}/"+ui.POIssueVerb, s.signedIn(s.poIssue))
	route("POST "+ui.PurchaseOrdersPath+"/{id}/"+ui.POIssueVerb, s.signedIn(s.csrf(s.poIssuePost)))
}

// opPOIssue are the page's reads.
var opPOIssue = []Operation{opMe, opReadOrder, opMovementOrgs}

// poIssueScreens are the operations each route calls.
var poIssueScreens = map[string][]Operation{
	"GET /purchasing/orders/{id}/intercompany-goods-issue": opPOIssue,
	"POST /purchasing/orders/{id}/intercompany-goods-issue": append([]Operation{{ID: "postIntercompanyGoodsIssue", HiddenBy: permPostStockOrders,
		HumanOnly: true}, opPickList}, opPOIssue...),
}

// poIssueTyped is the form as typed, by the order's item numbers, and
// what is wrong with each storage location.
type poIssueTyped struct {
	lines map[int32]ui.POIssueLine
}

// poIssue is the page.
func (s *Server) poIssue(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	po, tag, ok := s.readPurchaseOrder(w, r, p, m, id)
	if !ok {
		return
	}
	s.showPOIssue(w, r, p, m, po, tag, http.StatusOK, poIssueTyped{}, s.poIssueOrgs(r, m, po), nil)
}

// poIssuable reports whether the order's goods issue can be posted: an
// intercompany order, released, not issued yet.
func poIssuable(po gen.PurchaseOrder) bool {
	return po.SupplyingPlantID.Set && po.Status == "released" && !po.IssueDocumentID.Set
}

// poIssueOrgs reads the org units the form looks its storage locations
// up in; nothing is read for an order that cannot be issued or a person
// who may not post it.
func (s *Server) poIssueOrgs(r *http.Request, m me, po gen.PurchaseOrder) movementOrgs {
	if !poIssuable(po) || !m.may(permPostStockOrders) {
		return movementOrgs{}
	}
	return s.movementOrgUnits(r.Context(), m)
}

// showPOIssue renders the page with status: the order's supplying plant,
// the material document once the issue is posted, and otherwise the form
// at the order's version, holding what was typed, what is wrong with it
// and the API's refusal.
func (s *Server) showPOIssue(w http.ResponseWriter, r *http.Request, p *person, m me, po gen.PurchaseOrder, tag string, status int, t poIssueTyped,
	orgs movementOrgs, refused *ui.Refusal) {
	ip := ui.POIssuePage{Order: purchaseOrderPath(po.ID), Number: po.DocumentNumber, Status: labelOf(poStatuses, po.Status),
		Intercompany: po.SupplyingPlantID.Set, Plant: joined(po.SupplyingPlantCode.Or(""), po.SupplyingPlantName.Or("")),
		Document: po.IssueDocumentNumber.Or(""), Date: optionalDay(po.IssueDate), Done: r.URL.Query().Get("done") == "issued", Refusal: refused}
	if m.may(permReadStock) {
		ip.DocumentPath = optionalPath(po.IssueDocumentID)
	}
	for i, it := range po.Items {
		no := it.ItemNo.Or(int32(i + 1))
		line := t.lines[no]
		line.No, line.Description, line.Quantity, line.Unit = no, it.Description, it.Quantity.Value, it.Quantity.Unit
		ip.Lines = append(ip.Lines, line)
	}
	if poIssuable(po) && m.may(permPostStockOrders) {
		// The pick lists (ADR-0087): the supplying plant's storage
		// locations from the units read, the batch numbers asked for as
		// the person types.
		ip.Form = &ui.POIssueForm{Action: ui.PurchaseOrderIssuePath(po.ID.String()), CSRF: p.CSRF, ETag: tag, Key: uuid.NewString(),
			Locations: locationsUnder(orgs, po.SupplyingPlantID.Value), Batches: s.lookupOf(m, ui.LookupBatch), Serials: s.serialPicks(r, m, uuid.Nil)}
	}
	s.render(w, r, status, ui.POIssue(s.page(i18n.POIssueTitle, ui.PurchaseOrdersPath, p, m), ip))
}

// poIssueSent is the form as posted, by the order's items: each item's
// storage location by its code, its batch and its serial numbers, a
// field a number (serialsSent), nothing checked yet.
func poIssueSent(r *http.Request, po gen.PurchaseOrder) poIssueTyped {
	t := poIssueTyped{lines: map[int32]ui.POIssueLine{}}
	locations, batches := r.PostForm[ui.FieldIssueLocation], r.PostForm[ui.FieldStockOrderBatch]
	for i, it := range po.Items {
		no := it.ItemNo.Or(int32(i + 1))
		t.lines[no] = ui.POIssueLine{Location: strings.ToUpper(strings.TrimSpace(nth(locations, i))), Batch: strings.TrimSpace(nth(batches, i)),
			Serials: serialsSent(r.PostForm, no)}
	}
	return t
}

// poIssueRead checks the form as posted and answers the items as they
// are sent: each item's storage location looked up under the supplying
// plant (needed; unknown said on its field); its batch, picked from the
// batch numbers' list, and each serial number, picked from the serial
// numbers', held to the picker's rule (batch, serial: pickedOnce). valid
// is whether every storage location, batch and serial number is known.
func poIssueRead(t poIssueTyped, po gen.PurchaseOrder, orgs movementOrgs, batch, serial func(string) i18n.Key) (items []gen.IntercompanyGoodsIssueItemsItem, valid bool) {
	valid = true
	for i, it := range po.Items {
		no := it.ItemNo.Or(int32(i + 1))
		line := t.lines[no]
		item := gen.IntercompanyGoodsIssueItemsItem{PoItemNo: no, BatchNumber: optional(line.Batch), SerialNumbers: serialNumbers(line.Serials)}
		if line.Location == "" {
			line.LocationError = i18n.MovementLocationNeeded
		} else {
			item.StorageLocationID, line.LocationError = orgs.location(po.SupplyingPlantID.Value, line.Location)
		}
		line.BatchError = batch(line.Batch)
		valid = serialsListed(line.Serials, serial) && valid && line.LocationError == "" && line.BatchError == ""
		t.lines[no] = line
		items = append(items, item)
	}
	return items, valid
}

// poIssuePost posts the order's goods issue at the version the page was
// read at: done, the page says so and shows the material document; a
// storage location missing or unknown is said beside its field, sending
// nothing; refused, the page says why and keeps what was typed. Sent by
// the button for more serial numbers, the form is drawn again as sent
// and nothing is posted.
func (s *Server) poIssuePost(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	base := ui.PurchaseOrderIssuePath(id.String())
	ifMatch, key, ok := s.formFields(w, r, base, i18n.POBackOrder)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	po, tag, ok := s.readPurchaseOrder(w, r, p, m, id)
	if !ok {
		return
	}
	orgs := s.poIssueOrgs(r, m, po)
	if !poIssuable(po) || !m.may(permPostStockOrders) {
		s.showPOIssue(w, r, p, m, po, tag, http.StatusConflict, poIssueTyped{}, orgs, nil)
		return
	}
	t := poIssueSent(r, po)
	if askedMore(r) {
		s.showPOIssue(w, r, p, m, po, tag, http.StatusOK, t, orgs, nil)
		return
	}
	left := maxCodeLookups
	items, valid := poIssueRead(t, po, orgs, s.pickedOnce(r.Context(), m, ui.LookupBatch, uuid.Nil, &left),
		s.pickedOnce(r.Context(), m, ui.LookupSerialNumber, uuid.Nil, &left))
	if !valid {
		s.showPOIssue(w, r, p, m, po, tag, http.StatusUnprocessableEntity, t, orgs, nil)
		return
	}
	res, err := s.API.PostIntercompanyGoodsIssue(r.Context(), &gen.IntercompanyGoodsIssue{Items: items},
		gen.PostIntercompanyGoodsIssueParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	if _, ok := res.(*gen.UpdatePurchaseOrderOKHeaders); ok {
		http.Redirect(w, r, base+"?done=issued", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "postIntercompanyGoodsIssue", res, err); show {
		s.showPOIssue(w, r, p, m, po, tag, int(prob.Status), t, orgs, explainIn(i18n.POIssueProblems, i18n.POIssueRefusedTitle, prob, m))
	}
}
