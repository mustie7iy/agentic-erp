package integration

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/config"
)

// prices checks the condition records (V277) after the material master
// and the customers, which they name.
func (q *qualityCheck) prices() {
	_, issues := pricesOf(q.e, q.t, q.plannedMaterials(), q.plannedCustomers())
	q.out = append(q.out, issues...)
}

// plannedMaterials are the materials the run takes over, whose issues
// materialMaster reported.
func (q *qualityCheck) plannedMaterials() []sapMaterial {
	plants, _ := plantsOf(q.e)
	mats, _ := materialsOf(q.e, q.t, plants)
	return mats
}

// plannedCustomers are the customers the run takes over, whose issues
// customers reported.
func (q *qualityCheck) plannedCustomers() []sapCustomer {
	plan, _ := customersOf(q.e, q.t)
	return plan
}

// PriceBatchRef is a price batch a run's load recorded (V277): its
// company, by code and id, the batch and the records it holds.
type PriceBatchRef struct {
	CompanyCode   string    `json:"company_code"`
	LegalEntityID uuid.UUID `json:"legal_entity_id"`
	BatchID       uuid.UUID `json:"batch_id"`
	Records       int       `json:"records"`
}

// prices takes over the condition records the plan takes over (pricesOf)
// that no run took over before (KONP/<KNUMH>), last, once the customers
// and materials they name are there and set up: per company, in company
// code order, one step recording them in a batch (more beyond the bound
// of a batch), each record kept as KONP/<KNUMH>. A refused record refuses
// the company's records, and the load: the refusal names each by its
// reference. The records take no lock another writer takes after them:
// price records are inserted, never changed (ADR-0067 §10).
func (l *loader) prices(ctx context.Context) error {
	plants, _ := plantsOf(l.ext)               // the quality gate reported
	mats, _ := materialsOf(l.ext, l.t, plants) // what each of these
	planned, _ := pricesOf(l.ext, l.t, mats, l.customerPlan)
	byCompany := map[string][]sapPrice{}
	for _, p := range planned {
		if _, ok := l.refs["KONP/"+p.knumh]; !ok {
			byCompany[p.company] = append(byCompany[p.company], p)
		}
	}
	for _, company := range sortedKeys(byCompany) {
		if err := l.takeOverPrices(ctx, company, byCompany[company]); err != nil {
			return err
		}
	}
	return nil
}

// takeOverPrices records a company's records in one step.
func (l *loader) takeOverPrices(ctx context.Context, company string, prices []sapPrice) error {
	records, err := l.priceRecords(ctx, prices)
	if err != nil {
		return err
	}
	le := l.t.entities[company].ID
	var batches []TakenOverBatch
	done, err := l.step(ctx, "KONP", company, func() error {
		var err error
		if batches, err = l.e.Prices.TakeOver(ctx, le, "Migration run "+l.run.ID.String()+": SAP's condition records", records); err != nil {
			return err
		}
		i := 0
		for _, b := range batches {
			for _, id := range b.Records {
				if err := l.addRef(ctx, "sales.price", id, "KONP", prices[i].knumh); err != nil {
					return err
				}
				i++
			}
		}
		return nil
	})
	if !done {
		return err
	}
	for _, b := range batches {
		l.counts.Prices += len(b.Records)
		l.priceBatches = append(l.priceBatches, PriceBatchRef{CompanyCode: company, LegalEntityID: le, BatchID: b.ID, Records: len(b.Records)})
	}
	return nil
}

// priceRecords are the records a company's planned prices become: the
// item key the number of the material its MATNR was migrated as, the
// customer the partner its KUNNR was.
func (l *loader) priceRecords(ctx context.Context, prices []sapPrice) ([]MigratedPrice, error) {
	numbers, err := l.pricedMaterials(ctx, prices)
	if err != nil {
		return nil, err
	}
	out := make([]MigratedPrice, len(prices))
	for i, p := range prices {
		out[i] = MigratedPrice{Ref: "KONP/" + p.knumh, LegalEntityID: l.t.entities[p.company].ID, ItemKey: numbers[p.matnr], ConditionType: p.kschl,
			Kind: p.kind, ValidFrom: p.validFrom, ValidTo: p.validTo}
		if p.kunnr != "" {
			id := l.refs["KNA1/"+p.kunnr]
			out[i].CustomerID = &id
		}
		l.priceRate(&out[i], p)
	}
	return out, nil
}

// priceRate gives a record its rate by its kind.
func (l *loader) priceRate(out *MigratedPrice, p sapPrice) {
	switch p.kind {
	case config.ConditionPrice:
		out.Unit, out.PriceUnit, out.Currency, out.UnitPrice = p.unit, p.priceUnit, p.currency, l.plain(p.rate, p.currency)
	case config.ConditionDiscountPercent:
		out.Percent = p.percent
	default:
		out.Currency, out.Amount = p.currency, l.plain(p.rate, p.currency)
	}
}

// pricedMaterials are the numbers of the materials the prices name, by
// MATNR, as the runs migrated them.
func (l *loader) pricedMaterials(ctx context.Context, prices []sapPrice) (map[string]string, error) {
	matnrs := make([]string, len(prices))
	for i, p := range prices {
		matnrs[i] = p.matnr
	}
	return l.migratedNumbers(ctx, matnrs)
}

// migratedNumbers are the numbers of the materials of the MATNRs, by
// MATNR, as the runs migrated them (MARA/<MATNR>).
func (l *loader) migratedNumbers(ctx context.Context, matnrs []string) (map[string]string, error) {
	byID := map[uuid.UUID]string{}
	var ids []uuid.UUID
	for _, matnr := range matnrs {
		if id := l.refs["MARA/"+matnr]; byID[id] == "" {
			byID[id], ids = matnr, append(ids, id)
		}
	}
	ms, err := l.e.Materials.Materials(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("integration: the numbers of %d materials: %w", len(ids), err)
	}
	out := make(map[string]string, len(ms))
	for id, m := range ms {
		out[byID[id]] = m.Number
	}
	return out, nil
}

// priceText is a price record as the reconciliation compares it, by
// what SAP's record says: its material, its customer ("every customer"
// for none), its condition type and rate, and its validity.
func priceText(matnr, kunnr, kschl, rate string, from time.Time, to *time.Time) string {
	until := "open"
	if to != nil {
		until = to.Format(time.DateOnly)
	}
	customer := "every customer"
	if kunnr != "" {
		customer = "customer " + kunnr
	}
	return strings.Join([]string{"material " + matnr, customer, kschl + " " + rate, "valid " + from.Format(time.DateOnly) + " to " + until}, "; ")
}
