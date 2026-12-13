package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// hierOpenLevels are the levels of a tree drawn unfolded: the root and the
// nodes right below it; deeper ones open when the person opens them.
const hierOpenLevels = 2

// HierPage is a hierarchy with its tree, the changes of it waiting for
// approval (or that they could not be read), the place form's address
// and the way to its changes ("" for a person who may not request one),
// and the notice of what was just done.
type HierPage struct {
	Header         HierHeader
	Root           HierNode
	Pending        []HierChangeRow
	PendingRefused bool
	Place          string
	Changes        string
	Done           i18n.Key
}

// HierDocument is one hierarchy on the document template (ADR-0085): its
// code, kind and type in the header, the changes of its tree that wait
// for approval first, then the tree as nested folds, each node with its
// centers and linked to its page.
func HierDocument(s Shell, hp HierPage) templ.Component {
	return Screen(s, hierDocument(hp))
}

// hierDocument fills the document.
func hierDocument(hp HierPage) ds.DocumentPage {
	h := hp.Header
	actions := []templ.Component{ds.Button{Label: ds.M(i18n.HierChangesOfIt), Href: hp.Changes, Icon: "history"}}
	if hp.Place != "" {
		actions = append(actions, ds.Button{Label: ds.M(i18n.HierPlaceButton), Kind: ds.Primary, Href: hp.Place, Icon: "add"})
	}
	p := ds.DocumentPage{Header: ds.PageHeader{Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.HierTitle), Href: HierarchiesPath}, {Label: ds.Raw(h.Code)}},
		Title: ds.M(i18n.HierOne), Code: h.Code, Status: hierType(h.Standard), Actions: ds.Group(actions...),
		Facts: ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.HierName), Value: ds.Data(h.Name)}, {Label: ds.M(i18n.HierKind), Value: labelMsg(h.Kind)}}}}}
	if hp.Done != "" {
		p.Notice = ds.Message{Tone: ds.Success, ID: "hier-done", Title: ds.M(i18n.InvoiceDoneTitle), Body: ds.M(hp.Done)}
	}
	var body []templ.Component
	switch {
	case hp.PendingRefused:
		body = append(body, ds.Message{Tone: ds.Warning, Title: ds.M(i18n.HierPendingTitle), Body: ds.M(i18n.HierPendingRefused)})
	case len(hp.Pending) > 0:
		body = append(body, ds.Card{Title: ds.M(i18n.HierPendingTitle), Body: ds.Group(ds.Note{Body: ds.M(i18n.HierPendingHint), Muted: true},
			hierChanges(hp.Pending, "", false))})
	}
	p.Body = ds.Group(append(body, ds.Card{Title: ds.M(i18n.HierTreeTitle), Body: ds.Group(ds.Note{Body: ds.M(i18n.HierTreeHint), Muted: true},
		hierTree([]HierNode{hp.Root}))})...)
	return p
}

// hierTree is a level of a tree as folds, one a node: its code, name and
// how many centers and nodes it holds in its summary; inside, the way to
// its page, its centers and the nodes below it.
func hierTree(nodes []HierNode) ds.Accordion {
	out := make(ds.Accordion, 0, len(nodes))
	for _, n := range nodes {
		inner := []templ.Component{ds.Button{Label: ds.M(i18n.HierNodeOpen, n.Code), Href: n.Path, Kind: ds.Subtle}}
		if len(n.Centers) > 0 {
			inner = append(inner, hierCenterList(n.Centers))
		}
		if len(n.Children) > 0 {
			inner = append(inner, hierTree(n.Children))
		}
		out = append(out, ds.Fold{Summary: ds.M(i18n.HierNodeSummary, n.Code, n.Name, len(n.Centers), len(n.Children)), Body: ds.Group(inner...),
			Open: n.Level <= hierOpenLevels})
	}
	return out
}

// hierCenterList are a node's centers, each linked to its page.
func hierCenterList(cs []HierCenter) ds.List {
	out := make(ds.List, 0, len(cs))
	for _, c := range cs {
		item := ds.ListItem{Title: hierCodeName(c.Code, c.Name), Href: c.Path}
		if c.Company != "" {
			item.Sub = ds.M(i18n.HierCenterCompany, c.Company)
		}
		out = append(out, item)
	}
	return out
}

// hierCodeName is a code with its name, the tenant's text, beside it.
func hierCodeName(code, name string) templ.Component {
	if name == "" {
		return ds.Code(code)
	}
	return ds.Group(ds.Code(code), ds.Value(" "), ds.Data(name))
}

// HierNodePage is a node with the nodes below it: its hierarchy, its
// parent's page ("" for the root), and the addresses of the forms the
// person may use ("" for one they may not, or the root's move and
// removal).
type HierNodePage struct {
	Header                           HierHeader
	Node                             HierNode
	Parent                           string
	Add, Rename, Move, Remove, Place string
}

// HierNodeDocument is one node on the document template: its code and
// name, its hierarchy and parent, the forms that request a change of it,
// its centers and the nodes below it.
func HierNodeDocument(s Shell, np HierNodePage) templ.Component {
	return Screen(s, hierNodeDocument(np))
}

// hierNodeDocument fills the document.
func hierNodeDocument(np HierNodePage) ds.DocumentPage {
	h, n := np.Header, np.Node
	facts := []ds.Fact{{Label: ds.M(i18n.HierOne), Value: ds.Link{Label: ds.Raw(h.Code), Href: h.Path, Code: true}},
		{Label: ds.M(i18n.HierName), Value: ds.Data(n.Name)}, {Label: ds.M(i18n.HierLevel), Value: number(n.Level)}}
	if np.Parent != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.HierParent), Value: ds.Link{Label: ds.M(i18n.HierParentOpen), Href: np.Parent}})
	}
	p := ds.DocumentPage{Header: ds.PageHeader{Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.HierTitle), Href: HierarchiesPath},
		{Label: ds.Raw(h.Code), Href: h.Path}, {Label: ds.Raw(n.Code)}}, Title: ds.M(i18n.HierNodeOne), Code: n.Code,
		Actions: hierNodeActions(np), Facts: ds.Facts{Items: facts}}}
	centers := ds.Table{Caption: ds.M(i18n.HierCentersTitle), Columns: columns([]i18n.Key{i18n.HierCenterCode, i18n.HierName, i18n.HierCompany}),
		Empty: ds.Empty{Icon: "organization", Title: ds.M(i18n.HierCentersNone)}, Density: "compact"}
	for _, c := range n.Centers {
		centers.Rows = append(centers.Rows, ds.Row{Href: c.Path, Cells: []templ.Component{ds.Code(c.Code), dataOrNone(c.Name), codeOrNone(c.Company)}})
	}
	var below templ.Component = ds.Note{Body: ds.M(i18n.HierBelowNone), Muted: true}
	if len(n.Children) > 0 {
		below = hierTree(n.Children)
	}
	p.Body = ds.Group(ds.Card{Title: ds.M(i18n.HierCentersTitle), Body: centers}, ds.Card{Title: ds.M(i18n.HierBelowTitle), Body: below})
	return p
}

// hierNodeActions are the node's request forms the person may use: a
// node below it first (the primary), then a center placed at it, its
// name, its place in the tree and its removal.
func hierNodeActions(np HierNodePage) templ.Component {
	var out []templ.Component
	add := func(path string, label i18n.Key, kind, icon string) {
		if path != "" {
			out = append(out, ds.Button{Label: ds.M(label), Kind: kind, Href: path, Icon: icon})
		}
	}
	add(np.Add, i18n.HierAddButton, ds.Primary, "add")
	add(np.Place, i18n.HierPlaceHere, "", "")
	add(np.Rename, i18n.HierRenameButton, "", "")
	add(np.Move, i18n.HierMoveButton, "", "")
	add(np.Remove, i18n.HierRemoveButton, "", "")
	if len(out) == 0 {
		return nil
	}
	return ds.Group(out...)
}
