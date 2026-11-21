package cli

import (
	"context"

	"github.com/car12o/gpaudit/index"
)

// openIndex opens the database that the --db flag, the config file or the
// default location names, creating it only where a new one may be created.
func (a *app) openIndex(ctx context.Context) (*index.DB, error) {
	loc, err := a.env.Config.Location(a.flags.db)
	if err != nil {
		return nil, err
	}
	exists, err := loc.Prepare()
	if err != nil {
		return nil, err
	}
	if exists {
		return index.Open(ctx, loc.Path)
	}
	return index.Create(ctx, loc.Path)
}
