package ui

import (
	"strconv"
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// A purchase order's further actions (lane scrpur): an item's
// delivery-completed indicator set by hand or taken off, in the item's
// row, and the order's GR/IR clearings on a page of their own with the
// form that proposes one.

// The verb of an item's indicator under the item's address, the
// clearings' page under the order's, and the fields of both forms.
const (
	PODeliveryCompleted    = "delivery-completed"
	POClearingsVerb        = "gr-ir-clearings"
	FieldDeliveryCompleted = "delivery_completed"
	FieldClearingItems     = "po_item_nos"
)

// PurchaseOrderItemDeliveryPath is where an item's indicator is posted.
func PurchaseOrderItemDeliveryPath(order string, item int32) string {
	return PurchaseOrderPath(order) + "/items/" + strconv.FormatInt(int64(item), 10) + "/" + PODeliveryCompleted
}

// PurchaseOrderClearingsPath is an order's GR/IR clearings.
func PurchaseOrderClearingsPath(order string) string {
	return PurchaseOrderPath(order) + "/" + POClearingsVerb
}

// POItemAction is the form that sets an item delivery completed by hand
// (Complete) or takes that setting off: the order's ETag as If-Match and
// its own idempotency key.
type POItemAction struct {
	Action, CSRF, ETag, Key string
	Complete                bool
}

// poDelivery is what an item's row says of its delivery: completed by
// its receipts or by hand, in words, and the button that sets the
// indicator or takes it off, for a person offered it; the dash for an
// item still open that takes none.
func poDelivery(it POItem) templ.Component {
	var out []templ.Component
	switch {
	case it.ByHand:
		out = append(out, ds.Tag{Label: ds.M(i18n.PODeliveredByHand), Tone: ds.Success, Small: true})
	case it.Completed:
		out = append(out, ds.Tag{Label: ds.M(i18n.PODelivered), Tone: ds.Success, Small: true})
	}
	if a := it.Set; a != nil {
		label, value := i18n.PODeliveryTakeOff, "false"
		if a.Complete {
			label, value = i18n.PODeliverySet, "true"
		}
		no := strconv.FormatInt(int64(it.No), 10)
		out = append(out, ds.ActionForm{ID: "po-delivery-" + no, Action: a.Action, CSRF: a.CSRF,
			Hidden: append(sentHidden(a.ETag, a.Key), ds.Hidden{Name: FieldDeliveryCompleted, Value: value}),
			Submit: ds.Button{Label: ds.M(label), Size: "xs", Attrs: templ.Attributes{"id": "po-delivery-" + no + "-button"}}})
	}
	if out == nil {
		return ds.Dash
	}
	return ds.Group(out...)
}

// POClearingItem is a position a clearing clears: the order item, its
// quantity and balance as they stood when it was proposed, and the
// account it clears against, each the API's.
type POClearingItem struct {
	No             int32
	Quantity, Unit string
	Amount         Money
	Account        string
}

// POClearingRow is a GR/IR clearing of the order as the API answers it:
// its total is the API's sum of its items' balances, signed. Approval is
// its approval request's page, "" for a person who may not read
// approvals; Entry the number of the entry it posted.
type POClearingRow struct {
	Created, Posting time.Time
	Status           Label
	Reason, Comment  string
	Total            Money
	Items            []POClearingItem
	Entry, Approval  string
}

// POClearingForm is the form that proposes a clearing: its reason, its
// posting date and the items typed, with what is wrong with each.
type POClearingForm struct {
	Action, CSRF, Key                  string
	Reason, Date, Items                string
	ReasonError, DateError, ItemsError i18n.Key
}

// POClearingsPage is an order's GR/IR clearings (listGrIrClearings), the
// newest first: the order's page and number, a page of clearings or the
// API's refusal to list them, the form that proposes one (nil when not
// offered), what was just done and the API's refusal of it.
type POClearingsPage struct {
	Order, Number string
	Status        Label
	Rows          []POClearingRow
	More          string
	Unread        *Refusal
	Form          *POClearingForm
	Done          i18n.Key
	Refusal       *Refusal
}

// POClearings is the page, on the document template.
func POClearings(s Shell, cp POClearingsPage) templ.Component {
	return Screen(s, poClearingsPage(cp))
}

// poClearingsPage fills the page: the clearings, each with the positions
// it clears, then the form that proposes one, the page's primary action.
func poClearingsPage(cp POClearingsPage) ds.DocumentPage {
	header := ds.PageHeader{Breadcrumb: poCrumbs(cp.Order, ds.M(i18n.POClearingsTitle)), Title: ds.M(i18n.POClearingsTitle), Code: cp.Number,
		Sub: ds.M(i18n.POClearingsLead), Status: labelTag(cp.Status, poTone(cp.Status))}
	var list templ.Component
	if cp.Unread != nil {
		list = RefusalMessage(*cp.Unread)
	} else {
		list = poClearingsTable(cp)
	}
	body := []templ.Component{ds.Card{Title: ds.M(i18n.POClearingsListTitle), Body: list}}
	if f := cp.Form; f != nil {
		reason := commentField("po-clearing-reason", i18n.POClearingReason, i18n.POClearingReasonHint, f.Reason, f.ReasonError)
		reason.Required = true
		body = append(body, ds.Card{Body: ds.ActionForm{ID: "po-clearing", Action: f.Action, CSRF: f.CSRF,
			Hidden: []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}}, Title: ds.M(i18n.POClearingNewTitle), Help: ds.M(i18n.POClearingNewHint),
			Fields: []ds.Field{reason,
				msgError(ds.Field{Kind: ds.DateField, ID: "po-clearing-date", Name: FieldPostingDate, Label: ds.M(i18n.POClearingPosting),
					Help: ds.M(i18n.POClearingPostingHint), Value: f.Date, Required: true}, f.DateError),
				msgError(ds.Field{ID: "po-clearing-items", Name: FieldClearingItems, Label: ds.M(i18n.POClearingItems), Help: ds.M(i18n.POClearingItemsHint),
					Value: f.Items, Optional: true, Code: true, Attrs: typed("")}, f.ItemsError)},
			Submit: ds.Button{Label: ds.M(i18n.POClearingSubmit), Kind: ds.Primary, Attrs: templ.Attributes{"id": "po-clearing-button"}}}})
	}
	return ds.DocumentPage{Header: header, Notice: journalNotice("po-clearing-done", cp.Done, cp.Refusal), Body: ds.Group(body...)}
}

// poClearingTone is the tone of a clearing's status: posted done,
// pending still to decide, rejected stopped.
func poClearingTone(l Label) string {
	switch l.Key {
	case i18n.POClearingPosted:
		return ds.Success
	case i18n.POClearingPending:
		return ds.Warning
	case i18n.POClearingRejected:
		return ds.Danger
	default:
		return ds.Neutral
	}
}

// poClearingsTable is a page of clearings, a row for each position a
// clearing clears: its balance beside the clearing's total, both the
// API's. A reason and a decision's comment are what a person typed:
// data. The list is ordered newest first.
func poClearingsTable(cp POClearingsPage) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.POClearingsCaption), Density: "compact",
		Columns: columns([]i18n.Key{i18n.POClearingCreated, i18n.POStatus, i18n.POClearingPosting, i18n.POItem, i18n.POQuantity, i18n.POClearingBalance,
			i18n.POClearingAccount, i18n.POClearingTotal, i18n.POClearingEntry, i18n.POClearingReason, i18n.POClearingComment, i18n.POClearingApproval},
			i18n.POQuantity, i18n.POClearingBalance, i18n.POClearingTotal),
		Empty:      ds.Empty{Icon: "scales", Title: ds.M(i18n.POClearingsNone)},
		Pagination: ds.Pagination{Next: cp.More}}
	for _, r := range cp.Rows {
		approval := templ.Component(ds.Dash)
		if r.Approval != "" {
			approval = ds.Link{Label: ds.M(i18n.MatchApprovalOpen), Href: r.Approval}
		}
		items := r.Items
		if len(items) == 0 {
			items = []POClearingItem{{}}
		}
		for _, it := range items {
			item, quantity, balance := templ.Component(ds.Dash), templ.Component(ds.Dash), templ.Component(ds.Dash)
			if it.No > 0 {
				item, quantity, balance = number(it.No), ds.Money(it.Quantity, it.Unit), money(it.Amount)
			}
			t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{ds.Date(r.Created.UTC()), labelTag(r.Status, poClearingTone(r.Status)), ds.Date(r.Posting),
				item, quantity, balance, codeOrNone(it.Account), money(r.Total), codeOrNone(r.Entry), ds.Excerpt(r.Reason), ds.Excerpt(r.Comment), approval}})
		}
	}
	return t
}
