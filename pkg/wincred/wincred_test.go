package wincred

import (
	"errors"
	"testing"
)

func TestTargetIsStable(t *testing.T) {
	a := Target("https://Dev.Example.Local:44300/", "100", "tester")
	b := Target("https://dev.example.local:44300", " 100 ", "TESTER")
	if a != b || a != "vsp:https://dev.example.local:44300|100|TESTER" {
		t.Fatalf("got %q and %q", a, b)
	}
}

func TestRoundTrip(t *testing.T) {
	if !Supported() {
		t.Skip("no Credential Manager here")
	}
	target := "vsp:test://wincred-roundtrip|000|VSPTEST"
	_ = Delete(target)
	if _, _, err := Read(target); !errors.Is(err, ErrNotFound) {
		t.Fatalf("read before write: %v", err)
	}
	if err := Write(target, "VSPTEST", "pässwörd-日本"); err != nil {
		t.Fatal(err)
	}
	defer Delete(target)
	if !Exists(target) {
		t.Fatal("not there after write")
	}
	u, p, err := Read(target)
	if err != nil || u != "VSPTEST" || p != "pässwörd-日本" {
		t.Fatalf("read back %q %q %v", u, p, err)
	}
	if err := Delete(target); err != nil || Exists(target) {
		t.Fatalf("delete: %v", err)
	}
	if err := Delete(target); err != nil {
		t.Fatalf("a second delete must be quiet: %v", err)
	}
}
