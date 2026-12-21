package hub

import (
	"slices"
	"strings"
	"testing"
)

func TestWinCredSystemNeedsUserAndPassesWinCred(t *testing.T) {
	s := System{ID: "devsys", Kind: KindOnPrem, URL: "https://dev.example.local:44300", Client: "100", Auth: AuthWinCred}
	if err := s.Normalize(); err == nil || !strings.Contains(err.Error(), "user") {
		t.Fatalf("a wincred system without a user must be refused, got %v", err)
	}
	s.User = "TESTUSER"
	if err := s.Normalize(); err != nil {
		t.Fatal(err)
	}
	args := s.ChildArgs()
	if !slices.Contains(args, "--wincred") || slices.Contains(args, "--keepassxc") {
		t.Fatalf("args %v", args)
	}
	if i := slices.Index(args, "--user"); i < 0 || args[i+1] != "TESTUSER" {
		t.Fatalf("args %v", args)
	}
	for _, a := range args {
		if strings.Contains(strings.ToLower(a), "password") {
			t.Fatalf("an argument names a password: %v", args)
		}
	}
	if s.WinCredTarget() != "vsp:https://dev.example.local:44300|100|TESTUSER" {
		t.Fatalf("target %q", s.WinCredTarget())
	}
}
