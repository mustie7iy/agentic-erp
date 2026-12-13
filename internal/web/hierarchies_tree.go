package web

import (
	"context"
	"net/http"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// A hierarchy's page with its whole tree and the changes of it waiting
// for approval, and a node's page with the subtree below it (ADR-0050 §3):
// every node and every center at it is the API's, in the API's tree order;
// the page counts nothing but the nodes and centers it draws.

// hierDone is the notice of a hierarchy's page: the new hierarchy's form
// created it.
var hierDone = map[string]i18n.Key{"created": i18n.HierDoneCreated}

// hierCenterBook is the centers of a kind the person may read, by id, as
// a node shows them, and the active ones as the place form offers them,
// by code.
type hierCenterBook struct {
	byID   map[uuid.UUID]ui.HierCenter
	active []ui.Option
}

// center is a center by id: as the book holds it, else by its id, linked
// to its page.
func (b hierCenterBook) center(kind string, id uuid.UUID) ui.HierCenter {
	if c, ok := b.byID[id]; ok {
		return c
	}
	return ui.HierCenter{Code: id.String(), Path: hierCenterPath(kind, id)}
}

// hierCenterPath is a center's page by the hierarchy's kind; "" for a
// kind the workspace does not know.
func hierCenterPath(kind string, id uuid.UUID) string {
	switch kind {
	case "cost_center":
		return ui.CostCenterPath(id.String())
	case "profit_center":
		return ui.ProfitCenterPath(id.String())
	}
	return ""
}

// hierCenters reads the first page of the kind's centers (the API's
// largest), cost centers with their companies' codes. A list that could
// not be read is logged: the nodes then show their centers by id, and the
// place form offers none.
func (s *Server) hierCenters(ctx context.Context, m me, kind string) hierCenterBook {
	b := hierCenterBook{byID: map[uuid.UUID]ui.HierCenter{}}
	add := func(id uuid.UUID, code, name, company, status string) {
		b.byID[id] = ui.HierCenter{Code: code, Name: name, Company: company, Path: hierCenterPath(kind, id)}
		if status == "active" {
			text := codeName(code, name)
			if company != "" {
				text += " · " + company
			}
			b.active = append(b.active, ui.Option{Value: id.String(), Text: text})
		}
	}
	switch kind {
	case "cost_center":
		res, err := s.API.ListCostCenters(ctx, gen.ListCostCentersParams{PageSize: gen.NewOptInt32(hierMaxPage), OrderBy: gen.NewOptString("code")})
		page, ok := res.(*gen.CostCenterPage)
		if !ok {
			s.Log.WarnContext(ctx, "web: the cost centers could not be read", unanswered("listCostCenters", res, err)...)
			return b
		}
		companies := s.entities(ctx, m)
		for _, c := range page.Items {
			add(c.ID, c.Code, c.Name, companies[c.LegalEntityID].Code, c.Status)
		}
	case "profit_center":
		res, err := s.API.ListProfitCenters(ctx, gen.ListProfitCentersParams{PageSize: gen.NewOptInt32(hierMaxPage), OrderBy: gen.NewOptString("code")})
		page, ok := res.(*gen.ProfitCenterPage)
		if !ok {
			s.Log.WarnContext(ctx, "web: the profit centers could not be read", unanswered("listProfitCenters", res, err)...)
			return b
		}
		for _, c := range page.Items {
			add(c.ID, c.Code, c.Name, "", c.Status)
		}
	}
	return b
}

// hierHeader is a hierarchy as a page's header shows it.
func hierHeader(t gen.HierarchyTree) ui.HierHeader {
	return ui.HierHeader{Path: ui.HierarchyPath(t.ID.String()), Code: t.Code, Name: t.Name, Kind: labelOf(hierKinds, t.Kind), Standard: t.IsStandard}
}

// hierTree is a tree's nodes, in the API's tree order, as nested nodes
// under the first one (the root, or the node a subtree is read below),
// each with its centers.
func hierTree(t gen.HierarchyTree, centers hierCenterBook) ui.HierNode {
	if len(t.Nodes) == 0 {
		return ui.HierNode{}
	}
	children := map[uuid.UUID][]gen.HierarchyNode{}
	for _, n := range t.Nodes[1:] {
		if parent, ok := n.ParentID.Get(); ok {
			children[parent] = append(children[parent], n)
		}
	}
	var build func(n gen.HierarchyNode) ui.HierNode
	build = func(n gen.HierarchyNode) ui.HierNode {
		out := ui.HierNode{ID: n.ID.String(), Path: ui.HierarchyNodePath(t.ID.String(), n.ID.String()), Code: n.Code, Name: n.Name, Level: n.Level}
		for _, c := range n.CenterIds {
			out.Centers = append(out.Centers, centers.center(t.Kind, c))
		}
		for _, c := range children[n.ID] {
			out.Children = append(out.Children, build(c))
		}
		return out
	}
	return build(t.Nodes[0])
}

// hierRead reads the hierarchy's tree and its ETag; ok is false when the
// answer is written: not found, or the API's refusal on a page of its
// own.
func (s *Server) hierRead(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID) (gen.HierarchyTree, string, bool) {
	res, err := s.API.GetHierarchy(r.Context(), gen.GetHierarchyParams{ID: id})
	got, ok := res.(*gen.HierarchyTreeHeaders)
	if ok {
		return got.Response, got.ETag.Or(etag.Format(got.Response.Version)), true
	}
	s.hierRefused(w, r, p, m, "getHierarchy", res, err)
	return gen.HierarchyTree{}, "", false
}

// hierRefused answers a hierarchy's or a node's read the API refused: not
// found, else its refusal on a page of its own with the way back to the
// hierarchies.
func (s *Server) hierRefused(w http.ResponseWriter, r *http.Request, p *person, m me, op string, res any, err error) {
	prob, show := s.refusal(w, r, p, op, res, err)
	switch {
	case !show:
	case prob.Status == http.StatusNotFound:
		s.notFound(w, r)
	default:
		s.render(w, r, int(prob.Status), ui.RefusalScreen(s.page(i18n.HierOne, ui.HierarchiesPath, p, m), i18n.HierOneRefused,
			ui.HierarchiesPath, i18n.HierTitle, *explainIn(i18n.HierProblems, i18n.HierOneRefused, prob, m)))
	}
}

// hierDocument is a hierarchy's page: its tree, the changes of it waiting
// for approval, and the place form for a person who may request one.
func (s *Server) hierDocument(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	t, _, ok := s.hierRead(w, r, p, m, id)
	if !ok {
		return
	}
	ctx := r.Context()
	hp := ui.HierPage{Header: hierHeader(t), Root: hierTree(t, s.hierCenters(ctx, m, t.Kind)), Done: hierDone[r.URL.Query().Get("done")],
		Changes: ui.CenterChangesFor(map[string][]string{ui.FieldHierarchy: {id.String()}})}
	if m.may(permChangeCenters) {
		hp.Place = ui.HierarchyPlacePath(id.String())
	}
	hp.Pending, hp.PendingRefused = s.hierPending(r, p, id)
	s.render(w, r, http.StatusOK, ui.HierDocument(s.page(i18n.HierOne, ui.HierarchiesPath, p, m), hp))
}

// hierPending are the changes of the hierarchy's tree that wait for
// approval, the latest first; refused true (logged) when they could not
// be read, which the page says in their place.
func (s *Server) hierPending(r *http.Request, p *person, id uuid.UUID) ([]ui.HierChangeRow, bool) {
	ctx := r.Context()
	res, err := s.API.ListCenterChanges(ctx, gen.ListCenterChangesParams{HierarchyID: gen.NewOptUUID(id), Status: gen.NewOptString("pending"),
		PageSize: gen.NewOptInt32(hierPageSize), OrderBy: gen.NewOptString("created_at desc")})
	page, ok := res.(*gen.CenterChangePage)
	if !ok {
		s.Log.WarnContext(ctx, "web: a hierarchy's waiting changes could not be read", unanswered("listCenterChanges", res, err)...)
		return nil, true
	}
	out := make([]ui.HierChangeRow, 0, len(page.Items))
	for _, c := range page.Items {
		out = append(out, hierChangeRow(c, nil))
	}
	return out, false
}

// hierNodeDocument is a node's page: the subtree below it, its centers,
// and the request forms the person may use (the root is neither moved
// nor removed).
func (s *Server) hierNodeDocument(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	node, nodeErr := uuid.Parse(r.PathValue("node"))
	if err != nil || nodeErr != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	res, err := s.API.GetHierarchyNode(r.Context(), gen.GetHierarchyNodeParams{ID: id, NodeID: node})
	got, ok := res.(*gen.HierarchyTreeHeaders)
	if !ok || len(got.Response.Nodes) == 0 {
		s.hierRefused(w, r, p, m, "getHierarchyNode", res, err)
		return
	}
	t := got.Response
	np := ui.HierNodePage{Header: hierHeader(t), Node: hierTree(t, s.hierCenters(r.Context(), m, t.Kind))}
	parent, notRoot := t.Nodes[0].ParentID.Get()
	if notRoot {
		np.Parent = ui.HierarchyNodePath(id.String(), parent.String())
	}
	if m.may(permChangeCenters) {
		hid, nid := id.String(), node.String()
		np.Add, np.Rename = ui.HierarchyNodeActPath(hid, nid, ui.HierNodeAdd), ui.HierarchyNodeActPath(hid, nid, ui.HierNodeRename)
		np.Place = ui.HierarchyPlaceFor(hid, nid, "")
		if notRoot {
			np.Move, np.Remove = ui.HierarchyNodeActPath(hid, nid, ui.HierNodeMove), ui.HierarchyNodeActPath(hid, nid, ui.HierNodeRemove)
		}
	}
	s.render(w, r, http.StatusOK, ui.HierNodeDocument(s.page(i18n.HierNodeOne, ui.HierarchiesPath, p, m), np))
}
