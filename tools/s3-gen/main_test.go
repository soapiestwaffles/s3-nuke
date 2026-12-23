package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/manifoldco/promptui"
	"github.com/soapiestwaffles/s3-nuke/pkg/aws/s3"
)

type bucket struct {
	name, region string
	versioned    bool
	keys         []string
}

type recorder struct {
	s3.Service
	buckets []bucket
	failAt  int
	calls   int
}

func (r *recorder) result() error {
	r.calls++
	if r.calls == r.failAt {
		return errors.New("access denied")
	}
	return nil
}

func (r *recorder) CreateBucketSimple(_ context.Context, name, region string, versioned bool) error {
	r.buckets = append(r.buckets, bucket{name: name, region: region, versioned: versioned})
	return r.result()
}

func (r *recorder) PutObjectSimple(_ context.Context, name, key string, body io.Reader) (*string, *string, error) {
	b := &r.buckets[len(r.buckets)-1]
	data, err := io.ReadAll(body)
	if err != nil || name != b.name || len(strings.Fields(string(data))) != 20 {
		return nil, nil, fmt.Errorf("unexpected put: bucket=%s body=%q err=%v", name, data, err)
	}
	b.keys = append(b.keys, key)
	return nil, nil, r.result()
}

func invoke(t *testing.T, cmd command, wantCode int, args ...string) string {
	t.Helper()
	output, err := os.CreateTemp(t.TempDir(), "output")
	if err != nil {
		t.Fatal(err)
	}
	argsBefore, stdout := os.Args, os.Stdout
	defer func() {
		os.Args, os.Stdout = argsBefore, stdout
		_ = output.Close()
	}()
	t.Setenv("AWS_ENDPOINT", "")
	t.Setenv("AWS_PROFILE", "offline")
	t.Setenv("AWS_REGION", "us-west-2")
	os.Args, os.Stdout = append([]string{"s3-gen"}, args...), output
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

func TestAbortBeforeCreatingClient(t *testing.T) {
	for _, tt := range []struct {
		answer string
		err    error
	}{{"n", nil}, {"y", errors.New("interrupted")}} {
		cmd := command{
			confirm: func(p *promptui.Prompt) (string, error) {
				if !p.IsConfirm || p.Label != "Create resources [2 bucket(s)]/[3 object(s)]/[4 version(s)]" {
					t.Errorf("unexpected prompt: %+v", p)
				}
				return tt.answer, tt.err
			},
			newS3: func(...s3.ServiceOption) s3.Service { t.Fatal("created client after abort"); return nil },
		}
		out := invoke(t, cmd, 0, "-n", "2", "-o", "3", "-v", "4")
		if !strings.HasSuffix(out, "Command aborted!\n") {
			t.Errorf("unexpected output: %q", out)
		}
	}
}

func TestGenerate(t *testing.T) {
	for _, versions := range []int{1, 3} {
		t.Run(fmt.Sprintf("%d versions", versions), func(t *testing.T) {
			r := &recorder{}
			prompted := false
			cmd := command{
				newS3:   func(...s3.ServiceOption) s3.Service { return r },
				confirm: func(*promptui.Prompt) (string, error) { prompted = true; return "Y", nil },
			}
			args := []string{"-n", "2", "-o", "2", "-v", fmt.Sprint(versions), "-p", "demo", "-r", "eu-west-1", "-e", "http://localhost"}
			if versions == 3 {
				args = append(args, "--yes")
			}
			out := invoke(t, cmd, 0, args...)
			if prompted != (versions == 1) || !strings.Contains(out, "Using AWS endpoint: http://localhost") || !strings.HasSuffix(out, "resources created!\n") {
				t.Fatalf("prompted=%v, output=%s", prompted, out)
			}
			if len(r.buckets) != 2 || r.buckets[0].name == r.buckets[1].name {
				t.Fatalf("expected two distinct buckets: %+v", r.buckets)
			}
			for _, b := range r.buckets {
				if !strings.HasPrefix(b.name, "demo-") || uuid.Validate(strings.TrimPrefix(b.name, "demo-")) != nil || b.region != "eu-west-1" || b.versioned != (versions > 1) {
					t.Errorf("incorrect bucket: %+v", b)
				}
				if len(b.keys) != 2*versions || b.keys[0] == b.keys[versions] {
					t.Fatalf("want two distinct keys with %d versions each, got %v", versions, b.keys)
				}
				for i, key := range b.keys {
					if key != b.keys[i/versions*versions] || uuid.Validate(key) != nil {
						t.Errorf("unexpected key at index %d in %v", i, b.keys)
					}
				}
			}
		})
	}
}

func TestGenerationStopsOnError(t *testing.T) {
	for i, op := range []string{"creating a new bucket", "putting object", "putting new object version"} {
		t.Run(op, func(t *testing.T) {
			r := &recorder{failAt: i + 1}
			cmd := command{newS3: func(...s3.ServiceOption) s3.Service { return r }}
			out := invoke(t, cmd, 1, "-n", "2", "-o", "2", "-v", "3", "--yes")
			if r.calls != r.failAt {
				t.Fatalf("got %d calls, want %d", r.calls, r.failAt)
			}
			b := r.buckets[0]
			want := "an error occurred while " + op + ": access denied\nbucket name: " + b.name
			if i > 0 {
				want += ", key name: " + b.keys[0]
			}
			if !strings.Contains(out, "create versions") || !strings.HasSuffix(out, want+"\n") || strings.Contains(out, "resources created!") {
				t.Errorf("expected progress followed by %q, got %s", want, out)
			}
		})
	}
}

func TestZeroCountProgress(t *testing.T) {
	for _, tt := range []struct {
		name                       string
		buckets, objects, versions int
		failAt, code, calls        int
	}{
		{"no buckets", 0, 1, 1, 0, 0, 0},
		{"no objects", 1, 0, 1, 0, 0, 1},
		{"no extra versions", 1, 1, 0, 0, 0, 2},
		{"creation fails with no objects", 1, 0, 1, 1, 1, 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := &recorder{failAt: tt.failAt}
			cmd := command{newS3: func(...s3.ServiceOption) s3.Service { return r }}
			out := invoke(t, cmd, tt.code, "-n", fmt.Sprint(tt.buckets), "-o", fmt.Sprint(tt.objects), "-v", fmt.Sprint(tt.versions), "--yes")
			if r.calls != tt.calls || len(r.buckets) != tt.buckets || strings.Contains(out, "NaN") || !strings.Contains(out, "create versions") {
				t.Errorf("calls=%d, buckets=%d, output=%s", r.calls, len(r.buckets), out)
			}
		})
	}
}

func TestInvalidObjectCountReportsProgressError(t *testing.T) {
	r := &recorder{}
	out := invoke(t, command{newS3: func(...s3.ServiceOption) s3.Service { return r }}, 0, "-n", "1", "--num-objects=-1", "-v", "1", "--yes")
	if r.calls != 1 || !strings.Contains(out, "UI error occurred:") {
		t.Errorf("calls=%d output=%s", r.calls, out)
	}
}
