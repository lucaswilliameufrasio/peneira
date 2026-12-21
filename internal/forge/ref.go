package forge

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

const DefaultHost = "github.com"

type Repo struct {
	Host  string
	Owner string
	Name  string
}

func (r Repo) String() string {
	if r.Host == DefaultHost {
		return r.Owner + "/" + r.Name
	}
	return r.Host + "/" + r.Owner + "/" + r.Name
}

type PRRef struct {
	Repo   Repo
	Number int
}

func (r PRRef) String() string { return fmt.Sprintf("%s#%d", r.Repo, r.Number) }

// ParseRepo aceita "owner/name", "host/owner/name" e URLs http(s).
func ParseRepo(s string) (Repo, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return Repo{}, fmt.Errorf("repositório vazio; use owner/nome ou host/owner/nome")
	}
	host := DefaultHost
	if strings.Contains(s, "://") {
		u, err := url.Parse(s)
		if err != nil {
			return Repo{}, fmt.Errorf("URL inválida %q: %w", s, err)
		}
		host = u.Host
		s = strings.Trim(u.Path, "/")
	} else if parts := strings.Split(strings.Trim(s, "/"), "/"); len(parts) >= 3 && looksLikeHost(parts[0]) {
		host = parts[0]
		s = strings.Join(parts[1:], "/")
	}
	parts := strings.Split(strings.Trim(s, "/"), "/")
	if len(parts) < 2 || parts[0] == "" || parts[1] == "" {
		return Repo{}, fmt.Errorf("repositório %q incompleto; use owner/nome ou host/owner/nome", s)
	}
	return Repo{Host: strings.ToLower(host), Owner: parts[0], Name: strings.TrimSuffix(parts[1], ".git")}, nil
}

func looksLikeHost(s string) bool {
	return s == "localhost" || strings.ContainsAny(s, ".:")
}

// ParsePR aceita "owner/name#48", "host/owner/name#48" e URLs .../pull/48 ou .../pulls/48.
func ParsePR(s string) (PRRef, error) {
	s = strings.TrimSpace(s)
	if i := strings.LastIndex(s, "#"); i >= 0 {
		repo, err := ParseRepo(s[:i])
		if err != nil {
			return PRRef{}, err
		}
		n, err := strconv.Atoi(s[i+1:])
		if err != nil || n <= 0 {
			return PRRef{}, fmt.Errorf("número de PR inválido em %q", s)
		}
		return PRRef{Repo: repo, Number: n}, nil
	}
	for _, sep := range []string{"/pull/", "/pulls/"} {
		if i := strings.LastIndex(s, sep); i >= 0 {
			repo, err := ParseRepo(s[:i])
			if err != nil {
				return PRRef{}, err
			}
			num := strings.SplitN(s[i+len(sep):], "/", 2)[0]
			n, err := strconv.Atoi(num)
			if err != nil || n <= 0 {
				return PRRef{}, fmt.Errorf("número de PR inválido em %q", s)
			}
			return PRRef{Repo: repo, Number: n}, nil
		}
	}
	return PRRef{}, fmt.Errorf("PR %q sem número; use owner/nome#48 ou a URL do PR", s)
}
