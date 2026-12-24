package tui

import (
	"fmt"
	"os"
	"strings"

	"github.com/manifoldco/promptui"
	"github.com/soapiestwaffles/s3-nuke/internal/pkg/generators"
	"github.com/soapiestwaffles/s3-nuke/pkg/aws/s3"
)

var (
	runSelect      = (*promptui.Select).Run
	runPrompt      = (*promptui.Prompt).Run
	generatePhrase = generators.GeneratePhrase
)

// SelectBucketsPrompt will create the UI select element for the user to select a bucket from a list
func SelectBucketsPrompt(buckets []s3.Bucket) (string, error) {
	type row struct{ Name, Created string }
	derefBucket := make([]row, len(buckets))
	for i, b := range buckets {
		created := "—"
		if b.CreationDate != nil {
			created = b.CreationDate.Format("02 Jan 2006")
		}
		derefBucket[i] = row{*b.Name, created}
	}
	templates := &promptui.SelectTemplates{
		Label:    `{{ . | faint }}`,
		Active:   `  {{ "›" | cyan }}  {{ .Name | cyan | bold }}`,
		Inactive: `     {{ .Name }}`,
		Selected: `  {{ "✓" | cyan }}  {{ .Name | bold }}`,
		Details:  `     {{ "Created" | faint }}  {{ .Created }}`,
	}
	searcher := func(input string, index int) bool {
		bucket := derefBucket[index]
		name := strings.ReplaceAll(strings.ToLower(bucket.Name), " ", "")
		input = strings.ReplaceAll(strings.ToLower(input), " ", "")

		return strings.Contains(name, input)
	}

	prompt := promptui.Select{
		Label:     "Buckets",
		Items:     derefBucket,
		Templates: templates,
		Size:      5,
		Searcher:  searcher,
		Stdout:    &bellSkipper{},
	}

	i, _, err := runSelect(&prompt)
	if err != nil {
		return "", nil
	}

	return *buckets[i].Name, nil
}

// TypeMatchingPhrase presents the user with a randomized "fakelish" phrase which they have to retype to continue
func TypeMatchingPhrase() bool {
	phrase := generatePhrase(4)

	fmt.Printf("  Type all four words to continue\n\n    %s\n\n", phrase)
	prompt := promptui.Prompt{
		Label: "Enter phrase",
	}

	result, err := runPrompt(&prompt)
	if err != nil {
		return false
	}

	if strings.ToLower(result) != phrase {
		return false
	}

	return true
}

// ---

// bellSkipper implements an io.WriteCloser that skips the terminal bell
// character (ASCII code 7), and writes the rest to os.Stderr. It is used to
// replace readline.Stdout, that is the package used by promptui to display the
// prompts.
//
// This is a workaround for the bell issue documented in
// https://github.com/manifoldco/promptui/issues/49.
type bellSkipper struct{}

// Write implements an io.WriterCloser over os.Stderr, but it skips the terminal
// bell character.
func (bs *bellSkipper) Write(b []byte) (int, error) {
	const charBell = 7 // c.f. readline.CharBell
	if len(b) == 1 && b[0] == charBell {
		return 0, nil
	}
	return os.Stderr.Write(b)
}

// Close implements an io.WriterCloser over os.Stderr.
func (bs *bellSkipper) Close() error {
	return os.Stderr.Close()
}
