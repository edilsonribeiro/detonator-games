// Command detonator-pack builds a data pack from your own copy of a game. See docs/data-pack.md.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"

	"github.com/edilsonribeiro/detonator-games/server/internal/romdata"
)

func main() {
	log.SetFlags(0)
	out := flag.String("o", "", "file to write (required)")
	flag.Usage = func() {
		fmt.Fprintln(flag.CommandLine.Output(), "usage: detonator-pack -o pack.json game.gba")
		flag.PrintDefaults()
	}
	flag.Parse()
	if flag.NArg() != 1 || *out == "" {
		flag.Usage()
		os.Exit(2)
	}
	rom, err := os.ReadFile(flag.Arg(0))
	if err != nil {
		log.Fatal(err)
	}
	pack, missing, err := romdata.Pack(rom)
	if err != nil {
		log.Fatalf("%s: %v", flag.Arg(0), err)
	}
	raw, err := json.Marshal(pack)
	if err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile(*out, raw, 0o644); err != nil {
		log.Fatal(err)
	}
	items := 0
	for _, m := range pack.Maps {
		items += len(m.Items)
	}
	fmt.Printf("%s: %d species, %d moves, %d items, %d maps with %d things to pick up\n",
		*out, len(pack.Species), len(pack.Moves), len(pack.Items), len(pack.Maps), items)
	for _, m := range missing {
		fmt.Println("left out:", m)
	}
}
