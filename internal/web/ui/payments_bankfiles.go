package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// A released run's bank file (lane scrpay): its pain.001 downloaded as
// written at release (getBankFileContent) and, once transmitted, the
// bank's status report on it recorded (reportBankFileStatus), at the
// file's version with the form's own key.

// The verbs of a bank file's download and report, under the run's
// files; the report's fields and outcomes.
const (
	BankFileContent   = "content"
	BankFileReport    = "report"
	FieldFileOutcome  = "outcome"
	FieldFileRef      = "reference"
	FileOutcomeAccept = "accepted"
	FileOutcomeReject = "rejected"
)

// BankFilePath is a run's bank file's address, which its verbs follow.
func BankFilePath(run, file string) string { return PaymentsPath + "/" + run + "/files/" + file }

// BankFileReportForm is the bank's status report on a transmitted file:
// the file's version, the form's key, what was typed and what is wrong
// with it.
type BankFileReportForm struct {
	ID, Action, CSRF, ETag, Key string
	Outcome, Reference, Reason  string
	OutcomeError, ReasonError   i18n.Key
	Format, Method              string
	ReferenceError              i18n.Key
}

// fileReportForm is the report as a form of its own, under the file's
// table: the outcome as a radio group, the bank's reference and its
// reason for a rejection.
func fileReportForm(f BankFileReportForm) ds.ActionForm {
	outcome := ds.Choices{ID: f.ID + "-outcome", Name: FieldFileOutcome, Legend: ds.M(i18n.FileReportOutcome), Error: keyMsg(f.OutcomeError),
		Items: []ds.Choice{{Value: FileOutcomeAccept, Label: ds.M(i18n.FileReportAccepted), Checked: f.Outcome == FileOutcomeAccept},
			{Value: FileOutcomeReject, Label: ds.M(i18n.FileReportRejected), Checked: f.Outcome == FileOutcomeReject}}}
	reference := msgError(ds.Field{ID: f.ID + "-reference", Name: FieldFileRef, Label: ds.M(i18n.FileReportReference),
		Help: ds.M(i18n.FileReportReferenceHint), Value: f.Reference, Optional: true, Code: true}, f.ReferenceError)
	reason := msgError(ds.Field{Kind: ds.TextAreaField, ID: f.ID + "-reason", Name: FieldComment, Label: ds.M(i18n.FileReportReason),
		Help: ds.M(i18n.FileReportReasonHint), Value: f.Reason, Optional: true}, f.ReasonError)
	return ds.ActionForm{ID: f.ID, Action: f.Action, CSRF: f.CSRF, Hidden: sentHidden(f.ETag, f.Key),
		Title: ds.M(i18n.FileReportTitle, f.Format, f.Method), Help: ds.M(i18n.FileReportHint), Body: ds.Group(outcome, reference, reason),
		Submit: ds.Button{Label: ds.M(i18n.FileReportButton), Submit: true, Attrs: templ.Attributes{"id": f.ID + "-button"}}}
}
