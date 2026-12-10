package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// LinePayments is a line's search for the payments it may be matched to
// by hand (T73g2), a document of the design system (ADR-0085): the line
// in the header, then the filter and what it found as the choices of the
// match.
func LinePayments(s Shell, v PaymentSearch) templ.Component {
	return Screen(s, ds.DocumentPage{
		Header: ds.PageHeader{
			Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.BankTitle), Href: BankPath}, {Label: ds.Raw(v.Ref), Href: v.Back},
				{Label: ds.M(i18n.SearchTitle, v.Line.No)}},
			Title: ds.M(i18n.SearchTitle, v.Line.No), Status: lineTag(v.Line.Status), Sub: ds.M(i18n.SearchLead),
			Facts: ds.Facts{Items: lineFacts(v.Line)},
		},
		Body: PaymentSearchBody(v),
	})
}

// PaymentSearchBody is the search's filter and what it found: htmx's
// answer to the filter, which replaces it.
func PaymentSearchBody(v PaymentSearch) templ.Component {
	return ds.Region{ID: PaymentSearchID, Stack: true, Body: ds.Group(ds.Card{Body: paymentFilter(v.Filter)},
		ds.Card{Title: ds.M(i18n.SearchResults), Body: paymentResults(v.Results)})}
}

// paymentFilter narrows the search by the amount paid and the run's
// date: a plain GET form, which htmx sends for the results alone and
// puts in the address bar.
func paymentFilter(f PaymentFilter) ds.Form {
	amount := func(id, name string, label i18n.Key, value string, err i18n.Key) ds.Field {
		return ds.Field{Kind: ds.AmountField, ID: id, Name: name, Label: ds.M(label), Help: ds.M(i18n.SearchAmountHint), Value: value, Unit: f.Currency,
			Error: problem(err)}
	}
	day := func(id, name string, label i18n.Key, value string, err i18n.Key) ds.Field {
		return ds.Field{Kind: ds.DateField, ID: id, Name: name, Label: ds.M(label), Help: ds.M(i18n.FilterDateHint), Value: value, Error: problem(err)}
	}
	return ds.Form{
		Action: f.Action, Get: true,
		Sections: []ds.Section{{Title: ds.M(i18n.DSFilters), Fields: []ds.Field{
			amount("search-min", FieldAmountMin, i18n.SearchAmountMin, f.Min, f.MinError),
			amount("search-max", FieldAmountMax, i18n.SearchAmountMax, f.Max, f.MaxError),
			day("search-from", FieldRunFrom, i18n.SearchRunFrom, f.From, f.FromError),
			day("search-to", FieldRunTo, i18n.SearchRunTo, f.To, f.ToError),
		}}},
		Actions: ds.Button{Label: ds.M(i18n.FilterApply), Submit: true},
		Attrs: templ.Attributes{"hx-get": string(templ.URL(f.Action)), "hx-target": "#" + PaymentSearchID, "hx-swap": "outerHTML",
			"hx-push-url": "true"},
	}
}

// paymentResults is what the search found: the payments as the choices
// of the line's match by hand, listed without a form when the line takes
// no match, or why there are none.
func paymentResults(r PaymentResults) templ.Component {
	switch {
	case r.Invalid != "":
		return ds.Message{Tone: ds.Danger, ID: "search-invalid", Title: ds.M(i18n.SearchInvalidTitle), Body: ds.M(r.Invalid)}
	case r.Refusal != nil:
		return RefusalMessage(*r.Refusal)
	case r.Match == nil && len(r.Found) == 0:
		return ds.Empty{Icon: "search", Title: ds.M(i18n.SearchEmpty)}
	}
	var body []templ.Component
	if r.Why != "" {
		body = append(body, ds.Message{Body: ds.M(r.Why)})
	}
	if r.Match != nil {
		body = append(body, matchForm(*r.Match))
	} else {
		var found ds.List
		for _, c := range r.Found {
			found = append(found, ds.ListItem{Title: foundText(c)})
		}
		body = append(body, found)
	}
	if r.More != "" {
		body = append(body, ds.Link{Label: ds.M(i18n.SearchMore), Href: r.More, Standalone: true})
	}
	return ds.Group(body...)
}
