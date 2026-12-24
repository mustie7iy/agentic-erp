package e2e

import (
	"fmt"
	"net/url"
	"strings"
	"testing"
)

// The round trips of finance's ledger forms (PO 2026-12-16, ADR-0052 As
// built 2026-12-16: the form ledger): companies, exchange rates, manual
// journal entries, clearings and entry templates, each form filled in as
// its page draws it, sent wrong once and then right, its result read on
// the list, on the detail page and through the API. A form that is a
// button alone has its refusal waived (formledger_test.go's waived).

// parkedIDs are the parked entries the API lists whose header text is
// text, by id, as who reads them.
func parkedIDs(t *testing.T, j journaling, text string) []string {
	t.Helper()
	var ids []string
	for _, pe := range apiItems(t, j.stack, j.accountant, "/v1/parked-journal-entries?page_size=100") {
		if pe["header_text"] == text {
			ids = append(ids, fmt.Sprint(pe["id"]))
		}
	}
	return ids
}

// TestRoundTripsOfCompanies: a new company created (a create with a
// fiscal calendar chosen), its legal name changed (an edit at the
// version read), and the decisions its status allows in turn: activated
// and unblocked (buttons), blocked (with the reason it needs).
func TestRoundTripsOfCompanies(t *testing.T) {
	endToEnd(t)
	o := newOrgUnits(t)
	v := visiting(t, o.stack)
	byCode := func(t *testing.T, code string) map[string]any {
		t.Helper()
		for _, e := range apiItems(t, o.stack, o.ten.Human, "/v1/legal-entities?page_size=100") {
			if e["code"] == code {
				return e
			}
		}
		return nil
	}
	created := func(t *testing.T) string {
		t.Helper()
		e := byCode(t, "3000")
		if e == nil {
			return "none"
		}
		return fmt.Sprintf("%v %v %v %v", e["name"], e["country_code"], e["local_currency"], e["status"])
	}
	calendar := fmt.Sprint(byCode(t, "2000")["fiscal_calendar_id"])
	roundTrip(t, v, trip{route: "POST /companies/new", page: "/companies/new", form: "company-new",
		wrong: map[string]string{"code": "3000", "name": "Maple Trading FZE", "country_code": "AE", "local_currency": "", "fiscal_calendar_id": calendar},
		field: "local_currency",
		right: map[string]string{"local_currency": "AED"},
		read:  created, want: "Maple Trading FZE AE AED inactive", done: "The company is created, inactive.",
		list: "/companies", shown: []string{"3000", "Maple Trading FZE"}})

	company := "/companies/" + fmt.Sprint(byCode(t, "3000")["id"])
	held := func(t *testing.T) string {
		t.Helper()
		return apiFields(t, o.stack, o.ten.Human, "/v1/legal-entities/"+strings.TrimPrefix(company, "/companies/"), "name", "status", "version")
	}
	roundTrip(t, v, trip{route: "POST /companies/{id}/edit", page: company + "/edit", form: "company-form",
		wrong: map[string]string{"name": ""}, field: "name", right: map[string]string{"name": "Maple Trading Free Zone LLC"},
		read: held, want: "name=Maple Trading Free Zone LLC status=inactive version=2", done: "The company is changed.",
		list: "/companies", shown: []string{"Maple Trading Free Zone LLC"}})
	roundTrip(t, v, trip{route: "POST /companies/{id}/activate", page: company, form: "company-activate",
		read: held, want: "name=Maple Trading Free Zone LLC status=active version=3", done: "The company is active.",
		list: "/companies?status=active", shown: []string{"Maple Trading Free Zone LLC"}})
	roundTrip(t, v, trip{route: "POST /companies/{id}/block", page: company, form: "company-block",
		wrong: map[string]string{"comment": ""}, field: "comment", right: map[string]string{"comment": "Licence suspended"},
		read: held, want: "name=Maple Trading Free Zone LLC status=blocked version=4", done: "The company is blocked.",
		list: "/companies?status=blocked", shown: []string{"Maple Trading Free Zone LLC"}})
	roundTrip(t, v, trip{route: "POST /companies/{id}/unblock", page: company, form: "company-unblock",
		read: held, want: "name=Maple Trading Free Zone LLC status=active version=5", done: "The company is unblocked.",
		list: "/companies?status=active", shown: []string{"Maple Trading Free Zone LLC"}})
}

// TestRoundTripsOfAnExchangeRate: a rate recorded, refused first for a
// rate that is no number.
func TestRoundTripsOfAnExchangeRate(t *testing.T) {
	endToEnd(t)
	s := newMasterdata(t, false)
	v := visiting(t, s.stack)
	rates := func(t *testing.T) string {
		t.Helper()
		var out []string
		for _, r := range apiItems(t, s.stack, s.accountant, "/v1/exchange-rates?from_currency=EUR&to_currency=AED") {
			out = append(out, fmt.Sprintf("%v %v %v %v", r["rate_type"], r["valid_from"], r["rate"], r["source"]))
		}
		return strings.Join(out, ",")
	}
	roundTrip(t, v, trip{route: "POST /exchange-rates/new", page: "/exchange-rates/new", form: "rate-form",
		wrong: map[string]string{"rate_type": "average", "from_currency": "EUR", "to_currency": "AED", "valid_from": "2026-03-01", "rate": "four",
			"source": "Central Bank"}, field: "rate", right: map[string]string{"rate": "4.0123"},
		read: rates, want: "average 2026-03-01 4.012300000000 Central Bank", done: "The exchange rate is recorded.",
		list: "/exchange-rates?from_currency=EUR&to_currency=AED", shown: []string{"4.0123", "Central Bank"}})
}

// TestRoundTripsOfTheJournal: the accountant's manual entries, each form
// a round trip: a new entry parked with lines typed (refused first for
// an amount that is no number) and one with a file's lines (refused
// first without a file), a parked entry's lines replaced by a file's, a
// parked entry posted (a button) and another cancelled with its reason, a
// new entry saved as a template (refused first without its name),
// the approval request of one above the limit withdrawn with its reason,
// and a posted entry reversed (refused first for a date that is none).
func TestRoundTripsOfTheJournal(t *testing.T) {
	endToEnd(t)
	j := newJournaling(t)
	j.signInAs(j.accountant)
	v := visiting(t, j.stack)
	newEntry := "/journal/new?legal_entity_id=" + j.f.DE.String()
	count := func(text string) func(t *testing.T) string {
		return func(t *testing.T) string {
			t.Helper()
			return fmt.Sprintf("parked=%d", len(parkedIDs(t, j, text)))
		}
	}
	header := map[string]string{"posting_date": "2026-03-15", "document_date": "2026-03-15"}
	typed := map[string]string{"header_text": "Stationery", "line_account#1": "520000", "line_amount#1": "forty", "line_account#2": "100000",
		"line_amount#2": "-40.00"}
	for k, val := range header {
		typed[k] = val
	}
	roundTrip(t, v, trip{route: "POST /journal/new", page: newEntry, form: "entry-form", press: "entry-send-button",
		wrong: typed, field: "line_amount", right: map[string]string{"line_amount#1": "40.00"},
		read: count("Stationery"), want: "parked=1", done: "The entry is parked.",
		list: "/journal", shown: []string{"Stationery", "40.00"}})

	templates := func(t *testing.T) string {
		t.Helper()
		n := 0
		for _, et := range apiItems(t, j.stack, j.accountant, "/v1/entry-templates?page_size=100") {
			if et["name"] == "Stationery, monthly" {
				n++
			}
		}
		return fmt.Sprintf("templates=%d", n)
	}
	saved := map[string]string{"header_text": "Stationery", "line_account#1": "520000", "line_amount#1": "25.00", "line_account#2": "100000",
		"line_amount#2": "-25.00", "template_name": ""}
	for k, val := range header {
		saved[k] = val
	}
	roundTrip(t, v, trip{route: "POST /journal/new/template", page: newEntry, form: "entry-form", press: "entry-template-button",
		wrong: saved, field: "template_name", right: map[string]string{"template_name": "Stationery, monthly"},
		read: templates, want: "templates=1", done: "The template is saved.",
		shown: []string{"Stationery, monthly", "25.00"}, list: "/templates", listed: []string{"Stationery, monthly"}})

	lines := upload{name: "lines.csv", contentType: "text/csv", content: []byte("account,amount,line_text\n520000,30.00,Paper\n530000,20.00,Toner\n100000,-50.00,\n")}
	fromFile := map[string]string{"header_text": "Parked from a file"}
	for k, val := range header {
		fromFile[k] = val
	}
	roundTrip(t, v, trip{route: "POST /journal/new/file", page: newEntry, form: "entry-form", press: "entry-file-button",
		wrong: fromFile, field: "file", right: map[string]string{}, files: map[string]upload{"file": lines},
		read: count("Parked from a file"), want: "parked=1", done: "The entry is parked.",
		list: "/journal", shown: []string{"Parked from a file", "Toner"}, listed: []string{"Parked from a file", "50.00"}})

	// A total no other entry of the stack has, so the lists show the
	// replaced lines and nothing else.
	replaced := upload{name: "lines.csv", contentType: "text/csv", content: []byte("account,amount,line_text\n520000,45.00,Paper\n530000,15.00,Toner\n100000,-60.00,\n")}
	parked := parkedPage(j.parked)
	held := func(t *testing.T) string {
		t.Helper()
		code, body := apiRead(t, j.stack, j.accountant, "/v1/parked-journal-entries/"+j.parked.String())
		if code != 200 {
			return fmt.Sprintf("status=%d", code)
		}
		ls, _ := body["lines"].([]any) // an entry without lines holds none
		return fmt.Sprintf("status=%v lines=%d version=%v", body["status"], len(ls), body["version"])
	}
	roundTrip(t, v, trip{route: "POST /journal/parked/{id}/lines", page: parked, form: parked + "/lines",
		wrong: map[string]string{}, field: "file", files: map[string]upload{"file": replaced},
		read: held, want: "status=parked lines=3 version=2", done: "The file's lines replace the entry's lines.",
		list: "/journal", shown: []string{"Toner", "45.00", "15.00"}, listed: []string{"Paper", "60.00"}})
	roundTrip(t, v, trip{route: "POST /journal/parked/{id}/post", page: parked, form: parked + "/post",
		read: held, want: "status=posted lines=3 version=3", done: "The entry is posted.",
		list: "/journal/entries?legal_entity_id=" + j.f.DE.String(), shown: []string{"Paper"}, listed: []string{"Paper", "60.00"}})

	stationery := parkedIDs(t, j, "Stationery")
	if len(stationery) != 1 {
		t.Fatalf("the entry parked: got %v, want one", stationery)
	}
	cancelled := "/journal/parked/" + stationery[0]
	statusOf := func(id string) func(t *testing.T) string {
		return func(t *testing.T) string {
			t.Helper()
			return apiFields(t, j.stack, j.accountant, "/v1/parked-journal-entries/"+id, "status")
		}
	}
	roundTrip(t, v, trip{route: "POST /journal/parked/{id}/cancel", page: cancelled, form: cancelled + "/cancel",
		wrong: map[string]string{"comment": ""}, field: "comment", right: map[string]string{"comment": "Booked twice"},
		read: statusOf(stationery[0]), want: "status=cancelled", done: "The entry is cancelled.",
		list: "/journal?status=cancelled", shown: []string{"Stationery"}})

	waiting := parkedPage(j.withdrawn)
	request := strings.TrimPrefix(apiFields(t, j.stack, j.accountant, "/v1/parked-journal-entries/"+j.withdrawn.String(), "approval_request_id"),
		"approval_request_id=")
	withdrawn := func(t *testing.T) string {
		t.Helper()
		return statusOf(j.withdrawn.String())(t) + " request " + apiFields(t, j.stack, j.accountant, "/v1/approval-requests/"+request, "status")
	}
	roundTrip(t, v, trip{route: "POST /journal/parked/{id}/withdraw", page: waiting, form: waiting + "/withdraw",
		wrong: map[string]string{"comment": ""}, field: "comment", right: map[string]string{"comment": "Wrong period"},
		read: withdrawn, want: "status=parked request status=cancelled", done: "The approval request is withdrawn: the entry is parked again.",
		list: "/journal?status=parked", shown: []string{"Year-end accrual"}, listed: []string{"Year-end accrual", "12,000.00 EUR"}})

	posted := journalPage(j.posted)
	reversal := func(t *testing.T) string {
		t.Helper()
		return apiFields(t, j.stack, j.accountant, "/v1/journal-entries/"+j.posted.String(), "reversed_by_id")
	}
	before := reversal(t)
	roundTrip(t, v, trip{route: "POST /journal/entries/{id}/reverse", page: posted, form: posted + "/reverse",
		wrong: map[string]string{"posting_date": "31.03.2026", "header_text": "Office supplies reversed"}, field: "posting_date",
		right: map[string]string{"posting_date": "2026-03-31"},
		read:  func(t *testing.T) string { t.Helper(); return fmt.Sprint(reversal(t) != before) }, want: "true", done: "The reversal is posted: this is it.",
		detail: posted, shown: []string{"Office supplies", "Reversed", "Open the entry that reversed it"},
		list: "/journal/entries?legal_entity_id=" + j.f.DE.String(), listed: []string{"Office supplies reversed"}})
}

// TestRoundTripsOfClearings: open items cleared (boxes ticked, refused
// first for a date that is none, the boxes kept), an entry parked from
// a template (refused first without its posting date), a template
// retired (a button) and another changed (refused first without its
// name).
func TestRoundTripsOfClearings(t *testing.T) {
	endToEnd(t)
	s := newClearings(t)
	v := visiting(t, s.stack)
	clearings := func(t *testing.T) string {
		t.Helper()
		return fmt.Sprintf("clearings=%d", len(apiItems(t, s.stack, s.ten.Human, "/v1/clearings?legal_entity_id="+s.f.DE.String())))
	}
	roundTrip(t, v, trip{route: "POST /clearings/new", page: s.formPath(), form: "/clearings/new",
		wrong: map[string]string{"item": s.invoice, "item#2": s.payment, "date": "25 March"}, field: "date",
		right: map[string]string{"date": "2026-03-25"},
		read:  clearings, want: "clearings=2", done: "The items are cleared.",
		list: "/clearings?legal_entity_id=" + s.f.DE.String(), shown: []string{"2026-03-25"}})

	insurance := templatePage(s.insurance)
	fromTemplate := func(t *testing.T) string {
		t.Helper()
		n := 0
		for _, pe := range apiItems(t, s.stack, s.ten.Human, "/v1/parked-journal-entries?page_size=100") {
			if pe["header_text"] == "Office rent" && pe["reference"] == "Q1" && pe["posting_date"] == "2026-03-31" {
				n++
			}
		}
		return fmt.Sprintf("parked=%d", n)
	}
	roundTrip(t, v, trip{route: "POST /templates/{id}/park", page: insurance, form: "template-park",
		wrong: map[string]string{"posting_date": "", "reference": "Q1"}, field: "posting_date", right: map[string]string{"posting_date": "2026-03-31"},
		read: fromTemplate, want: "parked=1", done: "The entry is parked. Post it when it is ready.",
		shown: []string{"Office rent", "Q1", "2026-03-31"}, list: "/journal", listed: []string{"Office rent", "1,000.00 EUR"}})

	rent := templatePage(s.rent)
	retired := func(t *testing.T) string {
		t.Helper()
		return apiFields(t, s.stack, s.ten.Human, "/v1/entry-templates/"+s.rent.String(), "status")
	}
	roundTrip(t, v, trip{route: "POST /templates/{id}/retire", page: rent, form: "template-retire",
		read: retired, want: "status=retired", done: "The template is retired.",
		list: "/templates?" + url.Values{"status": {"retired"}}.Encode(), shown: []string{"Monthly rent"}})

	changed := func(t *testing.T) string {
		t.Helper()
		return apiFields(t, s.stack, s.ten.Human, "/v1/entry-templates/"+s.insurance.String(), "name", "reference")
	}
	roundTrip(t, v, trip{route: "POST /templates/{id}/change", page: insurance, form: "template-change",
		wrong: map[string]string{"template_name": "", "reference": "INS"}, field: "template_name",
		right: map[string]string{"template_name": "Insurance, each quarter"},
		read:  changed, want: "name=Insurance, each quarter reference=INS", done: "The template is changed.",
		shown: []string{"Insurance, each quarter", "INS"}, list: "/templates", listed: []string{"Insurance, each quarter"}})
}
