-- +goose Up
CREATE TABLE root (
  id         INTEGER PRIMARY KEY,
  path       TEXT NOT NULL UNIQUE,
  scanned_at TEXT NOT NULL
);

-- Every file a scan read. A file that is neither photo nor video carries no
-- metadata: its row only keeps it from being read again until it changes.
CREATE TABLE local_file (
  id          INTEGER PRIMARY KEY,
  root_id     INTEGER NOT NULL REFERENCES root(id) ON DELETE CASCADE,
  path        TEXT NOT NULL UNIQUE,
  size        INTEGER NOT NULL,
  mtime_ns    INTEGER NOT NULL,
  kind        TEXT NOT NULL CHECK (kind IN ('photo', 'video', 'other', 'unidentified')),
  taken       TEXT,               -- 'YYYY-MM-DDTHH:MM:SS', NULL when absent
  subsec      TEXT,
  duration_ms INTEGER,
  width       INTEGER,
  height      INTEGER,
  make        TEXT,
  model       TEXT
);

CREATE INDEX local_file_root ON local_file (root_id);
