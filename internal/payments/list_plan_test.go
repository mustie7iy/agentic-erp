package payments_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// statement inserts an imported statement of house bank MAIN closing on
// 1 March 2026, as an import would leave it, and returns its id.
func (e env) statement(t *testing.T) uuid.UUID {
	t.Helper()
	id := uuid.Must(uuid.NewV7())
	pgtest.Exec(t, `INSERT INTO payments.bank_statement (tenant_id, id, house_bank_id, legal_entity_id, format, file_sha256, file_position, file_ref,
		statement_key, statement_ref, sequence, account, currency, opening_balance, opening_date, closing_balance, closing_date, line_count, status,
		created_by, updated_by)
		VALUES ($1, $2::uuid, $3, $4, 'mt940', sha256($2::text::bytea), 1, 'statements/' || $2::text, 'S0', 'S0', '00000/001', 'DE89370400440532013000', 'EUR',
		0, '2026-03-01', 0, '2026-03-01', 0, 'imported', $5, $5)`, e.Tenant.ID, id, e.bank, e.DE, e.Tenant.Human.ID)
	return id
}

// TestListReadsOnlyItsPageInASharedTable: a page of a house bank's
// statements, and of a company's without the bank, reads the statements on
// it in a table another tenant's 49,000 statements share with the bank's
// 1,000, one a day, where the planner multiplies the tenant's and the
// bank's or the company's frequencies as if they were independent and
// estimates the statements at about 20, below a page (ADR-0045 As built,
// keyset). Both directions walk the page index: bank_statement_by_date
// for the bank, bank_statement_page_company (000675) for the company,
// without which the company's page read and sorted its 1,000 statements.
func TestListReadsOnlyItsPageInASharedTable(t *testing.T) {
	e, o := setup(t), setup(t)
	table := pgx.Identifier{"payments", "bank_statement"}
	seed := map[string]string{"statement_key": `'SEED' || g`, "file_position": `1 + g`, "opening_date": `r.opening_date - g`,
		"closing_date": `r.closing_date - g`}
	pgtest.CopyRows(t, table, o.statement(t), 48999, seed)
	pgtest.CopyRows(t, table, e.statement(t), 999, seed)
	h := endpoints(nil)
	const size = 50
	for _, c := range []struct {
		bank  bool
		order string
	}{{true, "closing_date"}, {true, "closing_date desc"}, {false, "closing_date"}, {false, "closing_date desc"}} {
		t.Run(c.order+map[bool]string{true: " of the bank", false: " of the company"}[c.bank], func(t *testing.T) {
			if err := apitest.InRequest(t, e.Tenant, e.Tenant.Human, func(ctx context.Context) error {
				tx, _ := reqctx.TxFrom(ctx) // InRequest always puts its transaction in the context
				return pgtest.ReadsAPage(t, ctx, tx, "payments", `bank\_statement`, size, func() (int, error) {
					params := gen.ListBankStatementsParams{LegalEntityID: gen.NewOptUUID(e.DE), PageSize: gen.NewOptInt32(size),
						OrderBy: gen.NewOptString(c.order)}
					if c.bank {
						params = gen.ListBankStatementsParams{HouseBankID: gen.NewOptUUID(e.bank), PageSize: gen.NewOptInt32(size),
							OrderBy: gen.NewOptString(c.order)}
					}
					res, err := h.ListBankStatements(ctx, params)
					if err != nil {
						return 0, err
					}
					return len(res.(*gen.BankStatementPage).Items), nil
				})
			}); err != nil {
				t.Fatalf("list: %v", err)
			}
		})
	}
}
