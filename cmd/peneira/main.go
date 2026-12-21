// Comando peneira: servidor MCP (stdio) e CLI com a mesma saída.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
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
  peneira mcp                              servidor MCP via stdio
  peneira status <owner/repo#N | URL>      pronto para merge? por quê?
  peneira comments [-resolved] [-full] <owner/repo#N | URL>
  peneira list [-limit N] <owner/repo>     PRs abertos
  peneira hosts                            hosts configurados
  peneira version

ambiente: GITHUB_TOKEN|GH_TOKEN (ou gh auth), PENEIRA_GITHUB_HOSTS,
          PENEIRA_GITEA_URL, PENEIRA_GITEA_TOKEN_FILE|PENEIRA_GITEA_TOKEN`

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
		return mcpserver.New(a, version).Run(ctx, &mcp.StdioTransport{})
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
