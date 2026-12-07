package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/divijg19/Keen/internal/gcl"
	"github.com/divijg19/Keen/internal/gid"
	"github.com/divijg19/Keen/internal/gn"
	"github.com/divijg19/Keen/internal/keen"
)

// version is the application release identity. It defaults to a development
// marker and is replaced at release/build time via the Go linker:
//
//	go build -ldflags "-X main.version=v0.7.2" ./cmd/keen
//
// Keen never inspects Git at runtime to determine its own version.
var version = "dev"

// versionLine renders the `-version` output. Keeping it as a pure helper makes
// the development default and the linker-injected release identity directly
// assertable in tests.
func versionLine() string {
	return "keen " + version
}

// parseArgs converts CLI arguments into Keen's Options. Selection flags
// (--clean/--dirty/--recent) are independent of the presentation mode; the
// three presentation modes (canonical, rich via -r, interactive via -i) are
// mutually exclusive.
func parseArgs(args []string) (keen.Options, error) {
	fs := flag.NewFlagSet("keen", flag.ContinueOnError)
	fs.SetOutput(os.Stdout)
	fs.Usage = func() {
		out := fs.Output()
		_, _ = fmt.Fprintf(out, "Usage of %s:\n", fs.Name())
		fs.PrintDefaults()
		_, _ = fmt.Fprintln(out)
		_, _ = fmt.Fprintln(out, "Applets (also invocable as keen <applet> or directly when installed):")
		_, _ = fmt.Fprintln(out, "  gid   Git identity diagnostics")
		_, _ = fmt.Fprintln(out, "  gcl   Account-aware GitHub clone")
		_, _ = fmt.Fprintln(out, "  gn    Repository initialization")
	}

	var opts keen.Options
	var recentFlag string
	var printVersion bool
	fs.BoolVar(&opts.ShowClean, "clean", false, "show only clean repositories")
	fs.BoolVar(&opts.ShowDirty, "dirty", false, "show only dirty repositories")
	fs.StringVar(&recentFlag, "recent", "", "show only repositories with commits within duration (e.g. 30m, 24h, 7d)")
	fs.BoolVar(&opts.Compact, "compact", false, "use compact output (canonical report only)")
	fs.BoolVar(&opts.Rich, "r", false, "use the rich textual report")
	fs.BoolVar(&opts.Interactive, "i", false, "open the interactive investigation (prints a one-shot overview when stdin is not a terminal)")
	fs.BoolVar(&printVersion, "version", false, "print the version and exit")
	if err := fs.Parse(args); err != nil {
		return opts, err
	}
	if fs.NArg() > 0 {
		err := fmt.Errorf("unexpected argument: %s", fs.Arg(0))
		fmt.Fprintf(os.Stderr, "keen: %v\n", err)
		return opts, err
	}

	opts.PrintVersion = printVersion

	// Mode flags select the presentation; modifiers refine the canonical
	// report unless explicitly supported by another mode. --compact belongs
	// to the canonical renderer only, so these combinations are invalid.
	if opts.Rich && opts.Interactive {
		err := fmt.Errorf("cannot combine -r (rich) and -i (interactive)")
		fmt.Fprintf(os.Stderr, "keen: %v\n", err)
		return opts, err
	}
	if opts.Compact && (opts.Rich || opts.Interactive) {
		err := fmt.Errorf("--compact applies only to the canonical report (not valid with -r or -i)")
		fmt.Fprintf(os.Stderr, "keen: %v\n", err)
		return opts, err
	}

	if recentFlag != "" {
		dur, err := keen.ParseRecentDuration(recentFlag)
		if err != nil {
			verr := fmt.Errorf("invalid --recent duration: %q", recentFlag)
			fmt.Fprintf(os.Stderr, "keen: %v\n", verr)
			return opts, verr
		}
		opts.HasRecent = true
		opts.RecentAfter = time.Now().Add(-dur)
	}

	return opts, nil
}

func main() {
	os.Exit(dispatch(os.Args[0], os.Args[1:]))
}

// appletName maps an invocation name to a toolkit applet. Multicall links
// (gid, gcl, gn) select their applet by basename; every other name runs keen.
func appletName(argv0 string) string {
	name := strings.ToLower(filepath.Base(argv0))
	name = strings.TrimSuffix(name, ".exe")
	switch name {
	case "gid", "gcl", "gn":
		return name
	}
	return "keen"
}

// dispatch routes one invocation to its applet. The subcommand form
// (`keen gid ...`) is always available, so direct links are a convenience
// rather than a requirement. Applet names are case-insensitive, and each
// applet accepts -version/--version through the shared version identity.
func dispatch(argv0 string, args []string) int {
	applet := appletName(argv0)
	if applet == "keen" && len(args) > 0 {
		switch name := strings.ToLower(args[0]); name {
		case "gid", "gcl", "gn":
			applet = name
			args = args[1:]
		}
	}
	if applet != "keen" && len(args) == 1 && (args[0] == "-version" || args[0] == "--version") {
		fmt.Println(applet + " " + version)
		return 0
	}
	switch applet {
	case "gid":
		return gid.Run(args, os.Stdout, os.Stderr)
	case "gcl":
		return gcl.Run(args, os.Stdout, os.Stderr)
	case "gn":
		return gn.Run(args, os.Stdout, os.Stderr)
	}
	return run(args)
}

// run executes the full CLI pipeline and reports the process exit status.
// All I/O stays on the standard streams; only the status is returned, so
// fatal failures (bad invocation, failed discovery) are unit-testable
// without redirecting output.
func run(args []string) int {
	workingDir, err := os.Getwd()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Invocation or runtime failed: %v\n", err)
		return 1
	}
	return execute(workingDir, args)
}

// execute runs the pipeline rooted at workingDir. Repositories that fail
// required enrichment are excluded from the report (keeping the stderr
// diagnostic) rather than presented as plausible-but-incomplete rows: only
// successfully enriched repositories reach sorting and presentation, so
// counts and summaries always describe exactly the reported set.
func execute(workingDir string, args []string) int {
	opts, err := parseArgs(args)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		// Flag parse errors already printed usage to stdout; custom validation
		// errors were printed to stderr above. Either way, exit non-zero.
		return 1
	}

	if opts.PrintVersion {
		fmt.Println(versionLine())
		return 0
	}

	repositories, err := keen.Discover(workingDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Filesystem traversal failed: %v\n", err)
		return 1
	}

	enriched := make([]keen.Repository, 0, len(repositories))
	for i := range repositories {
		if err := keen.Enrich(&repositories[i]); err != nil {
			fmt.Fprintf(os.Stderr, "Failed to inspect %s: %v\n", repositories[i].Path, err)
			continue
		}
		enriched = append(enriched, repositories[i])
	}
	repositories = enriched

	keen.Sort(repositories)
	filtered := keen.Filter(repositories, opts)
	// Presentation boundary: display identities are resolved once, against
	// the filtered set, so all three modes consume identical identities.
	presented := keen.ResolveDisplayIdentities(filtered)

	if opts.Interactive {
		keen.Browse(presented, len(repositories))
		return 0
	}

	fmt.Println("===KEEN===")

	if opts.Rich {
		keen.PrintRich(presented, len(repositories))
		return 0
	}

	mode := keen.OutputGrouped
	if opts.Compact {
		mode = keen.OutputCompact
	}
	keen.Print(presented, mode, len(repositories))
	return 0
}
