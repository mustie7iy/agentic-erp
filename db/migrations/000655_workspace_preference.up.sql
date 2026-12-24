-- A person's workspace preferences (lane shellnav; product owner
-- 2026-12-21: pinned screens, recent screens and the side bar's colour;
-- ADR-0085 As built shellnav; 03-data-model §3.2). Each row is one
-- principal's own: the API reads and writes it only for the caller
-- (reqctx's principal, never an id from the request), and row-level
-- security keeps it to the tenant (ADR-0003). Paths are the workspace's
-- screens' paths, opaque to the API: the workspace shows a stored path
-- only when the person's side bar has its row, so a preference never
-- widens what anyone sees. Expand only (06 §6.4): two new tables the
-- previous version neither reads nor writes.

-- Whether paths are at most "most" distinct screen paths: "/", or
-- segments of lower-case letters, digits, "-" and "_" each after one "/"
-- (never "//", which a browser reads as another site), 200 characters at
-- most.
CREATE FUNCTION identity.screen_paths(paths text[], most integer) RETURNS boolean
LANGUAGE sql IMMUTABLE AS $$
  SELECT cardinality(paths) <= most
     AND coalesce(bool_and(p ~ '^/([a-z0-9_-]+(/[a-z0-9_-]+)*)?$' AND length(p) <= 200), true)
     AND count(DISTINCT p) = count(*)
  FROM unnest(paths) AS p
$$;
ALTER FUNCTION identity.screen_paths(text[], integer) OWNER TO erp_owner;

-- The settings a person changes: the screens pinned at the top of the
-- side bar, in the person's order, and the side bar's colour. version is
-- the ETag of updateMyPreferences; a person without a row has the
-- defaults (nothing pinned, indigo) at version 0.
CREATE TABLE identity.workspace_preference (
  tenant_id     uuid NOT NULL,
  principal_id  uuid NOT NULL,
  pinned        text[] NOT NULL DEFAULT '{}' CONSTRAINT workspace_preference_pinned_check CHECK (identity.screen_paths(pinned, 12)),
  sidebar       text NOT NULL DEFAULT 'indigo' CONSTRAINT workspace_preference_sidebar_check CHECK (sidebar IN ('indigo', 'stone', 'graphite')),
  version       integer NOT NULL DEFAULT 1 CONSTRAINT workspace_preference_version_check CHECK (version >= 1),
  created_at    timestamptz NOT NULL DEFAULT now(),
  updated_at    timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, principal_id),
  FOREIGN KEY (tenant_id, principal_id) REFERENCES identity.principal (tenant_id, id)
);
CREATE TRIGGER workspace_preference_touch BEFORE UPDATE ON identity.workspace_preference FOR EACH ROW EXECUTE FUNCTION platform.touch();
SELECT platform.secure_table('identity.workspace_preference'::regclass);
-- Whose row it is never changes.
REVOKE UPDATE ON identity.workspace_preference FROM erp_app;
GRANT UPDATE (pinned, sidebar, version) ON identity.workspace_preference TO erp_app;

-- The screens a person opened last, newest first, at most five: one row
-- per person, so what a caller may store stays as small whatever paths it
-- sends. A visit is activity, as a session's last_seen_at is, not a
-- change of the person's settings: it moves no version and writes no
-- audit entry.
CREATE TABLE identity.recent_screen (
  tenant_id     uuid NOT NULL,
  principal_id  uuid NOT NULL,
  paths         text[] NOT NULL CONSTRAINT recent_screen_paths_check CHECK (identity.screen_paths(paths, 5)),
  visited_at    timestamptz NOT NULL,
  PRIMARY KEY (tenant_id, principal_id),
  FOREIGN KEY (tenant_id, principal_id) REFERENCES identity.principal (tenant_id, id)
);
SELECT platform.secure_table('identity.recent_screen'::regclass);
GRANT UPDATE (paths, visited_at) ON identity.recent_screen TO erp_app;
