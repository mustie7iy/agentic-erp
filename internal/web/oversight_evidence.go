package web

import (
	"io"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The audit evidence exports (ADR-0011 As built, T101a): their list,
// newest first, by status and by a company they cover, and an export's
// page. While an export is queued its page asks for its status again, as
// a job's does, until the exporter has written it; completed, the page
// shows what it holds, the check of the audit chain the exporter made,
// and its files, the manifest first, each downloaded as the API hands it
// out: streamed, never cached, never shown in the page. The API checks
// each file's SHA-256 before it hands it out, and hands the audit events
// of an export made with client addresses only to a person who also reads
// audit events; its refusal is said on a page of its own.

// oversightManifest is the manifest's file name, which every completed
// export has and the export's manifest_sha256 checks.
const oversightManifest = "manifest.json"

// oversightFileName is a file's name as a download's name may hold it;
// another name the API answers for is downloaded under the export's id.
var oversightFileName = regexp.MustCompile(`^[a-z0-9_.-]{1,64}$`)

// oversightExportList is the exports' list.
func (s *Server) oversightExportList(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	q := r.URL.Query()
	asked, company := q.Get(ui.FieldStatus), q.Get(ui.FieldCompany)
	companyID, companyErr := uuid.Parse(company)
	l := ui.OversightExportList{Tabs: statusTabsOf(ui.OversightExportsFor, q, oversightExportViews, oversightExportStatuses, i18n.OversightTabAll),
		Status: asked, Companies: companyOptions(s.companies(r.Context(), m), company),
		Invalid: !slices.Contains(oversightExportViews, asked) || (company != "" && companyErr != nil)}
	if m.may(permOversightExport) {
		l.New = ui.NewOversightExportPath
	}
	if m.may(permOversightVerify) {
		l.Verify = ui.OversightVerifyPath
	}
	status := http.StatusOK
	if l.Invalid {
		status = http.StatusBadRequest
	} else {
		params := gen.ListAuditEvidenceExportsParams{PageSize: gen.NewOptInt32(oversightPageSize)}
		setString(&params.Status, asked)
		setString(&params.PageToken, q.Get(ui.FieldPage))
		if company != "" {
			params.LegalEntityID = gen.NewOptUUID(companyID)
		}
		res, err := s.API.ListAuditEvidenceExports(r.Context(), params)
		page, isPage := res.(*gen.AuditEvidenceExportPage)
		if !isPage {
			prob, show := s.refusal(w, r, p, "listAuditEvidenceExports", res, err)
			if !show {
				return
			}
			l.Refusal, status = explainIn(i18n.OversightProblems, i18n.OversightExportsRefused, prob, m), int(prob.Status)
		} else {
			l.Rows, l.More = oversightExportRows(page.Items), nextList(ui.OversightExportsFor, q, page.NextPageToken)
		}
	}
	s.render(w, r, status, ui.OversightExports(s.page(i18n.OversightExportsTitle, ui.OversightExportsPath, p, m), l))
}

// oversightExportRows are a page of exports as the list shows them, each
// naming who asked for it as the API names them, so the list reads
// nothing per row.
func oversightExportRows(items []gen.AuditEvidenceExport) []ui.OversightExportRow {
	out := make([]ui.OversightExportRow, 0, len(items))
	for _, x := range items {
		out = append(out, ui.OversightExportRow{Path: ui.OversightExportPath(x.ID.String()), Companies: oversightCompanies(x.Companies),
			From: x.From, To: x.To, Status: labelOf(oversightExportStatuses, x.Status), By: x.RequestedByName, Requested: x.CreatedAt})
	}
	return out
}

// oversightCompanies are the companies an export covers, by code, in the
// API's order (their codes').
func oversightCompanies(companies []gen.AuditEvidenceCompany) string {
	codes := make([]string, 0, len(companies))
	for _, c := range companies {
		codes = append(codes, c.CompanyCode)
	}
	return strings.Join(codes, ", ")
}

// oversightExportRead is how an export's page answers its read refused.
var oversightExportRead = docRead{op: "getAuditEvidenceExport", list: ui.OversightExportsPath, title: i18n.OversightExportTitle,
	heading: i18n.OversightExportRefused, back: i18n.OversightExportsBack}

// oversightExportDocument is an export's page; asked for its status alone
// by its waiting page, the answer htmx takes.
func (s *Server) oversightExportDocument(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	w.Header().Add("Vary", "HX-Request")
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	res, err := s.API.GetAuditEvidenceExport(r.Context(), gen.GetAuditEvidenceExportParams{ID: id})
	got, ok := res.(*gen.AuditEvidenceExport)
	if !ok {
		s.unreadIn(w, r, p, m, i18n.OversightProblems, oversightExportRead, res, err)
		return
	}
	d := oversightExportOf(*got)
	if r.Header.Get("HX-Request") == "true" && r.URL.Query().Get(ui.OversightPart) == ui.OversightPartStatus {
		s.oversightPollAnswer(w, r, d.Queued, ui.OversightExportPath(d.ID), ui.OversightExportStatus(d))
		return
	}
	d.Notice = oversightDone[r.URL.Query().Get("done")]
	s.render(w, r, http.StatusOK, ui.OversightExport(s.page(i18n.OversightExportTitle, ui.OversightExportsPath, p, m), d))
}

// oversightExportOf is the export as its page shows it.
func oversightExportOf(x gen.AuditEvidenceExport) ui.OversightExportPage {
	id := x.ID.String()
	d := ui.OversightExportPage{ID: id, Companies: oversightCompanies(x.Companies), By: x.RequestedByName, From: x.From, To: x.To,
		Status: labelOf(oversightExportStatuses, x.Status), Queued: x.Status == "queued", Requested: x.CreatedAt,
		Completed: instantOf(x.CompletedAt), WithAddresses: x.WithClientAddresses}
	if code, ok := x.FailureCode.Get(); ok {
		d.Failure = &ui.Refusal{ID: "oversight-failure", Title: i18n.OversightExportFailedTitle, Message: oversightFailures[code], Fallback: code,
			Code: code}
	}
	if events, ok := x.AuditEventCount.Get(); ok {
		d.Counts = &ui.OversightCounts{Events: events, Entries: x.JournalEntryCount.Or(0), Decisions: x.ApprovalDecisionCount.Or(0)}
	}
	if c, ok := x.Chain.Get(); ok {
		d.Chain = &ui.OversightChain{Verified: c.Verified, LastSeq: c.LastSeq, Checked: c.Checked, Anchors: int64(c.AnchorsChecked)}
		if seq, broken := c.FirstBrokenSeq.Get(); broken {
			d.Chain.FirstBroken = &seq
		}
	}
	if sum, ok := x.ManifestSHA256.Get(); ok {
		d.Files = append(d.Files, ui.OversightFile{Name: oversightManifest, Path: ui.OversightExportFilePath(id, oversightManifest), SHA256: sum})
	}
	for _, f := range x.Files {
		records, size := f.Records, f.SizeBytes
		d.Files = append(d.Files, ui.OversightFile{Name: f.Name, Path: ui.OversightExportFilePath(id, f.Name), SHA256: f.SHA256,
			Part: f.Part.Or(0), Records: &records, Size: &size})
	}
	return d
}

// oversightExportFile is one of an export's files, streamed as the API
// hands it out (getAuditEvidenceExportFile), never cached; its refusal
// (not completed, changed in the store, client addresses withheld) on a
// page of its own with the way back to the export, not found as such.
func (s *Server) oversightExportFile(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	name := r.PathValue("name")
	res, err := s.API.GetAuditEvidenceExportFile(r.Context(), gen.GetAuditEvidenceExportFileParams{ID: id, Name: name})
	file, ok := res.(*gen.GetAuditEvidenceExportFileOK)
	if !ok {
		s.unreadIn(w, r, p, m, i18n.OversightProblems, docRead{op: "getAuditEvidenceExportFile", list: ui.OversightExportsPath,
			to: ui.OversightExportPath(id.String()), title: i18n.OversightExportTitle, heading: i18n.OversightFileRefused,
			back: i18n.OversightExportBack}, res, err)
		return
	}
	download := id.String()
	if oversightFileName.MatchString(name) {
		download += "-" + name
	}
	h := w.Header()
	h.Set("Content-Security-Policy", documentCSP)
	h.Set("Cache-Control", "no-store")
	h.Set("Content-Type", "application/octet-stream")
	h.Set("Content-Disposition", `attachment; filename="`+download+`"`)
	_, _ = io.Copy(w, file.Data) // the headers are sent: a failed write is the browser gone, with no one left to tell
}
