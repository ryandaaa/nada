package telegram

import "testing"

func TestTelegramChannelLinks46(t *testing.T) {
	for input, want := range map[string]string{
		"https://t.me/example_fixture": "@example_fixture", "t.me/example_fixture": "@example_fixture",
		"https://telegram.me/example_fixture/": "@example_fixture", "https://t.me/s/example_fixture": "@example_fixture",
		"@example_fixture": "@example_fixture", "-100123": "-100123",
		"https://t.me/c/1234567890/42": "-1001234567890", "t.me/c/123/4/5": "-1000000000123",
		"https://t.me/+synthetic_fixture": "https://t.me/+synthetic_fixture", "https://t.me/joinchat/synthetic_fixture": "https://t.me/+synthetic_fixture",
	} {
		got, e := SourceInput(input)
		if e != nil || got != want {
			t.Fatalf("%s: %q %v", input, got, e)
		}
	}
	for _, bad := range []string{"https://t.me.evil.test/foo", "https://user@t.me/foo", "https://t.me:443/foo", "https://t.me/+bad!token", "https://t.me/+joinchat/foo", "https://t.me/joinchat/abc/foo", "https://t.me/c/123/-456", "https://t.me/c/0/1", "https://t.me/c/9999999999999/1", "https://t.me/foo/123", "https://t.me/foo?start=abc", "https://t.me/%2Bfoo", "http://t.me/foo"} {
		if _, e := SourceInput(bad); e == nil {
			t.Fatalf("accepted %s", bad)
		}
	}
}
