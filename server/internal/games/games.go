// Package games knows, for each supported game, which memory the server needs (ADR 0004).
// and how to turn that memory into a team, a bag and so on.
package games

import (
	"strings"
	"time"
)

// Game is what the memory source says is running.
type Game struct {
	System string `json:"system"`
	Name   string `json:"name"`
	CRC32  string `json:"crc32"`
}

// Region is a piece of game memory the agent is asked to read.
type Region struct {
	Name    string
	Address uint32
	Length  int
	Every   time.Duration
}

// Memory returns the latest bytes of a region, or nil when they have not arrived yet.
type Memory func(name string) []byte

// Profile is one supported game.
type Profile interface {
	ID() string
	// Regions lists what to read now. It may depend on memory already received:
	// that is how regions behind pointers are followed.
	Regions(mem Memory) []Region
	// State turns the memory received so far into what the page shows, or nil while too little has arrived.
	// data may be nil: names are then left empty.
	State(mem Memory, data *Data) any
}

// Lookup finds the profile for a running game, or nil when the game is not supported.
func Lookup(g Game) Profile {
	name := strings.ToLower(g.Name)
	crc := strings.ToLower(g.CRC32)
	for _, p := range gen3Profiles {
		for _, c := range p.crc32 {
			if c == crc && crc != "" {
				return p
			}
		}
	}
	for _, p := range gen3Profiles {
		if len(p.crc32) > 0 {
			continue // builds known only by checksum are never matched by name
		}
		for _, n := range p.names {
			if strings.Contains(name, n) {
				return p
			}
		}
	}
	return nil
}
