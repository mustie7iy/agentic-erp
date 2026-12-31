package ui

import (
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// CustomerCompany is a customer's data in one company: the company by
// name (by its id when the person may not read its name), the
// receivables reconciliation account by number, the payment terms and
// whether postings are blocked; the way to its credit exposure on the
// page, whether it is the one shown, and the way to its credit limit's
// form for a person who may set one ("" otherwise).
type CustomerCompany struct {
	Company, Account, Term string
	Named, PostingBlocked  bool
	Exposure, Limit        string
	Current                bool
}

// CustomerSales is a customer's sales data in one company: its price
// group by code and name.
type CustomerSales struct {
	Company, PriceGroup, PriceGroupName string
	// Partial is its partial delivery rule (V260), Change its form for a
	// person who may set sales data (lane scrsales).
	Partial Label
	Change  string
}

// CustomerLimit is a customer's credit limit in one company, as the API
// answers it: the amount in the company's currency, its validity, its
// next review, its status, whether a change of it waits for approval,
// and the way to its form ("" for a person who may not set one).
type CustomerLimit struct {
	Company          string
	Limit            Money
	From, To, Review *time.Time
	Status           Label
	Pending          bool
	Path             string
}

// CustomerExposure is a customer's credit exposure in one company on the
// company's day, as the API computes it: its open items and its open
// orders with how many of each, the two together, and with a limit in
// effect that day the limit, what is still available and whether the
// exposure is within it.
type CustomerExposure struct {
	Company                         string
	Day                             time.Time
	OpenItems, OpenOrders, Exposure Money
	Items, Orders                   int32
	Limit, Available                *Money
	Within                          bool
}

// CustomerPage is one customer: its master data (the suppliers' page's,
// of which Companies, Accounts and Changes are not shown), its data per
// company, its credit exposure in one company and its credit limits, its
// sales data, the ways to its orders, invoices and account statement
// ("" for a person who may not read them), a notice of what was just
// done, and the API's refusal of each read in its place. CreditShown and
// SalesShown are false for a person who may not read them.
type CustomerPage struct {
	Partner                               SupplierPage
	Companies                             []CustomerCompany
	Exposure                              *CustomerExposure
	ExposureError                         *Refusal
	CreditShown, SalesShown               bool
	Limits                                []CustomerLimit
	LimitsMore                            string
	LimitsError                           *Refusal
	Sales                                 []CustomerSales
	SalesMore                             string
	SalesError                            *Refusal
	Orders, Invoices, Statement, NewLimit string
	Done                                  i18n.Key
	// NewSales is the form that sets up sales data in a company, for a
	// person who may (lane scrsales).
	NewSales string
}

// CustomerDocument is one customer on the document template (ADR-0085):
// its number, status and master data in the header, then the ways to its
// documents, its data per company, its credit, its sales data, its
// addresses and its tax identifiers.
func CustomerDocument(s Shell, cp CustomerPage) templ.Component {
	return Screen(s, customerDocument(cp))
}

// customerDocument fills the document.
func customerDocument(cp CustomerPage) ds.DocumentPage {
	sp := cp.Partner
	var notice templ.Component
	if cp.Done != "" {
		notice = ds.Message{Tone: ds.Success, Title: ds.M(i18n.InvoiceDoneTitle), Body: ds.M(cp.Done)}
	}
	body := []templ.Component{}
	if links := customerLinks(cp); len(links) > 0 {
		body = append(body, ds.Toolbar{Start: ds.Group(links...)})
	}
	body = append(body, ds.Card{Title: ds.M(i18n.CustomerCompaniesTitle), Body: customerCompanies(cp.Companies)})
	if cp.CreditShown {
		body = append(body, ds.Card{Title: ds.M(i18n.CustomerExposureTitle), Body: customerExposure(cp)},
			ds.Card{Title: ds.M(i18n.CustomerLimitsTitle), Body: customerLimits(cp)})
	}
	if cp.SalesShown {
		body = append(body, ds.Card{Title: ds.M(i18n.CustomerSalesTitle), Body: customerSales(cp)})
	}
	body = append(body, ds.Card{Title: ds.M(i18n.SupplierAddressesTitle), Body: supplierAddresses(sp.Addresses, i18n.CustomerAddressesNone)},
		ds.Card{Title: ds.M(i18n.SupplierTaxTitle), Body: supplierTaxIDs(sp, i18n.CustomerTaxNone)})
	return ds.DocumentPage{Header: customerHeader(sp), Notice: notice, Body: ds.Group(body...)}
}

// customerCrumbs is where a page of the customers is: under their list.
func customerCrumbs(page ds.Msg) ds.Breadcrumb {
	return ds.Breadcrumb{{Label: ds.M(i18n.CustomerTitle), Href: CustomersPath}, {Label: page}}
}

// customerHeader is the customer's header: its number and status, and its
// master data as the key facts.
func customerHeader(sp SupplierPage) ds.PageHeader {
	return ds.PageHeader{Breadcrumb: customerCrumbs(ds.Raw(sp.Number)), Title: ds.M(i18n.CustomerOne), Code: sp.Number,
		Status: labelTag(sp.Status, supplierTone(sp.Status)), Facts: ds.Facts{Items: partnerFacts(sp)}}
}

// customerLinks are the ways to the customer's documents the person may
// read: its orders, its invoices, its account statement and the form of
// its credit limit, of its master data's change and its personal data; each list is narrowed to the customer.
func customerLinks(cp CustomerPage) []templ.Component {
	var out []templ.Component
	for _, l := range []struct {
		path string
		text i18n.Key
	}{{cp.Orders, i18n.CustomerOrders}, {cp.Invoices, i18n.CustomerInvoices}, {cp.Statement, i18n.CustomerStatement},
		{cp.NewLimit, i18n.CustomerCreditLimit}, {cp.Partner.Change, i18n.PartnerChangeLink}, {cp.Partner.Privacy, i18n.PrivacyTitle}} {
		if l.path != "" {
			out = append(out, ds.Button{Label: ds.M(l.text), Href: l.path})
		}
	}
	return out
}

// customerCompanies is the customer's data in each company the API
// answers to the person, each with its ways on set apart (ds.Actions,
// polish 2): to its exposure and to its credit limit's form; that it
// has none is said in its place.
func customerCompanies(cs []CustomerCompany) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.CustomerCompaniesTitle),
		Columns: append(columns([]i18n.Key{i18n.InvoiceCompany, i18n.CustomerReconciliation, i18n.SupplierTerm, i18n.SupplierPostingBlocked}),
			ds.Column{Label: ds.M(i18n.DSActions), Hidden: true}),
		Empty:   ds.Empty{Icon: "building", Title: ds.M(i18n.CustomerCompaniesNone), Body: ds.M(i18n.CustomerCompaniesNoneHint)},
		Density: "compact",
	}
	for _, c := range cs {
		company := ds.Code(c.Company)
		if c.Named {
			company = party(c.Company)
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{company, code(c.Account), code(c.Term), yesNo(c.PostingBlocked), customerCompanyActions(c)}})
	}
	return t
}

// customerCompanyActions are a company's ways on: its exposure (marked as
// the one shown when it is) and its credit limit; the dash for none.
func customerCompanyActions(c CustomerCompany) templ.Component {
	var links ds.Actions
	if !c.Current && c.Exposure != "" {
		links = append(links, ds.Link{Label: ds.M(i18n.CustomerExposureShow), Href: c.Exposure})
	}
	if c.Limit != "" {
		links = append(links, ds.Link{Label: ds.M(i18n.CustomerCreditLimit), Href: c.Limit})
	}
	switch {
	case c.Current:
		return ds.Group(ds.Tag{Label: ds.M(i18n.CustomerExposureShown), Small: true}, ds.Value(" "), links)
	case links == nil:
		return none
	}
	return links
}

// customerExposure is the customer's credit exposure in the company
// shown, as the API computed it; the API's refusal in its place, and
// nothing to show when the customer is set up in no company.
func customerExposure(cp CustomerPage) templ.Component {
	if cp.ExposureError != nil {
		return RefusalMessage(*cp.ExposureError)
	}
	if cp.Exposure == nil {
		return ds.Note{Body: ds.M(i18n.CustomerExposureNone), Muted: true}
	}
	return exposureFacts(*cp.Exposure)
}

// exposureFacts are an exposure's figures, each as the API gives it: no
// figure is computed here.
func exposureFacts(e CustomerExposure) ds.Facts {
	facts := []ds.Fact{{Label: ds.M(i18n.InvoiceCompany), Value: party(e.Company)}, {Label: ds.M(i18n.CustomerExposureDay), Value: ds.Date(e.Day)},
		{Label: ds.M(i18n.CustomerOpenItems, e.Items), Value: money(e.OpenItems)}, {Label: ds.M(i18n.CustomerOpenOrders, e.Orders), Value: money(e.OpenOrders)},
		{Label: ds.M(i18n.CustomerExposure), Value: money(e.Exposure)}}
	if e.Limit == nil {
		return ds.Facts{Rows: true, Items: append(facts, ds.Fact{Label: ds.M(i18n.CustomerLimit), Value: ds.Tag{Label: ds.M(i18n.CustomerNoLimit)}})}
	}
	within := ds.Tag{Label: ds.M(i18n.CustomerWithin), Tone: ds.Success}
	if !e.Within {
		within = ds.Tag{Label: ds.M(i18n.CustomerOverLimit), Tone: ds.Danger}
	}
	return ds.Facts{Rows: true, Items: append(facts, ds.Fact{Label: ds.M(i18n.CustomerLimit), Value: money(*e.Limit)},
		ds.Fact{Label: ds.M(i18n.CustomerAvailable), Value: optionalMoney(e.Available)}, ds.Fact{Label: ds.M(i18n.CustomerCheck), Value: within})}
}

// customerLimits are the customer's credit limits, one a company, a page
// at a time; the API's refusal in their place.
func customerLimits(cp CustomerPage) templ.Component {
	if cp.LimitsError != nil {
		return RefusalMessage(*cp.LimitsError)
	}
	t := ds.Table{
		Caption: ds.M(i18n.CustomerLimitsTitle),
		Columns: columns([]i18n.Key{i18n.InvoiceCompany, i18n.CustomerLimit, i18n.SupplierValidFrom, i18n.SupplierValidTo, i18n.CustomerReview,
			i18n.SupplierStatus, i18n.CustomerLimitColumn}, i18n.CustomerLimit),
		Empty:      ds.Empty{Icon: "money", Title: ds.M(i18n.CustomerLimitsNone), Body: ds.M(i18n.CustomerLimitsNoneHint)},
		Density:    "compact",
		Pagination: ds.Pagination{Next: cp.LimitsMore},
	}
	for _, l := range cp.Limits {
		form := templ.Component(none)
		if l.Path != "" {
			form = ds.Actions{{Label: ds.M(i18n.CustomerLimitOpen), Href: l.Path}}
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{party(l.Company), money(l.Limit), until(l.From), until(l.To), until(l.Review),
			limitStatus(l), form}})
	}
	return t
}

// limitTones are the tones of a credit limit's statuses: active holds,
// pending waits; any other is neutral.
var limitTones = map[i18n.Key]string{i18n.CustomerLimitActive: ds.Success, i18n.CustomerLimitPending: ds.Warning}

// limitStatus is a credit limit's status as a tag in its words, and that
// a change of it waits for approval.
func limitStatus(l CustomerLimit) templ.Component {
	tag := labelTag(l.Status, limitTones[l.Status.Key])
	if !l.Pending {
		return tag
	}
	return ds.Group(tag, ds.Value(" "), ds.Tag{Label: ds.M(i18n.CustomerChangeWaiting), Tone: ds.Warning, Small: true})
}

// customerSales is the customer's sales data, one a company, a page at a
// time; the API's refusal in its place.
func customerSales(cp CustomerPage) templ.Component {
	if cp.SalesError != nil {
		return RefusalMessage(*cp.SalesError)
	}
	t := ds.Table{
		Caption: ds.M(i18n.CustomerSalesTitle),
		Columns: columns([]i18n.Key{i18n.InvoiceCompany, i18n.CustomerPriceGroup, i18n.CustomerPriceGroupName, i18n.SalesDataPartial,
			i18n.SalesDataChange}),
		Empty:      ds.Empty{Icon: "tag", Title: ds.M(i18n.CustomerSalesNone)},
		Density:    "compact",
		Pagination: ds.Pagination{Next: cp.SalesMore},
	}
	for _, d := range cp.Sales {
		change := templ.Component(none)
		if d.Change != "" {
			change = ds.Link{Href: d.Change, Label: ds.M(i18n.SalesDataChange)}
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{party(d.Company), codeOrNone(d.PriceGroup), ds.Data(d.PriceGroupName),
			labelMsg(d.Partial), change}})
	}
	if cp.NewSales != "" {
		return ds.Group(t, ds.Link{Href: cp.NewSales, Label: ds.M(i18n.SalesDataNew)})
	}
	return t
}
