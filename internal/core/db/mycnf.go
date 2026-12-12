package db

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type myCnf struct {
	user     string
	password string
}

// readMyCnf reads the [client] section of ~/.my.cnf. A missing file is not an
// error. The parser covers the keys datacow needs, not the full option-file
// grammar.
func readMyCnf() (myCnf, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return myCnf{}, nil // no home, no ambient credential
	}
	data, err := os.ReadFile(filepath.Join(home, ".my.cnf"))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return myCnf{}, nil
		}
		return myCnf{}, fmt.Errorf("read ~/.my.cnf: %w", err)
	}
	return parseMyCnf(string(data)), nil
}

func parseMyCnf(data string) myCnf {
	var cnf myCnf
	section := ""
	for _, line := range strings.Split(data, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			section = strings.ToLower(strings.TrimSpace(line[1 : len(line)-1]))
			continue
		}
		if section != "client" {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		value = unquoteCnfValue(strings.TrimSpace(value))
		switch strings.ToLower(strings.TrimSpace(key)) {
		case "user":
			cnf.user = value
		case "password":
			cnf.password = value
		}
	}
	return cnf
}

func unquoteCnfValue(s string) string {
	if len(s) >= 2 {
		if (s[0] == '"' && s[len(s)-1] == '"') || (s[0] == '\'' && s[len(s)-1] == '\'') {
			return s[1 : len(s)-1]
		}
	}
	return s
}
