package detect

import (
	"encoding/json"
	"path"
	"slices"
	"strings"

	"github.com/scoutbin/explore/internal/graph"
)

// Target is a file a manifest names as an entry point. The file is the first
// of Candidates that exists.
type Target struct {
	Reason     string
	Candidates []string
}

// Manifest is what a manifest declares. Module is nil when it declares no
// package that others import.
type Manifest struct {
	Module  *graph.Module
	Targets []Target
}

// Read returns what the manifest at p, whose text is data, declares. A file
// that is not valid, or that is not one of the manifests read here, declares
// nothing.
func Read(p string, data []byte) Manifest {
	dir := path.Dir(p)
	if dir == "." {
		dir = ""
	}
	switch path.Base(p) {
	case "go.mod":
		return readGoMod(dir, data)
	case "package.json":
		return readPackageJSON(dir, data)
	case "Cargo.toml":
		return readCargo(dir, data)
	case "pyproject.toml":
		return readPyproject(dir, data)
	}
	return Manifest{}
}

func readGoMod(dir string, data []byte) Manifest {
	var m *graph.Module
	inRequire := false
	for line := range strings.Lines(string(data)) {
		line, _, _ = strings.Cut(line, "//")
		line = strings.TrimSpace(line)
		if rest, ok := strings.CutPrefix(line, "module"); ok && rest != "" && rest[0] <= ' ' && m == nil {
			m = &graph.Module{Kind: "go", Name: strings.Trim(strings.TrimSpace(rest), "\"`"), Dir: dir}
			continue
		}
		if m == nil {
			continue
		}
		switch {
		case line == ")":
			inRequire = false
		case line == "require (":
			inRequire = true
		case inRequire || strings.HasPrefix(line, "require ") || strings.HasPrefix(line, "require\t"):
			if f := strings.Fields(strings.TrimPrefix(line, "require")); len(f) > 0 {
				m.Requires = append(m.Requires, strings.Trim(f[0], "\"`"))
			}
		}
	}
	if m == nil {
		return Manifest{}
	}
	return Manifest{Module: m}
}

func readPackageJSON(dir string, data []byte) Manifest {
	var pkg struct {
		Name string          `json:"name"`
		Main string          `json:"main"`
		Bin  json.RawMessage `json:"bin"`
	}
	if json.Unmarshal(data, &pkg) != nil {
		return Manifest{}
	}
	var m Manifest
	if pkg.Name != "" {
		m.Module = &graph.Module{Kind: "node", Name: pkg.Name, Dir: dir, Main: pkg.Main}
	}
	if pkg.Main != "" {
		m.Targets = append(m.Targets, Target{"package.json main", []string{path.Join(dir, pkg.Main)}})
	}
	var bins []string
	var single string
	var named map[string]string
	switch {
	case json.Unmarshal(pkg.Bin, &single) == nil && single != "":
		bins = []string{single}
	case json.Unmarshal(pkg.Bin, &named) == nil:
		for _, target := range named {
			bins = append(bins, target)
		}
		slices.Sort(bins)
	}
	for _, b := range bins {
		m.Targets = append(m.Targets, Target{"package.json bin", []string{path.Join(dir, b)}})
	}
	return m
}

func readCargo(dir string, data []byte) Manifest {
	var m Manifest
	for _, s := range tomlStrings(data) {
		switch {
		case s.table == "package" && s.name == "name":
			m.Module = &graph.Module{Kind: "rust", Name: strings.ReplaceAll(s.value, "-", "_"), Dir: dir}
		case s.table == "[bin]" && s.name == "path":
			m.Targets = append(m.Targets, Target{"Cargo.toml [[bin]]", []string{path.Join(dir, s.value)}})
		}
	}
	return m
}

func readPyproject(dir string, data []byte) Manifest {
	m := Manifest{Module: &graph.Module{Kind: "python", Dir: dir}}
	for _, s := range tomlStrings(data) {
		if s.table != "project.scripts" {
			continue
		}
		module, _, _ := strings.Cut(s.value, ":")
		base := strings.ReplaceAll(strings.TrimSpace(module), ".", "/")
		var candidates []string
		for _, root := range []string{"", "src"} {
			for _, suffix := range []string{".py", "/__init__.py"} {
				candidates = append(candidates, path.Join(dir, root, base)+suffix)
			}
		}
		m.Targets = append(m.Targets, Target{"pyproject.toml [project.scripts]", candidates})
	}
	return m
}

type tomlString struct {
	// table is the table header, with [[x]] written as [x].
	table, name, value string
}

// tomlStrings returns the single-line string values of a TOML document. It
// reads only what the manifests above need, table headers and name = "value"
// lines, and takes nothing else from the file.
func tomlStrings(data []byte) []tomlString {
	var out []tomlString
	table := ""
	for line := range strings.Lines(string(data)) {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "[["):
			head, _, _ := strings.Cut(line, "]]")
			table = "[" + strings.TrimSpace(strings.TrimPrefix(head, "[[")) + "]"
		case strings.HasPrefix(line, "["):
			head, _, _ := strings.Cut(line, "]")
			table = strings.TrimSpace(strings.TrimPrefix(head, "["))
		default:
			name, value, ok := strings.Cut(line, "=")
			value = strings.TrimSpace(value)
			if !ok || len(value) < 2 || (value[0] != '"' && value[0] != '\'') {
				continue
			}
			end := strings.IndexByte(value[1:], value[0])
			if end < 0 {
				continue
			}
			out = append(out, tomlString{table, strings.Trim(strings.TrimSpace(name), `"'`), value[1 : 1+end]})
		}
	}
	return out
}
