package analytics

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/apitools"
	"github.com/mustie7iy/agentic-erp/internal/money"
)

// Source builds the fact tables from the platform's data as the public API
// returns it to one principal, so company access, permissions and masking
// are the API's: a person sees in analytics exactly what they may read.
// Read models behind an analytics API replace it at scale.
type Source struct {
	API *apitools.Client
	// Datasets are the fact tables to build (gl_lines, po_lines,
	// ap_invoices, spend_lines, sales_lines, open_orders, plan_lines,
	// stock_values, stock_quantities, stock_movement_values,
	// stock_movement_quantities): a query needs only its metrics', and
	// reads nothing it does not need, so a permission another fact type
	// needs does not refuse it. Nil builds every one.
	Datasets []string
	// Cash reads the cash actuals' shares, the snapshots' lines and the
	// accuracy's cells as the caller (cash_actuals, cash_snapshots,
	// cash_accuracy); nil, as for a source that reads the API alone,
	// builds none of them.
	Cash Cash
	// Centers reads the centers and the standard hierarchies for the
	// journal's CenterDimensions (T56i2), which a query naming one needs
	// (NamesCenters): only then is ledger.cost_center.read required, so a
	// journal query naming no center's name or node is answered without
	// it.
	Centers bool
	// Groups reads the materials for the spend lines' material_group
	// (V219), which a query naming it needs (NamesMaterialGroups): only
	// then is materials.material.read required for the spend lines.
	Groups bool
}

// Permissions are those the reads of Facts need for the fact tables it
// builds: the names' first, then FactDatasets' in its order, which is not
// quite the order of the reads (Facts lists the plan categories, under
// controlling.plan.read, before the centers and any company's lists; a
// tracker leaf, review:batch99). The API refuses a read without its
// permission, and with it the whole answer. The store's answer is held to
// them too (store.Source.Requires), so that it names no account or vendor
// the database path could not read (ADR-0044).
func (s Source) Permissions() []string {
	out := []string{"tenancy.org.read"}
	if s.namesPartners() {
		out = append(out, "partner.supplier.read")
	}
	if s.namesAccounts() {
		out = append(out, "ledger.account.read")
	}
	if s.namesCenters() {
		out = append(out, "ledger.cost_center.read")
	}
	for _, d := range FactDatasets {
		// The cash actuals, forecast and accuracy are read with one
		// permission; the sales lines with two, the spend lines with four,
		// two of them the orders' and the invoices' own.
		if s.builds(d.Dataset) && !slices.Contains(out, d.Permission) {
			out = append(out, d.Permission)
		}
	}
	// The spend lines' material groups, when the query names them (V219).
	if s.Groups && s.builds(spendLines) && !slices.Contains(out, "materials.material.read") {
		out = append(out, "materials.material.read")
	}
	return out
}

// FactDataset is a fact table and the permission that reads it.
type FactDataset struct{ Dataset, Permission string }

// FactDatasets are the fact tables a metric reads, in the order Facts
// builds them, and the permission that reads each through the API: the
// endpoint refuses a query over one the caller does not read, and a
// governed model names no other (FromConfig). A table built from two of
// the API's lists is named once for each list's permission, in the order
// they are read: the sales lines are the confirmed orders' items and the
// posted billing documents' (T91a).
var FactDatasets = []FactDataset{
	{"gl_lines", "ledger.entry.read"}, {"po_lines", "procurement.order.read"}, {"ap_invoices", "payables.invoice.read"},
	{spendLines, "payables.invoice.read"}, {spendLines, "procurement.order.read"}, {spendLines, "procurement.contract.read"},
	{spendLines, "ledger.cost_center.read"}, {salesLines, "sales.order.read"}, {salesLines, "sales.billing.read"},
	// The open orders are the confirmed orders' items, judged by the
	// company's date (ADR-0044 As built, open orders), which
	// tenancy.org.read reads.
	{openOrders, "sales.order.read"},
	{cashActuals, "cash.forecast.read"}, {cashSnapshots, "cash.forecast.read"}, {cashAccuracy, "cash.forecast.read"},
	// The plans are read with their categories and lines' permission, and
	// dated by the company's fiscal periods (T56i3).
	{PlanLines, "controlling.plan.read"}, {PlanLines, "ledger.period.read"},
	// The stock is read from the valuations, after the materials' groups
	// (ADR-0044 As built, inventory metrics).
	{stockValues, "materials.material.read"}, {stockValues, "inventory.valuation.read"},
	{stockQuantities, "materials.material.read"}, {stockQuantities, "inventory.valuation.read"},
	// The stock's movements are read from the material documents, the
	// values also from the revaluations, after the materials (ADR-0044 As
	// built V549).
	{movementValues, "materials.material.read"}, {movementValues, "inventory.stock.read"}, {movementValues, "inventory.valuation.read"},
	{movementQuantities, "materials.material.read"}, {movementQuantities, "inventory.stock.read"},
}

// builds reports whether the source builds a fact table.
func (s Source) builds(dataset string) bool {
	return s.Datasets == nil || slices.Contains(s.Datasets, dataset)
}

// namesPartners reports whether a fact table it builds names business
// partners, suppliers or customers, which it reads from
// /v1/business-partners: the cash actuals name none, so a query of them
// alone needs no partner.supplier.read (product owner 2026-11-02: supplier
// names only with that permission). The sales lines name customers, whose
// names that list shows under the same permission: there is no customer
// read permission (ADR-0044, the query endpoint; As built T91a). The open
// orders name them too.
func (s Source) namesPartners() bool {
	return s.builds("gl_lines") || s.builds("po_lines") || s.builds("ap_invoices") || s.builds(spendLines) || s.builds(salesLines) ||
		s.builds(openOrders)
}

// namesCenters reports whether it reads the centers' names and nodes,
// for the journal's lines and the plans' alone.
func (s Source) namesCenters() bool {
	return s.Centers && (s.builds("gl_lines") || s.builds(PlanLines))
}

// namesAccounts reports whether a fact table it builds names accounts,
// which it reads from /v1/accounts.
func (s Source) namesAccounts() bool {
	return s.builds("gl_lines") || s.builds("po_lines") || s.builds(spendLines)
}

type amount struct {
	Amount, Currency string
}

// minor converts an API amount to minor units. The API writes an amount
// with exactly its currency's minor-unit digits from ref.currency
// (ADR-0005), so the digits are the currency's exponent: they are recorded
// in Facts.Exponents, and an amount whose digits disagree with an earlier
// one in the same currency is refused rather than rendered with either.
func (b *factBuilder) minor(a amount) (money.Minor, error) {
	decimals := 0
	if i := strings.IndexByte(a.Amount, '.'); i >= 0 {
		decimals = len(a.Amount) - i - 1
	}
	m, err := money.ParseDecimal(a.Amount, decimals)
	if err != nil {
		return 0, err
	}
	if exp, seen := b.f.Exponents[a.Currency]; seen && exp != decimals {
		return 0, fmt.Errorf("amount %s %s has %d decimals, other %s amounts %d", a.Amount, a.Currency, decimals, a.Currency, exp)
	}
	b.f.Exponents[a.Currency] = decimals
	return m, nil
}

type legalEntity struct {
	ID, Code      string
	LocalCurrency string `json:"local_currency"`
}

// ledgerOf is a ledger and the legal entities keeping it (ADR-0045).
type ledgerOf struct {
	ID             string   `json:"id"`
	IsLeading      bool     `json:"is_leading"`
	LegalEntityIDs []string `json:"legal_entity_ids"`
}

type account struct {
	ID, Number, Name   string
	AccountType        string `json:"account_type"`
	ReconciliationKind string `json:"reconciliation_kind"`
	Settings           []struct {
		LegalEntityID     string   `json:"legal_entity_id"`
		DeterminationKeys []string `json:"determination_keys"`
	} `json:"company_settings"`
}

// determination is the account determination keys that name the account
// in the legal entity, comma-separated in key order, or "none", as the
// extractor writes the accounts dataset's column.
func (a account) determination(legalEntity string) string {
	for _, s := range a.Settings {
		if s.LegalEntityID == legalEntity && len(s.DeterminationKeys) > 0 {
			return strings.Join(s.DeterminationKeys, ",")
		}
	}
	return "none"
}

type journalEntry struct {
	ID            string
	LedgerID      string `json:"ledger_id"`
	LeadingLedger bool   `json:"leading_ledger"`
	DocumentType  string `json:"document_type"`
	PostingDate   string `json:"posting_date"`
	Lines         []struct {
		LineNo    int    `json:"line_no"`
		AccountID string `json:"account_id"`
		AmountLC  amount `json:"amount_lc"`
		PartnerID string `json:"partner_id"`
		// TaxJurisdiction is the subdivision the line's tax is levied in
		// (a UAE sale's emirate, ADR-0049 §7); "" for a line without one.
		TaxJurisdiction string `json:"tax_jurisdiction"`
		// The line's cost center, profit center and segment by code
		// (ADR-0050 §5) and by id, which names them in the centers read
		// for CenterDimensions; "" for a line without one.
		CostCenterCode   string `json:"cost_center_code"`
		ProfitCenterCode string `json:"profit_center_code"`
		SegmentCode      string `json:"segment_code"`
		CostCenterID     string `json:"cost_center_id"`
		ProfitCenterID   string `json:"profit_center_id"`
		SegmentID        string `json:"segment_id"`
	}
}

type openItem struct {
	JournalEntryID string `json:"journal_entry_id"`
	LineNo         int    `json:"line_no"`
}

type partner struct {
	ID, Number, Name string
}

type order struct {
	ID         string
	SupplierID string `json:"supplier_id"`
	OrderDate  string `json:"order_date"`
	Items      []struct {
		Quantity  struct{ Value string }
		UnitPrice amount `json:"unit_price"`
		PriceUnit int64  `json:"price_unit"`
		AccountID string `json:"account_id"`
	}
}

type invoice struct {
	ID          string
	SupplierID  string `json:"supplier_id"`
	InvoiceDate string `json:"invoice_date"`
	Status      string
	Gross       amount `json:"gross_amount"`
}

// Facts reads the data of every legal entity the principal may see.
func (s Source) Facts(ctx context.Context, m *Model, asOf time.Time) (*Facts, error) {
	les, err := apitools.List[legalEntity](ctx, s.API, "/v1/legal-entities", nil)
	if err != nil {
		return nil, err
	}
	var partners []partner
	if s.namesPartners() {
		if partners, err = apitools.List[partner](ctx, s.API, "/v1/business-partners", nil); err != nil {
			return nil, err
		}
	}
	b := &factBuilder{
		f:          &Facts{Tables: map[string][]Fact{}, Companies: map[string]string{}, Exponents: map[string]int{}, Source: SourceDatabase, AsOf: asOf},
		startMonth: m.Calendar.FiscalYearStartMonth,
		vendors:    map[string]partner{},
		parallel:   map[string][]string{},
	}
	if err := s.readLedgers(ctx, b); err != nil {
		return nil, err
	}
	if err := s.readPlanCategories(ctx, b); err != nil {
		return nil, err
	}
	if s.namesCenters() {
		if b.centers, err = readCenters(ctx, s.API); err != nil {
			return nil, err
		}
		b.f.Centers = true
	}
	// Decided here, not by a company's read: with no company to read, the
	// spend lines are none and a query by material group answers empty.
	b.f.Groups = s.Groups && s.builds(spendLines)
	for _, p := range partners {
		b.vendors[p.ID] = p
	}
	for _, le := range les {
		if err := s.addEntity(ctx, b, le); err != nil {
			return nil, err
		}
	}
	// The valuations and the material documents are listed for every
	// company the caller may act in at once, after each company's other
	// reads, as FactDatasets orders their permissions.
	if err := s.addInventory(ctx, b); err != nil {
		return nil, err
	}
	return b.f, nil
}

// readLedgers records each legal entity's parallel ledgers, for the
// journal's lines alone.
func (s Source) readLedgers(ctx context.Context, b *factBuilder) error {
	if !s.builds("gl_lines") {
		return nil
	}
	ledgers, err := apitools.List[ledgerOf](ctx, s.API, "/v1/ledgers", nil)
	if err != nil {
		return err
	}
	for _, l := range ledgers {
		for _, le := range l.LegalEntityIDs {
			if !l.IsLeading {
				b.parallel[le] = append(b.parallel[le], l.ID)
			}
		}
	}
	return nil
}

// factBuilder accumulates the fact tables across legal entities.
type factBuilder struct {
	f          *Facts
	startMonth int
	vendors    map[string]partner
	// parallel is each legal entity's non-leading ledgers: the journal
	// list reads one ledger, the leading one by default (ADR-0045).
	parallel map[string][]string
	// centers names the journal lines' and plan lines' centers; nil when
	// not read.
	centers *centers
	// categories are the plan categories' codes by id, for the plans.
	categories map[string]string
	// materials are the materials by id, for the spend lines' groups
	// (V219) and the stock; nil until read (materialsOf).
	materials map[string]material
}

// calendar adds the date as the dimension named dateDim (a journal line's
// posting_date) and its fiscal year, month and quarter to dims, and
// advances DataThrough.
func (b *factBuilder) calendar(dims map[string]string, dateDim, date string) error {
	if err := b.fiscalDims(dims, date); err != nil {
		return err
	}
	dims[dateDim] = date
	b.f.DataThrough = max(b.f.DataThrough, date)
	return nil
}

// fiscalDims adds the date's fiscal year, month and quarter to dims.
func (b *factBuilder) fiscalDims(dims map[string]string, date string) error {
	fy, fm, err := fiscal(date, b.startMonth)
	if err != nil {
		return err
	}
	setFiscal(dims, fy, fm)
	return nil
}

// calendarOn is calendar of a day already read, which cannot fail.
func (b *factBuilder) calendarOn(dims map[string]string, dateDim string, day time.Time) {
	fy, fm := fiscalOf(day, b.startMonth)
	setFiscal(dims, fy, fm)
	dims[dateDim] = day.Format(time.DateOnly)
	b.f.DataThrough = max(b.f.DataThrough, dims[dateDim])
}

// setFiscal sets a fiscal year and month, and the month's quarter.
func setFiscal(dims map[string]string, fy, fm int) {
	dims["fiscal_year"] = strconv.Itoa(fy)
	dims["fiscal_month"] = strconv.Itoa(fm)
	dims["fiscal_quarter"] = strconv.Itoa((fm-1)/3 + 1)
}

// addEntity reads one legal entity's ledger, purchase orders, supplier
// invoices, spend and sales documents into the fact tables, those it
// builds.
func (s Source) addEntity(ctx context.Context, b *factBuilder, le legalEntity) error {
	b.f.Companies[le.Code] = le.LocalCurrency
	byLE := url.Values{"legal_entity_id": {le.ID}}
	chart := map[string]account{}
	if s.namesAccounts() {
		accounts, err := apitools.List[account](ctx, s.API, "/v1/accounts", byLE)
		if err != nil {
			return err
		}
		for _, a := range accounts {
			chart[a.ID] = a
		}
	}
	if err := s.addJournal(ctx, b, le, byLE, chart); err != nil {
		return err
	}
	if err := s.addOrders(ctx, b, le, byLE, chart); err != nil {
		return err
	}
	if s.builds("ap_invoices") {
		if err := s.addInvoices(ctx, b, le, byLE); err != nil {
			return err
		}
	}
	if err := s.addSpend(ctx, b, le, byLE, chart); err != nil {
		return err
	}
	if err := s.addSales(ctx, b, le); err != nil {
		return err
	}
	if err := s.addPlan(ctx, b, le, byLE); err != nil {
		return err
	}
	return s.addCash(ctx, b, le)
}

// addJournal adds one fact per journal line of each ledger the legal
// entity keeps to gl_lines, the leading ledger's and each parallel one's;
// a supplier line counts as cleared when it is no longer an open item.
func (s Source) addJournal(ctx context.Context, b *factBuilder, le legalEntity, byLE url.Values, chart map[string]account) error {
	if !s.builds("gl_lines") {
		return nil
	}
	open, err := apitools.List[openItem](ctx, s.API, "/v1/open-items", byLE)
	if err != nil {
		return err
	}
	isOpen := map[string]bool{}
	for _, o := range open {
		isOpen[o.JournalEntryID+"/"+strconv.Itoa(o.LineNo)] = true
	}
	for _, ledger := range append([]string{""}, b.parallel[le.ID]...) {
		q := url.Values{"legal_entity_id": byLE["legal_entity_id"]}
		if ledger != "" {
			q.Set("ledger_id", ledger)
		}
		entries, err := apitools.List[journalEntry](ctx, s.API, "/v1/journal-entries", q)
		if err != nil {
			return err
		}
		for _, je := range entries {
			if err := b.addEntry(le, je, chart, isOpen); err != nil {
				return err
			}
		}
	}
	return nil
}

func (b *factBuilder) addEntry(le legalEntity, je journalEntry, chart map[string]account, isOpen map[string]bool) error {
	for _, l := range je.Lines {
		a := chart[l.AccountID]
		recon := a.ReconciliationKind == "supplier"
		v := b.vendors[l.PartnerID]
		dims := map[string]string{"company": le.Code, "account": a.Number, "account_name": a.Name, "account_type": a.AccountType,
			"determination": a.determination(le.ID), "document_type": je.DocumentType, "vendor": v.Number, "vendor_name": v.Name, "vendor_recon": strconv.FormatBool(recon),
			"cleared": strconv.FormatBool(recon && !isOpen[je.ID+"/"+strconv.Itoa(l.LineNo)]), "tax_jurisdiction": l.TaxJurisdiction,
			"cost_center": l.CostCenterCode, "profit_center": l.ProfitCenterCode, "segment": l.SegmentCode,
			"cost_center_assigned": strconv.FormatBool(l.CostCenterCode != ""), "profit_center_assigned": strconv.FormatBool(l.ProfitCenterCode != "")}
		if b.centers != nil {
			b.centers.dims(dims, l.CostCenterID, l.ProfitCenterID, l.SegmentID)
		}
		amt, err := b.minor(l.AmountLC)
		if err == nil {
			err = b.calendar(dims, "posting_date", je.PostingDate)
		}
		if err != nil {
			return fmt.Errorf("journal entry %s: %w", je.ID, err)
		}
		b.f.Tables["gl_lines"] = append(b.f.Tables["gl_lines"], Fact{ID: je.ID, Dims: dims, Amount: amt, Currency: l.AmountLC.Currency,
			Ledger: je.LedgerID, Leading: je.LeadingLedger})
	}
	return nil
}

// addOrders adds one fact per purchase order item to po_lines, valued at
// quantity times unit price per price unit.
func (s Source) addOrders(ctx context.Context, b *factBuilder, le legalEntity, byLE url.Values, chart map[string]account) error {
	if !s.builds("po_lines") {
		return nil
	}
	orders, err := apitools.List[order](ctx, s.API, "/v1/purchase-orders", byLE)
	if err != nil {
		return err
	}
	for _, o := range orders {
		if err := b.addOrder(le, o, chart); err != nil {
			return err
		}
	}
	return nil
}

func (b *factBuilder) addOrder(le legalEntity, o order, chart map[string]account) error {
	v := b.vendors[o.SupplierID]
	for _, it := range o.Items {
		a := chart[it.AccountID]
		dims := map[string]string{"company": le.Code, "vendor": v.Number, "vendor_name": v.Name, "account": a.Number, "account_name": a.Name}
		price, err := b.minor(it.UnitPrice)
		var amount money.Minor
		if err == nil {
			// Extended from the decimal string, as procurement does: a
			// document quantity has up to six decimals.
			if amount, err = money.Scale(price, it.Quantity.Value, max(it.PriceUnit, 1)); err != nil {
				err = fmt.Errorf("quantity %s: %w", it.Quantity.Value, err)
			}
		}
		if err == nil {
			err = b.calendar(dims, "posting_date", o.OrderDate)
		}
		if err != nil {
			return fmt.Errorf("purchase order %s: %w", o.ID, err)
		}
		b.f.Tables["po_lines"] = append(b.f.Tables["po_lines"], Fact{ID: o.ID, Dims: dims, Amount: amount, Currency: it.UnitPrice.Currency})
	}
	return nil
}

// addInvoices adds one fact per supplier invoice to ap_invoices.
func (s Source) addInvoices(ctx context.Context, b *factBuilder, le legalEntity, byLE url.Values) error {
	invoices, err := apitools.List[invoice](ctx, s.API, "/v1/supplier-invoices", byLE)
	if err != nil {
		return err
	}
	for _, inv := range invoices {
		v := b.vendors[inv.SupplierID]
		dims := map[string]string{"company": le.Code, "vendor": v.Number, "vendor_name": v.Name, "invoice_status": inv.Status}
		gross, err := b.minor(inv.Gross)
		if err == nil {
			err = b.calendar(dims, "posting_date", inv.InvoiceDate)
		}
		if err != nil {
			return fmt.Errorf("invoice %s: %w", inv.ID, err)
		}
		b.f.Tables["ap_invoices"] = append(b.f.Tables["ap_invoices"], Fact{ID: inv.ID, Dims: dims, Amount: gross, Currency: inv.Gross.Currency})
	}
	return nil
}
