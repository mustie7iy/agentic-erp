package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// A statement in gap accepted without the missing statement
// (acceptBankStatementGap, ADR-0047 Continuity; lane scrpay), with the
// reason a person gives, at the statement's version.

// StatementGapVerb is the verb of a gap's acceptance, under the
// statement's page.
const StatementGapVerb = "accept-gap"

// gapForm is the acceptance: what follows from it, and the reason, which
// is required.
func gapForm(f GapForm) ds.ActionForm {
	return ds.ActionForm{ID: "statement-accept-gap", Action: f.Action, CSRF: f.CSRF, Hidden: sentHidden(f.ETag, f.Key),
		Title: ds.M(i18n.GapAcceptTitle), Help: ds.M(i18n.GapAcceptHint),
		Fields: []ds.Field{msgError(ds.Field{Kind: ds.TextAreaField, ID: "statement-accept-gap-reason", Name: FieldComment, Label: ds.M(i18n.GapAcceptReason),
			Help: ds.M(i18n.GapAcceptReasonHint), Value: f.Reason, Required: true}, f.ReasonError)},
		Submit: ds.Button{Label: ds.M(i18n.GapAcceptButton), Submit: true, Attrs: templ.Attributes{"id": "statement-accept-gap-button"}}}
}
