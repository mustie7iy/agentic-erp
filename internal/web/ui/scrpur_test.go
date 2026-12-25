package ui

import (
	"strings"
	"testing"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// scrpurComponents are the screens lane scrpur added, with the variants
// their branches need: components() takes them in, so
// TestComponentsRender runs every branch.
func scrpurComponents() map[string]templ.Component {
	out := map[string]templ.Component{}
	for name, cp := range scrpurContracts() {
		out["Contract "+name] = Contract(signedIn(), cp)
	}
	edit := contractFormOf(true)
	edit.Edit = &ContractDraft{Action: ContractEditPath("c1"), Back: ContractPath("c1"), Number: "5100000002", ETag: `"3"`,
		Kind: Label{Key: i18n.ContractKindContract}, Company: "Acme GmbH", Supplier: "BP1 Acme Supplies", Currency: "EUR"}
	out["NewContract edit"] = NewContract(signedIn(), edit)
	out["NewContract edit barred"] = NewContract(signedIn(), ContractForm{Barred: true, Edit: &ContractDraft{Back: ContractPath("c1")}})
	awarded := rfqPage(false)
	awarded.Status, awarded.Publish, awarded.Cancel = Label{Key: i18n.RfqStatusAwarded}, nil, nil
	awarded.Withdraw = &RfqAction{Action: RfqActionPath("1", RfqWithdraw), CSRF: "c", ETag: `"3"`, Key: "k", ReasonError: i18n.RfqReasonNeeded}
	awarded.Withdrawn = []RfqWithdrawn{{Supplier: "BP1 Tyrell", To: Label{Key: i18n.RfqAwardToContract}, Document: "5100000009",
		AwardReason: "Cheapest", Reason: "Cannot deliver after all", At: day}, {Supplier: "BP2 Cabot", To: Label{Raw: "lease"}, Reason: "Entered twice", At: day}}
	out["Rfq award to withdraw"] = Rfq(signedIn(), awarded)
	return out
}

// scrpurContracts are a draft with its change and cancellation, and an
// active scheduling agreement with its renewal and a new line, each
// fresh and with what was wrong with what was typed.
func scrpurContracts() map[string]ContractPage {
	draft := contractPageOf(false)
	draft.Edit = ContractEditPath("2")
	draft.Cancel = &ContractAction{Action: "/purchasing/contracts/2/cancel", CSRF: "c", ETag: `"3"`, Key: "k4"}
	active := contractPageOf(true)
	active.Renew = &ContractRenewal{Action: "/purchasing/contracts/2/renew", CSRF: "c", ETag: `"3"`, Key: "k5", Currency: "EUR"}
	active.NewLine = &ScheduleEntry{Action: "/purchasing/contracts/2/new-line", CSRF: "c", Key: "k6",
		Items: []Option{{Value: "1", Text: "1 CHAIR-01 (EA)", Selected: true}}}
	wrong := contractPageOf(true)
	wrong.Renew = &ContractRenewal{Action: "/purchasing/contracts/2/renew", CSRF: "c", ETag: `"3"`, Key: "k5", Currency: "EUR", To: "soon", Target: "much",
		ToError: i18n.ActionDateInvalid, TargetError: i18n.EntryAmountInvalid}
	wrong.NewLine = &ScheduleEntry{Action: "/purchasing/contracts/2/new-line", CSRF: "c", Key: "k6", Date: "x", Quantity: "y",
		ItemError: i18n.ContractNewLineItemNeeded, DateError: i18n.ActionDateInvalid, QuantityError: i18n.EntryQuantityInvalid}
	return map[string]ContractPage{"draft to change": draft, "to renew": active, "renewal wrong": wrong}
}

// TestScrpurViews: a draft links its change and posts its cancellation
// at its version; an active agreement posts its renewal at its version
// with the contract's currency and a new line with its key alone; what
// was typed wrong is kept and said; the change's form posts to the
// draft's own address at its version, without the fields a change
// leaves as they are.
func TestScrpurViews(t *testing.T) {
	ctx := locale(t)
	c := scrpurComponents()
	for name, tc := range map[string]struct {
		c            templ.Component
		want, wanted []string
	}{
		"draft": {c["Contract draft to change"], []string{`href="/purchasing/contracts/2/edit"`, "Change the draft", `action="/purchasing/contracts/2/cancel"`,
			"Cancel the draft", "This cannot be undone."}, []string{`action="/purchasing/contracts/2/renew"`}},
		"renew": {c["Contract to renew"], []string{`action="/purchasing/contracts/2/renew"`, `name="currency"`, `value="EUR"`, `name="if_match"`,
			`action="/purchasing/contracts/2/new-line"`, `name="contract_item_no"`, "1 CHAIR-01 (EA)", "Enter the line"},
			[]string{`action="/purchasing/contracts/2/cancel"`}},
		"wrong": {c["Contract renewal wrong"], []string{`value="soon"`, `value="much"`, "Enter a date as year-month-day", "Choose one of the agreement&#39;s items.",
			`value="x"`, `value="y"`}, nil},
		"edit": {c["NewContract edit"], []string{`action="/purchasing/contracts/c1/edit"`, `name="if_match"`, "Save the draft",
			"5100000002", "BP1 Acme Supplies", `name="valid_to"`, `name="item_key"`}, []string{`name="supplier"`, `name="kind"`, `name="legal_entity_id"`}},
		"edit barred": {c["NewContract edit barred"], []string{"Change the draft contract"}, []string{"<form"}},
		"withdraw": {c["Rfq award to withdraw"], []string{`action="/purchasing/rfqs/1/withdraw-award"`, "Withdraw the award", "Give the reason.",
			"Awards withdrawn", "5100000009", "Cannot deliver after all", "lease"}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			var b strings.Builder
			if err := tc.c.Render(ctx, &b); err != nil {
				t.Fatal(err)
			}
			main := b.String()[strings.Index(b.String(), "<main"):]
			for _, want := range tc.want {
				if !strings.Contains(main, want) {
					t.Errorf("got no %q, want it", want)
				}
			}
			for _, not := range tc.wanted {
				if strings.Contains(main, not) {
					t.Errorf("got %q, want none", not)
				}
			}
		})
	}
}
