package app_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/scoutbin/explore/internal/app"
	"github.com/scoutbin/explore/internal/output"
	"github.com/scoutbin/explore/test/testutil"
	"github.com/scoutbin/spine"
	"github.com/scoutbin/spine/term"
)

const manifest = `{"name":"explore","repo":"scoutbin/explore","summary":"Codebase explore context","license":"Apache-2.0"}`

type result struct {
	code   int
	stdout string
	stderr string
}

// combined is stdout followed by stderr, which holds the footer of a text call.
func (r result) combined() string { return r.stdout + r.stderr }

// run calls explore with args from the directory dir, as a user would.
func run(t testing.TB, dir string, args ...string) result {
	t.Helper()
	return runWith(t, app.Deps{Getwd: func() (string, error) { return dir, nil }, Home: "/nonexistent-home"}, args...)
}

// runCached is run with a cache in cacheDir, for the build named build.
func runCached(t testing.TB, dir, cacheDir, build string, args ...string) result {
	t.Helper()
	return runWith(t, app.Deps{
		Getwd: func() (string, error) { return dir, nil }, Home: "/nonexistent-home",
		CacheDir: cacheDir, Build: build,
	}, args...)
}

func runWith(t testing.TB, deps app.Deps, args ...string) result {
	t.Helper()
	var stdout, stderr bytes.Buffer
	env := spine.Env{
		Stdout: &stdout,
		Stderr: &stderr,
		Detect: func(bool, bool) term.Mode { return term.Mode{} },
	}
	env.OnUsageError = app.OnUsageError(env)
	code := app.Run(spine.MustLoad([]byte(manifest)), env, deps, args)
	return result{code: code, stdout: stdout.String(), stderr: stderr.String()}
}

// files is a fixture repository: path to content.
type files map[string]string

const storeGo = `package a

// Store keeps sessions.
type Store struct {
	db string
}

func NewStore(db string) *Store {
	return &Store{db: db}
}

func (s *Store) Open() error {
	if s.db == "" {
		return nil
	}
	return nil
}

func (s *Store) close() {}
`

const helperGo = `package sub

const Limit = 3

func Helper() int { return Limit }
`

// fixture writes a repository with a git root, nested directories, a text
// file, a file with a syntax error and a directory that .exploreignore hides.
func fixture(t *testing.T, extra files) string {
	t.Helper()
	dir := t.TempDir()
	all := files{
		".git/HEAD":         "ref: refs/heads/main\n",
		".exploreignore":    "secret/\n",
		"a.go":              storeGo,
		"broken.go":         "package broken\n\nfunc Ok() {}\n\nfunc Bad( {\n",
		"notes.md":          "# Notes\n\nplain text\n",
		"sub/b.go":          helperGo,
		"sub/deep/c.go":     "package deep\n\nfunc Deep() {}\n",
		"secret/hidden.go":  "package secret\n\nfunc Hidden() {}\n",
		"secret/more/x.txt": "hidden text\n",
	}
	for p, c := range extra {
		all[p] = c
	}
	for p, c := range all {
		full := filepath.Join(dir, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func schema(t *testing.T) *testutil.Schema {
	t.Helper()
	data, err := os.ReadFile("../../schema/explore-1.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	s, err := testutil.CompileSchema(data)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// validate checks a JSON stdout against the published schema.
func validate(t *testing.T, s *testutil.Schema, stdout string) {
	t.Helper()
	if err := s.Validate([]byte(stdout)); err != nil {
		t.Fatalf("stdout does not validate: %v\n%s", err, stdout)
	}
}

// document is the part of a JSON document the tests read.
type document struct {
	Results []json.RawMessage `json:"results"`
	Omitted *struct {
		Count int      `json:"count"`
		Refs  []string `json:"refs"`
		Next  string   `json:"next"`
	} `json:"omitted"`
	Budget struct {
		Limit int `json:"limit"`
		Used  int `json:"used"`
	} `json:"budget"`
}

func parse(t *testing.T, stdout string) document {
	t.Helper()
	var d document
	if err := json.Unmarshal([]byte(stdout), &d); err != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", err, stdout)
	}
	return d
}

// withinBudget fails when stdout is more estimated tokens than the budget. The
// input and the next command of a JSON document echo the call and are not
// counted.
func withinBudget(t *testing.T, stdout string, budget int) {
	t.Helper()
	size := len(stdout)
	var echo struct {
		Input   json.RawMessage `json:"input"`
		Omitted *struct {
			Next json.RawMessage `json:"next"`
		} `json:"omitted"`
	}
	if json.Unmarshal([]byte(stdout), &echo) == nil && echo.Input != nil {
		size -= len(echo.Input)
		if echo.Omitted != nil {
			size -= len(echo.Omitted.Next)
		}
	}
	if got := output.Tokens(size); got > budget {
		t.Fatalf("output is %d tokens, budget is %d:\n%s", got, budget, stdout)
	}
}

// nextArgs splits a printed command into the arguments after explore, undoing
// the POSIX single quoting of its words.
func nextArgs(t *testing.T, cmd string) []string {
	t.Helper()
	var words []string
	var cur strings.Builder
	inWord, quoted := false, false
	for _, r := range cmd {
		switch {
		case r == '\'':
			quoted, inWord = !quoted, true
		case r == ' ' && !quoted:
			if inWord {
				words = append(words, cur.String())
				cur.Reset()
				inWord = false
			}
		default:
			cur.WriteRune(r)
			inWord = true
		}
	}
	if inWord {
		words = append(words, cur.String())
	}
	if len(words) < 2 || words[0] != "explore" || quoted {
		t.Fatalf("not an explore command: %q", cmd)
	}
	return words[1:]
}

// textNext returns the command of the omitted footer of a text output, or "".
func textNext(stdout string) string {
	lines := strings.Split(strings.TrimRight(stdout, "\n"), "\n")
	last := lines[len(lines)-1]
	if !strings.HasPrefix(last, "-- ") || !strings.Contains(last, " more: ") {
		return ""
	}
	_, cmd, _ := strings.Cut(last, ": ")
	return cmd
}
