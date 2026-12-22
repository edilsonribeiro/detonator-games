package httpapi

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeRetroArch answers RetroArch's network commands from a made-up memory.
type fakeRetroArch struct {
	conn *net.UDPConn

	mu     sync.Mutex
	status string
	patch  map[uint32][]byte // bytes that differ from the default pattern
}

func newFakeRetroArch(t *testing.T) *fakeRetroArch {
	conn, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeRetroArch{conn: conn, status: "CONTENTLESS", patch: map[uint32][]byte{}}
	t.Cleanup(func() { conn.Close() })
	go f.serve()
	return f
}

func (f *fakeRetroArch) set(status string) { f.mu.Lock(); f.status = status; f.mu.Unlock() }

func (f *fakeRetroArch) write(address uint32, b []byte) {
	f.mu.Lock()
	f.patch[address] = b
	f.mu.Unlock()
}

// read is what the game "has" at an address: a pattern, unless something was written there.
func (f *fakeRetroArch) read(address uint32, n int) []byte {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]byte, n)
	for i := range out {
		a := address + uint32(i)
		out[i] = byte(a ^ a>>8)
		for start, b := range f.patch {
			if a >= start && a < start+uint32(len(b)) {
				out[i] = b[a-start]
			}
		}
	}
	return out
}

func (f *fakeRetroArch) serve() {
	buf := make([]byte, 2048)
	for {
		n, from, err := f.conn.ReadFromUDP(buf)
		if err != nil {
			return
		}
		words := strings.Fields(string(buf[:n]))
		var reply string
		switch {
		case len(words) == 1 && words[0] == "GET_STATUS":
			f.mu.Lock()
			reply = "GET_STATUS " + f.status + "\n"
			f.mu.Unlock()
		case len(words) == 3 && words[0] == "READ_CORE_MEMORY":
			address, _ := strconv.ParseUint(words[1], 16, 32)
			count, _ := strconv.Atoi(words[2])
			var hex strings.Builder
			for _, b := range f.read(uint32(address), count) {
				fmt.Fprintf(&hex, " %02x", b)
			}
			reply = "READ_CORE_MEMORY " + words[1] + hex.String() + "\n"
		default:
			continue
		}
		f.conn.WriteToUDP([]byte(reply), from)
	}
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("timed out waiting for: %s", what)
}

// TestEndToEndWithTheRealAgent runs the Rust agent against this server and a fake RetroArch.
// Run it with DETONATOR_AGENT_BIN=/path/to/detonator-agent (see the README).
func TestEndToEndWithTheRealAgent(t *testing.T) {
	bin := os.Getenv("DETONATOR_AGENT_BIN")
	if bin == "" {
		t.Skip("DETONATOR_AGENT_BIN not set")
	}
	e := newEnv(t)
	e.realClock()
	b := e.browser()
	b.signup("ash")
	ra := newFakeRetroArch(t)
	ra.set("PLAYING gba,Pokemon - FireRed Version (USA, Europe) (Rev 1),crc32=84ee4776")
	pointers := make([]byte, 12)
	binary.LittleEndian.PutUint32(pointers[0:], 0x02025000)
	binary.LittleEndian.PutUint32(pointers[4:], 0x02024000)
	binary.LittleEndian.PutUint32(pointers[8:], 0x02029000)
	ra.write(0x03005008, pointers)
	ra.write(0x030030F0+0x439, []byte{0})

	config := filepath.Join(t.TempDir(), "cfg", "agent.json")
	agent := func(args ...string) *exec.Cmd {
		cmd := exec.Command(bin, args...)
		cmd.Env = append(os.Environ(), "DETONATOR_CONFIG="+config)
		return cmd
	}

	// pair: the agent shows a code, the person types it on the site
	pair := agent("pair", "--server", e.url, "--name", "e2e handheld")
	stdout, _ := pair.StdoutPipe()
	if err := pair.Start(); err != nil {
		t.Fatal(err)
	}
	code := ""
	lines := bufio.NewScanner(stdout)
	for code == "" && lines.Scan() {
		code = regexp.MustCompile(`^\s+([A-Z0-9]{4}-[A-Z0-9]{4})$`).FindString(lines.Text())
	}
	if code == "" {
		t.Fatal("the agent did not show a code")
	}
	b.must(200, "POST", "/v0/devices/claim", obj{"code": strings.TrimSpace(code)})
	for lines.Scan() {
	}
	if err := pair.Wait(); err != nil {
		t.Fatalf("pair: %v", err)
	}
	devices := b.must(200, "GET", "/v0/devices", nil)["devices"].([]any)
	if len(devices) != 1 || devices[0].(obj)["name"] != "e2e handheld" {
		t.Fatalf("devices: %v", devices)
	}
	id := int64(devices[0].(obj)["id"].(float64))
	path := "/v0/devices/" + toString(id)

	// the token is stored for the owner only and never shown
	info, err := os.Stat(config)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("config file: %v %v", info, err)
	}
	saved, _ := os.ReadFile(config)
	var cfg struct{ Token string }
	if json := string(saved); !strings.Contains(json, `"token"`) {
		t.Fatalf("config: %s", json)
	}
	jsonUnmarshal(t, saved, &cfg)
	status, err := agent("status").CombinedOutput()
	if err != nil || !strings.Contains(string(status), "e2e handheld") || strings.Contains(string(status), cfg.Token) {
		t.Fatalf("status: %s %v", status, err)
	}

	// run: every region arrives, pointers included, with the bytes the game has
	run := agent("run", "--retroarch", ra.conn.LocalAddr().String())
	var stderr bytes.Buffer
	run.Stderr = &stderr
	if err := run.Start(); err != nil {
		t.Fatal(err)
	}
	exited := make(chan error, 1)
	go func() { exited <- run.Wait() }()
	t.Cleanup(func() { run.Process.Kill() })

	received := func() int {
		n := 0
		for _, r := range regionsByName(t, b.must(200, "GET", path+"/live", nil)) {
			if r["received_at"] != nil {
				n++
			}
		}
		return n
	}
	eventually(t, "the 7 FireRed regions", func() bool { return received() == 7 })
	sess := e.api.hub.Get(id)
	for name, at := range map[string]struct {
		address uint32
		length  int
	}{"party": {0x02024284, 600}, "saveblock1": {0x02025000, 0x3D68}, "storage": {0x02029000, 33730}} {
		if got := sess.Memory(name); !bytes.Equal(got, ra.read(at.address, at.length)) {
			t.Errorf("%s: %d bytes on the server do not match the game", name, len(got))
		}
	}

	// the game changes memory: the server follows
	party := bytes.Repeat([]byte{0xAB}, 600)
	ra.write(0x02024284, party)
	eventually(t, "the new party", func() bool { return bytes.Equal(sess.Memory("party"), party) })

	// the server forgets the handheld (as after a restart): the agent notices and sends everything again
	e.api.hub.Drop(id)
	eventually(t, "everything again after the server forgot", func() bool { return received() == 7 })
	sess = e.api.hub.Get(id)
	if got := sess.Memory("storage"); !bytes.Equal(got, ra.read(0x02029000, 33730)) {
		t.Errorf("storage after the server forgot: %d bytes do not match the game", len(got))
	}
	if !bytes.Equal(sess.Memory("party"), party) {
		t.Error("party after the server forgot does not match the game")
	}

	// a battle starts: more regions
	ra.write(0x030030F0+0x439, []byte{2})
	eventually(t, "the battle regions", func() bool { return received() == 11 })

	// another ROM of the same game (same places in memory): what was sent for the first one does not count
	ra.set("PLAYING gba,Pokemon - FireRed Version (USA),crc32=dd88761c")
	eventually(t, "everything again for the other ROM", func() bool {
		live := b.must(200, "GET", path+"/live", nil)
		return live["game"] != nil && live["game"].(obj)["crc32"] == "dd88761c" && received() == 11
	})

	// the game is closed, then another one is opened
	ra.set("CONTENTLESS")
	eventually(t, "no game", func() bool { return b.must(200, "GET", path+"/live", nil)["game"] == nil })
	ra.set("PLAYING gba,Pokemon - Emerald Version (USA, Europe),crc32=1f1c08fb")
	eventually(t, "the other game", func() bool { return b.must(200, "GET", path+"/live", nil)["profile"] == "pokemon-emerald" })

	// revoked: the agent stops by itself and says what to do
	b.must(204, "DELETE", path, nil)
	select {
	case err := <-exited:
		if err == nil || !strings.Contains(stderr.String(), "pair") {
			t.Fatalf("agent exit: %v, stderr: %s", err, stderr.String())
		}
	case <-time.After(20 * time.Second):
		t.Fatalf("the revoked agent kept running: %s", stderr.String())
	}
	if strings.Contains(stderr.String(), cfg.Token) {
		t.Error("the agent logged its token")
	}
}
