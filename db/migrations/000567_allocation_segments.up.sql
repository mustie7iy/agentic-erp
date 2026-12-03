-- Allocation cycles with several senders and segments (T60t; ADR-0064 As
-- built T60t, plan-depth-3 §T60t). A cycle's own sender, receivers and
-- share basis are its first segment, which may name further senders; up
-- to 19 further segments follow, each with its senders, receivers and
-- share basis (with its key figure or basis accounts), which a run takes
-- in their order. The kind and the assessment account stay the cycle's.
-- A cost center sends in one segment of a cycle, once; it may receive in
-- several, and a sender of one segment may receive in another. The
-- centers and the accounts are the ledger's: no foreign key crosses a
-- schema. Expand only (06 §6.4): new tables, a receiver's segment with
-- the default 1 every receiver before holds, and checks added NOT VALID,
-- which 000569 validates. The previous version neither reads nor writes
-- the new tables: it would run a cycle of several senders or segments as
-- its first sender and segment alone, and would neither hold nor look at
-- a cycle naming a center as a further sender. A rolling release serves
-- both versions at once, so such a run fails closed: a run names how many
-- senders it took (sender_count), which the previous version does not,
-- and a run without it of a cycle a further sender or segment touches is
-- refused (allocation_run_senders_known) and rolls back with its entry.

-- A segment after the first: its place in the cycle and its share basis,
-- exactly with a key figure basis its key figure (one of the cycle's
-- company) and exactly with actual values 1 to 20 accounts, as the
-- cycle's own (000385, 000565). Insert-only: the table has no version, so
-- the application is granted no UPDATE (platform.secure_table), and never
-- a DELETE; a cycle is not changed.
CREATE TABLE controlling.allocation_segment (
  tenant_id                  uuid NOT NULL,
  cycle_id                   uuid NOT NULL,
  legal_entity_id            uuid NOT NULL,     -- tenancy context
  segment                    smallint NOT NULL CONSTRAINT allocation_segment_number CHECK (segment BETWEEN 2 AND 20),
  share_basis                text NOT NULL CONSTRAINT allocation_segment_share_basis
    CHECK (share_basis IN ('fixed_percentages', 'statistical_key_figure', 'fixed_amounts', 'actual_values')),
  statistical_key_figure_id  uuid,
  basis_account_ids          uuid[],            -- ledger context
  PRIMARY KEY (tenant_id, cycle_id, segment),
  CONSTRAINT allocation_segment_cycle FOREIGN KEY (tenant_id, cycle_id, legal_entity_id)
    REFERENCES controlling.allocation_cycle (tenant_id, id, legal_entity_id),
  CONSTRAINT allocation_segment_key_figure CHECK ((share_basis = 'statistical_key_figure') = (statistical_key_figure_id IS NOT NULL)),
  CONSTRAINT allocation_segment_key_figure_company FOREIGN KEY (tenant_id, statistical_key_figure_id, legal_entity_id)
    REFERENCES controlling.statistical_key_figure (tenant_id, id, legal_entity_id),
  CONSTRAINT allocation_segment_basis_accounts CHECK ((share_basis = 'actual_values') = (basis_account_ids IS NOT NULL)
    AND (basis_account_ids IS NULL OR (cardinality(basis_account_ids) BETWEEN 1 AND 20 AND array_position(basis_account_ids, NULL) IS NULL)))
);
SELECT platform.secure_table('controlling.allocation_segment'::regclass);

-- A sender of a segment besides the cycle's own sender, which is the
-- first segment's first (allocation_cycle.sender_cost_center_id): its
-- segment and its place in the segment's list, from 2 in the first
-- segment. Once in the cycle (allocation_sender_once; that it is not the
-- cycle's own sender is the deferred check below). Insert-only.
CREATE TABLE controlling.allocation_sender (
  tenant_id       uuid NOT NULL,
  cycle_id        uuid NOT NULL,
  segment         smallint NOT NULL CONSTRAINT allocation_sender_segment CHECK (segment BETWEEN 1 AND 20),
  position        smallint NOT NULL,
  cost_center_id  uuid NOT NULL,            -- ledger context
  PRIMARY KEY (tenant_id, cycle_id, segment, position),
  CONSTRAINT allocation_sender_position CHECK (position BETWEEN CASE WHEN segment = 1 THEN 2 ELSE 1 END AND 100),
  CONSTRAINT allocation_sender_once UNIQUE (tenant_id, cycle_id, cost_center_id),
  CONSTRAINT allocation_sender_cycle FOREIGN KEY (tenant_id, cycle_id) REFERENCES controlling.allocation_cycle (tenant_id, id)
);
-- The cycles a cost center sends in, which a run of one of them holds
-- (heldCycle), and which its assessment refuses to run again.
CREATE INDEX allocation_sender_by_center ON controlling.allocation_sender (tenant_id, cost_center_id);
SELECT platform.secure_table('controlling.allocation_sender'::regclass);

-- A receiver's segment, 1 for every receiver before, and a position in
-- the cycle's list across its segments. A center receives once in a
-- segment (allocation_receiver_segment_once, 000568), no longer once in
-- the cycle: 000569 drops allocation_receiver_once once that key is
-- built, so a receiver is held unique at every step of the release.
ALTER TABLE controlling.allocation_receiver ADD COLUMN segment smallint NOT NULL DEFAULT 1;
ALTER TABLE controlling.allocation_receiver ADD CONSTRAINT allocation_receiver_segment CHECK (segment BETWEEN 1 AND 20) NOT VALID;
ALTER TABLE controlling.allocation_receiver DROP CONSTRAINT allocation_receiver_position_check;
ALTER TABLE controlling.allocation_receiver ADD CONSTRAINT allocation_receiver_position CHECK (position BETWEEN 1 AND 2000) NOT VALID;

-- How many senders a run took (T60t), NULL on every run before; checked
-- NOT VALID, validated by 000569.
ALTER TABLE controlling.allocation_run ADD COLUMN sender_count smallint;
ALTER TABLE controlling.allocation_run ADD CONSTRAINT allocation_run_sender_count CHECK (sender_count BETWEEN 1 AND 2000) NOT VALID;

-- A run that does not name its senders is the previous version's, which
-- takes a cycle's own sender and first segment alone and holds only the
-- cycles of that sender: refused for a cycle with a further sender or
-- segment, and for a cycle whose sender is a further sender of a cycle
-- (which that version neither holds nor checks for an assessment).
CREATE FUNCTION controlling.allocation_run_senders_known() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  IF NEW.sender_count IS NULL AND (
      EXISTS (SELECT 1 FROM controlling.allocation_segment WHERE tenant_id = NEW.tenant_id AND cycle_id = NEW.cycle_id)
      OR EXISTS (SELECT 1 FROM controlling.allocation_sender WHERE tenant_id = NEW.tenant_id AND cycle_id = NEW.cycle_id)
      OR EXISTS (SELECT 1 FROM controlling.allocation_cycle c JOIN controlling.allocation_sender d
        ON d.tenant_id = c.tenant_id AND d.cost_center_id = c.sender_cost_center_id
        WHERE c.tenant_id = NEW.tenant_id AND c.id = NEW.cycle_id)) THEN
    RAISE EXCEPTION 'a run of allocation cycle % names how many senders it took: a further sender or segment touches the cycle', NEW.cycle_id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'allocation_run_senders_known';
  END IF;
  RETURN NEW;
END $$;
ALTER FUNCTION controlling.allocation_run_senders_known() OWNER TO erp_owner;
CREATE TRIGGER allocation_run_senders_known BEFORE INSERT ON controlling.allocation_run
  FOR EACH ROW EXECUTE FUNCTION controlling.allocation_run_senders_known();

-- 000387's rule per segment: by fixed percentages every receiver of the
-- segment has its share and they add up to the whole; by fixed amounts
-- every receiver its amount, on an assessment, and the segment one
-- sender; otherwise the segment has receivers without either. Besides:
-- every segment has a sender and a receiver, the segments are numbered
-- 2 on without a gap, every sender and receiver is of a segment the cycle
-- has, no receiver sends in its own segment, and the cycle's own sender
-- is not named again as a sender. Every row a transaction writes of a
-- cycle fires the check at commit, when the cycle is whole: it runs once
-- per cycle and transaction (a mark in a transaction-local setting that
-- names the transaction and the statement's start, so a session's
-- setting cannot stand in for it, and a check fired early by SET
-- CONSTRAINTS IMMEDIATE does not stand in for the one at commit; the
-- statements of one simple-query message share a start, so raw SQL that
-- sends the early check and the commit in one message is not held by it:
-- the application sends neither),
-- which keeps a cycle of 20 segments, 2,000 receivers and their senders
-- from checking it whole thousands of times at commit.
CREATE OR REPLACE FUNCTION controlling.allocation_shares_whole(tenant uuid, cycle uuid) RETURNS void
LANGUAGE plpgsql AS $$
DECLARE
  s record;
  total bigint;
  shared bigint;
  amounts bigint;
  receivers bigint;
  senders bigint;
  cycle_kind text;
  sender uuid;
  later bigint;
  highest smallint;
  mark text := 'controlling.allocation_checked_' || replace(cycle::text, '-', '');
BEGIN
  IF current_setting(mark, true) = pg_current_xact_id()::text || ' ' || statement_timestamp()::text THEN
    RETURN;
  END IF;
  PERFORM pg_catalog.set_config(mark, pg_current_xact_id()::text || ' ' || statement_timestamp()::text, true);
  SELECT sender_cost_center_id, kind INTO sender, cycle_kind FROM controlling.allocation_cycle WHERE tenant_id = tenant AND id = cycle;
  SELECT count(*), coalesce(max(segment), 1) INTO later, highest FROM controlling.allocation_segment WHERE tenant_id = tenant AND cycle_id = cycle;
  IF highest <> later + 1
      OR EXISTS (SELECT 1 FROM controlling.allocation_receiver r WHERE r.tenant_id = tenant AND r.cycle_id = cycle AND r.segment > highest)
      OR EXISTS (SELECT 1 FROM controlling.allocation_sender r WHERE r.tenant_id = tenant AND r.cycle_id = cycle AND r.segment > highest) THEN
    RAISE EXCEPTION 'the segments of allocation cycle % are numbered 2 on without a gap, and each sender and receiver is of one of them', cycle
      USING ERRCODE = 'check_violation', CONSTRAINT = 'allocation_segment_numbered';
  END IF;
  FOR s IN SELECT 1::smallint AS segment, c.share_basis FROM controlling.allocation_cycle c WHERE c.tenant_id = tenant AND c.id = cycle
      UNION ALL SELECT g.segment, g.share_basis FROM controlling.allocation_segment g WHERE g.tenant_id = tenant AND g.cycle_id = cycle LOOP
    SELECT coalesce(sum(share_bp), 0), count(share_bp), count(amount), count(*) INTO total, shared, amounts, receivers
      FROM controlling.allocation_receiver WHERE tenant_id = tenant AND cycle_id = cycle AND segment = s.segment;
    SELECT count(*) + CASE WHEN s.segment = 1 THEN 1 ELSE 0 END INTO senders
      FROM controlling.allocation_sender WHERE tenant_id = tenant AND cycle_id = cycle AND segment = s.segment;
    IF s.share_basis = 'fixed_percentages' AND (total <> 10000 OR shared <> receivers OR amounts <> 0) THEN
      RAISE EXCEPTION 'the shares of segment % of allocation cycle % add up to % basis points, not 10000, or a receiver has none or an amount',
        s.segment, cycle, total USING ERRCODE = 'check_violation', CONSTRAINT = 'allocation_receiver_shares_whole';
    END IF;
    IF s.share_basis <> 'fixed_percentages'
        AND (shared <> 0 OR receivers = 0 OR amounts <> CASE WHEN s.share_basis = 'fixed_amounts' THEN receivers ELSE 0 END) THEN
      RAISE EXCEPTION 'segment % of allocation cycle % takes its shares from %, so it has receivers, none has a share of its own, and each has an amount exactly by fixed amounts',
        s.segment, cycle, s.share_basis USING ERRCODE = 'check_violation', CONSTRAINT = 'allocation_receiver_shares_by_basis';
    END IF;
    IF senders = 0 OR (s.share_basis = 'fixed_amounts' AND (senders <> 1 OR cycle_kind <> 'assessment')) THEN
      RAISE EXCEPTION 'segment % of allocation cycle % has a sender, one alone by fixed amounts, which an assessment alone charges', s.segment, cycle
        USING ERRCODE = 'check_violation', CONSTRAINT = 'allocation_segment_senders';
    END IF;
  END LOOP;
  IF EXISTS (SELECT 1 FROM controlling.allocation_receiver r WHERE r.tenant_id = tenant AND r.cycle_id = cycle
      AND ((r.segment = 1 AND r.cost_center_id = sender) OR EXISTS (SELECT 1 FROM controlling.allocation_sender d
        WHERE d.tenant_id = r.tenant_id AND d.cycle_id = r.cycle_id AND d.segment = r.segment AND d.cost_center_id = r.cost_center_id))) THEN
    RAISE EXCEPTION 'allocation cycle % names its sender as a receiver of its segment', cycle
      USING ERRCODE = 'check_violation', CONSTRAINT = 'allocation_receiver_not_sender';
  END IF;
  IF EXISTS (SELECT 1 FROM controlling.allocation_sender WHERE tenant_id = tenant AND cycle_id = cycle AND cost_center_id = sender) THEN
    RAISE EXCEPTION 'allocation cycle % names its own sender as a sender again: a cost center sends in one segment of a cycle, once', cycle
      USING ERRCODE = 'check_violation', CONSTRAINT = 'allocation_sender_once';
  END IF;
END $$;

-- Checked when the transaction that wrote a segment or a sender commits,
-- as a cycle and its receivers are (000283).
CREATE FUNCTION controlling.check_allocation_segment_shares() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  PERFORM controlling.allocation_shares_whole(NEW.tenant_id, NEW.cycle_id);
  RETURN NULL;
END $$;
ALTER FUNCTION controlling.check_allocation_segment_shares() OWNER TO erp_owner;
CREATE CONSTRAINT TRIGGER allocation_segment_shares AFTER INSERT ON controlling.allocation_segment
  DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION controlling.check_allocation_segment_shares();
CREATE CONSTRAINT TRIGGER allocation_sender_shares AFTER INSERT ON controlling.allocation_sender
  DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION controlling.check_allocation_segment_shares();
