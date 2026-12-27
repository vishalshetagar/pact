package distribution

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/x509"
	_ "embed"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"golang.org/x/mod/semver"
)

const (
	sumsName    = "SHA256SUMS"
	sigName     = sumsName + ".sig"
	maxManifest = 16 << 10
)

//go:embed pact-release.pem
var releasePEM []byte

// Trust only the key compiled into this version of Pact. The release server
// cannot choose a new verification key by including one in a download.
func releaseKey() (ed25519.PublicKey, error) {
	block, rest := pem.Decode(releasePEM)
	if block == nil || block.Type != "PUBLIC KEY" || len(rest) != 0 {
		return nil, errors.New("invalid embedded release key")
	}
	key, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return nil, err
	}
	pub, ok := key.(ed25519.PublicKey)
	if !ok {
		return nil, errors.New("expected an Ed25519 release key")
	}
	return pub, nil
}

type manifest struct {
	tag    string
	hashes map[string]string
}

func verifyManifest(pub ed25519.PublicKey, data, sig []byte) (manifest, error) {
	var m manifest
	if len(pub) != ed25519.PublicKeySize || len(data) > maxManifest || !ed25519.Verify(pub, data, sig) {
		return m, errors.New("invalid Pact release signature")
	}
	header, body, ok := strings.Cut(string(data), "\n")
	tag, found := strings.CutPrefix(header, "# pact release ")
	if !ok || !found || !semver.IsValid(tag) || semver.Canonical(tag) != tag || semver.Prerelease(tag) != "" {
		return m, errors.New("invalid signed release version")
	}
	m.tag = tag
	m.hashes = make(map[string]string)
	for line := range strings.SplitSeq(strings.TrimSuffix(body, "\n"), "\n") {
		sum, name, ok := strings.Cut(line, "  ")
		if !ok || name == "" || strings.ContainsAny(name, "/\\ \t\r\x00") || m.hashes[name] != "" || len(sum) != sha256.Size*2 {
			return manifest{}, errors.New("invalid or duplicate signed release entry")
		}
		if _, err := hex.DecodeString(sum); err != nil {
			return manifest{}, errors.New("invalid signed SHA-256")
		}
		m.hashes[name] = "sha256:" + sum
	}
	return m, nil
}

func (r release) find(name string) (asset, error) {
	var result asset
	found := false
	for _, a := range r.Assets {
		if a.Name != name {
			continue
		}
		if found {
			return asset{}, fmt.Errorf("duplicate release asset %s", name)
		}
		result = a
		found = true
	}
	if !found || result.ID <= 0 {
		return asset{}, fmt.Errorf("release %s is missing %s", r.Tag, name)
	}
	return result, nil
}

func (u updater) metadata(ctx context.Context, r release, name string, limit int64) ([]byte, error) {
	a, err := r.find(name)
	if err != nil {
		return nil, err
	}
	if a.Size <= 0 || a.Size > limit {
		return nil, fmt.Errorf("invalid %s size", name)
	}
	body, err := u.get(ctx, "assets/"+strconv.FormatInt(a.ID, 10), "application/octet-stream")
	if err != nil {
		return nil, err
	}
	defer body.Close()
	raw, err := io.ReadAll(io.LimitReader(body, a.Size+1))
	if err != nil {
		return nil, err
	}
	if int64(len(raw)) != a.Size {
		return nil, fmt.Errorf("incorrect %s length", name)
	}
	return raw, nil
}

func (u updater) verifiedAsset(ctx context.Context, r release, name string) (asset, error) {
	a, err := r.find(name)
	if err != nil {
		return asset{}, err
	}
	data, err := u.metadata(ctx, r, sumsName, maxManifest)
	if err != nil {
		return asset{}, err
	}
	sig, err := u.metadata(ctx, r, sigName, ed25519.SignatureSize)
	if err != nil {
		return asset{}, err
	}
	m, err := verifyManifest(u.key, data, sig)
	if err != nil {
		return asset{}, err
	}
	if m.tag != r.Tag {
		return asset{}, errors.New("signed version does not match the release tag")
	}
	if expected := m.hashes[name]; expected == "" || expected != a.Digest {
		return asset{}, errors.New("installer does not match the signed release manifest")
	}
	return a, nil
}

func readBounded(path string, limit int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, limit+1))
}

// VerifyFile authenticates a downloaded installer without executing it.
func VerifyFile(path string) (string, error) {
	pub, err := releaseKey()
	if err != nil {
		return "", err
	}
	return verifyFile(pub, path)
}

func verifyFile(pub ed25519.PublicKey, path string) (string, error) {
	dir := filepath.Dir(path)
	data, err := readBounded(filepath.Join(dir, sumsName), maxManifest)
	if err != nil {
		return "", err
	}
	sig, err := readBounded(filepath.Join(dir, sigName), ed25519.SignatureSize)
	if err != nil {
		return "", err
	}
	m, err := verifyManifest(pub, data, sig)
	if err != nil {
		return "", err
	}
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	hash := sha256.New()
	size, err := io.Copy(hash, io.LimitReader(file, maxAsset+1))
	if err != nil {
		return "", err
	}
	if size > maxAsset || size == 0 || m.hashes[filepath.Base(path)] != "sha256:"+hex.EncodeToString(hash.Sum(nil)) {
		return "", errors.New("file does not match the signed release manifest")
	}
	return m.tag, nil
}
