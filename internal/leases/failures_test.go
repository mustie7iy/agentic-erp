package leases_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
)

// TestDatabaseFailures calls every handler outside a unit of work and
// with each of its database statements failing in turn.
func TestDatabaseFailures(t *testing.T) {
	e := setup(t)
	h := endpoints(t)
	id := uuid.MustParse(e.create(t, office)["id"].(string))
	active := e.create(t, yearly)["id"].(string)
	e.Must(200, "POST", contracts+"/"+active+":activate", "", `"1"`)
	other := e.CostCenterFrom(t, e.DE, "CC-OTHER", "2026-01-01", nil)
	modified := e.active(t, office)
	e.modify(t, modified, `"2"`, map[string]any{"kind": "reassessment", "effective_date": "2026-03-01",
		"payment_amount": map[string]any{"amount": "1100.00", "currency": "EUR"}, "reason": "Indexed."})
	day := func(year int, month time.Month, d int) time.Time {
		return time.Date(year, month, d, 0, 0, 0, 0, time.UTC)
	}
	calls := map[string]func(ctx context.Context) error{
		"create": func(ctx context.Context) error {
			_, err := h.CreateLeaseContract(ctx, &gen.LeaseContractCreate{LegalEntityID: e.DE, LessorID: e.Supplier, CostCenterID: e.center,
				CommencementDate: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), TermMonths: 12, PaymentAmount: gen.Money{Amount: "100.00", Currency: "EUR"},
				PaymentFrequency: "monthly", PaymentTiming: "arrears", AnnualDiscountRatePercent: "5"}, gen.CreateLeaseContractParams{})
			return err
		},
		"get": func(ctx context.Context) error {
			_, err := h.GetLeaseContract(ctx, gen.GetLeaseContractParams{ID: id})
			return err
		},
		"activate": func(ctx context.Context) error {
			_, err := h.ActivateLeaseContract(ctx, gen.ActivateLeaseContractParams{ID: id, IfMatch: `"1"`})
			return err
		},
		"correct a draft": func(ctx context.Context) error {
			_, err := h.UpdateLeaseContract(ctx, &gen.LeaseContractUpdate{TermMonths: gen.NewOptInt32(24), LessorID: gen.NewOptUUID(e.Vendor),
				CostCenterID: gen.NewOptUUID(other)}, gen.UpdateLeaseContractParams{ID: id, IfMatch: `"1"`})
			return err
		},
		"correct an active contract": func(ctx context.Context) error {
			_, err := h.UpdateLeaseContract(ctx, &gen.LeaseContractUpdate{CostCenterID: gen.NewOptUUID(other), Reason: gen.NewOptString("r")},
				gen.UpdateLeaseContractParams{ID: uuid.MustParse(active), IfMatch: `"2"`})
			return err
		},
		"schedule of a draft": func(ctx context.Context) error {
			_, err := h.GetLeaseSchedule(ctx, gen.GetLeaseScheduleParams{ID: id})
			return err
		},
		"schedule of an active contract": func(ctx context.Context) error {
			_, err := h.GetLeaseSchedule(ctx, gen.GetLeaseScheduleParams{ID: uuid.MustParse(active)})
			return err
		},
		"liability split": func(ctx context.Context) error {
			_, err := h.GetLeaseLiabilitySplit(ctx, gen.GetLeaseLiabilitySplitParams{LegalEntityID: e.DE, KeyDate: time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC)})
			return err
		},
		"modify": func(ctx context.Context) error {
			_, err := h.CreateLeaseModification(ctx, &gen.LeaseModificationCreate{Kind: "reassessment", EffectiveDate: day(2026, 6, 1),
				ChangesFrom: gen.NewOptDate(day(2027, 1, 1)), PaymentAmount: gen.NewOptMoney(gen.Money{Amount: "120.00", Currency: "EUR"}), Reason: "r"},
				gen.CreateLeaseModificationParams{ID: uuid.MustParse(active), IfMatch: `"2"`})
			return err
		},
		"modify with a gain or a loss": func(ctx context.Context) error {
			_, err := h.CreateLeaseModification(ctx, &gen.LeaseModificationCreate{Kind: "modification", EffectiveDate: day(2026, 6, 1),
				ChangesFrom: gen.NewOptDate(day(2027, 1, 1)), TermMonths: gen.NewOptInt32(24), AnnualDiscountRatePercent: gen.NewOptString("10"),
				Reason: "r"}, gen.CreateLeaseModificationParams{ID: uuid.MustParse(active), IfMatch: `"2"`})
			return err
		},
		"modifications": func(ctx context.Context) error {
			_, err := h.ListLeaseModifications(ctx, gen.ListLeaseModificationsParams{ID: uuid.MustParse(modified)})
			return err
		},
		"list": func(ctx context.Context) error {
			_, err := h.ListLeaseContracts(ctx, gen.ListLeaseContractsParams{})
			return err
		},
	}
	for name, call := range calls {
		t.Run(name, func(t *testing.T) {
			if err := call(context.Background()); err == nil {
				t.Error("outside a unit of work: got nil error, want an error")
			}
			apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, name, call)
		})
	}
	t.Run("modifications page size", func(t *testing.T) {
		err := e.inRequest(t, func(ctx context.Context) error {
			_, err := h.ListLeaseModifications(ctx, gen.ListLeaseModificationsParams{ID: uuid.MustParse(modified), PageSize: gen.NewOptInt32(0)})
			return err
		})
		if p := problem.From(err); p.Code != "request.invalid_page_size" {
			t.Errorf("got %v, want request.invalid_page_size", p)
		}
	})
	t.Run("list page size", func(t *testing.T) {
		err := e.inRequest(t, func(ctx context.Context) error {
			_, err := h.ListLeaseContracts(ctx, gen.ListLeaseContractsParams{PageSize: gen.NewOptInt32(0)})
			return err
		})
		if p := problem.From(err); p.Code != "request.invalid_page_size" {
			t.Errorf("got %v, want request.invalid_page_size", p)
		}
	})
}
