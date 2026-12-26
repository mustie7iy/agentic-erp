package partner_test

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/partner"
)

// TestPayers (V008, ADR-0063 As built V008): the customers a payment came
// from are those holding the payer's bank account, however the bank
// wrote its number; when no account is one of theirs, those of the
// payer's name or holder's name, whatever the case. A supplier, a
// customer's bank account that is not valid yet, a customer waiting for
// its approval and one whose personal data is blocked are never named.
func TestPayers(t *testing.T) {
	e := privacyEnv(t)
	account := e.receivables(t)
	withBank := func(name, holder string, from int) string {
		return fmt.Sprintf(`{"kind": "organization", "name": %q, "country_code": "DE", "roles": ["customer"], "customer_companies": [%s],
			"bank_accounts": [{"account_number": %q, "account_scheme": "iban", "bank_country_code": "DE", "holder_name": %q, "valid_from": %q}],
			"confirm_duplicate": true, "reason": "New customer"}`, name, e.customerData(account, "NT30", ""), iban, holder, e.date(from))
	}
	active := func(body string) map[string]any {
		p, c := e.create(t, body)
		e.mustApply(t, id(c))
		return p
	}
	contoso := active(withBank("Contoso GmbH", "Contoso Treasury", 0))
	later := active(withBank("Later GmbH", "Later Treasury", 30))
	plain := active(customer("Fabrikam Inc", e.customerData(account, "NT30", "")))
	e.blockPersonal(t, active(customer("Gone Ltd", e.customerData(account, "NT30", ""))))
	e.create(t, customer("Pending AG", e.customerData(account, "NT30", "")))
	e.active(t, "Contoso Treasury", 0) // a supplier of the holder's name, with the same account
	payers := partner.Payers{Keys: apitest.FieldKeys()}
	for _, c := range []struct {
		name            string
		accounts, names []string
		want            []string
	}{
		{"by the account, as the bank wrote it", []string{"de89 3704 0044 0532 0130 00"}, []string{"Fabrikam Inc"}, []string{id(contoso)}},
		{"another account, by the name", []string{"DE02120300000000202051"}, []string{" fabrikam inc "}, []string{id(plain)}},
		{"by the holder's name", nil, []string{"CONTOSO TREASURY"}, []string{id(contoso)}},
		{"an account not valid yet, by its partner's name", nil, []string{"Later GmbH"}, []string{id(later)}},
		{"an account not valid yet, by its holder", nil, []string{"Later Treasury"}, nil},
		{"personal data blocked", nil, []string{"Gone Ltd"}, nil},
		{"waiting for its approval", nil, []string{"Pending AG"}, nil},
		{"nothing known", nil, nil, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			var got []uuid.UUID
			if err := apitest.InRequest(t, e.ten, e.ten.Human, func(ctx context.Context) (err error) {
				got, err = payers.Customers(ctx, e.day, c.accounts, c.names)
				return err
			}); err != nil {
				t.Fatal(err)
			}
			var ids []string
			for _, g := range got {
				ids = append(ids, g.String())
			}
			if !slices.Equal(ids, c.want) {
				t.Errorf("got %v, want %v", ids, c.want)
			}
		})
	}
	if _, err := payers.Customers(context.Background(), e.day, nil, nil); err == nil {
		t.Error("outside a unit of work: got nil error, want an error")
	}
	apitest.EveryFailure(t, e.ten, e.ten.Human, "payers by account then name", func(ctx context.Context) error {
		_, err := payers.Customers(ctx, e.day, []string{"DE02120300000000202051"}, []string{"Fabrikam Inc"})
		return err
	})
}
