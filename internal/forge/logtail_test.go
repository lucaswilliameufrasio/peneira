package forge

import (
	"fmt"
	"io"
	"strings"
	"testing"
)

func numbered(prefix string, n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprintf("%s %d", prefix, i+1)
	}
	return out
}

func TestTailLogAnchorsOnFailureAndDropsCleanup(t *testing.T) {
	var raw []string
	raw = append(raw, "2026-12-21T05:51:18.1234567Z ##[group]Run tests", "\x1b[31mcompilando\x1b[0m")
	raw = append(raw, numbered("build", 50)...)
	raw = append(raw, "error[E0308]: mismatched types", "  expect-error: false", "Extracting error.html")
	raw = append(raw, numbered("test", 20)...)
	raw = append(raw, "##[error]Process completed with exit code 1.", "Post job cleanup.")
	raw = append(raw, numbered("[command]/usr/bin/git config --unset", 30)...)

	lines, omitted := TailLog(strings.Join(raw, "\n"), 5)
	got := strings.Join(lines, "\n")
	want := "error[E0308]: mismatched types\n…\ntest 17\ntest 18\ntest 19\ntest 20\n##[error]Process completed with exit code 1."
	if got != want {
		t.Fatalf("recorte:\n%s\n--- queria:\n%s", got, want)
	}
	for _, bad := range []string{"expect-error", "error.html", "git config", "##[group]", "\x1b["} {
		if strings.Contains(got, bad) {
			t.Errorf("não deveria conter %q", bad)
		}
	}
	// 1 compilando + 50 build + 2 falsos positivos + 16 test + 31 pós-falha
	if omitted != 100 {
		t.Errorf("omitidas: %d", omitted)
	}
}

func TestTailLogWithoutMarkerUsesEnd(t *testing.T) {
	lines, omitted := TailLog(strings.Join(numbered("linha", 10), "\n"), 3)
	if strings.Join(lines, ",") != "linha 8,linha 9,linha 10" || omitted != 7 {
		t.Errorf("%v %d", lines, omitted)
	}
	short, omitted := TailLog("a\n\nb", 40)
	if len(short) != 2 || omitted != 0 {
		t.Errorf("log curto: %v %d", short, omitted)
	}
}

func TestTailLogGiteaMarker(t *testing.T) {
	raw := strings.Join(append(numbered("passo", 10), "  ❌  Failure - Main make test", "Cleaning up container", "🏁  Job failed"), "\n")
	lines, _ := TailLog(raw, 2)
	if strings.Join(lines, "|") != "passo 10|  ❌  Failure - Main make test" {
		t.Errorf("%q", lines)
	}
}

type chunked struct {
	data []byte
	step int
}

func (c *chunked) Read(p []byte) (int, error) {
	if len(c.data) == 0 {
		return 0, io.EOF
	}
	n := min(c.step, len(p), len(c.data))
	copy(p, c.data[:n])
	c.data = c.data[n:]
	if len(c.data) == 0 {
		return n, io.EOF
	}
	return n, nil
}

func TestReadTailKeepsWholeLinesFromTheEnd(t *testing.T) {
	src := strings.Join(numbered("linha", 5000), "\n") + "\n"
	got, err := ReadTail(&chunked{data: []byte(src), step: 777}, 1000)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) > 1000 || !strings.HasPrefix(got, "linha ") || !strings.HasSuffix(got, "linha 5000\n") {
		t.Fatalf("cauda inesperada (%d bytes): %q…", len(got), got[:40])
	}
	small, _ := ReadTail(strings.NewReader("a\nb\n"), 1000)
	if small != "a\nb\n" {
		t.Errorf("conteúdo menor que o limite deveria vir inteiro: %q", small)
	}
}
