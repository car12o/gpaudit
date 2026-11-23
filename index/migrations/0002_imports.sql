-- +goose Up
-- One Takeout export, recorded with the counts of what it lacked.
CREATE TABLE import (
  id               INTEGER PRIMARY KEY AUTOINCREMENT,  -- never reused, so an id names one import for good
  source           TEXT NOT NULL UNIQUE,  -- resolved path of the export
  imported_at      TEXT NOT NULL,
  orphan_sidecars  INTEGER NOT NULL,
  unpaired_media   INTEGER NOT NULL,
  unreadable_media INTEGER NOT NULL
);

-- The months an import is trusted to hold every library item of.
CREATE TABLE coverage (
  import_id  INTEGER NOT NULL REFERENCES import(id) ON DELETE CASCADE,
  from_month TEXT NOT NULL,   -- 'YYYY-MM', inclusive
  to_month   TEXT NOT NULL    -- 'YYYY-MM', inclusive
);

-- One Google Photos item seen in an import. The metadata columns hold what
-- the exported media file carries, read as local_file's are.
CREATE TABLE remote_item (
  id          INTEGER PRIMARY KEY,
  import_id   INTEGER NOT NULL REFERENCES import(id) ON DELETE CASCADE,
  title       TEXT NOT NULL,
  url         TEXT,
  origin      TEXT,           -- member name of googlePhotosOrigin, NULL without a sidecar
  taken_utc   INTEGER,        -- sidecar photoTakenTime in Unix seconds, NULL without a sidecar
  size        INTEGER,        -- NULL for a sidecar-only item
  kind        TEXT CHECK (kind IN ('photo', 'video')),  -- NULL without readable media
  taken       TEXT,           -- 'YYYY-MM-DDTHH:MM:SS' as in local_file, NULL when absent
  subsec      TEXT,
  duration_ms INTEGER,
  width       INTEGER,
  height      INTEGER,
  make        TEXT,
  model       TEXT
);

CREATE INDEX remote_item_import ON remote_item (import_id);
