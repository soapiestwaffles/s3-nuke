package main

import (
	"context"
	"embed"
	"errors"
	"flag"
	"fmt"
	"os"
	"sync"

	"github.com/soapiestwaffles/s3-nuke/internal/pkg/workflow"
	"github.com/soapiestwaffles/s3-nuke/pkg/aws/s3"
	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
)

//go:embed all:frontend
var assets embed.FS

type Settings struct {
	Profile  string
	Endpoint string
	Demo     bool
	Workers  int
}

type App struct {
	ctx      context.Context
	settings Settings
	client   workflow.Client

	mu         sync.Mutex
	buckets    []s3.Bucket
	target     workflow.Target
	job        *workflow.Job
	revision   int
	cancel     context.CancelFunc
	inspection context.Context
}

func main() {
	var settings Settings
	flag.BoolVar(&settings.Demo, "demo", false, "Use a fixed offline inventory")
	flag.StringVar(&settings.Profile, "profile", os.Getenv("AWS_PROFILE"), "AWS profile")
	flag.StringVar(&settings.Endpoint, "aws-endpoint", os.Getenv("AWS_ENDPOINT"), "AWS endpoint override")
	flag.IntVar(&settings.Workers, "concurrency", 5, "Delete workers")
	flag.Parse()
	if settings.Workers < 1 {
		fmt.Fprintln(os.Stderr, "--concurrency must be positive")
		os.Exit(1)
	}
	app := newApp(settings)
	err := wails.Run(&options.App{
		Title: "S3 Nuke", Width: 1130, Height: 760, MinWidth: 850, MinHeight: 620,
		BackgroundColour: options.NewRGB(11, 17, 27),
		AssetServer:      &assetserver.Options{Assets: assets},
		OnStartup:        func(ctx context.Context) { app.ctx = ctx },
		OnBeforeClose:    func(context.Context) bool { return app.busy() },
		OnShutdown:       func(context.Context) { app.shutdown() },
		Bind:             []interface{}{app},
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func newApp(settings Settings) *App {
	client := workflow.AWS(settings.Endpoint, settings.Profile)
	if settings.Demo {
		settings.Profile, settings.Endpoint = "offline", ""
		client = workflow.Demo()
	}
	return &App{settings: settings, client: client}
}

func (a *App) Settings() Settings { return a.settings }
func (a *App) busy() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.job != nil && !a.job.Status().Done
}

func (a *App) shutdown() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.cancel != nil {
		a.cancel()
	}
	if a.job != nil {
		a.job.Stop()
	}
}

// A change of selection invalidates the previous review immediately. Never
// accept a region, endpoint or replacement bucket from a confirmation dialog.
func (a *App) begin(name string) (context.Context, int, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.job != nil && !a.job.Status().Done {
		return nil, 0, errors.New("a deletion is running")
	}
	if a.cancel != nil {
		a.cancel()
	}
	a.revision++
	a.target = workflow.Target{}
	if name == "" {
		a.buckets = nil
	} else {
		found := false
		for _, b := range a.buckets {
			if b.Name != nil && *b.Name == name {
				found = true
				break
			}
		}
		if !found {
			return nil, 0, errors.New("select a listed bucket")
		}
	}
	ctx, cancel := context.WithCancel(a.ctx)
	a.cancel = cancel
	a.inspection = ctx
	return ctx, a.revision, nil
}

func (a *App) Buckets() ([]s3.Bucket, error) {
	ctx, id, err := a.begin("")
	if err != nil {
		return nil, err
	}
	buckets, err := a.client.S3("").GetAllBuckets(ctx)
	a.mu.Lock()
	defer a.mu.Unlock()
	if id != a.revision {
		return nil, context.Canceled
	}
	if err == nil {
		a.buckets = buckets
	}
	return buckets, err
}

func (a *App) Inspect(name string) (workflow.Target, error) {
	if name == "" {
		return workflow.Target{}, errors.New("no bucket selected")
	}
	ctx, id, err := a.begin(name)
	if err != nil {
		return workflow.Target{}, err
	}
	target, err := a.client.Inspect(ctx, a.client.S3(""), name)
	a.mu.Lock()
	defer a.mu.Unlock()
	if id != a.revision {
		return workflow.Target{}, context.Canceled
	}
	if err == nil {
		a.target = target
	}
	return target, err
}

func (a *App) Start(typed string, confirmed bool) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.job != nil && !a.job.Status().Done {
		return errors.New("a deletion is running")
	}
	job, err := a.client.Start(a.ctx, a.target, a.settings.Workers, typed, confirmed)
	if err != nil {
		return err
	}
	a.job = job
	a.target = workflow.Target{}
	return nil
}

func (a *App) Status() workflow.Status {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.job == nil {
		return workflow.Status{Done: true, Error: "No active job"}
	}
	return a.job.Status()
}

func (a *App) Stop() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.job != nil {
		a.job.Stop()
	}
}

// Storage loads optional size data for the inspected bucket without changing
// the deletion target. An old response must not follow a new selection.
func (a *App) Storage(name string) ([]workflow.Sample, error) {
	a.mu.Lock()
	target, id, ctx := a.target, a.revision, a.inspection
	a.mu.Unlock()
	if name == "" || target.Name != name || ctx == nil {
		return nil, errors.New("select a bucket before inspecting storage")
	}
	data, err := a.client.Storage(ctx, target)
	a.mu.Lock()
	defer a.mu.Unlock()
	if id != a.revision || a.target.Name != name {
		return nil, context.Canceled
	}
	return data, err
}
