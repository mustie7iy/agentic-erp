package web

import (
	"cmp"
	"context"
	"encoding/json"
	"iter"
	"maps"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// Where each kind of pick list comes from (ADR-0087). A kind is one of
// the API's pick lists (GET /v1/lookups/{kind}: code and name only,
// searched by the start of either, by code), read as the signed-in
// person under the lookup's own two permissions and never under the full
// read of the records behind it, or a list the workspace ships
// (lookups_static.go: countries and languages, named in the person's
// language). lookupSources is the one table: a form's new kind is a row
// naming the API's kind.

// The lookup's permissions (ADR-0087 §3): permLookupCodes reads every
// kind, and a kind naming persons or trading partners asks
// permLookupParties besides.
const (
	permLookupCodes   = "lookup.code.read"
	permLookupParties = "lookup.party.read"
)

// lookupPageSize is how many entries a drop-down reads, the lookup's
// largest page: a list that long is no drop-down, so one that is longer
// is shown to there and the log says so.
const lookupPageSize = 500

// opPickList is the read behind every pick list of the API's
// (listLookupEntries), the one name a screen's inventory has for it:
// the lists a page's fields choose from, and the lookup that finds what
// was picked by its code for the id a form sends or a filter reads by.
// It is a lookup (Operation.Lookup), not one of the page's six reads
// (ADR-0052 §10): a form reads a list for each of its drop-downs, so
// the lists are counted as a send's lookups are, within the 40 calls
// TestScreensAgainstTheContract allows (ADR-0087 As built, batch 152).
// HiddenBy names the permission without which nothing of it is called.
var opPickList = Operation{ID: "listLookupEntries", HiddenBy: permLookupCodes, Lookup: true}

// lookupSource is a kind's source: the API's kind (kind), whether its
// entries name persons or trading partners (party) and whether the list
// is a company's (company); or the list the workspace ships (shipped).
// closed is a kind whose entries the API flags inactive for another
// reason than being retired, which a form still chooses: a fiscal year
// with no open period is the year a year-end close and a carry-forward
// are started for (ADR-0087 As built, batch 153). group is a kind kept
// per consolidation group, which the API refuses without the group's
// code (lookupQuery.group). numbers is a kind of periods whose field
// holds a period's number alone (3), which the API's list codes with
// its year (2026-03): its entries are the numbers, each once, so that a
// drop-down asked for again with another group is answered what its
// field holds (periodNumbers). country is a kind whose entries are of a
// country each, narrowed to the one a form's line names (ADR-0088).
type lookupSource struct {
	kind    string
	party   bool
	company bool
	closed  bool
	group   bool
	numbers bool
	country bool
	shipped func(context.Context) []ds.Entry
}

// readable reports whether the person may read the source: anyone a
// list the workspace ships, the holder of the lookup's permissions the
// API's.
func (l lookupSource) readable(m me) bool {
	if l.shipped != nil {
		return true
	}
	return m.may(permLookupCodes) && (!l.party || m.may(permLookupParties))
}

// lookupSources are the kinds' sources. An employee is whom an expense
// report names and pays, a business partner in the supplier role (the
// API's employee kind); an expense's tax code is an input tax code.
var lookupSources = map[string]lookupSource{
	ui.LookupCostCenter:      {kind: "cost_center", company: true},
	ui.LookupProfitCenter:    {kind: "profit_center", company: true},
	ui.LookupAccount:         {kind: "account", company: true},
	ui.LookupSupplier:        {kind: "supplier", party: true},
	ui.LookupCustomer:        {kind: "customer", party: true},
	ui.LookupEmployee:        {kind: "employee", party: true},
	ui.LookupMaterial:        {kind: "material"},
	ui.LookupUnit:            {kind: "unit_of_measure"},
	ui.LookupPlant:           {kind: "plant", company: true},
	ui.LookupStorageLocation: {kind: "storage_location", company: true},
	ui.LookupCurrency:        {kind: "currency"},
	ui.LookupTaxCode:         {kind: "tax_code", company: true},
	ui.LookupInputTaxCode:    {kind: "input_tax_code", company: true},
	ui.LookupExpenseType:     {kind: "expense_type", company: true},
	ui.LookupLiquidityItem:   {kind: "liquidity_item"},
	ui.LookupPaymentTerm:     {kind: "payment_term"},
	ui.LookupCountry:         {shipped: countries},
	ui.LookupLanguage:        {shipped: languages},

	// The receivables' and the collections' forms (lane lf3).
	ui.LookupOutputTaxCode:    {kind: "output_tax_code", company: true},
	ui.LookupTaxJurisdiction:  {kind: "tax_jurisdiction", company: true},
	ui.LookupPaymentMethod:    {kind: "payment_method", company: true},
	ui.LookupContactOutcome:   {kind: "contact_outcome"},
	ui.LookupCreditNoteReason: {kind: "credit_note_reason"},
	// The ledger and close screens' kinds (lookups_ledger.go). A partner
	// is any business partner, by number, whatever its role.
	ui.LookupFiscalYear:   {kind: "fiscal_year", company: true, closed: true},
	ui.LookupFiscalPeriod: {kind: "fiscal_period", company: true},
	ui.LookupDocumentType: {kind: "journal_document_type", company: true},
	ui.LookupSegment:      {kind: "segment"},
	ui.LookupPartner:      {kind: "business_partner", party: true},
	ui.LookupTaxAuthority: {kind: "tax_authority"},
	// The Stock and supply screens' kinds (lane lst, lookups_stock.go).
	ui.LookupMaterialGroup:   {kind: "material_group"},
	ui.LookupPlantStatus:     {kind: "plant_status"},
	ui.LookupValuationClass:  {kind: "valuation_class", company: true},
	ui.LookupMovementReason:  {kind: "movement_reason"},
	ui.LookupShortfallReason: {kind: "shortfall_reason"},
	// The purchasing screens' kinds (lane lp, ui/lookups_lp.go).
	ui.LookupPurchasingOrg: {kind: "purchasing_org", company: true},
	ui.LookupBatch:         {kind: "batch"},
	// The serial numbers a posting names, a field a number (lane lrep,
	// ui/lookups_lrep.go): the tenant's, narrowed by a company.
	ui.LookupSerialNumber: {kind: "serial_number"},
	// The sales screens' kinds (lane ls), each the tenant's.
	ui.LookupPriceGroup:    {kind: "price_group"},
	ui.LookupConditionType: {kind: "condition_type"},
	ui.LookupDeliveryBlock: {kind: "delivery_block"},
	// The Administration screens' kinds (lane la, ui/lookups_la.go), each
	// the tenant's.
	ui.LookupPermission:  {kind: "permission"},
	ui.LookupCompanyCode: {kind: "legal_entity"},
	ui.LookupAccessRole:  {kind: "role"},
	// The assets' and the analytics' screens' kinds (lane las,
	// ui/lookups_las.go): a company's fixed assets, the tenant's plan
	// categories (the agent runs' planning version too).
	ui.LookupFixedAsset:  {kind: "asset", company: true},
	ui.LookupPlanVersion: {kind: "plan_category"},
	// The Controlling screens' kinds (lane lc, ui/lookups_lc.go).
	ui.LookupInternalOrder:      {kind: "internal_order", company: true},
	ui.LookupInternalOrderType:  {kind: "internal_order_type", company: true},
	ui.LookupCostCenterCategory: {kind: "cost_center_category"},
	// The kinds of the fields that waited for one (lane lks,
	// ui/lookups_lks.go). An item key's and a number range type's list is
	// the tenant's, narrowed by a company where the form has one; a
	// group's years and periods are asked with the group's code.
	ui.LookupItemKey:         {kind: "item_key"},
	ui.LookupGroupYear:       {kind: "group_fiscal_year", group: true, closed: true},
	ui.LookupGroupPeriod:     {kind: "group_fiscal_period", group: true, numbers: true},
	ui.LookupGroupAccount:    {kind: "group_account"},
	ui.LookupMetric:          {kind: "analytics_metric"},
	ui.LookupAssetClass:      {kind: "asset_class"},
	ui.LookupNumberRangeType: {kind: "number_range_document_type"},
	ui.LookupTaxScheme:       {kind: "tax_number_scheme", country: true},
	ui.LookupModelAlias:      {kind: "model_alias"},
	// A material's language tags are the workspace's own list, as its
	// countries and languages are (lookups_static.go): the API takes any
	// well-formed tag, and its kind language_tag lists the tags in use
	// alone, which the screens do not read (ADR-0087 As built, batch 155).
	ui.LookupLanguageTag: {shipped: languageTags},
}

// lookupKinds are the kinds the table holds.
func lookupKinds() iter.Seq[string] { return maps.Keys(lookupSources) }

// lookupRead reads a kind's entries from the API's lookup, which
// searches and orders them itself: a search's first lookupMatches
// matches, or a drop-down's whole list, one page of lookupPageSize. An
// entry no longer chosen anew keeps its flag (ds.Entry.Inactive), by
// which a form's drop-down leaves it out and a filter's keeps it; a
// kind's that a form still chooses (closed) does not. read is false
// when the list could not be read, which the log says.
func (s *Server) lookupRead(ctx context.Context, src lookupSource, asked lookupQuery) (entries []ds.Entry, read bool) {
	params := gen.ListLookupEntriesParams{Kind: src.kind, PageSize: gen.NewOptInt32(lookupMatches)}
	if asked.company != uuid.Nil {
		params.LegalEntityID = gen.NewOptUUID(asked.company)
	}
	if src.group {
		params.GroupCode = gen.NewOptString(asked.group)
	}
	if src.country {
		setString(&params.CountryCode, asked.country)
	}
	if asked.prefix != "" {
		params.Q = gen.NewOptString(asked.prefix)
	}
	if asked.all {
		params.PageSize = gen.NewOptInt32(lookupPageSize)
	}
	res, err := s.API.ListLookupEntries(ctx, params)
	page, ok := res.(*gen.LookupEntryPage)
	if !ok {
		s.warnUnread(ctx, "web: a pick list could not be read", opPickList.ID, res, err)
		return nil, false
	}
	entries = make([]ds.Entry, 0, len(page.Items))
	for _, e := range page.Items {
		entries = append(entries, ds.Entry{Code: e.Code, Name: e.Name, Inactive: e.Inactive.Or(false) && !src.closed,
			Country: e.CountryCode.Or(""), Default: e.IsDefault.Or(false)})
	}
	if src.numbers {
		entries = periodNumbers(entries, "")
	}
	if asked.all && page.NextPageToken.Set {
		s.Log.WarnContext(ctx, "web: a pick list is longer than a drop-down shows", "kind", src.kind, "shown", len(entries))
	}
	return entries, true
}

// lookupLongestCode is the longest text the API's lookup searches by
// (its q): a longer one is the code of no entry.
const lookupLongestCode = 100

// A search picker is never a free-text box (product owner 2026-12-28):
// what its field holds is an entry of the list it offered, read again
// with the form's own company under the lookup's permissions, or the
// field says "Choose an entry from the list." and nothing is sent to the
// API. An entry no longer chosen anew (inactive) is refused the same way
// on a form; a filter still finds what exists by it. The rule is
// pickedEntry's, which every form's finder and check goes through.

// pickedEntry is the entry of the kind's list whose code is code, as
// the API's lookup or the list the workspace ships holds it; why says
// what the field shows when there is none: i18n.DSPickNotListed, or
// that the list could not be read. picks is false, nothing read, for a
// kind that has no list and for a person who may not read it, whose
// form takes what was typed as it did before (the typed fallback). The
// company narrows a company's list (uuid.Nil: the tenant's).
func (s *Server) pickedEntry(ctx context.Context, m me, kind string, company uuid.UUID, code string, filter bool) (e gen.LookupEntry, picks bool, why i18n.Key) {
	src, listed := lookupSources[kind]
	if !listed || !src.readable(m) {
		return gen.LookupEntry{}, false, ""
	}
	if n := utf8.RuneCountInString(code); n == 0 || n > lookupLongestCode {
		return gen.LookupEntry{}, true, i18n.DSPickNotListed
	}
	entries, why := s.pickedFrom(ctx, src, company, code)
	// The entry spelled exactly as the code decides: a list whose codes
	// keep their case (an item key, a role) can hold two that differ in
	// case alone, and the one chosen is the one sent, or refused when it
	// is no longer chosen anew, never answered by the other. Only without
	// one is the code the entry it names whatever its case, as a code
	// typed small always was.
	chosen := func(e gen.LookupEntry) bool { return filter || !e.Inactive.Or(false) }
	if i := slices.IndexFunc(entries, func(e gen.LookupEntry) bool { return e.Code == code }); i >= 0 {
		if chosen(entries[i]) {
			return entries[i], true, why
		}
		return gen.LookupEntry{}, true, cmp.Or(why, i18n.DSPickNotListed)
	}
	for _, e := range entries {
		if strings.EqualFold(e.Code, code) && chosen(e) {
			return e, true, why
		}
	}
	return gen.LookupEntry{}, true, cmp.Or(why, i18n.DSPickNotListed)
}

// pickedFrom are the entries a code may be one of: the API's, searched
// by the code, or the shipped list's; why is set when the API's list
// could not be read (refused or failed: logged).
func (s *Server) pickedFrom(ctx context.Context, src lookupSource, company uuid.UUID, code string) (entries []gen.LookupEntry, why i18n.Key) {
	if src.shipped != nil {
		for _, e := range src.shipped(ctx) {
			entries = append(entries, gen.LookupEntry{Code: e.Code, Name: e.Name})
		}
		return entries, ""
	}
	params := gen.ListLookupEntriesParams{Kind: src.kind, Q: gen.NewOptString(code), PageSize: gen.NewOptInt32(lookupPageSize)}
	if company != uuid.Nil {
		params.LegalEntityID = gen.NewOptUUID(company)
	}
	res, err := s.API.ListLookupEntries(ctx, params)
	page, ok := res.(*gen.LookupEntryPage)
	if !ok {
		return nil, s.lookupUnread(ctx, opPickList.ID, res, err)
	}
	return page.Items, ""
}

// pickedCode checks a search picker whose form sends the code itself:
// why is what the field says when the code is no entry of its list,
// "" when it is one, and for a person who may not read the list, whose
// code the API judges as before.
func (s *Server) pickedCode(ctx context.Context, m me, kind string, company uuid.UUID, code string, filter bool) (why i18n.Key) {
	_, _, why = s.pickedEntry(ctx, m, kind, company, code, filter)
	return why
}

// pickedFinder finds the entry of a kind by its code, for the id a form
// sends, through pickedEntry: a person offered a list under the
// lookup's permissions sends what they picked under the same
// permissions, whatever read of the records themselves their role
// lacks (ADR-0087, the permission trap). A code that is no entry of the
// list, or an entry without an id, is refused with pickedEntry's
// sentence: the finder never answers "unknown" with no reason. picks is
// false for a person who may not read the kind's list, whose form
// resolves the code it was typed with by the record's own read as
// before.
func (s *Server) pickedFinder(ctx context.Context, m me, kind string, company uuid.UUID) (find finder, picks bool) {
	return s.pickedBy(ctx, m, kind, company, false)
}

// pickedBy is pickedFinder, or for a filter the finder that finds an
// entry no longer chosen anew as well: what exists may still name it.
func (s *Server) pickedBy(ctx context.Context, m me, kind string, company uuid.UUID, filter bool) (find finder, picks bool) {
	if src := lookupSources[kind]; src.kind == "" || !src.readable(m) {
		return nil, false
	}
	return func(code string) (uuid.UUID, bool, i18n.Key) {
		if id, err := uuid.Parse(code); err == nil {
			why := s.pickedID(ctx, m, kind, company, id, filter)
			return id, why == "", why
		}
		e, _, why := s.pickedEntry(ctx, m, kind, company, code, filter)
		switch {
		case why != "":
			return uuid.Nil, false, why
		case !e.ID.Set:
			return uuid.Nil, false, i18n.DSPickNotListed
		}
		return e.ID.Value, true, ""
	}, true
}

// An id in a picker's field (product owner 2026-12-28: a picker is
// never a free-text box; ADR-0087 As built, batch 153). A form shows an
// id where it could not name what a document holds (an entry past the
// list's first page, or one the company's list no longer holds), and
// sends it back as it is. So an id is taken on a form only when the
// document the form changes names it (withHeld), or when it is the id
// of an entry of the kind's list, read with the form's company, that is
// still chosen anew; any other id is refused as a code of no entry is.
// A filter takes an id as it is: a link names what it filters by so,
// and a filter sends nothing.

// heldKey is the context's key of the ids a form's document names.
type heldKey struct{}

// anID finds the ids in a document's JSON.
var anID = regexp.MustCompile(`[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}`)

// withHeld is the context of a send that changes doc, the document as
// the API gave it (a pointer: the generated types encode as one): every id the document names is one its form may
// send back as it is (pickedID).
func withHeld(ctx context.Context, doc json.Marshaler) context.Context {
	raw, err := doc.MarshalJSON()
	if err != nil {
		return ctx // a document that does not encode names no id: its form's ids are held to the lists
	}
	held := map[uuid.UUID]bool{}
	for _, text := range anID.FindAll(raw, -1) {
		if id, err := uuid.ParseBytes(text); err == nil {
			held[id] = true
		}
	}
	return context.WithValue(ctx, heldKey{}, held)
}

// pickedID holds an id a picker's field was sent with to the picker's
// rule, for a person who reads the kind's list: "" for a filter's, for
// one the form's document names and for the id of an entry of the list
// still chosen anew (its first page, read with the form's company);
// else the picker's sentence.
func (s *Server) pickedID(ctx context.Context, m me, kind string, company, id uuid.UUID, filter bool) i18n.Key {
	if held, _ := ctx.Value(heldKey{}).(map[uuid.UUID]bool); filter || held[id] {
		return ""
	}
	if e, listed := s.pickedNames(ctx, m, kind, company)[id]; listed && !e.Inactive.Or(false) {
		return ""
	}
	return i18n.DSPickNotListed
}
