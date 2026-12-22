package gitea

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/lucaswilliameufrasio/peneira/internal/forge"
)

type commitStatus struct {
	Context   string `json:"context"`
	Status    string `json:"status"`
	TargetURL string `json:"target_url"`
}

const (
	statusPageSize = 50
	maxStatusPages = 20
)

// statuses lê todas as páginas do status combinado (o Gitea devolve só 30 por padrão). Para quando
// uma página não traz nada novo, porque o limite por página é configurável no servidor.
func (c *Client) statuses(ctx context.Context, repo forge.Repo, sha string) (all []commitStatus, truncated bool, err error) {
	seen := map[string]bool{}
	for page := 1; page <= maxStatusPages; page++ {
		var r struct {
			Statuses []commitStatus `json:"statuses"`
		}
		path := fmt.Sprintf("%s/commits/%s/status?limit=%d&page=%d", repoPath(repo), url.PathEscape(sha), statusPageSize, page)
		if err := c.get(ctx, path, &r); err != nil {
			return nil, false, err
		}
		added := false
		for _, s := range r.Statuses {
			if !seen[s.Context] {
				seen[s.Context], added = true, true
				all = append(all, s)
			}
		}
		if !added {
			return all, false, nil
		}
	}
	return all, true, nil
}

// requiredMatcher traduz um padrão de check obrigatório. O Gitea aceita glob, em que * também casa
// com "/". Padrão inválido vira comparação literal.
func requiredMatcher(pattern string) func(string) bool {
	var b strings.Builder
	depth := 0
	rs := []rune(pattern)
	for i := 0; i < len(rs); i++ {
		switch r := rs[i]; {
		case r == '*':
			b.WriteString(".*")
		case r == '?':
			b.WriteString(".")
		case r == '\\' && i+1 < len(rs):
			i++
			b.WriteString(regexp.QuoteMeta(string(rs[i])))
		case r == '[':
			b.WriteString("[")
			if i+1 < len(rs) && rs[i+1] == '!' {
				i++
				b.WriteString("^")
			}
		case r == ']':
			b.WriteString("]")
		case r == '{':
			depth++
			b.WriteString("(?:")
		case r == '}' && depth > 0:
			depth--
			b.WriteString(")")
		case r == ',' && depth > 0:
			b.WriteString("|")
		case r == '-':
			b.WriteString("-")
		default:
			b.WriteString(regexp.QuoteMeta(string(r)))
		}
	}
	re, err := regexp.Compile(`(?s)^(?:` + b.String() + `)$`)
	if err != nil {
		return func(s string) bool { return s == pattern }
	}
	return func(s string) bool { return s == pattern || re.MatchString(s) }
}

// checks normaliza os status e marca os obrigatórios. Padrão obrigatório sem nenhum status vira um
// check pendente, porque o Gitea bloqueia o merge até ele aparecer.
func checks(statuses []commitStatus, patterns []string) []forge.Check {
	out := make([]forge.Check, 0, len(statuses))
	for _, s := range statuses {
		state, detail := checkState(s.Status)
		out = append(out, forge.Check{Name: s.Context, State: state, Detail: detail})
	}
	for _, p := range patterns {
		match, found := requiredMatcher(p), false
		for i := range statuses {
			if match(out[i].Name) {
				out[i].Required, found = true, true
			}
		}
		if !found {
			out = append(out, forge.Check{Name: p, State: forge.CheckPending, Required: true, Detail: "ainda não reportado"})
		}
	}
	return out
}
