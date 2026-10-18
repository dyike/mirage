//go:build !darwin

package discovery

import "context"

func Browse(ctx context.Context) ([]Service, error) {
	return browseMulticast(ctx)
}
