package tui

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/manifoldco/promptui"
	"github.com/soapiestwaffles/s3-nuke/pkg/aws/s3"
)

func TestSelectBucketsPrompt(t *testing.T) {
	original := runSelect
	t.Cleanup(func() { runSelect = original })

	buckets := []s3.Bucket{{Name: aws.String("other")}, {Name: aws.String("My Test Bucket")}}
	runSelect = func(p *promptui.Select) (int, string, error) {
		if p.Searcher("te STbu", 0) || !p.Searcher("te STbu", 1) {
			t.Error("search should ignore case and spaces in both the query and bucket name")
		}
		return 1, "rendered item", nil
	}
	if got, err := SelectBucketsPrompt(buckets); err != nil || got != "My Test Bucket" {
		t.Errorf("selection = %q, %v, want the second bucket's original name", got, err)
	}

	runSelect = func(*promptui.Select) (int, string, error) {
		return 0, "", promptui.ErrInterrupt
	}
	for _, items := range [][]s3.Bucket{buckets[:1], nil} {
		if got, err := SelectBucketsPrompt(items); err != nil || got != "" {
			t.Errorf("interrupted selection = %q, %v, want empty name and nil error", got, err)
		}
	}
}

func TestTypeMatchingPhrase(t *testing.T) {
	originalPrompt, originalGenerator := runPrompt, generatePhrase
	t.Cleanup(func() { runPrompt, generatePhrase = originalPrompt, originalGenerator })
	const phrase = "one two three four"
	generatePhrase = func(n int) string {
		if n != 4 {
			t.Errorf("requested %d words, want 4", n)
		}
		return phrase
	}

	for _, tt := range []struct {
		name, input string
		err         error
		want        bool
	}{
		{"mixed case", "One TWO three Four", nil, true},
		{"mismatch", "one two three five", nil, false},
		{"interrupted", phrase, promptui.ErrInterrupt, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			runPrompt = func(*promptui.Prompt) (string, error) { return tt.input, tt.err }
			if got := TypeMatchingPhrase(); got != tt.want {
				t.Errorf("TypeMatchingPhrase() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestBellSkipper(t *testing.T) {
	path := filepath.Join(t.TempDir(), "stderr")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	original := os.Stderr
	os.Stderr = file
	t.Cleanup(func() { os.Stderr = original })

	bs := &bellSkipper{}
	for _, tt := range []struct {
		input string
		want  int
	}{
		{"hello", 5},
		{"\a", 0},
		{"", 0},
		{"test\acontent", 12},
	} {
		if n, err := bs.Write([]byte(tt.input)); err != nil || n != tt.want {
			t.Errorf("Write(%q) = %d, %v, want %d, nil", tt.input, n, err, tt.want)
		}
	}
	if err := bs.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := file.Stat(); !errors.Is(err, os.ErrClosed) {
		t.Errorf("stderr after Close() returned %v, want closed file", err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "hellotest\acontent" {
		t.Errorf("stderr = %q, %v, want only standalone bells removed", got, err)
	}
}
