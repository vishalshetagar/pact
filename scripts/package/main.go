// Command package builds the self-installing GitHub release assets.
package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/vishalshetagar/pact/internal/buildinfo"
	"github.com/vishalshetagar/pact/internal/distribution"
)

func main() {
	out := flag.String("out", "bin/release", "release asset directory")
	target := flag.String("target", "", "build only one GOOS/GOARCH for testing")
	flag.Parse()
	if err := build(*out, *target); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func build(out, target string) error {
	if err := os.MkdirAll(out, 0755); err != nil {
		return err
	}
	work, err := os.MkdirTemp("", "pact-build-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	var sums bytes.Buffer
	fmt.Fprintf(&sums, "# pact release v%s\n", buildinfo.Version)
	platforms := []string{"windows/amd64", "darwin/arm64", "darwin/amd64", "linux/amd64", "linux/arm64"}
	if target != "" {
		platforms = []string{target}
	}
	for _, platform := range platforms {
		goos, arch, _ := strings.Cut(platform, "/")
		name := distribution.AssetName(goos, arch)
		if name == "" {
			return fmt.Errorf("unsupported target %q", platform)
		}
		fmt.Println("Building", name)
		exe := filepath.Join(work, name+".bin")
		cmd := exec.Command("go", "build", "-trimpath", "-ldflags=-s -w", "-o", exe, "./cmd/pact")
		cmd.Env = append(os.Environ(), "GOOS="+goos, "GOARCH="+arch, "CGO_ENABLED=0")
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		if err := cmd.Run(); err != nil {
			return err
		}
		if err = writeAsset(filepath.Join(out, name), exe, goos, &sums); err != nil {
			return err
		}
	}
	return os.WriteFile(filepath.Join(out, "SHA256SUMS"), sums.Bytes(), 0644)
}

func writeAsset(dest, exe, goos string, sums io.Writer) error {
	input, err := os.Open(exe)
	if err != nil {
		return err
	}
	defer input.Close()
	info, err := input.Stat()
	if err != nil {
		return err
	}
	f, err := os.Create(dest)
	if err != nil {
		return err
	}
	defer f.Close()
	digest := sha256.New()
	writer := io.MultiWriter(f, digest)
	if goos == "windows" {
		if _, err = io.Copy(writer, input); err != nil {
			return err
		}
	} else {
		gz := gzip.NewWriter(writer)
		tw := tar.NewWriter(gz)
		if err = tw.WriteHeader(&tar.Header{Name: "pact/pact", Mode: 0755, Size: info.Size(), Typeflag: tar.TypeReg}); err != nil {
			return err
		}
		if _, err = io.Copy(tw, input); err != nil {
			return err
		}
		script := "install.sh"
		if goos == "darwin" {
			script = "Install Pact.command"
		}
		body := `#!/bin/sh
set -eu
cd "$(dirname "$0")"
exec ./pact install
`
		if err = tw.WriteHeader(&tar.Header{Name: "pact/" + script, Mode: 0755, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
			return err
		}
		if _, err = io.WriteString(tw, body); err != nil {
			return err
		}
		if err = tw.Close(); err != nil {
			return err
		}
		if err = gz.Close(); err != nil {
			return err
		}
	}
	if err = f.Close(); err != nil {
		return err
	}
	_, err = fmt.Fprintf(sums, "%x  %s\n", digest.Sum(nil), filepath.Base(dest))
	return err
}
