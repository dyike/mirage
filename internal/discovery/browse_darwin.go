package discovery

import (
	"context"
	"fmt"
	"math/bits"
	"net"
	"slices"
	"strings"
	"sync"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
	"golang.org/x/sys/unix"

	"github.com/dyike/mirage/internal/connection"
)

const bonjourShared uint32 = 0x4000

var bonjour struct {
	once                                    sync.Once
	err                                     error
	create                                  func(*uintptr) int32
	browse                                  func(*uintptr, uint32, uint32, string, string, uintptr, uintptr) int32
	resolve                                 func(*uintptr, uint32, uint32, string, string, string, uintptr, uintptr) int32
	address                                 func(*uintptr, uint32, uint32, uint32, string, uintptr, uintptr) int32
	process                                 func(uintptr) int32
	fd                                      func(uintptr) int32
	deallocate                              func(uintptr)
	browseReply, resolveReply, addressReply uintptr
	mu                                      sync.Mutex
	next                                    uintptr
	requests                                map[uintptr]*bonjourRequest
}

type bonjourScan struct {
	ref    uintptr
	tokens []uintptr
	found  map[string]Service
	err    error
}

type bonjourRequest struct {
	scan       *bonjourScan
	connection Service
	port       uint16
}

func loadBonjour() error {
	bonjour.once.Do(func() {
		library, err := purego.Dlopen("/usr/lib/libSystem.B.dylib", purego.RTLD_NOW|purego.RTLD_LOCAL)
		if err != nil {
			bonjour.err = err
			return
		}
		purego.RegisterLibFunc(&bonjour.create, library, "DNSServiceCreateConnection")
		purego.RegisterLibFunc(&bonjour.browse, library, "DNSServiceBrowse")
		purego.RegisterLibFunc(&bonjour.resolve, library, "DNSServiceResolve")
		purego.RegisterLibFunc(&bonjour.address, library, "DNSServiceGetAddrInfo")
		purego.RegisterLibFunc(&bonjour.process, library, "DNSServiceProcessResult")
		purego.RegisterLibFunc(&bonjour.fd, library, "DNSServiceRefSockFD")
		purego.RegisterLibFunc(&bonjour.deallocate, library, "DNSServiceRefDeallocate")
		bonjour.requests = map[uintptr]*bonjourRequest{}
		bonjour.browseReply = purego.NewCallback(bonjourBrowsed)
		bonjour.resolveReply = purego.NewCallback(bonjourResolved)
		bonjour.addressReply = purego.NewCallback(bonjourAddressed)
	})
	return bonjour.err
}

func (scan *bonjourScan) token(connection Service, port uint16) uintptr {
	bonjour.mu.Lock()
	defer bonjour.mu.Unlock()
	bonjour.next++
	token := bonjour.next
	bonjour.requests[token] = &bonjourRequest{scan: scan, connection: connection, port: port}
	scan.tokens = append(scan.tokens, token)
	return token
}

func bonjourLookup(token uintptr) *bonjourRequest {
	bonjour.mu.Lock()
	defer bonjour.mu.Unlock()
	return bonjour.requests[token]
}

func bonjourText(pointer *byte) string {
	if pointer == nil {
		return ""
	}
	length := 0
	for length < 4096 && *(*byte)(unsafe.Add(unsafe.Pointer(pointer), length)) != 0 {
		length++
	}
	return string(unsafe.Slice(pointer, length))
}

func bonjourBrowsed(_ uintptr, flags, index uint32, status int32, name, service, domain *byte, token uintptr) {
	request := bonjourLookup(token)
	if request == nil {
		return
	}
	scan := request.scan
	if status != 0 {
		scan.err = fmt.Errorf("Bonjour browse: %d", status)
		return
	}
	if flags&2 == 0 || len(scan.tokens) >= 128 {
		return
	}
	protocol := connection.ProtocolVNC
	if strings.HasPrefix(bonjourText(service), "_rdp.") {
		protocol = connection.ProtocolRDP
	}
	connection := Service{Name: bonjourText(name), Proto: protocol}
	ref := scan.ref
	status = bonjour.resolve(&ref, bonjourShared, index, connection.Name, bonjourText(service), bonjourText(domain), bonjour.resolveReply, scan.token(connection, 0))
	if status != 0 {
		scan.err = fmt.Errorf("Bonjour resolve: %d", status)
	}
}

func bonjourResolved(_ uintptr, _ uint32, index uint32, status int32, _, target *byte, port, _ uint16, _ unsafe.Pointer, token uintptr) {
	request := bonjourLookup(token)
	if request == nil || status != 0 {
		return
	}
	request.port = bits.ReverseBytes16(port)
	ref := request.scan.ref
	status = bonjour.address(&ref, bonjourShared, index, 1, bonjourText(target), bonjour.addressReply, token)
	if status != 0 {
		request.scan.err = fmt.Errorf("Bonjour address: %d", status)
	}
}

func bonjourAddressed(_ uintptr, flags, _ uint32, status int32, _ *byte, address unsafe.Pointer, _ uint32, token uintptr) {
	request := bonjourLookup(token)
	if request == nil || status != 0 || flags&2 == 0 || address == nil {
		return
	}
	sockaddr := (*unix.RawSockaddrInet4)(address)
	if sockaddr.Family != unix.AF_INET {
		return
	}
	connection := request.connection
	connection.Host = net.JoinHostPort(net.IPv4(sockaddr.Addr[0], sockaddr.Addr[1], sockaddr.Addr[2], sockaddr.Addr[3]).String(), fmt.Sprint(request.port))
	request.scan.found[connection.Host] = connection
}

func browseServices(ctx context.Context) ([]Service, error) {
	if err := loadBonjour(); err != nil {
		return nil, err
	}
	scan := &bonjourScan{found: map[string]Service{}}
	if status := bonjour.create(&scan.ref); status != 0 {
		return nil, fmt.Errorf("Bonjour connection: %d", status)
	}
	defer func() {
		bonjour.deallocate(scan.ref)
		bonjour.mu.Lock()
		defer bonjour.mu.Unlock()
		for _, token := range scan.tokens {
			delete(bonjour.requests, token)
		}
	}()
	for _, service := range []string{"_rfb._tcp", "_rdp._tcp"} {
		ref := scan.ref
		if status := bonjour.browse(&ref, bonjourShared, 0, service, "local.", bonjour.browseReply, scan.token(Service{}, 0)); status != 0 {
			return nil, fmt.Errorf("Bonjour start: %d", status)
		}
	}
	descriptors := []unix.PollFd{{Fd: bonjour.fd(scan.ref), Events: unix.POLLIN}}
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		count, err := unix.Poll(descriptors, 100)
		if err == unix.EINTR {
			continue
		}
		if err != nil {
			return nil, err
		}
		if count > 0 {
			if status := bonjour.process(scan.ref); status != 0 {
				return nil, fmt.Errorf("Bonjour result: %d", status)
			}
			if scan.err != nil {
				return nil, scan.err
			}
		}
	}
	found := make([]Service, 0, len(scan.found))
	for _, connection := range scan.found {
		found = append(found, connection)
	}
	slices.SortFunc(found, func(left, right Service) int { return strings.Compare(left.Name, right.Name) })
	return found, nil
}
