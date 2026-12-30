package main

import (
	"os"
	"strings"
	"testing"
)

func TestLoadConfig(t *testing.T) {
	defaults := config{host: "127.0.0.1", port: "8080", dataDir: "data", openAIKey: "test-key", hubSpotKey: "test-key-2"}
	t.Setenv("OPENAI_API_KEY", " test-key\n")
	t.Setenv("HUBSPOT_SERVICE_KEY", " test-key-2\n")

	for _, key := range []string{"HOST", "PORT", "DATA_DIR"} {
		t.Setenv(key, "") // restores the original value after the test
	}
	if got, err := loadConfig(); err != nil || got != defaults {
		t.Errorf("empty variables: got %+v, %v, want %+v", got, err, defaults)
	}

	for _, key := range []string{"HOST", "PORT", "DATA_DIR"} {
		os.Unsetenv(key)
	}
	if got, err := loadConfig(); err != nil || got != defaults {
		t.Errorf("unset variables: got %+v, %v, want %+v", got, err, defaults)
	}

	t.Setenv("HOST", "0.0.0.0")
	t.Setenv("PORT", "9000")
	t.Setenv("DATA_DIR", "elsewhere")
	want := config{"0.0.0.0", "9000", "elsewhere", "test-key", "test-key-2"}
	if got, err := loadConfig(); err != nil || got != want {
		t.Errorf("set variables: got %+v, %v, want %+v", got, err, want)
	}
}

func TestLoadConfigNeedsTheKeys(t *testing.T) {
	keys := []string{"OPENAI_API_KEY", "HUBSPOT_SERVICE_KEY"}
	for _, key := range keys {
		t.Run(key, func(t *testing.T) {
			for _, name := range keys {
				t.Setenv(name, "test-key")
			}
			check := func(state string) {
				if _, err := loadConfig(); err == nil || !strings.Contains(err.Error(), key) {
					t.Errorf("%s key: err = %v, want one that names the variable", state, err)
				}
			}
			os.Setenv(key, " ") // t.Setenv above restores the original value
			check("empty")
			os.Unsetenv(key)
			check("missing")
		})
	}
}
