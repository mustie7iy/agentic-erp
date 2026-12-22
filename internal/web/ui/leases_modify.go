package ui

import (
	"net/url"
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// A lease contract's modifications and reassessments (V093, V105;
// ADR-0073 §12, ADR-0085), batch 142's screens: the form that modifies or
// reassesses an active contract and the list of what each one
// remeasured, both reached from the contract's page. The person decides
// the kind, the dates, the new term or payment and the revised rate; the
// API computes the remeasurement, which the list shows before and after
// as the API gave it.

// The segments of a contract's modification form and of its list.
const (
	LeaseModify        = "modify"
	LeaseModifications = "modifications"
	// FieldLeaseKind, FieldLeaseEffective and FieldLeaseChangesFrom are
	// the modification's kind and dates, by the API's names.
	FieldLeaseKind        = "kind"
	FieldLeaseEffective   = "effective_date"
	FieldLeaseChangesFrom = "changes_from"
)

// LeaseModKinds are the kinds of change the form offers, by the API's
// values.
var LeaseModKinds = []string{"modification", "reassessment"}

// leaseModKindLabels are the kinds' words.
var leaseModKindLabels = map[string]i18n.Key{"modification": i18n.LeaseModKindModification, "reassessment": i18n.LeaseModKindReassessment}

// LeaseModificationsFor is a contract's modifications with q.
func LeaseModificationsFor(id string, q url.Values) string {
	return listPath(LeasePart(id, LeaseModifications), q)
}

// LeaseModifyForm modifies or reassesses an active contract at the
// version it was opened at: what was typed, what is wrong with it, and
// the API's refusal.
type LeaseModifyForm struct {
	Number, Back            string
	Action, CSRF, ETag, Key string
	Currency                string
	Values                  map[string]string
	Errors                  map[string]FormSaid
	Refusal                 *Refusal
	Barred                  bool
}

// LeaseModificationRow is one modification as the API answered it: its
// kind, dates, the figures before and after, its gain or loss and its
// entry.
type LeaseModificationRow struct {
	Version          int32
	Kind             Label
	Effective        time.Time
	ChangesFrom      time.Time
	TermBefore       int32
	TermAfter        int32
	PaymentBefore    Money
	PaymentAfter     Money
	RateBefore       string
	RateAfter        string
	LiabilityBefore  Money
	LiabilityAfter   Money
	RightOfUseBefore Money
	RightOfUseAfter  Money
	ProfitOrLoss     Money
	Reason           string
	Entry            *LeaseEntry
}

// LeaseModificationList is a contract's modifications: the contract, the
// way to its form for a person who may modify it while it is active,
// the page of modifications and the next page's path.
type LeaseModificationList struct {
	Number, Back string
	Modify       string
	Rows         []LeaseModificationRow
	More         string
	Done         i18n.Key
	Refusal      *Refusal
}

// LeaseModifyPage is the modification's form on the form template.
func LeaseModifyPage(s Shell, f LeaseModifyForm) templ.Component {
	return Screen(s, leaseModifyPage(f))
}

// leaseModifyPage fills the page: no form for a person who may not
// modify contracts.
func leaseModifyPage(f LeaseModifyForm) templ.Component {
	header := ds.PageHeader{Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.LeaseNav), Href: LeasesPath}, {Label: ds.Raw(f.Number), Href: f.Back},
		{Label: ds.M(i18n.LeaseModTitle)}}, Title: ds.M(i18n.LeaseModTitle), Code: f.Number, Sub: ds.M(i18n.LeaseModLead)}
	if f.Barred {
		return barredPage(header, i18n.LeaseBarredTitle, i18n.LeaseModBarred)
	}
	fields, wrong := saidWrong(f.Values, f.Errors, leaseModFields(f))
	form := ds.Form{ID: "lease-modify", Action: f.Action, CSRF: f.CSRF, Hidden: sentHidden(f.ETag, f.Key),
		Sections: []ds.Section{{Title: ds.M(i18n.LeaseModSection), Help: ds.M(i18n.LeaseModHelp), Fields: fields}},
		Actions:  formActions(i18n.LeaseModSubmit, "lease-modify-save", i18n.LeaseCancel, f.Back)}
	if len(wrong) > 0 {
		form.Errors = &ds.Message{ID: "lease-modify-errors", Title: ds.M(i18n.LeaseFormErrors), Items: wrong}
	}
	var notice templ.Component
	if f.Refusal != nil {
		notice = RefusalMessage(*f.Refusal)
	}
	return ds.FormPage{Header: header, Notice: notice, Form: form}
}

// leaseModFields are the modification's fields: its kind and dates, the
// new term or payment (either or both), the revised rate and the reason.
func leaseModFields(f LeaseModifyForm) []ds.Field {
	return []ds.Field{
		leaseChoice("lease-mod-kind", FieldLeaseKind, i18n.LeaseModKind, LeaseModKinds, leaseModKindLabels, f.Values),
		{Kind: ds.DateField, ID: "lease-mod-effective", Name: FieldLeaseEffective, Label: ds.M(i18n.LeaseModEffective),
			Help: ds.M(i18n.LeaseModEffectiveHint), Required: true},
		{Kind: ds.DateField, ID: "lease-mod-from", Name: FieldLeaseChangesFrom, Label: ds.M(i18n.LeaseModChangesFrom),
			Help: ds.M(i18n.LeaseModChangesFromHint), Optional: true},
		{ID: "lease-mod-term", Name: FieldLeaseTerm, Label: ds.M(i18n.LeaseModTerm), Help: ds.M(i18n.LeaseModTermHint), Optional: true,
			Attrs: templ.Attributes{"inputmode": "numeric"}},
		{Kind: ds.AmountField, ID: "lease-mod-amount", Name: FieldLeaseAmount, Label: ds.M(i18n.LeaseModPayment), Help: ds.M(i18n.LeaseModPaymentHint),
			Unit: f.Currency, Optional: true},
		{ID: "lease-mod-rate", Name: FieldLeaseRate, Label: ds.M(i18n.LeaseModRate), Help: ds.M(i18n.LeaseModRateHint), Optional: true, Unit: "%",
			Attrs: templ.Attributes{"inputmode": "decimal", "autocomplete": "off"}},
		{Kind: ds.TextAreaField, ID: "lease-mod-reason", Name: FieldLeaseReason, Label: ds.M(i18n.LeaseReason), Wide: true,
			Help: ds.M(i18n.LeaseModReasonHint), Required: true, Attrs: templ.Attributes{"maxlength": "500"}},
	}
}

// LeaseModificationsPage is a contract's modifications on the list
// template, with the way to modify it.
func LeaseModificationsPage(s Shell, l LeaseModificationList) templ.Component {
	header := ds.PageHeader{Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.LeaseNav), Href: LeasesPath}, {Label: ds.Raw(l.Number), Href: l.Back},
		{Label: ds.M(i18n.LeaseModsTitle)}}, Title: ds.M(i18n.LeaseModsTitle), Code: l.Number, Sub: ds.M(i18n.LeaseModsLead)}
	if l.Modify != "" {
		header.Actions = ds.Button{Label: ds.M(i18n.LeaseModTitle), Kind: ds.Primary, Icon: "edit", Href: l.Modify, Attrs: templ.Attributes{"id": "lease-modify"}}
	}
	p := ds.ListPage{Header: header, Notice: journalNotice("lease-mod-done", l.Done, l.Refusal)}
	if l.Refusal == nil {
		p.Table = leaseModsTable(l)
	}
	return Screen(s, p)
}

// leaseModsTable is a page of modifications, each figure before and after
// as the API gave it.
func leaseModsTable(l LeaseModificationList) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.LeaseModsTitle), Density: "compact",
		Columns: columns([]i18n.Key{i18n.LeaseModVersion, i18n.LeaseModKind, i18n.LeaseModEffective, i18n.LeaseModChangesFrom, i18n.LeaseModTermCol,
			i18n.LeaseModPaymentCol, i18n.LeaseModRateCol, i18n.LeaseModLiabilityCol, i18n.LeaseModRouCol, i18n.LeaseModGainLoss, i18n.LeaseEntry,
			i18n.LeaseReason}, i18n.LeaseModVersion, i18n.LeaseModTermCol, i18n.LeaseModPaymentCol, i18n.LeaseModRateCol, i18n.LeaseModLiabilityCol,
			i18n.LeaseModRouCol, i18n.LeaseModGainLoss),
		Empty:      ds.Empty{Icon: "key", Title: ds.M(i18n.LeaseModsEmpty), Body: ds.M(i18n.LeaseModsEmptyBody)},
		Pagination: ds.Pagination{Next: l.More},
	}
	for _, r := range l.Rows {
		entry := templ.Component(none)
		if r.Entry != nil {
			entry = codeLink(r.Entry.Number, r.Entry.Path)
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{number(r.Version), labelMsg(r.Kind), ds.Date(r.Effective), ds.Date(r.ChangesFrom),
			ds.M(i18n.LeaseModFromTo, r.TermBefore, r.TermAfter), leaseBeforeAfter(r.PaymentBefore, r.PaymentAfter),
			ds.Group(leaseRate(r.RateBefore), ds.M(i18n.LeaseModTo), leaseRate(r.RateAfter)), leaseBeforeAfter(r.LiabilityBefore, r.LiabilityAfter),
			leaseBeforeAfter(r.RightOfUseBefore, r.RightOfUseAfter), money(r.ProfitOrLoss), entry, ds.Excerpt(r.Reason)}})
	}
	return t
}

// leaseBeforeAfter is a figure before a modification and after it.
func leaseBeforeAfter(before, after Money) templ.Component {
	return ds.Group(money(before), ds.M(i18n.LeaseModTo), money(after))
}

// FieldLeasePaymentsFrom is the first of a lease run's posted payments a
// page of them shows (the postings' is FieldLeaseFrom).
const FieldLeasePaymentsFrom = "payments_from"

// LeaseRunPayment is a payment a lease run posted as the lessor's open
// item (V102): the contract, the lessor, the schedule's payments it
// covers, the amount, the posting date and the entry.
type LeaseRunPayment struct {
	Number, Path string
	Lessor       PartyName
	First, Last  int32
	Amount       Money
	Posted       time.Time
	Entry        LeaseEntry
}

// LeaseRunPayments are a run's posted payments: how many and their total
// as the API gave them, and a page of them.
type LeaseRunPayments struct {
	Count      int32
	Amount     Money
	Rows       []LeaseRunPayment
	Prev, More string
}

// leaseRunPaymentsTable is a page of the run's posted payments, each
// linked to its contract and its entry.
func leaseRunPaymentsTable(p LeaseRunPayments) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.LeaseRunPaymentsTitle), Density: "compact",
		Columns: columns([]i18n.Key{i18n.LeaseNumber, i18n.LeaseLessor, i18n.LeaseRunPaymentNos, i18n.LeasePostingDate, i18n.LeasePayment,
			i18n.LeaseEntry}, i18n.LeasePayment),
		Empty:      ds.Empty{Icon: "money", Title: ds.M(i18n.LeaseRunPaymentsNone)},
		Pagination: ds.Pagination{Prev: p.Prev, Next: p.More}}
	for _, r := range p.Rows {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{codeLink(r.Number, r.Path), partyCell(r.Lessor), ds.M(i18n.LeaseLinesOf, r.First, r.Last),
			ds.Date(r.Posted), money(r.Amount), codeLink(r.Entry.Number, r.Entry.Path)}})
	}
	return t
}
