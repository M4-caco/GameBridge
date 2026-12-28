package main

import "testing"

// The real thing, when the test runs as administrator (as in CI).
func TestAddSiteRule(t *testing.T) {
	if err := addSiteRule(); err != nil {
		if err.Error() == "regra do firewall, etapa 8: Access is denied." {
			t.Skip("needs an administrator")
		}
		t.Fatal(err)
	}
	if ok, blocks := siteAllowed(firewallRules(), longExe()); !ok {
		t.Fatalf("Windows doesn't show the rule (blocked by %v)", blocks)
	}
}
