package ui

import (
	"strconv"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// Contracts is the purchasing contracts' list (batch 118) on the list
// template (ADR-0085): contracts and scheduling agreements by status as
// tabs, of a company and a kind or of every one, each linked to its page,
// with the way to a new one.
func Contracts(s Shell, l ContractList) templ.Component {
	return Screen(s, contractsPage(l))
}

// contractsPage fills the list. The new contract is the page's primary
// action, for a person who may manage contracts.
func contractsPage(l ContractList) ds.ListPage {
	header := ds.PageHeader{Title: ds.M(i18n.ContractTitle), Sub: ds.M(i18n.ContractLead), Tabs: statusTabs(i18n.ContractStatusNav, l.Tabs)}
	if l.New != "" {
		header.Actions = ds.Button{Label: ds.M(i18n.ContractNew), Kind: ds.Primary, Icon: "add", Href: l.New}
	}
	bar := companyFilter(ContractsPath, "contracts-company", l.Companies, []ds.Hidden{{Name: FieldStatus, Value: l.Status}})
	bar.Fields = append(bar.Fields, ds.Field{Kind: ds.SelectField, ID: "contracts-kind", Name: FieldContractKind, Label: ds.M(i18n.ContractKind),
		Options: labelOptions(i18n.ContractKindAll, l.Kinds)})
	p := ds.ListPage{Header: header, Filters: bar}
	switch {
	case l.Invalid:
		p.Notice = ds.Message{Tone: ds.Danger, Title: ds.M(i18n.ContractRefusedTitle), Body: ds.M(i18n.FilterInvalid)}
	case l.Refusal != nil:
		p.Notice = RefusalMessage(*l.Refusal)
	default:
		p.Table = contractsTable(l)
	}
	return p
}

// contractsTable is a page of contracts. The target and the value
// released to orders are the API's figures, side by side: the workspace
// subtracts nothing. A supplier's name is another party's: data.
func contractsTable(l ContractList) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.ContractListLabel),
		Columns: columns([]i18n.Key{i18n.ContractNumber, i18n.ContractKind, i18n.ContractSupplier, i18n.InvoiceCompany, i18n.ContractValidFrom,
			i18n.ContractValidTo, i18n.ContractTarget, i18n.ContractConsumed, i18n.ContractStatus}, i18n.ContractTarget, i18n.ContractConsumed),
		Empty:      ds.Empty{Icon: "signature", Title: ds.M(i18n.ContractEmpty)},
		Pagination: ds.Pagination{Next: l.More},
	}
	for _, r := range l.Rows {
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{
			ds.Code(r.Number), labelMsg(r.Kind), party(r.Supplier), party(r.Company), ds.Date(r.From), ds.Date(r.To), money(r.Target), money(r.Consumed),
			contractStatus(r.Status),
		}})
	}
	return t
}

// contractTones are the tones of the statuses that have one: an active
// contract good, an expired one a warning, a terminated one stopped.
var contractTones = map[i18n.Key]string{i18n.ContractStatusActive: ds.Success, i18n.ContractStatusExpired: ds.Warning, i18n.ContractStatusTerminated: ds.Danger}

// contractStatus is a contract's status in words, a draft and a cancelled
// one neutral; a status the workspace does not know, as it is.
func contractStatus(l Label) ds.Tag {
	tone, ok := contractTones[l.Key]
	if !ok {
		tone = ds.Neutral
	}
	return labelTag(l, tone)
}

// Contract is one contract or scheduling agreement on the document
// template: its figures, its items, a scheduling agreement's delivery
// schedule with each line's call-off, and the person's decisions on it.
func Contract(s Shell, cp ContractPage) templ.Component {
	return Screen(s, contractDocument(cp))
}

// contractDocument fills the document: what was done or refused, the
// header with the validity and the two figures the API gives, the links
// to what the contract belongs to, its items, its schedule, then the
// decisions.
func contractDocument(cp ContractPage) ds.DocumentPage {
	header := []ds.Fact{{Label: ds.M(i18n.ContractValidFrom), Value: ds.Date(cp.From)}, {Label: ds.M(i18n.ContractValidTo), Value: ds.Date(cp.To)},
		{Label: ds.M(i18n.ContractTarget), Value: money(cp.Target)}, {Label: ds.M(i18n.ContractConsumed), Value: money(cp.Consumed)}}
	if cp.Company != "" {
		header = append([]ds.Fact{{Label: ds.M(i18n.InvoiceCompany), Value: ds.Raw(cp.Company)}}, header...)
	}
	body := []templ.Component{ds.Card{Title: ds.M(i18n.ContractFactsTitle), Body: contractFacts(cp)},
		ds.Card{Title: ds.M(i18n.ContractItemsTitle), Body: contractItems(cp.Items)}}
	if cp.Scheduling {
		body = append(body, ds.Card{Title: ds.M(i18n.ContractScheduleTitle), Body: contractSchedule(cp)})
	}
	head := ds.PageHeader{
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.ContractTitle), Href: ContractsPath}, {Label: ds.M(i18n.ContractDocTitle)}},
		Title:      labelMsg(cp.Kind), Code: cp.Number, Status: contractStatus(cp.Status), Sub: ds.Raw(cp.Supplier), Facts: ds.Facts{Items: header},
	}
	if cp.Edit != "" {
		head.Actions = ds.Button{Label: ds.M(i18n.ContractEditLink), Icon: "edit", Href: cp.Edit}
	}
	return ds.DocumentPage{Header: head, Notice: journalNotice("contract-done", cp.Done, cp.Refusal),
		Body: ds.Group(append(body, contractActions(cp)...)...)}
}

// contractFacts are the rest of a contract's summary: its supplier,
// linked to its page for a person who may read suppliers, the contract it
// renews and the one renewing it, the request for quotation whose award
// created it, and the day its expiry was announced.
func contractFacts(cp ContractPage) ds.Facts {
	supplier := party(cp.Supplier)
	if cp.SupplierPath != "" {
		supplier = ds.DataLink{Text: cp.Supplier, Href: cp.SupplierPath}
	}
	facts := []ds.Fact{{Label: ds.M(i18n.ContractSupplier), Value: supplier}, {Label: ds.M(i18n.ContractKind), Value: labelMsg(cp.Kind)}}
	for _, l := range []struct {
		label, text i18n.Key
		path        string
	}{{i18n.ContractRenewalOf, i18n.ContractShowContract, cp.RenewalOf}, {i18n.ContractRenewedBy, i18n.ContractShowContract, cp.RenewedBy}} {
		if l.path != "" {
			facts = append(facts, ds.Fact{Label: ds.M(l.label), Value: ds.Link{Label: ds.M(l.text), Href: l.path}})
		}
	}
	switch {
	case cp.Rfq != "":
		facts = append(facts, ds.Fact{Label: ds.M(i18n.ContractRfq), Value: ds.Link{Label: ds.Raw(cp.RfqNumber), Href: cp.Rfq, Code: true}})
	case cp.RfqNumber != "":
		facts = append(facts, ds.Fact{Label: ds.M(i18n.ContractRfq), Value: ds.Code(cp.RfqNumber)})
	}
	if cp.ExpiryAlerted != nil {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.ContractExpiryAlerted), Value: ds.Date(*cp.ExpiryAlerted)})
	}
	return ds.Facts{Rows: true, Items: facts}
}

// contractItems are a contract's items. A material key and a description
// are what a person typed: data.
func contractItems(items []ContractItemRow) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.ContractItemsTitle), Density: "compact",
		Columns: columns([]i18n.Key{i18n.ContractItemNo, i18n.ContractItemKey, i18n.ContractItemDescription, i18n.ContractItemPrice, i18n.ContractItemPer,
			i18n.ContractItemUnit, i18n.ContractItemAccount}, i18n.ContractItemPrice, i18n.ContractItemPer),
		Empty: ds.Note{Body: ds.M(i18n.ContractItemsNone), Muted: true}}
	for _, it := range items {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{number(it.No), ds.Code(it.Key), ds.Data(it.Description), money(it.Price), number(it.Per),
			ds.Code(it.Unit), code(it.Account)}})
	}
	return t
}

// contractSchedule is a scheduling agreement's delivery schedule: the
// API's refusal in its place, or its lines by delivery date, each with
// the order it was called off as or the form that calls it off. A line's
// value is the API's.
func contractSchedule(cp ContractPage) templ.Component {
	if cp.ScheduleRefusal != nil {
		return RefusalMessage(*cp.ScheduleRefusal)
	}
	t := ds.Table{Caption: ds.M(i18n.ContractScheduleTitle), Density: "compact",
		Columns: columns([]i18n.Key{i18n.ContractScheduleLine, i18n.ContractItemNo, i18n.ContractItemKey, i18n.ContractItemDescription,
			i18n.ContractScheduleDate, i18n.ContractScheduleQuantity, i18n.ContractItemUnit, i18n.ContractScheduleAmount, i18n.ContractStatus,
			i18n.ContractScheduleOrder}, i18n.ContractScheduleQuantity, i18n.ContractScheduleAmount),
		Empty:      ds.Note{Body: ds.M(i18n.ContractScheduleNone), Muted: true},
		Pagination: ds.Pagination{Next: cp.ScheduleMore}}
	for _, r := range cp.Schedule {
		var no templ.Component = number(r.No)
		if r.Edit != "" {
			no = codeLink(strconv.FormatInt(int64(r.No), 10), r.Edit)
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{no, number(r.Item), ds.Code(r.Key), ds.Data(r.Description), ds.Date(r.Date),
			ds.Number(r.Quantity), ds.Code(r.Unit), money(r.Amount), scheduleStatus(r.Status), scheduleOrder(r)}})
	}
	return t
}

// scheduleStatus is a schedule line's status in words: called off is
// done, scheduled still to do.
func scheduleStatus(l Label) ds.Tag {
	tone := ds.Neutral
	if l.Key == i18n.ContractLineCalledOff {
		tone = ds.Success
	}
	return labelTag(l, tone)
}

// scheduleOrder is what became of a schedule line: the purchase order it
// was called off as, linked for a person who may read orders; the form
// that calls it off; or the dash.
func scheduleOrder(r ScheduleRow) templ.Component {
	switch {
	case r.Order != "":
		return ds.Link{Label: ds.Raw(r.OrderNumber), Href: r.Order, Code: true}
	case r.CallOff != nil:
		return callOffForm(*r.CallOff)
	default:
		return code(r.OrderNumber)
	}
}

// callOffForm calls a schedule line off as a draft purchase order: a
// real form posting the CSRF token, the line's version as If-Match, the
// form's own idempotency key and the line's number.
func callOffForm(a ContractAction) ds.ActionForm {
	line := strconv.FormatInt(int64(a.Line), 10)
	return ds.ActionForm{Action: a.Action, CSRF: a.CSRF, Hidden: append(sentHidden(a.ETag, a.Key), ds.Hidden{Name: FieldScheduleLine, Value: line}),
		Submit: ds.Button{Label: ds.M(i18n.ContractCallOffButton), Size: "xs", Attrs: templ.Attributes{"id": "contract-call-off-" + line}}}
}

// contractActions are the person's decisions on the contract, each a form
// in its card: a draft's release, the page's primary action, and an
// active contract's termination, which nothing undoes: the danger kind,
// confirmed by the reason it requires.
func contractActions(cp ContractPage) []templ.Component {
	var out []templ.Component
	if a := cp.Release; a != nil {
		out = append(out, ds.Card{Body: ds.ActionForm{ID: "contract-release", Action: a.Action, CSRF: a.CSRF, Hidden: sentHidden(a.ETag, a.Key),
			Title: ds.M(i18n.ContractReleaseTitle), Help: ds.M(i18n.ContractReleaseHint),
			Submit: ds.Button{Label: ds.M(i18n.ContractReleaseButton), Kind: ds.Primary}}})
	}
	if a := cp.Terminate; a != nil {
		reason := commentField("contract-terminate-text", i18n.ContractTerminateReason, i18n.ActionReasonHint, a.Text, a.TextError)
		reason.Required = true
		out = append(out, ds.Card{Body: ds.ActionForm{ID: "contract-terminate", Action: a.Action, CSRF: a.CSRF, Hidden: sentHidden(a.ETag, a.Key),
			Title: ds.M(i18n.ContractTerminateTitle), Help: ds.M(i18n.ContractTerminateHint), Fields: []ds.Field{reason},
			Submit: ds.Button{Label: ds.M(i18n.ContractTerminateButton), Kind: ds.DangerKind}}})
	}
	return append(out, contractMoreActions(cp)...)
}

// contractMoreActions are the further decisions (lane scrpur), each a
// form in its card: a new line of the schedule, the renewal, and a
// draft's cancellation, which nothing undoes: the danger kind, its text
// saying what follows.
func contractMoreActions(cp ContractPage) []templ.Component {
	var out []templ.Component
	if e := cp.NewLine; e != nil {
		out = append(out, ds.Card{Body: ds.ActionForm{ID: "contract-new-line", Action: e.Action, CSRF: e.CSRF,
			Hidden: []ds.Hidden{{Name: FieldIdempotency, Value: e.Key}}, Title: ds.M(i18n.ContractNewLineTitle), Help: ds.M(i18n.ContractNewLineHint),
			Fields: []ds.Field{
				msgError(ds.Field{Kind: ds.SelectField, ID: "contract-new-line-item", Name: FieldScheduleItem, Label: ds.M(i18n.ContractNewLineItem),
					Options: options(e.Items), Required: true}, e.ItemError),
				msgError(ds.Field{Kind: ds.DateField, ID: "contract-new-line-date", Name: FieldScheduleDate, Label: ds.M(i18n.ContractScheduleDate),
					Help: ds.M(i18n.ScheduleLineDateHint), Value: e.Date, Required: true}, e.DateError),
				msgError(ds.Field{Kind: ds.AmountField, ID: "contract-new-line-quantity", Name: FieldScheduleQty, Label: ds.M(i18n.ContractScheduleQuantity),
					Help: ds.M(i18n.ScheduleLineQuantityHint), Value: e.Quantity, Required: true}, e.QuantityError)},
			Submit: ds.Button{Label: ds.M(i18n.ContractNewLineButton), Attrs: templ.Attributes{"id": "contract-new-line-button"}}}})
	}
	if a := cp.Renew; a != nil {
		out = append(out, ds.Card{Body: ds.ActionForm{ID: "contract-renew", Action: a.Action, CSRF: a.CSRF,
			Hidden: append(sentHidden(a.ETag, a.Key), ds.Hidden{Name: FieldCurrency, Value: a.Currency}),
			Title:  ds.M(i18n.ContractRenewTitle), Help: ds.M(i18n.ContractRenewHint),
			Fields: []ds.Field{
				msgError(ds.Field{Kind: ds.DateField, ID: "contract-renew-to", Name: FieldValidTo, Label: ds.M(i18n.ContractRenewTo), Value: a.To,
					Required: true}, a.ToError),
				msgError(ds.Field{Kind: ds.AmountField, ID: "contract-renew-target", Name: FieldTargetValue, Label: ds.M(i18n.ContractTarget),
					Help: ds.M(i18n.ContractTargetHint), Value: a.Target, Unit: a.Currency, Required: true}, a.TargetError)},
			Submit: ds.Button{Label: ds.M(i18n.ContractRenewButton), Attrs: templ.Attributes{"id": "contract-renew-button"}}}})
	}
	if a := cp.Cancel; a != nil {
		out = append(out, ds.Card{Body: ds.ActionForm{ID: "contract-cancel", Action: a.Action, CSRF: a.CSRF, Hidden: sentHidden(a.ETag, a.Key),
			Title: ds.M(i18n.ContractCancelTitle), Help: ds.M(i18n.ContractCancelHint),
			Submit: ds.Button{Label: ds.M(i18n.ContractCancelButton), Kind: ds.DangerKind, Attrs: templ.Attributes{"id": "contract-cancel-button"}}}})
	}
	return out
}
