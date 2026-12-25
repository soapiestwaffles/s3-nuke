package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"time"

	"github.com/alecthomas/kong"
	"github.com/briandowns/spinner"
	"github.com/dustin/go-humanize"
	"github.com/manifoldco/promptui"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"

	"github.com/soapiestwaffles/s3-nuke/internal/pkg/assets"
	"github.com/soapiestwaffles/s3-nuke/internal/pkg/ui/fullscreen"
	"github.com/soapiestwaffles/s3-nuke/internal/pkg/ui/tui"
	"github.com/soapiestwaffles/s3-nuke/internal/pkg/workflow"
	"github.com/soapiestwaffles/s3-nuke/pkg/aws/cloudwatch"
	"github.com/soapiestwaffles/s3-nuke/pkg/aws/s3"
	"golang.org/x/term"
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
		newS3:         func(e, p, r string) s3.Service { return workflow.AWS(e, p).S3(r) },
		newCloudWatch: func(e, p, r string) cloudwatch.Service { return workflow.AWS(e, p).Metrics(r) },
		selectBucket:  tui.SelectBucketsPrompt,
		matchPhrase:   tui.TypeMatchingPhrase,
		confirm:       (*promptui.Prompt).Run,
	}
	if code := cmd.run(); code != 0 {
		os.Exit(code)
	}
}

func (cmd command) run() int {
	var cli struct {
		TUI         bool   `name:"tui" help:"open the full-screen bucket browser"`
		Demo        bool   `help:"rehearse offline with sample buckets and simulated deletes"`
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

	color := term.IsTerminal(int(os.Stdout.Fd())) && os.Getenv("NO_COLOR") == "" && os.Getenv("TERM") != "dumb"
	style := func(code, text string) string {
		if !color {
			return text
		}
		return "\033[" + code + "m" + text + "\033[0m"
	}
	if !cli.TUI || cli.Version {
		width, height, _ := term.GetSize(int(os.Stdout.Fd()))
		fmt.Println(assets.Banner(width, height, style))
	}

	//  Show version information and exit
	if cli.Version {
		fmt.Println("Find new releases at", releaseURL)
		fmt.Println("")
		fmt.Println("version....:", version)
		fmt.Println("commit.....:", commit)
		fmt.Println("date.......:", date)
		return 0
	}

	if cli.Concurrency < 1 {
		fmt.Fprintln(os.Stderr, "--concurrency must be positive")
		return 1
	}
	if cli.Demo {
		demo := workflow.Demo()
		cmd.newS3 = func(_, _, r string) s3.Service { return demo.S3(r) }
		cmd.newCloudWatch = func(_, _, r string) cloudwatch.Service { return demo.Metrics(r) }
		cli.AWSEndpoint, cli.Profile = "", "offline"
		if !cli.TUI {
			fmt.Println(style("1;33", "  DEMO   Simulated deletions only · no AWS requests"))
		}
	}
	if cli.TUI {
		zerolog.SetGlobalLevel(zerolog.Disabled)
		opts := fullscreen.Options{Client: cmd.client(cli.AWSEndpoint, cli.Profile), Profile: cli.Profile, Endpoint: cli.AWSEndpoint, Workers: cli.Concurrency, Demo: cli.Demo}
		if err := fullscreen.Run(context.Background(), opts); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		return 0
	}
	if cli.AWSEndpoint != "" {
		fmt.Println("Using AWS endpoint:", cli.AWSEndpoint)
	}

	ctx := context.Background()

	log.Logger = log.Output(zerolog.ConsoleWriter{Out: os.Stdout, NoColor: !color})
	if cli.Debug {
		zerolog.SetGlobalLevel(zerolog.DebugLevel)
		log.Info().Msg("debug logging output enabled")
	} else if cli.Warn {
		zerolog.SetGlobalLevel(zerolog.WarnLevel)
	} else {
		zerolog.SetGlobalLevel(zerolog.ErrorLevel)
	}

	profile := cli.Profile
	if profile == "" {
		profile = "default"
	}
	fmt.Printf("  Profile  %s    ·    %d workers\n\n", profile, cli.Concurrency)
	fmt.Println(style("1;38;5;80", "  01   Choose a bucket"))
	// Set up S3 client
	s3svc := cmd.newS3(cli.AWSEndpoint, cli.Profile, "")

	// Get list of buckets
	loadingSpinner := spinner.New(spinner.CharSets[13], 100*time.Millisecond)
	loadingSpinner.Suffix = " fetching bucket list..."
	err := loadingSpinner.Color("blue", "bold")
	kongCtx.FatalIfErrorf(err)
	if !cli.Debug && color {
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

	if selectedBucket == "" {
		fmt.Println("Command aborted!")
		return 0
	}
	fmt.Println(style("1;38;5;80", "  02   Review scope"))
	loadingSpinner.Suffix = " inspecting bucket..."
	if !cli.Debug && color {
		loadingSpinner.Start()
	}
	target, err := cmd.client(cli.AWSEndpoint, cli.Profile).Inspect(ctx, s3svc, selectedBucket)
	loadingSpinner.Stop()
	if err != nil {
		fmt.Println("Error detecting bucket region!", err)
		return 1
	}
	bucketRegion := target.Region
	fmt.Printf("  %s   ·   bucket located in %s\n", style("1", selectedBucket), bucketRegion)
	if target.Estimate != nil {
		fmt.Printf("  Bucket object count: %s  (CloudWatch estimate, %s)\n", humanize.Comma(*target.Estimate), humanize.Time(target.Updated))
	} else {
		fmt.Println("  CloudWatch estimate unavailable")
	}
	fmt.Println(style("1;38;5;209", "\n  !    Permanent deletion"))
	fmt.Println("  This will destroy all versions of all objects and delete markers.")
	fmt.Println("  The bucket itself stays in place.")
	fmt.Println()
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

	fmt.Println(style("1;38;5;80", "\n  03   Empty bucket"))
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt)
	defer stop()
	log.Debug().Str("bucket", selectedBucket).Int("concurrency", cli.Concurrency).Msg("starting nuke")
	err = cmd.nuke(ctx, cli.AWSEndpoint, cli.Profile, selectedBucket, bucketRegion, cli.Concurrency)
	if err != nil {
		fmt.Println("error:", err)
		return 1
	}
	return 0
}

func (cmd command) client(endpoint, profile string) workflow.Client {
	return workflow.Client{
		S3:      func(region string) s3.Service { return cmd.newS3(endpoint, profile, region) },
		Metrics: func(region string) cloudwatch.Service { return cmd.newCloudWatch(endpoint, profile, region) },
	}
}

func (cmd command) nuke(ctx context.Context, endpoint, profile, bucket, region string, concurrency int) error {
	if _, err := fmt.Fprintf(os.Stderr, "  Listing versions in %s…\n", bucket); err != nil {
		return err
	}
	live := term.IsTerminal(int(os.Stderr.Fd()))
	start := time.Now()
	var last time.Time
	counts, err := cmd.client(endpoint, profile).Delete(ctx, workflow.Target{Name: bucket, Region: region}, concurrency, func(c workflow.Counts) {
		if live && time.Since(last) > 100*time.Millisecond {
			last = time.Now()
			fmt.Fprintf(os.Stderr, "\r  %s removed   ·   %s failed   ·   %s   ", humanize.Comma(int64(c.Removed)), humanize.Comma(int64(c.Failed)), time.Since(start).Round(time.Second))
		}
	})
	if live {
		fmt.Fprintln(os.Stderr)
	}
	if err != nil || counts.Failed > 0 {
		fmt.Printf("\n  Incomplete   ·   %d failed\n", counts.Failed)
	} else {
		fmt.Printf("\n  ✓  Nuke complete!   ·   %s\n", time.Since(start).Round(time.Millisecond))
	}
	fmt.Printf("Removed %s objects\n", humanize.Comma(int64(counts.Removed)))
	if err == nil && counts.Failed > 0 {
		return fmt.Errorf("%d versions could not be removed", counts.Failed)
	}
	return err
}
