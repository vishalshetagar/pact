package distribution

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func fakeGitHub(t *testing.T, rel release, body []byte, calls *int) updater {
	t.Helper()
	return signedGitHub(t, rel, body, calls, "")
}

func signedGitHub(t *testing.T, rel release, body []byte, calls *int, problem string) updater {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	tag := rel.Tag
	if problem == "stale version" {
		tag = "v1.0.1"
	}
	name := AssetName(runtime.GOOS, runtime.GOARCH)
	if problem == "wrong platform" {
		name = "other"
	}
	sum := sha256.Sum256(body)
	if len(rel.Assets) > 0 && problem != "different digest" {
		decoded, err := hex.DecodeString(strings.TrimPrefix(rel.Assets[0].Digest, "sha256:"))
		if err == nil {
			copy(sum[:], decoded)
		}
	}
	if problem == "different digest" {
		sum[0] ^= 1
	}
	sums := fmt.Appendf(nil, "# pact release %s\n%x  %s\n", tag, sum, name)
	if problem == "duplicate" {
		sums = fmt.Appendf(sums, "%x  %s\n", sum, name)
	}
	sig := ed25519.Sign(priv, sums)
	if problem == "bad signature" {
		sig[0] ^= 1
	}
	if problem == "altered manifest" {
		sums[0] ^= 1
	}
	rel.Assets = append(rel.Assets, asset{ID: 13, Name: sumsName, Size: int64(len(sums))})
	if problem != "unsigned" {
		rel.Assets = append(rel.Assets, asset{ID: 14, Name: sigName, Size: int64(len(sig))})
	}
	if problem == "duplicate manifest" {
		rel.Assets = append(rel.Assets, rel.Assets[1])
	}
	return updater{key: pub, token: "fixture", client: &http.Client{CheckRedirect: redirects, Transport: roundTrip(func(req *http.Request) (*http.Response, error) {
		(*calls)++
		if req.Header.Get("Authorization") != "Bearer fixture" {
			t.Fatal("missing authentication")
		}
		var data []byte
		switch req.URL.String() {
		case apiRoot + "latest":
			data, _ = json.Marshal(rel)
		case apiRoot + "assets/13":
			data = sums
		case apiRoot + "assets/14":
			data = sig
		case apiRoot + "assets/12":
			if req.Header.Get("Accept") != "application/octet-stream" {
				t.Fatal("asset not requested as binary")
			}
			data = body
		default:
			t.Fatalf("unexpected URL %s", req.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(data)), Header: http.Header{}}, nil
	})}}
}

func artifact(data []byte) release {
	return release{Tag: "v1.10.0", Assets: []asset{{ID: 12, Name: AssetName(runtime.GOOS, runtime.GOARCH), Size: int64(len(data)), Digest: fmt.Sprintf("sha256:%x", sha256.Sum256(data))}}}
}

func TestCheckAndDowngrade(t *testing.T) {
	for _, tc := range []struct {
		current, summary string
		check            bool
	}{
		{"v1.9.0", "available", true},
		{"v1.10.0", "up to date", false},
		{"v2.0.0", "up to date", false},
	} {
		calls := 0
		u := fakeGitHub(t, artifact([]byte("body")), nil, &calls)
		msg, err := u.run(t.Context(), tc.current, "", tc.check)
		wantCalls := 1
		if tc.check {
			wantCalls = 3
		}
		if err != nil || calls != wantCalls || !strings.Contains(msg, tc.summary) {
			t.Fatalf("%q requests=%d err=%v", msg, calls, err)
		}
	}
}

func TestRejectDamagedOrMissingUpdate(t *testing.T) {
	dest := filepath.Join(t.TempDir(), "pact")
	if err := os.WriteFile(dest, []byte("original"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"bad digest", "truncated", "missing platform", "draft", "prerelease", "missing digest", "wrong content"} {
		t.Run(kind, func(t *testing.T) {
			data := []byte("invalid")
			rel := artifact(data)
			switch kind {
			case "bad digest":
				data[0] = 'X'
			case "truncated":
				data = data[:4]
			case "missing platform":
				rel.Assets = nil
			case "draft":
				rel.Draft = true
			case "prerelease":
				rel.Prerelease = true
			case "missing digest":
				rel.Assets[0].Digest = ""
			}
			calls := 0
			u := fakeGitHub(t, rel, data, &calls)
			if _, err := u.run(t.Context(), "v1.0.0", dest, false); err == nil {
				t.Fatal("unsafe update accepted")
			}
			got, err := os.ReadFile(dest)
			if err != nil || string(got) != "original" {
				t.Fatal("original binary modified")
			}
		})
	}
}

func TestRedirectDropsCredentials(t *testing.T) {
	r, _ := http.NewRequestWithContext(context.Background(), "GET", "https://assets.example.com/pact", nil)
	r.Header.Set("Authorization", "Bearer fixture")
	if err := redirects(r, nil); err != nil || r.Header.Get("Authorization") != "" {
		t.Fatal("token forwarded to asset host")
	}
	r.URL.Scheme = "http"
	if redirects(r, nil) == nil {
		t.Fatal("unencrypted redirect accepted")
	}
}

func TestInstallAndUpdateExecutable(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a local CLI")
	}
	dir := t.TempDir()
	exe := filepath.Join(dir, "pact")
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	cmd := exec.CommandContext(t.Context(), "go", "build", "-o", exe, "../../cmd/pact")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build: %v %s", err, out)
	}
	data, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(dir, "bin", filepath.Base(exe))
	if err = replace(dest, bytes.NewReader(data)); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		var buf bytes.Buffer
		gz := gzip.NewWriter(&buf)
		tw := tar.NewWriter(gz)
		if err := tw.WriteHeader(&tar.Header{Name: "pact/pact", Mode: 0755, Size: int64(len(data))}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(data); err != nil {
			t.Fatal(err)
		}
		if err := tw.Close(); err != nil {
			t.Fatal(err)
		}
		if err := gz.Close(); err != nil {
			t.Fatal(err)
		}
		data = buf.Bytes()
	}
	calls := 0
	u := fakeGitHub(t, artifact(data), data, &calls)
	if _, err := u.run(t.Context(), "v1.0.0", dest, false); err != nil {
		t.Fatal(err)
	}
	if calls != 4 {
		t.Fatalf("%d downloads", calls)
	}
	out, err := exec.CommandContext(t.Context(), dest, "--help").CombinedOutput()
	if err != nil || !bytes.Contains(out, []byte("update")) {
		t.Fatalf("updated executable: %v %s", err, out)
	}
}
