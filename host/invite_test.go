package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestInviteRoundTrip(t *testing.T) {
	in := Invite{Addrs: inviteAddrs("192.168.0.10", Remote{IPv6: "2804:d55::1", Public: "200.1.2.3", Router: "200.1.2.3"}), Pin: "0427"}
	code := encodeInvite(in)
	if len(code) > 60 {
		t.Fatalf("code too long: %d", len(code))
	}
	// the whole chat message, wrapped, in lower case, with the installer link and text after the code
	msg := "Instale https://x/PRO2SIR-Setup.exe e cole:\n" + strings.ToLower(code[:20]) + "\n" + code[20:] + "\nate mais"
	got, err := decodeInvite(msg)
	if err != nil || got.Pin != "0427" || strings.Join(got.Addrs, " ") != "192.168.0.10 2804:d55::1 200.1.2.3" {
		t.Fatalf("got %+v %v", got, err)
	}
	for _, addrs := range [][]string{{"192.168.0.10"}, {"2804::1"}, {"200.1.2.3"}, {"192.168.0.10", "2804::1"}} {
		got, err := decodeInvite(encodeInvite(Invite{Addrs: addrs, Pin: "9999"}))
		if err != nil || got.Pin != "9999" || strings.Join(got.Addrs, " ") != strings.Join(addrs, " ") {
			t.Fatalf("%v: got %+v %v", addrs, got, err)
		}
	}
	bad := []byte(code)
	bad[15] ^= 1
	for _, s := range []string{"", "PRO2SIR-", "PRO2SIR-Setup.exe", code[:len(code)-3], string(bad)} {
		if i, err := decodeInvite(s); err == nil {
			t.Fatalf("%q must be rejected, got %+v", s, i)
		}
	}
	if a := inviteAddrs("", Remote{Public: "100.70.0.1", Router: "100.70.0.1", CGNAT: true}); len(a) != 0 {
		t.Fatalf("CGNAT public address must not be offered: %v", a)
	}
}

func TestMoonlightSettings(t *testing.T) {
	ini := "[General]\ncertificate=\"@ByteArray(-----BEGIN CERTIFICATE-----\\nAAA\\n-----END CERTIFICATE-----\\n)\"\nkey=\"@ByteArray(KEY)\"\n\n" +
		"[hosts]\n1\\srvcert=@ByteArray()\n2\\srvcert=\"@ByteArray(SRV\\n2)\"\nsize=2\n"
	if c := iniBytes(ini, "certificate"); len(c) != 1 || c[0] != "-----BEGIN CERTIFICATE-----\nAAA\n-----END CERTIFICATE-----\n" {
		t.Fatalf("certificate %q", c)
	}
	if c := iniBytes(ini, "srvcert"); len(c) != 2 || c[1] != "SRV\n2" {
		t.Fatalf("srvcert %q", c)
	}
	// Moonlight only recognizes an IPv6 host written with brackets and port
	if moonlightHost("2804::1") != "[2804::1]:47989" || moonlightHost("192.168.0.2") != "192.168.0.2:47989" {
		t.Fatal("moonlightHost")
	}
}

func TestInstallerRole(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.json")
	c := defaultConfig()
	c.SunshineUser = "keep"
	if err := SaveConfig(p, c); err != nil {
		t.Fatal(err)
	}
	if err := saveRole(p, true); err != nil {
		t.Fatal(err)
	}
	got, err := LoadConfig(p)
	if err != nil || !got.GuestOnly || got.SunshineUser != "keep" {
		t.Fatalf("%+v %v", got, err)
	}
	os.Remove(p)
}

func TestOnlyNewestPINIsAnswered(t *testing.T) {
	a := &App{}
	first := a.useOnlyPIN("1111")
	if !first() {
		t.Fatal("must be live")
	}
	if second := a.useOnlyPIN("2222"); first() || !second() {
		t.Fatal("a newer code must replace the older one")
	}
}

func TestNeeds(t *testing.T) {
	ids := func(l []Need) (all, missing string) {
		for _, n := range l {
			all += n.ID + " "
			if !n.OK {
				missing += n.ID + " "
			}
		}
		return
	}
	p := pcParts{Service: true, VirtualDisplay: true, Gamepad: false, Audio: true, WindowsBuild: 26100,
		GPUs: []gpuDriver{{"Microsoft Basic Display Adapter", "Microsoft", "6-21-2006"}, {"NVIDIA GeForce RTX 4060", "NVIDIA", "12-5-2026"}}}
	all, missing := ids(needs(false, p))
	if all != "service display gamepad audio remote gpu windows " || missing != "gamepad remote " {
		t.Fatalf("host: %q missing %q", all, missing)
	}
	for _, n := range needs(false, p) {
		if n.ID == "gpu" && n.Desc != "NVIDIA GeForce RTX 4060, driver de 12/2026" {
			t.Fatalf("gpu: %q", n.Desc)
		}
	}
	// a weak PC on an old Windows with only the generic graphics driver
	all, missing = ids(needs(true, pcParts{WindowsBuild: 17763, GPUs: p.GPUs[:1]}))
	if all != "remote gpu windows " || missing != all {
		t.Fatalf("guest: %q missing %q", all, missing)
	}
}

// The service said "ok" to the PIN but refused the device: the approver must offer the PIN again, not give up,
// and must stop after a few refusals.
func TestApproveRetriesRefusedPairing(t *testing.T) {
	pins, acceptAt := 0, 3
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case !fakeHostAuth(w, r, "a", "b"):
		case r.URL.Path == "/api/pin":
			pins++
			w.Write([]byte(`{"status":true}`))
		case pins >= acceptAt:
			w.Write([]byte(`{"named_certs":[{"uuid":"old"},{"uuid":"new"}]}`))
		default:
			w.Write([]byte(`{"named_certs":[{"uuid":"old"}]}`))
		}
	}))
	defer srv.Close()
	s, _ := NewSunshine(strings.Replace(srv.URL, "127.0.0.1", "localhost", 1), "a", "b")
	s.acceptWait = 20 * time.Millisecond
	live := func() bool { return true }
	if got, err := s.ApprovePairings("1", "x", time.Now().Add(time.Minute), time.Millisecond, live); err != nil || len(got) != 1 || pins != 3 {
		t.Fatalf("got %v %v after %d", got, err, pins)
	}
	pins, acceptAt = 0, 99
	if got, err := s.ApprovePairings("1", "x", time.Now().Add(time.Minute), time.Millisecond, live); err == nil || len(got) != 0 || pins != 5 {
		t.Fatalf("got %v %v after %d", got, err, pins)
	}
}
