-- +goose Up
CREATE TABLE root (
  id         INTEGER PRIMARY KEY,
  path       TEXT NOT NULL UNIQUE,
  scanned_at TEXT NOT NULL
);

CREATE TABLE local_file (
  id          INTEGER PRIMARY KEY,
  root_id     INTEGER NOT NULL REFERENCES root(id) ON DELETE CASCADE,
  path        TEXT NOT NULL UNIQUE,
  size        INTEGER NOT NULL,
  mtime_ns    INTEGER NOT NULL,
  kind        TEXT NOT NULL CHECK (kind IN ('photo', 'video')),
  taken       TEXT,               -- 'YYYY-MM-DDTHH:MM:SS', NULL when absent
  subsec      TEXT,
  duration_ms INTEGER,
  width       INTEGER,
  height      INTEGER,
  make        TEXT,
  model       TEXT
);

CREATE INDEX local_file_kind_taken ON local_file (kind, taken);
