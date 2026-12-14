package session

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"image"
	"io"
	"net"
	"testing"
	"time"

	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/pkg/protocol/rfb"
)

func TestSessionWithoutUI(t *testing.T) {
	clearSessionEnvironment(t)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	result := make(chan error, 1)
	go func() {
		connection, err := listener.Accept()
		if err != nil {
			result <- err
			return
		}
		defer connection.Close()
		connection.SetDeadline(time.Now().Add(5 * time.Second))
		result <- serveSession(connection)
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	client, err := Dial(ctx, connection.Profile{Host: listener.Addr().String(), Proto: connection.ProtocolVNC, Quality: connection.QualityClear}, "", Callbacks{})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	if client.Name != "backend-test" || client.Input.SmoothScroll() {
		t.Fatal("session metadata changed")
	}
	if client.ReceivedBytes() <= 0 {
		t.Fatal("session did not expose received RFB traffic")
	}
	client.Input.Keys([]rfb.Key{{Keysym: 'a', Down: true}, {Keysym: 'a'}})
	client.Input.Pointer(rfb.ButtonLeft, image.Pt(1, 1), false)
	client.Input.CutText("synthetic")
	select {
	case err := <-result:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal("session input did not reach the server")
	}
}

func serveSession(connection net.Conn) error {
	read := func(size int) ([]byte, error) {
		data := make([]byte, size)
		_, err := io.ReadFull(connection, data)
		return data, err
	}
	if _, err := io.WriteString(connection, "RFB 003.008\n"); err != nil {
		return err
	}
	if _, err := read(12); err != nil {
		return err
	}
	if _, err := connection.Write([]byte{1, 1}); err != nil {
		return err
	}
	if _, err := read(1); err != nil {
		return err
	}
	if _, err := connection.Write([]byte{0, 0, 0, 0}); err != nil {
		return err
	}
	if _, err := read(1); err != nil {
		return err
	}
	initial := make([]byte, 24)
	binary.BigEndian.PutUint16(initial, 2)
	binary.BigEndian.PutUint16(initial[2:], 2)
	copy(initial[4:], []byte{32, 24, 0, 1, 0, 255, 0, 255, 0, 255, 0, 8, 16, 0, 0, 0})
	binary.BigEndian.PutUint32(initial[20:], uint32(len("backend-test")))
	if _, err := connection.Write(append(initial, "backend-test"...)); err != nil {
		return err
	}
	if _, err := read(20); err != nil {
		return err
	}
	encodings, err := read(4)
	if err != nil {
		return err
	}
	if _, err := read(4 * int(binary.BigEndian.Uint16(encodings[2:]))); err != nil {
		return err
	}
	want := []byte{4, 1, 0, 0, 0, 0, 0, 'a', 4, 0, 0, 0, 0, 0, 0, 'a', 5, rfb.ButtonLeft, 0, 1, 0, 1, 6, 0, 0, 0, 0, 0, 0, 9}
	want = append(want, "synthetic"...)
	got, err := read(len(want))
	if err != nil {
		return err
	}
	if !bytes.Equal(got, want) {
		return fmt.Errorf("backend input changed: %x", got)
	}
	return nil
}
