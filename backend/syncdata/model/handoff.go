package model

const HandoffSchema = `
CREATE TABLE IF NOT EXISTS lifeos_handoff(
 session_key text REFERENCES sessions(digest) ON DELETE CASCADE,
 app text NOT NULL, device text NOT NULL, payload bytea NOT NULL,
 changed timestamptz NOT NULL DEFAULT clock_timestamp(), PRIMARY KEY(session_key,app));
CREATE TABLE IF NOT EXISTS lifeos_dashboard(
 member text PRIMARY KEY REFERENCES members(id) ON DELETE CASCADE,
 widgets jsonb NOT NULL);
`

var HomeWidgets = []string{"moments", "context", "continue", "focus", "workout", "schedule", "documents", "reviews", "transfers"}

var ContinuationApps = []string{"toolbox", "music", "learning", "hobbies", "finance", "projects"}
