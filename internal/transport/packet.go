// Package transport implements framed WebSocket messages and local control sockets.
package transport

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"

	"github.com/coder/websocket"

	"github.com/vishalshetagar/pact/internal/project"
)

type Packet struct {
	V       int             `json:"v"`
	ID      string          `json:"id"`
	Kind    string          `json:"kind"`
	Payload json.RawMessage `json:"payload"`
	Error   string          `json:"error,omitempty"`
}

const ChunkSize = 128 << 10

type manifest struct {
	Bytes int
	Hash  [32]byte
}

func SendPacket(ctx context.Context, conn *websocket.Conn, p Packet) error {
	b, e := json.Marshal(p)
	if e != nil {
		return e
	}
	if len(b) > project.MaxBytes*3 {
		return errors.New("transfer too large")
	}
	m, _ := json.Marshal(manifest{len(b), sha256.Sum256(b)})
	if e = SendBytes(ctx, conn, m); e != nil {
		return e
	}
	for len(b) > 0 {
		n := min(ChunkSize, len(b))
		if e = SendBytes(ctx, conn, b[:n]); e != nil {
			return e
		}
		b = b[n:]
	}
	return nil
}

func ReadPacket(ctx context.Context, conn *websocket.Conn) (Packet, error) {
	var m manifest
	var p Packet
	b, e := RecvBytes(ctx, conn)
	if e != nil {
		return p, e
	}
	if len(b) > 512 || json.Unmarshal(b, &m) != nil || m.Bytes <= 0 || m.Bytes > 3*project.MaxBytes {
		return p, errors.New("invalid transfer header")
	}
	data := make([]byte, 0, min(m.Bytes, ChunkSize))
	for len(data) < m.Bytes {
		chunk, e := RecvBytes(ctx, conn)
		if e != nil {
			return p, e
		}
		if len(chunk) != min(ChunkSize, m.Bytes-len(data)) {
			return p, errors.New("bad chunk length")
		}
		data = append(data, chunk...)
	}
	if sha256.Sum256(data) != m.Hash || json.Unmarshal(data, &p) != nil || p.V != 2 || len(p.ID) != 24 {
		return p, errors.New("invalid packet")
	}
	return p, nil
}

func SendBytes(ctx context.Context, c *websocket.Conn, b []byte) error {
	return c.Write(ctx, websocket.MessageBinary, b)
}

func RecvBytes(ctx context.Context, c *websocket.Conn) ([]byte, error) {
	typ, b, e := c.Read(ctx)
	if e != nil {
		return nil, e
	}
	if typ != websocket.MessageBinary {
		return nil, errors.New("invalid frame")
	}
	return b, nil
}
