package web

import (
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// Standard and alternative hierarchies of cost and profit centers, their
// nodes, and the center changes that wait in Approvals (batch 121, lane
// hierarchies; ADR-0050 §3 and §11, ADR-0085). The center change's page is
// this lane's: the centers' pages link to it by ui.CenterChangePath. This
// file is the lane's routes, its inventory and the hierarchies' list; a
// hierarchy's and a node's pages are in hierarchies_tree.go, the request
// forms in hierarchies_forms.go and hierarchies_requests.go, the center
// changes' list and page in hierarchies_changes.go. routes.go and
// operations.go already call both and need no further change.
//
// A hierarchy is created at once (it changes no center); every change of
// its tree, and every placing of a center in it, is a center change that
// waits for a controller's approval: the pages say so and link the
// change, never show it as done.

// hierPageSize is a page of the lists; hierMaxPage the API's largest
// page, which a lookup of the hierarchies or the centers reads once.
const (
	hierPageSize = 25
	hierMaxPage  = 500
)

// The lane's reads, each hidden by its operation's x-permission
// (ledger.cost_center.read for all of them).
var (
	opHierList         = Operation{ID: "listHierarchies", HiddenBy: permReadCenters}
	opHier             = Operation{ID: "getHierarchy", HiddenBy: permReadCenters}
	opHierNode         = Operation{ID: "getHierarchyNode", HiddenBy: permReadCenters}
	opHierChanges      = Operation{ID: "listCenterChanges", HiddenBy: permReadCenters}
	opHierChange       = Operation{ID: "getCenterChange", HiddenBy: permReadCenters}
	opHierCostCenters  = Operation{ID: "listCostCenters", HiddenBy: permReadCenters}
	opHierProfitCtrs   = Operation{ID: "listProfitCenters", HiddenBy: permReadCenters}
	opHierCostCenter   = Operation{ID: "getCostCenter", HiddenBy: permReadCenters}
	opHierProfitCenter = Operation{ID: "getProfitCenter", HiddenBy: permReadCenters}
	// opHierTreePage are a hierarchy's page's reads: its tree, the changes
	// of it waiting, and the centers of its kind by code (one of the two
	// lists) with their companies; a node's page reads its subtree alone.
	opHierTreePage = []Operation{opMe, opHier, opHierChanges, opHierCostCenters, opHierProfitCtrs, opCompanies}
	opHierNodePage = []Operation{opMe, opHierNode, opHierCostCenters, opHierProfitCtrs, opCompanies}
	// opHierForm are a node request form's reads: the tree, its ETag and
	// the nodes a moved node may go below; opHierPlaceForm the place
	// form's, with the centers of the kind to choose from.
	opHierForm      = []Operation{opMe, opHier}
	opHierPlaceForm = []Operation{opMe, opHier, opHierCostCenters, opHierProfitCtrs, opCompanies}
	// opHierWrites are the requests by the form's verb, each opening a
	// center change (none of them x-agent: false).
	opHierWrites = map[string]Operation{
		ui.HierNodeAdd:    {ID: "addHierarchyNode", HiddenBy: permChangeCenters},
		ui.HierNodeRename: {ID: "renameHierarchyNode", HiddenBy: permChangeCenters},
		ui.HierNodeMove:   {ID: "moveHierarchyNode", HiddenBy: permChangeCenters},
		ui.HierNodeRemove: {ID: "removeHierarchyNode", HiddenBy: permChangeCenters},
		ui.HierPlace:      {ID: "placeInHierarchy", HiddenBy: permChangeCenters},
	}
)

// hierarchyRoutes routes the lane's pages; routes.go's screenRoutes calls it.
// The new hierarchy's literal segment wins over a hierarchy's id.
func (s *Server) hierarchyRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.HierarchiesPath, s.signedIn(s.hierList))
	route("GET "+ui.NewHierarchyPath, s.signedIn(s.hierNew))
	route("POST "+ui.NewHierarchyPath, s.signedIn(s.csrf(s.hierCreate)))
	route("GET "+ui.HierarchiesPath+"/{id}", s.signedIn(s.hierDocument))
	route("GET "+ui.HierarchiesPath+"/{id}/nodes/{node}", s.signedIn(s.hierNodeDocument))
	for verb := range opHierWrites {
		route("GET "+hierFormPattern(verb), s.signedIn(s.hierForm(verb)))
		route("POST "+hierFormPattern(verb), s.signedIn(s.csrf(s.hierRequest(verb))))
	}
	route("GET "+ui.CenterChangesPath, s.signedIn(s.hierChangeList))
	route("GET "+ui.CenterChangesPath+"/{id}", s.signedIn(s.hierChangeDocument))
}

// hierFormPattern is a request form's route pattern: the place form's
// under the hierarchy, a node's under the node.
func hierFormPattern(verb string) string {
	if verb == ui.HierPlace {
		return ui.HierarchiesPath + "/{id}/" + verb
	}
	return ui.HierarchiesPath + "/{id}/nodes/{node}/" + verb
}

// hierScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract. A request's
// POST reads the tree again: its nodes check what was sent and draw the
// form again on a refusal.
var hierScreens = func() map[string][]Operation {
	screens := map[string][]Operation{
		"GET /hierarchies":                   {opMe, opHierList},
		"GET /hierarchies/new":               {opMe},
		"POST /hierarchies/new":              {{ID: "createHierarchy", HiddenBy: permChangeCenters}, opMe},
		"GET /hierarchies/{id}":              opHierTreePage,
		"GET /hierarchies/{id}/nodes/{node}": opHierNodePage,
		"GET /center-changes":                {opMe, opHierChanges, opNames, opHierCostCenters, opHierProfitCtrs, opHierList},
		"GET /center-changes/{id}":           {opMe, opHierChange, opNames, opHierCostCenter, opHierProfitCenter, opHier, opProfitCtrSegment, opCompanies},
	}
	for verb, op := range opHierWrites {
		reads := opHierForm
		if verb == ui.HierPlace {
			reads = opHierPlaceForm
		}
		screens["GET "+hierFormPattern(verb)] = reads
		screens["POST "+hierFormPattern(verb)] = slices.Concat([]Operation{op}, reads)
	}
	return screens
}()

// The words of the lane's open enumerations: a hierarchy's kind, and the
// list's tabs (every kind first).
var (
	hierKinds = map[string]i18n.Key{"cost_center": i18n.HierKindCost, "profit_center": i18n.HierKindProfit}
	hierTabs  = []string{"", "cost_center", "profit_center"}
)

// hierCodeForm is a hierarchy's or a node's code as the contract bounds
// it (SAP's set names).
var hierCodeForm = regexp.MustCompile(`^[0-9A-Z_-]{1,24}$`)

// hierList is the hierarchies' list (listHierarchies), by code, of a kind
// (the tabs), standard or alternative, or the one of a code.
func (s *Server) hierList(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	q := r.URL.Query()
	l := ui.HierList{Tabs: hierKindTabs(q), Kind: q.Get(ui.FieldHierKind), Code: strings.TrimSpace(q.Get(ui.FieldHierCode)),
		Standard: q.Get(ui.FieldHierStandard), New: m.may(permChangeCenters)}
	status := http.StatusOK
	if params, valid := hierListParams(q); !valid {
		l.Invalid, status = true, http.StatusBadRequest
	} else {
		res, err := s.API.ListHierarchies(r.Context(), params)
		page, ok := res.(*gen.HierarchyPage)
		if !ok {
			prob, show := s.refusal(w, r, p, "listHierarchies", res, err)
			if !show {
				return
			}
			l.Refusal, status = explainIn(i18n.HierProblems, i18n.HierRefused, prob, m), int(prob.Status)
		} else {
			for _, h := range page.Items {
				l.Rows = append(l.Rows, ui.HierRow{Path: ui.HierarchyPath(h.ID.String()), Code: h.Code, Name: h.Name, Kind: labelOf(hierKinds, h.Kind),
					Standard: h.IsStandard, Updated: h.UpdatedAt})
			}
			l.More = nextList(ui.HierarchiesFor, q, page.NextPageToken)
		}
	}
	s.render(w, r, status, ui.Hierarchies(s.page(i18n.HierTitle, ui.HierarchiesPath, p, m), l))
}

// hierKindTabs are the kinds of hierarchy, every kind first, each keeping
// the other filters.
func hierKindTabs(q url.Values) []ui.StatusTab {
	tabs := make([]ui.StatusTab, 0, len(hierTabs))
	for _, k := range hierTabs {
		label := hierKinds[k]
		if k == "" {
			label = i18n.HierKindAll
		}
		tabs = append(tabs, ui.StatusTab{Label: label, Path: ui.HierarchiesFor(with(without(q, ui.FieldPage), ui.FieldHierKind, k)),
			Current: q.Get(ui.FieldHierKind) == k})
	}
	return tabs
}

// hierListParams are the API's filters the query asks for, by code, and
// whether each is of the form the contract takes.
func hierListParams(q url.Values) (gen.ListHierarchiesParams, bool) {
	params := gen.ListHierarchiesParams{PageSize: gen.NewOptInt32(hierPageSize), OrderBy: gen.NewOptString("code")}
	code := strings.ToUpper(strings.TrimSpace(q.Get(ui.FieldHierCode)))
	setString(&params.Code, code)
	setString(&params.Kind, q.Get(ui.FieldHierKind))
	setString(&params.PageToken, q.Get(ui.FieldPage))
	valid := (code == "" || hierCodeForm.MatchString(code)) && len(q.Get(ui.FieldHierKind)) <= 20
	switch q.Get(ui.FieldHierStandard) {
	case "":
	case "true":
		params.IsStandard = gen.NewOptBool(true)
	case "false":
		params.IsStandard = gen.NewOptBool(false)
	default:
		valid = false
	}
	return params, valid
}
