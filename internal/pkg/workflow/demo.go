package workflow

import (
	"context"
	"fmt"
	"time"

	"github.com/soapiestwaffles/s3-nuke/pkg/aws/cloudwatch"
	"github.com/soapiestwaffles/s3-nuke/pkg/aws/s3"
)

// Demo is a fixed, offline rehearsal. Every run starts with the same inventory.
func Demo() Client {
	return Client{
		S3:      func(string) s3.Service { return demoS3{} },
		Metrics: func(string) cloudwatch.Service { return demoMetrics{} },
	}
}

type demoS3 struct{ s3.Service }
type demoMetrics struct{ cloudwatch.Service }
type sample struct {
	name, region string
	count        int
}

var samples = []sample{
	{"atlas-build-artifacts", "us-west-2", 128640},
	{"atlas-edge-logs", "us-east-1", 84620},
	{"atlas-media-staging", "us-west-2", 12308},
	{"backup-eu-central", "eu-central-1", 41002},
	{"ci-runner-cache", "us-east-2", 5843},
	{"data-lake-dev", "us-west-2", 312754},
	{"exports-sandbox", "us-east-1", 0},
	{"infra-state", "us-west-2", 248},
	{"nightly-snapshots", "eu-west-1", 38912},
	{"preview-thumbnails", "us-east-1", 7024},
	{"reports-archive", "ap-south-1", 21294},
	{"web-assets-prod", "us-west-2", 10489},
}

func lookup(name string) sample {
	for _, s := range samples {
		if s.name == name {
			return s
		}
	}
	return sample{}
}

func (demoS3) GetAllBuckets(context.Context) ([]s3.Bucket, error) {
	var buckets []s3.Bucket
	for i, s := range samples {
		created := time.Date(2023+i%3, time.Month(i+1), 12+i, 11, 30, 0, 0, time.UTC)
		buckets = append(buckets, s3.Bucket{Name: &s.name, CreationDate: &created})
	}
	return buckets, nil
}

func (demoS3) GetBucketRegion(_ context.Context, name string) (string, error) {
	if r := lookup(name).region; r != "" {
		return r, nil
	}
	return "", fmt.Errorf("unknown demo bucket %q", name)
}

func (demoMetrics) GetS3ObjectCount(_ context.Context, name string, _ int, _ int32) (*cloudwatch.S3ObjectCountResults, error) {
	data := &cloudwatch.S3ObjectCountResults{}
	for i, percent := range []int{100, 94, 97, 88, 89, 84, 80, 82, 71, 73, 65, 68, 72, 59, 56, 60, 58, 50, 52, 45, 49, 41, 34, 37, 33, 29, 36, 29, 20, 22} {
		data.Values = append(data.Values, float64(lookup(name).count*percent/100))
		data.Timestamps = append(data.Timestamps, time.Now().UTC().Truncate(24*time.Hour).AddDate(0, 0, -i))
	}
	return data, nil
}

func (demoS3) ListObjectVersions(ctx context.Context, name string, key, _, _ *string) ([]s3.ObjectVersion, *string, *string, error) {
	select {
	case <-ctx.Done():
		return nil, nil, nil, ctx.Err()
	case <-time.After(30 * time.Millisecond):
	}
	start := 0
	if key != nil {
		if _, err := fmt.Sscan(*key, &start); err != nil {
			return nil, nil, nil, err
		}
	}
	count := lookup(name).count
	rows := make([]s3.ObjectVersion, min(1000, count-start))
	for i := range rows {
		k := fmt.Sprint(i + start)
		rows[i].Key = &k
	}
	if end := start + len(rows); end < count {
		next := fmt.Sprint(end)
		return rows, &next, nil, nil
	}
	return rows, nil, nil, nil
}

func (demoS3) DeleteObjects(ctx context.Context, _ string, items []s3.ObjectIdentifier) ([]s3.ObjectIdentifier, error) {
	return items, ctx.Err()
}

func (demoMetrics) GetS3ByteCount(_ context.Context, name string, _ cloudwatch.StorageType, _ int, _ int32) (*cloudwatch.S3ByteCountResults, error) {
	data := &cloudwatch.S3ByteCountResults{}
	today := time.Now().UTC().Truncate(24 * time.Hour)
	size := int64(lookup(name).count) * 1423760
	for i, percent := range []int64{100, 103, 97, 94, 87, 80, 79, 78, 80, 91, 91, 90, 93, 89, 78, 75, 74, 71, 73, 49, 46, 42, 41, 45, 33, 35, 30, 25, 21, 18} {
		data.Values = append(data.Values, float64(size*percent/100))
		data.Timestamps = append(data.Timestamps, today.AddDate(0, 0, -i))
	}
	return data, nil
}
