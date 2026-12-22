package github

import (
	"context"
	"strings"
	"testing"

	"github.com/lucaswilliameufrasio/peneira/internal/forge"
)

func pagedServer(t *testing.T, endless bool, calls *int) *Client {
	return forgeServer(t, nil, func(q gqlReq) string {
		*calls++
		if q.Variables["after"] == nil {
			return `{"data":{"repository":{"pullRequest":{"number":48,"state":"OPEN","mergeable":"MERGEABLE","headRefOid":"abc",
			 "commits":{"nodes":[{"commit":{"statusCheckRollup":{"contexts":{"pageInfo":{"hasNextPage":true,"endCursor":"c1"},
			 "nodes":[{"name":"a","status":"COMPLETED","conclusion":"SUCCESS"}]}}}}]}}}}}`
		}
		if q.Variables["sha"] != "abc" || !strings.Contains(q.Query, "object(oid:$sha)") {
			t.Errorf("página seguinte deveria ser lida pelo SHA: %v", q.Variables)
		}
		next := "false"
		if endless {
			next = "true"
		}
		return `{"data":{"repository":{"object":{"statusCheckRollup":{"contexts":{"pageInfo":{"hasNextPage":` + next + `,"endCursor":"c2"},
		 "nodes":[{"context":"ci/last","state":"FAILURE","targetUrl":"https://ci/last"}]}}}}}}`
	})
}

func TestChecksBeyondFirstPage(t *testing.T) {
	calls := 0
	c := pagedServer(t, false, &calls)
	st, err := c.Status(context.Background(), ref)
	if err != nil {
		t.Fatal(err)
	}
	if calls != 2 || len(st.PR.Checks) != 2 || st.PR.Checks[1].State != forge.CheckFailure || len(st.Uncertain) != 0 {
		t.Errorf("falha da segunda página: calls=%d %+v %v", calls, st.PR.Checks, st.Uncertain)
	}
	fl, err := c.FailedLogs(context.Background(), ref, "", 5)
	if err != nil || len(fl.Logs) != 1 || fl.Logs[0].Name != "ci/last" {
		t.Errorf("logs: %+v %v", fl, err)
	}
}

func TestChecksPageLimitIsReported(t *testing.T) {
	calls := 0
	st, err := pagedServer(t, true, &calls).Status(context.Background(), ref)
	if err != nil || calls != maxContextPages || len(st.Uncertain) != 1 {
		t.Errorf("calls=%d uncertain=%v err=%v", calls, st.Uncertain, err)
	}
}
