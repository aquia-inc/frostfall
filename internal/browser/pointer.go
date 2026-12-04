package browser

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/cdp"
	"github.com/go-rod/rod/lib/proto"
	"github.com/go-rod/rod/lib/utils"
)

// The click and hover steps used go-rod's Element.Click and Element.Hover.
// Both wait for the element to be interactable: rod asks Chrome for the node
// at a point inside the element and checks that node is the element or
// inside it by walking parentElement. For a web component (VA.gov's
// va-button) Chrome returns the deepest node, a <button> in the shadow root,
// and parentElement is null at the shadow root, so the walk never reaches the
// host and rod reports it covered until the timeout. pointerPoint is the same
// check with a walk that crosses shadow boundaries, open or closed, and with
// errors that say why the pointer could not reach the element.
//
// Those errors quote the page, which can be hostile: a login page can name an
// overlay, or set the target's class, from what a fill step typed. So nothing
// the page chose reaches an error unfiltered: names are checked in Go against
// character rules, never in page JS the page could patch, and once a session
// may hold a secret (an authenticated run, or any fill or select) only names
// of built-in HTML elements are printed, without ids or classes.

// elementStateJS reports why el cannot take the pointer yet, or "ok". The
// visibility test is rod's (WaitVisible), so ScrollIntoView, which waits for
// it, does not block once this has passed.
const elementStateJS = `function () {
	if (!this.isConnected) return 'detached';
	const st = getComputedStyle(this);
	if (st.display === 'contents') return 'contents';
	const box = this.getBoundingClientRect();
	if (st.display === 'none' || st.visibility === 'hidden' || !(box.top || box.bottom || box.width || box.height)) return 'hidden';
	if (st.pointerEvents === 'none') return 'nopointer';
	return 'ok';
}`

// pointerCheckJS runs with this as the step's element and node as the node
// Chrome hit-tested at the pointer's point, mapped into this element's
// document. It reports whether node is this or inside it, crossing shadow
// roots (a closed root too: node came from CDP, so it is reachable whatever
// the root's mode). A light-DOM child slotted into a component is a plain
// child of the host, so parentElement alone reaches the host from it.
// Otherwise it returns node's raw name parts and those of the outermost
// shadow host around it; describeCover decides what of them may be printed.
const pointerCheckJS = `function (node) {
	const up = (n) => {
		if (n.parentElement) return n.parentElement;
		const r = n.getRootNode();
		return r && r.nodeType === Node.DOCUMENT_FRAGMENT_NODE && r.host ? r.host : null;
	};
	for (let n = node; n; n = up(n)) {
		if (n === this) return { contains: true };
	}
	const parts = (e) => ({ tag: String(e.localName || ''), id: String(e.id || ''), cls: e.classList ? [...e.classList].map(String) : [] });
	const el = node.nodeType === Node.ELEMENT_NODE ? node : (node.parentElement || node);
	let host = null;
	for (let r = el.getRootNode(); r && r.nodeType === Node.DOCUMENT_FRAGMENT_NODE && r.host; r = r.host.getRootNode()) {
		host = r.host;
	}
	return { contains: false, cover: parts(el), host: host ? parts(host) : null };
}`

// waitReason is why one attempt found el not ready for the pointer, worth
// waiting out: covered (by names the cover) or hidden.
type waitReason struct {
	covered bool
	by      string
}

func (w *waitReason) Error() string { return "not ready for the pointer" }

// waitError is a click or hover that waited until its time ran out. It
// unwraps to the context's error, as rod's bare timeout did.
type waitError struct {
	msg   string
	cause error
}

func (e *waitError) Error() string { return e.msg }
func (e *waitError) Unwrap() error { return e.cause }

// ended says how the wait ended, for waitError's message.
func ended(cause error) string {
	switch {
	case errors.Is(cause, context.DeadlineExceeded):
		return "when the test timeout ran out"
	case errors.Is(cause, context.Canceled):
		return "when the run was cancelled"
	}
	return "when the step ended"
}

func (w waitReason) final(cause error) error {
	if w.covered {
		return &waitError{fmt.Sprintf("another element covers it: %s; it was still there %s (dismiss it or wait for it to go with an earlier step)",
			w.by, ended(cause)), cause}
	}
	return &waitError{fmt.Sprintf("the element is hidden (display: none, visibility: hidden, or inside a hidden element); it was still hidden %s",
		ended(cause)), cause}
}

// Errors that end the wait at once. None quotes the page.
var (
	errDetached  = errors.New("the element was removed from the page before the pointer reached it")
	errNoBox     = errors.New("the element has no box of its own (display: contents); select an element inside it instead")
	errNoPointer = errors.New("the element has pointer-events: none, so the pointer cannot reach it")
	errNoArea    = errors.New("the element has no visible area to put the pointer on (it has no size, or is clipped out of view)")
	errPageThrew = errors.New("the page threw an error while the element was checked")
	errNavigated = errors.New("the page navigated, or the element left it, while the pointer reached for it")
)

// frameCover names a cover that is a frame Frostfall could not trace back to
// the page's own document.
const frameCover = "an embedded frame"

// strictNames reports whether pointer errors in s may name only built-in
// elements: the run is authenticated, or a fill or select step has put
// something in the page that may be a secret.
func (s *Session) strictNames() bool { return s.redact || s.filled }

// pointerPoint waits until el can take the pointer and returns the viewport
// point to send it to: rod's WaitInteractable, with a covered check that
// sees through shadow roots and frames. A covered or hidden element is
// retried until the page's deadline and then reported by the last attempt's
// verdict; one that is gone, has no box, has pointer-events: none or no
// visible area fails at once.
func (s *Session) pointerPoint(el *rod.Element) (*proto.Point, error) {
	ctx := s.page.GetContext()
	var pt *proto.Point
	var last *waitReason
	err := utils.Retry(ctx, rod.DefaultSleeper(), func() (bool, error) {
		p, err := s.interactable(el)
		var w *waitReason
		if errors.As(err, &w) {
			last = w
			return false, nil
		}
		if err != nil && ctx.Err() != nil {
			// The time ran out mid-attempt: the verdict before it stands.
			return true, err
		}
		last = nil
		pt = p
		return true, err
	})
	if err != nil {
		if cause := ctx.Err(); cause != nil && last != nil {
			return nil, last.final(cause)
		}
		return nil, err
	}
	return pt, nil
}

// interactable is one attempt of pointerPoint. A *waitReason error is worth
// retrying.
func (s *Session) interactable(el *rod.Element) (*proto.Point, error) {
	state, err := el.Eval(elementStateJS)
	if err != nil {
		return nil, err
	}
	switch state.Value.Str() {
	case "detached":
		return nil, errDetached
	case "contents":
		return nil, errNoBox
	case "hidden":
		return nil, &waitReason{}
	case "nopointer":
		return nil, errNoPointer
	}
	// A lazily loaded page can hold the element outside the viewport; it
	// never becomes reachable without the scroll.
	if err := el.ScrollIntoView(); err != nil {
		return nil, err
	}
	shape, err := el.Shape()
	if err != nil {
		return nil, err
	}
	pt := shape.OnePointInside()
	if pt == nil {
		return nil, errNoArea
	}
	// The quads are in viewport coordinates and DOM.getNodeForLocation takes
	// document ones, so the scroll offset is added (as rod does).
	scroll, err := s.page.Eval(`() => ({ x: window.scrollX, y: window.scrollY })`)
	if err != nil {
		return nil, err
	}
	at, err := proto.DOMGetNodeForLocation{
		X: int(pt.X) + scroll.Value.Get("x").Int(),
		Y: int(pt.Y) + scroll.Value.Get("y").Int(),
	}.Call(s.page)
	if err != nil {
		if errors.Is(err, cdp.ErrNodeNotFoundAtPos) {
			return nil, errNoArea
		}
		return nil, err
	}
	hit, ok, err := s.inTopDocument(at)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, &waitReason{covered: true, by: frameCover}
	}
	node, err := proto.DOMResolveNode{BackendNodeID: hit}.Call(s.page)
	if err != nil {
		return nil, err
	}
	defer func() { _ = proto.RuntimeReleaseObject{ObjectID: node.Object.ObjectID}.Call(s.page) }()
	res, err := el.Evaluate(rod.Eval(pointerCheckJS, node.Object))
	if err != nil {
		return nil, err
	}
	var check coverCheck
	if err := res.Value.Unmarshal(&check); err != nil {
		// Not the shape pointerCheckJS returns: the page has patched what it
		// calls. Nothing in it is printed.
		check = coverCheck{}
	}
	if check.Contains {
		return pt, nil
	}
	return nil, &waitReason{covered: true, by: describeCover(check, s.strictNames())}
}

// inTopDocument maps the node Chrome hit-tested to the top document, where
// the step's element is. A point over a frame in the page's own process hits
// a node in the frame's document, which lives in another JavaScript world;
// the frame's owner element (an <iframe>) stands for it, one frame at a
// time. A frame in another process is never hit into: the hit test stops at
// its owner element in this document. ok is false for a frame that cannot be
// traced to the top document.
func (s *Session) inTopDocument(at *proto.DOMGetNodeForLocationResult) (proto.DOMBackendNodeID, bool, error) {
	node, frame := at.BackendNodeID, at.FrameID
	if frame == "" || frame == s.page.FrameID {
		return node, true, nil
	}
	tree, err := proto.PageGetFrameTree{}.Call(s.page)
	if err != nil {
		return 0, false, err
	}
	parent := map[proto.PageFrameID]proto.PageFrameID{}
	var walk func(t *proto.PageFrameTree)
	walk = func(t *proto.PageFrameTree) {
		for _, c := range t.ChildFrames {
			parent[c.Frame.ID] = t.Frame.ID
			walk(c)
		}
	}
	walk(tree.FrameTree)
	top := tree.FrameTree.Frame.ID
	for hops := 0; frame != top; hops++ {
		up, known := parent[frame]
		if !known || hops > 16 {
			return 0, false, nil
		}
		owner, err := proto.DOMGetFrameOwner{FrameID: frame}.Call(s.page)
		if err != nil {
			return 0, false, nil
		}
		node, frame = owner.BackendNodeID, up
	}
	return node, true, nil
}

// pointerErr is the only way an error leaves the click and hover steps, and
// it fails closed: what passes is the context's own error, Frostfall's fixed
// messages, and rod's "cannot find element"; everything else is replaced by
// a fixed message. rod's and Chrome's errors can carry the page's text: an
// exception's message (rod.EvalError), or Chrome's description of a remote
// object, tag#id.class as the page set them (rod.ObjectNotFoundError, which
// rod returns when navigation destroyed the element's context). Of a CDP
// error only the code is kept.
func pointerErr(err error) error {
	if err == nil {
		return nil
	}
	var wait *waitError
	if errors.As(err, &wait) {
		return wait
	}
	for _, known := range []error{errDetached, errNoBox, errNoPointer, errNoArea, errPageThrew, errNavigated} {
		if errors.Is(err, known) {
			return known
		}
	}
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return context.DeadlineExceeded
	case errors.Is(err, context.Canceled):
		return context.Canceled
	}
	var gone *rod.ObjectNotFoundError
	if errors.As(err, &gone) {
		return errNavigated
	}
	var threw *rod.EvalError
	if errors.As(err, &threw) {
		return errPageThrew
	}
	var notFound *rod.ElementNotFoundError
	if errors.As(err, &notFound) {
		return &rod.ElementNotFoundError{}
	}
	var cdpErr *cdp.Error
	if errors.As(err, &cdpErr) {
		if navigatedAway(cdpErr.Message) || staleNode(cdpErr.Message) {
			return errNavigated
		}
		return fmt.Errorf("the browser refused a command of the step (CDP error %d)", cdpErr.Code)
	}
	return fmt.Errorf("the step failed in the browser (%T)", err)
}

// staleNode reports a CDP message about a node or object that is no longer
// there: the page replaced it, or navigated.
func staleNode(msg string) bool {
	for _, m := range []string{"Could not find object", "No node with given id", "does not belong to the document", "Could not find node"} {
		if strings.Contains(msg, m) {
			return true
		}
	}
	return false
}

// nameRe is what a printed tag, id or class may look like. Anything else is
// left out rather than escaped or cut: an escape sequence or a 5,000-character
// class is the page's text, and so might be a secret.
var nameRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]{0,39}$`)

// builtinTags are the element names describeCover prints in strict mode: the
// HTML (and a few SVG) elements a browser defines. A custom element's name, or
// an unknown one, is whatever the page chose, and a page can build it from
// what a fill step typed.
var builtinTags = map[string]bool{}

func init() {
	for _, t := range strings.Fields(`a abbr address area article aside audio b bdi bdo blockquote body br
		button canvas caption center cite code col colgroup data datalist dd del details dfn dialog div dl dt
		em embed fieldset figcaption figure font footer form frame h1 h2 h3 h4 h5 h6 header hgroup hr html i
		iframe img input ins kbd label legend li main map mark marquee menu meter nav noscript object ol
		optgroup option output p picture pre progress q s samp search section select slot small source span
		strong sub summary sup table tbody td template textarea tfoot th thead time tr u ul var video
		svg g path rect circle ellipse line polygon polyline text use image`) {
		builtinTags[t] = true
	}
}

// coverCheck is what pointerCheckJS returns: the page's raw names, which
// only describeCover may turn into text.
type coverCheck struct {
	Contains bool       `json:"contains"`
	Cover    *nameParts `json:"cover"`
	Host     *nameParts `json:"host"`
}

type nameParts struct {
	Tag string   `json:"tag"`
	ID  string   `json:"id"`
	Cls []string `json:"cls"`
}

// describeCover names the element the pointer would hit instead of the
// target, as tag#id.class (up to three classes), and the outermost shadow
// host around it. strict leaves out ids, classes and every name that is not
// a built-in element's.
func describeCover(c coverCheck, strict bool) string {
	d := describeParts(c.Cover, strict)
	if c.Host != nil {
		d += " inside the shadow DOM of " + describeParts(c.Host, strict)
	}
	return d
}

func describeParts(p *nameParts, strict bool) string {
	if p == nil {
		return "an element"
	}
	tag := p.Tag
	if strict {
		switch {
		case builtinTags[tag]:
			return tag
		case nameRe.MatchString(tag) && strings.Contains(tag, "-"):
			return "a custom element"
		}
		return "an element"
	}
	if !nameRe.MatchString(tag) {
		return "an element"
	}
	d := tag
	if nameRe.MatchString(p.ID) {
		d += "#" + p.ID
	}
	n := 0
	for _, c := range p.Cls {
		if n == 3 {
			break
		}
		if nameRe.MatchString(c) {
			d += "." + c
			n++
		}
	}
	return d
}

// hover moves the mouse onto el once nothing covers it. Its errors are
// pointerErr's.
func (s *Session) hover(el *rod.Element) error {
	pt, err := s.pointerPoint(el)
	if err != nil {
		return pointerErr(err)
	}
	return pointerErr(s.page.Mouse.MoveTo(*pt))
}

// click hovers el, waits for it to be enabled, and clicks it with the left
// button, as rod's Element.Click does.
func (s *Session) click(el *rod.Element) error {
	if err := s.hover(el); err != nil {
		return err
	}
	if err := el.WaitEnabled(); err != nil {
		if cause := s.page.GetContext().Err(); cause != nil {
			return &waitError{fmt.Sprintf("the element is disabled; it was still disabled %s", ended(cause)), cause}
		}
		return pointerErr(err)
	}
	return pointerErr(s.page.Mouse.Click(proto.InputMouseButtonLeft, 1))
}
