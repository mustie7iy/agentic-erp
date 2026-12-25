package sales

import (
	"context"
	"errors"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/receivables"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// memoPorts answer the memo rules' reads (V307b, V303b, V302b): company
// 9999, the configuration doc, the tax code given; each fails with its
// error when one is set.
type memoPorts struct {
	LegalEntities
	Accounts
	entityErr, settingsErr, codeErr error
	doc                             *config.Config
	code                            ledger.TaxCode
	found                           bool
}

func (m memoPorts) Entity(context.Context, uuid.UUID) (tenancy.Entity, bool, error) {
	return tenancy.Entity{Code: "9999"}, true, m.entityErr
}

func (m memoPorts) Document(context.Context) (*config.Config, int32, error) {
	return m.doc, 1, m.settingsErr
}

func (m memoPorts) TaxCode(context.Context, uuid.UUID, string, time.Time) (ledger.TaxCode, bool, error) {
	return m.code, m.found, m.codeErr
}

func (m memoPorts) endpoints() *Endpoints {
	return &Endpoints{LegalEntities: m, Settings: m, Accounts: m}
}

// TestMemoRulesPorts: the memo rules' reads fail with their ports, and a
// company the configuration lacks has no rules.
func TestMemoRulesPorts(t *testing.T) {
	boom := errors.New("boom")
	ctx := context.Background()
	t.Run("the company", func(t *testing.T) {
		if _, _, err := (memoPorts{entityErr: boom, doc: &config.Config{}}).endpoints().memoRules(ctx, uuid.Nil); !errors.Is(err, boom) {
			t.Errorf("got %v, want boom", err)
		}
	})
	t.Run("the configuration", func(t *testing.T) {
		if _, _, err := (memoPorts{settingsErr: boom}).endpoints().memoRules(ctx, uuid.Nil); !errors.Is(err, boom) {
			t.Errorf("got %v, want boom", err)
		}
	})
	t.Run("a request without a billing document", func(t *testing.T) {
		if _, err := (memoPorts{settingsErr: boom}).endpoints().freeRules(ctx, uuid.Nil, CreditInput{}, time.Time{}); !errors.Is(err, boom) {
			t.Errorf("got %v, want boom", err)
		}
	})
	t.Run("a company the configuration lacks", func(t *testing.T) {
		rules, le, err := (memoPorts{doc: &config.Config{}}).endpoints().memoRules(ctx, uuid.Nil)
		if rules != nil || le.Code != "9999" || err != nil {
			t.Errorf("got %v, %s, %v, want no rules for company 9999", rules, le.Code, err)
		}
	})
	t.Run("rules leaving nothing to a person", func(t *testing.T) {
		code := "A1"
		if err := (memoPorts{codeErr: boom}).endpoints().manualReview(ctx, &config.MemoTax{}, uuid.Nil, "CR1", time.Time{},
			[]taxedItem{{code: &code}}); err != nil {
			t.Errorf("got %v, want none", err)
		}
	})
	t.Run("an untaxed item under review rules", func(t *testing.T) {
		if err := (memoPorts{codeErr: boom}).endpoints().manualReview(ctx, &config.MemoTax{ManualReview: []string{"CA-QC"}}, uuid.Nil, "CR1",
			time.Time{}, []taxedItem{{}}); err != nil {
			t.Errorf("got %v, want none: an item without a code reads none", err)
		}
	})
	t.Run("a code read for review", func(t *testing.T) {
		code := "A1"
		err := (memoPorts{codeErr: boom}).endpoints().manualReview(ctx, &config.MemoTax{ManualReview: []string{"CA-QC"}}, uuid.Nil, "CR1",
			time.Time{}, []taxedItem{{code: &code}})
		if !errors.Is(err, boom) {
			t.Errorf("got %v, want boom", err)
		}
	})
	t.Run("today for a restoring tax invoice", func(t *testing.T) {
		if _, err := (memoPorts{settingsErr: boom}).endpoints().restoreDate(ctx, tenancy.Entity{Code: "9999"}, receivables.Invoice{}, nil); !errors.Is(err, boom) {
			t.Errorf("got %v, want boom", err)
		}
	})
}

// TestDebitTaxPorts (V302b): a linked debit's tax is not guessed: a
// failing read, a code that is not an output code on the rate date and an
// amount out of range are errors; a request without coded items bears
// none.
func TestDebitTaxPorts(t *testing.T) {
	boom := errors.New("boom")
	ctx := context.Background()
	le := tenancy.Entity{Code: "9999"}
	a1 := "A1"
	coded := CreditMemoRequest{DocumentNumber: "CR1", Currency: "EUR", Items: []CreditItem{{ItemNo: 1, TaxCode: &a1, Net: 100}}}
	output := ledger.TaxCode{Code: "A1", Direction: config.TaxOutput, Kind: "standard",
		Components: []ledger.TaxComponent{{Key: "VAT", AccountKey: "output", RecoverablePct: "100", RatePct: "100"}}}
	for _, c := range []struct {
		name  string
		ports memoPorts
		r     CreditMemoRequest
		want  string
	}{
		{"the configuration", memoPorts{settingsErr: boom}, coded, "boom"},
		{"the code", memoPorts{doc: &config.Config{}, codeErr: boom}, coded, "boom"},
		{"no code on the date", memoPorts{doc: &config.Config{}}, coded, "sales.unknown_tax_code"},
		{"an input code", memoPorts{doc: &config.Config{}, found: true, code: ledger.TaxCode{Code: "A1", Direction: config.TaxInput}}, coded,
			"sales.unknown_tax_code"},
		{"out of range", memoPorts{doc: &config.Config{}, found: true, code: output},
			CreditMemoRequest{DocumentNumber: "CR1", Currency: "EUR", Items: []CreditItem{{ItemNo: 1, TaxCode: &a1, Net: money.Minor(math.MaxInt64)}}},
			"output tax of debit memo request CR1"},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, err := c.ports.endpoints().taxesOn(ctx, le, c.r, time.Time{})
			if err == nil || !strings.Contains(err.Error()+problem.From(err).Code, c.want) {
				t.Errorf("got %v, want %s", err, c.want)
			}
		})
	}
	t.Run("no coded item", func(t *testing.T) {
		got, err := (memoPorts{doc: &config.Config{}}).endpoints().taxesOn(ctx, le, CreditMemoRequest{Items: []CreditItem{{Net: 100}}}, time.Time{})
		if err != nil || len(got) != 1 || got[0] != 0 {
			t.Errorf("got %v, %v, want one item bearing none", got, err)
		}
	})
	day := time.Date(2026, 3, 12, 0, 0, 0, 0, time.UTC)
	dates := &debitDates{original: &day, rate: day, period: "2026-03"}
	in := &receivables.Input{PostingDate: &day}
	t.Run("the debit's company", func(t *testing.T) {
		err := (memoPorts{entityErr: boom}).endpoints().debitLinked(ctx, nil, coded, &BillingDocument{}, dates, in)
		if !errors.Is(err, boom) {
			t.Errorf("got %v, want boom", err)
		}
	})
	t.Run("the debit's tax", func(t *testing.T) {
		err := (memoPorts{settingsErr: boom}).endpoints().debitLinked(ctx, nil, coded, &BillingDocument{}, dates, in)
		if !errors.Is(err, boom) {
			t.Errorf("got %v, want boom", err)
		}
	})
}
