package scan_test

import (
	"context"
	"slices"
	"testing"

	"github.com/scoutbin/explore/internal/lex"
	"github.com/scoutbin/explore/internal/scan"
	"github.com/scoutbin/explore/internal/walk"
)

func TestTermsCandidatesHoldRunTogetherWords(t *testing.T) {
	testcases := []struct {
		name  string
		query string
		want  []string
	}{
		{"any separator", "readfile", []string{"camel.go", "plain.go", "snake.go", "kebab.go"}},
		{"separate words are plain needles", "read file", []string{"apart.txt", "camel.go", "plain.go", "snake.go", "kebab.go"}},
		{"a word under three letters has no run together form", "rf", nil},
		{"no word, no extra candidate", "write", nil},
	}
	files := map[string]string{
		"camel.go":  "func ReadFile() {}\n",
		"plain.go":  "readfile\n",
		"snake.go":  "func read_file() {}\n",
		"kebab.go":  "read-file\n",
		"other.go":  "func Open() {}\n",
		"apart.txt": "read a file\n",
	}
	fsys, walked, _ := repo(t, files)
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			q, err := lex.Parse(tc.query)
			if err != nil {
				t.Fatal(err)
			}
			got, _, err := scan.Inspect(context.Background(), fsys, walked, scan.Terms(q), func(walk.File, []byte) struct{} { return struct{}{} })
			if err != nil {
				t.Fatal(err)
			}
			var paths []string
			for _, f := range got {
				paths = append(paths, f.File.Path)
			}
			slices.Sort(paths)
			slices.Sort(tc.want)
			if !slices.Equal(paths, tc.want) {
				t.Fatalf("candidates %v, want %v", paths, tc.want)
			}
		})
	}
}
