package cloudwatch

import (
	"context"
	"fmt"
	"os"
	"slices"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatch"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatch/types"
	"github.com/soapiestwaffles/s3-nuke/pkg/aws/config"
)

// StorageType defines the name of an S3 storage class
type StorageType string

// Possible S3 storage types
const (
	// AllStorageTypes requests a sum of the reported BucketSizeBytes dimensions.
	// CloudWatch supports AllStorageTypes directly only for NumberOfObjects.
	AllStorageTypes                StorageType = "AllStorageTypes"
	ExpressOneZoneStorage          StorageType = "ExpressOneZoneStorage"
	GlacierIRSizeOverhead          StorageType = "GlacierIRSizeOverhead"
	StandardStorage                StorageType = "StandardStorage"
	IntelligentTieringFAStorage    StorageType = "IntelligentTieringFAStorage"
	IntelligentTieringIAStorage    StorageType = "IntelligentTieringIAStorage"
	IntelligentTieringAAStorage    StorageType = "IntelligentTieringAAStorage"
	IntelligentTieringAIAStorage   StorageType = "IntelligentTieringAIAStorage"
	IntelligentTieringDAAStorage   StorageType = "IntelligentTieringDAAStorage"
	StandardIAStorage              StorageType = "StandardIAStorage"
	StandardIASizeOverhead         StorageType = "StandardIASizeOverhead"
	StandardIAObjectOverhead       StorageType = "StandardIAObjectOverhead"
	OneZoneIAStorage               StorageType = "OneZoneIAStorage"
	OneZoneIASizeOverhead          StorageType = "OneZoneIASizeOverhead"
	ReducedRedundancyStorage       StorageType = "ReducedRedundancyStorage"
	GlacierInstantRetrievalStorage StorageType = "GlacierInstantRetrievalStorage"
	GlacierStorage                 StorageType = "GlacierStorage"
	GlacierStagingStorage          StorageType = "GlacierStagingStorage"
	GlacierObjectOverhead          StorageType = "GlacierObjectOverhead"
	GlacierS3ObjectOverhead        StorageType = "GlacierS3ObjectOverhead"
	DeepArchiveStorage             StorageType = "DeepArchiveStorage"
	DeepArchiveObjectOverhead      StorageType = "DeepArchiveObjectOverhead"
	DeepArchiveS3ObjectOverhead    StorageType = "DeepArchiveS3ObjectOverhead"
	DeepArchiveStagingStorage      StorageType = "DeepArchiveStagingStorage"
)

// Service defines functions related to Cloudwatch operations
type Service interface {
	// GetS3ObjectCount returns the amount of objects in an S3 bucket at the time of the last cloudwatch metric for ALL storage types
	//
	// time units:
	//   `startTimeDiff` - hours
	//   `period`        - seconds
	GetS3ObjectCount(ctx context.Context, bucketName string, startTimeDiff int, period int32) (*S3ObjectCountResults, error)

	// GetS3ByteCount returns the amount of bytes in an S3 bucket at the time of the last cloudwatch metric for a given storage type
	//
	// see StorageType constants for type
	GetS3ByteCount(ctx context.Context, bucketName string, storageType StorageType, startTimeDiff int, period int32) (*S3ByteCountResults, error)
}

// S3ObjectCountResults contains the results from GetS3ObjectCount()
//
// Timestamps/values are ordered newest first at the 0th index and ordered descending
type S3ObjectCountResults struct {
	Timestamps []time.Time
	Values     []float64
}

// S3ByteCountResults contains the results from GetS3ByteCount()
//
// Timestamps/values are ordered newest first at the 0th index and ordered descending
type S3ByteCountResults struct {
	Timestamps []time.Time
	Values     []float64
}

// ServiceOption is used with NewService and configures the newly created s3Service
type ServiceOption func(s *service)

type service struct {
	client      CloudwatchAPI
	awsEndpoint string
	region      string
	profile     string
	initError   error
}

// NewService returns an initialized Cloudwatch service
func NewService(opts ...ServiceOption) Service {
	svc := &service{}
	for _, opt := range opts {
		opt(svc)
	}

	if svc.client == nil {
		var client CloudwatchAPI
		var err error
		if svc.region == "" {
			client, err = newClient(os.Getenv("AWS_REGION"), svc.awsEndpoint, svc.profile)
		} else {
			client, err = newClient(svc.region, svc.awsEndpoint, svc.profile)
		}
		if err != nil {
			svc.initError = err
		} else {
			svc.client = client
		}
	}

	return svc
}

// WithAPI should be used if you want to initialize your own S3 client (such as in cases of a mock S3 client for testing)
// This cannot be used with WithAWSEndpoint
func WithAPI(client CloudwatchAPI) ServiceOption {
	return func(s *service) {
		s.client = client
	}
}

// WithAWSEndpoint sets endpoint to be used by the AWS client
// This cannot be used with WithS3API
func WithAWSEndpoint(awsEndpoint string) ServiceOption {
	return func(s *service) {
		s.awsEndpoint = awsEndpoint
	}
}

// WithRegion sets the AWS client region
func WithRegion(region string) ServiceOption {
	return func(s *service) {
		s.region = region
	}
}

// WithProfile sets the AWS profile to use for authentication
func WithProfile(profile string) ServiceOption {
	return func(s *service) {
		s.profile = profile
	}
}

func newClient(region string, awsEndpoint string, profile string) (*cloudwatch.Client, error) {
	// Initialize AWS S3 Client
	var cfg aws.Config
	var err error
	if profile != "" {
		cfg, err = config.NewWithProfile(region, profile)
	} else {
		cfg, err = config.New(region)
	}
	if err != nil {
		return nil, fmt.Errorf("failed to initialize AWS config: %w", err)
	}

	return cloudwatch.NewFromConfig(cfg, func(o *cloudwatch.Options) {
		if awsEndpoint != "" {
			o.BaseEndpoint = &awsEndpoint
		}
	}), nil
}

func (s *service) GetS3ObjectCount(ctx context.Context, bucketName string, startTimeDiff int, period int32) (*S3ObjectCountResults, error) {
	if s.initError != nil {
		return nil, s.initError
	}
	returnValues := &S3ObjectCountResults{}

	var nextToken *string
	for {
		result, err := s.client.GetMetricData(ctx, &cloudwatch.GetMetricDataInput{
			EndTime:   aws.Time(time.Unix(time.Now().Unix(), 0)),
			StartTime: aws.Time(time.Unix(time.Now().Add(time.Duration(-startTimeDiff)*time.Hour).Unix(), 0)),
			NextToken: nextToken,
			MetricDataQueries: []types.MetricDataQuery{
				{
					Id:    aws.String("m1"),
					Label: aws.String("Number of objects"),
					// Period: aws.Int32(int32(period)),
					MetricStat: &types.MetricStat{
						Metric: &types.Metric{
							Namespace:  aws.String("AWS/S3"),
							MetricName: aws.String("NumberOfObjects"),
							Dimensions: []types.Dimension{
								{
									Name:  aws.String("BucketName"),
									Value: aws.String(bucketName),
								},
								{
									Name:  aws.String("StorageType"),
									Value: aws.String("AllStorageTypes"),
								},
							},
						},
						Period: aws.Int32(period),
						Stat:   aws.String("Average"),
					},
				},
			},
		})

		if err != nil {
			return nil, err
		}

		// Copy this set of results into our returnValues
		for _, r := range result.MetricDataResults {
			returnValues.Values = append(returnValues.Values, r.Values...)
			returnValues.Timestamps = append(returnValues.Timestamps, r.Timestamps...)
		}

		// Check if we have another set to load, if not, break the loop
		if result.NextToken == nil {
			break
		}
		nextToken = result.NextToken
	}

	return returnValues, nil
}

// See https://docs.aws.amazon.com/AmazonS3/latest/userguide/metrics-dimensions.html
var bucketStorageTypes = []StorageType{
	StandardStorage, StandardIAStorage, StandardIASizeOverhead, StandardIAObjectOverhead,
	OneZoneIAStorage, OneZoneIASizeOverhead, ReducedRedundancyStorage, ExpressOneZoneStorage,
	IntelligentTieringFAStorage, IntelligentTieringIAStorage, IntelligentTieringAAStorage,
	IntelligentTieringAIAStorage, IntelligentTieringDAAStorage,
	GlacierInstantRetrievalStorage, GlacierIRSizeOverhead,
	GlacierStorage, GlacierStagingStorage, GlacierObjectOverhead, GlacierS3ObjectOverhead,
	DeepArchiveStorage, DeepArchiveObjectOverhead, DeepArchiveS3ObjectOverhead, DeepArchiveStagingStorage,
}

func (s *service) GetS3ByteCount(ctx context.Context, bucketName string, storageType StorageType, startTimeDiff int, period int32) (*S3ByteCountResults, error) {
	if s.initError != nil {
		return nil, s.initError
	}
	classes := []StorageType{storageType}
	if storageType == AllStorageTypes {
		classes = bucketStorageTypes
	}
	end := time.Now().UTC().Truncate(time.Second)
	input := &cloudwatch.GetMetricDataInput{EndTime: &end, StartTime: aws.Time(end.Add(-time.Duration(startTimeDiff) * time.Hour))}
	for i, class := range classes {
		input.MetricDataQueries = append(input.MetricDataQueries, types.MetricDataQuery{
			Id:    aws.String(fmt.Sprintf("m%d", i+1)),
			Label: aws.String("Number of bytes"),
			MetricStat: &types.MetricStat{
				Metric: &types.Metric{
					Namespace: aws.String("AWS/S3"), MetricName: aws.String("BucketSizeBytes"),
					Dimensions: []types.Dimension{
						{Name: aws.String("BucketName"), Value: aws.String(bucketName)},
						{Name: aws.String("StorageType"), Value: aws.String(string(class))},
					},
				}, Period: aws.Int32(period), Stat: aws.String("Average"),
			},
		})
	}
	// Classes can have different reporting days and results can span pages.
	// Sum by timestamp, leaving days with no observations absent.
	totals := make(map[time.Time]float64)
	out := &S3ByteCountResults{}
	for {
		result, err := s.client.GetMetricData(ctx, input)
		if err != nil {
			return nil, err
		}
		for _, r := range result.MetricDataResults {
			if r.StatusCode == types.StatusCodeForbidden || r.StatusCode == types.StatusCodeInternalError || (r.StatusCode == types.StatusCodePartialData && result.NextToken == nil) || len(r.Values) != len(r.Timestamps) {
				return nil, fmt.Errorf("incomplete BucketSizeBytes response for %s", bucketName)
			}
			if storageType != AllStorageTypes {
				out.Timestamps = append(out.Timestamps, r.Timestamps...)
				out.Values = append(out.Values, r.Values...)
				continue
			}
			for i, t := range r.Timestamps {
				totals[t.UTC()] += r.Values[i]
			}
		}
		if result.NextToken == nil {
			break
		}
		input.NextToken = result.NextToken
	}
	if storageType == AllStorageTypes {
		for t := range totals {
			out.Timestamps = append(out.Timestamps, t)
		}
		slices.SortFunc(out.Timestamps, func(a, b time.Time) int { return b.Compare(a) })
		for _, t := range out.Timestamps {
			out.Values = append(out.Values, totals[t])
		}
	}
	return out, nil
}

// =====

// CloudwatchAPI defines the interface for AWS S3 SDK functions
type CloudwatchAPI interface {
	GetMetricData(ctx context.Context,
		params *cloudwatch.GetMetricDataInput,
		optFns ...func(*cloudwatch.Options)) (*cloudwatch.GetMetricDataOutput, error)
}
