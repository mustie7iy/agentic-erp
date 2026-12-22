-- Preferences are a person's own and nothing else reads them: the down
-- drops them (a re-applied up starts everyone at the defaults).
DROP TABLE identity.recent_screen;
DROP TABLE identity.workspace_preference;
DROP FUNCTION identity.screen_paths(text[], integer);
