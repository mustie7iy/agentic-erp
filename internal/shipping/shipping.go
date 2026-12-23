// Package shipping is the shipping context (ADR-0083; 02-architecture
// §2.2, 03-data-model §3.36): outbound deliveries of sales orders (SAP
// LIKP and LIPS), each of one confirmed order's items of materials kept in
// stock from one plant's storage location, numbered from its company's
// outbound_delivery range (create.go, S2a); their picking, up to what the
// location holds (pick.go, S2a); their goods issue (S2b1) and its
// reversal (reverse.go, S2b3), their partial goods issues, each reversed
// on its own (partial.go, S2b5), naming the batches and serial numbers of
// the materials managed by them (issue_tracked.go, S2f2, S2g2), and,
// when their rest will not be picked, its closing short at what they
// issued (closeshort.go, S2b6), and, while nothing of it stands issued,
// its cancellation with a reason (cancel.go, S2b7). A
// delivery's shipment is recorded as a transport system reports it
// (shipment.go, S2r), and its trade compliance as a trade compliance
// service screens it, which its goods issue waits for (trade.go, S2s;
// ADR-0082 As built S2s). The customer's receipt of a goods-issued
// delivery is recorded as its proof of delivery, which posts nothing
// (proof.go, S2a2).
//
// The context is a leaf (ADR-0083 §1). It reads the sales order through
// sales' published read (sales.Orders) and has sales hold the quantities
// a delivery takes on the order (sales' Ship), so an order change is
// judged on them; it reads materials through materials' published API,
// the stock a pick checks and the goods issue and its reversal through
// inventory's (inventory.Endpoints.Held, IssueForDelivery,
// ReverseForDelivery),
// tenancy's companies and org units, the ledger's fiscal calendar and the
// configuration's number ranges and company dates, through the ports
// below, which the composition root wires.
package shipping

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/inventory"
	"github.com/mustie7iy/agentic-erp/internal/materials"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/partner"
	"github.com/mustie7iy/agentic-erp/internal/platform/pagination"
	"github.com/mustie7iy/agentic-erp/internal/sales"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// NumberRange is the document type outbound deliveries draw their
// numbers from (configuration number_ranges, ADR-0004).
const NumberRange = "outbound_delivery"

// Statuses of a delivery.
const (
	Created            = "created"
	GoodsIssued        = "goods_issued"
	GoodsIssueReversed = "goods_issue_reversed"
	ClosedShort        = "closed_short"
	Cancelled          = "cancelled"
	NotPicked          = "not_picked"
	PartlyPicked       = "partly_picked"
	Picked             = "picked"
)

// Org unit kinds a delivery ships from (tenancy.OrgUnitKinds).
const (
	kindPlant           = "plant"
	kindStorageLocation = "storage_location"
)

// Orders reads a sales order with its items (sales.Orders).
type Orders interface {
	Order(ctx context.Context, id uuid.UUID) (sales.Order, bool, error)
}

// Shipments has sales hold what a delivery takes of an order, record its
// goods issue on the order and the issue's reversal, and give back what
// a delivery closed short or cancelled held (sales' Endpoints.Ship,
// Issue, ReverseIssue, CloseShort and CancelDelivery, ADR-0083 §4-§5, As
// built S2b3, S2b6, S2b7); HoldReturns takes the lock a return receipt
// naming the delivery takes, before a reversal's inventory locks (V433).
type Shipments interface {
	Ship(ctx context.Context, in sales.ShipInput) (sales.Shipped, error)
	Issue(ctx context.Context, in sales.GoodsIssue) (sales.Delivery, error)
	ReverseIssue(ctx context.Context, in sales.IssueReversal) (sales.Delivery, error)
	HoldReturns(ctx context.Context, outbound uuid.UUID) error
	CloseShort(ctx context.Context, in sales.ShortClosure) error
	CancelDelivery(ctx context.Context, in sales.DeliveryCancellation) error
}

// Stock reads what a storage location holds of a material, of its
// batches and of its serial numbers and posts a delivery's goods issue
// and its reversal (inventory's Endpoints.Held, HeldBatches, HeldSerials,
// IssueForDelivery and ReverseForDelivery).
type Stock interface {
	Held(ctx context.Context, material, plant, storageLocation uuid.UUID) (string, error)
	HeldBatches(ctx context.Context, material, plant, storageLocation uuid.UUID, numbers []string) (map[string]inventory.BatchOnHand, error)
	HeldSerials(ctx context.Context, material, plant, storageLocation uuid.UUID, numbers []string) ([]string, error)
	IssueForDelivery(ctx context.Context, reference string, in []inventory.DeliveryItem) (inventory.Document, error)
	ReverseForDelivery(ctx context.Context, id uuid.UUID, reference string) (inventory.Document, error)
}

// Materials reads materials by id (the materials context's published API).
type Materials interface {
	Materials(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]materials.Material, error)
}

// Partners names customers (partner.Payees): a delivery shows its
// customer's name as it is now, as a sales document does.
type Partners interface {
	Names(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]partner.Named, error)
}

// LegalEntities reads tenancy's companies and org units.
type LegalEntities interface {
	Entity(ctx context.Context, id uuid.UUID) (tenancy.Entity, bool, error)
	OrgUnits(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]tenancy.Unit, error)
}

// Numbers issues document numbers (configuration context).
type Numbers interface {
	Next(ctx context.Context, legalEntity uuid.UUID, documentType string, fiscalYear int16) (string, error)
}

// Calendar maps a company's date to its fiscal year (ledger context).
type Calendar interface {
	FiscalYear(ctx context.Context, legalEntity uuid.UUID, date time.Time) (int16, error)
}

// Screening reports whether a trade compliance service screens the
// deliveries of a company's plant (S2s; integration's TradeScreening,
// which the composition root wires, so shipping imports no context of
// the connectors), in the caller's transaction.
type Screening interface {
	Screens(ctx context.Context, company, plant string) (bool, error)
}

// People names principals (identity's people): a release names its
// person as they were named then, as sales' credit release does.
type People interface {
	PersonNames(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]string, error)
}

// Settings reads the active configuration: a company's time zone and the
// tenant's shortfall reasons (S2b8).
type Settings interface {
	Document(ctx context.Context) (*config.Config, int32, error)
}

// Endpoints implements the shipping part of the generated API.
type Endpoints struct {
	Pages         *pagination.Codec
	Orders        Orders
	Shipments     Shipments
	Stock         Stock
	Materials     Materials
	Partners      Partners
	LegalEntities LegalEntities
	Numbers       Numbers
	Calendar      Calendar
	Settings      Settings
	Screening     Screening
	People        People
	// Now is the clock a delivery is dated by, in its company's time
	// zone; nil: the wall clock.
	Now func() time.Time
}

// Item is an item of a delivery: a quantity of the order item OrderItemNo
// of a material, in the order item's unit, and what is picked of it.
type Item struct {
	ItemNo      int32     `json:"item_no"`
	OrderItemNo int32     `json:"order_item_no"`
	MaterialID  uuid.UUID `json:"material_id"`
	// ItemKey is the order item's key (V158), which the goods issue's cost
	// of goods sold line's profitability segment is derived from; nil for
	// an item delivered before it was kept.
	ItemKey     *string `json:"item_key"`
	Description string  `json:"description"`
	Quantity    string  `json:"quantity"`
	Unit        string  `json:"unit"`
	Picked      string  `json:"picked_quantity"`
	// Partly is what its partial goods issues issued of it, reversed ones
	// included (S2b5): their quantity went back to the order, not to the
	// delivery.
	Partly string `json:"partly_issued"`
	// Cost is what its goods issue took from the stock, minor units of
	// the delivery's Currency; nil before.
	Cost *money.Minor `json:"cost_amount"`
	// IssueLines are what its goods issue's lines issued of a
	// batch-managed or serial-managed material, by line (S2f2, S2g2); nil
	// before, and for another material.
	IssueLines []IssueLine `json:"issue_lines"`
	// PickedLines are the batches its latest pick named (V400), by line;
	// nil when that pick named none or a partial goods issue of it came
	// after.
	PickedLines []PickedLine `json:"picked_lines"`
}

// Delivery is a row of shipping.outbound_delivery with its items by item
// number. Once its goods issue is posted it names the day and the
// material document.
type Delivery struct {
	ID                     uuid.UUID
	LegalEntityID          uuid.UUID
	FiscalYear             int16
	Number                 string
	OrderID                uuid.UUID
	OrderNumber            string
	CustomerID             uuid.UUID
	CustomerNumber         string
	PlantID                uuid.UUID
	StorageLocationID      uuid.UUID
	Status                 string
	GoodsIssueDate         *time.Time
	MaterialDocumentID     *uuid.UUID
	MaterialDocumentNumber *string
	// Reversal is its goods issue's reversal (S2b3); nil while it is not
	// reversed.
	Reversal *Reversal
	// ClosedShortDate is the company's date it was closed short on
	// (S2b6); nil while it is not.
	ClosedShortDate *time.Time
	// CancelledDate and CancellationReason are the company's date it was
	// cancelled on and why (S2b7); nil while it is not.
	CancelledDate      *time.Time
	CancellationReason *string
	// Shortfall is why it was closed short (S2b8): the reason and the
	// note it was closed short with; zero while it is not, and for one
	// closed short without either.
	Shortfall Shortfall
	// PartialIssues are its partial goods issues by number (S2b5), each a
	// 601 of its own; the fields above are its goods issue's, which
	// issues the rest and closes it.
	PartialIssues []PartialIssue
	// Currency and Exponent are its items' costs', the company's; ""
	// before its goods issue.
	Currency string
	Exponent int
	Items    []Item
	// Shipment is the shipment a transport system planned it in (S2r);
	// nil until one is recorded.
	Shipment *Shipment
	// TradeCompliance is its screening by a trade compliance service
	// (S2s); nil when none screened its plant when it was created.
	TradeCompliance *TradeCompliance
	// Proof is the customer's receipt of it as confirmed (S2a2); nil
	// until one is recorded.
	Proof *ProofOfDelivery
	// OrderCreditBlocked is true for the delivery as its creation made it
	// when the credit check of its creation blocked its order (V063); not
	// stored, so false on every later read.
	OrderCreditBlocked bool
	Version            int32
	CreatedAt          time.Time
	CreatedBy          uuid.UUID
	UpdatedAt          time.Time
	UpdatedBy          uuid.UUID
}
