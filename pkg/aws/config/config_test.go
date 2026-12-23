package config

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/aws/retry"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
)

func setupProfiles(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "config")
	if err := os.WriteFile(path, []byte("[default]\nregion = us-east-1\n[profile testing]\nregion = us-west-1\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AWS_CONFIG_FILE", path)
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", filepath.Join(dir, "credentials"))
	t.Setenv("AWS_PROFILE", "default")
	t.Setenv("AWS_REGION", "")
	t.Setenv("AWS_DEFAULT_REGION", "")
	t.Setenv("AWS_CONTAINER_CREDENTIALS_FULL_URI", "")
	t.Setenv("AWS_CONTAINER_CREDENTIALS_RELATIVE_URI", "")
	t.Setenv("AWS_EC2_METADATA_DISABLED", "true")
}

func checkConfig(t *testing.T, cfg aws.Config, err error, region string) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Region != region {
		t.Errorf("region = %q, want %q", cfg.Region, region)
	}
	if _, ok := cfg.Retryer().(*retry.AdaptiveMode); !ok {
		t.Error("expected adaptive retry mode")
	}
}

func TestNew(t *testing.T) {
	setupProfiles(t)
	cfg, err := New("us-west-2")
	checkConfig(t, cfg, err, "us-west-2")
}

func TestNewWithProfile(t *testing.T) {
	setupProfiles(t)
	cfg, err := NewWithProfile("", "")
	checkConfig(t, cfg, err, "us-east-1")

	cfg, err = NewWithProfile("", "testing")
	checkConfig(t, cfg, err, "us-west-1")

	cfg, err = NewWithProfile("us-west-2", "default")
	checkConfig(t, cfg, err, "us-west-2")

	_, err = NewWithProfile("us-east-1", "missing")
	var missing awsconfig.SharedConfigProfileNotExistError
	if !errors.As(err, &missing) || missing.Profile != "missing" {
		t.Errorf("expected missing profile error, got %v", err)
	}
}
