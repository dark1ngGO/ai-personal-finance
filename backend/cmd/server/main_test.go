package main

import (
	"context"
	"errors"
	"net"
	"net/http"
	"testing"
	"time"
)

func TestServeFailureStopsOtherListener(t *testing.T) {
	dead, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	live, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		_ = dead.Close()
		t.Fatal(err)
	}
	defer func() { _ = live.Close() }()
	_ = dead.Close()
	if err := runHTTP(t.Context(), []endpoint{{&http.Server{}, dead}, {&http.Server{}, live}}, time.Second); err == nil {
		t.Fatal("missing Serve error")
	}
	conn, err := net.DialTimeout("tcp", live.Addr().String(), time.Second)
	if err == nil {
		_ = conn.Close()
		t.Fatal("other listener survived peer failure")
	}
}

func TestCancelStopsBothListeners(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var endpoints []endpoint
	for range 2 {
		l, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = l.Close() }()
		endpoints = append(endpoints, endpoint{&http.Server{}, l})
	}
	cancel()
	if err := runHTTP(ctx, endpoints, time.Second); err != nil {
		t.Fatal(err)
	}
}

func TestActiveRequestShutdown(t *testing.T) {
	for _, force := range []bool{false, true} {
		name := "graceful"
		if force {
			name = "forced"
		}
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			listener, err := net.Listen("tcp4", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			started, release := make(chan struct{}), make(chan struct{})
			shuttingDown := make(chan struct{})
			defer close(release)
			server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				close(started)
				if force {
					select {
					case <-release:
					case <-r.Context().Done():
					}
				} else {
					<-shuttingDown
				}
				w.WriteHeader(http.StatusNoContent)
			})}
			server.RegisterOnShutdown(func() { close(shuttingDown) })
			result := make(chan error, 1)
			go func() { result <- runHTTP(ctx, []endpoint{{server, listener}}, 100*time.Millisecond) }()
			request := make(chan error, 1)
			go func() {
				client := &http.Client{Timeout: time.Second}
				response, err := client.Get("http://" + listener.Addr().String())
				if err == nil {
					_ = response.Body.Close()
				}
				request <- err
			}()
			select {
			case <-started:
			case <-time.After(time.Second):
				t.Fatal("handler did not start")
			}
			cancel()
			if err := <-result; force && !errors.Is(err, context.DeadlineExceeded) || !force && err != nil {
				t.Fatalf("unexpected shutdown result: %v", err)
			}
			if err := <-request; force == (err == nil) {
				t.Fatalf("unexpected request result: %v", err)
			}
		})
	}
}
