package server

import (
	"golang.org/x/sys/unix"
	"net"
	"syscall"
	"time"
)

// Keep the kernel from hiding seconds of obsolete video behind successful TLS
// writes. TCP_INFO reads are advisory; unsupported listeners still work.
func videoTransport(conn net.Conn) func() time.Duration {
	tcp, ok := conn.(*net.TCPConn)
	if !ok {
		return func() time.Duration { return 0 }
	}
	_ = tcp.SetWriteBuffer(64 << 10)
	raw, err := tcp.SyscallConn()
	if err != nil {
		return func() time.Duration { return 0 }
	}
	_ = raw.Control(func(fd uintptr) { _ = unix.SetsockoptInt(int(fd), unix.IPPROTO_TCP, unix.TCP_NOTSENT_LOWAT, 16<<10) })
	return func() time.Duration { return queuedVideoDuration(raw) }
}
func queuedVideoDuration(raw syscall.RawConn) time.Duration {
	var delay time.Duration
	_ = raw.Control(func(fd uintptr) {
		info, err := unix.GetsockoptTCPInfo(int(fd), unix.IPPROTO_TCP, unix.TCP_INFO)
		if err != nil || info.Notsent_bytes == 0 {
			return
		}
		if info.Delivery_rate == 0 {
			delay = 250 * time.Millisecond
			return
		}
		delay = time.Duration(float64(info.Notsent_bytes) / float64(info.Delivery_rate) * float64(time.Second))
	})
	return delay
}
