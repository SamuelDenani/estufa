// Package api serves the core HTTP API.
package api

import (
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/SamuelDenani/estufa/server/core/internal/events"
	"github.com/SamuelDenani/estufa/server/core/internal/notify"
	"github.com/SamuelDenani/estufa/server/core/internal/photos"
	"github.com/SamuelDenani/estufa/server/core/internal/rules"
	"github.com/SamuelDenani/estufa/server/core/internal/store"
	"github.com/SamuelDenani/estufa/server/core/web"
)

// Server holds the dependencies of the HTTP handlers.
type Server struct {
	Store *store.Store
	Rules *rules.Engine
	Log   *slog.Logger
	// Tokens checks the one-time tokens of the phone buttons.
	Tokens *notify.Tokens
	Photos *photos.Store
	Events *events.Hub
	Now    func() time.Time
}

// NodeHandler is what the local network reaches: the boards and the phone
// buttons, each with a credential of its own. It reads nothing back, so
// nothing here shows a reading or a photo.
func (s *Server) NodeHandler() http.Handler {
	s.defaults()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	if s.Rules != nil && s.Tokens != nil {
		mux.HandleFunc("POST /api/requests/{id}/done", s.pressButton(rules.StateDone))
		mux.HandleFunc("POST /api/requests/{id}/dismiss", s.pressButton(rules.StateDismissed))
	}
	if s.Photos != nil {
		mux.HandleFunc("POST /api/photos", s.uploadPhoto)
	}
	return mux
}

// PanelHandler is the panel and the whole API, for the login of the guard.
func (s *Server) PanelHandler(guard Guard) http.Handler {
	s.defaults()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/status", s.status)
	mux.HandleFunc("GET /api/readings", s.readings)
	if s.Events != nil {
		mux.HandleFunc("GET /api/events", s.events)
	}
	if s.Rules != nil {
		mux.HandleFunc("GET /api/requests", s.listRequests)
		mux.HandleFunc("POST /api/requests/{id}/done", s.answer(rules.StateDone))
		mux.HandleFunc("POST /api/requests/{id}/dismiss", s.answer(rules.StateDismissed))
		mux.HandleFunc("GET /api/pots", s.listPots)
		mux.HandleFunc("PUT /api/pots/{id}/profile", s.setPotProfile)
		mux.HandleFunc("GET /api/profiles", s.listProfiles)
	}
	if s.Photos != nil {
		mux.HandleFunc("GET /api/photos", s.listPhotos)
		mux.HandleFunc("GET /api/photos/{id}", s.getPhoto)
		mux.HandleFunc("GET /api/photos/{id}/about", s.aboutPhoto)
	}
	mux.Handle("GET /", web.Handler())
	return guard.Wrap(mux)
}

func (s *Server) defaults() {
	if s.Now == nil {
		s.Now = time.Now
	}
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

// answer marks a request done or dismissed at the address of the panel, which
// the phone buttons use too. Whoever shows a token must show a good one, login
// or not.
func (s *Server) answer(state string) http.HandlerFunc {
	button := s.pressButton(state)
	return func(w http.ResponseWriter, r *http.Request) {
		if len(r.Header.Values(notify.ActionTokenHeader)) > 0 {
			button(w, r)
			return
		}
		if id, ok := pathID(w, r); ok {
			s.finishClose(w, r, id, state)
		}
	}
}

// pressButton is the same for the phone buttons, which carry the one-time
// token of their request.
func (s *Server) pressButton(state string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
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

// uploadPhoto takes a raw JPEG body from a camera-node:
// POST /api/photos?node_id=cam-1&ts=<epoch s>, Authorization: Bearer <node token>.
func (s *Server) uploadPhoto(w http.ResponseWriter, r *http.Request) {
	nodeID := r.URL.Query().Get("node_id")
	token, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !s.Photos.Authorized(nodeID, token) {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	var nodeTS time.Time
	if raw := r.URL.Query().Get("ts"); raw != "" {
		sec, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			writeError(w, http.StatusBadRequest, "ts must be epoch seconds")
			return
		}
		nodeTS = time.Unix(sec, 0)
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, photos.MaxSize))
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, "photo too large")
		return
	}
	photo, err := s.Photos.Save(r.Context(), nodeID, token, nodeTS, s.Now(), data)
	switch {
	case errors.Is(err, photos.ErrUnauthorized):
		writeError(w, http.StatusUnauthorized, "unauthorized")
	case errors.Is(err, photos.ErrNotJPEG):
		writeError(w, http.StatusUnsupportedMediaType, "body must be a JPEG")
	case err != nil:
		s.fail(w, err)
	default:
		s.Events.Publish(events.Photo, photo)
		writeJSON(w, http.StatusCreated, photo)
	}
}

// listPhotos serves GET /api/photos?node_id=&before=<photo id>&limit=, newest
// first.
func (s *Server) listPhotos(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	before, okBefore := number(q.Get("before"), 0, 1, math.MaxInt64)
	limit, okLimit := number(q.Get("limit"), 100, 1, 200)
	if !okBefore || !okLimit {
		writeError(w, http.StatusBadRequest, "before must be a photo id and limit from 1 to 200")
		return
	}
	list, err := s.Photos.List(r.Context(), q.Get("node_id"), before, int(limit))
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"photos": list})
}

// aboutPhoto answers what the picture itself can't: when it was taken and
// which ones come before and after it.
func (s *Server) aboutPhoto(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	photo, older, newer, err := s.Photos.Neighbors(r.Context(), id)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "photo not found")
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"photo": photo, "older": older, "newer": newer})
}

func (s *Server) getPhoto(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	_, path, err := s.Photos.Get(r.Context(), id)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "photo not found")
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	// A photo never changes, and the core forgets it after a month too.
	w.Header().Set("Cache-Control", "private, max-age=2592000, immutable")
	http.ServeFile(w, r, path)
}

func number(raw string, fallback, low, high int64) (int64, bool) {
	if raw == "" {
		return fallback, true
	}
	n, err := strconv.ParseInt(raw, 10, 64)
	return n, err == nil && n >= low && n <= high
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
