package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"regexp"
	"strings"
)

var envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// loadEnv sets the variables from a file with NAME=value lines. Variables that
// are already set win, and a missing file is fine. A # starts a comment only at
// the beginning of a line. Errors never contain the content of a line, because
// it may be a key.
func loadEnv(path string) error {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	text := strings.TrimPrefix(string(data), "\ufeff") // byte order mark
	number := 0
	for line := range strings.Lines(text) {
		number++
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		name, value, ok := parseEnvLine(line)
		if !ok {
			return fmt.Errorf("%s: line %d is not NAME=value", path, number)
		}
		if _, isSet := os.LookupEnv(name); isSet {
			continue
		}
		if err := os.Setenv(name, value); err != nil {
			return fmt.Errorf("%s: line %d cannot be used as a variable", path, number)
		}
	}
	return nil
}

func parseEnvLine(line string) (name, value string, ok bool) {
	name, value, ok = strings.Cut(line, "=")
	name, value = strings.TrimSpace(name), strings.TrimSpace(value)
	if !ok || !envName.MatchString(name) {
		return "", "", false
	}
	if value != "" && (value[0] == '"' || value[0] == '\'') {
		last := len(value) - 1
		if last == 0 || value[last] != value[0] {
			return "", "", false // the closing quote is missing
		}
		value = value[1:last]
	}
	return name, value, true
}
