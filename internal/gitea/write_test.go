package gitea

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func writeServer(t *testing.T, calls *[]string) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var b map[string]string
		_ = json.NewDecoder(r.Body).Decode(&b)
		*calls = append(*calls, r.Method+" "+r.URL.Path+" "+b["body"])
		switch r.Method + " " + r.URL.Path {
		case "POST /api/v1/repos/o/r/pulls/1/comments/100/replies":
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"id":200,"html_url":"http://g/200"}`)
		case "POST /api/v1/repos/o/r/issues/1/comments":
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"id":201,"html_url":"http://g/201"}`)
		case "POST /api/v1/repos/o/r/pulls/comments/100/resolve", "POST /api/v1/repos/o/r/pulls/comments/100/unresolve":
			w.WriteHeader(http.StatusNoContent)
		case "POST /api/v1/repos/o/r/pulls/comments/101/resolve":
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"message":"comment is not a review comment"}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return &Client{BaseURL: srv.URL, Token: "tok"}
}

func TestWrite(t *testing.T) {
	var calls []string
	c := writeServer(t, &calls)
	ctx := context.Background()
	if p, err := c.Reply(ctx, ref, 100, "feito"); err != nil || p.ID != 200 {
		t.Fatalf("reply: %+v %v", p, err)
	}
	if p, err := c.Comment(ctx, ref, "oi"); err != nil || p.ID != 201 {
		t.Fatalf("comment: %+v %v", p, err)
	}
	if err := c.SetResolved(ctx, ref, 100, true); err != nil {
		t.Fatal(err)
	}
	if err := c.SetResolved(ctx, ref, 100, false); err != nil {
		t.Fatal(err)
	}
	if err := c.SetResolved(ctx, ref, 101, true); err == nil || !strings.Contains(err.Error(), "not a review comment") {
		t.Errorf("mensagem do Gitea deveria aparecer: %v", err)
	}
	if _, err := c.Reply(ctx, ref, 7, "x"); err == nil || !strings.Contains(err.Error(), "#7 não existe") {
		t.Errorf("404: %v", err)
	}
	want := []string{
		"POST /api/v1/repos/o/r/pulls/1/comments/100/replies feito",
		"POST /api/v1/repos/o/r/issues/1/comments oi",
		"POST /api/v1/repos/o/r/pulls/comments/100/resolve ",
		"POST /api/v1/repos/o/r/pulls/comments/100/unresolve ",
	}
	if strings.Join(calls[:4], "\n") != strings.Join(want, "\n") {
		t.Errorf("requisições:\n%s", strings.Join(calls, "\n"))
	}
}

func TestFailedLogsMatchesJobByURLPath(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/repos/o/r/pulls/1":
			_, _ = io.WriteString(w, `{"number":1,"state":"open","head":{"sha":"abc123def456"},"base":{"ref":"main"}}`)
		case "/api/v1/repos/o/r/commits/abc123def456/status":
			_, _ = io.WriteString(w, `{"statuses":[
			 {"context":"ci / test","status":"failure","target_url":"/o/r/actions/runs/9/jobs/1"},
			 {"context":"ci / lint","status":"success","target_url":"/o/r/actions/runs/9/jobs/0"},
			 {"context":"drone","status":"error","target_url":"https://drone/x"}]}`)
		case "/api/v1/repos/o/r/actions/runs":
			if r.URL.Query().Get("head_sha") != "abc123def456" {
				t.Errorf("runs sem filtro de sha: %s", r.URL.RawQuery)
			}
			_, _ = io.WriteString(w, `{"workflow_runs":[{"id":42}]}`)
		case "/api/v1/repos/o/r/actions/runs/42/jobs":
			// o id da API (77) não é o índice da URL web (1): o casamento é pelo caminho
			_, _ = io.WriteString(w, `{"jobs":[{"id":76,"html_url":"http://outro-host/o/r/actions/runs/9/jobs/0"},
			 {"id":77,"html_url":"http://outro-host/o/r/actions/runs/9/jobs/1/"}]}`)
		case "/api/v1/repos/o/r/actions/jobs/77/logs":
			_, _ = io.WriteString(w, "passo 1\nerror: boom\n  ❌  Failure - Main make test\n🏁  Job failed\n")
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	c := &Client{BaseURL: srv.URL}
	fl, err := c.FailedLogs(context.Background(), ref, "", 40)
	if err != nil {
		t.Fatal(err)
	}
	if len(fl.Logs) != 2 {
		t.Fatalf("logs: %+v", fl.Logs)
	}
	test := fl.Logs[0]
	if test.URL != srv.URL+"/o/r/actions/runs/9/jobs/1" || strings.Join(test.Lines, "|") != "passo 1|error: boom|  ❌  Failure - Main make test" {
		t.Errorf("job test: %+v", test)
	}
	if fl.Logs[1].Name != "drone" || fl.Logs[1].Note == "" || fl.Logs[1].State != "error" {
		t.Errorf("status externo: %+v", fl.Logs[1])
	}
}

func TestFailedLogsAnonymousExplainsEveryJob(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/repos/o/r/pulls/1":
			_, _ = io.WriteString(w, `{"number":1,"state":"open","head":{"sha":"abc"},"base":{"ref":"main"}}`)
		case "/api/v1/repos/o/r/commits/abc/status":
			_, _ = io.WriteString(w, `{"statuses":[
			 {"context":"a","status":"failure","target_url":"/o/r/actions/runs/9/jobs/1"},
			 {"context":"b","status":"failure","target_url":"/o/r/actions/runs/9/jobs/2"}]}`)
		default:
			w.WriteHeader(http.StatusUnauthorized)
		}
	}))
	t.Cleanup(srv.Close)
	fl, err := (&Client{BaseURL: srv.URL}).FailedLogs(context.Background(), ref, "", 5)
	if err != nil || len(fl.Logs) != 2 {
		t.Fatalf("%+v %v", fl, err)
	}
	for _, lg := range fl.Logs {
		if !strings.Contains(lg.Note, "exige token") {
			t.Errorf("%s: %q", lg.Name, lg.Note)
		}
	}
}
