package fullscreen

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/dustin/go-humanize"
	"github.com/soapiestwaffles/s3-nuke/internal/pkg/workflow"
)

// A Braille cell gives us two columns and four rows of plotting resolution.
// Keep coordinates in dots until the last pass, including in small terminals.
var dots = [2][4]rune{{1, 2, 4, 64}, {8, 16, 32, 128}}

type graph struct {
	cells             [][]rune
	cursor, cursorRow int
	start, end        time.Time
	step              int64
}

func plotSeries(points []workflow.Sample, index, days, width, height int) graph {
	g := graph{cells: make([][]rune, height)}
	for i := range g.cells {
		g.cells[i] = make([]rune, width)
	}
	g.end = points[len(points)-1].Time.UTC().Truncate(24 * time.Hour)
	g.start = g.end.AddDate(0, 0, 1-days)
	var peak int64
	for _, p := range points {
		peak = max(peak, p.Value)
	}
	scale := float64(peak) / 4
	magnitude := math.Pow10(int(math.Floor(math.Log10(max(.25, scale)))))
	g.step = max(1, int64(math.Ceil(scale/magnitude)*magnitude))
	var prevX, prevY int
	var previous time.Time
	for i, p := range points {
		day := p.Time.UTC().Truncate(24 * time.Hour)
		x := int(math.Round(float64(2*width-1) * day.Sub(g.start).Hours() / g.end.Sub(g.start).Hours()))
		y := int(math.Round(float64(4*height-1) * (1 - float64(p.Value)/(4*float64(g.step)))))
		if i == index {
			g.cursor, g.cursorRow = x/2, y/4
		}
		if i == 0 || day.Sub(previous) > 24*time.Hour {
			prevX, prevY = x, y
		}
		n := max(1, x-prevX, int(math.Abs(float64(y-prevY))))
		for j := 0; j <= n; j++ {
			dx := prevX + int(math.Round(float64((x-prevX)*j)/float64(n)))
			dy := prevY + int(math.Round(float64((y-prevY)*j)/float64(n)))
			g.cells[dy/4][dx/2] |= dots[dx%2][dy%4]
		}
		prevX, prevY, previous = x, y, day
	}
	return g
}

func amount(v int64, storage bool) string {
	if storage {
		return humanize.IBytes(uint64(v))
	}
	return humanize.Comma(v)
}

func axisValue(n int64, storage bool) string {
	if storage {
		return strings.ReplaceAll(amount(n, true), " ", "")
	}
	if n < 1000 {
		return fmt.Sprint(n)
	}
	units := []string{"k", "M", "B", "T", "P", "E"}
	scaled := float64(n)
	for _, u := range units {
		scaled /= 1000
		if scaled < 1000 {
			return fmt.Sprintf("%.3g%s", scaled, u)
		}
	}
	return fmt.Sprint(n)
}
