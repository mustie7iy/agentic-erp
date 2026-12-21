package ledger

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/errs"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// The margin report's levels (ADR-0075 As built V163): a company's
// account groups added up from its income statement accounts' balances,
// the trial balance's figures (the projected period balances and the
// lines the projector has not reached), in one statement, every sum a
// bigint, so one beyond it fails the read rather than wrap.

// AccountGroup is a group of the levels as the ledger adds it up: the
// numbers of its accounts and whether they are revenue accounts.
type AccountGroup struct {
	Numbers []string
	Revenue bool
}

// GroupsQuery asks for a legal entity's account groups in a range of
// periods of a fiscal year.
type GroupsQuery struct {
	LegalEntityID        uuid.UUID
	FiscalYear           int16
	PeriodFrom, PeriodTo int16
	Groups               []AccountGroup
}

// GroupAmounts are a group's amount, a revenue group's credits less debits
// and an expense group's debits less credits, and the margin up to and
// including it: the credits less debits of its accounts and the groups'
// before it.
type GroupAmounts struct{ Amount, Margin money.Minor }

// Groups are the groups' amounts in their order, the credits less debits
// of the revenue and expense accounts no group holds, and of all of them.
type Groups struct {
	Groups             []GroupAmounts
	NotGrouped, Result money.Minor
}

// GroupBalances reads the leading ledger's figures of the account groups;
// a tenant without a leading ledger has none.
func (AssignmentBalances) GroupBalances(ctx context.Context, q GroupsQuery) (Groups, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return Groups{}, err
	}
	out := Groups{Groups: make([]GroupAmounts, len(q.Groups))}
	leading, ok, err := ledgerOrLeading(ctx, tx, nil)
	if err != nil || !ok {
		return out, err
	}
	var numbers []string
	var group []int32
	revenue := make([]bool, len(q.Groups))
	for i, g := range q.Groups {
		revenue[i] = g.Revenue
		for _, n := range g.Numbers {
			numbers, group = append(numbers, n), append(group, int32(i))
		}
	}
	// $1-$5 are marginCompany's; $6 and $7 each account's number and
	// group, $8 each group's kind.
	rows, _ := tx.Query(ctx, `WITH nets AS MATERIALIZED (SELECT a.number, sum(u.net) AS net FROM (`+marginCompany+`) u
			JOIN ledger.gl_account a ON a.id = u.account_id WHERE a.account_type IN ('revenue', 'expense') GROUP BY a.number),
		member AS (SELECT * FROM unnest($6::text[], $7::int[]) AS m(number, g)),
		grp AS (SELECT k.g, k.revenue, coalesce(sum(n.net), 0) AS net FROM unnest($8::bool[]) WITH ORDINALITY AS k(revenue, g)
			LEFT JOIN member m ON m.g = k.g - 1 LEFT JOIN nets n ON n.number = m.number GROUP BY k.g, k.revenue)
		SELECT g - 1, (CASE WHEN revenue THEN net ELSE -net END)::bigint, (sum(net) OVER (ORDER BY g))::bigint FROM grp
		UNION ALL
		SELECT -1, coalesce(sum(n.net) FILTER (WHERE m.number IS NULL), 0)::bigint, coalesce(sum(n.net), 0)::bigint
			FROM nets n LEFT JOIN member m ON m.number = n.number`,
		q.LegalEntityID, leading, q.FiscalYear, q.PeriodFrom, q.PeriodTo, numbers, group, revenue)
	var i int
	var a GroupAmounts
	_, err = pgx.ForEachRow(rows, []any{&i, &a.Amount, &a.Margin}, func() error {
		if i < 0 {
			out.NotGrouped, out.Result = a.Amount, a.Margin
		} else {
			out.Groups[i] = a
		}
		return nil
	})
	return out, errs.Wrapf(err, "ledger: account groups of %s in %d", q.LegalEntityID, q.FiscalYear)
}
