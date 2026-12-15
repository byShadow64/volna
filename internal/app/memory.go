package app

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/byShadow64/volna/internal/catalog"
	"github.com/byShadow64/volna/internal/probe"
	"github.com/byShadow64/volna/internal/profiles"
	"github.com/byShadow64/volna/internal/strictjson"
	"github.com/byShadow64/volna/internal/tune"
)

const (
	maxNetworks          = 20
	maxChoicesPerNetwork = 4
	maxMemoryEntries     = maxNetworks * maxChoicesPerNetwork
	maxMemoryBytes       = 512 << 10
	maxMemoryHosts       = 128
	memoryLifetime       = 30 * 24 * time.Hour
)

// NetworkMemory is owned by a single controller. Its path comes from the
// trusted settings directory, never from a desktop request. Different engine
// or catalog versions must establish their own reference measurements.
type NetworkMemory struct {
	Path    string
	Version string
}

type networkHistory struct {
	Entries []networkRecord `json:"entries"`
}

// Only the hashes of network, selection and endpoint identities are kept.
// Neither DNS names supplied by a user nor raw reports go into the history.
type networkRecord struct {
	Key        string            `json:"key"`
	Selection  string            `json:"selection"`
	Version    string            `json:"version"`
	At         time.Time         `json:"at"`
	Routes     []string          `json:"routes,omitempty"`
	Fallback   []string          `json:"fallback,omitempty"`
	FallbackAt time.Time         `json:"fallbackAt,omitzero"`
	DNS        catalog.Plan      `json:"dns,omitempty"`
	Timings    map[string]timing `json:"timings"`
}

type timing struct {
	Ms   int `json:"ms"`
	Tail int `json:"tail"`
}

func validDigest(key string) bool {
	if len(key) != sha256.Size*2 || strings.ToLower(key) != key {
		return false
	}
	_, err := hex.DecodeString(key)
	return err == nil
}

func signature(parts ...any) string {
	// Only strings, string maps, booleans and slices of strings are supplied.
	b, _ := json.Marshal(parts)
	return fmt.Sprintf("%x", sha256.Sum256(b))
}

func (r Request) signature() string {
	services := slices.Clone(r.Services)
	slices.Sort(services)
	return signature(r.NetworkKey, services, profiles.Native(r.Profile), r.Scope, r.DNS, r.Symptoms)
}

// Only counts reach the UI. Do not expose a fingerprint or the names or
// contents of a previous network's selections in a snapshot or report.
func (m *NetworkMemory) counts(now time.Time) (networks, choices int) {
	h := m.read(now)
	seen := make(map[string]bool)
	for _, entry := range h.Entries {
		seen[entry.Key] = true
	}
	return len(seen), len(h.Entries)
}

func (m *NetworkMemory) compatible(version string) bool {
	if version == m.Version {
		return true
	}
	// Oldest first. Only allow reviewed forward migrations with the same
	// engine, route order, selection hash and compatible service catalog.
	releases := []string{"1.0.0/v1.0.8", "1.1.0/v1.0.8", "1.1.1/v1.0.8", "1.1.2/v1.0.8", "1.1.3/v1.0.8", "1.1.4/v1.0.8"}
	from := slices.Index(releases, version)
	return from >= 0 && from < slices.Index(releases, m.Version)
}

func (rec networkRecord) valid(now time.Time) bool {
	if !validDigest(rec.Key) || !validDigest(rec.Selection) || rec.At.After(now) ||
		now.Sub(rec.At) >= memoryLifetime || rec.DNS.Validate() != nil ||
		len(rec.Timings) == 0 || len(rec.Timings) > maxMemoryHosts || len(rec.Routes) > maxMemoryHosts {
		return false
	}
	for digest, t := range rec.Timings {
		if !validDigest(digest) || t.Ms < 1 || t.Tail < t.Ms || t.Tail > 60000 {
			return false
		}
	}
	// A saved record cannot mix options from different engines. Validate
	// profile IDs before exposing even a preference to the DNS comparison.
	var mode string
	validOption := func(id string) bool {
		if mode == "" {
			mode = id
		}
		return slices.ContainsFunc(profiles.For(mode), func(o profiles.Option) bool { return o.ID == id })
	}
	for _, id := range rec.Routes {
		if id != Direct && !validOption(id) {
			return false
		}
	}
	if len(rec.Routes) > 0 && mode == "" {
		return false
	}
	for i, id := range rec.Fallback {
		if !validOption(id) || slices.Contains(rec.Fallback[:i], id) {
			return false
		}
	}
	return true
}

// Keep the newest evidence for each exact selection. A switch of services,
// symptoms, mode or DNS must not discard the other choices on that network.
func (h *networkHistory) limit() {
	slices.SortStableFunc(h.Entries, func(a, b networkRecord) int { return b.At.Compare(a.At) })
	seen := make(map[string]map[string]bool)
	h.Entries = slices.DeleteFunc(h.Entries, func(rec networkRecord) bool {
		choices := seen[rec.Key]
		if choices == nil {
			if len(seen) == maxNetworks {
				return true
			}
			choices = make(map[string]bool)
			seen[rec.Key] = choices
		}
		if choices[rec.Selection] || len(choices) == maxChoicesPerNetwork {
			return true
		}
		choices[rec.Selection] = true
		return false
	})
}

func (m *NetworkMemory) read(now time.Time) networkHistory {
	var h networkHistory
	if m == nil {
		return h
	}
	dir, err := os.Lstat(filepath.Dir(m.Path))
	if err != nil || dir.Mode().Type() != os.ModeDir {
		return h
	}
	fi, err := os.Lstat(m.Path)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() > maxMemoryBytes {
		return h
	}
	h = m.readVerified(fi)
	count := len(h.Entries)
	h.Entries = slices.DeleteFunc(h.Entries, func(rec networkRecord) bool {
		return !m.compatible(rec.Version) || !rec.valid(now)
	})
	h.limit()
	changed := len(h.Entries) < count
	for i := range h.Entries {
		rec := &h.Entries[i]
		if rec.FallbackAt.IsZero() {
			continue // In 1.0.0 the only fallback timestamp was rec.At.
		}
		if len(rec.Fallback) == 0 || rec.FallbackAt.After(rec.At) || now.Sub(rec.FallbackAt) >= memoryLifetime {
			rec.Fallback, rec.FallbackAt = nil, time.Time{}
			changed = true
		}
	}
	if changed {
		_ = m.store(h)
	}
	return h
}

// Verify that the open handle still refers to the same regular file
// inspected before opening. Replacements invalidate the whole snapshot.
func (m *NetworkMemory) readVerified(expected os.FileInfo) networkHistory {
	f, err := os.Open(m.Path)
	if err != nil {
		return networkHistory{}
	}
	defer f.Close()
	opened, err := f.Stat()
	// On Windows SameFile may resolve a path's identity lazily. Also
	// compare metadata captured at inspection time to reject stale reads.
	if err != nil || !opened.Mode().IsRegular() || opened.Size() != expected.Size() ||
		!opened.ModTime().Equal(expected.ModTime()) || !os.SameFile(expected, opened) {
		return networkHistory{}
	}
	b, err := io.ReadAll(io.LimitReader(f, maxMemoryBytes+1))
	var h networkHistory
	if err != nil || int64(len(b)) != opened.Size() || !strictjson.DecodeLimit(b, &h, maxMemoryBytes) || len(h.Entries) > maxMemoryEntries {
		return networkHistory{}
	}
	return h
}

func (m *NetworkMemory) store(h networkHistory) error {
	data, err := json.Marshal(h)
	if err != nil {
		return err
	}
	if len(data) > maxMemoryBytes {
		// If many large selections fill the byte budget, evict only as
		// much old evidence as necessary to fit the latest verified plan.
		size := len(data)
		for size > maxMemoryBytes && len(h.Entries) > 1 {
			last := len(h.Entries) - 1
			entry, _ := json.Marshal(h.Entries[last]) // Already marshalled above.
			size -= len(entry) + 1                    // Include one separating comma.
			h.Entries = h.Entries[:last]
		}
		if size > maxMemoryBytes {
			return errors.New("network history too large")
		}
		data, _ = json.Marshal(h)
	}
	dir := filepath.Dir(m.Path)
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	fi, err := os.Lstat(dir)
	if err != nil || fi.Mode().Type() != os.ModeDir {
		return errors.New("invalid history folder")
	}
	if fi, err = os.Lstat(m.Path); !os.IsNotExist(err) && (err != nil || !fi.Mode().IsRegular()) {
		return errors.New("invalid history file")
	}
	f, err := os.CreateTemp(dir, ".networks-*")
	if err != nil {
		return err
	}
	return m.replace(f, data)
}

// replace owns the temporary file. Publish only after Write and Close
// both succeeded so that even a delayed write error leaves history intact.
func (m *NetworkMemory) replace(f *os.File, data []byte) error {
	defer os.Remove(f.Name())
	_, err := f.Write(data)
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), m.Path)
}

func (m *NetworkMemory) forget() error {
	if m == nil {
		return nil
	}
	dir, err := os.Lstat(filepath.Dir(m.Path))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil || dir.Mode().Type() != os.ModeDir {
		return errors.New("invalid history folder")
	}
	fi, err := os.Lstat(m.Path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil || !fi.Mode().IsRegular() {
		return errors.New("invalid history file")
	}
	return os.Remove(m.Path)
}

func (m *NetworkMemory) lookup(r Request, now time.Time) *networkRecord {
	if m == nil || r.Full || !validDigest(r.NetworkKey) {
		return nil
	}
	h := m.read(now)
	key := r.signature()
	for i := range h.Entries {
		rec := &h.Entries[i]
		if rec.Key == r.NetworkKey && rec.Selection == key &&
			(len(rec.Routes) == 0 || rec.plan(r) != nil) &&
			(len(rec.Fallback) == 0 || profiles.Native(rec.Fallback[0]) == profiles.Native(r.Profile)) {
			return rec
		}
	}
	return nil
}

// The sorted route list is reconstructed exclusively from this request.
// A file cannot add hosts, change selection or inject launch arguments.
func routeKeys(services []string) []string {
	ids := slices.Clone(profiles.RouteIDs(services))
	slices.Sort(ids)
	return ids
}

func (rec *networkRecord) plan(r Request) *profiles.Selection {
	if rec == nil || len(rec.Routes) == 0 {
		return nil
	}
	ids := routeKeys(r.Services)
	if len(ids) != len(rec.Routes) {
		return nil
	}
	p := profiles.Selection{Profile: profiles.SmartSystem, Services: r.Services, Routes: map[string]string{}}
	if profiles.Native(r.Profile) {
		p.Profile = profiles.SmartBrowser
	}
	for i, id := range ids {
		p.Routes[id] = rec.Routes[i]
	}
	if p.Validate() != nil {
		return nil
	}
	return &p
}

func (rec *networkRecord) sameRoutes(r Request, active *profiles.Selection) bool {
	if rec == nil {
		return false
	}
	if active == nil {
		return len(rec.Routes) == 0
	}
	p := rec.plan(r)
	return p != nil && sameServices(p.Services, active.Services) && len(changedRoutes(*p, active)) == 0
}

func (rec *networkRecord) healthy(report probe.Report, services []string) bool {
	if rec == nil || len(report.Results) != len(rec.Timings) || !reliableSample(report) {
		return false
	}
	old := report
	old.Results = slices.Clone(report.Results)
	for i, row := range old.Results {
		observed := rec.Timings[signature(rec.Key, row.Service, row.Host)]
		if observed.Ms < 1 || observed.Tail < observed.Ms || observed.Tail > 60000 {
			return false
		}
		old.Results[i].Ms, old.Results[i].TailMs = observed.Ms, observed.Tail
	}
	return tune.NoRegression(report, old, services)
}

func fullEvidence(report probe.Report, services []string) bool {
	return len(report.Results) > 0 && reliableSample(report) &&
		tune.Complete(report, services, report.Results[0].Attempts) &&
		!slices.ContainsFunc(report.Results, func(row probe.Result) bool { return row.PolicyInterrupted })
}

// A repair may compare only the affected services. Do not promote those
// measurements to full coverage or renew a backup's original lifetime.
// Only the screen order can use these IDs, never a fast switch.
func (rec *networkRecord) rememberFallback(r Request, s State, h networkHistory) {
	var failed []string
	for _, o := range profiles.For(r.Profile) {
		for _, v := range s.Measurements {
			if v.Profile != o.ID {
				continue
			}
			if fullEvidence(v.Report, r.Services) {
				rec.Fallback = append(rec.Fallback, o.ID)
			} else if !reliableSample(v.Report) {
				failed = append(failed, o.ID)
			}
			break
		}
	}
	if len(rec.Fallback) > 0 {
		rec.FallbackAt = rec.At
		return
	}
	if !r.Repair {
		return
	}
	for _, old := range h.Entries {
		if old.Key != rec.Key || old.Selection != rec.Selection || !sameProviders(old.DNS, rec.DNS) {
			continue
		}
		for _, id := range old.Fallback {
			if profiles.Native(id) == profiles.Native(r.Profile) && !slices.Contains(failed, id) {
				rec.Fallback = append(rec.Fallback, id)
			}
		}
		if len(rec.Fallback) > 0 {
			rec.FallbackAt = old.FallbackAt
			if rec.FallbackAt.IsZero() {
				rec.FallbackAt = old.At
			}
		}
		break
	}
}

func (m *NetworkMemory) save(r Request, s State, report probe.Report, now time.Time) error {
	if m == nil || s.QuickCheck || s.MemoryHit || !validDigest(r.NetworkKey) || !fullEvidence(report, r.Services) {
		return nil
	}
	rec := networkRecord{Key: r.NetworkKey, Selection: r.signature(), Version: m.Version, At: now.UTC(),
		DNS: maps.Clone(s.DNS), Timings: map[string]timing{}}
	if s.Active != nil {
		if !s.Active.Generated() || !sameServices(s.Active.Services, r.Services) ||
			profiles.Native(s.Active.Profile) != profiles.Native(r.Profile) || s.Active.Validate() != nil {
			return nil
		}
		for _, id := range routeKeys(r.Services) {
			rec.Routes = append(rec.Routes, s.Active.Route(id))
		}
	}
	for _, row := range report.Results {
		rec.Timings[signature(rec.Key, row.Service, row.Host)] = timing{row.Ms, row.TailMs}
	}
	h := m.read(now)
	rec.rememberFallback(r, s, h)
	if !rec.valid(now) {
		return nil
	}
	h.Entries = append([]networkRecord{rec}, h.Entries...)
	h.limit()
	return m.store(h)
}
