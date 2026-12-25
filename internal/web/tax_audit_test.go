package web

import (
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// stubbedAuditFile is an audit file of the registration in the status.
func stubbedAuditFile(id, registration uuid.UUID, status string) gen.TaxAuditFile {
	day := time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)
	f := gen.TaxAuditFile{ID: id, RegistrationID: registration, RegistrationCode: "AE-VAT", From: day, To: day.AddDate(0, 3, -1), FormatVersion: "FAFv1.0.0",
		Status: status, OperationID: uuid.New(), RequestedBy: uuid.New(), RequestedByName: "Tariq Tax", CreatedAt: day.AddDate(0, 3, 2), Version: 1,
		Companies: []gen.TaxAuditFileCompany{{LegalEntityID: uuid.New(), CompanyCode: "3000"}}}
	if status == "ready" {
		f.SHA256, f.SizeBytes, f.ReadyAt = gen.NewOptString(strings.Repeat("ab12cd34", 8)), gen.NewOptInt64(20480), gen.NewOptDateTime(f.CreatedAt)
		f.PurchaseLines, f.SupplyLines, f.LedgerLines = gen.NewOptInt32(12), gen.NewOptInt32(34), gen.NewOptInt32(560)
	}
	return f
}

// TestTaxAuditFilesStubbed: the registration's page leads to its files
// for a person who may read them where the registration is the FTA's
// (the API has no files of another's, and the link is not shown where
// the FTA's registrations cannot be read); the files are listed newest first as
// the API gives them; a period typed wrong is said at its field with what
// was typed kept, and a period sent is the API's operation, after which
// the person goes to the file's page; the file's page shows its tables'
// rows and fingerprint and downloads it as the API gives it; refusals
// are said.
func TestTaxAuditFilesStubbed(t *testing.T) {
	registration, ready, queued := uuid.New(), uuid.New(), uuid.New()
	var sent []string
	st := &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me": answer(200, meJSON(permReadRegistrations, permReadAuditFiles, permGenerateAuditFiles)),
		"GET /v1/tax-registrations/" + registration.String() + "/periods": answer(200, periodsJSON(registration)),
		"GET /v1/tax-registrations":                                       answer(200, registrationsJSON(registration, uuid.New(), uuid.New())),
		"GET /v1/tax-audit-files": answerOf(t, &gen.TaxAuditFilePage{Items: []gen.TaxAuditFile{stubbedAuditFile(ready, registration, "ready"),
			stubbedAuditFile(queued, registration, "queued")}, NextPageToken: gen.NewOptString("f2")}),
		"GET /v1/tax-audit-files/": func(w http.ResponseWriter, r *http.Request) {
			f := stubbedAuditFile(ready, registration, "ready")
			answerOf(t, &f)(w, r)
		},
		"GET /v1/tax-audit-files/" + ready.String() + "/content": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/csv")
			_, _ = io.WriteString(w, "a,b\n1,2\n") // a stub's write to the test's own recorder
		},
		"POST /v1/tax-audit-files": func(w http.ResponseWriter, r *http.Request) {
			raw, _ := io.ReadAll(r.Body) // the stub's request body is the test's own
			sent = append(sent, string(raw))
			answer(202, operationJSON(uuid.New(), "tax.audit_file", "queued", `"/v1/tax-audit-files/`+queued.String()+`"`, ""))(w, r)
		},
	}}
	_, b, token := stubStack(t, st)
	list := auditFilesPath(registration)
	holds(t, "the registration", b.get(registrationPath(registration)).page(t).raw, `href="`+list+`"`)
	if asked := st.queriesWith("authority", "FTA"); len(asked) != 1 || asked[0].Get("page_size") != "500" {
		t.Errorf("the FTA's registrations: got %v asked, want one page of 500", asked)
	}
	for name, answered := range map[string]http.HandlerFunc{"another authority's": answer(200, registrationsJSON(uuid.New(), uuid.New(), uuid.New())),
		"the FTA's unread": answer(403, problemJSON(403, "auth.forbidden"))} {
		t.Run(name, func(t *testing.T) {
			st.routes["GET /v1/tax-registrations"] = answered
			r := b.get(registrationPath(registration))
			status(t, name, r, http.StatusOK)
			if strings.Contains(r.body, list) {
				t.Errorf("%s registration: got a link to %s, want none", name, list)
			}
		})
	}
	page := b.get(list).page(t)
	holds(t, "the files", page.mainText(), "VAT audit files", "AE-VAT", "Ready", "Being written", "Tariq Tax", "20,480", "Generate the file")
	holds(t, "the files", page.raw, `href="`+auditFilePath(ready)+`"`, "page=f2")

	post := func(fields url.Values) response {
		fields.Set("csrf_token", token)
		fields.Set("idempotency_key", uuid.NewString())
		return b.do(http.MethodPost, list, fields)
	}
	for name, tc := range map[string]struct {
		from, to, says string
	}{"no start": {"", "2026-06-30", "date"}, "an end before the start": {"2026-06-30", "2026-04-01", "on or after its first day"}} {
		t.Run(name, func(t *testing.T) {
			r := post(url.Values{"from": {tc.from}, "to": {tc.to}})
			status(t, name, r, http.StatusUnprocessableEntity)
			holds(t, name, r.page(t).raw, tc.to)
		})
	}
	if len(sent) != 0 {
		t.Errorf("periods that are not valid: got %q sent, want none", sent)
	}
	r := post(url.Values{"from": {"2026-04-01"}, "to": {"2026-06-30"}})
	if want := auditFilePath(queued) + "?done=queued"; r.status != http.StatusSeeOther || r.location() != want {
		t.Errorf("generated: got %d to %q, want 303 to %q", r.status, r.location(), want)
	}
	if len(sent) != 1 || !strings.Contains(sent[0], `"from":"2026-04-01"`) || !strings.Contains(sent[0], `"registration_id":"`+registration.String()+`"`) {
		t.Errorf("sent: got %q, want the registration and the period", sent)
	}
	if got := queuedFile(gen.Operation{}, registration); got != list+"?done=queued" {
		t.Errorf("an operation naming no file: got %q, want the registration's files", got)
	}
	st.routes["POST /v1/tax-audit-files"] = answer(422, problemJSON(422, "tax.audit_file_not_fta"))
	r = post(url.Values{"from": {"2026-04-01"}, "to": {"2026-06-30"}})
	status(t, "refused", r, http.StatusUnprocessableEntity)
	holds(t, "refused", r.page(t).mainText(), "The file was not generated", "UAE Federal Tax Authority")

	file := b.get(auditFilePath(ready) + "?done=queued").page(t)
	holds(t, "the file", file.mainText(), "VAT audit file", "3000", "FAFv1.0.0", "560", "ab12cd", "The file is being written")
	holds(t, "the file", file.raw, `href="`+auditFilePath(ready)+ui.ContentSuffix+`"`)
	csv := b.get(auditFilePath(ready) + ui.ContentSuffix)
	if csv.status != http.StatusOK || csv.body != "a,b\n1,2\n" || !strings.Contains(csv.header.Get("Content-Disposition"), "faf-"+ready.String()) {
		t.Errorf("the download: got %d %q %q", csv.status, csv.body, csv.header.Get("Content-Disposition"))
	}
	st.routes["GET /v1/tax-audit-files/"+ready.String()+"/content"] = answer(409, problemJSON(409, "tax.audit_file_not_ready"))
	status(t, "a file not ready", b.get(auditFilePath(ready)+ui.ContentSuffix), http.StatusConflict)
	st.routes["GET /v1/tax-audit-files/"] = answer(404, problemJSON(404, "request.not_found"))
	status(t, "a file unknown", b.get(auditFilePath(ready)), http.StatusNotFound)
	st.routes["GET /v1/tax-audit-files"] = answer(422, problemJSON(422, "tax.audit_file_not_fta"))
	r = b.get(list)
	status(t, "not the FTA's", r, http.StatusUnprocessableEntity)
	if strings.Contains(r.body, "Generate the file") {
		t.Error("a registration that is not the FTA's: got the generation offered")
	}
	for name, path := range map[string]string{"list": ui.TaxRegistrationsPath + "/x" + ui.AuditFilesSuffix, "file": ui.TaxAuditFilesPath + "/x",
		"content": ui.TaxAuditFilesPath + "/x" + ui.ContentSuffix} {
		status(t, name+" not an id", b.get(path), http.StatusNotFound)
	}
	status(t, "generate not an id", b.do(http.MethodPost, ui.TaxRegistrationsPath+"/x"+ui.AuditFilesSuffix, url.Values{"csrf_token": {token}}),
		http.StatusNotFound)
}
