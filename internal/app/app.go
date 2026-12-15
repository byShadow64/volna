// Package app serializes transitions of one local session or owned winws2 process.
package app

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/byShadow64/volna/internal/catalog"
	"github.com/byShadow64/volna/internal/probe"
	"github.com/byShadow64/volna/internal/profiles"
	"github.com/byShadow64/volna/internal/tune"
)

type Process interface {
	Done() <-chan struct{}
	Err() error
	Stop() error
}

type System struct {
	Memory          *NetworkMemory
	StartupError    string
	RetryDNSCleanup func() error

	EnableDNS    func(catalog.Plan, string) (func() error, error)
	SelectDNS    func(context.Context, map[string]string) (catalog.Plan, error)
	OptimizeDNS  func(context.Context, map[string]string) (catalog.Plan, error)
	CheckDNSPort func() (string, error)
	PingDNS      func(context.Context) ([]catalog.Result, error)
	Supported    bool
	Recover      bool
	Proxy        bool
	Preflight    func() error
	Remember     func(profiles.Selection) error
	Ready        func() bool
	Install      func(context.Context, func(string)) error
	Launch       func(context.Context, profiles.Selection) (Process, error)
	Probe        func(context.Context, []string, int) probe.Report
}

type Request struct {
	NetworkKey string            `json:"networkKey,omitempty"`
	Repair     bool              `json:"repair,omitempty"`
	Symptoms   map[string]string `json:"symptoms,omitempty"`
	Network    *int              `json:"network,omitempty"` // Local generation only, never an address or SSID.
	Full       bool              `json:"full,omitempty"`
	DNS        map[string]string `json:"dns,omitempty"`
	Scope      string            `json:"scope,omitempty"`
	Action     string            `json:"action"`
	profiles.Selection
}

type Measurement struct {
	Profile string `json:"profile"`
	probe.Report
}

const Direct = "direct"

const dnsCleanupRequired = "Сначала завершите очистку DNS. Перезапустите Волну от имени администратора."

const stoppedMessage = "Профиль и DNS Волны отключены"

type State struct {
	Impact          *Impact             `json:"impact,omitempty"`
	Risk            *ConnectionRisk     `json:"risk,omitempty"`
	Reserves        map[string]string   `json:"reserves,omitempty"`
	ReserveUsed     bool                `json:"reserveUsed,omitempty"`
	MemoryNetworks  int                 `json:"memoryNetworks,omitempty"`
	MemoryChoices   int                 `json:"memoryChoices,omitempty"`
	NetworkSettling bool                `json:"networkSettling,omitempty"`
	Intermittent    bool                `json:"intermittent,omitempty"`
	SlowChecks      int                 `json:"slowChecks,omitempty"`
	AutoManaged     bool                `json:"autoManaged,omitempty"`
	AutoServices    []string            `json:"autoServices,omitempty"`
	AutoScope       string              `json:"autoScope,omitempty"`
	AutoDNS         []string            `json:"autoDns,omitempty"`
	MemoryHit       bool                `json:"memoryHit,omitempty"`
	QuickCheck      bool                `json:"quickCheck,omitempty"`
	Pings           []catalog.Result    `json:"pings"`
	Preview         catalog.Plan        `json:"preview"`
	DNS             catalog.Plan        `json:"dns"`
	Scope           string              `json:"scope"`
	Proxy           bool                `json:"proxy"`
	Plan            *profiles.Selection `json:"plan"`
	Supported       bool                `json:"supported"`
	Ready           bool                `json:"ready"`
	Active          *profiles.Selection `json:"active"`
	Busy            string              `json:"busy"`
	Progress        string              `json:"progress"`
	Error           string              `json:"error"`
	Message         string              `json:"message"`
	Reference       *probe.Report       `json:"reference"`
	Measurements    []Measurement       `json:"measurements"`
	Tested          []string            `json:"tested"`
	Best            string              `json:"best"`
}

type Controller struct {
	reserve     *standby
	latency     latencyWatch
	disableDNS  func() error
	mu          sync.Mutex
	closeMu     sync.Mutex
	sys         System
	state       State
	proc        Process
	cancel      context.CancelFunc
	done        chan struct{}
	stopErr     error
	closed      bool
	canRecover  bool
	lastCheck   bool
	savePending bool
	stopPending bool
	recent      *recentTune
	managed     Request
}

func New(sys System) *Controller {
	networks, choices := sys.Memory.counts(time.Now()) // Also prune expired records.
	return &Controller{sys: sys, state: State{
		MemoryNetworks: networks, MemoryChoices: choices,
		Supported: sys.Supported, Ready: sys.Ready(), Proxy: sys.Proxy, Error: sys.StartupError,
	}}
}

func (c *Controller) update(f func(*State)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	f(&c.state)
}

// A check describes the currently active connection. Comparisons are
// historical experiments and remain exportable across profile switches.
func (s *State) clearResults() {
	s.Impact = nil
	s.QuickCheck = false
	s.MemoryHit = false
	s.Measurements, s.Tested, s.Plan, s.Best = nil, nil, nil, ""
}

func (c *Controller) clearCheckLocked() {
	if c.lastCheck {
		c.state.clearResults()
		c.lastCheck = false
	}
}

func (c *Controller) reapLocked() {
	if c.proc == nil || c.state.Busy != "" {
		return
	}
	select {
	case <-c.proc.Done():
		// A crash can coincide with an unrelated failure (e.g. a DNS
		// rollback). Restarting the process does not resolve that failure.
		pending := c.state.Error
		if err := c.proc.Err(); err != nil {
			c.state.Error = err.Error()
			if pending == c.state.Error {
				pending = ""
			} else if pending != "" {
				c.state.Error = pending + "\n" + c.state.Error
			}
		} else if c.state.Error == "" {
			// A late exit after Stop timed out must not hide a cleanup failure.
			c.state.Error = "Движок завершил работу"
		}
		c.recent = nil
		c.resetLatencyLocked()
		c.clearReserveLocked()
		last, exited := c.state.Active, c.proc
		c.state.Active, c.proc, c.state.Message = nil, nil, ""
		c.stopPending = false
		c.clearCheckLocked()
		// On an exited system process Stop returns the job cleanup result
		// immediately. A failed cleanup must survive instead of triggering
		// an automatic restart that would hide the error.
		if c.sys.Recover && c.canRecover && !c.closed && last != nil && !profiles.Native(last.Profile) && exited.Stop() == nil {
			c.canRecover = false
			c.state.Busy, c.state.Error, c.state.Progress = "recover", pending, "Перезапускаем профиль после сбоя…"
			ctx, cancel := context.WithCancel(context.Background())
			c.cancel, c.done = cancel, make(chan struct{})
			go c.run(ctx, Request{Action: "recover", Selection: *last}, nil)
		} else {
			c.endAutoLocked()
		}
	default:
	}
}

func (c *Controller) Snapshot() State {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.reapLocked()
	c.expireReserveLocked(time.Now())
	// Published selections and measurements are immutable.
	s := c.state
	s.Reserves = maps.Clone(s.Reserves)
	if s.Impact != nil {
		v := *s.Impact
		s.Impact = &v
	}
	if s.Risk != nil {
		risk := *s.Risk
		s.Risk = &risk
	}
	return s
}

func (c *Controller) Start(req Request) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return errors.New("Приложение завершает работу")
	}
	// A stop racing with a crash takes priority over automatic recovery.
	if req.Action == "stop" && c.state.Busy == "" {
		c.canRecover = false
	}
	c.reapLocked()
	if req.Action == "stop" && c.state.Busy == "recover" {
		// Let the existing worker finish the launch before releasing DNS.
		c.state.Busy, c.state.Error, c.state.Progress = "stop", "", "Останавливаем профиль и DNS Волны…"
		c.state.Preview = nil
		c.cancel()
		return nil
	}
	if req.Action == "cancel" {
		switch c.state.Busy {
		case "dns-ping", "dns-test", "dns", "tune", "reference", "compare", "check", "install", "recover":
			c.cancel()
			c.state.Progress = "Отмена операции…"
		}
		return nil
	}
	if c.state.Busy != "" {
		return errors.New("Дождитесь окончания операции")
	}
	if err := c.prepareLocked(&req); err != nil {
		return err
	}
	switch req.Action {
	case "stop", "dns-off", "forget-networks":
	case "dns-port":
		if !c.sys.Supported || c.sys.CheckDNSPort == nil {
			return errors.New("Для системного DNS запустите Волну от имени администратора")
		}
	case "dns-ping":
		if c.sys.PingDNS == nil {
			return errors.New("Пинг DNS недоступен")
		}
	case "dns", "dns-test":
		if err := catalog.Validate(req.DNS); err != nil {
			return err
		}
		if c.sys.SelectDNS == nil || c.sys.EnableDNS == nil {
			return errors.New("DNS недоступен")
		}
		if req.Action == "dns" && req.Scope != "browser" && (req.Scope != "windows" || !c.state.Supported) {
			return errors.New("Для системного DNS запустите Волну от имени администратора")
		}
	case "install":
		if !c.sys.Supported || c.sys.Install == nil || c.proc != nil {
			return errors.New("Сначала остановите профиль на Windows")
		}
	case "reference":
		if err := req.Selection.Validate(); err != nil {
			return err
		}
		if c.proc != nil || len(c.state.DNS) != 0 {
			return errors.New("Для контрольного замера отключите профиль и DNS Волны")
		}
	case "start", "compare", "check", "tune":
		if req.Action == "tune" && (req.Scope != "" || req.DNS != nil) {
			if err := catalog.Validate(req.DNS); err != nil {
				return err
			}
			if c.sys.OptimizeDNS == nil || c.sys.EnableDNS == nil {
				return errors.New("Подбор DNS недоступен")
			}
			if (profiles.Native(req.Profile) && req.Scope != "browser") || (!profiles.Native(req.Profile) && (req.Scope != "windows" || !c.state.Supported)) {
				return errors.New("Область DNS должна совпадать с режимом подключения")
			}
		}
		if err := req.Selection.Validate(); err != nil {
			return err
		}
		if c.sys.Proxy && req.Action == "start" && req.HasRoute("secure") {
			return errors.New("Защищённый DNS несовместим с прокси из переменной HTTPS_PROXY. Выберите стандартный профиль")
		}
		autoInstall := req.Action == "tune" && c.state.Supported && c.sys.Install != nil && c.proc == nil && !req.Repair
		if req.Action != "check" && !profiles.Native(req.Profile) && (!c.state.Supported || !c.state.Ready && !autoInstall) {
			return errors.New("Сначала установите движок")
		}
	default:
		return errors.New("Неизвестная команда")
	}
	var ctx context.Context
	var cancel context.CancelFunc
	if req.Action == "tune" {
		ctx, cancel = context.WithTimeout(context.Background(), tuneBudget(req))
	} else {
		ctx, cancel = context.WithCancel(context.Background())
	}
	if req.Action == "tune" || req.Action == "compare" {
		ctx = probe.WithBatchHistory(ctx)
	}
	if req.Action == "check" && c.state.AutoManaged {
		req.Symptoms = c.managed.Symptoms
	}
	if len(req.Symptoms) > 0 {
		ctx = probe.WithSymptoms(ctx, req.Symptoms)
	}
	if req.Action == "dns-test" || req.Action == "dns" || req.Action == "dns-off" || req.Action == "stop" {
		c.state.Preview = nil
	}
	// Reading DNS status does not alter the live connection. A new
	// configuration or comparison always invalidates its previous evidence.
	switch req.Action {
	case "check":
		// Only an uninterrupted healthy background observation may retain
		// the full tune. Decide after the probe, while still holding the lock.
	case "tune", "dns-test", "dns-ping", "dns-port", "reference", "start":
		// manualStart drops the reference only when a restart is necessary.
	default:
		c.recent = nil
	}
	c.cancel = cancel
	c.done = make(chan struct{})
	c.state.Busy, c.state.Error, c.state.Message = req.Action, "", ""
	c.state.Progress = "Подготовка…"

	if req.Action == "check" {
		if c.state.Active != nil {
			req.Services = c.state.Active.Services
		} else if c.state.AutoManaged {
			req.Services = c.state.AutoServices
		}
	}
	c.state.Impact = nil
	c.beginReserveLocked(req)
	if req.Action == "compare" || req.Action == "check" || req.Action == "tune" {
		c.state.clearResults()
		c.lastCheck = req.Action == "check"
		c.state.Tested = req.Services
	}
	go c.run(ctx, req, c.state.Active)
	return nil
}

func (c *Controller) progress(msg string) { c.update(func(s *State) { s.Progress = msg }) }

func (c *Controller) run(ctx context.Context, r Request, original *profiles.Selection) {
	var err error
	var msg, best string
	var pings []catalog.Result
	var preview catalog.Plan
	var reference probe.Report
	switch r.Action {
	case "forget-networks":
		if c.sys.Memory.forget() != nil {
			err = errors.New("Не удалось очистить историю сетей")
		}
		msg = "История сетей очищена"
	case "dns-port":
		switch {
		case c.state.Scope == "windows":
			msg = "Порт 53 уже используется DNS Волны."
		case c.sys.RetryDNSCleanup != nil:
			err = errors.New(dnsCleanupRequired)
		default:
			var addr string
			addr, err = c.sys.CheckDNSPort()
			if err == nil {
				msg = "Порт 53 доступен для TCP и UDP" + ": " + addr
			}
		}
	case "dns-ping":
		c.progress("Измеряем время ответа DNS…")
		pings, err = c.sys.PingDNS(ctx)
		msg = pingSummary(pings)
	case "dns-test":
		c.progress("Проверяем DNS без изменения настроек…")
		preview, err = c.checkedDNS(ctx, r.DNS)
		msg = "Проверка DNS завершена. Настройки не изменены."
	case "dns":
		// Retry pending cleanup before replacing any working DNS.
		// Once successful, never sweep rules while this session owns a lease.
		if r.Scope == "windows" && c.sys.RetryDNSCleanup != nil {
			c.progress("Проверяем временные правила DNS Windows…")
			if err = c.retryDNSCleanup(); err != nil {
				break
			}
			if err = ctx.Err(); err != nil {
				break
			}
		}
		err = c.configureDNS(ctx, r)
		msg = "DNS по категориям включён"
	case "dns-off":
		err = c.releaseDNS()
		msg = "Правила DNS Волны отключены"
	case "stop":
		err = c.stopAll()
		msg = stoppedMessage
	case "install":
		err = c.sys.Install(ctx, c.progress)
		msg = "Файлы движка проверены"
	case "recover":
		select {
		case <-ctx.Done():
			err = ctx.Err()
		case <-time.After(time.Second):
			err = c.start(ctx, r.Selection)
		}
		msg = "Профиль перезапущен после сбоя"
	case "start", "compare", "tune":
		// After a stop timeout Active may refer to a temporary trial.
		// Finish the pending stop before any probing or DNS changes and
		// never promote that trial to the rollback target.
		if c.stopPending {
			if err = c.stop(); err != nil {
				break
			}
			original = nil
		}
		switch r.Action {
		case "start":
			c.progress("Запуск профиля…")
			msg, err = c.manualStart(ctx, r.Selection, original)
		case "tune":
			msg, err = c.runTune(ctx, r, original)
		case "compare":
			best, err = c.compare(ctx, r.Services, original, c.candidates(r.Profile))
			msg = "Сравнение завершено. Исходный режим восстановлен."
		}
	case "reference":
		c.progress("Контрольный замер без Волны…")
		reference, err = c.probe(ctx, r.Services, 3)
		msg = "Контрольный замер сохранён до выхода из Волны"
	case "check":
		c.progress("Проверяем доступ по HTTPS…")
		profile := Direct
		if original != nil {
			profile = original.Profile
		}
		if r.Full {
			err = c.checkQuality(ctx, profile, r.Services)
		} else {
			_, err = c.measure(ctx, profile, r.Services, 1)
		}
		msg = "Проверка завершена"
	}
	ready := c.sys.Ready()
	refreshMemory := r.Action == "tune" || r.Action == "forget-networks"
	var networks, choices int
	if refreshMemory {
		networks, choices = c.sys.Memory.counts(time.Now())
	}
	c.mu.Lock()
	if refreshMemory {
		c.state.MemoryNetworks, c.state.MemoryChoices = networks, choices
	}
	if r.Action == "recover" && ctx.Err() != nil {
		// Cancellation may have arrived just after Launch succeeded.
		c.mu.Unlock()
		if err == nil {
			err = c.stop()
		} else if cancelled(err) {
			err = nil
		}
		c.mu.Lock()
		// Stop can also arrive during cancellation of a recovered process.
		// A plain cancel leaves DNS alone.
		if c.state.Busy == "stop" {
			c.mu.Unlock()
			err = errors.Join(err, c.releaseDNS())
			c.mu.Lock()
			msg = stoppedMessage
		}
	}
	defer c.mu.Unlock()
	if ctx.Err() != nil && cancelled(err) && c.state.Busy != "committing" && c.state.Busy != "stop" {
		msg = "Операция отменена"
		err = nil
		if ctx.Err() == context.DeadlineExceeded {
			if tuneBudget(r) > tuneTimeout {
				err = errors.New(largeTuneExpired)
			} else {
				err = errors.New("Сеть не удалось проверить за три минуты. Повторите попытку.")
			}
		}
		if r.Action == "check" {
			c.clearCheckLocked()
		}
	} else if err == nil {
		// Publish recommendations only after successful restoration, with
		// cancellation excluded by the same lock used in Start.
		switch r.Action {
		case "forget-networks":
			c.state.MemoryHit = false
		case "compare":
			c.state.Best = best
		case "reference":
			c.state.Reference = &reference
		case "dns-ping":
			c.state.Pings = pings
		case "dns-test":
			c.state.Preview = preview
		}
	}
	// A check interrupted by process exit has no independent failure
	// to preserve across recovery. Report the more specific exit below.
	if r.Action == "check" && c.proc != nil && processExit(c.proc) != nil {
		err = nil
	}
	switch r.Action {
	case "stop":
		c.endAutoLocked()
		if len(c.state.DNS) == 0 {
			c.manualDNSLocked()
		}
	case "start":
		if err == nil || c.state.Active == nil {
			c.endAutoLocked()
		}
	case "recover":
		if c.state.Active == nil {
			c.endAutoLocked()
		}
		if len(c.state.DNS) == 0 {
			c.state.AutoDNS = nil
		}
	case "dns", "dns-off":
		if err == nil {
			c.manualDNSLocked()
		}
	}
	if r.Action == "recover" && c.state.Error != "" {
		err = errors.Join(errors.New(c.state.Error), err)
	}
	if err != nil {
		c.state.Error = err.Error()
	} else {
		c.state.Message = msg
	}
	if c.state.Busy == "stop" {
		c.stopErr = err
	}
	now := time.Now()
	success := err == nil && ctx.Err() == nil
	c.finishReserveLocked(r, success, now)
	c.updateLatencyLocked(r, success, now)
	c.state.Ready = ready
	c.state.Progress, c.state.Busy = "", ""
	c.cancel()
	close(c.done)
	c.reapLocked()
}

// Only an explicit stop or shutdown should release both resources. Profile
// switches and trial runs use stop so they keep the current DNS configuration.
func (c *Controller) stopAll() error {
	return errors.Join(c.stop(), c.releaseDNS())
}

func (c *Controller) stop() error {
	c.mu.Lock()
	p := c.proc
	c.mu.Unlock()
	if p == nil {
		return nil
	}
	if err := p.Stop(); err != nil {
		// A delayed exit after a requested stop is not a crash. In
		// particular, do not restart an unverified trial profile.
		c.mu.Lock()
		c.canRecover = false
		c.stopPending = true
		c.mu.Unlock()
		return err
	}
	c.mu.Lock()
	c.proc, c.state.Active = nil, nil
	c.stopPending = false
	c.clearCheckLocked()
	c.mu.Unlock()
	return nil
}

func (c *Controller) start(ctx context.Context, sel profiles.Selection) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	p, err := c.sys.Launch(ctx, sel)
	if err != nil {
		return err
	}
	c.mu.Lock()
	c.proc, c.state.Active = p, &sel
	c.stopPending = false
	c.clearCheckLocked()
	c.mu.Unlock()
	if c.sys.Recover {
		go func() {
			<-p.Done()
			c.mu.Lock()
			defer c.mu.Unlock()
			c.reapLocked()
		}()
	}
	return nil
}

func (c *Controller) restore(original *profiles.Selection) error {
	if err := c.stop(); err != nil {
		return err
	}
	c.mu.Lock()
	closing := c.closed
	c.mu.Unlock()
	if original != nil && !closing {
		c.progress("Возвращаем предыдущий профиль…")
		if err := c.start(context.Background(), *original); err != nil {
			return fmt.Errorf("не удалось вернуть предыдущий профиль: %w", err)
		}
	}
	return nil
}

func (c *Controller) probe(ctx context.Context, services []string, rounds int) (probe.Report, error) {
	if err := ctx.Err(); err != nil {
		return probe.Report{}, err
	}
	report := c.sys.Probe(ctx, services, rounds)
	if ctx.Err() != nil {
		return probe.Report{}, ctx.Err()
	}
	if !tune.Complete(report, services, rounds) || (slices.Contains(services, "ai") && !completeAI(report)) {
		return probe.Report{}, errors.New("Получены неполные данные проверки. Повторите замер")
	}
	return report, nil
}

func (c *Controller) measure(ctx context.Context, profile string, services []string, rounds int) (probe.Report, error) {
	report, err := c.probe(ctx, services, rounds)
	if err != nil {
		return probe.Report{}, err
	}
	return c.record(profile, report)
}

func (c *Controller) record(profile string, report probe.Report) (probe.Report, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.proc != nil {
		select {
		case <-c.proc.Done():
			return probe.Report{}, errors.New("Движок остановился во время проверки")
		default:
		}
	}
	c.state.Measurements = append(c.state.Measurements, Measurement{profile, report})
	return report, nil
}

func (c *Controller) compare(ctx context.Context, services []string, original *profiles.Selection, options []profiles.Option) (choice string, err error) {
	if err = c.stop(); err != nil {
		return "", err
	}
	defer func() {
		if problem := c.restore(original); problem != nil {
			err = errors.Join(err, problem)
		}
	}()
	baseline, reports, err := c.screen(ctx, services, options, &tuneTrial{}, nil)
	if err != nil {
		return "", err
	}
	best, choice := baseline, Direct
	for i, candidate := range reports {
		if probe.Better(candidate, baseline) && probe.Better(candidate, best) {
			best, choice = candidate, options[i].ID
		}
	}
	if best.Passed == 0 {
		choice = "none"
	}
	return choice, nil
}

// Close cancels outstanding work and never restarts a profile on shutdown.
func (c *Controller) Close() error {
	c.closeMu.Lock()
	defer c.closeMu.Unlock()
	c.mu.Lock()
	c.closed = true
	stopping := c.state.Busy == "stop"
	done := c.done
	if c.cancel != nil {
		c.cancel()
	}
	c.mu.Unlock()
	if done != nil {
		<-done
	}
	if stopping {
		// The worker already attempted both cleanups. Running the same
		// Windows rollback twice can exceed the desktop's quit timeout.
		return c.stopErr
	}
	return c.stopAll()
}

// A cancelled launch can include a separate cleanup or rollback failure.
// Suppress cancellation only when every underlying error was cancellation.
func cancelled(err error) bool {
	if err == nil || err == context.Canceled || err == context.DeadlineExceeded {
		return true
	}
	if joined, ok := err.(interface{ Unwrap() []error }); ok {
		for _, part := range joined.Unwrap() {
			if !cancelled(part) {
				return false
			}
		}
		return true
	}
	if next := errors.Unwrap(err); next != nil {
		return cancelled(next)
	}
	return false
}
