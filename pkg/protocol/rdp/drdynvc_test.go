package rdp

import (
	"bytes"
	"errors"
	"sync"
	"testing"
)

func openTestGFX(d *dvcManager, id uint32) error {
	if _, err := d.accept(unhex("50000300a803cc0c92245555")); err != nil {
		return err
	}
	b := appendDVCInteger([]byte{0x10 | dvcIntegerWidth(id)}, id, dvcIntegerWidth(id))
	b = append(b, gfxChannelName...)
	_, err := d.accept(append(b, 0))
	return err
}

func TestDVCCapabilitiesCreateCloseGolden(t *testing.T) {
	for _, pair := range []struct{ req, response string }{
		{"50000100", "50000100"}, {"50000200a803cc0c92245555", "50000200"}, {"50000300a803cc0c92245555", "50000200"},
	} {
		d := dvcManager{limit: 1 << 20}
		event, err := d.accept(unhex(pair.req))
		if err != nil || event.kind != dvcCapabilities || !bytes.Equal(event.response, unhex(pair.response)) {
			t.Fatalf("caps: %+v %v", event, err)
		}
		if _, err := d.accept(unhex(pair.req)); err == nil {
			t.Fatal("accepted duplicate capabilities")
		}
	}
	d := dvcManager{limit: 1 << 20}
	d.accept(unhex("50000100"))
	create := append(unhex("1001"), []byte(gfxChannelName+"\x00")...)
	event, err := d.accept(create)
	if err != nil || event.kind != dvcOpened || event.id != 1 || !bytes.Equal(event.response, unhex("100100000000")) {
		t.Fatalf("create: %+v %v", event, err)
	}
	if _, err := d.accept(create); err == nil {
		t.Fatal("duplicate active channel ID accepted")
	}
	// Refuse unsupported listeners while preserving the existing GFX channel.
	event, err = d.accept([]byte{0x10, 2, 'x', 0})
	if err != nil || event.kind != 0 || !bytes.Equal(event.response, unhex("100202400080")) || !d.open || d.id != 1 {
		t.Fatalf("unsupported listener: %+v, %v", event, err)
	}
	event, err = d.accept(unhex("4001"))
	if err != nil || event.kind != dvcClosed || !bytes.Equal(event.response, unhex("4001")) || d.open {
		t.Fatalf("close: %+v %v", event, err)
	}
	if _, err := d.accept(create); err != nil {
		t.Fatal("closed ID must be reusable", err)
	}
}

func TestDVCDataReassemblyAllIDWidths(t *testing.T) {
	for _, id := range []uint32{0, 0xff, 0x100, 0xffff, 0x10000, 0xffffffff} {
		for _, n := range []int{0, 1, 1590, 1591, 3000, 65536} {
			d := dvcManager{limit: 128 << 10}
			if err := openTestGFX(&d, id); err != nil {
				t.Fatal(err)
			}
			var sender dvcSender
			data := bytes.Repeat([]byte{0x35}, n)
			calls, messages := 0, 0
			err := sender.send(id, data, func(packet []byte) error {
				calls++
				if len(packet) > 1600 || calls == 1 && n > 1590 && packet[0]>>4 != 2 {
					t.Fatal("bad DVC fragmentation")
				}
				event, err := d.accept(packet)
				if event.kind == dvcMessage {
					messages++
					if !bytes.Equal(event.data, data) {
						t.Fatal("incorrect reassembled data")
					}
				}
				return err
			})
			if err != nil || messages != 1 {
				t.Fatalf("id=%#x size=%d messages=%d: %v", id, n, messages, err)
			}
		}
	}
}

func TestDVCRejectsMalformedAndUnnegotiatedMessages(t *testing.T) {
	for _, packets := range [][][]byte{
		{nil}, {unhex("50000400")}, {unhex("50000300")}, {unhex("51000100")}, {unhex("3001aa")},
		{unhex("50000100"), unhex("1300")}, {unhex("50000100"), []byte{0x10, 1, 'x'}},
	} {
		d := dvcManager{limit: 100}
		var err error
		for _, p := range packets {
			if _, err = d.accept(p); err != nil {
				break
			}
		}
		if err == nil {
			t.Fatal("accepted malformed DVC setup")
		}
	}
	for _, packets := range [][]string{
		{"3002aa"}, {"600101aa"}, {"7001aa"}, {"200100"}, {"2c0100"}, {"200165aa"},
		{"200103aabbccdd"}, {"200103aa", "200103bb"}, {"200103aa", "3001bbccdd"},
		{"400100"}, {"8001"},
	} {
		d := dvcManager{limit: 100}
		if err := openTestGFX(&d, 1); err != nil {
			t.Fatal(err)
		}
		var err error
		for _, p := range packets {
			if _, err = d.accept(unhex(p)); err != nil {
				break
			}
		}
		if err == nil {
			t.Fatalf("accepted malformed DVC data %v", packets)
		}
	}
	var sender dvcSender
	want := errors.New("write failed")
	calls := 0
	if err := sender.send(1, make([]byte, 3000), func([]byte) error { calls++; return want }); !errors.Is(err, want) || calls != 1 {
		t.Fatal("continued sending after a failed fragment")
	}
}

func TestDVCConcurrentSendersNeverInterleaveMessages(t *testing.T) {
	var sender dvcSender
	d := dvcManager{limit: 4096}
	if err := openTestGFX(&d, 1); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	messages := 0
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(v byte) {
			defer wg.Done()
			data := bytes.Repeat([]byte{v}, 3000)
			if err := sender.send(1, data, func(p []byte) error {
				event, err := d.accept(p)
				if event.kind == dvcMessage {
					messages++
					if !bytes.Equal(event.data, data) {
						t.Error("fragments from concurrent messages interleaved")
					}
				}
				return err
			}); err != nil {
				t.Error(err)
			}
		}(byte(i))
	}
	wg.Wait()
	if messages != 8 {
		t.Fatalf("messages=%d", messages)
	}
}

func FuzzDVC(f *testing.F) {
	f.Add(unhex("50000300a803cc0c92245555"))
	f.Add(append([]byte{0x10, 1}, []byte(gfxChannelName+"\x00")...))
	f.Add(unhex("200103aa"))
	f.Fuzz(func(t *testing.T, data []byte) {
		d := dvcManager{limit: 4096}
		d.accept(data)
		d = dvcManager{limit: 4096}
		openTestGFX(&d, 1)
		d.accept(data)
	})
}

func BenchmarkDVCReassembly(b *testing.B) {
	d := dvcManager{limit: 4096}
	if err := openTestGFX(&d, 1); err != nil {
		b.Fatal(err)
	}
	var sender dvcSender
	data := make([]byte, 3000)
	emit := func(packet []byte) error { _, err := d.accept(packet); return err }
	if err := sender.send(1, data, emit); err != nil {
		b.Fatal(err)
	}
	b.SetBytes(int64(len(data)))
	b.ReportAllocs()
	for b.Loop() {
		if err := sender.send(1, data, emit); err != nil {
			b.Fatal(err)
		}
	}
}
