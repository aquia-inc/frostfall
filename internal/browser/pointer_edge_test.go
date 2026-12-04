package browser

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/cdp"
	"github.com/go-rod/rod/lib/proto"

	"github.com/aquia-inc/frostfall/internal/config"
)

// edgePage serves body inside a page that records clicks on any element with
// a data-rec attribute in document.body.dataset.clicked.
func edgePage(body string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<!DOCTYPE html><html><head><title>t</title></head><body style="margin: 0">` + body + `
<script>
document.addEventListener('click', (e) => {
	const t = e.composedPath().find((n) => n.dataset && n.dataset.rec);
	if (t) document.body.dataset.clicked = (document.body.dataset.clicked || '') + t.dataset.rec + ';';
}, true);
</script></body></html>`))
	}
}

// stepTimed runs one step and reports how long it took.
func stepTimed(s *Session, st config.Step) (time.Duration, error) {
	start := time.Now()
	err := s.Step(st, "", "load", 0)
	return time.Since(start), err
}

// clicked reads the click record, after giving the session a fresh budget
// (a step that waited out the deadline spent it).
func clicked(t *testing.T, s *Session) string {
	t.Helper()
	s.setTimeout(5 * time.Second)
	return bodyData(t, s, "clicked")
}

const secret = "hunter2secret"

// TestPointerErrorsKeepPageTextOut: a hostile page can build what a step error
// would quote (a covering element's tag, id and class, the target's class)
// from what a fill step typed. None of it may reach the error.
func TestPointerErrorsKeepPageTextOut(t *testing.T) {
	b := launch(t)
	mux := http.NewServeMux()
	mux.HandleFunc("/overlay-from-input", edgePage(`
		<input id="pw"><button id="go">Go</button>
		<script>
		document.querySelector('#pw').addEventListener('input', (e) => {
			document.querySelectorAll('.made').forEach((n) => n.remove());
			const v = e.target.value;
			const o = document.createElement('x-' + v);
			o.id = v;
			o.className = 'made ' + v;
			o.style.cssText = 'position: fixed; inset: 0; z-index: 10; display: block';
			document.body.append(o);
		});
		</script>`))
	mux.HandleFunc("/class-from-input", edgePage(`
		<input id="pw"><button id="go">Go</button>
		<script>
		document.querySelector('#pw').addEventListener('input', (e) => {
			const go = document.querySelector('#go');
			go.className = e.target.value;
			go.id = e.target.value;
			go.style.pointerEvents = 'none';
		});
		</script>`))
	mux.HandleFunc("/control-tag", edgePage(`
		<button id="go">Go</button>
		<script>
		let o;
		try { o = document.createElement('x-\u001b[31mp@ss!w0rd#$%&'); }
		catch (e) { o = document.createElementNS('http://www.w3.org/1999/xhtml', 'x-\u001b[31m:p@ss!w0rd#$%&'); }
		o.style.cssText = 'position: fixed; inset: 0; z-index: 10; display: block';
		document.body.append(o);
		document.body.dataset.made = o.localName;
		</script>`))
	mux.HandleFunc("/throws", edgePage(`
		<input id="pw"><button id="go">Go</button>
		<script>
		document.querySelector('#pw').addEventListener('input', (e) => {
			const v = e.target.value;
			window.getComputedStyle = () => { throw new Error('leak ' + v); };
		});
		</script>`))
	// The target's class takes the typed value, an overlay keeps the click
	// waiting, and the page navigates away mid-wait: rod's error for the
	// stale element quotes Chrome's description of it, class included.
	mux.HandleFunc("/navigates", edgePage(`
		<input id="pw"><button id="go">Go</button>
		<div id="overlay" style="position: fixed; inset: 0; z-index: 10"></div>
		<script>
		document.querySelector('#pw').addEventListener('input', (e) => {
			document.querySelector('#go').className = e.target.value;
			clearTimeout(window.leave);
			window.leave = setTimeout(() => { location.href = '/landing'; }, 400);
		});
		</script>`))
	mux.HandleFunc("/landing", edgePage(`<p>landed</p>`))
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	t.Run("page navigates while the click waits", func(t *testing.T) {
		s := openPointerPage(t, b, srv.URL+"/navigates", 10*time.Second)
		if err := s.Step(config.Step{Fill: config.Fields{{Selector: "#pw", Value: secret}}}, srv.URL, "load", 0); err != nil {
			t.Fatalf("fill: %v", err)
		}
		_, err := stepTimed(s, config.Step{Click: "#go"})
		if err == nil {
			t.Fatal("the click succeeded")
		}
		if strings.Contains(err.Error(), secret) {
			t.Errorf("the filled value reached the error: %q", err)
		}
		if !errors.Is(err, errNavigated) {
			t.Errorf("error = %q, want %q", err, errNavigated)
		}
	})

	t.Run("page throws what was typed", func(t *testing.T) {
		s := openPointerPage(t, b, srv.URL+"/throws", 10*time.Second)
		if err := s.Step(config.Step{Fill: config.Fields{{Selector: "#pw", Value: secret}}}, srv.URL, "load", 0); err != nil {
			t.Fatalf("fill: %v", err)
		}
		_, err := stepTimed(s, config.Step{Click: "#go"})
		if err == nil {
			t.Fatal("the click succeeded")
		}
		if strings.Contains(err.Error(), secret) {
			t.Errorf("the filled value reached the error: %q", err)
		}
		if !errors.Is(err, errPageThrew) {
			t.Errorf("error = %q, want %q", err, errPageThrew)
		}
	})

	t.Run("overlay named after what was typed", func(t *testing.T) {
		s := openPointerPage(t, b, srv.URL+"/overlay-from-input", 4*time.Second)
		if err := s.Step(config.Step{Fill: config.Fields{{Selector: "#pw", Value: secret}}}, srv.URL, "load", 0); err != nil {
			t.Fatalf("fill: %v", err)
		}
		_, err := stepTimed(s, config.Step{Click: "#go"})
		if err == nil {
			t.Fatal("click under the overlay succeeded")
		}
		if strings.Contains(err.Error(), secret) {
			t.Errorf("the filled value reached the error: %q", err)
		}
		if !strings.Contains(err.Error(), "another element covers it: a custom element;") {
			t.Errorf("error = %q, want the cover named only as a custom element", err)
		}
	})

	t.Run("target class set to what was typed", func(t *testing.T) {
		s := openPointerPage(t, b, srv.URL+"/class-from-input", 10*time.Second)
		if err := s.Step(config.Step{Fill: config.Fields{{Selector: "#pw", Value: secret}}}, srv.URL, "load", 0); err != nil {
			t.Fatalf("fill: %v", err)
		}
		// #go is renamed by the fill, so the step selects it by position.
		took, err := stepTimed(s, config.Step{Click: "body > button"})
		if err == nil {
			t.Fatal("click on a pointer-events: none button succeeded")
		}
		if strings.Contains(err.Error(), secret) {
			t.Errorf("the filled value reached the error: %q", err)
		}
		if !strings.Contains(err.Error(), "pointer-events: none") {
			t.Errorf("error = %q, want it to say pointer-events: none", err)
		}
		if took > 5*time.Second {
			t.Errorf("pointer-events: none took %s to fail, want at once", took)
		}
	})

	t.Run("control characters in a tag name", func(t *testing.T) {
		s := openPointerPage(t, b, srv.URL+"/control-tag", 3*time.Second)
		if made := bodyData(t, s, "made"); !strings.Contains(made, "p@ss") {
			t.Fatalf("the fixture could not make its overlay (made %q)", made)
		}
		_, err := stepTimed(s, config.Step{Click: "#go"})
		if err == nil {
			t.Fatal("click under the overlay succeeded")
		}
		if strings.ContainsAny(err.Error(), "\x1b@!$%&") || strings.Contains(err.Error(), "p@ss") {
			t.Errorf("the page's tag name reached the error: %q", err)
		}
		if !strings.Contains(err.Error(), "another element covers it: an element;") {
			t.Errorf("error = %q, want the cover named only as an element", err)
		}
	})
}

func TestDescribeCover(t *testing.T) {
	long := strings.Repeat("a", 5000)
	cases := []struct {
		name   string
		check  coverCheck
		strict bool
		want   string
	}{
		{"plain", coverCheck{Cover: &nameParts{Tag: "div", ID: "ov", Cls: []string{"a", "b", "c", "d"}}}, false, "div#ov.a.b.c"},
		{"bad id and classes dropped", coverCheck{Cover: &nameParts{Tag: "div", ID: "a b", Cls: []string{long, "x\x1b", "ok"}}}, false, "div.ok"},
		{"bad tag", coverCheck{Cover: &nameParts{Tag: "x-p@ss", ID: "ov"}}, false, "an element"},
		{"long tag", coverCheck{Cover: &nameParts{Tag: "x-" + long}}, false, "an element"},
		{"custom tag", coverCheck{Cover: &nameParts{Tag: "va-modal", ID: "m"}}, false, "va-modal#m"},
		{"host", coverCheck{Cover: &nameParts{Tag: "div", ID: "veil"}, Host: &nameParts{Tag: "x-veil", ID: "c"}}, false, "div#veil inside the shadow DOM of x-veil#c"},
		{"strict builtin", coverCheck{Cover: &nameParts{Tag: "div", ID: "Hunter2Secret", Cls: []string{"Hunter2Secret"}}}, true, "div"},
		{"strict custom", coverCheck{Cover: &nameParts{Tag: "x-hunter2secret"}}, true, "a custom element"},
		{"strict unknown", coverCheck{Cover: &nameParts{Tag: "hunter2secret"}}, true, "an element"},
		{"strict host", coverCheck{Cover: &nameParts{Tag: "div"}, Host: &nameParts{Tag: "va-modal", ID: "x"}}, true, "div inside the shadow DOM of a custom element"},
		{"nothing", coverCheck{}, false, "an element"},
	}
	for _, c := range cases {
		if got := describeCover(c.check, c.strict); got != c.want {
			t.Errorf("%s: describeCover = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestWaitErrorWording(t *testing.T) {
	covered := waitReason{covered: true, by: "div#ov"}
	for _, c := range []struct {
		cause error
		want  string
	}{
		{context.DeadlineExceeded, "when the test timeout ran out"},
		{context.Canceled, "when the run was cancelled"},
	} {
		err := covered.final(c.cause)
		if !strings.Contains(err.Error(), c.want) {
			t.Errorf("%v: error = %q, want %q", c.cause, err, c.want)
		}
		if !strings.Contains(err.Error(), "(dismiss it or wait for it to go with an earlier step)") {
			t.Errorf("error = %q, want the hint", err)
		}
		if !errors.Is(err, c.cause) {
			t.Errorf("error %q does not unwrap to %v", err, c.cause)
		}
	}
}

// TestPointerStates covers each reason the pointer cannot reach an element:
// what waits, what fails at once, and what then succeeds.
func TestPointerStates(t *testing.T) {
	b := launch(t)
	mux := http.NewServeMux()
	mux.HandleFunc("/states", edgePage(`
		<button id="disabled" data-rec="disabled" disabled>Disabled</button>
		<button id="nopointer" data-rec="nopointer" style="pointer-events: none">No pointer</button>
		<p>text <span id="zero" style="display: inline-block; width: 0; height: 0"></span></p>
		<x-contents id="contents" style="display: contents"></x-contents>
		<button id="hidden" style="display: none">Hidden</button>
		<div style="height: 2000px"></div>
		<button id="low" data-rec="low">Below the fold</button>
		<script>
		customElements.define('x-contents', class extends HTMLElement {
			connectedCallback() {
				if (this.shadowRoot) return;
				this.attachShadow({ mode: 'open' }).innerHTML = '<button data-rec="contents">In contents</button>';
			}
		});
		</script>`))
	mux.HandleFunc("/delayed", edgePage(`
		<button id="later" data-rec="later">Later</button>
		<div id="overlay" style="position: fixed; inset: 0; z-index: 10"></div>
		<script>setTimeout(() => document.querySelector('#overlay').remove(), 300);</script>`))
	mux.HandleFunc("/detached", edgePage(`
		<button id="gone" data-rec="gone">Gone</button>
		<div id="overlay" style="position: fixed; inset: 0; z-index: 10"></div>
		<script>setTimeout(() => document.querySelector('#gone').remove(), 500);</script>`))
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	// Waits: a short budget, and the error says what was waited for.
	for _, c := range []struct{ name, path, sel, want string }{
		{"disabled", "/states", "#disabled", "the element is disabled; it was still disabled when the test timeout ran out"},
		{"hidden", "/states", "#hidden", "the element is hidden (display: none, visibility: hidden, or inside a hidden element); it was still hidden when the test timeout ran out"},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := openPointerPage(t, b, srv.URL+c.path, 3*time.Second)
			took, err := stepTimed(s, config.Step{Click: c.sel})
			if err == nil {
				t.Fatal("the click succeeded")
			}
			if took > 6*time.Second {
				t.Errorf("the step took %s, past its 3s timeout", took)
			}
			if want := fmt.Sprintf("click %q: %s", c.sel, c.want); err.Error() != want {
				t.Errorf("error = %q\nwant    %q", err, want)
			}
			if !errors.Is(err, context.DeadlineExceeded) {
				t.Errorf("error %q does not unwrap to the deadline", err)
			}
			if got := clicked(t, s); got != "" {
				t.Errorf("clicked %q", got)
			}
		})
	}

	// Fails at once: a long budget that the step must not use up.
	for _, c := range []struct{ name, path, sel string }{
		{"pointer-events none", "/states", "#nopointer"},
		{"zero size", "/states", "#zero"},
		{"display contents", "/states", "#contents"},
		{"removed while covered", "/detached", "#gone"},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := openPointerPage(t, b, srv.URL+c.path, 20*time.Second)
			if c.path == "/detached" {
				// Let it be found under the overlay first, then removed.
				time.Sleep(100 * time.Millisecond)
			}
			took, err := stepTimed(s, config.Step{Click: c.sel})
			if err == nil {
				t.Fatal("the click succeeded")
			}
			if took > 5*time.Second {
				t.Errorf("the step took %s, want a failure at once", took)
			}
			want := map[string]error{
				"#nopointer": errNoPointer, "#zero": errNoArea, "#contents": errNoBox, "#gone": errDetached,
			}[c.sel]
			if !errors.Is(err, want) || err.Error() != fmt.Sprintf("click %q: %s", c.sel, want) {
				t.Errorf("error = %q, want %q", err, want)
			}
			if strings.Contains(err.Error(), "covers") {
				t.Errorf("error %q blames a cover", err)
			}
			if got := clicked(t, s); got != "" {
				t.Errorf("clicked %q", got)
			}
		})
	}

	// Succeeds: below the fold (scrolled to), and once an overlay goes.
	for _, c := range []struct{ name, path, sel, want string }{
		{"below the fold", "/states", "#low", "low;"},
		{"overlay removed after 300ms", "/delayed", "#later", "later;"},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := openPointerPage(t, b, srv.URL+c.path, 10*time.Second)
			if _, err := stepTimed(s, config.Step{Click: c.sel}); err != nil {
				t.Fatalf("click: %v", err)
			}
			if got := clicked(t, s); got != c.want {
				t.Errorf("clicked %q, want %q", got, c.want)
			}
		})
	}
}

// TestPointerThroughFrames: a point over a frame hits a node in the frame's
// document. It is traced to the <iframe> in the page, so an iframe overlay is
// waited out and named, and an <iframe> (also one in a shadow root) can be
// clicked.
func TestPointerThroughFrames(t *testing.T) {
	frameCSS := `border: 0; display: block`
	inner := `srcdoc="<body style='margin: 0'><button style='width: 100vw; height: 100vh' onclick='parent.document.body.dataset.clicked = (parent.document.body.dataset.clicked || &quot;&quot;) + frameElement.id + &quot;;&quot;'>In frame</button></body>"`
	mux := http.NewServeMux()
	mux.HandleFunc("/frame-overlay", edgePage(`
		<button id="under" data-rec="under">Under</button>
		<iframe id="ov-frame" srcdoc="<p>banner</p>" style="position: fixed; inset: 0; width: 100%; height: 100%; z-index: 10; `+frameCSS+`"></iframe>`))
	mux.HandleFunc("/frame-overlay-gone", edgePage(`
		<button id="under" data-rec="under">Under</button>
		<iframe id="ov-frame" srcdoc="<p>banner</p>" style="position: fixed; inset: 0; width: 100%; height: 100%; z-index: 10; `+frameCSS+`"></iframe>
		<script>setTimeout(() => document.querySelector('#ov-frame').remove(), 300);</script>`))
	mux.HandleFunc("/click-frame", edgePage(`<iframe id="f" `+inner+` style="width: 200px; height: 60px; `+frameCSS+`"></iframe>`))
	mux.HandleFunc("/shadow-frame", edgePage(`
		<x-framed id="sf" style="display: inline-block"></x-framed>
		<script>
		customElements.define('x-framed', class extends HTMLElement {
			connectedCallback() {
				if (this.shadowRoot) return;
				this.attachShadow({ mode: 'closed' }).innerHTML = '<iframe id="inner" `+strings.ReplaceAll(inner, `'`, `\'`)+` style="width: 200px; height: 60px; `+frameCSS+`"></iframe>';
			}
		});
		</script>`))
	mux.HandleFunc("/blank", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<!DOCTYPE html><p>third party</p>"))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	_, port, err := net.SplitHostPort(strings.TrimPrefix(srv.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	// The page is at 127.0.0.1 and the frame at localhost: another site.
	mux.HandleFunc("/cross-overlay", edgePage(`
		<button id="under" data-rec="under">Under</button>
		<iframe id="xo-frame" src="http://localhost:`+port+`/blank" style="position: fixed; inset: 0; width: 100%; height: 100%; z-index: 10; `+frameCSS+`"></iframe>`))

	b := launch(t)

	t.Run("iframe overlay is named", func(t *testing.T) {
		s := openPointerPage(t, b, srv.URL+"/frame-overlay", 3*time.Second)
		_, err := stepTimed(s, config.Step{Click: "#under"})
		if err == nil || !strings.Contains(err.Error(), "another element covers it: iframe#ov-frame;") {
			t.Fatalf("error = %v, want the iframe named as the cover", err)
		}
		if strings.Contains(err.Error(), "same JavaScript world") {
			t.Errorf("raw CDP text in the error: %q", err)
		}
	})
	t.Run("iframe overlay waited out", func(t *testing.T) {
		s := openPointerPage(t, b, srv.URL+"/frame-overlay-gone", 10*time.Second)
		if _, err := stepTimed(s, config.Step{Click: "#under"}); err != nil {
			t.Fatalf("click: %v", err)
		}
		if got := clicked(t, s); got != "under;" {
			t.Errorf("clicked %q, want under;", got)
		}
	})
	t.Run("click an iframe", func(t *testing.T) {
		s := openPointerPage(t, b, srv.URL+"/click-frame", 10*time.Second)
		if _, err := stepTimed(s, config.Step{Click: "#f"}); err != nil {
			t.Fatalf("click: %v", err)
		}
		if got := clicked(t, s); got != "f;" {
			t.Errorf("clicked %q, want f;", got)
		}
	})
	t.Run("click a host whose shadow root holds an iframe", func(t *testing.T) {
		s := openPointerPage(t, b, srv.URL+"/shadow-frame", 10*time.Second)
		if _, err := stepTimed(s, config.Step{Click: "x-framed#sf"}); err != nil {
			t.Fatalf("click: %v", err)
		}
		if got := clicked(t, s); got != "inner;" {
			t.Errorf("clicked %q, want inner;", got)
		}
	})
	t.Run("cross-origin iframe overlay is named", func(t *testing.T) {
		s := openPointerPage(t, b, srv.URL+"/cross-overlay", 3*time.Second)
		_, err := stepTimed(s, config.Step{Click: "#under"})
		if err == nil || !strings.Contains(err.Error(), "another element covers it: iframe#xo-frame;") {
			t.Fatalf("error = %v, want the iframe named as the cover", err)
		}
	})
	t.Run("cross-site iframe overlay in its own process is named", func(t *testing.T) {
		if testing.Short() {
			t.Skip("launches a browser")
		}
		iso, err := LaunchWith("", LaunchOptions{SiteIsolation: true})
		if err != nil {
			t.Fatalf("launch: %v", err)
		}
		t.Cleanup(iso.Close)
		s := openPointerPage(t, iso, srv.URL+"/cross-overlay", 3*time.Second)
		targets, err := proto.TargetGetTargets{}.Call(iso.rod)
		if err != nil {
			t.Fatal(err)
		}
		oopif := false
		for _, ti := range targets.TargetInfos {
			if ti.Type == "iframe" && strings.Contains(ti.URL, "localhost") {
				oopif = true
			}
		}
		if !oopif {
			t.Fatal("the cross-site frame is not out of process; the case is not exercised")
		}
		_, err = stepTimed(s, config.Step{Click: "#under"})
		if err == nil || !strings.Contains(err.Error(), "another element covers it: iframe#xo-frame;") {
			t.Fatalf("error = %v, want the iframe named as the cover", err)
		}
	})
}

// TestPointerErrFailsClosed: of an error from rod or Chrome, only the
// context's error and Frostfall's own messages pass; nothing the page set
// (a remote object's description, an exception's text, CDP's data) does.
func TestPointerErrFailsClosed(t *testing.T) {
	obj := &proto.RuntimeRemoteObject{Type: "object", Description: "button#go." + secret}
	cases := []struct {
		name string
		in   error
		want string
	}{
		{"stale object", fmt.Errorf("wrapped: %w", &rod.ObjectNotFoundError{RuntimeRemoteObject: obj}), errNavigated.Error()},
		{"page exception", &rod.EvalError{RuntimeExceptionDetails: &proto.RuntimeExceptionDetails{Text: "leak " + secret}}, errPageThrew.Error()},
		{"context destroyed", &cdp.Error{Code: -32000, Message: "Execution context was destroyed.", Data: secret}, errNavigated.Error()},
		{"other cdp error", &cdp.Error{Code: -32602, Message: "Invalid " + secret, Data: secret}, "the browser refused a command of the step (CDP error -32602)"},
		{"unknown error", errors.New("something " + secret), "the step failed in the browser (*errors.errorString)"},
		{"deadline", fmt.Errorf("%s: %w", secret, context.DeadlineExceeded), "context deadline exceeded"},
		{"cancelled", fmt.Errorf("%s: %w", secret, context.Canceled), "context canceled"},
		{"own sentinel", fmt.Errorf("%s: %w", secret, errDetached), errDetached.Error()},
		{"element not found", &rod.ElementNotFoundError{}, "cannot find element"},
	}
	for _, c := range cases {
		got := pointerErr(c.in)
		if got.Error() != c.want {
			t.Errorf("%s: pointerErr = %q, want %q", c.name, got, c.want)
		}
		if strings.Contains(got.Error(), secret) {
			t.Errorf("%s: the page's text passed: %q", c.name, got)
		}
	}
	if pointerErr(nil) != nil {
		t.Error("pointerErr(nil) is not nil")
	}
}

// TestPressOfACharacterCountsAsTyping: a run of press steps can type a value
// as fill does, so a single character marks the session as holding one.
func TestPressOfACharacterCountsAsTyping(t *testing.T) {
	b := launch(t)
	srv := httptest.NewServer(edgePage(`<input id="pw" autofocus>`))
	t.Cleanup(srv.Close)
	for _, c := range []struct {
		key  string
		want bool
	}{{"h", true}, {"7", true}, {"Tab", false}, {"Enter", false}} {
		s := openPointerPage(t, b, srv.URL, 10*time.Second)
		if err := s.Step(config.Step{Press: c.key}, srv.URL, "load", 0); err != nil {
			t.Fatalf("press %s: %v", c.key, err)
		}
		if s.filled != c.want || s.strictNames() != c.want {
			t.Errorf("press %q: filled = %v, strictNames = %v, want %v", c.key, s.filled, s.strictNames(), c.want)
		}
	}
}
