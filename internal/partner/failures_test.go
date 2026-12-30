package partner_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/cash"
	"github.com/mustie7iy/agentic-erp/internal/configuration"
	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/partner"
	"github.com/mustie7iy/agentic-erp/internal/payments"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pagination"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

func endpoints() *partner.Endpoints {
	pages, _ := pagination.NewCodec([]byte(strings.Repeat("p", 32)))
	return &partner.Endpoints{Pages: pages, LegalEntities: tenancy.Directory{}, Accounts: ledger.Accounts{}, OpenItems: ledger.OpenItems{}, Keys: apitest.FieldKeys(), Approvals: fixture.Approvals(), Schemas: configuration.Settings{}, Rules: configuration.Settings{},
		PaymentMethods: payments.PaymentMethods{LegalEntities: tenancy.Directory{}}, PlanningGroups: cash.PlanningGroups{}}
}

// TestDatabaseFailures calls every handler and context function outside a
// unit of work and with each of its database statements failing in turn.
func TestDatabaseFailures(t *testing.T) {
	e := setup(t)
	e.withholdingCodes(t)
	e.paymentMethods(t)
	e.planningGroups(t)
	ar := e.receivables(t)
	u := func(m map[string]any) uuid.UUID { return uuid.MustParse(id(m)) }
	bankOf := func(p map[string]any) uuid.UUID {
		page, _ := e.Must(200, "GET", "/v1/business-partners/"+id(p)+"/bank-accounts", "", "")
		return u(page["items"].([]any)[0].(map[string]any))
	}
	// a: active with a pending update and a pending bank account end.
	a := e.active(t, "A", 0)
	update, _ := e.Must(201, "POST", "/v1/partner-changes", e.update(id(a), fmt.Sprintf(`{"name": "A2", "roles": ["supplier", "customer"],
		"supplier_companies": [{"legal_entity_id": %q, "reconciliation_account_id": %q, "payment_term_code": "NT60"}],
		"addresses": [{"purpose": "legal", "line1": "L", "city": "C", "country_code": "DE", "valid_from": %q}],
		"tax_identifiers": [{"scheme": "AE_EXCISE_TRN", "value": "DE1"}], "extensions": {"segment": "x"}, "group_company_id": %q,
		"customer_companies": [%s], "legal_registration": {"type": "TL", "identifier": "DED-1", "authority": "DET"}}`, e.le, e.recon, e.date(0), e.le, e.customerData(ar, "NT30", `, "is_posting_blocked": true`))), "")
	pgtest.Exec(t, `UPDATE partner.business_partner SET group_company_id = $2, version = version + 1 WHERE id = $1`, id(a), e.le) // named on reads
	_, aTag := e.Must(200, "GET", "/v1/business-partners/"+id(a)+"/bank-accounts/"+bankOf(a).String(), "", "")
	bankEnd, _ := e.Must(200, "POST", "/v1/business-partners/"+id(a)+"/bank-accounts/"+bankOf(a).String()+":end",
		fmt.Sprintf(`{"valid_to": %q, "reason": "r"}`, e.date(10)), aTag)
	// c: active with a pending new bank account.
	c := e.active(t, "C", 0)
	bankAdd, _ := e.Must(201, "POST", "/v1/business-partners/"+id(c)+"/bank-accounts", fmt.Sprintf(`{"account_number": "12345678",
		"account_scheme": "domestic", "bank_country_code": "DE", "holder_name": "C", "valid_from": %q, "reason": "r"}`, e.date(1)), "")
	// d: blocked with a pending unblock; f: blocked without one.
	d := e.active(t, "D", 0)
	e.Must(200, "POST", "/v1/business-partners/"+id(d)+":block", `{"reason": "r"}`, `"2"`)
	unblock, _ := e.Must(200, "POST", "/v1/business-partners/"+id(d)+":unblock", `{"reason": "r"}`, `"3"`)
	f := e.active(t, "F", 0)
	e.Must(200, "POST", "/v1/business-partners/"+id(f)+":block", `{"reason": "r"}`, `"2"`)
	// p: pending with its create change.
	p, create := e.create(t, e.supplier("P", 0))
	// g: active, to block the personal data of; b: its personal data
	// blocked, read by a caller who reads it masked.
	g := e.active(t, "G", 0)
	b := e.active(t, "B", 0)
	e.ten.Grant(t, "partner.privacy.block", e.ten.Human)
	e.blockPersonal(t, b)
	bChange, _ := e.Must(200, "GET", "/v1/partner-changes?partner_id="+id(b)+"&kind=create", "", "")
	bCreate := u(bChange["items"].([]any)[0].(map[string]any))

	h := endpoints()
	when := e.day.AddDate(0, 0, 3)
	newPartner := &gen.BusinessPartnerCreate{Kind: "organization", Name: "N", CountryCode: "DE", Roles: []string{"supplier", "customer"}, Reason: "r",
		CustomerCompanies: []gen.CustomerCompanyInput{{LegalEntityID: e.le, ReconciliationAccountID: ar, PaymentTermCode: "NT30"}},
		LegalName:         gen.NewOptString("N GmbH"), Language: gen.NewOptString("de"),
		SupplierCompanies: []gen.SupplierCompanyInput{{LegalEntityID: e.le, ReconciliationAccountID: e.recon, PaymentTermCode: "NT30", WithholdingTaxCodes: []string{"W1"},
			PaymentMethods: []string{"T"}, PlanningGroup: gen.NewOptString("TAX")}},
		Addresses: []gen.Address{{Purpose: "legal", Line1: "L", City: "C", CountryCode: "DE", ValidFrom: e.day, ValidTo: gen.NewOptDate(when),
			Line2: gen.NewOptString("2"), PostalCode: gen.NewOptString("1"), Region: gen.NewOptString("BE")}},
		TaxIdentifiers: []gen.TaxIdentifierInput{{Scheme: "CA_GST_HST", Value: "123456789RT6789"}},
		BankAccounts: []gen.BankAccountInput{{AccountNumber: iban, AccountScheme: "iban", BankCountryCode: "DE", HolderName: "N", ValidFrom: e.day,
			Bic: gen.NewOptString("COBADEFFXXX")}},
		Extensions: gen.NewOptExtensions(gen.Extensions{"segment": []byte(`"x"`)}), GroupCompanyID: gen.NewOptUUID(e.le), ConfirmDuplicate: gen.NewOptBool(true),
		LegalRegistration: gen.NewOptPartnerLegalRegistrationInput(gen.PartnerLegalRegistrationInput{Type: "PAS", Identifier: "N1", PassportCountry: gen.NewOptString("IN")})}
	calls := map[string]func(ctx context.Context) error{
		"payment accounts": func(ctx context.Context) error {
			_, err := partner.Suppliers{Settings: configuration.Settings{}}.PaymentAccounts(ctx, []uuid.UUID{u(a)})
			return err
		},
		"group company": func(ctx context.Context) error {
			_, err := partner.Postings{}.GroupCompany(ctx, u(a))
			return err
		},
		"sample for rules": func(ctx context.Context) error {
			_, err := partner.RuleSamples{}.Sample(ctx, time.Time{}, 10)
			return err
		},
		"create partner": func(ctx context.Context) error {
			_, err := h.CreateBusinessPartner(ctx, newPartner, gen.CreateBusinessPartnerParams{})
			return err
		},
		"get partner": func(ctx context.Context) error {
			_, err := h.GetBusinessPartner(ctx, gen.GetBusinessPartnerParams{ID: u(a)})
			return err
		},
		"list partners": func(ctx context.Context) error {
			_, err := h.ListBusinessPartners(ctx, gen.ListBusinessPartnersParams{NamePrefix: gen.NewOptString("A")})
			return err
		},
		"block": func(ctx context.Context) error {
			_, err := h.BlockBusinessPartner(ctx, &gen.ReasonInput{Reason: "r"}, gen.BlockBusinessPartnerParams{ID: u(a), IfMatch: "*"})
			return err
		},
		"unblock": func(ctx context.Context) error {
			_, err := h.UnblockBusinessPartner(ctx, &gen.ReasonInput{Reason: "r"}, gen.UnblockBusinessPartnerParams{ID: u(f), IfMatch: "*"})
			return err
		},
		"request update": func(ctx context.Context) error {
			_, err := h.CreatePartnerChange(ctx, &gen.PartnerChangeCreate{PartnerID: u(c), Kind: "update", Reason: "r", Payload: gen.BusinessPartnerChanges{
				Name: gen.NewOptString("C2"), LegalName: gen.NewOptNilString("C2 GmbH"), Roles: []string{"supplier", "customer"},
				CustomerCompanies: []gen.CustomerCompanyInput{{LegalEntityID: e.le, ReconciliationAccountID: ar, PaymentTermCode: "NT60", IsPostingBlocked: gen.NewOptBool(true)}},
				SupplierCompanies: []gen.SupplierCompanyInput{{LegalEntityID: e.le, ReconciliationAccountID: e.recon, PaymentTermCode: "NT60"}},
				Addresses:         []gen.Address{{Purpose: "legal", Line1: "L", City: "C", CountryCode: "DE", ValidFrom: e.day}},
				TaxIdentifiers:    []gen.TaxIdentifierInput{{Scheme: "AE_EXCISE_TRN", Value: "DE2"}}, GroupCompanyID: gen.NewOptNilUUID(e.le),
				LegalRegistration: gen.NewOptPartnerLegalRegistrationInput(gen.PartnerLegalRegistrationInput{Type: "EID", Identifier: "784"})}}, gen.CreatePartnerChangeParams{})
			return err
		},
		"get change": func(ctx context.Context) error {
			_, err := h.GetPartnerChange(ctx, gen.GetPartnerChangeParams{ID: u(update)})
			return err
		},
		"list changes": func(ctx context.Context) error {
			_, err := h.ListPartnerChanges(ctx, gen.ListPartnerChangesParams{PartnerID: gen.NewOptUUID(u(a))})
			return err
		},
		"request bank account": func(ctx context.Context) error {
			_, err := h.RequestBankAccountChange(ctx, &gen.BankChangeCreate{AccountNumber: iban, AccountScheme: "iban", BankCountryCode: "DE",
				HolderName: "P", ValidFrom: e.day, Reason: "r"}, gen.RequestBankAccountChangeParams{ID: u(p)})
			return err
		},
		"request bank account end": func(ctx context.Context) error {
			_, err := h.RequestBankAccountEnd(ctx, &gen.BankAccountEnd{ValidTo: when, Reason: "r"},
				gen.RequestBankAccountEndParams{ID: u(f), BankAccountID: bankOf(f), IfMatch: "*"})
			return err
		},
		"get bank account": func(ctx context.Context) error {
			_, err := h.GetBankAccount(ctx, gen.GetBankAccountParams{ID: u(a), BankAccountID: bankOf(a)})
			return err
		},
		"list bank accounts": func(ctx context.Context) error {
			_, err := h.ListBankAccounts(ctx, gen.ListBankAccountsParams{ID: u(a), ValidOn: gen.NewOptDate(e.day)})
			return err
		},
	}
	privacy := map[string]func(ctx context.Context) error{
		"block personal data": func(ctx context.Context) error {
			_, err := h.BlockPersonalData(ctx, &gen.ReasonInput{Reason: "r"}, gen.BlockPersonalDataParams{ID: u(g), IfMatch: "*"})
			return err
		},
		"unblock personal data": func(ctx context.Context) error {
			_, err := h.UnblockPersonalData(ctx, &gen.ReasonInput{Reason: "r"}, gen.UnblockPersonalDataParams{ID: u(b), IfMatch: "*"})
			return err
		},
		"get blocked partner": func(ctx context.Context) error {
			_, err := h.GetBusinessPartner(ctx, gen.GetBusinessPartnerParams{ID: u(b)})
			return err
		},
		"list blocked partners": func(ctx context.Context) error {
			_, err := h.ListBusinessPartners(ctx, gen.ListBusinessPartnersParams{Ids: []uuid.UUID{u(b)}})
			return err
		},
		"get blocked bank account": func(ctx context.Context) error {
			_, err := h.GetBankAccount(ctx, gen.GetBankAccountParams{ID: u(b), BankAccountID: bankOf(b)})
			return err
		},
		"list blocked bank accounts": func(ctx context.Context) error {
			_, err := h.ListBankAccounts(ctx, gen.ListBankAccountsParams{ID: u(b)})
			return err
		},
		"get blocked change": func(ctx context.Context) error {
			_, err := h.GetPartnerChange(ctx, gen.GetPartnerChangeParams{ID: bCreate})
			return err
		},
		"names of blocked": func(ctx context.Context) error {
			_, err := partner.Payees{}.Names(ctx, []uuid.UUID{u(b)})
			return err
		},
		"bank accounts of blocked": func(ctx context.Context) error {
			_, err := partner.Payees{}.BankAccounts(ctx, []uuid.UUID{bankOf(b)})
			return err
		},
	}
	for name, call := range privacy {
		calls[name] = call
	}
	for kind, change := range map[string]map[string]any{"create": create, "update": update, "bank add": bankAdd, "bank end": bankEnd, "unblock": unblock} {
		calls["apply "+kind] = func(ctx context.Context) error {
			_, err := partner.ApplyChange(ctx, configuration.Settings{}, nil, u(change))
			return err
		}
	}
	calls["reject"] = func(ctx context.Context) error {
		_, err := partner.RejectChange(ctx, u(create))
		return err
	}
	calls["cancel"] = func(ctx context.Context) error {
		_, err := partner.CancelChange(ctx, u(create))
		return err
	}
	// c holds a legal registration, which a tax invoice opens (A002).
	pgtest.Exec(t, `INSERT INTO partner.legal_registration (tenant_id, partner_id, type, identifier_cipher, identifier_last4, created_by, updated_by)
		VALUES ($1, $2, 'EID', $3, '4567', $4, $4)`, e.ten.ID, id(c), apitest.Seal(t, e.ten.ID, "784-4567"), e.ten.Human.ID)
	calls["invoice party"] = func(ctx context.Context) error {
		_, _, err := partner.InvoiceParties{Keys: apitest.FieldKeys()}.Party(ctx, u(c), "AE_VAT_TRN", e.day)
		return err
	}
	calls["find customers"] = func(ctx context.Context) error {
		_, err := partner.Payees{Keys: apitest.FieldKeys()}.FindCustomers(ctx, "BP1", "DE811111111")
		return err
	}
	calls["has tax number"] = func(ctx context.Context) error {
		_, err := partner.Payees{Keys: apitest.FieldKeys()}.HasTaxNumber(ctx, uuid.Nil, "DE811111111")
		return err
	}
	for name, call := range calls {
		t.Run(name, func(t *testing.T) {
			if err := call(context.Background()); err == nil {
				t.Error("outside a unit of work: got no error, want one")
			}
			apitest.EveryFailure(t, e.ten, e.ten.Human, name, call)
		})
	}

	// Page sizes are checked by the handlers too, for callers other than the generated router.
	zero := gen.NewOptInt32(0)
	for name, call := range map[string]func(ctx context.Context) error{
		"partners": func(ctx context.Context) error {
			_, err := h.ListBusinessPartners(ctx, gen.ListBusinessPartnersParams{PageSize: zero})
			return err
		},
		"changes": func(ctx context.Context) error {
			_, err := h.ListPartnerChanges(ctx, gen.ListPartnerChangesParams{PageSize: zero})
			return err
		},
		"bank accounts": func(ctx context.Context) error {
			_, err := h.ListBankAccounts(ctx, gen.ListBankAccountsParams{ID: u(a), PageSize: zero})
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			if err := apitest.InRequest(t, e.ten, e.ten.Human, call); err == nil {
				t.Error("page_size 0: got no error, want it refused")
			}
		})
	}
}

// TestOutsideARequest: a handler called without a unit of work reports
// reqctx.ErrOutsideRequest instead of using a nil transaction.
func TestOutsideARequest(t *testing.T) {
	_, err := endpoints().CreateBusinessPartner(context.Background(), &gen.BusinessPartnerCreate{}, gen.CreateBusinessPartnerParams{})
	if !errors.Is(err, reqctx.ErrOutsideRequest) {
		t.Errorf("CreateBusinessPartner: got %v, want reqctx.ErrOutsideRequest", err)
	}
	if _, _, err := partner.CreatePartner(context.Background(), partner.Ports{}, partner.NewPartner{}); !errors.Is(err, reqctx.ErrOutsideRequest) {
		t.Errorf("CreatePartner: got %v, want reqctx.ErrOutsideRequest", err)
	}
}
