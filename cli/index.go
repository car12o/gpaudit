package cli

import (
	"context"

	"github.com/car12o/gpaudit/config"
	"github.com/car12o/gpaudit/index"
)

// location returns where the database lives: the file --db names, else what
// the config file and the default say. Only the second reads the config file,
// so a broken one does not get in the way of --db.
func (a *app) location() (config.Location, error) {
	if a.flags.db != "" {
		return config.AtFlag(a.flags.db)
	}
	cfg, err := a.env.LoadConfig()
	if err != nil {
		return config.Location{}, err
	}
	return cfg.Location(), nil
}

// openIndex opens the database that the --db flag, the config file or the
// default location names, creating it only where a new one may be created,
// and returns it with its location.
func (a *app) openIndex(ctx context.Context) (*index.DB, config.Location, error) {
	loc, err := a.location()
	if err != nil {
		return nil, config.Location{}, err
	}
	exists, err := loc.Find()
	if err != nil {
		return nil, config.Location{}, err
	}
	if exists {
		db, err := index.Open(ctx, loc.Path)
		return db, loc, err
	}
	if err := loc.CreateDir(); err != nil {
		return nil, config.Location{}, err
	}
	db, err := index.Create(ctx, loc.Path)
	return db, loc, err
}
