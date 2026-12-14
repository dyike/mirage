package ssh

import (
	"bytes"
	"context"
	"fmt"
	"sync"
)

type SessionInfo struct {
	Name, Command, Directory, Title string
	Attached                        bool
}

type sessionInfoBuffer struct {
	buffer bytes.Buffer
	mu     sync.Mutex
}

func (b *sessionInfoBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.buffer.Len()+len(p) > 256*1024 {
		return 0, fmt.Errorf("session list exceeds 256 KiB")
	}
	return b.buffer.Write(p)
}

func (c *Client) PersistentSessions(ctx context.Context) ([]SessionInfo, error) {
	return c.agentSessions(ctx)
}

func (b *sessionInfoBuffer) Bytes() []byte {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]byte(nil), b.buffer.Bytes()...)
}
func (b *sessionInfoBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buffer.String()
}
