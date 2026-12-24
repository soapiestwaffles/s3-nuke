package workflow

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/soapiestwaffles/s3-nuke/pkg/aws/s3"
)

func TestDemoRehearsal(t *testing.T) {
	c := Demo()
	ctx := t.Context()
	svc := c.S3("")
	buckets, err := svc.GetAllBuckets(ctx)
	if err != nil || len(buckets) == 0 {
		t.Fatal("missing demo data")
	}
	target, err := c.Inspect(ctx, svc, "infra-state")
	if err != nil || target.Region == "" || target.Estimate == nil {
		t.Fatal(target, err)
	}
	for _, tc := range []struct {
		name    string
		confirm bool
		workers int
	}{
		{"other", true, 1}, {target.Name, false, 1}, {target.Name, true, 0},
	} {
		if _, err := c.Start(ctx, target, tc.workers, tc.name, tc.confirm); err == nil {
			t.Fatal("accepted invalid start", tc)
		}
	}
	for _, stop := range []bool{false, true} {
		job, err := c.Start(ctx, target, 2, target.Name, true)
		if err != nil {
			t.Fatal(err)
		}
		if stop {
			job.Stop()
		}
		deadline := time.Now().Add(2 * time.Second)
		for !job.Status().Done && time.Now().Before(deadline) {
			time.Sleep(time.Millisecond)
		}
		status := job.Status()
		if !status.Done || status.Stopped != stop || status.Error != "" || (!stop && int64(status.Removed) != *target.Estimate) {
			t.Fatal(status)
		}
	}
}

type blockedQueue struct{ s3.Service }

func (blockedQueue) ListObjectVersions(context.Context, string, *string, *string, *string) ([]s3.ObjectVersion, *string, *string, error) {
	return make([]s3.ObjectVersion, 110000), nil, nil, nil
}
func (blockedQueue) DeleteObjects(context.Context, string, []s3.ObjectIdentifier) ([]s3.ObjectIdentifier, error) {
	return nil, errors.New("access denied")
}

func TestWorkerFailureReleasesFullQueue(t *testing.T) {
	c := Client{S3: func(string) s3.Service { return blockedQueue{} }}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	_, err := c.Delete(ctx, Target{Name: "test", Region: "test"}, 1, nil)
	if err == nil || err.Error() != "access denied" || ctx.Err() != nil {
		t.Fatal(err, ctx.Err())
	}
}
