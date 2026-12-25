package sales

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/partner"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// A customer's partner functions in a company (V230, ADR-0067 As built
// V230; SAP's partner functions WE, RE and RG of the sales area data,
// from memory): the customers its goods are shipped to, the one its
// invoices are addressed to and the one that pays them. Its sales data
// there holds them; a function it does not name is the customer itself.
const (
	FunctionShipTo = "ship_to"
	FunctionBillTo = "bill_to"
	FunctionPayer  = "payer"
)

// functionRank orders a sales data's functions as they are shown: its
// ship-to parties, then its bill-to party, then its payer.
var functionRank = map[string]int{FunctionShipTo: 0, FunctionBillTo: 1, FunctionPayer: 2}

// PartnerFunction is a party that plays a function for a customer in a
// company. PartnerNumber is the party's number when it was named.
type PartnerFunction struct {
	Function      string
	PartnerID     uuid.UUID
	PartnerNumber string
	Default       bool
}

// partnerFunctions checks a set of partner functions for a customer in
// the company and completes it: the set's shape (functionShape), each
// party (functionParty), its number, and the default of a function with
// one party. It returns the set in the order it is shown.
func (e *Endpoints) partnerFunctions(ctx context.Context, le tenancy.Entity, in []PartnerFunction) ([]PartnerFunction, error) {
	if err := functionShape(in); err != nil {
		return nil, err
	}
	out := make([]PartnerFunction, len(in))
	count := map[string]int{}
	for i, f := range in {
		c, err := e.functionParty(ctx, le, fmt.Sprintf("partner_functions[%d].partner_id", i), f.Function+" party", f)
		if err != nil {
			return nil, err
		}
		f.PartnerNumber = c.Number
		out[i] = f
		count[f.Function]++
	}
	for i := range out {
		out[i].Default = out[i].Default || count[out[i].Function] == 1
	}
	sortFunctions(out)
	return out, nil
}

// functionShape refuses a set of partner functions that no customer can
// have (422 request.validation_failed naming the entry, its code the
// reason): a function not known (unsupported), a party named twice for a
// function (duplicate), a second bill-to party or payer (one_at_most), a
// second default (second_default), and several ship-to parties with no
// default (default_required, naming partner_functions).
func functionShape(in []PartnerFunction) error {
	seen := map[PartnerFunction]bool{}
	parties, defaults := map[string]int{}, map[string]int{}
	for i, f := range in {
		field := fmt.Sprintf("partner_functions[%d]", i)
		if _, ok := functionRank[f.Function]; !ok {
			return invalidFunction(field+".function", "unsupported", "ship_to, bill_to or payer")
		}
		key := PartnerFunction{Function: f.Function, PartnerID: f.PartnerID}
		if seen[key] {
			return invalidFunction(field, "duplicate", "the party is named for "+f.Function+" already")
		}
		seen[key] = true
		parties[f.Function]++
		if f.Function != FunctionShipTo && parties[f.Function] > 1 {
			return invalidFunction(field, "one_at_most", "a customer has one "+f.Function+" party at most")
		}
		if f.Default {
			defaults[f.Function]++
		}
		if defaults[f.Function] > 1 {
			return invalidFunction(field, "second_default", "a second default "+f.Function+" party")
		}
	}
	if parties[FunctionShipTo] > 1 && defaults[FunctionShipTo] == 0 {
		return invalidFunction("partner_functions", "default_required", "one of the ship-to parties is the default")
	}
	return nil
}

// invalidFunction is a refused set, the field error's code saying why
// (04 §4.6), so that a client can tell the reasons apart.
func invalidFunction(field, code, message string) error {
	return problem.Unprocessable("request.validation_failed", "The partner functions are not valid: "+message+".",
		problem.FieldError{Field: field, Code: code, Message: message})
}

// functionParty reads a party of a partner function in the company:
// an unknown one is 422 request.reference_not_found and one that cannot
// play the function 422 sales.customer_not_usable, naming its field. A
// party is an active customer; a payer, whose open items the invoices
// become, is also set up in the company and not blocked for posting
// there (partner.Customer.Usable), while goods are shipped and invoices
// addressed to a customer the company does not post to. what names the
// party in the refusal, its number following ("ship_to party", "default
// ship_to party").
func (e *Endpoints) functionParty(ctx context.Context, le tenancy.Entity, field, what string, f PartnerFunction) (partner.Customer, error) {
	c, ok, err := e.CustomerData.Customer(ctx, f.PartnerID, le.ID)
	if err != nil {
		return partner.Customer{}, fmt.Errorf("sales: %s party %s: %w", f.Function, f.PartnerID, err)
	}
	if !ok {
		return partner.Customer{}, problem.ReferenceNotFound(field, "business partner", "no business partner with this id")
	}
	why := c.Usable()
	if f.Function != FunctionPayer && c.Status == partner.Active && c.IsCustomer {
		why = "" // the company data is the payer's alone
	}
	if why != "" {
		return partner.Customer{}, problem.Invalid("sales.customer_not_usable", field, "The "+what+" "+c.Number+" cannot be named: "+why+".")
	}
	return c, nil
}

// sortFunctions puts a set in the order it is shown and compared: by
// function, the default first, then by number, which names one party of
// a function (functionShape).
func sortFunctions(fs []PartnerFunction) {
	slices.SortFunc(fs, func(a, b PartnerFunction) int {
		if d := functionRank[a.Function] - functionRank[b.Function]; d != 0 {
			return d
		}
		if a.Default != b.Default {
			if a.Default {
				return -1
			}
			return 1
		}
		return strings.Compare(a.PartnerNumber, b.PartnerNumber)
	})
}

// sameFunctions reports whether two sets, each in the order sortFunctions
// gives, name the same parties for the same functions and defaults.
func sameFunctions(a, b []PartnerFunction) bool {
	return slices.EqualFunc(a, b, func(x, y PartnerFunction) bool {
		return x.Function == y.Function && x.PartnerID == y.PartnerID && x.Default == y.Default
	})
}

// readFunctions reads the current partner functions of sales data, keyed
// by the sales data's id, each set in the order sortFunctions gives.
func readFunctions(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) (map[uuid.UUID][]PartnerFunction, error) {
	rows, _ := tx.Query(ctx, `SELECT sales_data_id, function, partner_id, partner_number, is_default FROM sales.customer_partner_function
		WHERE sales_data_id = ANY($1) AND until_version IS NULL`, ids)
	out := map[uuid.UUID][]PartnerFunction{}
	var id uuid.UUID
	var f PartnerFunction
	if _, err := pgx.ForEachRow(rows, []any{&id, &f.Function, &f.PartnerID, &f.PartnerNumber, &f.Default}, func() error {
		out[id] = append(out[id], f)
		return nil
	}); err != nil {
		return nil, fmt.Errorf("sales: partner functions of %d customer sales data: %w", len(ids), err)
	}
	for _, fs := range out {
		sortFunctions(fs)
	}
	return out, nil
}

// withFunctions is the sales data with its current partner functions.
func withFunctions(ctx context.Context, tx pgx.Tx, d SalesData) (SalesData, error) {
	fs, err := readFunctions(ctx, tx, []uuid.UUID{d.ID})
	d.Functions = fs[d.ID]
	return d, err
}

// writeFunctions replaces the sales data's partner functions as a whole
// at its version: the current rows are ended at it and the set inserted
// from it, so no row is deleted and each version's set can be read back.
func writeFunctions(ctx context.Context, tx pgx.Tx, p reqctx.Principal, salesData uuid.UUID, version int32, fs []PartnerFunction) error {
	if _, err := tx.Exec(ctx, `UPDATE sales.customer_partner_function SET until_version = $2 WHERE sales_data_id = $1 AND until_version IS NULL`,
		salesData, version); err != nil {
		return fmt.Errorf("sales: end the partner functions of customer sales data %s: %w", salesData, err)
	}
	for _, f := range fs {
		if _, err := tx.Exec(ctx, `INSERT INTO sales.customer_partner_function (tenant_id, id, sales_data_id, function, partner_id, partner_number,
				is_default, from_version, created_by) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
			p.TenantID, uuid.Must(uuid.NewV7()), salesData, f.Function, f.PartnerID, f.PartnerNumber, f.Default, version, p.ID); err != nil {
			return fmt.Errorf("sales: %s party %s of customer sales data %s: %w", f.Function, f.PartnerNumber, salesData, err)
		}
	}
	return nil
}

// functionsPayload is a set as the audit record and the event carry it:
// the parties by id and number, never by name (product owner,
// 2026-11-05).
func functionsPayload(fs []PartnerFunction) []map[string]any {
	out := make([]map[string]any, len(fs))
	for i, f := range fs {
		out[i] = map[string]any{"function": f.Function, "partner_id": f.PartnerID, "partner_number": f.PartnerNumber, "default": f.Default}
	}
	return out
}
