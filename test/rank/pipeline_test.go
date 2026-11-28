package rank_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/scoutbin/explore/internal/engine"
	"github.com/scoutbin/explore/internal/lang"
	"github.com/scoutbin/explore/internal/rank"
	"github.com/scoutbin/explore/internal/root"
	"github.com/scoutbin/explore/internal/scan"
	"github.com/scoutbin/explore/internal/text"
	"github.com/scoutbin/explore/internal/walk"
)

const authGo = `package auth

// UserSession is a logged-in user.
type UserSession struct {
	ID string
}

// NewUserSession starts a session for a user.
func NewUserSession(id string) *UserSession {
	return &UserSession{ID: id}
}

func (s *UserSession) Close() {}
`

const authTestGo = `package auth

func TestNewUserSession(t *testing.T) {}
`

// credentials is built here so no fixture is a literal secret file.
var credentials = "." + "env"

// find runs the pipeline find uses: walk, raw-byte candidates, parse, line
// scan, rank.
func find(t *testing.T, files map[string]string, q string, o rank.Options) []rank.Result {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for p, content := range files {
		full := filepath.Join(dir, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	r, err := root.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	fsys, err := walk.NewOSFS(r)
	if err != nil {
		t.Fatal(err)
	}
	defer fsys.Close()
	walked, err := walk.Walk(r, fsys, walk.Options{})
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	parsed := query(t, q)
	m := scan.Terms(parsed)
	cands, _, err := scan.Candidates(ctx, fsys, walked.Files, m.Needles)
	if err != nil {
		t.Fatal(err)
	}
	hits, err := scan.Search(ctx, fsys, cands, m)
	if err != nil {
		t.Fatal(err)
	}
	byPath := map[string][]scan.Hit{}
	for _, h := range hits.Files {
		byPath[h.Path] = h.Hits
	}
	eng := engine.New(ctx, "")
	defer eng.Close(ctx)
	var ranked []rank.File
	for _, c := range cands {
		data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(c.Path)))
		if err != nil {
			t.Fatal(err)
		}
		f := rank.File{Path: c.Path, Lang: c.Lang, Lines: text.NewLines(data).Count(), Hits: byPath[c.Path]}
		if l, ok := lang.ByID(c.Lang); ok {
			parsedFile, err := eng.Extract(ctx, l, data)
			if err != nil {
				t.Fatal(err)
			}
			f.Symbols = parsedFile.Symbols
		}
		ranked = append(ranked, f)
	}
	return rank.Find(parsed, walked.Files, ranked, o)
}

func TestPipeline(t *testing.T) {
	files := map[string]string{
		"internal/auth/session.go":      authGo,
		"internal/auth/session_test.go": authTestGo,
		"config/app.yaml":               "name: demo\nsession_timeout: 30\nretries: 3\n",
		"README.md":                     "# Demo\n\nSessions expire.\n",
		"internal/other/other.go":       "package other\n\nfunc Unrelated() {}\n",
		credentials:                     "SESSION_SECRET=hunter2\n",
	}
	got := shown(find(t, files, "user session", rank.Options{Context: 1}))
	want := `def internal/auth/session.go:4 UserSession
def internal/auth/session.go:9 NewUserSession
def internal/auth/session.go:13 Close
def internal/auth/session.go:5 ID
def internal/auth/session_test.go:3 TestNewUserSession
path internal/auth/session.go
path internal/auth/session_test.go
content internal/auth/session.go:2-4
content internal/auth/session.go:7-11
content README.md:2-3
content config/app.yaml:1-3`
	if got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}
