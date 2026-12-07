package main

import (
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

const defaultAPIURL = "https://api.curator.pro/request"

func healthz(response http.ResponseWriter, request *http.Request) {
	fmt.Fprintln(response, "ok")
}

func main() {
	if err := loadDotEnv(); err != nil {
		slog.Error("cannot load dotenv file", "error", err)
		os.Exit(1)
	}
	if err := configureLogging(); err != nil {
		slog.Error("cannot configure logging", "error", err)
		os.Exit(1)
	}
	apiURL := os.Getenv("QRATOR_API_URL")
	if apiURL == "" {
		apiURL = defaultAPIURL
	}
	c, err := NewCollector(apiURL, os.Getenv("QRATOR_CLIENT_ID"), os.Getenv("QRATOR_X_QRATOR_AUTH"))
	if err != nil {
		slog.Error("cannot create collector", "error", err)
		os.Exit(1)
	}
	prometheus.MustRegister(c)
	mux := http.NewServeMux()
	mux.Handle("/metrics", promhttp.Handler())
	mux.HandleFunc("/healthz", healthz)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`<html>
			<head><title>Qrator Exporter</title></head>
			<body>
			<h1>Qrator Exporter</h1>
			<p><a href="/metrics">Metrics</a></p>
			</body>
			</html>`))
	})

	server := &http.Server{
		Addr:              ":9502",
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	slog.Info("starting qrator-exporter", "addr", server.Addr)
	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		slog.Error("HTTP server stopped", "error", err)
		os.Exit(1)
	}
}
