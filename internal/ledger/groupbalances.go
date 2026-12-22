package ledger

import (
	"bytes"
	"context"
	"maps"
	"slices"
	"strconv"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/errs"
	"github.com/mustie7iy/agentic-erp/internal/platform/pagination"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// The margin report's levels (ADR-0075 As built V163): a company's
// account groups added up from its income statement accounts' balances,
// the trial balance's figures (the projected period balances and the
// lines the projector has not reached), in one statement, every sum a
// bigint, so one beyond it fails the read rather than wrap. The levels by
// profitability segment and by hierarchy node (V164) add up the same
// groups per segment and per node with the same statement's end
// (groupFigures).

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

// IsZero says whether every figure is zero, as a row the reports leave out
// has.
func (g Groups) IsZero() bool {
	for _, a := range g.Groups {
		if a.Amount != 0 || a.Margin != 0 {
			return false
		}
	}
	return g.NotGrouped == 0 && g.Result == 0
}

// The kinds of set a groupFigures statement adds up: the company's (or a
// selection's) whole figures, what its rows leave of them, and the rows,
// each by its key.
const (
	setWhole = iota
	setRest
	setRow
	setCompared // a company's comparison (V165)
)

// Each kind of set as the statement writes it.
var (
	sqlWhole    = strconv.Itoa(setWhole)
	sqlRest     = strconv.Itoa(setRest)
	sqlRow      = strconv.Itoa(setRow)
	sqlCompared = strconv.Itoa(setCompared)
)

// noKey is the key of the sets that are not rows.
const noKey = `'00000000-0000-0000-0000-000000000000'::uuid`

// incomeAccount keeps an account (aliased a) of the income statement,
// which the groups, what no group holds and the result are read on.
const incomeAccount = `a.account_type IN ('revenue', 'expense')`

// groupFigures is the end of a statement that adds up account groups per
// set. The statement's CTEs before it are sets (kind, key, number, net),
// the credits less debits of each account by its number in each set, and
// keys (kind, key), every set to answer, with nets or without; m, g and r
// are the placeholders of each grouped account's number, its group's index
// and each group's kind (revenue or not). Per set it gives each group's
// amount and running margin (group index from 0), and, as group -1, what
// no group holds and the whole; every sum a bigint.
func groupFigures(m, g, r string) string {
	return `member AS (SELECT * FROM unnest(` + m + `::text[], ` + g + `::int[]) AS m(number, g)),
		kinds AS (SELECT * FROM unnest(` + r + `::bool[]) WITH ORDINALITY AS k(revenue, g)),
		grp AS (SELECT s.kind, s.key, k.g, k.revenue, coalesce(sum(n.net), 0) AS net FROM keys s CROSS JOIN kinds k
			LEFT JOIN member m ON m.g = k.g - 1 LEFT JOIN sets n ON n.kind = s.kind AND n.key = s.key AND n.number = m.number
			GROUP BY s.kind, s.key, k.g, k.revenue)
		SELECT kind, key, g - 1, (CASE WHEN revenue THEN net ELSE -net END)::bigint, (sum(net) OVER (PARTITION BY kind, key ORDER BY g))::bigint FROM grp
		UNION ALL
		SELECT s.kind, s.key, -1, coalesce(sum(n.net) FILTER (WHERE m.number IS NULL), 0)::bigint, coalesce(sum(n.net), 0)::bigint
			FROM keys s LEFT JOIN sets n ON n.kind = s.kind AND n.key = s.key LEFT JOIN member m ON m.number = n.number GROUP BY s.kind, s.key
		ORDER BY 1, 2, 3`
}

// restSet is the set of what a selection's rows leave of its whole: the
// nets of whole (number, net) less those of inside (number, net), by
// account number.
func restSet(whole, inside string) string {
	return `SELECT ` + sqlRest + `, ` + noKey + `, coalesce(w.number, i.number), coalesce(w.net, 0) - coalesce(i.net, 0)
		FROM (` + whole + `) w FULL JOIN (` + inside + `) i ON i.number = w.number`
}

// rowKeys are the keys of a statement with rows: the whole, the rest and
// each row's key that rows (key) gives.
func rowKeys(rows string) string {
	return `SELECT ` + sqlWhole + ` AS kind, ` + noKey + ` AS key UNION ALL SELECT ` + sqlRest + `, ` + noKey + ` UNION ALL SELECT ` + sqlRow + `, key FROM (` + rows + `) r`
}

// groupArgs are groupFigures' arguments: each grouped account's number,
// its group's index and each group's kind.
func groupArgs(groups []AccountGroup) (numbers []string, group []int32, revenue []bool) {
	revenue = make([]bool, len(groups))
	for i, g := range groups {
		revenue[i] = g.Revenue
		for _, n := range g.Numbers {
			numbers, group = append(numbers, n), append(group, int32(i))
		}
	}
	return numbers, group, revenue
}

// setKey names a set of a groupFigures statement.
type setKey struct {
	kind int
	key  uuid.UUID
}

// figures are a groupFigures statement's groups by set.
type figures struct {
	groups int
	sets   map[setKey]*Groups
}

// scanFigures reads a groupFigures statement's rows.
func scanFigures(rows pgx.Rows, groups int) (figures, error) {
	out := figures{groups: groups, sets: map[setKey]*Groups{}}
	var k setKey
	var i int
	var a GroupAmounts
	_, err := pgx.ForEachRow(rows, []any{&k.kind, &k.key, &i, &a.Amount, &a.Margin}, func() error {
		g := out.sets[k]
		if g == nil {
			g = &Groups{Groups: make([]GroupAmounts, groups)}
			out.sets[k] = g
		}
		if i < 0 {
			g.NotGrouped, g.Result = a.Amount, a.Margin
		} else {
			g.Groups[i] = a
		}
		return nil
	})
	return out, errs.Wrapf(err, "ledger: account group figures")
}

// of is a set's groups; a set the statement did not answer, as none is
// without a leading ledger, has zeros.
func (f figures) of(kind int, key uuid.UUID) Groups {
	if g, ok := f.sets[setKey{kind, key}]; ok {
		return *g
	}
	return Groups{Groups: make([]GroupAmounts, f.groups)}
}

// Comparison is what a company's groups are compared with (V165): the
// same periods of the fiscal year before (PreviousYear), or else a plan's
// amounts per account, debit positive as plan lines are.
type Comparison struct {
	PreviousYear bool
	Plan         map[uuid.UUID]money.Minor
}

// ComparedGroupBalances reads the leading ledger's figures of the account
// groups (a tenant without a leading ledger has none) and, with c, the
// comparison's in the same statement, so the year before's are of the
// same database state; without c, compared has zeros. It is planned per
// call (pagination.PlanPerCall): a plan generic over the year would not
// see that the comparison reads the year before.
func (AssignmentBalances) ComparedGroupBalances(ctx context.Context, q GroupsQuery, c *Comparison) (actual, compared Groups, err error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return Groups{}, Groups{}, err
	}
	none := figures{groups: len(q.Groups)}
	leading, ok, err := ledgerOrLeading(ctx, tx, nil)
	if err != nil || !ok {
		return none.of(setWhole, uuid.Nil), none.of(setCompared, uuid.Nil), err
	}
	numbers, group, revenue := groupArgs(q.Groups)
	// $1-$5 are marginCompany's; $6-$8 groupFigures'; $9 and $10 a plan's
	// accounts and amounts.
	args := []any{q.LegalEntityID, leading, q.FiscalYear, q.PeriodFrom, q.PeriodTo, numbers, group, revenue}
	sets, keys := byNumber(sqlWhole, marginCompany), `SELECT `+sqlWhole+` AS kind, `+noKey+` AS key`
	if c != nil {
		nets := companyNets("$3 - 1")
		if !c.PreviousYear {
			nets = `SELECT account_id, -amount AS net FROM unnest($9::uuid[], $10::bigint[]) AS p(account_id, amount)`
			accounts, amounts := planArgs(c.Plan)
			args = append(args, accounts, amounts)
		}
		sets += ` UNION ALL ` + byNumber(sqlCompared, nets)
		keys += ` UNION ALL SELECT ` + sqlCompared + `, ` + noKey
	}
	rows, _ := tx.Query(ctx, `WITH sets AS MATERIALIZED (`+sets+`), keys AS (`+keys+`), `+groupFigures("$6", "$7", "$8"),
		append([]any{pagination.PlanPerCall}, args...)...)
	f, err := scanFigures(rows, len(q.Groups))
	return f.of(setWhole, uuid.Nil), f.of(setCompared, uuid.Nil), errs.Wrapf(err, "ledger: account groups of %s in %d", q.LegalEntityID, q.FiscalYear)
}

// byNumber is a set of kind: the nets (account_id, net) on income
// statement accounts, by account number.
func byNumber(kind, nets string) string {
	return `SELECT ` + kind + ` AS kind, ` + noKey + ` AS key, a.number, sum(u.net) AS net
		FROM (` + nets + `) u JOIN ledger.gl_account a ON a.id = u.account_id WHERE ` + incomeAccount + ` GROUP BY a.number`
}

// planArgs are a plan's accounts and amounts as two arrays, by account.
func planArgs(plan map[uuid.UUID]money.Minor) (accounts []uuid.UUID, amounts []int64) {
	accounts = slices.SortedFunc(maps.Keys(plan), func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) })
	amounts = make([]int64, len(accounts))
	for i, a := range accounts {
		amounts[i] = int64(plan[a])
	}
	return accounts, amounts
}
