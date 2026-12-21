// Command devrelease runs a local self-update release server for exercising
// the launcher's update cycle end to end under the devmock build: it builds
// (or takes) a launcher artifact, signs a manifest for it with a one-off
// ed25519 key, and serves both over 127.0.0.1 so a devmock launcher can point
// TYPHON_DEVMOCK_MANIFEST_URL and TYPHON_DEVMOCK_RELEASE_PUBKEY at it.
//
// With -windows it serves the same chain to a portable qa typhon.exe
// instead: each version is a qa build zipped as the portable update, and the
// launcher reads TYPHON_QA_MANIFEST_URL and TYPHON_QA_RELEASE_PUBKEY. On a
// Windows host, where devmock does not compile, -windows is the only mode.
package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	readHeaderTimeout = 5 * time.Second
	readTimeout       = 10 * time.Second
	writeTimeout      = 30 * time.Second
	idleTimeout       = 60 * time.Second
	shutdownTimeout   = 5 * time.Second
	buildTimeout      = 5 * time.Minute
)

var (
	errMissingVersion = errors.New("devrelease: -version is required")
	errNotRepoRoot    = errors.New("devrelease: go.mod not found in the current directory; run from the repository root, or pass -artifact")
	errBadSeconds     = errors.New("devrelease: -seconds must not be negative")
	errBadSeed        = errors.New("devrelease: -seed must be a base64-encoded 32-byte ed25519 seed")

	errDevmockOnWindows = errors.New("devrelease: the devmock launcher does not compile on Windows; pass -windows to serve a chain of qa typhon.exe builds (wails3 task devrelease does)")
)

// hostOS is the OS the tool runs on, a variable so that a test on macOS can
// see what a Windows host gets.
var hostOS = runtime.GOOS

type config struct {
	version   string
	artifact  string
	port      int
	seed      string
	state     string
	count     int
	notes     string
	seconds   int
	windows   bool
	buildOnly bool
}

func parseFlags(args []string, stderr io.Writer) (config, error) {
	fs := flag.NewFlagSet("devrelease", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var cfg config
	fs.StringVar(&cfg.version, "version", "", "version to publish in the manifest (required)")
	fs.StringVar(&cfg.artifact, "artifact", "", "path to a pre-built launcher artifact (default: build one with -tags devmock, or a qa typhon.exe with -windows)")
	fs.IntVar(&cfg.port, "port", 8099, "port to bind on 127.0.0.1")
	fs.StringVar(&cfg.seed, "seed", "", "base64-encoded ed25519 seed, 32 bytes (default: the -state key, else a one-off key)")
	fs.IntVar(&cfg.count, "count", 3, "how many consecutive patch versions to build from -version and offer one after another (1 with -artifact)")
	fs.StringVar(&cfg.notes, "notes", "", "JSON array of {summary, changes:[{kind,text}]} release notes, entry i for version i (default: a built-in sample)")
	fs.IntVar(&cfg.seconds, "seconds", 20, "about how long one whole artifact download takes, so progress, cancel and resume can be watched (0: full speed)")
	fs.StringVar(&cfg.state, "state", "", "directory that keeps the signing key between runs and receives update.env for a wrapper to source (and update.ps1 with -windows)")
	fs.BoolVar(&cfg.windows, "windows", false, "serve a windows/amd64 chain of qa typhon.exe builds as portable zips, for a qa launcher in portable mode (required on a Windows host)")
	fs.BoolVar(&cfg.buildOnly, "build-only", false, "with -windows and -version, build bin/typhon.exe and exit without starting a release source")
	if err := fs.Parse(args); err != nil {
		return config{}, err
	}
	if cfg.version == "" {
		return config{}, errMissingVersion
	}
	if cfg.buildOnly {
		valid := cfg.windows && fs.NArg() == 0
		fs.Visit(func(f *flag.Flag) {
			if f.Name != "build-only" && f.Name != "windows" && f.Name != "version" {
				valid = false
			}
		})
		if !valid {
			return config{}, errors.New("devrelease: use -build-only with only -windows and -version")
		}
	}
	if cfg.seconds < 0 {
		return config{}, errBadSeconds
	}
	if cfg.artifact != "" {
		countSet := false
		fs.Visit(func(f *flag.Flag) { countSet = countSet || f.Name == "count" })
		if !countSet {
			cfg.count = 1
		} else if cfg.count != 1 {
			return config{}, errArtifactWithCount
		}
	}
	return cfg, nil
}

func resolveKeyPair(encodedSeed string) (ed25519.PrivateKey, ed25519.PublicKey, error) {
	if encodedSeed == "" {
		pub, priv, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			return nil, nil, fmt.Errorf("generate ed25519 key: %w", err)
		}
		return priv, pub, nil
	}
	raw, err := base64.StdEncoding.DecodeString(encodedSeed)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: %w", errBadSeed, err)
	}
	if len(raw) != ed25519.SeedSize {
		return nil, nil, fmt.Errorf("%w: got %d bytes, want %d", errBadSeed, len(raw), ed25519.SeedSize)
	}
	priv := ed25519.NewKeyFromSeed(raw)
	pub, ok := priv.Public().(ed25519.PublicKey)
	if !ok {
		return nil, nil, errBadSeed
	}
	return priv, pub, nil
}

// keyPairFor prefers an explicit -seed, then the key kept in -state, and
// only then a one-off key that dies with the process.
func keyPairFor(cfg config) (ed25519.PrivateKey, ed25519.PublicKey, error) {
	if cfg.seed != "" || cfg.state == "" {
		return resolveKeyPair(cfg.seed)
	}
	return stateKeyPair(cfg.state)
}

func closeListener(l net.Listener, cause error) error {
	if err := l.Close(); err != nil {
		return errors.Join(cause, fmt.Errorf("close listener: %w", err))
	}
	return cause
}

// prepareFor signs the chain of the mode; the Windows one also writes its
// zips and placeholders into a directory the returned func removes.
func prepareFor(cfg config, versions, paths []string, port int, templates []noteTemplate, published time.Time, priv ed25519.PrivateKey) ([]release, func(), error) {
	if !cfg.windows {
		releases, err := prepareReleases(versions, paths, port, templates, published, priv)
		return releases, func() {}, err
	}
	dir, drop, err := windowsWorkDir()
	if err != nil {
		return nil, nil, err
	}
	releases, err := prepareWindowsReleases(versions, paths, dir, port, templates, published, priv)
	if err != nil {
		drop()
		return nil, nil, err
	}
	return releases, drop, nil
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	cfg, err := parseFlags(args, stderr)
	if err != nil {
		return err
	}
	if hostOS == "windows" && !cfg.windows {
		return errDevmockOnWindows
	}

	if cfg.buildOnly {
		return buildWindowsSeed(ctx, cfg.version, stdout, stderr)
	}

	versions, err := versionChain(cfg.version, cfg.count)
	if err != nil {
		return err
	}
	templates, err := loadNotes(cfg.notes)
	if err != nil {
		return err
	}
	paths, cleanup, err := buildLaunchers(ctx, cfg, versions, launcherBuild(cfg, stdout, stderr), stdout, stderr)
	if err != nil {
		return err
	}
	defer cleanup()

	priv, pub, err := keyPairFor(cfg)
	if err != nil {
		return err
	}

	listener, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(cfg.port)))
	if err != nil {
		return fmt.Errorf("listen on 127.0.0.1:%d: %w", cfg.port, err)
	}
	port := cfg.port
	if addr, ok := listener.Addr().(*net.TCPAddr); ok {
		port = addr.Port
	}

	releases, dropReleases, err := prepareFor(cfg, versions, paths, port, templates, time.Now().UTC(), priv)
	if err != nil {
		return closeListener(listener, err)
	}
	defer dropReleases()

	srv := newReleaseServer(releases, cfg.seconds, sleepCtx)
	httpServer := &http.Server{
		Handler:           newMux(srv),
		ReadHeaderTimeout: readHeaderTimeout,
		ReadTimeout:       readTimeout,
		WriteTimeout:      writeTimeout,
		IdleTimeout:       idleTimeout,
	}

	baseURL := fmt.Sprintf("http://127.0.0.1:%d", port)
	lines := envLines(cfg.windows, baseURL, pub)
	for _, line := range lines {
		if _, err := io.WriteString(stdout, line+"\n"); err != nil {
			return closeListener(listener, fmt.Errorf("print env line: %w", err))
		}
	}
	if cfg.state != "" {
		if err := writeEnvFile(cfg.state, lines); err != nil {
			return closeListener(listener, err)
		}
		if cfg.windows {
			if err := writePowerShellEnv(cfg.state, lines); err != nil {
				return closeListener(listener, err)
			}
		}
	}
	if cfg.windows {
		if err := say(stdout, windowsChainNote); err != nil {
			return closeListener(listener, err)
		}
	}
	slog.Info("devrelease: serving", "url", baseURL, "versions", strings.Join(versions, ","))

	serveErr := make(chan error, 1)
	go func() { serveErr <- httpServer.Serve(listener) }()

	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
		defer cancel()
		if err := httpServer.Shutdown(shutdownCtx); err != nil {
			return fmt.Errorf("shutdown server: %w", err)
		}
		return nil
	case err := <-serveErr:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("serve: %w", err)
		}
		return nil
	}
}

func main() {
	//nolint:forbidigo // invariant 20: context.Background is allowed in main; this is func main of a standalone cmd, the same place root main.go is exempted for
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "devrelease:", err)
		os.Exit(1) //nolint:forbidigo // forbidigo's own rule is "exit only from main"; this is func main of a standalone cmd, the same place root main.go is exempted for
	}
}
