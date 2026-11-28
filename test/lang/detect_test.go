package lang_test

import (
	"testing"

	"github.com/scoutbin/explore/internal/lang"
)

func TestDetect(t *testing.T) {
	testcases := []struct {
		name string
		file string
		head string
		want string // empty means no built-in language
	}{
		{"go", "main.go", "", "go"},
		{"typescript", "a.ts", "", "typescript"},
		{"typescript esm", "a.mts", "", "typescript"},
		{"typescript cjs", "a.cts", "", "typescript"},
		{"javascript", "a.js", "", "javascript"},
		{"javascript esm", "a.mjs", "", "javascript"},
		{"javascript cjs", "a.cjs", "", "javascript"},
		{"jsx", "a.jsx", "", "javascript"},
		{"python", "a.py", "", "python"},
		{"python stub", "a.pyi", "", "python"},
		{"rust", "a.rs", "", "rust"},
		{"java", "A.java", "", "java"},
		{"csharp", "A.cs", "", "csharp"},
		{"shell", "a.sh", "", "bash"},
		{"bash", "a.bash", "", "bash"},
		{"nested path", "dir/sub.d/a.go", "", "go"},
		{"last extension wins", "a.test.go", "", "go"},

		{"upper case extension", "a.GO", "", ""},
		{"mixed case extension", "a.Py", "", ""},
		{"tsx", "a.tsx", "", ""},
		{"c", "a.c", "", ""},
		{"cpp", "a.cpp", "", ""},
		{"no extension, no shebang", "Makefile", "all:\n", ""},
		{"dotfile is an extension", ".bashrc", "#!/bin/bash\n", ""},
		{"dot in directory only", "v1.2/run", "#!/bin/sh\n", "bash"},

		{"env python3", "run", "#!/usr/bin/env python3\nprint()\n", "python"},
		{"env python", "run", "#!/usr/bin/env python\n", "python"},
		{"direct python3", "run", "#!/usr/bin/python3\n", "python"},
		{"sh", "run", "#!/bin/sh\n", "bash"},
		{"env bash", "run", "#!/usr/bin/env bash\n", "bash"},
		{"space after shebang marker", "run", "#! /bin/bash\n", "bash"},
		{"interpreter flags", "run", "#!/bin/bash -e\n", "bash"},
		{"crlf line ending", "run", "#!/bin/sh\r\necho\r\n", "bash"},
		{"env with split-string flag is literal", "run", "#!/usr/bin/env -S bash -e\n", ""},
		{"versioned interpreter", "run", "#!/usr/bin/python3.12\n", ""},
		{"other interpreter", "run", "#!/usr/bin/perl\n", ""},
		{"env without interpreter", "run", "#!/usr/bin/env\n", ""},
		{"empty shebang", "run", "#!\n", ""},
		{"shebang only on a later line", "run", "\n#!/bin/sh\n", ""},
		{"interpreter name in an argument", "run", "#!/bin/foo python\n", ""},
		{"extension ignores shebang", "a.txt", "#!/bin/sh\n", ""},
		{"extension beats shebang", "a.go", "#!/usr/bin/env python3\n", "go"},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := lang.Detect(tc.file, []byte(tc.head))
			if ok != (tc.want != "") || got.ID != tc.want {
				t.Fatalf("Detect(%q) = %q, %v; want %q", tc.file, got.ID, ok, tc.want)
			}
		})
	}
}

func TestBuiltinsOrderAndByID(t *testing.T) {
	want := []string{"go", "typescript", "javascript", "python", "rust", "java", "csharp", "bash"}
	builtins := lang.Builtins()
	if len(builtins) != len(want) {
		t.Fatalf("got %d languages, want %d", len(builtins), len(want))
	}
	for i, l := range builtins {
		if l.ID != want[i] {
			t.Errorf("builtins[%d] = %q, want %q", i, l.ID, want[i])
		}
		got, ok := lang.ByID(want[i])
		if !ok || got.ID != want[i] || got.Symbol != l.Symbol {
			t.Errorf("ByID(%q) = %q, %v", want[i], got.ID, ok)
		}
	}
	if _, ok := lang.ByID("text"); ok {
		t.Error("ByID(text) matched")
	}
}
