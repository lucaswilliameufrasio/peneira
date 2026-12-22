// Package app é a camada comum a MCP e CLI: resolve o PR, consulta o provider (com cache curto) e
// devolve o texto renderizado.
package app

import (
	"context"
	"fmt"
	"strings"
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
	return a.cachedIf(key, func() (string, bool, error) {
		text, err := fetch()
		return text, true, err
	})
}

// cachedIf deixa o fetch decidir se a resposta pode ser guardada.
func (a *App) cachedIf(key string, fetch func() (text string, keep bool, err error)) (string, error) {
	now := a.Now()
	a.mu.Lock()
	e, ok := a.cache[key]
	a.mu.Unlock()
	if ok && now.Sub(e.at) < a.CacheTTL {
		age := now.Sub(e.at).Round(time.Second)
		return fmt.Sprintf("%s\n(cache de %s; a mesma consulta só é refeita depois de %s)", e.text, age, a.CacheTTL), nil
	}
	text, keep, err := fetch()
	if err != nil {
		return "", err
	}
	if !keep {
		return text, nil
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
	return a.cachedIf("status|"+ref.String(), func() (string, bool, error) {
		p, err := a.provider(ref.Repo.Host)
		if err != nil {
			return "", false, err
		}
		st, err := p.Status(ctx, ref)
		if err != nil {
			return "", false, err
		}
		return render.Status(st), !render.Computing(st), nil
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

// maxBody é o limite de tamanho de comentário do GitHub; vale para as duas plataformas.
const maxBody = 65536

func (a *App) writer(ref forge.PRRef) (forge.Writer, error) {
	p, err := a.provider(ref.Repo.Host)
	if err != nil {
		return nil, err
	}
	w, ok := p.(forge.Writer)
	if !ok {
		return nil, fmt.Errorf("%s não aceita escrita", ref.Repo.Host)
	}
	return w, nil
}

// invalidate descarta o cache do PR e da listagem do repositório depois de uma escrita, para a
// próxima leitura já mostrar a mudança.
func (a *App) invalidate(ref forge.PRRef) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for k := range a.cache {
		parts := strings.SplitN(k, "|", 3)
		if len(parts) >= 2 && (parts[1] == ref.String() || parts[0] == "list" && parts[1] == ref.Repo.String()) {
			delete(a.cache, k)
		}
	}
}

// Reply publica na conversa do PR (commentID 0) ou responde na thread do comentário de código.
func (a *App) Reply(ctx context.Context, pr string, commentID int64, body string) (string, error) {
	ref, err := forge.ParsePR(pr)
	if err != nil {
		return "", err
	}
	body = strings.TrimSpace(body)
	switch {
	case body == "":
		return "", fmt.Errorf("comentário vazio")
	case len([]rune(body)) > maxBody:
		return "", fmt.Errorf("comentário com %d caracteres; o limite é %d", len([]rune(body)), maxBody)
	case commentID < 0:
		return "", fmt.Errorf("id de comentário inválido: %d", commentID)
	}
	w, err := a.writer(ref)
	if err != nil {
		return "", err
	}
	var p forge.Posted
	where := "na conversa de " + ref.String()
	if commentID == 0 {
		p, err = w.Comment(ctx, ref, body)
	} else {
		p, err = w.Reply(ctx, ref, commentID, body)
		where = fmt.Sprintf("na thread do #%d em %s", commentID, ref)
	}
	if err != nil {
		return "", err
	}
	a.invalidate(ref)
	return fmt.Sprintf("publicado #%d %s: %s", p.ID, where, p.URL), nil
}

func (a *App) Resolve(ctx context.Context, pr string, commentID int64, resolved bool) (string, error) {
	ref, err := forge.ParsePR(pr)
	if err != nil {
		return "", err
	}
	if commentID <= 0 {
		return "", fmt.Errorf("informe o #id de um comentário da thread (aparece em pr_comments e pr_status)")
	}
	w, err := a.writer(ref)
	if err != nil {
		return "", err
	}
	if err := w.SetResolved(ctx, ref, commentID, resolved); err != nil {
		return "", err
	}
	a.invalidate(ref)
	if resolved {
		return fmt.Sprintf("thread do #%d resolvida em %s", commentID, ref), nil
	}
	return fmt.Sprintf("thread do #%d reaberta em %s", commentID, ref), nil
}

func (a *App) CheckLogs(ctx context.Context, pr, filter string, lines int) (string, error) {
	ref, err := forge.ParsePR(pr)
	if err != nil {
		return "", err
	}
	if lines <= 0 || lines > 200 {
		lines = 40
	}
	return a.cached(fmt.Sprintf("logs|%s|%s|%d", ref, filter, lines), func() (string, error) {
		p, err := a.provider(ref.Repo.Host)
		if err != nil {
			return "", err
		}
		lr, ok := p.(forge.LogReader)
		if !ok {
			return "", fmt.Errorf("%s não expõe logs", ref.Repo.Host)
		}
		fl, err := lr.FailedLogs(ctx, ref, filter, lines)
		if err != nil {
			return "", err
		}
		return render.Logs(ref, fl, filter), nil
	})
}
