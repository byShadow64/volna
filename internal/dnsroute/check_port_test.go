package dnsroute

import (
	"errors"
	"strings"
	"testing"
)

func TestCheckPortReleasesBothSockets(t *testing.T) {
	var port int
	addr, err := checkPort(func(choose func(string) Route) (*Server, error) {
		if choose("example.org").valid() {
			t.Fatal("diagnostic would forward queries")
		}
		s, err := listen(0, nil, choose)
		if err != nil {
			t.Fatal(err)
		}
		port = int(s.Addr().Port())
		return s, nil
	})
	if err != nil || addr == "" {
		t.Fatal(addr, err)
	}
	reuse, err := listen(port, nil, func(string) Route { return Route{} })
	if err != nil {
		t.Fatal(err)
	}
	defer reuse.Close()
	if reuse.Addr().Addr().String() != addr {
		t.Fatal("diagnostic retained a socket")
	}
}
func TestCheckPortNeverSubstitutesRandomPort(t *testing.T) {
	addr, err := checkPort(func(func(string) Route) (*Server, error) { return nil, errListen })
	if addr != "" || !errors.Is(err, errListen) || !strings.Contains(err.Error(), "На другом порту") {
		t.Fatal(addr, err)
	}
}
