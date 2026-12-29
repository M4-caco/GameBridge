package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPhoneArt(t *testing.T) {
	_, app := newTestUI(t)
	exe := filepath.Join(t.TempDir(), "jogo.exe")
	os.WriteFile(exe, nil, 0o600)
	if err := app.AddGame("Pokémon & Cia", exe); err != nil {
		t.Fatal(err)
	}
	h := app.artHandler("segredo")
	send := func(method, uri, body, token string) *httptest.ResponseRecorder {
		r, w := httptest.NewRequest(method, uri, bytes.NewReader([]byte(body))), httptest.NewRecorder()
		sum := sha256.Sum256([]byte(body))
		r.Header.Set("X-GB-Sign", sign(token, method+" "+uri+" "+hex.EncodeToString(sum[:])))
		h.ServeHTTP(w, r)
		return w
	}
	list := func() (n int64) {
		var out map[string]map[string]int64
		if w := send("GET", "/art/list", "", "segredo"); w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil {
			t.Fatal(w.Code, w.Body)
		}
		return out["Pokémon & Cia"]["hero"]
	}
	pic := func(w int) string {
		var b bytes.Buffer
		png.Encode(&b, image.NewGray(image.Rect(0, 0, w, 9)))
		return b.String()
	}
	q, now := "/art?kind=hero&name="+url.QueryEscape("Pokémon & Cia"), time.Now().UnixMilli()-10000
	at := func(ms int64) string { return fmt.Sprintf("%s&at=%d", q, now+ms) }
	if w := send("POST", at(0), pic(16), "outro"); w.Code != 403 || list() != 0 {
		t.Fatal("wrong token", w.Code)
	}
	if w := send("POST", at(0), "not a picture", "segredo"); w.Code != 400 || list() != 0 {
		t.Fatal("not a picture", w.Code)
	}
	send("POST", at(0), pic(16), "segredo")
	if w := send("GET", q, "", "segredo"); list() != now || w.Body.String() != pic(16) {
		t.Fatal("the picture must be there", w.Code)
	}
	if send("POST", at(-5), pic(20), "segredo"); list() != now { // an older choice, or the same request again
		t.Fatal("an older choice must not win")
	}
	if send("POST", at(5), "", "segredo"); list() != -(now+5) || send("GET", q, "", "segredo").Code != 404 {
		t.Fatal("back to the automatic one")
	}
	send("POST", at(9), pic(20), "segredo")
	if err := app.SetTitle("Custom:"+exe, "Pokopia"); err != nil || stamp(ownArt(app.path, "hero", "Pokopia")) != now+9 {
		t.Fatal("the pictures must follow the game's new name", err)
	}
}
