package ui

import (
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// SupplierDocument is one supplier on the document template (ADR-0085): its
// number, status and master data in the header, then the person's
// decision on it, its data per company, its addresses, its tax
// identifiers, its bank accounts and its changes, the newest first.
func SupplierDocument(s Shell, sp SupplierPage) templ.Component {
	return Screen(s, supplierDocument(sp))
}

// supplierDocument fills the document: a notice of what was just done
// and the API's refusal of what was asked, then the supplier's sections.
func supplierDocument(sp SupplierPage) ds.DocumentPage {
	var notices []templ.Component
	if sp.Done != "" {
		notices = append(notices, ds.Message{Tone: ds.Success, Title: ds.M(i18n.InvoiceDoneTitle), Body: ds.M(sp.Done)})
	}
	if sp.Refusal != nil {
		notices = append(notices, RefusalMessage(*sp.Refusal))
	}
	if sp.DataDeleted != nil {
		notices = append(notices, ds.Message{Tone: ds.Warning, Title: ds.M(i18n.SupplierDataDeletedTitle),
			Body: ds.Group(ds.M(i18n.SupplierDataDeleted), ds.Value(" "), ds.Date(sp.DataDeleted.UTC()))})
	} else if sp.DataBlocked != nil {
		notices = append(notices, ds.Message{Tone: ds.Warning, Title: ds.M(i18n.SupplierDataBlockedTitle),
			Body: ds.Group(ds.M(i18n.SupplierDataBlocked), ds.Value(" "), ds.Date(sp.DataBlocked.UTC()))})
	}
	var body []templ.Component
	if links := partnerLinks(sp); len(links) > 0 {
		body = append(body, ds.Toolbar{Start: ds.Group(links...)})
	}
	if sp.Action != nil {
		body = append(body, ds.Decisions{Label: ds.M(i18n.SupplierActionsTitle), Forms: []ds.ActionForm{supplierActionForm(*sp.Action)}})
	}
	body = append(body, ds.Card{Title: ds.M(i18n.SupplierCompaniesTitle), Body: supplierCompanies(sp.Companies)},
		ds.Card{Title: ds.M(i18n.SupplierAddressesTitle), Body: supplierAddresses(sp.Addresses, i18n.SupplierAddressesNone)},
		ds.Card{Title: ds.M(i18n.SupplierTaxTitle), Body: supplierTaxIDs(sp, i18n.SupplierTaxNone)},
		ds.Card{Title: ds.M(i18n.SupplierAccountsTitle), Body: supplierAccounts(sp)},
		ds.Card{Title: ds.M(i18n.SupplierChangesTitle), Body: supplierChanges(sp)})
	return ds.DocumentPage{Header: supplierHeader(sp), Notice: ds.Group(notices...), Body: ds.Group(body...)}
}

// supplierCrumbs is where a page of the suppliers is: under their list.
func supplierCrumbs(page ds.Msg) ds.Breadcrumb {
	return ds.Breadcrumb{{Label: ds.M(i18n.SupplierTitle), Href: SuppliersPath}, {Label: page}}
}

// supplierHeader is the supplier's header: its number and status, and
// its master data as the key facts.
func supplierHeader(sp SupplierPage) ds.PageHeader {
	return ds.PageHeader{Breadcrumb: supplierCrumbs(ds.Raw(sp.Number)), Title: ds.M(i18n.SupplierOne), Code: sp.Number,
		Status: labelTag(sp.Status, supplierTone(sp.Status)), Facts: ds.Facts{Items: partnerFacts(sp)}}
}

// partnerFacts are a business partner's master data as its page's key
// facts, a supplier's or a customer's alike. Its names are the partner's
// own words, shown as data.
func partnerFacts(sp SupplierPage) []ds.Fact {
	facts := []ds.Fact{{Label: ds.M(i18n.SupplierName), Value: party(sp.Name)}}
	if sp.LegalName != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.SupplierLegalName), Value: party(sp.LegalName)})
	}
	facts = append(facts, ds.Fact{Label: ds.M(i18n.SupplierKind), Value: labelMsg(sp.Kind)},
		ds.Fact{Label: ds.M(i18n.SupplierCountry), Value: code(sp.Country)})
	if sp.Language != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.SupplierLanguage), Value: ds.Code(sp.Language)})
	}
	facts = append(facts, ds.Fact{Label: ds.M(i18n.SupplierRoles), Value: labels(sp.Roles)})
	if sp.Group != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.SupplierGroup), Value: party(sp.Group)})
	}
	return facts
}

// labels are an open enumeration's values in a row, each a tag in its
// words; the dash for none.
func labels(ls []Label) templ.Component {
	if len(ls) == 0 {
		return none
	}
	out := make([]templ.Component, 0, 2*len(ls))
	for _, l := range ls {
		out = append(out, ds.Tag{Label: labelMsg(l), Small: true}, ds.Value(" "))
	}
	return ds.Group(out...)
}

// codeRow are codes in a row; the dash for none.
func codeRow(cs []string) templ.Component {
	if len(cs) == 0 {
		return none
	}
	out := make([]templ.Component, 0, 2*len(cs))
	for _, c := range cs {
		out = append(out, ds.Code(c), ds.Value(" "))
	}
	return ds.Group(out...)
}

// until is the day a validity ends, or the dash while it is open.
func until(to *time.Time) templ.Component {
	if to == nil {
		return none
	}
	return ds.Date(*to)
}

// supplierActionForm is the person's decision on the supplier: a real
// form posting the CSRF token, the supplier's ETag as If-Match and the
// form's own idempotency key, with the reason the API records. The block
// stops postings and payments at once, so its required reason confirms
// it and its button is the dangerous kind; the unblock is a request that
// waits for approval.
func supplierActionForm(a SupplierAction) ds.ActionForm {
	hint, label, button := i18n.SupplierBlockHint, i18n.SupplierBlockReason, ds.Button{Label: ds.M(i18n.SupplierBlockButton), Kind: ds.DangerKind}
	if a.Verb == SupplierUnblock {
		hint, label, button = i18n.SupplierUnblockHint, i18n.SupplierUnblockReason, ds.Button{Label: ds.M(i18n.SupplierUnblockButton)}
	}
	button.Submit, button.Attrs = true, templ.Attributes{"id": "supplier-" + a.Verb + "-button"}
	field := commentField("supplier-"+a.Verb+"-text", label, i18n.SupplierReasonHint, a.Text, a.TextError)
	field.Required = true
	return ds.ActionForm{ID: "supplier-" + a.Verb, Action: a.Action, CSRF: a.CSRF, Hidden: sentHidden(a.ETag, a.Key), Help: ds.M(hint),
		Fields: []ds.Field{field}, Submit: button}
}

// yesNo is a flag in words.
func yesNo(v bool) ds.Msg {
	if v {
		return ds.M(i18n.SupplierYes)
	}
	return ds.M(i18n.SupplierNo)
}

// supplierCompanies is the supplier's data in each company the API
// answers to the person; that it has none is said in its place.
func supplierCompanies(cs []SupplierCompany) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.SupplierCompaniesTitle),
		Columns: []ds.Column{{Label: ds.M(i18n.InvoiceCompany)}, {Label: ds.M(i18n.SupplierTerm)}, {Label: ds.M(i18n.SupplierMethods)},
			{Label: ds.M(i18n.SupplierWithholding)}, {Label: ds.M(i18n.SupplierPlanningGroup)}, {Label: ds.M(i18n.SupplierPostingBlocked)},
			{Label: ds.M(i18n.SupplierPaymentBlocked)}},
		Empty:   ds.Empty{Icon: "building", Title: ds.M(i18n.SupplierCompaniesNone)},
		Density: "compact",
	}
	for _, c := range cs {
		company := ds.Code(c.Company)
		if c.Named {
			company = party(c.Company)
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{company, code(c.Term), codeRow(c.Methods), codeRow(c.Withholding), code(c.PlanningGroup),
			yesNo(c.PostingBlocked), yesNo(c.PaymentBlocked)}})
	}
	return t
}

// supplierAddresses are a partner's addresses, each line the partner's
// own words; empty says it has none.
func supplierAddresses(as []SupplierAddress, empty i18n.Key) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.SupplierAddressesTitle),
		Columns: []ds.Column{{Label: ds.M(i18n.SupplierAddressPurpose)}, {Label: ds.M(i18n.SupplierAddressLines)}, {Label: ds.M(i18n.SupplierCity)},
			{Label: ds.M(i18n.SupplierPostalCode)}, {Label: ds.M(i18n.SupplierRegion)}, {Label: ds.M(i18n.SupplierCountry)},
			{Label: ds.M(i18n.SupplierValidFrom)}, {Label: ds.M(i18n.SupplierValidTo)}},
		Empty:   ds.Empty{Icon: "contact-card", Title: ds.M(empty)},
		Density: "compact",
	}
	for _, a := range as {
		lines := a.Line1
		if a.Line2 != "" {
			lines += "\n" + a.Line2
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{labelMsg(a.Purpose), ds.Data(lines), ds.Data(a.City), ds.Data(a.PostalCode), ds.Data(a.Region),
			code(a.Country), ds.Date(a.From), until(a.To)}})
	}
	return t
}

// supplierTaxIDs are a partner's tax identifiers and its legal
// registration, each by its last characters as the API answers them;
// empty says it has no identifier.
func supplierTaxIDs(sp SupplierPage, empty i18n.Key) templ.Component {
	t := ds.Table{
		Caption: ds.M(i18n.SupplierTaxTitle),
		Columns: []ds.Column{{Label: ds.M(i18n.SupplierTaxScheme)}, {Label: ds.M(i18n.SupplierTaxValue)}},
		Empty:   ds.Empty{Icon: "contact-card", Title: ds.M(empty)},
		Density: "compact",
	}
	for _, id := range sp.TaxIDs {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{ds.Code(id.Scheme), ds.Code(Masked(id.Last4))}})
	}
	if sp.Registration == nil {
		return t
	}
	r := sp.Registration
	facts := []ds.Fact{{Label: ds.M(i18n.SupplierRegistrationType), Value: labelMsg(r.Type)},
		{Label: ds.M(i18n.SupplierRegistrationID), Value: ds.Code(Masked(r.Last4))}}
	if r.Authority != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.SupplierRegistrationAuthority), Value: ds.Data(r.Authority)})
	}
	if r.PassportCountry != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.SupplierRegistrationCountry), Value: ds.Code(r.PassportCountry)})
	}
	return ds.Group(t, ds.Note{Body: ds.M(i18n.SupplierRegistrationTitle), Muted: true}, ds.Facts{Rows: true, Items: facts})
}

// supplierAccounts are the supplier's bank accounts a page at a time,
// each by the last characters of its number; the API's refusal to list
// them in their place.
func supplierAccounts(sp SupplierPage) templ.Component {
	if sp.AccountsError != nil {
		return RefusalMessage(*sp.AccountsError)
	}
	t := ds.Table{
		Caption: ds.M(i18n.SupplierAccountsTitle),
		Columns: []ds.Column{{Label: ds.M(i18n.SupplierAccountNumber)}, {Label: ds.M(i18n.SupplierAccountScheme)}, {Label: ds.M(i18n.SupplierAccountBank)},
			{Label: ds.M(i18n.SupplierAccountCountry)}, {Label: ds.M(i18n.SupplierAccountHolder)}, {Label: ds.M(i18n.SupplierAccountPurpose)},
			{Label: ds.M(i18n.SupplierValidFrom)}, {Label: ds.M(i18n.SupplierValidTo)}},
		Empty:      ds.Empty{Icon: "building-bank", Title: ds.M(i18n.SupplierAccountsNone)},
		Density:    "compact",
		Pagination: ds.Pagination{Next: sp.AccountsMore},
	}
	for _, a := range sp.Accounts {
		t.Rows = append(t.Rows, ds.Row{Href: a.Path, Cells: []templ.Component{ds.Code(Masked(a.Last4)), labelMsg(a.Scheme), supplierBank(a), code(a.Country),
			ds.Data(a.Holder), labelMsg(a.Purpose), ds.Date(a.From), until(a.To)}})
	}
	return t
}

// supplierBank is what names an account's bank: its BIC, or a Canadian
// account's institution and transit numbers, which the API does not
// mask; the dash for none.
func supplierBank(a SupplierAccount) templ.Component {
	var ids []string
	for _, id := range []string{a.BIC, a.Institution, a.Transit} {
		if id != "" {
			ids = append(ids, id)
		}
	}
	return codeRow(ids)
}

// supplierChanges are the supplier's governed changes a page at a time,
// the newest first, and under them what the API warned of when each was
// requested; the API's refusal to list them in their place.
func supplierChanges(sp SupplierPage) templ.Component {
	if sp.ChangesError != nil {
		return RefusalMessage(*sp.ChangesError)
	}
	t := ds.Table{
		Caption: ds.M(i18n.SupplierChangesTitle),
		Columns: []ds.Column{{Label: ds.M(i18n.SupplierChangeNumber)}, {Label: ds.M(i18n.SupplierChangeKind)}, {Label: ds.M(i18n.SupplierStatus)},
			{Label: ds.M(i18n.SupplierChangeReason)}, {Label: ds.M(i18n.SupplierChangeFields)}, {Label: ds.M(i18n.SupplierChangeBy)},
			{Label: ds.M(i18n.SupplierChangeCreated)}, {Label: ds.M(i18n.SupplierChangeApplied)}, {Label: ds.M(i18n.SupplierChangeRequest)}},
		Empty:      ds.Empty{Icon: "history", Title: ds.M(i18n.SupplierChangesNone)},
		Density:    "compact",
		Pagination: ds.Pagination{Next: sp.ChangesMore},
	}
	out := []templ.Component{nil}
	for _, c := range sp.Changes {
		applied, request := none, none
		if c.Applied != nil {
			// The day in UTC, as the other screens show an instant: none states a time's zone yet.
			applied = ds.Date(c.Applied.UTC())
		}
		if c.Request != "" {
			request = ds.Link{Label: ds.M(i18n.MatchApprovalOpen), Href: c.Request}
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{ds.Code(c.Number), labelMsg(c.Kind), labelTag(c.Status, changeTone(c.Status)),
			ds.Excerpt(c.Reason), codeRow(c.Fields), principal(c.RequestedBy), ds.Date(c.Created.UTC()), applied, request}})
		if len(c.Warnings) > 0 || len(c.Duplicates) > 0 {
			out = append(out, changeWarnings(c))
		}
	}
	out[0] = t
	return ds.Group(out...)
}

// changeTone is the tone of a change's status; the word says it.
func changeTone(l Label) string {
	switch l.Key {
	case i18n.SupplierChangePending:
		return ds.Warning
	case i18n.SupplierChangeAppliedStatus:
		return ds.Success
	case i18n.SupplierChangeRejected:
		return ds.Danger
	default:
		return ds.Neutral
	}
}

// changeWarnings is what the API warned of when the change was
// requested: each warning by its code with the API's explanation as
// data, and the existing partners a new one may duplicate, each linked
// to its page with what matched.
func changeWarnings(c SupplierChange) ds.Message {
	var facts []ds.Fact
	for _, w := range c.Warnings {
		facts = append(facts, ds.Fact{Label: ds.Raw(w.Code), Value: ds.Data(w.Message)})
	}
	for _, d := range c.Duplicates {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.SupplierDuplicate),
			Value: ds.Group(ds.Link{Label: ds.Raw(d.Number), Href: d.Path, Code: true}, ds.Value(" "), ds.Data(d.Name), ds.Value(" "), labels(d.Matched))})
	}
	return ds.Message{Tone: ds.Warning, Title: ds.M(i18n.SupplierChangeWarnings, c.Number), Body: ds.Facts{Rows: true, Items: facts}}
}

// partnerLinks are the ways to the partner's other pages the person may
// open: its personal data, a new bank account's request and the request
// of a change of its master data.
func partnerLinks(sp SupplierPage) []templ.Component {
	var out []templ.Component
	for _, l := range []struct {
		path string
		text i18n.Key
	}{{sp.Change, i18n.PartnerChangeLink}, {sp.NewAccount, i18n.BankChangeLink}, {sp.Privacy, i18n.PrivacyTitle}} {
		if l.path != "" {
			out = append(out, ds.Button{Label: ds.M(l.text), Href: l.path})
		}
	}
	return out
}
