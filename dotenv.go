package main

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const dotenvPathEnv = "QRATOR_ENV_FILE"

// loadDotEnv loads a local dotenv file without executing it as shell code.
// Values already present in the process environment take precedence.
func loadDotEnv() error {
	path, explicit := os.LookupEnv(dotenvPathEnv)
	if explicit && strings.TrimSpace(path) != "" {
		return loadDotEnvFile(path)
	}

	for _, candidate := range dotenvCandidatePaths() {
		err := loadDotEnvFile(candidate)
		if err == nil {
			return nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

func loadDotEnvFile(path string) error {
	file, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("open dotenv file %q: %w", path, err)
	}
	defer file.Close()

	scanner := bufio.NewScanner(file)
	lineNumber := 0
	for scanner.Scan() {
		lineNumber++
		if err := parseDotEnvLine(scanner.Text()); err != nil {
			return fmt.Errorf("parse dotenv file %q line %d: %w", path, lineNumber, err)
		}
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("read dotenv file %q: %w", path, err)
	}
	return nil
}

func parseDotEnvLine(line string) error {
	line = strings.TrimSpace(strings.TrimPrefix(line, "\ufeff"))
	if line == "" || strings.HasPrefix(line, "#") {
		return nil
	}
	if strings.HasPrefix(line, "export ") {
		line = strings.TrimSpace(strings.TrimPrefix(line, "export "))
	}

	separator := strings.IndexByte(line, '=')
	if separator < 0 {
		return errors.New("expected KEY=value")
	}
	key := strings.TrimSpace(line[:separator])
	if !validEnvKey(key) {
		return fmt.Errorf("invalid environment variable name %q", key)
	}

	value, err := parseDotEnvValue(strings.TrimSpace(line[separator+1:]))
	if err != nil {
		return err
	}
	if _, exists := os.LookupEnv(key); !exists {
		if err := os.Setenv(key, value); err != nil {
			return fmt.Errorf("set environment variable %q: %w", key, err)
		}
	}
	return nil
}

func validEnvKey(key string) bool {
	if key == "" || !((key[0] >= 'a' && key[0] <= 'z') || (key[0] >= 'A' && key[0] <= 'Z') || key[0] == '_') {
		return false
	}
	for _, char := range key[1:] {
		if !((char >= 'a' && char <= 'z') || (char >= 'A' && char <= 'Z') || (char >= '0' && char <= '9') || char == '_') {
			return false
		}
	}
	return true
}

func parseDotEnvValue(value string) (string, error) {
	if value == "" {
		return "", nil
	}
	if value[0] == '\'' {
		if len(value) < 2 || value[len(value)-1] != '\'' {
			return "", errors.New("unterminated single-quoted value")
		}
		return value[1 : len(value)-1], nil
	}
	if value[0] == '"' {
		if len(value) < 2 || value[len(value)-1] != '"' {
			return "", errors.New("unterminated double-quoted value")
		}
		unquoted, err := strconv.Unquote(value)
		if err != nil {
			return "", fmt.Errorf("invalid double-quoted value: %w", err)
		}
		return unquoted, nil
	}
	return strings.TrimSpace(value), nil
}

func dotenvCandidatePaths() []string {
	paths := []string{".env"}
	executable, err := os.Executable()
	if err == nil {
		paths = append(paths, filepath.Join(filepath.Dir(executable), ".env"))
	}
	return paths
}
