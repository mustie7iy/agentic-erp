package config

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"
)

// Tier is the risk class of a change; it decides who must approve it.
type Tier int

const (
	TierCosmetic       Tier = 1 // texts and descriptions
	TierOperational    Tier = 2 // routes, tolerances, terms
	TierPostingRelated Tier = 3 // account determination, tax, authorizations
	TierStructural     Tier = 4 // companies, currencies, chart of accounts
)

func (t Tier) String() string {
	switch t {
	case TierCosmetic:
		return "tier 1 (cosmetic)"
	case TierOperational:
		return "tier 2 (operational)"
	case TierPostingRelated:
		return "tier 3 (posting-relevant)"
	case TierStructural:
		return "tier 4 (structural)"
	}
	return "no change"
}

// Change is one setting that differs between two configurations.
type Change struct {
	Path string `json:"path"`
	Old  string `json:"old,omitempty"`
	New  string `json:"new,omitempty"`
	Tier Tier   `json:"tier"`
}

func (c Change) String() string {
	switch {
	case c.Old == "":
		return fmt.Sprintf("+ %s = %s", c.Path, c.New)
	case c.New == "":
		return fmt.Sprintf("- %s (was %s)", c.Path, c.Old)
	}
	return fmt.Sprintf("~ %s: %s -> %s", c.Path, c.Old, c.New)
}

// tierRules map path patterns to tiers; the first match wins. Paths use
// [key] for list items, matched here as [*]. Anything unmatched is treated
// as posting-relevant, the safe default.
var tierRules = []struct {
	pattern *regexp.Regexp
	tier    Tier
}{
	{rx(`^companies\[\*\]$`), TierStructural},
	{rx(`^companies\[\*\]\.(code|currency|fiscal_year_start_month)$`), TierStructural},
	{rx(`^companies\[\*\]\.chart_of_accounts\[\*\]\.name$`), TierCosmetic},
	{rx(`^companies\[\*\]\.ledgers`), TierStructural},
	// The zone moves which day is today for the company by up to a day:
	// what is late or stale in its cash position now, and the checks its
	// later slices date by it (T72n). Posting-relevant, so it is approved
	// as one and never takes effect unseen.
	{rx(`^companies\[\*\]\.time_zone$`), TierPostingRelated},
	// Flagging an account for revaluation changes what runs post (ADR-0042).
	{rx(`^companies\[\*\]\.chart_of_accounts\[\*\]\.revalue_foreign_currency$`), TierPostingRelated},
	// Which cost object an account's lines need, and the default cost
	// center, change what postings carry or refuse: tier 3, simulated
	// (ADR-0050 §4). Turning cost or profit center accounting on is
	// structural: from then on every year's P&L must be complete by center.
	{rx(`^companies\[\*\]\.chart_of_accounts\[\*\]\.cost_element$`), TierPostingRelated},
	// The mapping to the group chart decides what the consolidated
	// statements say: structural (ADR-0059 §3).
	{rx(`^companies\[\*\]\.chart_of_accounts\[\*\]\.group_account$`), TierStructural},
	{rx(`^companies\[\*\]\.(default_assignments|default_profit_center)`), TierPostingRelated},
	{rx(`^companies\[\*\]\.(cost_center_accounting|profit_center_accounting)$`), TierStructural},
	{rx(`^companies\[\*\]\.chart_of_accounts`), TierStructural},
	{rx(`^companies\[\*\]\.(name|country)$`), TierCosmetic},
	// The postal address posts nothing; it is where suppliers deliver
	// while no order item names another address (ADR-0054 As built), so
	// a change routes goods: operational, as routes are, never cosmetic.
	{rx(`^companies\[\*\]\.postal_address(\.|$)`), TierOperational},
	// The legal registration posts nothing either: e-invoices name it, as
	// they name the postal address (ADR-0061 As built A001).
	{rx(`^companies\[\*\]\.legal_registration(\.|$)`), TierOperational},
	{rx(`^companies\[\*\]\.tax_codes\[\*\]\.description$`), TierCosmetic},
	{rx(`^companies\[\*\]\.withholding_tax_codes\[\*\]\.description$`), TierCosmetic},
	{rx(`^companies\[\*\]\.payment_methods\[\*\]\.description$`), TierCosmetic},
	{rx(`^companies\[\*\]\.bank_statements\.posting_rules\[\*\]\.description$`), TierCosmetic},
	{rx(`^companies\[\*\]\.withholding_tax_codes`), TierPostingRelated},
	// A registration decides which returns a company files and for which
	// periods: financial, tier 3 (ADR-0049 §10).
	{rx(`^companies\[\*\]\.tax_registrations`), TierPostingRelated},
	// The rate type and rounding change what invoices post; documentary
	// requirements decide which input tax is flagged for the return
	// (ADR-0049 §6, §8): tier 3, as tax codes are.
	{rx(`^companies\[\*\]\.tax_settings`), TierPostingRelated},
	// Every other tax code setting, a dated rate included, decides what
	// postings and returns carry: tier 3 (ADR-0049 §3), as rates were.
	{rx(`^companies\[\*\]\.(account_determination|tax_codes|auto_post_limit|manual_entry_approval_limit|release_dual_limit|service_posting_limit|house_bank)`), TierPostingRelated},
	{rx(`^companies\[\*\]\.(invoice_tolerance|gr_over_delivery_percent|gr_under_delivery_percent)`), TierOperational},
	// The ABC shares decide which cycle counting indicators an analysis
	// proposes, which a person then applies; nothing is posted (S2c3).
	{rx(`^companies\[\*\]\.cycle_count_abc_shares`), TierOperational},
	// Confirming on a later date than asked for posts nothing: it decides
	// what new sales order confirmations promise and when (ADR-0082 As
	// built S2j3), as the ABC shares decide what an analysis proposes.
	{rx(`^companies\[\*\]\.availability(\.|$)`), TierOperational},
	// The expiry check posts nothing: it decides which batches a goods
	// issue may take (ADR-0082 As built S2f3), as later confirmation
	// decides what an order promises.
	{rx(`^companies\[\*\]\.batches(\.|$)`), TierOperational},
	// A payment tolerance decides what an incoming payment writes off to
	// the profit and loss account (T75f): tier 3, as the accounts it posts
	// to are.
	{rx(`^companies\[\*\]\.receivables\.payment_tolerance`), TierPostingRelated},
	// A payment-difference reason decides what is written off to profit
	// and loss and where (T75o), as the tolerance does.
	{rx(`^companies\[\*\]\.receivables\.payment_difference_reasons`), TierPostingRelated},
	{rx(`^(ledgers|ledger_groups)\[\*\]\.name$`), TierCosmetic},
	{rx(`^ledgers`), TierStructural},
	// A group decides which ledgers a posting naming it reaches (T52b).
	{rx(`^ledger_groups`), TierPostingRelated},
	{rx(`^payment_terms\[\*\]\.description$`), TierCosmetic},
	// Discounts change what payments post (cash discount and tax).
	{rx(`^payment_terms\[\*\]\.discounts`), TierPostingRelated},
	{rx(`^payment_terms`), TierOperational},
	{rx(`^purchasing\.`), TierOperational},
	{rx(`^payments\.bank_change_hold_days$`), TierOperational},
	{rx(`^payments\.`), TierPostingRelated},
	{rx(`^output\.`), TierOperational},
	// Number ranges need no approval: like SAP, which treats number range
	// intervals as current settings maintained directly in production.
	// Submission only lets new ranges and raised upper limits through, so
	// issued numbers stay valid.
	{rx(`^number_ranges`), TierCosmetic},
	// A rule refuses writes: tier 3, with :simulate evidence (ADR-0046).
	{rx(`^rules\.`), TierPostingRelated},
	// A metric's or dimension's words change no value; its definition
	// changes every report computing it, so it is simulated (Evidence)
	// and its owner approves it.
	{rx(`^analytics\.metrics\[\*\]\.(label|description|synonyms)`), TierCosmetic},
	{rx(`^analytics\.dimensions\[\*\]\.(label|description)$`), TierCosmetic},
	{rx(`^analytics(\.|$)`), TierOperational},
	// Which pack version a company adopted posts nothing itself; the
	// settings applying it changes carry their own tiers. It decides what
	// the next upgrade merges from, so it is not cosmetic (ADR-0048).
	{rx(`^packs`), TierOperational},
	// Holidays post nothing; they move what falls due on business days
	// (due dates, payment runs), as payment terms' days do (ADR-0048).
	{rx(`^calendars\[\*\]\.holidays\[\*\]\.name$`), TierCosmetic},
	{rx(`^calendars`), TierOperational},
	// A category's name changes nothing posted; what may be posted to its
	// cost centers and the locks they start with do (ADR-0050 §11: the
	// rules about centers are configuration at tier 3 or 4).
	{rx(`^controlling\.cost_center_categories\[\*\]\.name$`), TierCosmetic},
	// What the margin report counts as cost of sales posts nothing: it
	// changes what a report says (ADR-0075 §2), as a metric's definition
	// does.
	{rx(`^controlling\.margin_report(\[|$)`), TierOperational},
	// Which accounts' lines carry a profitability segment decides what is
	// written on every posted line, which is never rewritten (ADR-0075 As
	// built V158): posting-related, as the section's other rules are.
	{rx(`^controlling\.profitability_segments(\[|$)`), TierPostingRelated},
	{rx(`^controlling(\.|$)`), TierPostingRelated},
	// Cash settings post nothing (ADR-0051 §4): names and the hierarchy
	// are cosmetic; items, rules and a company's settings change how cash
	// is classified and forecast, as payment terms' days do.
	{rx(`^cash\.liquidity_items\[\*\]\.(name|parent)$`), TierCosmetic},
	{rx(`^cash\.planning_groups\[\*\]\.name$`), TierCosmetic},
	{rx(`^cash(\.|$)`), TierOperational},
	{rx(`^companies\[\*\]\.cash(\.|$)`), TierOperational},
	// A class's name is cosmetic; its terms and a company's asset accounts
	// decide what assets post (ADR-0057 §3). asset_reconciliation is the
	// chart's, structural, by the chart_of_accounts rule above.
	{rx(`^asset_classes\[\*\]\.name$`), TierCosmetic},
	{rx(`^asset_classes(\[|$)`), TierPostingRelated},
	{rx(`^companies\[\*\]\.asset_accounts`), TierPostingRelated},
	// A close task's name is cosmetic; the tasks, their checks, due days
	// and dependencies decide what a sign-off requires and post nothing
	// (ADR-0058 §3), and a year task's alike (ADR-0060 §8). A company's
	// weekend is its calendar's, operational by the calendars rule above.
	{rx(`^close\.(tasks|year_tasks)\[\*\]\.name$`), TierCosmetic},
	// A company's variance settings decide which rows of its variance
	// report need a comment before sign-off and post nothing (ADR-0058 §3).
	{rx(`^companies\[\*\]\.close\.variance(\.|$)`), TierOperational},
	// The account accruals are credited to decides what the parked entries
	// of accrual proposals post (ADR-0058 §3): posting-related.
	{rx(`^companies\[\*\]\.close\.accrual_account$`), TierPostingRelated},
	// Whether a close's signer must differ from its preparers is a
	// segregation of duties rule, an authorization: tier 3 (ADR-0058 As
	// built T64o), as the payment run's dual release limit is.
	{rx(`^companies\[\*\]\.close\.sign_off_separation$`), TierPostingRelated},
	{rx(`^close(\.|$)`), TierOperational},
	// Group reporting (ADR-0059 §3): names are cosmetic; the closing rate's
	// type and the eliminations' tolerances operational; the eliminations'
	// accounts and difference accounts posting-related; the group chart,
	// its roles and the groups with their members and net investment
	// designations structural, since they decide what the consolidated
	// statements say.
	{rx(`^consolidation\.(accounts|eliminations|groups)\[\*\]\.name$`), TierCosmetic},
	{rx(`^consolidation\.rate_type$`), TierOperational},
	{rx(`^consolidation\.eliminations\[\*\]\.tolerance$`), TierOperational},
	{rx(`^consolidation\.eliminations`), TierPostingRelated},
	{rx(`^consolidation(\.|$)`), TierStructural},
	// Where a year's result is carried decides what the next carry-forward
	// run carries (ADR-0060 §4): posting-relevant, applied from the next run.
	{rx(`^companies\[\*\]\.year_end(\.|$)`), TierPostingRelated},
	// Dunning levels post nothing: they decide which overdue items a
	// dunning run proposes and at which level (ADR-0065 §2), as payment
	// terms' days decide what is due.
	{rx(`^companies\[\*\]\.dunning(\.|$)`), TierOperational},
	// Retention rules post nothing, but they decide which fiscal years of
	// a kind are past retention, which archiving and erasure read, and an
	// erasure cannot be undone: tier 3, with two approvers (ADR-0079 §2,
	// product owner 2026-11-13).
	{rx(`^companies\[\*\]\.retention(\[|$)`), TierPostingRelated},
	// An expense type's name is a text; its code and account decide what
	// an expense report's lines post to (ADR-0074 §2): posting-related.
	{rx(`^companies\[\*\]\.expense_types\[\*\]\.name$`), TierCosmetic},
	{rx(`^companies\[\*\]\.expense_types(\[|$)`), TierPostingRelated},
	// An internal order type's name is a text; its code, number range and
	// numbering decide how a new order of the type is numbered and post
	// nothing (ADR-0064 As built T60q), as material types decide what a
	// new material may take.
	{rx(`^companies\[\*\]\.internal_order_types\[\*\]\.name$`), TierCosmetic},
	{rx(`^companies\[\*\]\.internal_order_types(\[|$)`), TierOperational},
	// Condition types and the pricing procedure post nothing: they decide
	// the net value new sales items take (ADR-0067 §11), as payment terms
	// decide what is due; so do price groups (§13). A type's and a group's
	// name is a text.
	{rx(`^pricing\.condition_types\[\*\]\.name$`), TierCosmetic},
	{rx(`^pricing\.price_groups\[\*\]\.name$`), TierCosmetic},
	{rx(`^pricing(\.|$)`), TierOperational},
	// Who approves a company's S&OP plan versions posts nothing: it routes
	// their approval, as purchasing's approval tiers route requisitions
	// (ADR-0084 As built S2n2).
	{rx(`^companies\[\*\]\.sop_approval(\.|$)`), TierOperational},
	// The material types and groups post nothing: they decide which a new
	// or changed material may take (ADR-0082 As built S1a4), as price
	// groups decide which a customer may be in. Their names are texts.
	{rx(`^materials\.(material_types|material_groups)\[\*\]\.name$`), TierCosmetic},
	// A plant status's description is a text; what it blocks refuses
	// documents, an operational setting as the lists (As built S1a5).
	{rx(`^materials\.plant_statuses\[\*\]\.description$`), TierCosmetic},
	{rx(`^materials(\.|$)`), TierOperational},
	// Movement reasons post nothing: they say why stock moved and which
	// movements must say it (ADR-0082 As built S1c2), as the pricing
	// procedure decides what new items take. A reason's description is a
	// text.
	{rx(`^inventory\.movement_types\[\*\]\.reasons\[\*\]\.description$`), TierCosmetic},
	{rx(`^inventory(\.|$)`), TierOperational},
	// Rejection reasons post nothing: they say why an order item's rest
	// is not delivered (ADR-0067 As built T78f), as movement reasons say
	// why stock moved. A reason's description is a text.
	{rx(`^sales\.rejection_reasons\[\*\]\.description$`), TierCosmetic},
	// Delivery blocks post nothing either: they keep an order from being
	// delivered until a person removes them (ADR-0067 As built V259). A
	// block's description is a text.
	{rx(`^sales\.delivery_blocks\[\*\]\.description$`), TierCosmetic},
	{rx(`^sales(\.|$)`), TierOperational},
	// Contact outcomes post nothing: they label a collector's contact
	// with a customer (ADR-0065 As built T76k), as rejection reasons say
	// why an item's rest is not delivered. An outcome's name is a text.
	{rx(`^collections\.contact_outcomes\[\*\]\.name$`), TierCosmetic},
	{rx(`^collections(\.|$)`), TierOperational},
	// Shortfall reasons post nothing: they say why a delivery was closed
	// short (ADR-0083 As built S2b8), as rejection reasons say why an
	// order item's rest is not delivered. A reason's description is a
	// text.
	{rx(`^shipping\.shortfall_reasons\[\*\]\.description$`), TierCosmetic},
	{rx(`^shipping(\.|$)`), TierOperational},
}

func rx(s string) *regexp.Regexp { return regexp.MustCompile(s) }

var keyRe = regexp.MustCompile(`\[[^\]]*\]`)

func classify(path string) Tier {
	generic := keyRe.ReplaceAllString(path, "[*]")
	for _, r := range tierRules {
		if r.pattern.MatchString(generic) {
			return r.tier
		}
	}
	return TierPostingRelated
}

// listKeys names the identity field of each list, so items are compared by
// identity instead of position. A list is found by its field name alone, so
// two lists of one name anywhere in the document share their key.
var listKeys = map[string]string{
	"companies": "code", "chart_of_accounts": "number", "tax_codes": "code", "withholding_tax_codes": "code",
	"tax_registrations": "code",
	// A tax code's components and each component's dated rates (T61a).
	"components": "key", "rates": "valid_from",
	"house_banks": "name", "payment_methods": "code", "ranking": "currency",
	// Keys are list names wherever the list is: "accounts" is today only
	// fx_valuation.accounts, and a list of that name elsewhere shares it.
	"accounts":      "account",
	"posting_rules": "transaction_code", "matching_rules": "kind",
	"payment_terms": "key", "ledgers": "code", "ledger_groups": "code",
	"number_ranges": "company,document_type,fiscal_year",
	// The analytics section's; a metric's own dimensions are names, listed
	// by position.
	"metrics": "name", "dimensions": "name",
	"packs":     "company",
	"calendars": "company",
	"holidays":  "date",
	// Cash (ADR-0051): items and groups by code; a company's value days by
	// bank and method, its credit lines by bank.
	"liquidity_items": "code", "planning_groups": "code",
	"value_days": "house_bank,method", "credit_lines": "house_bank",
	"cost_center_categories": "code", "default_assignments": "account",
	// The margin report's charts by chart (ADR-0075 §2); a chart's cost of
	// sales accounts are listed by position, and so are its account groups
	// (As built V163), since their order is the setting: a level adds up
	// the groups before it.
	"margin_report": "chart",
	// The profitability segments' charts by chart (ADR-0075 As built
	// V158); a chart's accounts are listed by position.
	"profitability_segments": "chart",
	// Asset classes by code, their terms by ledger, a company's asset
	// accounts by class (ADR-0057 §3).
	"asset_classes": "code", "terms": "ledger", "asset_accounts": "class",
	// The close template's tasks and year tasks by code (ADR-0058 §3,
	// ADR-0060 §8).
	"tasks": "code", "year_tasks": "code",
	// Group reporting (ADR-0059 §3): eliminations and groups by code, a
	// group's members by company; an elimination's accounts are numbers.
	"eliminations": "code", "groups": "code", "members": "company",
	// A group's net investment designations by what they designate.
	"net_investments": "company,account,partner",
	// A company's dunning levels by their number (ADR-0065 §2), and the
	// reasons of its former system's dunning block keys by key (A008).
	"levels": "level", "block_reasons": "code",
	// A company's dunning letters by level and language (V071).
	"letters": "level,language",
	// A company's retention rules by their document kind (ADR-0079 §2).
	"retention": "kind",
	// A company's expense types by code (ADR-0074 §2).
	"expense_types": "code",
	// A company's payment-difference reasons by code (ADR-0063 §6, T75o).
	"payment_difference_reasons": "code",
	// Condition types and customer price groups by code (ADR-0067 §11,
	// §13); the procedure's steps are listed by position, since their
	// order is the setting.
	"condition_types": "code",
	"price_groups":    "code",
	// Material types and groups by code (ADR-0082 As built S1a4).
	"material_types": "code", "material_groups": "code",
	// Plant statuses by code (As built S1a5).
	"plant_statuses": "code",
	// A company's internal order types by code (ADR-0064 As built T60q).
	"internal_order_types": "code",
	// Inventory's movement types by their type, a type's reasons by code
	// (ADR-0082 As built S1c2).
	"movement_types": "movement_type",
	"reasons":        "code",
	// Sales order items' rejection reasons by code (ADR-0067 As built
	// T78f).
	"rejection_reasons": "code",
	// Sales orders' delivery blocks by code (ADR-0067 As built V259).
	"delivery_blocks": "code",
	// Contacts' outcomes by code (ADR-0065 As built T76k).
	"contact_outcomes": "code",
	// Outbound deliveries' shortfall reasons by code (ADR-0083 As built
	// S2b8).
	"shortfall_reasons": "code",
}

// pathKeys override listKeys for a list at one path, where its name is
// another list's: the derivation's account rules by position, since the
// first covering rule wins and their order is a setting, and its planning
// group and posting rule rules by what they match.
var pathKeys = map[string]string{
	"cash.derivation.accounts":        "",
	"cash.derivation.planning_groups": "group",
	"cash.derivation.posting_rules":   "rule",
	// The group chart by number (ADR-0059 §3), not by the "account" key
	// fx_valuation.accounts has.
	"consolidation.accounts": "number",
}

// Diff lists every setting that differs from old to new, with its tier.
// A list item that was added or removed as a whole (a company, an account,
// a user) is reported once, at the item's path, with the highest tier of
// anything inside it.
//
// The error result is always nil today; it is kept for API stability.
func Diff(old, new *Config) ([]Change, error) {
	a, b := flatten(old), flatten(new)
	paths := map[string]bool{}
	for p := range a {
		paths[p] = true
	}
	for p := range b {
		paths[p] = true
	}
	var raw []Change
	for p := range paths {
		if a[p] != b[p] {
			raw = append(raw, Change{Path: p, Old: a[p], New: b[p], Tier: classify(p)})
		}
	}
	sort.Slice(raw, func(i, j int) bool { return raw[i].Path < raw[j].Path })

	var out []Change
	reported := map[string]bool{}
	for _, c := range raw {
		item := wholeItem(c.Path, a, b)
		if item == "" {
			out = append(out, c)
			continue
		}
		if reported[item] {
			continue
		}
		reported[item] = true
		ch := Change{Path: item, Tier: classify(item)}
		for _, other := range raw {
			if strings.HasPrefix(other.Path, item+".") || strings.HasPrefix(other.Path, item+"[") {
				ch.Tier = maxTier(ch.Tier, other.Tier)
			}
		}
		if hasPrefixKey(a, item) {
			ch.Old = "(removed)"
		} else {
			ch.New = "(added)"
		}
		out = append(out, ch)
	}
	return append(out, extensionChanges(old, new)...), nil
}

// wholeItem returns the outermost list item containing path that exists in
// only one of the two configurations, or "" if there is none.
func wholeItem(path string, a, b map[string]string) string {
	for i := 0; i < len(path); i++ {
		if path[i] != ']' || i == len(path)-1 {
			continue
		}
		item := path[:i+1]
		if hasPrefixKey(a, item) != hasPrefixKey(b, item) {
			return item
		}
	}
	return ""
}

// Holds reports whether the configuration has a setting at the path, as
// Diff names settings (companies[3000].tax_codes[GO5]): the path itself,
// or a list item or field with settings inside it. A list item is named
// by its list's key only, never by another of its values. Extensions,
// which Diff compares apart, are named by no path here.
func Holds(c *Config, path string) bool {
	return path != "" && hasPrefixKey(flatten(c), path)
}

// Setting is the value of the configuration's setting at the path, as
// Diff writes values (a number as its digits, a text as it is), and
// whether it has one: a path of a list item or a group of settings has
// none.
func Setting(c *Config, path string) (string, bool) {
	v, ok := flatten(c)[path]
	return v, ok
}

func hasPrefixKey(m map[string]string, item string) bool {
	for k := range m {
		if k == item || strings.HasPrefix(k, item+".") || strings.HasPrefix(k, item+"[") {
			return true
		}
	}
	return false
}

func maxTier(a, b Tier) Tier {
	if a > b {
		return a
	}
	return b
}

// MaxTier is the tier of a change set: its riskiest change.
func MaxTier(changes []Change) Tier {
	t := Tier(0)
	for _, c := range changes {
		t = maxTier(t, c.Tier)
	}
	return t
}

// flatten renders a configuration as path -> value. Config contains only
// JSON-safe types, so the round trip through JSON cannot fail.
func flatten(c *Config) map[string]string {
	out := map[string]string{}
	if c == nil {
		return out
	}
	flat := *c
	flat.Extensions = nil // compared field by field by extensionChanges
	b, _ := json.Marshal(flat)
	var v any
	_ = json.Unmarshal(b, &v)
	walk("", "", v, out)
	return out
}

func walk(path, field string, v any, out map[string]string) {
	switch x := v.(type) {
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, k := range keys {
			p := k
			if path != "" {
				p = path + "." + k
			}
			walk(p, k, x[k], out)
		}
	case []any:
		key, ok := pathKeys[path]
		if !ok {
			key = listKeys[field]
		}
		for i, item := range x {
			id := itemID(key, i, item)
			walk(fmt.Sprintf("%s[%s]", path, id), "", item, out)
		}
	case nil:
	default:
		out[path] = fmt.Sprint(x)
	}
}

// itemID is a list item's identity: the fields key names of an object, a
// code itself in a list of codes (a company's ledgers), else its position.
func itemID(key string, i int, item any) string {
	if s, ok := item.(string); ok && key != "" {
		return s
	}
	m, ok := item.(map[string]any)
	if !ok || key == "" {
		return fmt.Sprint(i)
	}
	var parts []string
	for _, k := range strings.Split(key, ",") {
		parts = append(parts, fmt.Sprint(m[k]))
	}
	return strings.Join(parts, "/")
}
