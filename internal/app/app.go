// Package app é a camada comum a MCP e CLI: resolve o PR, consulta o provider (com cache curto) e
// devolve o texto renderizado.
package app

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/lucaswilliameufrasio/peneira/internal/forge"
	"github.com/lucaswilliameufrasio/peneira/internal/render"
)

// Resolver devolve o provider de um host.
type Resolver interface {
	For(host string) (forge.Provider, error)
}

// App guarda respostas por CacheTTL. Um agente que repete a mesma pergunta em loop recebe a resposta
// em cache (com a idade indicada) em vez de gastar cota da API.
type App struct {
	Resolver Resolver
	CacheTTL time.Duration
	Now      func() time.Time

	mu    sync.Mutex
	cache map[string]entry
}

type entry struct {
	at   time.Time
	text string
}

func New(r Resolver) *App {
	return &App{Resolver: r, CacheTTL: 30 * time.Second, Now: time.Now, cache: map[string]entry{}}
}

func (a *App) cached(key string, fetch func() (string, error)) (string, error) {
	now := a.Now()
	a.mu.Lock()
	e, ok := a.cache[key]
	a.mu.Unlock()
	if ok && now.Sub(e.at) < a.CacheTTL {
		age := now.Sub(e.at).Round(time.Second)
		return fmt.Sprintf("%s\n(cache de %s; a mesma consulta só é refeita depois de %s)", e.text, age, a.CacheTTL), nil
	}
	text, err := fetch()
	if err != nil {
		return "", err
	}
	a.mu.Lock()
	a.cache[key] = entry{at: now, text: text}
	a.mu.Unlock()
	return text, nil
}

func (a *App) provider(host string) (forge.Provider, error) { return a.Resolver.For(host) }

func (a *App) Status(ctx context.Context, pr string) (string, error) {
	ref, err := forge.ParsePR(pr)
	if err != nil {
		return "", err
	}
	return a.cached("status|"+ref.String(), func() (string, error) {
		p, err := a.provider(ref.Repo.Host)
		if err != nil {
			return "", err
		}
		st, err := p.Status(ctx, ref)
		if err != nil {
			return "", err
		}
		return render.Status(st), nil
	})
}

func (a *App) Comments(ctx context.Context, pr string, opt render.CommentsOptions) (string, error) {
	ref, err := forge.ParsePR(pr)
	if err != nil {
		return "", err
	}
	key := fmt.Sprintf("comments|%s|%t|%d", ref, opt.IncludeResolved, opt.MaxChars)
	return a.cached(key, func() (string, error) {
		p, err := a.provider(ref.Repo.Host)
		if err != nil {
			return "", err
		}
		d, err := p.Discussion(ctx, ref)
		if err != nil {
			return "", err
		}
		return render.Comments(ref, d, opt), nil
	})
}

func (a *App) List(ctx context.Context, repo string, limit int) (string, error) {
	r, err := forge.ParseRepo(repo)
	if err != nil {
		return "", err
	}
	return a.cached(fmt.Sprintf("list|%s|%d", r, limit), func() (string, error) {
		p, err := a.provider(r.Host)
		if err != nil {
			return "", err
		}
		prs, err := p.ListOpen(ctx, r, limit)
		if err != nil {
			return "", err
		}
		return render.List(r, prs), nil
	})
}
