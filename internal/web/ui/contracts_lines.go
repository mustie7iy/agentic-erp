package ui

import (
	"strconv"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// A scheduling agreement's schedule line (ADR-0070 §6; lane scr141): its
// page, from the line number the schedule links, with the form that
// changes its delivery date or quantity (updateScheduleLine) and the one
// that deletes it (deleteScheduleLine), each at the line's version.

// The address of a schedule line's page, which its change posts to, and
// the verb its deletion posts to; the fields of its change.
const (
	ScheduleLineSegment = "lines"
	ScheduleLineDelete  = "delete"
	FieldScheduleDate   = "delivery_date"
	FieldScheduleQty    = "quantity"
	FieldScheduleUnit   = "unit" // the line's unit, which the change keeps
)

// ScheduleLinePath is a schedule line's page.
func ScheduleLinePath(contract string, line int32) string {
	return ContractPath(contract) + "/" + ScheduleLineSegment + "/" + strconv.FormatInt(int64(line), 10)
}

// ScheduleLineForm is a schedule line's page: the agreement's number and
// page, the line and its item, its version, what was typed in the change
// (the line's own values first) and what is wrong with it, and the API's
// refusal. Barred is the page of a person who may not manage contracts.
type ScheduleLineForm struct {
	Barred                   bool
	Contract, ContractPath   string
	Line, Item               int32
	Key, Description, Unit   string
	CSRF, ETag               string
	ChangeKey, DeleteKey     string
	Date, Quantity           string
	DateError, QuantityError i18n.Key
	Refusal                  *Refusal
}

// ScheduleLinePage is the page.
func ScheduleLinePage(s Shell, f ScheduleLineForm) templ.Component {
	return Screen(s, scheduleLinePage(f))
}

// scheduleLinePage fills the page: the change's form, then the deletion,
// which nothing undoes.
func scheduleLinePage(f ScheduleLineForm) templ.Component {
	title := ds.M(i18n.ScheduleLineTitle, f.Line)
	header := ds.PageHeader{Title: title, Sub: ds.M(i18n.ScheduleLineLead),
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.ContractNav), Href: ContractsPath}, {Label: ds.Raw(f.Contract), Href: f.ContractPath}, {Label: title}}}
	if f.Barred {
		return barredPage(header, i18n.ScheduleLineBarredTitle, i18n.ScheduleLineBarred)
	}
	var notice templ.Component
	if f.Refusal != nil {
		notice = RefusalMessage(*f.Refusal)
	}
	action := ScheduleLinePath(f.ContractID(), f.Line)
	item := ds.Facts{Rows: true, Items: []ds.Fact{{Label: ds.M(i18n.ContractItemNo), Value: ds.Number(strconv.FormatInt(int64(f.Item), 10))},
		{Label: ds.M(i18n.ContractItemKey), Value: ds.Code(f.Key)}, {Label: ds.M(i18n.ContractItemDescription), Value: ds.Data(f.Description)}}}
	change := ds.Form{ID: "schedule-line", Action: action, CSRF: f.CSRF,
		Hidden: append(sentHidden(f.ETag, f.ChangeKey), ds.Hidden{Name: FieldScheduleUnit, Value: f.Unit}),
		Sections: []ds.Section{{Title: ds.M(i18n.ScheduleLineWhat), Fields: []ds.Field{
			msgError(ds.Field{Kind: ds.DateField, ID: "schedule-line-date", Name: FieldScheduleDate, Label: ds.M(i18n.ContractScheduleDate),
				Help: ds.M(i18n.ScheduleLineDateHint), Value: f.Date, Required: true}, f.DateError),
			msgError(ds.Field{Kind: ds.AmountField, ID: "schedule-line-quantity", Name: FieldScheduleQty, Label: ds.M(i18n.ContractScheduleQuantity),
				Help: ds.M(i18n.ScheduleLineQuantityHint), Value: f.Quantity, Unit: f.Unit, Required: true}, f.QuantityError),
		}}},
		Actions: ds.Group(ds.Button{Label: ds.M(i18n.ScheduleLineSave), Kind: ds.Primary, Submit: true},
			ds.Button{Label: ds.M(i18n.ContractBack), Href: f.ContractPath})}
	remove := ds.ActionForm{ID: "schedule-line-delete", Action: action + "/" + ScheduleLineDelete, CSRF: f.CSRF,
		Hidden: sentHidden(f.ETag, f.DeleteKey), Title: ds.M(i18n.ScheduleLineDeleteTitle), Help: ds.M(i18n.ScheduleLineDeleteHint),
		Submit: ds.Button{Label: ds.M(i18n.ScheduleLineDeleteButton), Kind: ds.DangerKind, Attrs: templ.Attributes{"id": "schedule-line-delete-button"}}}
	return ds.DocumentPage{Header: header, Notice: notice, Body: ds.Group(ds.Card{Title: ds.M(i18n.ScheduleLineItem), Body: item},
		ds.Card{Body: change}, ds.Card{Body: remove})}
}

// ContractID is the agreement's id, the last segment of its page's path.
func (f ScheduleLineForm) ContractID() string { return f.ContractPath[len(ContractsPath)+1:] }
