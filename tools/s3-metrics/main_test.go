package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/guptarohit/asciigraph"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	"github.com/soapiestwaffles/s3-nuke/pkg/aws/cloudwatch"
	"github.com/soapiestwaffles/s3-nuke/pkg/aws/s3"
)

type metricsStub struct {
	s3.Service
	t           *testing.T
	listErr     error
	fail, empty string
	calls       []string
	objects     cloudwatch.S3ObjectCountResults
	bytes       cloudwatch.S3ByteCountResults
}

func (m *metricsStub) record(stage string) error {
	m.calls = append(m.calls, stage)
	if m.fail == stage {
		return errors.New(stage + " failed")
	}
	return nil
}

func (m *metricsStub) GetAllBuckets(context.Context) ([]s3.Bucket, error) {
	err := m.record("list")
	if m.listErr != nil {
		return nil, m.listErr
	}
	if err != nil || m.empty == "list" {
		return nil, err
	}
	first, second := "first", "selected"
	return []s3.Bucket{{Name: &first}, {Name: &second}}, nil
}

func (m *metricsStub) selectBucket(buckets []s3.Bucket) (string, error) {
	if len(buckets) != 2 || *buckets[0].Name != "first" || *buckets[1].Name != "selected" {
		m.t.Fatalf("unexpected buckets %v", buckets)
	}
	return *buckets[1].Name, m.record("select")
}

func (m *metricsStub) GetBucketRegion(_ context.Context, bucket string) (string, error) {
	if bucket != "selected" {
		m.t.Errorf("looked up %q", bucket)
	}
	return "eu-west-2", m.record("region")
}

func (m *metricsStub) GetS3ObjectCount(_ context.Context, bucket string, hours int, period int32) (*cloudwatch.S3ObjectCountResults, error) {
	if bucket != "selected" || hours != 720 || period != 60 {
		m.t.Errorf("object query: %s %d %d", bucket, hours, period)
	}
	return &m.objects, m.record("objects")
}

func (m *metricsStub) GetS3ByteCount(_ context.Context, bucket string, class cloudwatch.StorageType, hours int, period int32) (*cloudwatch.S3ByteCountResults, error) {
	if bucket != "selected" || class != cloudwatch.StandardStorage || hours != 720 || period != 60 {
		m.t.Errorf("byte query: %s %s %d %d", bucket, class, hours, period)
	}
	return &m.bytes, m.record("bytes")
}

func (m *metricsStub) invoke(wantCode int, args ...string) string {
	t := m.t
	t.Helper()
	output, err := os.CreateTemp(t.TempDir(), "output")
	if err != nil {
		t.Fatal(err)
	}
	oldArgs, stdout, stderr := os.Args, os.Stdout, os.Stderr
	logger, level := log.Logger, zerolog.GlobalLevel()
	defer func() {
		os.Args, os.Stdout, os.Stderr = oldArgs, stdout, stderr
		log.Logger = logger
		zerolog.SetGlobalLevel(level)
		_ = output.Close()
	}()
	t.Setenv("AWS_ENDPOINT", "")
	t.Setenv("AWS_PROFILE", "offline")
	os.Args, os.Stdout, os.Stderr = append([]string{"s3-metrics"}, args...), output, output
	cmd := command{
		newS3:         func(...s3.ServiceOption) s3.Service { return m },
		selectBucket:  m.selectBucket,
		newCloudWatch: func(...cloudwatch.ServiceOption) cloudwatch.Service { return m },
	}
	code := cmd.run()
	data, err := os.ReadFile(output.Name())
	if err != nil {
		t.Fatal(err)
	}
	if code != wantCode {
		t.Fatalf("exit %d, want %d: %s", code, wantCode, data)
	}
	return string(data)
}

func TestVersion(t *testing.T) {
	t.Setenv("AWS_REGION", "eu-north-1")
	m := &metricsStub{t: t}
	out := m.invoke(0, "--version")
	for _, line := range []string{"version....: " + version, "commit.....: " + commit, "date.......: " + date, "Find new releases at " + releaseURL} {
		if !strings.Contains(out, line) {
			t.Errorf("missing %q in %q", line, out)
		}
	}
	if len(m.calls) != 0 {
		t.Errorf("unexpected calls %v", m.calls)
	}
}

type processError struct{ error }

func (processError) ExitCode() int { return 42 }

func TestListPreservesWrappedExitCode(t *testing.T) {
	t.Setenv("AWS_REGION", "eu-north-1")
	err := fmt.Errorf("list: %w", processError{errors.New("credential process failed")})
	m := &metricsStub{t: t, listErr: err}
	if out := m.invoke(42); !strings.HasSuffix(out, "s3-metrics: error: list: credential process failed\n") {
		t.Errorf("unexpected error output: %q", out)
	}
}

func TestEarlyExit(t *testing.T) {
	for _, tt := range []struct {
		name, fail, empty, calls string
		code                     int
		message                  string
	}{
		{"list error", "list", "", "list", 1, "s3-metrics: error: list failed"},
		{"no buckets", "", "list", "list", 0, "No buckets found! Exiting."},
		{"cancel selection", "select", "", "list select", 1, "Error selecting bucket! Exiting."},
		{"region error", "region", "", "list select region", 1, "Error detecting bucket region! region failed"},
		{"object error", "objects", "", "list select region objects", 1, "error: objects failed"},
		{"byte error", "bytes", "", "list select region objects bytes", 1, "error: bytes failed"},
		{"no objects", "", "objects", "list select region objects bytes", 0, "no cloudwatch metrics found for bucket!"},
		{"no bytes", "", "bytes", "list select region objects bytes", 0, "no cloudwatch metrics found for bucket!"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("AWS_REGION", "eu-north-1")
			m := &metricsStub{t: t, fail: tt.fail, empty: tt.empty}
			if tt.empty != "objects" {
				m.objects.Values = []float64{10}
			}
			if tt.empty != "bytes" {
				m.bytes.Values = []float64{20}
			}
			out := m.invoke(tt.code)
			if got := strings.Join(m.calls, " "); got != tt.calls || !strings.HasSuffix(out, tt.message+"\n") || strings.Contains(out, "past 30 Days") {
				t.Errorf("calls %q, output %q, want %q ending in %q", got, out, tt.calls, tt.message)
			}
			if region := os.Getenv("AWS_REGION"); region != "eu-north-1" {
				t.Errorf("region overwritten: %q", region)
			}
		})
	}
}

func TestMetricsHistoryAndLatestTotals(t *testing.T) {
	t.Setenv("AWS_REGION", "")
	if err := os.Unsetenv("AWS_REGION"); err != nil {
		t.Fatal(err)
	}
	objectsAt := time.Date(2025, 3, 9, 12, 0, 0, 0, time.UTC)
	bytesAt := objectsAt.Add(-time.Hour)
	older := objectsAt.Add(-24 * time.Hour)
	m := &metricsStub{
		t:       t,
		objects: cloudwatch.S3ObjectCountResults{Timestamps: []time.Time{objectsAt, older}, Values: []float64{12000, 300}},
		bytes:   cloudwatch.S3ByteCountResults{Timestamps: []time.Time{bytesAt, older}, Values: []float64{1500, 2000}},
	}
	out := m.invoke(0, "--debug", "-e", "http://localhost", "-p", "test")
	if region := os.Getenv("AWS_REGION"); region != "us-east-1" {
		t.Errorf("default region = %q", region)
	}
	for _, text := range []string{"Using AWS endpoint: http://localhost", "debug logging output enabled", "bucket located in eu-west-2"} {
		if !strings.Contains(out, text) {
			t.Errorf("missing %q in %s", text, out)
		}
	}
	// CloudWatch reports newest first. Render the graphs oldest first and retain the newest totals.
	for _, tt := range []struct {
		values           []float64
		caption, summary string
		updated          time.Time
	}{
		{[]float64{2000, 1500}, "Byte Count for past 30 Days (Standard Storage)", "Approx. bytes currently in bucket (standard storage): 1.5 kB", bytesAt},
		{[]float64{300, 12000}, "Object Count for past 30 Days", "Approx. objects currently in bucket: 12,000", objectsAt},
	} {
		graph := asciigraph.Plot(tt.values, asciigraph.Width(60), asciigraph.Height(10), asciigraph.Caption(tt.caption))
		_, rest, ok := strings.Cut(out, graph+"\n\n"+tt.summary+"\nMetric last updated: ")
		timestamp, _, _ := strings.Cut(rest, "\n")
		if !ok || !strings.HasSuffix(timestamp, " at "+tt.updated.Local().String()) {
			t.Errorf("incorrect graph, total or timestamp for %s: %s", tt.caption, out)
		}
	}
}
