// Package api exposes a small localhost-only JSON API that backs the
// React fallback dashboard (webui/). It intentionally binds to
// 127.0.0.1 only — this is an operator convenience view, not a network
// service, and it never listens on the recovery LAN interface.
package api

import (
	"encoding/json"
	"log"
	"net/http"
	"time"
)

type ServiceHealth struct {
	Name    string `json:"name"`
	Healthy bool   `json:"healthy"`
	Detail  string `json:"detail"`
}

type Lease struct {
	MAC      string `json:"mac"`
	IP       string `json:"ip"`
	Hostname string `json:"hostname"`
	PXE      bool   `json:"pxe"`
}

type StatusProvider interface {
	Services() []ServiceHealth
	Leases() []Lease
}

type Server struct {
	provider StatusProvider
	addr     string
}

func New(provider StatusProvider, addr string) *Server {
	if addr == "" {
		addr = "127.0.0.1:8080"
	}
	return &Server{provider: provider, addr: addr}
}

func (s *Server) ListenAndServe() error {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/status", s.handleStatus)
	mux.HandleFunc("/api/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("ok"))
	})

	srv := &http.Server{
		Addr:         s.addr,
		Handler:      corsMiddleware(mux),
		ReadTimeout:  5 * time.Second,
		WriteTimeout: 5 * time.Second,
	}
	log.Printf("api: local dashboard API on http://%s (loopback only)", s.addr)
	return srv.ListenAndServe()
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	payload := struct {
		Services  []ServiceHealth `json:"services"`
		Leases    []Lease         `json:"leases"`
		Timestamp string          `json:"timestamp"`
	}{
		Services:  s.provider.Services(),
		Leases:    s.provider.Leases(),
		Timestamp: time.Now().Format(time.RFC3339),
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(payload)
}

// corsMiddleware allows the React dev server (a different port) to poll
// this API during local development. Loopback-only binding already
// prevents any exposure beyond the recovery laptop itself.
func corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "http://127.0.0.1:5173")
		next.ServeHTTP(w, r)
	})
}
