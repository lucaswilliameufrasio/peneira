// Package forge define o modelo comum a GitHub e Gitea. Os renderers só conhecem estes tipos,
// por isso a saída é a mesma nas duas plataformas.
package forge

import (
	"context"
	"time"
)

// CheckState é o estado normalizado de um check ou status de commit.
type CheckState string

const (
	CheckSuccess CheckState = "success"
	CheckFailure CheckState = "failure"
	CheckPending CheckState = "pending"
	CheckSkipped CheckState = "skipped"
)

type Check struct {
	Name     string
	State    CheckState
	Required bool
	// Detail é a conclusão original da plataforma (TIMED_OUT, error...), só para falhas.
	Detail string
}

type PullRequest struct {
	Repo      Repo
	Number    int
	Title     string
	Author    string
	State     string // open, closed, merged
	Draft     bool
	Base      string
	Head      string
	HeadSHA   string
	UpdatedAt time.Time
	// Mergeable: mergeable, conflicting, unknown (ainda calculando) ou not_mergeable (o Gitea não
	// distingue conflito de verificação em andamento).
	Mergeable string
	// MergeState vem só do GitHub (CLEAN, BLOCKED, BEHIND, DIRTY, UNSTABLE...). Vazio no Gitea.
	MergeState string
	// ReviewDecision: approved, changes_requested, review_required ou vazio.
	ReviewDecision     string
	RequestedReviewers []string
	// ChecksKnown é falso quando a plataforma não entregou checks (ex.: listagem do Gitea).
	ChecksKnown bool
	Checks      []Check
}

type Comment struct {
	ID      int64
	Author  string
	Body    string
	Created time.Time
}

type Review struct {
	Author string
	State  string // approved, changes_requested, commented, dismissed, pending
	Body   string
}

type Thread struct {
	Path     string
	Line     int
	Resolved bool
	Outdated bool
	Comments []Comment
}

type Discussion struct {
	Conversation []Comment
	Reviews      []Review
	Threads      []Thread
	// Truncated avisa que a plataforma tinha mais itens do que foi carregado.
	Truncated bool
}

// Status junta o que decide um merge: o PR, os checks e as threads ainda abertas.
type Status struct {
	PR          PullRequest
	OpenThreads []Thread
	Truncated   bool
	// Uncertain lista o que não deu para verificar. Com algo aqui o veredito nunca é "PRONTO".
	Uncertain []string
}

type Provider interface {
	Status(ctx context.Context, ref PRRef) (Status, error)
	Discussion(ctx context.Context, ref PRRef) (Discussion, error)
	ListOpen(ctx context.Context, repo Repo, limit int) ([]PullRequest, error)
}
