package web

import (
	"net/http"
	"net/url"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The material changes (batch 120, lane materials; ADR-0082 §9): the list
// by status, the waiting ones first, a change's page with what it asks
// for and the materials it may duplicate, and the confirmation that a new
// material is no duplicate of the similar ones (people's alone, x-agent:
// false). A change is approved or rejected in Approvals, which the page
// links to; the workspace decides nothing.

// The values of the changes' open enumerations the catalog names, the
// list's tabs (the waiting changes first, every status last) and the
// notice of what was just done.
var (
	materialChangeStatuses = map[string]i18n.Key{"pending": i18n.MaterialChangePending, "applied": i18n.MaterialChangeAppliedStatus,
		"rejected": i18n.MaterialChangeRejected, "cancelled": i18n.MaterialChangeCancelled}
	materialChangeTabs  = []string{"", "applied", "rejected", "cancelled", ui.MaterialChangeAll}
	materialChangeKinds = map[string]i18n.Key{"create": i18n.MaterialKindCreate, "update": i18n.MaterialKindUpdate, "block": i18n.MaterialKindBlock,
		"unblock": i18n.MaterialKindUnblock}
	materialDuplicateReasons = map[string]i18n.Key{"same_description": i18n.MaterialDuplicateSame,
		"similar_description": i18n.MaterialDuplicateSimilar}
	materialChangeDone = map[string]i18n.Key{"confirmed": i18n.MaterialDoneConfirmed, materialDoneSaved: i18n.MaterialDoneSavedWaiting}
	// materialDone is the notice of a material's page: the material form
	// saved it (materialSaved).
	materialDone = map[string]i18n.Key{materialDoneSaved: i18n.MaterialDoneSaved}
)

// materialDoneSaved is the done value of a save by the material's form.
const materialDoneSaved = "saved"

// materialChangePath is a material change's page.
func materialChangePath(id uuid.UUID) string { return ui.MaterialChangePath(id.String()) }

// materialChanges is the material changes' list (listMaterialChanges), the
// latest first, the waiting ones unless another status is chosen, with
// who asked for each by name.
func (s *Server) materialChanges(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	q := r.URL.Query()
	l := ui.MaterialChangeList{Tabs: materialChangeStatusTabs(q), Status: q.Get(ui.FieldStatus), Kinds: choices(materialChangeKinds, q.Get(ui.FieldMaterialKind))}
	params := gen.ListMaterialChangesParams{PageSize: gen.NewOptInt32(materialPageSize), OrderBy: gen.NewOptString("created_at desc")}
	switch st := q.Get(ui.FieldStatus); st {
	case "":
		params.Status = gen.NewOptString("pending")
	case ui.MaterialChangeAll:
	default:
		params.Status = gen.NewOptString(st)
	}
	setString(&params.Kind, q.Get(ui.FieldMaterialKind))
	setString(&params.PageToken, q.Get(ui.FieldPage))
	status := http.StatusOK
	if len(params.Status.Value) > 20 || len(params.Kind.Value) > 20 {
		l.Invalid, status = true, http.StatusBadRequest
	} else {
		res, err := s.API.ListMaterialChanges(r.Context(), params)
		page, ok := res.(*gen.MaterialChangePage)
		if !ok {
			prob, show := s.refusal(w, r, p, "listMaterialChanges", res, err)
			if !show {
				return
			}
			l.Refusal, status = explainIn(i18n.MaterialProblems, i18n.MaterialChangesRefused, prob, m), int(prob.Status)
		} else {
			l.Rows = s.materialChangeRows(r, p, page.Items)
			l.More = nextList(ui.MaterialChangesFor, q, page.NextPageToken)
		}
	}
	s.render(w, r, status, ui.MaterialChanges(s.page(i18n.MaterialChangesNav, ui.MaterialsPath, p, m), l))
}

// materialChangeStatusTabs are the change statuses, the waiting ones
// first and every status last, each keeping the kind.
func materialChangeStatusTabs(q url.Values) []ui.StatusTab {
	tabs := make([]ui.StatusTab, 0, len(materialChangeTabs))
	for _, st := range materialChangeTabs {
		k := materialChangeStatuses[st]
		switch st {
		case "":
			k = i18n.MaterialChangePending
		case ui.MaterialChangeAll:
			k = i18n.MaterialChangeStatusAll
		}
		tabs = append(tabs, ui.StatusTab{Label: k, Path: ui.MaterialChangesFor(with(without(q, ui.FieldPage), ui.FieldStatus, st)),
			Current: q.Get(ui.FieldStatus) == st})
	}
	return tabs
}

// materialChangeRows are a page of changes as the list shows them, with
// who asked for each by name.
func (s *Server) materialChangeRows(r *http.Request, p *person, items []gen.MaterialChange) []ui.MaterialChangeRow {
	ids := make([]uuid.UUID, 0, len(items))
	for _, c := range items {
		ids = append(ids, c.RequestedBy)
	}
	names := s.names(r.Context(), p, ids)
	out := make([]ui.MaterialChangeRow, 0, len(items))
	for _, c := range items {
		row := materialChangeRow(c)
		row.By = names[c.RequestedBy]
		out = append(out, row)
	}
	return out
}

// materialChangeRow is a change as a list shows it.
func materialChangeRow(c gen.MaterialChange) ui.MaterialChangeRow {
	return ui.MaterialChangeRow{Path: materialChangePath(c.ID), Number: c.Number, Reason: c.Reason,
		Material: ui.PartyName{Number: c.MaterialNumber, Name: c.MaterialDescription}, MaterialPath: materialPath(c.MaterialID),
		Kind: labelOf(materialChangeKinds, c.Kind), Status: labelOf(materialChangeStatuses, c.Status), Created: c.CreatedAt, Applied: instantOf(c.AppliedAt),
		Unconfirmed: unconfirmed(c)}
}

// unconfirmed reports whether a waiting change's new material must still
// be confirmed no duplicate before it can be approved.
func unconfirmed(c gen.MaterialChange) bool {
	return c.Status == "pending" && c.DuplicateConfirmationRequired && !c.DuplicatesConfirmedAt.Set
}

// materialChange is a material change's page.
func (s *Server) materialChange(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showMaterialChange(w, r, p, m, id, http.StatusOK, materialChangeDone[r.URL.Query().Get("done")], nil)
}

// showMaterialChange reads the change and draws its page with the status
// given, the notice of what was just done and the confirmation's refusal.
func (s *Server) showMaterialChange(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, status int, done i18n.Key, refused *ui.Refusal) {
	res, err := s.API.GetMaterialChange(r.Context(), gen.GetMaterialChangeParams{ID: id})
	got, ok := res.(*gen.MaterialChangeHeaders)
	if !ok {
		if prob, show := s.refusal(w, r, p, "getMaterialChange", res, err); show && prob.Status == http.StatusNotFound {
			s.notFound(w, r)
		} else if show {
			s.render(w, r, int(prob.Status), ui.RefusalScreen(s.page(i18n.MaterialChangeOne, ui.MaterialsPath, p, m), i18n.MaterialChangeRefusedTitle,
				ui.MaterialChangesPath, i18n.MaterialChangesNav, *explainIn(i18n.MaterialProblems, i18n.MaterialChangeRefusedTitle, prob, m)))
		}
		return
	}
	c := got.Response
	ids := []uuid.UUID{c.RequestedBy}
	for _, by := range []gen.OptUUID{c.DuplicatesConfirmedBy, c.UpdatedBy} {
		if v, ok := by.Get(); ok {
			ids = append(ids, v)
		}
	}
	names := s.names(r.Context(), p, ids)
	cp := ui.MaterialChangePage{Change: materialChangeRow(c), Requested: requestedOf(c.Requested), Required: c.DuplicateConfirmationRequired,
		Confirmed: instantOf(c.DuplicatesConfirmedAt), ConfirmedBy: names[c.DuplicatesConfirmedBy.Or(uuid.Nil)], Done: done, Refusal: refused}
	cp.Change.By = names[c.RequestedBy]
	for _, d := range c.PossibleDuplicates {
		cp.Duplicates = append(cp.Duplicates, ui.MaterialDuplicate{Path: materialPath(d.MaterialID), Number: d.Number, Description: d.Description,
			Matched: d.MatchedDescription, Reason: labelOf(materialDuplicateReasons, d.Reason), Score: d.Score})
	}
	if c.Status == "rejected" || c.Status == "cancelled" {
		cp.Decided, cp.DecidedBy = &c.UpdatedAt, names[c.UpdatedBy.Or(uuid.Nil)]
	}
	if req, ok := c.WorkflowRequestID.Get(); ok && m.may(permReadApprovals) {
		cp.Request = ui.ApprovalsPath + "/" + req.String()
	}
	if unconfirmed(c) && (c.RequestedBy == m.ID || m.may(permMaterialApprove)) {
		cp.Confirm = &ui.MaterialConfirm{Action: ui.MaterialChangeConfirmPath(id.String()), CSRF: p.CSRF, ETag: got.ETag.Or(etag.Format(c.Version)),
			Key: uuid.NewString()}
	}
	s.render(w, r, status, ui.MaterialChangeDocument(s.page(i18n.MaterialChangeOne, ui.MaterialsPath, p, m), cp))
}

// requestedOf is what the change asks for, each field as it is sent.
func requestedOf(q gen.MaterialChangeRequested) ui.MaterialRequested {
	r := ui.MaterialRequested{Description: q.Description.Or(""), Language: q.DescriptionLanguage.Or(""), Unit: q.BaseUnit.Or(""),
		Group: q.MaterialGroup.Or("")}
	if t, ok := q.MaterialType.Get(); ok {
		r.Type = labelOf(materialTypes, t)
	}
	if st, ok := q.Status.Get(); ok {
		r.Status = labelOf(materialStatuses, st)
	}
	if b, ok := q.BatchManaged.Get(); ok {
		r.Batch = &b
	}
	if b, ok := q.SerialManaged.Get(); ok {
		r.Serial = &b
	}
	for _, d := range q.Descriptions {
		r.Texts = append(r.Texts, ui.MaterialText{Language: d.Language, Text: d.Description})
	}
	for _, pl := range q.Plants {
		row := ui.MaterialPlantRow{Plant: pl.PlantCode, Company: pl.CompanyCode, Locations: storageLocations(pl.StorageLocations),
			Status: pl.Status.Or(""), StatusFrom: optionalDay(pl.StatusValidFrom), Inspection: pl.ReceiptsToQualityInspection.Or(false)}
		if d, ok := pl.PlannedDeliveryDays.Get(); ok {
			row.DeliveryDays = &d
		}
		r.Plants = append(r.Plants, row)
	}
	for _, u := range q.AlternativeUnits {
		r.Units = append(r.Units, ui.MaterialUnitRow{Unit: u.Unit, Numerator: u.Numerator, Denominator: u.Denominator,
			Measures: inputMeasures(u.Measures.Or(gen.MaterialMeasures{}))})
	}
	if ms, ok := q.BaseUnitMeasures.Get(); ok {
		r.Units = append([]ui.MaterialUnitRow{{Unit: r.Unit, Base: true, Measures: inputMeasures(ms)}}, r.Units...)
	}
	return r
}

// inputMeasures are a unit's measures as a change asks for them.
func inputMeasures(ms gen.MaterialMeasures) ui.MaterialMeasures {
	return ui.MaterialMeasures{Gtin: ms.Gtin.Or(""), Gross: ms.GrossWeight.Or(""), Net: ms.NetWeight.Or(""), WeightUnit: ms.WeightUnit.Or(""),
		Volume: ms.Volume.Or(""), VolumeUnit: ms.VolumeUnit.Or(""), Length: ms.Length.Or(""), Width: ms.Width.Or(""), Height: ms.Height.Or(""),
		DimensionUnit: ms.DimensionUnit.Or("")}
}

// materialChangeConfirm confirms the change's new material is no
// duplicate of the similar ones it lists, with the change's ETag as
// If-Match. Done, the change's page says so; refused, it is drawn again,
// fresh from the API, with the refusal.
func (s *Server) materialChangeConfirm(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	ifMatch, key, ok := s.formFields(w, r, materialChangePath(id), i18n.MaterialChangeBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	res, err := s.API.ConfirmMaterialChangeNotDuplicate(r.Context(), gen.ConfirmMaterialChangeNotDuplicateParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	if _, ok := res.(*gen.ConfirmMaterialChangeNotDuplicateOKHeaders); ok {
		http.Redirect(w, r, materialChangePath(id)+"?done=confirmed", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "confirmMaterialChangeNotDuplicate", res, err); show {
		s.showMaterialChange(w, r, p, m, id, int(prob.Status), "", explainIn(i18n.MaterialProblems, i18n.MaterialConfirmRefused, prob, m))
	}
}
