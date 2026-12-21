package ledger

import (
	"cmp"
	"context"
	"slices"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/platform/errs"
	"github.com/mustie7iy/agentic-erp/internal/platform/pagination"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// The margin levels by hierarchy node (ADR-0075 As built V164): a
// company's account groups added up per node of a profit center hierarchy,
// each node the profit centers placed at it and below it under today's
// tree (hierarchies are not time-dependent, decision P7), as the profit
// center report reads a node (reportCenters), with the company's figures
// and what the node asked for does not hold, in one statement, so the
// rows, the rest and the whole are of one database state.

// NodeStep is a step of a node's path from its hierarchy's root: the
// node's position among its siblings and its code. A page lists a
// subtree's nodes in the order of their paths (comparePaths), a tree order
// (each after its parent, siblings by position and code), so a page starts
// after a path whatever changed in the tree since.
type NodeStep struct {
	Position int32  `json:"p"`
	Code     string `json:"c"`
}

// comparePaths orders paths step by step, a node's ancestors before it,
// siblings by position and then code in byte order. Byte order, not the
// database's collation the tree is read in (which ignores '-' and '_'), so
// the order of a page and its cursor are one.
func comparePaths(a, b []NodeStep) int {
	return slices.CompareFunc(a, b, func(x, y NodeStep) int {
		return cmp.Or(cmp.Compare(x.Position, y.Position), cmp.Compare(x.Code, y.Code))
	})
}

// NodeGroupsQuery asks for the account groups of a legal entity in a range
// of periods of a fiscal year by the nodes of a profit center hierarchy:
// the node NodeID (nil: the root) and every node below it, in tree order,
// those after the path After (nil: from the first), at most Limit.
type NodeGroupsQuery struct {
	GroupsQuery
	HierarchyID uuid.UUID
	NodeID      *uuid.UUID
	After       []NodeStep
	Limit       int
}

// NodeGroupRow is a node's groups: those of the profit centers placed at
// it and below it.
type NodeGroupRow struct {
	ID         uuid.UUID
	ParentID   *uuid.UUID
	Code, Name string
	Level      int // the root's 1
	Path       []NodeStep
	Groups
}

// NodeGroups are a page of the nodes' rows with the hierarchy, the node
// asked for (Top), the company's figures and what Top does not hold of
// them (Rest: the lines without a profit center and the profit centers
// outside it), whatever the page.
type NodeGroups struct {
	Hierarchy
	Top         uuid.UUID
	Rows        []NodeGroupRow
	Whole, Rest Groups
}

// NodeGroupBalances reads the leading ledger's account groups by node of a
// profit center hierarchy. A hierarchy of the tenant's profit centers that
// does not exist, or a node not in it, is 422 request.reference_not_found;
// every node of the page has a row, with zeros when nothing is posted
// below it, and a tenant without a leading ledger has no figures. It is
// planned per call (pagination.PlanPerCall), as actuals is.
func (AssignmentBalances) NodeGroupBalances(ctx context.Context, q NodeGroupsQuery) (NodeGroups, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return NodeGroups{}, err
	}
	t, err := loadTree(ctx, tx, `h.id = $1 AND h.kind = $2`, false, q.HierarchyID, HierarchyProfitCenters)
	if err != nil {
		return NodeGroups{}, problem.Reference(err, "hierarchy_id", "profit center hierarchy", "a profit center hierarchy of the tenant")
	}
	top := t.RootID
	if q.NodeID != nil {
		if _, ok := t.nodes[*q.NodeID]; !ok {
			return NodeGroups{}, problem.ReferenceNotFound("hierarchy_node_id", "node of the hierarchy", "a node of hierarchy_id")
		}
		top = *q.NodeID
	}
	page := t.page(top, q.After, q.Limit)
	keys, centers := t.below(append([]uuid.UUID{top}, nodeIDs(page)...))
	none := figures{groups: len(q.Groups)}
	f := none
	leading, ok, err := ledgerOrLeading(ctx, tx, nil)
	if err != nil {
		return NodeGroups{}, err
	}
	if ok {
		numbers, group, revenue := groupArgs(q.Groups)
		// $1-$8 are the profit center report's (rows), $6 the centers
		// below the node asked for; $9-$11 groupFigures'; $12 and $13
		// each node and a center below it; $14 the node asked for.
		rows, _ := tx.Query(ctx, `WITH centers AS MATERIALIZED (SELECT b.center_id, a.number, sum(b.credit_lc - b.debit_lc) AS net
				FROM (`+profitCenterBalances.rows()+`) b JOIN ledger.gl_account a ON a.id = b.account_id WHERE `+incomeAccount+` GROUP BY 1, 2),
			below AS (SELECT * FROM unnest($12::uuid[], $13::uuid[]) AS m(key, center_id)),
			base AS MATERIALIZED (SELECT `+sqlWhole+` AS kind, `+noKey+` AS key, a.number, sum(u.net) AS net
					FROM (`+marginCompany+`) u JOIN ledger.gl_account a ON a.id = u.account_id WHERE `+incomeAccount+` GROUP BY a.number
				UNION ALL
				SELECT `+sqlRow+`, m.key, c.number, sum(c.net) FROM below m JOIN centers c ON c.center_id = m.center_id GROUP BY m.key, c.number),
			sets AS (SELECT * FROM base
				UNION ALL
				`+restSet(`SELECT number, net FROM base WHERE kind = `+sqlWhole, `SELECT number, net FROM base WHERE kind = `+sqlRow+` AND key = $14`)+`),
			keys AS (`+rowKeys(`SELECT DISTINCT key FROM below`)+`),
			`+groupFigures("$9", "$10", "$11"), pagination.PlanPerCall,
			q.LegalEntityID, leading, q.FiscalYear, q.PeriodFrom, q.PeriodTo, t.centersBelow(top), nil, nil, numbers, group, revenue, keys, centers, top)
		if f, err = scanFigures(rows, len(q.Groups)); err != nil {
			return NodeGroups{}, errs.Wrapf(err, "ledger: account groups by node of %s in %d", q.LegalEntityID, q.FiscalYear)
		}
	}
	out := NodeGroups{Hierarchy: t.Hierarchy, Top: top, Rows: make([]NodeGroupRow, len(page)), Whole: f.of(setWhole, uuid.Nil), Rest: f.of(setRest, uuid.Nil)}
	for i, n := range page {
		out.Rows[i] = NodeGroupRow{ID: n.ID, ParentID: n.ParentID, Code: n.Code, Name: n.Name, Level: n.Level, Path: t.path(n.ID), Groups: f.of(setRow, n.ID)}
	}
	return out, nil
}

// page is the node top and the nodes below it in the order of their paths,
// those after the path after, at most limit.
func (t tree) page(top uuid.UUID, after []NodeStep, limit int) []nodeAt {
	nodes := t.subtree(top)
	paths := make(map[uuid.UUID][]NodeStep, len(nodes))
	for _, n := range nodes {
		paths[n.ID] = t.path(n.ID)
	}
	slices.SortStableFunc(nodes, func(a, b nodeAt) int { return comparePaths(paths[a.ID], paths[b.ID]) })
	if after != nil {
		nodes = slices.DeleteFunc(nodes, func(n nodeAt) bool { return comparePaths(paths[n.ID], after) <= 0 })
	}
	return nodes[:min(limit, len(nodes))]
}

// path is a node's path from the root.
func (t tree) path(id uuid.UUID) []NodeStep {
	var out []NodeStep
	for at := &id; at != nil; at = t.nodes[*at].ParentID {
		n := t.nodes[*at]
		out = append(out, NodeStep{Position: n.Position, Code: n.Code})
	}
	slices.Reverse(out)
	return out
}

// centersBelow are the centers placed at a node and below it, never nil
// (a nil list selects every center).
func (t tree) centersBelow(id uuid.UUID) []uuid.UUID {
	out := []uuid.UUID{}
	for _, n := range t.subtree(id) {
		out = append(out, n.Centers...)
	}
	return out
}

// below pairs each node with each center placed at it or below it, once
// per node.
func (t tree) below(ids []uuid.UUID) (keys, centers []uuid.UUID) {
	seen := map[uuid.UUID]bool{}
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		for _, c := range t.centersBelow(id) {
			keys, centers = append(keys, id), append(centers, c)
		}
	}
	return keys, centers
}

// nodeIDs are the nodes' ids.
func nodeIDs(nodes []nodeAt) []uuid.UUID {
	out := make([]uuid.UUID, len(nodes))
	for i, n := range nodes {
		out[i] = n.ID
	}
	return out
}
