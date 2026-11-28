package app

import (
	"context"
	"slices"
	"strings"

	"github.com/scoutbin/explore/internal/output"
	"github.com/scoutbin/explore/internal/refs"
	"github.com/scoutbin/explore/internal/symbols"
	"github.com/scoutbin/spine"
	"github.com/scoutbin/spine/cli"
)

// globalFlags are the flags spine adds to every command, which a routed call
// passes on.
var globalFlags = []cli.Flag{
	{Name: "json", Kind: cli.KindBool},
	{Name: "no-color", Kind: cli.KindBool},
}

// Run executes args as explore. A call without a command name runs the
// command its arguments route to.
func Run(t spine.Tool, env spine.Env, deps Deps, args []string) int {
	a := &app{env: env, deps: deps}
	cmds := a.commands()
	return spine.RunWithDefault(t, env, args, a.routeCommand(cmds, slices.Contains(args, "--")), cmds...)
}

// routeCommand is the action of a call without a command name. It accepts the
// flags of every command it can route to. dashed is whether the command line
// has a "--", after which every token is a find query term.
func (a *app) routeCommand(cmds []*cli.Command, dashed bool) *cli.Command {
	var routable []*cli.Command
	var flags []cli.Flag
	for _, cmd := range cmds {
		if cmd.Name == "show" || cmd.Name == "cache" || cmd.Name == "similar" {
			continue
		}
		routable = append(routable, cmd)
		for _, f := range cmd.Flags {
			if !slices.ContainsFunc(flags, func(g cli.Flag) bool { return g.Name == f.Name }) {
				// Which default applies depends on the command, so an unset flag stays empty.
				f.Default = ""
				flags = append(flags, f)
			}
		}
	}
	return &cli.Command{
		Flags: flags,
		Args:  []cli.Arg{{Name: "arg", Variadic: true, Help: "A path, path#Symbol, path:line or find query when no command is named"}},
		Run: func(c *cli.Context) error {
			return a.finish(c, a.route(c, routable, flags, dashed))
		},
	}
}

// route runs the command the arguments of c route to, as if it had been named.
func (a *app) route(c *cli.Context, cmds []*cli.Command, flags []cli.Flag, dashed bool) error {
	name, args, err := a.target(c, dashed)
	if err != nil {
		return err
	}
	cmd := cmds[slices.IndexFunc(cmds, func(g *cli.Command) bool { return g.Name == name })]
	argv := []string{name}
	for _, f := range globalFlags {
		argv = append(argv, given(c, f)...)
	}
	for _, f := range flags {
		set := given(c, f)
		if len(set) > 0 && !slices.ContainsFunc(cmd.Flags, func(g cli.Flag) bool { return g.Name == f.Name }) {
			return usage("--%s does not apply to %s, the command this call runs", f.Name, name)
		}
		argv = append(argv, set...)
	}
	// Parsing the explicit command line gives the routed command the exact
	// values, defaults and checks of a call that names it.
	explicit := &cli.Root{Command: cli.Command{Name: "explore"}, Globals: globalFlags, Commands: cmds}
	ctx, err := explicit.Parse(append(append(argv, "--"), args...), a.env.LookupEnv)
	if err != nil {
		return usage("%v", err)
	}
	return cmd.Run(ctx)
}

// given returns the command line words that set f in c, none when f is not set.
func given(c *cli.Context, f cli.Flag) []string {
	switch f.Kind {
	case cli.KindBool:
		if c.Bool(f.Name) {
			return []string{"--" + f.Name}
		}
	case cli.KindString:
		if v := c.String(f.Name); v != "" {
			return []string{"--" + f.Name + "=" + v}
		}
	default:
		var words []string
		for _, v := range c.Strings(f.Name) {
			words = append(words, "--"+f.Name+"="+v)
		}
		return words
	}
	return nil
}

// target is the command the arguments of c route to and the positionals it
// gets.
func (a *app) target(c *cli.Context, dashed bool) (string, []string, error) {
	args := c.Args()
	switch {
	case len(args) == 0:
		return "map", nil, nil
	case len(args) > 1 || dashed || c.Bool("files"):
		return "find", []string{strings.Join(args, " ")}, nil
	}
	s, err := a.open(options{root: c.String("root"), noCache: c.Bool("no-cache")})
	if err != nil {
		return "", nil, err
	}
	defer s.Close()
	return a.targetOf(s, args[0])
}

// targetOf routes the one argument arg. An argument that names no path in the
// root, hidden paths included, is a find query.
func (a *app) targetOf(s *session, arg string) (string, []string, error) {
	if _, _, err := s.locate(arg); err == nil {
		return "outline", []string{arg}, nil
	}
	sel, err := s.parseSelector(arg)
	if err != nil {
		return "find", []string{arg}, nil
	}
	switch sel.kind {
	case selSymbol:
		return "refs", []string{sel.name}, nil
	case selLine:
		return a.lineTarget(s, sel)
	case selRange, selRegex:
		return "", nil, usage("%q is a range selector, use %s", arg, output.Command("show", arg))
	}
	return "find", []string{arg}, nil
}

// lineTarget routes a path:line selector to refs of the symbol at the line. A
// line without a symbol is reported on stderr and ends the call with exit 1.
func (a *app) lineTarget(s *session, sel selector) (string, []string, error) {
	r := newResolver(context.Background(), s, 0)
	defer r.close()
	b, why, err := r.resolve(sel)
	if err != nil {
		return "", nil, err
	}
	if b == nil {
		a.note("%s: %s", sel.raw, why)
		return "", nil, &cli.ExitError{Code: 1}
	}
	sym := symbolAt(b.src.syms, sel.start)
	if sym == nil {
		a.note("%s: no symbol on or around that line", sel.raw)
		return "", nil, &cli.ExitError{Code: 1}
	}
	return "refs", []string{refsName(sym)}, nil
}

// symbolAt is the innermost symbol that starts on line, otherwise the
// innermost symbol that holds it.
func symbolAt(syms []symbols.Symbol, line int) *symbols.Symbol {
	for _, startsHere := range []bool{true, false} {
		var best *symbols.Symbol
		for i := range syms {
			s := &syms[i]
			if s.StartLine > line || s.EndLine < line || startsHere && s.StartLine != line {
				continue
			}
			if best == nil || s.EndLine-s.StartLine < best.EndLine-best.StartLine {
				best = s
			}
		}
		if best != nil {
			return best
		}
	}
	return nil
}

// refsName is how refs names sym: Type.member for a member, as long as refs
// accepts that form.
func refsName(sym *symbols.Symbol) string {
	if sym.Container == "" {
		return sym.Name
	}
	qualified := sym.Container + "." + sym.Name
	if _, err := refs.ParseTarget(qualified); err != nil {
		return sym.Name
	}
	return qualified
}
