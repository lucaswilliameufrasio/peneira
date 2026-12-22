// Package render transforma o modelo do forge em texto curto para agentes. Regra geral: imprimir só o
// que muda uma decisão; valores padrão (não é rascunho, sem conflito...) ficam de fora.
package render

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/lucaswilliameufrasio/peneira/internal/forge"
)

var (
	htmlComment = regexp.MustCompile(`(?s)<!--.*?-->`)
	blankLines  = regexp.MustCompile(`\n{3,}`)
	// picture/svg só carregam ícones; o resto das tags vira texto puro no resumo.
	htmlMedia = regexp.MustCompile(`(?is)<(picture|svg)\b.*?</(picture|svg)>`)
	htmlTag   = regexp.MustCompile(`</?[a-zA-Z][^>]*>`)
)

// Clean remove marcadores HTML invisíveis (bots os usam para metadado) e excesso de linhas em branco.
func Clean(s string) string {
	s = htmlComment.ReplaceAllString(s, "")
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.TrimSpace(blankLines.ReplaceAllString(s, "\n\n"))
}

// Snippet devolve o texto limpo numa linha, cortado em limit runas (0 = sem corte, mantendo quebras).
func Snippet(s string, limit int) string {
	s = Clean(s)
	if limit <= 0 {
		return s
	}
	s = htmlTag.ReplaceAllString(htmlMedia.ReplaceAllString(s, ""), " ")
	s = strings.Join(strings.Fields(s), " ")
	r := []rune(s)
	if len(r) <= limit {
		return s
	}
	return string(r[:limit]) + "…"
}

func indent(s, prefix string) string {
	return prefix + strings.ReplaceAll(s, "\n", "\n"+prefix)
}

func header(pr forge.PullRequest) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s#%d %s", pr.Repo, pr.Number, pr.Title)
	if pr.Head != "" {
		fmt.Fprintf(&b, " [%s → %s]", pr.Head, pr.Base)
	}
	if pr.HeadSHA != "" {
		fmt.Fprintf(&b, " head %s", short(pr.HeadSHA))
	}
	return b.String()
}

func short(sha string) string {
	if len(sha) > 8 {
		return sha[:8]
	}
	return sha
}

type checkSummary struct {
	ok, skipped int
	failing     []forge.Check
	pending     []forge.Check
}

func summarize(checks []forge.Check) checkSummary {
	var s checkSummary
	for _, c := range checks {
		switch c.State {
		case forge.CheckSuccess:
			s.ok++
		case forge.CheckSkipped:
			s.skipped++
		case forge.CheckPending:
			s.pending = append(s.pending, c)
		default:
			s.failing = append(s.failing, c)
		}
	}
	return s
}

func checkLine(c forge.Check) string {
	s := "  - " + c.Name
	if c.Detail != "" {
		s += ": " + strings.ToLower(c.Detail)
	}
	if c.Required {
		s += " [obrigatório]"
	}
	return s
}

// Blockers lista o que a plataforma (ou o estado do PR) impede de mesclar agora.
func Blockers(st forge.Status) []string {
	pr := st.PR
	var out []string
	if pr.State != "open" {
		out = append(out, "PR "+pr.State)
	}
	if pr.Draft {
		out = append(out, "rascunho")
	}
	switch pr.Mergeable {
	case "conflicting":
		out = append(out, "conflito com "+pr.Base)
	case "not_mergeable":
		out = append(out, "não mesclável: conflito com "+pr.Base+" ou verificação ainda em andamento")
	}
	cs := summarize(pr.Checks)
	if n := len(cs.failing); n > 0 {
		out = append(out, fmt.Sprintf("%d check(s) falhando", n))
	}
	if n := len(cs.pending); n > 0 {
		out = append(out, fmt.Sprintf("%d check(s) pendente(s)", n))
	}
	switch pr.ReviewDecision {
	case "changes_requested":
		out = append(out, "mudanças pedidas na revisão")
	case "review_required":
		out = append(out, "falta aprovação obrigatória")
	}
	switch pr.MergeState {
	case "BEHIND":
		out = append(out, "branch atrás de "+pr.Base)
	case "BLOCKED":
		if len(out) == 0 {
			out = append(out, "bloqueado por regra de proteção (a API não diz qual)")
		}
	}
	return out
}

// Computing diz se a plataforma ainda calcula a mergeabilidade e nada mais decide o veredito. Essa
// resposta muda em segundos, então não deve ir para o cache.
func Computing(st forge.Status) bool {
	pr := st.PR
	return len(Blockers(st)) == 0 && (pr.Mergeable != "mergeable" || pr.MergeState == "UNKNOWN")
}

func uncertainties(st forge.Status) []string {
	var out []string
	if Computing(st) {
		out = append(out, "a plataforma ainda calcula se dá para mesclar; consulte de novo em alguns segundos")
	}
	out = append(out, st.Uncertain...)
	if st.Truncated {
		out = append(out, "há mais reviews ou threads do que os lidos")
	}
	return out
}

func Status(st forge.Status) string {
	pr := st.PR
	var b strings.Builder
	b.WriteString(header(pr) + "\n")

	blockers := Blockers(st)
	unsure := uncertainties(st)
	open := len(st.OpenThreads)
	switch {
	case len(blockers) > 0:
		v := strings.Join(blockers, "; ")
		if open > 0 {
			v += fmt.Sprintf("; %d thread(s) aberta(s)", open)
		}
		b.WriteString("veredito: NÃO PRONTO — " + v + "\n")
		if len(unsure) > 0 {
			b.WriteString("não verificado: " + strings.Join(unsure, "; ") + "\n")
		}
	case len(unsure) > 0:
		v := strings.Join(unsure, "; ")
		if open > 0 {
			v += fmt.Sprintf("; %d thread(s) aberta(s)", open)
		}
		b.WriteString("veredito: INDEFINIDO — " + v + "\n")
	case open > 0:
		fmt.Fprintf(&b, "veredito: a plataforma deixa mesclar, mas há %d thread(s) aberta(s)\n", open)
	default:
		b.WriteString("veredito: PRONTO para merge\n")
	}

	plat := []string{"mergeable=" + orDash(pr.Mergeable)}
	if pr.MergeState != "" {
		plat = append(plat, "estado="+pr.MergeState)
	}
	plat = append(plat, "review="+orDash(pr.ReviewDecision))
	b.WriteString("plataforma: " + strings.Join(plat, " · ") + "\n")
	if len(pr.RequestedReviewers) > 0 {
		b.WriteString("revisão pedida a: " + strings.Join(pr.RequestedReviewers, ", ") + "\n")
	}

	switch {
	case !pr.ChecksKnown:
		b.WriteString("checks: não disponíveis\n")
	case len(pr.Checks) == 0:
		b.WriteString("checks: nenhum\n")
	default:
		cs := summarize(pr.Checks)
		line := fmt.Sprintf("checks: %d ok", cs.ok)
		if cs.skipped > 0 {
			line += fmt.Sprintf(", %d ignorado(s)", cs.skipped)
		}
		if len(cs.failing) > 0 {
			line += fmt.Sprintf(", %d falhando", len(cs.failing))
		}
		if len(cs.pending) > 0 {
			line += fmt.Sprintf(", %d pendente(s)", len(cs.pending))
		}
		b.WriteString(line + "\n")
		for _, c := range cs.failing {
			b.WriteString(checkLine(c) + "\n")
		}
		for _, c := range cs.pending {
			b.WriteString(checkLine(c) + " (pendente)\n")
		}
	}

	if open > 0 {
		fmt.Fprintf(&b, "threads abertas (%d):\n", open)
		for _, t := range st.OpenThreads {
			first := forge.Comment{}
			if len(t.Comments) > 0 {
				first = t.Comments[0]
			}
			extra := ""
			if n := len(t.Comments) - 1; n > 0 {
				extra = fmt.Sprintf(" (+%d resp.)", n)
			}
			fmt.Fprintf(&b, "  - %s #%d %s: %s%s\n", location(t), first.ID, first.Author, Snippet(first.Body, 110), extra)
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

func location(t forge.Thread) string {
	loc := t.Path
	if t.Line > 0 {
		loc += fmt.Sprintf(":%d", t.Line)
	}
	if t.Outdated {
		loc += " [desatualizada]"
	}
	return loc
}

func orDash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}

// CommentsOptions controla o volume: por padrão só threads abertas e corpos cortados.
type CommentsOptions struct {
	IncludeResolved bool
	// MaxChars corta cada corpo; 0 mostra o texto inteiro.
	MaxChars int
}

func Comments(ref forge.PRRef, d forge.Discussion, opt CommentsOptions) string {
	var b strings.Builder
	var conv []forge.Comment
	for _, c := range d.Conversation {
		if Clean(c.Body) != "" {
			conv = append(conv, c)
		}
	}
	var reviews []forge.Review
	for _, r := range d.Reviews {
		if Clean(r.Body) != "" || r.State == "approved" || r.State == "changes_requested" {
			reviews = append(reviews, r)
		}
	}
	var shown []forge.Thread
	resolved := 0
	for _, t := range d.Threads {
		if t.Resolved {
			resolved++
			if !opt.IncludeResolved {
				continue
			}
		}
		shown = append(shown, t)
	}

	fmt.Fprintf(&b, "%s — %d comentário(s), %d review(s) com texto ou decisão, %d thread(s) (%d aberta(s), %d resolvida(s))",
		ref, len(conv), len(reviews), len(d.Threads), len(d.Threads)-resolved, resolved)
	if resolved > 0 && !opt.IncludeResolved {
		b.WriteString("; resolvidas ocultas")
	}
	b.WriteString("\n")

	body := func(s string) string {
		if opt.MaxChars <= 0 {
			return "\n" + indent(Clean(s), "    ")
		}
		return " " + Snippet(s, opt.MaxChars)
	}
	if len(conv) > 0 {
		b.WriteString("conversa:\n")
		for _, c := range conv {
			fmt.Fprintf(&b, "  #%d %s:%s\n", c.ID, c.Author, body(c.Body))
		}
	}
	if len(reviews) > 0 {
		b.WriteString("reviews:\n")
		for _, r := range reviews {
			line := fmt.Sprintf("  %s %s", r.Author, r.State)
			if Clean(r.Body) != "" {
				line += ":" + body(r.Body)
			}
			b.WriteString(line + "\n")
		}
	}
	if len(shown) > 0 {
		b.WriteString("threads:\n")
		for _, t := range shown {
			mark := ""
			if t.Resolved {
				mark = " [resolvida]"
			}
			fmt.Fprintf(&b, "  %s%s\n", location(t), mark)
			for _, c := range t.Comments {
				fmt.Fprintf(&b, "    #%d %s:%s\n", c.ID, c.Author, strings.ReplaceAll(body(c.Body), "\n    ", "\n      "))
			}
		}
	}
	if d.Truncated {
		b.WriteString("aviso: havia mais itens do que o limite carregado\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

func List(repo forge.Repo, prs []forge.PullRequest) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s — %d PR(s) aberto(s)\n", repo, len(prs))
	for _, pr := range prs {
		parts := []string{fmt.Sprintf("#%d %s", pr.Number, Snippet(pr.Title, 80)), pr.Author}
		if pr.Draft {
			parts = append(parts, "rascunho")
		}
		switch pr.Mergeable {
		case "conflicting":
			parts = append(parts, "conflito")
		case "not_mergeable":
			parts = append(parts, "não mesclável")
		}
		if pr.ReviewDecision != "" {
			parts = append(parts, "review="+pr.ReviewDecision)
		}
		if pr.ChecksKnown && len(pr.Checks) > 0 {
			cs := summarize(pr.Checks)
			switch {
			case len(cs.failing) > 0:
				parts = append(parts, "checks=falhando")
			case len(cs.pending) > 0:
				parts = append(parts, "checks=pendentes")
			default:
				parts = append(parts, "checks=ok")
			}
		}
		b.WriteString(strings.Join(parts, " · ") + "\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

// Logs mostra o final do log de cada check que falhou, já limpo.
func Logs(ref forge.PRRef, fl forge.FailedLogs, filter string) string {
	var b strings.Builder
	total := len(fl.Logs) + fl.Skipped
	if total == 0 {
		fmt.Fprintf(&b, "%s head %s — nenhum check falhando", ref, short(fl.PR.HeadSHA))
		if filter != "" {
			fmt.Fprintf(&b, " com %q no nome", filter)
		}
		if fl.Truncated {
			b.WriteString(" entre os lidos (há mais checks do que o limite)")
		}
		return b.String()
	}
	fmt.Fprintf(&b, "%s head %s — %d check(s) falhando\n", ref, short(fl.PR.HeadSHA), total)
	for _, lg := range fl.Logs {
		fmt.Fprintf(&b, "== %s", lg.Name)
		if lg.State != "" {
			fmt.Fprintf(&b, " (%s)", lg.State)
		}
		if lg.URL != "" {
			b.WriteString(" " + lg.URL)
		}
		b.WriteString("\n")
		if lg.Note != "" {
			b.WriteString(lg.Note + "\n")
			continue
		}
		if lg.Omitted > 0 {
			fmt.Fprintf(&b, "(%d linha(s) anteriores omitidas)\n", lg.Omitted)
		}
		for _, l := range lg.Lines {
			b.WriteString(l + "\n")
		}
	}
	if fl.Skipped > 0 {
		fmt.Fprintf(&b, "mais %d check(s) falhando sem log buscado; filtre pelo nome para ver outro\n", fl.Skipped)
	}
	if fl.Truncated {
		b.WriteString("aviso: há mais checks do que o limite lido\n")
	}
	return strings.TrimRight(b.String(), "\n")
}
