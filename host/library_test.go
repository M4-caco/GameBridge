package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
)

// fakeSunshine keeps an app list and re-sorts it by name on every save, like Sunshine does.
func fakeSunshine(t *testing.T, initial ...map[string]any) (*Sunshine, func() []map[string]any) {
	var mu sync.Mutex
	apps := initial
	for i, a := range apps { // the real host gives every app a uuid
		a["uuid"] = fmt.Sprintf("u%d", i)
	}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.Method == "GET" && r.URL.Path == "/api/apps":
			json.NewEncoder(w).Encode(map[string]any{"apps": apps})
		case r.Method == "POST" && r.URL.Path == "/api/apps":
			var in map[string]any
			json.NewDecoder(r.Body).Decode(&in)
			found := false
			for i, a := range apps {
				if in["uuid"] != nil && a["uuid"] == in["uuid"] {
					apps[i], found = in, true
				}
			}
			if !found {
				in["uuid"] = fmt.Sprintf("u%d", len(apps)+100)
				apps = append(apps, in)
			}
			sort.Slice(apps, func(a, b int) bool { return apps[a]["name"].(string) < apps[b]["name"].(string) })
			w.Write([]byte(`{"status":true}`))
		case r.Method == "POST" && r.URL.Path == "/api/apps/delete":
			var in map[string]any
			json.NewDecoder(r.Body).Decode(&in)
			for i, a := range apps {
				if a["uuid"] == in["uuid"] {
					apps = append(apps[:i], apps[i+1:]...)
					break
				}
			}
			w.Write([]byte(`{"status":true}`))
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(srv.Close)
	s, err := NewSunshine(strings.Replace(srv.URL, "127.0.0.1", "localhost", 1), "a", "b")
	if err != nil {
		t.Fatal(err)
	}
	return s, func() []map[string]any { mu.Lock(); defer mu.Unlock(); return append([]map[string]any(nil), apps...) }
}

func TestSyncHidesAndSetsCovers(t *testing.T) {
	s, apps := fakeSunshine(t,
		map[string]any{"name": "Desktop"},
		map[string]any{"name": "DSX", "cmd": "dsx"},
		map[string]any{"name": "NBA 2K27", "detached": []any{"steam://rungameid/1"}, "prep-cmd": []any{"user setting"}},
		map[string]any{"name": "Wallpaper Engine"},
	)
	r, err := s.Sync([]Game{
		{Name: "NBA 2K27", Image: `C:\covers\nba.png`},
		{Name: "Hogwarts Legacy", Image: `C:\covers\hl.png`, Detached: []string{"epic://x"}},
	}, []string{"DSX", "Wallpaper Engine", "Not In Sunshine"})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Removed) != 2 || len(r.Added) != 1 || len(r.Updated) != 1 {
		t.Fatalf("result %+v", r)
	}
	got := map[string]map[string]any{}
	for _, a := range apps() {
		got[a["name"].(string)] = a
	}
	if _, ok := got["DSX"]; ok || got["Wallpaper Engine"] != nil {
		t.Fatal("hidden apps still in Sunshine")
	}
	if got["Desktop"] == nil || got["Desktop"]["virtual-display"] != true || got["Hogwarts Legacy"]["virtual-display"] != true {
		t.Fatal("every app must stream on a virtual display (and Desktop must stay)")
	}
	if got["NBA 2K27"]["image-path"] != `C:\covers\nba.png` || got["NBA 2K27"]["prep-cmd"] == nil {
		t.Fatalf("cover update lost user settings or cover: %v", got["NBA 2K27"])
	}
	if got["Hogwarts Legacy"]["image-path"] != `C:\covers\hl.png` {
		t.Fatalf("new game without cover: %v", got["Hogwarts Legacy"])
	}
	// second run changes nothing
	if r, _ := s.Sync([]Game{{Name: "NBA 2K27", Image: `C:\covers\nba.png`}}, []string{"DSX"}); len(r.Added)+len(r.Updated)+len(r.Removed) != 0 {
		t.Fatalf("not idempotent: %+v", r)
	}
}

func TestCoverSaveAndHide(t *testing.T) {
	_, app := newTestUI(t)
	img := image.NewRGBA(image.Rect(0, 0, 60, 90))
	img.Set(1, 1, color.RGBA{255, 106, 0, 255})
	var b bytes.Buffer
	jpeg.Encode(&b, img, nil)
	src := filepath.Join(t.TempDir(), "capa.jpg")
	os.WriteFile(src, b.Bytes(), 0o644)
	if err := app.SetCover("Epic:Hogwarts", src); err != nil {
		t.Fatal(err)
	}
	out, _ := os.ReadFile(coverPath(app.path, "Epic:Hogwarts"))
	if !bytes.HasPrefix(out, []byte("\x89PNG")) {
		t.Fatal("cover not stored as PNG")
	}
	os.WriteFile(src, []byte("not an image"), 0o644)
	if err := app.SetCover("Epic:Hogwarts", src); err == nil {
		t.Fatal("garbage accepted as cover")
	}
	app.SetHidden("Steam:123", true)
	if !app.Cfg().Games["Steam:123"].Hidden {
		t.Fatal("hide not saved")
	}
	app.SetHidden("Steam:123", false)
	if _, ok := app.Cfg().Games["Steam:123"]; ok {
		t.Fatal("unhidden game should leave no entry")
	}
	if coverPath(app.path, "../../etc") == coverPath(app.path, "x") || strings.Contains(coverPath(app.path, "../../etc"), "..") {
		t.Fatal("cover path must be a hash")
	}
}

func TestAutomaticCoverSources(t *testing.T) {
	// Epic: tall box art from the launcher's base64 catalog cache
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "Catalog"), 0o755)
	os.MkdirAll(filepath.Join(dir, "Manifests"), 0o755)
	cat := `[{"id":"cat1","keyImages":[{"type":"Thumbnail","url":"https://x/thumb.jpg"},{"type":"DieselGameBoxTall","url":"https://x/tall.jpg"}]}]`
	os.WriteFile(filepath.Join(dir, "Catalog", "catcache.bin"), []byte(base64.StdEncoding.EncodeToString([]byte(cat))), 0o644)
	os.WriteFile(filepath.Join(dir, "Manifests", "h.item"), []byte(`{"DisplayName":"Hogwarts Legacy","AppName":"hl","CatalogNamespace":"ns","CatalogItemId":"cat1"}`), 0o644)
	g, _ := ScanEpic(filepath.Join(dir, "Manifests"))
	if len(g) != 1 || g[0].Art != "https://x/tall.jpg" {
		t.Fatalf("epic art: %+v", g)
	}

	// Steam: new-style local cache with a hash subfolder
	steam := t.TempDir()
	sub := filepath.Join(steam, "appcache", "librarycache", "3472040", "a1b2c3")
	os.MkdirAll(sub, 0o755)
	img := image.NewRGBA(image.Rect(0, 0, 60, 90))
	var b bytes.Buffer
	jpeg.Encode(&b, img, nil)
	os.WriteFile(filepath.Join(sub, "library_600x900.jpg"), b.Bytes(), 0o644)
	if p := steamLocalCover(steam, "3472040"); p == "" {
		t.Fatal("local Steam cover not found")
	}
	cfg := filepath.Join(t.TempDir(), "config.json")
	offline(t) // the store lookup must not reach the real Steam during tests
	ensureCovers(cfg, steam, []Game{{Source: "Steam", ID: "3472040", Name: "NBA 2K27"}, {Source: "Custom", ID: `C:\x.exe`, Name: "X"}})
	if !fileExists(coverPath(cfg, "Steam:3472040")) {
		t.Fatal("cover not saved from local cache")
	}
	if !fileExists(coverPath(cfg, `Custom:C:\x.exe`) + noCoverMark) {
		t.Fatal("game without a source should be marked, not retried forever")
	}
}

func TestScanEA(t *testing.T) {
	dir := t.TempDir()
	fc := filepath.Join(dir, "EA FC 26")
	os.MkdirAll(fc, 0o755)
	os.WriteFile(filepath.Join(fc, "FC26.exe"), bytes.Repeat([]byte{1}, 5000), 0o644)
	os.WriteFile(filepath.Join(fc, "Cleanup.exe"), bytes.Repeat([]byte{1}, 9000), 0o644)
	other := filepath.Join(dir, "Sims")
	os.MkdirAll(other, 0o755)
	os.WriteFile(filepath.Join(other, "TS4.exe"), []byte("x"), 0o644)
	g := ScanEA([]InstalledApp{
		{Name: "EA SPORTS FC™ 26", Publisher: "Electronic Arts", InstallLocation: fc},                                                               // exe found by size, cleanup ignored
		{Name: "The Sims 4", Publisher: "Electronic Arts Inc.", InstallLocation: other, DisplayIcon: `"` + filepath.Join(other, "TS4.exe") + `",0`}, // exe from DisplayIcon
		{Name: "EA app", Publisher: "Electronic Arts", InstallLocation: dir},
		{Name: "EA AntiCheat", Publisher: "Electronic Arts", InstallLocation: dir},
		{Name: "Steam", Publisher: "Valve", InstallLocation: dir},
	})
	if len(g) != 2 || g[0].ID != filepath.Join(fc, "FC26.exe") || g[1].ID != filepath.Join(other, "TS4.exe") || g[0].Source != "EA" {
		t.Fatalf("got %+v", g)
	}
}

func TestEmulatorAndRename(t *testing.T) {
	for in, want := range map[string]string{
		`D:\x\Pokopia_v2.0.1.nsp`:                      "Pokopia",
		"The Legend of Zelda [0100ABCD][v0] (USA).xci": "The Legend of Zelda",
		"Super_Mario_Odyssey.nsp":                      "Super Mario Odyssey",
		"[only tags].nsp":                              "[only tags].nsp",
	} {
		if got := cleanROMName(filepath.FromSlash(strings.ReplaceAll(in, `\`, "/"))); got != want {
			t.Errorf("cleanROMName(%q) = %q, want %q", in, got, want)
		}
	}
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "Jogos", "sub"), 0o755)
	os.WriteFile(filepath.Join(dir, "Jogos", "Zelda_v1.nsp"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(dir, "Jogos", "sub", "Mario.xci"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(dir, "Jogos", "readme.txt"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(dir, "Jogos", "The Legend of Zelda Ocarina of Time [0400486024dec000][v131072].nup"), []byte("x"), 0o644)
	os.MkdirAll(filepath.Join(dir, "Jogos", "Pokopia_v2.0.1a", "base", "exefs"), 0o755)
	emu := filepath.Join(dir, "Fritchii.exe")
	os.WriteFile(emu, []byte("MZ"), 0o644)

	_, app := newTestUI(t)
	if err := app.AddEmulator(emu, filepath.Join(dir, "Jogos", "readme.txt")); err == nil {
		t.Fatal("non-ROM accepted")
	}
	if err := app.AddEmulator(emu, filepath.Join(dir, "Jogos", "Zelda_v1.nsp")); err != nil {
		t.Fatal(err)
	}
	if a := app.Cfg().Emulators[0].Args; a != `--fullscreen --game "{rom}"` {
		t.Fatalf("fritchii args = %q", a)
	}
	if err := app.UpdateEmulator(0, "-g sem placeholder"); err == nil {
		t.Fatal("command without {rom} accepted")
	}
	games := ScanEmulator(app.Cfg().Emulators[0])
	names := map[string]bool{}
	for _, g := range games {
		names[g.Name] = true
	}
	if !names["The Legend of Zelda Ocarina of Time"] || !names["Pokopia"] {
		t.Fatalf("nup/extracted folder not found: %v", names)
	}
	if len(games) != 4 {
		t.Fatalf("got %+v", games)
	}
	var z Game
	for _, g := range games {
		if g.Name == "Zelda" {
			z = g
		}
	}
	if z.Name != "Zelda" || z.Cmd != `"`+emu+`" --fullscreen --game "`+filepath.Join(dir, "Jogos", "Zelda_v1.nsp")+`"` {
		t.Fatalf("zelda: %+v", z)
	}
	app.SetTitle(z.Key(), "The Legend of Zelda: Ocarina of Time")
	all, _ := scanAll(app.Cfg())
	found := false
	for _, g := range all {
		if g.Key() == z.Key() {
			found = g.Name == "The Legend of Zelda: Ocarina of Time" && g.orig == "Zelda"
		}
	}
	if !found {
		t.Fatal("rename not applied by scan")
	}
}

func TestCoverFromSteamStoreByName(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 60, 90))
	var jp bytes.Buffer
	jpeg.Encode(&jp, img, nil)
	var srvURL string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/search":
			// first result is a DLC with a different name: must not be picked
			w.Write([]byte(`{"total":2,"items":[{"type":"app","name":"EA SPORTS FC™ 26 - Points","id":1},{"type":"app","name":"EA SPORTS FC™ 26","id":3405690}]}`))
		case r.URL.Path == "/items":
			if !strings.Contains(r.URL.RawQuery, "3405690") {
				w.WriteHeader(404)
				return
			}
			w.Write([]byte(`{"response":{"store_items":[{"assets":{"asset_url_format":"steam/apps/3405690/abc123/${FILENAME}","library_capsule":"library_600x900.jpg","library_hero":"library_hero.jpg"}}]}}`))
		case r.URL.Path == "/assets/steam/apps/3405690/abc123/library_600x900.jpg", r.URL.Path == "/assets/steam/apps/3405690/abc123/library_hero.jpg":
			w.Write(jp.Bytes())
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	srvURL = srv.URL
	old := []string{steamSearchURL, steamItemsURL, steamAssetPrefix}
	oldClient := coverClient
	steamSearchURL, steamItemsURL, steamAssetPrefix, coverClient = srvURL+"/search?term=", srvURL+"/items?input_json=", srvURL+"/assets/", srv.Client()
	defer func() {
		steamSearchURL, steamItemsURL, steamAssetPrefix, coverClient = old[0], old[1], old[2], oldClient
	}()

	cfg := filepath.Join(t.TempDir(), "config.json")
	ensureCovers(cfg, "", []Game{{Source: "EA", ID: `C:\fc\FC26.exe`, Name: "EA SPORTS FC™ 26"}})
	if !fileExists(coverPath(cfg, `EA:C:\fc\FC26.exe`)) {
		t.Fatal("EA game did not get a cover from the Steam store")
	}
	ensureArt(cfg, []string{"EA SPORTS FC™ 26", "Some Unknown Game"})
	if !fileExists(artPath(cfg, "hero", "EA SPORTS FC™ 26")) || fileExists(artPath(cfg, "hero", "Some Unknown Game")) {
		t.Fatal("only the game that is in the store has a wide picture")
	}
	if id, err := steamAppIDByName("Some Unknown Game"); err == nil {
		t.Fatalf("unrelated result accepted: %s", id)
	}
}

// offline makes every cover download fail fast, so tests never depend on the internet.
func offline(t *testing.T) {
	old := coverClient
	coverClient = &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return nil, fmt.Errorf("offline in tests")
	})}
	t.Cleanup(func() { coverClient = old })
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestFindEmulatorSetupFromFolder(t *testing.T) {
	root := t.TempDir() // mirrors D:\NITENDO SWITCH 2
	emu := filepath.Join(root, "Banco de dados", "Fritchii-v5.5")
	os.MkdirAll(filepath.Join(emu, "update-old"), 0o755)
	os.WriteFile(filepath.Join(emu, "fritchii.exe"), []byte("MZ"), 0o644)
	os.WriteFile(filepath.Join(emu, "lichii.exe"), []byte("MZ"), 0o644)
	os.WriteFile(filepath.Join(emu, "update-old", "fritchii.exe"), []byte("MZ"), 0o644)
	jogos := filepath.Join(root, "Jogos")
	tree := filepath.Join(jogos, "Pokopia_v2.0.1a", "Pokopia_v2.0.1a")
	os.MkdirAll(filepath.Join(tree, "base", "exefs"), 0o755) // empty base, like the real dump
	for _, v := range []string{"65536", "655360"} {
		os.MkdirAll(filepath.Join(tree, "updates", v, "exefs"), 0o755)
		os.WriteFile(filepath.Join(tree, "updates", v, "exefs", "main"), []byte("x"), 0o644)
	}
	os.WriteFile(filepath.Join(jogos, "The Legend of Zelda Ocarina of Time [0400486024dec000][v131072].nup"), []byte("x"), 0o644)
	os.MkdirAll(filepath.Join(jogos, "Traduçoes"), 0o755)
	os.WriteFile(filepath.Join(jogos, "Traduçoes", "Pokopia_PTBR.zip"), []byte("x"), 0o644)

	exe, games, err := FindEmulatorSetup(root)
	if err != nil || exe != filepath.Join(emu, "fritchii.exe") || games != jogos {
		t.Fatalf("exe=%q games=%q err=%v", exe, games, err)
	}
	_, app := newTestUI(t)
	e, err := app.AddEmulatorFolder(root)
	if err != nil || e.Args != `--fullscreen --game "{rom}"` {
		t.Fatalf("%+v %v", e, err)
	}
	found := ScanEmulator(e) // the .nup and the extracted Pokopia folder
	if len(found) != 2 || found[0].Name != "The Legend of Zelda Ocarina of Time" || found[1].Name != "Pokopia" {
		t.Fatalf("games: %+v", found)
	}
	if want := filepath.Join(tree, "updates", "655360", "exefs", "main"); !strings.Contains(found[1].Cmd, `"`+want+`"`) || found[1].ID != tree {
		t.Fatalf("extracted game must open the newest update's main: %s", found[1].Cmd)
	}
	if _, _, err := FindEmulatorSetup(t.TempDir()); err == nil {
		t.Fatal("empty folder accepted")
	}
}

// A sync reads its copy of the config while the user keeps hiding games and removing things.
func TestConfigCopiesAreNotChanged(t *testing.T) {
	app, err := NewApp(filepath.Join(t.TempDir(), "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	app.update(func(c *Config) {
		c.CustomGames = []CustomGame{{Name: "a", Exe: "a.exe"}, {Name: "b", Exe: "b.exe"}}
		c.Emulators = []Emulator{{Name: "x", Args: "{rom}"}, {Name: "y"}}
	})
	app.SetHidden("k0", true)
	before := app.Cfg()
	done := make(chan bool)
	go func() {
		for range 20000 {
			_ = before.Games["k0"].Hidden
		}
		close(done)
	}()
	for i := range 20 {
		app.SetHidden(fmt.Sprint("k", i), i > 0)
	}
	<-done
	app.RemoveGame("a.exe")
	app.UpdateEmulator(0, "-f {rom}")
	app.RemoveEmulator(0)
	if !before.Games["k0"].Hidden || len(before.Games) != 1 || before.CustomGames[0].Name != "a" || before.Emulators[0] != (Emulator{Name: "x", Args: "{rom}"}) {
		t.Fatalf("copy changed: %+v", before)
	}
	if c := app.Cfg(); len(c.Games) != 19 || len(c.CustomGames) != 1 || c.CustomGames[0].Name != "b" || len(c.Emulators) != 1 || c.Emulators[0].Name != "y" {
		t.Fatalf("not saved: %+v", c)
	}
}
