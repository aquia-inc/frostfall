package browser

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/aquia-inc/frostfall/internal/config"
)

// shadowComponents defines the web components the pointer tests use. Every
// button records its clicks and mouseovers on document.body, so a test can
// tell the handler inside a shadow root ran, closed roots included.
const shadowComponents = `<script>
const record = (b, id) => {
	b.addEventListener('click', () => { document.body.dataset.clicked = (document.body.dataset.clicked || '') + id + ';'; });
	b.addEventListener('mouseover', () => { document.body.dataset.hovered = id; });
};
const css = '<style>button { width: 160px; height: 40px; } button:hover { background: rgb(255, 0, 0); }</style>';
customElements.define('x-open', class extends HTMLElement {
	connectedCallback() {
		if (this.shadowRoot) return;
		const r = this.attachShadow({ mode: 'open' });
		r.innerHTML = css + '<button>Open</button>';
		record(r.querySelector('button'), this.id);
	}
});
customElements.define('x-closed', class extends HTMLElement {
	connectedCallback() {
		if (this.done) return;
		this.done = true;
		const r = this.attachShadow({ mode: 'closed' });
		r.innerHTML = css + '<button>Closed</button>';
		record(r.querySelector('button'), this.id);
	}
});
// x-outer holds an x-open in its own (closed) shadow root.
customElements.define('x-outer', class extends HTMLElement {
	connectedCallback() {
		if (this.done) return;
		this.done = true;
		const r = this.attachShadow({ mode: 'closed' });
		r.innerHTML = '<div><x-open id="' + this.id + '-inner"></x-open></div>';
	}
});
// x-slot renders its light-DOM children through a slot.
customElements.define('x-slot', class extends HTMLElement {
	connectedCallback() {
		if (this.shadowRoot) return;
		this.attachShadow({ mode: 'open' }).innerHTML = '<div style="padding: 4px"><slot></slot></div>';
	}
});
// x-veil puts a full-page overlay inside its shadow root.
customElements.define('x-veil', class extends HTMLElement {
	connectedCallback() {
		if (this.shadowRoot) return;
		this.attachShadow({ mode: 'open' }).innerHTML =
			'<div id="veil" class="backdrop" style="position: fixed; inset: 0; z-index: 10"></div>';
	}
});
</script>`

func pointerSite(t *testing.T) *httptest.Server {
	t.Helper()
	page := func(body string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html")
			// Hosts shrink to their content, as design-system components do, so
			// the point at the host's center lands on the button inside it.
			_, _ = w.Write([]byte("<!DOCTYPE html><html><head><title>t</title>" +
				"<style>x-open, x-closed, x-outer, x-slot { display: inline-block; }</style></head><body>" +
				body + shadowComponents + "</body></html>"))
		}
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/components", page(`
		<x-open id="open"></x-open>
		<x-closed id="closed"></x-closed>
		<x-outer id="outer"></x-outer>
		<x-slot id="slot"><button id="slotted" style="width: 160px; height: 40px">Slotted</button></x-slot>
		<button id="plain" style="width: 160px; height: 40px">Plain</button>
		<script>
			document.querySelector('#slotted').addEventListener('click', () => { document.body.dataset.clicked = (document.body.dataset.clicked || '') + 'slotted;'; });
			document.querySelector('#slotted').addEventListener('mouseover', () => { document.body.dataset.hovered = 'slotted'; });
			document.querySelector('#plain').addEventListener('click', () => { document.body.dataset.clicked = (document.body.dataset.clicked || '') + 'plain;'; });
		</script>`))
	mux.HandleFunc("/covered", page(`
		<x-open id="host"></x-open>
		<button id="plain">Plain</button>
		<div id="overlay" class="scrim modal-backdrop" style="position: fixed; inset: 0; z-index: 10"></div>`))
	mux.HandleFunc("/veiled", page(`
		<button id="plain">Plain</button>
		<x-veil id="cover"></x-veil>`))
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func openPointerPage(t *testing.T, b *Browser, url string, timeout time.Duration) *Session {
	t.Helper()
	s, err := b.NewSession(url, config.Viewport{Width: 800, Height: 600}, "load", 0, timeout)
	if err != nil {
		t.Fatalf("session: %v", err)
	}
	t.Cleanup(s.Close)
	return s
}

func bodyData(t *testing.T, s *Session, key string) string {
	t.Helper()
	raw, err := s.Eval(`(k) => document.body.dataset[k] || ''`, key)
	if err != nil {
		t.Fatalf("eval: %v", err)
	}
	return strings.Trim(string(raw), `"`)
}

// TestClickAndHoverReachShadowDOM covers issue #85: click and hover on a web
// component whose button is in its shadow root timed out, because the
// covered check could not walk from the button up to the host.
func TestClickAndHoverReachShadowDOM(t *testing.T) {
	b := launch(t)
	srv := pointerSite(t)

	cases := []struct {
		name, selector, want string
	}{
		{"open shadow root", "x-open#open", "open"},
		{"closed shadow root", "x-closed#closed", "closed"},
		{"component nested in another's shadow root", "x-outer#outer", "outer-inner"},
		{"host of slotted light-DOM content", "x-slot#slot", "slotted"},
		{"slotted light-DOM child", "#slotted", "slotted"},
		{"plain light-DOM button", "#plain", "plain"},
	}
	for _, c := range cases {
		t.Run("click "+c.name, func(t *testing.T) {
			s := openPointerPage(t, b, srv.URL+"/components", 10*time.Second)
			if err := s.Step(config.Step{Click: c.selector}, srv.URL, "load", 0); err != nil {
				t.Fatalf("click: %v", err)
			}
			if got := bodyData(t, s, "clicked"); got != c.want+";" {
				t.Errorf("clicks recorded = %q, want %q", got, c.want+";")
			}
		})
		if c.want == "plain" {
			continue // the plain button has no mouseover recorder
		}
		t.Run("hover "+c.name, func(t *testing.T) {
			s := openPointerPage(t, b, srv.URL+"/components", 10*time.Second)
			if err := s.Step(config.Step{Hover: c.selector}, srv.URL, "load", 0); err != nil {
				t.Fatalf("hover: %v", err)
			}
			if got := bodyData(t, s, "hovered"); got != c.want {
				t.Errorf("mouseover recorded on %q, want %q", got, c.want)
			}
			if got := bodyData(t, s, "clicked"); got != "" {
				t.Errorf("hover clicked: %q", got)
			}
		})
	}

	t.Run("hover applies :hover inside an open shadow root", func(t *testing.T) {
		s := openPointerPage(t, b, srv.URL+"/components", 10*time.Second)
		if err := s.Step(config.Step{Hover: "x-open#open"}, srv.URL, "load", 0); err != nil {
			t.Fatalf("hover: %v", err)
		}
		raw, err := s.Eval(`() => document.querySelector('#open').shadowRoot.querySelector('button').matches(':hover')`)
		if err != nil {
			t.Fatalf("eval: %v", err)
		}
		if string(raw) != "true" {
			t.Errorf("the shadow button does not match :hover after the hover step")
		}
	})
}

// TestCoveredElementFailsNamingTheCover keeps the covered check for a real
// overlay: the step waits out the test's time, then fails with an error that
// names what covers the element rather than a bare timeout.
func TestCoveredElementFailsNamingTheCover(t *testing.T) {
	b := launch(t)
	srv := pointerSite(t)

	cases := []struct {
		name, path, step, selector, want string
	}{
		{"click on a covered host", "/covered", "click", "x-open#host", `click "x-open#host": another element covers it: div#overlay.scrim.modal-backdrop`},
		{"click on a covered button", "/covered", "click", "#plain", `click "#plain": another element covers it: div#overlay.scrim.modal-backdrop`},
		{"hover on a covered host", "/covered", "hover", "x-open#host", `hover "x-open#host": another element covers it: div#overlay.scrim.modal-backdrop`},
		{"click under an overlay in a shadow root", "/veiled", "click", "#plain", `click "#plain": another element covers it: div#veil.backdrop inside the shadow DOM of x-veil#cover`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := openPointerPage(t, b, srv.URL+c.path, 2*time.Second)
			st := config.Step{Click: c.selector}
			if c.step == "hover" {
				st = config.Step{Hover: c.selector}
			}
			start := time.Now()
			err := s.Step(st, srv.URL, "load", 0)
			if err == nil {
				t.Fatalf("%s on a covered element succeeded", c.step)
			}
			if took := time.Since(start); took > 5*time.Second {
				t.Errorf("the step took %s, past its 2s timeout", took)
			}
			if !strings.Contains(err.Error(), c.want) {
				t.Errorf("error = %q, want it to contain %q", err, c.want)
			}
			if !errors.Is(err, context.DeadlineExceeded) {
				t.Errorf("error %q does not unwrap to the deadline", err)
			}
			s.setTimeout(5 * time.Second) // the step spent the session's budget
			if got := bodyData(t, s, "clicked"); got != "" {
				t.Errorf("a covered element was clicked: %q", got)
			}
		})
	}
}
