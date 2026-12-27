package distribution

import (
	"crypto/ed25519"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestSignedUpdatesFailClosed(t *testing.T) {
	for _, problem := range []string{"unsigned", "bad signature", "altered manifest", "stale version", "different digest", "duplicate", "duplicate manifest", "wrong platform"} {
		t.Run(problem, func(t *testing.T) {
			body := []byte("installer")
			dest := filepath.Join(t.TempDir(), "pact")
			if err := os.WriteFile(dest, []byte("working"), 0700); err != nil {
				t.Fatal(err)
			}
			for _, check := range []bool{true, false} {
				calls := 0
				u := signedGitHub(t, artifact(body), body, &calls, problem)
				if _, err := u.run(t.Context(), "v1.0.0", dest, check); err == nil {
					t.Fatal("accepted untrusted release")
				}
				if calls > 3 {
					t.Fatal("downloaded installer before verification")
				}
				if got, err := os.ReadFile(dest); err != nil || string(got) != "working" {
					t.Fatal("existing installation changed")
				}
			}
		})
	}
}

func TestVerifyOffline(t *testing.T) {
	dir := t.TempDir()
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	write := func(name string, data []byte) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	body := []byte("installer")
	sums := fmt.Appendf(nil, "# pact release v1.0.1\n%x  pact-test\n", sha256.Sum256(body))
	write(sumsName, sums)
	write(sigName, ed25519.Sign(priv, sums))
	write("pact-test", body)
	path := filepath.Join(dir, "pact-test")
	if tag, err := verifyFile(pub, path); err != nil || tag != "v1.0.1" {
		t.Fatalf("%s %v", tag, err)
	}
	if _, err := releaseKey(); err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyFile(path); err == nil {
		t.Fatal("non-release signing key accepted")
	}
	write("pact-test", []byte("changed"))
	if _, err := verifyFile(pub, path); err == nil {
		t.Fatal("accepted altered file")
	}
}
