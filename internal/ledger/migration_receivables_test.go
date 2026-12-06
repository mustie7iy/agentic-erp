package ledger_test

import (
	"context"
	"fmt"
	"math/big"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/money"
)

// TestOpenReceivables: a migration run's reconciliation reads the open
// customer items of the fiscal year per partner, in local currency with
// their number, and those posted in a foreign currency in it (V007), as
// it reads the supplier items: an invoice, a credit memo and an item in
// USD count; a cleared invoice and its payment, a special G/L item in
// USD, a supplier item and another year's do not.
func TestOpenReceivables(t *testing.T) {
	e := setup(t)
	doc := withReceivables(t)
	de := &doc.Companies[1] // with customer down payments on 260000 (V005)
	de.ChartOfAccounts = append(de.ChartOfAccounts, config.Account{Number: "260000", Name: "Down payments received", Type: config.Liability,
		CustomerReconciliation: true})
	de.AccountDetermination.CustomerDownPayment = "260000"
	if err := apply(t, e, doc); err != nil {
		t.Fatal(err)
	}
	customer := e.newCustomer(t, "BP00000031", true)
	ar, revenue, bank := settleAccount(t, e, "2000", "120000"), settleAccount(t, e, "2000", "400000"), settleAccount(t, e, "2000", "100000")
	revaluationPost(t, e, e.de, "2026-03-02", "EUR", ledger.PostingLine{AccountID: ar, Amount: 4000, PartnerID: &customer},
		ledger.PostingLine{AccountID: revenue, Amount: -4000})
	revaluationPost(t, e, e.de, "2026-03-03", "EUR", ledger.PostingLine{AccountID: revenue, Amount: 600},
		ledger.PostingLine{AccountID: ar, Amount: -600, PartnerID: &customer})
	invoice := revaluationPost(t, e, e.de, "2026-03-04", "EUR", ledger.PostingLine{AccountID: ar, Amount: 250, PartnerID: &customer},
		ledger.PostingLine{AccountID: revenue, Amount: -250})
	payment := revaluationPost(t, e, e.de, "2026-03-05", "EUR", ledger.PostingLine{AccountID: bank, Amount: 250},
		ledger.PostingLine{AccountID: ar, Amount: -250, PartnerID: &customer})
	revaluationPost(t, e, e.de, "2026-03-06", "EUR", ledger.PostingLine{AccountID: settleAccount(t, e, "2000", "520000"), Amount: 700},
		ledger.PostingLine{AccountID: settleAccount(t, e, "2000", "211000"), Amount: -700, PartnerID: &e.supplier})
	item := func(en ledger.Entry) ledger.ItemRef {
		return ledger.ItemRef{FiscalYear: en.FiscalYear, EntryID: en.ID, LineNo: 2}
	}
	var sums, other map[uuid.UUID]money.Minor
	var counts map[uuid.UUID]int
	var foreign map[uuid.UUID]map[string]money.Minor
	if err := apitest.Committed(t, e.ten, e.ten.Human, func(ctx context.Context) (err error) {
		if _, err = postings().Clear(ctx, e.de, date("2026-03-05"), item(payment), []ledger.ItemRef{{FiscalYear: invoice.FiscalYear, EntryID: invoice.ID,
			LineNo: 1}, item(payment)}); err != nil {
			return err
		}
		if _, err = sourcePost(ctx, e, "USD", big.NewRat(92, 100), ledger.PostingLine{AccountID: ar, Amount: 10000, LC: kept(9200), PartnerID: &customer},
			ledger.PostingLine{AccountID: revenue, Amount: -10000, LC: kept(-9200)}); err != nil {
			return err
		}
		a := "A" // a customer's special G/L item in USD (a down payment, V005): in neither read
		if _, err = sourcePost(ctx, e, "USD", big.NewRat(92, 100), ledger.PostingLine{AccountID: bank, Amount: 3000, LC: kept(2760)},
			ledger.PostingLine{AccountID: settleAccount(t, e, "2000", "260000"), Amount: -3000, LC: kept(-2760), PartnerID: &customer, SpecialGL: &a}); err != nil {
			return err
		}
		if sums, counts, err = (ledger.Reports{}).OpenReceivables(ctx, e.de, 2026); err != nil {
			return err
		}
		if foreign, err = (ledger.Reports{}).OpenForeignReceivables(ctx, e.de, 2026); err != nil {
			return err
		}
		other, _, err = ledger.Reports{}.OpenReceivables(ctx, e.de, 2025)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if got, want := fmt.Sprint(sums), fmt.Sprintf("map[%s:12600 minor]", customer); got != want {
		t.Errorf("open receivables: got %s, want %s, the invoice, the credit memo and the USD item", got, want)
	}
	if got, want := fmt.Sprint(counts), fmt.Sprintf("map[%s:3]", customer); got != want {
		t.Errorf("open receivable items: got %s, want %s", got, want)
	}
	if got, want := fmt.Sprint(foreign), fmt.Sprintf("map[%s:map[USD:10000 minor]]", customer); got != want {
		t.Errorf("open foreign-currency receivables: got %s, want %s", got, want)
	}
	if len(other) != 0 {
		t.Errorf("open receivables of another year: got %v, want none", other)
	}
	for name, read := range map[string]func(ctx context.Context) error{
		"open receivables": func(ctx context.Context) error {
			_, _, err := ledger.Reports{}.OpenReceivables(ctx, e.de, 2026)
			return err
		},
		"open foreign-currency receivables": func(ctx context.Context) error {
			_, err := ledger.Reports{}.OpenForeignReceivables(ctx, e.de, 2026)
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			if read(context.Background()) == nil {
				t.Error("outside a unit of work: got no error, want one")
			}
			apitest.EveryFailure(t, e.ten, e.ten.Human, name, read)
		})
	}
}
