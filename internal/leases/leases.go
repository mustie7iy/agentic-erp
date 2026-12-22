// Package leases is the lease accounting context (ADR-0073; 02-architecture
// §2.2, 03-data-model §3.33): the lease contracts a company enters as
// lessee, each with its payment schedule (contracts.go, schedule.go).
//
// The person makes every judgement and the system only does the
// arithmetic (ADR-0073 §2): that a contract is a lease, its term, its
// discount rate and its payments are a person's to decide, and nothing
// here judges them. Every contract entered is capitalized; no exemption
// for short-term or low-value leases is applied.
//
// Activating a contract posts the right-of-use asset against the lease
// liability and stores its schedule (activate.go, ADR-0073 §7-§8). A
// lease run posts, per company and fiscal period, each active contract's
// interest and depreciation from that schedule (run.go, ADR-0073 §9).
//
// The context is a leaf (ADR-0073 §1; ADR-0051 §2): it reads tenancy's
// legal entities, the partner context's suppliers, the ledger's cost
// centers, calendar and account determination and the configuration's
// number ranges and company dates, and posts through the ledger, through
// the ports below, which the composition root wires; no context imports
// it.
//
// What the context takes IFRS 16 to say is ADR-0073 §2's six statements,
// each from memory and not yet confirmed by the accounting specialist.
package leases

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/partner"
	"github.com/mustie7iy/agentic-erp/internal/platform/audit"
	"github.com/mustie7iy/agentic-erp/internal/platform/outbox"
	"github.com/mustie7iy/agentic-erp/internal/platform/pagination"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// Draft is the status of a lease contract when it is created (ADR-0073
// §3).
const Draft = "draft"

// ContractRange is the document type lease contracts draw their numbers
// from (configuration number_ranges).
const ContractRange = "lease_contract"

// Payment frequencies, each with the months of its interval (ADR-0073 §3).
// The enumeration is open: a later version may add to it.
var frequencies = map[string]int{"monthly": 1, "quarterly": 3, "yearly": 12}

// Payment timings: due on the first day of each interval or on its last.
const (
	Advance = "advance"
	Arrears = "arrears"
)

// How a contract's payments reach the lessor's account (ADR-0073 §13): a
// person posts the lessor's invoice against the lease liability, or the
// lease run posts each payment due as the lessor's open item.
const (
	PostedByInvoice = "invoice"
	PostedByRun     = "run"
)

// LegalEntities is what leases reads about legal entities (tenancy
// context): a company's code, name and local currency.
type LegalEntities interface {
	Entity(ctx context.Context, id uuid.UUID) (tenancy.Entity, bool, error)
}

// Lessors reads a business partner as a supplier of a legal entity
// (partner context), the check procurement and payables make.
type Lessors interface {
	Supplier(ctx context.Context, partnerID, legalEntity uuid.UUID) (partner.Supplier, bool, error)
}

// Partners names business partners by number and name (partner context).
type Partners interface {
	Names(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]partner.Named, error)
}

// CostCenters reads the ledger's cost centers: their companies, codes and
// whether they are active, and whether one is in force on a day.
type CostCenters interface {
	CostCenterRefs(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]ledger.CostCenterRef, error)
	CostCenterValidOn(ctx context.Context, id uuid.UUID, day time.Time) (bool, error)
}

// Numbers issues document numbers (configuration context).
type Numbers interface {
	Next(ctx context.Context, legalEntity uuid.UUID, documentType string, fiscalYear int16) (string, error)
}

// Calendar maps dates to fiscal years and names a company's regular
// posting periods (ledger context).
type Calendar interface {
	FiscalYear(ctx context.Context, legalEntity uuid.UUID, date time.Time) (int16, error)
	RegularPeriod(ctx context.Context, legalEntity uuid.UUID, year, number int32) (ledger.FiscalPeriod, error)
}

// Settings reads the active configuration: a company's time zone
// (configuration context).
type Settings interface {
	Document(ctx context.Context) (*config.Config, int32, error)
}

// Endpoints implements the leases part of the generated API.
type Endpoints struct {
	Pages         *pagination.Codec
	LegalEntities LegalEntities
	Lessors       Lessors
	Partners      Partners
	CostCenters   CostCenters
	Numbers       Numbers
	Calendar      Calendar
	Settings      Settings
	Postings      Postings
	Accounts      Accounts
	// MaxRunContracts bounds the active contracts one run reads; 0:
	// MaxRunContracts.
	MaxRunContracts int
	// Now is the clock a contract is numbered by, in its company's time
	// zone; nil: the wall clock.
	Now func() time.Time
}

// change is what a correction changed (ADR-0073 §10): the request's
// fields by name, in the request's order, each with its value before, and
// the person's reason; empty for a creation or an activation.
type change struct {
	fields []string
	before map[string]any
	reason *string
	// modified is the modification that made the change (ADR-0073 §12),
	// nil for any other.
	modified *Modification
}

// record adds the audit record of a contract's change and publishes
// LeaseContractChanged in the same transaction (ADR-0007, ADR-0011);
// before is its status before, nil when it had none. The event names the
// lessor by id and number, never by name (product owner, 2026-11-05), and
// carries each payment's amount, not the payments; an active contract's
// carries what its activation measured and the entry that posted it. A
// correction's event names the fields it changed; its audit record also
// has their values before and the reason, which no event carries. A
// modification's event names its kind, effective date and the day its
// changes apply from; its audit record
// has its figures and the reason (ADR-0073 §12).
func record(ctx context.Context, action string, c Contract, le tenancy.Entity, lessorNumber string, before *string, ch change) error {
	amount := money.EventAmount(c.PaymentAmount, c.Currency, c.Exponent)
	day := c.CommencementDate.Format(time.DateOnly)
	corrected := ch.fields
	if corrected == nil {
		corrected = []string{}
	}
	payload := map[string]any{"lease_contract_id": c.ID, "document_number": c.DocumentNumber, "legal_entity_id": c.LegalEntityID,
		"legal_entity_code": le.Code, "lessor_id": c.LessorID, "lessor_number": lessorNumber, "commencement_date": day, "term_months": c.TermMonths,
		"payment_amount": amount, "payment_frequency": c.Frequency, "payment_timing": c.Timing, "payment_count": len(c.Payments),
		"status": c.Status, "status_before": before, "lease_liability": nil, "right_of_use_amount": nil, "journal_entry_id": c.EntryID,
		"journal_entry_year": c.EntryYear, "journal_entry_number": c.EntryNumber, "version": c.Version, "cost_center_id": c.CostCenterID,
		"corrected_fields": corrected, "schedule_version": c.ScheduleVersion, "modification_kind": nil, "modification_effective_date": nil,
		"modification_changes_from": nil, "payment_posting": c.PaymentPosting}
	detail := map[string]any{"document_number": c.DocumentNumber, "lessor_id": c.LessorID, "commencement_date": day, "term_months": c.TermMonths,
		"payment_amount": amount, "payment_frequency": c.Frequency, "payment_timing": c.Timing, "annual_discount_rate_percent": c.AnnualRate,
		"cost_center_id": c.CostCenterID, "payment_posting": c.PaymentPosting, "status": c.Status, "status_before": before}
	if len(ch.fields) > 0 {
		detail["corrected_fields"], detail["before"], detail["reason"] = ch.fields, ch.before, ch.reason
	}
	if m := ch.modified; m != nil {
		payload["modification_kind"], payload["modification_effective_date"] = m.Kind, m.Effective.Format(time.DateOnly)
		payload["modification_changes_from"] = m.ChangesFrom.Format(time.DateOnly)
		detail["schedule_version"], detail["modification"] = c.ScheduleVersion, modificationDetail(*m)
	}
	if c.Liability != nil {
		for _, m := range []map[string]any{payload, detail} {
			m["lease_liability"] = money.EventAmount(*c.Liability, c.Currency, c.Exponent)
			m["right_of_use_amount"] = money.EventAmount(*c.RightOfUse, c.Currency, c.Exponent)
			m["journal_entry_id"], m["journal_entry_year"], m["journal_entry_number"] = c.EntryID, c.EntryYear, c.EntryNumber
		}
	}
	if err := audit.Record(ctx, action, "leases.contract", c.ID, detail,
		outbox.Event{Context: "leases", Name: "lease_contract_changed", AggregateType: "leases.contract", AggregateID: c.ID, Payload: payload}); err != nil {
		return fmt.Errorf("leases: record %s of contract %s: %w", action, c.ID, err)
	}
	return nil
}

// modificationDetail is a modification's figures for its audit record,
// amounts in the contract's currency.
func modificationDetail(m Modification) map[string]any {
	a := func(v money.Minor) map[string]string { return money.EventAmount(v, m.Currency, m.Exponent) }
	return map[string]any{"modification_id": m.ID, "kind": m.Kind, "effective_date": m.Effective.Format(time.DateOnly),
		"changes_from": m.ChangesFrom.Format(time.DateOnly), "first_line_no": m.FirstLine,
		"term_months_before": m.TermBefore, "term_months_after": m.TermAfter, "payment_before": a(m.PaymentBefore), "payment_after": a(m.PaymentAfter),
		"annual_discount_rate_percent_before": m.RateBefore, "annual_discount_rate_percent_after": m.RateAfter, "liability_before": a(m.LiabilityBefore),
		"liability_after": a(m.LiabilityAfter), "right_of_use_before": a(m.RightOfUseBefore), "right_of_use_after": a(m.RightOfUseAfter),
		"profit_or_loss": a(m.ProfitOrLoss), "reason": m.Reason, "journal_entry_id": m.EntryID, "journal_entry_number": m.EntryNumber}
}
