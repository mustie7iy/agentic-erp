package web

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// transmittedFileJSON is a run's file the bank was sent, at version 5.
func transmittedFileJSON(id, run uuid.UUID) string {
	return fmt.Sprintf(`{"items":[{"id":%q,"version":5,"created_at":"2026-10-22T10:00:00Z","created_by":%q,"updated_at":"2026-10-22T10:00:00Z",
		"payment_run_id":%q,"payment_method":"T","format":"pain.001.001.09","status":"transmitted"}]}`, id, uuid.NewString(), run)
}

// TestBankFilesStubbed: a run's transmitted file offers its download and
// the bank's report; the download sends the file as the API gives it and
// a refusal is said on a page of its own; the report goes at the file's
// version, its outcome, reference and reason checked before the API; a
// refusal draws the files again with what was typed; a person who may
// only read runs downloads without a report; addresses naming nothing
// are not found.
func TestBankFilesStubbed(t *testing.T) {
	run, file := uuid.New(), uuid.New()
	st := &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":         answer(200, meJSON(permReadRuns, permTransmitFiles)),
		"GET /v1/bank-files": answer(200, transmittedFileJSON(file, run)),
		"GET /v1/bank-files/" + file.String() + "/content": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/xml")
			_, _ = w.Write([]byte("<Document/>")) // a test's own stub: a failed write fails the assertion below
		},
	}}
	_, b, token := stubStack(t, st)
	files := ui.BankFilePath(run.String(), file.String())
	p := b.get(filesPath(run))
	status(t, "the files", p, http.StatusOK)
	if !strings.Contains(p.body, `href="`+files+"/"+ui.BankFileContent+`"`) {
		t.Error("the files: got no download")
	}
	d := b.get(files + "/" + ui.BankFileContent)
	if d.status != http.StatusOK || d.body != "<Document/>" || !strings.Contains(d.header.Get("Content-Disposition"), "bank-file-"+file.String()+".xml") {
		t.Errorf("the download: got %d %q %q", d.status, d.body, d.header.Get("Content-Disposition"))
	}
	st.routes["GET /v1/bank-files/"+file.String()+"/content"] = answer(409, problemJSON(409, "payments.bank_file_changed"))
	r := b.get(files + "/" + ui.BankFileContent)
	status(t, "a file changed", r, http.StatusConflict)
	holds(t, "a file changed", r.page(t).mainText(), "The bank file could not be downloaded", "its content changed")
	action := files + "/" + ui.BankFileReport
	v := formValues(p.page(t).form(action))
	var got sentCall
	st.routes["POST /v1/bank-files/"] = receive(&got, 200, reportedFileJSON(file, run))
	form := func(outcome, ref, reason string) url.Values {
		return url.Values{"csrf_token": {token}, ui.FieldIfMatch: {v.Get(ui.FieldIfMatch)}, ui.FieldIdempotency: {v.Get(ui.FieldIdempotency)},
			ui.FieldFileOutcome: {outcome}, ui.FieldFileRef: {ref}, ui.FieldComment: {reason}}
	}
	r = b.do(http.MethodPost, action, form("", strings.Repeat("r", 201), ""))
	status(t, "a wrong report", r, http.StatusUnprocessableEntity)
	holds(t, "a wrong report", r.page(t).mainText(), "Choose what the bank reported.", "at most 200 characters")
	holds(t, "a rejection without its reason", b.do(http.MethodPost, action, form(ui.FileOutcomeReject, "", "")).page(t).mainText(),
		"Enter the bank's reason for the rejection.")
	if got.body != "" {
		t.Error("a wrong report: got it sent")
	}
	r = b.do(http.MethodPost, action, form(ui.FileOutcomeReject, " PAIN002-7 ", "Account closed"))
	if r.status != http.StatusSeeOther || r.location() != runPath(run)+"?done=file_reported" {
		t.Fatalf("the report: got %d to %q", r.status, r.location())
	}
	if got.ifMatch != `"5"` || got.body != `{"outcome":"rejected","reference":"PAIN002-7","reason":"Account closed"}` {
		t.Errorf("the report: got %s at %q", got.body, got.ifMatch)
	}
	st.routes["POST /v1/bank-files/"] = receive(&got, 200, reportedFileJSON(file, run))
	b.do(http.MethodPost, action, form(ui.FileOutcomeAccept, "", ""))
	if got.body != `{"outcome":"accepted"}` {
		t.Errorf("an acceptance: got %s", got.body)
	}
	st.routes["POST /v1/bank-files/"] = answer(409, problemJSON(409, "payments.invalid_status"))
	r = b.do(http.MethodPost, action, form(ui.FileOutcomeAccept, "PAIN002-8", ""))
	status(t, "refused", r, http.StatusConflict)
	holds(t, "refused", r.page(t).mainText(), "The bank's report was not recorded", "already recorded")
	if !strings.Contains(r.body, `value="PAIN002-8"`) {
		t.Error("refused: got the reference typed lost")
	}
	status(t, "a download naming none", b.get(ui.PaymentsPath+"/x/files/y/"+ui.BankFileContent), http.StatusNotFound)
	status(t, "a report naming none", b.do(http.MethodPost, ui.PaymentsPath+"/"+run.String()+"/files/y/"+ui.BankFileReport, form("", "", "")),
		http.StatusNotFound)
	st.routes["GET /v1/me"] = answer(200, meJSON(permReadRuns))
	if p = b.get(filesPath(run)); strings.Contains(p.body, `action="`+action+`"`) {
		t.Error("a reader: got the report offered")
	}
	st.routes["GET /v1/me"] = answer(200, meJSON())
	status(t, "a download refused", b.get(files+"/"+ui.BankFileContent), http.StatusConflict)
}

// gapStatementJSON is the stubbed statement in gap, or with its gap
// accepted by the principal.
func gapStatementJSON(id uuid.UUID, accepted uuid.UUID) string {
	s := strings.Replace(bankStatementJSON(id), `"status":"in_review"`, `"status":"gap"`, 1)
	if accepted != uuid.Nil {
		s = strings.Replace(bankStatementJSON(id), `"status":"in_review"`,
			fmt.Sprintf(`"status":"in_review","gap_accepted_at":"2026-10-21T09:00:00Z","gap_accepted_by":%q,"gap_reason":"Bank holiday"`, accepted), 1)
	}
	return s
}

// TestStatementGapStubbed: a statement in gap offers its acceptance to a
// person who may accept gaps; a reason missing is said and nothing sent;
// accepted at the statement's version, its page says so; refused, the
// page says why; once accepted, the page says by whom, when and why; a
// person who may not accept is offered nothing; an address naming none
// is not found.
func TestStatementGapStubbed(t *testing.T) {
	id, who := uuid.New(), uuid.New()
	stmt := gapStatementJSON(id, uuid.Nil)
	st := &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":              answer(200, meJSON(permReadStatements, permAcceptGaps)),
		"GET /v1/principal-names": answer(200, fmt.Sprintf(`{"items":[{"id":%q,"display_name":"Alex Accountant","kind":"human"}]}`, who)),
		"GET /v1/house-banks":     answer(200, `{"items":[]}`),
		"GET /v1/bank-statements/": func(w http.ResponseWriter, r *http.Request) {
			switch {
			case strings.HasSuffix(r.URL.Path, "/matches"), strings.HasSuffix(r.URL.Path, "/rules"):
				answer(200, `{"items":[]}`)(w, r)
			default:
				w.Header().Set("ETag", `"4"`)
				answer(200, stmt)(w, r)
			}
		},
	}}
	_, b, token := stubStack(t, st)
	path := statementPath(id)
	p := b.get(path)
	status(t, "the statement", p, http.StatusOK)
	action := path + "/" + ui.StatementGapVerb
	v := formValues(p.page(t).form(action))
	var got sentCall
	st.routes["POST /v1/bank-statements/"+id.String()+":acceptGap"] = receive(&got, 200, stmt)
	form := func(reason string) url.Values {
		return url.Values{"csrf_token": {token}, ui.FieldIfMatch: {v.Get(ui.FieldIfMatch)}, ui.FieldIdempotency: {v.Get(ui.FieldIdempotency)},
			ui.FieldComment: {reason}}
	}
	status(t, "no reason", b.do(http.MethodPost, action, form(" ")), http.StatusUnprocessableEntity)
	if got.body != "" {
		t.Error("no reason: got it sent")
	}
	r := b.do(http.MethodPost, action, form("Bank holiday"))
	if r.status != http.StatusSeeOther || r.location() != path+"?done=gap_accepted" || got.ifMatch != `"4"` || got.body != `{"reason":"Bank holiday"}` {
		t.Fatalf("the acceptance: got %d to %q with %s at %q", r.status, r.location(), got.body, got.ifMatch)
	}
	st.routes["POST /v1/bank-statements/"+id.String()+":acceptGap"] = answer(409, problemJSON(409, "payments.statement_not_in_gap"))
	r = b.do(http.MethodPost, action, form("Bank holiday"))
	status(t, "refused", r, http.StatusConflict)
	holds(t, "refused", r.page(t).mainText(), "The gap was not accepted", "no longer in gap")
	stmt = gapStatementJSON(id, who)
	holds(t, "accepted", b.get(path+"?done=gap_accepted").page(t).mainText(), "The gap is accepted.", "Alex Accountant", "Bank holiday")
	st.routes["GET /v1/me"] = answer(200, meJSON(permReadStatements))
	stmt = gapStatementJSON(id, uuid.Nil)
	if p = b.get(path); strings.Contains(p.body, `action="`+action+`"`) {
		t.Error("a reader: got the acceptance offered")
	}
	status(t, "an address naming none", b.do(http.MethodPost, ui.UploadPath+"/x/"+ui.StatementGapVerb, form("x")), http.StatusNotFound)
}

// reportedFileJSON is the file once the bank's report is recorded.
func reportedFileJSON(id, run uuid.UUID) string {
	return fmt.Sprintf(`{"id":%q,"version":6,"created_at":"2026-10-22T10:00:00Z","created_by":%q,"updated_at":"2026-10-22T10:00:00Z",
		"payment_run_id":%q,"payment_method":"T","format":"pain.001.001.09","status":"acknowledged"}`, id, uuid.NewString(), run)
}

// TestScrpayProblemsAnswerable holds lane scrpay's problem catalogs to
// the contract as TestScreensAgainstTheContract holds the others: every
// code they explain is one the API answers generally or one of the
// lane's screens' operations answer (operations_test.go is a guarded
// file, which a screens-only change does not touch).
func TestScrpayProblemsAnswerable(t *testing.T) {
	ops, codes := contract(t)
	answerable := map[string]bool{}
	for _, c := range codes {
		answerable[c] = true
	}
	for _, calls := range scrpayScreens {
		for _, call := range calls {
			for _, c := range ops[call.ID].ProblemCodes {
				answerable[c] = true
			}
		}
	}
	for _, explained := range []map[string]i18n.Key{i18n.BankFileProblems, i18n.GapProblems, i18n.PayablesScrProblems, i18n.EInvoiceProblems} {
		for code := range explained {
			if !answerable[code] {
				t.Errorf("problem %s: explained by the lane's catalog, but no operation its screens call answers it", code)
			}
		}
	}
}
