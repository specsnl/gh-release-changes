// Package cmd is the release-changes command tree.
//
// One file per command, all of them leaves on the root built in [NewRootCmd].
// The wiring that every command inherits — the stdout stream, the diagnostic
// writer, the debug logger, and the persistent flags — is resolved once in the
// root's PersistentPreRunE and reaches the leaves through the [App] they were
// built with.
//
// # No os.Exit here
//
// Commands return errors; main turns them into exit codes with exit.Of. os.Exit
// skips deferred cleanup, so calling it inside a command would leak whatever the
// command had open. A non-zero code that is not a failure travels on an
// *exit.Err with a nil Err field, which main prints nothing for.
package cmd

import (
	"context"
	"io"
	"log/slog"
	"os"

	"github.com/specsnl/gh-release-changes/internal/changes"
	"github.com/specsnl/gh-release-changes/internal/github"
	"github.com/specsnl/gh-release-changes/internal/util/output"
)

// NotesSource fetches GitHub's generated release notes for a tag.
// *github.Client is the implementation; a test substitutes a fake so a command
// runs without HTTP.
type NotesSource interface {
	GenerateNotes(ctx context.Context, tag, previousTag string) (github.Notes, error)

	// GenerateDraftNotes is GenerateNotes for the tag of a draft, which may not
	// exist yet: the notes then go up to target, a branch or commit.
	GenerateDraftNotes(ctx context.Context, tag, previousTag, target string) (github.Notes, error)

	// Repo is the resolved source repository as OWNER/REPO — also when -R was
	// not given and it came from the current directory.
	Repo() string
}

// DetailsSource fetches the issues and pull requests dump describes.
// *github.Client is the implementation; a test substitutes a fake.
type DetailsSource interface {
	// Details reads issues from issueRepo (OWNER/REPO) and pull requests from
	// the source repository. What cannot be read is reported in the result's
	// Unreadable maps, not as an error.
	Details(ctx context.Context, issueRepo string, issues, pullRequests []int) (changes.Details, error)
}

// TitleSource fetches the issue titles issues --titles writes.
// *github.Client is the implementation; a test substitutes a fake.
type TitleSource interface {
	// IssueTitles reads the titles of issues from issueRepo (OWNER/REPO). What
	// cannot be read is reported in the result's Unreadable map, not as an
	// error.
	IssueTitles(ctx context.Context, issueRepo string, issues []int) (changes.IssueTitles, error)
}

// CandidateSource tells the issues apart from the pull requests among the
// numbers titles name. *github.Client is the implementation; a test
// substitutes a fake.
type CandidateSource interface {
	// CheckIssues says which of numbers are issues of the source repository.
	// What the token may not read is reported in the result's Unreadable map,
	// not as an error.
	CheckIssues(ctx context.Context, numbers []int) (changes.IssueCheck, error)
}

// ClosingSource fetches the issues the release's pull requests close on
// GitHub, for --link closing. *github.Client is the implementation; a test
// substitutes a fake.
type ClosingSource interface {
	// ClosingIssues returns, per pull request of the source repository, the
	// issues of issueRepo (OWNER/REPO) it closes; one closing none is absent.
	ClosingIssues(ctx context.Context, issueRepo string, pullRequests []int) (map[int][]int, error)
}

// TagSource lists the tags of the source repository, for the tag picker.
// *github.Client is the implementation; a test substitutes a fake.
type TagSource interface {
	Tags(ctx context.Context) ([]string, error)
}

// TemplateSource reads the ticket templates from the default branch of the
// source repository. *github.Client is the implementation; a test substitutes
// a fake.
type TemplateSource interface {
	// TicketTemplates reads the *.tmpl files of dir, keyed by file name; nil
	// when dir does not exist.
	TicketTemplates(ctx context.Context, dir string) (map[string]string, error)

	Repo() string
}

// TicketTarget finds, creates and updates the release ticket in the repository
// it is written to. *github.Client is the implementation; a test substitutes a
// fake.
type TicketTarget interface {
	Tickets(ctx context.Context, labels []string) ([]github.Ticket, error)
	CreateTicket(ctx context.Context, title, body string, labels []string) (github.Ticket, error)
	UpdateTicket(ctx context.Context, number int, title, body string) (github.Ticket, error)

	Repo() string
}

// DescriptionTarget finds the GitHub release of a tag and writes its
// description. *github.Client is the implementation; a test substitutes a fake.
type DescriptionTarget interface {
	Release(ctx context.Context, tag string) (github.Release, error)
	UpdateReleaseBody(ctx context.Context, id int64, body string) (github.Release, error)

	Repo() string
}

// Confirmer asks a yes-or-no question. Like [TagPicker] it is a seam: a test
// that supplies one declares that the run can be asked.
type Confirmer func(ctx context.Context, question string) (bool, error)

// TagPicker asks which of tags to use; they are in picker order already.
//
// It is the seam the interactive prompt is replaced through. A test that
// supplies one also declares that the run can be asked at all — see
// [App.canPrompt] — because a terminal is not a thing a test can portably fake.
type TagPicker func(ctx context.Context, tags []string) (string, error)

// App holds everything a command needs that is not its own flags: the output
// streams, the handle on the debug log level, and the resolved values of the
// persistent flags.
//
// Every command is built with the App and closes over it, so a test constructs
// one App, points the root at buffers, and drives the tree. [NewApp] is what
// main uses.
type App struct {
	// CommandName is what the user types to run the tool: Name, or "gh " and
	// Name for the gh extension. Help, examples and hints show it.
	CommandName string

	// Stdout is where a command writes its product — the Markdown or the JSON —
	// as-is. Nothing else goes here.
	Stdout io.Writer

	// Stdin and Stderr are what the tag picker reads and draws on. Everything
	// else on stderr goes through Out.
	Stdin  io.Reader
	Stderr io.Writer

	// Out is the channel for everything that is not the product: progress,
	// warnings, and the final error line, all on stderr.
	Out *output.Writer

	// LogLevel gates the debug logger. Cobra parses flags after the tree is
	// built, so the level is held here and raised once --debug is known.
	LogLevel *slog.LevelVar

	// Repo is -R/--repo: the source repository as [HOST/]OWNER/REPO, or "" for
	// the repository of the current directory.
	Repo string

	// PreviousTag is --previous-tag: the base of the comparison, or "" to let
	// GitHub choose it.
	PreviousTag string

	// SinceFinal is --since-final: compare with the newest final release older
	// than the tag instead. It excludes --previous-tag.
	SinceFinal bool

	// Link is --link: the sources issues are linked from beyond the titles.
	// "closing" is the only one.
	Link []string

	// Debug is --debug: raises the slog level to Debug on stderr.
	Debug bool

	// NewNotesSource creates the NotesSource for a repository reference in the
	// form of Repo. Commands call it once flags are resolved; a test replaces it.
	NewNotesSource func(repo string) (NotesSource, error)

	// NewDetailsSource creates the DetailsSource for a repository reference in
	// the form of Repo; a test replaces it.
	NewDetailsSource func(repo string) (DetailsSource, error)

	// NewTitleSource creates the TitleSource for a repository reference in the
	// form of Repo; a test replaces it.
	NewTitleSource func(repo string) (TitleSource, error)

	// NewTagSource creates the TagSource for a repository reference in the form
	// of Repo; a test replaces it.
	NewTagSource func(repo string) (TagSource, error)

	// NewCandidateSource creates the CandidateSource for a repository reference
	// in the form of Repo; a test replaces it.
	NewCandidateSource func(repo string) (CandidateSource, error)

	// NewClosingSource creates the ClosingSource for a repository reference in
	// the form of Repo; a test replaces it.
	NewClosingSource func(repo string) (ClosingSource, error)

	// NewTemplateSource creates the TemplateSource for a repository reference
	// in the form of Repo; a test replaces it.
	NewTemplateSource func(repo string) (TemplateSource, error)

	// NewTicketTarget creates the TicketTarget for a repository reference in the
	// form of Repo; a test replaces it.
	NewTicketTarget func(repo string) (TicketTarget, error)

	// NewDescriptionTarget creates the DescriptionTarget for a repository
	// reference in the form of Repo; a test replaces it.
	NewDescriptionTarget func(repo string) (DescriptionTarget, error)

	// PickTag is the tag picker. Nil means the real huh Select, which is only
	// shown on a terminal.
	PickTag TagPicker

	// Confirm asks before ticket or describe writes. Nil means the real huh Confirm, which
	// is only shown on a terminal.
	Confirm Confirmer
}

// NewApp creates an App over the process streams with a silent logger, for a
// tool the user runs as commandName.
//
// The streams and LogLevel are placeholders for the window before flags are
// parsed — a failure during parsing still has somewhere to go — and all of them
// are replaced in PersistentPreRunE by equivalents over the command's own
// streams. A command that reads them is therefore always reading the test's
// buffers under test.
func NewApp(commandName string) *App {
	return &App{
		CommandName: commandName,

		Stdout:   os.Stdout,
		Stdin:    os.Stdin,
		Stderr:   os.Stderr,
		Out:      output.NewDefaultWriter(),
		LogLevel: output.SetupDefaultLogger(false),
		NewNotesSource: func(repo string) (NotesSource, error) {
			return github.New(repo)
		},
		NewDetailsSource: func(repo string) (DetailsSource, error) {
			return github.New(repo)
		},
		NewTitleSource: func(repo string) (TitleSource, error) {
			return github.New(repo)
		},
		NewTagSource: func(repo string) (TagSource, error) {
			return github.New(repo)
		},
		NewCandidateSource: func(repo string) (CandidateSource, error) {
			return github.New(repo)
		},
		NewClosingSource: func(repo string) (ClosingSource, error) {
			return github.New(repo)
		},
		NewTemplateSource: func(repo string) (TemplateSource, error) {
			return github.New(repo)
		},
		NewTicketTarget: func(repo string) (TicketTarget, error) {
			return github.New(repo)
		},
		NewDescriptionTarget: func(repo string) (DescriptionTarget, error) {
			return github.New(repo)
		},
	}
}
