package main

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/Avalanche-io/counter"
	"github.com/alecthomas/kong"
	"github.com/briandowns/spinner"
	"github.com/dustin/go-humanize"
	"github.com/manifoldco/promptui"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	"github.com/schollz/progressbar/v3"
	"github.com/soapiestwaffles/s3-nuke/internal/pkg/assets"
	"github.com/soapiestwaffles/s3-nuke/internal/pkg/ui/tui"
	"github.com/soapiestwaffles/s3-nuke/internal/pkg/workers"
	"github.com/soapiestwaffles/s3-nuke/pkg/aws/cloudwatch"
	"github.com/soapiestwaffles/s3-nuke/pkg/aws/s3"
	"golang.org/x/sync/errgroup"
)

const releaseURL = "https://github.com/soapiestwaffles/s3-nuke/releases"

var (
	version = "dev"
	commit  = "none"
	date    = "unknown"
)

type command struct {
	newS3         func(endpoint, profile, region string) s3.Service
	newCloudWatch func(endpoint, profile, region string) cloudwatch.Service
	selectBucket  func([]s3.Bucket) (string, error)
	matchPhrase   func() bool
	confirm       func(*promptui.Prompt) (string, error)
}

func main() {
	cmd := command{
		newS3: func(endpoint, profile, region string) s3.Service {
			return s3.NewService(s3.WithAWSEndpoint(endpoint), s3.WithProfile(profile), s3.WithRegion(region))
		},
		newCloudWatch: func(endpoint, profile, region string) cloudwatch.Service {
			return cloudwatch.NewService(cloudwatch.WithAWSEndpoint(endpoint), cloudwatch.WithProfile(profile), cloudwatch.WithRegion(region))
		},
		selectBucket: tui.SelectBucketsPrompt,
		matchPhrase:  tui.TypeMatchingPhrase,
		confirm:      (*promptui.Prompt).Run,
	}
	if code := cmd.run(); code != 0 {
		os.Exit(code)
	}
}

func (cmd command) run() int {
	var cli struct {
		Version     bool   `help:"display version information" optional:""`
		AWSEndpoint string `help:"override AWS endpoint address" short:"e" optional:"" env:"AWS_ENDPOINT"`
		Profile     string `help:"AWS profile to use for authentication" short:"p" optional:"" env:"AWS_PROFILE"`
		Concurrency int    `help:"amount of concurrency used during delete operations" optional:"" default:"5"`
		Debug       bool   `help:"enable debugging output (warning: this is very verbose)" optional:""`
		Warn        bool   `help:"display warning messages" optional:""`
	}
	kongCtx := kong.Parse(&cli,
		kong.Name("s3-nuke"),
		kong.Description("Quickly destroy all objects and versions in an AWS S3 bucket."))

	if _, regionEnv := os.LookupEnv("AWS_REGION"); !regionEnv {
		if err := os.Setenv("AWS_REGION", "us-east-1"); err != nil {
			log.Warn().Err(err).Msg("Failed to set AWS_REGION environment variable")
		}
	}

	fmt.Println(assets.Logo)

	//  Show version information and exit
	if cli.Version {
		fmt.Println("Find new releases at", releaseURL)
		fmt.Println("")
		fmt.Println("version....:", version)
		fmt.Println("commit.....:", commit)
		fmt.Println("date.......:", date)
		return 0
	}

	if cli.AWSEndpoint != "" {
		fmt.Println("Using AWS endpoint:", cli.AWSEndpoint)
	}

	ctx := context.Background()

	log.Logger = log.Output(zerolog.ConsoleWriter{Out: os.Stdout, NoColor: false})
	if cli.Debug {
		zerolog.SetGlobalLevel(zerolog.DebugLevel)
		log.Info().Msg("debug logging output enabled")
	} else if cli.Warn {
		zerolog.SetGlobalLevel(zerolog.WarnLevel)
	} else {
		zerolog.SetGlobalLevel(zerolog.ErrorLevel)
	}

	// Set up S3 client
	s3svc := cmd.newS3(cli.AWSEndpoint, cli.Profile, "")

	// Get list of buckets
	loadingSpinner := spinner.New(spinner.CharSets[13], 100*time.Millisecond)
	loadingSpinner.Suffix = " fetching bucket list..."
	err := loadingSpinner.Color("blue", "bold")
	kongCtx.FatalIfErrorf(err)
	if !cli.Debug {
		loadingSpinner.Start()
	}
	log.Debug().Msg("s3: get all buckets")
	buckets, err := s3svc.GetAllBuckets(ctx)
	loadingSpinner.Stop()
	if err != nil {
		var code int
		kongCtx.Exit = func(status int) { code = status }
		kongCtx.FatalIfErrorf(err)
		return code
	}

	// Exit if there are no buckets to nuke
	if len(buckets) == 0 {
		fmt.Println("No buckets found! Exiting.")
		return 0
	}

	// User select bucket
	fmt.Println("")
	selectedBucket, err := cmd.selectBucket(buckets)
	if err != nil {
		fmt.Println("Error selecting bucket! Exiting.")
		return 1
	}
	fmt.Println("")

	// autodetect bucket region
	loadingSpinner.Suffix = " fetching bucket region..."
	if !cli.Debug {
		loadingSpinner.Start()
	}
	log.Debug().Msg("s3: get bucket region")
	bucketRegion, err := s3svc.GetBucketRegion(ctx, selectedBucket)
	loadingSpinner.Stop()
	if err != nil {
		fmt.Println("Error detecting bucket region!", err)
		return 1
	}
	fmt.Println("🌎 bucket located in", bucketRegion)
	fmt.Println("")

	// create cloudwatch svc
	cloudwatchSvc := cmd.newCloudWatch(cli.AWSEndpoint, cli.Profile, bucketRegion)

	// Fetch bucket metrics
	loadingSpinner.Suffix = " fetching bucket metrics..."
	if !cli.Debug {
		loadingSpinner.Start()
	}
	log.Debug().Str("bucket", selectedBucket).Msg("fetching cloudwatch bucket metrics")
	objectCountResults, _ := cloudwatchSvc.GetS3ObjectCount(ctx, selectedBucket, 720, 60)
	loadingSpinner.Stop()

	if objectCountResults != nil && len(objectCountResults.Values) > 0 {
		fmt.Printf("Bucket object count: %s\n", humanize.Comma(int64(objectCountResults.Values[0])))
		fmt.Printf("(object count metric last updated %s @ %s)\n", humanize.Time(objectCountResults.Timestamps[0].Local()), objectCountResults.Timestamps[0].Local())
		fmt.Println("")
	} else {
		log.Debug().Str("bucket", selectedBucket).Msg("bucket metrics were not available")
	}

	// Warning message
	fmt.Println("⚠️   !!! WARNING !!!  ⚠️")
	fmt.Println("This will destroy all versions of all objects in the selected bucket")
	fmt.Println("")

	// Confirmation 1
	if !cmd.matchPhrase() {
		fmt.Println("")
		fmt.Println("Phrase did not match. Exiting!")
		return 1
	}

	// Confirmation 2
	prompt := promptui.Prompt{
		Label:     fmt.Sprintf("[bucket: %s] Are you sure, this operation cannot be undone", selectedBucket),
		IsConfirm: true,
	}
	result, err := cmd.confirm(&prompt)
	if err != nil || strings.ToLower(result) != "y" {
		fmt.Println("Command aborted!")
		return 0
	}

	println("")

	log.Debug().Str("bucket", selectedBucket).Int("concurrency", cli.Concurrency).Msg("starting nuke")
	err = cmd.nuke(ctx, cli.AWSEndpoint, cli.Profile, selectedBucket, bucketRegion, cli.Concurrency)
	if err != nil {
		fmt.Println("error:", err)
		return 1
	}
	return 0
}

// Delete operation w/progress bar
func (cmd command) nuke(ctx context.Context, awsEndpoint, profile, bucket, bucketRegion string, concurrency int) error {
	fmt.Println("")

	c := counter.New()
	bar := progressbar.Default(-1, "deleting objects...")
	err := bar.RenderBlank()
	if err != nil {
		_ = bar.Close()
		return err
	}

	g, ctx := errgroup.WithContext(ctx)
	s3DeleteQueue := make(chan s3.ObjectIdentifier, 100000)
	deleteProgress := make(chan int, concurrency*2)
	deleteFailures := make(chan []s3.ObjectIdentifier, concurrency)
	var progressWG sync.WaitGroup
	progressWG.Add(1)
	go func() {
		for progressUpdate := range deleteProgress {
			_ = bar.Add(progressUpdate)
		}
		progressWG.Done()
	}()

	progressWG.Add(1)
	go func() {
		for deleteFailureGroup := range deleteFailures {
			count := len(deleteFailureGroup)
			type humanDF struct {
				key       string
				versionID string
			}
			hdf := make([]humanDF, count)
			for i := 0; i < count; i++ {
				hdf[i] = humanDF{
					key:       *deleteFailureGroup[i].Key,
					versionID: *deleteFailureGroup[i].VersionID,
				}
			}

			log.Warn().Interface("failedItems", hdf).Msg("some key/versions were not able to be deleted")
		}
		progressWG.Done()
	}()

	g.Go(func() error {
		defer close(s3DeleteQueue)

		// Create new S3 service for queueing objects.
		s3svc := cmd.newS3(awsEndpoint, profile, bucketRegion)

		c, err := workers.S3QueueObjectVersions(ctx, s3svc, bucket, s3DeleteQueue)
		if err != nil {
			return err
		}
		log.Debug().Int("totalObjectsAddedToQueue", c).Msg("all objects added to queue")

		return nil
	})

	for i := 0; i < concurrency; i++ {
		g.Go(func() error {
			// Create new S3 service for each worker. This is necessary to avoid a global rate limit bucket
			// being shared between all service clients.
			s3svc := cmd.newS3(awsEndpoint, profile, bucketRegion)

			deleteCount, err := workers.S3DeleteFromChannel(ctx, s3svc, bucket, s3DeleteQueue, deleteProgress, deleteFailures)
			if err != nil {
				return err
			}
			log.Debug().Int("objectsDeleted", deleteCount).Msg("worker finished")
			c.Add(int64(deleteCount))
			return nil
		})
	}

	err = g.Wait()

	close(deleteProgress)
	close(deleteFailures)
	progressWG.Wait()
	_ = bar.Close()
	if err != nil {
		return err
	}

	fmt.Println("")
	fmt.Println("")
	fmt.Println("💣  --- Nuke complete! ---  💣")
	fmt.Println("")
	fmt.Printf("Removed %s objects\n", humanize.Comma(c.Get()))

	return nil
}
