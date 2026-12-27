package distribution

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"golang.org/x/mod/semver"

	"github.com/vishalshetagar/pact/internal/buildinfo"
)

const apiRoot = "https://api.github.com/repos/vishalshetagar/pact/releases/"
const maxAsset = 140 << 20

type asset struct {
	ID     int64
	Name   string
	Size   int64
	Digest string
}
type release struct {
	Tag               string `json:"tag_name"`
	Draft, Prerelease bool
	Assets            []asset
}
type updater struct {
	key    ed25519.PublicKey
	client *http.Client
	token  string
}

func token(ctx context.Context) string {
	for _, key := range []string{"GH_TOKEN", "GITHUB_TOKEN"} {
		if value := strings.TrimSpace(os.Getenv(key)); value != "" {
			return value
		}
	}
	// An existing GitHub CLI login is optional for public release downloads.
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "gh", "auth", "token", "--hostname", "github.com")
	cmd.Dir = os.TempDir()
	if out, err := cmd.Output(); err == nil {
		return strings.TrimSpace(string(out))
	}
	return ""
}

func redirects(req *http.Request, via []*http.Request) error {
	req.Header.Del("Authorization")
	if len(via) > 5 || req.URL.Scheme != "https" || req.URL.User != nil {
		return errors.New("invalid GitHub release redirect")
	}
	return nil
}

func (u updater) get(ctx context.Context, route, accept string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", apiRoot+route, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", accept)
	req.Header.Set("User-Agent", "pact/"+buildinfo.Version)
	if u.token != "" {
		req.Header.Set("Authorization", "Bearer "+u.token)
	}
	resp, err := u.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		// A redirected asset URL can include a short-lived access signature.
		return nil, errors.New("could not reach the GitHub release service")
	}
	if resp.StatusCode == http.StatusOK {
		return resp.Body, nil
	}
	resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusUnauthorized:
		return nil, errors.New("GitHub rejected the configured credentials. Refresh or remove them to access public releases")
	case http.StatusForbidden, http.StatusTooManyRequests:
		return nil, fmt.Errorf("GitHub returned %d. Check API rate limits and try again later", resp.StatusCode)
	case http.StatusNotFound:
		return nil, errors.New("GitHub could not find the requested release or asset")
	default:
		return nil, fmt.Errorf("GitHub release request returned HTTP %d", resp.StatusCode)
	}
}

func (u updater) latest(ctx context.Context) (release, error) {
	var rel release
	resp, err := u.get(ctx, "latest", "application/vnd.github+json")
	if err != nil {
		return rel, err
	}
	defer resp.Close()
	if err = json.NewDecoder(io.LimitReader(resp, 2<<20)).Decode(&rel); err != nil {
		return rel, err
	}
	if rel.Draft || rel.Prerelease || !semver.IsValid(rel.Tag) || semver.Canonical(rel.Tag) != rel.Tag || semver.Prerelease(rel.Tag) != "" {
		return rel, errors.New("invalid stable release from GitHub")
	}
	return rel, nil
}

// Read only the platform asset's immutable ID from the fixed repository API.
// Check the complete download against GitHub's SHA-256 before unpacking.
func (u updater) download(ctx context.Context, a asset) (*os.File, error) {
	if a.ID <= 0 || a.Size <= 0 || a.Size > maxAsset || !strings.HasPrefix(a.Digest, "sha256:") || len(a.Digest) != 71 {
		return nil, errors.New("missing or invalid release digest or size")
	}
	resp, err := u.get(ctx, "assets/"+strconv.FormatInt(a.ID, 10), "application/octet-stream")
	if err != nil {
		return nil, err
	}
	defer resp.Close()
	f, err := os.CreateTemp("", "pact-download-*")
	if err != nil {
		return nil, err
	}
	hash := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, hash), io.LimitReader(resp, a.Size+1))
	if err == nil && (n != a.Size || "sha256:"+hex.EncodeToString(hash.Sum(nil)) != a.Digest) {
		err = errors.New("Pact update failed SHA-256 or size verification")
	}
	if err == nil {
		_, err = f.Seek(0, 0)
	}
	if err != nil {
		f.Close()
		os.Remove(f.Name())
		return nil, err
	}
	return f, nil
}

func unpack(file io.Reader, dest string) error {
	gz, err := gzip.NewReader(file)
	if err != nil {
		return err
	}
	defer gz.Close()
	tr := tar.NewReader(io.LimitReader(gz, maxAsset))
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return errors.New("Pact executable missing from archive")
		}
		if err != nil {
			return err
		}
		// Never use an archive-supplied path as a destination.
		if hdr.Name == "pact/pact" && hdr.Typeflag == tar.TypeReg {
			return replace(dest, tr)
		}
	}
}

func Update(ctx context.Context, check bool) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	key, err := releaseKey()
	if err != nil {
		return "", err
	}
	u := updater{key: key, client: &http.Client{CheckRedirect: redirects}, token: token(ctx)}
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	dest, err := filepath.EvalSymlinks(exe)
	if err != nil {
		return "", err
	}
	return u.run(ctx, "v"+buildinfo.Version, dest, check)
}

func (u updater) run(ctx context.Context, current, dest string, check bool) (string, error) {
	rel, err := u.latest(ctx)
	if err != nil {
		return "", err
	}
	if semver.Compare(rel.Tag, current) <= 0 {
		return "Pact " + current + " is up to date.", nil
	}
	name := AssetName(runtime.GOOS, runtime.GOARCH)
	if name == "" {
		return "", errors.New("no release builds for this platform")
	}
	a, err := u.verifiedAsset(ctx, rel, name)
	if err != nil {
		return "", fmt.Errorf("verify %s: %w", rel.Tag, err)
	}
	if check {
		return "Pact " + rel.Tag + " is available. Run pact update to install it.", nil
	}
	f, err := u.download(ctx, a)
	if err != nil {
		return "", err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if runtime.GOOS == "windows" {
		err = replace(dest, f)
	} else {
		err = unpack(f, dest)
	}
	if err != nil {
		return "", fmt.Errorf("install update: %w", err)
	}
	return "Updated Pact from " + current + " to " + rel.Tag + ". Restart any running workstations to use it.", nil
}
