package app

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/lucaswilliameufrasio/peneira/internal/forge"
)

type countingProvider struct{ status int }

func (p *countingProvider) Status(_ context.Context, ref forge.PRRef) (forge.Status, error) {
	p.status++
	return forge.Status{PR: forge.PullRequest{Repo: ref.Repo, Number: ref.Number, State: "open", Mergeable: "mergeable"}}, nil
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
