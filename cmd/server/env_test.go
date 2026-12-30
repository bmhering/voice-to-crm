package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeEnvFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test.env")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// unsetEnv unsets a variable; its original state is restored after the test.
func unsetEnv(t *testing.T, name string) {
	t.Helper()
	t.Setenv(name, "")
	os.Unsetenv(name)
}

func TestLoadEnv(t *testing.T) {
	want := map[string]string{
		"VMTEST_FIRST":  "after the byte order mark",
		"VMTEST_PLAIN":  "a=b#c",
		"VMTEST_DOUBLE": " quoted # value ",
		"VMTEST_SINGLE": `say "hi"`,
		"VMTEST_EMPTY":  "",
		"VMTEST_SPACES": "trimmed",
		"VMTEST_LAST":   "no line break",
	}
	for name := range want {
		unsetEnv(t, name)
	}
	t.Setenv("VMTEST_SET", "from the environment")

	path := writeEnvFile(t, "\ufeffVMTEST_FIRST=after the byte order mark\n"+
		"# a comment\n  # another one\n\n   \n"+
		"VMTEST_PLAIN=a=b#c\r\n"+
		"VMTEST_DOUBLE=\" quoted # value \"\n"+
		"VMTEST_SINGLE='say \"hi\"'\n"+
		"VMTEST_EMPTY=\n"+
		"  VMTEST_SPACES =  trimmed  \n"+
		"VMTEST_SET=from the file\n"+
		"VMTEST_LAST=no line break")
	if err := loadEnv(path); err != nil {
		t.Fatal(err)
	}
	want["VMTEST_SET"] = "from the environment"
	for name, value := range want {
		if got, isSet := os.LookupEnv(name); !isSet || got != value {
			t.Errorf("%s = %q (set: %v), want %q", name, got, isSet, value)
		}
	}
}

func TestLoadEnvMissingFile(t *testing.T) {
	if err := loadEnv(filepath.Join(t.TempDir(), "missing.env")); err != nil {
		t.Error(err)
	}
}

func TestLoadEnvMalformedLine(t *testing.T) {
	for _, line := range []string{
		"sk-secret",
		"=sk-secret",
		"MY NAME=sk-secret",
		`VMTEST_BAD="sk-secret`,
		`VMTEST_BAD='sk-secret"`,
		`VMTEST_BAD="sk-secret" # comment`,
		`VMTEST_BAD="`,
		"VMTEST_BAD=sk-secret\x00",
	} {
		unsetEnv(t, "VMTEST_BAD")
		err := loadEnv(writeEnvFile(t, "# comment\n\n"+line+"\n"))
		if err == nil || !strings.Contains(err.Error(), "line 3") {
			t.Errorf("%q: err = %v, want one that names line 3", line, err)
			continue
		}
		if strings.Contains(err.Error(), "secret") {
			t.Errorf("%q: the error shows the content: %v", line, err)
		}
	}
}

func TestEnvExample(t *testing.T) {
	keys := []string{"OPENAI_API_KEY", "HUBSPOT_SERVICE_KEY"}
	for _, key := range keys {
		unsetEnv(t, key)
	}
	if err := loadEnv(filepath.Join("..", "..", ".env.example")); err != nil {
		t.Fatal(err)
	}
	for _, key := range keys {
		if value, isSet := os.LookupEnv(key); !isSet || value != "" {
			t.Errorf("%s: set %v with %d characters, want set and empty", key, isSet, len(value))
		}
	}
	if _, err := loadConfig(); err == nil || !strings.Contains(err.Error(), keys[0]) {
		t.Errorf("err = %v, want one that names %s", err, keys[0])
	}
}
