package main

import (
	"encoding/binary"
	"net"
	"testing"
)

func TestParseStunAddr(t *testing.T) {
	msg := make([]byte, 32)
	binary.BigEndian.PutUint16(msg[0:], 0x0101)
	binary.BigEndian.PutUint16(msg[2:], 12)
	binary.BigEndian.PutUint32(msg[4:], stunMagic)
	binary.BigEndian.PutUint16(msg[20:], 0x0020) // XOR-MAPPED-ADDRESS
	binary.BigEndian.PutUint16(msg[22:], 8)
	msg[25] = 0x01
	binary.BigEndian.PutUint32(msg[28:], binary.BigEndian.Uint32(net.ParseIP("189.10.20.30").To4())^stunMagic)
	if got, err := parseStunAddr(msg); err != nil || got != "189.10.20.30" {
		t.Fatalf("got %q %v", got, err)
	}
}

func TestIsCGNAT(t *testing.T) {
	cases := []struct {
		router, public string
		want           bool
	}{
		{"189.10.20.30", "189.10.20.30", false},
		{"100.70.1.2", "189.10.20.30", true}, // operator's shared range
		{"10.0.0.5", "", true},               // router behind another router
		{"189.10.20.31", "189.10.20.30", true},
		{"", "189.10.20.30", false}, // no UPnP: unknown
	}
	for _, c := range cases {
		if got := isCGNAT(c.router, c.public); got != c.want {
			t.Errorf("isCGNAT(%q,%q)=%v", c.router, c.public, got)
		}
	}
}

func TestWanService(t *testing.T) {
	desc := `<root><device><serviceList><service><serviceType>urn:schemas-upnp-org:service:Layer3Forwarding:1</serviceType><controlURL>/l3f</controlURL></service></serviceList>
<deviceList><device><serviceList><service>
 <serviceType>urn:schemas-upnp-org:service:WANIPConnection:2</serviceType>
 <controlURL>/ctl/IPConn</controlURL></service></serviceList></device></deviceList></device></root>`
	if typ, ctl := wanService(desc); typ != "urn:schemas-upnp-org:service:WANIPConnection:2" || ctl != "/ctl/IPConn" {
		t.Fatalf("got %q %q", typ, ctl)
	}
}

func TestGlobalIPv6(t *testing.T) {
	addrs := func() ([]net.Addr, error) {
		var out []net.Addr
		for _, c := range []string{"fe80::1/64", "fd00::5/64", "192.168.0.2/24", "2804:14c:1:2::10/64"} {
			ip, n, _ := net.ParseCIDR(c)
			n.IP = ip
			out = append(out, n)
		}
		return out, nil
	}
	if got := globalIPv6(addrs); got != "2804:14c:1:2::10" {
		t.Fatalf("got %q", got)
	}
}
