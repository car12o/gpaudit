package cli

import (
	"bufio"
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
// nothing changed. Without a terminal on standard input, approve fails
// rather than wait for an answer no one can give.
func (a *app) approve(yes approval, question string) (bool, error) {
	if yes.given {
		return true, nil
	}
	if !a.env.StdinTTY {
		return false, fmt.Errorf("%s standard input is not a terminal, so pass --yes to confirm", question)
	}
	a.errOut.Printf("%s [y/N] ", question)
	answer, err := bufio.NewReader(a.env.Stdin).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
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
