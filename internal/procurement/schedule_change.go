package procurement

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// A schedule line changed or deleted (V186, ADR-0070 §6): while it is
// still scheduled, a line of an active scheduling agreement has its
// delivery date or quantity changed, or is deleted. The item it asks for
// and its number never change. A deleted line is kept with its number and
// is then fixed, as a called-off line is. Both read the contract and then
// the line under their row locks, as entering and calling off a line do,
// so every write of one agreement's schedule runs one after another in
// the same lock order.

// ScheduleLineChange is the input of changeScheduleLine: a nil field is
// left as it is. Unit goes with Quantity.
type ScheduleLineChange struct {
	DeliveryDate   *time.Time
	Quantity, Unit *string
}

// apply is line l of agreement c with ch applied, as the input a line is
// entered with, so it is checked as a new line is.
func (ch ScheduleLineChange) apply(c Contract, l ScheduleLine) NewScheduleLine {
	in := NewScheduleLine{ItemNo: l.ItemNo, DeliveryDate: l.DeliveryDate, Quantity: l.Quantity, Unit: c.scheduled(l).Unit}
	if ch.DeliveryDate != nil {
		in.DeliveryDate = *ch.DeliveryDate
	}
	if ch.Quantity != nil {
		in.Quantity, in.Unit = *ch.Quantity, *ch.Unit
	}
	return in
}

// changeScheduleLine changes the date or quantity of line no of
// scheduling agreement contract, at the version the caller read. A change
// that leaves the line as it is (the quantity compared as a number)
// writes and records nothing and answers the line as it was.
func (e *Endpoints) changeScheduleLine(ctx context.Context, contract uuid.UUID, no int32, ifMatch func(int32) error,
	ch ScheduleLineChange) (Contract, ScheduleLine, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return Contract{}, ScheduleLine{}, err
	}
	c, err := agreement(ctx, tx, contract, "changing a schedule line")
	if err != nil {
		return Contract{}, ScheduleLine{}, err
	}
	l, err := scheduledLine(ctx, tx, c, no, ifMatch)
	if err != nil {
		return Contract{}, ScheduleLine{}, err
	}
	in := ch.apply(c, l)
	if err := in.check(c); err != nil {
		return Contract{}, ScheduleLine{}, err
	}
	tag, err := tx.Exec(ctx, `UPDATE procurement.schedule_line SET delivery_date = $2, quantity = $3::numeric, version = version + 1, updated_by = $4
		WHERE id = $1 AND purchase_order_id IS NULL AND NOT is_deleted AND (delivery_date, quantity) IS DISTINCT FROM ($2::date, $3::numeric)`,
		l.ID, in.DeliveryDate, in.Quantity, p.ID)
	if err != nil {
		return Contract{}, ScheduleLine{}, fmt.Errorf("procurement: change schedule line %s: %w", l.ID, err)
	}
	if tag.RowsAffected() == 0 {
		return c, l, nil
	}
	changed, err := readLine(ctx, tx, l.ID)
	if err != nil {
		return Contract{}, ScheduleLine{}, err
	}
	return c, changed, e.scheduleChanged(ctx, c, changed, "update", "changed", &l)
}

// deleteScheduleLine deletes line no of scheduling agreement contract, at
// the version the caller read: the line is kept, in status deleted.
func (e *Endpoints) deleteScheduleLine(ctx context.Context, contract uuid.UUID, no int32, ifMatch func(int32) error) (Contract, ScheduleLine, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return Contract{}, ScheduleLine{}, err
	}
	c, err := agreement(ctx, tx, contract, "deleting a schedule line")
	if err != nil {
		return Contract{}, ScheduleLine{}, err
	}
	l, err := scheduledLine(ctx, tx, c, no, ifMatch)
	if err != nil {
		return Contract{}, ScheduleLine{}, err
	}
	if _, err := tx.Exec(ctx, `UPDATE procurement.schedule_line SET is_deleted = true, version = version + 1, updated_by = $2
		WHERE id = $1 AND purchase_order_id IS NULL AND NOT is_deleted`, l.ID, p.ID); err != nil {
		return Contract{}, ScheduleLine{}, fmt.Errorf("procurement: delete schedule line %s: %w", l.ID, err)
	}
	deleted, err := readLine(ctx, tx, l.ID)
	if err != nil {
		return Contract{}, ScheduleLine{}, err
	}
	return c, deleted, e.scheduleChanged(ctx, c, deleted, "delete", "deleted", nil)
}
