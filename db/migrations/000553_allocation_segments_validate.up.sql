-- The checks 000551 added NOT VALID, validated (T60t; 06 §6.4): every row
-- the previous version wrote is a receiver of segment 1 at a position up
-- to 100, and no run before names its senders.
ALTER TABLE controlling.allocation_receiver VALIDATE CONSTRAINT allocation_receiver_segment;
ALTER TABLE controlling.allocation_receiver VALIDATE CONSTRAINT allocation_receiver_position;
ALTER TABLE controlling.allocation_run VALIDATE CONSTRAINT allocation_run_sender_count;
