package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// oversightComponents are the background jobs' and the audit evidence's
// screens (batch 135, lane oversight) and their parts, with the variants
// their branches need.
func oversightComponents() map[string]templ.Component {
	r := refusal()
	return map[string]templ.Component{
		"OversightJobs":                 OversightJobs(signedIn(), oversightJobsOf(true)),
		"oversight jobs plain":          oversightJobsPage(oversightJobsOf(false)),
		"oversight jobs refused":        oversightJobsPage(OversightJobList{Refusal: &r}),
		"oversight jobs invalid":        oversightJobsPage(OversightJobList{Invalid: true}),
		"OversightJob":                  OversightJob(signedIn(), oversightJobOf(true)),
		"oversight job ended":           oversightJobDocument(oversightJobOf(false)),
		"OversightJobStatus":            OversightJobStatus(oversightJobOf(true)),
		"OversightExports":              OversightExports(signedIn(), oversightExportsOf(true)),
		"oversight exports plain":       oversightExportsPage(oversightExportsOf(false)),
		"oversight exports refused":     oversightExportsPage(OversightExportList{Refusal: &r}),
		"oversight exports invalid":     oversightExportsPage(OversightExportList{Invalid: true}),
		"OversightExport":               OversightExport(signedIn(), oversightExportOf(true)),
		"oversight export queued":       oversightExportDocument(oversightExportOf(false)),
		"oversight export no addresses": oversightExportDocument(oversightExportWithout()),
		"OversightExportStatus":         OversightExportStatus(oversightExportOf(false)),
		"OversightExportFormPage":       OversightExportFormPage(signedIn(), oversightExportFormOf(true)),
		"oversight export form plain":   oversightExportFormPage(oversightExportFormOf(false)),
		"oversight export form none":    oversightExportFormPage(OversightExportForm{CSRF: "c", Key: "k"}),
		"oversight export form barred":  oversightExportFormPage(OversightExportForm{Barred: true}),
		"OversightVerifyFormPage":       OversightVerifyFormPage(signedIn(), oversightVerifyFormOf(true)),
		"oversight verify form plain":   oversightVerifyFormPage(oversightVerifyFormOf(false)),
		"oversight verify form barred":  oversightVerifyFormPage(OversightVerifyForm{Barred: true}),
	}
}

// oversightJobsOf is the jobs' list with a job of a kind the workspace
// has words for and one it does not, of a status it does not know, a
// next page; or one row and nothing more.
func oversightJobsOf(full bool) OversightJobList {
	total := int64(10)
	row := OversightJobRow{Path: OversightJobPath("1"), Kind: Label{Key: i18n.OversightKindVerify, Raw: "audit.verify"},
		Status: Label{Key: i18n.OperationSucceeded, Raw: "succeeded"}, Done: 10, Total: &total, By: Name{Text: "Avery"}, Started: day}
	if !full {
		return OversightJobList{Rows: []OversightJobRow{row}}
	}
	other := row
	other.Kind, other.Status, other.Total = Label{Raw: "x.y"}, Label{Raw: "paused"}, nil
	return OversightJobList{Status: "succeeded", Kind: "audit.verify", Rows: []OversightJobRow{row, other}, More: OversightJobsPath + "?page=t",
		Tabs: []StatusTab{{Label: i18n.OversightTabAll, Path: OversightJobsPath}, {Label: i18n.OperationSucceeded,
			Path: OversightJobsPath + "?status=succeeded", Current: true}}}
}

// oversightJobOf is a job's page: running, with its cancellation, just
// asked, with a refusal; or ended, with a check's verdict broken, its
// result, the problem that failed it and the way to the evidence.
func oversightJobOf(running bool) OversightJobPage {
	d := OversightJobPage{ID: "1", Kind: Label{Key: i18n.OversightKindVerify, Raw: "audit.verify"}, By: Name{Text: "Avery"},
		UpdatedBy: Name{Text: "Avery"}, Started: day, Updated: day, Done: 4}
	if running {
		r := refusal()
		d.Status, d.State, d.Running, d.Notice, d.Refusal = Label{Key: i18n.OperationRunning, Raw: "running"}, "running", true, i18n.OversightDoneVerified, &r
		d.Cancel = &OversightAction{Action: OversightJobCancelPath("1"), CSRF: "c", Key: "k"}
		return d
	}
	broken := int64(7)
	e := refusal()
	d.Status, d.State, d.Resource, d.Exports = Label{Key: i18n.OperationFailed, Raw: "failed"}, "failed", "/v1/operations/1", OversightExportsPath
	d.Chain = &OversightChain{LastSeq: 9, Checked: 9, Anchors: 1, FirstBroken: &broken}
	d.Result, d.Error = []OversightResult{{Name: "count", Value: "3"}}, &e
	return d
}

// oversightExportsOf is the exports' list with the company filter, a row
// of a status the workspace does not know, a next page and both ways on;
// or one row and nothing more.
func oversightExportsOf(full bool) OversightExportList {
	row := OversightExportRow{Path: OversightExportPath("1"), Companies: "1000, 2000", From: day, To: day,
		Status: Label{Key: i18n.OversightExportCompletedStatus, Raw: "completed"}, By: "Avery", Requested: day}
	if !full {
		return OversightExportList{Rows: []OversightExportRow{row}}
	}
	other := row
	other.Status = Label{Raw: "archived"}
	return OversightExportList{Status: "completed", Companies: []Option{{Value: "c1", Text: "Maple", Selected: true}},
		Rows: []OversightExportRow{row, other}, More: OversightExportsPath + "?page=t", New: NewOversightExportPath, Verify: OversightVerifyPath,
		Tabs: []StatusTab{{Label: i18n.OversightTabAll, Path: OversightExportsPath}}}
}

// oversightExportOf is an export's page: completed with client
// addresses, its files in parts, the chain verified, just requested; or
// queued and failed.
func oversightExportOf(completed bool) OversightExportPage {
	d := OversightExportPage{ID: "1", Companies: "1000", By: "Avery", From: day, To: day, Requested: day}
	if !completed {
		d.Status, d.Queued = Label{Key: i18n.OversightExportQueued, Raw: "queued"}, true
		d.Failure = &Refusal{ID: "f", Title: i18n.OversightExportFailedTitle, Fallback: "x.y", Code: "x.y"}
		return d
	}
	records, size := int32(4), int64(120)
	d.Status, d.Completed, d.WithAddresses, d.Notice = Label{Key: i18n.OversightExportCompletedStatus, Raw: "completed"}, &day, true,
		i18n.OversightDoneRequested
	d.Counts = &OversightCounts{Events: 4, Entries: 2, Decisions: 1}
	d.Chain = &OversightChain{Verified: true, LastSeq: 9, Checked: 9, Anchors: 1}
	d.Files = []OversightFile{{Name: "manifest.json", Path: OversightExportFilePath("1", "manifest.json"), SHA256: "ab"},
		{Name: "audit_events.part-1.jsonl", Path: OversightExportFilePath("1", "audit_events.part-1.jsonl"), SHA256: "cd", Part: 1,
			Records: &records, Size: &size}}
	return d
}

// oversightExportFormOf is the export's form: each field wrong and the
// companies' choice too, with a refusal; or filled in.
func oversightExportFormOf(wrong bool) OversightExportForm {
	f := OversightExportForm{CSRF: "c", Key: "k", Companies: []OversightChoice{{Value: "c1", Text: "Maple", Chosen: true}, {Value: "c2", Text: "Oak"}},
		Values: map[string]string{FieldFrom: "2026-11-01", FieldTo: "2026-11-30"}}
	if wrong {
		r := refusal()
		f.Refusal = &r
		f.Errors = map[string]FormSaid{FieldFrom: {Key: i18n.OversightDateNeeded}, FieldOversightCompanies: {Code: "x.y"}}
	}
	return f
}

// oversightVerifyFormOf is the check's form: a number wrong, with a
// refusal; or empty.
func oversightVerifyFormOf(wrong bool) OversightVerifyForm {
	f := OversightVerifyForm{CSRF: "c", Key: "k"}
	if wrong {
		r := refusal()
		f.Refusal = &r
		f.Values = map[string]string{FieldOversightFromSeq: "x"}
		f.Errors = map[string]FormSaid{FieldOversightFromSeq: {Key: i18n.OversightSeqInvalid}}
	}
	return f
}

// oversightExportWithout is a completed export without client addresses,
// as an export read before its completion time was known would show.
func oversightExportWithout() OversightExportPage {
	d := oversightExportOf(true)
	d.WithAddresses, d.Completed, d.Notice = false, nil, ""
	return d
}
