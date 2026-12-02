package controlling

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/clock"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// Numbers issues and checks document numbers from the tenant's number
// ranges (configuration.Numbers): an internal order's code from its
// type's range (ADR-0064 As built T60q).
type Numbers interface {
	Next(ctx context.Context, legalEntity uuid.UUID, documentType string, fiscalYear int16) (string, error)
	Within(ctx context.Context, legalEntity uuid.UUID, documentType string, fiscalYear int16, number string) (bool, error)
	Issues(ctx context.Context, legalEntity uuid.UUID, documentTypes []string, number string) (string, bool, error)
}

// orderCode is the code and type a new order takes (ADR-0064 As built
// T60q). Without a type, the code given, which is then required, whether
// or not the company has types (a cost center's category is optional
// alike). With one of the company's types, the code comes from the type's
// number range in the fiscal year of the company's date today: drawn from
// it by an internally numbered type, which takes no code; given and
// checked to lie in it by an externally numbered type. A code given is
// never one an internally numbered type's range can draw (entered).
func (e *Endpoints) orderCode(ctx context.Context, tx pgx.Tx, le tenancy.Entity, req *gen.InternalOrderCreate) (string, *string, error) {
	given, hasCode := req.Code.Get()
	code, typed := req.OrderType.Get()
	doc, _, err := e.Settings.Document(ctx)
	if err != nil {
		return "", nil, fmt.Errorf("controlling: internal order types of %s: %w", le.Code, err)
	}
	co := doc.Company(le.Code)
	if !typed {
		if !hasCode {
			return "", nil, codeInvalid("required", "The internal order names no type to number it, so its code is required.")
		}
		return given, nil, e.entered(ctx, le, co, given)
	}
	t, ok := co.InternalOrderType(code)
	switch {
	case !ok:
		return "", nil, problem.Unprocessable("controlling.internal_order_type_unknown", "Internal order type "+code+" is not one of the legal entity's.",
			problem.FieldError{Field: "order_type", Code: "unknown", Message: "one of the legal entity's internal_order_types"})
	case t.ExternalNumbering && !hasCode:
		return "", nil, codeInvalid("required", "Internal order type "+code+" is numbered externally, so the order's code is required.")
	case !t.ExternalNumbering && hasCode:
		return "", nil, codeInvalid("internally_numbered", "Internal order type "+code+" draws its orders' codes from its number range; give none.")
	}
	year, err := e.fiscalYearToday(ctx, le, doc)
	if err != nil {
		return "", nil, err
	}
	if !t.ExternalNumbering {
		n, err := e.draw(ctx, tx, le, t, year)
		return n, &t.Code, err
	}
	within, err := e.Numbers.Within(ctx, le.ID, t.NumberRange, year, given)
	if err != nil {
		return "", nil, fmt.Errorf("controlling: check internal order code %s of type %s in %s: %w", given, code, le.Code, err)
	}
	if !within {
		return "", nil, codeInvalid("outside_range", fmt.Sprintf("Code %s is not one the %s number range of fiscal year %d issues.", given, t.NumberRange, year))
	}
	return given, &t.Code, e.entered(ctx, le, co, given)
}

// entered refuses a code given that a range of the company's internally
// numbered types can draw, in any fiscal year: an order holding it would
// make that draw meet a taken code (review:T60q).
func (e *Endpoints) entered(ctx context.Context, le tenancy.Entity, co *config.Company, given string) error {
	var drawn []string
	for _, t := range co.InternalOrderTypesNumbered() {
		drawn = append(drawn, t.NumberRange)
	}
	if len(drawn) == 0 {
		return nil
	}
	documentType, issued, err := e.Numbers.Issues(ctx, le.ID, drawn, given)
	if err != nil {
		return fmt.Errorf("controlling: check internal order code %s against the drawn ranges of %s: %w", given, le.Code, err)
	}
	if issued {
		return codeInvalid("internally_numbered_range", fmt.Sprintf("Code %s is one the %s number range draws for an internally numbered type.", given, documentType))
	}
	return nil
}

// draw is the next number of the type's range in the fiscal year that no
// order of the company holds yet: a code entered before the type drew from
// the range, or while it was numbered externally, is passed over, so the
// range never stops on a taken code. The range is locked to the
// transaction's end by the first draw, so no other draw passes between.
// The loop ends within the range: each pass takes its next number, and an
// exhausted range ends it with Next's 409 config.number_range_exhausted.
func (e *Endpoints) draw(ctx context.Context, tx pgx.Tx, le tenancy.Entity, t config.InternalOrderType, year int16) (string, error) {
	for {
		n, err := e.Numbers.Next(ctx, le.ID, t.NumberRange, year)
		if err != nil {
			return "", fmt.Errorf("controlling: number an internal order of type %s in %s: %w", t.Code, le.Code, err)
		}
		var taken bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM controlling.internal_order WHERE legal_entity_id = $1 AND code = $2)`, le.ID, n).
			Scan(&taken); err != nil {
			return "", fmt.Errorf("controlling: is internal order code %s of %s taken: %w", n, le.Code, err)
		}
		if !taken {
			return n, nil
		}
	}
}

// fiscalYearToday is the fiscal year of the company's date today in its
// time zone, whose number range numbers its documents, as a material's
// is.
func (e *Endpoints) fiscalYearToday(ctx context.Context, le tenancy.Entity, doc *config.Config) (int16, error) {
	day, err := doc.CompanyDay(le.Code, clock.Now(e.Now))
	if err != nil {
		return 0, fmt.Errorf("controlling: today in company %s: %w", le.Code, err)
	}
	year, err := e.Calendar.FiscalYear(ctx, le.ID, day.Date)
	if err != nil {
		return 0, fmt.Errorf("controlling: fiscal year of %s in company %s: %w", day.Date.Format(time.DateOnly), le.Code, err)
	}
	return year, nil
}

// codeInvalid refuses an order's code for the reason given.
func codeInvalid(reason, detail string) error {
	return problem.Unprocessable("controlling.internal_order_code_invalid", detail,
		problem.FieldError{Field: "code", Code: reason, Message: "a code as the order's type numbers it"})
}
