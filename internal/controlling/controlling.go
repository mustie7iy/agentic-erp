// Package controlling is the controlling context (ADR-0050 §2, §8,
// decision P5; ADR-0064; 03-data-model §3.19): plan values and plan
// against actual, and internal orders, in its own schema. Cost centers, profit centers, hierarchies and the
// actuals by assignment are the ledger's (ADR-0050 §2, §7); controlling
// reads them only through the ledger's published port,
// ledger.AssignmentBalances, run in the request's transaction under
// row-level security (ADR-0003), and keeps no foreign key into the ledger's
// schema.
//
// Plan categories (PLAN, FORECAST, ...) are open or locked; locking and
// unlocking are a person's decision (controlling.plan.lock, an approval
// permission agents cannot hold, ADR-0050 §12), the category held
// (getCategory: FOR NO KEY UPDATE) and read with the caller's version
// (ADR-0008). Plan lines are written by batches: a batch
// replaces the plan of its category, company, fiscal year and centers, and
// its key, once applied, makes the same batch again a no-op that publishes
// nothing. A batch that would write or replace a cost center's plan in a
// period in which the center's period is locked for planning (cost_center_period.lock_plan,
// ADR-0050 §3) is refused (T56g2); the ledger's port holds the centers
// for the batch's transaction, so a lock cannot slip between the check and
// the write. Every change is audited (ADR-0011) and published through the
// controlling outbox (ADR-0007). Amounts are integer minor units of the
// company's local currency (ADR-0005).
//
// Internal orders (ADR-0064 §1, T60a) are controlling's master data: an
// order of a company with a code unique in it and a responsible cost
// center, which the ledger's port names and checks (an active one of the
// company). An order may name one of its company's configured types
// (T60q), whose number range, the configuration context's
// (configuration.Numbers), draws its code or checks the code entered; a
// code entered is never one an internally numbered type's range draws,
// and a draw passes over a code already taken. An order is created and
// then released for posting by a person (controlling.order.release, an
// approval permission), read FOR UPDATE
// with the caller's version; both are audited and published. Costs are
// posted to a released order on journal lines (T60b): the ledger asks
// this context about the orders through its port ledger.CostObjects
// (CostObjects), and the order's actual costs by account and period are
// the ledger's lines naming it, read through the ledger's port.
//
// An order's budget (ADR-0064 §3, T60c) is one overall amount in the
// company's currency, set by a person holding controlling.order.budget
// with the version the budget's reader saw, the order held FOR UPDATE;
// each change is audited with the amounts before and after and
// published. The read compares it with the order's actual costs over
// every year. Since T60h a budget is also supplemented and returned (a
// return never below the actual), every change one version kept in its
// history, and it may carry an availability control: the ledger asks
// CostObjects.Consume for every posting that adds to an order, which holds
// the budget FOR UPDATE after the order's FOR SHARE, refuses a posting
// above the refusal limit and publishes one above the warning limit.
//
// An order's settlement rule (ADR-0064 §3, T60d) names its one receiver,
// a cost center the ledger's port checks (an active one of the order's
// company, valid on the company's date today), which takes the whole.
// It is replaced with the order's version, the order held FOR UPDATE
// and its version moved with the rule, by a person holding
// controlling.order.write; each change is audited with the receivers
// before and after.
//
// A released order is settled (ADR-0064 §3, T60e): its unsettled balance
// up to a fiscal period moves, account by account, to the rule's receiver
// in one journal entry posted through the ledger's port (ledger.Postings,
// source context controlling), which credits the order and debits the
// receiving cost center on each account, so the account's balance is
// unchanged. The order is held FOR UPDATE from before its balance is read
// until the entry is posted, so two settlements never move one balance
// and a settlement with nothing unsettled posts nothing. A settled order
// is closed by a person at the version read, its balance zero on every
// account under the same lock; a closed order takes no posting. Both are
// a person's (controlling.order.settle), audited and published.
// A settlement run (T60l) settles a company's orders up to a period as a
// long-running job, the request writing it queued with its Operation and
// the workflows context carrying it out through the run's steps
// (settlementrunwork.go), as the requester: each order through the single
// order's settlement under a savepoint, a refusal recorded as the order's
// outcome without stopping the others.
// An order's latest settlement in force is reversed (T60i): its entry
// reversed through the ledger's port on its own date, the entry's lock
// taken before the order FOR UPDATE as the ledger's reversals take them;
// the reversal is kept beside the settlement, audited and published.
// A financial close asks, through the published port CloseChecks (T60p,
// ADR-0058 §6), which released orders still hold costs unsettled up to
// its period, as a settlement run of the period selects them.
//
// An allocation cycle (ADR-0064 §5, T60f) has one sender cost center and
// receiver cost centers with fixed percentages adding up to 100, all
// active cost centers of one company. A distribution's run for a fiscal
// period moves the sender's primary costs of the period to the receivers
// on their original accounts in one entry through the ledger's port, the
// shares split with money.Allocate so they add up to each account's cost
// to the minor unit. The cycle is held FOR UPDATE while it runs: one run
// per cycle and period. Defining and running are a person's
// (controlling.allocation.write, .run), audited and published. Since
// T60j a cycle's receivers' shares are fixed percentages or a statistical
// key figure's values in the period run (keyfigures.go): a company's key
// figure whose values are posted per cost center and period, insert-only,
// a center's value the sum of its postings, read exact as big.Rat. Since
// T60k an assessment may charge its receivers fixed amounts, and a run is
// reversed in its period (allocationreversal.go), after which the cycle
// may run for the period again: one run in force per cycle and period.
//
// The margin report (ADR-0075, T92b) stores nothing: a company's revenue,
// cost of sales and margin by profit center over a range of periods are
// the ledger's balances, read through its port (ledger.AssignmentBalances
// .Margin) with the cost of sales accounts the configuration names for
// the company's chart (controlling.margin_report).
//
// Net revenue by profitability segment (ADR-0075 §6, T92a) stores
// nothing either: a company's gross value billed, discounts, credit memos
// and net revenue per customer and item key are the sales context's
// posted documents, read through its published port (sales.Orders
// .Segments), with the customers' names from the partner context's
// (partner.Payees.Names).
package controlling

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/pagination"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

func init() {
	// Each constraint by its name: TestProblemCodes reads the names to
	// place each constraint's problem on the operations writing it. A new
	// category's code is checked by its constraint alone; a locked
	// category is refused by the application, which holds the category
	// FOR UPDATE, and the trigger backs that up for any other writer.
	problem.RegisterConstraint("plan_category_code_once", func() *problem.Problem {
		return problem.Conflict("controlling.plan_category_exists", "A plan category with this code already exists.")
	})
	problem.RegisterConstraint("plan_category_open", categoryLocked)
	// Internal orders (ADR-0064 §1): a code is checked by its constraint
	// alone; a released order is refused by the application, which holds
	// the order FOR UPDATE, and the trigger backs that up for any other
	// writer.
	problem.RegisterConstraint("internal_order_code_once", func() *problem.Problem {
		return problem.Conflict("controlling.internal_order_exists", "The legal entity already has an internal order with this code.")
	})
}

// Ledger is what controlling reads from the ledger (ledger.AssignmentBalances).
type Ledger interface {
	PlanObjects(ctx context.Context, le uuid.UUID, year int16, costCenters, profitCenters, accounts []uuid.UUID) (ledger.PlanObjects, error)
	CostCenters(ctx context.Context, center, node *uuid.UUID) ([]uuid.UUID, bool, error)
	CostCenterActuals(ctx context.Context, q ledger.ActualsQuery) ([]ledger.AssignmentActual, error)
	ProfitCenters(ctx context.Context, center, node *uuid.UUID) ([]uuid.UUID, bool, error)
	ProfitCenterActuals(ctx context.Context, q ledger.ActualsQuery) ([]ledger.AssignmentActual, error)
	CostCenterRefs(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]ledger.CostCenterRef, error)
	OrderActuals(ctx context.Context, q ledger.OrderActualsQuery) (ledger.OrderActuals, error)
	OrderBalance(ctx context.Context, le, order uuid.UUID) (money.Minor, error)
	OrderYearBalances(ctx context.Context, le, order uuid.UUID) ([]ledger.OrderYearBalance, error)
	CostCenterValidOn(ctx context.Context, id uuid.UUID, day time.Time) (bool, error)
	CostCentersValidOn(ctx context.Context, ids []uuid.UUID, day time.Time) (map[uuid.UUID]bool, error)
	OrderAccountBalances(ctx context.Context, le, order uuid.UUID, upTo *ledger.PeriodKey) ([]ledger.OrderAccountBalance, error)
	UnsettledOrders(ctx context.Context, le uuid.UUID, orders []uuid.UUID, upTo ledger.PeriodKey) (map[uuid.UUID]ledger.OrderUnsettled, error)
	CostAccounts(ctx context.Context, le uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]ledger.CostAccount, error)
	Margin(ctx context.Context, q ledger.MarginQuery) (ledger.Margin, error)
	SegmentMargin(ctx context.Context, q ledger.SegmentMarginQuery) (ledger.SegmentMargin, error)
	ComparedGroupBalances(ctx context.Context, q ledger.GroupsQuery, c *ledger.Comparison) (actual, compared ledger.Groups, err error)
	SegmentGroupBalances(ctx context.Context, q ledger.SegmentGroupsQuery) (ledger.SegmentGroups, error)
	NodeGroupBalances(ctx context.Context, q ledger.NodeGroupsQuery) (ledger.NodeGroups, error)
	CenterNames(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]ledger.CenterName, error)
	AccountNames(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]ledger.AccountRef, error)
	PlanCodes(ctx context.Context, le uuid.UUID, accounts, costCenters, profitCenters []string) (ledger.PlanCodes, error)
}

// Postings is what controlling posts its entries through (ledger.Postings,
// wired with CostObjects so its lines may name orders): settlements and
// the runs of allocation cycles; and the reversal of a settlement's entry
// (T60i), whose entry lock it takes first.
type Postings interface {
	Post(ctx context.Context, in ledger.Posting) (ledger.Entry, error)
	Reverse(ctx context.Context, entryID uuid.UUID, postingDate *time.Time, headerText *string) (ledger.Entry, error)
	LockEntries(ctx context.Context, ids []uuid.UUID) error
}

// Calendar reads a company's regular posting periods with their dates
// and the fiscal year a date falls in (ledger.Calendar).
type Calendar interface {
	Periods(ctx context.Context, legalEntity uuid.UUID, year int16) ([]ledger.FiscalPeriod, error)
	FiscalYear(ctx context.Context, legalEntity uuid.UUID, date time.Time) (int16, error)
}

// LegalEntities reads legal entities and their org units (tenancy
// context): the segment margin report names its rows' sales organizations
// by code.
type LegalEntities interface {
	Entity(ctx context.Context, id uuid.UUID) (tenancy.Entity, bool, error)
	OrgUnits(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]tenancy.Unit, error)
}

// Settings reads the active configuration (configuration context): the
// time zone a company's date is judged in (companies[].time_zone), the
// accounts the margin report counts as cost of sales
// (controlling.margin_report) and the company's internal order types
// (companies[].internal_order_types).
type Settings interface {
	Document(ctx context.Context) (*config.Config, int32, error)
}

// Endpoints implements the controlling part of the generated API.
type Endpoints struct {
	Pages         *pagination.Codec
	LegalEntities LegalEntities
	Ledger        Ledger
	Settings      Settings
	Postings      Postings
	Calendar      Calendar
	Sales         Sales
	Partners      Partners
	Runs          Runs             // a settlement run's Operation (T60l)
	Reversals     Runs             // a settlement run's reversal's Operation (T60n)
	Numbers       Numbers          // an order's code from its type's number range (T60q)
	Now           func() time.Time // nil: the wall clock
}

func categoryLocked() *problem.Problem {
	return problem.Conflict("controlling.plan_category_locked", "The plan category is locked, so its plan does not move; a person unlocks it first.")
}
