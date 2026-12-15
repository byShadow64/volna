package app

import (
	"context"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/byShadow64/volna/internal/catalog"
	"github.com/byShadow64/volna/internal/probe"
	"github.com/byShadow64/volna/internal/profiles"
)

func TestMemoryChoicesSurviveRestartAndForget(t *testing.T) {
	m := testMemory(t)
	base := rememberedRequest()
	voice := base
	web := base
	web.Symptoms = map[string]string{"discord": "website"}
	travel := base
	travel.NetworkKey = signature("different network")
	open := func() *Controller {
		c, _ := setup(t, System{Memory: m, Probe: func(_ context.Context, _ []string, n int) probe.Report {
			return paired(n, 30, 45)
		}})
		return c
	}
	c := open()
	for _, step := range []struct {
		r                 Request
		networks, choices int
	}{
		{voice, 1, 1}, {web, 1, 2}, {travel, 2, 3},
	} {
		begin(t, c, step.r)
		s := finish(t, c)
		if s.Error != "" || s.MemoryHit || s.MemoryNetworks != step.networks || s.MemoryChoices != step.choices {
			t.Fatalf("wrong counts after tune: %+v", s)
		}
	}
	restarted := open()
	if s := restarted.Snapshot(); s.MemoryNetworks != 2 || s.MemoryChoices != 3 {
		t.Fatalf("wrong counts at startup: %+v", s)
	}
	for _, req := range []Request{voice, travel, web} {
		begin(t, restarted, req)
		s := finish(t, restarted)
		if s.Error != "" || !s.MemoryHit || !s.QuickCheck || s.MemoryNetworks != 2 || s.MemoryChoices != 3 {
			t.Fatalf("distinct choice not verified: %+v", s)
		}
		b, err := json.Marshal(s)
		if err != nil || strings.Contains(string(b), req.NetworkKey) || strings.Contains(string(b), req.signature()) {
			t.Fatal("snapshot exposed private lookup keys")
		}
	}
	begin(t, restarted, Request{Action: "forget-networks"})
	if s := finish(t, restarted); s.Error != "" || s.MemoryNetworks != 0 || s.MemoryChoices != 0 || s.MemoryHit {
		t.Fatalf("forget left memory indicators: %+v", s)
	}
}

func TestMemoryRetainsMostRecentChoicesPerNetwork(t *testing.T) {
	m, r := testMemory(t), rememberedRequest()
	now := time.Now().UTC()
	requests := []Request{r, r, r, r, r, r}
	requests[0].NetworkKey = signature("another network")
	requests[2].Symptoms = map[string]string{"youtube": "video"}
	requests[3].DNS = map[string]string{"chat": "auto"}
	requests[3].Scope = "browser"
	requests[4].DNS = requests[3].DNS
	requests[4].Profile, requests[4].Scope = "split", "windows"
	requests[5].Symptoms = map[string]string{"youtube": "website"}
	save := func(q Request, ms int) {
		t.Helper()
		now = now.Add(time.Second)
		if err := m.save(q, State{}, paired(3, ms, 45), now); err != nil {
			t.Fatal(err)
		}
	}
	for i, q := range requests[:5] {
		save(q, 30+i)
	}
	reordered := requests[1]
	reordered.Services = []string{"discord", "youtube"}
	save(reordered, 90)
	save(requests[5], 100)
	if networks, choices := m.counts(now); networks != 2 || choices != 5 {
		t.Fatalf("wrong counts after eviction: %d / %d", networks, choices)
	}
	for i, q := range requests {
		rec := m.lookup(q, now)
		if (rec == nil) != (i == 2) {
			t.Fatalf("wrong eviction at choice %d", i)
		}
		if i == 1 && rec.Timings[signature(r.NetworkKey, "youtube", "www.youtube.com")].Ms != 90 {
			t.Fatal("service order created another record rather than replacing old evidence")
		}
	}
}

func TestMemoryBoundedByNetworksChoicesAndBytes(t *testing.T) {
	m, now := testMemory(t), time.Now().UTC()
	seed := networkRecord{Version: m.Version, At: now, Timings: map[string]timing{signature("host"): {20, 30}}}
	var h networkHistory
	for i := range maxMemoryEntries {
		rec := seed
		rec.Key = signature(i / maxChoicesPerNetwork)
		rec.Selection = signature("selection", i)
		h.Entries = append(h.Entries, rec)
	}
	if err := m.store(h); err != nil {
		t.Fatal(err)
	}
	if networks, choices := m.counts(now); networks != 20 || choices != 80 {
		t.Fatalf("wrong counts: %d / %d", networks, choices)
	}
	r := rememberedRequest()
	if err := m.save(r, State{}, paired(3, 35, 23), now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if networks, choices := m.counts(now.Add(time.Hour)); networks != 20 || choices != 77 {
		t.Fatalf("network eviction left part of a stale network: %d / %d", networks, choices)
	}
	// Simulate the largest legal reports. The latest plan must fit even
	// when there are fewer than 20 distinct networks in the retained file.
	for i := range maxMemoryHosts - 1 {
		seed.Timings[signature(i)] = timing{20, 30}
	}
	if err := m.store(h); err != nil {
		t.Fatal(err)
	}
	saved := m.read(now)
	fi, err := os.Stat(m.Path)
	if err != nil || fi.Size() > maxMemoryBytes || len(saved.Entries) == 0 || len(saved.Entries) >= len(h.Entries) ||
		saved.Entries[0].Selection != h.Entries[0].Selection {
		t.Fatalf("byte budget not enforced or newest data lost: %v / %d", err, len(saved.Entries))
	}
	h.Entries = append(h.Entries, seed)
	seed.Timings = map[string]timing{signature("host"): {20, 30}}
	for i := range h.Entries {
		h.Entries[i].Timings = seed.Timings
	}
	if err := m.store(h); err != nil {
		t.Fatal(err)
	}
	if n, c := m.counts(now); n != 0 || c != 0 {
		t.Fatal("oversized history was accepted")
	}
}

func TestMemoryFallbackLifetimeAndCompatibleMigration(t *testing.T) {
	now := time.Now().UTC()
	r := rememberedRequest()
	dns := catalog.Plan{"chat": {Provider: "google", Backup: "cloudflare"}}
	seed := State{DNS: dns, Measurements: []Measurement{
		{Profile: "local", Report: paired(3, 40, 50)},
		{Profile: "secure", Report: paired(3, 35, 40)},
	}}
	m := testMemory(t)
	m.Version = "1.0.0/v1.0.8"
	if err := m.save(r, seed, paired(5, 35, 40), now); err != nil {
		t.Fatal(err)
	}
	h := m.read(now)
	h.Entries[0].FallbackAt = time.Time{} // 1.0.0 stored only At.
	if err := m.store(h); err != nil {
		t.Fatal(err)
	}
	m.Version = "1.1.0/v1.0.8"
	for _, s := range []State{{QuickCheck: true}, {MemoryHit: true}} {
		if err := m.save(r, s, paired(3, 10, 20), now.Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	if rec := m.lookup(r, now.Add(time.Hour)); rec == nil || !rec.At.Equal(now) || len(rec.Fallback) != 2 || rec.Version != "1.0.0/v1.0.8" {
		t.Fatal("migration or quick checks lost or extended older evidence")
	}
	r.Repair = true
	partial := paired(3, 0, 45)
	partial.Results = partial.Results[:1]
	partial.Total, partial.Passed = 1, 0
	working := paired(3, 40, 45)
	working.Results = working.Results[:1]
	working.Total, working.Passed = 1, 1
	next := State{DNS: dns, Measurements: []Measurement{{Profile: "local", Report: partial}, {Profile: "secure", Report: working}}}
	repair := now.Add(24 * time.Hour)
	if err := m.save(r, next, paired(5, 32, 41), repair); err != nil {
		t.Fatal(err)
	}
	if rec := m.lookup(r, repair); rec == nil || !slices.Equal(rec.Fallback, []string{"secure"}) ||
		!rec.FallbackAt.Equal(now) || !rec.At.Equal(repair) || rec.Version != m.Version {
		t.Fatal("partial repair renewed a backup or kept a failed profile")
	}
	if rec := m.lookup(r, now.Add(memoryLifetime)); rec == nil || len(rec.Fallback) != 0 || !rec.FallbackAt.IsZero() {
		t.Fatal("backup evidence outlived its own expiration")
	}
	if rec := m.lookup(r, repair.Add(memoryLifetime)); rec != nil {
		t.Fatal("expired selection reused")
	}
	for _, pair := range [][2]string{{"1.0.0/v1.0.8", "1.1.0/v1.0.9"}, {"0.3.1/v1.0.8", "1.1.0/v1.0.8"}, {"1.1.0/v1.0.8", "1.0.0/v1.0.8"}} {
		m.Version = pair[1]
		if m.compatible(pair[0]) {
			t.Fatalf("implied new compatibility between %q and %q", pair[0], pair[1])
		}
	}
}

func TestPatchPreservesNetworkChoices(t *testing.T) {
	now := time.Now().UTC()
	versions := []string{"1.0.0/v1.0.8", "1.1.0/v1.0.8", "1.1.1/v1.0.8", "1.1.2/v1.0.8", "1.1.3/v1.0.8", "1.1.4/v1.0.8"}
	for i, source := range versions {
		m, r := testMemory(t), rememberedRequest()
		m.Version = source
		if err := m.save(r, State{}, paired(3, 25, 40), now); err != nil {
			t.Fatal(err)
		}
		for j, target := range versions {
			m.Version = target
			if i > j {
				if m.compatible(source) {
					t.Fatalf("accepted downgrade from %s to %s", source, target)
				}
				continue
			}
			if rec := m.lookup(r, now.Add(time.Hour)); rec == nil || rec.Version != source || !rec.At.Equal(now) {
				t.Fatalf("lost or renewed measurements from %s to %s", source, target)
			}
			if m.compatible("1.1.4/v1.0.9") || m.compatible("0.3.1/v1.0.8") || m.compatible("1.1.5/v1.0.8") {
				t.Fatalf("accepted an unreviewed migration to %s", target)
			}
		}
	}
}

func TestMemoryRejectsUnverifiedPlansAndUntrustedFields(t *testing.T) {
	m, r := testMemory(t), rememberedRequest()
	now := time.Now().UTC()
	if err := m.save(r, State{}, paired(3, 25, 40), now); err != nil {
		t.Fatal(err)
	}
	base := *m.lookup(r, now)
	for _, mutate := range []func(*probe.Report){
		func(report *probe.Report) { report.Results[0].TailMs = 60001 },
		func(report *probe.Report) { report.Results[0].PolicyInterrupted = true },
		func(report *probe.Report) { report.Results[0].Problem = "region" },
		func(report *probe.Report) { report.Results = report.Results[:1]; report.Passed = 1; report.Total = 1 },
	} {
		report := paired(3, 1, 1)
		mutate(&report)
		if err := m.save(r, State{}, report, now.Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
		if rec := m.lookup(r, now.Add(time.Hour)); rec == nil || !rec.At.Equal(now) {
			t.Fatal("partially reliable session replaced the last confirmed sample")
		}
	}
	for _, mutate := range []func(*networkRecord){
		func(rec *networkRecord) { rec.Timings = map[string]timing{"hostname.example": {20, 30}} },
		func(rec *networkRecord) { rec.Timings = map[string]timing{signature("x"): {30, 20}} },
		func(rec *networkRecord) { rec.Routes = []string{Direct, Direct} },
		func(rec *networkRecord) { rec.Routes = []string{"local", "split"} },
		func(rec *networkRecord) { rec.Fallback = []string{"local", "local"} },
		func(rec *networkRecord) { rec.Fallback = []string{"invalid"} },
		func(rec *networkRecord) { rec.At = now.Add(time.Hour) },
		func(rec *networkRecord) { rec.DNS = catalog.Plan{"invalid": {Provider: "google"}} },
	} {
		invalid := base
		mutate(&invalid)
		if err := m.store(networkHistory{Entries: []networkRecord{invalid}}); err != nil {
			t.Fatal(err)
		}
		if rec := m.lookup(r, now); rec != nil {
			t.Fatalf("invalid record accepted: %+v", rec)
		}
	}
	for _, invalid := range []networkRecord{
		{Routes: []string{"local"}},
		{Fallback: []string{"split"}},
	} {
		bad := base
		bad.Routes, bad.Fallback = invalid.Routes, invalid.Fallback
		if err := m.store(networkHistory{Entries: []networkRecord{bad}}); err != nil {
			t.Fatal(err)
		}
		if rec := m.lookup(r, now); rec != nil {
			t.Fatal("wrong selection or mode accepted")
		}
	}
	plan := profiles.Selection{Profile: profiles.SmartBrowser, Services: r.Services, Routes: map[string]string{"youtube": "secure", "discord": Direct}}
	before := State{Active: &plan, Measurements: []Measurement{{Profile: "secure", Report: paired(3, 22, 32)}}}
	if err := m.save(r, before, paired(5, 22, 32), now); err != nil {
		t.Fatal(err)
	}
	r.Repair = true
	if err := m.save(r, State{DNS: catalog.Plan{"video": {Provider: "cloudflare"}}}, paired(5, 20, 30), now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if rec := m.lookup(r, now.Add(time.Minute)); rec == nil || len(rec.Fallback) != 0 {
		t.Fatal("different DNS inherited a backup")
	}
}
