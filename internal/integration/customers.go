package integration

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/partner"
	"github.com/mustie7iy/agentic-erp/internal/platform/fieldcrypt"
	"github.com/mustie7iy/agentic-erp/internal/sap"
)

// The customer master's migration (V235; ADR-0063 As built V235): SAP's
// customers (KNA1) set up in the scope's company codes (KNB1) become the
// partner context's customers, their sales area data in those companies
// (KNVV, by the sales organization's company code, TVKO) sales' customer
// sales data, each customer kept by its SAP key as the external reference
// KNA1/<KUNNR>. A customer that is a vendor too (KNA1-LIFNR) joins the
// supplier the vendor is as one partner with both roles. What the platform
// cannot hold of a customer is no error of the run: a customer it cannot
// set up is held back with its reasons, a warning, and the rest loads; a
// value it has no place for (a contact person, a partner function, a
// block other than the posting block, ...) is reported as a warning naming
// the record, and the customer loads without it. The reconciliation leaves
// held-back customers out on SAP's side, as it leaves out held-back
// materials.

// customerRole is the partner role a migrated customer plays.
const customerRole = "customer"

// languageKey is a partner's language: two lower-case letters.
var languageKey = regexp.MustCompile(`^[a-z]{2}$`)

// sapCustomer is a customer the load takes over, planned from the extract
// (customersOf).
type sapCustomer struct {
	kunnr string
	// vendor is the vendor (LIFNR, as KNA1 names it) whose supplier the
	// customer joins, "" when it becomes a partner of its own (np).
	vendor string
	np     partner.NewPartner
	// codes are the company codes it is set up in, in order, with their
	// company data (companies) and their sales data: a price group, nil
	// for none, per company code it takes sales data in.
	codes     []string
	companies []partner.CustomerCompanyInput
	sales     map[string]*string
	// limits and blocks are the credit limit and the dunning block's
	// reason it takes over, by company code (A008, customercredit.go).
	limits map[string]plannedLimit
	blocks map[string]string
	// functions are the partner functions its sales data take over, by
	// company code, from the sales areas its sales data keep (areas;
	// V230, customerfunctions.go).
	functions map[string]plannedFunctions
	areas     map[string]bool
}

// customerPlan carries the extract's customer master indexed by customer,
// and collects the plan's customers and issues in the order the report
// shows them.
type customerPlan struct {
	e         *sap.Extract
	t         target
	addresses addresses
	vendors   map[string]sap.LFA1   // the extract's vendors by LIFNR
	sales     map[string]string     // sales organization -> company code (TVKO)
	knb1      map[string][]sap.KNB1 // by customer, by company code
	knvv      map[string][]sap.KNVV // by customer, by sales area
	banks     map[string]sap.KNBK   // the account each customer loads with (sap.LoadedCustomerBanks)
	bankCount map[string]int        // the accounts each customer has
	mails     map[string]int        // e-mail addresses (ADR6) per central address
	// knkk and knb5 are the credit data and dunning data by customer, and
	// areaCurrency each credit control area's currency (T014; A008).
	knkk         map[string][]sap.KNKK
	knb5         map[string][]sap.KNB5
	areaCurrency map[string]string
	// joinedBy is the customer whose data each vendor's supplier takes:
	// one an earlier run joined (target.customers) or this plan's.
	joinedBy  map[string]string
	issues    []Issue
	customers []sapCustomer
}

func (cp *customerPlan) add(sev, table, key, format string, args ...any) {
	cp.issues = append(cp.issues, Issue{Severity: sev, Table: table, Key: key, Message: fmt.Sprintf(format, args...)})
}

// customersOf are the extract's customers the load takes over and the
// issues it finds: errors for rows listed twice or naming a customer,
// company or sales organization the extract does not have, which refuse
// the run; warnings for a customer flagged for deletion, one held back
// with its reasons, and each value a loaded customer has that the platform
// does not hold.
func customersOf(e *sap.Extract, t target) ([]sapCustomer, []Issue) {
	cp := &customerPlan{e: e, t: t, addresses: addressesOf(e), vendors: map[string]sap.LFA1{}, sales: map[string]string{},
		knb1: map[string][]sap.KNB1{}, knvv: map[string][]sap.KNVV{}, mails: map[string]int{}, joinedBy: map[string]string{}}
	for _, v := range e.LFA1 {
		cp.vendors[v.LIFNR] = v
	}
	for _, r := range e.TVKO {
		cp.sales[r.VKORG] = r.BUKRS
	}
	for kunnr, lifnr := range t.customers {
		if lifnr != "" {
			cp.joinedBy[lifnr] = kunnr
		}
	}
	for _, r := range e.ADR6 {
		cp.mails[r.ADDRNUMBER]++
	}
	cp.banks, cp.bankCount = sap.LoadedCustomerBanks(e)
	rows := slices.SortedFunc(slices.Values(e.KNA1), func(a, b sap.KNA1) int { return cmp.Compare(a.KUNNR, b.KUNNR) })
	known := map[string]bool{}
	for i, r := range rows {
		if i > 0 && rows[i-1].KUNNR == r.KUNNR {
			cp.add(SevError, "KNA1", r.KUNNR, "the customer is listed twice")
		}
		known[r.KUNNR] = true
	}
	cp.index(known)
	cp.indexCredit(known)
	for i, r := range rows {
		if i == 0 || rows[i-1].KUNNR != r.KUNNR {
			cp.customer(r)
		}
	}
	cp.planFunctions()
	return cp.customers, cp.issues
}

// index indexes the company and sales area data by customer, refusing a
// row of a customer not in KNA1, one listed twice and sales area data of
// a sales organization TVKO does not assign to a company code; and the
// rows of the other tables naming a customer not in KNA1.
func (cp *customerPlan) index(known map[string]bool) {
	seen := map[string]bool{}
	row := func(table, kunnr, key string) bool {
		switch {
		case !known[kunnr]:
			cp.add(SevError, table, key, "customer %s is not in KNA1", kunnr)
		case seen[table+"/"+key]:
			cp.add(SevError, table, key, "the row is listed twice")
		default:
			seen[table+"/"+key] = true
			return true
		}
		return false
	}
	for _, r := range cp.e.KNB1 {
		if row("KNB1", r.KUNNR, r.KUNNR+"/"+r.BUKRS) {
			cp.knb1[r.KUNNR] = append(cp.knb1[r.KUNNR], r)
		}
	}
	for _, r := range cp.e.KNVV {
		key := r.KUNNR + "/" + r.Area()
		if _, ok := cp.sales[r.VKORG]; !ok {
			cp.add(SevError, "KNVV", key, "sales organization %s is not in TVKO, which assigns it its company code", r.VKORG)
		} else if row("KNVV", r.KUNNR, key) {
			cp.knvv[r.KUNNR] = append(cp.knvv[r.KUNNR], r)
		}
	}
	for _, r := range cp.e.KNB5 {
		row("KNB5", r.KUNNR, r.KUNNR+"/"+r.BUKRS+"/"+r.MABER)
	}
	for _, r := range cp.e.KNBK {
		row("KNBK", r.KUNNR, r.KUNNR+"/"+r.BANKS+"/"+r.BANKL+"/"+r.BANKN)
	}
	for _, r := range cp.e.KNVK {
		row("KNVK", r.KUNNR, r.KUNNR+"/"+r.PARNR)
	}
	for _, r := range cp.e.KNVP {
		row("KNVP", r.KUNNR, functionKey(r))
	}
	for _, rs := range cp.knb1 {
		slices.SortFunc(rs, func(a, b sap.KNB1) int { return cmp.Compare(a.BUKRS, b.BUKRS) })
	}
	for _, rs := range cp.knvv {
		slices.SortFunc(rs, func(a, b sap.KNVV) int { return cmp.Compare(a.Area(), b.Area()) })
	}
}

// customer plans one customer: left out when SAP flags it for deletion or
// it has no company data left, held back when the platform cannot set it
// up, taken over otherwise, with a warning for each value it has that the
// platform does not hold.
func (cp *customerPlan) customer(r sap.KNA1) {
	if r.LOEVM == sap.Deleted {
		cp.add(SevWarning, "KNA1", r.KUNNR, "flagged for deletion in SAP (KNA1-LOEVM); not migrated")
		return
	}
	var companies []sap.KNB1
	for _, c := range cp.knb1[r.KUNNR] {
		if c.LOEVM == sap.Deleted {
			cp.add(SevWarning, "KNB1", r.KUNNR+"/"+c.BUKRS, "company data flagged for deletion in SAP (KNB1-LOEVM); not migrated")
			continue
		}
		companies = append(companies, c)
	}
	if len(companies) == 0 {
		cp.add(SevWarning, "KNA1", r.KUNNR, "no company data left in the scope's company codes; not migrated")
		return
	}
	c := sapCustomer{kunnr: r.KUNNR, vendor: cp.supplierOf(r), sales: map[string]*string{}, areas: map[string]bool{}}
	reasons := cp.companyData(r, companies, &c)
	reasons = append(reasons, cp.salesData(r, companies, &c)...)
	if by := cp.joinedBy[c.vendor]; c.vendor != "" && by != "" && by != r.KUNNR {
		reasons = append(reasons, fmt.Sprintf("vendor %s (KNA1-LIFNR) is customer %s's too, whose data its supplier takes", c.vendor, by))
	}
	if _, earlier := cp.t.customers[r.KUNNR]; c.vendor == "" && !earlier {
		reasons = append(reasons, cp.newPartnerProblems(r)...)
	}
	if len(reasons) > 0 {
		cp.add(SevWarning, "KNA1", r.KUNNR, "held back: %s", strings.Join(reasons, "; "))
		return
	}
	cp.partnerOf(r, &c)
	cp.notHeld(r, companies)
	cp.creditLimits(r, &c)
	cp.dunningBlocks(r, &c)
	cp.customers = append(cp.customers, c)
}

// supplierOf is the vendor whose supplier the customer is or joins: the
// one an earlier run joined it to; none when an earlier run loaded it as
// a partner of its own; else the vendor KNA1-LIFNR names when the extract
// or an earlier run holds it.
func (cp *customerPlan) supplierOf(r sap.KNA1) string {
	if lifnr, earlier := cp.t.customers[r.KUNNR]; earlier {
		return lifnr
	}
	lifnr := strings.TrimSpace(r.LIFNR)
	if _, inExtract := cp.vendors[lifnr]; lifnr != "" && (inExtract || cp.t.vendors[lifnr]) {
		return lifnr
	}
	return ""
}

// newPartnerProblems are why the platform cannot create the partner a
// customer of its own becomes: no name, or Canadian bank details it
// cannot hold. A customer joining a supplier or loaded before takes
// neither, so neither holds it back.
func (cp *customerPlan) newPartnerProblems(r sap.KNA1) []string {
	var reasons []string
	if strings.TrimSpace(r.NAME1) == "" {
		reasons = append(reasons, "it has no name (KNA1-NAME1)")
	}
	if b, ok := cp.banks[r.KUNNR]; ok && b.BANKS == "CA" {
		reasons = append(reasons, canadianProblems(b.BANKL, b.BANKN)...)
	}
	return reasons
}

// companyData gives the customer its company data in each company code
// (KNB1): the reconciliation account, which must be a customer
// reconciliation account of the company's chart, the payment terms, which
// must be configured, and the posting block, the company's or SAP's
// central one (KNA1-SPERR). It returns why the platform cannot hold them.
func (cp *customerPlan) companyData(r sap.KNA1, companies []sap.KNB1, c *sapCustomer) []string {
	var reasons []string
	for _, k := range companies {
		account, ok := cp.t.charts[k.BUKRS][sap.Alpha(k.AKONT)]
		if !ok || account.ReconciliationKind != customerRole {
			reasons = append(reasons, fmt.Sprintf("reconciliation account %s is not a customer reconciliation account of company %s", sap.Alpha(k.AKONT), k.BUKRS))
		}
		if !cp.t.terms[k.ZTERM] {
			reasons = append(reasons, fmt.Sprintf("payment terms %q (KNB1-ZTERM) are not in the configuration", k.ZTERM))
		}
		c.codes = append(c.codes, k.BUKRS)
		c.companies = append(c.companies, partner.CustomerCompanyInput{LegalEntityID: cp.t.entities[k.BUKRS].ID, ReconciliationAccountID: account.ID,
			PaymentTermCode: k.ZTERM, IsPostingBlocked: k.SPERR == sap.Yes || r.SPERR == sap.Yes})
	}
	return reasons
}

// salesData gives the customer its sales data in each company code its
// sales areas (KNVV) belong to (TVKO) and it has company data in: the
// price group (KONDA) its sales areas there name, which must be one and
// configured, or none. Sales areas flagged for deletion are left out; a
// company where the customer is blocked for posting gets none, since sales
// sets up sales data only for a customer it may sell to; sales areas of a
// company without company data are left out. Each is a warning. It
// returns why the platform cannot hold the price groups.
func (cp *customerPlan) salesData(r sap.KNA1, companies []sap.KNB1, c *sapCustomer) []string {
	groups := map[string][]string{}
	for _, a := range cp.knvv[r.KUNNR] {
		key, cc := r.KUNNR+"/"+a.Area(), cp.sales[a.VKORG]
		i := slices.IndexFunc(companies, func(k sap.KNB1) bool { return k.BUKRS == cc })
		switch {
		case a.LOEVM == sap.Deleted:
			cp.add(SevWarning, "KNVV", key, "sales area data flagged for deletion in SAP (KNVV-LOEVM); not migrated")
		case i < 0:
			cp.add(SevWarning, "KNVV", key, "sales area of company %s, where the customer has no company data (KNB1); not migrated", cc)
		case c.vendor != "" && (cp.vendors[c.vendor].SPERR == sap.Yes || cp.t.inactive[c.vendor]):
			cp.add(SevWarning, "KNVV", key, "sales area of company %s: the customer joins the supplier of vendor %s, which is blocked (LFA1-SPERR, "+
				"or on the platform), so it gets no sales data, which sales sets up for a customer it may sell to; set them up once the block is lifted",
				cc, c.vendor)
		case c.companies[i].IsPostingBlocked:
			cp.add(SevWarning, "KNVV", key, "sales area of company %s, where the customer is blocked for posting: it gets no sales data there, "+
				"which sales sets up for a customer it may sell to; set them up once the block is lifted", cc)
		default:
			c.areas[a.Area()] = true
			if _, ok := groups[cc]; !ok {
				groups[cc] = []string{}
			}
			if g := strings.TrimSpace(a.KONDA); g != "" && !slices.Contains(groups[cc], g) {
				groups[cc] = append(groups[cc], g)
			}
		}
	}
	var reasons []string
	for _, cc := range sortedKeys(groups) {
		switch g := groups[cc]; {
		case len(g) > 1:
			slices.Sort(g)
			reasons = append(reasons, fmt.Sprintf("its sales areas in company %s name different price groups (KNVV-KONDA %s)", cc, strings.Join(g, ", ")))
		case len(g) == 1 && !cp.t.priceGroups[g[0]]:
			reasons = append(reasons, fmt.Sprintf("price group %q (KNVV-KONDA) is not in the configuration (pricing.price_groups)", g[0]))
		case len(g) == 1:
			c.sales[cc] = &g[0]
		default:
			c.sales[cc] = nil
		}
	}
	return reasons
}

// partnerOf makes the customer the partner supplierOf decided: the
// supplier of its vendor (joinsSupplier), or a partner of its own
// (newCustomer), warning when KNA1-LIFNR names a vendor it does not join.
func (cp *customerPlan) partnerOf(r sap.KNA1, c *sapCustomer) {
	if c.vendor != "" {
		cp.joinedBy[c.vendor] = r.KUNNR
		_, inExtract := cp.vendors[c.vendor]
		cp.joinsSupplier(r, c.vendor, inExtract)
		return
	}
	if lifnr := strings.TrimSpace(r.LIFNR); lifnr != "" {
		_, inExtract := cp.vendors[lifnr]
		if inExtract || cp.t.vendors[lifnr] {
			cp.add(SevWarning, "KNA1", r.KUNNR, "names vendor %s (KNA1-LIFNR), but an earlier run took the customer over as a partner of its own: "+
				"it stays apart from the vendor's supplier", lifnr)
		} else {
			cp.add(SevWarning, "KNA1", r.KUNNR, "names vendor %s (KNA1-LIFNR), which neither the extract nor an earlier run holds: "+
				"it loads as a partner of its own", lifnr)
		}
	}
	c.np = cp.newCustomer(r, c.codes)
}

// joinsSupplier warns of what a customer joining the supplier of vendor
// lifnr (the one supplierOf decided) does not
// bring to the partner, which keeps the supplier's general data: its
// name and tax numbers where they differ from the vendor's, and its
// address, bank details, language and trading partner where it has them.
func (cp *customerPlan) joinsSupplier(r sap.KNA1, lifnr string, inExtract bool) {
	var kept []string
	if v := cp.vendors[lifnr]; inExtract && (strings.TrimSpace(r.NAME1) != strings.TrimSpace(v.NAME1) || strings.TrimSpace(r.STCD1) != strings.TrimSpace(v.STCD1)) {
		kept = append(kept, "its name and tax number 1 differ from the vendor's")
	}
	for _, f := range []struct {
		has  bool
		what string
	}{{r.STCEG != "", "its VAT registration number (KNA1-STCEG)"}, {r.ADRNR != "", "its central address (KNA1-ADRNR)"},
		{cp.bankCount[r.KUNNR] > 0, "its bank details (KNBK)"}, {r.SPRAS != "", "its language (KNA1-SPRAS)"},
		{sap.CompanyID(r.VBUND) != "", "its trading partner (KNA1-VBUND)"}} {
		if f.has {
			kept = append(kept, f.what)
		}
	}
	if len(kept) > 0 {
		cp.add(SevWarning, "KNA1", r.KUNNR, "joins the supplier of vendor %s, whose general data the partner keeps: %s are not taken over",
			lifnr, strings.Join(kept, "; "))
	}
}

// newCustomer is the partner a customer master becomes (its company data
// are the plan's): an organization, or a person when SAP says the
// customer is a natural person (KNA1-STKZN); its name, NAME2 continuing
// it in the legal name; its language when SAP's key has a tag (languageOf);
// its tax numbers (customerTaxes); its central address valid on the
// cutover days, as a vendor's (centralAddress); its bank account, the
// first of its bank details (sap.LoadedCustomerBanks), as its collections
// account dated as a supplier's payments account (partnerBank); and the
// company of the group its trading partner is (KNA1-VBUND).
func (cp *customerPlan) newCustomer(r sap.KNA1, codes []string) partner.NewPartner {
	np := partner.NewPartner{Kind: "organization", Name: strings.TrimSpace(r.NAME1), CountryCode: r.LAND1, Roles: []string{customerRole},
		TaxIdentifiers: customerTaxes(r), GroupCompanyID: cp.t.groupCompanyByID(r.VBUND)}
	if r.STKZN == sap.Yes {
		np.Kind = "person"
	}
	if name2 := strings.TrimSpace(r.NAME2); name2 != "" {
		legal := np.Name + " " + name2
		np.LegalName = &legal
	}
	if tag, ok := languageOf(r.SPRAS); ok && languageKey.MatchString(tag) {
		np.Language = &tag
	} else if r.SPRAS != "" {
		cp.add(SevWarning, "KNA1", r.KUNNR, "language key %q (KNA1-SPRAS) has no language tag the platform knows; the customer loads without a language", r.SPRAS)
	}
	if a, ok, why := centralAddress(r.ADRNR, r.LAND1, cp.addresses, cp.t.daysOf(codes), cp.t.today); ok {
		np.Addresses = []partner.AddressInput{a}
	} else if why != "" {
		cp.add(SevWarning, "KNA1", r.KUNNR, "the customer has %s: it loads without an address", why)
	}
	if b, ok := cp.banks[r.KUNNR]; ok {
		np.BankAccounts = []partner.BankInput{customerBank(r, b, cp.t.today)}
	}
	if gc, ok := cp.t.partners[sap.CompanyID(r.VBUND)]; ok && gc.why != "" {
		cp.add(SevWarning, "KNA1", r.KUNNR, "names trading partner %s (KNA1-VBUND), which %s: the customer loads linked to no company of the group",
			strings.TrimSpace(r.VBUND), gc.why)
	}
	return np
}

// customerTaxes are a customer's tax numbers: tax number 1 (STCD1) under
// the scheme <country>_TAX, as a vendor's; and its VAT registration number
// (STCEG) under <country>_VAT, a UAE customer's under AE_VAT_TRN, the scheme
// the platform's UAE tax invoices read a customer's tax registration
// number by (einvoicing).
func customerTaxes(r sap.KNA1) []partner.TaxInput {
	var out []partner.TaxInput
	if tax := strings.TrimSpace(r.STCD1); tax != "" {
		out = append(out, partner.TaxInput{Scheme: r.LAND1 + "_TAX", Value: tax})
	}
	if vat := strings.TrimSpace(r.STCEG); vat != "" {
		scheme := r.LAND1 + "_VAT"
		if r.LAND1 == "AE" {
			scheme = partner.UAETaxRegistration
		}
		out = append(out, partner.TaxInput{Scheme: scheme, Value: vat})
	}
	return out
}

// customerBank is the collections account a customer's bank details
// become (partnerBank).
func customerBank(r sap.KNA1, b sap.KNBK, today time.Time) partner.BankInput {
	return partnerBank("collections", strings.TrimSpace(r.NAME1), b.BANKS, b.BANKL, b.BANKN, today)
}

// notHeld warns of each value a loaded customer has that the platform
// does not hold, naming the record: blocks other than the posting block,
// payment methods, sales area data beyond the price group, partner
// functions naming another partner, contact persons, e-mail addresses and
// bank accounts beyond the one that loads.
func (cp *customerPlan) notHeld(r sap.KNA1, companies []sap.KNB1) {
	for _, b := range []struct{ field, value, what string }{{"AUFSD", r.AUFSD, "order"}, {"LIFSD", r.LIFSD, "delivery"}, {"FAKSD", r.FAKSD, "billing"}} {
		if strings.TrimSpace(b.value) != "" {
			cp.add(SevWarning, "KNA1", r.KUNNR, "central %s block %q (KNA1-%s) is not taken over: the platform has no %s block on a customer",
				b.what, strings.TrimSpace(b.value), b.field, b.what)
		}
	}
	terms := map[string]string{}
	for _, k := range companies {
		terms[k.BUKRS] = k.ZTERM
		if strings.TrimSpace(k.ZWELS) != "" {
			cp.add(SevWarning, "KNB1", r.KUNNR+"/"+k.BUKRS, "payment methods %q (KNB1-ZWELS) are not taken over: the platform holds no payment methods "+
				"of a customer", strings.TrimSpace(k.ZWELS))
		}
	}
	for _, a := range cp.knvv[r.KUNNR] {
		if cc := cp.sales[a.VKORG]; a.LOEVM != sap.Deleted && terms[cc] != "" {
			cp.salesArea(a, terms[cc])
		}
	}
	cp.partnerFunctions(r)
	cp.contacts(r)
}

// salesArea warns of what a sales area the customer loads with holds
// beyond its price group: a currency, Incoterms, blocks, and payment
// terms other than the company's (KNB1-ZTERM, term), which the customer
// takes.
func (cp *customerPlan) salesArea(a sap.KNVV, term string) {
	key := a.KUNNR + "/" + a.Area()
	var held []string
	for _, f := range []struct{ field, value string }{{"WAERS", a.WAERS}, {"INCO1", a.INCO1}, {"INCO2", a.INCO2}, {"AUFSD", a.AUFSD},
		{"LIFSD", a.LIFSD}, {"FAKSD", a.FAKSD}} {
		if v := strings.TrimSpace(f.value); v != "" {
			held = append(held, fmt.Sprintf("%s %q", f.field, v))
		}
	}
	if len(held) > 0 {
		cp.add(SevWarning, "KNVV", key, "%s (KNVV) are not taken over: the platform's sales data hold the price group alone", strings.Join(held, ", "))
	}
	if z := strings.TrimSpace(a.ZTERM); z != "" && z != term {
		cp.add(SevWarning, "KNVV", key, "payment terms %q (KNVV-ZTERM) are not taken over: the customer takes its company data's, %q (KNB1-ZTERM)", z, term)
	}
}

// partnerFunctions warns of each partner function (KNVP) the platform
// does not hold: one naming a vendor, an employee or a contact person, and
// one other than ship-to, bill-to and payer (WE, RE, RG) naming another
// customer than the customer itself. Ship-to, bill-to and payer parties
// that are customers are planned with the sales data (planFunctions).
func (cp *customerPlan) partnerFunctions(r sap.KNA1) {
	for _, f := range cp.e.KNVP {
		if f.KUNNR != r.KUNNR {
			continue
		}
		other := cmp.Or(namedOther("vendor", f.LIFNR, ""), namedOther("employee", f.PERNR, ""), namedOther("contact person", f.PARNR, ""))
		if _, held := functionOf[f.PARVW]; other == "" && !held {
			other = namedOther("customer", f.KUNN2, r.KUNNR)
		}
		if other != "" {
			cp.add(SevWarning, "KNVP", functionKey(f), "partner function %s names %s: the platform holds ship-to, bill-to and payer parties "+
				"that are customers alone, so it is not taken over", f.PARVW, other)
		}
	}
}

// namedOther is the partner a partner function's field names, "" when it
// names none or self.
func namedOther(what, value, self string) string {
	if v := strings.TrimSpace(value); v != "" && v != self {
		return what + " " + v
	}
	return ""
}

// contacts warns of the customer's contact persons, e-mail addresses and
// bank accounts beyond the one that loads.
func (cp *customerPlan) contacts(r sap.KNA1) {
	for _, p := range cp.e.KNVK {
		if p.KUNNR == r.KUNNR {
			cp.add(SevWarning, "KNVK", r.KUNNR+"/"+p.PARNR, "contact person %s is not taken over: the extract carries its number alone, not its name (V231: "+
				"add it to the customer with createContactPerson)", p.PARNR)
		}
	}
	if n := cp.mails[r.ADRNR]; r.ADRNR != "" && n > 0 {
		cp.add(SevWarning, "ADR6", r.KUNNR, "%d e-mail address(es) of its central address (ADR6 %s) are not taken over: a partner's address holds none", n, r.ADRNR)
	}
	if n := cp.bankCount[r.KUNNR]; n > 1 {
		b := cp.banks[r.KUNNR]
		cp.add(SevWarning, "KNBK", r.KUNNR, "the customer has %d bank accounts; only the one with the lowest bank details ID (%s, ending %s) loads, "+
			"as its collections account", n, cmp.Or(b.BKVID, "none"), fieldcrypt.Last4(fieldcrypt.Normalize(b.BANKN)))
	}
}
