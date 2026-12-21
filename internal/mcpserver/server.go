// Package mcpserver expõe a peneira como servidor MCP. As respostas são só texto: sem
// StructuredContent, para o harness não mandar a mesma informação duas vezes ao modelo.
package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/lucaswilliameufrasio/peneira/internal/app"
	"github.com/lucaswilliameufrasio/peneira/internal/render"
)

type prInput struct {
	PR string `json:"pr" jsonschema:"owner/repo#48, host/owner/repo#48 ou URL do PR"`
}

type commentsInput struct {
	PR       string `json:"pr" jsonschema:"owner/repo#48, host/owner/repo#48 ou URL do PR"`
	Resolved bool   `json:"resolved,omitempty" jsonschema:"inclui threads resolvidas (padrão: só abertas)"`
	Full     bool   `json:"full,omitempty" jsonschema:"texto inteiro de cada comentário (padrão: resumo de 300 caracteres)"`
}

type listInput struct {
	Repo  string `json:"repo" jsonschema:"owner/repo ou host/owner/repo"`
	Limit int    `json:"limit,omitempty" jsonschema:"máximo de PRs (padrão 30)"`
}

const pollNote = " Uma chamada já responde; não repita para esperar CI (respostas repetidas vêm de cache)."

func text(s string, err error) (*mcp.CallToolResult, any, error) {
	if err != nil {
		return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: err.Error()}}}, nil, nil
	}
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: s}}}, nil, nil
}

func New(a *app.App, version string) *mcp.Server {
	s := mcp.NewServer(&mcp.Implementation{Name: "peneira", Version: version}, nil)
	ro := &mcp.ToolAnnotations{ReadOnlyHint: true}

	mcp.AddTool(s, &mcp.Tool{
		Name:        "pr_status",
		Description: "Diz se o PR pode ser mesclado e por quê: veredito, conflito, review, checks falhando/pendentes e threads abertas. GitHub e Gitea." + pollNote,
		Annotations: ro,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in prInput) (*mcp.CallToolResult, any, error) {
		return text(a.Status(ctx, in.PR))
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "pr_comments",
		Description: "Comentários do PR: conversa, reviews e threads de código com arquivo:linha e #id. Por padrão só threads abertas e texto resumido.",
		Annotations: ro,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in commentsInput) (*mcp.CallToolResult, any, error) {
		opt := render.CommentsOptions{IncludeResolved: in.Resolved, MaxChars: 300}
		if in.Full {
			opt.MaxChars = 0
		}
		return text(a.Comments(ctx, in.PR, opt))
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "pr_list",
		Description: "PRs abertos do repositório, um por linha, com rascunho, conflito, review e checks quando houver.",
		Annotations: ro,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in listInput) (*mcp.CallToolResult, any, error) {
		return text(a.List(ctx, in.Repo, in.Limit))
	})
	return s
}
