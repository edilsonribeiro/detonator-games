// Command detonator-server receives game memory from device agents and serves the web page.
// See docs/architecture.md. So far it has accounts, sessions and device pairing.
package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"net/http"
	"os/signal"
	"syscall"
	"time"

	"github.com/edilsonribeiro/detonator-games/server/internal/games"
	"github.com/edilsonribeiro/detonator-games/server/internal/httpapi"
	"github.com/edilsonribeiro/detonator-games/server/internal/store"
)

func main() {
	addr := flag.String("addr", ":8080", "listen address")
	db := flag.String("db", "detonator.db", "SQLite database file")
	insecure := flag.Bool("insecure-cookies", false, "allow session cookies over plain HTTP (local development only)")
	ipHeader := flag.String("client-ip-header", "", "header set by a trusted reverse proxy with the client address, e.g. CF-Connecting-IP")
	source := flag.String("source-url", "", "where this server's source code is published (AGPL)")
	dataPath := flag.String("data", "", "data pack with the games' names (optional; see docs/data-pack.md)")
	flag.Parse()

	var data *games.Data
	if *dataPath != "" {
		var err error
		if data, err = games.LoadData(*dataPath); err != nil {
			log.Fatalf("data pack: %v", err)
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	st, err := store.OpenSQLite(ctx, *db)
	if err != nil {
		log.Fatalf("opening %s: %v", *db, err)
	}
	defer st.Close()

	go func() { // expired sessions and pairing codes
		for t := time.NewTicker(time.Hour); ; {
			if err := st.Purge(ctx, time.Now()); err != nil && ctx.Err() == nil {
				log.Printf("purge: %v", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	}()

	api := httpapi.New(st, httpapi.Options{InsecureCookies: *insecure, ClientIPHeader: *ipHeader, SourceURL: *source, Data: data})
	srv := &http.Server{Addr: *addr, Handler: api.Handler(), ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout: 30 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 2 * time.Minute}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		api.Close() // open live pages never finish by themselves
		srv.Shutdown(shutdown)
	}()
	log.Printf("listening on %s", *addr)
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}
