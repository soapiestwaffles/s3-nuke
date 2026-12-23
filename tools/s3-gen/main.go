package main

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/alecthomas/kong"
	"github.com/google/uuid"
	"github.com/gosuri/uiprogress"
	"github.com/manifoldco/promptui"
	"github.com/soapiestwaffles/s3-nuke/internal/pkg/generators"
	"github.com/soapiestwaffles/s3-nuke/pkg/aws/s3"
)

type options struct {
	AWSEndpoint  string `help:"override AWS endpoint address" short:"e" optional:"" env:"AWS_ENDPOINT"`
	Profile      string `help:"AWS profile to use for authentication" optional:"" env:"AWS_PROFILE"`
	NumBuckets   int    `help:"number of buckets with randomized names to create" short:"n" required:""`
	NumObjects   int    `help:"number of random objects generated and put into buckets" short:"o" required:""`
	NumVersions  int    `help:"number of versions to create for each random object" short:"v" required:""`
	Region       string `help:"specify region to create bucket and objects in" short:"r" default:"us-west-2" env:"AWS_REGION"`
	BucketPrefix string `help:"prefix for every bucket name generated" short:"p" default:"s3gen" optional:""`
	YesFlag      bool   `name:"yes" help:"bypass user prompt and proceed with action automatically" optional:""`
}

type command struct {
	newS3   func(...s3.ServiceOption) s3.Service
	confirm func(*promptui.Prompt) (string, error)
}

func main() {
	os.Exit(command{
		newS3:   s3.NewService,
		confirm: (*promptui.Prompt).Run,
	}.run())
}

func (cmd command) run() int {
	var cli options
	kong.Parse(&cli,
		kong.Name("s3-gen"),
		kong.Description("s3-nuke tool: generate a set of randomized buckets each containing a set of randomized objects and versions"))

	fmt.Println("=== RANDOM BUCKET GENERATOR ===")
	fmt.Println("")

	if cli.AWSEndpoint != "" {
		fmt.Println("Using AWS endpoint:", cli.AWSEndpoint)
		fmt.Println("")
	}

	if !cli.YesFlag {
		prompt := promptui.Prompt{
			Label:     fmt.Sprintf("Create resources [%d bucket(s)]/[%d object(s)]/[%d version(s)]", cli.NumBuckets, cli.NumObjects, cli.NumVersions),
			IsConfirm: true,
		}
		result, err := cmd.confirm(&prompt)
		if err != nil || strings.ToLower(result) != "y" {
			fmt.Println("Command aborted!")
			return 0
		}
	}

	fmt.Println("")

	// Set up S3 client
	svc := cmd.newS3(s3.WithRegion(cli.Region), s3.WithAWSEndpoint(cli.AWSEndpoint), s3.WithProfile(cli.Profile))

	if err := cli.generate(svc); err != nil {
		fmt.Println(err)
		return 1
	}

	fmt.Println("")
	fmt.Println("resources created!")
	return 0
}

func (cli options) generate(svc s3.Service) error {
	progress := uiprogress.New()
	progress.SetOut(os.Stdout)

	addBar := func(total int, label string) *uiprogress.Bar {
		// uiprogress divides by the total even when rendering an empty bar.
		if total == 0 {
			total = 1
		}
		bar := progress.AddBar(total).AppendCompleted().PrependElapsed()
		return bar.PrependFunc(func(*uiprogress.Bar) string { return label })
	}
	bucketsBar := addBar(cli.NumBuckets, "create buckets ")
	objectsBar := addBar(cli.NumObjects, "create objects ")
	versionsBar := addBar(cli.NumVersions, "create versions")

	progress.Start()
	defer progress.Stop()

	for ib := 0; ib < cli.NumBuckets; ib++ {
		// Create bucket
		bucketName := cli.BucketPrefix + "-" + uuid.NewString()
		if err := svc.CreateBucketSimple(context.TODO(), bucketName, cli.Region, cli.NumVersions > 1); err != nil {
			return fmt.Errorf("an error occurred while creating a new bucket: %w\nbucket name: %s", err, bucketName)
		}
		bucketsBar.Incr()

		// Create Objects
		setProgress(objectsBar, 0)
		for io := 0; io < cli.NumObjects; io++ {
			r := strings.NewReader(generators.GeneratePhrase(20))
			key := uuid.NewString()
			_, _, err := svc.PutObjectSimple(context.TODO(), bucketName, key, r)
			if err != nil {
				return fmt.Errorf("an error occurred while putting object: %w\nbucket name: %s, key name: %s", err, bucketName, key)
			}
			objectsBar.Incr()

			// Create Versions
			if cli.NumVersions > 1 {
				setProgress(versionsBar, 1)
				for iv := 1; iv < cli.NumVersions; iv++ {
					r = strings.NewReader(generators.GeneratePhrase(20))
					_, _, err := svc.PutObjectSimple(context.TODO(), bucketName, key, r)
					if err != nil {
						return fmt.Errorf("an error occurred while putting new object version: %w\nbucket name: %s, key name: %s", err, bucketName, key)
					}
					versionsBar.Incr()
				}
			}
		}
	}

	return nil
}

func setProgress(bar *uiprogress.Bar, current int) {
	if err := bar.Set(current); err != nil {
		fmt.Printf("UI error occurred: %s", err)
	}
}
