// Command signrelease builds and signs the launcher's self-update manifest
// from a set of built release artifacts. It is run by CI right before those
// artifacts are uploaded, never interactively with a key on the flag line.
package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"typhon/internal/selfupdate"
	"typhon/internal/selfupdate/delta"
	"typhon/internal/storage"
)

const privateKeyEnv = "TYPHON_RELEASE_PRIVATE_KEY"

var (
	errNoArtifacts     = errors.New("signrelease: at least one -artifact is required")
	errMissingVersion  = errors.New("signrelease: -version is required")
	errMissingBaseURL  = errors.New("signrelease: -base-url is required")
	errMissingOut      = errors.New("signrelease: -out is required")
	errEmptyPrivateKey = fmt.Errorf("signrelease: %s is not set", privateKeyEnv)
	errBadPrivateKey   = errors.New("signrelease: private key must be a base64-encoded ed25519 seed (32 bytes) or private key (64 bytes)")
	errManifestTooBig  = selfupdate.ErrManifestTooLarge
	errDeltaNoExe      = errors.New("signrelease: -delta needs an installer artifact with exe=<path to the new typhon.exe>")
	errDeltaTwoExe     = errors.New("signrelease: only one artifact can carry exe= and the patches")
	errExeNotInstaller = errors.New("signrelease: exe= belongs to an installer artifact")
	errDeltaMismatch   = errors.New("signrelease: the patch does not rebuild the new typhon.exe from the old one")
)

type artifactSpec struct {
	os   string
	arch string
	kind string
	path string
	name string

	portablePath string
	portableName string

	exePath string
}

type deltaSpec struct {
	from      string
	oldPath   string
	patchPath string
	name      string
}

func parseDeltaSpec(s string) (deltaSpec, error) {
	var spec deltaSpec
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		key, value, ok := strings.Cut(part, "=")
		if !ok {
			return deltaSpec{}, fmt.Errorf("signrelease: invalid delta field %q, want key=value", part)
		}
		value = strings.TrimSpace(value)
		switch strings.TrimSpace(key) {
		case "from":
			spec.from = value
		case "old":
			spec.oldPath = value
		case "patch":
			spec.patchPath = value
		case "name":
			spec.name = value
		default:
			return deltaSpec{}, fmt.Errorf("signrelease: unknown delta field %q", key)
		}
	}
	if spec.from == "" || spec.oldPath == "" || spec.patchPath == "" {
		return deltaSpec{}, fmt.Errorf("signrelease: delta spec %q missing one of from/old/patch", s)
	}
	if spec.name == "" {
		spec.name = filepath.Base(spec.patchPath)
	}
	return spec, nil
}

type deltaFlags []deltaSpec

func (d *deltaFlags) String() string {
	if d == nil {
		return ""
	}
	parts := make([]string, len(*d))
	for i, s := range *d {
		parts[i] = s.patchPath
	}
	return strings.Join(parts, ",")
}

func (d *deltaFlags) Set(s string) error {
	spec, err := parseDeltaSpec(s)
	if err != nil {
		return err
	}
	*d = append(*d, spec)
	return nil
}

func parseArtifactSpec(s string) (artifactSpec, error) {
	var spec artifactSpec
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		key, value, ok := strings.Cut(part, "=")
		if !ok {
			return artifactSpec{}, fmt.Errorf("signrelease: invalid artifact field %q, want key=value", part)
		}
		key = strings.TrimSpace(key)
		value = strings.TrimSpace(value)
		switch key {
		case "os":
			spec.os = value
		case "arch":
			spec.arch = value
		case "kind":
			spec.kind = value
		case "path":
			spec.path = value
		case "name":
			spec.name = value
		case "portable":
			spec.portablePath = value
		case "portablename":
			spec.portableName = value
		case "exe":
			spec.exePath = value
		default:
			return artifactSpec{}, fmt.Errorf("signrelease: unknown artifact field %q", key)
		}
	}
	if spec.os == "" || spec.arch == "" || spec.kind == "" || spec.path == "" {
		return artifactSpec{}, fmt.Errorf("signrelease: artifact spec %q missing one of os/arch/kind/path", s)
	}
	if spec.name == "" {
		spec.name = filepath.Base(spec.path)
	}
	if spec.portableName != "" && spec.portablePath == "" {
		return artifactSpec{}, fmt.Errorf("signrelease: artifact spec %q names a portable archive but has no portable path", s)
	}
	if spec.portablePath != "" && spec.portableName == "" {
		spec.portableName = filepath.Base(spec.portablePath)
	}
	if spec.exePath != "" && spec.kind != string(selfupdate.KindInstaller) {
		return artifactSpec{}, errExeNotInstaller
	}
	return spec, nil
}

type artifactFlags []artifactSpec

func (a *artifactFlags) String() string {
	if a == nil {
		return ""
	}
	parts := make([]string, len(*a))
	for i, s := range *a {
		parts[i] = s.path
	}
	return strings.Join(parts, ",")
}

func (a *artifactFlags) Set(s string) error {
	spec, err := parseArtifactSpec(s)
	if err != nil {
		return err
	}
	*a = append(*a, spec)
	return nil
}

type config struct {
	version     string
	publishedAt string
	notes       string
	baseURL     string
	out         string
	changelog   string
	maxReleases int
	artifacts   artifactFlags
	deltas      deltaFlags
}

func parseFlags(args []string, stderr io.Writer) (config, error) {
	fs := flag.NewFlagSet("signrelease", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var cfg config
	fs.StringVar(&cfg.version, "version", "", "release version, must match the VERSION file / git tag")
	fs.StringVar(&cfg.publishedAt, "published-at", "", "RFC3339 publish timestamp (default: now, UTC)")
	fs.StringVar(&cfg.notes, "notes", "", "release notes")
	fs.StringVar(&cfg.baseURL, "base-url", "", "base URL artifacts are served from, e.g. https://api.typhon-launcher.com/launcher/download")
	fs.StringVar(&cfg.out, "out", "", "path to write the signed manifest to")
	fs.StringVar(&cfg.changelog, "changelog", "", "path to CHANGELOG.md; its entries ship in the manifest as the in-app release notes")
	fs.IntVar(&cfg.maxReleases, "max-releases", 10, "how many changelog entries the manifest carries")
	fs.Var(&cfg.artifacts, "artifact", "artifact spec os=...,arch=...,kind=...,path=...[,name=...][,portable=<zip>[,portablename=...]][,exe=<new typhon.exe>] (repeatable)")
	fs.Var(&cfg.deltas, "delta", "patch from an older release: from=<version>,old=<its typhon.exe>,patch=<file>[,name=...] (repeatable; needs an artifact with exe=)")
	if err := fs.Parse(args); err != nil {
		return config{}, err
	}
	if cfg.version == "" {
		return config{}, errMissingVersion
	}
	if cfg.baseURL == "" {
		return config{}, errMissingBaseURL
	}
	if cfg.out == "" {
		return config{}, errMissingOut
	}
	if len(cfg.artifacts) == 0 {
		return config{}, errNoArtifacts
	}
	return cfg, nil
}

func resolvePublishedAt(s string) (time.Time, error) {
	if s == "" {
		return time.Now().UTC(), nil
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return time.Time{}, fmt.Errorf("signrelease: -published-at: %w", err)
	}
	return t.UTC(), nil
}

func hashFile(path string) (size int64, sum string, err error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, "", fmt.Errorf("signrelease: open artifact %q: %w", path, err)
	}
	defer func() {
		if cerr := f.Close(); cerr != nil && err == nil {
			err = fmt.Errorf("signrelease: close artifact %q: %w", path, cerr)
		}
	}()

	h := sha256.New()
	size, err = io.Copy(h, f)
	if err != nil {
		return 0, "", fmt.Errorf("signrelease: hash artifact %q: %w", path, err)
	}
	return size, hex.EncodeToString(h.Sum(nil)), nil
}

func buildArtifact(spec artifactSpec, baseURL, version string) (selfupdate.Artifact, error) {
	size, sum, err := hashFile(spec.path)
	if err != nil {
		return selfupdate.Artifact{}, err
	}
	url := strings.TrimRight(baseURL, "/") + "/" + version + "/" + spec.name
	a := selfupdate.Artifact{
		OS:     spec.os,
		Arch:   spec.arch,
		Kind:   selfupdate.Kind(spec.kind),
		Name:   spec.name,
		URL:    url,
		Size:   size,
		SHA256: sum,
	}
	if spec.portablePath != "" {
		pSize, pSum, err := hashFile(spec.portablePath)
		if err != nil {
			return selfupdate.Artifact{}, err
		}
		a.PortableName = spec.portableName
		a.PortableURL = strings.TrimRight(baseURL, "/") + "/" + version + "/" + spec.portableName
		a.PortableSize = pSize
		a.PortableSHA256 = pSum
	}
	if err := a.Validate(); err != nil {
		return selfupdate.Artifact{}, fmt.Errorf("signrelease: artifact %q: %w", spec.path, err)
	}
	return a, nil
}

// withDeltas gives the installer artifact the hash and size of the executable it
// installs and the patches that lead to it. A patch is applied here, to the old
// executable it was cut from, before it is signed: a manifest that vouches for a
// patch nobody has tried is a release that fails on the first user.
func withDeltas(ctx context.Context, a selfupdate.Artifact, spec artifactSpec, deltas []deltaSpec, baseURL, version string) (selfupdate.Artifact, error) {
	exeSize, exeSum, err := hashFile(spec.exePath)
	if err != nil {
		return selfupdate.Artifact{}, err
	}
	a.ExeSize, a.ExeSHA256 = exeSize, exeSum
	for _, d := range deltas {
		oldSize, oldSum, err := hashFile(d.oldPath)
		if err != nil {
			return selfupdate.Artifact{}, err
		}
		patchSize, patchSum, err := hashFile(d.patchPath)
		if err != nil {
			return selfupdate.Artifact{}, err
		}
		if err := verifyDelta(ctx, d, oldSize, exeSize, exeSum); err != nil {
			return selfupdate.Artifact{}, err
		}
		a.Deltas = append(a.Deltas, selfupdate.Delta{
			From:       d.from,
			FromSHA256: oldSum,
			Name:       d.name,
			URL:        strings.TrimRight(baseURL, "/") + "/" + version + "/" + d.name,
			Size:       patchSize,
			SHA256:     patchSum,
		})
	}
	if err := a.Validate(); err != nil {
		return selfupdate.Artifact{}, fmt.Errorf("signrelease: artifact %q with patches: %w", spec.path, err)
	}
	return a, nil
}

func verifyDelta(ctx context.Context, d deltaSpec, oldSize, exeSize int64, exeSum string) error {
	base, err := os.ReadFile(d.oldPath)
	if err != nil {
		return fmt.Errorf("signrelease: read old executable %q: %w", d.oldPath, err)
	}
	if int64(len(base)) != oldSize {
		return fmt.Errorf("signrelease: old executable %q changed while it was read", d.oldPath)
	}
	patch, err := os.ReadFile(d.patchPath)
	if err != nil {
		return fmt.Errorf("signrelease: read patch %q: %w", d.patchPath, err)
	}
	hasher := sha256.New()
	n, err := delta.Apply(ctx, hasher, base, bytes.NewReader(patch), exeSize)
	if err != nil {
		return fmt.Errorf("signrelease: apply patch %q: %w", d.patchPath, err)
	}
	if n != exeSize || hex.EncodeToString(hasher.Sum(nil)) != exeSum {
		return fmt.Errorf("%w: %s", errDeltaMismatch, d.patchPath)
	}
	return nil
}

func buildManifest(version, notes string, publishedAt time.Time, releases []selfupdate.ReleaseNote, artifacts []selfupdate.Artifact) (selfupdate.Manifest, error) {
	if notes == "" && len(releases) > 0 {
		notes = releases[0].Summary
	}
	m := selfupdate.Manifest{
		Version:     version,
		PublishedAt: publishedAt,
		Notes:       notes,
		Releases:    releases,
		Artifacts:   artifacts,
	}
	if err := m.Validate(); err != nil {
		return selfupdate.Manifest{}, fmt.Errorf("signrelease: manifest: %w", err)
	}
	return m, nil
}

func loadReleaseNotes(cfg config) ([]selfupdate.ReleaseNote, error) {
	if cfg.changelog == "" {
		return nil, nil
	}
	data, err := os.ReadFile(cfg.changelog)
	if err != nil {
		return nil, fmt.Errorf("signrelease: read changelog %q: %w", cfg.changelog, err)
	}
	notes, err := releaseNotesFor(data, cfg.version, cfg.maxReleases)
	if err != nil {
		return nil, err
	}
	// Only the new entry needs to travel in all languages. Installed builds
	// carry the translated history locally, keeping the manifest below 64 KiB.
	if err := withTranslations(filepath.Dir(cfg.changelog), notes[:1]); err != nil {
		return nil, err
	}
	return notes, nil
}

func decodePrivateKey(encoded string) (ed25519.PrivateKey, error) {
	encoded = strings.TrimSpace(encoded)
	if encoded == "" {
		return nil, errEmptyPrivateKey
	}
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errBadPrivateKey, err)
	}
	switch len(raw) {
	case ed25519.SeedSize:
		return ed25519.NewKeyFromSeed(raw), nil
	case ed25519.PrivateKeySize:
		return ed25519.PrivateKey(raw), nil
	default:
		return nil, fmt.Errorf("%w: got %d bytes", errBadPrivateKey, len(raw))
	}
}

func signManifest(m selfupdate.Manifest, priv ed25519.PrivateKey) ([]byte, error) {
	out, err := selfupdate.SignManifest(m, priv)
	if err != nil {
		return nil, fmt.Errorf("signrelease: %w", err)
	}
	return out, nil
}

func run(ctx context.Context, args []string, stderr io.Writer, getenv func(string) string) ([]byte, error) {
	if len(args) == 1 && args[0] == "-generate-launcher-catalog" {
		return nil, generateCatalog(filepath.Join("..", ".."))
	}
	cfg, err := parseFlags(args, stderr)
	if err != nil {
		return nil, err
	}

	publishedAt, err := resolvePublishedAt(cfg.publishedAt)
	if err != nil {
		return nil, err
	}

	withExe := 0
	for _, spec := range cfg.artifacts {
		if spec.exePath != "" {
			withExe++
		}
	}
	switch {
	case withExe > 1:
		return nil, errDeltaTwoExe
	case withExe == 0 && len(cfg.deltas) > 0:
		return nil, errDeltaNoExe
	}

	artifacts := make([]selfupdate.Artifact, 0, len(cfg.artifacts))
	for _, spec := range cfg.artifacts {
		a, err := buildArtifact(spec, cfg.baseURL, cfg.version)
		if err != nil {
			return nil, err
		}
		if spec.exePath != "" {
			if a, err = withDeltas(ctx, a, spec, cfg.deltas, cfg.baseURL, cfg.version); err != nil {
				return nil, err
			}
		}
		artifacts = append(artifacts, a)
	}

	releases, err := loadReleaseNotes(cfg)
	if err != nil {
		return nil, err
	}

	manifest, err := buildManifest(cfg.version, cfg.notes, publishedAt, releases, artifacts)
	if err != nil {
		return nil, err
	}

	priv, err := decodePrivateKey(getenv(privateKeyEnv))
	if err != nil {
		return nil, err
	}

	signed, err := signManifest(manifest, priv)
	if err != nil {
		return nil, err
	}

	if err := os.MkdirAll(filepath.Dir(cfg.out), 0o755); err != nil {
		return nil, fmt.Errorf("signrelease: create output directory for %q: %w", cfg.out, err)
	}
	if err := storage.WriteAtomicInExistingDir(cfg.out, signed); err != nil {
		return nil, fmt.Errorf("signrelease: write %q: %w", cfg.out, err)
	}
	return signed, nil
}

func main() {
	//nolint:forbidigo // main of a standalone cmd: the one place invariant 20 allows a root context
	if _, err := run(context.Background(), os.Args[1:], os.Stderr, os.Getenv); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1) //nolint:forbidigo // forbidigo's own rule is "exit only from main"; this is func main of a standalone cmd, the same place root main.go is exempted for
	}
}
