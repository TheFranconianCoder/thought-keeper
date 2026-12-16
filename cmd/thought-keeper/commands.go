package main

import (
	"fmt"

	"github.com/oklog/ulid/v2"
	"github.com/spf13/cobra"

	"github.com/TheFranconianCoder/thought-keeper/internal/version"
)

func newRootCmd() *cobra.Command {
	root := &cobra.Command{
		Use:   "thought-keeper",
		Short: "Local, agentic knowledge base",
		Long: `Thought Keeper is a local-first desktop knowledge base that distills sources into atomic claims.
Launching it (or app) starts the app; the other verbs are clients of the running instance.`,
		Args:          cobra.NoArgs,
		SilenceUsage:  true,
		SilenceErrors: true,
		CompletionOptions: cobra.CompletionOptions{
			DisableDefaultCmd: true,
		},
	}
	opts := appOptions{logLevel: envOr("THOUGHT_KEEPER_LOG_LEVEL", "info")}
	addAppFlags(root, &opts)
	var showVersion bool
	root.Flags().BoolVar(&showVersion, "version", false, "print the version and exit")
	root.RunE = func(cmd *cobra.Command, args []string) error {
		if showVersion {
			_, err := fmt.Fprintln(cmd.OutOrStdout(), version.Full())
			return err
		}
		return runApp(opts)
	}

	root.AddCommand(
		appCmd(),
		openCmd(),
		statusCmd(),
		addCmd(),
		attachCmd(),
		refetchCmd(),
		sourcesCmd(),
		treeCmd(),
		atomsCmd(),
		branchesCmd(),
		distillCmd(),
		runCmd(),
		postCmd("cluster", "/cluster", "Group claims (step 4)"),
		modelsCmd(),
		searchCmd(),
		queryCmd(),
		lintCmd(),
		postCmd("coarsen", "/vocabulary/coarsen", "File the long tail of the name vocabularies onto their shelf"),
		resetCmd(),
		postCmd("reindex", "/reindex", "Rebuild the source index"),
		postCmd("rebuild-trees", "/rebuild-trees", "Rebuild every source tree"),
		versionCmd(),
		newIDCmd(),
	)
	return root
}

func normalizeFlags(args []string) []string {
	out := make([]string, len(args))
	copy(out, args)
	for i := range out {
		arg := out[i]
		if arg == "--" {
			break
		}
		if len(arg) > 2 && arg[0] == '-' && arg[1] != '-' && isASCIILetter(arg[1]) {
			out[i] = "-" + arg
		}
	}
	return out
}

func isASCIILetter(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z'
}

func versionCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print the version",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			_, err := fmt.Fprintln(cmd.OutOrStdout(), version.Full())
			return err
		},
	}
}

func newIDCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "new-id",
		Short: "Print one ULID",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			_, err := fmt.Fprintln(cmd.OutOrStdout(), ulid.Make().String())
			return err
		},
	}
}

type appOptions struct {
	cfgPath  string
	headless bool
	noOpen   bool
	logLevel string
}

func addAppFlags(cmd *cobra.Command, opts *appOptions) {
	f := cmd.Flags()
	f.StringVar(&opts.cfgPath, "config", "", "config file path")
	f.BoolVar(&opts.headless, "headless", false, "run without the tray")
	f.BoolVar(&opts.noOpen, "no-open", false, "start the service and the tray, but do not open a browser")
	f.StringVar(&opts.logLevel, "log-level", opts.logLevel, "log level: debug|info|warn|error")
}

func appCmd() *cobra.Command {
	opts := appOptions{logLevel: envOr("THOUGHT_KEEPER_LOG_LEVEL", "info")}
	cmd := &cobra.Command{
		Use:     "app",
		Aliases: []string{"serve"},
		Short:   "Start the desktop app",
		Args:    cobra.NoArgs,
	}
	addAppFlags(cmd, &opts)
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		return runApp(opts)
	}
	return cmd
}

type openOptions struct {
	url string
}

func openCmd() *cobra.Command {
	opts := openOptions{}
	cmd := &cobra.Command{
		Use:   "open",
		Short: "Open the running instance's UI",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runOpen(opts)
		},
	}
	cmd.Flags().StringVar(&opts.url, "url", "", "running instance address")
	return cmd
}

type statusOptions struct {
	url    string
	asJSON bool
}

func statusCmd() *cobra.Command {
	opts := statusOptions{}
	cmd := &cobra.Command{
		Use:     "status",
		Aliases: []string{"doctor"},
		Short:   "Show the doctor report",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runStatus(opts)
		},
	}
	cmd.Flags().StringVar(&opts.url, "url", "", "running instance address")
	cmd.Flags().BoolVar(&opts.asJSON, "json", false, "print the raw JSON")
	return cmd
}

type addOptions struct {
	path     string
	url      string
	bookmark bool
	listing  string
}

func addCmd() *cobra.Command {
	opts := addOptions{}
	cmd := &cobra.Command{
		Use:   "add",
		Short: "Add a source",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runAdd(opts)
		},
	}
	f := cmd.Flags()
	f.StringVar(&opts.path, "path", "", "filesystem path of the source")
	f.StringVar(&opts.url, "url", "", "URL of the source")
	f.BoolVar(&opts.bookmark, "bookmark", false, "store the URL as a collected link (no indexing)")
	f.StringVar(&opts.listing, "listing", "auto", "listing mode for a URL: auto (detect and report), yes (collect the articles) or no")
	return cmd
}

type attachOptions struct {
	source string
	url    string
	file   string
}

func attachCmd() *cobra.Command {
	opts := attachOptions{}
	cmd := &cobra.Command{
		Use:   "attach",
		Short: "Attach a saved page to a URL the app could not read",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runAttach(opts)
		},
	}
	f := cmd.Flags()
	f.StringVar(&opts.source, "source", "", "source hash (alternative to --url)")
	f.StringVar(&opts.url, "url", "", "URL of the source")
	f.StringVar(&opts.file, "file", "", "file to attach: .html, .pdf, .md or .txt")
	return cmd
}

type refetchOptions struct {
	source string
	url    string
}

func refetchCmd() *cobra.Command {
	opts := refetchOptions{}
	cmd := &cobra.Command{
		Use:   "refetch",
		Short: "Try the URL again for an attached snapshot",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runRefetch(opts)
		},
	}
	cmd.Flags().StringVar(&opts.source, "source", "", "source hash (alternative to --url)")
	cmd.Flags().StringVar(&opts.url, "url", "", "URL of the source")
	return cmd
}

type sourcesOptions struct {
	kind  string
	limit int
}

func sourcesCmd() *cobra.Command {
	opts := sourcesOptions{}
	cmd := &cobra.Command{
		Use:     "sources",
		Aliases: []string{"list-sources"},
		Short:   "List sources",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runSources(opts)
		},
	}
	cmd.Flags().StringVar(&opts.kind, "kind", "", "filter by kind: md, pdf, txt, epub, url")
	cmd.Flags().IntVar(&opts.limit, "limit", 200, "max rows")
	return cmd
}

type treeOptions struct {
	source string
}

func treeCmd() *cobra.Command {
	opts := treeOptions{}
	cmd := &cobra.Command{
		Use:   "tree",
		Short: "Print a source's tree",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runTree(opts)
		},
	}
	cmd.Flags().StringVar(&opts.source, "source", "", "source hash")
	return cmd
}

type atomsOptions struct {
	topic string
	limit int
}

func atomsCmd() *cobra.Command {
	opts := atomsOptions{}
	cmd := &cobra.Command{
		Use:   "atoms",
		Short: "List claims",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runAtoms(opts)
		},
	}
	cmd.Flags().StringVar(&opts.topic, "topic", "", "filter by topic")
	cmd.Flags().IntVar(&opts.limit, "limit", 200, "max rows")
	return cmd
}

func branchesCmd() *cobra.Command {
	return &cobra.Command{
		Use:     "claim-topics",
		Aliases: []string{"branches"},
		Short:   "List claim topics",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runBranches()
		},
	}
}

type distillOptions struct {
	source string
	reset  bool
}

func distillCmd() *cobra.Command {
	opts := distillOptions{}
	cmd := &cobra.Command{
		Use:   "distill",
		Short: "Run a source's document steps (outline and distill)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runDistill(opts)
		},
	}
	cmd.Flags().StringVar(&opts.source, "source", "", "source hash to derive")
	cmd.Flags().BoolVar(&opts.reset, "reset", false, "replace the source's previous derivation instead of continuing it")
	return cmd
}

type runOptions struct {
	id     string
	asJSON bool
}

func runCmd() *cobra.Command {
	opts := runOptions{}
	cmd := &cobra.Command{
		Use:   "run",
		Short: "Show an agent run",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runRun(opts)
		},
	}
	cmd.Flags().StringVar(&opts.id, "id", "", "run id")
	cmd.Flags().BoolVar(&opts.asJSON, "json", false, "print raw JSON")
	return cmd
}

func postCmd(name, path, short string) *cobra.Command {
	return &cobra.Command{
		Use:   name,
		Short: short,
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runPost(path, name)
		},
	}
}

type modelsOptions struct {
	cfgPath string
}

func modelsCmd() *cobra.Command {
	opts := modelsOptions{}
	cmd := &cobra.Command{
		Use:   "models",
		Short: "List models from the LLM endpoint",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runModels(opts)
		},
	}
	cmd.Flags().StringVar(&opts.cfgPath, "config", "", "config file path")
	return cmd
}

type searchOptions struct {
	query string
	layer string
	limit int
}

func searchCmd() *cobra.Command {
	opts := searchOptions{}
	cmd := &cobra.Command{
		Use:   "search",
		Short: "Lexical search",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runSearch(opts)
		},
	}
	cmd.Flags().StringVar(&opts.query, "query", "", "search query")
	cmd.Flags().StringVar(&opts.layer, "layer", "", "atoms | sources (default: atoms)")
	cmd.Flags().IntVar(&opts.limit, "limit", 20, "max hits")
	return cmd
}

type queryOptions struct {
	question string
	wait     bool
}

func queryCmd() *cobra.Command {
	opts := queryOptions{}
	cmd := &cobra.Command{
		Use:   "query",
		Short: "Ask the claims (cited answer)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runQuery(opts)
		},
	}
	cmd.Flags().StringVar(&opts.question, "question", "", "question to ask the claims")
	cmd.Flags().BoolVar(&opts.wait, "wait", false, "wait for the answer")
	return cmd
}

type lintOptions struct {
	wait bool
	kind string
}

func lintCmd() *cobra.Command {
	opts := lintOptions{}
	cmd := &cobra.Command{
		Use:   "lint",
		Short: "Run health checks",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runLint(opts)
		},
	}
	cmd.Flags().BoolVar(&opts.wait, "wait", false, "wait for the lint pass")
	cmd.Flags().StringVar(&opts.kind, "kind", "", "filter findings by kind")
	return cmd
}

type resetOptions struct {
	source string
}

func resetCmd() *cobra.Command {
	opts := resetOptions{}
	cmd := &cobra.Command{
		Use:   "reset",
		Short: "Throw a source's derivation away and start it over",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runReset(opts)
		},
	}
	cmd.Flags().StringVar(&opts.source, "source", "", "source hash to reset")
	return cmd
}
