package app

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/byShadow64/volna/internal/catalog"
	"github.com/byShadow64/volna/internal/probe"
	"github.com/byShadow64/volna/internal/profiles"
)

func testMemory(t *testing.T) *NetworkMemory {
	return &NetworkMemory{Path: filepath.Join(t.TempDir(), "local", "networks.json"), Version: "test"}
}

func rememberedRequest() Request {
	r := request("tune")
	r.Profile, r.Services = "local", []string{"youtube", "discord"}
	r.NetworkKey, r.Network = signature("private network"), new(int)
	r.Symptoms = map[string]string{"discord": "voice"}
	return r
}

func TestRememberVerifiedStrategyAndForget(t *testing.T) {
	memory, r := testMemory(t), rememberedRequest()
	var e *engine
	var probes []int
	broken := false
	var c *Controller
	start := func() {
		c, e = setup(t, System{Memory: memory, Probe: func(_ context.Context, _ []string, n int) probe.Report {
			probes = append(probes, n)
			switch current(e) {
			case "local":
				return paired(n, 110, 110)
			case profiles.SmartBrowser:
				if broken {
					return paired(n, 0, 110)
				}
				return paired(n, 110, 110)
			default:
				return paired(n, 560, 550)
			}
		}})
	}
	start()
	begin(t, c, r)
	first := finish(t, c)
	if !first.AutoManaged || first.AutoScope != "browser" || !slices.Equal(first.AutoServices, r.Services) || first.MemoryHit || first.Plan == nil {
		t.Fatalf("first tune: %+v", first)
	}
	// New controller, no in-memory shortcut. A previous plan must still
	// win 3 and 5 direct samples and a joint 5-sample verification.
	begin(t, c, Request{Action: "stop"})
	if finish(t, c).AutoManaged {
		t.Fatal("stop left recovery enabled")
	}
	start()
	probes = nil
	begin(t, c, r)
	next := finish(t, c)
	if !next.MemoryHit || next.Plan == nil || !slices.Equal(probes, []int{3, 5, 5}) || !slices.Equal(e.launches, []string{profiles.SmartBrowser}) {
		t.Fatalf("restored: probes %v, launches %v, state %+v", probes, e.launches, next)
	}
	// A generation change needs fresh checks even when the network key
	// remains the same. Live matches must not restart working processes.
	r.Network = new(int)
	*r.Network = 1
	probes = nil
	begin(t, c, r)
	if s := finish(t, c); !s.MemoryHit || !s.QuickCheck || !s.AutoManaged || !slices.Equal(probes, []int{3}) || len(e.launches) != 1 {
		t.Fatalf("healthy %v: %+v", probes, s)
	}

	begin(t, c, Request{Action: "stop"})
	finish(t, c)
	broken = true
	e.launches = nil
	begin(t, c, r)
	if s := finish(t, c); s.MemoryHit || s.Active != nil || !slices.Contains(e.launches, "secure") || e.launches[0] != profiles.SmartBrowser {
		t.Fatalf("unsafe resume or missing fallback %v: %+v", e.launches, s)
	}
	begin(t, c, Request{Action: "forget-networks"})
	if s := finish(t, c); s.Error != "" || c.recent != nil {
		t.Fatalf("forget: %+v", s)
	}
	if _, err := os.Stat(memory.Path); !os.IsNotExist(err) {
		t.Fatalf("still on disk: %v", err)
	}
}

func TestMemoryLifetimeAndPrivacy(t *testing.T) {
	m, r := testMemory(t), rememberedRequest()
	now := time.Now()
	state := State{DNS: catalog.Plan{"chat": {Provider: "google", Backup: "cloudflare"}}}
	private := paired(5, 25, 40)
	private.Results[0].Host = "myhost.example.org"
	private.Results[0].Service = "site:myhost.example.org"
	r.Services[0] = "site:myhost.example.org"
	for i := range maxNetworks + 1 {
		r.NetworkKey = signature("private network", i)
		if err := m.save(r, state, private, now.Add(time.Duration(i)*time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	at := now.Add(time.Minute)
	history := m.read(at)
	if len(history.Entries) != 20 || history.Entries[0].Key != r.NetworkKey || history.Entries[19].Key != signature("private network", 1) {
		t.Fatalf("eviction: %#v", history)
	}
	data, err := os.ReadFile(m.Path)
	if err != nil || strings.Contains(string(data), "example.org") || strings.Contains(string(data), "private network") || strings.Contains(string(data), "discord.com") {
		t.Fatalf("unredacted file or read error %v", err)
	}
	rec := m.lookup(r, at)
	if rec == nil || rec.DNS["chat"].Backup != "cloudflare" || !rec.healthy(private, r.Services) {
		t.Fatalf("lookup: %+v", rec)
	}
	slower := private
	slower.Results = slices.Clone(private.Results)
	slower.Results[0].Ms, slower.Results[0].TailMs = 800, 850
	if rec.healthy(slower, r.Services) || rec.healthy(paired(5, 25, 40), r.Services) || rec.healthy(paired(3, 0, 0), r.Services) {
		t.Fatal("trusted a changed, slow or incomplete sample")
	}
	for name, change := range map[string]func(*Request){
		"forced":  func(q *Request) { q.Full = true },
		"network": func(q *Request) { q.NetworkKey = signature("other") },
		"mode":    func(q *Request) { q.Profile = "split" },
		"symptom": func(q *Request) { q.Symptoms = nil },
		"dns":     func(q *Request) { q.DNS = map[string]string{"video": "auto"} },
		"service": func(q *Request) { q.Services = []string{"youtube", "discord"} },
	} {
		q := r
		change(&q)
		if m.lookup(q, at) != nil {
			t.Errorf("%s reused a stale plan", name)
		}
	}
	if m.lookup(r, at.Add(memoryLifetime)) != nil {
		t.Error("expired plan")
	}
}

func TestMemoryRejectsInvalidFilesAndRoutes(t *testing.T) {
	m, r := testMemory(t), rememberedRequest()
	now := time.Now()
	if err := m.forget(); err != nil {
		t.Fatal(err)
	}
	if err := m.save(r, State{}, paired(3, 0, 50), now); err != nil || m.lookup(r, now) != nil {
		t.Fatal("saved incomplete reference")
	}
	if err := m.save(r, State{Active: &r.Selection}, paired(3, 50, 50), now); err != nil || m.lookup(r, now) != nil {
		t.Fatal("saved manual profile")
	}
	if err := m.save(r, State{}, paired(3, 50, 50), now); err != nil {
		t.Fatal(err)
	}
	rec := m.lookup(r, now)
	if rec == nil || !rec.sameRoutes(r, nil) || rec.plan(r) != nil {
		t.Fatal("missing direct plan")
	}
	rec.Routes = []string{"split", "direct"}
	if rec.plan(r) != nil {
		t.Fatal("wrong-mode plan accepted")
	}
	rec.Routes = []string{"secure"}
	if rec.plan(r) != nil {
		t.Fatal("short plan accepted")
	}
	rec.Fallback = []string{"unknown", "secure"}
	if got := rec.prefer(profiles.BrowserOptions); len(got) != 2 || got[0].ID != "secure" || profiles.BrowserOptions[0].ID != "local" {
		t.Errorf("fallback order %v", got)
	}
	for _, bad := range []string{"bad", "{\"entries\":[],\"entries\":[]}", strings.Repeat("x", maxMemoryBytes+1)} {
		if err := os.WriteFile(m.Path, []byte(bad), 0600); err != nil {
			t.Fatal(err)
		}
		if m.lookup(r, now) != nil {
			t.Fatal("accepted invalid file")
		}
	}
	if err := m.forget(); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(m.Path, 0700); err != nil {
		t.Fatal(err)
	}
	if m.store(networkHistory{}) == nil || m.forget() == nil {
		t.Fatal("non-regular history manipulated")
	}
	if err := os.Remove(m.Path); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "target")
	if err := os.WriteFile(target, []byte("preserve"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, m.Path); err == nil {
		if m.lookup(r, now) != nil || m.store(networkHistory{}) == nil || m.forget() == nil {
			t.Fatal("followed symlink")
		}
	}
}

func TestDirectResumeAndCheckStayWithinSelection(t *testing.T) {
	m, r := testMemory(t), rememberedRequest()
	if err := m.save(r, State{}, paired(3, 25, 35), time.Now()); err != nil {
		t.Fatal(err)
	}
	c, e := setup(t, System{Memory: m, Probe: func(_ context.Context, services []string, n int) probe.Report {
		if !slices.Equal(services, r.Services) {
			t.Errorf("wrong services %v", services)
		}
		return paired(n, 25, 35)
	}})
	begin(t, c, r)
	if s := finish(t, c); !s.MemoryHit || !s.QuickCheck || !s.AutoManaged || s.Active != nil || len(e.launches) != 0 {
		t.Fatalf("direct: %+v", s)
	}
	begin(t, c, request("check"))
	if s := finish(t, c); !s.AutoManaged || !slices.Equal(s.Tested, r.Services) || s.Error != "" {
		t.Fatalf("check: %+v", s)
	}
	r.Full = true
	begin(t, c, r)
	if s := finish(t, c); s.MemoryHit || s.QuickCheck || len(e.launches) == 0 {
		t.Fatal("forced full tune used cache")
	}
}
