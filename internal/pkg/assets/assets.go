// Package assets renders the CLI's mushroom cloud, bucket and wordmark.
package assets

import (
	_ "embed"
	"fmt"
	"strings"
)

//go:embed logo.txt
var Logo string

//go:embed compact.txt
var compact string

//go:embed wordmark.txt
var wordmark string

// Banner uses single-cell block and box-drawing characters. A zero size means
// stdout has no terminal dimensions, so use the full artwork.
func Banner(width, height int, style func(code, text string) string) string {
	if width > 0 && width < 17 {
		return "S3 NUKE"
	}
	// Leave enough rows for the interactive picker below the banner.
	art, column, top, rim := Logo, 25, 4, 5
	if (height > 0 && height < 29) || (width > 0 && width < 72) {
		art, column, top, rim = compact, 20, 1, 3
	}
	letters := strings.Split(strings.TrimSuffix(wordmark, "\n"), "\n")
	if width > 0 && width < 67 {
		letters = []string{"S3 NUKE"}
		top += 2
		if width < 28 {
			letters = nil
		}
	}
	var out strings.Builder
	for i, line := range strings.Split(strings.TrimSuffix(art, "\n"), "\n") {
		// The rim separates the warm cloud from the cool metal bucket.
		color := "38;5;80"
		switch {
		case i < 2:
			color = "38;5;221"
		case i < rim:
			color = "38;5;209"
		}
		j := i - top
		if j >= 0 && j < len(letters) {
			out.WriteString(style(color, fmt.Sprintf("%-*s", column, line)))
			out.WriteString(style("1;38;5;122", letters[j]))
		} else {
			out.WriteString(style(color, line))
		}
		out.WriteByte('\n')
	}
	return out.String()
}
