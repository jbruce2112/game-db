-- Canonical SQLite schema for the Media Library server.
-- iOS GRDB mirrors library_items plus client-only columns (dirty, meta).

CREATE TABLE IF NOT EXISTS library_items (
    id               TEXT PRIMARY KEY NOT NULL,
    title            TEXT NOT NULL,
    platform         TEXT NOT NULL,
    igdb_platform_id INTEGER,
    region           TEXT,
    edition          TEXT,
    completeness     TEXT NOT NULL DEFAULT 'unknown',
    notes            TEXT NOT NULL DEFAULT '',
    igdb_game_id     INTEGER,
    cover_id         TEXT,
    box_cover_id     TEXT,
    barcode          TEXT,
    manual_price_cents INTEGER,
    created_at       TEXT NOT NULL,
    updated_at       TEXT NOT NULL,
    deleted_at       TEXT,
    sync_seq         INTEGER NOT NULL DEFAULT 0,
    kind             TEXT NOT NULL DEFAULT 'game', -- which library: game, music, or movie
    catalog          TEXT, -- where the item was looked up, except for games, which use igdb_*
    catalog_id       TEXT,
    details          TEXT -- JSON object of what only this kind has
);

CREATE INDEX IF NOT EXISTS idx_library_items_sync_seq ON library_items (sync_seq);
CREATE INDEX IF NOT EXISTS idx_library_items_platform ON library_items (platform);
CREATE INDEX IF NOT EXISTS idx_library_items_title ON library_items (title COLLATE NOCASE);

CREATE TABLE IF NOT EXISTS price_quotes (
    item_id      TEXT PRIMARY KEY NOT NULL,
    query_key    TEXT NOT NULL,
    pc_id        TEXT,
    product_name TEXT,
    console_name TEXT,
    url          TEXT,
    source       TEXT,
    listings     INTEGER,
    loose_cents  INTEGER,
    cib_cents    INTEGER,
    new_cents    INTEGER,
    status       TEXT NOT NULL,
    fetched_at   TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS barcode_cache (
    barcode        TEXT PRIMARY KEY NOT NULL,
    product_title  TEXT,
    query          TEXT,
    source         TEXT,
    igdb_game_id   INTEGER,
    updated_at     TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS tokens (
    token      TEXT PRIMARY KEY NOT NULL,
    created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS covers (
    id            TEXT PRIMARY KEY NOT NULL,
    igdb_image_id TEXT,
    content_type  TEXT NOT NULL,
    filename      TEXT NOT NULL,
    created_at    TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS igdb_platforms (
    id           INTEGER PRIMARY KEY,
    name         TEXT NOT NULL,
    slug         TEXT,
    abbreviation TEXT,
    category     INTEGER,
    updated_at   TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS igdb_games (
    id                 INTEGER PRIMARY KEY,
    name               TEXT NOT NULL,
    summary            TEXT,
    cover_image_id     TEXT,
    first_release_date INTEGER,
    platforms_json     TEXT NOT NULL DEFAULT '[]',
    updated_at         TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS tgdb_platforms (
    id         INTEGER PRIMARY KEY,
    name       TEXT NOT NULL,
    alias      TEXT,
    updated_at TEXT NOT NULL
);

-- How each copy got its box art. status: found, miss, or chosen (by hand).
CREATE TABLE IF NOT EXISTS box_cover_matches (
    item_id    TEXT PRIMARY KEY NOT NULL,
    query_key  TEXT NOT NULL,
    status     TEXT NOT NULL,
    source     TEXT,
    fetched_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS igdb_misses (
    item_id    TEXT PRIMARY KEY NOT NULL,
    query_key  TEXT NOT NULL,
    fetched_at TEXT NOT NULL
);

-- What a product catalog calls each barcode; no title means it isn't listed.
-- Kept when the cache is cleared, because a full pass takes days.
CREATE TABLE IF NOT EXISTS barcode_checks (
    barcode       TEXT PRIMARY KEY NOT NULL,
    product_title TEXT NOT NULL,
    checked_at    TEXT NOT NULL,
    images        TEXT -- JSON list of product pictures; NULL when not asked yet
);

-- Barcode suggestions that were turned down.
CREATE TABLE IF NOT EXISTS barcode_dismissals (
    item_id TEXT NOT NULL,
    kind    TEXT NOT NULL,
    value   TEXT NOT NULL,
    PRIMARY KEY (item_id, kind, value)
);

-- Names of the IGDB games that copies were matched to in the background.
CREATE TABLE IF NOT EXISTS igdb_names (
    igdb_game_id INTEGER PRIMARY KEY,
    name         TEXT NOT NULL
);

-- Which albums and movies were looked up in their catalog for details and a cover, so that
-- one without them isn't asked for again every time.
CREATE TABLE IF NOT EXISTS catalog_lookups (
    item_id    TEXT PRIMARY KEY NOT NULL,
    catalog_id TEXT NOT NULL,
    fetched_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS settings (
    key   TEXT PRIMARY KEY NOT NULL,
    value TEXT NOT NULL
);
