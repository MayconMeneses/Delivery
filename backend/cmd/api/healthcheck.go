package main

import (
	"fmt"
	"net"
	"net/http"
	"os"
	"time"
)

// healthcheck pede /healthz à própria API (saúde inclui o banco) e devolve o código de saída:
// 0 saudável, 1 não. addr é DELIVERY_ADDR; sem host (":8080") ou com 0.0.0.0, usa 127.0.0.1.
func healthcheck(addr string) int {
	if addr == "" {
		addr = "127.0.0.1:8080"
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		fmt.Fprintln(os.Stderr, "DELIVERY_ADDR inválido:", err)
		return 1
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	c := http.Client{Timeout: 3 * time.Second}
	r, err := c.Get("http://" + net.JoinHostPort(host, port) + "/healthz")
	if err != nil {
		fmt.Fprintln(os.Stderr, "sem resposta:", err)
		return 1
	}
	r.Body.Close()
	if r.StatusCode != http.StatusOK {
		fmt.Fprintln(os.Stderr, "saúde:", r.StatusCode)
		return 1
	}
	return 0
}
