package cli

import (
	"context"
	"errors"
	"strconv"

	"github.com/spf13/cobra"

	"github.com/car12o/gpaudit/index"
)

// withCompletionDB calls read with the database opened for reading only, and
// returns what it returns. A completion runs on a key press, so it never
// creates or migrates a database: when the database is missing, at another
// schema or unreadable, withCompletionDB offers nothing.
func (a *app) withCompletionDB(ctx context.Context, read func(*index.DB) ([]cobra.Completion, error)) []cobra.Completion {
	loc, err := a.location()
	if err != nil {
		return nil
	}
	db, err := index.OpenReadOnly(ctx, loc.Path)
	if err != nil {
		return nil
	}
	completions, err := read(db)
	if err = errors.Join(err, db.Close()); err != nil {
		return nil
	}
	return completions
}

// completeRoots completes a registered root.
func (a *app) completeRoots(cmd *cobra.Command, _ []string, _ string) ([]cobra.Completion, cobra.ShellCompDirective) {
	roots := a.withCompletionDB(cmd.Context(), func(db *index.DB) ([]cobra.Completion, error) {
		return db.RootPaths(cmd.Context())
	})
	return roots, cobra.ShellCompDirectiveNoFileComp
}

// completeRootArg completes the DIR argument of db forget root.
func (a *app) completeRootArg(cmd *cobra.Command, args []string, toComplete string) ([]cobra.Completion, cobra.ShellCompDirective) {
	if len(args) > 0 {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	return a.completeRoots(cmd, args, toComplete)
}

// completeImports completes the ID argument of db forget import, describing
// each import by its source and coverage.
func (a *app) completeImports(cmd *cobra.Command, args []string, _ string) ([]cobra.Completion, cobra.ShellCompDirective) {
	if len(args) > 0 {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	ids := a.withCompletionDB(cmd.Context(), func(db *index.DB) ([]cobra.Completion, error) {
		imports, err := db.Imports(cmd.Context())
		if err != nil {
			return nil, err
		}
		ids := make([]cobra.Completion, len(imports))
		for i, imp := range imports {
			ids[i] = cobra.CompletionWithDesc(strconv.FormatInt(imp.ID, 10), imp.Source+" ("+ranges(imp.Covered)+")")
		}
		return ids, nil
	})
	return ids, cobra.ShellCompDirectiveNoFileComp
}
