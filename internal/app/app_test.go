package app

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/lucaswilliameufrasio/peneira/internal/forge"
)

type countingProvider struct {
	status    int
	mergeable string
}

func (p *countingProvider) Status(_ context.Context, ref forge.PRRef) (forge.Status, error) {
	p.status++
	m := p.mergeable
	if m == "" {
		m = "mergeable"
	}
	return forge.Status{PR: forge.PullRequest{Repo: ref.Repo, Number: ref.Number, State: "open", Mergeable: m}}, nil
}
func (p *countingProvider) Discussion(context.Context, forge.PRRef) (forge.Discussion, error) {
	return forge.Discussion{}, nil
}
func (p *countingProvider) ListOpen(context.Context, forge.Repo, int) ([]forge.PullRequest, error) {
	return nil, nil
}

type oneHost struct{ p forge.Provider }

func (o oneHost) For(string) (forge.Provider, error) { return o.p, nil }

func TestCacheAbsorbsPolling(t *testing.T) {
	p := &countingProvider{}
	a := New(oneHost{p})
	now := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	a.Now = func() time.Time { return now }

	first, err := a.Status(context.Background(), "o/r#1")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 20; i++ {
		now = now.Add(time.Second)
		out, _ := a.Status(context.Background(), "https://github.com/o/r/pull/1")
		if !strings.Contains(out, "(cache de") {
			t.Fatalf("chamada %d deveria vir do cache: %s", i, out)
		}
	}
	if p.status != 1 {
		t.Fatalf("20 repetições em 20s deveriam custar 1 chamada, custaram %d", p.status)
	}
	now = now.Add(15 * time.Second)
	again, _ := a.Status(context.Background(), "o/r#1")
	if p.status != 2 || again != first {
		t.Fatalf("depois do TTL deveria consultar de novo (chamadas=%d)", p.status)
	}
}

type writingProvider struct {
	countingProvider
	posts    []string
	resolved map[int64]bool
}

func (w *writingProvider) Comment(_ context.Context, _ forge.PRRef, body string) (forge.Posted, error) {
	w.posts = append(w.posts, "conv:"+body)
	return forge.Posted{ID: 1, URL: "u1"}, nil
}

func (w *writingProvider) Reply(_ context.Context, _ forge.PRRef, id int64, body string) (forge.Posted, error) {
	w.posts = append(w.posts, fmt.Sprintf("%d:%s", id, body))
	return forge.Posted{ID: 2, URL: "u2"}, nil
}

func (w *writingProvider) SetResolved(_ context.Context, _ forge.PRRef, id int64, r bool) error {
	w.resolved[id] = r
	return nil
}

func TestWritesValidateAndInvalidateCache(t *testing.T) {
	w := &writingProvider{resolved: map[int64]bool{}}
	a := New(oneHost{w})
	ctx := context.Background()

	for _, bad := range []struct {
		id   int64
		body string
		want string
	}{{0, "  \n ", "vazio"}, {-1, "x", "inválido"}, {0, strings.Repeat("é", maxBody+1), "limite"}} {
		if _, err := a.Reply(ctx, "o/r#1", bad.id, bad.body); err == nil || !strings.Contains(err.Error(), bad.want) {
			t.Errorf("%q: %v", bad.want, err)
		}
	}
	if _, err := a.Resolve(ctx, "o/r#1", 0, true); err == nil {
		t.Error("resolve sem id deveria falhar")
	}
	if len(w.posts) != 0 {
		t.Fatalf("validação deveria barrar antes da plataforma: %v", w.posts)
	}

	_, _ = a.Status(ctx, "o/r#1")
	_, _ = a.Status(ctx, "o/other#9")
	out, err := a.Reply(ctx, "o/r#1", 0, " oi ")
	if err != nil || out != "publicado #1 na conversa de o/r#1: u1" {
		t.Fatalf("%q %v", out, err)
	}
	if out, _ := a.Reply(ctx, "o/r#1", 55, "feito"); !strings.Contains(out, "thread do #55") {
		t.Errorf("%q", out)
	}
	// cada escrita, isoladamente, precisa derrubar o cache do PR e só dele
	for name, write := range map[string]func() error{
		"reply":   func() error { _, err := a.Reply(ctx, "o/r#1", 55, "feito"); return err },
		"resolve": func() error { _, err := a.Resolve(ctx, "o/r#1", 55, true); return err },
	} {
		_, _ = a.Status(ctx, "o/r#1")
		_, _ = a.Status(ctx, "o/other#9")
		before := w.status
		if err := write(); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		_, _ = a.Status(ctx, "o/r#1")
		_, _ = a.Status(ctx, "o/other#9")
		if w.status != before+1 {
			t.Errorf("%s: só o PR escrito deveria perder o cache (chamadas novas: %d)", name, w.status-before)
		}
	}
	if !w.resolved[55] {
		t.Error("resolve não chegou ao provider")
	}
	if strings.Join(w.posts, "|") != "conv:oi|55:feito|55:feito" {
		t.Errorf("posts: %v", w.posts)
	}
}

func TestWriteUnsupported(t *testing.T) {
	a := New(oneHost{&countingProvider{}})
	if _, err := a.Reply(context.Background(), "o/r#1", 0, "x"); err == nil || !strings.Contains(err.Error(), "não aceita escrita") {
		t.Errorf("%v", err)
	}
}

func TestComputingIsNotCached(t *testing.T) {
	p := &countingProvider{mergeable: "unknown"}
	a := New(oneHost{p})
	out, _ := a.Status(context.Background(), "o/r#1")
	if !strings.Contains(out, "INDEFINIDO") {
		t.Fatal(out)
	}
	p.mergeable = "mergeable"
	if out, _ = a.Status(context.Background(), "o/r#1"); !strings.Contains(out, "PRONTO para merge") || p.status != 2 {
		t.Errorf("resposta indefinida não pode ficar em cache: %s", out)
	}
}
