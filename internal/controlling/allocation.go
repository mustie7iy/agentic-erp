package controlling

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"math/big"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/apitypes"
	"github.com/mustie7iy/agentic-erp/internal/platform/audit"
	"github.com/mustie7iy/agentic-erp/internal/platform/authz"
	"github.com/mustie7iy/agentic-erp/internal/platform/currency"
	"github.com/mustie7iy/agentic-erp/internal/platform/errs"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/platform/outbox"
	"github.com/mustie7iy/agentic-erp/internal/platform/pagination"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// Allocation cycles (ADR-0064 §5, T60f, T60g): a cycle of a company has
// one sender cost center and receiver cost centers with fixed shares
// adding up to the whole. Its kind says how a run charges the receivers
// (allocationrun.go): a distribution moves the sender's primary costs to
// them on their original accounts; an assessment charges them in one
// amount on the cycle's assessment account, a secondary cost element
// (ADR-0064 §4), and leaves the sender's primary costs where they are.

// The kinds of a cycle.
const (
	CycleDistribution = "distribution"
	CycleAssessment   = "assessment"
)

// The share bases of a cycle (ADR-0064 As built T60j, T60k, T60s): what
// its receivers' shares are.
const (
	SharesFixedPercentages = "fixed_percentages"
	SharesKeyFigure        = "statistical_key_figure"
	SharesFixedAmounts     = "fixed_amounts"
	SharesActualValues     = "actual_values"
)

// knownBasis reports whether a share basis is one of a cycle's.
func knownBasis(basis string) bool {
	return basis == SharesFixedPercentages || basis == SharesKeyFigure || basis == SharesFixedAmounts || basis == SharesActualValues
}

// maxBasisAccounts is how many accounts a cycle by actual values names at
// most (allocation_cycle_basis_accounts).
const maxBasisAccounts = 20

// wholeBP is the whole in basis points: the receivers' shares add up to it.
const wholeBP = 10000

// cycleReceiver is a receiver of a cycle with its share in basis points,
// zero on a cycle whose shares are not fixed percentages, and its amount
// in minor units of the company's currency, zero on a cycle whose shares
// are not fixed amounts; Code is named by the ledger's port when the
// cycle is shown.
type cycleReceiver struct {
	CostCenterID uuid.UUID
	Code         string
	ShareBP      int32
	Amount       money.Minor
}

// basisAccount is an account a cycle by actual values names (T60s), with
// its number and whether it is a revenue element, named by the ledger's
// port when the cycle is read.
type basisAccount struct {
	ID      uuid.UUID
	Number  string
	Revenue bool
}

// cycle is an allocation cycle with its receivers in their order.
// SenderCode and AssessmentNumber are named by the ledger's port when the
// cycle is shown; an assessment cycle alone has an assessment account, a
// cycle whose shares come from a key figure alone its key figure, and a
// cycle by actual values alone its basis accounts.
type cycle struct {
	ID, LegalEntityID uuid.UUID
	Code, Name, Kind  string
	SenderID          uuid.UUID
	SenderCode        string
	AssessmentID      *uuid.UUID
	AssessmentNumber  string
	ShareBasis        string
	KeyFigureID       *uuid.UUID
	KeyFigureCode     string
	BasisAccounts     []basisAccount
	Receivers         []cycleReceiver
	// MoreSenders are the first segment's senders after SenderID, Segments
	// the segments after the first (T60t, allocationsegment.go).
	MoreSenders []cycleSender
	Segments    []segment
	// Currency and Exp are the company's, which a cycle by fixed amounts
	// shows its receivers' amounts in.
	Currency  string
	Exp       int
	Version   int32
	CreatedAt time.Time
	CreatedBy uuid.UUID
	UpdatedAt time.Time
	UpdatedBy uuid.UUID
}

// cycleColumns are a cycle's columns, its key figure's code beside them.
const cycleColumns = `c.id, c.legal_entity_id, c.code, c.name, c.kind, c.sender_cost_center_id, c.assessment_account_id, c.share_basis,
	c.statistical_key_figure_id, coalesce((SELECT k.code FROM controlling.statistical_key_figure k WHERE k.tenant_id = c.tenant_id
		AND k.id = c.statistical_key_figure_id), ''), c.basis_account_ids, c.version, c.created_at, c.created_by, c.updated_at, c.updated_by`

func scanCycle(r pgx.Row) (cycle, error) {
	var c cycle
	var accounts []uuid.UUID
	err := r.Scan(&c.ID, &c.LegalEntityID, &c.Code, &c.Name, &c.Kind, &c.SenderID, &c.AssessmentID, &c.ShareBasis, &c.KeyFigureID, &c.KeyFigureCode,
		&accounts, &c.Version, &c.CreatedAt, &c.CreatedBy, &c.UpdatedAt, &c.UpdatedBy)
	for _, id := range accounts {
		c.BasisAccounts = append(c.BasisAccounts, basisAccount{ID: id})
	}
	return c, errs.Wrapf(err, "controlling: scan allocation cycle")
}

// basisAccountIDs are the ids of a cycle's basis accounts, in its order;
// nil on a cycle that names none, as the column keeps it.
func basisAccountIDs(c cycle) []uuid.UUID {
	var ids []uuid.UUID
	for _, a := range c.BasisAccounts {
		ids = append(ids, a.ID)
	}
	return ids
}

// percent is a share in basis points as a percentage with two decimals.
func percent(bp int32) string { return fmt.Sprintf("%d.%02d", bp/100, bp%100) }

// basisPoints reads a percentage above 0 and at most 100 with up to two
// decimals as basis points, exactly.
func basisPoints(pct string) (int32, bool) {
	r, err := money.ParseDecimalRat(pct)
	if err != nil {
		return 0, false
	}
	r.Mul(r, big.NewRat(100, 1))
	if !r.IsInt() || r.Sign() <= 0 || r.Cmp(big.NewRat(wholeBP, 1)) > 0 {
		return 0, false
	}
	return int32(r.Num().Int64()), true
}

// withReceivers gives the cycles their senders, segments and receivers,
// in their order, and names every center, read from the ledger in one
// call.
func (e *Endpoints) withReceivers(ctx context.Context, tx pgx.Tx, cycles ...cycle) ([]cycle, error) {
	ids := make([]uuid.UUID, len(cycles))
	at := make(map[uuid.UUID]int, len(cycles))
	for i, c := range cycles {
		ids[i], at[c.ID] = c.ID, i
	}
	if err := withSegments(ctx, tx, ids, cycles, at); err != nil {
		return nil, err
	}
	rows, _ := tx.Query(ctx, `SELECT cycle_id, segment, cost_center_id, coalesce(share_bp, 0), coalesce(amount, 0) FROM controlling.allocation_receiver
		WHERE cycle_id = ANY($1) ORDER BY cycle_id, position`, ids)
	var id uuid.UUID
	var number int16
	var r cycleReceiver
	if _, err := pgx.ForEachRow(rows, []any{&id, &number, &r.CostCenterID, &r.ShareBP, &r.Amount}, func() error {
		addReceiver(&cycles[at[id]], number, r)
		return nil
	}); err != nil {
		return nil, fmt.Errorf("controlling: receivers of allocation cycles: %w", err)
	}
	var centers []uuid.UUID
	for _, c := range cycles {
		centers = append(centers, centersOf(c)...)
	}
	refs, err := e.Ledger.CostCenterRefs(ctx, centers)
	if err != nil {
		return nil, fmt.Errorf("controlling: cost centers of allocation cycles: %w", err)
	}
	for i := range cycles {
		nameCenters(&cycles[i], refs)
	}
	if err := e.withCurrencies(ctx, tx, cycles); err != nil {
		return nil, err
	}
	return cycles, e.withAccounts(ctx, cycles)
}

// withCurrencies gives the cycles with a segment by fixed amounts their companies'
// currencies, read once per company.
func (e *Endpoints) withCurrencies(ctx context.Context, tx pgx.Tx, cycles []cycle) error {
	var companies []uuid.UUID
	for _, c := range cycles {
		if usesBasis(c, SharesFixedAmounts) {
			companies = append(companies, c.LegalEntityID)
		}
	}
	units, err := e.units(ctx, tx, companies)
	if err != nil {
		return fmt.Errorf("controlling: currencies of allocation cycles: %w", err)
	}
	for i := range cycles {
		u := units[cycles[i].LegalEntityID]
		cycles[i].Currency, cycles[i].Exp = u.currency, u.exp
	}
	return nil
}

// withAccounts names the cycles' assessment accounts and basis accounts,
// read from the ledger once per company.
func (e *Endpoints) withAccounts(ctx context.Context, cycles []cycle) error {
	byCompany := map[uuid.UUID][]uuid.UUID{}
	var companies []uuid.UUID
	for _, c := range cycles {
		var ids []uuid.UUID
		for _, s := range segmentsOf(c) {
			ids = append(ids, basisAccountIDs(c.view(s, cycleSender{}))...)
		}
		if c.AssessmentID != nil {
			ids = append(ids, *c.AssessmentID)
		}
		if len(ids) == 0 {
			continue
		}
		if _, seen := byCompany[c.LegalEntityID]; !seen {
			companies = append(companies, c.LegalEntityID)
		}
		byCompany[c.LegalEntityID] = append(byCompany[c.LegalEntityID], ids...)
	}
	for _, le := range companies {
		accounts, err := e.Ledger.CostAccounts(ctx, le, byCompany[le])
		if err != nil {
			return fmt.Errorf("controlling: accounts of allocation cycles of %s: %w", le, err)
		}
		for i := range cycles {
			if cycles[i].LegalEntityID == le {
				nameAccounts(&cycles[i], accounts)
			}
		}
	}
	return nil
}

// nameAccounts names a cycle's assessment account and basis accounts, in
// every segment, read from the ledger.
func nameAccounts(c *cycle, accounts map[uuid.UUID]ledger.CostAccount) {
	if c.AssessmentID != nil {
		c.AssessmentNumber = accounts[*c.AssessmentID].Number
	}
	nameBasisAccounts(c.BasisAccounts, accounts)
	for k := range c.Segments {
		nameBasisAccounts(c.Segments[k].BasisAccounts, accounts)
	}
}

func nameBasisAccounts(basis []basisAccount, accounts map[uuid.UUID]ledger.CostAccount) {
	for j := range basis {
		a := accounts[basis[j].ID]
		basis[j].Number, basis[j].Revenue = a.Number, a.Revenue
	}
}

// cycleInCompany reads a cycle with its receivers and its company with
// the digits of the company's currency. A cycle that does not exist, or
// of a company the caller may not act in, is answered as missing (04
// §4.9). A run holds the cycle before it reads it for good (heldCycle).
func (e *Endpoints) cycleInCompany(ctx context.Context, tx pgx.Tx, id uuid.UUID) (cycle, tenancy.Entity, int, error) {
	c, err := scanCycle(tx.QueryRow(ctx, `SELECT `+cycleColumns+` FROM controlling.allocation_cycle c WHERE c.id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return cycle{}, tenancy.Entity{}, 0, problem.NotFoundOf("allocation cycle")
	}
	if err != nil {
		return cycle{}, tenancy.Entity{}, 0, fmt.Errorf("controlling: read allocation cycle %s: %w", id, err)
	}
	le, exp, ok, err := e.company(ctx, tx, c.LegalEntityID)
	if err != nil {
		return cycle{}, tenancy.Entity{}, 0, err
	}
	if !ok {
		return cycle{}, tenancy.Entity{}, 0, problem.NotFoundOf("allocation cycle")
	}
	cs, err := e.withReceivers(ctx, tx, c)
	if err != nil {
		return cycle{}, tenancy.Entity{}, 0, err
	}
	return cs[0], le, exp, nil
}

func cycleToAPI(c cycle) gen.AllocationCycle {
	out := gen.AllocationCycle{ID: c.ID, Version: c.Version, CreatedAt: c.CreatedAt, CreatedBy: c.CreatedBy, UpdatedAt: c.UpdatedAt,
		UpdatedBy: gen.NewOptUUID(c.UpdatedBy), LegalEntityID: c.LegalEntityID, Code: c.Code, Name: c.Name, Kind: c.Kind, SenderCostCenterID: c.SenderID,
		SenderCostCenterCode: c.SenderCode, ShareBasis: c.ShareBasis, Receivers: receiversToAPI(c.Receivers, c.Currency, c.Exp),
		BasisAccounts: basisAccountsToAPI(c.BasisAccounts), Senders: sendersToAPI(segmentsOf(c)[0].Senders), Segments: segmentsToAPI(c)}
	if c.AssessmentID != nil {
		out.AssessmentAccountID, out.AssessmentAccountNumber = gen.NewOptUUID(*c.AssessmentID), gen.NewOptString(c.AssessmentNumber)
	}
	if c.KeyFigureID != nil {
		out.StatisticalKeyFigureID, out.StatisticalKeyFigureCode = gen.NewOptUUID(*c.KeyFigureID), gen.NewOptString(c.KeyFigureCode)
	}
	return out
}

// receiversToAPI are a segment's receivers as the API shows them, each
// with its percentage or amount as the basis has it.
func receiversToAPI(receivers []cycleReceiver, currency string, exp int) []gen.AllocationReceiver {
	out := make([]gen.AllocationReceiver, len(receivers))
	for i, r := range receivers {
		out[i] = gen.AllocationReceiver{CostCenterID: r.CostCenterID, CostCenterCode: r.Code}
		if r.ShareBP != 0 {
			out[i].Percentage = gen.NewOptString(percent(r.ShareBP))
		}
		if r.Amount != 0 {
			out[i].Amount = gen.NewOptMoney(apitypes.Money(r.Amount, currency, exp))
		}
	}
	return out
}

// basisAccountsToAPI are a segment's basis accounts as the API shows them;
// none on another basis.
func basisAccountsToAPI(accounts []basisAccount) []gen.AllocationBasisAccount {
	var out []gen.AllocationBasisAccount
	for _, a := range accounts {
		out = append(out, gen.AllocationBasisAccount{AccountID: a.ID, AccountNumber: a.Number})
	}
	return out
}

// basisAccountsDetail are a cycle's basis accounts as its audit record and
// events carry them, in its order.
func basisAccountsDetail(c cycle) []map[string]any {
	out := make([]map[string]any, len(c.BasisAccounts))
	for i, a := range c.BasisAccounts {
		out[i] = map[string]any{"account_id": a.ID, "account_number": a.Number}
	}
	return out
}

// receiversDetail are a cycle's receivers as its audit record (event
// false) or its events carry them, in their order, each with its
// percentage when the shares are fixed percentages and its amount when
// they are fixed amounts.
func receiversDetail(c cycle, event bool) []map[string]any {
	out := make([]map[string]any, len(c.Receivers))
	for i, r := range c.Receivers {
		out[i] = map[string]any{"cost_center_id": r.CostCenterID, "cost_center_code": r.Code}
		switch {
		case r.ShareBP != 0:
			out[i]["percentage"] = percent(r.ShareBP)
		case r.Amount != 0 && event:
			out[i]["amount"] = money.EventAmount(r.Amount, c.Currency, c.Exp)
		case r.Amount != 0:
			out[i]["amount"], out[i]["currency"] = r.Amount.Plain(c.Exp), c.Currency
		}
	}
	return out
}

// recordCycle audits a cycle's change and publishes it as
// AllocationCycleChanged .v2, and as .v1 beside it for a cycle by fixed
// percentages, whose receivers have the percentages .v1 requires (ADR-0041;
// .v1 carries none of the fields T60j added). An assessment cycle's record
// and events name its assessment account, a cycle by key figure its key
// figure, a cycle by actual values its basis accounts (T60s), a cycle of
// several senders or segments its senders and segments (T60t), which .v1
// cannot carry: such a cycle is published as .v2 alone.
func recordCycle(ctx context.Context, c cycle, action, change string) error {
	detail := map[string]any{"legal_entity_id": c.LegalEntityID, "code": c.Code, "name": c.Name, "kind": c.Kind, "sender_cost_center_id": c.SenderID,
		"sender_cost_center_code": c.SenderCode, "receivers": receiversDetail(c, false)}
	v1 := map[string]any{"allocation_cycle_id": c.ID, "legal_entity_id": c.LegalEntityID, "code": c.Code, "name": c.Name, "kind": c.Kind,
		"sender_cost_center_id": c.SenderID, "sender_cost_center_code": c.SenderCode, "receivers": receiversDetail(c, true), "change": change}
	if c.AssessmentID != nil {
		for _, m := range []map[string]any{detail, v1} {
			m["assessment_account_id"], m["assessment_account_number"] = *c.AssessmentID, c.AssessmentNumber
		}
	}
	v2 := maps.Clone(v1)
	for i, m := range []map[string]any{detail, v2} {
		m["share_basis"] = c.ShareBasis
		if c.KeyFigureID != nil {
			m["statistical_key_figure_id"], m["statistical_key_figure_code"] = *c.KeyFigureID, c.KeyFigureCode
		}
		if c.BasisAccounts != nil {
			m["basis_accounts"] = basisAccountsDetail(c)
		}
		if c.multiple() {
			m["senders"], m["segments"] = sendersDetail(segmentsOf(c)[0].Senders), segmentsDetail(c, i == 1)
		}
	}
	event := func(version int, payload map[string]any) outbox.Event {
		return outbox.Event{Context: "controlling", Name: "allocation_cycle_changed", Version: version, AggregateType: "controlling.allocation_cycle",
			AggregateID: c.ID, Payload: payload}
	}
	events := []outbox.Event{event(2, v2)}
	if c.ShareBasis == SharesFixedPercentages && !c.multiple() {
		events = append([]outbox.Event{event(1, v1)}, events...)
	}
	return audit.Record(ctx, "controlling.allocation_cycle."+action, "controlling.allocation_cycle", c.ID, detail, events...)
}

// centerState is why a cost center cannot be a cycle's sender or
// receiver: unknown, not the company's, or not active; "" when it can.
func centerState(refs map[uuid.UUID]ledger.CostCenterRef, id, le uuid.UUID) string {
	ref, known := refs[id]
	switch {
	case !known:
		return "unknown"
	case ref.LegalEntityID != le:
		return "not_in_company"
	case !ref.Active:
		return "not_active"
	}
	return ""
}

// cycleCenters checks the centers a new cycle names, segment by segment
// (segmentCenters), read from the ledger in one call. It returns each
// segment's field errors and the centers' refs.
func (e *Endpoints) cycleCenters(ctx context.Context, le uuid.UUID, specs []segmentSpec) ([][]problem.FieldError, map[uuid.UUID]ledger.CostCenterRef, error) {
	var ids []uuid.UUID
	for _, s := range specs {
		ids = append(ids, s.senders...)
		for _, r := range s.receivers {
			ids = append(ids, r.CostCenterID)
		}
	}
	refs, err := e.Ledger.CostCenterRefs(ctx, ids)
	if err != nil {
		return nil, nil, fmt.Errorf("controlling: cost centers of a new allocation cycle: %w", err)
	}
	bad, sends := make([][]problem.FieldError, len(specs)), map[uuid.UUID]bool{}
	for i, s := range specs {
		bad[i] = segmentCenters(s, le, refs, sends)
	}
	return bad, refs, nil
}

// cycleShares reads the receivers' percentages as basis points: on fixed
// percentages each given, above 0 and at most 100 with up to two decimals,
// adding up to 100; on another basis none given, the shares zero. A basis
// that is none is cycleBasis's refusal alone.
func cycleShares(s segmentSpec) ([]int32, []problem.FieldError) {
	basis := s.basis
	shares := make([]int32, len(s.receivers))
	if !knownBasis(basis) {
		return shares, nil
	}
	var bad []problem.FieldError
	refuse := func(i int, code, message string) {
		bad = append(bad, problem.FieldError{Field: fmt.Sprintf("%sreceivers[%d].percentage", s.prefix, i), Code: code, Message: message})
	}
	var total int32
	for i, r := range s.receivers {
		pct, given := r.Percentage.Get()
		switch bp, ok := basisPoints(pct); {
		case basis != SharesFixedPercentages && given:
			refuse(i, "not_allowed", "no percentage: the shares come from the cycle's "+basis)
		case basis != SharesFixedPercentages:
		case !given:
			refuse(i, "required", "a percentage above 0 and at most 100 with up to two decimals")
		case !ok:
			refuse(i, "invalid", "a percentage above 0 and at most 100 with up to two decimals")
		default:
			shares[i] = bp
			total += bp
		}
	}
	if basis != SharesFixedPercentages {
		return shares, bad
	}
	if len(bad) == 0 && total != wholeBP {
		bad = append(bad, problem.FieldError{Field: s.prefix + "receivers", Code: "not_100", Message: "percentages adding up to 100"})
	}
	return shares, bad
}

// cycleKind checks a new cycle's kind and its assessment account: an
// assessment names an active secondary cost element set up in the
// company (ADR-0064 §4), a distribution names no account. It returns the
// field errors and the account's number.
func (e *Endpoints) cycleKind(ctx context.Context, le uuid.UUID, req *gen.AllocationCycleCreate) ([]problem.FieldError, string, error) {
	refuse := func(field, code, message string) ([]problem.FieldError, string, error) {
		return []problem.FieldError{{Field: field, Code: code, Message: message}}, "", nil
	}
	const field, want = "assessment_account_id", "an active account of the legal entity whose cost element is secondary"
	id, given := req.AssessmentAccountID.Get()
	switch {
	case req.Kind != CycleDistribution && req.Kind != CycleAssessment:
		return refuse("kind", "unsupported", CycleDistribution+" or "+CycleAssessment)
	case req.Kind == CycleDistribution && given:
		return refuse(field, "not_allowed", "no account: a distribution keeps the accounts the costs were posted on")
	case req.Kind == CycleDistribution:
		return nil, "", nil
	case !given:
		return refuse(field, "required", want)
	}
	accounts, err := e.Ledger.CostAccounts(ctx, le, []uuid.UUID{id})
	if err != nil {
		return nil, "", fmt.Errorf("controlling: assessment account %s of a new allocation cycle: %w", id, err)
	}
	switch a, known := accounts[id]; {
	case !known:
		return refuse(field, "unknown", want)
	case !a.Secondary:
		return refuse(field, "not_secondary", want)
	case !a.Active:
		return refuse(field, "not_active", want)
	default:
		return nil, a.Number, nil
	}
}

// cycleBasis checks a segment's share basis and its key figure: by key
// figure the segment names one of its company, on another basis none. It
// returns the field errors and the key figure's code.
func (e *Endpoints) cycleBasis(ctx context.Context, tx pgx.Tx, le uuid.UUID, kind string, s segmentSpec) ([]problem.FieldError, string, error) {
	refuse := func(field, code, message string) ([]problem.FieldError, string, error) {
		return []problem.FieldError{{Field: s.prefix + field, Code: code, Message: message}}, "", nil
	}
	const field, want = "statistical_key_figure_id", "a statistical key figure of the legal entity"
	id, given := s.keyFigure.Get()
	switch {
	case !knownBasis(s.basis):
		return refuse("share_basis", "unsupported", SharesFixedPercentages+", "+SharesKeyFigure+", "+SharesFixedAmounts+" or "+SharesActualValues)
	case s.basis == SharesFixedAmounts && kind == CycleDistribution:
		return refuse("share_basis", "not_allowed", "fixed amounts on an assessment alone: a distribution moves the costs posted, account by account")
	case s.basis != SharesKeyFigure && given:
		return refuse(field, "not_allowed", "no key figure: the shares are the receivers' own")
	case s.basis != SharesKeyFigure:
		return nil, "", nil
	case !given:
		return refuse(field, "required", want)
	}
	var code string
	err := tx.QueryRow(ctx, `SELECT code FROM controlling.statistical_key_figure WHERE id = $1 AND legal_entity_id = $2`, id, le).Scan(&code)
	if errors.Is(err, pgx.ErrNoRows) {
		return refuse(field, "unknown", want)
	}
	if err != nil {
		return nil, "", fmt.Errorf("controlling: statistical key figure %s of a new allocation cycle: %w", id, err)
	}
	return nil, code, nil
}

// cycleBasisAccounts checks a segment's basis accounts: by actual values
// up to 20 accounts of the company, each once, all primary cost accounts
// or all revenue accounts, since a cost is a debit and a revenue a credit
// and the two do not add up to one value; on another basis none. It
// returns the field errors and the accounts named.
func (e *Endpoints) cycleBasisAccounts(ctx context.Context, le uuid.UUID, s segmentSpec) ([]problem.FieldError, []basisAccount, error) {
	const want = "primary cost accounts or revenue accounts of the legal entity"
	field, basis := s.prefix+"basis_account_ids", s.basis
	refuse := func(field, code, message string) problem.FieldError {
		return problem.FieldError{Field: field, Code: code, Message: message}
	}
	ids := s.basisAccounts
	switch {
	case basis != SharesActualValues && ids != nil:
		return []problem.FieldError{refuse(field, "not_allowed", "no accounts: the shares are not actual values")}, nil, nil
	case basis != SharesActualValues:
		return nil, nil, nil
	case ids == nil:
		return []problem.FieldError{refuse(field, "required", fmt.Sprintf("1 to %d %s", maxBasisAccounts, want))}, nil, nil
	}
	accounts, err := e.Ledger.CostAccounts(ctx, le, ids)
	if err != nil {
		return nil, nil, fmt.Errorf("controlling: basis accounts of a new allocation cycle: %w", err)
	}
	var bad []problem.FieldError
	out, seen, kinds := make([]basisAccount, len(ids)), map[uuid.UUID]bool{}, map[bool]bool{}
	for i, id := range ids {
		a, known := accounts[id]
		switch at := fmt.Sprintf("%s[%d]", field, i); {
		case !known:
			bad = append(bad, refuse(at, "unknown", "an account of the legal entity"))
		case !a.PrimaryCost && !a.Revenue:
			bad = append(bad, refuse(at, "not_cost_or_revenue", "a primary cost account or a revenue account"))
		case seen[id]:
			bad = append(bad, refuse(at, "duplicate", "an account named once"))
		default:
			kinds[a.Revenue] = true
		}
		seen[id], out[i] = true, basisAccount{ID: id, Number: a.Number, Revenue: a.Revenue}
	}
	if len(kinds) > 1 {
		bad = append(bad, refuse(field, "mixed", want+": costs or revenue, not both"))
	}
	return bad, out, nil
}

// cycleAmounts reads the receivers' fixed amounts: by fixed amounts each
// given, in the company's currency and above zero, their total one an
// amount holds; on another basis none given, the amounts zero.
func cycleAmounts(s segmentSpec, currency string, exp int) ([]money.Minor, []problem.FieldError) {
	basis := s.basis
	amounts := make([]money.Minor, len(s.receivers))
	var bad []problem.FieldError
	refuse := func(field, code, message string) {
		bad = append(bad, problem.FieldError{Field: field, Code: code, Message: message})
	}
	for i, r := range s.receivers {
		field := fmt.Sprintf("%sreceivers[%d].amount", s.prefix, i)
		in, given := r.Amount.Get()
		switch {
		case basis != SharesFixedAmounts && given:
			refuse(field, "not_allowed", "no amount: the shares are not fixed amounts")
		case basis != SharesFixedAmounts:
		case !given:
			refuse(field, "required", "an amount above zero in the legal entity's local currency, "+currency)
		case in.Currency != currency:
			refuse(field+".currency", "invalid", "the legal entity's local currency, "+currency)
		default:
			amount, err := money.ParseAmount(in.Amount, exp)
			if err != nil || amount <= 0 {
				refuse(field+".amount", "invalid", fmt.Sprintf("an amount above zero with exactly %d decimals", exp))
			}
			amounts[i] = amount
		}
	}
	if _, err := money.Sum(amounts...); err != nil && len(bad) == 0 {
		refuse(s.prefix+"receivers", "too_large", "amounts whose total an amount holds")
	}
	return amounts, bad
}

// newCycle checks a create request and returns the cycle it describes,
// its centers and its assessment account named; every field that cannot
// stand is named (422), segment by segment in their order.
func (e *Endpoints) newCycle(ctx context.Context, tx pgx.Tx, le uuid.UUID, currency string, exp int, req *gen.AllocationCycleCreate) (cycle, error) {
	bad, number, err := e.cycleKind(ctx, le, req)
	if err != nil {
		return cycle{}, err
	}
	specs := specsOf(req)
	centersBad, refs, err := e.cycleCenters(ctx, le, specs)
	if err != nil {
		return cycle{}, err
	}
	segs := make([]segment, len(specs))
	for i, s := range specs {
		g, segBad, err := e.newSegment(ctx, tx, le, req.Kind, currency, exp, s, refs, centersBad[i])
		if err != nil {
			return cycle{}, err
		}
		g.Number = int16(i + 1)
		segs[i], bad = g, append(bad, segBad...)
	}
	if len(bad) > 0 {
		return cycle{}, problem.Unprocessable("controlling.allocation_cycle_invalid", "The allocation cycle cannot be defined as given.", bad...)
	}
	first := segs[0]
	return cycle{LegalEntityID: le, Code: req.Code, Name: req.Name, Kind: req.Kind, SenderID: req.SenderCostCenterID, SenderCode: first.Senders[0].Code,
		AssessmentID: apitypes.Ptr[uuid.UUID](req.AssessmentAccountID), AssessmentNumber: number, ShareBasis: first.ShareBasis, KeyFigureID: first.KeyFigureID,
		KeyFigureCode: first.KeyFigureCode, BasisAccounts: first.BasisAccounts, Receivers: first.Receivers, MoreSenders: first.Senders[1:],
		Segments: segs[1:], Currency: currency, Exp: exp}, nil
}

// CreateAllocationCycle implements POST /v1/allocation-cycles.
func (e *Endpoints) CreateAllocationCycle(ctx context.Context, req *gen.AllocationCycleCreate, _ gen.CreateAllocationCycleParams) (gen.CreateAllocationCycleRes, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	if err := problem.RequireText("name", req.Name); err != nil {
		return nil, err
	}
	access, err := authz.Companies(ctx)
	if err != nil {
		return nil, err
	}
	le, err := tenancy.Accessible(ctx, e.LegalEntities, access, req.LegalEntityID, "legal_entity_id")
	if err != nil {
		return nil, err
	}
	exp, err := currency.Exponent(ctx, tx, le.LocalCurrency, nil)
	if err != nil {
		return nil, fmt.Errorf("controlling: currency of a new allocation cycle: %w", err)
	}
	c, err := e.newCycle(ctx, tx, le.ID, le.LocalCurrency, exp, req)
	if err != nil {
		return nil, err
	}
	row, err := scanCycle(tx.QueryRow(ctx, `INSERT INTO controlling.allocation_cycle AS c (tenant_id, id, legal_entity_id, code, name, kind,
			sender_cost_center_id, assessment_account_id, share_basis, statistical_key_figure_id, basis_account_ids, created_by, updated_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $12) RETURNING `+cycleColumns, p.TenantID, uuid.Must(uuid.NewV7()), le.ID, c.Code, c.Name,
		c.Kind, c.SenderID, c.AssessmentID, c.ShareBasis, c.KeyFigureID, basisAccountIDs(c), p.ID))
	if err != nil {
		return nil, fmt.Errorf("controlling: insert allocation cycle %s of %s: %w", req.Code, le.ID, err)
	}
	c.ID, c.Version, c.CreatedAt, c.CreatedBy, c.UpdatedAt, c.UpdatedBy = row.ID, row.Version, row.CreatedAt, row.CreatedBy, row.UpdatedAt, row.UpdatedBy
	if err := insertSegments(ctx, tx, p.TenantID, c); err != nil {
		return nil, err
	}
	row = c
	if err := recordCycle(ctx, row, "create", "created"); err != nil {
		return nil, err
	}
	return &gen.AllocationCycleHeaders{ETag: gen.NewOptString(etag.Format(row.Version)), Location: gen.NewOptString("/v1/allocation-cycles/" + row.ID.String()),
		Response: cycleToAPI(row)}, nil
}

// GetAllocationCycle implements GET /v1/allocation-cycles/{id}.
func (e *Endpoints) GetAllocationCycle(ctx context.Context, params gen.GetAllocationCycleParams) (gen.GetAllocationCycleRes, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	c, _, _, err := e.cycleInCompany(ctx, tx, params.ID)
	if err != nil {
		return nil, err
	}
	return &gen.GetAllocationCycleOKHeaders{ETag: gen.NewOptString(etag.Format(c.Version)), Response: cycleToAPI(c)}, nil
}

var cycleSort = pagination.Sort{Default: "code", Fields: []pagination.Field{{Name: "code", Column: "c.code", Type: "text"}}}

// ListAllocationCycles implements GET /v1/allocation-cycles.
func (e *Endpoints) ListAllocationCycles(ctx context.Context, params gen.ListAllocationCyclesParams) (gen.ListAllocationCyclesRes, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	le, sender := apitypes.Ptr[uuid.UUID](params.LegalEntityID), apitypes.Ptr[uuid.UUID](params.SenderCostCenterID)
	scope := fmt.Sprintf("listAllocationCycles|%v|%s|%s|%v", le, params.Code.Value, params.Kind.Value, sender)
	ks, err := e.Pages.Keyset(cycleSort, scope, apitypes.Page(params.OrderBy, params.PageSize, params.PageToken))
	if err != nil {
		return nil, err
	}
	access, err := authz.Companies(ctx)
	if err != nil {
		return nil, err
	}
	q, args := ks.SQL(`SELECT `+cycleColumns+` FROM controlling.allocation_cycle c WHERE ($1 OR c.legal_entity_id = ANY($2))
		AND ($3::uuid IS NULL OR c.legal_entity_id = $3) AND ($4 = '' OR c.code = $4) AND ($5 = '' OR c.kind = $5)
		AND ($6::uuid IS NULL OR c.sender_cost_center_id = $6 OR EXISTS (SELECT FROM controlling.allocation_sender d
			WHERE d.tenant_id = c.tenant_id AND d.cycle_id = c.id AND d.cost_center_id = $6))`, []any{access.All, access.IDs, le, params.Code.Value, params.Kind.Value, sender})
	rows, _ := tx.Query(ctx, q, args...)
	cs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (cycle, error) { return scanCycle(r) })
	if err != nil {
		return nil, fmt.Errorf("controlling: list allocation cycles: %w", err)
	}
	if cs, err = e.withReceivers(ctx, tx, cs...); err != nil {
		return nil, err
	}
	items, next := apitypes.PageOf(ks, cs, func(c cycle) (string, uuid.UUID) { return c.Code, c.ID }, cycleToAPI)
	return &gen.AllocationCyclePage{Items: items, NextPageToken: next}, nil
}
