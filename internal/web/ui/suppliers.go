package ui

import (
	"net/url"
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// Suppliers: the list, a supplier with its bank accounts and changes, and a new supplier (batch 117, lane suppliers; ADR-0085): the lane's views, each a
// Go function that fills a ds page template inside Screen (README.md).
// The texts are the i18n keys that begin with Supplier.
//
// A supplier's bank accounts, tax identifiers and legal registration are
// shown as the API answers them to the person, which masks them (the last
// characters alone); no view holds more, and none puts one in an address.

// SuppliersPath is the suppliers' list.
const SuppliersPath = "/suppliers"

// NewSupplierPath is the form that requests a new supplier.
const NewSupplierPath = SuppliersPath + "/new"

// The decisions on a supplier, the last segment of their forms' paths.
const (
	SupplierBlock   = "block"
	SupplierUnblock = "unblock"
)

// The suppliers' list's filters, as its address names them.
const (
	FieldSupplierName   = "name_prefix"
	FieldSupplierNumber = "number"
)

// SuppliersListPath is the suppliers' list with the query, "" values left
// out.
func SuppliersListPath(q url.Values) string { return listPath(SuppliersPath, q) }

// SupplierFilters are the list's filters as the person chose them (the
// API's own), and what is wrong with one.
type SupplierFilters struct {
	Status, Name, Number   string
	NameError, NumberError i18n.Key
}

// SupplierRow is one supplier of the list, as the API answers it.
type SupplierRow struct {
	Path, Number, Name, Country string
	Kind, Status                Label
}

// SupplierList is the suppliers' list: the status tabs, the filters, a
// page of suppliers with the next page's path ("" on the last), the way
// to a new supplier for a person who may request one ("" otherwise), and
// the API's refusal to list them.
type SupplierList struct {
	Tabs    []StatusTab
	Filters SupplierFilters
	New     string
	Rows    []SupplierRow
	More    string
	Refusal *Refusal
}

// Suppliers is the suppliers' list on the list template: the business
// partners with the role supplier by status as tabs, found by the start
// of their name or by their number, each linked to its page.
func Suppliers(s Shell, l SupplierList) templ.Component {
	return Screen(s, suppliersPage(l))
}

// partnerList is what tells one list of business partners from another
// (the suppliers', the customers'): its address, its texts and the label
// of its status tabs. The rows, filters and columns are the same.
type partnerList struct {
	path                                       string
	title, lead, tabs, newLabel, number, empty i18n.Key
}

// supplierTexts are the suppliers' list's.
var supplierTexts = partnerList{path: SuppliersPath, title: i18n.SupplierTitle, lead: i18n.SupplierLead, tabs: i18n.SupplierStatusNav,
	newLabel: i18n.SupplierNew, number: i18n.SupplierNumber, empty: i18n.SupplierEmpty}

// suppliersPage fills the list; a filter that is not valid is said on
// its field, with no list under it.
func suppliersPage(l SupplierList) ds.ListPage { return partnersPage(l, supplierTexts) }

// partnersPage fills a list of business partners of one role.
func partnersPage(l SupplierList, pl partnerList) ds.ListPage {
	p := ds.ListPage{
		Header:  ds.PageHeader{Title: ds.M(pl.title), Sub: ds.M(pl.lead), Tabs: statusTabs(pl.tabs, l.Tabs)},
		Filters: partnerFilters(l.Filters, pl),
	}
	if l.New != "" {
		p.Header.Actions = ds.Button{Label: ds.M(pl.newLabel), Kind: ds.Primary, Icon: "add", Href: l.New}
	}
	switch {
	case l.Filters.NameError != "" || l.Filters.NumberError != "":
	case l.Refusal != nil:
		p.Notice = RefusalMessage(*l.Refusal)
	default:
		p.Table = partnersTable(l, pl)
	}
	return p
}

// partnerFilters are the list's filters, a plain GET form keeping the
// status, so a filtered list is an address to keep or share.
func partnerFilters(f SupplierFilters, pl partnerList) ds.FilterBar {
	return ds.FilterBar{Action: pl.path, Hidden: []ds.Hidden{{Name: FieldStatus, Value: f.Status}}, Clear: listPath(pl.path, statusOnly(f.Status)),
		Fields: []ds.Field{
			msgError(ds.Field{ID: "filter-name", Name: FieldSupplierName, Label: ds.M(i18n.SupplierFilterName), Help: ds.M(i18n.SupplierFilterNameHint),
				Value: f.Name}, f.NameError),
			msgError(ds.Field{ID: "filter-number", Name: FieldSupplierNumber, Label: ds.M(pl.number), Value: f.Number, Code: true}, f.NumberError),
		}}
}

// partnersTable is a page of partners, by number.
func partnersTable(l SupplierList, pl partnerList) ds.Table {
	t := ds.Table{
		Caption: ds.M(pl.title),
		Columns: []ds.Column{{Label: ds.M(pl.number)}, {Label: ds.M(i18n.SupplierName)}, {Label: ds.M(i18n.SupplierCountry)},
			{Label: ds.M(i18n.SupplierKind)}, {Label: ds.M(i18n.SupplierStatus)}},
		Empty:      ds.Empty{Icon: "contact-card", Title: ds.M(pl.empty)},
		Pagination: ds.Pagination{Next: l.More},
	}
	for _, r := range l.Rows {
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{
			ds.Code(r.Number), party(r.Name), code(r.Country), labelMsg(r.Kind), labelTag(r.Status, supplierTone(r.Status)),
		}})
	}
	return t
}

// supplierTone is the tone of a supplier's status; the word says it.
func supplierTone(l Label) string {
	switch l.Key {
	case i18n.SupplierStatusActive:
		return ds.Success
	case i18n.SupplierStatusPending:
		return ds.Warning
	case i18n.SupplierStatusBlocked:
		return ds.Danger
	default:
		return ds.Neutral
	}
}

// SupplierCompany is a supplier's data in one company: the company by
// name (by its id when the person may not read its name), the payment
// terms and what is blocked there. The reconciliation account is not
// shown: the API gives its id alone.
type SupplierCompany struct {
	Company, Term, PlanningGroup   string
	Named                          bool // Company is a name, not an id
	PostingBlocked, PaymentBlocked bool
	Methods, Withholding           []string
}

// SupplierAddress is one of a supplier's addresses, effective-dated.
type SupplierAddress struct {
	Purpose                                         Label
	Line1, Line2, City, PostalCode, Region, Country string
	From                                            time.Time
	To                                              *time.Time
}

// SupplierTaxID is a supplier's tax identifier as the API answers it:
// its scheme, its last characters and whether it is a non-resident
// simplified registration (ADR-0088).
type SupplierTaxID struct {
	Scheme, Last4 string
	NonResident   bool
}

// SupplierRegistration is a supplier's legal registration as the API
// answers it: its type, its identifier's last characters, and who issued
// it.
type SupplierRegistration struct {
	Type                              Label
	Last4, Authority, PassportCountry string
}

// SupplierAccount is one of a supplier's bank accounts as the API answers
// it: the account number's last characters, never the number.
type SupplierAccount struct {
	Purpose, Scheme                                   Label
	Last4, BIC, Institution, Transit, Country, Holder string
	From                                              time.Time
	To                                                *time.Time
	Path                                              string // its page (lane scrsales)
}

// SupplierDuplicate is an existing partner a new one may duplicate, and
// what matched.
type SupplierDuplicate struct {
	Path, Number, Name string
	Matched            []Label
}

// SupplierWarning is a warning raised when a change was requested: its
// code and the API's explanation, shown as data.
type SupplierWarning struct{ Code, Message string }

// SupplierChange is one governed change to a supplier: what it is, why,
// who asked and when, the fields it names (the keys of its payload: the
// values, which the API masks, are not shown), and its approval request
// for a person who may read one ("" otherwise).
type SupplierChange struct {
	Number, Reason, Request string
	Kind, Status            Label
	Fields                  []string
	RequestedBy             Name
	Created                 time.Time
	Applied                 *time.Time
	Warnings                []SupplierWarning
	Duplicates              []SupplierDuplicate
}

// SupplierAction is the person's decision on a supplier: its block, or
// the request to unblock it, each with a reason; a real form with the
// supplier's ETag and its own idempotency key, holding what was typed.
type SupplierAction struct {
	Verb, Action, CSRF, ETag, Key, Text string
	TextError                           i18n.Key
}

// SupplierPage is one supplier: its master data, its data per company,
// its addresses, tax identifiers and bank accounts, its pending and past
// changes, the person's decision on it, a notice of what was just done
// and the API's refusal of what was asked.
type SupplierPage struct {
	Number, Name, LegalName, Country, Language, Group string
	Kind, Status                                      Label
	Roles                                             []Label
	DataBlocked, DataDeleted                          *time.Time
	Registration                                      *SupplierRegistration
	Companies                                         []SupplierCompany
	Addresses                                         []SupplierAddress
	TaxIDs                                            []SupplierTaxID
	Accounts                                          []SupplierAccount
	AccountsMore                                      string
	AccountsError                                     *Refusal
	Changes                                           []SupplierChange
	ChangesMore                                       string
	ChangesError                                      *Refusal
	Action                                            *SupplierAction
	Done                                              i18n.Key
	Refusal                                           *Refusal
	// The partner's other pages (lane scrsales): its personal data, the
	// request of a new bank account and of a change of its master data;
	// "" where the person may not open them.
	Privacy, NewAccount, Change string
}
