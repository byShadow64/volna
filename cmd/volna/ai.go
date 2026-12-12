package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"unicode/utf8"

	"github.com/byShadow64/volna/internal/native"
	"github.com/byShadow64/volna/internal/probe"
)

type aiRequest struct {
	action string
	port   uint16
}

type aiReply struct {
	AI       *probe.Report     `json:"ai,omitempty"`
	Families map[string]string `json:"families,omitempty"`
	PAC      string            `json:"pac,omitempty"`
	Error    string            `json:"error"`
}

type aiHub interface {
	StartAI(map[string]string) (*native.Session, error)
	Address() string
	Close() error
}

type aiWindow struct {
	direct func(context.Context) (probe.Report, map[string]string)
	ssh    func(context.Context) probe.Report
	local  func(context.Context, uint16) probe.Report
	listen func() (aiHub, error)
	active aiHub
}

// The separate window never initializes the desktop controller, saved
// selections, Windows engine, system mutex or DNS rules.
func runAI(args []string, in io.Reader, out io.Writer) error {
	if len(args) != 1 || args[0] != "--ai-window" {
		return errors.New("invalid")
	}
	w := aiWindow{
		direct: probe.CheckAIDirect, ssh: probe.CheckAIProxy, local: probe.CheckAILocal,
		listen: func() (aiHub, error) { return native.ListenAI() },
	}
	return w.serve(in, out)
}

const maxAICommand = 1024

// Decode exact, unique keys. A struct decoder would also accept "Action",
// duplicate fields and a null port. The zero request never runs a probe.
func decodeAI(line []byte) aiRequest {
	if len(line) > maxAICommand || !utf8.Valid(line) {
		return aiRequest{}
	}
	dec := json.NewDecoder(bytes.NewReader(line))
	if token, err := dec.Token(); err != nil || token != json.Delim('{') {
		return aiRequest{}
	}
	var req aiRequest
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			return aiRequest{}
		}
		switch key {
		case "action":
			if req.action != "" || dec.Decode(&req.action) != nil || req.action == "" {
				return aiRequest{}
			}
		case "port":
			if req.port != 0 || dec.Decode(&req.port) != nil || req.port < 1024 {
				return aiRequest{}
			}
		default:
			return aiRequest{}
		}
	}
	if end, err := dec.Token(); err != nil || end != json.Delim('}') || dec.Decode(new(any)) != io.EOF {
		return aiRequest{}
	}
	switch req.action {
	case "ai-local":
		if req.port != 0 {
			return req
		}
	case "ai-auto", "ai-ssh", "quit":
		if req.port == 0 {
			return req
		}
	}
	return aiRequest{}
}

func readAI(ctx context.Context, in io.Reader, commands chan<- aiRequest) (bool, error) {
	reader := bufio.NewReaderSize(in, maxAICommand+5) // BOM and CRLF
	for first := true; ; first = false {
		line, err := reader.ReadSlice('\n')
		if err == io.EOF && len(line) == 0 {
			return false, nil
		}
		// Reject an oversized line as a unit, including any valid-looking tail.
		for err == bufio.ErrBufferFull {
			_, err = reader.ReadSlice('\n')
			line = nil
		}
		if err != nil && err != io.EOF {
			return false, err
		}
		line = bytes.TrimSuffix(bytes.TrimSuffix(line, []byte("\n")), []byte("\r"))
		if first {
			line = bytes.TrimPrefix(line, []byte("\xef\xbb\xbf"))
		}
		req := decodeAI(line)
		if req.action == "quit" {
			return true, nil
		}
		select {
		case commands <- req:
		case <-ctx.Done():
			return false, nil
		}
	}
}

func (w *aiWindow) serve(in io.Reader, out io.Writer) error {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	// Read one line ahead so closing the window interrupts outstanding
	// HTTP requests. Only this goroutine's caller owns the hub and stdout.
	commands := make(chan aiRequest)
	var quit bool
	var readErr error
	go func() {
		quit, readErr = readAI(ctx, in, commands)
		cancel()
		close(commands)
	}()

	enc := json.NewEncoder(out)
	for req := range commands {
		resp := w.check(ctx, req)
		if req.action != "" && ctx.Err() != nil {
			continue // Never publish an interrupted check or its PAC.
		}
		if err := enc.Encode(resp); err != nil {
			cancel()
			if pipe, ok := in.(io.Closer); ok {
				_ = pipe.Close()
			}
			_ = w.close()
			return err
		}
	}
	if err := w.close(); err != nil {
		return errors.New("route")
	}
	if quit {
		return enc.Encode(struct {
			Quit bool `json:"quit"`
		}{true})
	}
	return readErr
}

func (w *aiWindow) close() error {
	if w.active == nil {
		return nil
	}
	hub := w.active
	w.active = nil
	return hub.Close()
}

func (w *aiWindow) check(ctx context.Context, req aiRequest) aiReply {
	if req.action == "" {
		return aiReply{Error: "invalid"}
	}
	// A repeated check must not keep routes from a previous measurement.
	if w.close() != nil {
		return aiReply{Error: "route"}
	}
	var report probe.Report
	var families map[string]string
	switch req.action {
	case "ai-auto":
		report, families = w.direct(ctx)
	case "ai-local":
		report = w.local(ctx, req.port)
	case "ai-ssh":
		report = w.ssh(ctx)
	}
	resp := aiReply{AI: &report}
	if len(families) == 0 || ctx.Err() != nil {
		return resp
	}
	hub, err := w.listen()
	if err != nil {
		resp.Error = "listen"
		return resp
	}
	if _, err := hub.StartAI(families); err != nil || hub.Address() != "127.0.0.1:19088" {
		_ = hub.Close()
		resp.Error = "route"
		return resp
	}
	w.active = hub
	resp.Families = families
	resp.PAC = "http://127.0.0.1:19088/volna.pac"
	return resp
}
