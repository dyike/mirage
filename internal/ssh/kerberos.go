package ssh

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"time"

	gss "github.com/bodgit/gssapi"
	"github.com/jcmturner/gokrb5/v8/config"
	"github.com/jcmturner/gokrb5/v8/gssapi"
	cryptossh "golang.org/x/crypto/ssh"
)

type kerberosClient struct{ initiator *gss.Initiator }

func (c *kerberosClient) InitSecContext(target string, token []byte, delegate bool) ([]byte, bool, error) {
	return c.initiator.Initiate(target, gssapi.ContextFlagMutual|gssapi.ContextFlagInteg, token)
}
func (c *kerberosClient) GetMIC(data []byte) ([]byte, error) { return c.initiator.MakeSignature(data) }
func (c *kerberosClient) DeleteSecContext() error            { return nil }

// ValidateKerberos accepts portable configuration content, never local file references.
func ValidateKerberos(principal, text string) error {
	_, _, _, err := parseKerberos(principal, text)
	return err
}
func parseKerberos(principal, text string) (*config.Config, string, string, error) {
	if len(text) > 64<<10 {
		return nil, "", "", errors.New("krb5.conf exceeds 64 KiB")
	}
	if strings.TrimSpace(text) == "" {
		return nil, "", "", errors.New("paste your krb5.conf configuration")
	}
	for _, line := range strings.Split(text, "\n") {
		fields := strings.Fields(line)
		if len(fields) > 0 && (fields[0] == "include" || fields[0] == "includedir" || fields[0] == "module") {
			return nil, "", "", errors.New("krb5.conf must contain the full configuration; include, includedir and module are not supported")
		}
	}
	cfg, err := config.NewFromString(text)
	if err != nil {
		return nil, "", "", fmt.Errorf("invalid krb5.conf: %w", err)
	}
	user, realm := strings.TrimSpace(principal), cfg.LibDefaults.DefaultRealm
	if at := strings.LastIndex(user, "@"); at >= 0 {
		user, realm = user[:at], user[at+1:]
	}
	if user == "" || realm == "" {
		return nil, "", "", errors.New("enter a Kerberos principal such as user@EXAMPLE.COM")
	}
	found := false
	for _, r := range cfg.Realms {
		if r.Realm == realm && len(r.KDC) > 0 {
			found = true
		}
	}
	if !found {
		return nil, "", "", fmt.Errorf("configure an explicit kdc in [realms] for %s", realm)
	}
	return cfg, user, realm, nil
}

func newKerberos(ctx context.Context, cfg Config) (cryptossh.GSSAPIClient, func(), error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	parsed, user, realm, err := parseKerberos(cfg.KerberosPrincipal, cfg.KerberosConfig)
	if err != nil {
		return nil, nil, err
	}
	if cfg.Password == "" {
		return nil, nil, errors.New("Kerberos password is required to obtain a ticket")
	}
	// Proxy KDC TCP traffic through the same dialer as SSH, including WireGuard.
	// Closing the proxies on cancellation also bounds the library's blocking I/O.
	proxyCtx, cancel := context.WithCancel(ctx)
	dialer := cfg.Dialer
	if dialer == nil {
		dialer = &net.Dialer{Timeout: 20 * time.Second}
	}
	var listeners []net.Listener
	var wg sync.WaitGroup
	cleanup := func() {
		cancel()
		for _, l := range listeners {
			l.Close()
		}
		wg.Wait()
	}
	var realms strings.Builder
	realms.WriteString("\n[realms]\n")
	for _, r := range parsed.Realms {
		fmt.Fprintf(&realms, " %s = {\n", r.Realm)
		for _, address := range r.KDC {
			target := address
			if _, _, err := net.SplitHostPort(target); err != nil {
				target = net.JoinHostPort(strings.Trim(target, "[]"), "88")
			}
			listener, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				cleanup()
				return nil, nil, err
			}
			listeners = append(listeners, listener)
			fmt.Fprintf(&realms, "  kdc = %s\n", listener.Addr())
			wg.Add(1)
			go func() { defer wg.Done(); serveKDCProxy(proxyCtx, listener, dialer, target) }()
		}
		realms.WriteString(" }\n")
	}
	// Keep the remaining configuration, including encryption and domain mappings.
	var text strings.Builder
	section := ""
	for _, line := range strings.Split(cfg.KerberosConfig, "\n") {
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "[") {
			section = strings.ToLower(strings.TrimSpace(strings.SplitN(strings.TrimPrefix(trim, "["), "]", 2)[0]))
		}
		if section != "realms" {
			text.WriteString(line)
			text.WriteByte('\n')
		}
	}
	text.WriteString(realms.String())
	text.WriteString("\n[libdefaults]\n udp_preference_limit = 1\n dns_lookup_kdc = false\n")
	initiator, err := gss.NewInitiator(gss.WithConfig(text.String()), gss.WithDomain(realm), gss.WithUsername(user), gss.WithPassword(cfg.Password))
	if err != nil {
		cleanup()
		return nil, nil, fmt.Errorf("Kerberos ticket acquisition failed: %w", err)
	}
	return &kerberosClient{initiator}, func() { initiator.Close(); cleanup() }, nil
}

func serveKDCProxy(ctx context.Context, l net.Listener, dialer Dialer, target string) {
	stop := context.AfterFunc(ctx, func() { l.Close() })
	defer stop()
	var peers sync.WaitGroup
	defer peers.Wait()
	for {
		local, err := l.Accept()
		if err != nil {
			return
		}
		peers.Add(1)
		go func() {
			defer peers.Done()
			defer local.Close()
			stop := context.AfterFunc(ctx, func() { local.Close() })
			defer stop()
			remote, err := dialer.DialContext(ctx, "tcp", target)
			if err != nil {
				return
			}
			defer remote.Close()
			stopRemote := context.AfterFunc(ctx, func() { remote.Close() })
			defer stopRemote()
			deadline := time.Now().Add(20 * time.Second)
			local.SetDeadline(deadline)
			remote.SetDeadline(deadline)
			done := make(chan struct{})
			go func() { io.Copy(remote, local); remote.Close(); close(done) }()
			io.Copy(local, remote)
			local.Close()
			<-done
		}()
	}
}
