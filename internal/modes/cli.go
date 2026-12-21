package modes

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/SokolskyNikita/annas-mcp/anna"
	"github.com/SokolskyNikita/annas-mcp/internal/version"
	"github.com/joho/godotenv"
	"github.com/spf13/cobra"
)

type serviceFactory func() (*service, error)

// RunCLI owns process setup and returns an exit code after deferred cleanup.
func RunCLI() int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return runRoot(ctx, shutDown(newRootCommand(loadCLIService)), os.Args[1:], os.Stdout, os.Stderr)
}

func loadCLIService() (*service, error) {
	if err := godotenv.Load(); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, anna.WrapError(anna.CodeConfig, "could not load .env", err)
	}
	return loadService()
}

func executeCLI(ctx context.Context, args []string, stdout, stderr io.Writer, factory serviceFactory) int {
	return runRoot(ctx, newRootCommand(factory), args, stdout, stderr)
}

func runRoot(ctx context.Context, root *cobra.Command, args []string, stdout, stderr io.Writer) int {
	// The npm CLI launcher sets argv[0] while sharing the same native binary.
	if name := filepath.Base(os.Args[0]); name == "annas-cli" || name == "annas-cli.exe" {
		root.Use = "annas-cli"
	}
	root.SetArgs(append([]string{}, args...))
	root.SetOut(stdout)
	root.SetErr(stderr)
	if err := root.ExecuteContext(ctx); err != nil {
		if jsonErrorsRequested(args) {
			_ = json.NewEncoder(stderr).Encode(errorDetails(err))
		} else {
			fmt.Fprintln(stderr, codedError(err))
		}
		return 1
	}
	return 0
}

type cliOptions struct {
	timeout    time.Duration
	json       bool
	jsonErrors bool
	service    *service
}

func (o *cliOptions) operationTimeout(fallback time.Duration) time.Duration {
	if o.timeout > 0 {
		return o.timeout
	}
	return fallback
}

func newRootCommand(factory serviceFactory) *cobra.Command {
	options := &cliOptions{}
	root := &cobra.Command{
		Use: "annas-mcp", Short: "Search and download books, papers and dissertations with Anna's Archive and OpenAlex",
		Version: version.GetVersion(), SilenceErrors: true, SilenceUsage: true,
		Args:              argumentCount(0, 0),
		CompletionOptions: cobra.CompletionOptions{DisableDefaultCmd: true},
		RunE:              func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
	}
	root.PersistentPreRunE = func(cmd *cobra.Command, _ []string) error {
		// Help and version commands must work without valid credentials or .env.
		if cmd == root || cmd.Name() == "help" {
			return nil
		}
		if cmd.Flags().Changed("timeout") && (options.timeout <= 0 || options.timeout > maxOperationTimeout) {
			return anna.NewError(anna.InvalidArgument, "timeout must be greater than zero and no more than 24h")
		}
		var err error
		options.service, err = factory()
		return err
	}
	root.SetVersionTemplate("{{.Version}}\n")
	root.SetFlagErrorFunc(func(_ *cobra.Command, err error) error {
		return anna.WrapError(anna.InvalidArgument, "invalid command option", err)
	})
	root.PersistentFlags().DurationVar(&options.timeout, "timeout", 0, "Total operation timeout, including retries (default search: 60s; download: 30m; maximum: 24h)")
	root.PersistentFlags().BoolVar(&options.json, "json", false, "Print structured JSON results")
	root.PersistentFlags().BoolVar(&options.jsonErrors, "json-errors", false, "Print structured JSON failures on stderr for automation")
	root.AddCommand(
		newSearchCommand(options, false), newSearchCommand(options, true), newMetadataSearchCommand(options),
		newBookDetailsCommand(options), newArticleDetailsCommand(options), newArticleReadCommand(options), newAccountStatusCommand(options),
		newBookDownloadCommand(options), newArticleDownloadCommand(options),
		&cobra.Command{Use: "mcp", Short: "Start the MCP server over stdin/stdout", Args: argumentCount(0, 0), RunE: func(cmd *cobra.Command, _ []string) error {
			return runMCP(cmd.Context(), options.service, options.operationTimeout(defaultSearchTimeout), options.operationTimeout(defaultDownloadTimeout))
		}},
	)
	return root
}

func argumentCount(min, max int) cobra.PositionalArgs {
	return func(cmd *cobra.Command, args []string) error {
		if err := cobra.RangeArgs(min, max)(cmd, args); err != nil {
			return anna.WrapError(anna.InvalidArgument, "invalid arguments", err)
		}
		return nil
	}
}

// Command lookup can fail before Cobra parses persistent flags. Preserve the
// requested error format for unknown commands and malformed arguments too.
func jsonErrorsRequested(args []string) bool {
	enabled := false
	for _, arg := range args {
		if arg == "--" {
			break
		}
		switch arg {
		case "--json-errors", "--json-errors=true":
			enabled = true
		case "--json-errors=false":
			enabled = false
		}
	}
	return enabled
}
