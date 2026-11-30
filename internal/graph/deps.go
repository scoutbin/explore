package graph

import (
	"cmp"
	"slices"
	"strings"
)

// Dependency is a package from outside the file set and the number of
// packages of the set that import it.
type Dependency struct {
	Name     string
	Packages int
}

// Builtins that are not dependencies. Names are the top-level ones: a Python
// module such as os.path, or a Node module such as fs/promises, is named by its
// first element.
var (
	pythonStdlib = setOf(`abc aifc argparse array ast asynchat asyncio asyncore atexit audioop base64 bdb binascii bisect
builtins bz2 cProfile calendar cgi cgitb chunk cmath cmd code codecs codeop collections colorsys compileall concurrent
configparser contextlib contextvars copy copyreg crypt csv ctypes curses dataclasses datetime dbm decimal difflib dis
distutils doctest email encodings ensurepip enum errno faulthandler fcntl filecmp fileinput fnmatch fractions ftplib
functools gc genericpath getopt getpass gettext glob graphlib grp gzip hashlib heapq hmac html http idlelib imaplib
imghdr imp importlib inspect io ipaddress itertools json keyword lib2to3 linecache locale logging lzma mailbox mailcap
marshal math mimetypes mmap modulefinder msilib msvcrt multiprocessing netrc nis nntplib nt ntpath nturl2path numbers
opcode operator optparse os ossaudiodev pathlib pdb pickle pickletools pipes pkgutil platform plistlib poplib posix
posixpath pprint profile pstats pty pwd py_compile pyclbr pydoc pydoc_data pyexpat queue quopri random re readline
reprlib resource rlcompleter runpy sched secrets select selectors shelve shlex shutil signal site smtpd smtplib sndhdr
socket socketserver spwd sqlite3 sre_compile sre_constants sre_parse ssl stat statistics string stringprep struct
subprocess sunau symtable sys sysconfig syslog tabnanny tarfile telnetlib tempfile termios textwrap this threading
time timeit tkinter token tokenize tomllib trace traceback tracemalloc tty turtle turtledemo types typing unicodedata
unittest urllib uu uuid venv warnings wave weakref webbrowser winreg winsound wsgiref xdrlib xml xmlrpc zipapp zipfile
zipimport zlib zoneinfo`)
	nodeBuiltins = setOf(`assert async_hooks buffer child_process cluster console constants crypto dgram
diagnostics_channel dns domain events fs http http2 https inspector module net os path perf_hooks process punycode
querystring readline repl stream string_decoder sys timers tls trace_events tty url util v8 vm wasi worker_threads zlib`)
)

func setOf(words string) map[string]bool {
	set := map[string]bool{}
	for _, w := range strings.Fields(words) {
		set[w] = true
	}
	return set
}

// dependency names the package from outside the file set that an import of a
// file in lang refers to, or returns "" when it refers to the standard library,
// to something in the set, or to nothing that has a name.
func (x *index) dependency(lang, spec string) string {
	switch lang {
	case "go":
		first, _, _ := strings.Cut(spec, "/")
		if !strings.Contains(first, ".") {
			return ""
		}
		return x.goModule(spec)
	case "typescript", "javascript":
		if strings.HasPrefix(spec, "node:") {
			return ""
		}
		name, _, _ := strings.Cut(spec, "/")
		if strings.HasPrefix(spec, "@") {
			scope, rest, _ := strings.Cut(spec, "/")
			sub, _, _ := strings.Cut(rest, "/")
			if len(scope) < 2 || sub == "" {
				return ""
			}
			name = scope + "/" + sub
		}
		if name == "" || name != strings.ToLower(name) || strings.ContainsAny(name[:1], ".#~") || nodeBuiltins[name] {
			return ""
		}
		return name
	case "python":
		top, _, _ := strings.Cut(spec, ".")
		if top == "" || strings.HasPrefix(top, "_") || pythonStdlib[top] {
			return ""
		}
		return top
	}
	return ""
}

// goModule is the module of the import spec: the longest module that go.mod
// files require and that spec is in, or, for a module that none requires, its
// first three elements.
func (x *index) goModule(spec string) string {
	best := ""
	for _, m := range x.mods {
		for _, r := range m.Requires {
			if (spec == r || strings.HasPrefix(spec, r+"/")) && len(r) > len(best) {
				best = r
			}
		}
	}
	if best != "" {
		return best
	}
	segs := strings.SplitN(spec, "/", 4)
	return strings.Join(segs[:min(len(segs), 3)], "/")
}

// sortDependencies orders by most importing packages, then by name.
func sortDependencies(deps []Dependency) {
	slices.SortFunc(deps, func(a, b Dependency) int {
		return cmp.Or(cmp.Compare(b.Packages, a.Packages), strings.Compare(a.Name, b.Name))
	})
}
