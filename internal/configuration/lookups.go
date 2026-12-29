package configuration

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/lookup"
)

// CodeLists publishes the pick lists the tenant's active configuration
// holds (ADR-0087 §4): the codes a form may name, each with its name or
// description and nothing else of its section, so a person filling a
// form is offered them without reading the configuration document
// (config.version.read, an administrator's). They are read from the
// active version alone, never a draft's.
type CodeLists struct {
	// CompanyCode is the tenancy context's port: the company code of a
	// legal entity of the tenant, ok = false for an id it has none of
	// (tenancy.CompanyCode). The configuration names companies by code,
	// a pick list's query by legal entity.
	CompanyCode func(ctx context.Context, id uuid.UUID) (code string, ok bool, err error)
}

// CodeList is one kind the configuration serves: its provider, and
// whether its list is kept per company.
type CodeList struct {
	Provider     lookup.Provider
	NeedsCompany bool
}

// companyLists are the kinds kept per company, each read from the
// company's own section.
var companyLists = map[string]func(c *config.Config, co *config.Company) []lookup.Entry{
	"tax_code":        func(_ *config.Config, co *config.Company) []lookup.Entry { return taxCodes(co, "") },
	"input_tax_code":  func(_ *config.Config, co *config.Company) []lookup.Entry { return taxCodes(co, config.TaxInput) },
	"output_tax_code": func(_ *config.Config, co *config.Company) []lookup.Entry { return taxCodes(co, config.TaxOutput) },
	"tax_jurisdiction": func(_ *config.Config, co *config.Company) []lookup.Entry {
		return taxJurisdictions(co)
	},
	"expense_type": func(_ *config.Config, co *config.Company) []lookup.Entry {
		return entries(co.ExpenseTypes, func(t config.ExpenseType) lookup.Entry { return lookup.Entry{Code: t.Code, Name: t.Name} })
	},
	"payment_method": func(_ *config.Config, co *config.Company) []lookup.Entry {
		return entries(co.PaymentMethods, func(m config.PaymentMethod) lookup.Entry { return lookup.Entry{Code: m.Code, Name: m.Description} })
	},
	"internal_order_type": func(_ *config.Config, co *config.Company) []lookup.Entry {
		return entries(co.InternalOrderTypes, func(t config.InternalOrderType) lookup.Entry { return lookup.Entry{Code: t.Code, Name: t.Name} })
	},
	"valuation_class": func(_ *config.Config, co *config.Company) []lookup.Entry {
		return entries(co.AccountDetermination.Inventory, func(a config.InventoryAccounts) lookup.Entry {
			return lookup.Entry{Code: a.ValuationClass, Name: a.ValuationClass}
		})
	},
	"journal_document_type": journalDocumentTypes,
}

// tenantLists are the kinds the tenant keeps once for all its companies.
var tenantLists = map[string]func(c *config.Config) []lookup.Entry{
	"payment_term": func(c *config.Config) []lookup.Entry {
		return entries(c.PaymentTerms, func(t config.PaymentTerm) lookup.Entry { return lookup.Entry{Code: t.Key, Name: t.Description} })
	},
	"cost_center_category": func(c *config.Config) []lookup.Entry {
		return entries(c.Controlling.CostCenterCategories, func(k config.CostCenterCategory) lookup.Entry { return lookup.Entry{Code: k.Code, Name: k.Name} })
	},
	"liquidity_item": func(c *config.Config) []lookup.Entry {
		return entries(c.Cash.LiquidityItems, func(i config.LiquidityItem) lookup.Entry { return lookup.Entry{Code: i.Code, Name: i.Name} })
	},
	"material_group": func(c *config.Config) []lookup.Entry {
		return entries(c.Materials.MaterialGroups, func(g config.MaterialGroup) lookup.Entry { return lookup.Entry{Code: g.Code, Name: g.Name} })
	},
	"plant_status": func(c *config.Config) []lookup.Entry {
		return entries(c.Materials.PlantStatuses, func(s config.PlantStatus) lookup.Entry { return lookup.Entry{Code: s.Code, Name: s.Description} })
	},
	"price_group": func(c *config.Config) []lookup.Entry {
		return entries(c.Pricing.PriceGroups, func(g config.PriceGroup) lookup.Entry { return lookup.Entry{Code: g.Code, Name: g.Name} })
	},
	"condition_type": func(c *config.Config) []lookup.Entry {
		return entries(c.Pricing.ConditionTypes, func(t config.ConditionType) lookup.Entry { return lookup.Entry{Code: t.Code, Name: t.Name} })
	},
	"delivery_block": func(c *config.Config) []lookup.Entry {
		return entries(c.Sales.DeliveryBlocks, func(b config.DeliveryBlock) lookup.Entry { return lookup.Entry{Code: b.Code, Name: b.Description} })
	},
	// The outcomes a tenant configuring none has (config.DefaultContactOutcomes) are listed as its own.
	"contact_outcome": func(c *config.Config) []lookup.Entry {
		return entries(c.Collections.Outcomes(), func(o config.ContactOutcome) lookup.Entry {
			return lookup.Entry{Code: o.Code, Name: o.Name, Inactive: o.Retired()}
		})
	},
	"movement_reason": movementReasons,
	// The classes are the tenant's: a company uses those it has accounts
	// for, and its asset history sheet still shows a class it has since
	// dropped, so the list is not narrowed by one.
	"asset_class": func(c *config.Config) []lookup.Entry {
		return entries(c.AssetClasses, func(a config.AssetClass) lookup.Entry { return lookup.Entry{Code: a.Code, Name: a.Name} })
	},
	// One group chart serves every consolidation group of the tenant
	// (ADR-0059 §3), so no group narrows it.
	"group_account": func(c *config.Config) []lookup.Entry {
		return entries(c.Consolidation.Accounts, func(a config.GroupAccount) lookup.Entry { return lookup.Entry{Code: a.Number, Name: a.Name} })
	},
	"shortfall_reason": func(c *config.Config) []lookup.Entry {
		return entries(c.Shipping.ShortfallReasons, func(r config.ShortfallReason) lookup.Entry {
			return lookup.Entry{Code: r.Code, Name: r.Description, Inactive: r.Retired()}
		})
	},
}

// Kinds are the pick lists the configuration serves, by kind, for the
// composition root to register (lookups.Registry).
func (l CodeLists) Kinds() map[string]CodeList {
	out := make(map[string]CodeList, len(companyLists)+len(tenantLists))
	for kind, list := range companyLists {
		out[kind] = CodeList{Provider: l.ofCompany(kind, list), NeedsCompany: true}
	}
	for kind, list := range tenantLists {
		out[kind] = CodeList{Provider: ofTenant(list)}
	}
	return out
}

// ofTenant reads a tenant-wide list from the active configuration; the
// query's company changes nothing.
func ofTenant(list func(*config.Config) []lookup.Entry) lookup.Provider {
	return func(ctx context.Context, q lookup.Query) ([]lookup.Entry, error) {
		c, _, err := Settings{}.Document(ctx)
		if err != nil {
			return nil, err
		}
		return lookup.Page(list(c), q), nil
	}
}

// ofCompany reads a list of the query's company from the active
// configuration. A legal entity the configuration has no company for
// (one created since the version was activated) has an empty list; a
// query naming none, which the operation refuses before it asks, is an
// error here.
func (l CodeLists) ofCompany(kind string, list func(*config.Config, *config.Company) []lookup.Entry) lookup.Provider {
	return func(ctx context.Context, q lookup.Query) ([]lookup.Entry, error) {
		id, err := uuid.Parse(q.Company)
		if err != nil {
			return nil, fmt.Errorf("configuration: pick list %s: company %q: %w", kind, q.Company, err)
		}
		c, _, err := Settings{}.Document(ctx)
		if err != nil {
			return nil, err
		}
		code, ok, err := l.CompanyCode(ctx, id)
		if err != nil {
			return nil, fmt.Errorf("configuration: pick list %s: company code of %s: %w", kind, id, err)
		}
		co := c.Company(code)
		if !ok || co == nil {
			return []lookup.Entry{}, nil
		}
		return lookup.Page(list(c, co), q), nil
	}
}

// entries shows each element of a section as a pick list entry.
func entries[T any](section []T, entry func(T) lookup.Entry) []lookup.Entry {
	out := make([]lookup.Entry, len(section))
	for i, s := range section {
		out[i] = entry(s)
	}
	return out
}

// taxCodes are the company's tax codes of the direction, all of them for
// "": a purchase names an input code, a sale an output one.
func taxCodes(co *config.Company, direction string) []lookup.Entry {
	var out []lookup.Entry
	for _, t := range co.TaxCodes {
		if direction == "" || t.DirectionOrInput() == direction {
			out = append(out, lookup.Entry{Code: t.Code, Name: t.Description})
		}
	}
	return out
}

// taxJurisdictions are the jurisdictions the company's tax codes levy:
// each component's own (CA, CA-BC) and the subdivisions a component
// levying its lines' subdivision accepts (AE-DU), each once. They are
// what a line's jurisdiction is checked against (ledger, ADR-0049 §7),
// as the company's country pack gave them or the tenant changed them.
// The configuration names none, so an entry's name is its code.
func taxJurisdictions(co *config.Company) []lookup.Entry {
	var out []lookup.Entry
	seen := map[string]bool{"": true} // a component of the code's country names none
	for _, t := range co.TaxCodes {
		for _, part := range t.Parts() {
			for _, j := range append([]string{part.Jurisdiction}, part.Subdivisions...) {
				if !seen[j] {
					seen[j] = true
					out = append(out, lookup.Entry{Code: j, Name: j})
				}
			}
		}
	}
	return out
}

// journalPrefix starts the document type of a number range that numbers
// journal entries: journal_sa numbers the entries of document type SA
// (ledger, journal.go).
const journalPrefix = "journal_"

// journalTypeRe is a journal entry's document type as the contract takes
// it (JournalEntryCreate.document_type).
var journalTypeRe = regexp.MustCompile(`^[A-Z0-9]{2}$`)

// journalDocumentTypes are the document types a journal entry of the
// company may have: those one of its number ranges numbers, in any fiscal
// year, each once. A type has no name of its own, so its code is shown.
// A range's document type is any lower-case text, of any length; one
// whose tail is no document type an entry can carry (journal_ alone,
// journal_accruals) numbers nothing an entry is posted with and is no
// choice, so it is left out and the entry's code keeps its bound.
func journalDocumentTypes(c *config.Config, co *config.Company) []lookup.Entry {
	var out []lookup.Entry
	seen := map[string]bool{}
	for _, r := range c.NumberRanges {
		t, journal := strings.CutPrefix(r.DocumentType, journalPrefix)
		if t = strings.ToUpper(t); r.Company == co.Code && journal && journalTypeRe.MatchString(t) && !seen[t] {
			seen[t] = true
			out = append(out, lookup.Entry{Code: t, Name: t})
		}
	}
	return out
}

// movementReasons are the reasons of every movement type, a count's
// difference types among them, each code once: a code several movement
// types share is listed with the description of the first type that has
// it, as a pick list's query names no movement type.
func movementReasons(c *config.Config) []lookup.Entry {
	var out []lookup.Entry
	seen := map[string]bool{}
	for _, t := range c.Inventory.MovementTypes {
		for _, r := range t.Reasons {
			if !seen[r.Code] {
				seen[r.Code] = true
				out = append(out, lookup.Entry{Code: r.Code, Name: r.Description})
			}
		}
	}
	return out
}

// LookupNumberRangeTypes is the document types number ranges exist for,
// each once whatever the fiscal year: those of the company asked for, or
// of every company the caller may act in, read from the ranges
// themselves as listNumberRanges reads them, so the list is what that
// operation's filter finds. A document type has no name, so its code is
// shown. A type the filter cannot name (the table allows a digit, the
// operation's parameter none) or past an entry's 100 characters is left
// out: it could not be chosen.
func LookupNumberRangeTypes(ctx context.Context, q lookup.Query) ([]lookup.Entry, error) {
	return lookup.Rows(ctx, q, lookup.Select{Kind: "number range document types", Company: lookup.CompanyOptional,
		SQL: `SELECT DISTINCT '', n.document_type, n.document_type, false FROM config.number_range n
			WHERE ($1 OR n.legal_entity_id = ANY($2)) AND ($3::uuid IS NULL OR n.legal_entity_id = $3)
				AND n.document_type ~ '^[a-z_]{1,100}$' AND lower(n.document_type) LIKE lower($4)`})
}
