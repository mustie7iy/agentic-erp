package web

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// Mass price changes and price uploads (ADR-0067 As built V276), each
// previewed before it is recorded. The change is asked for in a GET form
// whose answer is its preview (previewSalesPriceChange, a POST used as a
// read: it records nothing), and recorded from the preview's own form,
// which sends what was previewed with its idempotency key
// (changeSalesPrices). The upload sends its file to be previewed
// (previewSalesPriceUpload), and the preview's form sends the same file
// again, as the page received it, to record it (uploadSalesPrices). Both
// are for a person who may record prices; recorded, the person goes to
// the prices' list of the batch's records (listSalesPrices by batch_id).

// The limits the contract sets on a change and an upload.
const (
	priceReasonMax   = 200
	priceItemKeysMax = 1000
	priceFileMax     = 1 << 20
	// pricePreviewShown is how many of a preview's records the page
	// shows; the count says how many there are.
	pricePreviewShown = 100
)

// priceBatchRoutes routes the mass change's and the upload's pages.
func (s *Server) priceBatchRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.SalesPriceChangePath, s.signedIn(s.priceChangeForm))
	route("POST "+ui.SalesPriceChangePath, s.signedIn(s.csrf(s.priceChangeRecord)))
	route("GET "+ui.SalesPriceUploadPath, s.signedIn(s.priceUploadForm))
	route("POST "+ui.SalesPriceUploadPreviewPath, s.signedIn(s.csrfUpload(s.priceUploadPreview)))
	route("POST "+ui.SalesPriceUploadPath, s.signedIn(s.csrfUpload(s.priceUploadRecord)))
}

// priceBatchScreens are the operations each route calls: the person, the
// companies, the company's day (a change's first day), a customer typed
// by its number, the change's pick lists (ADR-0087) and the preview,
// which the record reads again when the API refuses it.
var priceBatchScreens = func() map[string][]Operation {
	partners := Operation{ID: "listBusinessPartners", Lookup: true}
	preview := Operation{ID: "previewSalesPriceChange", HiddenBy: permOrderEntryPrices}
	upload := Operation{ID: "previewSalesPriceUpload", HiddenBy: permOrderEntryPrices}
	return map[string][]Operation{
		"GET " + ui.SalesPriceChangePath: {opMe, opCompanies, opToday, preview, partners, opPickList},
		"POST " + ui.SalesPriceChangePath: {{ID: "changeSalesPrices", HiddenBy: permOrderEntryRecord, HumanOnly: true}, opMe, opCompanies, preview,
			partners, opPickList},
		"GET " + ui.SalesPriceUploadPath:         {opMe, opCompanies},
		"POST " + ui.SalesPriceUploadPreviewPath: {upload, opMe, opCompanies},
		"POST " + ui.SalesPriceUploadPath:        {{ID: "uploadSalesPrices", HiddenBy: permOrderEntryRecord, HumanOnly: true}, opMe, opCompanies},
	}
}()

// priceBatchFields are the API's names of the change's and the upload's
// fields with the form's: a FieldError naming one is said beside it.
var priceBatchFields = map[string]string{"legal_entity_id": ui.FieldCompany, "valid_from": ui.FieldOrderEntryFrom, "valid_to": ui.FieldOrderEntryTo,
	"reason": ui.FieldPriceReason, "condition_type": ui.FieldPriceCondition, "item_keys": ui.FieldPriceItemKeys, "customer_id": ui.FieldOrderEntryCustomer,
	"price_group": ui.FieldPriceGroup, "currency": ui.FieldCurrency, "percent": ui.FieldPricePercent, "amount": ui.FieldPriceAmount,
	"amount.amount": ui.FieldPriceAmount, "amount.currency": ui.FieldCurrency, "file": ui.FieldPriceFile}

// The change's fields, in the form's order.
var priceChangeNames = []string{ui.FieldCompany, ui.FieldOrderEntryFrom, ui.FieldOrderEntryTo, ui.FieldPriceCondition, ui.FieldPriceItemKeys,
	ui.FieldOrderEntryCustomer, ui.FieldPriceGroup, ui.FieldPricePercent, ui.FieldPriceAmount, ui.FieldCurrency, ui.FieldPriceReason}

// priceBatchTyped is what the person typed: the fields by name, what is
// wrong with each, and the change or the upload they make.
type priceBatchTyped struct {
	v      map[string]string
	errs   map[string]ui.FormSaid
	rows   []ui.PriceRowError
	change gen.SalesPriceChangeCreate
	upload gen.SalesPriceUploadMultipart
}

// fail records what is wrong with a field.
func (t *priceBatchTyped) fail(field string, key i18n.Key) {
	if t.errs == nil {
		t.errs = map[string]ui.FormSaid{}
	}
	t.errs[field] = ui.FormSaid{Key: key}
}

// priceBatchMay reads the signed-in person; ok is false when the answer
// is written: the API's own, or, for a person who may not record prices,
// the page that says so with 403 and no form.
func (s *Server) priceBatchMay(w http.ResponseWriter, r *http.Request, p *person, upload bool) (me, bool) {
	m, ok := s.whoami(w, r, p)
	if ok && !m.may(permOrderEntryRecord) {
		s.renderPriceBatch(w, r, p, m, http.StatusForbidden, upload, ui.PriceBatchForm{Barred: true})
		return m, false
	}
	return m, ok
}

// renderPriceBatch renders the change's or the upload's page.
func (s *Server) renderPriceBatch(w http.ResponseWriter, r *http.Request, p *person, m me, status int, upload bool, f ui.PriceBatchForm) {
	if upload {
		s.render(w, r, status, ui.SalesPriceUploadPage(s.page(i18n.PriceUploadTitle, ui.SalesPricesPath, p, m), f))
		return
	}
	s.render(w, r, status, ui.SalesPriceChangePage(s.page(i18n.PriceChangeTitle, ui.SalesPricesPath, p, m), f))
}

// priceChangeForm is the mass change's form, of the company the address
// names (else the default) from its day today; once asked, the preview
// of the change and the form that records it.
func (s *Server) priceChangeForm(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.priceBatchMay(w, r, p, false)
	if !ok {
		return
	}
	q := r.URL.Query()
	t := priceBatchTyped{v: map[string]string{}}
	for _, name := range priceChangeNames {
		t.v[name] = strings.TrimSpace(q.Get(name))
	}
	s.showPriceChange(w, r, p, m, http.StatusOK, t, q.Get(ui.FieldPriceAsked) != "", "", nil)
}

// showPriceChange renders the change's page with status: the companies
// (the default chosen), the company's day today as the first day until
// one is typed and, asked, the change checked and previewed with the
// record's form under key ("" a fresh one). What is wrong with a field is
// said beside it and nothing is previewed.
func (s *Server) showPriceChange(w http.ResponseWriter, r *http.Request, p *person, m me, status int, t priceBatchTyped, asked bool, key string,
	refusal *ui.Refusal) {
	ctx := r.Context()
	companies := s.companies(ctx, m)
	t.v[ui.FieldCompany] = defaultCompany(t.v[ui.FieldCompany], recentCompany(r), companyOptions(companies, t.v[ui.FieldCompany]))
	f := ui.PriceBatchForm{CSRF: p.CSRF, Companies: companyOptions(companies, t.v[ui.FieldCompany]), Refusal: refusal, Picks: s.priceChangePicks(ctx, m)}
	if !asked {
		if t.v[ui.FieldOrderEntryFrom] == "" && t.v[ui.FieldCompany] != "" {
			t.v[ui.FieldOrderEntryFrom] = s.today(ctx, m, t.v[ui.FieldCompany])
		}
		f.Values = t.v
		s.renderPriceBatch(w, r, p, m, status, false, f)
		return
	}
	loc, _ := i18n.From(ctx) // every request has its locale (localized)
	if t.checkChange(loc); len(t.errs) == 0 {
		t.resolve(ctx, s, m)
	}
	if len(t.errs) == 0 {
		status = s.previewPriceChange(w, r, p, m, &t, &f, keptOrNew(key), status)
		if status == 0 {
			return
		}
	}
	if len(t.errs) > 0 && status == http.StatusOK {
		status = http.StatusUnprocessableEntity
	}
	f.Values, f.Errors = t.v, t.errs
	s.renderPriceBatch(w, r, p, m, status, false, f)
}

// previewPriceChange reads the change's preview into f with the record's
// form under key, or the API's refusal into t and f; it returns the
// page's status, 0 when the answer was written instead.
func (s *Server) previewPriceChange(w http.ResponseWriter, r *http.Request, p *person, m me, t *priceBatchTyped, f *ui.PriceBatchForm, key string,
	status int) int {
	res, err := s.API.PreviewSalesPriceChange(r.Context(), &t.change, gen.PreviewSalesPriceChangeParams{IdempotencyKey: uuid.NewString()})
	if got, ok := res.(*gen.SalesPriceBatchPreviewHeaders); ok {
		f.Preview = pricePreviewOf(got.Response)
		f.Record = []ds.Hidden{{Name: ui.FieldIdempotency, Value: key}}
		for _, name := range priceChangeNames {
			f.Record = append(f.Record, ds.Hidden{Name: name, Value: t.v[name]})
		}
		// The customer goes on as the id the preview resolved, not as typed:
		// a number or a name looked up again could find another customer
		// than the one previewed (typedPartner takes an id as it is).
		if id, ok := t.change.CustomerID.Get(); ok {
			f.Record = recordCustomer(f.Record, id.String())
		}
		return status
	}
	prob, show := s.refusal(w, r, p, "previewSalesPriceChange", res, err)
	if !show {
		return 0
	}
	if f.Refusal == nil {
		f.Refusal = explainIn(i18n.PriceBatchProblems, i18n.PriceChangeRefused, prob, m)
	}
	t.refuse(prob)
	if status == http.StatusOK {
		status = int(prob.Status)
	}
	return status
}

// recordCustomer is the record form's fields with the customer's set to
// id.
func recordCustomer(fields []ds.Hidden, id string) []ds.Hidden {
	for i := range fields {
		if fields[i].Name == ui.FieldOrderEntryCustomer {
			fields[i].Value = id
		}
	}
	return fields
}

// checkChange checks the change's shapes before the API is called, in
// the person's locale, and makes the change from them: a company, a
// first day and a reason, the last day, the item keys (one a line or
// separated by commas), a currency in capitals, and exactly one of a
// percentage and an amount, the amount in the currency.
func (t *priceBatchTyped) checkChange(loc i18n.Locale) {
	t.v[ui.FieldCurrency] = strings.ToUpper(t.v[ui.FieldCurrency])
	company, err := uuid.Parse(t.v[ui.FieldCompany])
	if err != nil {
		t.fail(ui.FieldCompany, i18n.ProposeCompanyNeeded)
	}
	c := gen.SalesPriceChangeCreate{LegalEntityID: company, Reason: t.v[ui.FieldPriceReason]}
	t.checkReason()
	var wrong i18n.Key
	if c.ValidFrom, wrong = requiredDate(t.v[ui.FieldOrderEntryFrom]); wrong != "" {
		t.fail(ui.FieldOrderEntryFrom, wrong)
	}
	if c.ValidTo, wrong = dateParam(t.v[ui.FieldOrderEntryTo]); wrong != "" {
		t.fail(ui.FieldOrderEntryTo, i18n.ActionDateInvalid)
	}
	c.ConditionType = optText(t.v[ui.FieldPriceCondition])
	c.PriceGroup = optText(t.v[ui.FieldPriceGroup])
	c.ItemKeys = t.itemKeys()
	if cur := t.v[ui.FieldCurrency]; cur != "" {
		if !currencyCode.MatchString(cur) {
			t.fail(ui.FieldCurrency, i18n.ProposeCurrencyInvalid)
		}
		c.Currency = gen.NewOptString(cur)
	}
	c.Percent, c.Amount = t.rate(loc)
	t.change = c
}

// checkReason checks the reason: given, and at most the contract's length.
func (t *priceBatchTyped) checkReason() {
	switch reason := t.v[ui.FieldPriceReason]; {
	case reason == "":
		t.fail(ui.FieldPriceReason, i18n.PriceBatchReasonNeeded)
	case utf8.RuneCountInString(reason) > priceReasonMax:
		t.fail(ui.FieldPriceReason, i18n.PriceBatchReasonTooLong)
	}
}

// itemKeys are the item keys typed, one a line or separated by commas;
// none when none is typed.
func (t *priceBatchTyped) itemKeys() []string {
	keys := strings.FieldsFunc(t.v[ui.FieldPriceItemKeys], func(r rune) bool { return r == '\n' || r == '\r' || r == ',' })
	var out []string
	for _, k := range keys {
		if k = strings.TrimSpace(k); k == "" {
			continue
		}
		if utf8.RuneCountInString(k) > orderEntryMaxKey {
			t.fail(ui.FieldPriceItemKeys, i18n.OrderEntryKeyTooLong)
		}
		out = append(out, k)
	}
	if len(out) > priceItemKeysMax {
		t.fail(ui.FieldPriceItemKeys, i18n.PriceChangeTooManyKeys)
	}
	return out
}

// rate is the change's percentage or amount: exactly one, the amount in
// the currency typed.
func (t *priceBatchTyped) rate(loc i18n.Locale) (gen.OptString, gen.OptMoney) {
	percent, amount := t.v[ui.FieldPricePercent], t.v[ui.FieldPriceAmount]
	switch {
	case percent == "" && amount == "", percent != "" && amount != "":
		t.fail(ui.FieldPricePercent, i18n.PriceChangeOneRate)
		return gen.OptString{}, gen.OptMoney{}
	case percent != "":
		pc, ok := loc.Quantity(percent)
		if !ok {
			t.fail(ui.FieldPricePercent, i18n.PriceChangePercentInvalid)
		}
		return gen.NewOptString(pc), gen.OptMoney{}
	}
	a, ok := loc.Amount(amount)
	if !ok {
		t.fail(ui.FieldPriceAmount, i18n.PriceChangeAmountInvalid)
	}
	if t.v[ui.FieldCurrency] == "" {
		t.fail(ui.FieldCurrency, i18n.PriceChangeAmountCurrency)
	}
	return gen.OptString{}, gen.NewOptMoney(gen.Money{Amount: a, Currency: t.v[ui.FieldCurrency]})
}

// priceChangePicks are the change's pick lists: the customers searched
// within the company, the condition types, the price groups and the
// currencies listed.
func (s *Server) priceChangePicks(ctx context.Context, m me) ui.PriceChangePicks {
	return ui.PriceChangePicks{Customers: s.lookupOf(m, ui.LookupCustomer), Conditions: s.lookupList(ctx, m, ui.LookupConditionType, uuid.Nil),
		Groups: s.lookupList(ctx, m, ui.LookupPriceGroup, uuid.Nil), Currencies: s.lookupList(ctx, m, ui.LookupCurrency, uuid.Nil)}
}

// resolve holds what the change's pick lists were chosen from to the
// picker's rule (ADR-0087) and looks the customer up, when one is given.
// The condition type, the price group and the customer say which records
// change, so each still finds one no longer chosen anew; the currency is
// the amount's. What is no entry of its list is said on its field.
func (t *priceBatchTyped) resolve(ctx context.Context, s *Server, m me) {
	for _, f := range []struct {
		field, kind string
		filter      bool
	}{{ui.FieldPriceCondition, ui.LookupConditionType, true}, {ui.FieldPriceGroup, ui.LookupPriceGroup, true}, {ui.FieldCurrency, ui.LookupCurrency, false}} {
		if code := t.v[f.field]; code != "" {
			if why := s.pickedCode(ctx, m, f.kind, uuid.Nil, code, f.filter); why != "" {
				t.fail(f.field, why)
			}
		}
	}
	typed := t.v[ui.FieldOrderEntryCustomer]
	if typed == "" {
		return
	}
	id, why := s.salesCustomer(ctx, m, t.change.LegalEntityID, typed, true)
	if why != "" {
		t.fail(ui.FieldOrderEntryCustomer, why)
	}
	t.change.CustomerID = gen.NewOptUUID(id)
}

// refuse records the API's refusal beside each field its FieldErrors
// name, in the code's words where the page has them; an upload's wrong
// rows (rows[N].column) are listed by line.
func (t *priceBatchTyped) refuse(prob gen.Problem) {
	why := ui.FormSaid{Key: i18n.PriceBatchProblems[prob.Code], Code: prob.Code}
	for _, fe := range prob.Errors {
		if name, ok := priceBatchFields[fe.Field]; ok {
			if t.errs == nil {
				t.errs = map[string]ui.FormSaid{}
			}
			t.errs[name] = why
			continue
		}
		if line, column, ok := priceRowField(fe.Field); ok {
			t.rows = append(t.rows, ui.PriceRowError{Line: line, Column: column, Why: ui.FormSaid{Key: i18n.PriceBatchProblems[fe.Code],
				Code: fe.Code}})
		}
	}
	if len(t.rows) > 0 && t.errs[ui.FieldPriceFile] == (ui.FormSaid{}) {
		t.fail(ui.FieldPriceFile, i18n.PriceUploadFileWrong)
	}
}

// priceRowField is an upload's wrong field, rows[N].column, as its line
// and column.
func priceRowField(field string) (string, string, bool) {
	rest, ok := strings.CutPrefix(field, "rows[")
	if !ok {
		return "", "", false
	}
	line, column, ok := strings.Cut(rest, "].")
	return line, column, ok
}

// priceChangeRecord records the previewed change (changeSalesPrices):
// recorded, the person goes to the prices' list of the batch's records,
// which says so; a change the form did not send whole is said with the
// key kept; refused, the page says why with the preview read again and a
// fresh key.
func (s *Server) priceChangeRecord(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.SalesPriceChangePath, i18n.OrderEntryPricesBack)
	if !ok {
		return
	}
	m, ok := s.priceBatchMay(w, r, p, false)
	if !ok {
		return
	}
	ctx := r.Context()
	t := priceBatchTyped{v: map[string]string{}}
	for _, name := range priceChangeNames {
		t.v[name] = strings.TrimSpace(r.PostForm.Get(name))
	}
	loc, _ := i18n.From(ctx) // every request has its locale (localized)
	if t.checkChange(loc); len(t.errs) == 0 {
		t.resolve(ctx, s, m)
	}
	if len(t.errs) > 0 {
		s.showPriceChange(w, r, p, m, http.StatusUnprocessableEntity, t, true, key, nil)
		return
	}
	res, err := s.API.ChangeSalesPrices(ctx, &t.change, gen.ChangeSalesPricesParams{IdempotencyKey: key})
	if got, ok := res.(*gen.SalesPriceBatchHeaders); ok {
		http.Redirect(w, r, priceBatchDone(got.Response, ui.PriceBatchChanged), http.StatusSeeOther)
		return
	}
	prob, show := s.refusal(w, r, p, "changeSalesPrices", res, err)
	if !show {
		return
	}
	t.refuse(prob)
	s.showPriceChange(w, r, p, m, int(prob.Status), t, true, "", explainIn(i18n.PriceBatchProblems, i18n.PriceChangeRefused, prob, m))
}

// priceBatchDone is the prices' list of a recorded batch's records, which
// says what was recorded.
func priceBatchDone(b gen.SalesPriceBatch, done string) string {
	return ui.SalesPricesFor(url.Values{ui.FieldCompany: {b.LegalEntityID.String()}, ui.FieldPriceBatch: {b.ID.String()},
		ui.FieldOrderEntryDone: {done}})
}

// priceUploadForm is the upload's form, of the company the address names
// (else the default).
func (s *Server) priceUploadForm(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.priceBatchMay(w, r, p, true)
	if !ok {
		return
	}
	s.showPriceUpload(w, r, p, m, http.StatusOK, priceBatchTyped{v: map[string]string{ui.FieldCompany: r.URL.Query().Get(ui.FieldCompany)}}, nil)
}

// showPriceUpload renders the upload's page with status and what was
// typed, with the preview when there is one.
func (s *Server) showPriceUpload(w http.ResponseWriter, r *http.Request, p *person, m me, status int, t priceBatchTyped, preview *ui.PriceBatchForm) {
	f := ui.PriceBatchForm{}
	if preview != nil {
		f = *preview
	}
	companies := s.companies(r.Context(), m)
	t.v[ui.FieldCompany] = defaultCompany(t.v[ui.FieldCompany], recentCompany(r), companyOptions(companies, t.v[ui.FieldCompany]))
	f.CSRF, f.Companies, f.Values, f.Errors, f.RowErrors = p.CSRF, companyOptions(companies, t.v[ui.FieldCompany]), t.v, t.errs, t.rows
	s.renderPriceBatch(w, r, p, m, status, true, f)
}

// priceUploadPreview previews the file sent (previewSalesPriceUpload),
// with the form that records it; refused, the page says why, each wrong
// row by its line.
func (s *Server) priceUploadPreview(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.priceBatchMay(w, r, p, true)
	if !ok {
		return
	}
	t := readPriceUpload(r)
	if len(t.errs) > 0 {
		s.showPriceUpload(w, r, p, m, http.StatusUnprocessableEntity, t, nil)
		return
	}
	res, err := s.API.PreviewSalesPriceUpload(r.Context(), &t.upload, gen.PreviewSalesPriceUploadParams{IdempotencyKey: uuid.NewString()})
	if got, ok := res.(*gen.SalesPriceBatchPreviewHeaders); ok {
		f := ui.PriceBatchForm{Preview: pricePreviewOf(got.Response), Record: []ds.Hidden{{Name: ui.FieldIdempotency, Value: uuid.NewString()},
			{Name: ui.FieldCompany, Value: t.v[ui.FieldCompany]},
			{Name: ui.FieldPriceReason, Value: t.v[ui.FieldPriceReason]}, {Name: ui.FieldPriceContent, Value: t.upload.File}}}
		s.showPriceUpload(w, r, p, m, http.StatusOK, t, &f)
		return
	}
	prob, show := s.refusal(w, r, p, "previewSalesPriceUpload", res, err)
	if !show {
		return
	}
	t.refuse(prob)
	s.showPriceUpload(w, r, p, m, int(prob.Status), t, &ui.PriceBatchForm{Refusal: explainIn(i18n.PriceBatchProblems, i18n.PriceUploadRefused, prob, m)})
}

// priceUploadRecord records the file the preview's form sends again
// (uploadSalesPrices): recorded, the person goes to the prices' list of
// the batch's records; refused, the page says why, each wrong row by its
// line.
func (s *Server) priceUploadRecord(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.priceBatchMay(w, r, p, true)
	if !ok {
		return
	}
	t := readPriceUpload(r)
	key := r.PostForm.Get(ui.FieldIdempotency)
	if uuid.Validate(key) != nil || len(t.errs) > 0 {
		t.fail(ui.FieldPriceFile, i18n.PriceUploadAgain)
		s.showPriceUpload(w, r, p, m, http.StatusUnprocessableEntity, t, nil)
		return
	}
	res, err := s.API.UploadSalesPrices(r.Context(), &t.upload, gen.UploadSalesPricesParams{IdempotencyKey: key})
	if got, ok := res.(*gen.SalesPriceBatchHeaders); ok {
		http.Redirect(w, r, priceBatchDone(got.Response, ui.PriceBatchUploaded), http.StatusSeeOther)
		return
	}
	prob, show := s.refusal(w, r, p, "uploadSalesPrices", res, err)
	if !show {
		return
	}
	t.refuse(prob)
	s.showPriceUpload(w, r, p, m, int(prob.Status), t, &ui.PriceBatchForm{Refusal: explainIn(i18n.PriceBatchProblems, i18n.PriceUploadRefused, prob, m)})
}

// readPriceUpload reads the upload's company, reason and file: the file
// chosen, or the one a preview's form sends again.
func readPriceUpload(r *http.Request) priceBatchTyped {
	t := priceBatchTyped{v: map[string]string{ui.FieldCompany: strings.TrimSpace(r.PostForm.Get(ui.FieldCompany)),
		ui.FieldPriceReason: strings.TrimSpace(r.PostForm.Get(ui.FieldPriceReason))}}
	company, err := uuid.Parse(t.v[ui.FieldCompany])
	if err != nil {
		t.fail(ui.FieldCompany, i18n.ProposeCompanyNeeded)
	}
	t.checkReason()
	t.upload = gen.SalesPriceUploadMultipart{LegalEntityID: company, Reason: t.v[ui.FieldPriceReason], File: r.PostForm.Get(ui.FieldPriceContent)}
	if t.upload.File != "" {
		return t
	}
	data, wrong := formFile(r, i18n.PriceUploadFileNeeded, i18n.PriceUploadFileTooLarge)
	switch {
	case wrong != "":
		t.fail(ui.FieldPriceFile, wrong)
	case len(data) > priceFileMax:
		t.fail(ui.FieldPriceFile, i18n.PriceUploadFileTooLarge)
	}
	t.upload.File = string(data)
	return t
}

// pricePreviewOf is a batch's preview as the page shows it: its first
// records.
func pricePreviewOf(v gen.SalesPriceBatchPreview) *ui.PricePreview {
	out := &ui.PricePreview{Company: v.CompanyCode + " " + v.CompanyName, Count: v.Count}
	for i, r := range v.Records {
		if i == pricePreviewShown {
			break
		}
		out.Records = append(out.Records, priceProposalOf(r))
	}
	return out
}

// priceProposalOf is a record the batch would record, with the record a
// change changes.
func priceProposalOf(r gen.SalesPriceProposal) ui.PriceProposal {
	out := ui.PriceProposal{Line: r.Line.Or(0), ItemKey: r.ItemKey, Kind: labelOf(salesPriceKinds, r.Kind), Condition: r.ConditionType.Or(""),
		Unit: r.Unit.Or(""), Percent: r.Percent.Or(""), PriceUnit: r.PriceUnit.Or(1), From: r.ValidFrom.Format(time.DateOnly), Scaled: len(r.Scale) > 0,
		Group: r.PriceGroup.Or("")}
	if number, ok := r.CustomerNumber.Get(); ok {
		out.Customer = ui.PartyName{Number: number, Name: r.CustomerName.Or("")}
	}
	out.Price, out.Fixed = salesPriceRate(r.UnitPrice, r.Amount), r.Amount.Set
	if to, ok := r.ValidTo.Get(); ok {
		out.To = to.Format(time.DateOnly)
	}
	if b, ok := r.BasedOn.Get(); ok {
		out.Before, out.BeforeFrom = salesPriceRate(b.UnitPrice, b.Amount), b.ValidFrom.Format(time.DateOnly)
	}
	return out
}

// salesPriceRate is a record's price, or its fixed amount; nil for a
// percentage.
func salesPriceRate(price, amount gen.OptMoney) *ui.Money {
	if m, ok := price.Get(); ok {
		v := moneyOf(m)
		return &v
	}
	if m, ok := amount.Get(); ok {
		v := moneyOf(m)
		return &v
	}
	return nil
}
