package env

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const Default = ".env"

var Err_Key_Not_Found = errors.New("key not found")

// ErrKeyNotFound is an idiomatic alias for Err_Key_Not_Found.
var ErrKeyNotFound = Err_Key_Not_Found

var (
	mu         sync.Mutex
	loadTime   int64
	keyPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
)

type envEntry struct {
	key   string
	value string
}

func CheckDefault() bool {
	mu.Lock()
	defer mu.Unlock()

	stat, err := os.Stat(Default)
	if err != nil {
		return false
	}

	return !stat.IsDir()
}

func HasEnv() bool {
	mu.Lock()
	defer mu.Unlock()

	stat, err := os.Stat(Default)
	if err != nil {
		return false
	}

	if stat.IsDir() {
		return false
	}

	return stat.ModTime().Unix() > loadTime
}

func LoadDefault(now time.Time) error {
	content, err := os.ReadFile(Default)
	if err != nil {
		return err
	}

	entries, err := parseEnvContent(string(content))
	if err != nil {
		return err
	}

	mu.Lock()
	defer mu.Unlock()
	if err := applyEntries(entries); err != nil {
		return err
	}

	loadTime = now.Unix()
	return nil
}

func Load(path string) error {
	content, err := os.ReadFile(path)
	if err != nil {
		return err
	}

	entries, err := parseEnvContent(string(content))
	if err != nil {
		return err
	}

	mu.Lock()
	defer mu.Unlock()
	return applyEntries(entries)
}

// applyEntries sets every parsed entry. Callers must hold mu.
func applyEntries(entries []envEntry) error {
	for _, entry := range entries {
		if err := os.Setenv(entry.key, entry.value); err != nil {
			return err
		}
	}

	return nil
}

// parseEnvContent parses and validates every line before anything is applied,
// so a malformed line never leaves partially applied environment variables.
func parseEnvContent(content string) ([]envEntry, error) {
	var entries []envEntry
	for _, raw := range strings.Split(content, "\n") {
		entry, ok, err := parseEnvLine(raw)
		if err != nil {
			return nil, err
		}
		if ok {
			entries = append(entries, entry)
		}
	}

	return entries, nil
}

func parseEnvLine(raw string) (envEntry, bool, error) {
	line := strings.TrimSpace(raw)
	if line == "" || isComment(line) {
		return envEntry{}, false, nil
	}

	if strings.HasPrefix(line, "export ") {
		line = strings.TrimSpace(strings.TrimPrefix(line, "export "))
		if line == "" {
			return envEntry{}, false, fmt.Errorf("env line format error: empty export")
		}
	}

	idx := strings.Index(line, "=")
	if idx < 0 {
		return envEntry{}, false, fmt.Errorf("%s format error", line)
	}

	key := strings.TrimSpace(line[:idx])
	if !keyPattern.MatchString(key) {
		return envEntry{}, false, fmt.Errorf("invalid env key[%s]", key)
	}

	value, err := parseEnvValue(line[idx+1:])
	if err != nil {
		return envEntry{}, false, fmt.Errorf("env key[%s] value error: %w", key, err)
	}

	return envEntry{key: key, value: value}, true, nil
}

func isComment(line string) bool {
	for _, prefix := range []string{"#", ";", "--", "//"} {
		if strings.HasPrefix(line, prefix) {
			return true
		}
	}

	return false
}

func parseEnvValue(raw string) (string, error) {
	value := strings.TrimSpace(raw)
	if strings.HasPrefix(value, `"`) {
		return parseDoubleQuotedValue(value)
	}
	if strings.HasPrefix(value, "'") {
		return parseSingleQuotedValue(value)
	}

	parts := strings.Split(value, "=")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}

	return strings.Join(parts, "="), nil
}

func parseDoubleQuotedValue(value string) (string, error) {
	end := -1
	for i := 1; i < len(value); i++ {
		c := value[i]
		if c == '\\' {
			i++
			continue
		}
		if c == '"' {
			end = i
			break
		}
	}

	if end < 0 {
		return "", errors.New("unterminated double-quoted value")
	}
	if err := ensureNoTrailing(value[end+1:]); err != nil {
		return "", err
	}

	unquoted, err := strconv.Unquote(value[:end+1])
	if err != nil {
		return "", fmt.Errorf("invalid double-quoted value: %w", err)
	}

	return unquoted, nil
}

func parseSingleQuotedValue(value string) (string, error) {
	var out strings.Builder
	closed := false
	for i := 1; i < len(value); i++ {
		c := value[i]
		if c == '\\' && i+1 < len(value) && value[i+1] == '\'' {
			out.WriteByte('\'')
			i++
			continue
		}
		if c == '\'' {
			closed = true
			if err := ensureNoTrailing(value[i+1:]); err != nil {
				return "", err
			}
			break
		}
		out.WriteByte(c)
	}

	if !closed {
		return "", errors.New("unterminated single-quoted value")
	}

	return out.String(), nil
}

func ensureNoTrailing(tail string) error {
	trimmed := strings.TrimSpace(tail)
	if trimmed != "" {
		return fmt.Errorf("unexpected trailing content[%s]", trimmed)
	}

	return nil
}

func GetFloat(key string) (float64, error) {
	value, ok := os.LookupEnv(key)
	if !ok {
		return 0, Err_Key_Not_Found
	}

	return strconv.ParseFloat(value, 64)
}

func GetBool(key string) (bool, error) {
	value, ok := os.LookupEnv(key)
	if !ok {
		return false, Err_Key_Not_Found
	}

	return strconv.ParseBool(value)
}

func GetInt(key string) (int, error) {
	value, ok := os.LookupEnv(key)
	if !ok {
		return 0, Err_Key_Not_Found
	}

	return strconv.Atoi(value)
}

func Get(key string) (string, error) {
	value, ok := os.LookupEnv(key)
	if !ok {
		return "", Err_Key_Not_Found
	}

	return value, nil
}
