package web

import (
	"bufio"
	"context"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/clock"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// A sales order captured from a customer's purchase order document
// (ADR-0067 As built T90a; lane scrsales), as a supplier invoice is
// (capture.go): the form streamed (csrfStream), the document checked by
// its first bytes, uploaded to the API's own signed path
// (createSalesOrderUpload, via api) through the relay, and captured
// (captureSalesOrder), whose operation completes within the request: the
// person goes to the draft order, or to the operation's page when it did
// not succeed. A form sent again finds its upload holding a document and
// says so, with the order captured then (getSalesOrderUpload). All three
// operations ask sales.order.capture; the upload and the capture are
// people's alone.

// permCaptureSalesOrders is the x-permission of the three operations.
const permCaptureSalesOrders = "sales.order.capture"

// salesCaptureTypes are the documents a sales capture takes, as their
// first bytes show them: a PDF or plain text.
var salesCaptureTypes = map[string]bool{"application/pdf": true, "text/plain": true}

// accountNumber is an account's number as a form names it.
var accountNumber = regexp.MustCompile(`^[0-9A-Za-z]{1,20}$`)

// The screen's operations.
var (
	opSalesCaptureForm = []Operation{opMe, opCompanies, opPickList}
	opSalesCaptures    = []Operation{
		{ID: "createSalesOrderUpload", HiddenBy: permCaptureSalesOrders, HumanOnly: true},
		{ID: "captureSalesOrder", HiddenBy: permCaptureSalesOrders, HumanOnly: true},
		{ID: "getSalesOrderUpload", HiddenBy: permCaptureSalesOrders},
		{ID: "listAccounts", HiddenBy: permReadAccounts},
	}
)

// salesCaptureScreens are the operations each route calls.
var salesCaptureScreens = map[string][]Operation{
	"GET " + ui.SalesCapturePath:  opSalesCaptureForm,
	"POST " + ui.SalesCapturePath: append(append([]Operation{}, opSalesCaptures...), opSalesCaptureForm...),
}

// salesCaptureProblems are the codes the capture explains in its words.
var salesCaptureProblems = func() map[string]i18n.Key {
	out := map[string]i18n.Key{
		"sales.capture_customer_unknown":   i18n.SalesCaptureProblemUnknown,
		"sales.capture_customer_ambiguous": i18n.SalesCaptureProblemAmbiguous,
		"sales.unreadable_document":        i18n.SalesCaptureProblemUnreadable,
		"payables.upload_used":             i18n.SalesCaptureProblemUsed,
		"payables.document_too_large":      i18n.ProblemDocumentLarge,
		"payables.upload_expired":          i18n.ProblemUploadExpired,
		"agents.ai_disabled":               i18n.ProblemAIDisabled,
		"agents.documents_withheld":        i18n.ProblemWithheld,
		"agents.budget_exhausted":          i18n.ProblemAIBudget,
	}
	for code, k := range i18n.OrderEntryProblems {
		if _, ok := out[code]; !ok {
			out[code] = k
		}
	}
	return out
}()

// salesCaptureRoutes routes the screen; routes.go's screenRoutes calls it.
func (s *Server) salesCaptureRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.SalesCapturePath, s.signedIn(s.salesCapture))
	route("POST "+ui.SalesCapturePath, s.signedIn(s.csrfStream(s.captureSalesOrder)))
}

// salesCaptured is what the form sent and what is wrong with it.
type salesCaptured struct {
	company, account, taxCode, location string
	errs                                map[string]i18n.Key
	sent                                bool
	refusal                             *ui.Refusal
	sentBefore                          string
}

// salesCapture is the form, for a person who may capture orders.
func (s *Server) salesCapture(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showSalesCapture(w, r, p, m, http.StatusOK, salesCaptured{})
}

// showSalesCapture renders the form, fresh (a new key), with what was
// sent and why it was refused; a person who may not capture orders is
// told so.
func (s *Server) showSalesCapture(w http.ResponseWriter, r *http.Request, p *person, m me, status int, c salesCaptured) {
	shell := s.page(i18n.SalesCaptureTitle, ui.SalesOrdersPath, p, m)
	if !m.may(permCaptureSalesOrders) {
		s.render(w, r, http.StatusForbidden, ui.Problem(shell, i18n.SalesCaptureRefused, i18n.ProblemPermission, ui.SalesOrdersPath, i18n.SalesOrderBack))
		return
	}
	f := ui.SalesCaptureForm{CSRF: p.CSRF, Key: uuid.NewString(), Companies: companyOptions(s.companies(r.Context(), m), c.company), Account: c.account,
		TaxCode: c.taxCode, Location: c.location, Errors: c.errs, Again: c.sent && c.errs[ui.FieldFile] == "", Refusal: c.refusal, SentBefore: c.sentBefore}
	// The lists are those of the company the form shows chosen: the one
	// sent, or the only one there is (uuid.Nil: none yet, no list read).
	company := uuidOr(c.company)
	if len(f.Companies) == 1 {
		company = uuidOr(f.Companies[0].Value)
	}
	ctx := r.Context()
	f.Accounts, f.TaxCodes, f.Locations = s.lookupOf(m, ui.LookupAccount), s.lookupList(ctx, m, ui.LookupOutputTaxCode, company),
		s.lookupList(ctx, m, ui.LookupTaxJurisdiction, company)
	s.render(w, r, status, ui.SalesCapture(shell, f))
}

// captureSalesOrder captures an order from the document the form streams.
func (s *Server) captureSalesOrder(w http.ResponseWriter, r *http.Request, p *person, form streamedForm) {
	key, err := uuid.Parse(form.fields.Get(ui.FieldIdempotency))
	if err != nil {
		s.render(w, r, http.StatusBadRequest, ui.Problem(s.chrome(r, i18n.RefusedTitle), i18n.RefusedTitle, i18n.ProblemInvoiceBody, ui.SalesCapturePath,
			i18n.SalesCaptureTitle))
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	if !m.may(permCaptureSalesOrders) {
		s.showSalesCapture(w, r, p, m, http.StatusForbidden, salesCaptured{})
		return
	}
	c := salesCaptured{company: form.fields.Get(ui.FieldCompany), account: strings.TrimSpace(form.fields.Get(ui.FieldCaptureAccount)),
		taxCode:  strings.ToUpper(strings.TrimSpace(form.fields.Get(ui.FieldCaptureTaxCode))),
		location: strings.ToUpper(strings.TrimSpace(form.fields.Get(ui.FieldCaptureTaxLocation))), errs: map[string]i18n.Key{}, sent: true}
	allowTime(w, clock.Now(s.Now))
	body, doc, contentType := s.salesCaptureChecked(r, m, form.file, &c)
	if len(c.errs) > 0 {
		s.showSalesCapture(w, r, p, m, http.StatusUnprocessableEntity, c)
		return
	}
	up, ok := s.startSalesUpload(w, r, p, m, key, contentType, &c)
	if !ok {
		return
	}
	prob, err := s.relay.put(r.Context(), up, doc)
	var tooLarge *http.MaxBytesError
	switch {
	case errors.Is(err, errTooLarge), errors.As(err, &tooLarge):
		c.errs[ui.FieldFile] = i18n.CaptureFileTooLarge
		s.showSalesCapture(w, r, p, m, http.StatusRequestEntityTooLarge, c)
	case err != nil:
		s.apiFailed(w, r, p, "the upload's signed path", nil, err)
	case prob == nil:
		body.UploadID = up.ID
		s.sendSalesCapture(w, r, p, m, key, body, &c)
	case prob.Code == "payables.upload_closed":
		s.salesSentBefore(w, r, p, m, up.ID, &c)
	case prob.Status == http.StatusUnauthorized:
		s.apiFailed(w, r, p, "the upload's signed path", &gen.UnauthorizedHeaders{Response: *prob}, nil)
	default:
		s.salesCaptureRefused(w, r, p, m, "the upload's signed path", prob, nil, &c)
	}
}

// salesCaptureChecked checks the form before the API is called: a
// company, an account the company has by that number, the shapes of the
// tax code and jurisdiction, and a document of a type a capture takes.
// The request is returned without its upload.
func (s *Server) salesCaptureChecked(r *http.Request, m me, file *multipart.Part, c *salesCaptured) (*gen.SalesOrderCaptureRequest, io.Reader, string) {
	body := &gen.SalesOrderCaptureRequest{TaxCode: optText(c.taxCode), TaxJurisdiction: optText(c.location)}
	company, err := uuid.Parse(c.company)
	if err != nil {
		c.errs[ui.FieldCompany] = i18n.CaptureCompanyNeeded
	}
	body.LegalEntityID = company
	switch {
	case c.account == "":
		c.errs[ui.FieldCaptureAccount] = i18n.SalesCaptureAccountNeeded
	case !accountNumber.MatchString(c.account):
		c.errs[ui.FieldCaptureAccount] = i18n.EntryAccountUnknown
	case err == nil:
		body.AccountID = s.captureAccount(r, m, company, c)
	}
	if utf8.RuneCountInString(c.taxCode) > orderEntryMaxTaxCode {
		c.errs[ui.FieldCaptureTaxCode] = i18n.EntryTaxCodeInvalid
	}
	if c.location != "" && !jurisdiction.MatchString(c.location) {
		c.errs[ui.FieldCaptureTaxLocation] = i18n.EntryTaxAreaInvalid
	}
	if err == nil {
		s.salesCaptureListed(r.Context(), m, company, c)
	}
	doc, contentType, fileErr := salesSniff(file)
	if fileErr != "" {
		c.errs[ui.FieldFile] = fileErr
	}
	return body, doc, contentType
}

// salesCaptureListed holds the tax code and the jurisdiction chosen to
// the picker's rule (pickedCode, ADR-0087): one that is no entry of the
// company's list is said on its field, and nothing is sent. A person who
// may not read a list sends the code as typed, which the API judges.
func (s *Server) salesCaptureListed(ctx context.Context, m me, company uuid.UUID, c *salesCaptured) {
	for _, f := range []struct{ field, kind, code string }{
		{ui.FieldCaptureTaxCode, ui.LookupOutputTaxCode, c.taxCode}, {ui.FieldCaptureTaxLocation, ui.LookupTaxJurisdiction, c.location}} {
		if f.code == "" || c.errs[f.field] != "" {
			continue
		}
		if why := s.pickedCode(ctx, m, f.kind, company, f.code, false); why != "" {
			c.errs[f.field] = why
		}
	}
}

// captureAccount is the id of the company's account of the number given:
// the one picked from the accounts' list, found there under the lookup's
// permissions by a person who reads it (pickedFinder), else the one
// typed, by the accounts' own read; none, or the accounts not read, is
// said on the field.
func (s *Server) captureAccount(r *http.Request, m me, company uuid.UUID, c *salesCaptured) uuid.UUID {
	ctx := r.Context()
	if find, picks := s.pickedFinder(ctx, m, ui.LookupAccount, company); picks {
		id, _, why := find(c.account)
		if why != "" {
			c.errs[ui.FieldCaptureAccount] = why
		}
		return id
	}
	res, err := s.API.ListAccounts(ctx, gen.ListAccountsParams{LegalEntityID: gen.NewOptUUID(company), Number: gen.NewOptString(c.account)})
	page, ok := res.(*gen.AccountPage)
	switch {
	case !ok:
		c.errs[ui.FieldCaptureAccount] = s.lookupUnread(ctx, "listAccounts", res, err)
	case len(page.Items) == 0:
		c.errs[ui.FieldCaptureAccount] = i18n.EntryAccountUnknown
	default:
		return page.Items[0].ID
	}
	return uuid.Nil
}

// salesSniff is the document and the content type its first bytes show,
// or what is wrong with it.
func salesSniff(file *multipart.Part) (io.Reader, string, i18n.Key) {
	if file == nil {
		return nil, "", i18n.CaptureFileNeeded
	}
	br := bufio.NewReaderSize(file, 512)
	head, _ := br.Peek(512) // a shorter document shows what it has; the relay reports a reader's failure
	if len(head) == 0 {
		return nil, "", i18n.CaptureFileNeeded
	}
	contentType, _, _ := mime.ParseMediaType(http.DetectContentType(head)) // DetectContentType names a media type that parses
	if !salesCaptureTypes[contentType] {
		return nil, "", i18n.SalesCaptureFileType
	}
	return br, contentType, ""
}

// startSalesUpload starts the document's upload on the API's own signed
// path, with a key derived from the form's, so a form sent again finds
// the same upload.
func (s *Server) startSalesUpload(w http.ResponseWriter, r *http.Request, p *person, m me, key uuid.UUID, contentType string,
	c *salesCaptured) (gen.Upload, bool) {
	res, err := s.API.CreateSalesOrderUpload(r.Context(), &gen.SalesOrderUploadCreate{ContentType: contentType, Via: gen.NewOptString("api")},
		gen.CreateSalesOrderUploadParams{IdempotencyKey: uuid.NewSHA1(key, []byte("createSalesOrderUpload")).String()})
	if got, ok := res.(*gen.CreateSalesOrderUploadCreatedHeaders); ok {
		return got.Response, true
	}
	s.salesCaptureRefused(w, r, p, m, "createSalesOrderUpload", res, err, c)
	return gen.Upload{}, false
}

// sendSalesCapture captures the order with the form's key: done, the
// person goes to the draft order, else to the operation's page.
func (s *Server) sendSalesCapture(w http.ResponseWriter, r *http.Request, p *person, m me, key uuid.UUID, body *gen.SalesOrderCaptureRequest,
	c *salesCaptured) {
	res, err := s.API.CaptureSalesOrder(r.Context(), body, gen.CaptureSalesOrderParams{IdempotencyKey: key.String()})
	op, ok := res.(*gen.OperationHeaders)
	if !ok {
		s.salesCaptureRefused(w, r, p, m, "captureSalesOrder", res, err, c)
		return
	}
	next := ui.OversightJobPath(op.Response.ID.String())
	if id, ok := capturedOrder(op.Response); ok {
		next = ui.SalesOrderPath(id.String())
	}
	http.Redirect(w, r, next, http.StatusSeeOther)
}

// capturedOrder is the order a succeeded capture names.
func capturedOrder(op gen.Operation) (uuid.UUID, bool) {
	resource, ok := op.Resource.Get()
	raw, found := strings.CutPrefix(resource, "/v1/sales-orders/")
	id, err := uuid.Parse(raw)
	return id, op.Status == "succeeded" && ok && found && err == nil
}

// salesSentBefore answers a form sent again, whose upload holds a
// document already: the form fresh, saying so, with the order captured
// from it when there is one (capture.go's sentBefore says why the
// document sent now is never taken for it).
func (s *Server) salesSentBefore(w http.ResponseWriter, r *http.Request, p *person, m me, upload uuid.UUID, c *salesCaptured) {
	res, err := s.API.GetSalesOrderUpload(r.Context(), gen.GetSalesOrderUploadParams{ID: upload})
	got, ok := res.(*gen.Upload)
	if !ok {
		s.salesCaptureRefused(w, r, p, m, "getSalesOrderUpload", res, err, c)
		return
	}
	c.sentBefore = ui.SalesCapturePath
	if order, used := got.UsedBy.Get(); used {
		c.sentBefore = ui.SalesOrderPath(order.String())
	}
	s.showSalesCapture(w, r, p, m, http.StatusConflict, *c)
}

// salesCaptureRefused shows the form again with the API's refusal of the
// call named op.
func (s *Server) salesCaptureRefused(w http.ResponseWriter, r *http.Request, p *person, m me, op string, res any, err error, c *salesCaptured) {
	if prob, show := s.refusal(w, r, p, op, res, err); show {
		c.refusal = explainIn(salesCaptureProblems, i18n.SalesCaptureRefused, prob, m)
		s.showSalesCapture(w, r, p, m, int(prob.Status), *c)
	}
}
