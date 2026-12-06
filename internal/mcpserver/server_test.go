package mcpserver

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/ravistakumar/charthouse/internal/config"
	"github.com/ravistakumar/charthouse/internal/golden"
	"github.com/ravistakumar/charthouse/internal/model"
	"github.com/ravistakumar/charthouse/internal/store"
)

type fakeSource struct{ st *store.Store }

func (f fakeSource) Store(context.Context) (*store.Store, error) { return f.st, nil }
func (f fakeSource) Root() string                                { return "/repo" }
func (f fakeSource) Caps() config.Caps                           { return config.Default().Caps }

func newSource(t *testing.T, facts ...model.Fact) fakeSource {
	ix := &model.Index{Facts: facts}
	ix.Normalize()
	st, err := store.New(ix)
	if err != nil {
		t.Fatal(err)
	}
	return fakeSource{st}
}

func rule(text, file string) model.Fact {
	return model.Fact{ID: model.NewID(model.Convention, "", text), Kind: model.Convention, Title: text, Scope: model.RepoWide(),
		Sources: []model.Source{{Path: file, Start: 3, End: 3}}, Status: model.Active,
		Attrs: model.Attrs{Convention: &model.ConventionAttrs{Files: []string{file}, Always: true}}}
}

func connect(t *testing.T, src Source, version, clientName string) *mcp.ClientSession {
	t.Helper()
	ctx := context.Background()
	srv := New(src, Options{Version: "test"})
	ct, st := mcp.NewInMemoryTransports()
	if _, err := srv.Connect(ctx, st, nil); err != nil {
		t.Fatal(err)
	}
	c := mcp.NewClient(&mcp.Implementation{Name: clientName, Version: "1"}, nil)
	cs, err := c.Connect(ctx, ct, &mcp.ClientSessionOptions{ProtocolVersion: version})
	if err != nil {
		t.Fatalf("connect %s: %v", version, err)
	}
	t.Cleanup(func() { cs.Close() })
	return cs
}

func call(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any) (string, bool) {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Content) != 1 {
		t.Fatalf("want one content block, got %d", len(res.Content))
	}
	return res.Content[0].(*mcp.TextContent).Text, res.IsError
}

func TestToolsListGolden(t *testing.T) {
	cs := connect(t, newSource(t), "", "test")
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.MarshalIndent(res.Tools, "", "  ")
	golden.Assert(t, "testdata/tools.golden.json", append(b, '\n'))
	compact, _ := json.Marshal(res.Tools)
	if len(compact)+len(Instructions) > 4096 {
		t.Fatalf("tool list plus instructions is %d bytes; keep it under 4 KiB", len(compact)+len(Instructions))
	}
}

func TestProtocolMatrix(t *testing.T) {
	src := newSource(t, rule("Use pnpm for all package scripts.", "AGENTS.md"))
	for _, v := range mcp.SupportedProtocolVersions() {
		t.Run(v, func(t *testing.T) {
			cs := connect(t, src, v, "test")
			if got := cs.InitializeResult(); got != nil && got.Instructions != Instructions && v != "2026-07-28" {
				t.Errorf("instructions not sent")
			}
			text, isErr := call(t, cs, "charthouse_context", map[string]any{"paths": []string{"src/a.ts"}})
			if isErr || !strings.Contains(text, "Use pnpm") {
				t.Fatalf("%v %s", isErr, text)
			}
			text, isErr = call(t, cs, "charthouse_search", map[string]any{"query": "pnpm"})
			if isErr || !strings.Contains(text, "[convention] Use pnpm") {
				t.Fatalf("%v %s", isErr, text)
			}
		})
	}
}

func TestBadInputIsToolError(t *testing.T) {
	cs := connect(t, newSource(t), "", "test")
	for _, args := range []map[string]any{
		{},
		{"paths": []string{}},
		{"paths": []string{"a"}, "max_tokens": 50},
		{"paths": []string{"a"}, "kinds": []string{"rumour"}},
		{"paths": []string{"../../etc/passwd"}},
		{"paths": []string{"a"}, "extra": true},
	} {
		if text, isErr := call(t, cs, "charthouse_context", args); !isErr {
			t.Errorf("%v accepted: %s", args, text)
		}
	}
}

func TestDedupeByClientInfo(t *testing.T) {
	src := newSource(t, rule("Keep pull requests small.", "CLAUDE.md"), rule("Use pnpm for all package scripts.", "docs/style.md"))
	cs := connect(t, src, "", "claude-code")
	text, _ := call(t, cs, "charthouse_context", map[string]any{"paths": []string{"x.go"}})
	if strings.Contains(text, "Keep pull requests") || !strings.Contains(text, "1 rule from CLAUDE.md is already loaded") {
		t.Fatalf("%s", text)
	}
	cs2 := connect(t, src, "", "some-other-agent")
	if text, _ := call(t, cs2, "charthouse_context", map[string]any{"paths": []string{"x.go"}}); !strings.Contains(text, "Keep pull requests") {
		t.Fatalf("unknown client must skip nothing: %s", text)
	}
}

func TestContextEmptyRepo(t *testing.T) {
	cs := connect(t, newSource(t), "", "test")
	text, isErr := call(t, cs, "charthouse_context", map[string]any{"paths": []string{"main.go"}})
	if isErr || !strings.HasPrefix(text, "No recorded conventions") {
		t.Fatalf("%v %q", isErr, text)
	}
}
