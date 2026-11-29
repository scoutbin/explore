package app

import (
	"errors"
	"fmt"

	"github.com/scoutbin/explore/internal/cache"
	"github.com/scoutbin/explore/internal/output"
	"github.com/scoutbin/explore/internal/text"
	"github.com/scoutbin/spine/cli"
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

// cacheCommand runs cache info or cache clear. Both report on the cache
// directory without creating it, and both exit 0 when it is absent: the report
// is the result, and an empty cache is not an error.
func (a *app) cacheCommand(c *cli.Context) error {
	dir := a.deps.CacheDir
	if dir == "" {
		return errors.New("no cache directory is available for this user")
	}
	var result any
	var lines string
	switch sub := c.Args()[0]; sub {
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

func yesNo(v bool) string {
	if v {
		return "yes"
	}
	return "no"
}
