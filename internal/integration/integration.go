// Package integration is the integration context (03-data-model §3.13):
// connectors to external systems and migration runs that move SAP data
// onto the platform one scope (legal entities and a fiscal year) at a time,
// proven by reconciliation (docs/migration.md).
//
// A migration run reads the scope from its connector (an SAP extract file
// or SAP's OData APIs, internal/sap), checks it, and loads it through the
// other contexts' application services in the run's transaction, never into
// their tables: suppliers through partner, purchase orders and goods
// receipts through procurement, parked invoices through payables, journal
// entries and clearings through the ledger, customers through partner with
// their sales data through sales (V235). Every loaded record is mapped
// to its SAP key in integration.external_ref, so a later run of an
// overlapping scope skips what is already there. Reconciliation recomputes
// the controls from the SAP data and from the platform independently. A
// rehearsal loads and reconciles in a savepoint that is rolled back, so
// only its report remains. A run is long-running work behind an operation
// (ADR-0012), and a connector names its credentials by reference
// (ADR-0017).
package integration

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/partner"
	"github.com/mustie7iy/agentic-erp/internal/payables"
	"github.com/mustie7iy/agentic-erp/internal/platform/audit"
	"github.com/mustie7iy/agentic-erp/internal/platform/egress"
	"github.com/mustie7iy/agentic-erp/internal/platform/outbox"
	"github.com/mustie7iy/agentic-erp/internal/platform/pagination"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/secrets"
	"github.com/mustie7iy/agentic-erp/internal/procurement"
	"github.com/mustie7iy/agentic-erp/internal/sap"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// LegalEntities is what integration reads about legal entities (tenancy).
type LegalEntities interface {
	Entity(ctx context.Context, id uuid.UUID) (tenancy.Entity, bool, error)
	EntityByCode(ctx context.Context, code string) (tenancy.Entity, bool, error)
}

// Accounts reads a legal entity's chart of accounts (ledger).
type Accounts interface {
	Chart(ctx context.Context, legalEntity uuid.UUID) (map[string]ledger.ChartAccount, error)
}

// Settings reads the active configuration: payment terms and number
// ranges (configuration). Hold keeps it from changing until the run's
// transaction ends.
type Settings interface {
	Document(ctx context.Context) (*config.Config, int32, error)
	Hold(ctx context.Context) error
}

// Partners creates and changes suppliers and customers (partner).
type Partners interface {
	Create(ctx context.Context, in partner.NewPartner) (uuid.UUID, error)
	AddCompanies(ctx context.Context, id uuid.UUID, companies []partner.SupplierCompanyInput, reason string) error
	// AddCustomerCompanies gives a partner the customer role and its
	// customer data in more legal entities (V235).
	AddCustomerCompanies(ctx context.Context, id uuid.UUID, companies []partner.CustomerCompanyInput, reason string) error
	Block(ctx context.Context, id uuid.UUID, reason string) error
	// Today is partner's day, the earliest of the tenant's companies' days:
	// what a supplier's bank account and address start by.
	Today(ctx context.Context) (time.Time, error)
}

// Suppliers reads suppliers and, for the reconciliation, their payments
// bank accounts and customers' collections accounts, and partners'
// statuses (partner).
type Suppliers interface {
	Supplier(ctx context.Context, partnerID, legalEntity uuid.UUID) (partner.Supplier, bool, error)
	PaymentAccounts(ctx context.Context, partners []uuid.UUID) (map[uuid.UUID]partner.PaymentAccount, error)
	CollectionAccounts(ctx context.Context, partners []uuid.UUID) (map[uuid.UUID]partner.PaymentAccount, error)
	// Statuses are partners' statuses by id (V235).
	Statuses(ctx context.Context, partners []uuid.UUID) (map[uuid.UUID]string, error)
}

// Customers reads a business partner as a customer of a legal entity
// (partner), for the customers' migration (V235).
type Customers interface {
	Customer(ctx context.Context, partnerID, legalEntity uuid.UUID) (partner.Customer, bool, error)
}

// CustomerSales sets up customers' sales data in a company with its price
// group, nil for none, and reads it back, "" for none, by customer
// (sales.SalesDataMigration; V235); and gives sales data whose partner
// functions were never set the ship-to parties, the first the default,
// bill-to party and payer SAP names, nil for the customer itself (V230).
type CustomerSales interface {
	SetUp(ctx context.Context, legalEntity, customer uuid.UUID, group *string) error
	TakeOverFunctions(ctx context.Context, legalEntity, customer uuid.UUID, shipTo []uuid.UUID, billTo, payer *uuid.UUID) error
	Groups(ctx context.Context, legalEntity uuid.UUID, customers []uuid.UUID) (map[uuid.UUID]string, error)
}

// CreditLimits takes customers' credit limits over at once and reads them
// back, by customer, for a run's load and reconciliation (credit's
// Migration, A008): an amount in the company's currency as a decimal and
// the next review date, nil for none.
type CreditLimits interface {
	TakeOver(ctx context.Context, legalEntity, customer uuid.UUID, amount, currency string, nextReview *time.Time) (uuid.UUID, error)
	Limits(ctx context.Context, legalEntity uuid.UUID, customers []uuid.UUID) (map[uuid.UUID]MigratedLimit, error)
	// Exposure is the customer's credit exposure in the company as it is
	// now, read again after a run took its open sales orders over (V258).
	Exposure(ctx context.Context, legalEntity, customer uuid.UUID) (MigratedExposure, error)
}

// MigratedExposure is a customer's credit exposure in a company as a run
// reads it after its load (credit's ExposureOf): what it owes and its
// confirmed orders not yet billed come to, in minor units of the
// company's currency, its limit in effect, nil for none, and whether the
// exposure is within it (always without one).
type MigratedExposure struct {
	Total  money.Minor
	Limit  *money.Minor
	Within bool
}

// MigratedLimit is a customer's credit limit in a company as a run reads
// it: its amount in minor units of the company's currency, which a limit
// is always in, its next review date, nil for none, and whether it is
// active rather than waiting for its approval.
type MigratedLimit struct {
	Amount     money.Minor
	NextReview *time.Time
	Active     bool
}

// DunningBlocks blocks customers from dunning in a company until a person
// releases the block, and reads the reasons of such blocks back, by
// customer (collections' Migration, A008).
type DunningBlocks interface {
	TakeOver(ctx context.Context, legalEntity, customer uuid.UUID, reason string) (uuid.UUID, error)
	Blocks(ctx context.Context, legalEntity uuid.UUID, customers []uuid.UUID) (map[uuid.UUID]string, error)
}

// Orders creates purchase orders and records goods receipts, whose value
// the migrated journal carries (procurement).
type Orders interface {
	CreateOrder(ctx context.Context, in procurement.NewOrder) (procurement.PurchaseOrder, error)
	ReleaseLoadedOrder(ctx context.Context, id uuid.UUID, ifMatch func(int32) error, valuation string) (procurement.PurchaseOrder, error)
	PostLoadedReceipt(ctx context.Context, in procurement.ReceiptInput) (procurement.GoodsReceipt, error)
}

// OrderLocks locks a purchase order's items until the transaction ends,
// in item order, as a goods movement locks them (procurement): the load
// takes every item lock its receipts need before the first of them posts.
type OrderLocks interface {
	LockItems(ctx context.Context, id uuid.UUID, items []int32) error
}

// OrderValues reads purchase order totals, and an order an earlier run
// loaded, whose valuation says whether its GR/IR positions are topped up
// (procurement).
type OrderValues interface {
	Value(ctx context.Context, ids []uuid.UUID) (int, money.Minor, error)
	Order(ctx context.Context, id uuid.UUID) (procurement.Order, bool, error)
}

// Invoices enters supplier invoices, and takes over what SAP's posted
// invoice documents invoiced on order items and SAP's open down payments
// (payables).
type Invoices interface {
	CreateInvoice(ctx context.Context, in payables.Input, source string) (payables.Invoice, error)
	TakeOverInvoiced(ctx context.Context, in payables.MigratedInvoice) (uuid.UUID, error)
	TakeOverDownPayment(ctx context.Context, in payables.MigratedDownPayment) (payables.DownPaymentRequest, error)
}

// InvoiceCounts counts supplier invoices by kind (payables).
type InvoiceCounts interface {
	Count(ctx context.Context, ids []uuid.UUID) (map[string]int, error)
}

// InvoicedQuantities reads the quantities migrated documents invoiced on
// order items, by order and item (payables).
type InvoicedQuantities interface {
	MigratedQuantities(ctx context.Context, orders []uuid.UUID) (map[uuid.UUID]map[int32]string, error)
}

// Postings posts journal entries, clears migrated open items and reads
// what earlier runs took over of GR/IR positions (ledger).
type Postings interface {
	Post(ctx context.Context, in ledger.Posting) (ledger.Entry, error)
	TakenOverGRIR(ctx context.Context, legalEntity uuid.UUID, orders []uuid.UUID) (map[uuid.UUID]ledger.GRIRTakenOverOrder, error)
	Clear(ctx context.Context, legalEntity uuid.UUID, date time.Time, by ledger.ItemRef, items []ledger.ItemRef) (uuid.UUID, error)
	EntryYears(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]int16, error)
	EntryCurrencies(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]string, error)
	ClearedTogether(ctx context.Context, items []ledger.ItemRef) (bool, error)
	LockAllEntries(ctx context.Context) error
}

// Reports reads ledger totals for reconciliation (ledger).
type Reports interface {
	Totals(ctx context.Context, legalEntity uuid.UUID, fiscalYear int16) (ledger.Totals, error)
	OpenPayables(ctx context.Context, legalEntity uuid.UUID, fiscalYear int16) (map[uuid.UUID]money.Minor, error)
	OpenPayableItems(ctx context.Context, legalEntity uuid.UUID, fiscalYear int16) (map[uuid.UUID]int, error)
	OpenPayablesByTradingPartner(ctx context.Context, legalEntity uuid.UUID, fiscalYear int16) (map[uuid.UUID]money.Minor, error)
	BalancesByTradingPartner(ctx context.Context, legalEntity uuid.UUID, fiscalYear int16) ([]ledger.PartnerBalance, error)
	OpenDownPayments(ctx context.Context, legalEntity uuid.UUID, fiscalYear int16) (map[uuid.UUID]money.Minor, error)
	OpenForeignItems(ctx context.Context, legalEntity uuid.UUID, fiscalYear int16) (map[uuid.UUID]map[string]money.Minor, error)
	OpenReceivables(ctx context.Context, legalEntity uuid.UUID, fiscalYear int16) (map[uuid.UUID]money.Minor, map[uuid.UUID]int, error)
	OpenForeignReceivables(ctx context.Context, legalEntity uuid.UUID, fiscalYear int16) (map[uuid.UUID]map[string]money.Minor, error)
	OpenItemsByMethod(ctx context.Context, legalEntity uuid.UUID, fiscalYear int16) (map[uuid.UUID]map[string]ledger.FixedMethodItems, error)
	OpenGRIR(ctx context.Context, legalEntity uuid.UUID, orders []uuid.UUID) (map[uuid.UUID]map[int32]ledger.OpenGRIR, error)
	EntryTotals(ctx context.Context, legalEntity uuid.UUID, fiscalYear int16, ids []uuid.UUID) (ledger.Totals, error)
}

// Secrets resolves a connector's secret reference: the server's resolver
// (internal/platform/secrets), which connectors reach only through
// tenantSecret.
type Secrets interface {
	Resolve(ctx context.Context, ref string) (string, error)
}

// tenantSecret resolves a connector's secret_ref through the server's
// resolver only when it is under the tenant's own namespace,
// vault:<mount>/tenants/<tenant_id>/… (product owner 2026-11-16, ADR-0017
// As built): the resolver reads whatever the server may, so an env: or
// file: reference, or another tenant's path, would hand a tenant the
// server's or another tenant's credentials. A reference stored before the
// rule is refused here, on use.
func tenantSecret(ctx context.Context, r Secrets, tenant uuid.UUID, ref string) (string, error) {
	v, err := secrets.ResolveTenant(ctx, r, tenant, ref)
	if err != nil {
		return "", fmt.Errorf("integration: secret_ref %s: %w", ref, err)
	}
	return v, nil
}

// checkSecretRef refuses a secret_ref a tenant writes outside its own
// namespace (tenantSecret); nil, no reference, passes.
func checkSecretRef(ref *string, tenant uuid.UUID) error {
	if ref == nil || secrets.TenantRef(*ref, tenant) == nil {
		return nil
	}
	return problem.Invalid("integration.invalid_secret_ref", "secret_ref", "A vault reference under the tenant's own namespace, vault:<mount>/tenants/"+
		tenant.String()+"/<path>#<field>: env: and file: references, and any other vault path, are the server's.")
}

// Requesters refuses a run's deferred work acting as a requester no longer
// active (identity, PO 2026-11-03).
type Requesters interface {
	MayAct(ctx context.Context, tx pgx.Tx, id uuid.UUID) error
}

// Endpoints implements the integration part of the generated API.
type Endpoints struct {
	Pages         *pagination.Codec
	LegalEntities LegalEntities
	Accounts      Accounts
	Settings      Settings
	Partners      Partners
	Suppliers     Suppliers
	Customers     Customers
	Sales         CustomerSales
	Credit        CreditLimits  // customers' credit limits (A008)
	Dunning       DunningBlocks // customers' dunning blocks (A008)
	Orders        Orders
	OrderLocks    OrderLocks
	OrderValues   OrderValues
	Invoices      Invoices
	InvoiceCounts InvoiceCounts
	Invoiced      InvoicedQuantities
	Postings      Postings
	Reports       Reports
	Centers       Centers
	Materials     Materials
	OrgUnits      OrgUnits
	Stock         Stock
	Prices        Prices      // SAP's condition records as price records (V277)
	SalesOrders   SalesOrders // SAP's open sales orders as confirmed orders (V258)
	Actuals       CenterActuals
	Secrets       Secrets
	Requesters    Requesters       // the workflow's Execute refuses a requester no longer active
	Keys          Sealer           // seals webhook secrets with the tenant's key
	Resolver      egress.Resolver  // resolves webhook hosts when a URL is written
	Receiver      netip.AddrPort   // the walkthrough's webhook receiver, a URL may name it (ERP_WALKTHROUGH_RECEIVER, development only); zero: none
	ExtractDir    string           // sap_file connectors read extracts below it; empty: they cannot be used
	SAP           sap.Getter       // the egress client sap_odata connectors are read through (sap.NewClient); nil: they cannot be read
	Now           func() time.Time // the clock replay, ping and a migration run's day read, the dispatcher's where both are wired; nil: the wall clock
	Workflows     bool             // runs leave the request and run as workflows (ADR-0012); false: they complete within it
	RefuseEBICS   bool             // production: bank_ebics connectors and the e-invoicing stand-in cannot be created or enabled (ADR-0038, T44d; ADR-0061 §3)
}

// record publishes the events and adds the audit entry of a change; the
// action names the object type (integration.connector.create).
func record(ctx context.Context, action string, id uuid.UUID, detail map[string]any, events ...outbox.Event) error {
	return audit.Record(ctx, action, audit.ObjectTypeOf(action), id, detail, events...)
}

func noRows(err error) bool { return errors.Is(err, pgx.ErrNoRows) }
