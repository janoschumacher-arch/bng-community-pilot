//go:build windows

package dptransport

import (
	"bytes"
	"encoding/binary"
	"net"
	"syscall"
	"unsafe"
)

// Check the client direction of this accepted socket, not the listener's PID.
// The two IPv4 addresses can be different members of 127.0.0.0/8.
func ownsLocalClient(conn *net.TCPConn, pid int) bool {
	if conn == nil || pid <= 0 || uint64(pid) > 0xffffffff {
		return false
	}
	client, _ := conn.RemoteAddr().(*net.TCPAddr)
	server, _ := conn.LocalAddr().(*net.TCPAddr)
	for _, a := range []*net.TCPAddr{client, server} {
		if a == nil || a.IP.To4() == nil || !a.IP.IsLoopback() || a.Zone != "" || a.Port < 1 || a.Port > 65535 {
			return false
		}
	}
	raw, err := conn.SyscallConn()
	if err != nil {
		return false
	}
	// Pin the accepted socket during the lookup. TCPAddr values alone can
	// outlive a closed connection and the OS can reuse the endpoints.
	match := false
	err = raw.Control(func(uintptr) {
		match = clientRowMatches(localTCPTable(), client, server, uint32(pid))
	})
	return err == nil && match
}

func localTCPTable() []byte {
	const loadLibrarySearchSystem32 = 0x800
	const tcpTableOwnerPIDConnections = 4
	load := syscall.NewLazyDLL("kernel32.dll").NewProc("LoadLibraryExW")
	if load.Find() != nil {
		return nil
	}
	name, _ := syscall.UTF16PtrFromString("iphlpapi.dll")
	h, _, _ := load.Call(uintptr(unsafe.Pointer(name)), 0, loadLibrarySearchSystem32)
	if h == 0 {
		return nil
	}
	defer syscall.FreeLibrary(syscall.Handle(h))
	proc, err := syscall.GetProcAddress(syscall.Handle(h), "GetExtendedTcpTable")
	if err != nil {
		return nil
	}
	// The number of connections can change between sizing and retrieval.
	size := uint32(8192)
	for attempts := 0; attempts < 3 && size <= 16<<20; attempts++ {
		buf := make([]byte, size)
		status, _, _ := syscall.SyscallN(proc, uintptr(unsafe.Pointer(&buf[0])),
			uintptr(unsafe.Pointer(&size)), 0, syscall.AF_INET, tcpTableOwnerPIDConnections, 0)
		if status == 0 && size <= uint32(len(buf)) {
			return buf[:size]
		}
		if status != uintptr(syscall.ERROR_INSUFFICIENT_BUFFER) || size <= uint32(len(buf)) {
			break
		}
	}
	return nil
}

func clientRowMatches(table []byte, client, server *net.TCPAddr, pid uint32) bool {
	// MIB_TCPTABLE_OWNER_PID starts with a count, then six DWORDs per
	// IPv4 row. Only addresses and the low two port bytes use network order.
	const rowSize, established = 24, 5
	if len(table) < 4 || binary.LittleEndian.Uint32(table) > uint32((len(table)-4)/rowSize) {
		return false
	}
	found := false
	n := binary.LittleEndian.Uint32(table)
	table = table[4:]
	for ; n > 0; n-- {
		row := table[:rowSize]
		table = table[rowSize:]
		if bytes.Equal(row[4:8], client.IP.To4()) && int(binary.BigEndian.Uint16(row[8:10])) == client.Port &&
			bytes.Equal(row[12:16], server.IP.To4()) && int(binary.BigEndian.Uint16(row[16:18])) == server.Port {
			if found || binary.LittleEndian.Uint32(row) != established || binary.LittleEndian.Uint32(row[20:]) != pid {
				return false
			}
			found = true
		}
	}
	return found
}
