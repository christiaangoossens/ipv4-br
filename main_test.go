package main

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/christiaangoossens/ipv4-br/internal/config"
)

func TestRunServicesStopsAllOnFailure(t *testing.T) {
	stopped := make(chan struct{})

	selected := map[string]service{
		"broken": func(context.Context, *config.Config) error {
			return errors.New("listen failed")
		},
		"healthy": func(ctx context.Context, _ *config.Config) error {
			<-ctx.Done()
			close(stopped)

			return nil
		},
	}

	err := runServices(context.Background(), nil, selected)

	if err == nil || !strings.Contains(err.Error(), "broken: listen failed") {
		t.Errorf("err = %v, want the broken service's error", err)
	}

	select {
	case <-stopped:
	default:
		t.Error("the healthy service did not stop")
	}
}

func TestRunServicesCleanStop(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	selected := map[string]service{
		"healthy": func(ctx context.Context, _ *config.Config) error {
			<-ctx.Done()

			return nil
		},
	}

	if err := runServices(ctx, nil, selected); err != nil {
		t.Errorf("err = %v, want nil after a clean stop", err)
	}
}
