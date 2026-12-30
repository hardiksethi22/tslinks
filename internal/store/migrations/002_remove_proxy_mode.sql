-- Remove reverse-proxy mode: convert any existing proxy links to redirects and enforce redirect-only storage.
CREATE TABLE links_new (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    namespace_id INTEGER NOT NULL REFERENCES namespaces(id) ON DELETE CASCADE,
    short_path TEXT NOT NULL,
    target_url TEXT NOT NULL,
    title TEXT NOT NULL DEFAULT '',
    description TEXT NOT NULL DEFAULT '',
    tags_json TEXT NOT NULL DEFAULT '[]',
    mode TEXT NOT NULL DEFAULT 'redirect' CHECK (mode = 'redirect'),
    allow_path_append INTEGER NOT NULL DEFAULT 0,
    click_count INTEGER NOT NULL DEFAULT 0,
    last_clicked_at TEXT,
    created_by TEXT NOT NULL DEFAULT '',
    updated_by TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    UNIQUE(namespace_id, short_path)
);

INSERT INTO links_new (
    id, namespace_id, short_path, target_url, title, description,
    tags_json, mode, allow_path_append, click_count, last_clicked_at,
    created_by, updated_by, created_at, updated_at
)
SELECT
    id, namespace_id, short_path, target_url, title, description,
    tags_json, 'redirect', allow_path_append, click_count, last_clicked_at,
    created_by, updated_by, created_at, updated_at
FROM links;

DROP TABLE links;
ALTER TABLE links_new RENAME TO links;
CREATE INDEX IF NOT EXISTS idx_links_ns_rank ON links(namespace_id, click_count DESC, short_path ASC);
