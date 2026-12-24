package replenishmentagent

import (
	"cmp"
	"strconv"
	"strings"

	"github.com/google/uuid"
)

// Ordered is an order recommendation's first line read back (V466, ADR-0072
// As built V466): what a person accepting it orders, as the agent's check
// held it to the proposal (orderLine). One source is named: a contract's
// item, a catalog item or an earlier purchase order.
type Ordered struct {
	Quantity, Unit  string
	SupplierID      uuid.UUID
	ContractID      *uuid.UUID
	ContractItemNo  *int32
	CatalogItemID   *uuid.UUID
	PurchaseOrderID *uuid.UUID
}

// OrderOf reads the order a recommendation of kind Order names in its
// first line; false for content not in that form, or naming an id or item
// number that is none.
func OrderOf(content string) (Ordered, bool) {
	first, _, _ := strings.Cut(content, "\n")
	m := orderLine.FindStringSubmatch(strings.TrimSpace(first))
	if m == nil {
		return Ordered{}, false
	}
	var err error
	id := func(s string) *uuid.UUID {
		if s == "" {
			return nil
		}
		v, e := uuid.Parse(s)
		err = cmp.Or(err, e)
		return &v
	}
	out := Ordered{Quantity: m[1], Unit: m[2], SupplierID: *id(m[3]), ContractID: id(m[6]), CatalogItemID: id(m[8]), PurchaseOrderID: id(m[9])}
	if m[7] != "" {
		n, e := strconv.ParseInt(m[7], 10, 32)
		no := int32(n)
		out.ContractItemNo, err = &no, cmp.Or(err, e)
	}
	return out, err == nil
}
