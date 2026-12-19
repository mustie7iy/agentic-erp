package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// recordsIDs are a stubbed tenant's ids: the person, a company, a hold
// and a run.
type recordsIDs struct{ me, company, hold, run uuid.UUID }

func newRecordsIDs() recordsIDs {
	return recordsIDs{me: uuid.New(), company: uuid.New(), hold: uuid.New(), run: uuid.New()}
}

// recordsAll are every permission the lane's pages look at.
var recordsAll = []string{permRecordsRead, permRecordsHold, permRecordsArchive, permReadCompanies, permReadEntries, permReadSuppliers}

// recordsHoldJSON is the company's hold of 2025 in the status.
func recordsHoldJSON(id recordsIDs, status string) *gen.LegalHold {
	return &gen.LegalHold{ID: id.hold, Version: 2, CreatedAt: stubDay, CreatedBy: id.me, UpdatedAt: stubDay, Scope: "fiscal_year",
		LegalEntityID: gen.NewOptUUID(id.company), CompanyCode: gen.NewOptString("2000"), CompanyName: gen.NewOptString("Acme GmbH"),
		FiscalYear: gen.NewOptInt32(2025), Reason: "CRA audit", Status: status, CreatedByName: "Rhea"}
}

// recordsRunJSON is the company's run of 2025 in the status; completed,
// with its file in two parts.
func recordsRunJSON(id recordsIDs, status string) *gen.ArchivingRun {
	run := &gen.ArchivingRun{ID: id.run, LegalEntityID: id.company, CompanyCode: "2000", DocumentKind: "journal_entry", FiscalYear: 2025,
		ConfigurationVersion: 9, Status: status, RequestedBy: id.me, RequestedByName: "Rhea", CreatedAt: stubDay, UpdatedAt: stubDay}
	switch status {
	case "completed":
		run.CompletedAt = gen.NewOptDateTime(stubDay)
		run.File = gen.NewOptArchiveFile(gen.ArchiveFile{Name: id.run.String() + ".jsonl", SHA256: strings.Repeat("a", 64),
			ManifestSHA256: strings.Repeat("b", 64), SizeBytes: 48213, EntryCount: 41, LineCount: 118,
			DebitTotal: gen.Money{Amount: "1840522.17", Currency: "EUR"}, Parts: []gen.ArchiveFilePart{
				{Part: 1, Name: "p1", SHA256: strings.Repeat("c", 64), SizeBytes: 1, EntryCount: 20},
				{Part: 2, Name: "p2", SHA256: strings.Repeat("d", 64), SizeBytes: 1, EntryCount: 21}}})
	case "failed":
		run.FailureCode = gen.NewOptString("records.year_not_closed")
	}
	return run
}

// recordsStubs answer the lane's pages and record its writes in sent.
func recordsStubs(t *testing.T, id recordsIDs, sent *hookSent) *stubbed {
	t.Helper()
	status := gen.RetentionStatus{LegalEntityID: id.company, CompanyCode: "2000", CompanyName: "Acme GmbH", DocumentKind: "journal_entry",
		HasRule: true, RetentionYears: gen.NewOptInt32(10), Source: gen.NewOptString("HGB §257"), ConfigurationVersion: 7, AsOf: stubDay,
		YearCount: 1, PastRetentionCount: 1, Years: []gen.RetentionYear{{FiscalYear: 2014, StartDate: stubDay, EndDate: stubDay,
			RetentionEnds: gen.NewOptDate(stubDay), PastRetention: true}}}
	holds := gen.LegalHoldPage{Items: []gen.LegalHold{*recordsHoldJSON(id, "active")}, NextPageToken: gen.NewOptString("h2")}
	runs := gen.ArchivingRunPage{Items: []gen.ArchivingRun{*recordsRunJSON(id, "completed")}, NextPageToken: gen.NewOptString("r2")}
	return &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":                answer(200, materialMeJSON(id.me, recordsAll...)),
		"GET /v1/legal-entities":    answer(200, `{"items":[`+masterEntityJSON(id.company, "2000", "active")+`]}`),
		"GET /v1/retention-status":  answerOf(t, &status),
		"GET /v1/legal-holds":       answerOf(t, &holds),
		"GET /v1/legal-holds/":      answerOf(t, recordsHoldJSON(id, "active")),
		"POST /v1/legal-holds":      sent.answer(201, string(must(t, recordsHoldJSON(id, "active")))),
		"POST /v1/legal-holds/":     sent.answer(200, string(must(t, recordsHoldJSON(id, "released")))),
		"GET /v1/archiving-runs":    answerOf(t, &runs),
		"GET /v1/archiving-runs/":   answerOf(t, recordsRunJSON(id, "completed")),
		"POST /v1/archiving-runs":   sent.answer(201, string(must(t, recordsRunJSON(id, "queued")))),
		"GET /v1/business-partners": answer(200, `{"items":[`+strings.Replace(customerJSON(uuid.New()), "C0001", "BP9", 1)+`]}`),
		"GET /v1/archiving-runs/" + id.run.String() + "/file": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/x-ndjson")
			_, _ = w.Write([]byte("{}\n")) // a test's own stub
		},
	}}
}

// The API's refusals and its failure.
var (
	recordsDenied = answer(403, problemJSON(403, "identity.permission_missing"))
	recordsDown   = answer(503, problemJSON(503, "platform.unavailable"))
)

// TestRecordsRetentionStubbed: the status page asks for the company and
// kind chosen (journal entries by default), links a year past retention
// to its archiving and its hold, and says why there is nothing to show:
// no company, a company that is no id, the API's refusal; a person who
// may not archive or hold is offered neither.
func TestRecordsRetentionStubbed(t *testing.T) {
	t.Parallel()
	id := newRecordsIDs()
	st := recordsStubs(t, id, &hookSent{})
	_, b, _ := stubStack(t, st)
	p := b.get(ui.RetentionPath).page(t)
	holds(t, "the status", p.mainText(), "Acme GmbH", "10 years after the fiscal year ends", "HGB §257", "2014", "Archive", "Place a hold")
	if q := st.asked("document_kind"); q.Get("document_kind") != "journal_entry" || q.Get("legal_entity_id") != id.company.String() {
		t.Errorf("the status's query: got %v, want the company's journal entries", q)
	}
	b.get(ui.RetentionFor(url.Values{ui.FieldRecordsKind: {"personal_data"}, ui.FieldCompany: {id.company.String()}}))
	if q := st.asked("document_kind"); q.Get("document_kind") != "personal_data" {
		t.Errorf("personal data: got %v", q)
	}
	r := b.get(ui.RetentionFor(url.Values{ui.FieldCompany: {"nope"}}))
	status(t, "no id", r, http.StatusBadRequest)
	st.routes["GET /v1/retention-status"] = answer(409, problemJSON(409, "config.not_bootstrapped"))
	r = b.get(ui.RetentionPath)
	status(t, "refused", r, http.StatusConflict)
	holds(t, "refused", r.page(t).mainText(), "The tenant has no configuration yet")
	st.routes["GET /v1/retention-status"] = recordsDown
	if r := b.get(ui.RetentionPath); r.status < 500 {
		t.Errorf("the API down: got %d", r.status)
	}
	st.routes["GET /v1/legal-entities"] = answer(200, `{"items":[]}`)
	holds(t, "no company", b.get(ui.RetentionPath).page(t).mainText(), "No company to show")
	st.routes["GET /v1/legal-entities"] = answer(200, `{"items":[`+masterEntityJSON(id.company, "2000", "active")+`]}`)
	st.routes["GET /v1/retention-status"] = answerOf(t, &gen.RetentionStatus{LegalEntityID: id.company, CompanyCode: "2000", DocumentKind: "journal_entry",
		Years: []gen.RetentionYear{{FiscalYear: 2014, StartDate: stubDay, EndDate: stubDay, PastRetention: true, Archived: true, LegalHold: true}}})
	st.routes["GET /v1/me"] = answer(200, materialMeJSON(id.me, permRecordsRead, permReadCompanies))
	reader := b.get(ui.RetentionPath).page(t)
	holds(t, "a reader", reader.mainText(), "No rule: nothing is past retention", "Its legal holds")
	if strings.Contains(reader.mainText(), "Place a hold") || strings.Contains(reader.mainText(), "Its archiving runs") {
		t.Error("a reader: offered a hold or the runs")
	}
}

// TestRecordsHoldsStubbed: the holds' list asks for the active ones by
// default, the tab and filters chosen and the next page; filters that
// are none answer 400; a hold's page offers its release only while it is
// active and to a person who may manage holds, links its company and its
// year; a release without a reason keeps the form's key; the API's
// refusal is said on the page; a hold missing or not an id has none.
func TestRecordsHoldsStubbed(t *testing.T) {
	t.Parallel()
	id := newRecordsIDs()
	sent := &hookSent{}
	st := recordsStubs(t, id, sent)
	_, b, token := stubStack(t, st)
	holds(t, "the list", b.get(ui.LegalHoldsPath).page(t).mainText(), "Acme GmbH", "fiscal year 2025", "CRA audit", "Rhea", "Place a legal hold")
	if q := st.asked("page_size"); q.Get("status") != "active" {
		t.Errorf("the default tab: got %v, want the active holds", q)
	}
	for tab, want := range map[string]string{ui.AccessRoleAll: "", "released": "released"} {
		b.get(ui.LegalHoldsFor(url.Values{ui.FieldStatus: {tab}, ui.FieldYear: {"2025"}, ui.FieldRecordsScope: {"fiscal_year"}}))
		if q := st.asked("page_size"); q.Get("status") != want || q.Get("fiscal_year") != "2025" || q.Get("scope") != "fiscal_year" {
			t.Errorf("tab %s: got %v", tab, q)
		}
	}
	for name, q := range map[string]string{"company": "legal_entity_id=nope", "year": "fiscal_year=25"} {
		status(t, name, b.get(ui.LegalHoldsPath+"?"+q), http.StatusBadRequest)
	}
	st.routes["GET /v1/legal-holds"] = recordsDenied
	status(t, "list refused", b.get(ui.LegalHoldsPath), http.StatusForbidden)
	st.routes["GET /v1/legal-holds"] = recordsDown
	if r := b.get(ui.LegalHoldsPath); r.status < 500 {
		t.Errorf("the list with the API down: got %d", r.status)
	}

	path := ui.LegalHoldPath(id.hold.String())
	doc := b.get(path).page(t)
	holds(t, "the hold", doc.mainText(), "CRA audit", "Release the hold")
	if links := linksOf(doc); !links[ui.CompanyPath(id.company.String())] {
		t.Error("the hold: its company not linked")
	}
	release := ui.LegalHoldReleasePath(id.hold.String())
	f := url.Values{ui.FieldIdempotency: {uuid.NewString()}, ui.FieldIfMatch: {`"2"`}}
	r := hookPostAs(b, token, release, f)
	status(t, "no reason", r, http.StatusUnprocessableEntity)
	if got := field(r.page(t).form(release), ui.FieldIdempotency); got != f.Get(ui.FieldIdempotency) {
		t.Errorf("no reason: got key %q, want the one sent kept", got)
	}
	f.Set("comment", "Settled")
	if r := hookPostAs(b, token, release, f); r.status != http.StatusSeeOther || sent.last().ifMatch != `"2"` {
		t.Errorf("released: got %d sent at %q, want 303 at the version read", r.status, sent.last().ifMatch)
	}
	st.routes["POST /v1/legal-holds/"] = answer(409, problemJSON(409, "records.legal_hold_released"))
	r = hookPostAs(b, token, release, f)
	status(t, "released twice", r, http.StatusConflict)
	holds(t, "released twice", r.page(t).mainText(), "This hold is already released.")
	st.routes["POST /v1/legal-holds/"] = recordsDown
	if r := hookPostAs(b, token, release, f); r.status < 500 {
		t.Errorf("released with the API down: got %d", r.status)
	}
	status(t, "release of no id", hookPostAs(b, token, ui.LegalHoldReleasePath("nope"), f), http.StatusNotFound)
	status(t, "release without a key", hookPostAs(b, token, release, url.Values{"comment": {"x"}}), http.StatusBadRequest)

	partner := recordsHoldJSON(id, "released")
	partner.Scope, partner.LegalEntityID, partner.CompanyCode, partner.CompanyName, partner.FiscalYear = "business_partner", gen.OptUUID{},
		gen.OptString{}, gen.OptString{}, gen.OptInt32{}
	partner.PartnerNumber, partner.PartnerName = gen.NewOptString("BP9"), gen.NewOptString("Ivy Moreau")
	partner.ReleasedAt, partner.ReleasedByName, partner.ReleaseReason = gen.NewOptDateTime(stubDay), gen.NewOptString("Petra"), gen.NewOptString("Settled")
	st.routes["GET /v1/legal-holds/"] = answerOf(t, partner)
	released := b.get(path).page(t).mainText()
	holds(t, "a partner's released hold", released, "Ivy Moreau", "BP9", "Petra", "Settled")
	if strings.Contains(released, "Release the hold") {
		t.Error("a released hold: offered its release")
	}
	st.routes["GET /v1/legal-holds/"] = answer(404, problemJSON(404, "request.not_found"))
	status(t, "missing", b.get(path), http.StatusNotFound)
	status(t, "no id", b.get(ui.LegalHoldPath("nope")), http.StatusNotFound)
}

// TestRecordsHoldFormStubbed: a new hold's form is barred to a person
// who may not manage holds; a partner's number is looked up, a refused
// lookup said; the API's refusal marks the
// field it names and the form is drawn under a new key; only the scope's
// fields are sent.
func TestRecordsHoldFormStubbed(t *testing.T) {
	t.Parallel()
	id := newRecordsIDs()
	sent := &hookSent{}
	st := recordsStubs(t, id, sent)
	_, b, token := stubStack(t, st)
	form := b.get(ui.NewLegalHoldFor(url.Values{ui.FieldYear: {"2025"}})).page(t)
	holds(t, "the form", form.mainText(), "A company's fiscal year", "Place the hold")
	key := uuid.NewString()
	post := func(fields map[string]string) response {
		t.Helper()
		v := url.Values{ui.FieldIdempotency: {key}}
		for k, x := range fields {
			v.Set(k, x)
		}
		return hookPostAs(b, token, ui.NewLegalHoldPath, v)
	}
	co := id.company.String()
	if r := post(map[string]string{ui.FieldRecordsScope: "business_partner", ui.FieldRecordsPartner: "BP9", ui.FieldRecordsReason: "Dispute",
		ui.FieldCompany: co, ui.FieldYear: "2025"}); r.status != http.StatusSeeOther ||
		!strings.Contains(sent.last().body, `"partner_id"`) || strings.Contains(sent.last().body, "fiscal_year\":") {
		t.Errorf("a partner's hold: got %d sending %s, want 303 with the partner alone", r.status, sent.last().body)
	}
	st.routes["GET /v1/business-partners"] = recordsDenied
	r := post(map[string]string{ui.FieldRecordsScope: "business_partner", ui.FieldRecordsPartner: "BP9", ui.FieldRecordsReason: "x"})
	status(t, "lookup refused", r, http.StatusForbidden)
	holds(t, "lookup refused", r.page(t).mainText(), "The business partner could not be looked up")
	st.routes["GET /v1/business-partners"] = recordsDown
	if r := post(map[string]string{ui.FieldRecordsScope: "business_partner", ui.FieldRecordsPartner: "BP9", ui.FieldRecordsReason: "x"}); r.status < 500 {
		t.Errorf("lookup with the API down: got %d", r.status)
	}
	year := map[string]string{ui.FieldRecordsScope: "fiscal_year", ui.FieldCompany: co, ui.FieldYear: "2025", ui.FieldRecordsReason: "Audit"}
	st.routes["POST /v1/legal-holds"] = answer(422, `{"type":"about:blank","title":"Stubbed","status":422,"code":"request.validation_failed",
		"errors":[{"field":"fiscal_year","code":"x","message":"not set up"}]}`)
	r = post(year)
	status(t, "refused", r, http.StatusUnprocessableEntity)
	p := r.page(t)
	holds(t, "refused", p.mainText(), "The legal hold was not placed", "The system refused this value")
	if got := field(p.form(ui.NewLegalHoldPath), ui.FieldIdempotency); got == key {
		t.Error("refused by the API: got the key sent, want a new one")
	}
	st.routes["POST /v1/legal-holds"] = recordsDown
	if r := post(year); r.status < 500 {
		t.Errorf("placed with the API down: got %d", r.status)
	}
	status(t, "no key", hookPostAs(b, token, ui.NewLegalHoldPath, url.Values{}), http.StatusBadRequest)
	st.routes["GET /v1/me"] = answer(200, materialMeJSON(id.me, permRecordsRead))
	status(t, "barred", b.get(ui.NewLegalHoldPath), http.StatusForbidden)
	status(t, "barred post", post(year), http.StatusForbidden)
	if strings.Contains(b.get(ui.LegalHoldsPath).page(t).mainText(), "Place a legal hold") {
		t.Error("a reader: offered a new hold")
	}
	st.routes["GET /v1/legal-holds/"] = answerOf(t, recordsHoldJSON(id, "active"))
	if strings.Contains(b.get(ui.LegalHoldPath(id.hold.String())).page(t).mainText(), "Release the hold") {
		t.Error("a reader: offered the release")
	}
}

// TestRecordsHoldFormChecks: what the screen finds wrong in a new hold is
// said at its field with the key kept: no scope, no company, a year that
// is none, no partner number, no reason, a partner number of nobody the
// person may see.
func TestRecordsHoldFormChecks(t *testing.T) {
	t.Parallel()
	id := newRecordsIDs()
	_, b, token := stubStack(t, recordsStubs(t, id, &hookSent{}))
	key, co := uuid.NewString(), id.company.String()
	post := func(fields map[string]string) response {
		t.Helper()
		v := url.Values{ui.FieldIdempotency: {key}}
		for k, x := range fields {
			v.Set(k, x)
		}
		return hookPostAs(b, token, ui.NewLegalHoldPath, v)
	}
	for name, tc := range map[string]struct {
		fields map[string]string
		want   string
	}{
		"no scope":     {map[string]string{ui.FieldRecordsReason: "x"}, "Choose what the hold covers"},
		"no company":   {map[string]string{ui.FieldRecordsScope: "fiscal_year", ui.FieldYear: "2025", ui.FieldRecordsReason: "x"}, "Choose the company"},
		"no year":      {map[string]string{ui.FieldRecordsScope: "fiscal_year", ui.FieldCompany: co, ui.FieldRecordsReason: "x"}, "Enter the fiscal year"},
		"bad year":     {map[string]string{ui.FieldRecordsScope: "fiscal_year", ui.FieldCompany: co, ui.FieldYear: "25", ui.FieldRecordsReason: "x"}, "four digits"},
		"no partner":   {map[string]string{ui.FieldRecordsScope: "business_partner", ui.FieldRecordsReason: "x"}, "Enter the business partner's number"},
		"no reason":    {map[string]string{ui.FieldRecordsScope: "business_partner", ui.FieldRecordsPartner: "BP9", ui.FieldRecordsReason: " "}, "Enter the reason."},
		"partner none": {map[string]string{ui.FieldRecordsScope: "business_partner", ui.FieldRecordsPartner: "BP1", ui.FieldRecordsReason: "x"}, "No business partner you may see"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := post(tc.fields)
			status(t, name, r, http.StatusUnprocessableEntity)
			p := r.page(t)
			holds(t, name, p.mainText(), tc.want)
			if got := field(p.form(ui.NewLegalHoldPath), ui.FieldIdempotency); got != key {
				t.Errorf("got key %q, want the one sent kept", got)
			}
		})
	}
}

// TestRecordsRunsStubbed: the runs' list asks for the tab and filters
// chosen and shows each run's entries; filters that are none answer 400;
// a completed run's file in parts offers each part, a reader of no
// entries none; a failed run says why in the person's words; the file is
// streamed uncached, a part by its number, and the API's refusal is said
// on a page of its own.
func TestRecordsRunsStubbed(t *testing.T) {
	t.Parallel()
	id := newRecordsIDs()
	st := recordsStubs(t, id, &hookSent{})
	_, b, _ := stubStack(t, st)
	holds(t, "the list", b.get(ui.ArchivingRunsFor(url.Values{ui.FieldStatus: {"completed"}, ui.FieldYear: {"2025"}})).page(t).mainText(),
		"2025", "2000", "Journal entries", "Completed", "Rhea", "41", "Start an archiving run")
	if q := st.asked("page_size"); q.Get("status") != "completed" || q.Get("fiscal_year") != "2025" {
		t.Errorf("the list's query: got %v", q)
	}
	for name, q := range map[string]string{"company": "legal_entity_id=nope", "year": "fiscal_year=x"} {
		status(t, name, b.get(ui.ArchivingRunsPath+"?"+q), http.StatusBadRequest)
	}
	st.routes["GET /v1/archiving-runs"] = recordsDenied
	status(t, "list refused", b.get(ui.ArchivingRunsPath), http.StatusForbidden)
	st.routes["GET /v1/archiving-runs"] = recordsDown
	if r := b.get(ui.ArchivingRunsPath); r.status < 500 {
		t.Errorf("the list with the API down: got %d", r.status)
	}

	path := ui.ArchivingRunPath(id.run.String())
	doc := b.get(path).page(t)
	holds(t, "the run", doc.mainText(), "Completed", "Download part 1", "Download part 2", "EUR")
	if !linksOf(doc)[ui.ArchivingRunFilePath(id.run.String(), 2)] {
		t.Error("a run in parts: no download of its second part")
	}
	file := b.get(ui.ArchivingRunFilePath(id.run.String(), 2))
	if file.status != http.StatusOK || file.header.Get("Cache-Control") != "no-store" ||
		!strings.Contains(file.header.Get("Content-Disposition"), id.run.String()+".part-2.jsonl") {
		t.Errorf("a part: got %d %v", file.status, file.header)
	}
	if q := st.asked("part"); q.Get("part") != "2" {
		t.Errorf("a part: asked %v", q)
	}
	for _, bad := range []string{"0", "x", "100001"} {
		status(t, "part "+bad, b.get(ui.ArchivingRunFilePath(id.run.String(), 0)+"?part="+bad), http.StatusNotFound)
	}
	status(t, "file of no id", b.get(ui.ArchivingRunFilePath("nope", 0)), http.StatusNotFound)
	st.routes["GET /v1/archiving-runs/"+id.run.String()+"/file"] = answer(409, problemJSON(409, "records.archive_in_parts"))
	r := b.get(ui.ArchivingRunFilePath(id.run.String(), 0))
	status(t, "file refused", r, http.StatusConflict)
	holds(t, "file refused", r.page(t).mainText(), "This file is written in parts")

	st.routes["GET /v1/archiving-runs/"] = answerOf(t, recordsRunJSON(id, "failed"))
	holds(t, "failed", b.get(path).page(t).mainText(), "The run failed", "A period of the year was opened since.")
	st.routes["GET /v1/archiving-runs/"] = answerOf(t, recordsRunJSON(id, "queued"))
	poll := b.get(ui.ArchivingRunStatusPath(id.run.String()), "HX-Request", "true")
	status(t, "polled", poll, http.StatusNoContent)
	st.routes["GET /v1/archiving-runs/"] = answer(404, problemJSON(404, "request.not_found"))
	status(t, "missing", b.get(path), http.StatusNotFound)
	status(t, "no id", b.get(ui.ArchivingRunPath("nope")), http.StatusNotFound)
	st.routes["GET /v1/archiving-runs/"] = answerOf(t, recordsRunJSON(id, "completed"))
	st.routes["GET /v1/me"] = answer(200, materialMeJSON(id.me, permRecordsArchive))
	reader := b.get(path).page(t)
	holds(t, "no entries", reader.mainText(), "Downloading needs the journal's read")
	if linksOf(reader)[ui.ArchivingRunFilePath(id.run.String(), 1)] || linksOf(reader)[ui.CompanyPath(id.company.String())] {
		t.Error("a person who may not read entries or companies: offered the file or the company")
	}
}

// TestRecordsRunFormStubbed: a new run's form is barred to a person who
// may not run archiving; what the screen finds wrong keeps the key; the
// API's new run and its run already there each lead to the run's page,
// saying which; a year the API refuses is said at its field under a new
// key.
func TestRecordsRunFormStubbed(t *testing.T) {
	t.Parallel()
	id := newRecordsIDs()
	st := recordsStubs(t, id, &hookSent{})
	_, b, token := stubStack(t, st)
	holds(t, "the form", b.get(ui.NewArchivingRunPath).page(t).mainText(), "Archive the year", "Acme 2000")
	key := uuid.NewString()
	post := func(fields url.Values) response {
		t.Helper()
		fields.Set(ui.FieldIdempotency, key)
		return hookPostAs(b, token, ui.NewArchivingRunPath, fields)
	}
	co := id.company.String()
	r := post(url.Values{ui.FieldYear: {"x"}})
	status(t, "wrong", r, http.StatusUnprocessableEntity)
	p := r.page(t)
	holds(t, "wrong", p.mainText(), "Choose the company", "Enter a fiscal year of four digits", "Choose the document kind")
	if got := field(p.form(ui.NewArchivingRunPath), ui.FieldIdempotency); got != key {
		t.Errorf("wrong: got key %q, want the one sent kept", got)
	}
	right := url.Values{ui.FieldCompany: {co}, ui.FieldRecordsKind: {"journal_entry"}, ui.FieldYear: {"2025"}}
	if r := post(right); r.status != http.StatusSeeOther || !strings.HasSuffix(r.location(), "done=queued") {
		t.Errorf("queued: got %d to %q", r.status, r.location())
	}
	st.routes["POST /v1/archiving-runs"] = answer(200, string(must(t, recordsRunJSON(id, "completed"))))
	if r := post(right); r.status != http.StatusSeeOther || !strings.HasSuffix(r.location(), "done=existing") {
		t.Errorf("there already: got %d to %q", r.status, r.location())
	}
	st.routes["POST /v1/archiving-runs"] = answer(422, problemJSON(422, "records.year_not_past_retention"))
	r = post(right)
	status(t, "refused", r, http.StatusUnprocessableEntity)
	p = r.page(t)
	holds(t, "refused", p.mainText(), "This year is not past retention under the company's rule.")
	if got := field(p.form(ui.NewArchivingRunPath), ui.FieldIdempotency); got == key {
		t.Error("refused by the API: got the key sent, want a new one")
	}
	st.routes["POST /v1/archiving-runs"] = answer(422, `{"type":"about:blank","title":"Stubbed","status":422,"code":"request.validation_failed",
		"errors":[{"field":"document_kind","code":"x","message":"m"}]}`)
	holds(t, "kind refused", post(right).page(t).mainText(), "The system refused this value")
	st.routes["POST /v1/archiving-runs"] = recordsDown
	if r := post(right); r.status < 500 {
		t.Errorf("started with the API down: got %d", r.status)
	}
	status(t, "no key", hookPostAs(b, token, ui.NewArchivingRunPath, url.Values{}), http.StatusBadRequest)
	st.routes["GET /v1/me"] = answer(200, materialMeJSON(id.me, permRecordsRead))
	status(t, "barred", b.get(ui.NewArchivingRunPath), http.StatusForbidden)
	status(t, "barred post", post(right), http.StatusForbidden)
	if strings.Contains(b.get(ui.ArchivingRunsPath).page(t).mainText(), "Start an archiving run") {
		t.Error("a reader: offered a new run")
	}
}

// TestRecordsWhoFails: with who the person is unreadable, every page of
// the lane answers the API's failure and calls nothing else.
func TestRecordsWhoFails(t *testing.T) {
	t.Parallel()
	id := newRecordsIDs()
	st := recordsStubs(t, id, &hookSent{})
	_, b, token := stubStack(t, st)
	st.routes["GET /v1/me"] = recordsDown
	sent := url.Values{ui.FieldIdempotency: {uuid.NewString()}, ui.FieldIfMatch: {`"1"`}}
	for _, path := range []string{ui.RetentionPath, ui.LegalHoldsPath, ui.NewLegalHoldPath, ui.LegalHoldPath(id.hold.String()), ui.ArchivingRunsPath,
		ui.NewArchivingRunPath, ui.ArchivingRunPath(id.run.String()), ui.ArchivingRunFilePath(id.run.String(), 0)} {
		if r := b.get(path); r.status < 500 {
			t.Errorf("GET %s: got %d, want the API's failure", path, r.status)
		}
	}
	for _, path := range []string{ui.NewLegalHoldPath, ui.LegalHoldReleasePath(id.hold.String()), ui.NewArchivingRunPath} {
		if r := hookPostAs(b, token, path, sent); r.status < 500 {
			t.Errorf("POST %s: got %d, want the API's failure", path, r.status)
		}
	}
}
