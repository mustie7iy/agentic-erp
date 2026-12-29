package ui

import (
	"strconv"
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The goods issue of an intercompany stock transport order (lane scrpur;
// ADR-0082 As built S2i, ADR-0085): a page under the order.

// POIssueVerb is the page's last path segment; FieldIssueLocation an
// item's storage location in its form.
const (
	POIssueVerb        = "intercompany-goods-issue"
	FieldIssueLocation = "issue_location"
)

// PurchaseOrderIssuePath is the order's goods issue's page.
func PurchaseOrderIssuePath(id string) string {
	return PurchaseOrdersPath + "/" + id + "/" + POIssueVerb
}

// POIssueLine is an item of the order on the page: what is ordered (the
// API's) and, in the form, the storage location, the batch and the
// serial numbers, a field a number, as sent, with what is wrong with
// each.
type POIssueLine struct {
	No                          int32
	Description, Quantity, Unit string
	Location, Batch             string
	LocationError, BatchError   i18n.Key
	Serials                     []Picked
}

// POIssueForm is the form of the goods issue at the order's version,
// with its pick lists (lookups.go, ADR-0087): the supplying plant's
// storage locations, each by its own code, the batch numbers searched,
// and the serial numbers searched among those of every company the
// person may act in (the order names its supplying company by its code
// alone).
type POIssueForm struct {
	Action, CSRF, ETag, Key string
	Locations, Batches      Lookup
	Serials                 SerialPicks
}

// POIssuePage is the page (getPurchaseOrder): the order, its supplying
// plant, the goods issue's material document once posted (linked for a
// person who may read stock), the items, the form for a person who may
// post it while it is not posted, and the API's refusal. Intercompany is
// false for an order that names no supplying plant: it has no goods
// issue.
type POIssuePage struct {
	Order, Number, Plant   string
	Status                 Label
	Intercompany           bool
	Document, DocumentPath string
	Date                   *time.Time
	Lines                  []POIssueLine
	Form                   *POIssueForm
	Done                   bool
	Refusal                *Refusal
}

// POIssue is the page, on the document template.
func POIssue(s Shell, ip POIssuePage) templ.Component { return Screen(s, poIssuePage(ip)) }

// poIssuePage fills the page: the facts, then the form or the items.
func poIssuePage(ip POIssuePage) ds.DocumentPage {
	header := ds.PageHeader{Breadcrumb: poCrumbs(ip.Order, ds.M(i18n.POIssueTitle)), Title: ds.M(i18n.POIssueTitle), Code: ip.Number,
		Sub: ds.M(i18n.POIssueLead), Status: labelTag(ip.Status, poTone(ip.Status))}
	var done i18n.Key
	if ip.Done {
		done = i18n.POIssueDone
	}
	page := ds.DocumentPage{Header: header, Notice: journalNotice("po-issue-done", done, ip.Refusal)}
	if !ip.Intercompany {
		page.Body = ds.Message{ID: "po-issue-none", Tone: ds.Info, Title: ds.M(i18n.POIssueNoneTitle), Body: ds.M(i18n.POIssueNone)}
		return page
	}
	var document templ.Component = ds.M(i18n.POIssueNotPosted)
	if ip.Document != "" {
		document = ds.Group(codeLink(ip.Document, ip.DocumentPath), until(ip.Date))
	}
	page.Header.Facts = ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.StockOrderFrom), Value: party(ip.Plant)},
		{Label: ds.M(i18n.StockOrderIssueDocument), Value: document}}}
	items := ds.Table{Caption: ds.M(i18n.StockOrderItemsTitle), Density: "compact",
		Columns: columns([]i18n.Key{i18n.POItem, i18n.CatalogDescription, i18n.MovementQuantity}, i18n.MovementQuantity)}
	for _, l := range ip.Lines {
		items.Rows = append(items.Rows, ds.Row{Cells: []templ.Component{number(l.No), ds.Data(l.Description), ds.Money(l.Quantity, l.Unit)}})
	}
	body := []templ.Component{ds.Card{Title: ds.M(i18n.StockOrderItemsTitle), Body: items}}
	if f := ip.Form; f != nil {
		body = append(body, ds.Card{Body: poIssueForm(*f, ip.Lines)})
	}
	page.Body = ds.Group(body...)
	return page
}

// poIssueForm is the form: a real form posting the CSRF token, the
// order's ETag as If-Match and its own idempotency key, with each item's
// storage location from the supplying plant's list, its batch searched
// among the batch numbers and its serial numbers, a line a number
// (serialLines), in the order's item order.
func poIssueForm(f POIssueForm, lines []POIssueLine) ds.ActionForm {
	form := ds.ActionForm{ID: "po-issue", Action: f.Action, CSRF: f.CSRF, Hidden: sentHidden(f.ETag, f.Key), Title: ds.M(i18n.POIssueFormTitle),
		Help: ds.M(i18n.POIssueFormHint), Submit: ds.Button{Label: ds.M(i18n.StockOrderIssueButton), Kind: ds.Primary, Attrs: templ.Attributes{"id": "po-issue-button"}}}
	named := make([]SerialItem, 0, len(lines))
	for _, l := range lines {
		no := strconv.FormatInt(int64(l.No), 10)
		named = append(named, SerialItem{No: l.No, Name: l.Description, Serials: l.Serials})
		form.Fields = append(form.Fields,
			picked(msgError(ds.Field{ID: "po-issue-location-" + no, Name: FieldIssueLocation, Label: ds.M(i18n.POIssueLocation, l.No, l.Description), Value: l.Location,
				Required: true, Code: true, Attrs: typed("")}, l.LocationError), f.Locations.Choose(l.Location, false, "")),
			msgError(ds.Field{ID: "po-issue-batch-" + no, Name: FieldStockOrderBatch, Label: ds.M(i18n.StockOrderBatch, l.No, l.Description), Value: l.Batch, Optional: true,
				Code: true, Attrs: typed(""), Pick: f.Batches.Search("")}, l.BatchError))
	}
	form.Body, form.Also = serialLines("po-issue-serials", named, f.Serials)
	return form
}
