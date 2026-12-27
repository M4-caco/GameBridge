package main

import (
	"bytes"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Away from home without a VPN: the streaming service asks the router to open its ports (UPnP) and the phone
// connects to the home's public address. That only works when the router's internet address is the real public
// one; with CGNAT (the operator shares one address among many homes) nothing from outside reaches the router.
type Remote struct {
	Public  string `json:"public"`  // this home's public IPv4, as a STUN server sees it ("" = unknown)
	Router  string `json:"router"`  // the internet address the router itself reports over UPnP ("" = no UPnP answer)
	IPv6    string `json:"ipv6"`    // a global IPv6 of this PC (reachable directly when the router lets it in)
	CGNAT   bool   `json:"cgnat"`   // router address is private or differs from the public one: IPv4 from outside can't work
	Checked string `json:"checked"` // when this was measured (RFC 3339)
}

// Usable reports the address the phone should try from outside: the public IPv4 unless CGNAT blocks it.
func (r Remote) Usable() string {
	if r.Public != "" && !r.CGNAT {
		return r.Public
	}
	return ""
}

var (
	remoteMu   sync.Mutex
	lastRemote Remote
)

func currentRemote() Remote {
	remoteMu.Lock()
	defer remoteMu.Unlock()
	return lastRemote
}

// watchRemote measures now and every 10 minutes (the public address can change).
func watchRemote() {
	for {
		r := Remote{Checked: time.Now().Format(time.RFC3339), IPv6: stableIPv6()}
		if r.IPv6 == "" {
			r.IPv6 = globalIPv6(net.InterfaceAddrs)
		}
		r.Public, _ = stunPublicIPv4("stun.moonlight-stream.org:3478")
		r.Router, _ = upnpExternalIP()
		r.CGNAT = isCGNAT(r.Router, r.Public)
		remoteMu.Lock()
		lastRemote = r
		remoteMu.Unlock()
		time.Sleep(10 * time.Minute)
	}
}

// isCGNAT: the router's own internet address is private/shared, or isn't the address the internet sees.
func isCGNAT(router, public string) bool {
	ip := net.ParseIP(router)
	if ip == nil {
		return false // no UPnP answer: can't tell
	}
	return ip.IsPrivate() || sharedNet.Contains(ip) || (public != "" && router != public)
}

// sharedNet is the address range of operators' CGNAT, also used by Tailscale.
var _, sharedNet, _ = net.ParseCIDR("100.64.0.0/10")

// firstIP returns this PC's first address that ok accepts, or "".
func firstIP(addrs func() ([]net.Addr, error), ok func(net.IP) bool) string {
	list, err := addrs()
	if err != nil {
		return ""
	}
	for _, a := range list {
		if n, isNet := a.(*net.IPNet); isNet && ok(n.IP) {
			return n.IP.String()
		}
	}
	return ""
}

// globalIPv6 picks any public IPv6 of this PC (fallback for stableIPv6; may be a temporary one).
func globalIPv6(addrs func() ([]net.Addr, error)) string {
	return firstIP(addrs, func(ip net.IP) bool { return ip.To4() == nil && ip.IsGlobalUnicast() && !ip.IsPrivate() })
}

// stunPublicIPv4 asks a STUN server (RFC 5389 binding request) which IPv4 address our packets come from.
func stunPublicIPv4(server string) (string, error) {
	c, err := net.DialTimeout("udp4", server, 3*time.Second)
	if err != nil {
		return "", err
	}
	defer c.Close()
	req := make([]byte, 20)
	binary.BigEndian.PutUint16(req[0:], 0x0001) // binding request, no attributes
	binary.BigEndian.PutUint32(req[4:], stunMagic)
	if _, err := rand.Read(req[8:20]); err != nil {
		return "", err
	}
	buf := make([]byte, 1500)
	for try := 0; try < 3; try++ {
		c.SetDeadline(time.Now().Add(2 * time.Second))
		if _, err = c.Write(req); err != nil {
			continue
		}
		var n int
		if n, err = c.Read(buf); err != nil {
			continue
		}
		if n >= 20 && bytes.Equal(buf[8:20], req[8:20]) {
			return parseStunAddr(buf[:n])
		}
	}
	if err == nil {
		err = errors.New("sem resposta do STUN")
	}
	return "", err
}

const stunMagic = 0x2112A442

// parseStunAddr reads the IPv4 from XOR-MAPPED-ADDRESS (or plain MAPPED-ADDRESS) in a binding response.
func parseStunAddr(msg []byte) (string, error) {
	if len(msg) < 20 || binary.BigEndian.Uint16(msg[0:]) != 0x0101 {
		return "", errors.New("resposta STUN inválida")
	}
	end := 20 + int(binary.BigEndian.Uint16(msg[2:]))
	if end > len(msg) {
		end = len(msg)
	}
	for p := 20; p+4 <= end; {
		typ, l := binary.BigEndian.Uint16(msg[p:]), int(binary.BigEndian.Uint16(msg[p+2:]))
		v := p + 4
		if v+l > end {
			break
		}
		if (typ == 0x0020 || typ == 0x0001) && l >= 8 && msg[v+1] == 0x01 { // family IPv4
			ip := make(net.IP, 4)
			copy(ip, msg[v+4:v+8])
			if typ == 0x0020 {
				binary.BigEndian.PutUint32(ip, binary.BigEndian.Uint32(ip)^stunMagic)
			}
			return ip.String(), nil
		}
		p = v + (l+3)&^3 // attributes are padded to 4 bytes
	}
	return "", errors.New("STUN sem endereço")
}

// upnpExternalIP asks the router (UPnP IGD) which internet address it has.
func upnpExternalIP() (string, error) {
	loc, err := ssdpGateway()
	if err != nil {
		return "", err
	}
	cl := &http.Client{Timeout: 4 * time.Second}
	resp, err := cl.Get(loc)
	if err != nil {
		return "", err
	}
	desc, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	resp.Body.Close()
	svc, ctrl := wanService(string(desc))
	if ctrl == "" {
		return "", errors.New("roteador sem serviço WAN")
	}
	base, _ := url.Parse(loc)
	cu, err := base.Parse(ctrl)
	if err != nil {
		return "", err
	}
	body := `<?xml version="1.0"?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/" s:encodingStyle="http://schemas.xmlsoap.org/soap/encoding/"><s:Body><u:GetExternalIPAddress xmlns:u="` + svc + `"/></s:Body></s:Envelope>`
	req, _ := http.NewRequest("POST", cu.String(), strings.NewReader(body))
	req.Header.Set("Content-Type", `text/xml; charset="utf-8"`)
	req.Header.Set("SOAPAction", `"`+svc+`#GetExternalIPAddress"`)
	resp, err = cl.Do(req)
	if err != nil {
		return "", err
	}
	out, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	resp.Body.Close()
	if m := regexp.MustCompile(`<NewExternalIPAddress>\s*([0-9.]+)\s*</NewExternalIPAddress>`).FindSubmatch(out); m != nil {
		return string(m[1]), nil
	}
	return "", errors.New("roteador não informou o endereço")
}

// ssdpGateway finds the router's UPnP description URL.
func ssdpGateway() (string, error) {
	c, err := net.ListenPacket("udp4", ":0")
	if err != nil {
		return "", err
	}
	defer c.Close()
	dst := &net.UDPAddr{IP: net.IPv4(239, 255, 255, 250), Port: 1900}
	msg := "M-SEARCH * HTTP/1.1\r\nHOST: 239.255.255.250:1900\r\nMAN: \"ssdp:discover\"\r\nMX: 2\r\nST: urn:schemas-upnp-org:device:InternetGatewayDevice:1\r\n\r\n"
	if _, err := c.WriteTo([]byte(msg), dst); err != nil {
		return "", err
	}
	c.SetDeadline(time.Now().Add(3 * time.Second))
	buf := make([]byte, 2048)
	for {
		n, _, err := c.ReadFrom(buf)
		if err != nil {
			return "", errors.New("roteador não respondeu ao UPnP")
		}
		if m := regexp.MustCompile(`(?im)^location:\s*(\S+)`).FindSubmatch(buf[:n]); m != nil {
			return string(m[1]), nil
		}
	}
}

// wanService finds the WANIPConnection/WANPPPConnection service type and control URL in a device description.
func wanService(desc string) (svcType, controlURL string) {
	for _, s := range regexp.MustCompile(`(?s)<service>(.*?)</service>`).FindAllStringSubmatch(desc, -1) {
		t := regexp.MustCompile(`<serviceType>\s*(.*?)\s*</serviceType>`).FindStringSubmatch(s[1])
		u := regexp.MustCompile(`<controlURL>\s*(.*?)\s*</controlURL>`).FindStringSubmatch(s[1])
		if t != nil && u != nil && (strings.Contains(t[1], ":WANIPConnection:") || strings.Contains(t[1], ":WANPPPConnection:")) {
			return t[1], u[1]
		}
	}
	return "", ""
}
