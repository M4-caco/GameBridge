package main

import (
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
)

// The window's script may only use endpoints the server has and elements the page has.
func TestPageMatchesServer(t *testing.T) {
	u, _ := newTestUI(t)
	calls := regexp.MustCompile(`api\("(/api/[\w/]+?)/?"(,| \+|\))`).FindAllStringSubmatch(indexHTML, -1)
	if len(calls) < 30 {
		t.Fatalf("only %d calls found: did the page change how it calls the server?", len(calls))
	}
	for _, c := range calls {
		path, method := c[1], "POST"
		if c[2] == ")" {
			method = "GET"
		}
		if c[2] == " +" { // "/api/sunshine/" + the button's data-act
			path += "/install"
		}
		r := httptest.NewRequest(method, path, strings.NewReader("{}"))
		r.Host = u.addr
		w := httptest.NewRecorder()
		u.Handler().ServeHTTP(w, r)
		if w.Code != 403 { // no token: an existing endpoint refuses, an unknown one is 404 or 405
			t.Errorf("%s %s: %d", method, path, w.Code)
		}
	}
	for _, m := range regexp.MustCompile(`\$\("#([\w-]+)"\)|data-(?:goto|tab)="([\w-]+)"`).FindAllStringSubmatch(indexHTML, -1) {
		if id := m[1] + m[2]; !strings.Contains(indexHTML, ` id="`+id+`"`) {
			t.Errorf("the page has no element #%s", id)
		}
	}
}
