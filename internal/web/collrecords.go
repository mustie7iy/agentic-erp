package web

import (
	"net/http"
	"net/url"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The collector's records (lane scrcoll; ADR-0052 §2, ADR-0065 As built,
// ADR-0085): collector assignments, contacts with customers, promises to
// pay and dunning blocks, each a list by company, a record's page and a
// form that records one (collforms.go); an assignment is removed and a
// block released from its page. The worklist links to the four lists, the
// dunning runs to the blocks. Who may record, remove and release is the
// API's to decide: the pages hide only what the person's permissions do
// not hold (advisory, ADR-0052 §7).

// The permissions the records' writes hide by, each its operation's
// x-permission; the reads are the worklist's (permReadWorklist) and, for
// the blocks, the dunning runs' (permReadDunning).
const (
	permAssignCollectors = "collections.collector.assign"
	permWriteWorklist    = "collections.worklist.write"
	permBlockDunning     = "collections.dunning.block"
)

// collKind is what differs between the kinds: the read's and the write's
// permissions, the operations, the statuses the list has as tabs (none
// where the API filters by none) and the notices of what was done.
type collKind struct {
	read, write            string
	list, get, create, end string
	statuses               map[string]i18n.Key
	tabs                   []string
	created, ended         string
}

// collKinds are the four kinds.
var collKinds = map[string]collKind{
	ui.CollCollectors: {read: permReadWorklist, write: permAssignCollectors, list: "listCollectorAssignments", get: "getCollectorAssignment",
		create: "createCollectorAssignment", end: "removeCollectorAssignment", tabs: []string{"", "active", "removed"},
		statuses: map[string]i18n.Key{"active": i18n.CollRecActive, "removed": i18n.CollRecRemoved}, created: "assigned", ended: "removed"},
	ui.CollContacts: {read: permReadWorklist, write: permWriteWorklist, list: "listCustomerContacts", get: "getCustomerContact",
		create: "createCustomerContact", created: "recorded"},
	ui.CollPromises: {read: permReadWorklist, write: permWriteWorklist, list: "listPromisesToPay", get: "getPromiseToPay",
		create: "createPromiseToPay", statuses: map[string]i18n.Key{"open": i18n.CollRecOpen, "kept": i18n.CollRecKept, "broken": i18n.CollRecBroken},
		created: "recorded"},
	ui.CollBlocks: {read: permReadDunning, write: permBlockDunning, list: "listDunningBlocks", get: "getDunningBlock", create: "createDunningBlock",
		end: "releaseDunningBlock", tabs: []string{"", "active", "released"},
		statuses: map[string]i18n.Key{"active": i18n.CollRecActive, "released": i18n.CollRecReleased}, created: "placed", ended: "released"},
	// A dispute case's form only: its list and pages are collections_disputes.go's.
	ui.CollDisputes: {read: permReadDisputes, write: permWriteDisputes, create: "createDisputeCase", created: "case-opened"},
	// The receivables documents' forms: their lists and pages are ardocs.go's.
	ui.CollDownPayments:  {read: permReadReceivables, write: permRequestCustomerDownPayments, create: "createCustomerDownPayment", created: "requested"},
	ui.CollRefunds:       {read: permReadReceivables, write: permRequestRefunds, create: "createCustomerRefund", created: "requested"},
	ui.CollRequestRefund: {read: permReadReceivables, write: permRequestRefunds, create: "refundCreditMemoRequest", created: "requested"},
}

// collDone are the notices of what was just done to a record.
var collDone = map[string]i18n.Key{"assigned": i18n.CollRecDoneAssigned, "recorded": i18n.CollRecDoneRecorded, "placed": i18n.CollRecDonePlaced,
	"removed": i18n.CollRecDoneRemoved, "released": i18n.CollRecDoneReleased, "case-opened": i18n.CollRecDoneOpened, "updated": i18n.CollRecDoneUpdated}

// collOrder is the kinds in the order they are routed.
var collOrder = []string{ui.CollCollectors, ui.CollContacts, ui.CollPromises, ui.CollBlocks}

// collRecordRoutes routes the records' pages; routes.go's screenRoutes
// calls it.
func (s *Server) collRecordRoutes(route func(string, http.HandlerFunc)) {
	for _, kind := range collOrder {
		path := ui.CollListPath(kind, nil)
		route("GET "+path, s.signedIn(s.collList(kind)))
		route("GET "+path+"/new", s.signedIn(s.collNew(kind)))
		route("POST "+path+"/new", s.signedIn(s.csrf(s.collCreate(kind))))
		route("GET "+path+"/{id}", s.signedIn(s.collShow(kind)))
	}
	route("POST "+ui.CollectorsPath+"/{id}/"+ui.CollRemove, s.signedIn(s.csrf(s.collEnd(ui.CollCollectors))))
	route("POST "+ui.BlocksPath+"/{id}/"+ui.CollRelease, s.signedIn(s.csrf(s.collEnd(ui.CollBlocks))))
	for _, kind := range []string{ui.CollDisputes, ui.CollDownPayments, ui.CollRefunds, ui.CollRequestRefund} {
		route("GET "+ui.CollNewPath(kind, nil), s.signedIn(s.collNew(kind)))
		route("POST "+ui.CollNewPath(kind, nil), s.signedIn(s.csrf(s.collCreate(kind))))
	}
	route("POST "+ui.DisputesPath+"/{id}/"+ui.DisputeUpdate, s.signedIn(s.csrf(s.updateDispute)))
}

// collRecordScreens are the operations each of the records' routes
// calls, by its pattern; operations.go's Screens takes them in. A form's
// reads are its page's and, sent, its write's and its lookups.
var collRecordScreens = func() map[string][]Operation {
	out := map[string][]Operation{}
	for _, kind := range collOrder {
		k, path := collKinds[kind], ui.CollListPath(kind, nil)
		page := []Operation{opMe, {ID: k.get, HiddenBy: k.read}}
		form := collFormReads(kind)
		out["GET "+path] = []Operation{opMe, opCompanies, {ID: k.list, HiddenBy: k.read}}
		out["GET "+path+"/new"] = form
		out["POST "+path+"/new"] = append(append([]Operation{{ID: k.create, HiddenBy: k.write, HumanOnly: true}}, collFormLookups(kind)...), form...)
		out["GET "+path+"/{id}"] = page
		if k.end != "" {
			verb := ui.CollRemove
			if kind == ui.CollBlocks {
				verb = ui.CollRelease
			}
			out["POST "+path+"/{id}/"+verb] = append([]Operation{{ID: k.end, HiddenBy: k.write, HumanOnly: true}}, page...)
		}
	}
	form := collFormReads(ui.CollDisputes)
	out["GET /disputes/new"] = form
	out["POST /disputes/new"] = append(append([]Operation{{ID: "createDisputeCase", HiddenBy: permWriteDisputes, HumanOnly: true}},
		collFormLookups(ui.CollDisputes)...), form...)
	for _, kind := range []string{ui.CollDownPayments, ui.CollRefunds, ui.CollRequestRefund} {
		k, path := collKinds[kind], ui.CollNewPath(kind, nil)
		out["GET "+path] = collFormReads(kind)
		out["POST "+path] = append(append([]Operation{{ID: k.create, HiddenBy: k.write, HumanOnly: true}}, collFormLookups(kind)...),
			collFormReads(kind)...)
	}
	out["POST /disputes/{id}/"+ui.DisputeUpdate] = append([]Operation{{ID: "updateDisputeCase", HiddenBy: permWriteDisputes, HumanOnly: true}},
		opDispute...)
	return out
}()

// collList is a kind's list: a company's, or every company's the person
// may see, the latest first as the API orders it.
func (s *Server) collList(kind string) func(http.ResponseWriter, *http.Request, *person) {
	return func(w http.ResponseWriter, r *http.Request, p *person) {
		m, ok := s.whoami(w, r, p)
		if !ok {
			return
		}
		k, q := collKinds[kind], r.URL.Query()
		l := ui.CollList{Kind: kind, Status: q.Get(ui.FieldStatus), Companies: companyOptions(s.companies(r.Context(), m), q.Get(ui.FieldCompany))}
		if k.tabs != nil {
			l.Tabs = statusTabsOf(func(v url.Values) string { return ui.CollListPath(kind, v) }, q, k.tabs, k.statuses, i18n.InvoicesStatusAll)
		}
		if m.may(k.write) {
			l.New = ui.CollNewPath(kind, url.Values{ui.FieldCompany: {q.Get(ui.FieldCompany)}})
		}
		status := http.StatusOK
		company, token, valid := companyAndPage(q)
		if !valid {
			l.Invalid, status = true, http.StatusBadRequest
		} else {
			res, err := s.collPage(r, kind, company, l.Status, token)
			rows, next, isPage := collRows(kind, res)
			if !isPage {
				prob, show := s.refusal(w, r, p, k.list, res, err)
				if !show {
					return
				}
				l.Refusal, status = explainIn(i18n.CollRecProblems, collTitles(kind).refused, prob, m), int(prob.Status)
			}
			l.Rows, l.More = rows, nextList(func(v url.Values) string { return ui.CollListPath(kind, v) }, q, next)
		}
		s.render(w, r, status, ui.CollRecords(s.page(collTitles(kind).title, ui.CollListPath(kind, nil), p, m), l))
	}
}

// collTitle are a kind's list's title and refusal's title.
type collTitle struct{ title, refused, record i18n.Key }

// collTitles are the kind's titles.
func collTitles(kind string) collTitle {
	return map[string]collTitle{
		ui.CollCollectors:    {i18n.CollRecCollectorsTitle, i18n.CollRecCollectorsRefused, i18n.CollRecCollectorTitle},
		ui.CollContacts:      {i18n.CollRecContactsTitle, i18n.CollRecContactsRefused, i18n.CollRecContactTitle},
		ui.CollPromises:      {i18n.CollRecPromisesTitle, i18n.CollRecPromisesRefused, i18n.CollRecPromiseTitle},
		ui.CollBlocks:        {i18n.CollRecBlocksTitle, i18n.CollRecBlocksRefused, i18n.CollRecBlockTitle},
		ui.CollDisputes:      {i18n.CollectionDisputesTitle, i18n.CollectionDisputesRefusedTitle, i18n.CollectionCaseTitle},
		ui.CollDownPayments:  {i18n.ArDocDownPaymentsTitle, i18n.ArDocDownPaymentsRefused, i18n.ArDocDownPaymentTitle},
		ui.CollRefunds:       {i18n.ArDocRefundsTitle, i18n.ArDocRefundsRefused, i18n.ArDocRefundTitle},
		ui.CollRequestRefund: {i18n.ArDocRefundsTitle, i18n.ArDocRefundsRefused, i18n.ArDocRequestRefundTitle},
	}[kind]
}

// collPage reads a page of the kind's records of the company (every
// company's when unset) in the status (any when "").
func (s *Server) collPage(r *http.Request, kind string, company gen.OptUUID, status string, token gen.OptString) (any, error) {
	ctx, size, st := r.Context(), gen.NewOptInt32(collectionPageSize), gen.OptString{}
	setString(&st, status)
	switch kind {
	case ui.CollCollectors:
		return s.API.ListCollectorAssignments(ctx, gen.ListCollectorAssignmentsParams{LegalEntityID: company, Status: st, PageSize: size, PageToken: token})
	case ui.CollContacts:
		return s.API.ListCustomerContacts(ctx, gen.ListCustomerContactsParams{LegalEntityID: company, PageSize: size, PageToken: token})
	case ui.CollPromises:
		return s.API.ListPromisesToPay(ctx, gen.ListPromisesToPayParams{LegalEntityID: company, PageSize: size, PageToken: token})
	default:
		return s.API.ListDunningBlocks(ctx, gen.ListDunningBlocksParams{LegalEntityID: company, Status: st, PageSize: size, PageToken: token})
	}
}

// collRows are the page's records as the list shows them and the next
// page's token; isPage is false when the answer is no page.
func collRows(kind string, res any) (rows []ui.CollRow, next gen.OptString, isPage bool) {
	switch page := res.(type) {
	case *gen.CollectorAssignmentPage:
		for _, a := range page.Items {
			rows = append(rows, collectorRow(a))
		}
		return rows, page.NextPageToken, true
	case *gen.CustomerContactPage:
		for _, c := range page.Items {
			rows = append(rows, contactRow(c))
		}
		return rows, page.NextPageToken, true
	case *gen.PromiseToPayPage:
		for _, pr := range page.Items {
			rows = append(rows, promiseRow(pr))
		}
		return rows, page.NextPageToken, true
	case *gen.DunningBlockPage:
		for _, b := range page.Items {
			rows = append(rows, blockRow(b))
		}
		return rows, page.NextPageToken, true
	}
	return nil, gen.OptString{}, false
}

// collectorRow is an assignment as a list shows it.
func collectorRow(a gen.CollectorAssignment) ui.CollRow {
	return ui.CollRow{Path: ui.CollRecordPath(ui.CollCollectors, a.ID.String()), Company: a.CompanyCode,
		Customer: ui.PartyName{Number: a.CustomerNumber, Name: a.CustomerName}, Collector: a.CollectorName, CollectorActive: a.CollectorActive,
		At: a.CreatedAt, Status: labelOf(collKinds[ui.CollCollectors].statuses, a.Status)}
}

// contactRow is a contact as a list shows it.
func contactRow(c gen.CustomerContact) ui.CollRow {
	return ui.CollRow{Path: ui.CollRecordPath(ui.CollContacts, c.ID.String()), Company: c.CompanyCode,
		Customer: ui.PartyName{Number: c.CustomerNumber, Name: c.CustomerName}, At: c.ContactedAt, Contact: c.ContactName.Or(""),
		Outcome: c.OutcomeName, Resubmission: optionalDay(c.ResubmissionDate), By: c.ContactedByName}
}

// promiseRow is a promise as a list shows it.
func promiseRow(pr gen.PromiseToPay) ui.CollRow {
	amount, paid, day := moneyOf(pr.PromisedAmount), moneyOf(pr.PaidAmount), pr.PromisedDate
	return ui.CollRow{Path: ui.CollRecordPath(ui.CollPromises, pr.ID.String()), Company: pr.CompanyCode,
		Customer: ui.PartyName{Number: pr.CustomerNumber, Name: pr.CustomerName}, Amount: &amount, Paid: &paid, Date: &day, At: pr.CreatedAt,
		By: pr.CreatedByName, Status: labelOf(collKinds[ui.CollPromises].statuses, pr.Status)}
}

// blockRow is a block as a list shows it.
func blockRow(b gen.DunningBlock) ui.CollRow {
	day := b.ValidTo
	return ui.CollRow{Path: ui.CollRecordPath(ui.CollBlocks, b.ID.String()), Company: b.CompanyCode,
		Customer: ui.PartyName{Number: b.CustomerNumber, Name: b.CustomerName}, Document: b.DocumentNumber.Or(""), Reason: b.Reason, Date: &day,
		At: b.CreatedAt, Status: labelOf(collKinds[ui.CollBlocks].statuses, b.Status)}
}

// collShow is a record's page.
func (s *Server) collShow(kind string) func(http.ResponseWriter, *http.Request, *person) {
	return func(w http.ResponseWriter, r *http.Request, p *person) {
		id, err := uuid.Parse(r.PathValue("id"))
		if err != nil {
			s.notFound(w, r)
			return
		}
		m, ok := s.whoami(w, r, p)
		if !ok {
			return
		}
		s.showColl(w, r, p, m, kind, id, http.StatusOK, nil)
	}
}

// showColl reads the record and renders its page with status, its
// decision fresh (its current ETag, a new key) for a person who may take
// it while it is active, and the API's refusal of what they asked.
func (s *Server) showColl(w http.ResponseWriter, r *http.Request, p *person, m me, kind string, id uuid.UUID, status int, refused *ui.Refusal) {
	k := collKinds[kind]
	view, tag, active, res, err := s.collRecord(r, kind, id)
	if view == nil {
		s.noCollectionDocument(w, r, p, m, k.get, res, err, collTitles(kind).record, ui.CollListPath(kind, nil))
		return
	}
	if m.may(permReadSuppliers) {
		view.CustomerPath = ui.CustomerPath(view.CustomerPath)
	} else {
		view.CustomerPath = ""
	}
	rp := ui.CollRecordPage{Kind: kind, Record: *view, Done: collDone[r.URL.Query().Get("done")], Refusal: refused}
	if active && k.end != "" && m.may(k.write) {
		verb := ui.CollRemove
		if kind == ui.CollBlocks {
			verb = ui.CollRelease
		}
		rp.Act = &ui.CollAction{Action: ui.CollRecordPath(kind, id.String()) + "/" + verb, CSRF: p.CSRF, ETag: tag, Key: uuid.NewString()}
	}
	s.render(w, r, status, ui.CollRecord(s.page(collTitles(kind).record, ui.CollListPath(kind, nil), p, m), rp))
}

// collRecord reads the record: its view (its customer's id in
// CustomerPath, made a path by showColl), its ETag and whether it is
// active; view is nil when the API gave none, res and err its answer.
func (s *Server) collRecord(r *http.Request, kind string, id uuid.UUID) (view *ui.CollRecordView, tag string, active bool, res any, err error) {
	ctx := r.Context()
	switch kind {
	case ui.CollCollectors:
		res, err = s.API.GetCollectorAssignment(ctx, gen.GetCollectorAssignmentParams{ID: id})
		if got, ok := res.(*gen.GetCollectorAssignmentOKHeaders); ok {
			a := got.Response
			v := ui.CollRecordView{CollRow: collectorRow(a), CompanyName: a.CompanyName, CustomerPath: a.CustomerID.String(),
				EndedBy: a.RemovedByName.Or(""), EndedAt: instantOf(a.RemovedAt)}
			return &v, got.ETag.Or(etag.Format(a.Version)), a.Status == "active", res, err
		}
	case ui.CollContacts:
		res, err = s.API.GetCustomerContact(ctx, gen.GetCustomerContactParams{ID: id})
		if got, ok := res.(*gen.GetCustomerContactOKHeaders); ok {
			c := got.Response
			v := ui.CollRecordView{CollRow: contactRow(c), CompanyName: c.CompanyName, CustomerPath: c.CustomerID.String(), Note: c.Note.Or("")}
			return &v, "", false, res, err
		}
	case ui.CollPromises:
		return s.collPromise(r, id)
	default:
		res, err = s.API.GetDunningBlock(ctx, gen.GetDunningBlockParams{ID: id})
		if got, ok := res.(*gen.GetDunningBlockOKHeaders); ok {
			b := got.Response
			v := ui.CollRecordView{CollRow: blockRow(b), CompanyName: b.CompanyName, CustomerPath: b.CustomerID.String(),
				EndedBy: b.ReleasedByName.Or(""), EndedAt: instantOf(b.ReleasedAt)}
			return &v, got.ETag.Or(etag.Format(b.Version)), b.Status == "active", res, err
		}
	}
	return nil, "", false, res, err
}

// collPromise reads a promise with its items.
func (s *Server) collPromise(r *http.Request, id uuid.UUID) (*ui.CollRecordView, string, bool, any, error) {
	res, err := s.API.GetPromiseToPay(r.Context(), gen.GetPromiseToPayParams{ID: id})
	got, ok := res.(*gen.GetPromiseToPayOKHeaders)
	if !ok {
		return nil, "", false, res, err
	}
	pr := got.Response
	day := pr.StatusDate
	v := ui.CollRecordView{CollRow: promiseRow(pr), CompanyName: pr.CompanyName, CustomerPath: pr.CustomerID.String(), StatusDate: &day}
	for _, it := range pr.Items {
		v.Items = append(v.Items, ui.CollPromiseItem{Document: it.DocumentNumber, Reference: it.Reference.Or(""), Due: it.NetDueDate,
			Amount: moneyOf(it.Amount), Local: moneyOf(it.LocalAmount), Open: it.Open})
	}
	return &v, "", false, res, err
}

// collEnd removes the assignment or releases the block at the version
// its page was read at: done, its page says so; refused, the page says
// why.
func (s *Server) collEnd(kind string) func(http.ResponseWriter, *http.Request, *person) {
	return func(w http.ResponseWriter, r *http.Request, p *person) {
		id, err := uuid.Parse(r.PathValue("id"))
		if err != nil {
			s.notFound(w, r)
			return
		}
		back := ui.CollRecordPath(kind, id.String())
		ifMatch, key, ok := s.formFields(w, r, back, i18n.CollRecBack)
		if !ok {
			return
		}
		m, ok := s.whoami(w, r, p)
		if !ok {
			return
		}
		k := collKinds[kind]
		var res any
		var done bool
		if kind == ui.CollCollectors {
			res, err = s.API.RemoveCollectorAssignment(r.Context(), gen.RemoveCollectorAssignmentParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
			_, done = res.(*gen.RemoveCollectorAssignmentOKHeaders)
		} else {
			res, err = s.API.ReleaseDunningBlock(r.Context(), gen.ReleaseDunningBlockParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
			_, done = res.(*gen.ReleaseDunningBlockOKHeaders)
		}
		if done {
			http.Redirect(w, r, back+"?done="+k.ended, http.StatusSeeOther)
			return
		}
		if prob, show := s.refusal(w, r, p, k.end, res, err); show {
			s.showColl(w, r, p, m, kind, id, int(prob.Status), explainIn(i18n.CollRecProblems, i18n.CollRecActRefused, prob, m))
		}
	}
}
