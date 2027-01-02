// Package fang provides styling for cobra commands.
package fang

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"runtime/debug"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	mango "github.com/muesli/mango-cobra"
	"github.com/muesli/roff"
	"github.com/spf13/cobra"
)

const shaLen = 7

// ErrorHandler handles an error, printing them to the given [io.Writer].
type ErrorHandler = func(w io.Writer, styles Styles, err error)

// HelpSection is a custom section added to the end of the help output.
type HelpSection struct {
	Title string
	// Items are rendered as aligned name and description rows, like flags.
	Items []HelpItem
	// Text is rendered as a paragraph after the items.
	Text string
}

// HelpItem is a single name and description row in a [HelpSection].
type HelpItem struct {
	Name        string
	Description string
}

// HelpSectionsFunc returns the custom sections to add to the help output of the given command.
type HelpSectionsFunc = func(c *cobra.Command) []HelpSection

// ColorSchemeFunc gets a [lipgloss.LightDarkFunc] and returns a [ColorScheme].
type ColorSchemeFunc = func(lipgloss.LightDarkFunc) ColorScheme

type settings struct {
	completions  bool
	manpages     bool
	skipVersion  bool
	version      string
	commit       string
	colorscheme  ColorSchemeFunc
	errHandler   ErrorHandler
	helpSections HelpSectionsFunc
	signals      []os.Signal
}

// Option changes fang settings.
type Option func(*settings)

// WithoutCompletions disables completions.
func WithoutCompletions() Option {
	return func(s *settings) {
		s.completions = false
	}
}

// WithoutManpage disables man pages.
func WithoutManpage() Option {
	return func(s *settings) {
		s.manpages = false
	}
}

// WithColorSchemeFunc sets a function that return colorscheme.
func WithColorSchemeFunc(cs ColorSchemeFunc) Option {
	return func(s *settings) {
		s.colorscheme = cs
	}
}

// WithTheme sets the colorscheme.
//
// Deprecated: use [WithColorSchemeFunc] instead.
func WithTheme(theme ColorScheme) Option {
	return func(s *settings) {
		s.colorscheme = func(lipgloss.LightDarkFunc) ColorScheme {
			return theme
		}
	}
}

// WithVersion sets the version.
func WithVersion(version string) Option {
	return func(s *settings) {
		s.version = version
	}
}

// WithoutVersion skips the `-v`/`--version` functionality.
func WithoutVersion() Option {
	return func(s *settings) {
		s.skipVersion = true
	}
}

// WithCommit sets the commit SHA.
func WithCommit(commit string) Option {
	return func(s *settings) {
		s.commit = commit
	}
}

// WithErrorHandler sets the error handler.
func WithErrorHandler(handler ErrorHandler) Option {
	return func(s *settings) {
		s.errHandler = handler
	}
}

// WithHelpSections sets a function that adds custom sections after fang's help output.
func WithHelpSections(fn HelpSectionsFunc) Option {
	return func(s *settings) {
		s.helpSections = fn
	}
}

// WithNotifySignal sets the signals that should interrupt the execution of the
// program.
func WithNotifySignal(signals ...os.Signal) Option {
	return func(s *settings) {
		s.signals = signals
	}
}

// Execute applies fang to the command and executes it.
func Execute(ctx context.Context, root *cobra.Command, options ...Option) error {
	opts := settings{
		manpages:    true,
		completions: true,
		colorscheme: DefaultColorScheme,
		errHandler:  DefaultErrorHandler,
	}

	for _, option := range options {
		option(&opts)
	}

	// Enable VT processing on Windows, otherwise, ANSI escape sequences might not work on older
	// Windows versions. This is a no-op on other platforms.
	for _, w := range []io.Writer{root.OutOrStdout(), root.ErrOrStderr()} {
		// if we can't enable VT processing, just ignore it and continue
		// without it.
		_ = enableVirtualTerminalProcessing(w)
	}

	helpFunc := func(c *cobra.Command, _ []string) {
		w := colorprofile.NewWriter(c.OutOrStdout(), os.Environ())
		helpFn(c, w, makeStyles(mustColorscheme(opts.colorscheme)), opts.helpSections)
	}

	root.SilenceUsage = true
	root.SilenceErrors = true
	if !opts.skipVersion {
		root.Version = buildVersion(opts)
	}
	root.SetHelpFunc(helpFunc)

	// Cobra's default help command prints "Unknown help topic" to stdout
	// and returns nil, so the ErrorHandler never sees the error and the
	// message lands unstyled. Swap in one that returns an error instead.
	// The has-check makes this safe when Execute is called more than once
	// on the same root (e.g. in tests).
	if !hasFangHelpCommand(root) {
		root.SetHelpCommand(newFangHelpCommand(root))
	}

	if opts.manpages {
		root.AddCommand(&cobra.Command{
			Use:                   "man",
			Short:                 "Generates manpages",
			SilenceUsage:          true,
			DisableFlagsInUseLine: true,
			Hidden:                true,
			Args:                  cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				page, err := mango.NewManPage(1, cmd.Root())
				if err != nil {
					//nolint:wrapcheck
					return err
				}
				_, err = fmt.Fprint(os.Stdout, page.Build(roff.NewDocument()))
				//nolint:wrapcheck
				return err
			},
		})
	}

	if opts.completions {
		addNushellCompletion(root)
	} else {
		root.CompletionOptions.DisableDefaultCmd = true
	}

	if len(opts.signals) > 0 {
		var cancel context.CancelFunc
		ctx, cancel = signal.NotifyContext(ctx, opts.signals...)
		defer cancel()
	}

	if err := root.ExecuteContext(ctx); err != nil {
		w := colorprofile.NewWriter(root.ErrOrStderr(), os.Environ())
		opts.errHandler(w, makeStyles(mustColorscheme(opts.colorscheme)), err)
		return err //nolint:wrapcheck
	}
	return nil
}

const nushellCompletion = `# nushell completion for %[1]s

$env.config.completions.external.enable = true
$env.config.completions.external.completer = (do {
  let previous = $env.config.completions.external.completer
  {|spans|
    if ($spans.0 | path basename) != "%[1]s" {
      if $previous != null { do $previous $spans }
    } else {
      let lines = run-external $spans.0 "%[2]s" ...($spans | skip 1) | complete | get stdout | lines
      if ($lines | is-empty) { null } else {
        let directive = $lines | last | str substring 1.. | into int
        let comps = $lines | drop 1 | where $it != "" and not ($it | str starts-with "_activeHelp_") | each {|line|
          let parts = $line | split row -n 2 "\t"
          {value: $parts.0, description: ($parts | skip 1 | str join)}
        }
        if ($directive bit-and 1) != 0 or (($comps | is-empty) and ($directive bit-and 4) == 0) { null } else { $comps }
      }
    }
  }
})
`

// addNushellCompletion adds a nushell sub-command to cobra's default
// completion command, as cobra does not support nushell itself.
func addNushellCompletion(root *cobra.Command) {
	for _, c := range root.Commands() {
		if c.Name() == "completion" {
			return // user-provided completion command
		}
	}
	root.InitDefaultCompletionCmd(os.Args[1:]...)
	var completion *cobra.Command
	for _, c := range root.Commands() {
		if c.Name() == "completion" {
			completion = c
		}
	}
	if completion == nil {
		return
	}

	name := root.Name()
	noDesc := root.CompletionOptions.DisableDescriptions
	nushell := &cobra.Command{
		Use:   "nushell",
		Short: "Generate the autocompletion script for nushell",
		Long: fmt.Sprintf(`Generate the autocompletion script for nushell.

To load completions for every new session, execute once:

	mkdir ($nu.data-dir | path join "vendor/autoload")
	%[1]s completion nushell | save -f ($nu.data-dir | path join "vendor/autoload/%[1]s.nu")

You will need to start a new shell for this setup to take effect.
`, name),
		Args:              cobra.NoArgs,
		ValidArgsFunction: cobra.NoFileCompletions,
		RunE: func(cmd *cobra.Command, _ []string) error {
			req := cobra.ShellCompRequestCmd
			if noDesc {
				req = cobra.ShellCompNoDescRequestCmd
			}
			_, err := fmt.Fprintf(cmd.OutOrStdout(), nushellCompletion, name, req)
			return err //nolint:wrapcheck
		},
	}
	if !root.CompletionOptions.DisableNoDescFlag && !root.CompletionOptions.DisableDescriptions {
		nushell.Flags().BoolVar(&noDesc, "no-descriptions", false, "disable completion descriptions")
	}
	completion.AddCommand(nushell)
}

const fangHelpAnnotation = "fang.helpCommand"

func newFangHelpCommand(root *cobra.Command) *cobra.Command {
	return &cobra.Command{
		Use:   "help [command]",
		Short: "Help about any command",
		Long: "Help provides help for any command in the application.\n" +
			"Simply type " + root.DisplayName() + " help [path to command] for full details.",
		Annotations: map[string]string{fangHelpAnnotation: "1"},
		ValidArgsFunction: func(c *cobra.Command, args []string, toComplete string) ([]cobra.Completion, cobra.ShellCompDirective) {
			var completions []cobra.Completion
			cmd, _, e := c.Root().Find(args)
			if e != nil {
				return nil, cobra.ShellCompDirectiveNoFileComp
			}
			if cmd == nil {
				cmd = c.Root()
			}
			for _, subCmd := range cmd.Commands() {
				if subCmd.IsAvailableCommand() || subCmd.Annotations[fangHelpAnnotation] == "1" {
					if strings.HasPrefix(subCmd.Name(), toComplete) {
						completions = append(completions, cobra.CompletionWithDesc(subCmd.Name(), subCmd.Short))
					}
				}
			}
			return completions, cobra.ShellCompDirectiveNoFileComp
		},
		RunE: func(c *cobra.Command, args []string) error {
			cmd, _, e := c.Root().Find(args)
			if cmd == nil || e != nil {
				return fmt.Errorf("unknown help topic %q", strings.Join(args, " "))
			}
			if cmd.Context() == nil {
				cmd.SetContext(c.Context())
			}
			cmd.InitDefaultHelpFlag()
			cmd.InitDefaultVersionFlag()
			return cmd.Help()
		},
	}
}

func hasFangHelpCommand(root *cobra.Command) bool {
	for _, sub := range root.Commands() {
		if sub.Annotations[fangHelpAnnotation] == "1" {
			return true
		}
	}
	return false
}

func buildVersion(opts settings) string {
	commit := opts.commit
	version := opts.version
	if version == "" {
		if info, ok := debug.ReadBuildInfo(); ok && info.Main.Sum != "" {
			version = info.Main.Version
			commit = getKey(info, "vcs.revision")
		} else {
			version = "unknown (built from source)"
		}
	}
	if len(commit) >= shaLen {
		version += " (" + commit[:shaLen] + ")"
	}
	return version
}

func getKey(info *debug.BuildInfo, key string) string {
	if info == nil {
		return ""
	}
	for _, iter := range info.Settings {
		if iter.Key == key {
			return iter.Value
		}
	}
	return ""
}
