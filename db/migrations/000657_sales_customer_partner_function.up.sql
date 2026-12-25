-- A customer's partner functions in a company (V230; ADR-0067 As built
-- V230; 03-data-model §3.29): the customers its goods are shipped to
-- (ship_to), the one its invoices go to (bill_to) and the one that pays
-- them (payer), held by its sales data there (SAP's partner functions WE,
-- RE and RG of the sales area data, KNVP, from memory). A function the
-- sales data does not name is the customer itself. A customer may have
-- several ship-to parties, one of them the default; one bill-to party and
-- one payer at most.
--
-- The functions are replaced as a whole by a change of the sales data:
-- the rows of the set replaced are ended at the sales data's new version
-- (until_version) and the new set inserted with it (from_version), so the
-- rows are never deleted and each version's set can be read back. The
-- party is the partner context's: no foreign key (02 §2.1), its number
-- kept as the customer's is.
--
-- Expand only (06 §6.4): a new table the release before neither writes nor
-- reads.
CREATE TABLE sales.customer_partner_function (
  tenant_id       uuid NOT NULL,
  id              uuid NOT NULL,
  sales_data_id   uuid NOT NULL,
  function        text NOT NULL CONSTRAINT customer_partner_function_function_check CHECK (function IN ('ship_to', 'bill_to', 'payer')),
  partner_id      uuid NOT NULL,       -- partner context
  partner_number  text NOT NULL CONSTRAINT customer_partner_function_partner_number_check CHECK (length(partner_number) BETWEEN 1 AND 40),
  is_default      boolean NOT NULL,
  from_version    integer NOT NULL CONSTRAINT customer_partner_function_from_version_check CHECK (from_version >= 1),
  until_version   integer,
  created_at      timestamptz NOT NULL DEFAULT now(),
  created_by      uuid NOT NULL,
  PRIMARY KEY (tenant_id, id),
  CONSTRAINT customer_partner_function_sales_data FOREIGN KEY (tenant_id, sales_data_id) REFERENCES sales.customer_sales_data (tenant_id, id),
  -- A row is ended by a later version of the sales data than the one that
  -- set it.
  CONSTRAINT customer_partner_function_until_check CHECK (until_version > from_version),
  -- A bill-to party and a payer are the function's one party, and so its
  -- default.
  CONSTRAINT customer_partner_function_single_default CHECK (function = 'ship_to' OR is_default)
);
-- The current set: a party once per function, ...
CREATE UNIQUE INDEX customer_partner_function_once ON sales.customer_partner_function (tenant_id, sales_data_id, function, partner_id)
  WHERE until_version IS NULL;
-- ... one default per function, and so one bill-to party and one payer.
CREATE UNIQUE INDEX customer_partner_function_one_default ON sales.customer_partner_function (tenant_id, sales_data_id, function)
  WHERE until_version IS NULL AND is_default;
-- A sales data's sets, read by version.
CREATE INDEX customer_partner_function_by_sales_data ON sales.customer_partner_function (tenant_id, sales_data_id, from_version);
SELECT platform.secure_table('sales.customer_partner_function'::regclass);
-- A row is only ended: the party, the function and the default stay.
REVOKE UPDATE ON sales.customer_partner_function FROM erp_app;
GRANT UPDATE (until_version) ON sales.customer_partner_function TO erp_app;
