-- Repricing a sales document (V275; ADR-0067 As built V275; 03-data-model
-- §3.29): the day a quotation's or a sales order's items are priced on,
-- its pricing date, null for the document's own date, which every item
-- was priced on before. A repricing (changeQuotation, changeSalesOrder
-- with `reprice`) determines its items' prices again on the company's
-- date today and keeps that day here, so a later change prices its items
-- on it too. Never before the document's date, and changed only by a
-- kept revision of a quotation or a kept change of an order, as the
-- items it prices are. Expand only (06 §6.4): a column the previous
-- version neither reads nor writes, null on its rows.
ALTER TABLE sales.quotation
  ADD COLUMN pricing_date date CONSTRAINT quotation_pricing_date_check CHECK (pricing_date >= quotation_date);
ALTER TABLE sales.sales_order
  ADD COLUMN pricing_date date CONSTRAINT sales_order_pricing_date_check CHECK (pricing_date >= order_date);

-- One function per table: PL/pgSQL resolves NEW's fields by the table's
-- row type, so one function could not read either counter.
CREATE FUNCTION sales.check_quotation_pricing_date_kept() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  IF NEW.revision = OLD.revision + 1 THEN
    RETURN NEW;
  END IF;
  RAISE EXCEPTION 'sales.quotation %: the pricing date changes with a kept revision', OLD.id
    USING ERRCODE = 'check_violation', CONSTRAINT = 'pricing_date_kept';
END $$;
ALTER FUNCTION sales.check_quotation_pricing_date_kept() OWNER TO erp_owner;
CREATE FUNCTION sales.check_sales_order_pricing_date_kept() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  IF NEW.changes = OLD.changes + 1 THEN
    RETURN NEW;
  END IF;
  RAISE EXCEPTION 'sales.sales_order %: the pricing date changes with a kept change', OLD.id
    USING ERRCODE = 'check_violation', CONSTRAINT = 'pricing_date_kept';
END $$;
ALTER FUNCTION sales.check_sales_order_pricing_date_kept() OWNER TO erp_owner;
-- The documents' own rules (quotation_answered_once,
-- sales_order_confirmed_once) already ask for a kept revision or change
-- for a change of their items; these hold the pricing date to it in an
-- update they allow otherwise, as an acceptance or a confirmation.
CREATE TRIGGER quotation_pricing_date_kept BEFORE UPDATE OF pricing_date ON sales.quotation
  FOR EACH ROW WHEN (NEW.pricing_date IS DISTINCT FROM OLD.pricing_date) EXECUTE FUNCTION sales.check_quotation_pricing_date_kept();
CREATE TRIGGER sales_order_pricing_date_kept BEFORE UPDATE OF pricing_date ON sales.sales_order
  FOR EACH ROW WHEN (NEW.pricing_date IS DISTINCT FROM OLD.pricing_date) EXECUTE FUNCTION sales.check_sales_order_pricing_date_kept();
GRANT UPDATE (pricing_date) ON sales.quotation TO erp_app;
GRANT UPDATE (pricing_date) ON sales.sales_order TO erp_app;
