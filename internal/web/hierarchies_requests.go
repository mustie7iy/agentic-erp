package web

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"github.com/a-h/templ"
	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The requests of a hierarchy's tree (ADR-0050 §3, §11): a node below a
// node, a node's new name, its new parent, its removal, and a center
// placed at a node (or taken out of an alternative hierarchy). Each opens
// a center change and its approval request, which a controller decides;
// the tree changes when it is approved, not when the form is sent. So a
// sent form leads to the change's page, which says it waits for approval.
// Each is sent with the hierarchy's ETag, read with the form, as If-Match
// and with the form's own idempotency key: a resubmit replays the first
// answer. A person who may not request center changes is told so with
// 403 and nothing is read (GET and POST alike).

// hierMaxPosition is the largest position among siblings the API takes.
const hierMaxPosition = 100000

// hierVerbFields are the fields each request form sends besides its
// reason.
var hierVerbFields = map[string][]string{
	ui.HierNodeAdd:    {ui.FieldHierCode, ui.FieldHierName, ui.FieldHierPosition},
	ui.HierNodeRename: {ui.FieldHierName},
	ui.HierNodeMove:   {ui.FieldHierParent, ui.FieldHierPosition},
	ui.HierNodeRemove: nil,
	ui.HierPlace:      {ui.FieldHierCenter, ui.FieldHierNode},
}

// hierTarget is what a request form is about: the hierarchy's tree and
// ETag, and the node (uuid.Nil for the place form, which is the
// hierarchy's).
type hierTarget struct {
	tree gen.HierarchyTree
	etag string
	node uuid.UUID
}

// nodeOf is the target's node of the tree, false when the tree holds no
// such node.
func (h hierTarget) nodeOf() (gen.HierarchyNode, bool) {
	for _, n := range h.tree.Nodes {
		if n.ID == h.node {
			return n, true
		}
	}
	return gen.HierarchyNode{}, false
}

// hierBarred is a request form's page for a person who may not request
// center changes.
func hierBarred(verb string) func(ui.Shell) templ.Component {
	return func(shell ui.Shell) templ.Component {
		return ui.HierFormPage(shell, ui.HierForm{Verb: verb, Barred: true})
	}
}

// hierTargetOf reads the address's hierarchy and node for a person who may
// request center changes; ok is false when the answer is written: not
// found (a node the tree does not hold, or the root for a move or a
// removal), the barred page, or the API's refusal.
func (s *Server) hierTargetOf(w http.ResponseWriter, r *http.Request, p *person, verb string) (me, hierTarget, bool) {
	id, err := uuid.Parse(r.PathValue("id"))
	var h hierTarget
	if err == nil && verb != ui.HierPlace {
		h.node, err = uuid.Parse(r.PathValue("node"))
	}
	if err != nil {
		s.notFound(w, r)
		return me{}, h, false
	}
	m, ok := s.hierMay(w, r, p, hierBarred(verb))
	if !ok {
		return m, h, false
	}
	if h.tree, h.etag, ok = s.hierRead(w, r, p, m, id); !ok {
		return m, h, false
	}
	if verb == ui.HierPlace {
		return m, h, true
	}
	n, found := h.nodeOf()
	if !found || ((verb == ui.HierNodeMove || verb == ui.HierNodeRemove) && !n.ParentID.Set) {
		s.notFound(w, r)
		return m, h, false
	}
	return m, h, true
}

// hierForm is a request form: a rename's holds the node's name, a place's
// the node and the center the address names.
func (s *Server) hierForm(verb string) func(http.ResponseWriter, *http.Request, *person) {
	return func(w http.ResponseWriter, r *http.Request, p *person) {
		m, h, ok := s.hierTargetOf(w, r, p, verb)
		if !ok {
			return
		}
		t := hierEntry{v: map[string]string{}}
		switch verb {
		case ui.HierNodeRename:
			n, _ := h.nodeOf() // hierTargetOf found it
			t.v[ui.FieldHierName] = n.Name
		case ui.HierPlace:
			q := r.URL.Query()
			t.v[ui.FieldHierNode], t.v[ui.FieldHierCenter] = q.Get(ui.FieldHierNode), q.Get(ui.FieldHierCenter)
		}
		s.showHierForm(w, r, p, m, http.StatusOK, verb, h, t)
	}
}

// showHierForm renders the request form with status, at the tree's ETag,
// holding what was typed.
func (s *Server) showHierForm(w http.ResponseWriter, r *http.Request, p *person, m me, status int, verb string, h hierTarget, t hierEntry) {
	id := h.tree.ID.String()
	f := ui.HierForm{Verb: verb, CSRF: p.CSRF, ETag: h.etag, Key: keptOrNew(t.key), Header: hierHeader(h.tree), Back: ui.HierarchyPath(id),
		Values: t.v, Errors: t.errs, Refusal: t.refusal, Action: ui.HierarchyPlacePath(id)}
	switch verb {
	case ui.HierPlace:
		f.Nodes, f.Outside = hierNodeOptions(h.tree, uuid.Nil), !h.tree.IsStandard
		f.Centers = s.hierCenters(r.Context(), m, h.tree.Kind).active
	default:
		n, _ := h.nodeOf() // hierTargetOf found it
		f.NodeCode, f.NodeName = n.Code, n.Name
		f.Back, f.Action = ui.HierarchyNodePath(id, n.ID.String()), ui.HierarchyNodeActPath(id, n.ID.String(), verb)
		if verb == ui.HierNodeMove {
			f.Parents = hierNodeOptions(h.tree, n.ID)
		}
	}
	s.render(w, r, status, ui.HierFormPage(s.page(i18n.HierOne, ui.HierarchiesPath, p, m), f))
}

// hierNodeOptions are the tree's nodes as choices, in tree order, each
// indented by its level; without the node below and the nodes under it
// (a node is not moved below itself), none left out when below is
// uuid.Nil.
func hierNodeOptions(t gen.HierarchyTree, below uuid.UUID) []ui.Option {
	under := map[uuid.UUID]bool{}
	out := make([]ui.Option, 0, len(t.Nodes))
	for _, n := range t.Nodes {
		if parent, ok := n.ParentID.Get(); n.ID == below || (ok && under[parent]) {
			under[n.ID] = true
			continue
		}
		indent := strings.Repeat("— ", max(int(n.Level)-1, 0))
		out = append(out, ui.Option{Value: n.ID.String(), Text: indent + codeName(n.Code, n.Name)})
	}
	return out
}

// hierRequest sends the verb's request. Done, the change's page says it
// waits for approval; refused, the form is drawn again at the tree's
// ETag, as read now, saying why and keeping what was typed.
func (s *Server) hierRequest(verb string) func(http.ResponseWriter, *http.Request, *person) {
	return func(w http.ResponseWriter, r *http.Request, p *person) {
		ifMatch, key, ok := s.formFields(w, r, ui.HierarchiesPath, i18n.HierBack)
		if !ok {
			return
		}
		m, h, ok := s.hierTargetOf(w, r, p, verb)
		if !ok {
			return
		}
		t := readHierEntry(r, append([]string{ui.FieldHierReason}, hierVerbFields[verb]...)...)
		t.checkRequest(verb, h)
		if len(t.errs) > 0 {
			t.key = key
			s.showHierForm(w, r, p, m, http.StatusUnprocessableEntity, verb, h, t)
			return
		}
		res, err := s.hierSend(r.Context(), verb, h, t.v, ifMatch, key)
		if got, ok := res.(*gen.LockCostCenterOKHeaders); ok {
			http.Redirect(w, r, ui.CenterChangePath(got.Response.ID.String())+"?done=requested", http.StatusSeeOther)
			return
		}
		if prob, show := s.refusal(w, r, p, opHierWrites[verb].ID, res, err); show {
			t.refuse(prob, m, i18n.HierRequestRefused)
			s.showHierForm(w, r, p, m, int(prob.Status), verb, h, t)
		}
	}
}

// checkRequest checks what a request form sends before the API is
// called: its reason, and each of its verb's fields.
func (t *hierEntry) checkRequest(verb string, h hierTarget) {
	t.checkText(ui.FieldHierReason, hierMaxReason, i18n.HierReasonNeeded, i18n.HierReasonLong)
	switch verb {
	case ui.HierNodeAdd:
		t.checkCode()
		t.checkText(ui.FieldHierName, hierMaxName, i18n.HierNameNeeded, i18n.HierNameLong)
		t.checkPosition()
	case ui.HierNodeRename:
		t.checkText(ui.FieldHierName, hierMaxName, i18n.HierNameNeeded, i18n.HierNameLong)
	case ui.HierNodeMove:
		t.checkChoice(ui.FieldHierParent, hierNodeOptions(h.tree, h.node), false, i18n.HierParentNeeded)
		t.checkPosition()
	case ui.HierPlace:
		if _, err := uuid.Parse(t.v[ui.FieldHierCenter]); err != nil {
			t.fail(ui.FieldHierCenter, i18n.HierCenterNeeded)
		}
		t.checkChoice(ui.FieldHierNode, hierNodeOptions(h.tree, uuid.Nil), !h.tree.IsStandard, i18n.HierNodeNeeded)
	}
}

// checkPosition checks an optional position among siblings.
func (t *hierEntry) checkPosition() {
	v := t.v[ui.FieldHierPosition]
	if v == "" {
		return
	}
	if n, err := strconv.Atoi(v); err != nil || n < 0 || n > hierMaxPosition {
		t.fail(ui.FieldHierPosition, i18n.HierPositionInvalid)
	}
}

// checkChoice checks that a node chosen is one of the choices, or none
// (out of an alternative hierarchy) where outside allows it.
func (t *hierEntry) checkChoice(field string, choices []ui.Option, outside bool, needed i18n.Key) {
	v := t.v[field]
	if outside && v == ui.HierOutside {
		return
	}
	for _, o := range choices {
		if o.Value == v {
			return
		}
	}
	t.fail(field, needed)
}

// hierSend sends the verb's request with the values checked.
func (s *Server) hierSend(ctx context.Context, verb string, h hierTarget, v map[string]string, ifMatch, key string) (any, error) {
	id, reason := h.tree.ID, v[ui.FieldHierReason]
	position := gen.OptInt32{}
	if n, err := strconv.ParseInt(v[ui.FieldHierPosition], 10, 32); err == nil {
		position = gen.NewOptInt32(int32(n))
	}
	switch verb {
	case ui.HierNodeAdd:
		return s.API.AddHierarchyNode(ctx, &gen.HierarchyNodeAdd{Code: v[ui.FieldHierCode], Name: v[ui.FieldHierName], Position: position, Reason: reason},
			gen.AddHierarchyNodeParams{ID: id, NodeID: h.node, IfMatch: ifMatch, IdempotencyKey: key})
	case ui.HierNodeRename:
		return s.API.RenameHierarchyNode(ctx, &gen.HierarchyNodeRename{Name: v[ui.FieldHierName], Reason: reason},
			gen.RenameHierarchyNodeParams{ID: id, NodeID: h.node, IfMatch: ifMatch, IdempotencyKey: key})
	case ui.HierNodeMove:
		parent, _ := uuid.Parse(v[ui.FieldHierParent]) // checkRequest found it among the tree's nodes
		return s.API.MoveHierarchyNode(ctx, &gen.HierarchyNodeMove{ParentID: parent, Position: position, Reason: reason},
			gen.MoveHierarchyNodeParams{ID: id, NodeID: h.node, IfMatch: ifMatch, IdempotencyKey: key})
	case ui.HierNodeRemove:
		return s.API.RemoveHierarchyNode(ctx, &gen.HierarchyNodeRemove{Reason: reason},
			gen.RemoveHierarchyNodeParams{ID: id, NodeID: h.node, IfMatch: ifMatch, IdempotencyKey: key})
	}
	node := gen.NilUUID{Null: true}
	if n, err := uuid.Parse(v[ui.FieldHierNode]); err == nil {
		node = gen.NewNilUUID(n)
	}
	center, _ := uuid.Parse(v[ui.FieldHierCenter]) // checkRequest parsed it
	return s.API.PlaceInHierarchy(ctx, &gen.HierarchyPlace{CenterID: center, NodeID: node, Reason: reason},
		gen.PlaceInHierarchyParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
}
