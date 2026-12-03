package records

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/apitypes"
	"github.com/mustie7iy/agentic-erp/internal/platform/authz"
	"github.com/mustie7iy/agentic-erp/internal/platform/clock"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// Year is a fiscal year of a company with the day its retention ends
// under the rule, if there is one, whether it is past, and whether a
// completed archiving run holds its documents of the kind.
type Year struct {
	FiscalYear     int16
	Start, End     time.Time
	RetentionEnds  *time.Time
	Past, Archived bool
	Held           bool // an active legal hold covers the year (ADR-0079 §13)
}

// Status is the retention status of a company's documents of one kind
// (ADR-0079 §3): its rule's years, nil without a rule, the configuration
// version it was read from, the company's date, and its fiscal years.
type Status struct {
	Company tenancy.Entity
	Kind    string
	Years   *int
	Source  string // the law the rule's period rests on, as a country pack gave it; "" for none (V493)
	Version int32
	AsOf    time.Time
	Fiscal  []Year
}

// Past is how many of the fiscal years are past retention.
func (s Status) Past() int {
	n := 0
	for _, y := range s.Fiscal {
		if y.Past {
			n++
		}
	}
	return n
}

// kind refuses a document kind the first version has no rules for.
func kind(k string) error {
	if slices.Contains(config.RetentionKinds, k) {
		return nil
	}
	list := strings.Join(config.RetentionKinds, ", ")
	return problem.Unprocessable("request.validation_failed", "The request is not valid: document_kind is one of "+list+".",
		problem.FieldError{Field: "document_kind", Code: "invalid", Message: "one of " + list})
}

// StatusOf is the retention status of a company's documents of the kind
// on the company's date today (ADR-0079 §3): each fiscal year set up for
// it, the day its retention ends under the company's rule in the active
// configuration and whether that day is past. Without a rule, nothing is
// past. A legal entity the caller cannot act in is not found.
func (e *Endpoints) StatusOf(ctx context.Context, legalEntity uuid.UUID, k string) (Status, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return Status{}, err
	}
	if err := kind(k); err != nil {
		return Status{}, err
	}
	access, err := authz.Companies(ctx)
	if err != nil {
		return Status{}, fmt.Errorf("records: company access for the retention status: %w", err)
	}
	le, ok, err := e.LegalEntities.Entity(ctx, legalEntity)
	if err != nil {
		return Status{}, fmt.Errorf("records: company %s of the retention status: %w", legalEntity, err)
	}
	if !ok || !access.Allows(legalEntity) {
		return Status{}, problem.NotFoundOf("legal entity") // another company's is not found, so ids cannot be probed
	}
	doc, version, err := e.Settings.Document(ctx)
	if err != nil {
		return Status{}, fmt.Errorf("records: configuration of company %s: %w", le.Code, err)
	}
	today, err := doc.CompanyDay(le.Code, clock.Now(e.Now))
	if err != nil {
		return Status{}, fmt.Errorf("records: date of company %s: %w", le.Code, err)
	}
	years, err := e.Calendar.Years(ctx, le.ID)
	if err != nil {
		return Status{}, fmt.Errorf("records: fiscal years of company %s: %w", le.Code, err)
	}
	archived, err := archivedYears(ctx, tx, le, k)
	if err != nil {
		return Status{}, err
	}
	held, err := heldYears(ctx, tx, le)
	if err != nil {
		return Status{}, err
	}
	s := Status{Company: le, Kind: k, Version: version, AsOf: today.Date, Fiscal: make([]Year, len(years))}
	if co := doc.Company(le.Code); co != nil {
		if r := co.RetentionFor(k); r != nil {
			s.Years, s.Source = r.Years, r.Source
		}
	}
	for i, y := range years {
		s.Fiscal[i] = Year{FiscalYear: y.FiscalYear, Start: y.Start, End: y.End, Archived: slices.Contains(archived, y.FiscalYear),
			Held: slices.Contains(held, y.FiscalYear)}
		if s.Years != nil {
			ends := config.RetentionEnds(y.End, *s.Years)
			s.Fiscal[i].RetentionEnds, s.Fiscal[i].Past = &ends, s.AsOf.After(ends)
		}
	}
	return s, nil
}

// archivedYears are the fiscal years a completed archiving run of the
// company holds documents of the kind of (T99b).
func archivedYears(ctx context.Context, tx pgx.Tx, le tenancy.Entity, k string) ([]int16, error) {
	rows, _ := tx.Query(ctx, `SELECT fiscal_year FROM records.archiving_run WHERE legal_entity_id = $1 AND document_kind = $2 AND status = 'completed'`, le.ID, k)
	years, err := pgx.CollectRows(rows, pgx.RowTo[int16])
	if err != nil {
		return nil, fmt.Errorf("records: archived years of company %s: %w", le.Code, err)
	}
	return years, nil
}

// GetRetentionStatus implements GET /v1/retention-status.
func (e *Endpoints) GetRetentionStatus(ctx context.Context, params gen.GetRetentionStatusParams) (gen.GetRetentionStatusRes, error) {
	s, err := e.StatusOf(ctx, params.LegalEntityID, params.DocumentKind)
	if err != nil {
		return nil, err
	}
	out := &gen.RetentionStatus{LegalEntityID: s.Company.ID, CompanyCode: s.Company.Code, CompanyName: s.Company.Name, DocumentKind: s.Kind,
		HasRule: s.Years != nil, ConfigurationVersion: s.Version, AsOf: s.AsOf, YearCount: int32(len(s.Fiscal)), PastRetentionCount: int32(s.Past()),
		Years: make([]gen.RetentionYear, len(s.Fiscal))}
	if s.Years != nil {
		out.RetentionYears.SetTo(int32(*s.Years))
	}
	if s.Source != "" {
		out.Source.SetTo(s.Source)
	}
	for i, y := range s.Fiscal {
		out.Years[i] = gen.RetentionYear{FiscalYear: int32(y.FiscalYear), StartDate: y.Start, EndDate: y.End, RetentionEnds: apitypes.OptDate(y.RetentionEnds),
			PastRetention: y.Past, Archived: y.Archived, LegalHold: y.Held}
	}
	return out, nil
}
