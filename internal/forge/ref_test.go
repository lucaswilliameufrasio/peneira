package forge

import "testing"

func TestParsePR(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"owner/repo#48", "owner/repo#48"},
		{"github.com/owner/repo#48", "owner/repo#48"},
		{"https://github.com/owner/repo/pull/48", "owner/repo#48"},
		{"https://github.com/owner/repo/pull/48/files", "owner/repo#48"},
		{"https://gitea.example.com/owner/repo/pulls/7", "gitea.example.com/owner/repo#7"},
		{"localhost:3300/bench/demo#1", "localhost:3300/bench/demo#1"},
		{"GitHub.com/Owner/Repo.git#3", "Owner/Repo#3"},
	}
	for _, c := range cases {
		got, err := ParsePR(c.in)
		if err != nil {
			t.Fatalf("%q: %v", c.in, err)
		}
		if got.String() != c.want {
			t.Errorf("%q: got %q, want %q", c.in, got, c.want)
		}
	}
}

func TestParsePRRejects(t *testing.T) {
	for _, in := range []string{"", "foo", "owner/repo", "owner/repo#x", "owner/repo#0", "owner#3", "https://github.com/owner/repo/pull/abc"} {
		if _, err := ParsePR(in); err == nil {
			t.Errorf("%q: esperava erro", in)
		}
	}
}
