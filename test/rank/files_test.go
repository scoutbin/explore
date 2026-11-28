package rank_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/scoutbin/explore/internal/rank"
	"github.com/scoutbin/explore/internal/walk"
)

func filesOf(paths ...string) []walk.File {
	out := make([]walk.File, len(paths))
	for i, p := range paths {
		out[i] = walk.File{Path: p}
		if strings.HasSuffix(p, ".go") {
			out[i].Lang = "go"
		}
	}
	return out
}

func rankedPaths(rs []rank.Result) []string {
	out := make([]string, len(rs))
	for i, r := range rs {
		out[i] = r.Path
	}
	return out
}

func TestFiles(t *testing.T) {
	testcases := []struct {
		name  string
		query string
		opts  rank.Options
		paths []string
		want  []string
	}{
		{
			"a whole token ranks above a longer prefix match, whatever the length",
			"cache",
			rank.Options{},
			[]string{"c/cached.go", "internal/cache.go"},
			[]string{"internal/cache.go", "c/cached.go"},
		},
		{
			"a match of every term ranks above a match of one",
			"user session",
			rank.Options{},
			[]string{"session.go", "internal/auth/user_session.go", "users/user.go"},
			[]string{"internal/auth/user_session.go", "session.go", "users/user.go"},
		},
		{
			"a file name ranks above a directory, even when the path is longer",
			"route",
			rank.Options{},
			[]string{"route/handler.go", "internal/route.go"},
			[]string{"internal/route.go", "route/handler.go"},
		},
		{
			"a test ranks below source with the same match, even when the path is shorter",
			"store",
			rank.Options{},
			[]string{"store_test.go", "internal/store.go"},
			[]string{"internal/store.go", "store_test.go"},
		},
		{
			"a query for tests ranks them like source",
			"test",
			rank.Options{},
			[]string{"pkg/testing/long.go", "tests/z.go"},
			[]string{"tests/z.go", "pkg/testing/long.go"},
		},
		{
			"an include of tests ranks them like source",
			"store",
			rank.Options{Targeted: true},
			[]string{"internal/store.go", "store_test.go"},
			[]string{"store_test.go", "internal/store.go"},
		},
		{
			"the path breaks a tie of length",
			"x",
			rank.Options{},
			[]string{"b/x.go", "a/x.go"},
			[]string{"a/x.go", "b/x.go"},
		},
		{
			"stems match",
			"routing",
			rank.Options{},
			[]string{"router.go", "docs/notes.md"},
			[]string{"router.go"},
		},
		{
			"an exclusion rules out a path",
			"route -draft",
			rank.Options{},
			[]string{"route.go", "draft/route.go", "route_draft.go"},
			[]string{"route.go"},
		},
		{
			"filters narrow the files",
			"route lang:go path:internal/**",
			rank.Options{},
			[]string{"internal/route.go", "internal/route.md", "other/route.go"},
			[]string{"internal/route.go"},
		},
		{
			"the kind filter is not applied",
			"route kind:function",
			rank.Options{},
			[]string{"route.go"},
			[]string{"route.go"},
		},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			got := rankedPaths(rank.Files(query(t, tc.query), filesOf(tc.paths...), tc.opts))
			if !slices.Equal(got, tc.want) {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestFilesOrderIsIndependentOfInputOrder(t *testing.T) {
	paths := []string{"a/route.go", "route/a.go", "route_test.go", "docs/routes.md", "b/route.go", "x/y/route.md"}
	q := query(t, "route")
	want := rankedPaths(rank.Files(q, filesOf(paths...), rank.Options{}))
	for range 5 {
		shuffled := slices.Clone(paths)
		slices.Reverse(shuffled)
		shuffled = append(shuffled[3:], shuffled[:3]...)
		if got := rankedPaths(rank.Files(q, filesOf(shuffled...), rank.Options{})); !slices.Equal(got, want) {
			t.Fatalf("got %q, want %q", got, want)
		}
	}
}
