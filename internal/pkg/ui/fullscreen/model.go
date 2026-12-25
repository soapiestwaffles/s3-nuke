// Package fullscreen provides an alternate-screen S3 browser.
package fullscreen

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/soapiestwaffles/s3-nuke/internal/pkg/workflow"
	"github.com/soapiestwaffles/s3-nuke/pkg/aws/s3"
	"golang.org/x/term"
)

type Options struct {
	Client            workflow.Client
	Profile, Endpoint string
	Workers           int
	Demo              bool
}

type stage int

const (
	browse stage = iota
	search
	review
	confirm
	running
	result
)

type inventory struct {
	buckets []s3.Bucket
	err     error
}
type inspected struct {
	id     int
	target workflow.Target
	err    error
}
type storageLoaded struct {
	id     int
	points []workflow.Sample
	err    error
}
type tick time.Time

type model struct {
	Options
	ctx                                        context.Context
	width, height                              int
	stage                                      stage
	loading                                    bool
	buckets, visible                           []s3.Bucket
	cursor                                     int
	filter, typed                              string
	serial                                     int
	cancel                                     context.CancelFunc
	target                                     workflow.Target
	storage                                    []workflow.Sample
	storagePending, storageLoaded, showStorage bool
	storageErr                                 error
	offset                                     int // sample positions back from the newest reading
	week                                       bool
	problem                                    string
	job                                        *workflow.Job
	status                                     workflow.Status
	started                                    time.Time
	elapsed                                    time.Duration
	stopping                                   bool
}

func Run(ctx context.Context, options Options) error {
	if !term.IsTerminal(int(os.Stdin.Fd())) || !term.IsTerminal(int(os.Stdout.Fd())) {
		return fmt.Errorf("--tui requires an interactive terminal")
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	m := &model{Options: options, ctx: ctx, loading: true}
	_, err := tea.NewProgram(m).Run()
	return err
}

func (m *model) Init() tea.Cmd {
	return func() tea.Msg {
		buckets, err := m.Client.S3("").GetAllBuckets(m.ctx)
		return inventory{buckets, err}
	}
}

func (m *model) refilter() tea.Cmd {
	m.visible = nil
	for _, b := range m.buckets {
		if b.Name != nil && strings.Contains(strings.ToLower(*b.Name), strings.ToLower(m.filter)) {
			m.visible = append(m.visible, b)
		}
	}
	m.cursor = 0
	return m.inspect()
}

// Debounce rapid movement. Discard stale results even if a provider ignores cancellation.
func (m *model) inspect() tea.Cmd {
	if m.cancel != nil {
		m.cancel()
	}
	m.serial++
	m.problem = ""
	m.target = workflow.Target{}
	m.storage, m.storageErr, m.offset = nil, nil, 0
	m.storagePending, m.storageLoaded = false, false
	if len(m.visible) == 0 {
		return nil
	}
	id, name := m.serial, *m.visible[m.cursor].Name
	ctx, cancel := context.WithCancel(m.ctx)
	m.cancel = cancel
	return func() tea.Msg {
		defer cancel()
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(150 * time.Millisecond):
		}
		target, err := m.Client.Inspect(ctx, m.Client.S3(""), name)
		return inspected{id, target, err}
	}
}

func (m *model) loadStorage() tea.Cmd {
	if !m.showStorage || m.storagePending || m.storageLoaded || m.target.Region == "" {
		return nil
	}
	m.storagePending = true
	id, target := m.serial, m.target
	ctx, cancel := context.WithCancel(m.ctx)
	if m.cancel != nil {
		m.cancel()
	}
	m.cancel = cancel
	return func() tea.Msg {
		defer cancel()
		data, err := m.Client.Storage(ctx, target)
		return storageLoaded{id, data, err}
	}
}

func (m *model) series() []workflow.Sample {
	data := m.target.History
	if m.showStorage {
		data = m.storage
	}
	if m.week && len(data) > 0 {
		start := data[len(data)-1].Time.Truncate(24*time.Hour).AddDate(0, 0, -6)
		for len(data) > 0 && data[0].Time.Before(start) {
			data = data[1:]
		}
	}
	return data
}

func pulse() tea.Cmd {
	return tea.Tick(100*time.Millisecond, func(t time.Time) tea.Msg { return tick(t) })
}

func (m *model) Update(message tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := message.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case inventory:
		m.loading = false
		if msg.err != nil {
			m.problem = msg.err.Error()
			break
		}
		m.buckets = msg.buckets
		return m, m.refilter()
	case inspected:
		if msg.id != m.serial {
			break
		}
		if msg.err != nil {
			m.problem = msg.err.Error()
			break
		}
		m.target = msg.target
		return m, m.loadStorage()
	case storageLoaded:
		if msg.id != m.serial {
			return m, nil
		}
		m.storagePending, m.storageLoaded = false, true
		m.storage, m.storageErr = msg.points, msg.err
	case tick:
		if m.stage != running {
			break
		}
		m.elapsed = time.Since(m.started)
		m.status = m.job.Status()
		if m.status.Done {
			m.stage = result
			break
		}
		return m, pulse()
	case tea.KeyPressMsg:
		return m, m.key(msg.String(), msg.Text)
	case tea.PasteMsg:
		if m.stage == search || m.stage == review {
			return m, m.key("", msg.Content)
		}
	}
	return m, nil
}

func (m *model) key(key, text string) tea.Cmd {
	if m.stage == running {
		if key == "ctrl+c" || key == "esc" {
			m.job.Stop()
			m.stopping = true
		}
		return nil
	}
	if key == "ctrl+c" {
		return tea.Quit
	}
	if m.width < 72 || m.height < 20 {
		if key == "q" {
			return tea.Quit
		}
		return nil
	}
	switch m.stage {
	case search, review:
		field := &m.filter
		if m.stage == review {
			field = &m.typed
		}
		switch key {
		case "esc":
			*field = ""
			wasSearch := m.stage == search
			m.stage = browse
			if wasSearch {
				return m.refilter()
			}
			return nil
		case "enter":
			if m.stage == search {
				m.stage = browse
			} else if m.typed == m.target.Name && m.typed != "" {
				m.stage = confirm
			}
			return nil
		case "ctrl+u":
			*field = ""
		case "backspace":
			if len(*field) > 0 {
				*field = (*field)[:len(*field)-1]
			}
		default:
			for _, r := range text {
				if r >= 32 && r < 127 && len(*field) < 128 {
					*field += string(r)
				}
			}
		}
		if m.stage == search {
			return m.refilter()
		}
	case confirm:
		switch key {
		case "esc", "n":
			m.stage = browse
			m.typed = ""
		case "y":
			job, err := m.Client.Start(m.ctx, m.target, m.Workers, m.typed, true)
			m.typed = ""
			if err != nil {
				m.stage = browse
				m.problem = err.Error()
				return nil
			}
			m.job, m.started, m.stage = job, time.Now(), running
			m.elapsed, m.status, m.stopping = 0, workflow.Status{}, false
			return pulse()
		}
	case result:
		switch key {
		case "q":
			return tea.Quit
		case "esc", "enter":
			m.stage = browse
			return m.inspect()
		}
	case browse:
		if key == "q" {
			return tea.Quit
		}
		if m.loading {
			return nil
		}
		old := m.cursor
		switch key {
		case "tab", "m":
			m.showStorage = !m.showStorage
			m.offset = 0
			return m.loadStorage()
		case "t":
			m.week = !m.week
			m.offset = 0
		case "left", "h":
			m.offset = max(0, min(m.offset+1, len(m.series())-1))
		case "right", "l":
			m.offset = max(0, m.offset-1)
		case "r":
			if m.cancel != nil {
				m.cancel()
			}
			m.serial++
			m.loading, m.problem, m.buckets, m.visible = true, "", nil, nil
			m.target = workflow.Target{}
			return m.Init()
		case "/":
			m.stage = search
		case "esc":
			m.filter = ""
			return m.refilter()
		case "up", "k":
			m.cursor--
		case "down", "j":
			m.cursor++
		case "home":
			m.cursor = 0
		case "end":
			m.cursor = len(m.visible) - 1
		case "pgup":
			m.cursor -= m.height - 10
		case "pgdown":
			m.cursor += m.height - 10
		case "enter":
			if m.target.Region != "" && m.problem == "" {
				m.stage = review
				m.typed = ""
			}
		}
		m.cursor = max(0, min(m.cursor, len(m.visible)-1))
		if m.cursor != old {
			return m.inspect()
		}
	}
	return nil
}
