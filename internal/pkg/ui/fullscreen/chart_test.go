package fullscreen

import (
	"github.com/charmbracelet/x/ansi"
	"strings"
	"testing"
	"time"

	"github.com/soapiestwaffles/s3-nuke/internal/pkg/workflow"
)

func TestMetricSelection(t *testing.T) {
	m := &model{Options: Options{Client: workflow.Demo(), Workers: 5, Demo: true}, ctx: t.Context(), width: 80, height: 24}
	_, load := m.Update(m.Init()())
	m.Update(load())
	if m.storageLoaded || len(m.series()) != 30 {
		t.Fatal("expected only object counts")
	}
	first := m.key("tab", "")
	if first == nil || !m.showStorage {
		t.Fatal("storage not requested")
	}
	m.Update(first())
	m.key("t", "")
	m.key("left", "")
	if len(m.series()) != 7 || m.offset != 1 || m.series()[6].Value <= *m.target.Estimate {
		t.Fatal("range or cursor", m.series())
	}
	m.key("tab", "")
	if m.offset != 0 || m.series()[6].Value != *m.target.Estimate {
		t.Fatal("object count not restored")
	}
	if m.key("tab", "") != nil {
		t.Fatal("storage not cached")
	}
	next := m.key("down", "")
	if len(m.series()) != 0 {
		t.Fatal("old samples visible on new bucket")
	}
	m.Update(first())
	if m.storageLoaded {
		t.Fatal("accepted stale storage")
	}
	_, load = m.Update(next())
	if load == nil {
		t.Fatal("new selection did not load storage")
	}
	m.Update(load())
	if !m.storageLoaded {
		t.Fatal("new storage missing")
	}
}

func TestChartGaps(t *testing.T) {
	end := time.Now().UTC()
	points := []workflow.Sample{{Time: end.AddDate(0, 0, -6), Value: 0}, {Time: end, Value: 0}}
	g := plotSeries(points, 1, 7, 30, 6)
	if g.cursor != 29 || g.cells[5][0] == 0 || g.cells[5][29] == 0 {
		t.Fatal("missing endpoints", g)
	}
	for _, row := range g.cells {
		for _, v := range row[1:29] {
			if v != 0 {
				t.Fatal("connected missing days")
			}
		}
	}
}

func TestMeasurementLayout(t *testing.T) {
	m := &model{Options: Options{Client: workflow.Demo(), Demo: true, Workers: 5, Endpoint: "http://localhost:9000"}, width: 72, height: 20, ctx: t.Context()}
	_, load := m.Update(m.Init()())
	m.Update(load())
	m.Update(m.key("tab", "")())
	for _, size := range [][2]int{{72, 20}, {80, 24}, {112, 30}, {160, 45}} {
		m.width, m.height = size[0], size[1]
		for _, m.week = range []bool{true, false} {
			m.offset = 1
			v := ansi.Strip(m.View().Content)
			lines := strings.Split(v, "\n")
			if len(lines) != m.height || !strings.Contains(v, "[Storage size]") || !strings.Contains(v, "Review deletion") || !strings.Contains(v, "●") {
				t.Fatalf("missing data at %v:\n%s", size, v)
			}
			for _, line := range lines[2 : len(lines)-1] {
				if ansi.StringWidth(line) != m.width {
					t.Fatalf("misaligned frame: %q", line)
				}
			}
		}
	}
}
