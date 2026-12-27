package main

import (
	"errors"
	"net/url"
	"strings"
)

func telegramSourceInput(input string) (string, error) {
	input = strings.TrimSpace(input)
	if len(input) > 512 {
		return "", errors.New("Channel link is too long")
	}
	// Numeric IDs and @names keep their existing validation.
	lower := strings.ToLower(input)
	if strings.HasPrefix(lower, "t.me/") || strings.HasPrefix(lower, "telegram.me/") {
		input = "https://" + input
	}
	if !strings.Contains(input, "://") {
		return input, nil
	}
	u, e := url.Parse(input)
	if e != nil || u.Scheme != "https" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Opaque != "" ||
		(!strings.EqualFold(u.Host, "t.me") && !strings.EqualFold(u.Host, "telegram.me")) || u.RawPath != "" {
		return "", errors.New("Enter a public Telegram channel link")
	}
	path := strings.TrimPrefix(u.Path, "/")
	path = strings.TrimSuffix(path, "/")
	if strings.HasPrefix(path, "s/") {
		path = strings.TrimPrefix(path, "s/")
	}
	if path == "" || strings.Contains(path, "/") || strings.HasPrefix(path, "+") ||
		strings.EqualFold(path, "joinchat") || strings.EqualFold(path, "c") {
		return "", errors.New("Use a public channel link or a chat ID for a joined channel")
	}
	if len(path) > 64 || strings.IndexFunc(path, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_')
	}) >= 0 {
		return "", errors.New("Invalid Telegram channel username")
	}
	return "@" + path, nil
}
