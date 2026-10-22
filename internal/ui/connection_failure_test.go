package ui

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/dyike/mirage/internal/connection"
)

func TestConnectionTimeoutPreservesStage(t *testing.T) {
	for _, detail := range []string{"", "rdp: credssp after 19.8s", "rdp: mcs-channel-join after 19.6s", "rdp: licensing after 18s"} {
		t.Run(detail, func(t *testing.T) {
			a := testApp(t)
			s := &sessionView{conn: connection.Profile{Host: "windows.test"}, connecting: true}
			a.sess = s
			var err error = context.DeadlineExceeded
			if detail != "" {
				err = fmt.Errorf("%s: %w", detail, err)
			}
			a.fail(s, err)
			if a.sess != nil || a.prompt != nil || !strings.HasPrefix(a.status, "Connection timed out: windows.test") || !strings.Contains(a.status, detail) {
				t.Fatal("timeout discarded failure details", a.status)
			}
			if detail == "" && strings.Contains(a.status, "\n") {
				t.Fatal("bare deadline changed the existing timeout message")
			}
		})
	}
}

func TestCanceledAndStaleConnectionFailureDoesNotReplaceStatus(t *testing.T) {
	a := testApp(t)
	s := &sessionView{}
	a.sess = s
	a.status = "previous notice"
	a.fail(&sessionView{}, context.DeadlineExceeded)
	if a.sess != s || a.status != "previous notice" {
		t.Fatal("stale connection replaced status")
	}
	a.fail(s, fmt.Errorf("canceled handshake: %w", context.Canceled))
	if a.sess != nil || a.status != "previous notice" {
		t.Fatal("cancel became a connection failure")
	}
}
