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

type logsInput struct {
	PR    string `json:"pr" jsonschema:"owner/repo#48, host/owner/repo#48 ou URL do PR"`
	Check string `json:"check,omitempty" jsonschema:"só checks cujo nome contém este texto"`
	Lines int    `json:"lines,omitempty" jsonschema:"linhas finais de cada log (padrão 40, máximo 200)"`
}

type replyInput struct {
	PR        string `json:"pr" jsonschema:"owner/repo#48, host/owner/repo#48 ou URL do PR"`
	Body      string `json:"body" jsonschema:"texto em Markdown"`
	InReplyTo int64  `json:"in_reply_to,omitempty" jsonschema:"#id de um comentário de código para responder na thread dele; sem id, publica na conversa do PR"`
}

type resolveInput struct {
	PR        string `json:"pr" jsonschema:"owner/repo#48, host/owner/repo#48 ou URL do PR"`
	CommentID int64  `json:"comment_id" jsonschema:"#id de qualquer comentário da thread"`
	Reopen    bool   `json:"reopen,omitempty" jsonschema:"reabre em vez de resolver"`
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

// Options controla o que o servidor expõe.
type Options struct {
	// Write registra pr_reply e pr_resolve. Desligado, o servidor é só leitura.
	Write bool
}

func New(a *app.App, version string, opt Options) *mcp.Server {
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
	mcp.AddTool(s, &mcp.Tool{
		Name:        "pr_check_logs",
		Description: "Final do log (limpo) de cada check que falhou no head do PR, com as linhas de erro anteriores. Até 3 logs por chamada.",
		Annotations: ro,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in logsInput) (*mcp.CallToolResult, any, error) {
		return text(a.CheckLogs(ctx, in.PR, in.Check, in.Lines))
	})

	if opt.Write {
		notDestructive := false
		mcp.AddTool(s, &mcp.Tool{
			Name:        "pr_reply",
			Description: "Publica um comentário no PR: na thread de um comentário de código (in_reply_to) ou na conversa. Visível para todos no repositório.",
			Annotations: &mcp.ToolAnnotations{DestructiveHint: &notDestructive},
		}, func(ctx context.Context, _ *mcp.CallToolRequest, in replyInput) (*mcp.CallToolResult, any, error) {
			return text(a.Reply(ctx, in.PR, in.InReplyTo, in.Body))
		})
		mcp.AddTool(s, &mcp.Tool{
			Name:        "pr_resolve",
			Description: "Resolve (ou reabre, com reopen) a thread de review que contém o comentário indicado.",
			Annotations: &mcp.ToolAnnotations{DestructiveHint: &notDestructive, IdempotentHint: true},
		}, func(ctx context.Context, _ *mcp.CallToolRequest, in resolveInput) (*mcp.CallToolResult, any, error) {
			return text(a.Resolve(ctx, in.PR, in.CommentID, !in.Reopen))
		})
	}
	return s
}
