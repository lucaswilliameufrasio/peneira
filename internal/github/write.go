package github

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/lucaswilliameufrasio/peneira/internal/forge"
)

func repoPath(r forge.Repo) string {
	return "/repos/" + url.PathEscape(r.Owner) + "/" + url.PathEscape(r.Name)
}

type posted struct {
	ID      int64  `json:"id"`
	HTMLURL string `json:"html_url"`
}

func (c *Client) Comment(ctx context.Context, ref forge.PRRef, body string) (forge.Posted, error) {
	var p posted
	err := c.rest(ctx, http.MethodPost, fmt.Sprintf("%s/issues/%d/comments", repoPath(ref.Repo), ref.Number), map[string]string{"body": body}, &p)
	if errors.Is(err, errNotFound) {
		return forge.Posted{}, fmt.Errorf("PR %s não encontrado (ou sem acesso)", ref)
	}
	return forge.Posted{ID: p.ID, URL: p.HTMLURL}, err
}

func (c *Client) Reply(ctx context.Context, ref forge.PRRef, commentID int64, body string) (forge.Posted, error) {
	var p posted
	path := fmt.Sprintf("%s/pulls/%d/comments/%d/replies", repoPath(ref.Repo), ref.Number, commentID)
	err := c.rest(ctx, http.MethodPost, path, map[string]string{"body": body}, &p)
	if errors.Is(err, errNotFound) {
		return forge.Posted{}, fmt.Errorf("comentário de código #%d não existe em %s; para escrever na conversa, publique sem id", commentID, ref)
	}
	return forge.Posted{ID: p.ID, URL: p.HTMLURL}, err
}

const threadIDQuery = `query($o:String!,$r:String!,$n:Int!,$after:String){repository(owner:$o,name:$r){pullRequest(number:$n){
 reviewThreads(first:100,after:$after){pageInfo{hasNextPage endCursor} nodes{id isResolved comments(first:100){nodes{databaseId}}}}}}}`

// threadOf acha o id GraphQL da thread que contém o comentário (o REST não expõe a thread).
func (c *Client) threadOf(ctx context.Context, ref forge.PRRef, commentID int64) (id string, resolved bool, err error) {
	var after *string
	for page := 0; page < 10; page++ {
		var data struct {
			Repository *struct {
				PullRequest *struct {
					ReviewThreads struct {
						PageInfo struct {
							HasNextPage bool   `json:"hasNextPage"`
							EndCursor   string `json:"endCursor"`
						} `json:"pageInfo"`
						Nodes []struct {
							ID         string `json:"id"`
							IsResolved bool   `json:"isResolved"`
							Comments   struct {
								Nodes []struct {
									DatabaseID int64 `json:"databaseId"`
								} `json:"nodes"`
							} `json:"comments"`
						} `json:"nodes"`
					} `json:"reviewThreads"`
				} `json:"pullRequest"`
			} `json:"repository"`
		}
		v := vars(ref)
		v["after"] = after
		if err := c.query(ctx, threadIDQuery, v, &data); err != nil {
			return "", false, err
		}
		if data.Repository == nil || data.Repository.PullRequest == nil {
			return "", false, fmt.Errorf("PR %s não encontrado (ou sem acesso)", ref)
		}
		rt := data.Repository.PullRequest.ReviewThreads
		for _, t := range rt.Nodes {
			for _, cm := range t.Comments.Nodes {
				if cm.DatabaseID == commentID {
					return t.ID, t.IsResolved, nil
				}
			}
		}
		if !rt.PageInfo.HasNextPage {
			break
		}
		cursor := rt.PageInfo.EndCursor
		after = &cursor
	}
	return "", false, fmt.Errorf("nenhuma thread de %s contém o comentário #%d", ref, commentID)
}

func (c *Client) SetResolved(ctx context.Context, ref forge.PRRef, commentID int64, resolved bool) error {
	id, current, err := c.threadOf(ctx, ref, commentID)
	if err != nil {
		return err
	}
	if current == resolved {
		return nil
	}
	mutation := "unresolveReviewThread"
	if resolved {
		mutation = "resolveReviewThread"
	}
	q := `mutation($id:ID!){` + mutation + `(input:{threadId:$id}){thread{isResolved}}}`
	var out map[string]any
	return c.query(ctx, q, map[string]any{"id": id}, &out)
}

// maxLogs limita quantos logs uma chamada busca: cada log é uma requisição e muitos tokens.
const maxLogs = 3

const logContexts = `pageInfo{hasNextPage endCursor} nodes{
   ... on CheckRun{name status conclusion databaseId detailsUrl checkSuite{app{slug}}}
   ... on StatusContext{context state targetUrl}}`

type logNode struct {
	contextNode
	DatabaseID int64  `json:"databaseId"`
	DetailsURL string `json:"detailsUrl"`
	TargetURL  string `json:"targetUrl"`
	CheckSuite *struct {
		App *struct {
			Slug string `json:"slug"`
		} `json:"app"`
	} `json:"checkSuite"`
}

const logsQuery = `query($o:String!,$r:String!,$n:Int!){repository(owner:$o,name:$r){pullRequest(number:$n){
 number title state isDraft mergeable baseRefName headRefName headRefOid author{login}
 commits(last:1){nodes{commit{statusCheckRollup{contexts(first:100){` + logContexts + `}}}}}}}}`

func (c *Client) FailedLogs(ctx context.Context, ref forge.PRRef, filter string, lines int) (forge.FailedLogs, error) {
	var data struct {
		Repository *struct {
			PullRequest *struct {
				prCore
				Commits struct {
					Nodes []struct {
						Commit struct {
							StatusCheckRollup *struct {
								Contexts contextsConn[logNode] `json:"contexts"`
							} `json:"statusCheckRollup"`
						} `json:"commit"`
					} `json:"nodes"`
				} `json:"commits"`
			} `json:"pullRequest"`
		} `json:"repository"`
	}
	if err := c.query(ctx, logsQuery, vars(ref), &data); err != nil {
		return forge.FailedLogs{}, err
	}
	if data.Repository == nil || data.Repository.PullRequest == nil {
		return forge.FailedLogs{}, fmt.Errorf("PR %s não encontrado (ou sem acesso)", ref)
	}
	p := data.Repository.PullRequest
	out := forge.FailedLogs{PR: p.toForge(ref.Repo)}
	if len(p.Commits.Nodes) == 0 || p.Commits.Nodes[0].Commit.StatusCheckRollup == nil {
		return out, nil
	}
	nodes, more, err := allContexts(ctx, c, ref, p.HeadRefOid, logContexts, p.Commits.Nodes[0].Commit.StatusCheckRollup.Contexts)
	if err != nil {
		return forge.FailedLogs{}, err
	}
	out.Truncated = more
	for _, n := range nodes {
		ch := n.toForge()
		if ch.State != forge.CheckFailure || !strings.Contains(strings.ToLower(ch.Name), strings.ToLower(filter)) {
			continue
		}
		if len(out.Logs) >= maxLogs {
			out.Skipped++
			continue
		}
		lg := forge.CheckLog{Name: ch.Name, State: strings.ToLower(ch.Detail), URL: n.DetailsURL}
		if n.TargetURL != "" {
			lg.URL = n.TargetURL
		}
		isActions := n.CheckSuite != nil && n.CheckSuite.App != nil && n.CheckSuite.App.Slug == "github-actions"
		if !isActions || n.DatabaseID == 0 {
			lg.Note = "log fora do GitHub Actions; não disponível pela API"
			out.Logs = append(out.Logs, lg)
			continue
		}
		raw, err := c.jobLog(ctx, ref.Repo, n.DatabaseID)
		if err != nil {
			lg.Note = "não consegui ler o log: " + err.Error()
		} else {
			lg.Lines, lg.Omitted = forge.TailLog(raw, lines)
		}
		out.Logs = append(out.Logs, lg)
	}
	return out, nil
}

// jobLog lê o log do job; no Actions o id do check run é o id do job. A API redireciona para um
// armazenamento externo e o cliente HTTP do Go não repassa o token nesse salto de domínio.
func (c *Client) jobLog(ctx context.Context, repo forge.Repo, jobID int64) (string, error) {
	resp, err := c.do(ctx, http.MethodGet, fmt.Sprintf("%s%s/actions/jobs/%d/logs", strings.TrimRight(c.REST, "/"), repoPath(repo), jobID), nil)
	if errors.Is(err, errNotFound) {
		return "", fmt.Errorf("log expirado ou indisponível")
	}
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	return forge.ReadTail(resp.Body, forge.MaxLogBytes)
}
