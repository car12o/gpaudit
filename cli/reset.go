package cli

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/car12o/gpaudit/index"
	"github.com/car12o/gpaudit/render"
)

func (a *app) resetCommand() *cobra.Command {
	var yes approval
	cmd := &cobra.Command{
		Use:   "reset",
		Short: "Replace the database with an empty one",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return a.reset(cmd.Context(), yes)
		},
	}
	cmd.Flags().BoolVar(&yes.given, "yes", false, "do not ask for confirmation")
	return cmd
}

// reset replaces the database with an empty one without opening the old one,
// so it also works on a database newer than this binary. Nothing is created
// or removed before the user approves, and the old database stays until the
// new one is ready.
func (a *app) reset(ctx context.Context, yes approval) error {
	loc, err := a.location()
	if err != nil {
		return err
	}
	if _, err := loc.Find(); err != nil {
		return err
	}
	question := fmt.Sprintf("Replace the database at %s with an empty one? Its imports are lost, and cannot be rebuilt once their exports are deleted.",
		render.Path(loc.Path))
	if ok, err := a.approve(ctx, yes, question); !ok || err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := loc.CreateDir(); err != nil {
		return err
	}
	if err := index.Reset(ctx, loc.Path); err != nil {
		return err
	}
	a.out.Println(render.Good.Render("Reset") + " the database at " + render.Info.Render(render.Path(loc.Path)))
	a.out.Println(render.Hint("gpaudit scan DIR..."))
	return nil
}
