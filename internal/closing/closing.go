// Package closing is the financial close context (ADR-0058; SAP's
// Financial Closing cockpit). It is named closing, not close, Go's
// builtin. It is a leaf (ADR-0058 §2): it reads the other contexts only
// through ports it declares, which the composition root (internal/app)
// adapts and which run in the request's transaction under row-level
// security (ADR-0003), and no context imports it (internal/layout).
//
// What it holds:
//
//   - The close calendar (ADR-0058 §3): the close template (close.tasks)
//     and each company's weekend are configuration; GetCloseCalendar plans
//     each regular period's due dates on the company's business days
//     (config.Config.BusinessDay).
//   - Period closes (§5, §6): one per company and regular period, its
//     checklist copied from the template when it is opened, its manual
//     tasks assigned, completed and reopened under a lock on the close
//     (ADR-0008), each change audited and published (ADR-0007, ADR-0011).
//   - Checks (§6), run on demand and recorded on their task: no parked
//     entry left in the period, each covered ledger's revaluation posted,
//     a posted depreciation run or nothing one would select (ADR-0057 §7),
//     variances explained, accrual proposals decided, the previous
//     close's accruals reversed, and no internal order left with costs
//     unsettled up to the period (ADR-0064 As built T60p, through
//     controlling's published port).
//   - Sign-off (§7): every manual task done and every check passing when
//     run again; it locks each covered period through the ledger's period
//     lock in the order postings take them. A covered period unlocked
//     later reopens the close on its next write.
//   - Variances (§9, §10): each profit and loss account's actual against
//     the prior period, the prior year's period or a plan category (from
//     controlling), flagged by the company's thresholds; comments proposed
//     by the close agent citing the entries behind a row, or written by a
//     person, which go stale when the figures change.
//   - Accrual proposals (§8): the close agent parks an expense of the
//     period resting on posted invoices, released orders or posted entries,
//     for a person to post or reject; the proposal's status is derived from
//     its parked entry when read.
//   - Year closes (ADR-0060 §8, §11): one per company and fiscal year, its
//     checklist the configuration's year tasks, worked by the same code as
//     a period close (closeKind), with the year's checks (special periods,
//     the year-end revaluation, depreciation in every regular period, a
//     current balance carry-forward) and a sign-off that locks the whole
//     year, special periods included.
package closing

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/pagination"
)

// Settings reads the active configuration (configuration context), whose
// close template and calendars the context reads.
type Settings interface {
	Document(ctx context.Context) (*config.Config, int32, error)
}

// Company is a legal entity as the closing context reads it, with its
// local currency, the variance report's.
type Company struct {
	ID            uuid.UUID
	Code          string
	Name          string
	LocalCurrency string
}

// Companies reads legal entities (tenancy context): the one of an id, ok
// false when there is none.
type Companies interface {
	Company(ctx context.Context, id uuid.UUID) (Company, bool, error)
}

// Period is a posting period of a company's ledger as the closing
// context reads it: Special for the special periods 13-16.
type Period struct {
	ID        uuid.UUID
	Number    int16
	StartDate time.Time
	EndDate   time.Time
	Special   bool
	Status    string
	Version   int32
}

// LedgerPeriod is a ledger a legal entity keeps and its posting period
// of one fiscal year and period, nil when it has none.
type LedgerPeriod struct {
	LedgerID   uuid.UUID
	Code, Name string
	Leading    bool
	Period     *Period
}

// LedgerYear is a ledger a legal entity keeps and its posting periods of
// a fiscal year, regular and special, by period: none when the year is not
// set up in it.
type LedgerYear struct {
	LedgerID   uuid.UUID
	Code, Name string
	Leading    bool
	Periods    []Period
}

// AccountNet is a profit and loss account with its net movement of a
// period in local currency, debit positive.
type AccountNet struct {
	AccountID    uuid.UUID
	Number, Name string
	Net          money.Minor
}

// CitedEntry is a posted journal entry a variance comment cites: its
// fiscal year, document number and posting date, and the periods of its
// fiscal year in which it has a line on the account asked about.
type CitedEntry struct {
	ID             uuid.UUID
	FiscalYear     int16
	DocumentNumber string
	PostingDate    time.Time
	Periods        []int16
}

// ParkedEntry is a parked entry of the ledger context as a close's check
// names it: what identifies it to a person, and who parked it.
type ParkedEntry struct {
	ID                    uuid.UUID
	DocumentType          string
	PostingDate           time.Time
	Status                string
	Reference, HeaderText *string
	CreatedBy             uuid.UUID
	CreatedByKind         string
}

// Account is an account as an accrual proposal reads it: whether it is a
// balance sheet account and whether it is postable by hand in the company
// read for (active, set up and not blocked there, no reconciliation
// account, not its GR/IR account).
type Account struct {
	ID           uuid.UUID
	Number, Name string
	BalanceSheet bool
	Postable     bool
}

// Center is a cost or profit center by its code and name.
type Center struct{ Code, Name string }

// ParkLine is a line of an entry the closing context parks: an amount in
// the entry's currency (a decimal string, debit positive), its centers and
// its text.
type ParkLine struct {
	AccountID                    uuid.UUID
	Amount                       string
	CostCenterID, ProfitCenterID *uuid.UUID
	Text                         string
}

// ParkEntry is a journal entry the closing context parks for a person to
// post: dated (document and posting date) on Date, in Currency, its
// header text naming what it was parked for.
type ParkEntry struct {
	LegalEntityID uuid.UUID
	Date          time.Time
	Currency      string
	HeaderText    string
	Lines         []ParkLine
}

// EntryStatus is a parked entry as an accrual proposal's status is
// derived from it: its status (parked, pending_approval, posted, rejected,
// cancelled); its debit total in Currency, once posted its journal
// entry's in local currency; once posted, its journal entry and document
// number; once that is reversed, the reversal's id and document number.
type EntryStatus struct {
	Status                         string
	Debits                         money.Minor
	Currency                       string
	JournalEntryID, ReversalID     *uuid.UUID
	DocumentNumber, ReversalNumber *string
}

// Ledger reads the ledger context: the leading ledger's regular periods
// of a legal entity in a fiscal year, by period; the ledgers it keeps with
// their period of a fiscal year and period, the leading one first, then by
// code, and with their periods of a fiscal year (YearPeriods, a year
// close's, ADR-0060 §2); how many of its parked entries with a posting date from from to to
// are in one of the statuses, and the first limit of them by posting date,
// those parked for a special period counted only when special is true (a
// year close's, ADR-0060 §3, §8); its ledger's posted revaluation run at a
// key date, ok false when there is none; its ledger's current balance
// carry-forward from a fiscal year with the periods that make it stale
// (CarryForward, ADR-0060 §6, §8); every profit and loss account of it with its net movement of a
// fiscal year and period in the leading ledger, by account number; and
// those of the ids that are its posted journal entries in the leading
// ledger, each with the periods it has a line on the account in; the
// accounts among ids, and those set up in the legal entity among numbers,
// by number. Each reads nothing of a legal entity the caller may not act
// in. Centers names the cost and profit centers among ids; an id of
// neither is absent. ProfitCenter is the profit center a manual entry's
// line on the account with the centers given takes when posted on the
// date, as a posting derives and checks it, nil for none. Lock locks a closed period as the period lock does
// (T32), refusing one whose version is no longer the one read. Park parks
// an entry as the request's principal, as parkJournalEntry does (its
// checks and problems), and returns its id. Statuses reads the parked
// entries among ids by id (one the caller may not see is absent); Cancel
// cancels one as cancelParkedJournalEntry does, as the request's
// principal, under the ledger's owner rule. LockYear reads the periods of
// a fiscal year, regular and special, of the legal entity's ledgers among
// ledgers FOR UPDATE in one statement, for a year close's sign-off
// (ADR-0060 §8): one row per ledger and period, by period, then the
// leading ledger first, then by code, the order postings lock periods in.
type Ledger interface {
	LeadingPeriods(ctx context.Context, legalEntity uuid.UUID, fiscalYear int16) ([]Period, error)
	PeriodsOf(ctx context.Context, legalEntity uuid.UUID, fiscalYear, period int16) ([]LedgerPeriod, error)
	YearPeriods(ctx context.Context, legalEntity uuid.UUID, fiscalYear int16) ([]LedgerYear, error)
	Parked(ctx context.Context, legalEntity uuid.UUID, from, to time.Time, statuses []string, special bool, limit int) (int, []ParkedEntry, error)
	PostedRevaluation(ctx context.Context, legalEntity, ledger uuid.UUID, keyDate time.Time) (run uuid.UUID, ok bool, err error)
	CarryForward(ctx context.Context, legalEntity, ledger uuid.UUID, fiscalYear int16) (CarryForward, error)
	Lock(ctx context.Context, period uuid.UUID, version int32) error
	LockYear(ctx context.Context, legalEntity uuid.UUID, fiscalYear int16, ledgers []uuid.UUID) ([]LedgerPeriod, error)
	ProfitAndLoss(ctx context.Context, legalEntity uuid.UUID, fiscalYear, period int16) ([]AccountNet, error)
	Cited(ctx context.Context, legalEntity, account uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]CitedEntry, error)
	Accounts(ctx context.Context, legalEntity uuid.UUID, ids []uuid.UUID, numbers []string) ([]Account, error)
	Centers(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]Center, error)
	ProfitCenter(ctx context.Context, legalEntity uuid.UUID, fiscalYear int16, date time.Time, account uuid.UUID, costCenter, profitCenter *uuid.UUID) (*uuid.UUID, error)
	Park(ctx context.Context, entry ParkEntry) (uuid.UUID, error)
	Statuses(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]EntryStatus, error)
	Cancel(ctx context.Context, id uuid.UUID, reason string) error
}

// CarryForward is a ledger's current balance carry-forward from a fiscal
// year as the carry_forward_current check reads it: its run, nil without
// one, and the periods opened since it that make it stale (ADR-0060 §6),
// by fiscal year and period, none when it is not.
type CarryForward struct {
	Run         *uuid.UUID
	OpenedSince []FiscalPeriod
}

// Document is a supplier invoice or a purchase order as an accrual's
// evidence: its legal entity, document number and supplier, and whether
// it counts as evidence (an invoice posted, an order released).
type Document struct {
	LegalEntityID uuid.UUID
	Number        string
	SupplierID    uuid.UUID
	Counts        bool
}

// Supplier is a business partner by its number and name.
type Supplier struct{ Number, Name string }

// Evidence reads what an accrual proposal rests on (payables, procurement
// and partner contexts): the supplier invoices and the purchase orders
// among ids, and the business partners among ids, by id; an id of none is
// absent.
type Evidence interface {
	Invoices(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]Document, error)
	Orders(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]Document, error)
	Suppliers(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]Supplier, error)
}

// Sessions reads the agents context's sessions: that a session is the
// calling agent's and running, refused with the agents context's problem
// when it is not (agents.not_your_session, agents.session_ended).
type Sessions interface {
	Running(ctx context.Context, id uuid.UUID) error
}

// PlanCategory is a plan category of the controlling context.
type PlanCategory struct {
	ID         uuid.UUID
	Code, Name string
}

// Plans reads the controlling context's plans: a plan category by its
// code, ok false when there is none, and a category's plan of a legal
// entity's fiscal year and period per account, in local currency, debit
// positive, summed over one kind of its lines, as the configuration's
// plan_centers names it (config.PlanCentersCost, Profit or Account).
type Plans interface {
	Category(ctx context.Context, code string) (PlanCategory, bool, error)
	Amounts(ctx context.Context, legalEntity, category uuid.UUID, fiscalYear, period int16, centers string) (map[uuid.UUID]money.Minor, error)
}

// Depreciation reads the assets context: a legal entity's latest posted
// depreciation run of a fiscal year and period, ending on end, in a
// ledger, nil without one; and, only without one, how many of its assets
// a run of that period in that ledger would select, the latest posted run
// of a later period and, with one, the first limit of those assets late
// for it with their catch-up (ADR-0057 §7, PO 2026-11-04).
type Depreciation interface {
	Posted(ctx context.Context, legalEntity, ledger uuid.UUID, fiscalYear, period int16, end time.Time, limit int) (PeriodDepreciation, error)
}

// Settlement reads the controlling context: how many of a legal entity's
// internal orders hold costs unsettled up to a fiscal year and period in
// the leading ledger, and the first limit of them by code, each with what
// it holds in local currency (ADR-0064 As built T60p).
type Settlement interface {
	Unsettled(ctx context.Context, legalEntity uuid.UUID, fiscalYear, period int16, limit int) (int, []UnsettledOrder, error)
}

// UnsettledOrder is an internal order a settlement check names, with what
// it holds up to the period, debit positive.
type UnsettledOrder struct {
	ID         uuid.UUID
	Code, Name string
	Amount     money.Minor
}

// PeriodDepreciation is a ledger's depreciation of a period as the
// depreciation check reads it (Depreciation).
type PeriodDepreciation struct {
	Run      *uuid.UUID
	Selected int
	Later    *LaterDepreciation
	Late     []LateAsset
}

// FiscalPeriod is a fiscal year and period: a regular period (1-12), or
// any period (1-16) where a stale carry-forward names those opened since
// it.
type FiscalPeriod struct{ FiscalYear, Period int16 }

// LaterDepreciation is a posted depreciation run of a later period: its
// id, period and currency.
type LaterDepreciation struct {
	ID       uuid.UUID
	Of       FiscalPeriod
	Currency string
}

// LateAsset is an asset a run of the period would select after a later
// period's run posted: its number and description, the first period it
// has no depreciation booked for (nil when it has neither a booked period
// nor a depreciation start) and the catch-up a run of the later run's
// period posts for it, in the run's currency.
type LateAsset struct {
	ID                  uuid.UUID
	Number, Description string
	MissingFrom         *FiscalPeriod
	CatchUp             money.Minor
}

// Person is a principal as the closing context names it: its name, kind
// (human, agent, service) and status (active, blocked, deprovisioned).
type Person struct {
	Name, Kind, Status string
}

// People reads principals (identity context), keyed by id; an id the
// tenant has no principal of is absent.
type People interface {
	Named(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]Person, error)
}

// Endpoints implements the closing context's operations of the public
// API. Now is the clock overdue tasks are judged by (nil: the system
// clock); Pages signs the lists' page tokens.
type Endpoints struct {
	Settings     Settings
	Companies    Companies
	Ledger       Ledger
	People       People
	Plans        Plans
	Sessions     Sessions
	Depreciation Depreciation
	Evidence     Evidence
	Settlement   Settlement
	Pages        *pagination.Codec
	Now          func() time.Time
}
