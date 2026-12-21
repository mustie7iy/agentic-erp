package ledger

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// The further characteristics of a profitability segment (ADR-0075 As
// built V159): beside the customer and the item key, the customer's
// region, the company's sales organization and the item's product group,
// as margin analysis reports by them. Each is what the line enters, else
// derived from master data as it is on the posting date, once the
// customer and the item key are known (deriveSegments):
//   - region: the customer's ISO 3166 code, its country and, when its
//     legal address valid on the posting date names a subdivision code,
//     that subdivision (CA, CA-ON; partner context, Partners.Regions). A
//     customer who is a person has none: a segment is kept for good, and
//     a person's address is personal data its blocking and erasure must
//     reach (ADR-0079 §11);
//   - sales organization: the company's sales organization when it has
//     exactly one active (tenancy context, Organizations): the sales
//     documents name none, so a company with several has none derived;
//   - product group: the material group of the material whose number is
//     the item key, a material item's key being its number (materials
//     context, MaterialGroups).
// They refine a segment and never make one: a line deriving neither a
// customer nor an item key, and entering nothing, carries none.

// Organizations reads the tenancy context's org units: a company's active
// sales organizations and units by id.
type Organizations interface {
	SalesOrganizations(ctx context.Context, legalEntity uuid.UUID) ([]uuid.UUID, error)
	OrgUnits(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]tenancy.Unit, error)
}

// MaterialGroups gives the material group of the materials with the
// numbers (materials context); a number that is no material's is absent.
type MaterialGroups interface {
	MaterialGroups(ctx context.Context, numbers []string) (map[string]string, error)
}

// ErrNoSources is a posting deriving a segment without the ports the
// further characteristics are read through: a wiring error, never a
// segment silently left without them.
var ErrNoSources = errors.New("ledger: profitability segments need the Organizations and MaterialGroups ports")

var (
	regionPattern       = regexp.MustCompile(`^[A-Z]{2}(-[A-Z0-9]{1,3})?$`)
	productGroupPattern = regexp.MustCompile(`^[A-Z0-9_-]{1,9}$`)
)

// furtherSources are what the further characteristics of one posting's
// segments are derived from.
type furtherSources struct {
	regions  map[uuid.UUID]string
	salesOrg *uuid.UUID
	groups   map[string]string
}

// furtherSources reads, for the segments wanted, the regions of their
// customers on the day, the company's one sales organization and the
// product groups of their item keys, each only where a segment lacks it.
func (e *Endpoints) furtherSources(ctx context.Context, le uuid.UUID, day time.Time, want []*Characteristics) (furtherSources, error) {
	var s furtherSources
	if e.Organizations == nil || e.MaterialGroups == nil {
		return s, ErrNoSources
	}
	var customers []uuid.UUID
	var keys []string
	for _, c := range want {
		if c != nil && c.Region == nil && c.CustomerID != nil && !slices.Contains(customers, *c.CustomerID) {
			customers = append(customers, *c.CustomerID)
		}
		if c != nil && c.ProductGroup == nil && c.ItemKey != nil && !slices.Contains(keys, *c.ItemKey) {
			keys = append(keys, *c.ItemKey)
		}
	}
	var err error
	if len(customers) > 0 {
		if s.regions, err = e.Partners.Regions(ctx, customers, day); err != nil {
			return s, fmt.Errorf("ledger: regions of the segments' customers: %w", err)
		}
	}
	orgs, err := e.Organizations.SalesOrganizations(ctx, le)
	if err != nil {
		return s, fmt.Errorf("ledger: sales organizations of %s: %w", le, err)
	}
	if len(orgs) == 1 {
		s.salesOrg = &orgs[0]
	}
	if len(keys) > 0 {
		if s.groups, err = e.MaterialGroups.MaterialGroups(ctx, keys); err != nil {
			return s, fmt.Errorf("ledger: product groups of the segments' item keys: %w", err)
		}
	}
	return s, nil
}

// fill gives c the further characteristics it does not enter.
func (s furtherSources) fill(c *Characteristics) {
	if r, ok := s.regions[deref(c.CustomerID, uuid.Nil)]; ok && c.Region == nil {
		c.Region = &r
	}
	c.SalesOrganizationID = cmp.Or(c.SalesOrganizationID, s.salesOrg)
	if g, ok := s.groups[deref(c.ItemKey, "")]; ok && c.ProductGroup == nil {
		c.ProductGroup = &g
	}
}

// segmentRefs are what the lines' entered further characteristics are checked
// against, read once for them all: the sales organizations they name and
// which of the countries their regions start with exist.
type segmentRefs struct {
	units     map[uuid.UUID]tenancy.Unit
	countries map[string]bool
}

// checkEnteredFurther checks the further characteristics line i enters:
// a region an ISO 3166 code of a country there is, a product group of its
// form, a sales organization an active one of the company (422
// ledger.profitability_segment_invalid).
func checkEnteredFurther(i int, le uuid.UUID, s *Characteristics, refs segmentRefs) error {
	field := fmt.Sprintf("lines[%d].profitability_segment", i)
	switch {
	case s.Region != nil && (!regionPattern.MatchString(*s.Region) || !refs.countries[(*s.Region)[:2]]):
		return segmentInvalid(field+".region", "invalid", fmt.Sprintf("Line %d's region is no ISO 3166 country or subdivision code (CA, CA-ON).", i+1))
	case s.ProductGroup != nil && !productGroupPattern.MatchString(*s.ProductGroup):
		return segmentInvalid(field+".product_group", "invalid", fmt.Sprintf("Line %d's product group is no material group (1 to 9 of A-Z, 0-9, _ and -).", i+1))
	case s.SalesOrganizationID == nil:
		return nil
	}
	u, ok := refs.units[*s.SalesOrganizationID]
	if !ok || u.Kind != "sales_org" || u.LegalEntityID != le || u.Status != "active" {
		return segmentInvalid(field+".sales_organization_id", "sales_organization",
			fmt.Sprintf("Line %d's sales organization is not an active sales organization of the entry's company.", i+1))
	}
	return nil
}

// enteredRefs reads what the lines' entered further characteristics are
// checked against (segmentRefs).
func (e *Endpoints) enteredRefs(ctx context.Context, tx pgx.Tx, lines []Line) (segmentRefs, error) {
	units, err := e.enteredUnits(ctx, lines)
	if err != nil {
		return segmentRefs{}, err
	}
	countries, err := enteredCountries(ctx, tx, lines)
	return segmentRefs{units, countries}, err
}

// enteredCountries are which of the countries the lines' entered regions
// start with are countries (ref.country); a region of no form reads
// nothing, none entered nothing at all.
func enteredCountries(ctx context.Context, tx pgx.Tx, lines []Line) (map[string]bool, error) {
	var codes []string
	for _, l := range lines {
		if s := l.enteredSegment; s != nil && s.Region != nil && regionPattern.MatchString(*s.Region) && !slices.Contains(codes, (*s.Region)[:2]) {
			codes = append(codes, (*s.Region)[:2])
		}
	}
	if len(codes) == 0 {
		return nil, nil
	}
	rows, _ := tx.Query(ctx, `SELECT code FROM ref.country WHERE code = ANY($1)`, codes)
	known, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("ledger: countries of the regions entered on profitability segments: %w", err)
	}
	out := make(map[string]bool, len(known))
	for _, c := range known {
		out[c] = true
	}
	return out, nil
}

// enteredUnits reads the sales organizations the lines enter, once each;
// none entered reads nothing.
func (e *Endpoints) enteredUnits(ctx context.Context, lines []Line) (map[uuid.UUID]tenancy.Unit, error) {
	var ids []uuid.UUID
	for _, l := range lines {
		if s := l.enteredSegment; s != nil && s.SalesOrganizationID != nil && !slices.Contains(ids, *s.SalesOrganizationID) {
			ids = append(ids, *s.SalesOrganizationID)
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	if e.Organizations == nil {
		return nil, ErrNoSources
	}
	units, err := e.Organizations.OrgUnits(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("ledger: sales organizations entered on profitability segments: %w", err)
	}
	return units, nil
}
