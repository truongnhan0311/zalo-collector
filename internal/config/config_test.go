package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadDotEnvDoesNotOverrideRealEnv(t *testing.T) {
	p := filepath.Join(t.TempDir(), ".env")
	os.WriteFile(p, []byte("# c\nZC_A=from_file\nZC_B = \"quoted value\"\n\nZC_C='x=y'\n"), 0o600)
	t.Setenv("ZC_A", "from_env")
	os.Unsetenv("ZC_B")
	os.Unsetenv("ZC_C")
	t.Cleanup(func() { os.Unsetenv("ZC_B"); os.Unsetenv("ZC_C") })
	if err := LoadDotEnv(p); err != nil {
		t.Fatal(err)
	}
	if os.Getenv("ZC_A") != "from_env" || os.Getenv("ZC_B") != "quoted value" || os.Getenv("ZC_C") != "x=y" {
		t.Fatalf("A=%q B=%q C=%q", os.Getenv("ZC_A"), os.Getenv("ZC_B"), os.Getenv("ZC_C"))
	}
	if err := LoadDotEnv(filepath.Join(t.TempDir(), "none")); err != nil {
		t.Fatalf("missing .env must be fine: %v", err)
	}
	bad := filepath.Join(t.TempDir(), "bad")
	os.WriteFile(bad, []byte("NOEQUALS\n"), 0o600)
	if err := LoadDotEnv(bad); err == nil {
		t.Fatal("line without '=' must error")
	}
}

func TestCollectorCheck(t *testing.T) {
	ok := Collector{ServerURL: "https://x", Token: "0123456789abcdef", BatchSize: 1}
	if err := ok.Check(); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]Collector{
		"no url":      {Token: ok.Token, BatchSize: 1},
		"bad scheme":  {ServerURL: "x.com", Token: ok.Token, BatchSize: 1},
		"short token": {ServerURL: ok.ServerURL, Token: "short", BatchSize: 1},
		"batch 0":     {ServerURL: ok.ServerURL, Token: ok.Token},
	} {
		if c.Check() == nil {
			t.Errorf("%s: want error", name)
		}
	}
	if (Server{Token: "short"}).Check() == nil {
		t.Error("server short token: want error")
	}
}

func TestParseList(t *testing.T) {
	got := ParseList(" a, b ,,c ")
	if len(got) != 3 || !got["a"] || !got["b"] || !got["c"] {
		t.Fatalf("got %v", got)
	}
	if len(ParseList("")) != 0 {
		t.Fatal("empty list")
	}
}
