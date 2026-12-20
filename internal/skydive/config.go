package skydive

import (
	"errors"
	"image"
	"net/url"
	"strconv"
	"strings"
)

const DefaultEndpoint = "ws://127.0.0.1:8080/v1/realtime"
const DefaultModel = "qwen4-35b-a3b"

type Config struct {
	Mac             bool
	Endpoint, Model string
	Points          <-chan image.Point
	Text            <-chan string   // Non-nil selects a keyboard-only Computer Use session.
	Crop            image.Rectangle // Locked source pixels before JPEG scaling.
}

// Resolve accepts a service origin, a /v1 base, or an explicit endpoint.
// URLs are persisted in preferences, so credentials don't belong in them.
func (c Config) Resolve() (Config, error) {
	c.Endpoint = strings.TrimSpace(c.Endpoint)
	c.Model = strings.TrimSpace(c.Model)
	if c.Endpoint == "" {
		c.Endpoint = DefaultEndpoint
	}
	if c.Model == "" {
		c.Model = DefaultModel
	}
	u, err := url.Parse(c.Endpoint)
	if err != nil || (u.Scheme != "ws" && u.Scheme != "wss") ||
		u.Hostname() == "" || strings.HasSuffix(u.Host, ":") || u.User != nil ||
		u.RawQuery != "" || u.ForceQuery || strings.ContainsAny(c.Endpoint, " \t\r\n#") {
		return Config{}, errors.New("Enter a ws:// or wss:// URL without credentials, query parameters or fragments.")
	}
	if port := u.Port(); port != "" {
		if n, err := strconv.ParseUint(port, 10, 16); err != nil || n == 0 {
			return Config{}, errors.New("Enter a port between 1 and 65535.")
		}
	}
	switch strings.TrimRight(u.Path, "/") {
	case "", "/v1":
		u.Path = "/v1/realtime"
	}
	c.Endpoint = u.String()
	return c, nil
}

func (c Config) Host() string {
	u, err := url.Parse(c.Endpoint)
	if err != nil || u.Host == "" {
		return "127.0.0.1:8080"
	}
	return u.Host
}
