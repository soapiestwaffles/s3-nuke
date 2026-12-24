package fullscreen

import (
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
	lip "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/dustin/go-humanize"
)

var (
	mint   = lip.Color("#63E6CB")
	ink    = lip.Color("#101820")
	rule   = lip.Color("#344554")
	bright = lip.NewStyle().Foreground(lip.Color("#EDF5F8")).Bold(true)
	muted  = lip.NewStyle().Foreground(lip.Color("#94A9BA"))
	accent = lip.NewStyle().Foreground(mint).Bold(true)
	alert  = lip.NewStyle().Foreground(lip.Color("#FF947B")).Bold(true)
	chip   = lip.NewStyle().Background(mint).Foreground(ink).Bold(true)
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
func panel(rows []string, w, h int, active bool) string {
	border := rule
	if active {
		border = mint
	}
	return lip.NewStyle().Border(lip.RoundedBorder()).BorderForeground(border).Padding(0, 1).Width(w).Height(h).MaxHeight(h).Render(strings.Join(rows, "\n"))
}

func (m *model) View() tea.View {
	v := tea.NewView("")
	v.AltScreen = true
	v.BackgroundColor = ink
	v.ForegroundColor = lip.Color("#CBD7E0")
	w, h := m.width, m.height
	if w < 72 || h < 20 {
		note := "Resize to 72 × 20 or larger"
		if m.stage == running {
			note = "Deleting · Esc to stop"
		}
		v.Content = lip.NewStyle().MaxWidth(w).MaxHeight(h).Render(note)
		return v
	}
	mode := chip.Render(" AWS ")
	profile := m.Profile
	if profile == "" {
		profile = "default"
	}
	if m.Demo {
		mode = chip.Render(" DEMO ")
		profile = "Offline simulation"
	}
	head := " " + accent.Render("◢ S3 NUKE") + muted.Render("   /   Bucket cleanup")
	suffix := muted.Render(fmt.Sprintf("  ·  %d workers  ", m.Workers)) + mode + " "
	if w < 86 {
		head = " " + accent.Render("◢ S3 NUKE")
	}
	meta := cut(profile, w-lip.Width(head)-lip.Width(suffix)-2) + suffix
	header := head + strings.Repeat(" ", max(0, w-lip.Width(head)-lip.Width(meta))) + meta
	sub := ""
	if m.Endpoint != "" {
		sub = muted.Render(" Endpoint  " + cut(m.Endpoint, w-12))
	}
	var body, keys string
	if m.stage == browse || m.stage == search {
		left := min(48, w*2/5)
		body = lip.JoinHorizontal(lip.Top, m.list(left, h-4), " ", m.details(w-left-1, h-4))
		keys = "↑↓  move    /  search    enter  review    r  refresh    q  quit"
		if m.stage == search {
			keys = "Type to filter    enter  apply    esc  clear"
		} else if m.filter != "" {
			keys = "↑↓ move   / search   esc clear   enter review   r refresh   q quit"
		}
	} else {
		var rows []string
		rows, keys = m.operation(min(w-8, 78))
		box := panel(rows, min(w-4, 82), len(rows)+2, true)
		body = lip.Place(w, h-4, lip.Center, lip.Center, box)
	}
	v.Content = header + "\n" + sub + "\n" + body + "\n\n " + muted.Render(keys)
	return v
}

func (m *model) list(w, h int) string {
	width := w - 4
	rows := []string{bright.Render("Buckets") + muted.Render(fmt.Sprintf("   %d / %d", len(m.visible), len(m.buckets)))}
	query := muted.Render("/  Filter buckets")
	if m.stage == search || m.filter != "" {
		input := m.filter
		if m.stage == search {
			input += "▏"
		}
		query = accent.Render("/  " + tail(input, width-3))
	}
	rows = append(rows, query, "")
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
	size := h - 5
	start := max(0, min(m.cursor-size/2, len(m.visible)-size))
	for i := start; i < min(start+size, len(m.visible)); i++ {
		name := cut(*m.visible[i].Name, width-4)
		if i == m.cursor {
			rows = append(rows, chip.Width(width).Render(" ›  "+name))
		} else {
			rows = append(rows, muted.Render(" ▱  ")+name)
		}
	}
	return panel(rows, w, h, true)
}

func (m *model) details(w, h int) string {
	width := w - 4
	rows := []string{accent.Render("BUCKET OVERVIEW"), ""}
	if m.problem != "" {
		rows = append(rows, alert.Render("Could not load bucket data"), lip.NewStyle().Width(width).MaxHeight(h-8).Render(clean(m.problem)), "", muted.Render("r  Retry"))
	} else if len(m.visible) == 0 {
		rows = append(rows, muted.Render("Select a bucket to inspect it."))
	} else {
		b := m.visible[m.cursor]
		rows = append(rows, bright.Render(cut(*b.Name, width)))
		if m.target.Region == "" {
			rows = append(rows, muted.Render("Reading region and metrics…"))
		} else {
			created := "Unknown"
			if b.CreationDate != nil {
				created = b.CreationDate.Format("02 Jan 2006")
			}
			rows = append(rows, muted.Render("Region     ")+cut(m.target.Region, width-11), muted.Render("Created    ")+created, "", muted.Render("OBJECTS   /   CloudWatch estimate"))
			if m.target.Estimate == nil {
				rows = append(rows, bright.Render("Unavailable"))
			} else {
				rows = append(rows, bright.Render(humanize.Comma(*m.target.Estimate)))
				rows = append(rows, chart(m.target.History, min(6, h-17), width)...)
				rows = append(rows, muted.Render("Updated "+humanize.Time(m.target.Updated)))
			}
			for len(rows) < h-5 {
				rows = append(rows, "")
			}
			rows = append(rows, alert.Render("!  All versions and delete markers"), muted.Render("The bucket itself stays in place."), bright.Render("↵  Review deletion"))
		}
	}
	return panel(rows, w, h, false)
}

func chart(values []int64, height, width int) []string {
	if len(values) < 2 {
		return nil
	}
	low, high := slices.Min(values), slices.Max(values)
	var rows []string
	for row := height - 1; row >= 0; row-- {
		var line strings.Builder
		for _, value := range values {
			level := 1 + (value-low)*int64(8*height-1)/max(1, high-low)
			line.WriteRune([]rune(" ▁▂▃▄▅▆▇█")[min(8, max(0, level-int64(row*8)))])
			if width >= len(values)*2 {
				line.WriteByte(' ')
			}
		}
		rows = append(rows, accent.Render(line.String()))
	}
	return rows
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
