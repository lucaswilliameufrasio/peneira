// Package config escolhe o provider pelo host do repositório. Tokens vêm do ambiente, de arquivo ou do
// `gh`; nenhum valor de token é logado.
package config

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"sync"

	"github.com/lucaswilliameufrasio/peneira/internal/forge"
	"github.com/lucaswilliameufrasio/peneira/internal/gitea"
	"github.com/lucaswilliameufrasio/peneira/internal/github"
)

// Registry resolve um host para o provider certo.
//
// Variáveis:
//   - GITHUB_TOKEN ou GH_TOKEN; sem elas, usa `gh auth token --hostname <host>`.
//   - PENEIRA_GITHUB_HOSTS: hosts extras de GitHub Enterprise Server, separados por vírgula.
//   - PENEIRA_GITEA_URL: raiz do Gitea (ex.: https://gitea.example.com).
//   - PENEIRA_GITEA_TOKEN_FILE (preferido) ou PENEIRA_GITEA_TOKEN.
type Registry struct {
	githubHosts map[string]bool
	giteaHost   string
	gitea       *gitea.Client

	mu        sync.Mutex
	providers map[string]forge.Provider
	tokens    map[string]string
}

func FromEnv() (*Registry, error) {
	r := &Registry{githubHosts: map[string]bool{forge.DefaultHost: true}, providers: map[string]forge.Provider{}, tokens: map[string]string{}}
	for _, h := range strings.Split(os.Getenv("PENEIRA_GITHUB_HOSTS"), ",") {
		if h = strings.ToLower(strings.TrimSpace(h)); h != "" {
			r.githubHosts[h] = true
		}
	}
	if raw := strings.TrimSpace(os.Getenv("PENEIRA_GITEA_URL")); raw != "" {
		u, err := url.Parse(raw)
		if err != nil || u.Host == "" {
			return nil, fmt.Errorf("PENEIRA_GITEA_URL inválida: %q", raw)
		}
		tok := os.Getenv("PENEIRA_GITEA_TOKEN")
		if f := os.Getenv("PENEIRA_GITEA_TOKEN_FILE"); f != "" {
			b, err := os.ReadFile(f)
			if err != nil {
				return nil, fmt.Errorf("não consegui ler PENEIRA_GITEA_TOKEN_FILE: %w", err)
			}
			tok = strings.TrimSpace(string(b))
		}
		r.giteaHost = strings.ToLower(u.Host)
		r.gitea = &gitea.Client{BaseURL: strings.TrimRight(raw, "/"), Token: tok}
	}
	return r, nil
}

// Hosts descreve o que está configurado, para mensagens de erro e para o `peneira doctor`.
func (r *Registry) Hosts() []string {
	var out []string
	for h := range r.githubHosts {
		out = append(out, h+" (github)")
	}
	if r.giteaHost != "" {
		out = append(out, r.giteaHost+" (gitea)")
	}
	return out
}

func (r *Registry) For(host string) (forge.Provider, error) {
	host = strings.ToLower(host)
	r.mu.Lock()
	defer r.mu.Unlock()
	if p, ok := r.providers[host]; ok {
		return p, nil
	}
	var p forge.Provider
	switch {
	case host == r.giteaHost && r.gitea != nil:
		p = r.gitea
	case r.githubHosts[host]:
		p = &github.Client{Endpoint: github.EndpointFor(host), REST: github.RESTFor(host), Token: r.githubToken(host)}
	default:
		return nil, fmt.Errorf("host %q não configurado; conhecidos: %s", host, strings.Join(r.Hosts(), ", "))
	}
	r.providers[host] = p
	return p, nil
}

func (r *Registry) githubToken(host string) func(context.Context) (string, error) {
	return func(ctx context.Context) (string, error) {
		if host == forge.DefaultHost {
			for _, k := range []string{"GITHUB_TOKEN", "GH_TOKEN"} {
				if v := strings.TrimSpace(os.Getenv(k)); v != "" {
					return v, nil
				}
			}
		}
		r.mu.Lock()
		cached := r.tokens[host]
		r.mu.Unlock()
		if cached != "" {
			return cached, nil
		}
		out, err := exec.CommandContext(ctx, "gh", "auth", "token", "--hostname", host).Output()
		if err != nil {
			return "", fmt.Errorf("sem token do GitHub para %s: defina GITHUB_TOKEN ou rode `gh auth login`", host)
		}
		tok := strings.TrimSpace(string(out))
		r.mu.Lock()
		r.tokens[host] = tok
		r.mu.Unlock()
		return tok, nil
	}
}
