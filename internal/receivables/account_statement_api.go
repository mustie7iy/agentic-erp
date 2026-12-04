package receivables

import (
	"context"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/apitypes"
)

// GetCustomerAccountStatement implements GET
// /v1/customer-account-statement: a customer's account statement in a
// company over a period (Statement), its balances per currency and a page
// of its lines.
func (e *Endpoints) GetCustomerAccountStatement(ctx context.Context, params gen.GetCustomerAccountStatementParams) (gen.GetCustomerAccountStatementRes, error) {
	s, err := e.Statement(ctx, StatementQuery{LegalEntity: params.LegalEntityID, Customer: params.CustomerID, From: params.From, To: params.To,
		PageSize: params.PageSize.Value, PageSizeSet: params.PageSize.Set, PageToken: apitypes.Ptr[string](params.PageToken)})
	if err != nil {
		return nil, err
	}
	le := s.Company
	lc := func(a money.Minor) gen.Money { return apitypes.Money(a, le.LocalCurrency, s.LocalExponent) }
	out := &gen.CustomerAccountStatement{LegalEntityID: le.ID, CompanyCode: le.Code, CompanyName: le.Name, CustomerID: s.Customer,
		CustomerNumber: s.Named.Number, CustomerName: s.Named.Name, From: s.From, To: s.To, Currency: le.LocalCurrency,
		Balances: make([]gen.CustomerAccountStatementBalance, len(s.Balances)), Items: make([]gen.CustomerAccountStatementLine, len(s.Page)),
		NextPageToken: apitypes.OptText(s.Next)}
	for i, b := range s.Balances {
		tc := func(a money.Minor) gen.Money { return apitypes.Money(a, b.Currency, b.Exponent) }
		out.Balances[i] = gen.CustomerAccountStatementBalance{Currency: b.Currency, Opening: tc(b.Opening.amount), OpeningLc: lc(b.Opening.lc),
			Debits: tc(b.Debits.amount), DebitsLc: lc(b.Debits.lc), Credits: tc(b.Credits.amount), CreditsLc: lc(b.Credits.lc),
			Closing: tc(b.Closing.amount), ClosingLc: lc(b.Closing.lc), LineCount: b.Lines}
	}
	for i, r := range s.Page {
		out.Items[i] = statementLineJSON(r, lc)
	}
	return out, nil
}

// statementLineJSON is a statement row as the API shows it, its amount in
// the company's currency by lc.
func statementLineJSON(r StatementRow, lc func(money.Minor) gen.Money) gen.CustomerAccountStatementLine {
	out := gen.CustomerAccountStatementLine{Kind: r.Kind, PostingDate: r.Date, DocumentDate: apitypes.OptDate(r.DocumentDate), DocumentType: r.DocumentType,
		FiscalYear: int32(r.EntryYear), JournalEntryID: r.EntryID, JournalEntryNumber: r.Number, Reference: apitypes.OptString(r.Reference),
		SpecialGl: apitypes.OptString(r.SpecialGL), Amount: apitypes.Money(r.Amount, r.Currency, r.Exponent), AmountLc: lc(r.AmountLC), Open: r.Open,
		NetDueDate: apitypes.OptDate(r.NetDueDate)}
	if r.Kind == lineItem {
		out.LineNo.SetTo(r.LineNo)
	}
	if k := r.Clearing; k != nil {
		out.ClearedOn.SetTo(k.Date)
		out.ClearingJournalEntryYear.SetTo(int32(k.EntryYear))
		out.ClearingJournalEntryID.SetTo(k.EntryID)
		out.ClearingJournalEntryNumber.SetTo(k.Number)
	}
	return out
}
