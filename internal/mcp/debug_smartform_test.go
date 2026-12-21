package mcp

import (
	"context"
	"strings"
	"testing"
)

func TestSmartFormInitEnd(t *testing.T) {
	src := "FORM %RAISE.\nENDFORM.\n\nFORM %GLOBAL_INIT.\n  gv_a = 1.\nENDFORM.\nFORM %WI1.\nENDFORM.\n"
	if got := smartFormInitEnd(src); got != 6 {
		t.Errorf("line %d, want 6", got)
	}
	if got := smartFormInitEnd(strings.ReplaceAll(src, "\n", "\r\n")); got != 6 {
		t.Errorf("CRLF: line %d, want 6", got)
	}
	if got := smartFormInitEnd("FORM %WI1.\nENDFORM.\n"); got != 0 {
		t.Errorf("without initialization: line %d, want 0", got)
	}
}

func TestDebugRunSmartFormRefusals(t *testing.T) {
	s, _, _ := debugRunServer(t)
	for name, tc := range map[string]struct {
		args map[string]any
		want string
	}{
		"two things to run": {map[string]any{"smartform": "ZSF_X", "report": "ZDEMO"}, "RUN needs one of"},
		"no such data file": {map[string]any{"smartform": "ZSF_X", "data_file": "/no/such/file.txt"}, "reading data_file"},
	} {
		res, err := s.handleDebuggerRun(context.Background(), runRequest(tc.args))
		if err != nil || !res.IsError {
			t.Fatalf("%s: not refused (%v)", name, err)
		}
		if text := resultText(res); !strings.Contains(text, tc.want) {
			t.Errorf("%s: %q lacks %q", name, text, tc.want)
		}
	}
}
