package dnsroute

import (
	"encoding/binary"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	tcpOwnerPIDListener = 3 // TCP_TABLE_OWNER_PID_LISTENER
	udpOwnerPID         = 1 // UDP_TABLE_OWNER_PID
	maxOwnerTableBytes  = 4 << 20
	maxPortOwners       = 6
)

type ownerTable struct {
	label         string
	proc          *windows.LazyProc
	family, class uintptr
	rowSize       int
	addrOffset    int
	portOffset    int
}

// MIB_{UDP,TCP}{,6}ROW_OWNER_PID use DWORD alignment on both 32- and
// 64-bit Windows. The PID is always the last DWORD of the row.
var (
	ipHelper    = windows.NewLazySystemDLL("iphlpapi.dll")
	udpTable    = ipHelper.NewProc("GetExtendedUdpTable")
	tcpTable    = ipHelper.NewProc("GetExtendedTcpTable")
	ownerTables = [...]ownerTable{
		{"UDP4", udpTable, windows.AF_INET, udpOwnerPID, 12, 0, 4},
		{"TCP4", tcpTable, windows.AF_INET, tcpOwnerPIDListener, 24, 4, 8},
		{"UDP6", udpTable, windows.AF_INET6, udpOwnerPID, 28, 0, 20},
		{"TCP6", tcpTable, windows.AF_INET6, tcpOwnerPIDListener, 56, 0, 20},
	}
)

// portOwners is a best-effort diagnostic after all local binds failed.
// Never expose unrelated endpoints, process names or paths.
func portOwners(port int) string {
	if port < 1 || port > 65535 {
		return ""
	}
	var owners []string
	for _, table := range ownerTables {
		owners = table.appendOwners(owners, table.read(), uint16(port))
		if len(owners) == maxPortOwners {
			break
		}
	}
	return strings.Join(owners, ", ")
}

func (t ownerTable) read() []byte {
	if t.proc.Find() != nil {
		return nil
	}
	// A table can grow between calls. Bound both retries and allocation.
	size := uint32(4096)
	for range 3 {
		buf := make([]byte, size)
		status, _, _ := t.proc.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)),
			0, t.family, t.class, 0)
		if status == 0 && size <= uint32(len(buf)) {
			return buf[:size]
		}
		if status != uintptr(windows.ERROR_INSUFFICIENT_BUFFER) || size <= uint32(len(buf)) || size > maxOwnerTableBytes {
			return nil
		}
	}
	return nil
}

func (t ownerTable) appendOwners(owners []string, buf []byte, port uint16) []string {
	if len(buf) < 4 {
		return owners
	}
	count := binary.LittleEndian.Uint32(buf)
	buf = buf[4:]
	if count > uint32(len(buf)/t.rowSize) {
		return owners
	}
	addrSize := 4
	if t.family == windows.AF_INET6 {
		addrSize = 16
	}
	for range count {
		row := buf[:t.rowSize]
		buf = buf[t.rowSize:]
		// Only the first two bytes of the port DWORD are defined, in
		// network byte order. Address bytes are in network order as well.
		if binary.BigEndian.Uint16(row[t.portOffset:]) != port {
			continue
		}
		addr, ok := netip.AddrFromSlice(row[t.addrOffset : t.addrOffset+addrSize])
		if !ok || !dnsBindAddress(addr.Unmap()) {
			continue
		}
		pid := binary.LittleEndian.Uint32(row[t.rowSize-4:])
		if pid == 0 {
			continue
		}
		entry := t.label + " PID " + strconv.FormatUint(uint64(pid), 10)
		if !slices.Contains(owners, entry) {
			owners = append(owners, entry)
			if len(owners) == maxPortOwners {
				break
			}
		}
	}
	return owners
}

func dnsBindAddress(addr netip.Addr) bool {
	if addr.IsUnspecified() || addr == netip.IPv6Loopback() {
		return true
	}
	if !addr.Is4() {
		return false
	}
	ip := addr.As4()
	return ip[0] == 127 && ip[1] == 0 && ip[2] == 0 && ip[3] >= 1 && ip[3] <= 4
}
