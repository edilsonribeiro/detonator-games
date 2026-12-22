package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/coder/websocket"

	"github.com/edilsonribeiro/detonator-games/server/internal/auth"
	"github.com/edilsonribeiro/detonator-games/server/internal/games"
	"github.com/edilsonribeiro/detonator-games/server/internal/live"
	"github.com/edilsonribeiro/detonator-games/server/internal/store"
)

const (
	pingEvery   = 30 * time.Second
	pingTimeout = 10 * time.Second
	sendTimeout = 10 * time.Second
)

// agent is the live connection of a handheld (docs/protocol.md). The agent only sends memory;
// the only thing the server ever tells it is which regions to read.
func (s *Server) agent(w http.ResponseWriter, r *http.Request) {
	d, err := s.deviceFromRequest(r)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusUnauthorized, "invalid_device_token")
		return
	}
	if err != nil {
		s.internal(w, err)
		return
	}
	// The connection outlives the server's request timeouts.
	rc := http.NewResponseController(w)
	rc.SetReadDeadline(time.Time{})
	rc.SetWriteDeadline(time.Time{})
	c, err := websocket.Accept(w, r, nil)
	if err != nil {
		return // Accept already answered
	}
	defer c.CloseNow()
	c.SetReadLimit(live.MaxFrame)

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	sess := s.hub.Attach(d.ID, cancel, s.opt.Now())
	defer func() {
		s.hub.Detach(d.ID, sess)
		// last_seen becomes the moment the handheld went away; a revoked device is simply not found
		token, _ := bearer(r)
		s.store.TouchDevice(context.WithoutCancel(ctx), auth.HashToken(token), s.opt.Now())
	}()

	go func() { // detect a handheld that vanished without closing
		t := time.NewTicker(pingEvery)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				pctx, done := context.WithTimeout(ctx, pingTimeout)
				err := c.Ping(pctx)
				done()
				if err != nil {
					cancel()
					return
				}
			}
		}
	}()

	send := func(regions []games.Region) error {
		wctx, done := context.WithTimeout(ctx, sendTimeout)
		defer done()
		return c.Write(wctx, websocket.MessageText, live.WatchMessage(regions))
	}
	greeted := false
	for {
		kind, frame, err := c.Read(ctx)
		if err != nil {
			return
		}
		var watch []games.Region
		switch {
		case kind == websocket.MessageText:
			if watch, err = sess.Hello(frame); err == nil {
				greeted = true
				err = send(watch) // always answered, even with an empty list
			}
		case !greeted:
			err = live.ErrProtocol
		default:
			if watch, err = sess.Data(frame, s.opt.Now()); err == nil && watch != nil {
				err = send(watch)
			}
		}
		if errors.Is(err, live.ErrProtocol) {
			c.Close(websocket.StatusPolicyViolation, "protocol error")
			return
		}
		if err != nil {
			return
		}
	}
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
			if sess := s.hub.Get(id); sess != nil {
				writeJSON(w, http.StatusOK, sess.Snapshot())
			} else {
				writeJSON(w, http.StatusOK, live.Snapshot{Regions: []live.RegionStatus{}})
			}
			return
		}
	}
	writeError(w, http.StatusNotFound, "not_found") // someone else's device looks the same as a missing one
}
