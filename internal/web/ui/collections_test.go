package ui

import (
	"net/url"
	"strings"
	"testing"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// collectionComponents are the lane collections's screens and their parts,
// with the variants their branches need: components() takes them in, so
// TestComponentsRender runs every write's error path.
func collectionComponents() map[string]templ.Component {
	r := refusal()
	return map[string]templ.Component{
		"Collections":                 Collections(signedIn(), worklistView(true)),
		"collections plain":           collectionsPage(worklistView(false)),
		"collections choose":          collectionsPage(CollectionWorklist{Choose: true, Companies: []Option{{Value: "c1", Text: "Acme"}}}),
		"collections invalid":         collectionsPage(CollectionWorklist{Invalid: true, KeyDate: "x", KeyDateError: i18n.FilterDateInvalid}),
		"collections refused":         collectionsPage(CollectionWorklist{Refusal: &r}),
		"DunningRuns":                 DunningRuns(signedIn(), dunningListView(true)),
		"dunning runs plain":          dunningListPage(dunningListView(false)),
		"dunning runs invalid":        dunningListPage(DunningList{Invalid: true}),
		"dunning runs refused":        dunningListPage(DunningList{Refusal: &r}),
		"DunningRun":                  DunningRun(signedIn(), dunningRunView(true)),
		"dunning run plain":           dunningRunDocument(dunningRunView(false)),
		"dunning run notices refused": dunningRunDocument(DunningRunPage{Header: dunningHeaderView(), NoticesError: &r}),
		"dunning run cancel open": dunningRunDocument(DunningRunPage{Header: dunningHeaderView(), Actions: []DunningAction{{Verb: DunningCancel,
			Action: "/dunning/r1/cancel", CSRF: "c", ETag: `"3"`, Key: "k", Text: " ", TextError: i18n.ActionReasonNeeded}}}),
		"Disputes":              Disputes(signedIn(), disputeListView(true)),
		"disputes plain":        disputesPage(disputeListView(false)),
		"disputes invalid":      disputesPage(DisputeList{Invalid: true}),
		"disputes refused":      disputesPage(DisputeList{Refusal: &r}),
		"Dispute":               Dispute(signedIn(), disputePageView(true)),
		"dispute plain":         disputeDocument(disputePageView(false)),
		"dispute not yours":     disputeDocument(DisputePage{Case: disputeCaseView(false), Why: i18n.CollectionCaseNotYours}),
		"dispute closing typed": disputeDocument(DisputePage{Case: disputeCaseView(false), Close: closeFormView(true)}),
	}
}

// worklistView is the worklist: every column filled with a next page, or
// a customer with nothing but what it owes.
func worklistView(full bool) CollectionWorklist {
	companies := []Option{{Value: "c1", Text: "Acme GmbH", Selected: true}}
	totals := &CollectionTotals{Company: "2000", CompanyName: "Acme GmbH", KeyDate: day, Customers: 2, Open: Money{"300.00", "EUR"},
		Overdue: Money{"250.00", "EUR"}, Disputed: Money{"50.00", "EUR"}, DisputeCases: 1, Promised: Money{"0.00", "EUR"}, Resubmissions: 1,
		ResubmissionsOwed: Money{"10.00", "EUR"}}
	rows := []CollectionCustomer{{ID: "p1", Number: "BP1", Name: "Northwind", Overdue: Money{"200.00", "EUR"}, Open: Money{"250.00", "EUR"},
		OldestDue: day}}
	if !full {
		return CollectionWorklist{Companies: companies, Totals: totals, Rows: rows}
	}
	rows = append(rows, CollectionCustomer{ID: "p2", Number: "BP2", Name: "Southwind", Overdue: Money{"50.00", "EUR"}, Open: Money{"50.00", "EUR"},
		OldestDue: day, Level: 2, LastDunned: &day, Disputed: &Money{"50.00", "EUR"}, DisputeCases: 1, Promised: &Money{"20.00", "EUR"}, BrokenPromises: 1,
		LastContact: &day, Outcome: "Promised to pay", Collector: "Avery Lee"},
		CollectionCustomer{ID: "p3", Number: "BP3", Name: "Eastwind", OldestDue: day, Collector: "Sam", CollectorActive: true})
	return CollectionWorklist{Companies: companies, KeyDate: "2026-06-30", Collector: CollectorMine, Totals: totals, Rows: rows,
		More: "/collections?page=t", Statements: true}
}

// dunningListView is the runs' list: everything, or a page of one run.
func dunningListView(full bool) DunningList {
	rows := []DunningRunRow{{Path: "/dunning/r1", Company: "2000", CompanyName: "Acme GmbH", KeyDate: day, Status: Label{Key: i18n.CollectionRunProposed},
		Notices: 2, Overdue: Money{"250.00", "EUR"}, Total: Money{"260.00", "EUR"}, Started: day}}
	if !full {
		return DunningList{Rows: rows}
	}
	r := refusal()
	companies := []Option{{Value: "c1", Text: "Acme GmbH", Selected: true}}
	rows = append(rows, DunningRunRow{Status: Label{Key: i18n.CollectionRunConfirmed}}, DunningRunRow{Status: Label{Raw: "archived"}})
	return DunningList{Tabs: []StatusTab{{Label: i18n.InvoicesStatusAll, Path: "/dunning", Current: true}}, Companies: companies, Rows: rows,
		More: "/dunning?page=t", StartRefusal: &r, Start: &DunningStartForm{CSRF: "c", Key: "k", Companies: companies, KeyDate: "x",
			CompanyError: i18n.CollectionCompanyNeeded, KeyDateError: i18n.ActionDateInvalid}}
}

// dunningHeaderView is a run's header with every fact.
func dunningHeaderView() DunningRunHeader {
	m := Money{"10.00", "EUR"}
	return DunningRunHeader{ID: "r1", Company: "2000", CompanyName: "Acme GmbH", KeyDate: day, Status: Label{Key: i18n.CollectionRunConfirmed},
		Currency: "EUR", Notices: 1, Items: 2, Overdue: m, Charges: m, Interest: m, Total: m, GraceDays: 3, Minimum: m, InterestRate: "8.5",
		BelowMinimum: 1, BelowAmount: m, Disputed: 1, DisputedAmount: m, Blocked: 0, BlockedAmount: m, Promised: 0, PromisedAmount: m,
		ChargeDocuments: 1, Started: day}
}

// dunningRunView is a run's page: confirmed and cancelled with a refusal,
// a notice, its cancellation offered, a notice with its debit memo and
// items and a disputed item; or proposed with a notice of no item, its
// confirmation offered.
func dunningRunView(full bool) DunningRunPage {
	h := dunningHeaderView()
	if !full {
		h.Status, h.InterestRate = Label{Key: i18n.CollectionRunProposed}, ""
		return DunningRunPage{Header: h, Actions: []DunningAction{{Verb: DunningConfirm, Action: "/dunning/r1/confirm", CSRF: "c", ETag: `"1"`, Key: "k"}},
			Notices: []DunningNoticeRow{{Customer: "BP1", CustomerName: "Northwind", Level: 1}}}
	}
	r := refusal()
	h.Cancellation = "Wrong key date"
	m := Money{"10.00", "EUR"}
	item := DunningItemRow{Customer: "BP1", Document: "1800000001", Reference: "INV-1", Due: day, DaysOverdue: 30, Amount: m, Local: m, Previous: 1,
		Level: 2, Interest: &m}
	return DunningRunPage{Header: h, Done: i18n.CollectionDoneConfirmed, Refusal: &r, Why: i18n.CollectionRunNotYours,
		Actions: []DunningAction{{Verb: DunningCancel, Action: "/dunning/r1/cancel", CSRF: "c", ETag: `"3"`, Key: "k"}},
		Notices: []DunningNoticeRow{{Customer: "BP1", CustomerName: "Northwind", Level: 2, Items: 1, Overdue: m, Charge: m, Interest: m, Total: m,
			Memo:  &DunningMemo{Path: "/customer-invoices/m1", Number: "DM-1", Status: Label{Key: i18n.CollectionMemoReversed}},
			Lines: []DunningItemRow{item, {Customer: "BP1", Document: "1800000002", Due: day, Amount: m, Local: m}}}},
		More: "/dunning/r1?page=t", DisputedItems: []DunningItemRow{{Customer: "BP2", Document: "1800000003", Due: day, Amount: m, Local: m,
			Case: "/disputes/d1"}}}
}

// disputeListView is the cases' list: everything, or a page of one case.
func disputeListView(full bool) DisputeList {
	rows := []DisputeRow{{Path: "/disputes/d1", Customer: "BP1", CustomerName: "Northwind", Document: "1800000001", Disputed: Money{"50.00", "EUR"},
		Reason: "Priced above the quotation", Status: Label{Key: i18n.CollectionCaseOpen}, Opened: day}}
	if !full {
		return DisputeList{Rows: rows}
	}
	rows = append(rows, DisputeRow{Reference: "INV-2", Assignee: "Avery Lee", Status: Label{Key: i18n.CollectionCaseAccepted}},
		DisputeRow{Status: Label{Key: i18n.CollectionCaseRejected}}, DisputeRow{Status: Label{Raw: "escalated"}})
	return DisputeList{Tabs: []StatusTab{{Label: i18n.InvoicesStatusAll, Path: "/disputes", Current: true}},
		Companies: []Option{{Value: "c1", Text: "Acme GmbH"}}, Rows: rows, More: "/disputes?page=t"}
}

// disputeCaseView is a case: resolved by credit memo with every fact, or
// open with what every case has.
func disputeCaseView(closed bool) DisputeCaseView {
	m := Money{"50.00", "EUR"}
	c := DisputeCaseView{ID: "d1", Company: "2000", CompanyName: "Acme GmbH", Customer: "BP1", CustomerName: "Northwind", CustomerPath: "/customers/p1",
		Document: "1800000001", Disputed: m, LocalDisputed: m, Reason: "Priced above the quotation", Status: Label{Key: i18n.CollectionCaseOpen}, Opened: day,
		Items: []DisputeItem{{No: 1, Document: "1800000001", Disputed: m, LocalDisputed: m}}}
	if !closed {
		return c
	}
	c.Reference, c.Assignee, c.Note, c.Status = "INV-1", "Avery Lee", "Called the buyer", Label{Key: i18n.CollectionCaseAccepted}
	c.CloseReason, c.ClosedBy, c.ClosedAt, c.Resolution = "The price was wrong", "Avery Lee", &day, Label{Key: i18n.CollectionCreditMemoResolution, Raw: "credit_memo"}
	c.Accepted, c.LocalAccepted, c.PostingDate, c.WriteOff = &m, &m, &day, "1900000001"
	c.Items = append(c.Items, DisputeItem{No: 2, Document: "1800000002", Reference: "INV-2", Disputed: m, LocalDisputed: m, Accepted: &m,
		Memo: "/customer-invoices/c1", MemoNumber: "CM-1"})
	return c
}

// closeFormView is the closing's form, fresh or come back with errors.
func closeFormView(typed bool) *DisputeCloseForm {
	f := &DisputeCloseForm{Action: "/disputes/d1/close", CSRF: "c", ETag: `"2"`, Key: "k"}
	if typed {
		f.Outcome, f.Reason = "rejected", " "
		f.OutcomeError, f.ReasonError = i18n.CollectionOutcomeNeeded, i18n.ActionReasonNeeded
	}
	return f
}

// disputePageView is a case's page: resolved, done and refused with the
// person's reason why no decision is theirs; or open with both decisions,
// the resolution come back with what was typed.
func disputePageView(full bool) DisputePage {
	if full {
		r := refusal()
		return DisputePage{Case: disputeCaseView(true), Done: i18n.CollectionDoneResolved, Refusal: &r}
	}
	return DisputePage{Case: disputeCaseView(false), Close: closeFormView(false), Resolve: &DisputeResolveForm{Action: "/disputes/d1/resolve", CSRF: "c",
		ETag: `"2"`, Key: "k", Currency: "EUR", Resolution: "write_off", Reason: "x", PostingDate: "x", DateError: i18n.FilterDateInvalid,
		ResolutionError: i18n.CollectionResolutionNeeded, ReasonError: i18n.CollectionReasonTooLong,
		Items: []DisputeAccepted{{No: 1, Document: "1800000001", Currency: "EUR", Value: "abc", Error: i18n.CollectionAmountInvalid}}}}
}

// TestCollectionPaths: the lane's addresses keep their filters, "" left
// out.
func TestCollectionPaths(t *testing.T) {
	for got, want := range map[string]string{
		CollectionsFor(url.Values{FieldCollector: {CollectorMine}, FieldPage: {""}}): "/collections?collector=me",
		DunningFor(url.Values{FieldStatus: {"proposed"}}):                            "/dunning?status=proposed",
		DisputesFor(url.Values{}):                                                    "/disputes",
		DunningRunPath("r1") + "/" + DunningConfirm:                                  "/dunning/r1/confirm",
		DisputePath("d1") + "/" + DisputeResolve:                                     "/disputes/d1/resolve",
	} {
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

// TestCollectionForms: a destructive decision is a danger form in the
// page whose text says what follows, which keeps what was typed when it
// comes back; the resolution sends the case's currency beside the amounts.
func TestCollectionForms(t *testing.T) {
	closed := markup(t, disputeDocument(DisputePage{Case: disputeCaseView(false), Close: closeFormView(false)}))
	if strings.Contains(closed, `<dialog`) || !strings.Contains(closed, "erp-btn--danger") || !strings.Contains(closed, "dunned again") {
		t.Errorf("the closing: got no danger form in the page saying what follows")
	}
	typed := markup(t, disputeDocument(DisputePage{Case: disputeCaseView(false), Close: closeFormView(true)}))
	if !strings.Contains(typed, `value="rejected" selected`) && !strings.Contains(typed, `selected value="rejected"`) {
		t.Errorf("the closing come back refused: got the outcome typed lost")
	}
	resolve := markup(t, disputeDocument(disputePageView(false)))
	if !strings.Contains(resolve, `name="currency"`) || !strings.Contains(resolve, `name="accepted_1"`) {
		t.Errorf("the resolution: got no currency or no item's amount")
	}
}
