package ledger_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
)

// The further characteristics of a profitability segment (V159, ADR-0075
// As built V159): the customer's region, the company's only active sales
// organization and the item key's material group, derived at posting
// where the line enters none, entered and checked on a manual line,
// carried by the event and read with the sales organization's code.

// salesOrg writes an active sales organization of company 2000.
func (e env) salesOrg(t *testing.T, code string) uuid.UUID {
	t.Helper()
	id := uuid.Must(uuid.NewV7())
	pgtest.Exec(t, `INSERT INTO tenancy.org_unit (tenant_id, id, legal_entity_id, kind, code, name, status, created_by, updated_by)
		VALUES ($1, $2, $3, 'sales_org', $4, $4, 'active', $5, $5)`, e.ten.ID, id, e.de, code, e.ten.Human.ID)
	return id
}

// legalAddress gives the partner a legal address in the country naming
// the region.
func (e env) legalAddress(t *testing.T, partner uuid.UUID, country, region string) {
	t.Helper()
	pgtest.Exec(t, `INSERT INTO partner.address (tenant_id, id, partner_id, purpose, line1, city, region, country_code, valid_from, created_by)
		VALUES ($1, $2, $3, 'legal', 'Hauptstrasse 1', 'Munich', $4, $5, '2020-01-01', $6)`, e.ten.ID, uuid.Must(uuid.NewV7()), partner, region, country,
		e.ten.Human.ID)
}

// material writes a material of the number in the group.
func (e env) material(t *testing.T, number, group string) {
	t.Helper()
	pgtest.Exec(t, `INSERT INTO materials.material (tenant_id, id, number, legal_entity_id, description, base_uom_code, material_type, material_group,
		status, created_by, updated_by) VALUES ($1, $2, $3, $4, $3, 'EA', 'trading_good', $5, 'active', $6, $6)`,
		e.ten.ID, uuid.Must(uuid.NewV7()), number, e.de, group, e.ten.Human.ID)
}

// furtherOf is each line's further characteristics as "region
// sales_organization_code product_group" ("-" for a missing one, "none"
// for no segment), joined by " | ".
func furtherOf(tb testing.TB, rep map[string]any) string {
	tb.Helper()
	var out string
	for i, l := range apitest.List(tb, rep, "lines") {
		if i > 0 {
			out += " | "
		}
		s, ok := l.(map[string]any)["profitability_segment"].(map[string]any)
		if !ok {
			out += "none"
			continue
		}
		part := func(k string) string {
			if v, ok := s[k].(string); ok {
				return v
			}
			return "-"
		}
		out += part("region") + " " + part("sales_organization_code") + " " + part("product_group")
	}
	return out
}

func TestProfitabilityCharacteristicsDerived(t *testing.T) {
	e := segmented(t)
	ar, revenue, bank := e.account(t, "2000", "120000"), e.account(t, "2000", "400000"), e.account(t, "2000", "100000")
	northwind := e.newCustomer(t, "C-1001", true)
	e.legalAddress(t, northwind, "DE", " by ")
	person := e.newCustomer(t, "C-1002", true)
	pgtest.Exec(t, `UPDATE partner.business_partner SET kind = 'person', version = version + 1 WHERE id = $1`, person)
	e.material(t, "M-100", "BRACKETS")
	org := e.salesOrg(t, "S100")
	post := func(t *testing.T, customer uuid.UUID) map[string]any {
		t.Helper()
		je, _ := e.Must(201, "POST", "/v1/journal-entries", segmentEntry(e.de, segmentLine{account: ar, amount: "100.00", partner: customer.String()},
			segmentLine{account: revenue, amount: "-60.00", segment: `{"item_key": "M-100"}`}, segmentLine{account: revenue, amount: "-40.00"}), "")
		return je
	}
	t.Run("the customer's region, the company's sales organization, the item key's material group", func(t *testing.T) {
		if got, want := furtherOf(t, post(t, northwind)), "none | DE-BY S100 BRACKETS | DE-BY S100 -"; got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	})
	t.Run("a person gives no region", func(t *testing.T) {
		if got, want := furtherOf(t, post(t, person)), "none | - S100 BRACKETS | - S100 -"; got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	})
	t.Run("an address region that is no code gives the country alone", func(t *testing.T) {
		bavaria := e.newCustomer(t, "C-1003", true)
		e.legalAddress(t, bavaria, "DE", "Bavaria")
		if got, want := furtherOf(t, post(t, bavaria)), "none | DE S100 BRACKETS | DE S100 -"; got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	})
	t.Run("an address in another country gives the partner's country alone", func(t *testing.T) {
		abroad := e.newCustomer(t, "C-1004", true)
		e.legalAddress(t, abroad, "FR", "75")
		if got, want := furtherOf(t, post(t, abroad)), "none | DE S100 BRACKETS | DE S100 -"; got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	})
	t.Run("the event carries them, the sales organization by id", func(t *testing.T) {
		je := post(t, northwind)
		var got string
		for _, ev := range events(t, e.ten, "journal_entry_posted") {
			if ev["journal_entry_id"] == je["id"] {
				s := ev["lines"].([]any)[1].(map[string]any)["profitability_segment"].(map[string]any)
				got = fmt.Sprintf("%v %v %v %v", s["region"], s["item_key"], s["product_group"], s["sales_organization_id"])
			}
		}
		if want := "DE-BY M-100 BRACKETS " + org.String(); got != want {
			t.Errorf("got %s, want %s", got, want)
		}
	})
	t.Run("a company of two active sales organizations gives none", func(t *testing.T) {
		e.salesOrg(t, "S200")
		if got, want := furtherOf(t, post(t, northwind)), "none | DE-BY - BRACKETS | DE-BY - -"; got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	})
	t.Run("a line entering its own keeps them", func(t *testing.T) {
		je, _ := e.Must(201, "POST", "/v1/journal-entries", segmentEntry(e.de,
			segmentLine{account: revenue, amount: "-1.00", segment: fmt.Sprintf(`{"item_key": "M-100", "region": "CA-QC", "sales_organization_id": %q, "product_group": "SPECIAL"}`, org)},
			segmentLine{account: bank, amount: "1.00"}), "")
		if got, want := furtherOf(t, je), "CA-QC S100 SPECIAL | none"; got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	})
	t.Run("a line entering a sales organization alone carries a segment", func(t *testing.T) {
		je, _ := e.Must(201, "POST", "/v1/journal-entries", segmentEntry(e.de,
			segmentLine{account: revenue, amount: "-1.00", segment: fmt.Sprintf(`{"sales_organization_id": %q}`, org)}, segmentLine{account: bank, amount: "1.00"}), "")
		if got, want := furtherOf(t, je), "- S100 - | none"; got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	})
}

func TestProfitabilityCharacteristicsEntered(t *testing.T) {
	e := segmented(t)
	revenue, bank := e.account(t, "2000", "400000"), e.account(t, "2000", "100000")
	blocked := e.salesOrg(t, "S900")
	pgtest.Exec(t, `UPDATE tenancy.org_unit SET status = 'blocked', version = version + 1 WHERE id = $1`, blocked)
	other := uuid.Must(uuid.NewV7())
	pgtest.Exec(t, `INSERT INTO tenancy.org_unit (tenant_id, id, legal_entity_id, kind, code, name, status, created_by, updated_by)
		VALUES ($1, $2, $3, 'sales_org', 'S100', 'US sales', 'active', $4, $4)`, e.ten.ID, other, e.us, e.ten.Human.ID)
	h := endpoints()
	for name, c := range map[string]struct {
		segment gen.ProfitabilitySegmentInput
		field   string
	}{
		"a region of no form":                     {gen.ProfitabilitySegmentInput{Region: gen.NewOptString("Bavaria")}, "region"},
		"a region of no country":                  {gen.ProfitabilitySegmentInput{Region: gen.NewOptString("ZZ-1")}, "region"},
		"a product group of no form":              {gen.ProfitabilitySegmentInput{ProductGroup: gen.NewOptString("brackets")}, "product_group"},
		"a blocked sales organization":            {gen.ProfitabilitySegmentInput{SalesOrganizationID: gen.NewOptUUID(blocked)}, "sales_organization_id"},
		"another company's sales organization":    {gen.ProfitabilitySegmentInput{SalesOrganizationID: gen.NewOptUUID(other)}, "sales_organization_id"},
		"a sales organization that is none":       {gen.ProfitabilitySegmentInput{SalesOrganizationID: gen.NewOptUUID(uuid.Must(uuid.NewV7()))}, "sales_organization_id"},
		"a plant named as the sales organization": {gen.ProfitabilitySegmentInput{SalesOrganizationID: gen.NewOptUUID(e.plant(t))}, "sales_organization_id"},
	} {
		t.Run(name, func(t *testing.T) {
			err := apitest.InRequest(t, e.ten, e.ten.Human, func(ctx context.Context) error {
				_, err := h.PostJournalEntry(ctx, segmentBody(e.de, revenue, bank, c.segment), gen.PostJournalEntryParams{})
				return err
			})
			if got, want := refusal(err), "ledger.profitability_segment_invalid lines[0].profitability_segment."+c.field; got != want {
				t.Errorf("got %s, want %s", got, want)
			}
		})
	}
}

// refusal is a problem's code and its field errors' fields, or the error
// that is no problem.
func refusal(err error) string {
	var p *problem.Problem
	if !errors.As(err, &p) {
		return fmt.Sprint(err)
	}
	out := p.Code
	for _, f := range p.Errors {
		out += " " + f.Field
	}
	return out
}

// plant writes an active plant of company 2000.
func (e env) plant(t *testing.T) uuid.UUID {
	t.Helper()
	id := uuid.Must(uuid.NewV7())
	pgtest.Exec(t, `INSERT INTO tenancy.org_unit (tenant_id, id, legal_entity_id, kind, code, name, status, created_by, updated_by)
		VALUES ($1, $2, $3, 'plant', 'P100', 'Plant', 'active', $4, $4)`, e.ten.ID, id, e.de, e.ten.Human.ID)
	return id
}

// segmentBody is an entry of company 2000 whose revenue line enters the
// segment, balanced on the bank.
func segmentBody(le uuid.UUID, revenue, bank string, segment gen.ProfitabilitySegmentInput) *gen.JournalEntryCreate {
	return &gen.JournalEntryCreate{LegalEntityID: le, DocumentDate: date("2026-03-15"), PostingDate: date("2026-03-15"), Currency: "EUR",
		Lines: []gen.JournalLineInput{{AccountID: uuid.MustParse(revenue), Amount: gen.Money{Amount: "-1.00", Currency: "EUR"},
			ProfitabilitySegment: gen.NewOptProfitabilitySegmentInput(segment)}, {AccountID: uuid.MustParse(bank), Amount: gen.Money{Amount: "1.00", Currency: "EUR"}}}}
}

// TestProfitabilityCharacteristicsNeedTheirPorts: a posting deriving a
// segment without the ports fails rather than leaving the further
// characteristics out, as does naming an entered sales organization.
func TestProfitabilityCharacteristicsNeedTheirPorts(t *testing.T) {
	e := segmented(t)
	revenue, bank := e.account(t, "2000", "400000"), e.account(t, "2000", "100000")
	h := endpoints()
	h.Organizations, h.MaterialGroups = nil, nil
	for name, segment := range map[string]gen.ProfitabilitySegmentInput{
		"derived": {ItemKey: gen.NewOptString("M-100")},
		"entered": {SalesOrganizationID: gen.NewOptUUID(uuid.Must(uuid.NewV7()))},
	} {
		t.Run(name, func(t *testing.T) {
			err := apitest.InRequest(t, e.ten, e.ten.Human, func(ctx context.Context) error {
				_, err := h.PostJournalEntry(ctx, segmentBody(e.de, revenue, bank, segment), gen.PostJournalEntryParams{})
				return err
			})
			if err == nil || !errors.Is(err, ledger.ErrNoSources) {
				t.Errorf("got %v, want %v", err, ledger.ErrNoSources)
			}
		})
	}
}

// TestProfitabilityCharacteristicsDatabaseFailures: every statement of a
// posting entering a sales organization, and of the read naming it,
// failing in turn fails the call; the read without the ports fails too.
func TestProfitabilityCharacteristicsDatabaseFailures(t *testing.T) {
	e := segmented(t)
	revenue, bank := e.account(t, "2000", "400000"), e.account(t, "2000", "100000")
	org := e.salesOrg(t, "S100")
	je, _ := e.Must(201, "POST", "/v1/journal-entries", segmentEntry(e.de,
		segmentLine{account: revenue, amount: "-1.00", segment: fmt.Sprintf(`{"sales_organization_id": %q, "region": "CA-QC"}`, org)}, segmentLine{account: bank, amount: "1.00"}), "")
	jid := uuid.MustParse(je["id"].(string))
	h := endpoints()
	segment := gen.ProfitabilitySegmentInput{SalesOrganizationID: gen.NewOptUUID(org), Region: gen.NewOptString("CA-QC")}
	for name, call := range map[string]func(ctx context.Context) error{
		"post": func(ctx context.Context) error {
			_, err := h.PostJournalEntry(ctx, segmentBody(e.de, revenue, bank, segment), gen.PostJournalEntryParams{})
			return err
		},
		"get": func(ctx context.Context) error {
			_, err := h.GetJournalEntry(ctx, gen.GetJournalEntryParams{ID: jid})
			return err
		},
	} {
		t.Run(name, func(t *testing.T) { apitest.EveryFailure(t, e.ten, e.ten.Human, name, call) })
	}
	t.Run("the read without the ports", func(t *testing.T) {
		bare := endpoints()
		bare.Organizations = nil
		err := apitest.InRequest(t, e.ten, e.ten.Human, func(ctx context.Context) error {
			_, err := bare.GetJournalEntry(ctx, gen.GetJournalEntryParams{ID: jid})
			return err
		})
		if !errors.Is(err, ledger.ErrNoSources) {
			t.Errorf("got %v, want %v", err, ledger.ErrNoSources)
		}
	})
}
