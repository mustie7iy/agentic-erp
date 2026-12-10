package ui

import (
	"strings"
	"testing"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// taxComponents are the lane tax's screens and their parts, with the
// variants their branches need: components() takes them in, so
// TestComponentsRender runs every write's error path.
func taxComponents() map[string]templ.Component {
	r := refusal()
	return map[string]templ.Component{
		"TaxRegistrations":          TaxRegistrations(signedIn(), taxList(true)),
		"tax registrations plain":   taxRegistrationsPage(taxList(false)),
		"tax registrations invalid": taxRegistrationsPage(TaxRegistrationList{Invalid: true}),
		"tax registrations refused": taxRegistrationsPage(TaxRegistrationList{Refusal: &r}),
		"TaxRegistration":           TaxRegistration(signedIn(), taxRegistrationPage(true)),
		"tax registration plain":    taxRegistrationDocument(taxRegistrationPage(false)),
		"tax returns refused":       taxReturnsCard(TaxReturnList{Refusal: &r}),
		"tax return tones": taxReturnsCard(TaxReturnList{Rows: []TaxReturnRow{{Status: Label{Key: i18n.TaxReturnFiled}}, {Status: Label{Key: i18n.TaxReturnApproved}},
			{Status: Label{Key: i18n.TaxReturnRejected}}, {Status: Label{Raw: "lost"}}}}),
		"TaxDraft":           TaxDraft(signedIn(), taxDraftPage(true)),
		"tax draft plain":    taxDraftDocument(taxDraftPage(false)),
		"tax draft invalid":  taxDraftDocument(TaxDraftPage{Registration: "/tax/registrations/1", Invalid: true, PrepareRefusal: &r}),
		"tax draft refused":  taxDraftDocument(TaxDraftPage{Registration: "/tax/registrations/1", Refusal: &r}),
		"tax items refused":  taxItemsCard(TaxItems{Box: "101", Refusal: &r}),
		"TaxReturn":          TaxReturn(signedIn(), taxReturnPage(true)),
		"tax return plain":   taxReturnDocument(taxReturnPage(false)),
		"tax return actions": taxReturnDocument(taxReturnActions()),
	}
}

// taxList is the registrations' list: a tax group's registration that
// has ended and a running one of a company that could not be named, with
// the filters, or one registration alone.
func taxList(full bool) TaxRegistrationList {
	one := TaxRegistrationRow{Path: "/tax/registrations/1", Code: "GSTHST", CompanyCode: "3000", Authority: "CRA", NumberLast4: "0001", ReturnType: "GST34",
		Frequency: Label{Key: i18n.TaxFrequencyQuarterly}, First: day, Status: Label{Key: i18n.TaxStatusActive}}
	if !full {
		return TaxRegistrationList{Rows: []TaxRegistrationRow{one}}
	}
	group := TaxRegistrationRow{Path: "/tax/registrations/2", Code: "FTA_VAT", CompanyCode: "5000", Company: "Acme FZE", Members: []string{"5100", "5200"},
		Authority: "FTA", NumberLast4: "9003", ReturnType: "VAT201", Frequency: Label{Raw: "weekly"}, First: day, Last: &day, Status: Label{Key: i18n.TaxStatusInactive}}
	return TaxRegistrationList{Filters: TaxFilters{Companies: []Option{{Value: "c1", Text: "Acme FZE", Selected: true}}, Authority: "FTA"},
		Rows: []TaxRegistrationRow{group, one}, More: "/tax?page=t"}
}

// taxRegistrationPage is a registration: its periods linked to their
// drafts and its returns, or its periods alone for a person who may not
// read returns.
func taxRegistrationPage(full bool) TaxRegistrationPage {
	if !full {
		return TaxRegistrationPage{Code: "GSTHST", UpTo: day, Periods: []TaxPeriodRow{{Start: day, End: day}}}
	}
	return TaxRegistrationPage{Code: "GSTHST", UpTo: day, TimeZone: "America/Toronto",
		Periods: []TaxPeriodRow{{Start: day, End: day, Draft: "/tax/registrations/1/draft?period_start=2026-07-01"}}, PeriodsMore: "/tax/registrations/1?periods_page=t",
		Returns: &TaxReturnList{Rows: []TaxReturnRow{{Path: "/tax/returns/9", Start: day, End: day, Kind: Label{Key: i18n.TaxKindOriginal},
			Status: Label{Key: i18n.TaxReturnPrepared}, ReturnType: "GST34", PreparedBy: Name{Text: "Avery"}, PreparedAt: day}}, More: "/tax/registrations/1?returns_page=t"}}
}

// taxSummary is a return's snapshot: a selection box with its items and
// a box computed from others; a prepared return's boxes (snapshot) have
// the period's figure after the return, a draft's selection box its
// drill-down.
func taxSummary(snapshot bool) TaxSummary {
	two := int64(2)
	sum := TaxBox{Code: "103", Label: "GST/HST collected", Kind: Label{Key: i18n.TaxBoxSelection}, Amount: Money{"60.00", "CAD"}, Prior: Money{"10.00", "CAD"}, Items: &two}
	net := TaxBox{Code: "109", Label: "Net tax", Kind: Label{Raw: "formula"}, Amount: Money{"60.00", "CAD"}, Prior: Money{"10.00", "CAD"}}
	if snapshot {
		sum.Corrected, net.Corrected = &Money{"60.00", "CAD"}, &Money{"60.00", "CAD"}
	} else {
		sum.Drill = "/tax/registrations/1/draft?box=103&period_start=2026-07-01"
	}
	return TaxSummary{Registration: "/tax/registrations/1", Code: "GSTHST", ReturnType: "GST34", ReturnName: "GST/HST return", Start: day, End: day,
		PackCountry: "CA", PackVersion: "2026.6", Currency: "CAD", Items: 2,
		Prior: TaxPrior{Items: 1, Tax: Money{"-10.00", "CAD"}, Threshold: &Money{"1000.00", "CAD"}, Above: snapshot}, Boxes: []TaxBox{sum, net}}
}

// taxDraftPage is a draft: with a box's items, the prepare form holding
// an amendment and its refusal, or the draft alone.
func taxDraftPage(full bool) TaxDraftPage {
	d := taxSummary(false)
	if !full {
		d.Prior.Threshold, d.Boxes = nil, nil
		return TaxDraftPage{Registration: d.Registration, Draft: &d, Items: &TaxItems{Box: "103"}}
	}
	r := refusal()
	item := TaxItemRow{Entry: "/journal/entries/1", Document: "100028", ItemNo: 1, TaxDate: day, Posting: day, CompanyCode: "3000", TaxCode: "GS5",
		Component: "gst", Direction: Label{Key: i18n.TaxDirectionOutput}, Base: Money{"-1000.00", "CAD"}, Tax: Money{"-50.00", "CAD"},
		Recoverable: Money{"0.00", "CAD"}, BoxAmount: Money{"50.00", "CAD"}}
	earlier := item
	earlier.Entry, earlier.Prior, earlier.Direction = "", true, Label{Raw: "sideways"}
	return TaxDraftPage{Registration: d.Registration, Draft: &d, PrepareRefusal: &r,
		Items:   &TaxItems{Box: "103", Rows: []TaxItemRow{item, earlier}, More: "/tax/registrations/1/draft?box=103&items_page=t&period_start=2026-07-01"},
		Prepare: &TaxPrepareForm{Action: "/tax/registrations/1/prepare", CSRF: "c", Key: "k", Period: "2026-07-01", Kind: "amendment"}}
}

// taxReturnPage is a prepared return: an amendment approved and filed,
// then withdrawn, with a notice and a refusal, or a prepared original no
// one has decided.
func taxReturnPage(full bool) TaxReturnPage {
	rp := TaxReturnPage{Summary: taxSummary(true), Kind: Label{Key: i18n.TaxKindOriginal}, Status: Label{Key: i18n.TaxReturnPrepared},
		PreparedBy: Name{Text: "Avery"}, PreparedAt: day, Hash: "9f2c1e0b"}
	if !full {
		return rp
	}
	r := refusal()
	rp.Kind, rp.Status, rp.Amends = Label{Key: i18n.TaxKindAmendment}, Label{Key: i18n.TaxReturnFiled}, "/tax/returns/8"
	rp.ApprovedBy, rp.ApprovedAt, rp.Request = &Name{Text: "Blake"}, &day, "/approvals/7"
	rp.Filing = &TaxFiling{Number: "CRA-2026-1015-00042", FiledOn: day, RecordedBy: Name{Text: "Avery"}, RecordedAt: day}
	rp.Decision = &TaxDecision{By: Name{Text: "Blake"}, At: day, Comment: "Prepared for the wrong period"}
	rp.Done, rp.Refusal = i18n.TaxDoneFiled, &r
	return rp
}

// taxReturnActions is an approved return with both decisions, each
// holding what was typed and what is wrong with it.
func taxReturnActions() TaxReturnPage {
	rp := taxReturnPage(false)
	rp.Actions = []TaxReturnForm{
		{Verb: TaxFile, Action: "/tax/returns/9/file", CSRF: "c", ETag: `"3"`, Key: "k1", Number: "CRA-1", FiledOn: "soon",
			NumberError: i18n.TaxFileNumberTooLong, DateError: i18n.ActionDateInvalid},
		{Verb: TaxWithdraw, Action: "/tax/returns/9/withdraw", CSRF: "c", ETag: `"3"`, Key: "k2", TextError: i18n.ActionReasonNeeded},
	}
	return rp
}

// TestTaxForms: each of the tax forms posts the CSRF token first, the
// return's ETag as If-Match where the operation takes one, and its own
// idempotency key; the prepare form sends the draft's period and offers
// the two kinds, the one sent chosen; and only the filing and the
// preparation are primary actions.
func TestTaxForms(t *testing.T) {
	for name, tc := range map[string]struct {
		c     templ.Component
		wants []string
	}{
		"prepare": {taxPrepareForm(TaxPrepareForm{Action: "/tax/registrations/1/prepare", CSRF: "c", Key: "k", Period: "2026-07-01", Kind: "amendment"}),
			[]string{`action="/tax/registrations/1/prepare"`, `name="csrf_token" type="hidden" value="c"`, `name="idempotency_key" type="hidden" value="k"`,
				`name="period_start" type="hidden" value="2026-07-01"`, `<option selected value="amendment">`, `value="original"`, `erp-btn--primary`}},
		"file": {taxReturnForm(taxReturnActions().Actions[0]),
			[]string{`action="/tax/returns/9/file"`, `name="csrf_token" type="hidden" value="c"`, `name="if_match" type="hidden" value="&#34;3&#34;"`, `name="idempotency_key" type="hidden" value="k1"`,
				`name="confirmation_number"`, `name="filed_on"`, `erp-btn--primary`}},
		"withdraw": {taxReturnForm(taxReturnActions().Actions[1]),
			[]string{`action="/tax/returns/9/withdraw"`, `name="if_match" type="hidden" value="&#34;3&#34;"`, `name="idempotency_key" type="hidden" value="k2"`, `name="comment"`}},
	} {
		t.Run(name, func(t *testing.T) {
			var out strings.Builder
			if err := tc.c.Render(locale(t), &out); err != nil {
				t.Fatal(err)
			}
			for _, want := range tc.wants {
				if !strings.Contains(out.String(), want) {
					t.Errorf("want %q in the markup, got none", want)
				}
			}
			if name == "withdraw" && strings.Contains(out.String(), "erp-btn--primary") {
				t.Error("the withdrawal: got a primary button, want the filing alone primary")
			}
		})
	}
}

// TestTaxBoxesAsGiven: a return's boxes are drawn with the country
// pack's codes and labels and the API's amounts as they are, the label
// as data that is never translated; no total row is drawn under them; a
// prepared return has the period's figure after it, a draft the link to
// a selection box's items and none for a box computed from others.
func TestTaxBoxesAsGiven(t *testing.T) {
	for name, tc := range map[string]struct {
		snapshot      bool
		wants, absent []string
	}{
		"draft": {false, []string{`translate="no" hx-disable>GST/HST collected`, "60.00", "10.00", `href="/tax/registrations/1/draft?box=103&amp;period_start=2026-07-01"`, "formula"},
			[]string{"erp-total", "Period&#39;s figure after this return"}},
		"prepared": {true, []string{`translate="no" hx-disable>Net tax`, "Period&#39;s figure after this return"}, []string{"erp-total", "/draft?box="}},
	} {
		t.Run(name, func(t *testing.T) {
			var out strings.Builder
			if err := taxBoxes(taxSummary(tc.snapshot).Boxes, tc.snapshot).Render(locale(t), &out); err != nil {
				t.Fatal(err)
			}
			for _, want := range tc.wants {
				if !strings.Contains(out.String(), want) {
					t.Errorf("want %q in the markup, got none", want)
				}
			}
			for _, not := range tc.absent {
				if strings.Contains(out.String(), not) {
					t.Errorf("got %q in the markup, want none", not)
				}
			}
		})
	}
}
