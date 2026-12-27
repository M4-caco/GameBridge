package main

import "testing"

func TestInviteRoundTrip(t *testing.T) {
	in := Invite{Name: "Vagabundo", Addrs: inviteAddrs("192.168.0.10", Remote{IPv6: "2804::1", Public: "200.1.2.3", Router: "200.1.2.3"}), Pin: "0427"}
	if len(in.Addrs) != 3 || in.Addrs[0] != "192.168.0.10" {
		t.Fatalf("addrs %v", in.Addrs)
	}
	code := encodeInvite(in)
	got, err := decodeInvite("  " + code[:20] + "\n" + code[20:] + " ") // wrapped by a chat app
	if err != nil || got.Pin != "0427" || got.Name != "Vagabundo" || len(got.Addrs) != 3 {
		t.Fatalf("got %+v %v", got, err)
	}
	if _, err := decodeInvite("PRO2SIR-bGl4bw"); err == nil {
		t.Fatal("garbage must be rejected")
	}
	if a := inviteAddrs("", Remote{Public: "100.70.0.1", Router: "100.70.0.1", CGNAT: true}); len(a) != 0 {
		t.Fatalf("CGNAT public address must not be offered: %v", a)
	}
}

func TestParseMoonlightList(t *testing.T) {
	out := "Name, ID, HDR Support, App Collection Game, Hidden, Direct Launch, Boxart URL\n" +
		"\"Hogwarts Legacy\",1,false,false,false,false,\"file:///a.png\"\n" +
		"\"Escondido\",2,false,false,true,false,\"\"\n" +
		"\"Jogo, com vírgula \"\"x\"\"\",3,false,false,false,false,\"\"\n"
	got := parseMoonlightList(out)
	if len(got) != 2 || got[0] != "Hogwarts Legacy" || got[1] != `Jogo, com vírgula "x"` {
		t.Fatalf("got %q", got)
	}
	if moonlightHost("2804::1") != "[2804::1]" || moonlightHost("192.168.0.2") != "192.168.0.2" {
		t.Fatal("moonlightHost")
	}
}
