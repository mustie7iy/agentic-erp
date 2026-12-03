package ledger_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// TestLineTermsKeptOnCustomerItems: an entry whose customer items do not
// share terms keeps each line's own (V007), as a migration's opening
// entry needs: the receivable items are due by each item's, an item
// without any on its document date. Terms on a line that is no customer
// open item, beside the entry's own, with a cash discount or without a
// payment terms key are refused
// rather than dropped.
func TestLineTermsKeptOnCustomerItems(t *testing.T) {
	e := setup(t)
	if err := apply(t, e, withReceivables(t)); err != nil {
		t.Fatal(err)
	}
	north, south := e.newCustomer(t, "BP00000041", true), e.newCustomer(t, "BP00000042", true)
	ar, revenue := settleAccount(t, e, "2000", "120000"), settleAccount(t, e, "2000", "400000")
	nt30 := &ledger.ItemTerms{PaymentTermCode: "NT30", BaselineDate: date("2026-03-05"), NetDays: 30}
	due := &ledger.ItemTerms{PaymentTermCode: "NT14", BaselineDate: date("2026-03-07"), NetDays: 0}
	opening := func() ledger.Posting {
		return ledger.Posting{LegalEntityID: e.de, DocumentType: "SA", DocumentDate: date("2026-03-01"), PostingDate: date("2026-03-01"), Currency: "EUR",
			SourceContext: "integration", SourceDocumentID: uuid.New(), Lines: []ledger.PostingLine{{AccountID: revenue, Amount: -17000},
				{AccountID: ar, Amount: 10000, PartnerID: &north, Terms: nt30}, {AccountID: ar, Amount: -2000, PartnerID: &north, Terms: due},
				{AccountID: ar, Amount: 9000, PartnerID: &south}}}
	}
	if err := apitest.Committed(t, e.ten, e.ten.Human, func(ctx context.Context) error {
		_, err := postings().Post(ctx, opening())
		return err
	}); err != nil {
		t.Fatal(err)
	}
	names := map[uuid.UUID]string{north: "north", south: "south"}
	items := strings.Split(shown(receivable(t, e, north, south), names), "; ")
	slices.Sort(items)
	if got, want := strings.Join(items, "; "), "north -2000 2026-03-07; north 10000 2026-04-04; south 9000 2026-03-01"; got != want {
		t.Errorf("customer items due by their lines' terms: got %s, want %s", got, want)
	}
	discount := &ledger.ItemTerms{PaymentTermCode: "ZB01", BaselineDate: date("2026-03-05"), NetDays: 30, Discounts: []ledger.Discount{{Days: 10, Percent: "2"}}}
	for name, tc := range map[string]struct {
		change func(*ledger.Posting)
		want   string
	}{
		"terms on a revenue line":    {func(in *ledger.Posting) { in.Lines[0].Terms = nt30 }, "no customer open item"},
		"beside the entry's terms":   {func(in *ledger.Posting) { in.Terms = nt30 }, "gives terms to all its items"},
		"a line's terms with a tier": {func(in *ledger.Posting) { in.Lines[1].Terms = discount }, "with a cash discount"},
		"a line's terms without a key": {func(in *ledger.Posting) {
			in.Lines[1].Terms = &ledger.ItemTerms{BaselineDate: date("2026-03-05"), NetDays: 30}
		}, "which is no payment terms key"},
	} {
		t.Run(name, func(t *testing.T) {
			err := apitest.InRequest(t, e.ten, e.ten.Human, func(ctx context.Context) error {
				in := opening()
				tc.change(&in)
				_, err := postings().Post(ctx, in)
				return err
			})
			pgtest.CheckErr(t, err, tc.want)
		})
	}
	apitest.EveryFailure(t, e.ten, e.ten.Human, "post with a line's terms", func(ctx context.Context) error {
		_, err := postings().Post(ctx, opening())
		return err
	})
}
