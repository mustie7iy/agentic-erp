-- The delivery-completed indicator set by hand on a purchase order item
-- (V381; ADR-0082 As built V381; SAP's EKPO-ELIKZ set in ME22N, from
-- memory): a buyer closes an item the supplier will not deliver in full,
-- so nothing of it is expected any more, and may take the indicator off
-- again. Each setting is a row of its own, the latest the item's (an
-- insert-only history, as every document here keeps one); the derived
-- completion (S1e3) is unchanged beside it. Expand only (06 §6.4): a
-- table the previous version neither reads nor writes.
CREATE TABLE procurement.purchase_order_item_completion (
  tenant_id          uuid NOT NULL,
  purchase_order_id  uuid NOT NULL,
  item_no            integer NOT NULL,
  setting_no         integer NOT NULL CONSTRAINT purchase_order_item_completion_setting_no_check CHECK (setting_no >= 1),
  completed          boolean NOT NULL,
  created_at         timestamptz NOT NULL DEFAULT now(),
  created_by         uuid NOT NULL,
  PRIMARY KEY (tenant_id, purchase_order_id, item_no, setting_no),
  CONSTRAINT purchase_order_item_completion_item_fkey FOREIGN KEY (tenant_id, purchase_order_id, item_no)
    REFERENCES procurement.purchase_order_item (tenant_id, purchase_order_id, item_no)
);
CREATE TRIGGER purchase_order_item_completion_immutable BEFORE UPDATE OR DELETE ON procurement.purchase_order_item_completion
  FOR EACH ROW EXECUTE FUNCTION platform.forbid_mutation();
SELECT platform.secure_table('procurement.purchase_order_item_completion'::regclass);

-- Each setting changes the item's indicator: the first sets it, and each
-- after takes the one before back, numbered from 1 without a gap.
CREATE FUNCTION procurement.check_item_completion() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE last integer; was boolean;
BEGIN
  SELECT setting_no, completed INTO last, was FROM procurement.purchase_order_item_completion
  WHERE tenant_id = NEW.tenant_id AND purchase_order_id = NEW.purchase_order_id AND item_no = NEW.item_no AND setting_no < NEW.setting_no
  ORDER BY setting_no DESC LIMIT 1;
  IF NEW.setting_no <> coalesce(last, 0) + 1 OR NEW.completed = coalesce(was, false) THEN
    RAISE EXCEPTION 'a purchase order item''s delivery-completed setting changes its indicator, numbered after the one before'
      USING ERRCODE = 'check_violation', CONSTRAINT = 'purchase_order_item_completion_changes';
  END IF;
  RETURN NULL;
END $$;
ALTER FUNCTION procurement.check_item_completion() OWNER TO erp_owner;
CREATE TRIGGER purchase_order_item_completion_changes AFTER INSERT ON procurement.purchase_order_item_completion
  FOR EACH ROW EXECUTE FUNCTION procurement.check_item_completion();
