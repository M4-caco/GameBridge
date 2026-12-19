package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestBuildOfAndLatest(t *testing.T) {
	if buildOf("1.0.57") != 57 || buildOf("1.0.0") != 0 || buildOf("dev") != 0 {
		t.Fatal("buildOf")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/version.txt" {
			w.WriteHeader(404)
			return
		}
		w.Write([]byte("58\n"))
	}))
	defer srv.Close()
	old := updateBase
	updateBase = srv.URL + "/"
	defer func() { updateBase = old }()
	if n, err := latestBuild(); err != nil || n != 58 {
		t.Fatalf("latest %d %v", n, err)
	}
	oldV := version
	defer func() { version = oldV }()
	version = "1.0.0"
	if _, _, err := updateNow(func() {}); err == nil {
		t.Fatal("development build must not self-update")
	}
	version = "1.0.58"
	if started, latest, err := updateNow(func() { t.Fatal("quit on newest build") }); started || latest != 58 || err != nil {
		t.Fatalf("already newest: %v %d %v", started, latest, err)
	}
}
