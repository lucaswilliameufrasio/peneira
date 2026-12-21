package forge

import (
	"bytes"
	"io"
	"regexp"
	"strings"
)

var (
	ansi      = regexp.MustCompile(`\x1b\[[0-9;?]*[A-Za-z]`)
	timestamp = regexp.MustCompile(`^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(\.\d+)?Z ?`)
	// errorLine só aceita sinais fortes; "error" solto aparece em nome de arquivo, flag e query.
	errorLine = regexp.MustCompile(`(?i)##\[error\]|^\s*(fatal|panic|failed)\b[:\[ ]|(^|\s)error(\[E\d+\])?:|\berror TS\d+|^\s*--- FAIL|^FAIL\b|npm ERR!|exit (code|status) [1-9]|assertion failed|❌`)
	// failureMark marca o fim do passo que falhou; o que vem depois é limpeza do runner.
	failureMark = regexp.MustCompile(`##\[error\]|❌\s+Failure`)
	// Marcadores de agrupamento do runner, sem conteúdo útil.
	noiseLine = regexp.MustCompile(`^##\[(group|endgroup)\]|^::(group|endgroup)::`)
)

// maxErrorLines limita as linhas de erro trazidas de antes do recorte final.
const maxErrorLines = 10

// TailLog limpa o log do runner (cores ANSI, timestamps, marcadores de grupo) e devolve as n linhas
// que terminam no último marcador de falha (##[error] no GitHub, "❌ Failure" no Gitea); sem marcador,
// as últimas n. O que vem depois do marcador é limpeza pós-job e fica de fora. Linhas de erro
// anteriores ao recorte (até 10) vêm antes, porque o erro real costuma aparecer bem antes.
func TailLog(raw string, n int) (lines []string, omitted int) {
	if n <= 0 {
		n = 40
	}
	var clean []string
	for _, l := range strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n") {
		l = strings.TrimRight(timestamp.ReplaceAllString(ansi.ReplaceAllString(l, ""), ""), " \t\r")
		if l == "" || noiseLine.MatchString(l) {
			continue
		}
		clean = append(clean, l)
	}
	end := len(clean)
	for i := len(clean) - 1; i >= 0; i-- {
		if failureMark.MatchString(clean[i]) {
			end = i + 1
			break
		}
	}
	start := max(end-n, 0)
	var errs []string
	for _, l := range clean[:start] {
		if errorLine.MatchString(l) {
			errs = append(errs, l)
		}
	}
	if len(errs) > maxErrorLines {
		errs = errs[len(errs)-maxErrorLines:]
	}
	if len(errs) > 0 {
		lines = append(lines, errs...)
		lines = append(lines, "…")
	}
	lines = append(lines, clean[start:end]...)
	return lines, len(clean) - (end - start) - len(errs)
}

// MaxLogBytes é quanto do fim de um log se guarda. O log inteiro é lido, mas só a cauda fica em memória.
const MaxLogBytes = 1 << 20

// ReadTail lê r até o fim e devolve só os últimos limit bytes, começando numa linha inteira.
func ReadTail(r io.Reader, limit int) (string, error) {
	buf := make([]byte, 0, 2*limit)
	chunk := make([]byte, 64<<10)
	cut := false
	for {
		n, err := r.Read(chunk)
		buf = append(buf, chunk[:n]...)
		if len(buf) > 2*limit {
			buf = append(buf[:0], buf[len(buf)-limit:]...)
			cut = true
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", err
		}
	}
	if len(buf) > limit {
		buf, cut = buf[len(buf)-limit:], true
	}
	if cut {
		if i := bytes.IndexByte(buf, '\n'); i >= 0 {
			buf = buf[i+1:]
		}
	}
	return string(buf), nil
}
