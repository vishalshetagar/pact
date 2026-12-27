//go:build !windows

package transport

import (
	"context"
	"net"
	"os"
	"path/filepath"

	"github.com/vishalshetagar/pact/internal/project"
)

func ListenLocal() (net.Listener, error) {
	path := filepath.Join(os.TempDir(), "pact-"+project.NewID()+".sock")
	l, e := net.Listen("unix", path)
	if e != nil {
		return nil, e
	}
	if e = os.Chmod(path, 0600); e != nil {
		l.Close()
		return nil, e
	}
	return l, nil
}

func DialLocal(ctx context.Context, addr string) (net.Conn, error) {
	return (&net.Dialer{}).DialContext(ctx, "unix", addr)
}
