package web

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The FTA VAT Audit Files of a registration (ADR-0061 §10, As built
// T65g; lane scrclose, PO 2026-12-22): a registration's files, newest
// first as the API orders them, with the generation of one for a period
// (an operation: the person goes on to the file's page, where it stands
// queued until the writer is done), one file's page and its download,
// byte for byte as the API gives it. The registration's page links to
// its files for a person who may read them where it is the FTA's; any
// other is refused by the API (tax.audit_file_not_fta), which the list
// says to a person who goes there by its address.

// The permissions the audit files hide by, each an operation's
// x-permission.
const (
	permReadAuditFiles     = "tax.audit_file.read"
	permGenerateAuditFiles = "tax.audit_file.generate"
)

// ftaAuthority is the authority whose registrations have audit files
// (the API refuses any other's: tax.audit_file_not_fta); ftaPageSize is the API's largest page.
const (
	ftaAuthority = "FTA"
	ftaPageSize  = 500
)

// ftaRegistration is whether the registration is the FTA's, so that its
// page links to audit files only where they exist: one page of the FTA's
// registrations, the API's largest (500), holds it. Any other answer
// hides the link and nothing else, so it is not shown: the files' page
// still says the API's refusal to a person who goes there by its address.
func (s *Server) ftaRegistration(ctx context.Context, id uuid.UUID) bool {
	res, err := s.API.ListTaxRegistrations(ctx, gen.ListTaxRegistrationsParams{Authority: gen.NewOptString(ftaAuthority),
		PageSize: gen.NewOptInt32(ftaPageSize)})
	page, listed := res.(*gen.TaxRegistrationPage)
	if err != nil || !listed {
		return false
	}
	return slices.ContainsFunc(page.Items, func(reg gen.TaxRegistration) bool { return reg.ID == id })
}

// The file statuses the catalog names, and the notice of a file asked
// for.
var (
	auditStatuses = map[string]i18n.Key{"queued": i18n.TaxAuditQueued, "ready": i18n.TaxAuditReady, "failed": i18n.TaxAuditFailed}
	auditDone     = map[string]i18n.Key{"queued": i18n.TaxAuditDoneQueued}
)

// auditFilesPath is a registration's files; auditFilePath one file's page.
func auditFilesPath(registration uuid.UUID) string {
	return registrationPath(registration) + ui.AuditFilesSuffix
}

func auditFilePath(id uuid.UUID) string { return ui.TaxAuditFilesPath + "/" + id.String() }

// auditTyped is the period the person typed in the generation's form,
// with what is wrong with it.
type auditTyped struct {
	from, to       string
	fromErr, toErr i18n.Key
	key            string // the form's key, kept when the screen refused it
}

// auditFiles is a registration's files.
func (s *Server) auditFiles(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showAuditFiles(w, r, p, m, id, http.StatusOK, auditTyped{}, nil)
}

// showAuditFiles renders the registration's files with status: the
// generation's form holding what was typed, and the API's refusal of the
// file asked for.
func (s *Server) showAuditFiles(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, status int, t auditTyped, refused *ui.Refusal) {
	q := r.URL.Query()
	l := ui.AuditFileList{Registration: registrationPath(id), Done: auditDone[q.Get("done")], GenerateRefusal: refused}
	if m.may(permGenerateAuditFiles) {
		l.Generate = &ui.AuditGenerateForm{Action: auditFilesPath(id), CSRF: p.CSRF, Key: keptOrNew(t.key), From: t.from, To: t.to, FromError: t.fromErr,
			ToError: t.toErr}
	}
	params := gen.ListTaxAuditFilesParams{RegistrationID: id, PageSize: gen.NewOptInt32(taxPageSize)}
	setString(&params.PageToken, q.Get("page"))
	res, err := s.API.ListTaxAuditFiles(r.Context(), params)
	page, listed := res.(*gen.TaxAuditFilePage)
	if !listed {
		prob, show := s.refusal(w, r, p, "listTaxAuditFiles", res, err)
		if !show {
			return
		}
		// A registration that is not the FTA's has no file to generate.
		l.Refusal, l.Generate = explainIn(i18n.TaxProblems, i18n.TaxAuditRefused, prob, m), nil
		if status == http.StatusOK {
			status = int(prob.Status)
		}
	} else {
		for _, f := range page.Items {
			l.RegistrationCode = f.RegistrationCode
			l.Rows = append(l.Rows, ui.AuditFileRow{Path: auditFilePath(f.ID), From: f.From, To: f.To, Status: labelOf(auditStatuses, f.Status),
				RequestedBy: f.RequestedByName, Requested: f.CreatedAt, Size: optionalInt64(f.SizeBytes)})
		}
		if next := page.NextPageToken.Or(""); next != "" {
			l.More = ui.ListPath(auditFilesPath(id), with(q, "page", next))
		}
	}
	s.render(w, r, status, ui.AuditFiles(s.page(i18n.TaxAuditTitle, ui.TaxPath, p, m), l))
}

// optionalInt64 is a count the API may leave out (optionalInt32's).
func optionalInt64(v gen.OptInt64) *int64 {
	if n, ok := v.Get(); ok {
		return &n
	}
	return nil
}

// generateAuditFile asks for the file of the period typed
// (generateTaxAuditFile): queued, the person goes on to the file's page;
// refused, the list is rendered again with the refusal and the period.
func (s *Server) generateAuditFile(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	key, ok := s.formKey(w, r, auditFilesPath(id), i18n.TaxAuditBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	t := auditTyped{from: strings.TrimSpace(r.PostForm.Get(ui.FieldAuditFrom)), to: strings.TrimSpace(r.PostForm.Get(ui.FieldAuditTo))}
	from, fromErr := requiredDate(t.from)
	to, toErr := requiredDate(t.to)
	t.fromErr, t.toErr = fromErr, toErr
	if toErr == "" && fromErr == "" && to.Before(from) {
		t.toErr = i18n.TaxAuditToBeforeFrom
	}
	if t.fromErr != "" || t.toErr != "" {
		t.key = key
		s.showAuditFiles(w, r, p, m, id, http.StatusUnprocessableEntity, t, nil)
		return
	}
	res, err := s.API.GenerateTaxAuditFile(r.Context(), &gen.TaxAuditFileGenerate{RegistrationID: id, From: from, To: to},
		gen.GenerateTaxAuditFileParams{IdempotencyKey: key})
	if op, queued := res.(*gen.OperationHeaders); queued {
		http.Redirect(w, r, queuedFile(op.Response, id), http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "generateTaxAuditFile", res, err); show {
		s.showAuditFiles(w, r, p, m, id, int(prob.Status), t, explainIn(i18n.TaxProblems, i18n.TaxAuditGenerateRefused, prob, m))
	}
}

// queuedFile is where a file asked for is shown: its page, by the
// operation's resource, or the registration's files when the resource
// names none.
func queuedFile(op gen.Operation, registration uuid.UUID) string {
	done := url.Values{"done": {"queued"}}.Encode()
	if resource, ok := op.Resource.Get(); ok {
		if file, err := uuid.Parse(strings.TrimPrefix(resource, "/v1/tax-audit-files/")); err == nil {
			return auditFilePath(file) + "?" + done
		}
	}
	return auditFilesPath(registration) + "?" + done
}

// auditFile is one file's page.
func (s *Server) auditFile(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	res, err := s.API.GetTaxAuditFile(r.Context(), gen.GetTaxAuditFileParams{ID: id})
	f, found := res.(*gen.TaxAuditFile)
	if !found {
		s.taxRefused(w, r, p, m, "getTaxAuditFile", res, err, i18n.TaxAuditFileTitle, i18n.TaxAuditFileRefused)
		return
	}
	fp := ui.AuditFilePage{Registration: auditFilesPath(f.RegistrationID), RegistrationCode: f.RegistrationCode, From: f.From, To: f.To,
		Format: f.FormatVersion, Status: labelOf(auditStatuses, f.Status), RequestedBy: f.RequestedByName, Requested: f.CreatedAt,
		Ready: instantOf(f.ReadyAt), SHA256: f.SHA256.Or(""), Size: optionalInt64(f.SizeBytes), Purchases: optionalInt32(f.PurchaseLines),
		Supplies: optionalInt32(f.SupplyLines), Ledger: optionalInt32(f.LedgerLines), Failure: f.FailureCode.Or(""),
		Done: auditDone[r.URL.Query().Get("done")]}
	for _, c := range f.Companies {
		fp.Companies = append(fp.Companies, c.CompanyCode)
	}
	if f.Status == "ready" {
		fp.Download = auditFilePath(id) + ui.ContentSuffix
	}
	s.render(w, r, http.StatusOK, ui.AuditFile(s.page(i18n.TaxAuditFileTitle, ui.TaxPath, p, m), fp))
}

// auditFileContent is a ready file's CSV, byte for byte as the API gives
// it, as a download named by the file's id.
func (s *Server) auditFileContent(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	res, err := s.API.GetTaxAuditFileContent(r.Context(), gen.GetTaxAuditFileContentParams{ID: id})
	content, got := res.(*gen.GetTaxAuditFileContentOK)
	if !got {
		s.taxRefused(w, r, p, m, "getTaxAuditFileContent", res, err, i18n.TaxAuditFileTitle, i18n.TaxAuditFileRefused)
		return
	}
	h := w.Header()
	h.Set("Content-Security-Policy", documentCSP)
	h.Set("Cache-Control", "no-store")
	h.Set("Content-Type", "text/csv; charset=utf-8")
	h.Set("Content-Disposition", `attachment; filename="faf-`+id.String()+`.csv"`)
	_, _ = io.Copy(w, content.Data) // the headers are sent: a failed write is the browser gone, with no one left to tell
}

// auditRoutes routes the audit files' pages and form (taxRoutes).
func (s *Server) auditRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.TaxRegistrationsPath+"/{id}"+ui.AuditFilesSuffix, s.signedIn(s.auditFiles))
	route("POST "+ui.TaxRegistrationsPath+"/{id}"+ui.AuditFilesSuffix, s.signedIn(s.csrf(s.generateAuditFile)))
	route("GET "+ui.TaxAuditFilesPath+"/{id}", s.signedIn(s.auditFile))
	route("GET "+ui.TaxAuditFilesPath+"/{id}"+ui.ContentSuffix, s.signedIn(s.auditFileContent))
}

// auditScreens are the operations of the audit files' routes
// (taxScreens).
func auditScreens(screens map[string][]Operation) {
	list := []Operation{opMe, {ID: "listTaxAuditFiles", HiddenBy: permReadAuditFiles, HumanOnly: true}}
	screens["GET /tax/registrations/{id}/audit-files"] = list
	screens["POST /tax/registrations/{id}/audit-files"] = append([]Operation{{ID: "generateTaxAuditFile", HiddenBy: permGenerateAuditFiles,
		HumanOnly: true}}, list...)
	screens["GET /tax/audit-files/{id}"] = []Operation{opMe, {ID: "getTaxAuditFile", HiddenBy: permReadAuditFiles, HumanOnly: true}}
	screens["GET /tax/audit-files/{id}/content"] = []Operation{opMe, {ID: "getTaxAuditFileContent", HiddenBy: permReadAuditFiles, HumanOnly: true}}
}
