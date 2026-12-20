package ui

import (
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// HierChangeList is a page of the center changes: the statuses as tabs
// (pending first), the hierarchy's or center's changes alone when the
// address names one (Filtered, Clear the list without it), the changes
// with the next page's way, the API's refusal, or that the address holds
// no valid filter.
type HierChangeList struct {
	Tabs     []StatusTab
	Filtered bool
	Clear    string
	Rows     []HierChangeRow
	More     string
	Invalid  bool
	Refusal  *Refusal
}

// CenterChanges is the center changes' list (ADR-0050 §11, ADR-0085): the
// requested creations and changes of cost and profit centers and of
// hierarchies' trees by status, the waiting ones first, each linked to
// its page and to what it changes.
func CenterChanges(s Shell, l HierChangeList) templ.Component {
	return Screen(s, centerChangesPage(l))
}

// centerChangesPage fills the list.
func centerChangesPage(l HierChangeList) ds.ListPage {
	p := ds.ListPage{Header: ds.PageHeader{Title: ds.M(i18n.HierNavChanges), Sub: ds.M(i18n.HierChangesLead),
		Tabs: statusTabs(i18n.HierChangeStatusNav, l.Tabs)}}
	switch {
	case l.Invalid:
		p.Notice = ds.Message{Tone: ds.Danger, Title: ds.M(i18n.HierChangesRefused), Body: ds.M(i18n.FilterInvalid)}
	case l.Refusal != nil:
		p.Notice = RefusalMessage(*l.Refusal)
	default:
		if l.Filtered {
			p.Notice = ds.Message{ID: "changes-filtered", Title: ds.M(i18n.HierChangesFiltered),
				Items: []ds.Link{{Label: ds.M(i18n.HierChangesUnfilter), Href: l.Clear}}}
		}
		p.Table = hierChanges(l.Rows, l.More, true)
	}
	return p
}

// hierChanges are a page of center changes, each linked to its page by
// its kind; in the changes' list (list) with what each changes and who
// asked for it, on a hierarchy's page without.
func hierChanges(rows []HierChangeRow, more string, list bool) ds.Table {
	labels := []i18n.Key{i18n.HierChangeKind, i18n.HierChangeStatus, i18n.HierReason, i18n.HierChangeCreated}
	if list {
		labels = []i18n.Key{i18n.HierChangeKind, i18n.HierChangeSubject, i18n.HierChangeStatus, i18n.HierReason, i18n.HierChangeBy,
			i18n.HierChangeCreated, i18n.HierChangeApplied}
	}
	t := ds.Table{
		Caption:    ds.M(i18n.HierNavChanges),
		Columns:    columns(labels),
		Empty:      ds.Empty{Icon: "history", Title: ds.M(i18n.HierChangesNone)},
		Pagination: ds.Pagination{Next: more},
	}
	if !list {
		t.Density = "compact"
	}
	for _, c := range rows {
		cells := []templ.Component{labelMsg(c.Kind)}
		if list {
			cells = append(cells, hierSubjects(c.Subjects))
		}
		cells = append(cells, hierChangeState(c.Status), ds.Excerpt(c.Reason))
		if list {
			cells = append(cells, principal(c.By), ds.Date(c.Created), optionalDate(c.Applied))
		} else {
			cells = append(cells, ds.Date(c.Created))
		}
		t.Rows = append(t.Rows, ds.Row{Href: c.Path, Cells: cells})
	}
	return t
}

// hierSubjects is what a change changes: each center or hierarchy by
// its kind and code, linked to its page.
func hierSubjects(ss []HierSubject) templ.Component {
	if len(ss) == 0 {
		return none
	}
	out := make([]templ.Component, 0, 2*len(ss))
	for i, s := range ss {
		if i > 0 {
			out = append(out, ds.Value(", "))
		}
		out = append(out, ds.M(s.Kind), ds.Value(" "), ds.Link{Label: ds.Raw(s.Code), Href: s.Path, Code: true})
	}
	return ds.Group(out...)
}

// hierChangeTones are the tones of a center change's statuses.
var hierChangeTones = map[i18n.Key]string{i18n.HierChangePending: ds.Warning, i18n.HierChangeApplied: ds.Success,
	i18n.HierChangeRejected: ds.Danger}

// hierChangeState is a change's status in words.
func hierChangeState(status Label) ds.Tag { return labelTag(status, hierChangeTones[status.Key]) }

// HierAsked is one field a change asks for: its name (the catalog's
// word, else the API's), and its value as the API wrote it (Text: a node
// or center by code and name where the page knows it), a yes or no
// (Yes), or none (a center taken out of an alternative hierarchy).
type HierAsked struct {
	Field Label
	Text  string
	Yes   *bool
	None  bool // out of the hierarchy (a node's parent null)
	Empty bool // none of what the field names (a move to no segment)
}

// HierChangePage is one center change: its row, what it asks for, its
// approval request ("" for a person who may not read it, or none), who
// rejected or withdrew it and when, and whether the person has just
// asked for it (Requested).
type HierChangePage struct {
	Change    HierChangeRow
	Asked     []HierAsked
	Request   string
	Decided   *time.Time
	DecidedBy Name
	Requested bool
}

// CenterChangeDocument is one center change on the document template
// (ADR-0085): its kind and status in the header with what it changes and
// its approval request, that it waits for approval, why, what it asks for
// and its history. The workspace decides nothing here: the request is
// approved or rejected in Approvals.
func CenterChangeDocument(s Shell, cp HierChangePage) templ.Component {
	return Screen(s, centerChangeDocument(cp))
}

// centerChangeDocument fills the document.
func centerChangeDocument(cp HierChangePage) ds.DocumentPage {
	c := cp.Change
	facts := []ds.Fact{{Label: ds.M(i18n.HierChangeKind), Value: labelMsg(c.Kind)}, {Label: ds.M(i18n.HierChangeSubject), Value: hierSubjects(c.Subjects)},
		{Label: ds.M(i18n.HierChangeBy), Value: principal(c.By)}, {Label: ds.M(i18n.HierChangeCreated), Value: ds.Date(c.Created)}}
	if cp.Request != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.HierChangeRequest), Value: ds.Link{Label: ds.M(i18n.HierChangeRequestOpen), Href: cp.Request}})
	}
	p := ds.DocumentPage{
		Header: ds.PageHeader{Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.HierNavChanges), Href: CenterChangesPath}, {Label: labelMsg(c.Kind)}},
			Title: ds.M(i18n.HierChangeOne), Status: hierChangeState(c.Status), Facts: ds.Facts{Items: facts}},
		Notice:   hierChangeNotice(cp),
		Timeline: hierChangeTimeline(cp),
		History:  ds.M(i18n.HierChangeHistory),
		Body: ds.Group(ds.Card{Title: ds.M(i18n.HierReason), Body: ds.Data(c.Reason)},
			ds.Card{Title: ds.M(i18n.HierChangeAsked), Body: hierAskedFacts(cp.Asked)}),
	}
	return p
}

// hierChangeNotice says the change was just asked for, or that it still
// waits for approval, with the way to its request; nothing once decided.
func hierChangeNotice(cp HierChangePage) templ.Component {
	var items []ds.Link
	if cp.Request != "" {
		items = []ds.Link{{Label: ds.M(i18n.HierChangeRequestOpen), Href: cp.Request}}
	}
	switch {
	case cp.Requested:
		return ds.Message{Tone: ds.Success, ID: "hier-requested", Title: ds.M(i18n.HierRequestedTitle), Body: ds.M(i18n.HierRequested), Items: items}
	case cp.Change.Status.Key == i18n.HierChangePending:
		return ds.Message{ID: "hier-waiting", Title: ds.M(i18n.HierWaitingTitle), Body: ds.M(i18n.HierWaiting), Items: items}
	}
	return nil
}

// hierAskedFacts are the fields the change asks for, each as the API
// wrote it.
func hierAskedFacts(asked []HierAsked) templ.Component {
	if len(asked) == 0 {
		return ds.Note{Body: ds.M(i18n.HierAskedNone), Muted: true}
	}
	facts := make([]ds.Fact, 0, len(asked))
	for _, a := range asked {
		var v templ.Component
		switch {
		case a.Yes != nil:
			v = yesNo(*a.Yes)
		case a.None:
			v = ds.M(i18n.HierAskedOutside)
		case a.Empty:
			v = ds.M(i18n.HierAskedEmpty)
		default:
			v = ds.Data(a.Text)
		}
		facts = append(facts, ds.Fact{Label: labelMsg(a.Field), Value: v})
	}
	return ds.Facts{Rows: true, Items: facts}
}

// hierChangeTimeline is the change's history: asked for, then applied,
// or rejected or withdrawn, or still waiting.
func hierChangeTimeline(cp HierChangePage) ds.Timeline {
	c := cp.Change
	asked := ds.Event{Icon: "add", Tone: ds.Info, Who: ds.Raw(c.By.Text), Agent: c.By.Agent, What: ds.M(i18n.HierEventAsked), At: c.Created}
	if last, ok := hierLastEvent(cp); ok {
		return ds.Timeline{asked, last}
	}
	return ds.Timeline{asked}
}

// hierLastEvent is what became of the change, if anything did or it
// still waits.
func hierLastEvent(cp HierChangePage) (ds.Event, bool) {
	if a := cp.Change.Applied; a != nil {
		return ds.Event{Icon: "checkmark", Tone: ds.Success, What: ds.M(i18n.HierEventApplied), At: *a}, true
	}
	if d := cp.Decided; d != nil {
		return ds.Event{Tone: ds.Danger, Who: ds.Raw(cp.DecidedBy.Text), Agent: cp.DecidedBy.Agent, What: labelMsg(cp.Change.Status), At: *d}, true
	}
	return ds.Event{Tone: "pending", What: ds.M(i18n.HierEventWaiting)}, cp.Change.Status.Key == i18n.HierChangePending
}
