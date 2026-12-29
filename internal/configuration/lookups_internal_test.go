package configuration

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/lookup"
)

// codeListDocument is a configuration holding every section a pick list
// is read from, for two companies, so each list shows it reads its own
// company's and its own section's entries.
func codeListDocument() *config.Config {
	retired := false
	return &config.Config{
		Companies: []config.Company{
			{Code: "3000",
				TaxCodes: []config.TaxCode{
					{Code: "V1", Description: "GST 5%", Components: []config.TaxComponent{{Key: "gst", Jurisdiction: "CA"}, {Key: "pst", Jurisdiction: "CA-BC"}}},
					{Code: "A1", Description: "Output VAT", Direction: config.TaxOutput,
						Components: []config.TaxComponent{{Key: "vat", Jurisdiction: "AE", JurisdictionOnLine: true, Subdivisions: []string{"AE-DU", "AE-AZ"}}}},
					{Code: "V0", Description: "Zero rated", Direction: config.TaxInput, RatePercent: "0"},
					{Code: "A2", Description: "Output VAT, Dubai", Direction: config.TaxOutput, Components: []config.TaxComponent{{Key: "vat", Jurisdiction: "AE-DU"}}},
				},
				ExpenseTypes:         []config.ExpenseType{{Code: "TRAVEL", Name: "Travel", Account: "6000"}},
				PaymentMethods:       []config.PaymentMethod{{Code: "T", Description: "Bank transfer"}},
				InternalOrderTypes:   []config.InternalOrderType{{Code: "MKT", Name: "Marketing", NumberRange: "internal_order_mkt"}},
				AccountDetermination: config.AccountDetermination{Inventory: []config.InventoryAccounts{{ValuationClass: "3000", Stock: "1400"}}}},
			{Code: "4000",
				TaxCodes:     []config.TaxCode{{Code: "X9", Description: "Another company's"}},
				ExpenseTypes: []config.ExpenseType{{Code: "OTHER", Name: "Another company's"}}},
		},
		NumberRanges: []config.NumberRange{
			{Company: "3000", DocumentType: "journal_sa", FiscalYear: 2026}, {Company: "3000", DocumentType: "journal_sa", FiscalYear: 2027},
			{Company: "3000", DocumentType: "journal_dr", FiscalYear: 2026}, {Company: "3000", DocumentType: "supplier_invoice", FiscalYear: 2026},
			{Company: "4000", DocumentType: "journal_zz", FiscalYear: 2026},
			// No document type a journal entry can carry: not listed.
			{Company: "3000", DocumentType: "journal_", FiscalYear: 2026}, {Company: "3000", DocumentType: "journal_a_", FiscalYear: 2026},
			{Company: "3000", DocumentType: "journal_" + strings.Repeat("a", 101), FiscalYear: 2026},
		},
		PaymentTerms: []config.PaymentTerm{{Key: "NT30", Description: "Net 30 days", NetDays: 30}},
		AssetClasses: []config.AssetClass{{Code: "MACHINERY", Name: "Machinery"}, {Code: "VEHICLES", Name: "Vehicles"}},
		Consolidation: config.Consolidation{Accounts: []config.GroupAccount{{Number: "G1000", Name: "Cash and banks", Type: "asset"},
			{Number: "G3900", Name: "Currency translation", Type: "equity", Role: "cta"}}},
		Controlling: config.Controlling{CostCenterCategories: []config.CostCenterCategory{{Code: "PROD", Name: "Production"}}},
		Cash:        config.Cash{LiquidityItems: []config.LiquidityItem{{Code: "OPS_IN", Name: "Operating receipts", Direction: "inflow"}}},
		Materials: config.Materials{MaterialGroups: []config.MaterialGroup{{Code: "TOOLS", Name: "Tools"}},
			PlantStatuses: []config.PlantStatus{{Code: "01", Description: "Blocked for purchasing"}}},
		Pricing: config.Pricing{ConditionTypes: []config.ConditionType{{Code: "PR00", Name: "Price", Kind: "price"}},
			PriceGroups: []config.PriceGroup{{Code: "WHOLESALE", Name: "Wholesale"}}},
		Sales:       config.Sales{DeliveryBlocks: []config.DeliveryBlock{{Code: "CREDIT", Description: "Credit check"}}},
		Collections: config.Collections{ContactOutcomes: []config.ContactOutcome{{Code: "reached", Name: "Reached"}, {Code: "fax", Name: "Fax sent", Active: &retired}}},
		Inventory: config.Inventory{MovementTypes: []config.MovementTypeReasons{
			{MovementType: "551", Reasons: []config.MovementReason{{Code: "DAMAGE", Description: "Damaged"}, {Code: "THEFT", Description: "Stolen"}}},
			{MovementType: "702", Reasons: []config.MovementReason{{Code: "DAMAGE", Description: "Found damaged at the count"}, {Code: "MISCOUNT", Description: "Counted wrongly before"}}},
		}},
		Shipping: config.Shipping{ShortfallReasons: []config.ShortfallReason{{Code: "STOCK", Description: "Out of stock"}, {Code: "OLD", Description: "No longer used", Active: &retired}}},
	}
}

// shown is the entries as a test compares them: code=name, an inactive
// one marked, in the order the list gives them.
func shown(entries []lookup.Entry) string {
	out := make([]string, len(entries))
	for i, e := range entries {
		out[i] = e.Code + "=" + e.Name
		if e.Inactive {
			out[i] += " (inactive)"
		}
		if e.ID != "" {
			out[i] += " id " + e.ID
		}
	}
	return strings.Join(out, "; ")
}

// TestCodeLists: each kind lists the codes of its own section, of the
// company asked for where it is kept per company, with their names; a
// code without a name of its own is named by itself; a retired entry is
// flagged; a code several lists share is listed once.
func TestCodeLists(t *testing.T) {
	c := codeListDocument()
	want := map[string]string{
		"tax_code":              "V1=GST 5%; A1=Output VAT; V0=Zero rated; A2=Output VAT, Dubai",
		"input_tax_code":        "V1=GST 5%; V0=Zero rated",
		"output_tax_code":       "A1=Output VAT; A2=Output VAT, Dubai",
		"tax_jurisdiction":      "CA=CA; CA-BC=CA-BC; AE=AE; AE-DU=AE-DU; AE-AZ=AE-AZ",
		"expense_type":          "TRAVEL=Travel",
		"payment_method":        "T=Bank transfer",
		"internal_order_type":   "MKT=Marketing",
		"valuation_class":       "3000=3000",
		"journal_document_type": "SA=SA; DR=DR",
		"payment_term":          "NT30=Net 30 days",
		"cost_center_category":  "PROD=Production",
		"liquidity_item":        "OPS_IN=Operating receipts",
		"material_group":        "TOOLS=Tools",
		"plant_status":          "01=Blocked for purchasing",
		"price_group":           "WHOLESALE=Wholesale",
		"condition_type":        "PR00=Price",
		"delivery_block":        "CREDIT=Credit check",
		"contact_outcome":       "reached=Reached; fax=Fax sent (inactive)",
		"movement_reason":       "DAMAGE=Damaged; THEFT=Stolen; MISCOUNT=Counted wrongly before",
		"shortfall_reason":      "STOCK=Out of stock; OLD=No longer used (inactive)",
		"asset_class":           "MACHINERY=Machinery; VEHICLES=Vehicles",
		"group_account":         "G1000=Cash and banks; G3900=Currency translation",
	}
	got := map[string]string{}
	for kind, list := range companyLists {
		got[kind] = shown(list(c, c.Company("3000")))
	}
	for kind, list := range tenantLists {
		if _, twice := got[kind]; twice {
			t.Errorf("%s: got a list per company and one for the tenant, want one of them", kind)
		}
		got[kind] = shown(list(c))
	}
	for _, kind := range slices.Sorted(maps.Keys(want)) {
		t.Run(kind, func(t *testing.T) {
			if got[kind] != want[kind] {
				t.Errorf("entries: got %q, want %q", got[kind], want[kind])
			}
		})
	}
	if len(got) != len(want) {
		t.Errorf("kinds: got %v, want %v", slices.Sorted(maps.Keys(got)), slices.Sorted(maps.Keys(want)))
	}
}

// TestCodeListsEmpty: a configuration without a section lists nothing
// for it, but for the contact outcomes, whose defaults a tenant
// configuring none has.
func TestCodeListsEmpty(t *testing.T) {
	c := &config.Config{Companies: []config.Company{{Code: "3000"}}}
	for kind, list := range companyLists {
		if got := shown(list(c, c.Company("3000"))); got != "" {
			t.Errorf("%s: got %q, want no entry", kind, got)
		}
	}
	for kind, list := range tenantLists {
		want := ""
		if kind == "contact_outcome" {
			want = "reached=Reached; not_reached=Not reached; left_message=Message left"
		}
		if got := shown(list(c)); got != want {
			t.Errorf("%s: got %q, want %q", kind, got, want)
		}
	}
}

// TestCodeListKinds: every list is published as a kind, the lists of a
// company's section as kinds that need the company.
func TestCodeListKinds(t *testing.T) {
	kinds := CodeLists{}.Kinds()
	if got, want := len(kinds), len(companyLists)+len(tenantLists); got != want {
		t.Fatalf("kinds: got %d, want %d", got, want)
	}
	for kind, k := range kinds {
		_, perCompany := companyLists[kind]
		if k.NeedsCompany != perCompany {
			t.Errorf("%s needs a company: got %t, want %t", kind, k.NeedsCompany, perCompany)
		}
		if k.Provider == nil {
			t.Errorf("%s: got no provider, want one", kind)
		}
	}
}
