package web

import (
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// A released run's bank files (ADR-0038, lane scrpay): each is
// downloaded, for a person who may read runs, as the pain.001 written at
// release (getBankFileContent, human-only: bank details are inside, so
// agents never read it), and, once transmitted, the bank's status report
// on it is recorded for a person who may transmit files
// (reportBankFileStatus), at the file's version with the form's own key.
// Done, the run's page says so; refused, the run's files are shown on a
// page of their own with the refusal and what was typed.

// maxFileRef is the longest report reference the screen sends.
const maxFileRef = 200

// bankFileRoutes routes a bank file's download and report.
func (s *Server) bankFileRoutes(route func(string, http.HandlerFunc)) {
	file := ui.PaymentsPath + "/{id}/files/{file}/"
	route("GET "+file+ui.BankFileContent, s.signedIn(s.bankFileContent))
	route("POST "+file+ui.BankFileReport, s.signedIn(s.csrf(s.reportBankFile)))
}

// bankFileScreens are the operations each route calls.
var bankFileScreens = map[string][]Operation{
	"GET /payments/{id}/files/{file}/content": {opMe, {ID: "getBankFileContent", HiddenBy: permReadRuns, HumanOnly: true}},
	"POST /payments/{id}/files/{file}/report": append([]Operation{{ID: "reportBankFileStatus", HiddenBy: permTransmitFiles}}, opFiles...),
}

// fileReportTyped is what the person sent in a file's report and what is
// wrong with it; file is the file it is of.
type fileReportTyped struct {
	file, key                     string
	outcome, reference, reason    string
	outcomeErr, refErr, reasonErr i18n.Key
}

// bankFileAt reads the address's run and file; ok is false when the
// answer is written (not found).
func (s *Server) bankFileAt(w http.ResponseWriter, r *http.Request) (uuid.UUID, uuid.UUID, bool) {
	run, err1 := uuid.Parse(r.PathValue("id"))
	file, err2 := uuid.Parse(r.PathValue("file"))
	if err1 != nil || err2 != nil {
		s.notFound(w, r)
		return run, file, false
	}
	return run, file, true
}

// bankFileContent downloads the file as written at release; the API's
// refusal (a file that changed, one that cannot be written again) on a
// page of its own with the way back to the run.
func (s *Server) bankFileContent(w http.ResponseWriter, r *http.Request, p *person) {
	run, file, ok := s.bankFileAt(w, r)
	if !ok {
		return
	}
	res, err := s.API.GetBankFileContent(r.Context(), gen.GetBankFileContentParams{ID: file})
	content, ok := res.(*gen.GetBankFileContentOK)
	if !ok {
		m, known := s.whoami(w, r, p)
		if !known {
			return
		}
		s.unreadIn(w, r, p, m, i18n.BankFileProblems, docRead{op: "getBankFileContent", list: ui.PaymentsPath, to: runPath(run), title: i18n.RunTitle,
			heading: i18n.FileDownloadRefused, back: i18n.RunBack}, res, err)
		return
	}
	sendDownload(w, content.Data, "application/xml", "bank-file-"+file.String()+".xml")
}

// reportBankFile records the bank's report as typed: an outcome is
// chosen, a rejection has its reason and the reference fits, or the
// form is drawn again saying so, nothing sent.
func (s *Server) reportBankFile(w http.ResponseWriter, r *http.Request, p *person) {
	run, file, ok := s.bankFileAt(w, r)
	if !ok {
		return
	}
	ifMatch, key, ok := s.formFields(w, r, filesPath(run), i18n.RunBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	t := fileReportTyped{file: file.String(), key: key, outcome: r.PostForm.Get(ui.FieldFileOutcome),
		reference: strings.TrimSpace(r.PostForm.Get(ui.FieldFileRef)), reason: r.PostForm.Get(ui.FieldComment)}
	if t.outcome != ui.FileOutcomeAccept && t.outcome != ui.FileOutcomeReject {
		t.outcomeErr = i18n.FileReportOutcomeNeeded
	}
	if utf8.RuneCountInString(t.reference) > maxFileRef {
		t.refErr = i18n.FileReportRefTooLong
	}
	t.reasonErr = reasonError(t.reason, t.outcome == ui.FileOutcomeReject)
	if t.reasonErr == i18n.ActionReasonNeeded {
		t.reasonErr = i18n.FileReportReasonNeeded
	}
	if t.outcomeErr != "" || t.refErr != "" || t.reasonErr != "" {
		s.showFiles(w, r, p, m, run, http.StatusUnprocessableEntity, t, nil)
		return
	}
	body := &gen.BankStatusReport{Outcome: t.outcome}
	if t.reference != "" {
		body.Reference = gen.NewOptString(t.reference)
	}
	if strings.TrimSpace(t.reason) != "" {
		body.Reason = gen.NewOptString(t.reason)
	}
	res, err := s.API.ReportBankFileStatus(r.Context(), body, gen.ReportBankFileStatusParams{ID: file, IfMatch: ifMatch, IdempotencyKey: key})
	if _, ok := res.(*gen.ReportBankFileStatusOKHeaders); ok {
		http.Redirect(w, r, runPath(run)+"?done=file_reported", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "reportBankFileStatus", res, err); show {
		t.key = "" // sent: a resubmit after the refusal is a new request
		s.showFiles(w, r, p, m, run, int(prob.Status), t, explainIn(i18n.BankFileProblems, i18n.FileReportRefused, prob, m))
	}
}

// fileActions are a file's download, for a person who may read runs, and
// the bank's report on a transmitted file, for one who may transmit
// files, holding what was typed when it is the file sent.
func fileActions(v *ui.BankFileView, f gen.BankFile, run uuid.UUID, m me, p *person, t fileReportTyped) {
	path := ui.BankFilePath(run.String(), f.ID.String())
	if m.may(permReadRuns) {
		v.Download = path + "/" + ui.BankFileContent
	}
	if f.Status != "transmitted" || !m.may(permTransmitFiles) {
		return
	}
	form := &ui.BankFileReportForm{ID: "report-" + f.ID.String(), Action: path + "/" + ui.BankFileReport, CSRF: p.CSRF, ETag: etag.Format(f.Version),
		Key: uuid.NewString(), Format: f.Format, Method: f.PaymentMethod.Or("")}
	if t.file == f.ID.String() {
		form.Key = keptOrNew(t.key)
		form.Outcome, form.Reference, form.Reason = t.outcome, t.reference, t.reason
		form.OutcomeError, form.ReferenceError, form.ReasonError = t.outcomeErr, t.refErr, t.reasonErr
	}
	v.Report = form
}
