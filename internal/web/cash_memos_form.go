package web

import (
	"cmp"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// A memo record entered (createMemoRecord) or changed (updateMemoRecord,
// a merge patch sent at the record's ETag), and a batch uploaded from a
// CSV file (uploadMemoRecords); lane scrcash, PO 2026-12-22. Each is a
// real form with its own idempotency key; a refused one keeps what was
// typed and says why at each field the API names.

// The API's limits on a memo record and an upload.
const (
	memoMaxDescription = 500
	memoMaxReference   = 100
	memoMaxFile        = 1 << 20
)

// memoBatchKey is the API's pattern of a batch key.
var memoBatchKey = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,100}$`)

// memoFields are the form's fields by the body's field the API names in a
// refusal.
var memoFields = map[string]string{"legal_entity_id": ui.FieldCompany, "house_bank_id": ui.FieldHouseBank, "amount": ui.FieldMemoAmount,
	"amount.amount": ui.FieldMemoAmount, "amount.currency": ui.FieldCurrency, "value_date": ui.FieldMemoValueDate, "expires_on": ui.FieldMemoExpires,
	"certainty": ui.FieldMemoCertainty, "liquidity_item": ui.FieldItem, "description": ui.FieldMemoDesc, "reference": ui.FieldMemoReference,
	"recurrence": ui.FieldMemoFrequency, "recurrence.frequency": ui.FieldMemoFrequency, "recurrence.until": ui.FieldMemoUntil,
	"recurrence.count": ui.FieldMemoCount, "batch_key": ui.FieldMemoBatch, "file": ui.FieldFile}

// memoMay reads the signed-in person; ok is false when the answer is
// written: the API's own, or, for a person who may not write memo
// records, the form's page that says so with 403 and no form.
func (s *Server) memoMay(w http.ResponseWriter, r *http.Request, p *person, upload bool) (me, bool) {
	m, ok := s.whoami(w, r, p)
	if ok && !m.may(permWriteMemos) {
		shell := s.page(i18n.CashMemoNew, ui.CashPath, p, m)
		if upload {
			s.render(w, r, http.StatusForbidden, ui.CashMemoUpload(shell, ui.MemoUploadForm{Barred: true}))
		} else {
			s.render(w, r, http.StatusForbidden, ui.CashMemoForm(shell, ui.MemoForm{Barred: true}))
		}
		return m, false
	}
	return m, ok
}

// memoBanks are the house banks offered, by code with their currency
// and company; nil when they could not be read: the bank is then typed by
// its id.
func (s *Server) memoBanks(r *http.Request, m me) []ui.Option {
	banks := s.houseBanks(r.Context(), m, uuid.Nil)
	if banks == nil {
		return nil
	}
	out := make([]ui.Option, 0, len(banks))
	for id, b := range banks {
		out = append(out, ui.Option{Value: id.String(), Text: b.Code + " · " + b.Currency})
	}
	slices.SortFunc(out, func(a, b ui.Option) int { return cmp.Compare(a.Text, b.Text) })
	return out
}

// newCashMemo is the form of a memo record of the company the person
// came from.
func (s *Server) newCashMemo(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.memoMay(w, r, p, false)
	if !ok {
		return
	}
	companies := companyOptions(s.companies(r.Context(), m), "")
	f := ui.MemoForm{CashLists: s.cashLists(r.Context(), m), Action: ui.NewCashMemoPath, Back: ui.CashMemosPath, CSRF: p.CSRF, Key: uuid.NewString(),
		Companies: companies, Banks: s.memoBanks(r, m), Values: map[string]string{ui.FieldCompany: defaultCompanyIn(r.URL.Query(), recentCompany(r), companies)}}
	s.render(w, r, http.StatusOK, ui.CashMemoForm(s.page(i18n.CashMemoNew, ui.CashPath, p, m), f))
}

// memoValues are the form's fields as the person sent them.
func memoValues(v url.Values) map[string]string {
	out := map[string]string{}
	for _, name := range []string{ui.FieldCompany, ui.FieldHouseBank, ui.FieldMemoAmount, ui.FieldCurrency, ui.FieldItem, ui.FieldMemoCertainty,
		ui.FieldMemoDesc, ui.FieldMemoReference, ui.FieldMemoValueDate, ui.FieldMemoExpires, ui.FieldMemoFrequency, ui.FieldMemoUntil,
		ui.FieldMemoCount} {
		out[name] = strings.TrimSpace(v.Get(name))
	}
	return out
}

// memoTypedRecord is a memo record as typed: the parts every form of
// one checks the same way, what is wrong said in errs.
type memoTypedRecord struct {
	bank       gen.OptUUID
	amount     gen.Money
	value      gen.OptDate
	expires    gen.OptDate
	recurrence gen.OptMemoRecurrence
}

// checkMemo checks the typed record before the API: the shapes the form
// can tell, each wrong one said at its field.
func checkMemo(r *http.Request, v map[string]string, errs map[string]ui.FormSaid) memoTypedRecord {
	var t memoTypedRecord
	say := func(field string, key i18n.Key) { errs[field] = ui.FormSaid{Key: key} }
	if v[ui.FieldHouseBank] != "" {
		id, err := uuid.Parse(v[ui.FieldHouseBank])
		if err != nil {
			say(ui.FieldHouseBank, i18n.CashMemoBankInvalid)
		}
		t.bank = gen.NewOptUUID(id)
	}
	amount, wrong := typedAmount(localeOf(r.Context()), v[ui.FieldMemoAmount])
	if wrong != "" {
		say(ui.FieldMemoAmount, wrong)
	}
	if !currencyCode.MatchString(v[ui.FieldCurrency]) {
		say(ui.FieldCurrency, i18n.CashCurrencyInvalid)
	}
	t.amount = gen.Money{Amount: amount, Currency: v[ui.FieldCurrency]}
	if v[ui.FieldItem] == "" {
		say(ui.FieldItem, i18n.CashMemoItemNeeded)
	}
	if utf8.RuneCountInString(v[ui.FieldMemoDesc]) > memoMaxDescription {
		say(ui.FieldMemoDesc, i18n.CashMemoTooLong)
	}
	if utf8.RuneCountInString(v[ui.FieldMemoReference]) > memoMaxReference {
		say(ui.FieldMemoReference, i18n.CashMemoTooLong)
	}
	var bad i18n.Key
	if t.value, bad = dateParam(v[ui.FieldMemoValueDate]); bad != "" || !t.value.Set {
		say(ui.FieldMemoValueDate, i18n.CashMemoDateNeeded)
	}
	if t.expires, bad = dateParam(v[ui.FieldMemoExpires]); bad != "" {
		say(ui.FieldMemoExpires, i18n.CashMemoDateNeeded)
	}
	t.recurrence = memoRecurrence(v, say)
	return t
}

// memoRecurrence is how the record repeats as typed; none when it is
// once.
func memoRecurrence(v map[string]string, say func(string, i18n.Key)) gen.OptMemoRecurrence {
	if v[ui.FieldMemoFrequency] == "" {
		return gen.OptMemoRecurrence{}
	}
	rec := gen.MemoRecurrence{Frequency: v[ui.FieldMemoFrequency]}
	until, bad := dateParam(v[ui.FieldMemoUntil])
	if bad != "" {
		say(ui.FieldMemoUntil, i18n.CashMemoDateNeeded)
	}
	rec.Until = until
	if c := v[ui.FieldMemoCount]; c != "" {
		n, err := strconv.ParseInt(c, 10, 32)
		if err != nil || n < 1 {
			say(ui.FieldMemoCount, i18n.CashMemoCountInvalid)
		}
		rec.Count = gen.NewOptInt32(int32(n))
	}
	return gen.NewOptMemoRecurrence(rec)
}

// createCashMemo enters the memo record: done, its page says so;
// refused, the form says why and keeps what was typed.
func (s *Server) createCashMemo(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.NewCashMemoPath, i18n.CashBack)
	if !ok {
		return
	}
	m, ok := s.memoMay(w, r, p, false)
	if !ok {
		return
	}
	f := ui.MemoForm{Action: ui.NewCashMemoPath, Back: ui.CashMemosPath, CSRF: p.CSRF, Key: key, Values: memoValues(r.PostForm),
		Errors: map[string]ui.FormSaid{}}
	company, err := uuid.Parse(f.Values[ui.FieldCompany])
	if err != nil {
		f.Errors[ui.FieldCompany] = ui.FormSaid{Key: i18n.CashCompanyNeeded}
	}
	t := checkMemo(r, f.Values, f.Errors)
	if len(f.Errors) > 0 {
		s.showMemoForm(w, r, p, m, f, http.StatusUnprocessableEntity)
		return
	}
	v := f.Values
	res, err := s.API.CreateMemoRecord(r.Context(), &gen.MemoRecordCreate{LegalEntityID: company, HouseBankID: t.bank, Amount: t.amount,
		ValueDate: t.value.Value, ExpiresOn: t.expires, Certainty: optional(v[ui.FieldMemoCertainty]), LiquidityItem: v[ui.FieldItem],
		Description: optional(v[ui.FieldMemoDesc]), Reference: optional(v[ui.FieldMemoReference]), Recurrence: t.recurrence},
		gen.CreateMemoRecordParams{IdempotencyKey: key})
	if got, ok := res.(*gen.MemoRecordHeaders); ok {
		http.Redirect(w, r, memoPath(got.Response.ID)+"?done=saved", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "createMemoRecord", res, err); show {
		s.memoRefused(w, r, p, m, f, prob)
	}
}

// memoRefused renders the form the API refused: its refusal, each field
// it names marked, and a fresh key, for what is sent again corrected is
// another request.
func (s *Server) memoRefused(w http.ResponseWriter, r *http.Request, p *person, m me, f ui.MemoForm, prob gen.Problem) {
	f.Refusal, f.Key = explainIn(i18n.CashWriteProblems, i18n.CashMemoRefusedTitle, prob, m), uuid.NewString()
	fieldErrors(prob, f.Errors, memoFields)
	s.showMemoForm(w, r, p, m, f, int(prob.Status))
}

// showMemoForm renders the form with status, its choices read again.
func (s *Server) showMemoForm(w http.ResponseWriter, r *http.Request, p *person, m me, f ui.MemoForm, status int) {
	title := i18n.CashMemoNew
	if f.Edit {
		title = i18n.CashMemoEditTitle
	} else {
		f.Companies = companyOptions(s.companies(r.Context(), m), "")
	}
	f.Banks, f.CashLists = s.memoBanks(r, m), s.cashLists(r.Context(), m)
	s.render(w, r, status, ui.CashMemoForm(s.page(title, ui.CashMemosPath, p, m), f))
}

// editCashMemo is the change of a memo record, filled with it as it
// stands, sent at its ETag.
func (s *Server) editCashMemo(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.memoMay(w, r, p, false)
	if !ok {
		return
	}
	res, err := s.API.GetMemoRecord(r.Context(), gen.GetMemoRecordParams{ID: id})
	got, ok := res.(*gen.GetMemoRecordOKHeaders)
	if !ok {
		s.unread(w, r, p, m, unreadable{op: "getMemoRecord", res: res, err: err, title: i18n.CashMemoEditTitle, nav: ui.CashMemosPath,
			heading: i18n.CashMemoRefusedRead, backText: i18n.CashBack})
		return
	}
	f := ui.MemoForm{Edit: true, Action: ui.CashMemoEditPath(id.String()), Back: memoPath(id), CSRF: p.CSRF, Key: uuid.NewString(),
		ETag: got.ETag.Or(""), Values: memoValuesOf(got.Response, localeOf(r.Context()))}
	s.showMemoForm(w, r, p, m, f, http.StatusOK)
}

// memoValuesOf are the record's fields as the form shows them, its amount
// in the person's locale.
func memoValuesOf(mr gen.MemoRecord, loc i18n.Locale) map[string]string {
	v := map[string]string{ui.FieldHouseBank: optionalID(mr.HouseBankID), ui.FieldMemoAmount: loc.AmountInput(mr.Amount.Amount),
		ui.FieldCurrency: mr.Amount.Currency, ui.FieldItem: mr.LiquidityItem, ui.FieldMemoCertainty: mr.Certainty, ui.FieldMemoDesc: mr.Description.Or(""),
		ui.FieldMemoReference: mr.Reference.Or(""), ui.FieldMemoValueDate: mr.ValueDate.Format("2006-01-02"),
		ui.FieldMemoExpires: mr.ExpiresOn.Format("2006-01-02")}
	if rec, ok := mr.Recurrence.Get(); ok {
		v[ui.FieldMemoFrequency] = rec.Frequency
		if until, ok := rec.Until.Get(); ok {
			v[ui.FieldMemoUntil] = until.Format("2006-01-02")
		}
		if n, ok := rec.Count.Get(); ok {
			v[ui.FieldMemoCount] = strconv.Itoa(int(n))
		}
	}
	return v
}

// updateCashMemo changes the record as typed, at the ETag the form was
// filled at: done, its page says so; refused, the form says why.
func (s *Server) updateCashMemo(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	ifMatch, key, ok := s.formFields(w, r, memoPath(id), i18n.CashBack)
	if !ok {
		return
	}
	m, ok := s.memoMay(w, r, p, false)
	if !ok {
		return
	}
	f := ui.MemoForm{Edit: true, Action: ui.CashMemoEditPath(id.String()), Back: memoPath(id), CSRF: p.CSRF, Key: key, ETag: ifMatch,
		Values: memoValues(r.PostForm), Errors: map[string]ui.FormSaid{}}
	t := checkMemo(r, f.Values, f.Errors)
	if len(f.Errors) > 0 {
		s.showMemoForm(w, r, p, m, f, http.StatusUnprocessableEntity)
		return
	}
	res, err := s.API.UpdateMemoRecord(r.Context(), memoPatch(f.Values, t), gen.UpdateMemoRecordParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	if _, ok := res.(*gen.UpdateMemoRecordOKHeaders); ok {
		http.Redirect(w, r, memoPath(id)+"?done=changed", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "updateMemoRecord", res, err); show {
		s.memoRefused(w, r, p, m, f, prob)
	}
}

// memoPatch is the change as a merge patch: every field the form shows,
// those left empty that may be cleared cleared (null); the certainty and
// the repetition, which may not, left as they are when empty.
func memoPatch(v map[string]string, t memoTypedRecord) *gen.MemoRecordUpdate {
	u := &gen.MemoRecordUpdate{Amount: gen.NewOptMoney(t.amount), ValueDate: t.value, ExpiresOn: t.expires, Certainty: optional(v[ui.FieldMemoCertainty]),
		LiquidityItem: gen.NewOptString(v[ui.FieldItem]), Recurrence: t.recurrence}
	if b, ok := t.bank.Get(); ok {
		u.HouseBankID = gen.NewOptNilUUID(b)
	} else {
		u.HouseBankID.SetToNull()
	}
	for field, to := range map[string]*gen.OptNilString{ui.FieldMemoDesc: &u.Description, ui.FieldMemoReference: &u.Reference} {
		if v[field] == "" {
			to.SetToNull()
		} else {
			*to = gen.NewOptNilString(v[field])
		}
	}
	return u
}

// memoUpload is the upload's form, of the company the person came from.
func (s *Server) memoUpload(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.memoMay(w, r, p, true)
	if !ok {
		return
	}
	companies := companyOptions(s.companies(r.Context(), m), "")
	f := ui.MemoUploadForm{CSRF: p.CSRF, Key: uuid.NewString(), Companies: companies,
		Values: map[string]string{ui.FieldCompany: defaultCompanyIn(r.URL.Query(), recentCompany(r), companies)}}
	s.render(w, r, http.StatusOK, ui.CashMemoUpload(s.page(i18n.CashMemoUploadTitle, ui.CashPath, p, m), f))
}

// uploadMemos uploads the batch: done, the page counts what it did and
// offers another; refused, it says why and keeps the company and key.
func (s *Server) uploadMemos(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.CashMemoUploadPath, i18n.CashBack)
	if !ok {
		return
	}
	m, ok := s.memoMay(w, r, p, true)
	if !ok {
		return
	}
	f := ui.MemoUploadForm{CSRF: p.CSRF, Key: key, Values: map[string]string{ui.FieldCompany: r.PostForm.Get(ui.FieldCompany),
		ui.FieldMemoBatch: strings.TrimSpace(r.PostForm.Get(ui.FieldMemoBatch))}, Errors: map[string]ui.FormSaid{}}
	company, err := uuid.Parse(f.Values[ui.FieldCompany])
	if err != nil {
		f.Errors[ui.FieldCompany] = ui.FormSaid{Key: i18n.CashCompanyNeeded}
	}
	if !memoBatchKey.MatchString(f.Values[ui.FieldMemoBatch]) {
		f.Errors[ui.FieldMemoBatch] = ui.FormSaid{Key: i18n.CashMemoBatchInvalid}
	}
	data, wrong := formFile(r, i18n.CashMemoFileNeeded, i18n.CashMemoFileTooLarge)
	if wrong == "" && len(data) > memoMaxFile {
		wrong = i18n.CashMemoFileTooLarge
	}
	if wrong != "" {
		f.Errors[ui.FieldFile] = ui.FormSaid{Key: wrong}
	}
	status := http.StatusOK
	if len(f.Errors) > 0 {
		status = http.StatusUnprocessableEntity
	} else {
		res, err := s.API.UploadMemoRecords(r.Context(), &gen.MemoRecordUploadMultipart{LegalEntityID: company, BatchKey: f.Values[ui.FieldMemoBatch],
			File: string(data)}, gen.UploadMemoRecordsParams{IdempotencyKey: key})
		got, done := res.(*gen.MemoRecordUploadResultHeaders)
		if !done {
			prob, show := s.refusal(w, r, p, "uploadMemoRecords", res, err)
			if !show {
				return
			}
			f.Refusal, status = explainIn(i18n.CashWriteProblems, i18n.CashMemoUploadRefused, prob, m), int(prob.Status)
			fieldErrors(prob, f.Errors, memoFields)
		} else {
			u := got.Response
			f.Result = &ui.MemoUploadResult{Batch: u.BatchKey, Rows: u.Rows, Created: u.Created, Changed: u.Changed, Unchanged: u.Unchanged,
				Cancelled: u.Cancelled, KeptRealised: u.KeptRealised,
				List: ui.CashMemosFor(url.Values{ui.FieldCompany: {company.String()}, ui.FieldMemoBatch: {u.BatchKey}})}
		}
	}
	// Whatever came of it, what is sent next is another request.
	f.Key, f.Companies = uuid.NewString(), companyOptions(s.companies(r.Context(), m), "")
	s.render(w, r, status, ui.CashMemoUpload(s.page(i18n.CashMemoUploadTitle, ui.CashPath, p, m), f))
}
