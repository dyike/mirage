package probe

import (
	"context"
	"crypto/tls"
	"flag"
	"fmt"
	"io"
	"time"

	"github.com/dyike/mirage/pkg/protocol/rdp"
)

// RunRDPSecurity checks the app's own device network path with no credentials.
func RunRDPSecurity(args []string, out io.Writer) error {
	flags := flag.NewFlagSet("rdp-check", flag.ContinueOnError)
	host := flags.String("host", "", "RDP host:port")
	pin := flags.String("cert", "", "trusted certificate SHA-256")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *host == "" || *pin == "" {
		return fmt.Errorf("host and certificate pin required")
	}
	for _, bound := range []uint16{tls.VersionTLS12, tls.VersionTLS13} {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		result, err := rdp.ProbeSecurity(ctx, *host, *pin, bound)
		cancel()
		fmt.Fprintf(out, "RDP_CHECK max_tls=%#x tls=%#x cipher=%#x credssp=%d error=%v\n", bound, result.TLSVersion, result.Cipher, result.CredSSPVersion, err)
	}
	return nil
}
