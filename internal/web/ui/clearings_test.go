package ui

import (
	"strings"
	"testing"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// clearingComponents are the lane clearing's screens and their parts, with the
// variants their branches need: components() takes them in, so
// TestComponentsRender runs every write's error path.
func clearingComponents() map[string]templ.Component {
	r := refusal()
	companies := []Option{{Value: "c1", Text: "Acme GmbH", Selected: true}}
	return map[string]templ.Component{
		"Clearings":               Clearings(signedIn(), clearingList()),
		"clearings plain":         clearingsPage(ClearingList{}),
		"clearings invalid":       clearingsPage(ClearingList{Invalid: true}),
		"clearings refused":       clearingsPage(ClearingList{Refusal: &r}),
		"Clearing":                Clearing(signedIn(), clearingPage(true)),
		"clearing plain":          clearingDocument(clearingPage(false)),
		"NewClearing":             NewClearing(signedIn(), clearingFormOf(true)),
		"new clearing plain":      clearingFormPage(clearingFormOf(false)),
		"new clearing barred":     clearingFormPage(ClearingForm{Barred: true}),
		"new clearing invalid":    clearingFormPage(ClearingForm{Invalid: true, Refusal: &r}),
		"new clearing no partner": clearingFormPage(ClearingForm{Companies: companies, Partner: "BP9", PartnerError: i18n.ClearingPartnerUnknown}),
		"new clearing refused":    clearingFormPage(ClearingForm{ItemsRefusal: &Refusal{ID: "clearing-items-refusal", Title: i18n.ClearingItemsRefusedTitle, Code: "x.y"}}),
		"new clearing no items":   clearingFormPage(ClearingForm{Companies: companies}),
		"Templates":               Templates(signedIn(), templateList()),
		"templates invalid":       templatesPage(TemplateList{Invalid: true}),
		"templates refused":       templatesPage(TemplateList{Refusal: &r}),
		"Template":                Template(signedIn(), templatePage(true)),
		"template plain":          templateDocument(templatePage(false)),
	}
}

// clearingList is the list: a clearing that holds and one reset, a next
// page, and the way to a new clearing.
func clearingList() ClearingList {
	return ClearingList{Companies: []Option{{Value: "c1", Text: "Acme GmbH"}}, More: "/clearings?page=t2", New: NewClearingPath, OpenItems: OpenItemsPath,
		Rows: []ClearingRow{{Path: "/clearings/1", Date: day, Company: "Acme GmbH", Items: 2, By: Name{Text: "Avery"}},
			{Path: "/clearings/2", Date: day, Items: 3, By: Name{Text: "Closer", Agent: true}, Reset: true}}}
}

// clearingPage is a clearing: just made and reset since, with everything,
// or one that holds in a company that could not be named.
func clearingPage(full bool) ClearingPage {
	cp := ClearingPage{Date: day, Entry: "/journal/entries/9", By: Name{Text: "Avery"}, At: day,
		Items: []ClearingItem{{Year: 2026, ID: "0192-a", Entry: "/journal/entries/1", Line: 1}, {Year: 2026, ID: "0192-b", Entry: "/journal/entries/2", Line: 2}}}
	if full {
		cp.Company, cp.Done, cp.ResetAt, cp.ResetBy = "Acme GmbH", i18n.ClearingDoneCleared, &day, Name{Text: "Blake"}
	}
	return cp
}

// clearingFormOf is the form with two items: refused, with what is wrong
// with it and a next page, or fresh.
func clearingFormOf(full bool) ClearingForm {
	amount := Money{Amount: "-119.00", Currency: "EUR"}
	f := ClearingForm{Company: "c1", CSRF: "c", Key: "k", Date: "2026-03-20", Items: []ClearingChoice{
		{Value: "2026:e1:1", Item: OpenItemRow{Number: "1900000001", Partner: "BP1 Acme", Reference: "INV-1", Posting: day, Due: &day, Amount: amount, AmountLC: amount}, Chosen: true},
		{Value: "2026:e2:1", Item: OpenItemRow{Number: "1900000002", Posting: day, Amount: amount, AmountLC: amount}}}}
	if full {
		r := refusal()
		f.Companies, f.Accounts = []Option{{Value: "c1", Text: "Acme GmbH", Selected: true}}, []Option{{Value: "a1", Text: "160000 Payables"}}
		f.Account, f.Partner, f.Page, f.More = "a1", "BP1", "t1", "/clearings/new?page=t2"
		f.DateError, f.ChooseError, f.Refusal = i18n.ClearingDateNeeded, i18n.ClearingChooseNeeded, &r
	}
	return f
}

// templateList is the list: a scheduled template a person owns, and a
// retired one of an agent's that no person owns.
func templateList() TemplateList {
	return TemplateList{Tabs: []StatusTab{{Label: i18n.InvoicesStatusAll, Path: "/templates", Current: true}, {Label: i18n.ClearingTemplateActive, Path: "/templates?status=active"}},
		Companies: []Option{{Value: "c1", Text: "Acme GmbH"}}, More: "/templates?page=t2",
		Rows: []TemplateRow{
			{Path: "/templates/1", Name: "Monthly rent", Company: "Acme GmbH", DocType: "SA", Currency: "EUR", Status: Label{Key: i18n.ClearingTemplateActive},
				Frequency: &Label{Key: i18n.ClearingFrequencyMonthly}, NextDue: &day, Owner: &Name{Text: "Avery"}},
			{Path: "/templates/2", Name: "Accrual", DocType: "SA", Currency: "EUR", Status: Label{Raw: "frozen"}}}}
}

// templatePage is a template: scheduled, with every decision, a refusal
// and the schedule's last refusal; or retired, without a schedule or
// decisions. In between: scheduled without end, owned by no one, its
// retirement another person's.
func templatePage(full bool) TemplatePage {
	tp := TemplatePage{Name: "Monthly rent", Status: Label{Key: i18n.ClearingTemplateRetired}, Retired: true, DocType: "SA", Currency: "EUR", SavedBy: Name{Text: "Avery"},
		SavedAt: day, Lines: []JournalLine{{No: 1, Account: "630000 Rent", Amount: Money{Amount: "1000.00", Currency: "EUR"}}}}
	if full {
		r := refusal()
		tp.Status, tp.Retired, tp.Company, tp.Reference, tp.Header, tp.Owner = Label{Key: i18n.ClearingTemplateActive}, false, "Acme GmbH", "RENT", "Office rent", &Name{Text: "Avery"}
		tp.Schedule = &TemplateSchedule{Frequency: Label{Key: i18n.ClearingFrequencyMonthly}, Day: 1, Starts: day, Ends: &day, Occurrences: 12, NextDue: &day, Last: &day}
		tp.Unparked = &TemplateRefusal{Date: day, Code: "ledger.account_not_postable", Detail: "Account 630000 is blocked."}
		tp.Park = &TemplateParkForm{Action: "/templates/1/park", CSRF: "c", ETag: `"3"`, Key: "k1", Posting: "2026-13-01", PostingError: i18n.ActionDateInvalid}
		tp.Retire = &TemplateRetireForm{Action: "/templates/1/retire", CSRF: "c", ETag: `"3"`, Key: "k2"}
		tp.Done, tp.Refusal, tp.Why = i18n.ClearingDoneRetired, &r, i18n.ClearingRetireOthers
	}
	return tp
}

// TestClearingForms: the lane's three writes are real forms that post the
// CSRF token, an idempotency key and, on a template, its ETag as
// If-Match; the clearing's form keeps what its items were listed by and
// ticks the items chosen.
func TestClearingForms(t *testing.T) {
	const decide = "csrf_token if_match idempotency_key"
	full := templatePage(true)
	for name, tc := range map[string]struct {
		form   templ.Component
		action string
		fields string
	}{
		"clear":  {clearingForm(clearingFormOf(true)), NewClearingPath, "csrf_token idempotency_key legal_entity_id account_id partner page date item item"},
		"park":   {templateParkForm(*full.Park), "/templates/1/park", decide + " posting_date document_date reference"},
		"retire": {templateRetireForm(*full.Retire), "/templates/1/retire", decide},
	} {
		t.Run(name, func(t *testing.T) {
			form := find(parse(t, locale(t), tc.form), "form")
			if got, _ := attr(form, "action"); got != tc.action {
				t.Errorf("action: got %q, want %q", got, tc.action)
			}
			if got, _ := attr(form, "method"); got != "post" {
				t.Errorf("method: got %q, want post", got)
			}
			names, values := formFields(form)
			if got := strings.Join(names, " "); got != tc.fields {
				t.Errorf("fields: got %q, want %q", got, tc.fields)
			}
			if values[CSRFField] != "c" || values[FieldIdempotency] == "" {
				t.Errorf("hidden fields: got %v, want the token and a key", values)
			}
			if got, has := values[FieldIfMatch]; has && got != `"3"` {
				t.Errorf("If-Match: got %q, want the version read", got)
			}
		})
	}
}

// TestTemplateWithoutOwner: a scheduled template no person owns says that
// its schedule parks nothing, and names no owner.
func TestTemplateWithoutOwner(t *testing.T) {
	tp := templatePage(true)
	tp.Owner, tp.Schedule.Ends, tp.Schedule.Occurrences, tp.Unparked = nil, nil, 0, nil
	got := plain(t, templateDocument(tp))
	for _, want := range []string{"No one yet", "its schedule parks nothing"} {
		if !strings.Contains(got, want) {
			t.Errorf("a template no person owns: got %q, want it to hold %q", got, want)
		}
	}
	for _, not := range []string{"Ends on", "Number of dates", "The schedule could not park an entry"} {
		if strings.Contains(got, not) {
			t.Errorf("a schedule without end or refusal: got %q, want it without %q", got, not)
		}
	}
}
