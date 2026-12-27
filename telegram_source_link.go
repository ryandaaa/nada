package main

import (
	"errors"
	"net/url"
	"strconv"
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
		return "", errors.New("Enter a Telegram channel link")
	}
	path := strings.TrimPrefix(u.Path, "/")
	path = strings.TrimSuffix(path, "/")
	// A private message link identifies its channel without revealing an
	// invite token. Telegram's dialog ID is -(10^12 + channel ID).
	if strings.HasPrefix(path, "c/") {
		parts := strings.Split(path, "/")
		if len(parts) != 3 && len(parts) != 4 {
			return "", errors.New("Invalid private message link")
		}
		for _, part := range parts[1:] {
			if part == "" || strings.IndexFunc(part, func(r rune) bool { return r < '0' || r > '9' }) >= 0 {
				return "", errors.New("Invalid private message link")
			}
			v, err := strconv.ParseInt(part, 10, 64)
			if err != nil || v <= 0 {
				return "", errors.New("Invalid private message link")
			}
		}
		channel, _ := strconv.ParseInt(parts[1], 10, 64)
		if channel > 997852516352 {
			return "", errors.New("Invalid private channel ID")
		}
		return strconv.FormatInt(-1000000000000-channel, 10), nil
	}
	// A private invite is checked, not joined. Canonicalize only valid
	// URL-safe tokens; do not persist it as a local source label.
	if strings.HasPrefix(path, "+") || strings.HasPrefix(path, "joinchat/") {
		token := strings.TrimPrefix(path, "joinchat/")
		if strings.HasPrefix(path, "+") {
			token = strings.TrimPrefix(path, "+")
		}
		if token == "" || len(token) > 128 || strings.IndexFunc(token, func(r rune) bool {
			return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-')
		}) >= 0 {
			return "", errors.New("Invalid private channel invite")
		}
		return "https://t.me/+" + token, nil
	}
	if strings.HasPrefix(path, "s/") {
		path = strings.TrimPrefix(path, "s/")
	}
	if path == "" || strings.Contains(path, "/") || strings.HasPrefix(path, "+") ||
		strings.EqualFold(path, "joinchat") || strings.EqualFold(path, "c") {
		return "", errors.New("Use a Telegram channel link or chat ID")
	}
	if len(path) > 64 || strings.IndexFunc(path, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_')
	}) >= 0 {
		return "", errors.New("Invalid Telegram channel username")
	}
	return "@" + path, nil
}
