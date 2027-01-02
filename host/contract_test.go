package main

// Contract between the page (site/app.js) and this host, checked without a phone or Windows:
//   - every message type the page sends on the "control" channel ({t: "..."} in send/ask) is handled here
//     (a case of the `switch r.T`, or the `r.T != "hello"` check before it);
//   - every answer the page waits for (ask's answer, .next("...")) is a type the host sends ({"t": "..."});
//   - the "pad" channel packet the page builds (header + stride × controllers) is what parsePad reads.
// It checks relations, not fixed lists, so new messages on both sides keep it green.

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

func readPage(t *testing.T) string {
	b, err := os.ReadFile("../site/app.js")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// hostGo calls f for every non-test .go file of the host.
func hostGo(t *testing.T, f func(name string, src []byte)) {
	files, _ := filepath.Glob("*.go")
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		src, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		f(name, src)
	}
}

// handledTypes: string literals the host compares a request's T with (switch r.T { case ... } and r.T == / != "...").
func handledTypes(t *testing.T) map[string]bool {
	isT := func(e ast.Expr) bool { s, ok := e.(*ast.SelectorExpr); return ok && s.Sel.Name == "T" }
	lit := func(e ast.Expr, out map[string]bool) {
		if b, ok := e.(*ast.BasicLit); ok && b.Kind == token.STRING {
			s, _ := strconv.Unquote(b.Value)
			out[s] = true
		}
	}
	out := map[string]bool{}
	hostGo(t, func(name string, src []byte) {
		f, err := parser.ParseFile(token.NewFileSet(), name, src, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.SwitchStmt:
				if n.Tag != nil && isT(n.Tag) {
					for _, c := range n.Body.List {
						for _, e := range c.(*ast.CaseClause).List {
							lit(e, out)
						}
					}
				}
			case *ast.BinaryExpr:
				if (n.Op == token.EQL || n.Op == token.NEQ) && isT(n.X) {
					lit(n.Y, out)
				}
			}
			return true
		})
	})
	return out
}

func TestPageMessagesAreHandled(t *testing.T) {
	js := readPage(t)
	handled := handledTypes(t)
	sent := regexp.MustCompile(`\.(?:send|ask)\(\{\s*t:\s*"(\w+)"`).FindAllStringSubmatch(js, -1)
	if len(sent) < 5 || !handled["hello"] {
		t.Fatalf("the test no longer finds the messages (page sends %d, host handles %v): update its patterns", len(sent), handled)
	}
	for _, m := range sent {
		if !handled[m[1]] {
			t.Errorf("site/app.js sends {t: %q} on the control channel, but the host does not handle it (webrtc.go, switch r.T)", m[1])
		}
	}
}

func TestPageAnswersAreSent(t *testing.T) {
	js := readPage(t)
	hostSends := map[string]bool{}
	hostGo(t, func(_ string, src []byte) {
		for _, m := range regexp.MustCompile(`"t":\s*"(\w+)"`).FindAllSubmatch(src, -1) {
			hostSends[string(m[1])] = true
		}
	})
	var answers []string
	for _, line := range strings.Split(js, "\n") {
		for _, at := range regexp.MustCompile(`\.ask\(\{\s*t:\s*"(\w+)"`).FindAllStringSubmatchIndex(line, -1) {
			// shortcut: the answer is read on the ask's own line (`}, "welcome")`); an ask split over lines falls back to its t
			if m := regexp.MustCompile(`^[^;]*?\},\s*"(\w+)"\)`).FindStringSubmatch(line[at[0]:]); m != nil {
				answers = append(answers, m[1])
			} else {
				answers = append(answers, line[at[2]:at[3]])
			}
		}
	}
	for _, m := range regexp.MustCompile(`\.next\("(\w+)"\)`).FindAllStringSubmatch(js, -1) {
		answers = append(answers, m[1])
	}
	if len(answers) < 5 {
		t.Fatalf("the test no longer finds what the page waits for (%v): update its patterns", answers)
	}
	for _, a := range answers {
		if !hostSends[a] {
			t.Errorf("site/app.js waits for {t: %q}, but the host never sends it: the page would hang", a)
		}
	}
}

// The two steps of an iPhone: the first address carries nothing (so it never expires), and the page knows both marks.
func TestPageKnowsTheTwoSteps(t *testing.T) {
	js, w := readPage(t), newTestWeb(t)
	w.app.sun, _ = NewSunshine(w.app.Cfg().SunshineURL, "u", "p")
	w.app.sunFor = [3]string{w.app.Cfg().SunshineURL, w.app.Cfg().SunshineUser}
	link := func(guest bool) string {
		r, err := w.CreateWebLink(guest, "")
		if err != nil {
			t.Fatal(err)
		}
		return r["url"].(string)
	}
	if strings.Contains(iconPage, "#") || !strings.HasPrefix(link(false), siteURL+"?colar#") || !strings.HasPrefix(link(true), siteURL+"#") {
		t.Fatal("step 1 has no secret, the owner's link says it is for the icon, and a guest's just opens")
	}
	newPhone(t, link(false)) // still a whole link
	for _, mark := range []string{"icone", "colar"} {
		if !strings.Contains(js, `addr("`+mark+`")`) {
			t.Errorf("site/app.js does not know ?%s", mark)
		}
	}
}

func TestPagePadPacket(t *testing.T) {
	js := readPage(t)
	m := regexp.MustCompile(`\blen = (\d+) \+ (\d+) \* n\b`).FindStringSubmatch(js) // bytes sent for n controllers
	at := regexp.MustCompile(`\bat = (\d+) \+ (\d+) \* i\b`).FindStringSubmatch(js)
	if m == nil || at == nil {
		t.Fatal("the test no longer finds how site/app.js builds the pad packet (sendPads): update its patterns")
	}
	if m[1] != at[1] || m[2] != at[2] {
		t.Fatalf("sendPads sends %s + %s×n bytes but writes controllers at %s + %s×i", m[1], m[2], at[1], at[2])
	}
	head, stride := atoi(t, m[1]), atoi(t, m[2])
	if head != 2 || stride != padBytes {
		t.Fatalf("the page sends %d + %d bytes per controller, the host reads 2 + %d (webmedia.go parsePad)", head, stride, padBytes)
	}
	for n := 0; n <= 4; n++ { // the page sends at most 4 controllers (pads(): slice(0, 4))
		b := make([]byte, head+stride*n)
		for i := 0; i < n; i++ {
			b[head+stride*i] = byte(i)
		}
		if p, ok := parsePad(b); !ok || len(p.Pads) != n {
			t.Errorf("a page packet with %d controllers is refused by parsePad", n)
		}
	}
}

func atoi(t *testing.T, s string) int {
	n, err := strconv.Atoi(s)
	if err != nil {
		t.Fatal(err)
	}
	return n
}
