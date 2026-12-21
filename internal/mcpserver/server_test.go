package mcpserver

import (
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/lucaswilliameufrasio/peneira/internal/app"
	"github.com/lucaswilliameufrasio/peneira/internal/forge"
)

type stub struct{}

func (stub) Status(_ context.Context, ref forge.PRRef) (forge.Status, error) {
	return forge.Status{PR: forge.PullRequest{Repo: ref.Repo, Number: ref.Number, Title: "t", State: "open", Mergeable: "mergeable"}}, nil
}
func (stub) Discussion(context.Context, forge.PRRef) (forge.Discussion, error) {
	return forge.Discussion{}, nil
}
func (stub) ListOpen(context.Context, forge.Repo, int) ([]forge.PullRequest, error) { return nil, nil }

type res struct{}

func (res) For(string) (forge.Provider, error) { return stub{}, nil }

func connect(t *testing.T) *mcp.ClientSession {
	t.Helper()
	ctx := context.Background()
	st, ct := mcp.NewInMemoryTransports()
	if _, err := New(app.New(res{}), "test").Connect(ctx, st, nil); err != nil {
		t.Fatal(err)
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "t", Version: "0"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

func TestToolsAreFewAndReadOnly(t *testing.T) {
	cs := connect(t)
	tools, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tl := range tools.Tools {
		names = append(names, tl.Name)
		if tl.Annotations == nil || !tl.Annotations.ReadOnlyHint {
			t.Errorf("%s deveria ser readOnly", tl.Name)
		}
		if tl.OutputSchema != nil {
			t.Errorf("%s não deveria ter outputSchema (duplicaria tokens)", tl.Name)
		}
	}
	if strings.Join(names, ",") != "pr_comments,pr_list,pr_status" {
		t.Errorf("tools: %v", names)
	}
}

func TestCallReturnsOnlyText(t *testing.T) {
	cs := connect(t)
	r, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "pr_status", Arguments: map[string]any{"pr": "o/r#1"}})
	if err != nil {
		t.Fatal(err)
	}
	if r.IsError || r.StructuredContent != nil || len(r.Content) != 1 {
		t.Fatalf("resultado: %+v", r)
	}
	if txt := r.Content[0].(*mcp.TextContent).Text; !strings.Contains(txt, "veredito: PRONTO") {
		t.Errorf("texto: %s", txt)
	}
	bad, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "pr_status", Arguments: map[string]any{"pr": "sem-numero"}})
	if err != nil || !bad.IsError {
		t.Errorf("entrada inválida deveria voltar como erro da tool: %+v %v", bad, err)
	}
}
