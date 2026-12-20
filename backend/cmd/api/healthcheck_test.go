package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHealthcheck(t *testing.T) {
	status := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/healthz" {
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(status)
	}))
	addr := strings.TrimPrefix(srv.URL, "http://")
	port := addr[strings.LastIndex(addr, ":"):]

	if got := healthcheck(addr); got != 0 {
		t.Fatalf("saudável: código %d", got)
	}
	if got := healthcheck("0.0.0.0" + port); got != 0 {
		t.Fatalf("0.0.0.0 deveria virar 127.0.0.1: código %d", got)
	}
	status = http.StatusServiceUnavailable
	if got := healthcheck(addr); got != 1 {
		t.Fatalf("banco fora: código %d", got)
	}
	srv.Close()
	if got := healthcheck(addr); got != 1 {
		t.Fatalf("API fora: código %d", got)
	}
}
