package gitea

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/lucaswilliameufrasio/peneira/internal/forge"
)

type posted struct {
	ID      int64  `json:"id"`
	HTMLURL string `json:"html_url"`
}

func (c *Client) Comment(ctx context.Context, ref forge.PRRef, body string) (forge.Posted, error) {
	var p posted
	err := c.do(ctx, http.MethodPost, fmt.Sprintf("%s/issues/%d/comments", repoPath(ref.Repo), ref.Number), map[string]string{"body": body}, &p)
	if errors.Is(err, errNotFound) {
		return forge.Posted{}, fmt.Errorf("PR %s não encontrado (ou sem acesso)", ref)
	}
	return forge.Posted{ID: p.ID, URL: p.HTMLURL}, err
}

func (c *Client) Reply(ctx context.Context, ref forge.PRRef, commentID int64, body string) (forge.Posted, error) {
	var p posted
	path := fmt.Sprintf("%s/pulls/%d/comments/%d/replies", repoPath(ref.Repo), ref.Number, commentID)
	err := c.do(ctx, http.MethodPost, path, map[string]string{"body": body}, &p)
	if errors.Is(err, errNotFound) {
		return forge.Posted{}, fmt.Errorf("comentário de código #%d não existe em %s; para escrever na conversa, publique sem id", commentID, ref)
	}
	return forge.Posted{ID: p.ID, URL: p.HTMLURL}, err
}

func (c *Client) SetResolved(ctx context.Context, ref forge.PRRef, commentID int64, resolved bool) error {
	action := "unresolve"
	if resolved {
		action = "resolve"
	}
	err := c.do(ctx, http.MethodPost, fmt.Sprintf("%s/pulls/comments/%d/%s", repoPath(ref.Repo), commentID, action), nil, nil)
	if errors.Is(err, errNotFound) {
		return fmt.Errorf("comentário de código #%d não existe em %s", commentID, ref.Repo)
	}
	return err
}

// maxLogs limita quantos logs uma chamada busca.
const maxLogs = 3

type job struct {
	ID      int64  `json:"id"`
	HTMLURL string `json:"html_url"`
}

// jobFinder acha o job do Actions a partir do target_url de um status, comparando pelo caminho da
// URL: o esquema de ids da interface web e o da API não são garantidamente iguais.
type jobFinder struct {
	c      *Client
	repo   forge.Repo
	sha    string
	byPath map[string]int64
	loaded bool
}

func urlPath(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return strings.TrimRight(u.Path, "/")
}

func (f *jobFinder) find(ctx context.Context, target string) (int64, error) {
	if !f.loaded {
		f.loaded = true
		f.byPath = map[string]int64{}
		var runs struct {
			WorkflowRuns []struct {
				ID int64 `json:"id"`
			} `json:"workflow_runs"`
		}
		if err := f.c.get(ctx, fmt.Sprintf("%s/actions/runs?head_sha=%s&limit=20", repoPath(f.repo), url.QueryEscape(f.sha)), &runs); err != nil {
			return 0, err
		}
		for _, r := range runs.WorkflowRuns {
			var jobs struct {
				Jobs []job `json:"jobs"`
			}
			if err := f.c.get(ctx, fmt.Sprintf("%s/actions/runs/%d/jobs?limit=50", repoPath(f.repo), r.ID), &jobs); err != nil {
				return 0, err
			}
			for _, j := range jobs.Jobs {
				f.byPath[urlPath(j.HTMLURL)] = j.ID
			}
		}
	}
	id, ok := f.byPath[urlPath(target)]
	if !ok {
		return 0, fmt.Errorf("job não encontrado para %s", target)
	}
	return id, nil
}

func (c *Client) FailedLogs(ctx context.Context, ref forge.PRRef, filter string, lines int) (forge.FailedLogs, error) {
	p, err := c.pull(ctx, ref)
	if err != nil {
		return forge.FailedLogs{}, err
	}
	var combined struct {
		Statuses []struct {
			Context   string `json:"context"`
			Status    string `json:"status"`
			TargetURL string `json:"target_url"`
		} `json:"statuses"`
	}
	if err := c.get(ctx, fmt.Sprintf("%s/commits/%s/status", repoPath(ref.Repo), url.PathEscape(p.Head.SHA)), &combined); err != nil {
		return forge.FailedLogs{}, err
	}
	out := forge.FailedLogs{PR: p.toForge(ref.Repo)}
	finder := &jobFinder{c: c, repo: ref.Repo, sha: p.Head.SHA}
	for _, s := range combined.Statuses {
		state, detail := checkState(s.Status)
		if state != forge.CheckFailure || !strings.Contains(strings.ToLower(s.Context), strings.ToLower(filter)) {
			continue
		}
		if len(out.Logs) >= maxLogs {
			out.Skipped++
			continue
		}
		lg := forge.CheckLog{Name: s.Context, State: detail, URL: s.TargetURL}
		if strings.HasPrefix(lg.URL, "/") {
			lg.URL = strings.TrimRight(c.BaseURL, "/") + lg.URL
		}
		if !strings.Contains(s.TargetURL, "/actions/runs/") {
			lg.Note = "log fora do Gitea Actions; não disponível pela API"
			out.Logs = append(out.Logs, lg)
			continue
		}
		raw, err := c.jobLog(ctx, ref.Repo, finder, s.TargetURL)
		if err != nil {
			lg.Note = "não consegui ler o log: " + err.Error()
		} else {
			lg.Lines, lg.Omitted = forge.TailLog(raw, lines)
		}
		out.Logs = append(out.Logs, lg)
	}
	return out, nil
}

func (c *Client) jobLog(ctx context.Context, repo forge.Repo, f *jobFinder, target string) (string, error) {
	id, err := f.find(ctx, target)
	if err != nil {
		return "", err
	}
	resp, err := c.open(ctx, http.MethodGet, fmt.Sprintf("%s/actions/jobs/%d/logs", repoPath(repo), id), nil)
	if errors.Is(err, errNotFound) {
		return "", fmt.Errorf("log expirado ou indisponível")
	}
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	return forge.ReadTail(resp.Body, forge.MaxLogBytes)
}
