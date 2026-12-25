package fullscreen

import (
	"fmt"
	"strings"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
	lip "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/dustin/go-humanize"
)

var (
	ice    = lip.Color("#7CDFFF")
	ink    = lip.Color("#0B111B")
	rule   = lip.Color("#415571")
	bright = lip.NewStyle().Foreground(lip.Color("#EDF5F8")).Bold(true)
	muted  = lip.NewStyle().Foreground(lip.Color("#A4B6CE"))
	accent = lip.NewStyle().Foreground(ice).Bold(true)
	probe  = lip.NewStyle().Foreground(lip.Color("#FFB95C")).Bold(true)
	alert  = lip.NewStyle().Foreground(lip.Color("#FF947B")).Bold(true)
	chip   = lip.NewStyle().Background(ice).Foreground(ink).Bold(true)
)

func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
}
func cut(s string, w int) string { return ansi.Truncate(clean(s), w, "…") }
func across(a, b string, width int) string {
	return a + strings.Repeat(" ", max(0, width-lip.Width(a)-lip.Width(b))) + b
}

func frame(label string, rows []string, w, h int) string {
	border := lip.NewStyle().Foreground(rule)
	title := border.Render("┌─ ") + accent.Render(label) + border.Render(" "+strings.Repeat("─", w-5-lip.Width(label))+"┐")
	box := lip.NewStyle().Border(lip.NormalBorder(), false, true, true, true).BorderForeground(rule).Padding(0, 1).Width(w).Height(h - 1).MaxHeight(h - 1)
	return title + "\n" + box.Render(strings.Join(rows, "\n"))
}

func (m *model) View() tea.View {
	v := tea.NewView("")
	v.AltScreen = true
	v.BackgroundColor = ink
	v.ForegroundColor = lip.Color("#D5E2F0")
	w, h := m.width, m.height
	if w < 72 || h < 20 {
		note := "Resize to 72 × 20 or larger"
		if m.stage == running {
			note = "Deleting · Esc to stop"
		}
		v.Content = lip.NewStyle().MaxWidth(w).MaxHeight(h).Render(note)
		return v
	}
	mode := alert.Render("[LIVE AWS]")
	profile := m.Profile
	if profile == "" {
		profile = "default"
	}
	if m.Demo {
		mode = accent.Render("[DEMO]")
		profile = "offline"
	}
	head := " " + bright.Render("S3 NUKE") + "  " + mode
	workers := muted.Render(fmt.Sprintf("   %d workers ", m.Workers))
	profile = muted.Render("Profile ") + cut(profile, w-lip.Width(head)-lip.Width(workers)-11)
	header := across(head, profile+workers, w)
	height := h - 2
	if m.Endpoint != "" {
		header += "\n" + muted.Render(" Endpoint  "+cut(m.Endpoint, w-12))
		height--
	}
	var body, keys string
	if m.stage == browse || m.stage == search {
		left := min(48, max(24, w/3))
		body = lip.JoinHorizontal(lip.Top, m.list(left, height), " ", m.details(w-left-1, height))
		keys = "↑↓ buckets   ←→ sample   tab metric   t range   / find   r refresh   q quit"
		if w < 78 {
			keys = "↑↓ move  ←→ sample  tab metric  t range  / find  r refresh  q quit"
		}
		if m.stage == search {
			keys = "Type to filter    enter apply    esc clear"
		} else if m.filter != "" {
			keys = "↑↓ move  ←→ sample  tab metric  t range  / find  esc clear  q quit"
		}
	} else {
		rows, k := m.operation(min(w-8, 78))
		keys = k
		box := frame("Bucket cleanup", rows, min(w-4, 82), len(rows)+2)
		body = lip.Place(w, height, lip.Center, lip.Center, box)
	}
	v.Content = header + "\n" + body + "\n " + muted.Render(cut(keys, w-1))
	return v
}

func (m *model) list(w, h int) string {
	width := w - 4
	label := cut(fmt.Sprintf("Buckets %d/%d", len(m.visible), len(m.buckets)), w-6)
	query := muted.Render("[/] Filter buckets")
	if m.stage == search || m.filter != "" {
		input := m.filter
		if m.stage == search {
			input += "▏"
		}
		query = accent.Render("/ " + tail(input, width-2))
	}
	rows := []string{query, ruleLine(width)}
	if m.loading {
		rows = append(rows, muted.Render("Loading buckets…"))
	} else if len(m.visible) == 0 {
		note := "No buckets found"
		if m.filter != "" {
			note = "No matches"
		}
		if m.problem != "" {
			note = "List unavailable"
		}
		rows = append(rows, muted.Render(note))
	}
	size := h - 4
	start := max(0, min(m.cursor-size/2, len(m.visible)-size))
	for i := start; i < min(start+size, len(m.visible)); i++ {
		name := cut(*m.visible[i].Name, width-2)
		if i == m.cursor {
			rows = append(rows, chip.Width(width).Render("› "+name))
		} else {
			rows = append(rows, "  "+name)
		}
	}
	return frame(label, rows, w, h)
}

func ruleLine(w int) string { return lip.NewStyle().Foreground(rule).Render(strings.Repeat("─", w)) }

func (m *model) details(w, h int) string {
	width := w - 4
	rows := []string{}
	if m.problem != "" {
		rows = append(rows, alert.Render("Could not load bucket data"), lip.NewStyle().Width(width).MaxHeight(h-8).Render(clean(m.problem)), "", muted.Render("[r] Retry"))
	} else if len(m.visible) == 0 {
		rows = append(rows, muted.Render("Select a bucket to inspect it."))
	} else {
		b := m.visible[m.cursor]
		rows = append(rows, bright.Render(cut(*b.Name, width)))
		if m.target.Region == "" {
			rows = append(rows, muted.Render("Reading region and metrics…"))
		} else {
			created := "Creation date unavailable"
			if b.CreationDate != nil {
				created = "Created " + b.CreationDate.UTC().Format("02 Jan 2006")
			}
			rows = append(rows, across(cut(m.target.Region, width-len(created)-1), muted.Render(created), width), ruleLine(width))
			rows = append(rows, m.metrics(width, h-8)...)
			rows = append(rows, ruleLine(width), alert.Render("Removes all versions and delete markers"), bright.Render("[enter] Review deletion"))
		}
	}
	return frame("Bucket", rows, w, h)
}

func (m *model) metrics(w, h int) []string {
	objects, size := chip.Render("[Object count]"), muted.Render(" Storage size ")
	if m.showStorage {
		objects, size = muted.Render(" Object count "), chip.Render("[Storage size]")
	}
	days := 30
	if m.week {
		days = 7
	}
	rows := []string{across(objects+size, accent.Render(fmt.Sprintf("[t] %dd", days)), w)}
	source := "CloudWatch estimates · UTC"
	points := m.series()
	if len(points) == 0 {
		msg := "No samples for this metric"
		if m.showStorage && m.storagePending {
			msg = "Loading storage size…"
		}
		if m.showStorage && m.storageErr != nil {
			msg = "Storage unavailable. Press r to retry."
		}
		rows = append(rows, muted.Render(source), "", muted.Render(msg))
		for len(rows) < h {
			rows = append(rows, "")
		}
		return rows
	}
	latest := points[len(points)-1]
	index := len(points) - 1 - m.offset
	selected := points[index]
	low, high := latest.Value, latest.Value
	for _, p := range points {
		low = min(low, p.Value)
		high = max(high, p.Value)
	}
	value := func(n int64) string { return amount(n, m.showStorage) }
	latestLabel := "Latest " + value(latest.Value)
	if len(latestLabel)+12 > w {
		latestLabel = value(latest.Value)
	}
	rows = append(rows, across(bright.Render(latestLabel), muted.Render(latest.Time.UTC().Format("02 Jan 2006")), w))
	if h >= 11 {
		stats := "Low " + value(low) + "   High " + value(high)
		if initial := points[0].Value; initial != 0 && len(points) > 1 {
			delta := fmt.Sprintf("   Change %+.1f%%", 100*float64(latest.Value-initial)/float64(initial))
			if len(stats+delta) <= w {
				stats += delta
			}
		}
		if len(stats) <= w {
			rows = append(rows, muted.Render(stats))
		}
	}
	rows = append(rows, muted.Render(source))
	graph := plotSeries(points, index, days, w-9, h-len(rows)-2)
	rows = append(rows, graph.render(m.showStorage)...)
	date := selected.Time.UTC().Format("02 Jan 2006")
	read := value(selected.Value)
	if m.showStorage {
		exact := humanize.Comma(selected.Value) + " B"
		if w >= 60 {
			read += "  (" + exact + ")"
		} else {
			read = exact
		}
	}
	if len(read)+15 > w {
		date = selected.Time.UTC().Format("02 Jan")
	}
	rows = append(rows, probe.Render(across("←→ "+date, read, w)))
	return rows
}

func (g graph) render(storage bool) []string {
	var rows []string
	w := len(g.cells[0])
	faint := lip.NewStyle().Foreground(rule)
	for i, cells := range g.cells {
		tick := ""
		switch i {
		case 0:
			tick = axisValue(g.step*4, storage)
		case len(g.cells) - 1:
			tick = axisValue(0, storage)
		case len(g.cells) / 2:
			tick = axisValue(g.step*2, storage)
		}
		var row strings.Builder
		row.WriteString(muted.Render(fmt.Sprintf("%8s ", tick)))
		for x, bits := range cells {
			switch {
			case x == g.cursor && i == g.cursorRow:
				row.WriteString(probe.Render("●"))
			case bits != 0:
				row.WriteString(accent.Render(string(0x2800 + bits)))
			case x == g.cursor:
				row.WriteString(probe.Render("┊"))
			case tick != "" && x%2 == 0:
				row.WriteString(faint.Render("·"))
			default:
				row.WriteByte(' ')
			}
		}
		rows = append(rows, row.String())
	}
	start, end := g.start.Format("02 Jan"), g.end.Format("02 Jan")
	middle := g.start.Add(g.end.Sub(g.start) / 2).Format("02 Jan")
	labels := across(start, middle, (w+len(middle))/2)
	return append(rows, muted.Render("         "+across(labels, end, w)))
}

func tail(s string, width int) string {
	r := []rune(s)
	return string(r[max(0, len(r)-width):])
}

func (m *model) operation(width int) ([]string, string) {
	rows := []string{muted.Render("TARGET   /   " + cut(m.target.Region, width-13)), bright.Render(clean(m.target.Name)), ""}
	switch m.stage {
	case review, confirm:
		rows = append(rows, alert.Render("Permanent deletion"), "All object versions and delete markers will be removed.", "The bucket will remain. You cannot undo this.", "")
		if m.stage == review {
			rows = append(rows, "Type the exact bucket name to continue", accent.Render("› "+tail(m.typed+"▏", width-2)))
			if m.typed == m.target.Name {
				rows = append(rows, accent.Render("✓  Name matches"))
			}
			return rows, "enter  continue    ctrl+u  clear    esc  cancel"
		}
		rows = append(rows, alert.Render("Empty this bucket now?   [y/N]"))
		return rows, "y  confirm deletion    n / esc  cancel"
	default:
		title := accent.Render("Deleting versions…")
		keys := "esc  stop outstanding work"
		if m.stopping {
			title = muted.Render("Stopping…")
		}
		if m.stage == result {
			keys = "enter  back to buckets    q  quit"
			title = accent.Render("✓  Cleanup complete")
			if m.status.Stopped {
				title = alert.Render("Stopped · completed deletions remain")
			}
			if m.status.Error != "" || m.status.Failed > 0 {
				title = alert.Render("Cleanup incomplete")
			}
		}
		rows = append(rows, title, "", bright.Render(humanize.Comma(int64(m.status.Removed)))+" removed    "+humanize.Comma(int64(m.status.Failed))+" failed    "+m.elapsed.Round(time.Second).String())
		if m.status.Error != "" {
			rows = append(rows, "", lip.NewStyle().Width(width).MaxHeight(3).Render(clean(m.status.Error)))
		}
		return rows, keys
	}
}
