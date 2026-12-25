package sales

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/partner"
	"github.com/mustie7iy/agentic-erp/internal/platform/apitypes"
	"github.com/mustie7iy/agentic-erp/internal/platform/authz"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/platform/pagination"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// references are what sales documents name by id, as their consumer
// reads them (REVIEW.md, API-consumer classes): the companies, the
// customers and the items' accounts.
type references struct {
	companies map[uuid.UUID]tenancy.Entity
	partners  map[uuid.UUID]partner.Named
	accounts  map[uuid.UUID]ledger.AccountRef
	// entries are the journal entries' document numbers, which posted
	// billing documents alone name (billingRefs).
	entries map[uuid.UUID]string
	// plants are the plants orders deliver from (orderRefs, S2j).
	plants map[uuid.UUID]tenancy.Unit
}

// named is what one document names by id: its company, its customer and
// its items.
type named struct {
	legalEntity, customer uuid.UUID
	items                 []Item
	// parties are further partners it names by id: a sales order's
	// ship-to, bill-to and payer parties (V251).
	parties []uuid.UUID
}

// references reads what the documents name by id, once for all of them.
func (e *Endpoints) references(ctx context.Context, docs []named) (references, error) {
	refs := references{companies: map[uuid.UUID]tenancy.Entity{}}
	var partners, accounts []uuid.UUID
	for _, d := range docs {
		if d.customer != uuid.Nil { // a general price names none
			partners = append(partners, d.customer)
		}
		partners = append(partners, d.parties...)
		for _, it := range d.items {
			accounts = append(accounts, it.AccountID)
		}
		if _, ok := refs.companies[d.legalEntity]; ok {
			continue
		}
		le, _, err := e.LegalEntities.Entity(ctx, d.legalEntity) // a stored document's legal entity exists
		if err != nil {
			return references{}, fmt.Errorf("sales: company %s of a document: %w", d.legalEntity, err)
		}
		refs.companies[d.legalEntity] = le
	}
	var err error
	if refs.partners, err = e.Partners.Names(ctx, partners); err != nil {
		return references{}, fmt.Errorf("sales: customers of %d documents: %w", len(docs), err)
	}
	if refs.accounts, err = e.References.AccountNames(ctx, accounts); err != nil {
		return references{}, fmt.Errorf("sales: accounts of %d documents: %w", len(docs), err)
	}
	return refs, nil
}

// quotationRefs reads what the quotations name by id.
func (e *Endpoints) quotationRefs(ctx context.Context, quotations []Quotation) (references, error) {
	docs := make([]named, len(quotations))
	for i, q := range quotations {
		docs[i] = named{legalEntity: q.LegalEntityID, customer: q.CustomerID, items: q.Items}
	}
	return e.references(ctx, docs)
}

// itemInputs are the items of a request. A price unit the request did
// not give stays 0, so that pricing can tell it from one sent (T80d).
func itemInputs(items []gen.SalesItemCreate) []ItemInput {
	out := make([]ItemInput, len(items))
	for i, it := range items {
		out[i] = ItemInput{ItemKey: apitypes.Ptr[string](it.ItemKey), MaterialID: apitypes.Ptr[uuid.UUID](it.MaterialID), Description: it.Description.Value, Quantity: it.Quantity.Value, Unit: it.Quantity.Unit,
			PriceUnit: it.PriceUnit.Or(0), AccountID: it.AccountID, TaxCode: apitypes.Ptr[string](it.TaxCode), TaxJurisdiction: apitypes.Ptr[string](it.TaxJurisdiction),
			BillingBasis: it.BillingBasis.Or(""), Requested: apitypes.Ptr[time.Time](it.RequestedDeliveryDate)}
		if p, ok := it.UnitPrice.Get(); ok {
			out[i].UnitPrice = &Amount{Value: p.Amount, Currency: p.Currency}
		}
	}
	return out
}

// headerInputs are the header conditions a client entered (V266), nil
// for none.
func headerInputs(in []gen.SalesHeaderConditionCreate) []HeaderInput {
	if in == nil {
		return nil
	}
	out := make([]HeaderInput, len(in))
	for i, h := range in {
		out[i] = HeaderInput{ConditionType: h.ConditionType, Percent: apitypes.Ptr[string](h.Percent)}
		if a, ok := h.Amount.Get(); ok {
			out[i].Amount = &Amount{Value: a.Amount, Currency: a.Currency}
		}
	}
	return out
}

// headersAPI are a document's header conditions as the API gives them
// (V266), each with what it takes off the standing items in all.
func headersAPI(headers []HeaderCondition, items []Item, currency string, exp int) []gen.SalesHeaderCondition {
	// A document is kept only with its totals in range (headedItems sums the
	// values the parts are taken from; a change, headersInRange), so the
	// range, headerTotals' only error, cannot arise on a read.
	totals, _ := headerTotals(headers, items)
	out := make([]gen.SalesHeaderCondition, len(headers))
	for i, h := range headers {
		out[i] = gen.SalesHeaderCondition{ConditionType: h.Type, Name: h.Name, Kind: h.Kind, Percent: apitypes.OptString(h.Percent),
			Total: apitypes.Money(totals[i], currency, exp)}
		if h.Amount != nil {
			out[i].Amount = gen.NewOptMoney(apitypes.Money(*h.Amount, currency, exp))
		}
	}
	return out
}

// conditionAPI is a condition applied to an item as the API gives it, its
// amounts in the document's currency.
func conditionAPI(c Condition, currency string, exp int) gen.SalesCondition {
	out := gen.SalesCondition{ConditionType: c.Type, Name: c.Name, Kind: c.Kind, PriceUnit: apitypes.OptInt32(c.PriceUnit),
		Percent: apitypes.OptString(c.Percent), Amount: apitypes.Money(c.Amount, currency, exp), Access: apitypes.OptText(c.Access),
		PriceGroup: apitypes.OptString(c.PriceGroup), PriceGroupName: apitypes.OptString(c.PriceGroupName)}
	if c.Header {
		out.Header = gen.NewOptBool(true)
	}

	if c.UnitPrice != nil {
		out.UnitPrice = gen.NewOptMoney(apitypes.Money(*c.UnitPrice, currency, exp))
	}
	if c.FixedAmount != nil {
		out.FixedAmount = gen.NewOptMoney(apitypes.Money(*c.FixedAmount, currency, exp))
	}
	if c.Scale != nil {
		scale := gen.SalesConditionScale{Basis: c.Scale.Basis, Level: c.Scale.Level}
		if c.Scale.FromQuantity != nil {
			scale.FromQuantity = gen.NewOptQuantity(gen.Quantity{Value: *c.Scale.FromQuantity, Unit: *c.Scale.Unit})
		}
		if c.Scale.FromAmount != nil {
			scale.FromAmount = gen.NewOptMoney(apitypes.Money(*c.Scale.FromAmount, currency, exp))
		}
		out.Scale = gen.NewOptSalesConditionScale(scale)
	}
	return out
}

// itemAPI is an item as the API gives it, in the document's currency,
// with its account's number and name and the conditions applied to it.
func itemAPI(it Item, currency string, exp int, refs references) gen.SalesItem {
	account := refs.accounts[it.AccountID]
	conditions := make([]gen.SalesCondition, len(it.Conditions))
	for i, c := range it.Conditions {
		conditions[i] = conditionAPI(c, currency, exp)
	}
	out := gen.SalesItem{ItemNo: it.ItemNo, ItemKey: apitypes.OptString(it.ItemKey), MaterialID: apitypes.OptUUID(it.MaterialID), Description: it.Description,
		Quantity: gen.Quantity{Value: it.Quantity, Unit: it.Unit}, UnitPrice: apitypes.Money(it.UnitPrice, currency, exp), PriceUnit: it.PriceUnit,
		PriceSource: it.PriceSource, Conditions: conditions, NetAmount: apitypes.Money(it.Net, currency, exp), AccountID: it.AccountID, AccountNumber: account.Number, AccountName: account.Name,
		TaxCode: apitypes.OptString(it.TaxCode), TaxJurisdiction: apitypes.OptString(it.TaxJurisdiction), BillingBasis: it.BillingBasis}
	if c := it.Conversion; c != nil {
		out.PriceConversion = gen.NewOptSalesPriceConversion(conversionAPI(*c, currency))
	}
	return out
}

// conversionAPI is how an item's price was converted (V274) as the API
// gives it: the record's price in its currency and the rate into the
// document's, currency.
func conversionAPI(c PriceConversion, currency string) gen.SalesPriceConversion {
	return gen.SalesPriceConversion{RecordUnitPrice: apitypes.Money(c.UnitPrice, c.Currency, c.Exponent),
		ExchangeRate: gen.SalesExchangeRate{FromCurrency: c.Currency, ToCurrency: currency, RateType: c.RateType, Rate: gen.Decimal(c.Rate), ValidFrom: c.ValidFrom}}
}

// quotationAPI is a quotation as the API gives it, with what it names by
// id.
func quotationAPI(q Quotation, refs references) gen.Quotation {
	le, customer := refs.companies[q.LegalEntityID], refs.partners[q.CustomerID]
	out := gen.Quotation{ID: q.ID, Version: q.Version, CreatedAt: q.CreatedAt, CreatedBy: q.CreatedBy, UpdatedAt: q.UpdatedAt,
		UpdatedBy: gen.NewOptUUID(q.UpdatedBy), DocumentNumber: q.DocumentNumber, LegalEntityID: q.LegalEntityID, CompanyCode: le.Code,
		CompanyName: le.Name, CustomerID: q.CustomerID, CustomerNumber: customer.Number, CustomerName: customer.Name,
		QuotationDate: q.QuotationDate, PricingDate: gen.NewOptDate(pricedOn(q.PricingDate, q.QuotationDate)), ValidUntil: q.ValidUntil, Currency: q.Currency, NetAmount: apitypes.Money(q.Net, q.Currency, q.Exponent),
		Status: q.Status, Revision: q.Revision, Items: make([]gen.SalesItem, len(q.Items)),
		HeaderConditions: headersAPI(q.Headers, q.Items, q.Currency, q.Exponent)}
	for i, it := range q.Items {
		out.Items[i] = itemAPI(it, q.Currency, q.Exponent, refs)
	}
	if q.Tax != nil { // the value with its tax was calculated within an amount's range (quotationTax)
		out.TaxAmount = gen.NewOptMoney(apitypes.Money(*q.Tax, q.Currency, q.Exponent))
		out.GrossAmount = gen.NewOptMoney(apitypes.Money(q.Net+*q.Tax, q.Currency, q.Exponent))
	}
	return out
}

// answered is a quotation as an action answers it.
func (e *Endpoints) answered(ctx context.Context, q Quotation) (gen.Quotation, error) {
	refs, err := e.quotationRefs(ctx, []Quotation{q})
	if err != nil {
		return gen.Quotation{}, err
	}
	return quotationAPI(q, refs), nil
}

// CreateQuotation implements POST /v1/quotations.
func (e *Endpoints) CreateQuotation(ctx context.Context, req *gen.QuotationCreate, _ gen.CreateQuotationParams) (gen.CreateQuotationRes, error) {
	q, err := e.MakeQuotation(ctx, QuotationInput{LegalEntityID: req.LegalEntityID, CustomerID: req.CustomerID, ValidUntil: req.ValidUntil,
		Currency: req.Currency, Items: itemInputs(req.Items), Headers: headerInputs(req.HeaderConditions)})
	if err != nil {
		return nil, err
	}
	out, err := e.answered(ctx, q)
	if err != nil {
		return nil, err
	}
	return &gen.QuotationHeaders{ETag: gen.NewOptString(etag.Format(q.Version)), Location: gen.NewOptString("/v1/quotations/" + q.ID.String()),
		Response: out}, nil
}

// GetQuotation implements GET /v1/quotations/{id}.
func (e *Endpoints) GetQuotation(ctx context.Context, params gen.GetQuotationParams) (gen.GetQuotationRes, error) {
	q, err := GetQuotation(ctx, params.ID)
	if err != nil {
		return nil, err
	}
	out, err := e.answered(ctx, q)
	if err != nil {
		return nil, err
	}
	return &gen.GetQuotationOKHeaders{ETag: gen.NewOptString(etag.Format(q.Version)), Response: out}, nil
}

// AcceptQuotation implements POST /v1/quotations/{id}:accept.
func (e *Endpoints) AcceptQuotation(ctx context.Context, params gen.AcceptQuotationParams) (gen.AcceptQuotationRes, error) {
	q, err := e.MarkAccepted(ctx, params.ID, etag.IfMatch(params.IfMatch))
	if err != nil {
		return nil, err
	}
	out, err := e.answered(ctx, q)
	if err != nil {
		return nil, err
	}
	return &gen.AcceptQuotationOKHeaders{ETag: gen.NewOptString(etag.Format(q.Version)), Response: out}, nil
}

// DeclineQuotation implements POST /v1/quotations/{id}:decline. It
// answers as accepting does: the generated response is the one type.
func (e *Endpoints) DeclineQuotation(ctx context.Context, params gen.DeclineQuotationParams) (gen.DeclineQuotationRes, error) {
	q, err := e.MarkRejected(ctx, params.ID, etag.IfMatch(params.IfMatch))
	if err != nil {
		return nil, err
	}
	out, err := e.answered(ctx, q)
	if err != nil {
		return nil, err
	}
	return &gen.AcceptQuotationOKHeaders{ETag: gen.NewOptString(etag.Format(q.Version)), Response: out}, nil
}

var quotationSort = pagination.Sort{Default: "quotation_date", Fields: []pagination.Field{
	{Name: "quotation_date", Column: "q.quotation_date", Type: "date"}, {Name: "document_number", Column: "q.document_number", Type: "text"},
}}

// ListQuotations implements GET /v1/quotations: the quotations of the
// companies the caller may act in.
func (e *Endpoints) ListQuotations(ctx context.Context, params gen.ListQuotationsParams) (gen.ListQuotationsRes, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	le, customer := apitypes.Ptr[uuid.UUID](params.LegalEntityID), apitypes.Ptr[uuid.UUID](params.CustomerID)
	scope := fmt.Sprintf("listQuotations|%s|%s|%s|%s", le, customer, params.Status.Value, params.DocumentNumber.Value)
	ks, err := e.Pages.Keyset(quotationSort, scope, apitypes.Page(params.OrderBy, params.PageSize, params.PageToken))
	if err != nil {
		return nil, fmt.Errorf("sales: page of quotations: %w", err)
	}
	access, err := authz.Companies(ctx)
	if err != nil {
		return nil, fmt.Errorf("sales: company access for quotations: %w", err)
	}
	query, args := ks.SQL(quotationSelect+` WHERE ($1 OR q.legal_entity_id = ANY($2)) AND ($3::uuid IS NULL OR q.legal_entity_id = $3)
		AND ($4::uuid IS NULL OR q.customer_id = $4) AND ($5 = '' OR q.status = $5) AND ($6 = '' OR q.document_number = $6)`,
		[]any{access.All, access.IDs, le, customer, params.Status.Value, params.DocumentNumber.Value})
	rows, _ := tx.Query(ctx, query, args...)
	quotations, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Quotation, error) { return scanQuotation(r) })
	if err != nil {
		return nil, fmt.Errorf("sales: list quotations: %w", err)
	}
	items, next, err := apitypes.PageWith(ks, quotations, func(q Quotation) (string, uuid.UUID) {
		if ks.Field() == "document_number" {
			return q.DocumentNumber, q.ID
		}
		return q.QuotationDate.Format(time.DateOnly), q.ID
	}, func(page []Quotation) (references, error) { return e.quotationRefs(ctx, page) }, quotationAPI)
	if err != nil {
		return nil, err
	}
	return &gen.QuotationPage{Items: items, NextPageToken: next}, nil
}
