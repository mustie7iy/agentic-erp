package ui

import (
	"slices"
	"strconv"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The values every screen writes the same way (ADR-0085): one helper
// each, so an amount, a code, a name or a count reads alike on every
// screen.

// none stands where a value is missing: the dash, as data, so no
// translation touches it (the pseudo-locale tests hold every text outside
// data to the catalog).
var none = ds.Data("")

// money is an amount with its currency, as the API gives it.
func money(m Money) ds.Amount { return ds.Money(m.Amount, m.Currency) }

// optionalMoney is an amount, or the dash where there is none.
func optionalMoney(m *Money) templ.Component {
	if m == nil {
		return none
	}
	return money(*m)
}

// principal is who someone is, an agent marked as one.
func principal(n Name) ds.Principal { return ds.Principal{Name: n.Text, Agent: n.Agent} }

// party is another party's name (a supplier's, a bank's), which is data,
// or the dash where there is none.
func party(name string) templ.Component {
	if name == "" {
		return none
	}
	return ds.Principal{Name: name}
}

// PartyName is a business partner (a customer) by its number and name
// as the API gave them, for a list's column of partners (polish 2).
type PartyName struct{ Number, Name string }

// partyCell is a partner's name over its muted number (ds.Party), or the
// dash where there is none.
func partyCell(p PartyName) templ.Component {
	if p == (PartyName{}) {
		return none
	}
	return ds.Party{Name: p.Name, Number: p.Number}
}

// code is a code or a document's number, or the dash where there is none.
func code(s string) templ.Component {
	if s == "" {
		return none
	}
	return ds.Code(s)
}

// codeOrNone is a code, or the word for none where a line has none (a
// tax code, a cost center).
func codeOrNone(s string) templ.Component {
	if s == "" {
		return ds.M(i18n.LineNone)
	}
	return ds.Code(s)
}

// number is a count, a period or a line's number as it is written, never
// grouped.
func number[N ~int | ~int32 | ~int64](n N) ds.Msg { return ds.Raw(strconv.FormatInt(int64(n), 10)) }

// keyMsg is the catalog's message for k, and no message for no key (a
// field without an error, an action without a hint).
func keyMsg(k i18n.Key) ds.Msg {
	if k == "" {
		return ds.Msg{}
	}
	return ds.M(k)
}

// labelTag is a status in its words, with the tone its screen gives it.
func labelTag(l Label, tone string) ds.Tag { return ds.Tag{Label: labelMsg(l), Tone: tone} }

// statusTabs are a list's views as tabs, each a link; label names them
// for assistive technology.
func statusTabs(label i18n.Key, tabs []StatusTab) ds.Tabs {
	out := ds.Tabs{Label: ds.M(label)}
	for _, t := range tabs {
		out.Items = append(out.Items, ds.Tab{Label: ds.M(t.Label), Href: t.Path, Current: t.Current})
	}
	return out
}

// sentHidden are the hidden fields a form that changes a document sends
// after the CSRF token: the document's ETag, as If-Match, and the form's
// own idempotency key (ADR-0052 §7).
func sentHidden(etag, key string) []ds.Hidden {
	return []ds.Hidden{{Name: FieldIfMatch, Value: etag}, {Name: FieldIdempotency, Value: key}}
}

// dangerFieldForm is a decision that cannot be undone with the one field
// it takes (a reason, a day), sent at the document's ETag with the form's
// own key; its button's id is the form's with "-button".
func dangerFieldForm(id, action, csrf string, hidden []ds.Hidden, help, submit i18n.Key, field ds.Field) ds.ActionForm {
	return ds.ActionForm{ID: id, Action: action, CSRF: csrf, Hidden: hidden, Help: ds.M(help), Fields: []ds.Field{field},
		Submit: ds.Button{Label: ds.M(submit), Kind: ds.DangerKind, Attrs: templ.Attributes{"id": id + "-button"}}}
}

// columns are a table's columns by their labels in order, those named
// numeric right-aligned.
func columns(labels []i18n.Key, numeric ...i18n.Key) []ds.Column {
	out := make([]ds.Column, 0, len(labels))
	for _, l := range labels {
		out = append(out, ds.Column{Label: ds.M(l), Numeric: slices.Contains(numeric, l)})
	}
	return out
}

// saidWrong are the fields with what was typed and what is wrong with
// each, and the way to each wrong one for the summary.
func saidWrong(values map[string]string, errs map[string]FormSaid, fields []ds.Field) ([]ds.Field, []ds.Link) {
	var wrong []ds.Link
	for i := range fields {
		fields[i] = saidField(values, errs, fields[i])
		if _, bad := errs[fields[i].Name]; bad {
			wrong = append(wrong, ds.Link{Label: fields[i].Label, Href: "#" + fields[i].ID})
		}
	}
	return fields, wrong
}

// formActions are a form's actions in a row: its primary submit, with
// the id a test or a link finds it by, and the subtle way back.
func formActions(submit i18n.Key, submitID string, back i18n.Key, backHref string) ds.Region {
	return submitActions(ds.Primary, submit, submitID, back, backHref)
}

// dangerActions are formActions whose submit is a danger: it posts
// something that cannot be undone.
func dangerActions(submit i18n.Key, submitID string, back i18n.Key, backHref string) ds.Region {
	return submitActions(ds.DangerKind, submit, submitID, back, backHref)
}

// submitActions are a form's submit of kind and the subtle way back, in a
// row.
func submitActions(kind string, submit i18n.Key, submitID string, back i18n.Key, backHref string) ds.Region {
	return ds.Region{Row: true, Body: ds.Group(
		ds.Button{Label: ds.M(submit), Kind: kind, Submit: true, Attrs: templ.Attributes{"id": submitID}},
		ds.Button{Label: ds.M(back), Kind: ds.Subtle, Href: backHref})}
}

// barredPage is a create or edit form's page for a person without the
// write's permission: the page's header and a notice that says so, and
// no form (the handler answers 403 and reads nothing more).
func barredPage(header ds.PageHeader, title, body i18n.Key) ds.DocumentPage {
	return ds.DocumentPage{Header: header, Notice: ds.Message{Tone: ds.Warning, ID: "barred", Title: ds.M(title), Body: ds.M(body)}}
}

// addLineButton is the button of a form with lines (ds.EditLines) that
// asks for one more: a submit naming OpAdd, on which the handler draws
// the form again with what was typed and an empty line, sending nothing
// to the API. id is the button's, for a test or a link to find.
func addLineButton(id string) ds.Button {
	b := ds.Button{Label: ds.M(i18n.EntryAddLine), Kind: ds.Subtle, Icon: "add", Submit: true, Name: FieldOp, Value: OpAdd}
	if id != "" {
		b.Attrs = templ.Attributes{"id": id}
	}
	return b
}

// statusList is a list whose views are its statuses as tabs and whose
// one filter is the company (requisitions, requests for quotation): its
// texts, its address, the way to a new document for a person who may
// create one, and what takes the table's place when there is none to
// show.
type statusList struct {
	Title, Lead, TabsLabel, NewLabel, RefusedTitle i18n.Key
	Path, FilterID, New, Status                    string
	Tabs                                           []StatusTab
	Companies                                      []Option
	Invalid                                        bool
	Refusal                                        *Refusal
}

// page fills the list template: the new document is the page's primary
// action, the company's filter keeps the status, and a filter in the
// address that is not valid or the API's refusal is said in the table's
// place.
func (l statusList) page(table func() ds.Table) ds.ListPage {
	header := ds.PageHeader{Title: ds.M(l.Title), Sub: ds.M(l.Lead), Tabs: statusTabs(l.TabsLabel, l.Tabs)}
	if l.New != "" {
		header.Actions = ds.Button{Label: ds.M(l.NewLabel), Kind: ds.Primary, Icon: "add", Href: l.New}
	}
	p := ds.ListPage{Header: header, Filters: companyFilter(l.Path, l.FilterID, l.Companies, []ds.Hidden{{Name: FieldStatus, Value: l.Status}})}
	switch {
	case l.Invalid:
		p.Notice = ds.Message{Tone: ds.Danger, Title: ds.M(l.RefusedTitle), Body: ds.M(i18n.FilterInvalid)}
	case l.Refusal != nil:
		p.Notice = RefusalMessage(*l.Refusal)
	default:
		p.Table = table()
	}
	return p
}

// codeLink is a document's or a partner's number, linked to its page
// where there is one for the person (path ""; their permissions do not
// reach it): the number alone.
func codeLink(number, path string) templ.Component {
	if path == "" {
		return ds.Code(number)
	}
	return ds.Link{Label: ds.Raw(number), Href: path, Code: true}
}
