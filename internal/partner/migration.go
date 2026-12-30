package partner

import (
	"context"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// Migration loads business partners for the integration context's
// migration runs. The run itself is the governed act (a reconciled load
// started by a person with integration.migration.run), so the changes it
// makes are applied at once instead of waiting for approval requests.
type Migration struct {
	Ports Ports
}

// backdating is how many days before partner's day (partnerDay: the
// earliest of the tenant's companies' days) a new bank account may start.
// It is unexported and no input type holds it, so no request can set it: CreatePartner,
// RequestBankAccount and ApplyChange always pass noBackdating, and only
// Migration.Create passes migrationBackdating. The one route to it is a
// migration run (integration.migration.run, a person's or an agent's),
// for the suppliers it creates, on the day the run computes (product
// owner 2026-11-02; ADR-0051 As built).
type backdating int

const (
	// noBackdating is the backdating control
	// (partner.backdated_bank_account): an account starts on partner's day
	// or later.
	noBackdating backdating = 0
	// migrationBackdating lets the bank accounts of a partner a migration
	// run creates start on the day before partner's day, the day the run
	// dates them (integration's supplierBank, product owner 2026-11-02):
	// one day, never more.
	migrationBackdating backdating = 1
)

// earliest is the first day a new bank account may start when partner's
// day is day.
func (b backdating) earliest(day time.Time) time.Time { return day.AddDate(0, 0, -int(b)) }

// allowed says in a refusal which first days are accepted.
func (b backdating) allowed() string {
	if b == noBackdating {
		return "today or later"
	}
	return "yesterday or later"
}

// Create creates the partner and applies its create change, the one this
// call made: the migration's backdating reaches only a partner it creates
// here, never one that exists. A tax registration number another partner
// has does not stop the load (T89a): the run is the governed act, started
// by a person on the extract its quality gate checked, and the applied
// change lists the duplicates. A tax number under a scheme that is not in
// the tenant's list loads as the source has it and is listed for review;
// one under a listed scheme is checked as any other (ADR-0088).
func (m Migration) Create(ctx context.Context, in NewPartner) (uuid.UUID, error) {
	in.ConfirmDuplicate, in.unlistedSchemes = true, true
	bp, c, err := createPartner(ctx, m.Ports, in, migrationBackdating)
	if err != nil {
		return uuid.Nil, err
	}
	_, err = applyChange(ctx, m.Ports.Schemas, m.Ports.Now, c.ID, migrationBackdating)
	return bp.ID, err
}

// Today is partner's day in the request (partnerDay), at the instant its
// checks of the run's partners read it: the day a migration run dates the
// addresses and bank accounts it loads by.
func (m Migration) Today(ctx context.Context) (time.Time, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return time.Time{}, err
	}
	return partnerDay(ctx, tx, m.Ports.Schemas, m.Ports.Now)
}

// AddCompanies sets the partner up as a supplier of more legal entities.
func (m Migration) AddCompanies(ctx context.Context, id uuid.UUID, companies []SupplierCompanyInput, reason string) error {
	c, err := RequestUpdate(ctx, m.Ports, id, Changes{SupplierCompanies: companies}, reason)
	if err != nil {
		return err
	}
	_, err = ApplyChange(ctx, m.Ports.Schemas, m.Ports.Now, c.ID)
	return err
}

// AddCustomerCompanies sets the partner up as a customer of more legal
// entities, giving it the customer role when it has not got it (V235): a
// supplier SAP's customer master names as the vendor it is too
// (KNA1-LIFNR) becomes one partner with both roles, and a customer an
// earlier run loaded is set up in the companies a later run adds. The
// change is applied at once, as AddCompanies applies a supplier's.
func (m Migration) AddCustomerCompanies(ctx context.Context, id uuid.UUID, companies []CustomerCompanyInput, reason string) error {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return err
	}
	bp, err := getPartner(ctx, tx, id, false)
	if err != nil {
		return problem.Reference(err, "partner_id", "business partner", "no business partner with this id")
	}
	var roles []string // nil: unchanged
	if !slices.Contains(bp.Roles, "customer") {
		roles = append(slices.Clone(bp.Roles), "customer")
	}
	c, err := RequestUpdate(ctx, m.Ports, id, Changes{Roles: roles, CustomerCompanies: companies}, reason)
	if err != nil {
		return err
	}
	_, err = ApplyChange(ctx, m.Ports.Schemas, m.Ports.Now, c.ID)
	return err
}

// Block blocks the partner.
func (Migration) Block(ctx context.Context, id uuid.UUID, reason string) error {
	_, err := Block(ctx, id, func(int32) error { return nil }, reason)
	return err
}
