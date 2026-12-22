// Package github implementa forge.Provider com uma única query GraphQL por operação.
package github

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/lucaswilliameufrasio/peneira/internal/forge"
)

type Client struct {
	// Endpoint é a URL do GraphQL (https://api.github.com/graphql ou https://host/api/graphql).
	Endpoint string
	// REST é a raiz da API REST (https://api.github.com ou https://host/api/v3).
	REST  string
	Token func(ctx context.Context) (string, error)
	HTTP  *http.Client
}

// EndpointFor devolve a URL GraphQL de github.com ou de um GitHub Enterprise Server.
func EndpointFor(host string) string {
	if host == "" || host == forge.DefaultHost {
		return "https://api.github.com/graphql"
	}
	return "https://" + host + "/api/graphql"
}

// RESTFor devolve a raiz REST de github.com ou de um GitHub Enterprise Server.
func RESTFor(host string) string {
	if host == "" || host == forge.DefaultHost {
		return "https://api.github.com"
	}
	return "https://" + host + "/api/v3"
}

// maxBody limita o que se lê de uma resposta JSON; logs são lidos do fim (ver tail.go).
const maxBody = 16 << 20

// do faz a requisição autenticada e traduz os erros HTTP. Em sucesso, quem chama fecha o corpo.
func (c *Client) do(ctx context.Context, method, url string, payload any) (*http.Response, error) {
	tok, err := c.Token(ctx)
	if err != nil {
		return nil, err
	}
	var body io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return nil, err
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "peneira")
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	hc := c.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 30 * time.Second}
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("GitHub indisponível: %w", err)
	}
	if resp.StatusCode < 300 {
		return resp, nil
	}
	defer func() { _ = resp.Body.Close() }()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	switch {
	case resp.StatusCode == http.StatusUnauthorized:
		return nil, fmt.Errorf("GitHub recusou o token (401); confira GITHUB_TOKEN ou `gh auth status`")
	case resp.StatusCode == http.StatusTooManyRequests ||
		resp.StatusCode == http.StatusForbidden && resp.Header.Get("X-RateLimit-Remaining") == "0":
		return nil, fmt.Errorf("cota do GitHub esgotada (%d); reset em %s", resp.StatusCode, resp.Header.Get("X-RateLimit-Reset"))
	case resp.StatusCode == http.StatusForbidden:
		return nil, fmt.Errorf("GitHub negou a operação (403), falta permissão: %s", firstLine(data))
	case resp.StatusCode == http.StatusNotFound:
		return nil, errNotFound
	}
	return nil, fmt.Errorf("GitHub respondeu %d: %s", resp.StatusCode, firstLine(data))
}

func (c *Client) send(ctx context.Context, method, url string, payload any) ([]byte, error) {
	resp, err := c.do(ctx, method, url, payload)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	return io.ReadAll(io.LimitReader(resp.Body, maxBody))
}

var errNotFound = errors.New("GitHub respondeu 404")

func (c *Client) rest(ctx context.Context, method, path string, payload, out any) error {
	data, err := c.send(ctx, method, strings.TrimRight(c.REST, "/")+path, payload)
	if err != nil {
		return err
	}
	if out == nil || len(data) == 0 {
		return nil
	}
	return json.Unmarshal(data, out)
}

func (c *Client) query(ctx context.Context, q string, vars map[string]any, out any) error {
	data, err := c.send(ctx, http.MethodPost, c.Endpoint, map[string]any{"query": q, "variables": vars})
	if err != nil {
		return err
	}
	var env struct {
		Data   json.RawMessage `json:"data"`
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err := json.Unmarshal(data, &env); err != nil {
		return fmt.Errorf("resposta do GitHub ilegível: %w", err)
	}
	if len(env.Errors) > 0 {
		msgs := make([]string, 0, len(env.Errors))
		for _, e := range env.Errors {
			msgs = append(msgs, e.Message)
		}
		return fmt.Errorf("GitHub: %s", strings.Join(msgs, "; "))
	}
	return json.Unmarshal(env.Data, out)
}

func firstLine(b []byte) string {
	s := strings.TrimSpace(string(b))
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if len(s) > 200 {
		s = s[:200]
	}
	return s
}

type actor struct {
	Login string `json:"login"`
}

func (a *actor) name() string {
	if a == nil {
		return "ghost"
	}
	return a.Login
}

type commentNode struct {
	DatabaseID int64     `json:"databaseId"`
	Author     *actor    `json:"author"`
	Body       string    `json:"body"`
	CreatedAt  time.Time `json:"createdAt"`
}

func (c commentNode) toForge() forge.Comment {
	return forge.Comment{ID: c.DatabaseID, Author: c.Author.name(), Body: c.Body, Created: c.CreatedAt}
}

type threadNode struct {
	IsResolved bool    `json:"isResolved"`
	IsOutdated bool    `json:"isOutdated"`
	Path       string  `json:"path"`
	Line       *int    `json:"line"`
	OrigLine   *int    `json:"originalLine"`
	Comments   connCmt `json:"comments"`
}

type connCmt struct {
	TotalCount int           `json:"totalCount"`
	Nodes      []commentNode `json:"nodes"`
}

func (t threadNode) toForge() forge.Thread {
	line := 0
	if t.Line != nil {
		line = *t.Line
	} else if t.OrigLine != nil {
		line = *t.OrigLine
	}
	th := forge.Thread{Path: t.Path, Line: line, Resolved: t.IsResolved, Outdated: t.IsOutdated}
	for _, c := range t.Comments.Nodes {
		th.Comments = append(th.Comments, c.toForge())
	}
	return th
}

type threadsConn struct {
	TotalCount int          `json:"totalCount"`
	Nodes      []threadNode `json:"nodes"`
}

const threadFields = `isResolved isOutdated path line originalLine`

const statusContexts = `pageInfo{hasNextPage endCursor} nodes{
   ... on CheckRun{name status conclusion isRequired(pullRequestNumber:$n)}
   ... on StatusContext{context state isRequired(pullRequestNumber:$n)}}`

const statusQuery = `query($o:String!,$r:String!,$n:Int!){repository(owner:$o,name:$r){pullRequest(number:$n){
 number title state isDraft mergeable mergeStateStatus reviewDecision baseRefName headRefName headRefOid updatedAt author{login}
 reviewRequests(first:20){nodes{requestedReviewer{... on User{login} ... on Team{slug} ... on Bot{login}}}}
 commits(last:1){nodes{commit{statusCheckRollup{contexts(first:100){` + statusContexts + `}}}}}
 reviewThreads(first:100){totalCount nodes{` + threadFields + ` comments(first:20){totalCount nodes{databaseId author{login} body createdAt}}}}}}}`

type prCore struct {
	Number           int       `json:"number"`
	Title            string    `json:"title"`
	State            string    `json:"state"`
	IsDraft          bool      `json:"isDraft"`
	Mergeable        string    `json:"mergeable"`
	MergeStateStatus string    `json:"mergeStateStatus"`
	ReviewDecision   string    `json:"reviewDecision"`
	BaseRefName      string    `json:"baseRefName"`
	HeadRefName      string    `json:"headRefName"`
	HeadRefOid       string    `json:"headRefOid"`
	UpdatedAt        time.Time `json:"updatedAt"`
	Author           *actor    `json:"author"`
}

func (p prCore) toForge(repo forge.Repo) forge.PullRequest {
	return forge.PullRequest{
		Repo: repo, Number: p.Number, Title: p.Title, Author: p.Author.name(),
		State: strings.ToLower(p.State), Draft: p.IsDraft,
		Base: p.BaseRefName, Head: p.HeadRefName, HeadSHA: p.HeadRefOid, UpdatedAt: p.UpdatedAt,
		Mergeable: strings.ToLower(p.Mergeable), MergeState: p.MergeStateStatus,
		ReviewDecision: strings.ToLower(p.ReviewDecision),
	}
}

type contextNode struct {
	// CheckRun
	Name       string `json:"name"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"`
	// StatusContext
	Context string `json:"context"`
	State   string `json:"state"`

	IsRequired bool `json:"isRequired"`
}

func (n contextNode) toForge() forge.Check {
	if n.Context != "" {
		c := forge.Check{Name: n.Context, Required: n.IsRequired}
		switch n.State {
		case "SUCCESS":
			c.State = forge.CheckSuccess
		case "PENDING", "EXPECTED":
			c.State = forge.CheckPending
		default:
			c.State, c.Detail = forge.CheckFailure, n.State
		}
		return c
	}
	c := forge.Check{Name: n.Name, Required: n.IsRequired}
	switch {
	case n.Status != "COMPLETED":
		c.State = forge.CheckPending
	case n.Conclusion == "SUCCESS":
		c.State = forge.CheckSuccess
	case n.Conclusion == "NEUTRAL" || n.Conclusion == "SKIPPED":
		c.State = forge.CheckSkipped
	default:
		c.State, c.Detail = forge.CheckFailure, n.Conclusion
	}
	return c
}

func vars(ref forge.PRRef) map[string]any {
	return map[string]any{"o": ref.Repo.Owner, "r": ref.Repo.Name, "n": ref.Number}
}

func (c *Client) Status(ctx context.Context, ref forge.PRRef) (forge.Status, error) {
	var data struct {
		Repository *struct {
			PullRequest *struct {
				prCore
				ReviewRequests struct {
					Nodes []struct {
						RequestedReviewer *struct {
							Login string `json:"login"`
							Slug  string `json:"slug"`
						} `json:"requestedReviewer"`
					} `json:"nodes"`
				} `json:"reviewRequests"`
				Commits struct {
					Nodes []struct {
						Commit struct {
							StatusCheckRollup *struct {
								Contexts contextsConn[contextNode] `json:"contexts"`
							} `json:"statusCheckRollup"`
						} `json:"commit"`
					} `json:"nodes"`
				} `json:"commits"`
				ReviewThreads threadsConn `json:"reviewThreads"`
			} `json:"pullRequest"`
		} `json:"repository"`
	}
	if err := c.query(ctx, statusQuery, vars(ref), &data); err != nil {
		return forge.Status{}, err
	}
	if data.Repository == nil || data.Repository.PullRequest == nil {
		return forge.Status{}, fmt.Errorf("PR %s não encontrado (ou sem acesso)", ref)
	}
	p := data.Repository.PullRequest
	st := forge.Status{PR: p.toForge(ref.Repo)}
	st.PR.ChecksKnown = true
	for _, r := range p.ReviewRequests.Nodes {
		if r.RequestedReviewer == nil {
			continue
		}
		name := r.RequestedReviewer.Login
		if name == "" {
			name = "@" + r.RequestedReviewer.Slug
		}
		st.PR.RequestedReviewers = append(st.PR.RequestedReviewers, name)
	}
	if len(p.Commits.Nodes) > 0 && p.Commits.Nodes[0].Commit.StatusCheckRollup != nil {
		nodes, more, err := allContexts(ctx, c, ref, p.HeadRefOid, statusContexts, p.Commits.Nodes[0].Commit.StatusCheckRollup.Contexts)
		if err != nil {
			return forge.Status{}, err
		}
		if more {
			st.Uncertain = append(st.Uncertain, "há mais checks do que os lidos")
		}
		for _, n := range nodes {
			st.PR.Checks = append(st.PR.Checks, n.toForge())
		}
	}
	for _, t := range p.ReviewThreads.Nodes {
		if !t.IsResolved {
			st.OpenThreads = append(st.OpenThreads, t.toForge())
		}
	}
	st.Truncated = p.ReviewThreads.TotalCount > len(p.ReviewThreads.Nodes)
	return st, nil
}

const discussionQuery = `query($o:String!,$r:String!,$n:Int!){repository(owner:$o,name:$r){pullRequest(number:$n){
 comments(last:100){totalCount nodes{databaseId author{login} body createdAt}}
 reviews(last:100){totalCount nodes{author{login} state body}}
 reviewThreads(first:100){totalCount nodes{` + threadFields + ` comments(first:50){totalCount nodes{databaseId author{login} body createdAt}}}}}}}`

func (c *Client) Discussion(ctx context.Context, ref forge.PRRef) (forge.Discussion, error) {
	var data struct {
		Repository *struct {
			PullRequest *struct {
				Comments connCmt `json:"comments"`
				Reviews  struct {
					TotalCount int `json:"totalCount"`
					Nodes      []struct {
						Author *actor `json:"author"`
						State  string `json:"state"`
						Body   string `json:"body"`
					} `json:"nodes"`
				} `json:"reviews"`
				ReviewThreads threadsConn `json:"reviewThreads"`
			} `json:"pullRequest"`
		} `json:"repository"`
	}
	if err := c.query(ctx, discussionQuery, vars(ref), &data); err != nil {
		return forge.Discussion{}, err
	}
	if data.Repository == nil || data.Repository.PullRequest == nil {
		return forge.Discussion{}, fmt.Errorf("PR %s não encontrado (ou sem acesso)", ref)
	}
	p := data.Repository.PullRequest
	var d forge.Discussion
	for _, n := range p.Comments.Nodes {
		d.Conversation = append(d.Conversation, n.toForge())
	}
	for _, r := range p.Reviews.Nodes {
		d.Reviews = append(d.Reviews, forge.Review{Author: r.Author.name(), State: strings.ToLower(r.State), Body: r.Body})
	}
	truncated := p.Comments.TotalCount > len(p.Comments.Nodes) || p.Reviews.TotalCount > len(p.Reviews.Nodes) ||
		p.ReviewThreads.TotalCount > len(p.ReviewThreads.Nodes)
	for _, t := range p.ReviewThreads.Nodes {
		d.Threads = append(d.Threads, t.toForge())
		truncated = truncated || t.Comments.TotalCount > len(t.Comments.Nodes)
	}
	d.Truncated = truncated
	return d, nil
}

const listQuery = `query($o:String!,$r:String!,$first:Int!){repository(owner:$o,name:$r){
 pullRequests(states:OPEN,first:$first,orderBy:{field:UPDATED_AT,direction:DESC}){nodes{
  number title state isDraft mergeable reviewDecision updatedAt author{login}
  commits(last:1){nodes{commit{statusCheckRollup{state}}}}}}}}`

func (c *Client) ListOpen(ctx context.Context, repo forge.Repo, limit int) ([]forge.PullRequest, error) {
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	var data struct {
		Repository *struct {
			PullRequests struct {
				Nodes []struct {
					prCore
					Commits struct {
						Nodes []struct {
							Commit struct {
								StatusCheckRollup *struct {
									State string `json:"state"`
								} `json:"statusCheckRollup"`
							} `json:"commit"`
						} `json:"nodes"`
					} `json:"commits"`
				} `json:"nodes"`
			} `json:"pullRequests"`
		} `json:"repository"`
	}
	err := c.query(ctx, listQuery, map[string]any{"o": repo.Owner, "r": repo.Name, "first": limit}, &data)
	if err != nil {
		return nil, err
	}
	if data.Repository == nil {
		return nil, fmt.Errorf("repositório %s não encontrado (ou sem acesso)", repo)
	}
	var out []forge.PullRequest
	for _, n := range data.Repository.PullRequests.Nodes {
		pr := n.toForge(repo)
		if len(n.Commits.Nodes) > 0 && n.Commits.Nodes[0].Commit.StatusCheckRollup != nil {
			pr.ChecksKnown = true
			pr.Checks = []forge.Check{rollup(n.Commits.Nodes[0].Commit.StatusCheckRollup.State)}
		}
		out = append(out, pr)
	}
	return out, nil
}

// rollup converte o estado agregado da listagem num check sintético.
func rollup(state string) forge.Check {
	c := forge.Check{Name: "rollup"}
	switch state {
	case "SUCCESS":
		c.State = forge.CheckSuccess
	case "PENDING", "EXPECTED":
		c.State = forge.CheckPending
	default:
		c.State = forge.CheckFailure
	}
	return c
}
