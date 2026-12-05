package app

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/scoutbin/explore/internal/cache"
	"github.com/scoutbin/explore/internal/output"
	"github.com/scoutbin/explore/internal/text"
	"github.com/scoutbin/explore/internal/walk"
	"github.com/scoutbin/spine/cli"
	"github.com/scoutbin/syntax/engine"
	"github.com/scoutbin/syntax/symbols"
)

type cacheInfo struct {
	Path    string `json:"path"`
	Bytes   int64  `json:"bytes"`
	Limit   int64  `json:"limit"`
	Modules int    `json:"modules"`
	Files   int    `json:"files"`
	Secure  bool   `json:"secure"`
}

type cacheCleared struct {
	Path  string `json:"path"`
	Freed int64  `json:"freed"`
}

type cacheBuilt struct {
	Root string `json:"root"`
	// Files is the file set. Text are those of it without a grammar, which
	// are not parsed.
	Files  int `json:"files"`
	Text   int `json:"text"`
	Parsed int `json:"parsed"`
	Cached int `json:"cached"`
	// Skipped are the files of the walk and the parse that could not be used.
	Skipped output.Skipped `json:"skipped"`
}

// cacheCommand runs cache info, cache clear or, without a subcommand, the
// build of the cache of a root. Info and clear report on the cache directory
// without creating it, and both exit 0 when it is absent: the report is the
// result, and an empty cache is not an error.
func (a *app) cacheCommand(c *cli.Context) error {
	dir := a.deps.CacheDir
	if dir == "" {
		return errors.New("no cache directory is available for this user")
	}
	sub := ""
	if args := c.Args(); len(args) > 0 {
		sub = args[0]
	}
	if sub != "" && c.String("root") != "" {
		return usage("--root applies only to building the cache")
	}
	var result any
	var lines string
	switch sub {
	case "":
		built, err := a.cacheBuild(c)
		if err != nil {
			return err
		}
		result, lines = built, built.lines()
	case "info":
		st, err := cache.Inspect(dir)
		if err != nil {
			return err
		}
		result = cacheInfo{dir, st.Bytes, cache.DefaultMaxBytes, st.Modules, st.Files, st.Secure}
		lines = fmt.Sprintf("path: %s\nsize: %d bytes of %d\nmodules: %d\nfiles: %d\nsecure: %s\n",
			text.Escape(dir), st.Bytes, cache.DefaultMaxBytes, st.Modules, st.Files, yesNo(st.Secure))
	case "clear":
		clearing := a.reporter(clearingLine)
		freed, err := cache.Clear(dir, clearing.Report)
		clearing.Finish()
		if err != nil {
			return fmt.Errorf("%s: %w", dir, err)
		}
		result = cacheCleared{dir, freed}
		lines = fmt.Sprintf("path: %s\nfreed: %d bytes\n", text.Escape(dir), freed)
	default:
		return usage("unknown cache command %q, use info or clear", sub)
	}
	out := []byte(lines)
	if c.Bool("json") {
		var err error
		if out, err = output.Report("cache", output.Input{Flags: map[string]any{}}, result); err != nil {
			return err
		}
	}
	_, err := a.env.Stdout.Write(out)
	return err
}

// cacheBuild parses every file of the root that a cached command would parse,
// so that the next call finds them in the cache.
func (a *app) cacheBuild(c *cli.Context) (cacheBuilt, error) {
	s, err := a.open(options{root: c.String("root")})
	if err != nil {
		return cacheBuilt{}, err
	}
	defer s.Close()
	if s.cache == nil {
		return cacheBuilt{}, fmt.Errorf("the cache at %s cannot be used", a.deps.CacheDir)
	}
	set, err := s.searchSet(nil, filters{})
	if err != nil {
		return cacheBuilt{}, err
	}
	var grammar []walk.File
	for _, f := range set.files {
		if f.Lang != "" {
			grammar = append(grammar, f)
		}
	}
	ctx := context.Background()
	eng := engine.New(ctx, s.compiled)
	defer eng.Close(ctx)
	stored, dropped, failed, err := parseEach(ctx, s, eng, grammar, func(walk.File, *symbols.File) bool { return true })
	if err != nil {
		return cacheBuilt{}, err
	}
	set.skip(dropped, failed, false)
	parsed := int(s.extracted.Load())
	usable := 0
	for _, ok := range stored {
		if ok {
			usable++
		}
	}
	return cacheBuilt{
		Root:    s.root.Dir,
		Files:   len(set.files) - dropped.Size - dropped.LongLines - dropped.Encoding - dropped.Gone,
		Text:    len(set.files) - len(grammar),
		Parsed:  parsed,
		Cached:  usable - parsed,
		Skipped: set.cov.Skipped,
	}, nil
}

func (b cacheBuilt) lines() string {
	skipped := b.Skipped.Size + b.Skipped.LongLines + b.Skipped.Encoding + b.Skipped.Parse
	line := fmt.Sprintf("root: %s\nfiles: %d\ntext: %d\nparsed: %d\ncached: %d\nskipped: %d", text.Escape(b.Root), b.Files, b.Text, b.Parsed, b.Cached, skipped)
	if skipped > 0 {
		var why []string
		for _, r := range []struct {
			name string
			n    int
		}{{"size", b.Skipped.Size}, {"long-lines", b.Skipped.LongLines}, {"encoding", b.Skipped.Encoding}, {"parse", b.Skipped.Parse}} {
			if r.n > 0 {
				why = append(why, fmt.Sprintf("%s %d", r.name, r.n))
			}
		}
		line += " (" + strings.Join(why, ", ") + ")"
	}
	return line + "\n"
}

func yesNo(v bool) string {
	if v {
		return "yes"
	}
	return "no"
}
