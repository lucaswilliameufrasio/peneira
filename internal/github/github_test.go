package github

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/lucaswilliameufrasio/peneira/internal/forge"
)

const statusFixture = `{"data":{"repository":{"pullRequest":{
 "number":48,"title":"feat","state":"OPEN","isDraft":false,"mergeable":"MERGEABLE","mergeStateStatus":"BLOCKED",
 "reviewDecision":"REVIEW_REQUIRED","baseRefName":"main","headRefName":"feat","headRefOid":"abc123def456",
 "updatedAt":"2026-12-21T10:00:00Z","author":{"login":"ana"},
 "reviewRequests":{"nodes":[{"requestedReviewer":{"login":"bia"}},{"requestedReviewer":{"slug":"core"}}]},
 "commits":{"nodes":[{"commit":{"statusCheckRollup":{"contexts":{"nodes":[
   {"name":"build","status":"COMPLETED","conclusion":"SUCCESS","isRequired":true},
   {"name":"test","status":"COMPLETED","conclusion":"TIMED_OUT","isRequired":true},
   {"name":"e2e","status":"IN_PROGRESS","conclusion":null,"isRequired":false},
   {"name":"docs","status":"COMPLETED","conclusion":"SKIPPED","isRequired":false},
   {"context":"ci/legacy","state":"ERROR","isRequired":false}]}}}}]},
 "reviewThreads":{"totalCount":3,"nodes":[
   {"isResolved":true,"isOutdated":false,"path":"a.go","line":1,"originalLine":1,"comments":{"totalCount":1,"nodes":[{"databaseId":1,"author":{"login":"x"},"body":"ok"}]}},
   {"isResolved":false,"isOutdated":true,"path":"b.go","line":null,"originalLine":7,"comments":{"totalCount":1,"nodes":[{"databaseId":2,"author":null,"body":"bug"}]}}]}
}}}}`

func fake(t *testing.T, body string, check func(q string)) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		raw, _ := io.ReadAll(r.Body)
		var req struct {
			Query string `json:"query"`
		}
		_ = json.Unmarshal(raw, &req)
		if check != nil {
			check(req.Query)
		}
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	return &Client{Endpoint: srv.URL, Token: func(context.Context) (string, error) { return "tok", nil }}
}

var ref = forge.PRRef{Repo: forge.Repo{Host: "github.com", Owner: "o", Name: "r"}, Number: 48}

func TestStatusMapsEverythingInOneQuery(t *testing.T) {
	calls := 0
	c := fake(t, statusFixture, func(string) { calls++ })
	st, err := c.Status(context.Background(), ref)
	if err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("esperava 1 chamada, houve %d", calls)
	}
	pr := st.PR
	if pr.ReviewDecision != "review_required" || pr.Mergeable != "mergeable" || pr.MergeState != "BLOCKED" || pr.State != "open" {
		t.Errorf("campos do PR: %+v", pr)
	}
	if strings.Join(pr.RequestedReviewers, ",") != "bia,@core" {
		t.Errorf("revisores: %v", pr.RequestedReviewers)
	}
	want := map[string]forge.CheckState{"build": forge.CheckSuccess, "test": forge.CheckFailure, "e2e": forge.CheckPending,
		"docs": forge.CheckSkipped, "ci/legacy": forge.CheckFailure}
	for _, ch := range pr.Checks {
		if want[ch.Name] != ch.State {
			t.Errorf("check %s: %s", ch.Name, ch.State)
		}
		if ch.Name == "test" && (!ch.Required || ch.Detail != "TIMED_OUT") {
			t.Errorf("test deveria ser obrigatório com detalhe: %+v", ch)
		}
	}
	if len(st.OpenThreads) != 1 || st.OpenThreads[0].Line != 7 || !st.OpenThreads[0].Outdated || st.OpenThreads[0].Comments[0].Author != "ghost" {
		t.Errorf("threads abertas: %+v", st.OpenThreads)
	}
	if !st.Truncated {
		t.Error("totalCount 3 com 2 nós deveria marcar truncado")
	}
}

func TestErrors(t *testing.T) {
	c := fake(t, `{"data":null,"errors":[{"message":"Could not resolve to a Repository"}]}`, nil)
	if _, err := c.Status(context.Background(), ref); err == nil || !strings.Contains(err.Error(), "Could not resolve") {
		t.Errorf("erro GraphQL: %v", err)
	}
	c = fake(t, `{"data":{"repository":{"pullRequest":null}}}`, nil)
	if _, err := c.Discussion(context.Background(), ref); err == nil || !strings.Contains(err.Error(), "não encontrado") {
		t.Errorf("PR ausente: %v", err)
	}
	c.Token = func(context.Context) (string, error) { return "errado", nil }
	if _, err := c.ListOpen(context.Background(), ref.Repo, 10); err == nil || !strings.Contains(err.Error(), "401") {
		t.Errorf("401: %v", err)
	}
}

func TestListUsesRollup(t *testing.T) {
	c := fake(t, `{"data":{"repository":{"pullRequests":{"nodes":[
	 {"number":1,"title":"a","state":"OPEN","isDraft":true,"mergeable":"CONFLICTING","reviewDecision":"APPROVED","author":{"login":"ana"},
	  "commits":{"nodes":[{"commit":{"statusCheckRollup":{"state":"FAILURE"}}}]}},
	 {"number":2,"title":"b","state":"OPEN","isDraft":false,"mergeable":"UNKNOWN","reviewDecision":null,"author":{"login":"bia"},
	  "commits":{"nodes":[{"commit":{"statusCheckRollup":null}}]}}]}}}}`, func(q string) {
		if !strings.Contains(q, "first:$first") {
			t.Errorf("query sem limite: %s", q)
		}
	})
	prs, err := c.ListOpen(context.Background(), ref.Repo, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(prs) != 2 || !prs[0].Draft || prs[0].Checks[0].State != forge.CheckFailure || prs[1].ChecksKnown {
		t.Errorf("lista: %+v", prs)
	}
}

func TestEndpointFor(t *testing.T) {
	if EndpointFor("github.com") != "https://api.github.com/graphql" || EndpointFor("ghe.corp") != "https://ghe.corp/api/graphql" {
		t.Error("endpoint errado")
	}
}
