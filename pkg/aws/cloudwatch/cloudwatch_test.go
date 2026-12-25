package cloudwatch

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatch"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatch/types"
	"github.com/aws/smithy-go/middleware"
	"github.com/davecgh/go-spew/spew"
)

type CloudwatchAPIMock struct {
	options cloudwatch.Options
	t       *testing.T
}

type CloudwatchAPIMockFail struct {
	options cloudwatch.Options
	t       *testing.T
}

var now time.Time = time.Now()
var cloudwatchTimestamps []time.Time = []time.Time{
	now,
	now.Add(-time.Hour * 24),
	now.Add(-time.Hour * 48),
	now.Add(-time.Hour * 72),
}

func setupAWS(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "config")
	if err := os.WriteFile(path, []byte("[default]\nregion = us-east-1\n[profile testing]\nregion = us-west-2\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AWS_CONFIG_FILE", path)
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", filepath.Join(dir, "credentials"))
	t.Setenv("AWS_PROFILE", "default")
	t.Setenv("AWS_REGION", "us-east-2")
	t.Setenv("AWS_ENDPOINT_URL", "")
	t.Setenv("AWS_ENDPOINT_URL_CLOUDWATCH", "")
	t.Setenv("AWS_CONTAINER_CREDENTIALS_FULL_URI", "")
	t.Setenv("AWS_CONTAINER_CREDENTIALS_RELATIVE_URI", "")
	t.Setenv("AWS_EC2_METADATA_DISABLED", "true")
}

func TestNewService(t *testing.T) {
	setupAWS(t)
	mock := &CloudwatchAPIMock{t: t}
	if svc := NewService(WithAPI(mock)).(*service); svc.client != mock {
		t.Error("NewService replaced the injected client")
	}

	svc := NewService().(*service)
	if svc.initError != nil {
		t.Fatal(svc.initError)
	}
	opts := svc.client.(*cloudwatch.Client).Options()
	if opts.Region != "us-east-2" || opts.BaseEndpoint != nil {
		t.Errorf("expected AWS_REGION and no endpoint, got %q and %v", opts.Region, opts.BaseEndpoint)
	}

	const endpoint = "http://localhost:4566"
	svc = NewService(WithProfile("testing"), WithRegion("us-west-1"), WithAWSEndpoint(endpoint)).(*service)
	if svc.initError != nil {
		t.Fatal(svc.initError)
	}
	opts = svc.client.(*cloudwatch.Client).Options()
	if opts.Region != "us-west-1" || aws.ToString(opts.BaseEndpoint) != endpoint {
		t.Errorf("unexpected region %q or endpoint %q", opts.Region, aws.ToString(opts.BaseEndpoint))
	}
}

func TestMissingProfile(t *testing.T) {
	setupAWS(t)
	svc := NewService(WithProfile("missing")).(*service)
	var missing awsconfig.SharedConfigProfileNotExistError
	if !errors.As(svc.initError, &missing) || missing.Profile != "missing" {
		t.Fatalf("expected missing profile error, got %v", svc.initError)
	}

	ctx := t.Context()
	if count, err := svc.GetS3ObjectCount(ctx, "bucket", 24, 60); count != nil || err != svc.initError {
		t.Errorf("GetS3ObjectCount = %v, %v", count, err)
	}
	if size, err := svc.GetS3ByteCount(ctx, "bucket", StandardStorage, 24, 60); size != nil || err != svc.initError {
		t.Errorf("GetS3ByteCount = %v, %v", size, err)
	}
}

func TestWithAWSEndpoint(t *testing.T) {
	tests := []struct {
		name        string
		awsEndpoint string
	}{
		{
			name:        "with endpoint",
			awsEndpoint: "http://test.com:1234",
		},
		{
			name:        "with empty endpoint",
			awsEndpoint: "",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := &service{}
			f := WithAWSEndpoint(tt.awsEndpoint)
			f(svc)
			if svc.awsEndpoint != tt.awsEndpoint {
				t.Errorf("WithAWSEndpoint(): set awsEndpoint to %s, but got %s", tt.awsEndpoint, svc.awsEndpoint)
			}
		})
	}
}

func TestWithRegion(t *testing.T) {
	tests := []struct {
		name   string
		region string
	}{
		{
			name:   "us-west-2",
			region: "us-west-2",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := &service{}
			f := WithRegion(tt.region)
			f(svc)
			if svc.region != tt.region {
				t.Errorf("WithRegion(): set region to %s, but got %s", tt.region, svc.region)
			}
		})
	}
}

func Test_service_GetS3ObjectCount(t *testing.T) {
	cloudwatchMock := CloudwatchAPIMock{
		options: cloudwatch.Options{},
		t:       t,
	}
	cloudwatchMockFail := CloudwatchAPIMockFail{
		options: cloudwatch.Options{},
		t:       t,
	}
	type fields struct {
		client      CloudwatchAPI
		awsEndpoint string
		region      string
	}
	type args struct {
		ctx           context.Context
		bucketName    string
		startTimeDiff int
		period        int32
	}
	tests := []struct {
		name    string
		fields  fields
		args    args
		want    *S3ObjectCountResults
		wantErr bool
	}{
		{
			name: "get bucket objects",
			fields: fields{
				client:      cloudwatchMock,
				awsEndpoint: "",
				region:      "us-west-2",
			},
			args: args{
				ctx:           context.TODO(),
				bucketName:    "testbucket",
				startTimeDiff: 72,
				period:        60,
			},
			want: &S3ObjectCountResults{
				Timestamps: cloudwatchTimestamps,
				Values: []float64{
					10.0,
					20.0,
					30.0,
					40.0,
				},
			},
			wantErr: false,
		},
		{
			name: "fail",
			fields: fields{
				client:      cloudwatchMockFail,
				awsEndpoint: "",
				region:      "us-west-2",
			},
			args: args{
				ctx:           context.TODO(),
				bucketName:    "failbucket",
				startTimeDiff: 72,
				period:        60,
			},
			want:    nil,
			wantErr: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := &service{
				client:      tt.fields.client,
				awsEndpoint: tt.fields.awsEndpoint,
				region:      tt.fields.region,
			}
			got, err := s.GetS3ObjectCount(tt.args.ctx, tt.args.bucketName, tt.args.startTimeDiff, tt.args.period)
			if (err != nil) != tt.wantErr {
				t.Errorf("service.GetS3ObjectCount() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("service.GetS3ObjectCount() = %v, want %v", got, tt.want)
			}
		})
	}
}

func Test_service_GetS3ByteCount(t *testing.T) {
	cloudwatchMock := CloudwatchAPIMock{
		options: cloudwatch.Options{},
		t:       t,
	}
	cloudwatchMockFail := CloudwatchAPIMockFail{
		options: cloudwatch.Options{},
		t:       t,
	}
	type fields struct {
		client      CloudwatchAPI
		awsEndpoint string
		region      string
	}
	type args struct {
		ctx           context.Context
		bucketName    string
		storageType   StorageType
		startTimeDiff int
		period        int32
	}
	tests := []struct {
		name    string
		fields  fields
		args    args
		want    *S3ByteCountResults
		wantErr bool
	}{
		{
			name: "get bucket objects",
			fields: fields{
				client:      cloudwatchMock,
				awsEndpoint: "",
				region:      "us-west-2",
			},
			args: args{
				ctx:           context.TODO(),
				bucketName:    "testbucket",
				storageType:   StandardStorage,
				startTimeDiff: 72,
				period:        60,
			},
			want: &S3ByteCountResults{
				Timestamps: cloudwatchTimestamps,
				Values: []float64{
					10.0,
					20.0,
					30.0,
					40.0,
				},
			},
			wantErr: false,
		},
		{
			name: "fail",
			fields: fields{
				client:      cloudwatchMockFail,
				awsEndpoint: "",
				region:      "us-west-2",
			},
			args: args{
				ctx:           context.TODO(),
				bucketName:    "failbucket",
				startTimeDiff: 72,
				period:        60,
			},
			want:    nil,
			wantErr: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := &service{
				client:      tt.fields.client,
				awsEndpoint: tt.fields.awsEndpoint,
				region:      tt.fields.region,
			}
			got, err := s.GetS3ByteCount(tt.args.ctx, tt.args.bucketName, tt.args.storageType, tt.args.startTimeDiff, tt.args.period)
			if (err != nil) != tt.wantErr {
				t.Errorf("service.GetS3ObjectCount() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("service.GetS3ObjectCount() = %v, want %v", got, tt.want)
			}
		})
	}
}

// =================

func (s CloudwatchAPIMock) GetMetricData(ctx context.Context,
	params *cloudwatch.GetMetricDataInput,
	optFns ...func(*cloudwatch.Options)) (*cloudwatch.GetMetricDataOutput, error) {

	s.t.Logf("request metrics: %s", spew.Sdump(params))
	output := &cloudwatch.GetMetricDataOutput{
		Messages: []types.MessageData{},
		MetricDataResults: []types.MetricDataResult{{
			Id:         aws.String("id"),
			Label:      aws.String("sample data"),
			Messages:   []types.MessageData{},
			StatusCode: "Complete",
			Timestamps: cloudwatchTimestamps,
			Values: []float64{
				10.0,
				20.0,
				30.0,
				40.0,
			},
		}},
		NextToken:      nil,
		ResultMetadata: middleware.Metadata{},
	}

	return output, nil
}

func (s CloudwatchAPIMockFail) GetMetricData(ctx context.Context,
	params *cloudwatch.GetMetricDataInput,
	optFns ...func(*cloudwatch.Options)) (*cloudwatch.GetMetricDataOutput, error) {

	return nil, errors.New("simulated error case")
}

// Test pagination in GetS3ObjectCount
func TestGetS3ObjectCount_Pagination(t *testing.T) {
	mockWithPagination := CloudwatchAPIMockWithPagination{
		options: cloudwatch.Options{},
		t:       t,
	}

	s := &service{
		client:      mockWithPagination,
		awsEndpoint: "",
		region:      "us-west-2",
	}

	got, err := s.GetS3ObjectCount(context.TODO(), "testbucket", 72, 86400)
	if err != nil {
		t.Errorf("service.GetS3ObjectCount() error = %v", err)
		return
	}

	// Should have values from both pages
	if len(got.Values) < 2 {
		t.Errorf("service.GetS3ObjectCount() expected pagination results, got %d values", len(got.Values))
	}
}

// Test pagination in GetS3ByteCount
func TestGetS3ByteCount_Pagination(t *testing.T) {
	mockWithPagination := CloudwatchAPIMockWithPagination{
		options: cloudwatch.Options{},
		t:       t,
	}

	s := &service{
		client:      mockWithPagination,
		awsEndpoint: "",
		region:      "us-west-2",
	}

	got, err := s.GetS3ByteCount(context.TODO(), "testbucket", StandardStorage, 72, 86400)
	if err != nil {
		t.Errorf("service.GetS3ByteCount() error = %v", err)
		return
	}

	// Should have values from both pages
	if len(got.Values) < 2 {
		t.Errorf("service.GetS3ByteCount() expected pagination results, got %d values", len(got.Values))
	}
}

// Mock that returns paginated results
type CloudwatchAPIMockWithPagination struct {
	options cloudwatch.Options
	t       *testing.T
}

func (s CloudwatchAPIMockWithPagination) GetMetricData(ctx context.Context,
	params *cloudwatch.GetMetricDataInput,
	optFns ...func(*cloudwatch.Options)) (*cloudwatch.GetMetricDataOutput, error) {

	var nextToken *string
	var values []float64

	// Simulate pagination - first call has NextToken, second doesn't
	if params.NextToken == nil {
		nextToken = aws.String("page2")
		values = []float64{10.0}
	} else {
		nextToken = nil // No more pages
		values = []float64{20.0}
	}

	output := &cloudwatch.GetMetricDataOutput{
		Messages: []types.MessageData{},
		MetricDataResults: []types.MetricDataResult{{
			Id:         aws.String("id"),
			Label:      aws.String("sample data"),
			Messages:   []types.MessageData{},
			StatusCode: "Complete",
			Timestamps: []time.Time{time.Now()},
			Values:     values,
		}},
		NextToken:      nextToken,
		ResultMetadata: middleware.Metadata{},
	}

	return output, nil
}

type storagePages struct{ t *testing.T }

func (p storagePages) GetMetricData(_ context.Context, in *cloudwatch.GetMetricDataInput, _ ...func(*cloudwatch.Options)) (*cloudwatch.GetMetricDataOutput, error) {
	classes := map[string]bool{}
	for _, query := range in.MetricDataQueries {
		metric := query.MetricStat.Metric
		class := *metric.Dimensions[1].Value
		if class == "AllStorageTypes" || classes[class] || *metric.MetricName != "BucketSizeBytes" || *query.MetricStat.Period != 86400 || *metric.Dimensions[0].Value != "test" {
			p.t.Fatalf("unexpected query for %s", class)
		}
		classes[class] = true
	}
	if !classes["StandardStorage"] || !classes["GlacierStorage"] || !classes["IntelligentTieringFAStorage"] {
		p.t.Fatal(classes)
	}
	if in.NextToken == nil {
		return &cloudwatch.GetMetricDataOutput{NextToken: aws.String("more"), MetricDataResults: []types.MetricDataResult{
			{Timestamps: []time.Time{now, now.Add(-72 * time.Hour)}, Values: []float64{20, 0}},
		}}, nil
	}
	return &cloudwatch.GetMetricDataOutput{MetricDataResults: []types.MetricDataResult{
		{Timestamps: []time.Time{now, now.Add(-24 * time.Hour)}, Values: []float64{3, 4}},
	}}, nil
}

func TestStorageByObservationTime(t *testing.T) {
	svc := NewService(WithAPI(storagePages{t}))
	got, err := svc.GetS3ByteCount(t.Context(), "test", AllStorageTypes, 720, 86400)
	if err != nil || !reflect.DeepEqual(got.Values, []float64{23, 4, 0}) || !got.Timestamps[2].Equal(now.Add(-72*time.Hour)) {
		t.Fatal(got, err)
	}
}
