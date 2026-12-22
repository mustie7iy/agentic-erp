-- Dunning letters sent by e-mail (V071 slice 2; ADR-0065 As built V071;
-- 03-data-model §3.27; product owner 2026-12-21): a customer's dunning
-- e-mail address per company, and each notice of a confirmed run sent as
-- an e-mail over the tenant's own SMTP submission server (an integration
-- connector of the kind email). An e-mail row is the outbox of its send
-- (ADR-0007): written in the transaction that asks for it, sent after
-- that commit by the exchange worker, and its outcome recorded on it; it
-- keeps the letter as sent. customer_id is the partner context's,
-- legal_entity_id the tenancy context's: no foreign key leaves the schema
-- (02 §2.1). Expand only (06 §6.4): two new tables, which the previous
-- version neither reads nor writes.
CREATE TABLE collections.dunning_recipient (
  tenant_id         uuid NOT NULL,
  id                uuid NOT NULL,
  legal_entity_id   uuid NOT NULL,     -- tenancy context
  customer_id       uuid NOT NULL,     -- partner context
  customer_number   text NOT NULL CONSTRAINT dunning_recipient_customer_number_check CHECK (length(customer_number) BETWEEN 1 AND 40),
  email             text NOT NULL CONSTRAINT dunning_recipient_email_check CHECK (length(email) BETWEEN 3 AND 254 AND email ~ '^[^\s@<>]+@[^\s@<>]+$'),
  version           integer NOT NULL DEFAULT 1 CONSTRAINT dunning_recipient_version_check CHECK (version >= 1),
  created_at        timestamptz NOT NULL DEFAULT now(),
  created_by        uuid NOT NULL,
  updated_at        timestamptz NOT NULL DEFAULT now(),
  updated_by        uuid NOT NULL,
  PRIMARY KEY (tenant_id, id),
  -- One address per customer and company.
  CONSTRAINT dunning_recipient_once UNIQUE (tenant_id, legal_entity_id, customer_id)
);
CREATE TRIGGER dunning_recipient_touch BEFORE UPDATE ON collections.dunning_recipient FOR EACH ROW EXECUTE FUNCTION platform.touch();
-- The list: the tenant's addresses by customer number.
CREATE INDEX dunning_recipient_by_customer_number ON collections.dunning_recipient (tenant_id, customer_number, id);
SELECT platform.secure_table('collections.dunning_recipient'::regclass);
-- Only the address changes; none is deleted.
REVOKE UPDATE, DELETE ON collections.dunning_recipient FROM erp_app;
GRANT UPDATE (email, version, updated_by) ON collections.dunning_recipient TO erp_app;

-- A notice sent as an e-mail: pending until the server took it (sent) or
-- its last attempt failed or the server refused it (failed); withdrawn
-- when its run was cancelled before it went. A failed one is asked for
-- again by sending the run again: pending once more, its attempts from
-- 0, to the customer's address and in the letter as they are then.
CREATE TABLE collections.dunning_email (
  tenant_id         uuid NOT NULL,
  id                uuid NOT NULL,
  dunning_run_id    uuid NOT NULL,
  dunning_notice_id uuid NOT NULL,
  legal_entity_id   uuid NOT NULL,     -- tenancy context
  customer_id       uuid NOT NULL,     -- partner context
  customer_number   text NOT NULL CONSTRAINT dunning_email_customer_number_check CHECK (length(customer_number) BETWEEN 1 AND 40),
  recipient         text NOT NULL CONSTRAINT dunning_email_recipient_check CHECK (length(recipient) BETWEEN 3 AND 254 AND recipient ~ '^[^\s@<>]+@[^\s@<>]+$'),
  language          text NOT NULL CONSTRAINT dunning_email_language_check CHECK (language ~ '^[a-z]{2}$'),
  subject           text NOT NULL CONSTRAINT dunning_email_subject_check CHECK (length(subject) BETWEEN 1 AND 1000 AND subject !~ '[\r\n]'),
  body              text NOT NULL CONSTRAINT dunning_email_body_check CHECK (length(body) BETWEEN 1 AND 200000),
  status            text NOT NULL CONSTRAINT dunning_email_status_check CHECK (status IN ('pending', 'sent', 'failed', 'withdrawn')),
  attempts          integer NOT NULL DEFAULT 0 CONSTRAINT dunning_email_attempts_check CHECK (attempts BETWEEN 0 AND 6),
  next_attempt_at   timestamptz,
  last_error        text CONSTRAINT dunning_email_last_error_check CHECK (length(last_error) BETWEEN 1 AND 100),  -- the last failed attempt's problem code
  sent_at           timestamptz,
  version           integer NOT NULL DEFAULT 1 CONSTRAINT dunning_email_version_check CHECK (version >= 1),
  created_at        timestamptz NOT NULL DEFAULT now(),
  created_by        uuid NOT NULL,
  updated_at        timestamptz NOT NULL DEFAULT now(),
  updated_by        uuid NOT NULL,
  PRIMARY KEY (tenant_id, id),
  -- A notice is sent as one e-mail, asked for again in place.
  CONSTRAINT dunning_email_once UNIQUE (tenant_id, dunning_notice_id),
  FOREIGN KEY (tenant_id, dunning_run_id) REFERENCES collections.dunning_run (tenant_id, id),
  FOREIGN KEY (tenant_id, dunning_notice_id) REFERENCES collections.dunning_notice (tenant_id, id),
  -- Only a pending e-mail is due; only a sent one has gone.
  CONSTRAINT dunning_email_pending CHECK ((status = 'pending') = (next_attempt_at IS NOT NULL)),
  CONSTRAINT dunning_email_sent CHECK ((status = 'sent') = (sent_at IS NOT NULL)),
  -- A failed e-mail was attempted and names why.
  CONSTRAINT dunning_email_failed CHECK (status <> 'failed' OR (attempts >= 1 AND last_error IS NOT NULL))
);
CREATE TRIGGER dunning_email_touch BEFORE UPDATE ON collections.dunning_email FOR EACH ROW EXECUTE FUNCTION platform.touch();
-- The exchange picks the pending e-mails that are due.
CREATE INDEX dunning_email_due ON collections.dunning_email (next_attempt_at) WHERE status = 'pending';
-- A run's e-mails by customer number.
CREATE INDEX dunning_email_by_run ON collections.dunning_email (tenant_id, dunning_run_id, customer_number, id);
SELECT platform.secure_table('collections.dunning_email'::regclass);
REVOKE DELETE ON collections.dunning_email FROM erp_app;

-- What an e-mail is for never changes; a sent or withdrawn one stays as
-- it is; a failed one only goes back to pending, from no attempt, which
-- alone may change its recipient and its letter.
CREATE FUNCTION collections.dunning_email_kept() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF (NEW.dunning_run_id, NEW.dunning_notice_id, NEW.legal_entity_id, NEW.customer_id, NEW.customer_number)
       IS DISTINCT FROM (OLD.dunning_run_id, OLD.dunning_notice_id, OLD.legal_entity_id, OLD.customer_id, OLD.customer_number)
     OR (OLD.status IN ('sent', 'withdrawn') AND NEW.status IS DISTINCT FROM OLD.status)
     OR (OLD.status = 'failed' AND NEW.status <> 'failed' AND (NEW.status <> 'pending' OR NEW.attempts <> 0))
     OR (NOT (OLD.status = 'failed' AND NEW.status = 'pending')
       AND (NEW.recipient, NEW.language, NEW.subject, NEW.body) IS DISTINCT FROM (OLD.recipient, OLD.language, OLD.subject, OLD.body)) THEN
    RAISE EXCEPTION 'dunning_email_kept: e-mail %: what it is for and how it ended stay as recorded', OLD.id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'dunning_email_kept';
  END IF;
  RETURN NEW;
END $$;
ALTER FUNCTION collections.dunning_email_kept() OWNER TO erp_owner;
CREATE TRIGGER dunning_email_kept BEFORE UPDATE ON collections.dunning_email FOR EACH ROW EXECUTE FUNCTION collections.dunning_email_kept();
-- The mailer finds the tenants with e-mails due across tenants.
GRANT USAGE ON SCHEMA collections TO erp_worker;
GRANT SELECT (tenant_id, status, next_attempt_at) ON collections.dunning_email TO erp_worker;
