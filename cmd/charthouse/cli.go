package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"

	"github.com/ravistakumar/charthouse/internal/clients"
	"github.com/ravistakumar/charthouse/internal/model"
	"github.com/ravistakumar/charthouse/internal/query"
	"github.com/ravistakumar/charthouse/internal/service"
	"github.com/ravistakumar/charthouse/internal/version"
)

const (
	exitOK       = 0
	exitFailure  = 1
	exitUsage    = 2
	exitFindings = 3
)

// errUsage marks an error as a usage error (exit 2).
type errUsage struct{ msg string }

func (e errUsage) Error() string { return e.msg }

func usagef(format string, a ...any) error { return errUsage{fmt.Sprintf(format, a...)} }

// exitError carries a non-default exit code with no message.
type exitError int

func (e exitError) Error() string { return fmt.Sprintf("exit %d", int(e)) }

type command struct {
	name, args, help string
	run              func(c *cli, args []string) error
}

var commands []command

func init() {
	commands = []command{
		{"index", "[--out FILE]", "Build the index and write it to the cache (or FILE)", cmdIndex},
		{"status", "", "Show the index's head, counts and location", cmdStatus},
		{"context", "PATH...", "Print the briefing for files you are about to change", cmdContext},
		{"search", "QUERY", "Keyword search over the index", cmdSearch},
		{"owners", "PATH...", "Print the owners of each path", cmdOwners},
		{"doctor", "[--strict]", "List stale rules, dead paths and conflicts", cmdDoctor},
		{"serve", "[--addr ADDR]", "Serve the HTTP API and MCP over HTTP", cmdServe},
		{"mcp", "", "Serve MCP over stdio", cmdMCP},
		{"version", "", "Print the version", cmdVersion},
	}
}

// cli is the state shared by every command.
type cli struct {
	ctx            context.Context
	stdout, stderr io.Writer
	repo, index    string
	json           bool
	client         string
	cwd            string
}

func run(args []string, stdout, stderr io.Writer) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	c := &cli{ctx: ctx, stdout: stdout, stderr: stderr}
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		c.usage(stdout)
		if len(args) == 0 {
			return exitUsage
		}
		return exitOK
	}
	name := args[0]
	i := slices.IndexFunc(commands, func(cmd command) bool { return cmd.name == name })
	if i < 0 {
		fmt.Fprintf(stderr, "charthouse: unknown command %q\n\n", name)
		c.usage(stderr)
		return exitUsage
	}
	err := commands[i].run(c, args[1:])
	var u errUsage
	var x exitError
	switch {
	case err == nil:
		return exitOK
	case errors.Is(err, flag.ErrHelp):
		return exitOK
	case errors.As(err, &x):
		return int(x)
	case errors.Is(err, service.ErrInsideRepo):
		// A path the user chose that Charthouse refuses: a usage error.
		fmt.Fprintf(stderr, "charthouse %s: %v\n", name, err)
		return exitUsage
	case errors.As(err, &u):
		fmt.Fprintf(stderr, "charthouse %s: %s\n", name, u.msg)
		return exitUsage
	default:
		fmt.Fprintf(stderr, "charthouse %s: %v\n", name, err)
		return exitFailure
	}
}

func (c *cli) usage(w io.Writer) {
	fmt.Fprintln(w, "Usage: charthouse <command> [flags]")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Commands:")
	for _, cmd := range commands {
		fmt.Fprintf(w, "  %-8s %-14s %s\n", cmd.name, cmd.args, cmd.help)
	}
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Common flags: --repo DIR, --index FILE, --json, --client NAME")
	fmt.Fprintln(w, "Run 'charthouse <command> -h' for a command's flags.")
}

// flags returns a FlagSet with the common flags bound.
func (c *cli) flags(name, args string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(c.stderr)
	fs.StringVar(&c.repo, "repo", "", "repository `dir` (default: the git top level of the working directory)")
	fs.StringVar(&c.index, "index", "", "index cache `file`, outside the repository (default: the user cache directory)")
	fs.BoolVar(&c.json, "json", false, "print JSON")
	fs.StringVar(&c.client, "client", os.Getenv("CHARTHOUSE_CLIENT"), "agent `name` for native-file dedupe (claude-code, codex, cursor, copilot, kiro, gemini)")
	fs.Usage = func() {
		fmt.Fprintf(c.stderr, "Usage: charthouse %s [flags] %s\n\nFlags:\n", name, args)
		fs.PrintDefaults()
	}
	return fs
}

// parse parses flags, allowing them before and after positional arguments.
func (c *cli) parse(fs *flag.FlagSet, args []string) ([]string, error) {
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return nil, err
			}
			return nil, errUsage{err.Error()}
		}
		args = fs.Args()
		if len(args) == 0 {
			break
		}
		if args[0] == "--" {
			pos = append(pos, args[1:]...)
			break
		}
		pos = append(pos, args[0])
		args = args[1:]
	}
	cwd, err := os.Getwd()
	if err != nil {
		return nil, err
	}
	c.cwd = cwd
	if c.repo == "" {
		c.repo = cwd
	}
	return pos, nil
}

func (c *cli) service(opts service.Options) (*service.Service, error) {
	if c.index != "" {
		opts.IndexPath = c.index
	}
	return service.New(c.ctx, c.repo, opts)
}

func (c *cli) printJSON(v any) error {
	enc := json.NewEncoder(c.stdout)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func (c *cli) paths(s *service.Service, args []string) ([]string, error) {
	// Relative paths are read against the working directory when it is
	// inside the repository, else against the repository root.
	base := c.cwd
	if !service.Inside(s.Root(), base) {
		base = s.Root()
	}
	out := make([]string, 0, len(args))
	for _, a := range args {
		p, err := query.NormalisePath(s.Root(), base, a)
		if err != nil {
			return nil, usagef("%s: %v", a, err)
		}
		out = append(out, p)
	}
	return out, nil
}

func parseKinds(s string) ([]model.Kind, error) {
	if s == "" {
		return nil, nil
	}
	var out []model.Kind
	for _, k := range strings.Split(s, ",") {
		k = strings.TrimSpace(k)
		if !model.ValidKind(model.Kind(k)) {
			return nil, usagef("unknown kind %q (want decision, convention, ownership, dependency or incident)", k)
		}
		out = append(out, model.Kind(k))
	}
	return out, nil
}

func cmdVersion(c *cli, args []string) error {
	fs := c.flags("version", "")
	if _, err := c.parse(fs, args); err != nil {
		return err
	}
	if c.json {
		return c.printJSON(map[string]string{"version": version.Get()})
	}
	fmt.Fprintln(c.stdout, "charthouse", version.Get())
	return nil
}

func cmdIndex(c *cli, args []string) error {
	fs := c.flags("index", "[--out FILE]")
	out := fs.String("out", "", "also write the index to `file` (must be outside the repository)")
	noHistory := fs.Bool("no-history", false, "skip the git history pass")
	pos, err := c.parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) > 0 {
		return usagef("unexpected argument %q", pos[0])
	}
	s, err := c.service(service.Options{NoHistory: *noHistory})
	if err != nil {
		return err
	}
	ix, err := s.Rebuild(c.ctx)
	if err != nil {
		return err
	}
	if *out != "" {
		if err := service.WriteIndex(s.Root(), *out, ix); err != nil {
			return err
		}
	}
	st, err := s.Status(c.ctx)
	if err != nil {
		return err
	}
	if c.json {
		return c.printJSON(st)
	}
	printStatus(c.stdout, st)
	if *out != "" {
		fmt.Fprintf(c.stdout, "written to %s\n", *out)
	}
	return nil
}

func cmdStatus(c *cli, args []string) error {
	fs := c.flags("status", "")
	pos, err := c.parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) > 0 {
		return usagef("unexpected argument %q", pos[0])
	}
	s, err := c.service(service.Options{})
	if err != nil {
		return err
	}
	st, err := s.Status(c.ctx)
	if err != nil {
		return err
	}
	if c.json {
		return c.printJSON(st)
	}
	printStatus(c.stdout, st)
	return nil
}

func printStatus(w io.Writer, st service.Status) {
	head := st.Head
	if head == "" {
		head = "(no commits)"
	}
	fmt.Fprintf(w, "repo     %s\nhead     %s", st.Root, head)
	if st.Dirty {
		fmt.Fprint(w, " (uncommitted changes)")
	}
	if st.Shallow {
		fmt.Fprint(w, " (shallow clone: history facts off)")
	}
	fmt.Fprintln(w)
	keys := make([]string, 0, len(st.Counts))
	for k := range st.Counts {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%s %d", k, st.Counts[k]))
	}
	fmt.Fprintf(w, "facts    %s\n", strings.Join(parts, ", "))
	if st.IndexPath != "" {
		fmt.Fprintf(w, "index    %s\n", st.IndexPath)
	} else {
		fmt.Fprintln(w, "index    in memory only")
	}
	if n := len(st.Warnings); n > 0 {
		fmt.Fprintf(w, "warnings %d (charthouse doctor lists them)\n", n)
	}
}

func cmdContext(c *cli, args []string) error {
	fs := c.flags("context", "PATH...")
	kinds := fs.String("kinds", "", "comma-separated kinds to include")
	maxTokens := fs.Int("max-tokens", query.DefaultTokens, "token budget (200 to 4000)")
	offset := fs.Int("offset", 0, "skip this many items per section (paging)")
	task := fs.String("task", "", "what you are about to do; ranks repository-wide rules")
	pos, err := c.parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) == 0 {
		return usagef("give at least one path")
	}
	if len(*task) > 500 {
		return usagef("--task must be at most 500 bytes")
	}
	ks, err := parseKinds(*kinds)
	if err != nil {
		return err
	}
	if *offset < 0 {
		return usagef("--offset must not be negative")
	}
	s, err := c.service(service.Options{})
	if err != nil {
		return err
	}
	paths, err := c.paths(s, pos)
	if err != nil {
		return err
	}
	st, err := s.Store(c.ctx)
	if err != nil {
		return err
	}
	req := query.ContextRequest{Paths: paths, Task: *task, Kinds: ks, MaxTokens: *maxTokens, Offset: *offset, Caps: s.Caps()}
	if c.client != "" {
		req.Native = clients.Native(clients.Normalize(c.client), st.Index().Facts)
	}
	text := query.Context(st, req)
	if c.json {
		return c.printJSON(map[string]any{"paths": paths, "text": text})
	}
	_, err = io.WriteString(c.stdout, text)
	return err
}

func cmdSearch(c *cli, args []string) error {
	fs := c.flags("search", "QUERY")
	kinds := fs.String("kinds", "", "comma-separated kinds to include")
	limit := fs.Int("limit", query.DefaultLimit, "most results (1 to 25)")
	var within multiFlag
	fs.Var(&within, "path", "only facts that apply to this `path` (repeatable)")
	pos, err := c.parse(fs, args)
	if err != nil {
		return err
	}
	q := strings.TrimSpace(strings.Join(pos, " "))
	if q == "" {
		return usagef("give a query")
	}
	ks, err := parseKinds(*kinds)
	if err != nil {
		return err
	}
	s, err := c.service(service.Options{})
	if err != nil {
		return err
	}
	paths, err := c.paths(s, within)
	if err != nil {
		return err
	}
	st, err := s.Store(c.ctx)
	if err != nil {
		return err
	}
	if c.json {
		hits := st.Search(q, ks, paths, min(max(*limit, 1), query.MaxLimit))
		out := make([]model.Fact, 0, len(hits))
		for _, h := range hits {
			out = append(out, *h.Fact)
		}
		return c.printJSON(out)
	}
	_, err = io.WriteString(c.stdout, query.Search(st, query.SearchRequest{Query: q, Kinds: ks, Paths: paths, Limit: *limit}))
	return err
}

func cmdOwners(c *cli, args []string) error {
	fs := c.flags("owners", "PATH...")
	pos, err := c.parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) == 0 {
		return usagef("give at least one path")
	}
	s, err := c.service(service.Options{})
	if err != nil {
		return err
	}
	paths, err := c.paths(s, pos)
	if err != nil {
		return err
	}
	st, err := s.Store(c.ctx)
	if err != nil {
		return err
	}
	type row struct {
		Path    string         `json:"path"`
		Owners  []string       `json:"owners"`
		Sources []model.Source `json:"sources"`
	}
	var rows []row
	for _, p := range paths {
		o, src := st.Owners(p)
		rows = append(rows, row{p, o, src})
	}
	if c.json {
		return c.printJSON(rows)
	}
	for _, r := range rows {
		if len(r.Owners) == 0 {
			fmt.Fprintf(c.stdout, "%s: no owners recorded\n", r.Path)
			continue
		}
		cites := make([]string, 0, len(r.Sources))
		for _, s := range r.Sources {
			cites = append(cites, query.Cite(s))
		}
		fmt.Fprintf(c.stdout, "%s: %s (%s)\n", r.Path, strings.Join(r.Owners, " "), strings.Join(cites, ", "))
	}
	return nil
}

type multiFlag []string

func (m *multiFlag) String() string     { return strings.Join(*m, ",") }
func (m *multiFlag) Set(v string) error { *m = append(*m, v); return nil }
