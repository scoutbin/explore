// Package app holds explore's commands.
package app

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/scoutbin/explore/internal/cache"
	"github.com/scoutbin/explore/internal/output"
	"github.com/scoutbin/explore/internal/root"
	"github.com/scoutbin/explore/internal/text"
	"github.com/scoutbin/spine"
	"github.com/scoutbin/spine/cli"
)

// Deps are the seams the commands run against.
type Deps struct {
	// Getwd returns the current directory, where root detection starts.
	Getwd func() (string, error)
	// Home is the user's home directory, which is never a detected root.
	Home string
	// CacheDir is the cache directory. Empty means no cache.
	CacheDir string
	// Build identifies the build of explore, so a new build reads no old cache entry.
	Build string
	// Now is the clock of the progress line. Nil means time.Now.
	Now func() time.Time
	// Walked runs after each directory walk and before the files are read, so
	// a test can change files in between. Nil means nothing runs.
	Walked func()
	// ParseTimeout is the time limit of one parse in the parallel pass. Zero
	// means engine.DefaultParseTimeout.
	ParseTimeout time.Duration
	// RetryTimeout is the time limit of the sequential retry of the parses that
	// hit ParseTimeout. Zero means retryTimeout.
	RetryTimeout time.Duration
}

// OSDeps returns the Deps of the real process.
func OSDeps() Deps {
	home, _ := os.UserHomeDir()
	dir, _ := cache.DefaultDir()
	return Deps{Getwd: os.Getwd, Home: home, CacheDir: dir, Build: cache.Build()}
}

type app struct {
	env  spine.Env
	deps Deps
}

func (a *app) commands() []*cli.Command {
	return []*cli.Command{
		{
			Name:    "map",
			Summary: "Show what a codebase is made of and where to start",
			Flags: slices.Concat(commonFlags(defaultMapBudget), filterFlags(), []cli.Flag{
				{Name: "depth", Kind: cli.KindString, Default: fmt.Sprint(defaultMapDepth), Help: "Directory levels shown"},
			}),
			Args: []cli.Arg{{Name: "path", Variadic: true, Help: "Files or directories to map, relative to the root"}},
			Run:  func(c *cli.Context) error { return a.finish(c, a.mapCommand(c)) },
		},
		{
			Name:    "find",
			Summary: "Find symbols, paths and content that match a query",
			Flags: slices.Concat(commonFlags(defaultFindBudget), filterFlags(), pagingFlags(defaultFindLimit), []cli.Flag{
				{Name: "text", Kind: cli.KindBool, Help: "Search content only, for the query as one literal string"},
				{Name: "regex", Kind: cli.KindBool, Help: "The query is an RE2 regular expression, which implies --text"},
				{Name: "files", Kind: cli.KindBool, Help: "Search file paths only, without reading any file"},
				{Name: "context", Kind: cli.KindString, Help: fmt.Sprintf("Lines around a hit with --text, %d by default", defaultFindContext)},
			}),
			Args: []cli.Arg{
				{Name: "query", Required: true, Help: "Words, \"phrases\", -excluded words and kind:, lang: and path: filters"},
				{Name: "path", Variadic: true, Help: "Files or directories to search, relative to the root"},
			},
			Run: func(c *cli.Context) error { return a.finish(c, a.find(c)) },
		},
		{
			Name:    "refs",
			Summary: "Find where a symbol is used",
			Flags:   slices.Concat(commonFlags(defaultRefsBudget), filterFlags(), pagingFlags(defaultRefsLimit)),
			Args: []cli.Arg{
				{Name: "symbol", Required: true, Help: "A name, or Type.member to name a member"},
				{Name: "path", Variadic: true, Help: "Files or directories to search, relative to the root"},
			},
			Run: func(c *cli.Context) error { return a.finish(c, a.refs(c)) },
		},
		{
			Name:    "similar",
			Summary: "Find functions with the same code structure, whatever their names",
			Flags: slices.Concat(commonFlags(defaultSimilarBudget), scopeFlags(), pagingFlags(defaultSimilarLimit), []cli.Flag{
				{Name: "lang", Kind: cli.KindString, Help: "Language of a code snippet query"},
			}),
			Args: []cli.Arg{
				{Name: "query", Required: true, Help: "A code snippet with --lang, or path#Symbol"},
				{Name: "path", Variadic: true, Help: "Files or directories to search, relative to the root"},
			},
			Run: func(c *cli.Context) error { return a.finish(c, a.similar(c)) },
		},
		{
			Name:    "show",
			Summary: "Show the lines a selector names, folded to fit the budget",
			Flags: append(commonFlags(defaultShowBudget),
				cli.Flag{Name: "context", Kind: cli.KindString, Default: "3", Help: "Lines around a path:line or path:/regex/ selector"}),
			Args: []cli.Arg{{Name: "selector", Required: true, Variadic: true, Help: "path, path:line, path:start-end, path:start+count, path:/regex/, path#Symbol or Symbol"}},
			Run:  func(c *cli.Context) error { return a.finish(c, a.show(c)) },
		},
		{
			Name:    "cache",
			Summary: "Build the cache of a root, show its size or clear it",
			Flags:   []cli.Flag{{Name: "root", Kind: cli.KindString, Help: "Root directory to build the cache for"}},
			Args:    []cli.Arg{{Name: "sub", Help: "info or clear. Without it the cache of the root is built"}},
			Run:     func(c *cli.Context) error { return a.finish(c, a.cacheCommand(c)) },
		},
		{
			Name:    "outline",
			Summary: "List the symbols of a file or directory",
			Flags: append(commonFlags(defaultOutlineBudget),
				cli.Flag{Name: "offset", Kind: cli.KindString, Default: "0", Help: "Skip the first n outline entries"},
				cli.Flag{Name: "depth", Kind: cli.KindString, Default: "1", Help: "Directory levels shown"}),
			Args: []cli.Arg{{Name: "path", Required: true, Help: "File or directory, relative to the root"}},
			Run:  func(c *cli.Context) error { return a.finish(c, a.outline(c)) },
		},
	}
}

func commonFlags(budget int) []cli.Flag {
	return []cli.Flag{
		{Name: "budget", Kind: cli.KindString, Help: fmt.Sprintf("Output cap in estimated tokens, %d by default", budget)},
		{Name: "all", Kind: cli.KindBool, Help: "No result limit and no budget. Not with --limit or --budget"},
		{Name: "root", Kind: cli.KindString, Help: "Root directory"},
		{Name: "no-cache", Kind: cli.KindBool, Help: "Neither read nor write the cache for this call"},
	}
}

// failure is an error that ends a call with exit code 2 and a message in the
// error document.
type failure struct {
	code string
	msg  string
	// missing marks "no such path", which a selector may recover from.
	missing bool
}

func (f *failure) Error() string { return f.msg }

func usage(format string, args ...any) error {
	return &failure{code: output.CodeUsage, msg: fmt.Sprintf(format, args...)}
}

// tooSmall is the usage error for a budget that cannot hold the output. It
// names the smallest budget at which fits holds, so that raising to it works.
func tooSmall(what string, budget int, fits func(budget int) bool) error {
	return usage("--budget %d is too small %s, it needs at least %d", budget, what, output.SmallestBudget(fits))
}

func noPath(arg string) error {
	return &failure{code: output.CodePath, msg: fmt.Sprintf("no such path: %q", arg), missing: true}
}

// finish turns a command's error into its exit code. A failure goes to stderr
// as one line, and to stdout as the error document with --json.
func (a *app) finish(c *cli.Context, err error) error {
	var exit *cli.ExitError
	var f *failure
	switch {
	case err == nil, errors.As(err, &exit):
		return err
	case errors.As(err, &f):
	case errors.Is(err, root.ErrNeedRoot):
		f = &failure{code: output.CodeRoot, msg: err.Error()}
	default:
		f = &failure{code: output.CodeInternal, msg: err.Error()}
	}
	a.report(f, c.Bool("json"))
	return &cli.ExitError{Code: 2}
}

// report writes a failure to stderr as one line, and to stdout as the error
// document with json.
func (a *app) report(f *failure, json bool) {
	fmt.Fprintf(a.env.Stderr, "error: %s\n", text.Escape(f.msg))
	if json {
		a.env.Stdout.Write(output.ErrorDocument(f.code, f.msg))
	}
}

// OnUsageError returns the handler for Env.OnUsageError, which reports
// command line errors that arise before a command runs like any other usage
// error of explore.
func OnUsageError(env spine.Env) func(*cli.UsageError, bool) {
	a := &app{env: env}
	return func(err *cli.UsageError, json bool) {
		a.report(&failure{code: output.CodeUsage, msg: err.Msg}, json)
	}
}

// writeText writes the results of a text call to stdout and then its footer to
// stderr, so that a program reading stdout gets results only.
func (a *app) writeText(body, footer string) error {
	if _, err := io.WriteString(a.env.Stdout, body); err != nil {
		return err
	}
	io.WriteString(a.env.Stderr, footer)
	return nil
}

// note writes an advisory line to stderr.
func (a *app) note(format string, args ...any) {
	fmt.Fprintf(a.env.Stderr, "%s\n", text.Escape(fmt.Sprintf(format, args...)))
}

// openRoot resolves the root from --root or the current directory.
func (a *app) openRoot(arg string) (root.Root, error) {
	wd, err := a.deps.Getwd()
	if err != nil {
		return root.Root{}, err
	}
	var r root.Root
	switch {
	case arg == "":
		r, err = root.Detect(wd, a.deps.Home)
	case filepath.IsAbs(arg):
		r, err = root.Open(arg)
	default:
		r, err = root.Open(filepath.Join(wd, arg))
	}
	if err != nil && !errors.Is(err, root.ErrNeedRoot) {
		return root.Root{}, &failure{code: output.CodeRoot, msg: err.Error()}
	}
	return r, err
}
