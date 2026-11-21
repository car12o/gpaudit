package cli

import (
	"context"

	"github.com/car12o/gpaudit/config"
	"github.com/car12o/gpaudit/index"
)

// openIndex opens the database that the --db flag, the config file or the
// default location names, creating it only where a new one may be created,
// and returns it with its location.
func (a *app) openIndex(ctx context.Context) (*index.DB, config.Location, error) {
	loc, err := a.env.Config.Location(a.flags.db)
	if err != nil {
		return nil, config.Location{}, err
	}
	exists, err := loc.Prepare()
	if err != nil {
		return nil, config.Location{}, err
	}
	open := index.Create
	if exists {
		open = index.Open
	}
	db, err := open(ctx, loc.Path)
	return db, loc, err
}
