package app

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/scoutbin/explore/internal/output"
	"github.com/scoutbin/explore/internal/walk"
	"github.com/scoutbin/spine/cli"
	"github.com/scoutbin/syntax/lang"
)

const (
	defaultMapBudget     = 1500
	defaultMapDepth      = 2
	defaultOutlineBudget = 1500
	defaultShowBudget    = 2000
	defaultFindBudget    = 1000
	defaultRefsBudget    = 1000
	defaultSimilarBudget = 1000
	defaultFindLimit     = 20
	defaultSimilarLimit  = 20
	defaultRefsLimit     = 50
	defaultFindContext   = 1
)

// options are the flags every command shares.
type options struct {
	json bool
	// all lifts the budget and the result limit, and budget is then 0.
	all           bool
	budget        int
	defaultBudget int
	root          string
	noCache       bool
}

func commonOptions(c *cli.Context, defaultBudget int) (options, error) {
	all, budget := c.Bool("all"), 0
	switch given := c.String("budget"); {
	case all && given != "":
		return options{}, usage("--all cannot be combined with --budget")
	case !all:
		if given == "" {
			given = strconv.Itoa(defaultBudget)
		}
		var err error
		if budget, err = parseInt("budget", given, output.MinBudget); err != nil {
			return options{}, err
		}
	}
	return options{
		json:          c.Bool("json"),
		all:           all,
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
	if o.all {
		m = map[string]any{"all": true}
	}
	maps.Copy(m, extra)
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
	if o.all {
		args = append(args, "--all")
	} else if budget != o.defaultBudget {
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

// intFlag parses a string flag as a whole number of at least minimum.
func intFlag(c *cli.Context, name string, minimum int) (int, error) {
	return parseInt(name, c.String(name), minimum)
}

func parseInt(name, value string, minimum int) (int, error) {
	n, err := strconv.Atoi(value)
	if err != nil || n < minimum {
		return 0, usage("--%s must be a whole number of at least %d, got %q", name, minimum, value)
	}
	return n, nil
}

// filters are the flags that narrow the file set of find and refs.
type filters struct {
	langs, include, exclude []string
}

func filterFlags() []cli.Flag {
	return append([]cli.Flag{
		{Name: "lang", Kind: cli.KindStrings, Help: "Only files of this language or text. Repeatable"},
	}, scopeFlags()...)
}

// scopeFlags are the filters that leave the language alone.
func scopeFlags() []cli.Flag {
	return []cli.Flag{
		{Name: "include", Kind: cli.KindStrings, Help: "Only files that match this .gitignore-style pattern. Repeatable"},
		{Name: "exclude", Kind: cli.KindStrings, Help: "Leave out files that match this .gitignore-style pattern. Repeatable"},
	}
}

func filtersOf(c *cli.Context) (filters, error) {
	f := filters{include: c.Strings("include"), exclude: c.Strings("exclude")}
	for _, name := range c.Strings("lang") {
		name = strings.ToLower(name)
		if _, ok := lang.ByID(name); !ok && name != textLang {
			return filters{}, usage("--lang names no language: %q", name)
		}
		f.langs = append(f.langs, name)
	}
	return f, nil
}

// textLang names the files without a language in --lang.
const textLang = "text"

func (f filters) walkOptions(scope []string) walk.Options {
	return walk.Options{Scope: scope, Include: f.include, Exclude: f.exclude}
}

// keep returns the files of the languages asked for, all when none were.
func (f filters) keep(files []walk.File) []walk.File {
	if len(f.langs) == 0 {
		return files
	}
	out := make([]walk.File, 0, len(files))
	for _, w := range files {
		id := w.Lang
		if id == "" {
			id = textLang
		}
		if slices.Contains(f.langs, id) {
			out = append(out, w)
		}
	}
	return out
}

// flags adds the filters that are set to the flags of the JSON input.
func (f filters) flags(m map[string]any) {
	for k, v := range map[string][]string{"lang": f.langs, "include": f.include, "exclude": f.exclude} {
		if len(v) > 0 {
			m[k] = v
		}
	}
}

// carry lists the filters a printed command repeats.
func (f filters) carry() []string {
	var args []string
	for _, p := range []struct {
		name   string
		values []string
	}{{"lang", f.langs}, {"include", f.include}, {"exclude", f.exclude}} {
		for _, v := range p.values {
			args = append(args, "--"+p.name, v)
		}
	}
	return args
}

// paging is the --limit and --offset of a call. With all there is no limit.
type paging struct {
	limit, offset int
	all           bool
}

func pagingFlags(limit int) []cli.Flag {
	return []cli.Flag{
		{Name: "limit", Kind: cli.KindString, Help: fmt.Sprintf("Most results to return, %d by default", limit)},
		{Name: "offset", Kind: cli.KindString, Default: "0", Help: "Skip the first n results"},
	}
}

func pagingOf(c *cli.Context, defaultLimit int) (paging, error) {
	all, limit := c.Bool("all"), 0
	switch given := c.String("limit"); {
	case all && given != "":
		return paging{}, usage("--all cannot be combined with --limit")
	case !all:
		if given == "" {
			given = strconv.Itoa(defaultLimit)
		}
		var err error
		if limit, err = parseInt("limit", given, 1); err != nil {
			return paging{}, err
		}
	}
	offset, err := intFlag(c, "offset", 0)
	return paging{limit, offset, all}, err
}

// take is how many of n results the page holds.
func (p paging) take(n int) int {
	if p.all {
		return n
	}
	return min(p.limit, n)
}

// flags is the paging in the flags of the JSON input.
func (p paging) flags() map[string]any {
	if p.all {
		return map[string]any{"offset": p.offset}
	}
	return map[string]any{"limit": p.limit, "offset": p.offset}
}

// carry lists the limit a continuation repeats, when it is not the default.
func (p paging) carry(defaultLimit int) []string {
	if p.all || p.limit == defaultLimit {
		return nil
	}
	return []string{"--limit", strconv.Itoa(p.limit)}
}
