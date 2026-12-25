package assets

import (
	"os"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestInit(t *testing.T) {
	tests := []struct {
		name      string
		assetFile string
		assetVar  *string
	}{
		{
			name:      "logo",
			assetFile: "logo.txt",
			assetVar:  &Logo,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			content, err := os.ReadFile(tt.assetFile)
			if err != nil {
				t.Errorf("Asset file: %s - error reading asset file: %v", tt.assetFile, err)
			}
			t.Logf("Asset file: %s - successfully read asset file", tt.assetFile)
			if *tt.assetVar != string(content) {
				t.Errorf("Asset file: file contents of %s does not match asset var", tt.assetFile)
			}
		})
	}
}

func TestBannerFitsTerminal(t *testing.T) {
	plain := func(_, text string) string { return text }
	for _, tt := range []struct {
		width, height, rows int
		mark                string
	}{
		{0, 0, 11, "▄████  ████▄"},
		{80, 30, 11, "▄████  ████▄"},
		{80, 24, 7, "▄████  ████▄"},
		{67, 30, 7, "▄████  ████▄"},
		{40, 24, 7, "S3 NUKE"},
		{17, 24, 7, "▐━━▌"},
		{16, 24, 1, "S3 NUKE"},
	} {
		got := Banner(tt.width, tt.height, plain)
		rows := strings.Split(strings.TrimSuffix(got, "\n"), "\n")
		if !utf8.ValidString(got) || len(rows) != tt.rows || !strings.Contains(got, tt.mark) {
			t.Errorf("unexpected banner at %dx%d:\n%s", tt.width, tt.height, got)
		}
		for _, line := range rows {
			if tt.width > 0 && utf8.RuneCountInString(line) >= tt.width {
				t.Errorf("line may wrap at %d columns: %q", tt.width, line)
			}
		}
	}
}
