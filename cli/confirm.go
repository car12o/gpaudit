package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/car12o/gpaudit/render"
)

// approval is the --yes flag of a destructive command.
type approval struct {
	given bool
}

// approve reports whether the user approves question: at once when the --yes
// flag was given, otherwise by asking on the terminal. A refusal prints that
// nothing changed. approve fails rather than wait for an answer no one can
// give: when standard input or standard error, where the question goes, is
// not a terminal, and when ctx ends before the answer arrives.
func (a *app) approve(ctx context.Context, yes approval, question string) (bool, error) {
	if yes.given {
		return true, nil
	}
	if !a.env.StdinTTY || !a.env.StderrTerm.IsTTY {
		return false, fmt.Errorf("%s there is no terminal to ask on, so pass --yes to confirm", question)
	}
	a.errOut.Printf("%s [y/N] ", question)
	answer, err := readLine(ctx, a.env.Stdin)
	if err != nil {
		a.errOut.Println()
		return false, err
	}
	switch strings.ToLower(strings.TrimSpace(answer)) {
	case "y", "yes":
		return true, nil
	default:
		a.out.Println(render.Muted.Render("Nothing changed."))
		return false, nil
	}
}

// readLine returns the next line of r, or what is left of r when it ends
// first. It gives up when ctx ends. A read of a terminal cannot be
// interrupted, so the goroutine that reads then lives until a line arrives or
// the process exits, which a command that gives up does right away.
func readLine(ctx context.Context, r io.Reader) (string, error) {
	type result struct {
		line string
		err  error
	}
	done := make(chan result, 1)
	go func() {
		line, err := bufio.NewReader(r).ReadString('\n')
		done <- result{line: line, err: err}
	}()
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case res := <-done:
		if res.err != nil && !errors.Is(res.err, io.EOF) {
			return "", res.err
		}
		return res.line, nil
	}
}
