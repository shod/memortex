-- Schema version 4: MCP tool failures (feature 018).
-- Forward-only. mcp_failures: one row per failed MCP tool call; the table is
-- the source of the failure list shown to the user.

CREATE TABLE mcp_failures (
    id        INTEGER PRIMARY KEY,
    tool      TEXT NOT NULL,   -- MCP tool name
    error     TEXT NOT NULL,   -- safe, redacted error text
    failed_at TEXT NOT NULL    -- UTC
);
CREATE INDEX idx_mcp_failures_time ON mcp_failures(failed_at DESC);
