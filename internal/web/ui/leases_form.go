package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The forms of a lease contract (ADR-0073; ADR-0085's form template): a
// new contract, and the correction of one entered wrong. Each is a real
// form posting the CSRF token and its own idempotency key; a correction
// posts the ETag it was opened at as If-Match, so a change made
// meanwhile is refused (412) rather than overwritten unseen. The payment
// is typed in the person's locale in the company's currency; the
// discount rate is typed as the person reads it and sent as typed. The
// forms compute nothing: the present value and the schedule are the
// API's, shown on the contract's page.

// LeaseFormPage is a lease contract's form: a new one, or a correction.
func LeaseFormPage(s Shell, f LeaseForm) templ.Component {
	return Screen(s, leaseFormPage(f))
}

// leaseFormPage fills the page: no form for a person who may not use it.
func leaseFormPage(f LeaseForm) templ.Component {
	title, lead, submit := i18n.LeaseNew, i18n.LeaseNewLead, i18n.LeaseCreate
	crumbs := ds.Breadcrumb{{Label: ds.M(i18n.LeaseNav), Href: LeasesPath}}
	switch {
	case f.Edit && f.Active:
		title, lead, submit = i18n.LeaseEditTitle, i18n.LeaseEditActiveLead, i18n.LeaseEditSubmit
	case f.Edit:
		title, lead, submit = i18n.LeaseEditTitle, i18n.LeaseEditDraftLead, i18n.LeaseEditSubmit
	}
	if f.Number != "" {
		crumbs = append(crumbs, ds.Crumb{Label: ds.Raw(f.Number), Href: f.Back})
	}
	header := ds.PageHeader{Breadcrumb: append(crumbs, ds.Crumb{Label: ds.M(title)}), Title: ds.M(title), Code: f.Number, Sub: ds.M(lead)}
	if f.Barred {
		return barredPage(header, i18n.LeaseBarredTitle, i18n.LeaseBarred)
	}
	fields, wrong := saidWrong(f.Values, f.Errors, leaseFields(f))
	form := ds.Form{ID: "lease-form", Action: f.Action, CSRF: f.CSRF, Hidden: []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}},
		Sections: []ds.Section{{Title: ds.M(i18n.LeaseTermsSection), Help: ds.M(i18n.LeaseTermsHelp), Fields: fields}},
		Actions:  formActions(submit, "lease-save", i18n.LeaseCancel, f.Back)}
	if f.Edit {
		form.Hidden = sentHidden(f.ETag, f.Key)
	}
	if len(wrong) > 0 {
		form.Errors = &ds.Message{ID: "lease-errors", Title: ds.M(i18n.LeaseFormErrors), Items: wrong}
	}
	var notice templ.Component
	if f.Refusal != nil {
		notice = RefusalMessage(*f.Refusal)
	}
	return ds.FormPage{Header: header, Notice: notice, Form: form}
}

// leaseFields are the form's fields: a new contract's company and terms,
// a draft's terms and a reason, an active contract's lessor and cost
// center and the reason it needs. The lessor and the cost center are
// picked from the company's suppliers and cost centers: the company the
// new contract's form chooses, or a correction's contract's own.
func leaseFields(f LeaseForm) []ds.Field {
	lessor := searchOf(rehinted(ds.Field{ID: "lease-lessor", Name: FieldLeaseLessor, Label: ds.M(i18n.LeaseLessor), Help: ds.M(i18n.LeaseLessorHint),
		Required: true, Code: true, Attrs: templ.Attributes{"autocomplete": "off"}}, f.Lessors, i18n.LeaseLessorPick), f.Lessors, "#lease-company", f.Company)
	center := searchOf(rehinted(ds.Field{ID: "lease-center", Name: FieldLeaseCenter, Label: ds.M(i18n.LeaseCenter), Help: ds.M(i18n.LeaseCenterHint),
		Required: true, Code: true, Attrs: templ.Attributes{"autocomplete": "off"}}, f.Centers, i18n.LeaseCenterPick), f.Centers, "#lease-company", f.Company)
	reason := ds.Field{Kind: ds.TextAreaField, ID: "lease-reason", Name: FieldLeaseReason, Label: ds.M(i18n.LeaseReason), Wide: true,
		Help: ds.M(i18n.LeaseReasonHint), Optional: !f.Active, Required: f.Active, Attrs: templ.Attributes{"maxlength": "500"}}
	if f.Active {
		return []ds.Field{lessor, center, reason}
	}
	terms := []ds.Field{lessor,
		{Kind: ds.DateField, ID: "lease-start", Name: FieldLeaseStart, Label: ds.M(i18n.LeaseStart), Help: ds.M(i18n.LeaseStartHint), Required: true},
		{ID: "lease-term", Name: FieldLeaseTerm, Label: ds.M(i18n.LeaseTerm), Help: ds.M(i18n.LeaseTermHint), Required: true, Unit: "",
			Attrs: templ.Attributes{"inputmode": "numeric"}},
		{Kind: ds.AmountField, ID: "lease-amount", Name: FieldLeaseAmount, Label: ds.M(i18n.LeasePayment), Help: ds.M(i18n.LeasePaymentHint),
			Unit: f.Currency, Required: true},
		leaseChoice("lease-frequency", FieldLeaseFrequency, i18n.LeaseFrequency, LeaseFrequencies, leaseFrequencyLabels, f.Values),
		leaseChoice("lease-timing", FieldLeaseTiming, i18n.LeaseTiming, LeaseTimings, leaseTimingLabels, f.Values),
		{ID: "lease-rate", Name: FieldLeaseRate, Label: ds.M(i18n.LeaseRate), Help: ds.M(i18n.LeaseRateHint), Required: true, Unit: "%",
			Attrs: templ.Attributes{"inputmode": "decimal", "autocomplete": "off"}},
		center}
	if f.Edit {
		return append(terms, reason)
	}
	company := ds.Field{Kind: ds.SelectField, ID: "lease-company", Name: FieldCompany, Label: ds.M(i18n.FilterCompany), Required: true,
		Options: append([]ds.Option{{Value: "", Label: ds.M(i18n.LeaseCompanyChoose)}}, options(markChosen(f.Companies, f.Values[FieldCompany]))...)}
	return append([]ds.Field{company}, terms...)
}

// The frequencies' and timings' words, by the API's values.
var (
	leaseFrequencyLabels = map[string]i18n.Key{"monthly": i18n.LeaseMonthly, "quarterly": i18n.LeaseQuarterly, "yearly": i18n.LeaseYearly}
	leaseTimingLabels    = map[string]i18n.Key{"advance": i18n.LeaseAdvance, "arrears": i18n.LeaseArrears}
)

// leaseChoice is a select of the API's values, the one typed chosen.
func leaseChoice(id, name string, label i18n.Key, values []string, words map[string]i18n.Key, typed map[string]string) ds.Field {
	f := ds.Field{Kind: ds.SelectField, ID: id, Name: name, Label: ds.M(label), Required: true}
	for _, v := range values {
		f.Options = append(f.Options, ds.Option{Value: v, Label: ds.M(words[v]), Selected: typed[name] == v})
	}
	return f
}
