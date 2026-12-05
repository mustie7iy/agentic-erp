package receivables

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/mustie7iy/agentic-erp/internal/partner"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// registeredRecipient refuses to post a document with an item under a
// reverse-charge supply code (ledger.TaxCode.ReverseChargeSupply) to a
// customer that holds no tax identifier of the company's country (a
// scheme named after it, AE_..., as payables' documentary check reads a
// supplier's): the reverse charge applies only between registrants, and
// a supply to anyone else bears the supplier's tax (UAE Federal
// Decree-Law No. 8 of 2017 Art. 48(3)-(4); Cabinet Decisions No. 91 of
// 2023, No. 127 of 2024 and No. 153 of 2025, Art. 2; ADR-0049 As built
// A004). 422 receivables.reverse_charge_recipient_unregistered. Whether the
// identifier is valid with the authority, and the recipient's written
// declarations, are the person's to verify (packs/ae/TAX-PENDING-A004.md).
func (e *Endpoints) registeredRecipient(ctx context.Context, le tenancy.Entity, v Invoice, customer partner.Customer) error {
	if slices.ContainsFunc(customer.TaxSchemes, func(s string) bool { return strings.HasPrefix(s, le.CountryCode+"_") }) {
		return nil
	}
	read := map[string]bool{}
	for _, it := range v.Items {
		if it.TaxCode == nil || read[*it.TaxCode] {
			continue
		}
		read[*it.TaxCode] = true
		code, ok, err := e.Accounts.TaxCode(ctx, le.ID, *it.TaxCode, v.InvoiceDate)
		if err != nil {
			return fmt.Errorf("receivables: tax code %s of customer invoice %s: %w", *it.TaxCode, v.DocumentNumber, err)
		}
		if ok && code.ReverseChargeSupply() {
			return problem.Unprocessable("receivables.reverse_charge_recipient_unregistered", fmt.Sprintf(
				"Item %d's tax code %s is a supply under the reverse charge, which the recipient accounts for only when registered: "+
					"customer %s holds no tax registration number of %s.", it.ItemNo, *it.TaxCode, customer.Number, le.CountryCode))
		}
	}
	return nil
}
