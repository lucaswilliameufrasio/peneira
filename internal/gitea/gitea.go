// Package gitea implementa forge.Provider sobre a API REST do Gitea. Sem GraphQL, uma operação faz
// várias chamadas internas (em paralelo), mas o agente recebe uma resposta só.
package gitea

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/lucaswilliameufrasio/peneira/internal/forge"
)

type Client struct {
	// BaseURL é a raiz do Gitea, ex.: https://gitea.example.com
	BaseURL string
	Token   string
	HTTP    *http.Client
}

var errNotFound = errors.New("não encontrado")

// open faz a requisição autenticada e traduz os erros. Em sucesso, quem chama fecha o corpo.
func (c *Client) open(ctx context.Context, method, path string, payload any) (*http.Response, error) {
	var body io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return nil, err
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(c.BaseURL, "/")+"/api/v1"+path, body)
	if err != nil {
		return nil, err
	}
	if c.Token != "" {
		req.Header.Set("Authorization", "token "+c.Token)
	}
	req.Header.Set("Accept", "application/json")
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	hc := c.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 30 * time.Second}
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("gitea indisponível: %w", err)
	}
	if resp.StatusCode < 300 {
		return resp, nil
	}
	defer func() { _ = resp.Body.Close() }()
	msg, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
	switch resp.StatusCode {
	case http.StatusNotFound:
		return nil, errNotFound
	case http.StatusUnauthorized:
		return nil, fmt.Errorf("gitea recusou o token (401); confira PENEIRA_GITEA_TOKEN_FILE")
	case http.StatusForbidden:
		return nil, fmt.Errorf("gitea negou acesso (403) a %s %s", method, path)
	}
	return nil, fmt.Errorf("gitea respondeu %d em %s %s: %s", resp.StatusCode, method, path, apiMessage(msg))
}

// apiMessage extrai o campo "message" do erro do Gitea, quando houver.
func apiMessage(b []byte) string {
	var e struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(b, &e) == nil && e.Message != "" {
		return e.Message
	}
	return strings.TrimSpace(string(b))
}

func (c *Client) do(ctx context.Context, method, path string, payload, out any) error {
	resp, err := c.open(ctx, method, path, payload)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return err
	}
	if out == nil || len(body) == 0 {
		return nil
	}
	return json.Unmarshal(body, out)
}

func (c *Client) get(ctx context.Context, path string, out any) error {
	return c.do(ctx, http.MethodGet, path, nil, out)
}

// getAll pagina até acabar (limite de segurança: 10 páginas de 50).
func getAll[T any](ctx context.Context, c *Client, path string) ([]T, bool, error) {
	var all []T
	sep := "?"
	if strings.Contains(path, "?") {
		sep = "&"
	}
	for page := 1; page <= 10; page++ {
		var batch []T
		if err := c.get(ctx, fmt.Sprintf("%s%slimit=50&page=%d", path, sep, page), &batch); err != nil {
			return nil, false, err
		}
		all = append(all, batch...)
		if len(batch) < 50 {
			return all, false, nil
		}
	}
	return all, true, nil
}

type user struct {
	Login string `json:"login"`
}

func (u *user) name() string {
	if u == nil {
		return "ghost"
	}
	return u.Login
}

type pull struct {
	Number    int       `json:"number"`
	Title     string    `json:"title"`
	State     string    `json:"state"`
	Merged    bool      `json:"merged"`
	Draft     bool      `json:"draft"`
	Mergeable bool      `json:"mergeable"`
	UpdatedAt time.Time `json:"updated_at"`
	User      *user     `json:"user"`
	Base      struct {
		Ref string `json:"ref"`
	} `json:"base"`
	Head struct {
		Ref string `json:"ref"`
		SHA string `json:"sha"`
	} `json:"head"`
	RequestedReviewers []user `json:"requested_reviewers"`
}

func (p pull) toForge(repo forge.Repo) forge.PullRequest {
	state := p.State
	if p.Merged {
		state = "merged"
	}
	m := "conflicting"
	if p.Mergeable {
		m = "mergeable"
	}
	pr := forge.PullRequest{
		Repo: repo, Number: p.Number, Title: p.Title, Author: p.User.name(), State: state,
		Draft: p.Draft, Base: p.Base.Ref, Head: p.Head.Ref, HeadSHA: p.Head.SHA, UpdatedAt: p.UpdatedAt, Mergeable: m,
	}
	for _, r := range p.RequestedReviewers {
		pr.RequestedReviewers = append(pr.RequestedReviewers, r.Login)
	}
	return pr
}

type review struct {
	ID        int64  `json:"id"`
	User      *user  `json:"user"`
	State     string `json:"state"`
	Body      string `json:"body"`
	Dismissed bool   `json:"dismissed"`
	Stale     bool   `json:"stale"`
}

type reviewComment struct {
	ID       int64     `json:"id"`
	Body     string    `json:"body"`
	User     *user     `json:"user"`
	Resolver *user     `json:"resolver"`
	Path     string    `json:"path"`
	Position int       `json:"position"`
	OrigPos  int       `json:"original_position"`
	Created  time.Time `json:"created_at"`
}

type issueComment struct {
	ID      int64     `json:"id"`
	Body    string    `json:"body"`
	User    *user     `json:"user"`
	Created time.Time `json:"created_at"`
}

type protection struct {
	EnableStatusCheck   bool     `json:"enable_status_check"`
	StatusCheckContexts []string `json:"status_check_contexts"`
	RequiredApprovals   int      `json:"required_approvals"`
}

func repoPath(r forge.Repo) string {
	return "/repos/" + url.PathEscape(r.Owner) + "/" + url.PathEscape(r.Name)
}

func (c *Client) pull(ctx context.Context, ref forge.PRRef) (pull, error) {
	var p pull
	err := c.get(ctx, fmt.Sprintf("%s/pulls/%d", repoPath(ref.Repo), ref.Number), &p)
	if errors.Is(err, errNotFound) {
		return p, fmt.Errorf("PR %s não encontrado (ou sem acesso)", ref)
	}
	return p, err
}

func reviewState(s string) string {
	switch s {
	case "APPROVED":
		return "approved"
	case "REQUEST_CHANGES":
		return "changes_requested"
	case "COMMENT":
		return "commented"
	case "PENDING":
		return "pending"
	}
	return strings.ToLower(s)
}

// threads busca os comentários de cada review em paralelo e agrupa por arquivo e linha.
func (c *Client) threads(ctx context.Context, ref forge.PRRef, reviews []review) ([]forge.Thread, error) {
	comments := make([][]reviewComment, len(reviews))
	errs := make([]error, len(reviews))
	sem := make(chan struct{}, 8)
	var wg sync.WaitGroup
	for i, rv := range reviews {
		wg.Add(1)
		go func(i int, id int64) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			errs[i] = c.get(ctx, fmt.Sprintf("%s/pulls/%d/reviews/%d/comments", repoPath(ref.Repo), ref.Number, id), &comments[i])
		}(i, rv.ID)
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}

	type key struct {
		path string
		line int
	}
	byKey := map[key]*forge.Thread{}
	var order []key
	var all []reviewComment
	for _, cs := range comments {
		all = append(all, cs...)
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].Created.Before(all[j].Created) })
	for _, rc := range all {
		line, outdated := rc.Position, false
		if line == 0 {
			line, outdated = rc.OrigPos, true
		}
		k := key{rc.Path, line}
		t, ok := byKey[k]
		if !ok {
			t = &forge.Thread{Path: rc.Path, Line: line, Outdated: outdated}
			byKey[k] = t
			order = append(order, k)
		}
		t.Resolved = t.Resolved || rc.Resolver != nil
		t.Comments = append(t.Comments, forge.Comment{ID: rc.ID, Author: rc.User.name(), Body: rc.Body, Created: rc.Created})
	}
	out := make([]forge.Thread, 0, len(order))
	for _, k := range order {
		out = append(out, *byKey[k])
	}
	return out, nil
}

// decision reproduz o reviewDecision do GitHub: última review válida de cada pessoa.
func decision(reviews []review, required int) string {
	latest := map[string]string{}
	for _, r := range reviews {
		if r.Dismissed || r.State == "PENDING" || r.State == "COMMENT" {
			continue
		}
		latest[r.User.name()] = r.State
	}
	approvals := 0
	for _, s := range latest {
		if s == "REQUEST_CHANGES" {
			return "changes_requested"
		}
		if s == "APPROVED" {
			approvals++
		}
	}
	switch {
	case required > 0 && approvals < required:
		return "review_required"
	case approvals > 0:
		return "approved"
	}
	return ""
}

func checkState(s string) (forge.CheckState, string) {
	switch s {
	case "success":
		return forge.CheckSuccess, ""
	case "pending":
		return forge.CheckPending, ""
	case "skipped":
		return forge.CheckSkipped, ""
	}
	return forge.CheckFailure, s
}

func (c *Client) Status(ctx context.Context, ref forge.PRRef) (forge.Status, error) {
	p, err := c.pull(ctx, ref)
	if err != nil {
		return forge.Status{}, err
	}
	var (
		combined struct {
			Statuses []struct {
				Context string `json:"context"`
				Status  string `json:"status"`
			} `json:"statuses"`
		}
		prot             protection
		reviews          []review
		truncated        bool
		errS, errR, errP error
		wg               sync.WaitGroup
	)
	wg.Add(3)
	go func() {
		defer wg.Done()
		errS = c.get(ctx, fmt.Sprintf("%s/commits/%s/status", repoPath(ref.Repo), url.PathEscape(p.Head.SHA)), &combined)
	}()
	go func() {
		defer wg.Done()
		reviews, truncated, errR = getAll[review](ctx, c, fmt.Sprintf("%s/pulls/%d/reviews", repoPath(ref.Repo), ref.Number))
	}()
	go func() {
		defer wg.Done()
		// Proteção de branch exige permissão de admin; sem ela, segue sem regras obrigatórias.
		errP = c.get(ctx, fmt.Sprintf("%s/branch_protections/%s", repoPath(ref.Repo), url.PathEscape(p.Base.Ref)), &prot)
	}()
	wg.Wait()
	if errS != nil {
		return forge.Status{}, errS
	}
	if errR != nil {
		return forge.Status{}, errR
	}
	_ = errP

	st := forge.Status{PR: p.toForge(ref.Repo), Truncated: truncated}
	st.PR.ChecksKnown = true
	required := map[string]bool{}
	if prot.EnableStatusCheck {
		for _, ctxName := range prot.StatusCheckContexts {
			required[ctxName] = true
		}
	}
	seen := map[string]bool{}
	for _, s := range combined.Statuses {
		state, detail := checkState(s.Status)
		st.PR.Checks = append(st.PR.Checks, forge.Check{Name: s.Context, State: state, Detail: detail, Required: required[s.Context]})
		seen[s.Context] = true
	}
	for name := range required {
		if !seen[name] {
			st.PR.Checks = append(st.PR.Checks, forge.Check{Name: name, State: forge.CheckPending, Required: true, Detail: "ainda não reportado"})
		}
	}
	st.PR.ReviewDecision = decision(reviews, prot.RequiredApprovals)

	threads, err := c.threads(ctx, ref, reviews)
	if err != nil {
		return forge.Status{}, err
	}
	for _, t := range threads {
		if !t.Resolved {
			st.OpenThreads = append(st.OpenThreads, t)
		}
	}
	return st, nil
}

func (c *Client) Discussion(ctx context.Context, ref forge.PRRef) (forge.Discussion, error) {
	var (
		comments   []issueComment
		reviews    []review
		tc, tr     bool
		errC, errR error
		wg         sync.WaitGroup
	)
	wg.Add(2)
	go func() {
		defer wg.Done()
		comments, tc, errC = getAll[issueComment](ctx, c, fmt.Sprintf("%s/issues/%d/comments", repoPath(ref.Repo), ref.Number))
	}()
	go func() {
		defer wg.Done()
		reviews, tr, errR = getAll[review](ctx, c, fmt.Sprintf("%s/pulls/%d/reviews", repoPath(ref.Repo), ref.Number))
	}()
	wg.Wait()
	if err := errors.Join(errC, errR); err != nil {
		if errors.Is(err, errNotFound) {
			return forge.Discussion{}, fmt.Errorf("PR %s não encontrado (ou sem acesso)", ref)
		}
		return forge.Discussion{}, err
	}
	d := forge.Discussion{Truncated: tc || tr}
	for _, ic := range comments {
		d.Conversation = append(d.Conversation, forge.Comment{ID: ic.ID, Author: ic.User.name(), Body: ic.Body, Created: ic.Created})
	}
	for _, r := range reviews {
		d.Reviews = append(d.Reviews, forge.Review{Author: r.User.name(), State: reviewState(r.State), Body: r.Body})
	}
	threads, err := c.threads(ctx, ref, reviews)
	if err != nil {
		return forge.Discussion{}, err
	}
	d.Threads = threads
	return d, nil
}

func (c *Client) ListOpen(ctx context.Context, repo forge.Repo, limit int) ([]forge.PullRequest, error) {
	if limit <= 0 || limit > 50 {
		limit = 30
	}
	var pulls []pull
	err := c.get(ctx, fmt.Sprintf("%s/pulls?state=open&sort=recentupdate&limit=%d", repoPath(repo), limit), &pulls)
	if errors.Is(err, errNotFound) {
		return nil, fmt.Errorf("repositório %s não encontrado (ou sem acesso)", repo)
	}
	if err != nil {
		return nil, err
	}
	out := make([]forge.PullRequest, 0, len(pulls))
	for _, p := range pulls {
		out = append(out, p.toForge(repo))
	}
	return out, nil
}
