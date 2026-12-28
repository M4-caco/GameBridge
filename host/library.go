package main

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Game is one launchable entry, already in the shape Sunshine's /api/apps expects.
type Game struct {
	Name     string   `json:"name"`
	Source   string   `json:"-"`
	ID       string   `json:"-"` // Steam appid, Epic AppName or exe path
	Image    string   `json:"image-path,omitempty"`
	Art      string   `json:"-"` // remote cover URL known from the launcher (Epic), if any
	Dir      string   `json:"-"` // where it is installed, when the launcher says
	orig     string   // name as found by the scan, before a user rename
	Cmd      string   `json:"cmd,omitempty"`
	Detached []string `json:"detached,omitempty"`
	WorkDir  string   `json:"working-dir,omitempty"`
}

// CustomGame is a user-added executable: Vodka, any launcher, any .exe.
type CustomGame struct {
	Name    string `json:"name"`
	Exe     string `json:"exe"`
	Args    string `json:"args,omitempty"`
	WorkDir string `json:"workdir,omitempty"`
}

// parseVDF parses Valve's KeyValues text format (libraryfolders.vdf, appmanifest_*.acf).
func parseVDF(src string) (map[string]any, error) {
	var toks []string
	for i := 0; i < len(src); {
		c := src[i]
		switch {
		case c == '{' || c == '}':
			toks = append(toks, string(c))
			i++
		case c == '"':
			var b strings.Builder
			i++
			for i < len(src) && src[i] != '"' {
				if src[i] == '\\' && i+1 < len(src) {
					i++
				}
				b.WriteByte(src[i])
				i++
			}
			if i >= len(src) {
				return nil, fmt.Errorf("vdf: string sem fechamento")
			}
			toks = append(toks, "\x00"+b.String()) // \x00 marks a string token vs a brace
			i++
		case c == '/' && i+1 < len(src) && src[i+1] == '/':
			for i < len(src) && src[i] != '\n' {
				i++
			}
		default:
			i++
		}
	}
	pos := 0
	var block func() (map[string]any, error)
	block = func() (map[string]any, error) {
		m := map[string]any{}
		for pos < len(toks) {
			t := toks[pos]
			if t == "}" {
				pos++
				return m, nil
			}
			if t == "{" {
				return nil, fmt.Errorf("vdf: '{' inesperado")
			}
			key := strings.ToLower(t[1:])
			pos++
			if pos >= len(toks) {
				return nil, fmt.Errorf("vdf: chave %q sem valor", key)
			}
			if toks[pos] == "{" {
				pos++
				sub, err := block()
				if err != nil {
					return nil, err
				}
				m[key] = sub
			} else if toks[pos] == "}" {
				return nil, fmt.Errorf("vdf: chave %q sem valor", key)
			} else {
				m[key] = toks[pos][1:]
				pos++
			}
		}
		return m, nil
	}
	return block()
}

// ScanSteam reads <steamRoot>/steamapps/libraryfolders.vdf and every library's app manifests.
func ScanSteam(steamRoot string) ([]Game, error) {
	raw, err := os.ReadFile(filepath.Join(steamRoot, "steamapps", "libraryfolders.vdf"))
	if err != nil {
		return nil, err
	}
	root, err := parseVDF(string(raw))
	if err != nil {
		return nil, err
	}
	libs, _ := root["libraryfolders"].(map[string]any)
	paths := []string{steamRoot}
	for _, v := range libs {
		if lib, ok := v.(map[string]any); ok {
			if p, ok := lib["path"].(string); ok && !strings.EqualFold(filepath.Clean(p), filepath.Clean(steamRoot)) {
				paths = append(paths, p)
			}
		}
	}
	var games []Game
	for _, lib := range paths {
		manifests, _ := filepath.Glob(filepath.Join(lib, "steamapps", "appmanifest_*.acf"))
		for _, mf := range manifests {
			b, err := os.ReadFile(mf)
			if err != nil {
				continue
			}
			acf, err := parseVDF(string(b))
			if err != nil {
				continue
			}
			st, _ := acf["appstate"].(map[string]any)
			id, _ := st["appid"].(string)
			name, _ := st["name"].(string)
			if id == "" || name == "" || id == "228980" || strings.HasPrefix(name, "Steamworks") || strings.HasPrefix(name, "Proton") {
				continue // runtimes/redistributables, not games
			}
			games = append(games, Game{Name: name, Source: "Steam", ID: id, Detached: []string{"steam://rungameid/" + id}, Dir: steamDir(lib, st)})
		}
	}
	return games, nil
}

func steamDir(lib string, manifest map[string]any) string {
	if d, _ := manifest["installdir"].(string); d != "" {
		return filepath.Join(lib, "steamapps", "common", d)
	}
	return ""
}

// ScanEpic reads the Epic Games Launcher *.item manifests.
func ScanEpic(manifestDir string) ([]Game, error) {
	files, err := filepath.Glob(filepath.Join(manifestDir, "*.item"))
	if err != nil {
		return nil, err
	}
	art := epicCovers(filepath.Join(filepath.Dir(manifestDir), "Catalog", "catcache.bin"))
	var games []Game
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		var m struct {
			DisplayName, AppName, CatalogNamespace, CatalogItemId, InstallLocation string
			BIsIncompleteInstall                                                   bool `json:"bIsIncompleteInstall"`
		}
		if json.Unmarshal(b, &m) != nil || m.DisplayName == "" || m.AppName == "" || m.BIsIncompleteInstall {
			continue
		}
		url := fmt.Sprintf("com.epicgames.launcher://apps/%s%%3A%s%%3A%s?action=launch&silent=true", m.CatalogNamespace, m.CatalogItemId, m.AppName)
		games = append(games, Game{Name: m.DisplayName, Source: "Epic", ID: m.AppName, Detached: []string{url}, Art: art[m.CatalogItemId], Dir: m.InstallLocation})
	}
	return games, nil
}

// epicCovers reads the Epic launcher's local catalog cache (base64 JSON) and returns the tall
// box-art URL per catalog item id. Missing or unreadable cache just means no automatic covers.
func epicCovers(catcache string) map[string]string {
	out := map[string]string{}
	raw, err := os.ReadFile(catcache)
	if err != nil {
		return out
	}
	js, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(raw)))
	if err != nil {
		return out
	}
	var items []struct {
		ID        string                       `json:"id"`
		KeyImages []struct{ Type, URL string } `json:"keyImages"`
	}
	if json.Unmarshal(js, &items) != nil {
		return out
	}
	pref := []string{"DieselGameBoxTall", "OfferImageTall", "DieselGameBox", "Thumbnail"}
	for _, it := range items {
		for _, want := range pref {
			for _, k := range it.KeyImages {
				if k.Type == want && out[it.ID] == "" && strings.HasPrefix(k.URL, "https://") {
					out[it.ID] = k.URL
				}
			}
		}
	}
	return out
}

// InstalledApp is one entry of Windows' "installed programs" list (Uninstall registry keys).
type InstalledApp struct {
	Name, Publisher, InstallLocation, DisplayIcon string
}

// ScanEA picks EA app games from the installed-programs list (the EA app keeps its own library encrypted).
// The game exe comes from DisplayIcon; otherwise the biggest .exe in the install folder.
func ScanEA(apps []InstalledApp) []Game {
	var games []Game
	for _, a := range apps {
		low := strings.ToLower(a.Name)
		if !strings.Contains(strings.ToLower(a.Publisher), "electronic arts") || a.InstallLocation == "" ||
			low == "ea app" || strings.Contains(low, "anticheat") || strings.Contains(low, "anti-cheat") || strings.Contains(low, "origin") {
			continue
		}
		exe := strings.Trim(strings.SplitN(a.DisplayIcon, ",", 2)[0], `" `)
		if !strings.EqualFold(filepath.Ext(exe), ".exe") || !fileExists(exe) {
			exe = biggestExe(a.InstallLocation)
		}
		if exe == "" {
			continue
		}
		games = append(games, Game{Name: a.Name, Source: "EA", ID: exe, Cmd: `"` + exe + `"`, WorkDir: filepath.Dir(exe)})
	}
	return games
}

func biggestExe(dir string) string {
	files, _ := filepath.Glob(filepath.Join(dir, "*.exe"))
	best, size := "", int64(0)
	for _, f := range files {
		low := strings.ToLower(filepath.Base(f))
		if strings.Contains(low, "unins") || strings.Contains(low, "crash") || strings.Contains(low, "setup") || strings.Contains(low, "cleanup") {
			continue
		}
		if st, err := os.Stat(f); err == nil && st.Size() > size {
			best, size = f, st.Size()
		}
	}
	return best
}

// romExts are Switch game files; emulators accept these directly.
var romExts = map[string]bool{".nsp": true, ".xci": true, ".nro": true, ".nca": true, ".nup": true}

// ScanEmulator lists ROMs in the emulator's folder and one level of subfolders.
func ScanEmulator(e Emulator) []Game {
	var games []Game
	for _, pat := range []string{"*", filepath.Join("*", "*")} {
		files, _ := filepath.Glob(filepath.Join(e.Folder, pat))
		for _, f := range files {
			// a game file, or an extracted game folder (base/exefs inside, e.g. Pokopia_v2.0.1a)
			rom := f
			if isGameTree(f) {
				rom = treeMain(f)
			} else if !romExts[strings.ToLower(filepath.Ext(f))] {
				continue
			}
			args := strings.ReplaceAll(e.Args, "{rom}", rom)
			games = append(games, Game{Name: cleanROMName(f), Source: "Emu", ID: f,
				Cmd: `"` + e.Exe + `" ` + args, WorkDir: filepath.Dir(e.Exe)})
		}
	}
	return games
}

func isGameTree(dir string) bool {
	st, err := os.Stat(filepath.Join(dir, "base", "exefs"))
	return err == nil && st.IsDir()
}

// treeMain picks the file the emulator must open for an extracted game: exefs/main of the newest
// update that has one (updates/<version>/exefs/main), else base/exefs/main. Emulators reject the
// top folder ("ROM format is not supported"). Falls back to the folder when no main exists.
func treeMain(dir string) string {
	best, bestVer := "", -1
	ups, _ := filepath.Glob(filepath.Join(dir, "updates", "*", "exefs", "main"))
	for _, m := range ups {
		if v, err := strconv.Atoi(filepath.Base(filepath.Dir(filepath.Dir(m)))); err == nil && v > bestVer {
			best, bestVer = m, v
		}
	}
	if best != "" {
		return best
	}
	if m := filepath.Join(dir, "base", "exefs", "main"); fileExists(m) {
		return m
	}
	return dir
}

var (
	romTags    = regexp.MustCompile(`[\[(][^\])]*[\])]`)        // [0100...][v0] (USA)
	romVersion = regexp.MustCompile(`(?i)[ _.-]v\d[\d.]*\b.*$`) // _v2.0.1 and anything after
	romSpaces  = regexp.MustCompile(`[ _]+`)
)

// cleanROMName turns "Zelda_Game [0100ABCD][v0] (USA).nsp" into "Zelda Game".
func cleanROMName(path string) string {
	n := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	n = romTags.ReplaceAllString(n, " ")
	n = romVersion.ReplaceAllString(n, "")
	n = strings.TrimSpace(romSpaces.ReplaceAllString(n, " "))
	if n == "" {
		return filepath.Base(path)
	}
	return n
}

// CustomToGame turns a user entry into a direct launch command.
func CustomToGame(c CustomGame) Game {
	cmd := `"` + c.Exe + `"`
	if c.Args != "" {
		cmd += " " + c.Args
	}
	wd := c.WorkDir
	if wd == "" {
		wd = filepath.Dir(c.Exe)
	}
	return Game{Name: c.Name, Source: "Custom", ID: c.Exe, Cmd: cmd, WorkDir: wd}
}

// Key identifies a game across scans (names can repeat between stores).
func (g Game) Key() string { return g.Source + ":" + g.ID }

func sortGames(g []Game) {
	sort.Slice(g, func(i, j int) bool { return strings.ToLower(g[i].Name) < strings.ToLower(g[j].Name) })
}
