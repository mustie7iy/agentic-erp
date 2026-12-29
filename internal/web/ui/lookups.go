package ui

import (
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The pick lists of the forms (product owner 2026-12-27, ADR-0087): a
// field whose values are fixed or come from master data is a list of
// them, never free text. The workspace's lookup (GET LookupsPath/{kind})
// answers a kind's entries, code and name; a form's field takes its
// ds.Pick from a Lookup, which the handler fills as the person may read
// the kind (internal/web's lookups.go holds the table of kinds).

// LookupsPath is the lookup's address before the kind.
const LookupsPath = "/lookups"

// The kinds of list, as the workspace's lookup names them. A tax code is
// any of the company's; an input tax code one of purchases, which an
// expense or a supplier's invoice takes.
const (
	LookupCostCenter      = "cost-center"
	LookupProfitCenter    = "profit-center"
	LookupAccount         = "account"
	LookupSupplier        = "supplier"
	LookupCustomer        = "customer"
	LookupEmployee        = "employee"
	LookupMaterial        = "material"
	LookupUnit            = "unit"
	LookupPlant           = "plant"
	LookupStorageLocation = "storage-location"
	LookupCurrency        = "currency"
	LookupCountry         = "country"
	LookupLanguage        = "language"
	LookupTaxCode         = "tax-code"
	LookupInputTaxCode    = "input-tax-code"
	LookupExpenseType     = "expense-type"
	LookupLiquidityItem   = "liquidity-item"
	LookupPaymentTerm     = "payment-term"
)

// LookupPath is a kind's lookup.
func LookupPath(kind string) string { return LookupsPath + "/" + kind }

// Lookup is a kind's list as a form's field takes it: whether the
// workspace lists the kind at all, whether the person may not read it,
// and, for a drop-down, its entries as read for the form.
type Lookup struct {
	Kind    string
	Listed  bool
	Unread  bool
	Entries []ds.Entry
}

// typed is the pick list of a field that stays typed: none for a kind
// the workspace does not list yet, the hint for a person who may not
// read it; held is false for a list the field can offer.
func (l Lookup) typed() (pick *ds.Pick, held bool) {
	switch {
	case !l.Listed:
		return nil, true
	case l.Unread:
		return &ds.Pick{Unread: true}, true
	}
	return nil, false
}

// Search is the search picker of a long list: the field asks the lookup
// as the person types, with the company's field (a selector; "" for a
// list of the whole tenant).
func (l Lookup) Search(company string) *ds.Pick {
	if pick, held := l.typed(); held {
		return pick
	}
	return &ds.Pick{Search: LookupPath(l.Kind), With: company}
}

// Among is Search for a field that selects among what exists and
// sends nothing of its own (a mass change's selection): as a filter's,
// its search offers the entries no longer chosen anew too. A form's
// field that is no bar's keeps its hint for a person who may not read
// the list.
func (l Lookup) Among(company string) *ds.Pick {
	pick := l.Search(company)
	if pick != nil && !pick.Unread {
		pick.Filter = true
	}
	return pick
}

// Shared is the search picker of a list drawn once for a column
// (SharedList, with the id list): every cell of the column offers it.
func (l Lookup) Shared(list string) *ds.Pick {
	if pick, held := l.typed(); held {
		return pick
	}
	return &ds.Pick{List: list}
}

// SharedList is the list Shared's fields offer, drawn once with id: the
// entries read for the form that are still chosen anew (a form's
// column refuses one that is not, pickedEntry).
func (l Lookup) SharedList(id string) ds.Suggestions {
	return ds.Suggestions{ID: id, Options: ds.Matches(ds.Current(l.Entries, ""))}
}

// Choose is the drop-down of a short list for a field that holds value:
// the entries read for the form, asked for again when the company's
// field (a selector; "" for a list of the whole tenant) changes.
func (l Lookup) Choose(value string, optional bool, company string) *ds.Pick {
	if pick, held := l.typed(); held {
		return pick
	}
	return &ds.Pick{Listed: true, Optional: optional, Options: ds.Choose(l.Entries, value, optional), Search: LookupPath(l.Kind), With: company}
}
