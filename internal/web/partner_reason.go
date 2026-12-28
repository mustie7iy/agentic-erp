package web

import (
	"strings"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// Why a business partner cannot be named (product owner 2026-12-28). The
// API refuses a supplier or a customer that cannot be used in a company
// under one code for four different reasons, and says which in the
// problem's detail (internal/partner's Usable): not active, not in the
// role, not set up in the company, blocked for posting there. The
// screens said one fixed sentence for the code ("blocked for posting"
// of a partner that was only not set up in the company); they say the
// reason the API gave.

// partnerReasons are a role's sentences: not active, not in the role,
// not set up in the company, blocked for posting.
type partnerReasons struct{ inactive, noRole, notSetUp, blocked i18n.Key }

var (
	supplierReasons = partnerReasons{i18n.ProblemSupplierInactive, i18n.ProblemSupplierNoRole, i18n.ProblemSupplierNotSetUp, i18n.ProblemSupplierNoPost}
	customerReasons = partnerReasons{i18n.ProblemCustomerInactive, i18n.ProblemCustomerNoRole, i18n.ProblemCustomerNotSetUp, i18n.ProblemCustomerNoPost}
)

// notUsable are the codes of a partner that cannot be named, each with
// its role's sentences: a lessor is a supplier.
var notUsable = map[string]partnerReasons{
	"payables.supplier_not_usable":    supplierReasons,
	"procurement.supplier_not_usable": supplierReasons,
	"leases.lessor_not_usable":        supplierReasons,
	"receivables.customer_not_usable": customerReasons,
	"sales.customer_not_usable":       customerReasons,
}

// notUsableReason is the sentence of the reason a not-usable problem's
// detail gives; ok is false for another code and for a detail that
// states none of the four, which keep the screen's own sentence. The
// role is asked before the status's "the business partner is …", which
// begins "is not a supplier" too.
func notUsableReason(prob gen.Problem) (key i18n.Key, ok bool) {
	reasons, named := notUsable[prob.Code]
	if !named {
		return "", false
	}
	detail := prob.Detail.Or("")
	switch {
	case strings.Contains(detail, "the business partner is not a "), strings.Contains(detail, "does not have the "):
		return reasons.noRole, true
	case strings.Contains(detail, "is not set up in this legal entity"):
		return reasons.notSetUp, true
	case strings.Contains(detail, "is blocked for posting in this legal entity"):
		return reasons.blocked, true
	case strings.Contains(detail, "the business partner is "):
		return reasons.inactive, true
	}
	return "", false
}
