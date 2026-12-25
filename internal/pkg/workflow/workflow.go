// Package workflow shares S3 operations between the three interfaces.
package workflow

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/rs/zerolog/log"
	"github.com/soapiestwaffles/s3-nuke/internal/pkg/workers"
	"github.com/soapiestwaffles/s3-nuke/pkg/aws/cloudwatch"
	"github.com/soapiestwaffles/s3-nuke/pkg/aws/s3"
	"golang.org/x/sync/errgroup"
)

type Client struct {
	S3      func(region string) s3.Service
	Metrics func(region string) cloudwatch.Service
}

func AWS(endpoint, profile string) Client {
	return Client{
		S3: func(region string) s3.Service {
			return s3.NewService(s3.WithAWSEndpoint(endpoint), s3.WithProfile(profile), s3.WithRegion(region))
		},
		Metrics: func(region string) cloudwatch.Service {
			return cloudwatch.NewService(cloudwatch.WithAWSEndpoint(endpoint), cloudwatch.WithProfile(profile), cloudwatch.WithRegion(region))
		},
	}
}

type Target struct {
	Name     string
	Region   string
	Estimate *int64
	Updated  time.Time
	History  []Sample // oldest first
}

// Inspect requires the region, but CloudWatch is optional and may lag behind S3.
func (c Client) Inspect(ctx context.Context, svc s3.Service, name string) (Target, error) {
	region, err := svc.GetBucketRegion(ctx, name)
	if err != nil {
		return Target{}, err
	}
	target := Target{Name: name, Region: region}
	metricsCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	data, err := c.Metrics(region).GetS3ObjectCount(metricsCtx, name, 720, 86400)
	if err != nil || data == nil || len(data.Values) == 0 || len(data.Timestamps) == 0 {
		log.Debug().Str("bucket", name).Msg("bucket metrics were not available")
		return target, ctx.Err()
	}
	target.History = history(data.Timestamps, data.Values)
	if len(target.History) > 0 {
		latest := target.History[len(target.History)-1]
		target.Estimate, target.Updated = &latest.Value, latest.Time
	}
	return target, ctx.Err()
}

// Sample retains the actual observation time so gaps are visible on both charts.
type Sample struct {
	Time  time.Time
	Value int64
}

func history(times []time.Time, values []float64) []Sample {
	if len(times) != len(values) {
		return nil
	}
	points := make([]Sample, 0, min(len(times), 30))
	// CloudWatch returns newest first. Use one observation per UTC day.
	for i, t := range times {
		if t.IsZero() || values[i] < 0 {
			continue
		}
		day := t.UTC().Truncate(24 * time.Hour)
		if len(points) > 0 && !day.Before(points[len(points)-1].Time.Truncate(24*time.Hour)) {
			continue
		}
		points = append(points, Sample{Time: t.UTC(), Value: int64(values[i])})
		if len(points) == 30 {
			break
		}
	}
	slices.Reverse(points)
	return points
}

// Storage is requested only when the operator switches to the storage chart.
func (c Client) Storage(ctx context.Context, target Target) ([]Sample, error) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	data, err := c.Metrics(target.Region).GetS3ByteCount(ctx, target.Name, cloudwatch.AllStorageTypes, 720, 86400)
	if err != nil || data == nil {
		return nil, err
	}
	return history(data.Timestamps, data.Values), nil
}

type Counts struct {
	Removed int
	Failed  int
}

// Delete streams batches to independent clients so one worker's adaptive retry
// limit doesn't throttle the others. Updates are serialized and cumulative.
func (c Client) Delete(ctx context.Context, target Target, concurrency int, update func(Counts)) (Counts, error) {
	if concurrency < 1 || target.Name == "" || target.Region == "" {
		return Counts{}, errors.New("a bucket, region and positive concurrency are required")
	}
	group, run := errgroup.WithContext(ctx)
	queue := make(chan s3.ObjectIdentifier, 100000)
	progress := make(chan int)
	failures := make(chan []s3.ObjectIdentifier)
	var counts Counts
	var wg sync.WaitGroup
	wg.Go(func() {
		for {
			select {
			case n, ok := <-progress:
				if !ok {
					return
				}
				counts.Removed += n
			case failed := <-failures:
				counts.Failed += len(failed)
				log.Warn().Int("count", len(failed)).Msg("some key/versions were not able to be deleted")
			}
			if update != nil {
				update(counts)
			}
		}
	})
	group.Go(func() error {
		defer close(queue)
		_, err := workers.S3QueueObjectVersions(run, c.S3(target.Region), target.Name, queue)
		return err
	})
	for range concurrency {
		group.Go(func() error {
			_, err := workers.S3DeleteFromChannel(run, c.S3(target.Region), target.Name, queue, progress, failures)
			return err
		})
	}
	err := group.Wait()
	close(progress)
	wg.Wait()
	return counts, err
}

// Job lets the interactive interfaces sample progress without blocking workers.
type Job struct {
	mu     sync.Mutex
	status Status
	cancel context.CancelFunc
}

type Status struct {
	Counts
	Done    bool
	Stopped bool
	Error   string
}

// Start requires both the exact reviewed name and a separate final confirmation.
func (c Client) Start(ctx context.Context, target Target, workers int, typed string, confirmed bool) (*Job, error) {
	if !confirmed || typed != target.Name || target.Name == "" || target.Region == "" || workers < 1 {
		return nil, errors.New("confirm the reviewed bucket name and check worker count")
	}
	run, cancel := context.WithCancel(ctx)
	j := &Job{cancel: cancel}
	go func() {
		defer cancel()
		counts, err := c.Delete(run, target, workers, func(n Counts) {
			j.mu.Lock()
			j.status.Counts = n
			j.mu.Unlock()
		})
		j.mu.Lock()
		defer j.mu.Unlock()
		j.status.Counts = counts
		j.status.Done = true
		j.status.Stopped = errors.Is(err, context.Canceled)
		if err != nil && !j.status.Stopped {
			j.status.Error = err.Error()
		}
	}()
	return j, nil
}

func (j *Job) Stop() { j.cancel() }
func (j *Job) Status() Status {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.status
}
