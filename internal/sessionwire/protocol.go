// Package sessionwire defines the versioned, length-bounded session protocol.
// It is carried only over authenticated SSH and a private local Unix socket.
package sessionwire

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
)

const Version = 1
const MaxFrame = 8 << 20
const MaxColumns, MaxRows = 400, 200

// Every packet is a full state or a single action. Input is never automatically
// retried after disconnect: doing so could execute a command twice.
type Message struct {
	Version   int    `json:"v"`
	Type      string `json:"t"`
	Name      string `json:"name,omitempty"`
	Data      []byte `json:"data,omitempty"`
	Columns   int    `json:"cols,omitempty"`
	Rows      int    `json:"rows,omitempty"`
	Title     string `json:"title,omitempty"`
	Directory string `json:"dir,omitempty"`
	Attached  bool   `json:"attached,omitempty"`
	PID       int    `json:"pid,omitempty"`
	Error     string `json:"error,omitempty"`
}

func Write(w io.Writer, m Message) error {
	m.Version = Version
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	if len(b) > MaxFrame {
		return fmt.Errorf("session frame too large")
	}
	var payload bytes.Buffer
	if len(b) > 1024 {
		payload.WriteByte(1)
		z, _ := gzip.NewWriterLevel(&payload, gzip.BestSpeed)
		if _, err = z.Write(b); err != nil {
			return err
		}
		if err = z.Close(); err != nil {
			return err
		}
	} else {
		payload.WriteByte(0)
		payload.Write(b)
	}
	if payload.Len() > MaxFrame {
		return fmt.Errorf("encoded session frame too large")
	}
	var n [4]byte
	binary.BigEndian.PutUint32(n[:], uint32(payload.Len()))
	_, err = io.Copy(w, io.MultiReader(bytes.NewReader(n[:]), &payload))
	return err
}

func Read(r io.Reader) (Message, error) {
	var m Message
	var n [4]byte
	if _, err := io.ReadFull(r, n[:]); err != nil {
		return m, err
	}
	size := binary.BigEndian.Uint32(n[:])
	if size == 0 || size > MaxFrame {
		return m, fmt.Errorf("invalid session frame size: %d", size)
	}
	b := make([]byte, size)
	if _, err := io.ReadFull(r, b); err != nil {
		return m, err
	}
	switch b[0] {
	case 0:
		b = b[1:]
	case 1:
		z, err := gzip.NewReader(bytes.NewReader(b[1:]))
		if err != nil {
			return m, err
		}
		b, err = io.ReadAll(io.LimitReader(z, MaxFrame+1))
		z.Close()
		if err != nil {
			return m, err
		}
		if len(b) > MaxFrame {
			return m, fmt.Errorf("expanded session frame too large")
		}
	default:
		return m, fmt.Errorf("unknown frame encoding")
	}
	if err := json.Unmarshal(b, &m); err != nil {
		return m, err
	}
	if m.Version != Version {
		return m, fmt.Errorf("unsupported session protocol: %d", m.Version)
	}
	return m, nil
}
func ValidSize(cols, rows int) bool {
	return cols > 0 && cols <= MaxColumns && rows > 0 && rows <= MaxRows
}
func ValidName(name string) bool {
	if len(name) == 0 || len(name) > 64 {
		return false
	}
	for _, r := range name {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-' {
			continue
		}
		return false
	}
	return true
}
