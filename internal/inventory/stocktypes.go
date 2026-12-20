package inventory

import (
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
)

// Stock types (S1c3; ADR-0082 As built S1c3): the stock of a material at
// a storage location, and of a batch there, is held as unrestricted-use
// stock, stock in quality inspection and blocked stock (SAP MARD's and
// MCHB's LABST, INSME and SPEME, from memory): inventory.stock's and
// inventory.batch_stock's quantity, quality_inspection and blocked. Every
// movement but a transfer posting between stock types moves unrestricted
// stock, and only unrestricted stock is available: the availability
// check (PlantStock), the planning run's stock (PlantStock), a delivery's
// pick (Held) and goods issue, a count's book quantity and every issue
// read and take the unrestricted quantity alone. A person moves stock
// between the types by six movement types of their own (321 and 322, 343
// and 344, 349 and 350; SAP's, from memory), each a material document of
// one line out of the type it moves from and one into the type it moves
// to at the same storage location, of the same batch, and each reversed
// by the other of its pair, as SAP's reversal movement types are posted
// on their own too (from memory). A transfer between types stays at its
// location and in its valuation, so it moves no value and posts nothing
// to the ledger (post), and the material's valuation, its quantity and
// value, covers all three types.

// The stock types a movement line moves (inventory.movement.stock_type).
const (
	Unrestricted      = "unrestricted"
	QualityInspection = "quality_inspection"
	Blocked           = "blocked"
)

func init() {
	// takeStock and takeBatches refuse a shortage of a stock type first,
	// naming it; these are the database's answers should one pass them.
	problem.RegisterConstraint("stock_quality_inspection_not_negative", typeShortage)
	problem.RegisterConstraint("stock_blocked_not_negative", typeShortage)
	problem.RegisterConstraint("batch_stock_quality_inspection_not_negative", typeShortage)
	problem.RegisterConstraint("batch_stock_blocked_not_negative", typeShortage)
}

// typeShortage is the database's refusal of a stock type below zero.
func typeShortage() *problem.Problem {
	return problem.Conflict("inventory.insufficient_stock", "A goods movement would take a location's stock in quality inspection or blocked "+
		"below zero.")
}

// stockType is the stock type the line moves: unrestricted when it names
// none, as every line a document other than a transfer between stock
// types makes.
func (l Line) stockType() string {
	if l.StockType == "" {
		return Unrestricted
	}
	return l.StockType
}

// movesLocation says whether the transfer receives at another storage
// location: a transfer between storage locations or plants does, one
// between stock types stays where it is.
func (mt movementType) movesLocation() bool {
	return mt.transfer == betweenStorageLocations || mt.transfer == betweenPlants
}

// carriesSerials says whether an item of the movement type names the
// serial numbers of a serial-managed material: a type that carries
// batches and serial numbers (tracked) but one that moves quality
// inspection or blocked stock (from: a transfer between stock types, a
// scrapping out of them, V354), which does not carry serial numbers yet
// (where a serial number is held is a location, not a stock type, so a
// serial-managed material holds no stock of those types). A stock
// transport order's movements carry them since S2g3.
func (mt movementType) carriesSerials() bool {
	return mt.tracked && mt.from == ""
}

// betweenTypes are the lines of a transfer between stock types of the
// item's line out of its location's stock: that line out of the type the
// movement type moves from, and the same quantity into the type it moves
// to, at the same location, of the same batch, with the same reason.
func betweenTypes(out Line, mt movementType, quantity string) []Line {
	in := out
	out.StockType, in.StockType, in.Quantity = mt.from, mt.to, quantity
	return []Line{out, in}
}

// originalType is the movement type of the document a reversal reverses:
// its type's forward type, or the other of a stock type pair, which
// reverse each other (S1c3); a document that reverses none, its own.
func (d Document) originalType() string {
	mt := movementTypes[d.MovementType]
	switch {
	case d.ReversalOfID == nil:
		return d.MovementType
	case mt.reverses != "":
		return mt.reverses
	}
	return mt.reversal
}

// stockTypeName names a stock type in a message: "unrestricted", "in
// quality inspection" or "blocked".
func stockTypeName(t string) string {
	switch t {
	case QualityInspection:
		return "in quality inspection"
	case Blocked:
		return "blocked"
	}
	return "unrestricted"
}
