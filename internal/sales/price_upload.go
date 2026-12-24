package sales

import (
	"cmp"
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/platform/csvupload"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// A price upload (V276) is a CSV file of price records of one company, a
// row per record, in the format and bounds of every upload of the product
// (csvupload.DefaultLimits: UTF-8, at most 1 MB and 5,000 rows, a header
// row naming the columns in any order). A row is checked as
// createSalesPrice checks a record, its customer named by number; a scale
// is recorded one record at a time (createSalesPrice), not uploaded.

// priceUploadColumns are the file's columns, true for the required ones.
var priceUploadColumns = map[string]bool{"item_key": true, "valid_from": true, "valid_to": false, "customer_number": false, "price_group": false,
	"condition_type": false, "unit": false, "unit_price": false, "price_unit": false, "percent": false, "amount": false, "currency": false}

// priceUploadFields are the columns a record's field is read from, where
// they are not the field's own name.
var priceUploadFields = map[string]string{"unit_price.amount": "unit_price", "unit_price.currency": "currency", "amount.amount": "amount",
	"amount.currency": "currency", "customer_id": "customer_number"}

func priceUploadInvalid(bad []problem.FieldError) error {
	return batchInvalid("sales.price_upload_invalid", "The file's rows are not all valid price records; nothing was recorded.", bad)
}

// PreviewPriceUpload checks a file of price records of the company and
// answers the records it would record, writing nothing.
func (e *Endpoints) PreviewPriceUpload(ctx context.Context, legalEntity uuid.UUID, reason string, file []byte) (tenancy.Entity, []Proposal, error) {
	b, err := e.planUpload(ctx, legalEntity, reason, file)
	return b.le, b.shown, err
}

// UploadPrices records a file of price records of the company, a record
// per row in the file's order, all in the request's transaction.
func (e *Endpoints) UploadPrices(ctx context.Context, legalEntity uuid.UUID, reason string, file []byte) (PriceBatch, error) {
	b, err := e.planUpload(ctx, legalEntity, reason, file)
	if err != nil {
		return PriceBatch{}, err
	}
	return recordBatch(ctx, BatchUpload, reason, b)
}

// planUpload checks an upload: its reason, its company, the file and each
// row, every wrong field named rows[N].column, N the file's line (422
// sales.price_upload_invalid).
func (e *Endpoints) planUpload(ctx context.Context, legalEntity uuid.UUID, reason string, file []byte) (planned, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return planned{}, err
	}
	if err := requireReason(reason); err != nil {
		return planned{}, err
	}
	le, err := e.company(ctx, legalEntity)
	if err != nil {
		return planned{}, err
	}
	rows, bad := csvupload.Parse(file, priceUploadColumns, csvupload.Limits{Bytes: csvupload.DefaultLimits.Bytes, Rows: maxBatchRecords})
	if bad != nil {
		return planned{}, priceUploadInvalid(bad)
	}
	if len(rows) == 0 {
		return planned{}, priceUploadInvalid([]problem.FieldError{{Field: "file", Code: "invalid", Message: "at least one row, a price record"}})
	}
	ins := make([]PriceInput, len(rows))
	for i, row := range rows {
		in, wrong, err := e.uploadRow(ctx, le.ID, row)
		if err != nil {
			return planned{}, err
		}
		ins[i], bad = in, append(bad, wrong...)
	}
	if len(bad) > 0 {
		return planned{}, priceUploadInvalid(bad)
	}
	records, bad, err := e.checkAll(ctx, tx, le, ins, func(i int, f string) string {
		return fmt.Sprintf("rows[%d].%s", rows[i].Line, cmp.Or(priceUploadFields[f], f))
	})
	if err != nil {
		return planned{}, err
	}
	if len(bad) > 0 {
		return planned{}, priceUploadInvalid(bad)
	}
	return planned{tx: tx, p: p, le: le, records: records, shown: proposals(records, func(i int) int { return rows[i].Line }, func(int) *Price { return nil })}, nil
}

// uploadRow reads a row as a record's input: its days, its price unit, its
// customer by number and its rates by the columns it fills, the currency
// with the one rate that is an amount. What cannot be read is named by
// its column; the rest is checkPrice's.
func (e *Endpoints) uploadRow(ctx context.Context, le uuid.UUID, row csvupload.Row) (PriceInput, []problem.FieldError, error) {
	v := row.Values
	in := PriceInput{LegalEntityID: le, ItemKey: v["item_key"], PriceGroup: optional(v["price_group"]), ConditionType: optional(v["condition_type"]),
		Unit: optional(v["unit"]), Percent: optional(v["percent"])}
	var bad []problem.FieldError
	wrong := func(column, message string) {
		bad = append(bad, problem.FieldError{Field: fmt.Sprintf("rows[%d].%s", row.Line, column), Code: "invalid", Message: message})
	}
	var err error
	if in.ValidFrom, err = time.Parse(time.DateOnly, v["valid_from"]); err != nil {
		wrong("valid_from", "a day, YYYY-MM-DD")
	}
	if s := v["valid_to"]; s != "" {
		d, err := time.Parse(time.DateOnly, s)
		in.ValidTo = &d
		if err != nil {
			wrong("valid_to", "a day, YYYY-MM-DD")
		}
	}
	if s := v["price_unit"]; s != "" {
		n, err := strconv.ParseInt(s, 10, 32)
		unit := int32(n)
		in.PriceUnit = &unit
		if err != nil || n < 1 {
			wrong("price_unit", "a whole number of at least 1")
		}
	}
	if s := v["unit_price"]; s != "" {
		in.UnitPrice = &Amount{Value: s, Currency: v["currency"]}
	}
	if s := v["amount"]; s != "" {
		in.Amount = &Amount{Value: s, Currency: v["currency"]}
	}
	if number := v["customer_number"]; number != "" {
		found, err := e.Finder.FindCustomers(ctx, number, "")
		if err != nil {
			return PriceInput{}, nil, fmt.Errorf("sales: customer %s of an uploaded price: %w", number, err)
		}
		for _, f := range found {
			if f.Number == number {
				in.CustomerID = &f.ID
			}
		}
		if in.CustomerID == nil {
			wrong("customer_number", "the number of a business partner")
		}
	}
	return in, bad, nil
}

// optional is a column's value, nil when the row leaves it empty.
func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
