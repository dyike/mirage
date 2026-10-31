//go:build !darwin

package discovery

import "context"

func browseServices(ctx context.Context) ([]Service, error) {
	return browseMulticast(ctx)
}
