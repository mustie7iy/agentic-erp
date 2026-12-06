package integration

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/bankfile"
	"github.com/mustie7iy/agentic-erp/internal/partner"
	"github.com/mustie7iy/agentic-erp/internal/platform/cabank"
	"github.com/mustie7iy/agentic-erp/internal/platform/fieldcrypt"
	"github.com/mustie7iy/agentic-erp/internal/sap"
)

// A vendor's bank account (LFBK) becomes the supplier's payments account
// by its bank country: a Canadian one (BANKS CA), which has no IBAN, as
// scheme ca with the institution and transit numbers its bank key holds
// in the Canadian Payments Association's electronic routing form, 0 +
// institution + transit, or in the paper form, transit-institution, which
// legacy SAP data holds (cabank.SplitBankKey; ADR-0038, T72d;
// po:2026-11-09, A6); any other
// as an IBAN when it is one, or else a domestic account.

// canadian reports whether the bank account is in Canada.
func canadian(b sap.LFBK) bool { return b.BANKS == "CA" }

// supplierBank is the payments account a vendor's bank account becomes.
// A Canadian bank key that is not a routing number leaves the routing
// empty, which partner refuses; the quality gate refuses it first
// (vendorBanks).
//
// It is valid from the day before today, partner's day
// (partner.Migration.Today), so that a payment run dated on the cutover day
// pays to it. Partner accepts that one day for the suppliers
// partner.Migration creates, and for nothing else (product owner
// 2026-11-02; ADR-0051 As built).
func supplierBank(v sap.LFA1, b sap.LFBK, today time.Time) partner.BankInput {
	return partnerBank("payments", v.NAME1, b.BANKS, b.BANKL, b.BANKN, today)
}

// partnerBank is the account of the purpose a master's bank details
// (bank country, key and account number) become, held by holder: a
// supplier's payments account (supplierBank) or a customer's collections
// account (customerBank, V235).
func partnerBank(purpose, holder, banks, bankl, bankn string, today time.Time) partner.BankInput {
	in := partner.BankInput{Purpose: purpose, AccountNumber: bankn, AccountScheme: "domestic", BankCountryCode: banks,
		HolderName: holder, ValidFrom: today.AddDate(0, 0, -1)}
	switch {
	case banks == "CA":
		in.AccountScheme = "ca"
		// A key that is no routing number splits into nothing: the
		// quality gate refuses it (vendorBanks, customerBanks) before any
		// load, and the reconciliation compares the empty routing it
		// would give.
		in.InstitutionNumber, in.TransitNumber, _ = cabank.SplitBankKey(bankl)
	case bankfile.ValidIBAN(bankn):
		in.AccountScheme = "iban"
	}
	return in
}

// canadianProblems are why a Canadian account cannot load, none when it
// can: its bank key must be a routing number and its account number 7 to
// 12 digits, as partner requires (T45d).
func canadianProblems(bankl, bankn string) []string {
	var out []string
	if _, _, ok := cabank.SplitBankKey(bankl); !ok {
		out = append(out, fmt.Sprintf("bank key %q of the Canadian bank account is not a routing number as 0 + institution (3 digits) + "+
			"transit (5 digits), or transit-institution (12345-001)", bankl))
	}
	if !cabank.ValidNumber(cabank.Digits(bankn)) {
		out = append(out, "the Canadian bank account number is not 7-12 digits")
	}
	return out
}

// vendorBanks checks the Canadian bank account each vendor loads with
// (canadianProblems). The account number is not repeated
// in the issue: it is sealed on the platform and shown by its last four.
// It warns of each vendor whose bank accounts an OData extract could not
// tell, no business partner linking to it (review:T72d): the vendor loads
// without them, which the reconciliation cannot see, since it compares
// with the same extract. And it warns of each vendor with more than one
// bank account: only the one sap.LoadedBanks picks loads, as the
// supplier's payments account (coordinator 2026-11-17, ERP practice).
func (q *qualityCheck) vendorBanks() {
	for _, lifnr := range q.e.VendorsWithoutPartner {
		q.add(SevWarning, "LFBK", lifnr, "no business partner in the extract is vendor %q's, so its bank accounts were not read; it loads without them", q.vendor[lifnr].NAME1)
	}
	banks, count := sap.LoadedBanks(q.e)
	for _, lifnr := range sortedKeys(banks) {
		b := banks[lifnr]
		if count[lifnr] > 1 {
			q.add(SevWarning, "LFBK", lifnr, "vendor %q has %d bank accounts; only the one with the lowest bank details ID (%s, ending %s) loads, as its payments account",
				q.vendor[lifnr].NAME1, count[lifnr], bankDetailsID(b), fieldcrypt.Last4(fieldcrypt.Normalize(b.BANKN)))
		}
		if !canadian(b) {
			continue
		}
		for _, why := range canadianProblems(b.BANKL, b.BANKN) {
			q.add(SevError, "LFBK", lifnr, "%s", why)
		}
	}
}

// bankDetailsID is the bank details ID the quality gate names, or "none"
// for a file extract's account, which has none.
func bankDetailsID(b sap.LFBK) string {
	if b.BKVID == "" {
		return "none"
	}
	return b.BKVID
}

// bankAccount is a payments account as the reconciliation compares it:
// scheme, bank country, Canadian routing and last four characters, or ""
// for none.
func bankAccount(a partner.PaymentAccount) string {
	s := a.Scheme + " " + a.BankCountryCode
	if a.InstitutionNumber != "" || a.TransitNumber != "" {
		s += " " + a.InstitutionNumber + "-" + a.TransitNumber
	}
	return s + " ending " + a.Last4
}

// sapBankAccount is the account a vendor's bank account loads as, in
// bankAccount's form, its number normalized as partner stores it.
func sapBankAccount(v sap.LFA1, b sap.LFBK) string {
	return sapAccount(supplierBank(v, b, time.Time{}))
}

// sapAccount is the account a master's bank details load as, in
// bankAccount's form.
func sapAccount(in partner.BankInput) string {
	number := fieldcrypt.Normalize(in.AccountNumber)
	if in.AccountScheme == "ca" {
		number = cabank.Digits(in.AccountNumber)
	}
	return bankAccount(partner.PaymentAccount{Scheme: in.AccountScheme, BankCountryCode: in.BankCountryCode,
		InstitutionNumber: in.InstitutionNumber, TransitNumber: in.TransitNumber, Last4: fieldcrypt.Last4(number)})
}

// bankAccounts compares the payments bank account of each vendor set up in
// the company: SAP's one that loads (sap.LoadedBanks), with the supplier's
// valid today. A vendor without one in SAP must have none on the platform.
func (rc *reconciler) bankAccounts(ctx context.Context, s companyScope) error {
	vendors := map[string]sap.LFA1{}
	for _, v := range rc.ext.LFA1 {
		vendors[v.LIFNR] = v
	}
	banks, _ := sap.LoadedBanks(rc.ext) // the quality gate warned of the accounts that do not load
	sapSide, partnerOf := map[string]string{}, map[string]uuid.UUID{}
	var ids []uuid.UUID
	for _, c := range rc.ext.LFB1 {
		if c.BUKRS != s.cc {
			continue
		}
		if b, ok := banks[c.LIFNR]; ok {
			sapSide[c.LIFNR] = sapBankAccount(vendors[c.LIFNR], b)
		}
		if id, ok := rc.r["LFA1/"+c.LIFNR]; ok {
			partnerOf[c.LIFNR] = id
			ids = append(ids, id)
		}
	}
	accounts, err := rc.e.Suppliers.PaymentAccounts(ctx, ids)
	if err != nil {
		return err
	}
	differ := 0
	for _, c := range rc.ext.LFB1 {
		if c.BUKRS != s.cc {
			continue
		}
		platform := ""
		if a, ok := accounts[partnerOf[c.LIFNR]]; ok {
			platform = bankAccount(a)
		}
		if platform != sapSide[c.LIFNR] {
			differ++
			rc.rec.Diffs = append(rc.rec.Diffs, Diff{CompanyCode: s.cc, Key: "bank account of vendor " + sap.Alpha(c.LIFNR),
				SAP: sapSide[c.LIFNR], Platform: platform})
		}
	}
	rc.add(s.cc, "Vendor bank accounts: vendors with differences", "0", strconv.Itoa(differ), differ == 0)
	return nil
}
