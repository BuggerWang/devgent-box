package sshconn

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type ImportedSSHHost struct {
	Alias        string `json:"alias"`
	Host         string `json:"host"`
	Port         int    `json:"port"`
	Username     string `json:"username"`
	KeyPath      string `json:"key_path"`
	ProxyJump    string `json:"proxy_jump"`
}

// ParseLocalSSHConfig reads ~/.ssh/config and extracts concrete host definitions.
func ParseLocalSSHConfig() ([]ImportedSSHHost, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(filepath.Join(home, ".ssh", "config"))
	if err != nil {
		if os.IsNotExist(err) {
			return []ImportedSSHHost{}, nil
		}
		return nil, err
	}
	return ParseSSHConfigText(string(raw)), nil
}

func ParseSSHConfigText(text string) []ImportedSSHHost {
	out := make([]ImportedSSHHost, 0)
	var cur *ImportedSSHHost

	flush := func() {
		if cur == nil {
			return
		}
		if cur.Alias != "" && !strings.ContainsAny(cur.Alias, "*?") {
			if cur.Host == "" {
				cur.Host = cur.Alias
			}
			if cur.Port <= 0 {
				cur.Port = 22
			}
			if cur.Username == "" {
				cur.Username = os.Getenv("USER")
			}
			out = append(out, *cur)
		}
		cur = nil
	}

	for _, rawLine := range strings.Split(text, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		key := strings.ToLower(fields[0])
		val := strings.Join(fields[1:], " ")
		switch key {
		case "host":
			flush()
			// Take first concrete alias on Host line
			cur = &ImportedSSHHost{Alias: fields[1], Port: 22}
		case "hostname":
			if cur != nil {
				cur.Host = val
			}
		case "port":
			if cur != nil {
				if p, err := strconv.Atoi(val); err == nil {
					cur.Port = p
				}
			}
		case "user":
			if cur != nil {
				cur.Username = val
			}
		case "identityfile":
			if cur != nil && cur.KeyPath == "" {
				cur.KeyPath = val
			}
		case "proxyjump":
			if cur != nil {
				cur.ProxyJump = val
			}
		}
	}
	flush()
	return out
}
