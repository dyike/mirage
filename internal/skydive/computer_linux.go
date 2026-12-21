//go:build !android

package skydive

import (
	"context"
	"encoding/binary"
	"errors"
	"image"
	"time"

	"github.com/dyike/mirage/internal/inputtrace"
)

type controlStream struct {
	live     *liveScreen
	mac      bool
	typed    chan string
	capture  func() image.Image
	crop     image.Rectangle
	results  chan []byte
	last     uint64
	count    int
	cancel   context.CancelFunc
	previous chan observation
}

func (c *controlStream) stop() {
	if c != nil && c.cancel != nil {
		c.cancel()
		c.cancel = nil
	}
}

func (c *controlStream) dispatch(ctx context.Context, data string, state State, notify func(State)) error {
	if c == nil || state.Question == "" || state.Status != "Thinking…" || state.Answer != "" {
		return errors.New("意外的 Computer Use 操作")
	}
	step, cmd, err := decodeStep(data, c.crop)
	if err != nil {
		return err
	}
	if step.ID <= c.last || (c.count == 0) != (cmd.Kind == "observe") || c.count >= 11 {
		return errors.New("Computer Use 步骤已过期")
	}
	var prev observation
	if c.count > 0 {
		select {
		case prev = <-c.previous:
			step.Before = prev.frame
		default:
			return errors.New("上一步尚未完成")
		}
	}
	c.last = step.ID
	c.count++
	action, stop := context.WithCancel(ctx)
	c.stop()
	c.cancel = stop
	step.Context = action
	state.Command, state.Step = cmd, step
	state.Status = "Working…"
	inputtrace.Skydive("computer.step id=%d action=%s keys=%s frame=%v end=%v delta=%v wait_ms=%d", step.ID, cmd.Kind, cmd.Chord, step.Target, cmd.End, cmd.Delta, cmd.Wait.Milliseconds())
	rejected := c.mac && !prev.permits(cmd)
	if rejected {
		inputtrace.Skydive("computer.rejected id=%d reason=unverified_focus", step.ID)
		step.Complete <- true
	} else {
		notify(state)
	}
	next := make(chan observation, 1)
	c.previous = next
	go func() {
		select {
		case <-action.Done():
			return
		case ok := <-step.Complete:
			if ok && !rejected && cmd.Kind != "observe" {
				delay := 220 * time.Millisecond
				if cmd.Kind == "wait" {
					delay = cmd.Wait
				} else if cmd.Chord == "enter" {
					delay = 600 * time.Millisecond
				}
				select {
				case <-action.Done():
					return
				case <-time.After(delay):
				}
			}
			reply := binary.BigEndian.AppendUint64([]byte{6}, step.ID)
			if ok {
				var snapshot image.Image
				var frame []byte
				if c.live != nil {
					snapshot = c.live.mark(action, step.ID)
				} else {
					snapshot = c.capture()
					frame, _ = encodeFrame(snapshot)
					if len(frame) == 0 || len(frame)+9 > 4<<20 {
						snapshot = nil
					}
				}
				if snapshot != nil {
					obs := observation{frame: snapshot}
					var flags byte
					if c.mac {
						actual := cmd
						if rejected {
							actual = &Command{Kind: "wait"}
						}
						obs = prev.inspect(action, snapshot, actual)
						if obs.browser {
							flags |= 1
						}
						if rejected {
							obs.blocked = true
							flags |= 2
						}
					}
					if c.live != nil {
						reply[0] = 10
						reply = append(reply, flags)
					} else {
						if c.mac {
							reply[0] = 8
							reply = append(reply, flags)
						}
						reply = append(reply, frame[1:]...)
					}
					next <- obs
				}
			}
			inputtrace.Skydive("computer.result id=%d ok=%t rejected=%t live=%t", step.ID, !rejected && len(reply) > 9, rejected, c.live != nil)
			select {
			case c.results <- reply:
			case <-action.Done():
			}
		}
	}()
	return nil
}
