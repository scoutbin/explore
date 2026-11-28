package app

import (
	"strconv"

	"github.com/scoutbin/explore/internal/output"
	"github.com/scoutbin/spine/cli"
)

const (
	defaultOutlineBudget = 1500
	defaultShowBudget    = 2000
)

// options are the flags every command shares.
type options struct {
	json          bool
	budget        int
	defaultBudget int
	root          string
	noCache       bool
}

func commonOptions(c *cli.Context, defaultBudget int) (options, error) {
	budget, err := intFlag(c, "budget", output.MinBudget)
	if err != nil {
		return options{}, err
	}
	return options{
		json:          c.Bool("json"),
		budget:        budget,
		defaultBudget: defaultBudget,
		root:          c.String("root"),
		noCache:       c.Bool("no-cache"),
	}, nil
}

// flags is the effective value of every flag for the JSON input. root and
// no-cache are listed only when set, which keeps the smallest document inside
// the smallest budget.
func (o options) flags(extra map[string]any) map[string]any {
	m := map[string]any{"budget": o.budget}
	for k, v := range extra {
		m[k] = v
	}
	if o.root != "" {
		m["root"] = o.root
	}
	if o.noCache {
		m["no-cache"] = true
	}
	return m
}

// carry lists the flags a printed command repeats: the budget when it differs
// from the default, the root, and the output format.
func (o options) carry(budget int) []string {
	var args []string
	if budget != o.defaultBudget {
		args = append(args, "--budget", strconv.Itoa(budget))
	}
	if o.root != "" {
		args = append(args, "--root", o.root)
	}
	if o.noCache {
		args = append(args, "--no-cache")
	}
	if o.json {
		args = append(args, "--json")
	}
	return args
}

// intFlag parses a string flag as a whole number of at least min.
func intFlag(c *cli.Context, name string, min int) (int, error) {
	n, err := strconv.Atoi(c.String(name))
	if err != nil || n < min {
		return 0, usage("--%s must be a whole number of at least %d, got %q", name, min, c.String(name))
	}
	return n, nil
}
