package ssh

import (
	"bytes"
	"context"
	"fmt"
	"strings"
)

type SessionInfo struct {
	Name, Command, Directory, Title string
	Attached                        bool
}

type sessionInfoBuffer struct{ bytes.Buffer }

func (b *sessionInfoBuffer) Write(p []byte) (int, error) {
	if b.Len()+len(p) > 256*1024 {
		return 0, fmt.Errorf("session list exceeds 256 KiB")
	}
	return b.Buffer.Write(p)
}

func (c *Client) PersistentSessions(ctx context.Context) ([]SessionInfo, error) {
	// Keep channel negotiation off the UI thread and honor cancellation even if
	// the transport is stalled before NewSession returns.
	type result struct {
		items []SessionInfo
		err   error
	}
	done := make(chan result, 1)
	go func() {
		s, err := c.client.NewSession()
		if err != nil {
			done <- result{err: err}
			return
		}
		defer s.Close()
		stop := context.AfterFunc(ctx, func() { s.Close() })
		defer stop()
		if ctx.Err() != nil {
			done <- result{err: ctx.Err()}
			return
		}
		var out sessionInfoBuffer
		s.Stdout = &out
		err = s.Run(tmuxCommand(`tmux list-panes -a -F '#{session_name}	#{pane_current_command}	#{pane_current_path}	#{pane_title}	#{session_attached}	#{window_active}	#{pane_active}'`))
		if err != nil {
			done <- result{err: fmt.Errorf("Could not read remote tmux sessions: %w", err)}
			return
		}
		done <- result{items: parseSessionInfo(out.String())}
	}()
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case r := <-done:
		return r.items, r.err
	}
}

func parseSessionInfo(text string) []SessionInfo {
	var result []SessionInfo
	seen := map[string]bool{}
	for _, line := range strings.Split(text, "\n") {
		fields := strings.Split(line, "\t")
		if len(fields) != 7 || fields[5] != "1" || fields[6] != "1" || ValidateSessionName(fields[0]) != nil || seen[fields[0]] {
			continue
		}
		seen[fields[0]] = true
		result = append(result, SessionInfo{Name: fields[0], Command: fields[1], Directory: fields[2], Title: fields[3], Attached: fields[4] != "0"})
	}
	return result
}
