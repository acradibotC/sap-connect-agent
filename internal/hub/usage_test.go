package hub

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func line(session, typ, id, model, cwd, ts string, in, out, read, write1h int64) string {
	if typ == "custom-title" {
		return `{"type":"custom-title","customTitle":"` + id + `","sessionId":"` + session + `"}`
	}
	return `{"type":"assistant","sessionId":"` + session + `","cwd":` + q(cwd) + `,"entrypoint":"claude-desktop","timestamp":"` + ts +
		`","message":{"id":"` + id + `","model":"` + model + `","usage":{"input_tokens":` + itoa(in) + `,"output_tokens":` + itoa(out) +
		`,"cache_read_input_tokens":` + itoa(read) + `,"cache_creation_input_tokens":` + itoa(write1h) +
		`,"cache_creation":{"ephemeral_1h_input_tokens":` + itoa(write1h) + `,"ephemeral_5m_input_tokens":0}}}}`
}

func itoa(n int64) string { return formatInt(n) }

func formatInt(n int64) string {
	if n == 0 {
		return "0"
	}
	s := ""
	for n > 0 {
		s = string(rune('0'+n%10)) + s
		n /= 10
	}
	return s
}

func TestProjectUsage(t *testing.T) {
	useTempDir(t)
	cfg := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", cfg)
	proj := filepath.Join(t.TempDir(), "My_Proj")
	other := proj + "-OLD" // same transcript-folder prefix, another project
	for _, d := range []string{proj, other} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	root := filepath.Join(cfg, "projects")
	write := func(rel string, lines ...string) {
		t.Helper()
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	name := transcriptDirName(proj)
	if strings.ContainsAny(name, `:\/_`) {
		t.Fatalf("bad folder name %q", name)
	}
	const day = "2026-12-10T03:00:00Z"
	write(name+"/s1.jsonl",
		line("s1", "custom-title", "Main work", "", "", "", 0, 0, 0, 0),
		line("s1", "assistant", "m1", "claude-opus-5-5", proj, day, 10, 5, 0, 0),    // streamed: partial first
		line("s1", "assistant", "m1", "claude-opus-5-5", proj, day, 10, 100, 0, 0),  // then final
		line("s1", "assistant", "m2", "claude-sonnet-5-5", proj, day, 0, 0, 1e6, 0), // cache reads only
		line("s1", "assistant", "m3", "<synthetic>", proj, day, 1, 1, 0, 0))
	write(name+"/s2.jsonl", // a session started from s1 copies its reply
		line("s1", "assistant", "m1", "claude-opus-5-5", proj, day, 10, 100, 0, 0),
		line("s2", "assistant", "m4", "claude-haiku-5-5", proj, day, 0, 0, 0, 1e6),
		line("s2", "assistant", "m5", "claude-unknown-9", proj, day, 7, 0, 0, 0))
	write(name+"/s1/subagents/agent-a.jsonl", line("s1", "assistant", "m6", "claude-sonnet-5-5", filepath.Join(proj, "sub"), day, 0, 1e6, 0, 0))
	write(name+"-sub/s3.jsonl", line("s3", "assistant", "m7", "claude-sonnet-5-5", filepath.Join(proj, "sub"), day, 1e6, 0, 0, 0))
	write(transcriptDirName(other)+"/s9.jsonl", line("s9", "assistant", "m9", "claude-opus-5-5", other, day, 1e6, 0, 0, 0))

	v, err := ProjectUsage(proj, 0)
	if err != nil {
		t.Fatal(err)
	}
	// opus 10 in + 100 out; sonnet 1M cache read + 1M out + 1M in; haiku 1M 1h write.
	want := (10*4+100*20)/1e6 + 0.1 + 10 + 2 + 0.2
	if math.Abs(v.Total.Cost-want) > 1e-9 || v.Total.Unpriced != 7 || v.Total.Out != 100+1e6 {
		t.Fatalf("total %+v, want cost %v", v.Total, want)
	}
	if v.Count != 3 || len(v.Models) != 4 || len(v.ByDay) != 1 {
		t.Fatalf("%d sessions, %d models, %d days", v.Count, len(v.Models), len(v.ByDay))
	}
	for _, s := range v.Sessions {
		if s.ID == "s1" && (s.Title != "Main work" || s.Source != "Claude app" || math.Abs(s.Cost-(0.00204+0.1+10)) > 1e-9) {
			t.Fatalf("s1: %+v", s)
		}
	}
	if v, _ := ProjectUsage(proj, 7); v.Total.total() != 0 {
		t.Fatal("old replies counted in the last 7 days")
	}
	rememberChatSession("s2")
	v, _ = ProjectUsage(proj, 0)
	for _, s := range v.Sessions {
		if s.ID == "s2" && s.Source != "Khung chat trang này" {
			t.Fatalf("s2: %+v", s)
		}
	}
	if _, err := usageDays("x"); err == nil {
		t.Fatal("bad days accepted")
	}
}
