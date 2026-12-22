package httpapi

import (
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/edilsonribeiro/detonator-games/server/internal/auth"
	"github.com/edilsonribeiro/detonator-games/server/internal/live"
	"github.com/edilsonribeiro/detonator-games/server/internal/store"
)

// sync is what a handheld calls about once a second (docs/protocol.md): it brings the memory that changed
// and takes back the list of what to read. The agent only sends; this list is all it is ever told.
func (s *Server) sync(w http.ResponseWriter, r *http.Request) {
	token, ok := bearer(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "invalid_device_token")
		return
	}
	now := s.opt.Now()
	d, err := s.store.DeviceByToken(r.Context(), auth.HashToken(token))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusUnauthorized, "invalid_device_token")
		return
	}
	if err != nil {
		s.internal(w, err)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, live.MaxSync))
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, "too_large")
		return
	}
	head, frames, err := live.ParseSync(body)
	switch {
	case errors.Is(err, live.ErrProtocol):
		writeError(w, http.StatusBadRequest, "unsupported_protocol")
		return
	case err != nil:
		writeError(w, http.StatusBadRequest, "bad_request")
		return
	}
	if s.hub.ShouldTouch(d.ID, now) {
		if _, err := s.store.TouchDevice(r.Context(), auth.HashToken(token), now); err != nil && !errors.Is(err, store.ErrNotFound) {
			s.internal(w, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, s.hub.Sync(d.ID, head, frames, now))
}

// liveStatus tells the owner what their handheld is sending. It never returns game memory.
func (s *Server) liveStatus(w http.ResponseWriter, r *http.Request, u store.User) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	list, err := s.store.Devices(r.Context(), u.ID)
	if err != nil {
		s.internal(w, err)
		return
	}
	for _, d := range list {
		if d.ID == id {
			writeJSON(w, http.StatusOK, s.hub.Snapshot(id, s.opt.Now()))
			return
		}
	}
	writeError(w, http.StatusNotFound, "not_found") // someone else's device looks the same as a missing one
}
