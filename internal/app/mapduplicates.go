package app

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	"github.com/scoutbin/explore/internal/detect"
	"github.com/scoutbin/explore/internal/output"
	"github.com/scoutbin/explore/internal/symbols"
	"github.com/scoutbin/explore/internal/text"
	"github.com/scoutbin/explore/internal/walk"
)

const (
	// minDuplicateSize is the fewest tokens a function body has to be listed as a
	// duplicate. Accessors and one-line wrappers are far below it and repeat by
	// design; a body of this size holds several statements.
	minDuplicateSize = 40
	// maxDuplicateGroups is the most groups named, and maxDuplicateRefs the most
	// functions named for each.
	maxDuplicateGroups = 3
	maxDuplicateRefs   = 3
)

type (
	// duplicateBody is a function whose body is large enough to count.
	duplicateBody struct {
		name  string
		line  int
		whole uint64
		size  int
	}
	mapDuplicateGroup struct {
		Copies int      `json:"copies"`
		Refs   []string `json:"refs"`
	}
	// mapDuplicates counts the groups of functions whose bodies have the same
	// structure, and names the largest groups.
	mapDuplicates struct {
		Groups    int                 `json:"groups"`
		Functions int                 `json:"functions"`
		Largest   []mapDuplicateGroup `json:"largest"`
	}
)

// duplicatesOf groups the functions of the files by the hash of their whole
// body, or returns nil when none repeats. Tests and files in auxiliary
// directories are left out.
func duplicatesOf(files []walk.File, facts []*fileFacts) *mapDuplicates {
	type key struct {
		lang  string
		whole uint64
		size  int
	}
	type member struct {
		path string
		line int
		name string
	}
	groups := map[key][]member{}
	for i, f := range files {
		if len(facts[i].bodies) == 0 || detect.IsTest(f.Path) || detect.IsAuxiliary(f.Path) {
			continue
		}
		for _, b := range facts[i].bodies {
			k := key{f.Lang, b.whole, b.size}
			groups[k] = append(groups[k], member{f.Path, b.line, b.name})
		}
	}
	type group struct {
		size    int
		members []member
	}
	var repeated []group
	d := &mapDuplicates{Largest: []mapDuplicateGroup{}}
	for k, ms := range groups {
		if len(ms) > 1 {
			repeated = append(repeated, group{k.size, ms})
			d.Groups++
			d.Functions += len(ms)
		}
	}
	if d.Groups == 0 {
		return nil
	}
	for _, g := range repeated {
		slices.SortFunc(g.members, func(a, b member) int { return cmp.Or(strings.Compare(a.path, b.path), cmp.Compare(a.line, b.line)) })
	}
	slices.SortFunc(repeated, func(a, b group) int {
		return cmp.Or(cmp.Compare(len(b.members), len(a.members)), cmp.Compare(b.size, a.size),
			strings.Compare(a.members[0].path, b.members[0].path), cmp.Compare(a.members[0].line, b.members[0].line))
	})
	for _, g := range repeated[:min(len(repeated), maxDuplicateGroups)] {
		out := mapDuplicateGroup{Copies: len(g.members)}
		for _, m := range g.members[:min(len(g.members), maxDuplicateRefs)] {
			out.Refs = append(out.Refs, m.path+"#"+m.name)
		}
		d.Largest = append(d.Largest, out)
	}
	return d
}

// lines is the text of the section.
func (d *mapDuplicates) lines() []string {
	out := []string{strconv.Itoa(d.Groups) + " " + output.Plural(d.Groups, "group") + ", " +
		strconv.Itoa(d.Functions) + " " + output.Plural(d.Functions, "function")}
	for _, g := range d.Largest {
		out = append(out, "largest: "+text.Escape(strings.Join(g.Refs, ", "))+" ("+strconv.Itoa(g.Copies)+" copies)")
	}
	return out
}

// qualified is the name of a function with its container, as a path#name ref
// takes it.
func qualified(s symbols.Symbol) string {
	if s.Container == "" {
		return s.Name
	}
	return s.Container + "." + s.Name
}
