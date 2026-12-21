// Comando peneira: servidor MCP (stdio) e CLI com a mesma saída.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strconv"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/lucaswilliameufrasio/peneira/internal/app"
	"github.com/lucaswilliameufrasio/peneira/internal/config"
	"github.com/lucaswilliameufrasio/peneira/internal/mcpserver"
	"github.com/lucaswilliameufrasio/peneira/internal/render"
)

var version = "dev"

const usage = `peneira — estado e comentários de PR no GitHub e no Gitea, em texto curto.

uso:
  peneira mcp [-write]                     servidor MCP via stdio (-write expõe pr_reply e pr_resolve)
  peneira status <pr>                      pronto para merge? por quê?
  peneira comments [-resolved] [-full] <pr>
  peneira list [-limit N] <owner/repo>     PRs abertos
  peneira logs [-check nome] [-lines N] <pr>   final do log dos checks que falharam
  peneira reply [-to ID] <pr> <texto|->    publica na conversa ou na thread do comentário ID
  peneira resolve|unresolve <pr> <ID>      resolve ou reabre a thread do comentário ID

<pr> é owner/repo#N, host/owner/repo#N ou a URL do PR.
  peneira hosts                            hosts configurados
  peneira version

ambiente: GITHUB_TOKEN|GH_TOKEN (ou gh auth), PENEIRA_GITHUB_HOSTS,
          PENEIRA_GITEA_URL, PENEIRA_GITEA_TOKEN_FILE|PENEIRA_GITEA_TOKEN,
          PENEIRA_WRITE=1 (equivale a mcp -write)`

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "peneira:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		fmt.Println(usage)
		return nil
	}
	if args[0] == "version" {
		fmt.Println(version)
		return nil
	}
	reg, err := config.FromEnv()
	if err != nil {
		return err
	}
	a := app.New(reg)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	cmd, rest := args[0], args[1:]
	switch cmd {
	case "mcp":
		fs := flag.NewFlagSet("mcp", flag.ContinueOnError)
		write := fs.Bool("write", os.Getenv("PENEIRA_WRITE") == "1", "expõe pr_reply e pr_resolve")
		if err := fs.Parse(rest); err != nil {
			return err
		}
		return mcpserver.New(a, version, mcpserver.Options{Write: *write}).Run(ctx, &mcp.StdioTransport{})
	case "logs":
		fs := flag.NewFlagSet("logs", flag.ContinueOnError)
		check := fs.String("check", "", "só checks cujo nome contém este texto")
		lines := fs.Int("lines", 40, "linhas finais de cada log")
		if err := fs.Parse(rest); err != nil || fs.NArg() != 1 {
			return fmt.Errorf("uso: peneira logs [-check nome] [-lines N] <pr>")
		}
		return output(a.CheckLogs(ctx, fs.Arg(0), *check, *lines))
	case "reply":
		fs := flag.NewFlagSet("reply", flag.ContinueOnError)
		to := fs.Int64("to", 0, "id do comentário de código a responder")
		if err := fs.Parse(rest); err != nil || fs.NArg() != 2 {
			return fmt.Errorf("uso: peneira reply [-to ID] <pr> <texto|->")
		}
		body := fs.Arg(1)
		if body == "-" {
			raw, err := io.ReadAll(io.LimitReader(os.Stdin, 1<<20))
			if err != nil {
				return err
			}
			body = string(raw)
		}
		return output(a.Reply(ctx, fs.Arg(0), *to, body))
	case "resolve", "unresolve":
		if len(rest) != 2 {
			return fmt.Errorf("uso: peneira %s <pr> <id do comentário>", cmd)
		}
		id, err := strconv.ParseInt(strings.TrimPrefix(rest[1], "#"), 10, 64)
		if err != nil {
			return fmt.Errorf("id de comentário inválido: %q", rest[1])
		}
		return output(a.Resolve(ctx, rest[0], id, cmd == "resolve"))
	case "hosts":
		fmt.Println(strings.Join(reg.Hosts(), "\n"))
		return nil
	case "status":
		if len(rest) != 1 {
			return fmt.Errorf("uso: peneira status <owner/repo#N>")
		}
		return output(a.Status(ctx, rest[0]))
	case "comments":
		fs := flag.NewFlagSet("comments", flag.ContinueOnError)
		resolved := fs.Bool("resolved", false, "inclui threads resolvidas")
		full := fs.Bool("full", false, "texto inteiro")
		if err := fs.Parse(rest); err != nil || fs.NArg() != 1 {
			return fmt.Errorf("uso: peneira comments [-resolved] [-full] <owner/repo#N>")
		}
		opt := render.CommentsOptions{IncludeResolved: *resolved, MaxChars: 300}
		if *full {
			opt.MaxChars = 0
		}
		return output(a.Comments(ctx, fs.Arg(0), opt))
	case "list":
		fs := flag.NewFlagSet("list", flag.ContinueOnError)
		limit := fs.Int("limit", 30, "máximo de PRs")
		if err := fs.Parse(rest); err != nil || fs.NArg() != 1 {
			return fmt.Errorf("uso: peneira list [-limit N] <owner/repo>")
		}
		return output(a.List(ctx, fs.Arg(0), *limit))
	}
	return fmt.Errorf("comando desconhecido %q\n\n%s", cmd, usage)
}

func output(s string, err error) error {
	if err != nil {
		return err
	}
	fmt.Println(s)
	return nil
}
