package gitea

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/lucaswilliameufrasio/peneira/internal/forge"
)

var routes = map[string]string{
	"/api/v1/repos/o/r/pulls/1": `{"number":1,"title":"feat","state":"open","merged":false,"draft":false,"mergeable":true,
	  "user":{"login":"ana"},"base":{"ref":"main"},"head":{"ref":"feat","sha":"abc123def456"},"requested_reviewers":[{"login":"bia"}]}`,
	"/api/v1/repos/o/r/commits/abc123def456/status": `{"state":"failure","statuses":[
	  {"context":"build","status":"success"},{"context":"test","status":"failure"},{"context":"lint","status":"warning"}]}`,
	"/api/v1/repos/o/r/branches/main": `{"enable_status_check":true,"status_check_contexts":["build","deploy-preview"],"required_approvals":2}`,
	"/api/v1/repos/o/r/pulls/1/reviews": `[
	  {"id":10,"user":{"login":"bia"},"state":"APPROVED","body":""},
	  {"id":11,"user":{"login":"caio"},"state":"COMMENT","body":"olhei"},
	  {"id":12,"user":{"login":"ana"},"state":"COMMENT","body":""}]`,
	"/api/v1/repos/o/r/pulls/1/reviews/10/comments": `[]`,
	"/api/v1/repos/o/r/pulls/1/reviews/11/comments": `[
	  {"id":100,"body":"bug aqui","user":{"login":"caio"},"path":"a.go","position":5,"created_at":"2026-12-21T10:00:00Z"},
	  {"id":101,"body":"resolvido","user":{"login":"caio"},"resolver":{"login":"ana"},"path":"b.go","position":0,"original_position":9,"created_at":"2026-12-21T10:01:00Z"}]`,
	"/api/v1/repos/o/r/pulls/1/reviews/12/comments": `[
	  {"id":102,"body":"vou corrigir","user":{"login":"ana"},"path":"a.go","position":5,"created_at":"2026-12-21T11:00:00Z"}]`,
	"/api/v1/repos/o/r/issues/1/comments": `[{"id":7,"body":"<!-- bot -->","user":{"login":"bot"}},{"id":8,"body":"pronto?","user":{"login":"ana"}}]`,
	"/api/v1/repos/o/r/pulls":             `[{"number":1,"title":"feat","state":"open","mergeable":false,"draft":true,"user":{"login":"ana"}}]`,
}

func fake(t *testing.T) (*Client, *atomic.Int32) {
	t.Helper()
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		if r.Header.Get("Authorization") != "token tok" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		body, ok := routes[r.URL.Path]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	return &Client{BaseURL: srv.URL, Token: "tok"}, &n
}

var ref = forge.PRRef{Repo: forge.Repo{Host: "g", Owner: "o", Name: "r"}, Number: 1}

func TestStatus(t *testing.T) {
	c, _ := fake(t)
	st, err := c.Status(context.Background(), ref)
	if err != nil {
		t.Fatal(err)
	}
	if st.PR.ReviewDecision != "review_required" {
		t.Errorf("1 aprovação de 2 exigidas deveria dar review_required, veio %q", st.PR.ReviewDecision)
	}
	got := map[string]forge.Check{}
	for _, c := range st.PR.Checks {
		got[c.Name] = c
	}
	if !got["build"].Required || got["build"].State != forge.CheckSuccess {
		t.Errorf("build: %+v", got["build"])
	}
	if got["test"].State != forge.CheckFailure || got["lint"].State != forge.CheckFailure || got["lint"].Detail != "warning" {
		t.Errorf("falhas: %+v %+v", got["test"], got["lint"])
	}
	if d := got["deploy-preview"]; !d.Required || d.State != forge.CheckPending {
		t.Errorf("check obrigatório ausente deveria aparecer pendente: %+v", d)
	}
	if len(st.OpenThreads) != 1 {
		t.Fatalf("threads abertas: %+v", st.OpenThreads)
	}
	th := st.OpenThreads[0]
	if th.Path != "a.go" || th.Line != 5 || len(th.Comments) != 2 || th.Comments[1].Author != "ana" {
		t.Errorf("resposta deveria cair na mesma thread, em ordem: %+v", th)
	}
}

func TestDiscussion(t *testing.T) {
	c, _ := fake(t)
	d, err := c.Discussion(context.Background(), ref)
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Conversation) != 2 || len(d.Reviews) != 3 || len(d.Threads) != 2 {
		t.Fatalf("discussão: %+v", d)
	}
	var resolved *forge.Thread
	for i := range d.Threads {
		if d.Threads[i].Path == "b.go" {
			resolved = &d.Threads[i]
		}
	}
	if resolved == nil || !resolved.Resolved || !resolved.Outdated || resolved.Line != 9 {
		t.Errorf("thread resolvida/desatualizada: %+v", resolved)
	}
	if d.Reviews[0].State != "approved" || d.Reviews[1].State != "commented" {
		t.Errorf("estados: %+v", d.Reviews)
	}
}

func TestDecision(t *testing.T) {
	r := func(u, s string) review { return review{User: &user{Login: u}, State: s, Official: true} }
	cases := []struct {
		reviews  []review
		required int
		want     string
	}{
		{nil, 0, ""},
		{[]review{{User: &user{Login: "a"}, State: "APPROVED"}}, 1, "review_required"},
		{[]review{{User: &user{Login: "a"}, State: "APPROVED"}}, 0, "approved"},
		{[]review{r("a", "APPROVED")}, 0, "approved"},
		{[]review{r("a", "APPROVED"), r("b", "REQUEST_CHANGES")}, 0, "changes_requested"},
		{[]review{r("b", "REQUEST_CHANGES"), r("b", "APPROVED")}, 1, "approved"},
		{[]review{r("a", "APPROVED"), r("a", "COMMENT")}, 1, "approved"},
		{[]review{{User: &user{Login: "a"}, State: "REQUEST_CHANGES", Dismissed: true}}, 0, ""},
	}
	for i, c := range cases {
		if got := decision(c.reviews, c.required); got != c.want {
			t.Errorf("caso %d: %q, queria %q", i, got, c.want)
		}
	}
}

func TestErrorsAndList(t *testing.T) {
	c, _ := fake(t)
	if _, err := c.Status(context.Background(), forge.PRRef{Repo: ref.Repo, Number: 99}); err == nil || !strings.Contains(err.Error(), "não encontrado") {
		t.Errorf("404: %v", err)
	}
	prs, err := c.ListOpen(context.Background(), ref.Repo, 0)
	if err != nil || len(prs) != 1 || !prs[0].Draft || prs[0].Mergeable != "unknown" || prs[0].ChecksKnown {
		t.Errorf("lista: %+v %v", prs, err)
	}
	c.Token = "errado"
	if _, err := c.ListOpen(context.Background(), ref.Repo, 0); err == nil || !strings.Contains(err.Error(), "401") {
		t.Errorf("401: %v", err)
	}
}
