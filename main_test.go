package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/manifoldco/promptui"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	"github.com/soapiestwaffles/s3-nuke/pkg/aws/cloudwatch"
	"github.com/soapiestwaffles/s3-nuke/pkg/aws/s3"
)

// Run Kong with the real command line and collect both CLI and logger output.
func captureCLI(t *testing.T, args ...string) func(...string) string {
	t.Helper()
	out, err := os.CreateTemp(t.TempDir(), "cli")
	if err != nil {
		t.Fatal(err)
	}
	stdout, stderr, argv := os.Stdout, os.Stderr, os.Args
	logger, level := log.Logger, zerolog.GlobalLevel()
	t.Cleanup(func() {
		os.Stdout, os.Stderr, os.Args = stdout, stderr, argv
		log.Logger = logger
		zerolog.SetGlobalLevel(level)
		_ = out.Close()
	})
	os.Stdout, os.Stderr, os.Args = out, out, append([]string{"s3-nuke"}, args...)
	t.Setenv("AWS_REGION", "us-west-2")
	t.Setenv("AWS_ENDPOINT", "https://offline.invalid")
	t.Setenv("AWS_PROFILE", "offline")
	return func(want ...string) string {
		t.Helper()
		b, err := os.ReadFile(out.Name())
		if err != nil {
			t.Fatal(err)
		}
		for _, msg := range want {
			if !strings.Contains(string(b), msg) {
				t.Errorf("missing %q in %s", msg, b)
			}
		}
		return string(b)
	}
}

func TestVersion(t *testing.T) {
	output := captureCLI(t, "--version")
	if err := os.Unsetenv("AWS_REGION"); err != nil {
		t.Fatal(err)
	}
	main()
	if version == "" || commit == "" || date == "" {
		t.Errorf("incomplete build metadata: version=%q commit=%q date=%q", version, commit, date)
	}
	output("▄████▄", "▐━━▌", "Find new releases at https://github.com/soapiestwaffles/s3-nuke/releases",
		"version....: "+version, "commit.....: "+commit, "date.......: "+date)
	if got := os.Getenv("AWS_REGION"); got != "us-east-1" {
		t.Errorf("default region = %q", got)
	}
}

const bucketName = "selected"

type fakeS3 struct {
	s3.Service
	buckets              []s3.Bucket
	bucketErr, regionErr error
	listErr, deleteErr   error
	deleting             chan struct{}
	versions             []s3.ObjectVersion
	attempted            atomic.Int32
	clients              atomic.Int32
}

func (s *fakeS3) GetAllBuckets(context.Context) ([]s3.Bucket, error) {
	return s.buckets, s.bucketErr
}

func (s *fakeS3) GetBucketRegion(_ context.Context, bucket string) (string, error) {
	if bucket != bucketName {
		return "", errors.New("wrong bucket")
	}
	return "eu-west-1", s.regionErr
}

func (s *fakeS3) ListObjectVersions(_ context.Context, bucket string, _, _, _ *string) ([]s3.ObjectVersion, *string, *string, error) {
	if bucket != bucketName {
		return nil, nil, nil, errors.New("listing wrong bucket")
	}
	return s.versions, nil, nil, s.listErr
}

func (s *fakeS3) DeleteObjects(_ context.Context, bucket string, objs []s3.ObjectIdentifier) ([]s3.ObjectIdentifier, error) {
	attempted := s.attempted.Add(int32(len(objs)))
	// In the two-worker case, hold each batch until both workers are deleting.
	if s.deleting != nil {
		if attempted == int32(len(s.versions)) {
			close(s.deleting)
		}
		select {
		case <-s.deleting:
		case <-time.After(5 * time.Second):
			return nil, errors.New("timed out waiting for concurrent deletion")
		}
	}
	if bucket != bucketName {
		return nil, errors.New("deleting wrong bucket")
	}
	var deleted []s3.ObjectIdentifier
	for _, obj := range objs {
		if *obj.Key != "locked" {
			deleted = append(deleted, obj)
		}
	}
	return deleted, s.deleteErr
}

type fakeMetrics struct {
	cloudwatch.Service
	results *cloudwatch.S3ObjectCountResults
}

func (m fakeMetrics) GetS3ObjectCount(_ context.Context, bucket string, hours int, period int32) (*cloudwatch.S3ObjectCountResults, error) {
	if bucket != bucketName || hours != 720 || period != 86400 || m.results == nil {
		return nil, errors.New("metrics unavailable")
	}
	return m.results, nil
}

func testCommand(t *testing.T, svc *fakeS3, endpoint, profile string, metrics *cloudwatch.S3ObjectCountResults) command {
	check := func(gotEndpoint, gotProfile, region, wantRegion string) {
		if gotEndpoint != endpoint || gotProfile != profile || region != wantRegion {
			t.Errorf("client got (%q, %q, %q), want (%q, %q, %q)", gotEndpoint, gotProfile, region, endpoint, profile, wantRegion)
		}
	}
	return command{
		newS3: func(e, p, r string) s3.Service {
			wantRegion := "eu-west-1"
			if svc.clients.Add(1) == 1 {
				wantRegion = ""
			}
			check(e, p, r, wantRegion)
			return svc
		},
		newCloudWatch: func(e, p, r string) cloudwatch.Service {
			check(e, p, r, "eu-west-1")
			return fakeMetrics{results: metrics}
		},
		selectBucket: func(buckets []s3.Bucket) (string, error) {
			return *buckets[len(buckets)-1].Name, nil
		},
		matchPhrase: func() bool { return true },
		confirm: func(prompt *promptui.Prompt) (string, error) {
			if !prompt.IsConfirm || !strings.Contains(prompt.Label.(string), "[bucket: "+bucketName+"]") {
				t.Errorf("unexpected confirmation: %v", prompt.Label)
			}
			return "Y", nil
		},
	}
}

type codedError struct{ error }

func (codedError) ExitCode() int { return 42 }

func TestCLIStopsBeforeDeletion(t *testing.T) {
	failed := errors.New("failed")
	wrapped := fmt.Errorf("list buckets: %w", codedError{failed})
	buckets := []s3.Bucket{{Name: aws.String(bucketName)}}
	for _, tc := range []struct {
		name       string
		svc        *fakeS3
		selectErr  error
		mismatch   bool
		answer     string
		confirmErr error
		code       int
		message    string
	}{
		{name: "empty", svc: &fakeS3{}, message: "No buckets found!"},
		{name: "bucket list", svc: &fakeS3{bucketErr: failed}, code: 1, message: "s3-nuke: error: failed"},
		{name: "wrapped exit code", svc: &fakeS3{bucketErr: wrapped}, code: 42, message: "s3-nuke: error: list buckets: failed"},
		{name: "selection", svc: &fakeS3{buckets: buckets}, selectErr: failed, code: 1, message: "Error selecting bucket!"},
		{name: "region", svc: &fakeS3{buckets: buckets, regionErr: failed}, code: 1, message: "Error detecting bucket region! failed"},
		{name: "phrase", svc: &fakeS3{buckets: buckets}, mismatch: true, code: 1, message: "Phrase did not match"},
		{name: "declined", svc: &fakeS3{buckets: buckets}, answer: "n", message: "Command aborted!"},
		{name: "interrupted", svc: &fakeS3{buckets: buckets}, answer: "y", confirmErr: failed, message: "Command aborted!"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			output := captureCLI(t)
			tc.svc.versions = []s3.ObjectVersion{objectVersion(0)}
			cmd := testCommand(t, tc.svc, os.Getenv("AWS_ENDPOINT"), os.Getenv("AWS_PROFILE"), nil)
			if tc.selectErr != nil {
				cmd.selectBucket = func([]s3.Bucket) (string, error) { return "", tc.selectErr }
			}
			cmd.matchPhrase = func() bool { return !tc.mismatch }
			cmd.confirm = func(*promptui.Prompt) (string, error) {
				if tc.answer == "" {
					t.Fatal("unexpected confirmation")
				}
				return tc.answer, tc.confirmErr
			}
			if got := cmd.run(); got != tc.code {
				t.Errorf("exit code = %d, want %d", got, tc.code)
			}
			output(tc.message)
			if tc.svc.clients.Load() != 1 || tc.svc.attempted.Load() != 0 {
				t.Error("started deletion before both confirmations")
			}
			if zerolog.GlobalLevel() != zerolog.ErrorLevel {
				t.Error("expected error logging by default")
			}
		})
	}
}

func objectVersion(i int) s3.ObjectVersion {
	return s3.ObjectVersion{ObjectIdentifier: s3.ObjectIdentifier{
		Key: aws.String("key"), VersionID: aws.String(strconv.Itoa(i)),
	}}
}

func TestCLIDelete(t *testing.T) {
	for _, tc := range []struct {
		name               string
		args               []string
		level              zerolog.Level
		workers            int32
		partial            bool
		listErr, deleteErr error
		code               int
		messages           []string
		summary            string
	}{
		{name: "success", args: []string{"--debug", "--warn"}, level: zerolog.DebugLevel, workers: 5,
			messages: []string{"bucket metrics were not available", "Nuke complete!"}, summary: "Removed 1 objects"},
		{name: "partial", args: []string{"--warn", "--concurrency=2"}, level: zerolog.WarnLevel, workers: 2, partial: true, code: 1,
			messages: []string{"Bucket object count: 1,234", "some key/versions were not able to be deleted"}, summary: "Removed 1,001 objects\nerror: 1 versions could not be removed"},
		{name: "list failure", level: zerolog.ErrorLevel, workers: 5, listErr: errors.New("cannot list"), code: 1, messages: []string{"error: cannot list"}},
		{name: "worker failure", level: zerolog.ErrorLevel, workers: 5, deleteErr: errors.New("cannot delete"), code: 1, messages: []string{"error: cannot delete"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const endpoint, profile = "https://override.invalid", "override"
			output := captureCLI(t, append(tc.args, "-e", endpoint, "-p", profile)...)
			svc := &fakeS3{
				buckets: []s3.Bucket{{Name: aws.String("other")}, {Name: aws.String(bucketName)}},
				listErr: tc.listErr, deleteErr: tc.deleteErr,
			}
			var metrics *cloudwatch.S3ObjectCountResults
			n := 1
			if tc.partial {
				metrics = &cloudwatch.S3ObjectCountResults{Values: []float64{1234}, Timestamps: []time.Time{time.Now()}}
				n = 1002
				svc.deleting = make(chan struct{})
			}
			for i := range n {
				svc.versions = append(svc.versions, objectVersion(i))
			}
			if tc.partial {
				svc.versions[n-1].Key = aws.String("locked")
			}
			cmd := testCommand(t, svc, endpoint, profile, metrics)
			if got := cmd.run(); got != tc.code {
				t.Errorf("exit code = %d, want %d", got, tc.code)
			}
			got := output(append(tc.messages, "Using AWS endpoint: "+endpoint, "bucket located in eu-west-1", "This will destroy all versions")...)
			if tc.summary != "" && !strings.HasSuffix(got, tc.summary+"\n") {
				t.Errorf("expected final line %q, got %q", tc.summary, got)
			}
			if tc.code != 0 && strings.Contains(got, "Nuke complete!") {
				t.Error("reported success on error")
			}
			if tc.listErr != nil {
				n = 0
			}
			if svc.attempted.Load() != int32(n) || svc.clients.Load() != tc.workers+2 {
				t.Errorf("attempted %d with %d S3 clients, want %d with %d", svc.attempted.Load(), svc.clients.Load(), n, tc.workers+2)
			}
			if zerolog.GlobalLevel() != tc.level || os.Getenv("AWS_REGION") != "us-west-2" {
				t.Errorf("log level = %v, region = %s", zerolog.GlobalLevel(), os.Getenv("AWS_REGION"))
			}
		})
	}
}

func TestNukeStopsOnProgressOutputError(t *testing.T) {
	output, err := os.CreateTemp(t.TempDir(), "progress")
	if err != nil {
		t.Fatal(err)
	}
	if err := output.Close(); err != nil {
		t.Fatal(err)
	}
	stderr := os.Stderr
	t.Cleanup(func() { os.Stderr = stderr })
	os.Stderr = output
	cmd := command{}
	if err := cmd.nuke(t.Context(), "", "", bucketName, "eu-west-1", 1); !errors.Is(err, os.ErrClosed) {
		t.Fatalf("expected closed output error, got %v", err)
	}
}

func TestDemoAndInvalidWorkersNeverUseAWS(t *testing.T) {
	for _, arg := range []string{"--demo", "--concurrency=0", "--concurrency=-1"} {
		t.Run(arg, func(t *testing.T) {
			output := captureCLI(t, arg)
			cmd := command{selectBucket: func([]s3.Bucket) (string, error) { return "infra-state", nil }, matchPhrase: func() bool { return true }, confirm: func(*promptui.Prompt) (string, error) { return "y", nil }}
			code := cmd.run()
			if arg == "--demo" {
				output("▄████▄", "▐━━▌", "DEMO", "Removed 248 objects")
				if code != 0 {
					t.Fatal(code)
				}
			} else {
				output("must be positive")
				if code == 0 {
					t.Fatal("accepted invalid worker count")
				}
			}
		})
	}
}
