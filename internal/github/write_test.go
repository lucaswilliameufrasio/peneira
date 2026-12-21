package github

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type gqlReq struct {
	Query     string         `json:"query"`
	Variables map[string]any `json:"variables"`
}

// forgeServer simula REST e GraphQL. gql recebe cada consulta e devolve o JSON de resposta.
func forgeServer(t *testing.T, rest http.HandlerFunc, gql func(gqlReq) string) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.Path == "/graphql" {
			var q gqlReq
			_ = json.NewDecoder(r.Body).Decode(&q)
			_, _ = io.WriteString(w, gql(q))
			return
		}
		rest(w, r)
	}))
	t.Cleanup(srv.Close)
	return &Client{Endpoint: srv.URL + "/graphql", REST: srv.URL, Token: func(context.Context) (string, error) { return "tok", nil }}
}

func TestReplyAndComment(t *testing.T) {
	var got []string
	c := forgeServer(t, func(w http.ResponseWriter, r *http.Request) {
		var b map[string]string
		_ = json.NewDecoder(r.Body).Decode(&b)
		got = append(got, r.Method+" "+r.URL.Path+" "+b["body"])
		switch r.URL.Path {
		case "/repos/o/r/pulls/48/comments/77/replies":
			_, _ = io.WriteString(w, `{"id":900,"html_url":"https://x/900"}`)
		case "/repos/o/r/issues/48/comments":
			_, _ = io.WriteString(w, `{"id":901,"html_url":"https://x/901"}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}, nil)
	p, err := c.Reply(context.Background(), ref, 77, "feito")
	if err != nil || p.ID != 900 || p.URL != "https://x/900" {
		t.Fatalf("reply: %+v %v", p, err)
	}
	if p, err = c.Comment(context.Background(), ref, "oi"); err != nil || p.ID != 901 {
		t.Fatalf("comment: %+v %v", p, err)
	}
	if _, err := c.Reply(context.Background(), ref, 5, "x"); err == nil || !strings.Contains(err.Error(), "#5 não existe") {
		t.Errorf("404 deveria explicar: %v", err)
	}
	want := "POST /repos/o/r/pulls/48/comments/77/replies feito|POST /repos/o/r/issues/48/comments oi"
	if strings.Join(got[:2], "|") != want {
		t.Errorf("requisições: %v", got)
	}
}

func TestSetResolvedPaginatesToFindThread(t *testing.T) {
	var mutations []string
	c := forgeServer(t, nil, func(q gqlReq) string {
		if strings.HasPrefix(q.Query, "mutation") {
			mutations = append(mutations, fmt.Sprintf("%s %v", strings.SplitN(q.Query[strings.Index(q.Query, "{")+1:], "(", 2)[0], q.Variables["id"]))
			return `{"data":{}}`
		}
		if q.Variables["after"] == nil {
			return `{"data":{"repository":{"pullRequest":{"reviewThreads":{"pageInfo":{"hasNextPage":true,"endCursor":"c1"},
			 "nodes":[{"id":"T1","isResolved":false,"comments":{"nodes":[{"databaseId":1}]}}]}}}}}`
		}
		return `{"data":{"repository":{"pullRequest":{"reviewThreads":{"pageInfo":{"hasNextPage":false},
		 "nodes":[{"id":"T2","isResolved":false,"comments":{"nodes":[{"databaseId":2},{"databaseId":3}]}},
		          {"id":"T3","isResolved":true,"comments":{"nodes":[{"databaseId":4}]}}]}}}}}`
	})
	ctx := context.Background()
	if err := c.SetResolved(ctx, ref, 3, true); err != nil {
		t.Fatal(err)
	}
	if err := c.SetResolved(ctx, ref, 4, true); err != nil {
		t.Fatal(err)
	}
	if err := c.SetResolved(ctx, ref, 4, false); err != nil {
		t.Fatal(err)
	}
	if strings.Join(mutations, "|") != "resolveReviewThread T2|unresolveReviewThread T3" {
		t.Errorf("mutações (resolver o já resolvido não deveria chamar nada): %v", mutations)
	}
	if err := c.SetResolved(ctx, ref, 99, true); err == nil || !strings.Contains(err.Error(), "#99") {
		t.Errorf("comentário inexistente: %v", err)
	}
}

func TestFailedLogsFollowsRedirectWithoutLeakingToken(t *testing.T) {
	var leaked string
	storage := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		leaked = r.Header.Get("Authorization")
		_, _ = io.WriteString(w, "2026-12-21T10:00:00.0000000Z compilando\n--- FAIL: TestLogin\n##[error]Process completed with exit code 1.\nPost job cleanup.\n")
	}))
	t.Cleanup(storage.Close)
	storageURL := strings.Replace(storage.URL, "127.0.0.1", "localhost", 1)

	c := forgeServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/repos/o/r/actions/jobs/555/logs" {
			http.Redirect(w, r, storageURL+"/blob", http.StatusFound)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}, func(gqlReq) string {
		return `{"data":{"repository":{"pullRequest":{"number":48,"title":"t","state":"OPEN","headRefOid":"abcdef123456",
		 "commits":{"nodes":[{"commit":{"statusCheckRollup":{"contexts":{"nodes":[
		  {"name":"test","status":"COMPLETED","conclusion":"FAILURE","databaseId":555,"detailsUrl":"https://gh/job/555","checkSuite":{"app":{"slug":"github-actions"}}},
		  {"name":"build","status":"COMPLETED","conclusion":"SUCCESS","databaseId":556,"checkSuite":{"app":{"slug":"github-actions"}}},
		  {"name":"vercel","status":"COMPLETED","conclusion":"FAILURE","databaseId":557,"detailsUrl":"https://vercel/x","checkSuite":{"app":{"slug":"vercel"}}},
		  {"context":"ci/old","state":"ERROR","targetUrl":"https://ci/old"},
		  {"name":"lint","status":"COMPLETED","conclusion":"FAILURE","databaseId":558,"checkSuite":{"app":{"slug":"github-actions"}}}]}}}}]}}}}}`
	})
	fl, err := c.FailedLogs(context.Background(), ref, "", 10)
	if err != nil {
		t.Fatal(err)
	}
	if leaked != "" {
		t.Errorf("token vazou para o armazenamento externo: %q", leaked)
	}
	if len(fl.Logs) != 3 || fl.Skipped != 1 {
		t.Fatalf("esperava 3 logs (limite) e 1 pulado: %+v", fl)
	}
	test := fl.Logs[0]
	if test.Name != "test" || strings.Join(test.Lines, "|") != "compilando|--- FAIL: TestLogin|##[error]Process completed with exit code 1." {
		t.Errorf("log do test: %+v", test)
	}
	if fl.Logs[1].Note == "" || fl.Logs[2].URL != "https://ci/old" || fl.Logs[2].Note == "" {
		t.Errorf("checks externos deveriam vir com nota e URL: %+v", fl.Logs[1:])
	}
	only, _ := c.FailedLogs(context.Background(), ref, "LINT", 10)
	if len(only.Logs) != 1 || only.Logs[0].Name != "lint" || !strings.Contains(only.Logs[0].Note, "expirado") {
		t.Errorf("filtro sem diferenciar maiúsculas e log 404: %+v", only)
	}
}
