package console_setting

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestRichAnnouncementLength(t *testing.T) {
	for _, tc := range []struct {
		name, content string
		valid         bool
	}{
		{"rich content over old limit", "## Update\n![Banner](https://example.com/banner.png)\n" + strings.Repeat("a", 1000), true},
		{"limit", strings.Repeat("中", 20000), true},
		{"over limit", strings.Repeat("中", 20001), false},
		{"emoji limit uses frontend utf16 units", strings.Repeat("😀", 10000), true},
		{"emoji over limit", strings.Repeat("😀", 10001), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := json.Marshal([]map[string]any{{"id": 1, "content": tc.content, "publishDate": "2026-12-01T00:00:00Z", "type": "default"}})
			if err != nil {
				t.Fatal(err)
			}
			err = validateAnnouncements(string(raw))
			if (err == nil) != tc.valid {
				t.Fatalf("valid=%v, got %v", tc.valid, err)
			}
		})
	}
}
