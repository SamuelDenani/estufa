// Package api serves the core HTTP API.
package api

import (
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/SamuelDenani/estufa/server/core/internal/store"
)

// Server holds the dependencies of the HTTP handlers.
type Server struct {
	Store *store.Store
	Log   *slog.Logger
}

// Handler returns the router.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /api/status", s.status)
	return mux
}

type statusResponse struct {
	Nodes []store.NodeStatus `json:"nodes"`
}

func (s *Server) status(w http.ResponseWriter, r *http.Request) {
	nodes, err := s.Store.Status(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	if nodes == nil {
		nodes = []store.NodeStatus{}
	}
	writeJSON(w, http.StatusOK, statusResponse{Nodes: nodes})
}

func (s *Server) fail(w http.ResponseWriter, err error) {
	s.Log.Error("api error", "err", err)
	writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
