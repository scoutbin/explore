package cache_test

import (
	"runtime/debug"
	"testing"
	"time"

	"github.com/scoutbin/explore/internal/cache"
)

type exeStat struct {
	size int64
	mod  time.Time
}

func TestIdentify(t *testing.T) {
	epoch := time.Unix(1_700_000_000, 0)
	baseExe := exeStat{size: 100, mod: epoch}
	mk := func(edit func(*debug.BuildInfo)) *debug.BuildInfo {
		info := &debug.BuildInfo{
			GoVersion: "go1.27.4",
			Main:      debug.Module{Path: "m", Version: "v1.0.0"},
			Deps: []*debug.Module{
				{Path: "a", Version: "v1", Sum: "h1:a"},
				{Path: "b", Version: "v2", Sum: "h1:b"},
			},
		}
		if edit != nil {
			edit(info)
		}
		return info
	}
	vcs := func(rev, modified string) func(*debug.BuildInfo) {
		return func(i *debug.BuildInfo) {
			i.Settings = []debug.BuildSetting{{Key: "vcs.revision", Value: rev}, {Key: "vcs.modified", Value: modified}}
		}
	}
	id := func(info *debug.BuildInfo, exe exeStat) string {
		return cache.Identify(info, func() (int64, time.Time) { return exe.size, exe.mod })
	}

	testcases := []struct {
		name       string
		a, b       *debug.BuildInfo
		exeA, exeB exeStat
		same       bool
	}{
		{"identical devel build", mk(nil), mk(nil), baseExe, baseExe, true},
		{"main version", mk(nil), mk(func(i *debug.BuildInfo) { i.Main.Version = "v1.1.0" }), baseExe, baseExe, false},
		{"dep version", mk(nil), mk(func(i *debug.BuildInfo) { i.Deps[0].Version = "v1.1" }), baseExe, baseExe, false},
		{"dep sum", mk(nil), mk(func(i *debug.BuildInfo) { i.Deps[1].Sum = "h1:x" }), baseExe, baseExe, false},
		{"dep replace target", mk(nil), mk(func(i *debug.BuildInfo) { i.Deps[0].Replace = &debug.Module{Path: "a", Version: "v9"} }), baseExe, baseExe, false},
		{"dep order", mk(nil), mk(func(i *debug.BuildInfo) { i.Deps[0], i.Deps[1] = i.Deps[1], i.Deps[0] }), baseExe, baseExe, true},
		{"go version", mk(nil), mk(func(i *debug.BuildInfo) { i.GoVersion = "go1.27.5" }), baseExe, baseExe, false},
		{"devel exe size", mk(nil), mk(nil), baseExe, exeStat{size: 101, mod: epoch}, false},
		{"devel exe mtime", mk(nil), mk(nil), baseExe, exeStat{size: 100, mod: epoch.Add(time.Second)}, false},
		{"dirty exe size", mk(vcs("abc", "true")), mk(vcs("abc", "true")), baseExe, exeStat{size: 101, mod: epoch}, false},
		{"dirty exe mtime", mk(vcs("abc", "true")), mk(vcs("abc", "true")), baseExe, exeStat{size: 100, mod: epoch.Add(time.Second)}, false},
		{"clean revision", mk(vcs("abc", "false")), mk(vcs("def", "false")), baseExe, baseExe, false},
		{"clean ignores exe", mk(vcs("abc", "false")), mk(vcs("abc", "false")), baseExe, exeStat{size: 5, mod: epoch.Add(time.Hour)}, true},
		{"clean vs dirty", mk(vcs("abc", "false")), mk(vcs("abc", "true")), baseExe, baseExe, false},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			got := id(tc.a, tc.exeA) == id(tc.b, tc.exeB)
			if got != tc.same {
				t.Errorf("keys equal = %v, want %v", got, tc.same)
			}
		})
	}
}
