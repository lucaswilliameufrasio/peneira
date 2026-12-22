package forge

import "context"

// Posted identifica um comentário recém-publicado.
type Posted struct {
	ID  int64
	URL string
}

// Writer publica na plataforma. Fica separado de Provider para que a parte de leitura possa ser
// usada sem nenhuma permissão de escrita.
type Writer interface {
	// Comment publica na conversa do PR.
	Comment(ctx context.Context, ref PRRef, body string) (Posted, error)
	// Reply responde na thread do comentário de código commentID.
	Reply(ctx context.Context, ref PRRef, commentID int64, body string) (Posted, error)
	// SetResolved resolve ou reabre a thread que contém o comentário commentID.
	SetResolved(ctx context.Context, ref PRRef, commentID int64, resolved bool) error
}

// CheckLog é o final do log de um check que falhou. Lines vazio com Note preenchida quando a
// plataforma não entrega o log pela API (CI externo, por exemplo).
type CheckLog struct {
	Name  string
	State string
	URL   string
	Lines []string
	// Omitted conta as linhas que ficaram fora do recorte.
	Omitted int
	Note    string
}

type FailedLogs struct {
	PR   PullRequest
	Logs []CheckLog
	// Skipped conta checks falhando que passaram do limite e não foram buscados.
	Skipped int
	// Truncated avisa que havia mais checks do que os lidos.
	Truncated bool
}

// LogReader busca o log dos checks que falharam no commit de cabeça do PR. filter, se não vazio,
// restringe aos checks cujo nome o contém.
type LogReader interface {
	FailedLogs(ctx context.Context, ref PRRef, filter string, lines int) (FailedLogs, error)
}
