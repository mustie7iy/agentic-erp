package web

import (
	"net/url"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// A check task's latest result as its task's part of a close's page
// shows it (ADR-0058 §6): the API's own sentence, who ran it and when,
// its warnings, and the first things it found, each linked where the
// workspace has its page. The workspace judges nothing: whether the
// check passed and what it found are the API's record of the moment it
// ran.

// checkResult is the result as the page shows it.
func checkResult(res gen.CloseCheckResult, closeID uuid.UUID, m me) *ui.CheckResult {
	out := &ui.CheckResult{Passed: res.Passed, At: res.CheckedAt, By: res.CheckedByName, Summary: res.Summary, Count: foundCount(res)}
	for _, w := range res.Warnings {
		out.Warnings = append(out.Warnings, w.Message)
	}
	out.Found = append(out.Found, parkedFindings(res.ParkedEntries)...)
	out.Found = append(out.Found, ledgerFindings(res.Ledgers, m)...)
	out.Found = append(out.Found, varianceFindings(res.UnexplainedRows, closeID)...)
	out.Found = append(out.Found, accrualFindings(res.Accruals)...)
	for _, o := range res.InternalOrders {
		out.Found = append(out.Found, ui.Finding{Name: o.InternalOrderCode + " " + o.InternalOrderName, Amount: new(moneyOf(o.Unsettled))})
	}
	return out
}

// foundCount is how many things the check found, where its result says:
// each check sets its own count, and no result holds two.
func foundCount(res gen.CloseCheckResult) *int32 {
	for _, count := range []gen.OptInt32{res.ParkedEntriesCount, res.UnexplainedRowsCount, res.AccrualsCount, res.InternalOrdersCount, res.LedgerPeriodsCount} {
		if n, ok := count.Get(); ok {
			return &n
		}
	}
	return nil
}

// parkedFindings are the parked entries a check found, each by its
// header text, reference or document type, with its status.
func parkedFindings(entries []gen.CloseCheckParkedEntry) []ui.Finding {
	out := make([]ui.Finding, 0, len(entries))
	for _, e := range entries {
		name := e.HeaderText.Or(e.Reference.Or(""))
		if name == "" {
			name = e.DocumentType
		}
		out = append(out, ui.Finding{Name: name, Note: labelOf(parkedStatuses, e.Status), Path: parkedPath(e.ID)})
	}
	return out
}

// ledgerFindings are the covered ledgers a check looked at, each with
// whether its run is posted; a revaluation run is linked for a person
// who may read entries (its page's permission).
func ledgerFindings(ledgers []gen.CloseCheckLedger, m me) []ui.Finding {
	out := make([]ui.Finding, 0, len(ledgers))
	for _, l := range ledgers {
		f := ui.Finding{Name: l.LedgerCode + " " + l.LedgerName, Note: ui.Label{Key: i18n.ClosingFoundNotPosted}}
		if l.Posted {
			f.Note.Key = i18n.ClosingFoundPosted
		}
		if run, ok := l.RevaluationRunID.Get(); ok && m.may(permReadEntries) {
			f.Path = revaluationRunPath(run)
		}
		out = append(out, f)
	}
	return out
}

// varianceFindings are the rows a check found unexplained, each with its
// basis, or that its comment is out of date, linked to the report's
// unexplained rows of that basis.
func varianceFindings(rows []gen.CloseCheckVariance, closeID uuid.UUID) []ui.Finding {
	out := make([]ui.Finding, 0, len(rows))
	for _, v := range rows {
		f := ui.Finding{Name: v.AccountNumber + " " + v.AccountName, Note: labelOf(varianceBases, v.Basis), Amount: new(moneyOf(v.Variance)),
			Path: ui.ListPath(variancesPath(closeID), url.Values{ui.FieldBasis: {v.Basis}, ui.FieldRows: {ui.RowsUnexplained}})}
		if v.StaleComment {
			f.Note = ui.Label{Key: i18n.ClosingFoundStale}
		}
		out = append(out, f)
	}
	return out
}

// accrualFindings are the accrual proposals a check found, each with its
// status and its page.
func accrualFindings(accruals []gen.CloseCheckAccrual) []ui.Finding {
	out := make([]ui.Finding, 0, len(accruals))
	for _, a := range accruals {
		out = append(out, ui.Finding{Name: a.AccountNumber + " " + a.AccountName, Note: labelOf(accrualStatuses, a.Status), Amount: new(moneyOf(a.Amount)),
			Path: accrualPath(a.ID)})
	}
	return out
}

// codeName is a code and a name as one text, either alone when the other is
// missing.
func codeName(code, name string) string { return strings.TrimSpace(code + " " + name) }
