package web

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// TestSaveAsTemplateStubbed: the new entry's form offers its save as a
// template to a person who may park; a name left out is said at its
// field, sending nothing, with the lines kept; saved, the person goes to
// the template's page; a name the company has is said at the field.
func TestSaveAsTemplateStubbed(t *testing.T) {
	toronto, dubai, saved := uuid.New(), uuid.New(), uuid.New()
	st := todayStub(toronto, dubai, nil)
	var sent []string
	st.routes["POST /v1/entry-templates"] = func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body) // the stub's request body is the test's own
		sent = append(sent, string(raw))
		answer(201, templateJSON(saved, toronto, uuid.New(), "active", ""))(w, r)
	}
	_, b, _ := stubStack(t, st)
	p := b.get(ui.NewEntryPath + "?" + ui.FieldCompany + "=" + toronto.String()).page(t)
	if byID(p, "entry-template-button") == nil {
		t.Fatal("the new entry: no save as a template offered")
	}
	v := withLines(formValues(p.form(ui.NewEntryPath)), pair("1.00")...)
	r := b.do(http.MethodPost, ui.NewEntryTemplatePath, v)
	status(t, "no name", r, http.StatusUnprocessableEntity)
	holds(t, "no name", r.page(t).mainText(), "Enter the template's name.")
	if len(sent) != 0 {
		t.Errorf("no name: got %q sent, want nothing", sent)
	}
	v.Set(ui.FieldTemplateName, "Monthly rent")
	r = b.do(http.MethodPost, ui.NewEntryTemplatePath, v)
	if want := templatePath(saved) + "?done=saved"; r.status != http.StatusSeeOther || r.location() != want {
		t.Fatalf("saved: got %d to %q, want 303 to %q", r.status, r.location(), want)
	}
	if len(sent) != 1 || !strings.Contains(sent[0], `"name":"Monthly rent"`) || strings.Contains(sent[0], "posting_date") {
		t.Errorf("sent: got %q, want the name and no dates", sent)
	}
	st.routes["POST /v1/entry-templates"] = answer(409, problemJSON(409, "ledger.template_name_taken"))
	r = b.do(http.MethodPost, ui.NewEntryTemplatePath, v)
	status(t, "a name taken", r, http.StatusConflict)
	page := r.page(t)
	holds(t, "a name taken", page.mainText(), "The company has a template of this name already.")
	if got := field(page.doc, ui.FieldTemplateName); got != "Monthly rent" {
		t.Errorf("a name taken: got %q kept, want the name typed", got)
	}
	v.Del("idempotency_key")
	status(t, "no key", b.do(http.MethodPost, ui.NewEntryTemplatePath, v), http.StatusBadRequest)
}

// TestTemplateChangeStubbed: a template's owner changes its name,
// reference, header text and schedule at its version: only what differs
// is sent, an emptied text and a schedule taken off as null; what is
// wrong is said at its field, sending nothing, with what was typed kept;
// the API's refusal is said; the page says the change is done.
func TestTemplateChangeStubbed(t *testing.T) {
	me, id, company := uuid.New(), uuid.New(), uuid.New()
	mine := fmt.Sprintf(`,"owner_id":%q,"reference":"RENT","header_text":"Office rent","schedule":{"frequency":"monthly","day_of_month":1,
		"starts_on":"2026-11-01","occurrences":12}`, me)
	st := templateStub(me, id, company, "active", mine, permReadEntries, permParkEntries, permReadCompanies)
	var sent []string
	st.routes["PATCH /v1/entry-templates/"] = func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body) // the stub's request body is the test's own
		sent = append(sent, r.Header.Get("If-Match")+" "+string(raw))
		w.Header().Set("ETag", `"4"`)
		answer(200, templateJSON(id, company, uuid.New(), "active", mine))(w, r)
	}
	_, b, _ := stubStack(t, st)
	page := b.get(templatePath(id)).page(t)
	action := templatePath(id) + "/" + ui.TemplateChange
	form := formValues(page.form(action))
	if form.Get(ui.FieldTemplateName) != "Monthly rent" || form.Get(ui.FieldOccurrences) != "12" || form.Get(ui.FieldFrequency) != "monthly" {
		t.Fatalf("the change: got %v, want the template as it is", form)
	}
	send := func(change url.Values) response {
		v := url.Values{}
		for k, vs := range form {
			v[k] = vs
		}
		for k, vs := range change {
			v[k] = vs
		}
		v.Set("idempotency_key", uuid.NewString())
		return b.do(http.MethodPost, action, v)
	}
	for name, tc := range map[string]struct {
		change url.Values
		says   string
	}{
		"no name":            {url.Values{ui.FieldTemplateName: {""}}, "Enter the template's name."},
		"a day that is no":   {url.Values{ui.FieldDayOfMonth: {"32"}}, "Enter a day from 1 to 31."},
		"no start":           {url.Values{ui.FieldStartsOn: {""}}, "date"},
		"an end and a count": {url.Values{ui.FieldEndsOn: {"2027-10-01"}}, "not both"},
		"a count too large":  {url.Values{ui.FieldOccurrences: {"1201"}}, "from 1 to 1,200"},
		"an end that is no":  {url.Values{ui.FieldEndsOn: {"soon"}, ui.FieldOccurrences: {""}}, "date"},
		"a long reference":   {url.Values{ui.FieldReference: {strings.Repeat("r", 41)}}, "40"},
	} {
		t.Run(name, func(t *testing.T) {
			r := send(tc.change)
			status(t, name, r, http.StatusUnprocessableEntity)
			holds(t, name, r.page(t).mainText(), tc.says)
		})
	}
	if len(sent) != 0 {
		t.Fatalf("changes that are not valid: got %q sent, want nothing", sent)
	}
	r := send(url.Values{ui.FieldTemplateName: {"Rent"}, ui.FieldReference: {""}, ui.FieldFrequency: {""}})
	if want := templatePath(id) + "?done=changed"; r.status != http.StatusSeeOther || r.location() != want {
		t.Fatalf("changed: got %d to %q, want 303 to %q", r.status, r.location(), want)
	}
	if want := `"3" {"name":"Rent","reference":null,"schedule":null}`; len(sent) != 1 || sent[0] != want {
		t.Errorf("sent: got %q, want %q", sent, want)
	}
	send(url.Values{ui.FieldHeaderText: {"Rent of the office"}, ui.FieldFrequency: {"quarterly"}, ui.FieldOccurrences: {""},
		ui.FieldEndsOn: {"2027-10-01"}})
	if want := `{"header_text":"Rent of the office","schedule":{"frequency":"quarterly","day_of_month":1,"starts_on":"2026-11-01","ends_on":"2027-10-01"}}`; len(sent) != 2 || !strings.HasSuffix(sent[1], want) {
		t.Errorf("sent: got %q, want %q last", sent, want)
	}
	holds(t, "done", b.get(templatePath(id)+"?done=changed").page(t).mainText(), "The template is changed.")
	st.routes["PATCH /v1/entry-templates/"] = answer(409, problemJSON(409, "ledger.template_name_taken"))
	r = send(url.Values{ui.FieldTemplateName: {"Taken"}})
	status(t, "a name taken", r, http.StatusConflict)
	holds(t, "a name taken", r.page(t).mainText(), "The company has a template of this name already.", "The template was not changed")
	st.routes["GET /v1/entry-templates/"] = answer(404, problemJSON(404, "request.not_found"))
	status(t, "a template gone", send(nil), http.StatusNotFound)
	status(t, "not an id", b.do(http.MethodPost, ui.TemplatesPath+"/x/"+ui.TemplateChange, url.Values{}), http.StatusNotFound)
}
