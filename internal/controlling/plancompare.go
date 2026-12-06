package controlling

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/apitypes"
	"github.com/mustie7iy/agentic-erp/internal/platform/errs"
	"github.com/mustie7iy/agentic-erp/internal/platform/idref"
	"github.com/mustie7iy/agentic-erp/internal/platform/pagination"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// Two planning versions compared line by line (ADR-0050 §8, As built
// T93b). A version is a plan category's current plan of a company and
// fiscal year, so a comparison names two categories, one company and one
// year: both versions are in the company's local currency, the only one a
// plan line has, and their periods are the same year's. A page is the
// first keys of either version's lines after the page's start: each side
// reads its first lines in key order, one more than the page, and the two
// are joined on the key, as plan against actual merges plan and actual.
// The first page also sums every line the filters select, per account.

// pcKind is a kind of center a comparison is by: plan against actual's
// kind (plan_line's column naming the center and the ledger's centers of
// a center or node), the operation (the page token's scope) and the other
// kind's column, null on every line of this kind (a line names one center
// at most, plan_line_at_most_one_center). The comparison on accounts
// without a center (V169, withoutCenter) has no center column: its lines
// have both columns null, and each row's center reads as noCenter.
type pcKind struct {
	center           paKind
	operation, other string
	withoutCenter    bool
}

var (
	compareByCostCenter   = pcKind{center: byCostCenter, operation: "listCostCenterPlanComparison", other: "profit_center_id"}
	compareByProfitCenter = pcKind{center: byProfitCenter, operation: "listProfitCenterPlanComparison", other: "cost_center_id"}
	compareByAccount      = pcKind{center: paKind{centers: noCenters}, operation: "listAccountPlanComparison", withoutCenter: true}
)

// withoutCenterSQL selects the plan lines on an account without a center
// (V169): a batch replaces them together, a comparison and the close's
// variance read them as one kind.
const withoutCenterSQL = "cost_center_id IS NULL AND profit_center_id IS NULL"

// noCenter is the center of a line without one in a comparison's key, so
// that the two versions join and the page's cursor compares as on centers.
const noCenter = "'00000000-0000-0000-0000-000000000000'::uuid"

// noCenters is the account comparison's center filter: none, every line.
func noCenters(Ledger, context.Context, *uuid.UUID, *uuid.UUID) ([]uuid.UUID, bool, error) {
	return nil, true, nil
}

// centerSQL is the expression of a line's center in the comparison's key.
func (k pcKind) centerSQL() string {
	if k.withoutCenter {
		return noCenter
	}
	return pgx.Identifier{k.center.column}.Sanitize()
}

// kindSQL is the condition selecting the kind's lines: its center's
// column set and the other's null, or for accounts without a center both
// null.
func (k pcKind) kindSQL() string {
	if k.withoutCenter {
		return withoutCenterSQL
	}
	return k.centerSQL() + " IS NOT NULL AND " + pgx.Identifier{k.other}.Sanitize() + " IS NULL"
}

// The versions a line can be missing in (missing_in).
const (
	missingInFirst  = "plan_category"
	missingInSecond = "compare_plan_category"
)

// pcCursor is the key of the last row of a page.
type pcCursor struct {
	Center  uuid.UUID `json:"c"`
	Account uuid.UUID `json:"a"`
	Period  int16     `json:"p"`
}

// pcParams are the parameters both operations take.
type pcParams struct {
	category, compare, legalEntity uuid.UUID
	year                           int32
	from, to, size                 gen.OptInt32
	center, node, account          *uuid.UUID
	token                          gen.OptString
}

// pcQuery is a page's request, its filters resolved.
type pcQuery struct {
	kind                  pcKind
	category, compare, le uuid.UUID
	year, from, to        int16
	centers               []uuid.UUID
	account               *uuid.UUID
	after                 *pcCursor
	scope                 string
	size                  int
	currency              string
	exp                   int
	centerFilter, noRows  bool
}

// pcLine is a key with each version's line, nil where it has none.
type pcLine struct {
	center, account uuid.UUID
	period          int16
	first, second   *money.Minor
}

// pcRow is a row as the API shows it, whichever its kind of center.
type pcRow struct {
	center, account             uuid.UUID
	period                      int16
	amount, compare, difference gen.Money
	percent                     gen.OptDecimal
	missing                     gen.OptString
}

// pcPage is a page: its query, its rows, the totals of the first page,
// what names the centers and accounts, and the next page's token.
type pcPage struct {
	q        pcQuery
	rows     []pcRow
	totals   gen.OptPlanComparisonTotals
	centers  map[uuid.UUID]ledger.CenterName
	accounts map[uuid.UUID]ledger.AccountRef
	next     gen.OptString
}

// ListCostCenterPlanComparison implements GET /v1/cost-center-plan-comparison.
func (e *Endpoints) ListCostCenterPlanComparison(ctx context.Context, params gen.ListCostCenterPlanComparisonParams) (gen.ListCostCenterPlanComparisonRes, error) {
	p, err := e.planComparison(ctx, compareByCostCenter, costCenterComparisonParams(params))
	if err != nil {
		return nil, err
	}
	return &gen.CostCenterPlanComparisonPage{Items: pcItems(p, func(item *gen.CostCenterPlanComparison, id uuid.UUID, n ledger.CenterName) {
		item.SetCostCenterID(id)
		item.SetCostCenterCode(n.Code)
		item.SetCostCenterName(n.Name)
	}), Totals: p.totals, NextPageToken: p.next}, nil
}

// ListAccountPlanComparison implements GET /v1/account-plan-comparison
// (V169): the versions' lines without a center, one row per account and
// period.
func (e *Endpoints) ListAccountPlanComparison(ctx context.Context, params gen.ListAccountPlanComparisonParams) (gen.ListAccountPlanComparisonRes, error) {
	p, err := e.planComparison(ctx, compareByAccount, pcParams{category: params.PlanCategoryID, compare: params.ComparePlanCategoryID,
		legalEntity: params.LegalEntityID, year: params.FiscalYear, from: params.FiscalPeriodFrom, to: params.FiscalPeriodTo, size: params.PageSize,
		token: params.PageToken, account: apitypes.Ptr[uuid.UUID](params.AccountID)})
	if err != nil {
		return nil, err
	}
	return &gen.AccountPlanComparisonPage{Items: pcItems(p, func(*gen.AccountPlanComparison, uuid.UUID, ledger.CenterName) {}), Totals: p.totals,
		NextPageToken: p.next}, nil
}

// ListProfitCenterPlanComparison implements GET /v1/profit-center-plan-comparison.
func (e *Endpoints) ListProfitCenterPlanComparison(ctx context.Context, params gen.ListProfitCenterPlanComparisonParams) (gen.ListProfitCenterPlanComparisonRes, error) {
	p, err := e.planComparison(ctx, compareByProfitCenter, profitCenterComparisonParams(params))
	if err != nil {
		return nil, err
	}
	return &gen.ProfitCenterPlanComparisonPage{Items: pcItems(p, func(item *gen.ProfitCenterPlanComparison, id uuid.UUID, n ledger.CenterName) {
		item.SetProfitCenterID(id)
		item.SetProfitCenterCode(n.Code)
		item.SetProfitCenterName(n.Name)
	}), Totals: p.totals, NextPageToken: p.next}, nil
}

func costCenterComparisonParams(p gen.ListCostCenterPlanComparisonParams) pcParams {
	return pcParams{category: p.PlanCategoryID, compare: p.ComparePlanCategoryID, legalEntity: p.LegalEntityID, year: p.FiscalYear,
		from: p.FiscalPeriodFrom, to: p.FiscalPeriodTo, size: p.PageSize, token: p.PageToken, center: apitypes.Ptr[uuid.UUID](p.CostCenterID),
		node: apitypes.Ptr[uuid.UUID](p.HierarchyNodeID), account: apitypes.Ptr[uuid.UUID](p.AccountID)}
}

func profitCenterComparisonParams(p gen.ListProfitCenterPlanComparisonParams) pcParams {
	return pcParams{category: p.PlanCategoryID, compare: p.ComparePlanCategoryID, legalEntity: p.LegalEntityID, year: p.FiscalYear,
		from: p.FiscalPeriodFrom, to: p.FiscalPeriodTo, size: p.PageSize, token: p.PageToken, center: apitypes.Ptr[uuid.UUID](p.ProfitCenterID),
		node: apitypes.Ptr[uuid.UUID](p.HierarchyNodeID), account: apitypes.Ptr[uuid.UUID](p.AccountID)}
}

// pcItem is what both operations' rows have in common, as the generated
// code sets it; the center is set by each kind's own setter.
type pcItem[T any] interface {
	*T
	SetPlanCategoryID(uuid.UUID)
	SetComparePlanCategoryID(uuid.UUID)
	SetLegalEntityID(uuid.UUID)
	SetFiscalYear(int32)
	SetFiscalPeriod(int32)
	SetAccountID(uuid.UUID)
	SetAccountNumber(string)
	SetAccountName(string)
	SetAmount(gen.Money)
	SetCompareAmount(gen.Money)
	SetDifference(gen.Money)
	SetDifferencePercent(gen.OptDecimal)
	SetMissingIn(gen.OptString)
}

// pcItems are the page's rows as the operation's items, each center and
// account named beside its id.
func pcItems[T any, P pcItem[T]](p pcPage, setCenter func(P, uuid.UUID, ledger.CenterName)) []T {
	out := make([]T, len(p.rows))
	for i, r := range p.rows {
		item := P(&out[i])
		item.SetPlanCategoryID(p.q.category)
		item.SetComparePlanCategoryID(p.q.compare)
		item.SetLegalEntityID(p.q.le)
		item.SetFiscalYear(int32(p.q.year))
		item.SetFiscalPeriod(int32(r.period))
		setCenter(item, r.center, p.centers[r.center])
		item.SetAccountID(r.account)
		item.SetAccountNumber(p.accounts[r.account].Number)
		item.SetAccountName(p.accounts[r.account].Name)
		item.SetAmount(r.amount)
		item.SetCompareAmount(r.compare)
		item.SetDifference(r.difference)
		item.SetDifferencePercent(r.percent)
		item.SetMissingIn(r.missing)
	}
	return out
}

// planComparison is a page of two versions compared by the kind of center.
func (e *Endpoints) planComparison(ctx context.Context, k pcKind, params pcParams) (pcPage, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return pcPage{}, err
	}
	q, err := e.planComparisonQuery(ctx, tx, k, params)
	if err != nil || q.noRows {
		return pcPage{q: q}, err
	}
	lines, err := q.lines(ctx, tx)
	if err != nil {
		return pcPage{}, err
	}
	p := pcPage{q: q, rows: make([]pcRow, 0, min(len(lines), q.size))}
	if len(lines) > q.size {
		lines = lines[:q.size]
		last := lines[q.size-1]
		tok, _ := e.Pages.Encode(q.scope, pcCursor{Center: last.center, Account: last.account, Period: last.period}) // uuids and a number always encode
		p.next.SetTo(tok)
	}
	for _, l := range lines {
		row, err := q.toAPI(l)
		if err != nil {
			return pcPage{}, err
		}
		p.rows = append(p.rows, row)
	}
	accounts := idref.Of(p.rows, func(r pcRow) *uuid.UUID { return &r.account })
	if q.after == nil {
		totals, err := q.totals(ctx, tx)
		if err != nil {
			return pcPage{}, err
		}
		p.totals.SetTo(totals)
		accounts = append(accounts, idref.Of(totals.Accounts, func(a gen.PlanComparisonAccountTotal) *uuid.UUID { return &a.AccountID })...)
	}
	var centers []uuid.UUID // none on accounts without a center
	if !k.withoutCenter {
		centers = idref.Of(p.rows, func(r pcRow) *uuid.UUID { return &r.center })
	}
	p.centers, p.accounts, err = e.names(ctx, centers, accounts)
	if err != nil {
		return pcPage{}, err
	}
	p.nameTotals()
	return p, nil
}

// nameTotals names each account of the totals, if the page has them.
func (p *pcPage) nameTotals() {
	for i := range p.totals.Value.Accounts {
		a := &p.totals.Value.Accounts[i]
		a.AccountNumber, a.AccountName = p.accounts[a.AccountID].Number, p.accounts[a.AccountID].Name
	}
}

// planComparisonQuery resolves the request: the page, the periods, the
// versions (the same category twice is refused), the legal entity (none
// when the caller cannot act in it), the categories (none when either does
// not exist) and the centers of the center or node asked for.
func (e *Endpoints) planComparisonQuery(ctx context.Context, tx pgx.Tx, k pcKind, params pcParams) (pcQuery, error) {
	size, err := pagination.Size(params.size.Value, params.size.Set)
	if err != nil {
		return pcQuery{}, err
	}
	from, to, err := periodRange(params.from, params.to)
	if err != nil {
		return pcQuery{}, err
	}
	if params.compare == params.category {
		return pcQuery{}, problem.Unprocessable("controlling.plan_comparison_same_version", "A version is compared with another plan category's.",
			problem.FieldError{Field: "compare_plan_category_id", Code: "same_version", Message: "another plan category than plan_category_id"})
	}
	q := pcQuery{kind: k, category: params.category, compare: params.compare, le: params.legalEntity, year: int16(params.year), from: from, to: to,
		account: params.account, size: size, scope: fmt.Sprintf("%s|%s|%s|%s|%d|%d|%d|%v|%v|%v", k.operation, params.category, params.compare,
			params.legalEntity, params.year, from, to, params.center, params.node, params.account)}
	if params.token.Set {
		q.after = &pcCursor{}
		if err := e.Pages.Decode(q.scope, params.token.Value, q.after); err != nil {
			return pcQuery{}, err
		}
	}
	le, exp, ok, err := e.company(ctx, tx, params.legalEntity)
	if err != nil || !ok {
		return pcQuery{noRows: true}, err
	}
	q.currency, q.exp = le.LocalCurrency, exp
	var known int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM controlling.plan_category WHERE id IN ($1, $2)`, q.category, q.compare).Scan(&known); err != nil {
		return pcQuery{}, fmt.Errorf("controlling: plan categories %s and %s: %w", q.category, q.compare, err)
	}
	if known < 2 {
		return pcQuery{noRows: true}, nil
	}
	q.centers, ok, err = k.center.centers(e.Ledger, ctx, params.center, params.node)
	q.centerFilter, q.noRows = q.centers != nil, !ok
	return q, err
}

// filter is the condition both versions' lines and the totals are read by
// ($3 the legal entity to $9 the account): the current lines of the kind
// (kindSQL: the other kind's column null, which every such line has, so
// the reads follow the plan's index, plan_line_once) in the periods, of
// the centers and the account asked for.
func (q pcQuery) filter() string {
	return `legal_entity_id = $3 AND fiscal_year = $4 AND fiscal_period BETWEEN $5 AND $6 AND replaced_by_batch_id IS NULL
		AND ` + q.kind.kindSQL() + ` AND (NOT $7 OR ` + q.kind.centerSQL() + ` = ANY($8)) AND ($9::uuid IS NULL OR account_id = $9)`
}

// lines are the page's lines and one more, if there is one: each version's
// first lines after the page's start ($10 to $12) in key order, at most
// $13, joined on the key. Ordered by both centers' columns, the index's
// order, which is the kind's center's since the other is null; planned per
// call (pagination.PlanPerCall), as plan against actual's rows are.
func (q pcQuery) lines(ctx context.Context, tx pgx.Tx) ([]pcLine, error) {
	center := q.kind.centerSQL()
	version := func(category string) string {
		return `SELECT ` + center + ` AS center_id, account_id, fiscal_period, amount FROM controlling.plan_line
			WHERE category_id = ` + category + ` AND ` + q.filter() + `
				AND ($10::uuid IS NULL OR (` + center + `, account_id, fiscal_period) > ($10, $11::uuid, $12::smallint))
			ORDER BY cost_center_id, profit_center_id, account_id, fiscal_period LIMIT $13`
	}
	var afterCenter, afterAccount *uuid.UUID
	var afterPeriod *int16
	if a := q.after; a != nil {
		afterCenter, afterAccount, afterPeriod = &a.Center, &a.Account, &a.Period
	}
	rows, _ := tx.Query(ctx, `SELECT coalesce(a.center_id, b.center_id), coalesce(a.account_id, b.account_id), coalesce(a.fiscal_period, b.fiscal_period),
			a.amount, b.amount
		FROM (`+version("$1")+`) a FULL JOIN (`+version("$2")+`) b
			ON a.center_id = b.center_id AND a.account_id = b.account_id AND a.fiscal_period = b.fiscal_period
		ORDER BY 1, 2, 3 LIMIT $13`, pagination.PlanPerCall,
		q.category, q.compare, q.le, q.year, q.from, q.to, q.centerFilter, q.centers, q.account, afterCenter, afterAccount, afterPeriod, q.size+1)
	lines, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (pcLine, error) {
		var l pcLine
		return l, errs.Wrapf(r.Scan(&l.center, &l.account, &l.period, &l.first, &l.second), "scan plan comparison")
	})
	if err != nil {
		return nil, fmt.Errorf("controlling: plans %s and %s of %s in %d: %w", q.category, q.compare, q.le, q.year, err)
	}
	return lines, nil
}

// toAPI is a line with the difference (the second version's amount less
// the first's, a missing line counting as zero) and the difference in
// percent of the first's, as plan against actual gives its variance
// (money.PercentOf: exact, two decimals, none on zero).
func (q pcQuery) toAPI(l pcLine) (pcRow, error) {
	row := pcRow{center: l.center, account: l.account, period: l.period}
	var first, second money.Minor
	switch {
	case l.first == nil:
		row.missing.SetTo(missingInFirst)
		second = *l.second
	case l.second == nil:
		row.missing.SetTo(missingInSecond)
		first = *l.first
	default:
		first, second = *l.first, *l.second
	}
	var difference money.Minor
	var err error
	if row.amount, row.compare, row.difference, difference, err = q.compared(first, second); err != nil {
		return pcRow{}, fmt.Errorf("controlling: difference of %s on %s in period %d: %w", l.center, l.account, l.period, err)
	}
	if first != 0 {
		row.percent.SetTo(gen.Decimal(money.PercentOf(difference, first)))
	}
	return row, nil
}

// pcSums are an account's lines in each version summed.
type pcSums struct {
	account       uuid.UUID
	first, second money.Minor
}

// accountSums sums every line the filters select per account, in the
// order of the account's id. PostgreSQL sums bigints exactly (numeric);
// a sum an amount cannot hold fails the read rather than wraps.
func (q pcQuery) accountSums(ctx context.Context, tx pgx.Tx) ([]pcSums, error) {
	rows, _ := tx.Query(ctx, `SELECT account_id, coalesce(sum(amount) FILTER (WHERE category_id = $1), 0)::text,
			coalesce(sum(amount) FILTER (WHERE category_id = $2), 0)::text
		FROM controlling.plan_line WHERE category_id IN ($1, $2) AND `+q.filter()+`
		GROUP BY account_id ORDER BY account_id`, pagination.PlanPerCall,
		q.category, q.compare, q.le, q.year, q.from, q.to, q.centerFilter, q.centers, q.account)
	sums, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (pcSums, error) {
		var s pcSums
		var first, second string
		err := r.Scan(&s.account, &first, &second)
		if err == nil {
			s.first, err = money.ParseDecimal(first, 0)
		}
		if err == nil {
			s.second, err = money.ParseDecimal(second, 0)
		}
		return s, errs.Wrapf(err, "plan comparison sums of %s", s.account)
	})
	if err != nil {
		return nil, fmt.Errorf("controlling: totals of plans %s and %s of %s in %d: %w", q.category, q.compare, q.le, q.year, err)
	}
	return sums, nil
}

// totals are the accounts' sums, each with its difference, and the sums
// over all accounts with theirs (money.Sum and money.Diff, which fail
// rather than wrap).
func (q pcQuery) totals(ctx context.Context, tx pgx.Tx) (gen.PlanComparisonTotals, error) {
	accounts, err := q.accountSums(ctx, tx)
	if err != nil {
		return gen.PlanComparisonTotals{}, err
	}
	out := gen.PlanComparisonTotals{Accounts: make([]gen.PlanComparisonAccountTotal, len(accounts))}
	firsts, seconds := make([]money.Minor, len(accounts)), make([]money.Minor, len(accounts))
	for i, a := range accounts {
		firsts[i], seconds[i] = a.first, a.second
		out.Accounts[i] = gen.PlanComparisonAccountTotal{AccountID: a.account}
		if out.Accounts[i].Amount, out.Accounts[i].CompareAmount, out.Accounts[i].Difference, _, err = q.compared(a.first, a.second); err != nil {
			return gen.PlanComparisonTotals{}, fmt.Errorf("controlling: totals of %s: %w", a.account, err)
		}
	}
	first, err := money.Sum(firsts...)
	if err != nil {
		return gen.PlanComparisonTotals{}, fmt.Errorf("controlling: total of plan %s: %w", q.category, err)
	}
	second, err := money.Sum(seconds...)
	if err != nil {
		return gen.PlanComparisonTotals{}, fmt.Errorf("controlling: total of plan %s: %w", q.compare, err)
	}
	if out.Amount, out.CompareAmount, out.Difference, _, err = q.compared(first, second); err != nil {
		return gen.PlanComparisonTotals{}, fmt.Errorf("controlling: totals: %w", err)
	}
	return out, nil
}

// compared is two versions' amounts and their difference as the API shows
// them, and the difference itself, which a line's percent is taken of
// (the totals show none).
func (q pcQuery) compared(first, second money.Minor) (a, b, difference gen.Money, d money.Minor, err error) {
	d, err = money.Diff(second, first)
	if err != nil {
		return gen.Money{}, gen.Money{}, gen.Money{}, 0, err
	}
	return apitypes.Money(first, q.currency, q.exp), apitypes.Money(second, q.currency, q.exp), apitypes.Money(d, q.currency, q.exp), d, nil
}
