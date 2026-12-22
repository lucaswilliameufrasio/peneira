package gitea

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/lucaswilliameufrasio/peneira/internal/forge"
)

func TestRequiredMatcher(t *testing.T) {
	cases := []struct {
		pattern, name string
		want          bool
	}{
		{"build", "build", true},
		{"build", "build2", false},
		{"ci/*", "ci/test (push)", true},
		{"ci/*", "ci/a/b", true},
		{"ci/*", "xci/a", false},
		{"ci / test (pull_request)", "ci / test (pull_request)", true},
		{"v1.0", "v1x0", false},
		{"ci/{lint,test}", "ci/test", true},
		{"ci/{lint,test}", "ci/e2e", false},
		{"job-[0-9]", "job-7", true},
		{"job-[!0-9]", "job-7", false},
		{"a?c", "abc", true},
		{`a\*`, "a*", true},
		{`a\*`, "abc", false},
		{"quebrado[", "quebrado[", true},
	}
	for _, c := range cases {
		if got := requiredMatcher(c.pattern)(c.name); got != c.want {
			t.Errorf("%q x %q: %t", c.pattern, c.name, got)
		}
	}
}

func TestChecksGlobRequired(t *testing.T) {
	out := checks([]commitStatus{{Context: "ci/a", Status: "success"}, {Context: "ci/b", Status: "failure"}, {Context: "x", Status: "success"}},
		[]string{"ci/*", "deploy/*"})
	if len(out) != 4 || !out[0].Required || !out[1].Required || out[2].Required {
		t.Fatalf("%+v", out)
	}
	if out[3].Name != "deploy/*" || out[3].State != forge.CheckPending {
		t.Errorf("padrão sem status deveria ficar pendente: %+v", out[3])
	}
}

func TestStatusPaginatesAndReportsUnreadableRules(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/pulls/1"):
			_, _ = io.WriteString(w, `{"number":1,"state":"open","mergeable":true,"base":{"ref":"main"},"head":{"sha":"abc"}}`)
		case strings.HasSuffix(r.URL.Path, "/reviews"):
			_, _ = io.WriteString(w, `[]`)
		case strings.HasSuffix(r.URL.Path, "/commits/abc/status"):
			// servidor com teto de 30 por página, menor que o limit pedido
			var page int
			_, _ = fmt.Sscan(r.URL.Query().Get("page"), &page)
			st := []commitStatus{}
			for i := (page - 1) * 30; i < page*30 && i < 65; i++ {
				s := commitStatus{Context: fmt.Sprintf("ci/%d", i), Status: "success"}
				if i == 64 {
					s.Status = "failure"
				}
				st = append(st, s)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"statuses": st})
		default:
			w.WriteHeader(http.StatusForbidden)
		}
	}))
	t.Cleanup(srv.Close)
	st, err := (&Client{BaseURL: srv.URL}).Status(context.Background(), ref)
	if err != nil {
		t.Fatal(err)
	}
	if len(st.PR.Checks) != 65 || st.PR.Checks[64].State != forge.CheckFailure {
		t.Errorf("a falha da última página sumiu: %d checks", len(st.PR.Checks))
	}
	if len(st.Uncertain) != 1 || !strings.Contains(st.Uncertain[0], "regras de main") {
		t.Errorf("regra ilegível deveria ser avisada: %v", st.Uncertain)
	}
}

func TestMergeableMapping(t *testing.T) {
	for _, c := range []struct {
		p    pull
		want string
	}{{pull{Mergeable: true}, "mergeable"}, {pull{}, "not_mergeable"}, {pull{Draft: true}, "unknown"}} {
		if got := c.p.toForge(ref.Repo).Mergeable; got != c.want {
			t.Errorf("%+v: %s", c.p, got)
		}
	}
}
