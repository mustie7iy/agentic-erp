package receivables

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/partner"
	"github.com/mustie7iy/agentic-erp/internal/platform/apitypes"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/platform/pagination"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// proposalReferences is what receipt proposals name by id: the
// companies, the customers, the journal entries by number and the
// statement lines behind the receipts.
type proposalReferences struct {
	companies  map[uuid.UUID]tenancy.Entity
	partners   map[uuid.UUID]partner.Named
	numbers    map[uuid.UUID]string
	statements map[uuid.UUID]StatementLine
}

// proposalReferences reads what the proposals name, once for all of them.
func (e *Endpoints) proposalReferences(ctx context.Context, rs []ReceiptProposal) (proposalReferences, error) {
	refs := proposalReferences{companies: map[uuid.UUID]tenancy.Entity{}}
	var customers, entries []uuid.UUID
	var receipts []ledger.ItemRef
	for _, r := range rs {
		customers, entries = append(customers, r.CustomerID), append(entries, r.ReceiptEntryID)
		receipts = append(receipts, ledger.ItemRef{FiscalYear: r.ReceiptYear, EntryID: r.ReceiptEntryID})
		for _, it := range r.Items {
			entries = append(entries, it.EntryID)
		}
		if _, ok := refs.companies[r.LegalEntityID]; ok {
			continue
		}
		le, _, err := e.LegalEntities.Entity(ctx, r.LegalEntityID) // a stored proposal's company exists
		if err != nil {
			return proposalReferences{}, fmt.Errorf("receivables: company of receipt proposal %s: %w", r.ID, err)
		}
		refs.companies[r.LegalEntityID] = le
	}
	var err error
	if refs.partners, err = e.Partners.Names(ctx, customers); err != nil {
		return proposalReferences{}, fmt.Errorf("receivables: customers of %d receipt proposals: %w", len(rs), err)
	}
	if refs.numbers, err = e.Entries.Numbers(ctx, entries); err != nil {
		return proposalReferences{}, fmt.Errorf("receivables: journal entries of %d receipt proposals: %w", len(rs), err)
	}
	if refs.statements, err = e.Statements.Lines(ctx, receipts); err != nil {
		return proposalReferences{}, fmt.Errorf("receivables: statement lines of %d receipt proposals: %w", len(rs), err)
	}
	return refs, nil
}

// proposalToAPI is a receipt proposal as the API gives it, with what it
// names by id.
func proposalToAPI(r ReceiptProposal, refs proposalReferences) gen.ReceiptProposal {
	le, customer := refs.companies[r.LegalEntityID], refs.partners[r.CustomerID]
	out := gen.ReceiptProposal{ID: r.ID, Version: r.Version, CreatedAt: r.CreatedAt, CreatedBy: r.CreatedBy, UpdatedAt: r.UpdatedAt,
		UpdatedBy: gen.NewOptUUID(r.UpdatedBy), Status: r.Status, LegalEntityID: r.LegalEntityID, CompanyCode: le.Code, CompanyName: le.Name,
		ReceiptJournalEntryID: r.ReceiptEntryID, ReceiptJournalEntryYear: int32(r.ReceiptYear), ReceiptJournalEntryNumber: refs.numbers[r.ReceiptEntryID],
		CustomerID: r.CustomerID, CustomerNumber: customer.Number, CustomerName: customer.Name, Amount: apitypes.Money(r.Amount, r.Currency, r.Exponent),
		Rule: r.Rule, Confidence: r.Confidence, Reason: r.Reason, IncomingPaymentID: apitypes.OptUUID(r.PaymentID),
		IncomingPaymentNumber: apitypes.OptString(r.PaymentNumber), DecisionReason: apitypes.OptString(r.DecisionReason),
		DecidedBy: apitypes.OptUUID(r.DecidedBy), Items: make([]gen.ReceiptProposalItem, len(r.Items))}
	if r.DecidedAt != nil {
		out.DecidedAt.SetTo(*r.DecidedAt)
	}
	if line, ok := refs.statements[r.ReceiptEntryID]; ok {
		out.BankStatementID.SetTo(line.StatementID)
		out.BankStatementRef.SetTo(line.StatementRef)
		out.BankStatementLineNo.SetTo(line.LineNo)
	}
	for i, it := range r.Items {
		out.Items[i] = gen.ReceiptProposalItem{FiscalYear: int32(it.FiscalYear), JournalEntryID: it.EntryID, JournalEntryNumber: refs.numbers[it.EntryID],
			LineNo: it.LineNo, Amount: apitypes.Money(it.Amount, r.Currency, r.Exponent)}
	}
	return out
}

// proposalAnswer is the proposal as the API answers it, with its entity
// tag.
func (e *Endpoints) proposalAnswer(ctx context.Context, r ReceiptProposal) (gen.ReceiptProposal, gen.OptString, error) {
	refs, err := e.proposalReferences(ctx, []ReceiptProposal{r})
	if err != nil {
		return gen.ReceiptProposal{}, gen.OptString{}, err
	}
	return proposalToAPI(r, refs), gen.NewOptString(etag.Format(r.Version)), nil
}

// ProposeReceiptApplications implements POST
// /v1/receipt-proposals.
func (e *Endpoints) ProposeReceiptApplications(ctx context.Context, req *gen.ReceiptProposalRunCreate,
	_ gen.ProposeReceiptApplicationsParams) (gen.ProposeReceiptApplicationsRes, error) {
	run, err := e.ProposeReceipts(ctx, req.LegalEntityID, apitypes.Ptr[uuid.UUID](req.ReceiptJournalEntryID))
	if err != nil {
		return nil, err
	}
	refs, err := e.proposalReferences(ctx, run.Proposals)
	if err != nil {
		return nil, err
	}
	out := gen.ReceiptProposalRun{Receipts: int32(run.Receipts), Superseded: int32(run.Superseded), //nolint:gosec // counts of rows read in one request
		Proposals: make([]gen.ReceiptProposal, len(run.Proposals))}
	for i, r := range run.Proposals {
		out.Proposals[i] = proposalToAPI(r, refs)
	}
	return &gen.ReceiptProposalRunHeaders{Response: out}, nil
}

// GetReceiptProposal implements GET /v1/receipt-proposals/{id}.
func (e *Endpoints) GetReceiptProposal(ctx context.Context, params gen.GetReceiptProposalParams) (gen.GetReceiptProposalRes, error) {
	r, err := GetProposal(ctx, params.ID)
	if err != nil {
		return nil, err
	}
	out, tag, err := e.proposalAnswer(ctx, r)
	if err != nil {
		return nil, err
	}
	return &gen.ReceiptProposalHeaders{ETag: tag, Response: out}, nil
}

// AcceptReceiptProposal implements POST
// /v1/receipt-proposals/{id}:acceptProposal.
func (e *Endpoints) AcceptReceiptProposal(ctx context.Context, req *gen.ReceiptProposalAccept,
	params gen.AcceptReceiptProposalParams) (gen.AcceptReceiptProposalRes, error) {
	r, err := e.AcceptProposal(ctx, params.ID, etag.IfMatch(params.IfMatch), apitypes.Ptr[time.Time](req.PostingDate))
	if err != nil {
		return nil, err
	}
	out, tag, err := e.proposalAnswer(ctx, r)
	if err != nil {
		return nil, err
	}
	return &gen.AcceptReceiptProposalOKHeaders{ETag: tag, Response: out}, nil
}

// RejectReceiptProposal implements POST
// /v1/receipt-proposals/{id}:rejectProposal.
func (e *Endpoints) RejectReceiptProposal(ctx context.Context, req *gen.ReasonInput,
	params gen.RejectReceiptProposalParams) (gen.RejectReceiptProposalRes, error) {
	r, err := e.RejectProposal(ctx, params.ID, etag.IfMatch(params.IfMatch), req.Reason)
	if err != nil {
		return nil, err
	}
	out, tag, err := e.proposalAnswer(ctx, r)
	if err != nil {
		return nil, err
	}
	return &gen.AcceptReceiptProposalOKHeaders{ETag: tag, Response: out}, nil
}

var proposalSort = pagination.Sort{Default: "created_at", Fields: []pagination.Field{{Name: "created_at", Column: "d.created_at", Type: "timestamptz"}}}

// proposalList lists receipt proposals in the order they were made.
var proposalList = documentList[ReceiptProposal, proposalReferences, gen.ReceiptProposal]{op: "listReceiptProposals", sort: proposalSort, query: proposalSelect,
	scan: scanProposal, key: func(r ReceiptProposal) (string, uuid.UUID) { return pagination.Instant(r.CreatedAt), r.ID },
	refs: (*Endpoints).proposalReferences, toAPI: proposalToAPI}

// ListReceiptProposals implements GET /v1/receipt-proposals.
func (e *Endpoints) ListReceiptProposals(ctx context.Context, params gen.ListReceiptProposalsParams) (gen.ListReceiptProposalsRes, error) {
	receipt := ownFilter{condition: `($6::uuid IS NULL OR d.receipt_entry_id = $6)`, value: apitypes.Ptr[uuid.UUID](params.ReceiptJournalEntryID)}
	if params.ReceiptJournalEntryID.Set {
		receipt.scope = params.ReceiptJournalEntryID.Value.String()
	}
	items, next, err := proposalList.pageOf(ctx, e, documentFilter{params.LegalEntityID, params.CustomerID, params.Status.Value, params.OrderBy, params.PageToken,
		params.PageSize}, receipt)
	if err != nil {
		return nil, err
	}
	return &gen.ReceiptProposalPage{Items: items, NextPageToken: next}, nil
}
