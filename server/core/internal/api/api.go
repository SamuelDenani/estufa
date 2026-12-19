// Package api serves the core HTTP API.
package api

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/SamuelDenani/estufa/server/core/internal/notify"
	"github.com/SamuelDenani/estufa/server/core/internal/rules"
	"github.com/SamuelDenani/estufa/server/core/internal/store"
)

// Server holds the dependencies of the HTTP handlers.
type Server struct {
	Store *store.Store
	Rules *rules.Engine
	Log   *slog.Logger
	// APIToken guards every write. Empty means writes are refused.
	APIToken string
	// Tokens checks the one-time tokens of the phone buttons.
	Tokens *notify.Tokens
	Now    func() time.Time
}

// Handler returns the router.
func (s *Server) Handler() http.Handler {
	if s.Now == nil {
		s.Now = time.Now
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /api/status", s.status)
	if s.Rules != nil {
		mux.HandleFunc("GET /api/requests", s.listRequests)
		mux.HandleFunc("POST /api/requests/{id}/done", s.closeRequest(rules.StateDone))
		mux.HandleFunc("POST /api/requests/{id}/dismiss", s.closeRequest(rules.StateDismissed))
		mux.HandleFunc("GET /api/pots", s.listPots)
		mux.HandleFunc("PUT /api/pots/{id}/profile", s.requireToken(s.setPotProfile))
		mux.HandleFunc("GET /api/profiles", s.listProfiles)
	}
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

func (s *Server) listRequests(w http.ResponseWriter, r *http.Request) {
	state := r.URL.Query().Get("state")
	switch state {
	case "", rules.StateOpen, rules.StateDone, rules.StateDismissed:
	default:
		writeError(w, http.StatusBadRequest, "state must be open, done or dismissed")
		return
	}
	list, err := s.Rules.List(r.Context(), state)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"requests": list})
}

// closeRequest marks a request done or dismissed. It takes either the API
// token or the one-time token of that request's phone button.
func (s *Server) closeRequest(state string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		if !s.authorized(r) {
			if s.Tokens == nil {
				writeError(w, http.StatusUnauthorized, "unauthorized")
				return
			}
			valid, err := s.Tokens.Consume(r.Context(), id, r.Header.Get(notify.ActionTokenHeader), s.Now())
			if err != nil {
				s.fail(w, err)
				return
			}
			if !valid {
				writeError(w, http.StatusUnauthorized, "unauthorized")
				return
			}
		}
		s.finishClose(w, r, id, state)
	}
}

func (s *Server) finishClose(w http.ResponseWriter, r *http.Request, id int64, state string) {
	req, err := s.Rules.Close(r.Context(), id, state, s.Now())
	switch {
	case errors.Is(err, rules.ErrNotFound):
		writeError(w, http.StatusNotFound, "request not found")
	case errors.Is(err, rules.ErrNotOpen):
		writeError(w, http.StatusConflict, "request is not open")
	case err != nil:
		s.fail(w, err)
	default:
		writeJSON(w, http.StatusOK, req)
	}
}

func (s *Server) listPots(w http.ResponseWriter, r *http.Request) {
	pots, err := s.Rules.Pots(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"pots": pots})
}

func (s *Server) listProfiles(w http.ResponseWriter, r *http.Request) {
	profiles, err := s.Rules.Profiles(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"profiles": profiles})
}

func (s *Server) setPotProfile(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var body struct {
		ProfileID string `json:"profile_id"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body); err != nil || body.ProfileID == "" {
		writeError(w, http.StatusBadRequest, `body must be {"profile_id":"..."}`)
		return
	}
	pot, err := s.Rules.SetPotProfile(r.Context(), id, body.ProfileID)
	switch {
	case errors.Is(err, rules.ErrNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case err != nil:
		s.fail(w, err)
	default:
		writeJSON(w, http.StatusOK, pot)
	}
}

// authorized checks the bearer API token in constant time.
func (s *Server) authorized(r *http.Request) bool {
	if s.APIToken == "" {
		return false
	}
	got, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	return ok && subtle.ConstantTimeCompare([]byte(got), []byte(s.APIToken)) == 1
}

func (s *Server) requireToken(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.authorized(r) {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		next(w, r)
	}
}

func pathID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "bad id")
		return 0, false
	}
	return id, true
}

func (s *Server) fail(w http.ResponseWriter, err error) {
	s.Log.Error("api error", "err", err)
	writeError(w, http.StatusInternalServerError, "internal error")
}

func writeError(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
