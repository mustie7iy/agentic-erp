package web

import (
	"cmp"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The center changes (ADR-0050 §11): the list by status, the waiting ones
// first, of every center and hierarchy or of the one the address names,
// and a change's page with what it asks for and its approval request.
// A change is approved or rejected in Approvals, which the page links to;
// the workspace decides nothing. What a change asks for is shown as the
// API wrote it, a node or a center by code and name where the page
// knows it.

// The words of the changes' open enumerations, the list's tabs (the
// waiting changes first, every status last), and the fields a change may
// ask for.
var (
	hierChangeStatuses = map[string]i18n.Key{"pending": i18n.HierChangePending, "applied": i18n.HierChangeApplied,
		"rejected": i18n.HierChangeRejected, "cancelled": i18n.HierChangeCancelled}
	hierChangeTabs  = []string{"", "applied", "rejected", "cancelled", ui.HierChangeAll}
	hierChangeKinds = map[string]i18n.Key{"create": i18n.HierChangeCreate, "redate": i18n.HierChangeRedate, "lock": i18n.HierChangeLock,
		"move": i18n.HierChangeMove, "assign": i18n.HierChangeAssign, "node_create": i18n.HierChangeNodeCreate,
		"node_rename": i18n.HierChangeNodeRename, "node_move": i18n.HierChangeNodeMove, "node_remove": i18n.HierChangeNodeRemove,
		"place": i18n.HierChangePlace}
	hierAskedFields = map[string]i18n.Key{"node_id": i18n.HierAskedNode, "parent_id": i18n.HierAskedParent, "code": i18n.HierAskedCode,
		"name": i18n.HierAskedName, "position": i18n.HierAskedPosition, "valid_from": i18n.HierAskedValidFrom, "valid_to": i18n.HierAskedValidTo,
		"category": i18n.HierAskedCategory, "profit_center_id": i18n.HierAskedProfitCenter, "standard_node_id": i18n.HierAskedStandardNode,
		"lock_actual_cost": i18n.HierAskedLockCost, "lock_actual_revenue": i18n.HierAskedLockRevenue, "lock_plan": i18n.HierAskedLockPlan,
		"locked": i18n.HierAskedLocked, "legal_entity_ids": i18n.HierAskedCompanies, "profit_center": i18n.HierAskedProfitCenter,
		"segment": i18n.HierAskedSegment}
)

// hierSubjectCodes are the codes of what changes name, by id: the cost
// and profit centers' and the hierarchies'.
type hierSubjectCodes struct {
	cost, profit, hier map[uuid.UUID]string
}

// subjects are what a change changes, each by its code where known,
// else by its id, linked to its page.
func (b hierSubjectCodes) subjects(c gen.CenterChange) []ui.HierSubject {
	var out []ui.HierSubject
	add := func(id gen.OptUUID, codes map[uuid.UUID]string, kind i18n.Key, path func(string) string) {
		if v, ok := id.Get(); ok {
			code, known := codes[v]
			if !known {
				code = v.String()
			}
			out = append(out, ui.HierSubject{Kind: kind, Code: code, Path: path(v.String())})
		}
	}
	add(c.CostCenterID, b.cost, i18n.HierSubjectCost, ui.CostCenterPath)
	add(c.ProfitCenterID, b.profit, i18n.HierSubjectProfit, ui.ProfitCenterPath)
	add(c.HierarchyID, b.hier, i18n.HierSubjectHier, ui.HierarchyPath)
	return out
}

// hierChangeRow is a change as a list shows it, with what it changes.
func hierChangeRow(c gen.CenterChange, subjects []ui.HierSubject) ui.HierChangeRow {
	return ui.HierChangeRow{Path: ui.CenterChangePath(c.ID.String()), Kind: labelOf(hierChangeKinds, c.Kind), Status: labelOf(hierChangeStatuses, c.Status),
		Subjects: subjects, Reason: c.Reason, Created: c.CreatedAt, Applied: instantOf(c.AppliedAt)}
}

// hierChangeList is the center changes' list (listCenterChanges), the
// latest first, the waiting ones unless another status is chosen, of the
// center or hierarchy the address names, with who asked for each by name.
func (s *Server) hierChangeList(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	q := r.URL.Query()
	l := ui.HierChangeList{Tabs: hierChangeStatusTabs(q), Clear: ui.CenterChangesFor(url.Values{ui.FieldStatus: {q.Get(ui.FieldStatus)}})}
	params, valid := hierChangeParams(q)
	l.Filtered = params.CostCenterID.Set || params.ProfitCenterID.Set || params.HierarchyID.Set
	status := http.StatusOK
	if !valid {
		l.Invalid, status = true, http.StatusBadRequest
	} else {
		res, err := s.API.ListCenterChanges(r.Context(), params)
		page, ok := res.(*gen.CenterChangePage)
		if !ok {
			prob, show := s.refusal(w, r, p, "listCenterChanges", res, err)
			if !show {
				return
			}
			l.Refusal, status = explainIn(i18n.HierProblems, i18n.HierChangesRefused, prob, m), int(prob.Status)
		} else {
			l.Rows = s.hierChangeRows(r, p, page.Items)
			l.More = nextList(ui.CenterChangesFor, q, page.NextPageToken)
		}
	}
	s.render(w, r, status, ui.CenterChanges(s.page(i18n.HierNavChanges, ui.CenterChangesPath, p, m), l))
}

// hierChangeStatusTabs are the change statuses, the waiting ones first
// and every status last, each keeping the center or hierarchy.
func hierChangeStatusTabs(q url.Values) []ui.StatusTab {
	tabs := make([]ui.StatusTab, 0, len(hierChangeTabs))
	for _, st := range hierChangeTabs {
		k := hierChangeStatuses[st]
		switch st {
		case "":
			k = i18n.HierChangePending
		case ui.HierChangeAll:
			k = i18n.HierChangeStatusAll
		}
		tabs = append(tabs, ui.StatusTab{Label: k, Path: ui.CenterChangesFor(with(without(q, ui.FieldPage), ui.FieldStatus, st)),
			Current: q.Get(ui.FieldStatus) == st})
	}
	return tabs
}

// hierChangeParams are the API's filters the query asks for, and whether
// each is of the form the contract takes.
func hierChangeParams(q url.Values) (gen.ListCenterChangesParams, bool) {
	params := gen.ListCenterChangesParams{PageSize: gen.NewOptInt32(hierPageSize), OrderBy: gen.NewOptString("created_at desc")}
	var costOK, profitOK, hierOK bool
	params.CostCenterID, costOK = idParam(q.Get(ui.FieldCostCenter))
	params.ProfitCenterID, profitOK = idParam(q.Get(ui.FieldProfitCenter))
	params.HierarchyID, hierOK = idParam(q.Get(ui.FieldHierarchy))
	switch st := q.Get(ui.FieldStatus); st {
	case "":
		params.Status = gen.NewOptString("pending")
	case ui.HierChangeAll:
	default:
		params.Status = gen.NewOptString(st)
	}
	setString(&params.PageToken, q.Get(ui.FieldPage))
	return params, costOK && profitOK && hierOK && len(params.Status.Value) <= 20
}

// hierChangeRows are a page of changes as the list shows them, with what
// each changes by code and who asked for it by name.
func (s *Server) hierChangeRows(r *http.Request, p *person, items []gen.CenterChange) []ui.HierChangeRow {
	ids := make([]uuid.UUID, 0, len(items))
	for _, c := range items {
		ids = append(ids, c.RequestedBy)
	}
	names := s.names(r.Context(), p, ids)
	codes := s.hierSubjectCodesOf(r.Context(), items)
	out := make([]ui.HierChangeRow, 0, len(items))
	for _, c := range items {
		row := hierChangeRow(c, codes.subjects(c))
		row.By = names[c.RequestedBy]
		out = append(out, row)
	}
	return out
}

// hierSubjectCodesOf reads the codes of the centers and hierarchies the
// changes name, each kind's first page (the API's largest) once, and only
// the kinds they name. A list that could not be read is logged; its
// subjects are shown by id.
func (s *Server) hierSubjectCodesOf(ctx context.Context, items []gen.CenterChange) hierSubjectCodes {
	var cost, profit, hier bool
	for _, c := range items {
		cost, profit, hier = cost || c.CostCenterID.Set, profit || c.ProfitCenterID.Set, hier || c.HierarchyID.Set
	}
	var b hierSubjectCodes
	size, byCode := gen.NewOptInt32(hierMaxPage), gen.NewOptString("code")
	if cost {
		res, err := s.API.ListCostCenters(ctx, gen.ListCostCentersParams{PageSize: size, OrderBy: byCode})
		b.cost = hierCodesOf(s, ctx, "listCostCenters", res, err, func(p *gen.CostCenterPage) map[uuid.UUID]string {
			return codesBy(p.Items, func(c gen.CostCenter) (uuid.UUID, string) { return c.ID, c.Code })
		})
	}
	if profit {
		res, err := s.API.ListProfitCenters(ctx, gen.ListProfitCentersParams{PageSize: size, OrderBy: byCode})
		b.profit = hierCodesOf(s, ctx, "listProfitCenters", res, err, func(p *gen.ProfitCenterPage) map[uuid.UUID]string {
			return codesBy(p.Items, func(c gen.ProfitCenter) (uuid.UUID, string) { return c.ID, c.Code })
		})
	}
	if hier {
		res, err := s.API.ListHierarchies(ctx, gen.ListHierarchiesParams{PageSize: size, OrderBy: byCode})
		b.hier = hierCodesOf(s, ctx, "listHierarchies", res, err, func(p *gen.HierarchyPage) map[uuid.UUID]string {
			return codesBy(p.Items, func(h gen.Hierarchy) (uuid.UUID, string) { return h.ID, h.Code })
		})
	}
	return b
}

// hierCodesOf are a list's codes by id, read from its page; none, logged,
// when the answer is no page.
func hierCodesOf[P any](s *Server, ctx context.Context, op string, res any, err error, codes func(P) map[uuid.UUID]string) map[uuid.UUID]string {
	page, ok := res.(P)
	if !ok {
		s.Log.WarnContext(ctx, "web: the codes of center changes' subjects could not be read", unanswered(op, res, err)...)
		return nil
	}
	return codes(page)
}

// codesBy are items' codes by their ids.
func codesBy[I any](items []I, of func(I) (uuid.UUID, string)) map[uuid.UUID]string {
	out := make(map[uuid.UUID]string, len(items))
	for _, it := range items {
		id, code := of(it)
		out[id] = code
	}
	return out
}

// hierChangeDocument is a center change's page.
func (s *Server) hierChangeDocument(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	res, err := s.API.GetCenterChange(r.Context(), gen.GetCenterChangeParams{ID: id})
	got, ok := res.(*gen.CenterChangeHeaders)
	if !ok {
		if prob, show := s.refusal(w, r, p, "getCenterChange", res, err); show && prob.Status == http.StatusNotFound {
			s.notFound(w, r)
		} else if show {
			s.render(w, r, int(prob.Status), ui.RefusalScreen(s.page(i18n.HierChangeOne, ui.CenterChangesPath, p, m), i18n.HierChangeRefused,
				ui.CenterChangesPath, i18n.HierNavChanges, *explainIn(i18n.HierProblems, i18n.HierChangeRefused, prob, m)))
		}
		return
	}
	c := got.Response
	codes, known := s.hierChangeSubjects(r.Context(), c)
	s.hierPayloadNames(r.Context(), m, c.Payload, known)
	ids := []uuid.UUID{c.RequestedBy}
	if by, ok := c.UpdatedBy.Get(); ok {
		ids = append(ids, by)
	}
	names := s.names(r.Context(), p, ids)
	cp := ui.HierChangePage{Change: hierChangeRow(c, codes.subjects(c)), Asked: hierAsked(c.Payload, known),
		Requested: r.URL.Query().Get("done") == "requested"}
	cp.Change.By = names[c.RequestedBy]
	if c.Status == "rejected" || c.Status == "cancelled" {
		cp.Decided, cp.DecidedBy = &c.UpdatedAt, names[c.UpdatedBy.Or(uuid.Nil)]
	}
	if req, ok := c.WorkflowRequestID.Get(); ok && m.may(permReadApprovals) {
		cp.Request = ui.ApprovalsPath + "/" + req.String()
	}
	s.render(w, r, http.StatusOK, ui.CenterChangeDocument(s.page(i18n.HierChangeOne, ui.CenterChangesPath, p, m), cp))
}

// hierChangeSubjects reads what the change changes, each by itself: the
// codes of its center and hierarchy, and the names of the hierarchy's
// nodes and of its center by id, which what it asks for may name. A read
// that fails is logged; the page shows that subject by id.
func (s *Server) hierChangeSubjects(ctx context.Context, c gen.CenterChange) (hierSubjectCodes, map[string]string) {
	codes := hierSubjectCodes{cost: map[uuid.UUID]string{}, profit: map[uuid.UUID]string{}, hier: map[uuid.UUID]string{}}
	known := map[string]string{}
	if id, ok := c.CostCenterID.Get(); ok {
		res, err := s.API.GetCostCenter(ctx, gen.GetCostCenterParams{ID: id})
		if got, ok := res.(*gen.GetCostCenterOKHeaders); ok {
			codes.cost[id], known[id.String()] = got.Response.Code, codeName(got.Response.Code, got.Response.Name)
		} else {
			s.Log.WarnContext(ctx, "web: a center change's cost center could not be read", unanswered("getCostCenter", res, err)...)
		}
	}
	if id, ok := c.ProfitCenterID.Get(); ok {
		res, err := s.API.GetProfitCenter(ctx, gen.GetProfitCenterParams{ID: id})
		if got, ok := res.(*gen.GetProfitCenterOKHeaders); ok {
			codes.profit[id], known[id.String()] = got.Response.Code, codeName(got.Response.Code, got.Response.Name)
		} else {
			s.Log.WarnContext(ctx, "web: a center change's profit center could not be read", unanswered("getProfitCenter", res, err)...)
		}
	}
	if id, ok := c.HierarchyID.Get(); ok {
		res, err := s.API.GetHierarchy(ctx, gen.GetHierarchyParams{ID: id})
		if got, ok := res.(*gen.HierarchyTreeHeaders); ok {
			codes.hier[id] = got.Response.Code
			for _, n := range got.Response.Nodes {
				known[n.ID.String()] = codeName(n.Code, n.Name)
			}
		} else {
			s.Log.WarnContext(ctx, "web: a center change's hierarchy could not be read", unanswered("getHierarchy", res, err)...)
		}
	}
	return codes, known
}

// hierPayloadNames adds to known the names of what a change's payload
// names by id beyond its subjects: a move's profit center or segment
// (written as an object of the id) and an assignment's companies, each
// read where the person may; one that cannot be read is logged and shown
// by id.
func (s *Server) hierPayloadNames(ctx context.Context, m me, payload gen.CenterChangePayload, known map[string]string) {
	if id, ok := hierRefID(payload["profit_center"]); ok {
		res, err := s.API.GetProfitCenter(ctx, gen.GetProfitCenterParams{ID: id})
		if got, ok := res.(*gen.GetProfitCenterOKHeaders); ok {
			known[id.String()] = codeName(got.Response.Code, got.Response.Name)
		} else {
			s.warnUnread(ctx, "web: a center change's new profit center could not be read", "getProfitCenter", res, err)
		}
	}
	if id, ok := hierRefID(payload["segment"]); ok {
		res, err := s.API.GetSegment(ctx, gen.GetSegmentParams{ID: id})
		if got, ok := res.(*gen.GetSegmentOKHeaders); ok {
			known[id.String()] = codeName(got.Response.Code, got.Response.Name)
		} else {
			s.warnUnread(ctx, "web: a center change's new segment could not be read", "getSegment", res, err)
		}
	}
	if _, ok := payload["legal_entity_ids"]; ok {
		for id, name := range s.companies(ctx, m) {
			known[id.String()] = name
		}
	}
}

// hierRefID is the id of an object the API wrote as {"id": …}; false
// when raw is none, not such an object, or its id is null.
func hierRefID(raw []byte) (uuid.UUID, bool) {
	var ref struct {
		ID *uuid.UUID `json:"id"`
	}
	if len(raw) == 0 || json.Unmarshal(raw, &ref) != nil || ref.ID == nil {
		return uuid.UUID{}, false
	}
	return *ref.ID, true
}

// hierAsked are the fields a change asks for, by name, each as the API
// wrote it: a yes or no, none, a text (an id of a node or a center the
// page knows by its code and name), an object of an id (a move's center or
// segment, by its code and name where known, or none), a list of ids
// (companies, by name where known), or a number or a list as written.
func hierAsked(payload gen.CenterChangePayload, known map[string]string) []ui.HierAsked {
	keys := make([]string, 0, len(payload))
	for k := range payload {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	out := make([]ui.HierAsked, 0, len(keys))
	for _, k := range keys {
		raw := strings.TrimSpace(string(payload[k]))
		a := ui.HierAsked{Field: labelOf(hierAskedFields, k), Text: raw}
		hierAskedValue(&a, raw, known)
		out = append(out, a)
	}
	return out
}

// hierAskedValue reads what one field asks for into a.
func hierAskedValue(a *ui.HierAsked, raw string, known map[string]string) {
	var (
		text string
		ref  map[string]*string
		list []string
	)
	switch {
	case raw == "null":
		a.None = true
	case raw == "true" || raw == "false":
		yes := raw == "true"
		a.Yes = &yes
	case json.Unmarshal([]byte(raw), &text) == nil:
		a.Text = cmp.Or(known[text], text)
	case json.Unmarshal([]byte(raw), &ref) == nil && len(ref) == 1 && hasKey(ref, "id"):
		if id := ref["id"]; id == nil {
			a.Empty = true
		} else {
			a.Text = cmp.Or(known[*id], *id)
		}
	case json.Unmarshal([]byte(raw), &list) == nil:
		for i, id := range list {
			list[i] = cmp.Or(known[id], id)
		}
		a.Text = strings.Join(list, ", ")
	}
}

// hasKey reports whether the map holds the key, whatever its value.
func hasKey[V any](m map[string]V, key string) bool {
	_, ok := m[key]
	return ok
}
