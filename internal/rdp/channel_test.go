package rdp

import (
	"bytes"
	"crypto/tls"
	"encoding/binary"
	"testing"
)

func channelPacket(total uint32, flags uint32, data []byte) []byte {
	b := binary.LittleEndian.AppendUint32(nil, total)
	b = binary.LittleEndian.AppendUint32(b, flags)
	return append(b, data...)
}

func TestVirtualChannelRespectsNegotiatedMCSBudget(t *testing.T) {
	data := bytes.Repeat([]byte{0x55}, 1600)
	tr := scriptedTransport(t, func(conn *tls.Conn) error {
		reader := &packetReader{r: conn}
		channel := staticChannel{limit: 1600}
		for range 2 {
			p, err := peerReadData(reader)
			if err != nil {
				return err
			}
			if len(p.payload) > 1048 || p.channel != 1004 {
				t.Error("exceeded the negotiated MCS budget")
			}
			message, ready, err := channel.accept(p.payload)
			if err != nil {
				return err
			}
			if ready && !bytes.Equal(message, data) {
				t.Error("incorrect reassembled channel message")
			}
		}
		if channel.active {
			t.Error("channel message was not completed")
		}
		return nil
	})
	channels := mcsChannels{user: 1007, io: 1003, drdynvc: 1004, maxPDU: 1056}
	if err := tr.writeVirtualChannel(channels, 1004, data); err != nil {
		t.Fatal(err)
	}
	if err := tr.writeData(channels, 1003, make([]byte, 1056)); err == nil {
		t.Fatal("sent an oversized unfragmented MCS message")
	}
}

func TestStaticChannelReassemblyAndSuspension(t *testing.T) {
	c := staticChannel{limit: 1600}
	for _, flags := range []uint32{0x20, 0x40} {
		if _, ready, err := c.accept(channelPacket(0, flags, nil)); err != nil || ready || c.suspended != (flags == 0x20) {
			t.Fatalf("channel flow flags %#x: %v", flags, err)
		}
	}
	for _, chunks := range [][]struct {
		flags uint32
		data  string
	}{
		{{3, "abcdef"}}, {{1, "a"}, {0, "bc"}, {2, "def"}},
	} {
		for i, p := range chunks {
			got, ready, err := c.accept(channelPacket(6, p.flags|0x90, []byte(p.data)))
			if err != nil || ready != (i == len(chunks)-1) || ready && string(got) != "abcdef" {
				t.Fatalf("channel message: %q %v %v", got, ready, err)
			}
		}
	}
	first, last := channelPacket(6, 1, []byte("abc")), channelPacket(6, 2, []byte("def"))
	allocs := testing.AllocsPerRun(100, func() {
		if _, _, err := c.accept(first); err != nil {
			panic(err)
		}
		if _, _, err := c.accept(last); err != nil {
			panic(err)
		}
	})
	if allocs != 0 {
		t.Fatalf("static reassembly: %g allocs/op", allocs)
	}
}

func TestStaticChannelMalformedSequences(t *testing.T) {
	for _, packets := range [][][]byte{
		{{}}, {channelPacket(1601, 3, make([]byte, 1601))}, {channelPacket(1, 3, nil)},
		{channelPacket(6, 0, []byte("a"))}, {channelPacket(6, 2, []byte("a"))},
		{channelPacket(6, 1, []byte("a")), channelPacket(6, 1, []byte("b"))},
		{channelPacket(6, 1, []byte("a")), channelPacket(5, 2, []byte("bcdef"))},
		{channelPacket(6, 1, []byte("a")), channelPacket(6, 2, []byte("b"))},
		{channelPacket(6, 1, []byte("a")), channelPacket(6, 0, []byte("bcdef"))},
		{channelPacket(1, 0x23, []byte("a"))}, {channelPacket(0, 0x60, nil)}, {channelPacket(1, 0x200003, []byte("a"))},
	} {
		c := staticChannel{limit: 1600}
		var err error
		for _, p := range packets {
			if _, _, err = c.accept(p); err != nil {
				break
			}
		}
		if err == nil {
			t.Fatal("accepted malformed static channel sequence")
		}
	}
}

func FuzzStaticChannel(f *testing.F) {
	f.Add(channelPacket(4, 3, []byte{0x50, 0, 2, 0}))
	f.Add(channelPacket(6, 2, []byte("bcdef")))
	f.Fuzz(func(t *testing.T, packet []byte) {
		c := staticChannel{limit: 1600}
		c.accept(packet)
		c = staticChannel{limit: 1600}
		c.accept(channelPacket(6, 1, []byte("a")))
		c.accept(packet)
	})
}

func BenchmarkStaticChannelReassembly(b *testing.B) {
	c := staticChannel{limit: 1600}
	first := channelPacket(1600, 1, bytes.Repeat([]byte{0x55}, 800))
	last := channelPacket(1600, 2, bytes.Repeat([]byte{0xaa}, 800))
	c.accept(first)
	c.accept(last)
	b.ReportAllocs()
	b.SetBytes(1600)
	for b.Loop() {
		if _, _, err := c.accept(first); err != nil {
			b.Fatal(err)
		}
		if _, _, err := c.accept(last); err != nil {
			b.Fatal(err)
		}
	}
}
