package controlling

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/csvupload"
	"github.com/mustie7iy/agentic-erp/internal/platform/currency"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// A plan upload (ADR-0050 §8 As built V175) loads a batch from a CSV file
// a planning tool or a spreadsheet wrote: a row per line, the accounts and
// centers by number and code. The file is the batch: its rows replace the
// plan of the centers they name, the same rows again under the key change
// nothing, and the key with other rows is refused, as for a batch sent as
// JSON. Every finding of the file is reported at once, by the row's line.

// planUploadColumns are the file's columns, true for the required ones.
var planUploadColumns = map[string]bool{"fiscal_period": true, "account": true, "amount": true, "currency": true, "cost_center": false,
	"profit_center": false, "quantity": false, "unit": false}

// planUploadLimits are the cash memo upload's (ADR-0051 §7).
var planUploadLimits = csvupload.Limits{Bytes: 1 << 20, Rows: 5000}

// planUploadColumn is the column a batch line's field is read from.
var planUploadColumn = map[string]string{"cost_center_id": "cost_center", "profit_center_id": "profit_center", "account_id": "account",
	"amount.amount": "amount", "amount.currency": "currency", "quantity.value": "quantity", "quantity.unit": "unit"}

// fileAmount is an amount as a file holds it: a point before its decimals,
// no thousands separator.
var fileAmount = regexp.MustCompile(`^-?[0-9]+(\.[0-9]+)?$`)

// lineField is a batch line's field in a refusal.
var lineField = regexp.MustCompile(`^lines\[([0-9]+)\]\.(.+)$`)

func planUploadInvalid(fields ...problem.FieldError) error {
	return problem.Unprocessable("controlling.plan_upload_invalid", "The file's rows are not a plan; nothing was written.",
		fields[:min(len(fields), maxLineErrors)]...)
}

// UploadPlanLines implements POST /v1/plan-uploads.
func (e *Endpoints) UploadPlanLines(ctx context.Context, req *gen.PlanUploadMultipart, _ gen.UploadPlanLinesParams) (gen.UploadPlanLinesRes, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	le, cat, err := e.batchTarget(ctx, tx, req.LegalEntityID, req.PlanCategoryID)
	if err != nil {
		return nil, err
	}
	rows, bad := csvupload.Parse([]byte(req.File), planUploadColumns, planUploadLimits)
	if bad != nil {
		return nil, planUploadInvalid(bad...)
	}
	if len(rows) == 0 {
		return nil, planUploadInvalid(problem.FieldError{Field: "file", Code: "invalid", Message: "at least one row, as a batch has at least one line"})
	}
	f := planFile(rows)
	year := int16(req.FiscalYear)
	lines, err := e.readPlanFile(ctx, tx, le, year, f)
	if err != nil {
		return nil, err
	}
	b, replayed, err := e.apply(ctx, tx, p, cat, le, year, req.BatchKey, lines)
	if err != nil {
		return nil, f.named(err)
	}
	return &gen.PlanBatchHeaders{Response: batchToAPI(b, replayed)}, nil
}

// planFile is a file's rows; the batch it is loaded as has a line per row,
// of the same index.
type planFile []csvupload.Row

// readPlanFile reads the rows as a batch's lines: the accounts and centers
// by their codes, and each line as a batch's. A file with a wrong row is
// refused naming, with what is wrong in the rows, what the ledger refuses
// of the other rows (checkObjects), so that one refusal names every
// finding; a file without one goes on to apply, whose own checks run after
// it recognises a replay.
func (e *Endpoints) readPlanFile(ctx context.Context, tx pgx.Tx, le tenancy.Entity, year int16, f planFile) ([]planLine, error) {
	exp, err := currency.Exponent(ctx, tx, le.LocalCurrency, nil)
	if err != nil {
		return nil, err
	}
	in, bad, err := e.fileLines(ctx, le.ID, exp, f)
	if err != nil {
		return nil, err
	}
	units, err := knownUnits(ctx, tx, in)
	if err != nil {
		return nil, err
	}
	lines, lineBad := parseEach(in, le.LocalCurrency, exp, units, func(i int) int { return f[i].Line })
	var good []planLine
	var goodAt []int
	for i := range lines {
		bad[i] = append(bad[i], lineBad[i]...)
		if len(bad[i]) == 0 {
			good, goodAt = append(good, lines[i]), append(goodAt, i)
		}
	}
	all := slices.Concat(bad...)
	if len(all) == 0 {
		return lines, nil
	}
	if len(good) > 0 {
		_, err := e.checkObjects(ctx, le.ID, year, good, planOf(good), func(j int) string { return uploaded(goodAt[j]) })
		var refused *problem.Problem
		if !errors.As(err, &refused) && err != nil {
			return nil, err
		}
		if refused != nil {
			all = append(all, refused.Errors...)
		}
	}
	return nil, planUploadInvalid(f.fields(all)...)
}

// fileLines are the rows as a batch's lines, with what is wrong in each
// row's codes and figures by its index.
func (e *Endpoints) fileLines(ctx context.Context, le uuid.UUID, exp int, f planFile) ([]gen.PlanBatchLine, [][]problem.FieldError, error) {
	var accounts, costCenters, profitCenters []string
	for _, r := range f {
		accounts = append(accounts, r.Values["account"])
		costCenters = append(costCenters, r.Values["cost_center"])
		profitCenters = append(profitCenters, r.Values["profit_center"])
	}
	codes, err := e.Ledger.PlanCodes(ctx, le, accounts, costCenters, profitCenters)
	if err != nil {
		return nil, nil, err
	}
	in := make([]gen.PlanBatchLine, len(f))
	bad := make([][]problem.FieldError, len(f))
	for i, r := range f {
		in[i], bad[i] = fileLine(i, r.Values, codes, exp)
	}
	return in, bad, nil
}

// fileLine reads a row as a batch's line, naming what is wrong as the
// line's fields; a wrong figure is read as a right one, so that the line's
// own checks do not report it twice.
func fileLine(i int, v map[string]string, codes ledger.PlanCodes, exp int) (gen.PlanBatchLine, []problem.FieldError) {
	var bad []problem.FieldError
	l := gen.PlanBatchLine{Amount: gen.Money{Currency: v["currency"]}}
	var ok bool
	if l.AccountID, ok = byCode(codes.Accounts, "account", v["account"]); !ok {
		bad = append(bad, lineError(i, "account_id", "the number of an account set up in the legal entity"))
	}
	if code := v["cost_center"]; code != "" {
		id, ok := byCode(codes.CostCenters, "cost_center", code)
		l.CostCenterID = gen.NewOptUUID(id)
		if !ok {
			bad = append(bad, lineError(i, "cost_center_id", "the code of a cost center of the legal entity"))
		}
	}
	if code := v["profit_center"]; code != "" {
		id, ok := byCode(codes.ProfitCenters, "profit_center", code)
		l.ProfitCenterID = gen.NewOptUUID(id)
		if !ok {
			bad = append(bad, lineError(i, "profit_center_id", "the code of a profit center"))
		}
	}
	period, err := strconv.ParseInt(v["fiscal_period"], 10, 16)
	if err != nil || period < 1 || period > 16 {
		bad = append(bad, lineError(i, "fiscal_period", "a period, 1 to 16"))
	}
	l.FiscalPeriod = int32(period)
	if l.Amount.Amount, ok = amountOf(v["amount"], exp); !ok {
		bad = append(bad, lineError(i, "amount.amount", fmt.Sprintf("a decimal of at most %d decimals after a point, without a thousands separator, that an amount can hold", exp)))
		l.Amount.Amount, _ = amountOf("0", exp) // read as a right one; "0" is
	}
	q, unit := v["quantity"], v["unit"]
	switch {
	case q != "" && unit != "":
		l.Quantity = gen.NewOptQuantity(gen.Quantity{Value: q, Unit: unit})
	case q != "" || unit != "":
		bad = append(bad, lineError(i, "quantity.value", "a quantity and its unit, or neither"))
	}
	return l, bad
}

// byCode is the id of the code, or, for a code naming nothing, an id of
// its own that is no ledger id: rows naming the same unknown code still
// repeat each other's key, and rows naming different ones do not.
func byCode(codes map[string]uuid.UUID, kind, code string) (uuid.UUID, bool) {
	if id, ok := codes[code]; ok {
		return id, true
	}
	return uuid.NewSHA1(uuid.Nil, []byte(kind+"|"+code)), false
}

// amountOf is a file's amount with exactly the currency's decimals: a
// spreadsheet writes 5000 or 12.5 for 5000.00 and 12.50, and more
// decimals than the currency has are refused rather than rounded, as is
// an amount beyond what one can hold.
func amountOf(s string, exp int) (string, bool) {
	if !fileAmount.MatchString(s) {
		return "", false
	}
	if _, frac, _ := strings.Cut(s, "."); len(frac) > exp {
		return "", false
	}
	m, err := money.ParseDecimal(s, exp)
	if err != nil {
		return "", false
	}
	return m.Plain(exp), true
}

// named is a refusal with the fields of the batch's lines named as the
// file's (fields); the batch's refusal of its lines is the file's.
func (f planFile) named(err error) error {
	var p *problem.Problem
	if !errors.As(err, &p) || len(p.Errors) == 0 {
		return err
	}
	if p.Code == "controlling.plan_batch_invalid" {
		return planUploadInvalid(f.fields(p.Errors)...)
	}
	out := *p
	out.Errors = f.fields(p.Errors)
	return &out
}

// fields names each line's field as rows[N].column, N its row's line in
// the file, in the order of the lines; a field of no line stays first.
func (f planFile) fields(in []problem.FieldError) []problem.FieldError {
	type named struct {
		line  int
		field problem.FieldError
	}
	out := make([]named, len(in))
	for k, fe := range in {
		if m := lineField.FindStringSubmatch(fe.Field); m != nil {
			i, _ := strconv.Atoi(m[1]) // the pattern's digits, a line's index
			out[k].line = f[i].Line
			fe.Field = fmt.Sprintf("rows[%d].%s", f[i].Line, cmp.Or(planUploadColumn[m[2]], m[2]))
		}
		out[k].field = fe
	}
	slices.SortStableFunc(out, func(a, b named) int { return cmp.Compare(a.line, b.line) })
	fields := make([]problem.FieldError, len(out))
	for k, n := range out {
		fields[k] = n.field
	}
	return fields
}
