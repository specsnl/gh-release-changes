package cmd_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/specsnl/gh-release-changes/internal/cmd"
	"github.com/specsnl/gh-release-changes/internal/releasechanges"
)

// Help, examples and hints name the command the user can type, which depends
// on how the tool was installed.
func TestCommandName(t *testing.T) {
	for _, name := range []string{extensionCommand, cmd.Name} {
		t.Run(name, func(t *testing.T) {
			for _, tc := range []struct {
				args []string
				want []string
			}{
				{[]string{"--help"}, []string{
					"  " + name + " [flags]\n",
					"  " + name + " [command]\n",
					`"` + name + ` [command] --help"`,
				}},
				{[]string{"sort", "--help"}, []string{"  " + name + " sort [<tag>] [flags]\n"}},
				{[]string{"ticket", "--help"}, []string{"  " + name + " ticket [<tag>] [flags]\n", "`" + name + " ticket init`"}},
				{[]string{"ticket", "init", "--help"}, []string{"  " + name + " ticket init [flags]\n"}},
				{[]string{"ticket", "init", "--stdout"}, []string{
					"`" + name + " ticket`",
					"\n  " + name + " ticket v1.4.0-rc.1 ",
					"<!-- gh-release-changes:start -->",
					"<!-- gh-release-changes:end -->",
				}},
				{[]string{"version", "--help"}, []string{
					"\n  " + name + " version  ",
					"# release-changes version 1.2.3\n",
					`"` + name + ` --version"`,
				}},
			} {
				_, stdout, _, err := runApp(t, cmd.NewApp(name), nil, tc.args...)
				if err != nil {
					t.Fatalf("%v: %v", tc.args, err)
				}

				for _, want := range tc.want {
					if !strings.Contains(stdout, want) {
						t.Errorf("%v does not contain %q:\n%s", tc.args, want, stdout)
					}
				}

				if name == cmd.Name && strings.Contains(stdout, extensionCommand) {
					t.Errorf("%v names %q, which a standalone install does not have:\n%s", tc.args, extensionCommand, stdout)
				}
			}
		})
	}
}

func TestCommandName_Errors(t *testing.T) {
	for _, name := range []string{extensionCommand, cmd.Name} {
		t.Run(name, func(t *testing.T) {
			_, _, _, err := runApp(t, cmd.NewApp(name), nil, "sort")
			if !errors.Is(err, releasechanges.ErrInteractiveRequired) {
				t.Fatalf("error = %v, want ErrInteractiveRequired", err)
			}

			if want := "`" + name + " sort <tag>`"; !strings.Contains(err.Error(), want) {
				t.Errorf("error = %q, want the hint %s", err, want)
			}

			_, _, _, err = runApp(t, cmd.NewApp(name), nil, "nope")
			if want := `for "` + name + `"`; err == nil || !strings.Contains(err.Error(), want) {
				t.Errorf("error = %v, want it to end in %s", err, want)
			}
		})
	}
}

// The version line names the tool, not the command, so a script reads the same
// line from every install.
func TestCommandName_VersionLineIsTheSame(t *testing.T) {
	for _, name := range []string{extensionCommand, cmd.Name} {
		_, stdout, _, err := runApp(t, cmd.NewApp(name), nil, "version")
		if err != nil {
			t.Fatalf("version: %v", err)
		}

		if want := "release-changes version " + cmd.Version + "\n"; stdout != want {
			t.Errorf("as %q: stdout = %q, want %q", name, stdout, want)
		}
	}
}

func TestTicketInit_WritesTheCommandName(t *testing.T) {
	initRepo(t)

	dir := t.TempDir()

	if _, _, _, err := runApp(t, cmd.NewApp(cmd.Name), nil, "ticket", "init", "--dir", dir); err != nil {
		t.Fatalf("ticket init: %v", err)
	}

	got, err := os.ReadFile(filepath.Join(dir, "ticket.md.tmpl"))
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(string(got), "\n  release-changes ticket v1.4.0-rc.1 ") {
		t.Errorf("the example command does not run release-changes:\n%s", got)
	}
}
