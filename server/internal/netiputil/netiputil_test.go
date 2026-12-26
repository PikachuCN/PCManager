package netiputil

import "testing"

func TestIPClassificationAndGeoLookup(t *testing.T) {
	if !IsPrivateIP("192.168.1.10") || !IsPrivateIP("10.0.0.1") || !IsPrivateIP("100.64.0.1") {
		t.Fatal("expected private/CGNAT IPs to be classified private")
	}
	if IsPublicIP("192.168.1.10") || IsPublicIP("100.64.1.2") {
		t.Fatal("private/CGNAT IP must not be classified public")
	}
	if !IsPublicIP("114.114.114.114") {
		t.Fatal("expected 114.114.114.114 to be public")
	}

	chosen, changed := SelectPreferredPublicIP("114.114.114.114", "10.0.0.5")
	if chosen != "114.114.114.114" || changed {
		t.Fatalf("private IP must not clobber existing public IP: chosen=%q changed=%v", chosen, changed)
	}

	geo := NewGeoResolver("")
	if loc := geo.Lookup("192.168.10.2"); loc != "局域网" {
		t.Fatalf("expected 局域网, got %q", loc)
	}
	if loc := geo.Lookup("127.0.0.1"); loc != "本机环回" {
		t.Fatalf("expected 本机环回, got %q", loc)
	}
}
