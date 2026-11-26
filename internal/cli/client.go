package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/mimecast/dtail/internal/clients"
	"github.com/mimecast/dtail/internal/color/brush"
	"github.com/mimecast/dtail/internal/config"
	"github.com/mimecast/dtail/internal/io/dlog"
	"github.com/mimecast/dtail/internal/io/signal"
	"github.com/mimecast/dtail/internal/profiling"
	"github.com/mimecast/dtail/internal/source"
	"github.com/mimecast/dtail/internal/user"
)

// ClientHook runs at a defined point in the common client lifecycle. A hook
// may handle the command itself by returning true and the desired exit status.
type ClientHook func(*config.Args) (handled bool, status int)

// ClientContextFactory creates the parent context used by a client runtime.
// The returned cancel function is called after the runtime has stopped.
type ClientContextFactory func(config.Args) (context.Context, context.CancelFunc)

// ClientBuilder constructs a client after its runtime and logger dependencies
// have been initialized.
type ClientBuilder func(config.Args, config.RuntimeConfig, clients.LoggerDependencies) (clients.Client, error)

// BrushClientBuilder constructs a client with its process-owned terminal brush.
type BrushClientBuilder func(config.Args, config.RuntimeConfig, clients.LoggerDependencies,
	*brush.Brush) (clients.Client, error)

// ClientRunner owns the shared flags and startup lifecycle of a client command.
type ClientRunner struct {
	fs                *flag.FlagSet
	args              *config.Args
	displayVersion    bool
	legacyAuthKeyPath string
	pprof             string
	profile           profiling.Flags
	beforeSetup       func(*config.Args)
	beforeRuntime     ClientHook
	afterRuntime      ClientHook
	contextFactory    ClientContextFactory
	brushFactory      func(config.TermColors) *brush.Brush
}

type clientRuntime interface {
	Context() context.Context
	Cancel()
	StartPProf(string)
	LogStartupMetrics()
	LogShutdownMetrics()
	Stop()
}

type clientRunDependencies struct {
	argv            []string
	stderr          io.Writer
	setup           func(source.Source, *config.Args, []string) (config.RuntimeConfig, error)
	currentUserName func() (string, error)
	printVersion    func(bool)
	newRuntime      func(context.Context, profiling.Flags, string) (clientRuntime, error)
	newBrushRuntime func(context.Context, profiling.Flags, string, config.RuntimeConfig,
		*brush.Brush) (clientRuntime, error)
	interrupt      func(context.Context, context.CancelFunc, time.Duration) <-chan string
	interruptPause time.Duration
	logBuildError  func(string, error)
	loggers        func() clients.LoggerDependencies
}

// BindCommonClientFlags registers flags shared by the interactive client
// commands and returns the runner that owns their parsed state.
func BindCommonClientFlags(fs *flag.FlagSet, args *config.Args) *ClientRunner {
	runner := &ClientRunner{fs: fs, args: args}
	fs.BoolVar(&args.NoColor, "noColor", false, "Disable ANSII terminal colors")
	fs.BoolVar(&args.NoAuthKey, "no-auth-key", false, "Disable auth-key fast reconnect feature")
	fs.BoolVar(&args.LogPayload, "log-payload", false, "Also tee retrieved payload into the client log file (default: file keeps diagnostics only)")
	fs.BoolVar(&args.Quiet, "quiet", false, "Quiet output mode")
	fs.BoolVar(&args.InteractiveQuery, "interactive-query", false, "Enable interactive in-flight query control over supported sessions "+
		"(dmap without --query: open the query builder also without a terminal on stdin and stdout, "+
		"and keep the session open after the built query ran)")
	fs.BoolVar(&args.Plain, "plain", false, "Plain output mode")
	fs.BoolVar(&args.Progress, "progress", false,
		"Write the read progress of dcat, dgrep and dmap as PROGRESS lines to stderr, also with --plain and --quiet")
	fs.BoolVar(&args.TrustAllHosts, "trustAllHosts", false, "Trust all unknown host keys")
	fs.BoolVar(&args.TrustChangedHostKeys, "trustChangedHostKeys", false,
		"Also trust hosts whose key differs from the one in known_hosts and replace their entries (refused otherwise)")
	fs.BoolVar(&runner.displayVersion, "version", false, "Display version")
	fs.IntVar(&args.ConnectionsPerCPU, "cpc", config.DefaultConnectionsPerCPU,
		"How many connections are dialled per CPU core concurrently (does not cap established sessions)")
	fs.IntVar(&args.SSHAgentKeyIndex, "agentKeyIndex", -1, "SSH agent key index to use (-1 for all keys)")
	fs.IntVar(&args.SSHPort, "port", config.DefaultSSHPort, "SSH server port")
	fs.StringVar(&args.ConfigFile, "cfg", "", "Config file path")
	fs.StringVar(&args.ControlTTYPath, "control-tty", "/dev/tty", "TTY device for interactive query control")
	fs.StringVar(&args.Control, "control", "",
		"Machine-readable interactive control for programs and agents: 'json' reads one JSON request per line "+
			"(fields, list, query, tail, reload, show, probe, quit) and answers each with one JSON line; "+
			"the session stays open (implies --interactive-query, no terminal needed; "+
			"diagnostics go to the log file only unless --logger is given)")
	fs.StringVar(&args.ControlIn, "control-in", "", "With --control: file or FIFO to read the requests from (default: stdin)")
	fs.StringVar(&args.ControlOut, "control-out", "",
		"With --control: file to append the responses and events to (default: stderr, so stdout holds the data only)")
	fs.StringVar(&args.EditMode, "edit-mode", "",
		"Interactive line editing keys: emacs or vi (default: Client.EditMode from the config file, else emacs)")
	fs.StringVar(&args.Discovery, "discovery", "", "Server discovery method")
	fs.StringVar(&args.HostnameOverride, "hostname-override", "", "Override the hostname used in logs and output")
	fs.StringVar(&args.LogDir, "logDir", "",
		"Log dir (default: Common.LogDir from the config file, else "+config.DefaultClientLogDir+")")
	fs.StringVar(&args.Logger, "logger", "",
		"Logger name (default: Common.Logger from the config file, else "+config.DefaultClientLogger+")")
	fs.StringVar(&args.LogLevel, "logLevel", config.DefaultLogLevel, "Log level")
	BindAuthKeyFlags(fs, &runner.legacyAuthKeyPath, args)
	fs.StringVar(&args.KnownHostsPath, "known-hosts-path", "", "OpenSSH known_hosts file path")
	fs.StringVar(&args.ServersStr, "servers", "", "Remote servers to connect")
	fs.StringVar(&args.UserName, "user", "", "Your system user name")
	fs.StringVar(&args.What, "files", "", "File(s) to read")
	fs.StringVar(&runner.pprof, "pprof", "", "Start PProf server this address")
	profiling.BindFlags(fs, &runner.profile)
	return runner
}

// BeforeSetup sets an optional normalization hook that runs after parsing and
// auth-key compatibility handling, immediately before config.SetupRuntime.
func (r *ClientRunner) BeforeSetup(hook func(*config.Args)) *ClientRunner {
	r.beforeSetup = hook
	return r
}

// BeforeRuntime sets an optional hook that runs after setup, version handling,
// and user lookup, but before the runtime starts.
func (r *ClientRunner) BeforeRuntime(hook ClientHook) *ClientRunner {
	r.beforeRuntime = hook
	return r
}

// AfterRuntime sets an optional hook that runs after the runtime starts and
// before profiling and client construction.
func (r *ClientRunner) AfterRuntime(hook ClientHook) *ClientRunner {
	r.afterRuntime = hook
	return r
}

// WithContext sets the factory for the runtime's parent context.
func (r *ClientRunner) WithContext(factory ClientContextFactory) *ClientRunner {
	r.contextFactory = factory
	return r
}

// WithBrushFactory sets the terminal brush constructor selected by the command.
func (r *ClientRunner) WithBrushFactory(factory func(config.TermColors) *brush.Brush) *ClientRunner {
	r.brushFactory = factory
	return r
}

// RunClient parses and configures a client command, owns its runtime, and
// returns the process exit status.
func (r *ClientRunner) RunClient(name string, build ClientBuilder) int {
	deps := clientRunDependencies{
		argv:            os.Args[1:],
		stderr:          os.Stderr,
		setup:           config.SetupRuntime,
		currentUserName: user.CurrentName,
		printVersion:    PrintVersion,
		newBrushRuntime: func(ctx context.Context, flags profiling.Flags, name string,
			cfg config.RuntimeConfig, colorizer *brush.Brush) (clientRuntime, error) {
			return NewClientRuntime(ctx, flags, name, cfg, colorizer)
		},
		interrupt:      signal.InterruptChWithCancel,
		interruptPause: time.Second * time.Duration(config.InterruptTimeoutS),
		logBuildError: func(name string, err error) {
			dlog.Client.Error("Unable to create "+name+" client", err)
		},
		loggers: func() clients.LoggerDependencies {
			return clients.NewLoggerDependencies(dlog.Client, dlog.Server, dlog.Common)
		},
	}
	return r.runClient(name, build, deps)
}

func (r *ClientRunner) runClient(name string,
	build ClientBuilder, deps clientRunDependencies) int {
	return r.runClientWithBrush(name, func(args config.Args, cfg config.RuntimeConfig,
		loggers clients.LoggerDependencies, _ *brush.Brush) (clients.Client, error) {
		return build(args, cfg, loggers)
	}, deps)
}

// RunClientWithBrush runs a client whose constructor accepts the command-owned brush.
func (r *ClientRunner) RunClientWithBrush(name string, build BrushClientBuilder) int {
	deps := clientRunDependencies{
		argv:            os.Args[1:],
		stderr:          os.Stderr,
		setup:           config.SetupRuntime,
		currentUserName: user.CurrentName,
		printVersion:    PrintVersion,
		newBrushRuntime: func(ctx context.Context, flags profiling.Flags, name string,
			cfg config.RuntimeConfig, colorizer *brush.Brush) (clientRuntime, error) {
			return NewClientRuntime(ctx, flags, name, cfg, colorizer)
		},
		interrupt:      signal.InterruptChWithCancel,
		interruptPause: time.Second * time.Duration(config.InterruptTimeoutS),
		logBuildError: func(name string, err error) {
			dlog.Client.Error("Unable to create "+name+" client", err)
		},
		loggers: func() clients.LoggerDependencies {
			return clients.NewLoggerDependencies(dlog.Client, dlog.Server, dlog.Common)
		},
	}
	return r.runClientWithBrush(name, build, deps)
}

func (r *ClientRunner) runClientWithBrush(name string,
	build BrushClientBuilder, deps clientRunDependencies) int {
	runtimeCfg, status, proceed := r.prepareClient(name, deps)
	if !proceed {
		return status
	}
	parentCtx, cancel, status, proceed := r.newClientContext(name, deps)
	if !proceed {
		return status
	}
	defer cancel()

	colorizer := r.newClientBrush(runtimeCfg)
	runtime, err := r.createClientRuntime(parentCtx, name, runtimeCfg, colorizer, deps)
	if err != nil {
		_, _ = fmt.Fprintf(deps.stderr, "unable to initialize %s runtime: %v\n", name, err)
		return 1
	}
	defer runtime.Stop()

	return r.runConfiguredClient(name, build, deps, runtimeCfg, colorizer, runtime)
}

func (r *ClientRunner) prepareClient(name string, deps clientRunDependencies) (config.RuntimeConfig, int, bool) {
	if err := r.fs.Parse(deps.argv); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return config.RuntimeConfig{}, 0, false
		}
		return config.RuntimeConfig{}, 2, false
	}
	if warning := ApplyAuthKeyPathCompatibility(r.args, r.legacyAuthKeyPath,
		FlagWasSet(r.fs, "auth-key-path")); warning != "" {
		_, _ = fmt.Fprintln(deps.stderr, warning)
	}
	r.args.SSHPortSet = FlagWasSet(r.fs, "port")
	r.args.LogLevelSet = FlagWasSet(r.fs, "logLevel")
	if err := normalizeControl(r.args); err != nil {
		_, _ = fmt.Fprintf(deps.stderr, "unable to configure %s: %v\n", name, err)
		return config.RuntimeConfig{}, 2, false
	}
	if r.beforeSetup != nil {
		r.beforeSetup(r.args)
	}
	runtimeCfg, err := deps.setup(source.Client, r.args, r.fs.Args())
	if err != nil {
		_, _ = fmt.Fprintf(deps.stderr, "unable to configure %s: %v\n", name, err)
		return config.RuntimeConfig{}, 1, false
	}
	if r.displayVersion {
		colorsEnabled := runtimeCfg.Client != nil && runtimeCfg.Client.TermColorsEnable
		deps.printVersion(colorsEnabled)
		return config.RuntimeConfig{}, 0, false
	}
	if r.args.UserName == "" {
		userName, userErr := deps.currentUserName()
		if userErr != nil {
			_, _ = fmt.Fprintf(deps.stderr, "unable to determine %s user: %v\n", name, userErr)
			return config.RuntimeConfig{}, 1, false
		}
		r.args.UserName = userName
	}
	if r.beforeRuntime != nil {
		if handled, status := r.beforeRuntime(r.args); handled {
			return config.RuntimeConfig{}, status, false
		}
	}
	return runtimeCfg, 0, true
}

func (r *ClientRunner) newClientContext(name string,
	deps clientRunDependencies) (context.Context, context.CancelFunc, int, bool) {
	if r.contextFactory == nil {
		ctx, cancel := context.WithCancel(context.Background())
		return ctx, cancel, 0, true
	}

	ctx, cancel := r.contextFactory(*r.args)
	if ctx == nil {
		if cancel != nil {
			cancel()
		}
		_, _ = fmt.Fprintf(deps.stderr, "unable to initialize %s runtime: context factory returned nil context\n", name)
		return nil, nil, 1, false
	}
	if cancel == nil {
		_, _ = fmt.Fprintf(deps.stderr, "unable to initialize %s runtime: context factory returned nil cancel function\n", name)
		return nil, nil, 1, false
	}
	return ctx, cancel, 0, true
}

func (r *ClientRunner) newClientBrush(runtimeCfg config.RuntimeConfig) *brush.Brush {
	theme := config.DefaultTermColors()
	if runtimeCfg.Client != nil {
		theme = runtimeCfg.Client.TermColors
	}
	brushFactory := r.brushFactory
	if brushFactory == nil {
		brushFactory = brush.New
	}
	return brushFactory(theme)
}

func (r *ClientRunner) createClientRuntime(parentCtx context.Context, name string,
	runtimeCfg config.RuntimeConfig, colorizer *brush.Brush,
	deps clientRunDependencies) (clientRuntime, error) {
	var runtime clientRuntime
	var err error
	if deps.newBrushRuntime != nil {
		runtime, err = deps.newBrushRuntime(parentCtx, r.profile, name, runtimeCfg, colorizer)
	} else {
		runtime, err = deps.newRuntime(parentCtx, r.profile, name)
	}
	return runtime, err
}

func (r *ClientRunner) runConfiguredClient(name string, build BrushClientBuilder,
	deps clientRunDependencies, runtimeCfg config.RuntimeConfig, colorizer *brush.Brush,
	runtime clientRuntime) int {
	if r.afterRuntime != nil {
		if handled, status := r.afterRuntime(r.args); handled {
			return status
		}
	}
	runtime.StartPProf(r.pprof)
	runtime.LogStartupMetrics()

	loggers := clients.LoggerDependencies{}
	if deps.loggers != nil {
		loggers = deps.loggers()
	}
	client, err := build(*r.args, runtimeCfg, loggers, colorizer)
	if err != nil {
		deps.logBuildError(name, err)
		_, _ = fmt.Fprintf(deps.stderr, "unable to create %s client: %v\n", name, err)
		return 1
	}

	status := client.Start(runtime.Context(), deps.interrupt(runtime.Context(), runtime.Cancel,
		deps.interruptPause))
	runtime.LogShutdownMetrics()
	return status
}

// normalizeControl checks the --control flags: the only control channel is
// config.ControlJSON, which makes the session interactive (the session
// stays open and takes requests), and --control-in/--control-out mean
// nothing without it. It also makes config.ControlLogger the logger, before
// the config file's Common.Logger, unless --logger names one.
func normalizeControl(args *config.Args) error {
	switch args.Control {
	case "":
		if args.ControlIn != "" || args.ControlOut != "" {
			return errors.New("--control-in and --control-out need --control json")
		}
		return nil
	case config.ControlJSON:
		args.InteractiveQuery = true
		if args.Logger == "" {
			// The reader is a program: diagnostics go to the log file, not
			// into its data on stdout. --logger still chooses another.
			args.Logger = config.ControlLogger
		}
		return nil
	}
	return fmt.Errorf("unknown --control %q, the only one is %q", args.Control, config.ControlJSON)
}
