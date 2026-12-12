package ui

import (
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// A purchase order's changes: the list, a change with its approval, its form, its submission and cancellation (batch 118, lane orderchanges; ADR-0085): the lane's views, each a
// Go function that fills a ds page template inside Screen (README.md).
// The texts are the i18n keys that begin with POChange.

// The changes' paths are purchaseorders.go's (PurchaseOrderChangesPath,
// NewPurchaseOrderChangePath, PurchaseOrderChangePath), where an order's
// page links to them. The pages under a change are the segment after its
// id in their routes' patterns: its form while it is a draft, its
// submission and its cancellation.
const (
	POChangeEditSegment   = "edit"
	POChangeSubmitSegment = "submit"
	POChangeCancelSegment = "cancel"
)

// POChangeEditPath is the form that changes a drafted change.
func POChangeEditPath(order, change string) string {
	return PurchaseOrderChangePath(order, change) + "/" + POChangeEditSegment
}

// POChangeOrder is the order a page of its changes is under: its id and
// its document number, the breadcrumb back to it.
type POChangeOrder struct{ ID, Number string }

// POChangeRow is a change in its order's list.
type POChangeRow struct {
	Path          string
	Reason        string // what a person typed: data
	Status        Label
	Base          int32
	Revision      *int32 // the revision it made, once applied
	Before, After Money
	By            Name
	At            time.Time
}

// POChangeList is the list of an order's changes; New is the form's
// path where the person may propose one and the order takes one, and
// Unreleased says the order takes none.
type POChangeList struct {
	Order      POChangeOrder
	Rows       []POChangeRow
	More       string
	New        string
	Unreleased bool
	Refusal    *Refusal
}

// POChangeValues are an item's values as the order or a change holds
// them; Account is its account by number and name, "" when it could not
// be named.
type POChangeValues struct {
	Description    string
	Quantity, Unit string
	Price          Money
	Per            int32
	TaxCode        string
	Delivery       *time.Time
	Account        string
}

// POChangeItem is an item by its number: as the order reads now and as
// the change reads, nil where one does not hold it.
type POChangeItem struct {
	No          int
	Now, Change *POChangeValues
}

// POChangeAction is one of the person's decisions on a drafted change: a
// form at the change's version with its own idempotency key.
type POChangeAction struct{ Action, CSRF, ETag, Key string }

// POChangePage is one change: what it holds beside the order as it reads
// now, the approval request it waits for or was decided on (its path,
// for a person who may read it), and a draft's decisions.
type POChangePage struct {
	Order                 POChangeOrder
	Reason                string
	Status                Label
	Base                  int32
	Revision              *int32
	OrderRevision         int32
	Before, After         Money
	By                    Name
	At                    time.Time
	OrderDate, OrderDateN time.Time // the change's and the order's now
	Term, TermN           string
	Items                 []POChangeItem
	Approval              string
	Edit                  string
	Submit, Cancel        *POChangeAction
	Done                  i18n.Key
	Refusal               *Refusal
}

// poChangeCrumbs are the breadcrumb of a page under an order's changes:
// the orders, the order by its number, its changes, then the page's own.
func poChangeCrumbs(o POChangeOrder, rest ...ds.Crumb) ds.Breadcrumb {
	return append(ds.Breadcrumb{{Label: ds.M(i18n.PONav), Href: PurchaseOrdersPath}, {Label: ds.Raw(o.Number), Href: PurchaseOrderPath(o.ID)}}, rest...)
}

// poChangeTones are the tones of the statuses that have one: one
// waiting a warning, applied a success, rejected a danger.
var poChangeTones = map[i18n.Key]string{i18n.POChangeStatusPending: ds.Warning, i18n.POChangeStatusApplied: ds.Success, i18n.POChangeStatusRejected: ds.Danger}

// poChangeStatus is a change's status in words with its tone, a draft's
// and a cancelled one's neutral; a status the workspace does not know as
// it is.
func poChangeStatus(l Label) ds.Tag { return labelTag(l, poChangeTones[l.Key]) }

// poChangeRevision is the revision a change made, or the dash while it
// made none.
func poChangeRevision(r *int32) templ.Component {
	if r == nil {
		return none
	}
	return number(*r)
}

// POChanges is the list of an order's changes on the list template, the
// newest first, each linked to its page.
func POChanges(s Shell, l POChangeList) templ.Component {
	p := ds.ListPage{Header: ds.PageHeader{
		Breadcrumb: poChangeCrumbs(l.Order, ds.Crumb{Label: ds.M(i18n.POChangeNav)}),
		Title:      ds.M(i18n.POChangeListTitle), Code: l.Order.Number, Sub: ds.M(i18n.POChangeListLead)}}
	if l.New != "" {
		p.Header.Actions = ds.Button{Label: ds.M(i18n.POChangeNew), Kind: ds.Primary, Icon: "add", Href: l.New}
	}
	switch {
	case l.Refusal != nil:
		p.Notice = RefusalMessage(*l.Refusal)
		return Screen(s, p)
	case l.Unreleased:
		p.Notice = ds.Message{ID: "pochange-unreleased", Body: ds.M(i18n.POChangeNotReleased)}
	}
	labels := []i18n.Key{i18n.POChangeColReason, i18n.POChangeColStatus, i18n.POChangeColBase, i18n.POChangeColRevision, i18n.POChangeColBefore,
		i18n.POChangeColAfter, i18n.POChangeColBy, i18n.POChangeColAt}
	p.Table = ds.Table{Caption: ds.M(i18n.POChangeListCaption), Columns: columns(labels, i18n.POChangeColBefore, i18n.POChangeColAfter),
		Empty: ds.Empty{Icon: "document-search", Title: ds.M(i18n.POChangeListEmpty)}, Pagination: ds.Pagination{Next: l.More}}
	for _, r := range l.Rows {
		p.Table.Rows = append(p.Table.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{ds.Excerpt(r.Reason), poChangeStatus(r.Status), number(r.Base),
			poChangeRevision(r.Revision), money(r.Before), money(r.After), principal(r.By), ds.Date(r.At.UTC())}})
	}
	return Screen(s, p)
}

// POChange is one change on the document template: its reason and
// totals as the API gives them, its values beside the order's as it
// reads now, and a draft's decisions.
func POChange(s Shell, c POChangePage) templ.Component {
	facts := []ds.Fact{{Label: ds.M(i18n.POChangeColBefore), Value: money(c.Before)}, {Label: ds.M(i18n.POChangeColAfter), Value: money(c.After)},
		{Label: ds.M(i18n.POChangeColBase), Value: number(c.Base)}}
	if c.Revision != nil {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.POChangeColRevision), Value: number(*c.Revision)})
	}
	facts = append(facts, ds.Fact{Label: ds.M(i18n.POChangeColBy), Value: principal(c.By)}, ds.Fact{Label: ds.M(i18n.POChangeColAt), Value: ds.Date(c.At.UTC())})
	if c.Approval != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.POChangeApproval), Value: ds.Link{Label: ds.M(i18n.POChangeApprovalOpen), Href: c.Approval}})
	}
	header := ds.PageHeader{
		Breadcrumb: poChangeCrumbs(c.Order, ds.Crumb{Label: ds.M(i18n.POChangeNav), Href: PurchaseOrderChangesPath(c.Order.ID)}, ds.Crumb{Label: ds.M(i18n.POChangeTitle)}),
		Title:      ds.M(i18n.POChangeTitle), Code: c.Order.Number, Status: poChangeStatus(c.Status), Facts: ds.Facts{Items: facts}}
	if c.Edit != "" {
		header.Actions = ds.Button{Label: ds.M(i18n.POChangeEdit), Icon: "edit", Href: c.Edit}
	}
	body := []templ.Component{
		ds.Card{Title: ds.M(i18n.POChangeColReason), Body: ds.Data(c.Reason)},
		ds.Card{Title: ds.M(i18n.POChangeCompareTitle), Body: ds.Group(poChangeHeaderTable(c), ds.Note{Body: ds.M(i18n.POChangeCompareNote, c.OrderRevision), Muted: true})},
		ds.Card{Title: ds.M(i18n.POChangeItemsTitle), Body: poChangeItems(c.Items)},
	}
	if c.Submit != nil {
		body = append(body, ds.Card{Body: ds.ActionForm{ID: "pochange-submit", Action: c.Submit.Action, CSRF: c.Submit.CSRF, Hidden: sentHidden(c.Submit.ETag, c.Submit.Key),
			Title: ds.M(i18n.POChangeSubmitTitle), Help: ds.M(i18n.POChangeSubmitHint), Submit: ds.Button{Label: ds.M(i18n.POChangeSubmit), Kind: ds.Primary}}})
	}
	if c.Cancel != nil {
		body = append(body, ds.Card{Body: ds.ActionForm{ID: "pochange-cancel", Action: c.Cancel.Action, CSRF: c.Cancel.CSRF, Hidden: sentHidden(c.Cancel.ETag, c.Cancel.Key),
			Title: ds.M(i18n.POChangeCancelTitle), Help: ds.M(i18n.POChangeCancelHint), Submit: ds.Button{Label: ds.M(i18n.POChangeCancel), Kind: ds.DangerKind}}})
	}
	return Screen(s, ds.DocumentPage{Header: header, Notice: journalNotice("pochange-done", c.Done, c.Refusal), Body: ds.Group(body...)})
}

// poChangeHeaderTable are the header fields a change holds, each beside
// the order's now. Neither is compared: the API gives the new values
// alone.
func poChangeHeaderTable(c POChangePage) ds.Table {
	return ds.Table{Caption: ds.M(i18n.POChangeCompareTitle), Density: "compact",
		Columns: columns([]i18n.Key{i18n.POChangeField, i18n.POChangeNow, i18n.POChangeThis}),
		Rows: []ds.Row{
			{Cells: []templ.Component{ds.M(i18n.POChangeOrderDate), ds.Date(c.OrderDateN), ds.Date(c.OrderDate)}},
			{Cells: []templ.Component{ds.M(i18n.POChangeTerm), code(c.TermN), code(c.Term)}},
		}}
}

// poChangeItems are the items, two rows each: as the order reads now,
// then as the change reads; a side that does not hold the item says so.
func poChangeItems(items []POChangeItem) ds.Table {
	labels := []i18n.Key{i18n.POChangeItem, i18n.POChangeVersion, i18n.POChangeDescription, i18n.POChangeQuantity, i18n.POChangePrice, i18n.POChangePer,
		i18n.POChangeTaxCode, i18n.POChangeDelivery, i18n.POChangeAccount}
	t := ds.Table{Caption: ds.M(i18n.POChangeItemsCaption), Density: "compact",
		Columns: columns(labels, i18n.POChangeQuantity, i18n.POChangePrice, i18n.POChangePer)}
	for _, it := range items {
		t.Rows = append(t.Rows, poChangeItemRow(it.No, i18n.POChangeNow, i18n.POChangeNotInOrder, it.Now),
			poChangeItemRow(it.No, i18n.POChangeThis, i18n.POChangeNotInChange, it.Change))
	}
	return t
}

// poChangeItemRow is an item on one side, or that the side has none.
func poChangeItemRow(no int, side, absent i18n.Key, v *POChangeValues) ds.Row {
	if v == nil {
		return ds.Row{Cells: []templ.Component{number(no), ds.M(side), ds.M(absent), none, none, none, none, none, none}}
	}
	return ds.Row{Cells: []templ.Component{number(no), ds.M(side), ds.Data(v.Description), ds.Money(v.Quantity, v.Unit), money(v.Price), number(v.Per),
		codeOrNone(v.TaxCode), optionalDate(v.Delivery), ds.OrDash(v.Account)}}
}
