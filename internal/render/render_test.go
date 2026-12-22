package render

import (
	"strings"
	"testing"

	"github.com/lucaswilliameufrasio/peneira/internal/forge"
)

func basePR() forge.PullRequest {
	return forge.PullRequest{
		Repo: forge.Repo{Host: "github.com", Owner: "o", Name: "r"}, Number: 1, Title: "t", State: "open",
		Base: "main", Head: "feat", HeadSHA: "0123456789abcdef", Mergeable: "mergeable", ChecksKnown: true,
		Checks: []forge.Check{{Name: "build", State: forge.CheckSuccess}},
	}
}

func TestStatusVerdict(t *testing.T) {
	cases := []struct {
		name string
		mut  func(*forge.Status)
		want string
	}{
		{"pronto", func(*forge.Status) {}, "veredito: PRONTO para merge"},
		{"threads abertas não bloqueiam a plataforma", func(s *forge.Status) {
			s.OpenThreads = []forge.Thread{{Path: "a.go", Line: 3, Comments: []forge.Comment{{ID: 9, Author: "x", Body: "corrige"}}}}
		}, "a plataforma deixa mesclar, mas há 1 thread(s) aberta(s)"},
		{"conflito", func(s *forge.Status) { s.PR.Mergeable = "conflicting" }, "NÃO PRONTO — conflito com main"},
		{"check falhando obrigatório", func(s *forge.Status) {
			s.PR.Checks = append(s.PR.Checks, forge.Check{Name: "test", State: forge.CheckFailure, Detail: "TIMED_OUT", Required: true})
		}, "1 check(s) falhando"},
		{"rascunho e mudanças", func(s *forge.Status) { s.PR.Draft = true; s.PR.ReviewDecision = "changes_requested" }, "rascunho; mudanças pedidas"},
		{"bloqueio sem motivo exposto", func(s *forge.Status) { s.PR.MergeState = "BLOCKED" }, "regra de proteção"},
		{"mergeabilidade em cálculo", func(s *forge.Status) { s.PR.Mergeable = "unknown" }, "INDEFINIDO — a plataforma ainda calcula"},
		{"estado do GitHub em cálculo", func(s *forge.Status) { s.PR.MergeState = "UNKNOWN" }, "INDEFINIDO — a plataforma ainda calcula"},
		{"regras não lidas", func(s *forge.Status) { s.Uncertain = []string{"sem regras"} }, "INDEFINIDO — sem regras"},
		{"threads além do limite", func(s *forge.Status) { s.Truncated = true }, "INDEFINIDO — há mais reviews ou threads"},
		{"bloqueio vence a dúvida", func(s *forge.Status) { s.PR.Draft = true; s.Uncertain = []string{"sem regras"} }, "NÃO PRONTO — rascunho\nnão verificado: sem regras"},
		{"gitea não mesclável", func(s *forge.Status) { s.PR.Mergeable = "not_mergeable" }, "NÃO PRONTO — não mesclável"},
		{"fechado", func(s *forge.Status) { s.PR.State = "merged" }, "PR merged"},
	}
	for _, c := range cases {
		st := forge.Status{PR: basePR()}
		c.mut(&st)
		out := Status(st)
		if !strings.Contains(out, c.want) {
			t.Errorf("%s: saída sem %q:\n%s", c.name, c.want, out)
		}
	}
}

func TestStatusListsOnlyProblemChecks(t *testing.T) {
	st := forge.Status{PR: basePR()}
	st.PR.Checks = append(st.PR.Checks,
		forge.Check{Name: "lint", State: forge.CheckFailure, Detail: "FAILURE", Required: true},
		forge.Check{Name: "e2e", State: forge.CheckPending},
		forge.Check{Name: "docs", State: forge.CheckSkipped})
	out := Status(st)
	for _, want := range []string{"checks: 1 ok, 1 ignorado(s), 1 falhando, 1 pendente(s)", "  - lint: failure [obrigatório]", "  - e2e (pendente)"} {
		if !strings.Contains(out, want) {
			t.Errorf("saída sem %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "  - build") || strings.Contains(out, "  - docs") {
		t.Errorf("checks ok/ignorados não deveriam ser listados:\n%s", out)
	}
}

func TestCommentsHidesResolvedAndNoise(t *testing.T) {
	ref := forge.PRRef{Repo: forge.Repo{Host: "github.com", Owner: "o", Name: "r"}, Number: 1}
	d := forge.Discussion{
		Conversation: []forge.Comment{{ID: 1, Author: "bot", Body: "<!-- só metadado -->"}, {ID: 2, Author: "ana", Body: "oi"}},
		Reviews:      []forge.Review{{Author: "bot", State: "commented"}, {Author: "bia", State: "approved"}},
		Threads: []forge.Thread{
			{Path: "a.go", Line: 1, Resolved: true, Comments: []forge.Comment{{ID: 3, Author: "x", Body: "velho"}}},
			{Path: "b.go", Line: 2, Comments: []forge.Comment{{ID: 4, Author: "y", Body: strings.Repeat("z", 500)}}},
		},
	}
	out := Comments(ref, d, CommentsOptions{MaxChars: 50})
	for _, bad := range []string{"#1 bot", "velho", "bot commented", strings.Repeat("z", 51)} {
		if strings.Contains(out, bad) {
			t.Errorf("não deveria conter %q:\n%s", bad, out)
		}
	}
	for _, want := range []string{"#2 ana: oi", "bia approved", "b.go:2", "1 aberta(s), 1 resolvida(s)); resolvidas ocultas"} {
		if !strings.Contains(out, want) {
			t.Errorf("saída sem %q:\n%s", want, out)
		}
	}
	all := Comments(ref, d, CommentsOptions{IncludeResolved: true})
	if !strings.Contains(all, "a.go:1 [resolvida]") || !strings.Contains(all, strings.Repeat("z", 500)) {
		t.Errorf("modo completo deveria mostrar resolvidas e texto inteiro:\n%s", all)
	}
}

func TestSnippetStripsHTML(t *testing.T) {
	in := "### Título\n<details open><summary><strong>2 itens</strong></summary>\n<picture><source srcset=\"x\"><img src=\"y\"></picture> texto</details>"
	got := Snippet(in, 200)
	if strings.ContainsAny(got, "<>") || !strings.Contains(got, "2 itens") || !strings.Contains(got, "texto") {
		t.Errorf("snippet inesperado: %q", got)
	}
}

func TestListOmitsDefaults(t *testing.T) {
	a, b := basePR(), basePR()
	a.Author = "ana"
	b.Number, b.Author, b.Draft, b.Mergeable = 2, "bia", true, "conflicting"
	b.Checks = []forge.Check{{Name: "rollup", State: forge.CheckFailure}}
	out := List(a.Repo, []forge.PullRequest{a, b})
	lines := strings.Split(out, "\n")
	if lines[1] != "#1 t · ana · checks=ok" {
		t.Errorf("linha 1: %q", lines[1])
	}
	if lines[2] != "#2 t · bia · rascunho · conflito · checks=falhando" {
		t.Errorf("linha 2: %q", lines[2])
	}
}
