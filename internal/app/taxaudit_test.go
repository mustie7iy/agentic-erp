package app

import (
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/payables"
	"github.com/mustie7iy/agentic-erp/internal/payments"
	"github.com/mustie7iy/agentic-erp/internal/receivables"
	"github.com/mustie7iy/agentic-erp/internal/taxfiling"
)

// TestAuditSourceTypes: a ledger line's source type in the FTA VAT Audit
// File (Appendix 1, p. 15) by its entry's document type, a payment's by
// its source context, any other a journal entry's.
func TestAuditSourceTypes(t *testing.T) {
	for name, c := range map[string]struct {
		line ledger.AuditLine
		want string
	}{
		"a customer invoice":      {ledger.AuditLine{DocType: receivables.DocumentType, SourceContext: "receivables"}, taxfiling.SourceAR},
		"a debit memo":            {ledger.AuditLine{DocType: receivables.DebitDocumentType, SourceContext: "receivables"}, taxfiling.SourceAR},
		"a customer credit memo":  {ledger.AuditLine{DocType: receivables.CreditDocumentType, SourceContext: "receivables"}, taxfiling.SourceARCancel},
		"a supplier invoice":      {ledger.AuditLine{DocType: payables.DocumentType, SourceContext: "payables"}, taxfiling.SourceAP},
		"a supplier credit":       {ledger.AuditLine{DocType: payables.CreditDocumentType, SourceContext: "payables"}, taxfiling.SourceAPCancel},
		"a receipt":               {ledger.AuditLine{DocType: receivables.PaymentDocumentType, SourceContext: "receivables"}, taxfiling.SourceCashBook},
		"a payment run's payment": {ledger.AuditLine{DocType: payments.DocumentType, SourceContext: "payments"}, taxfiling.SourceCashBook},
		"a bank statement's":      {ledger.AuditLine{DocType: payments.StatementDocumentType, SourceContext: "payments"}, taxfiling.SourceCashBook},
		"a manual entry":          {ledger.AuditLine{DocType: "SA", SourceContext: "ledger"}, taxfiling.SourceJournal},
	} {
		t.Run(name, func(t *testing.T) {
			if got := sourceType(c.line); got != c.want {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}
