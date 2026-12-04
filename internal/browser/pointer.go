package browser

import (
	"errors"
	"fmt"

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
// check with a walk that crosses shadow boundaries, open or closed.

// pointerCheckJS runs with this as the step's element and node as the node
// Chrome hit-tested at the pointer's point. It reports whether node is this
// or inside it, crossing shadow roots (a closed root too: node came from CDP,
// so it is reachable whatever the root's mode), and otherwise names node for
// the error. A light-DOM child slotted into a component is a plain child of
// the host, so parentElement alone reaches the host from it.
const pointerCheckJS = `function (node) {
	const up = (n) => {
		if (n.parentElement) return n.parentElement;
		const r = n.getRootNode();
		return r && r.nodeType === Node.DOCUMENT_FRAGMENT_NODE && r.host ? r.host : null;
	};
	for (let n = node; n; n = up(n)) {
		if (n === this) return { contains: true };
	}
	const ident = (s) => /^[A-Za-z_-][A-Za-z0-9_-]{0,39}$/.test(s);
	const one = (e) => {
		let s = e.localName || String(e.nodeName).toLowerCase();
		if (e.id && ident(e.id)) s += '#' + e.id;
		if (e.classList) for (const c of [...e.classList].filter(ident).slice(0, 3)) s += '.' + c;
		return s;
	};
	const el = node.nodeType === Node.ELEMENT_NODE ? node : (node.parentElement || node);
	let cover = one(el);
	let host = null;
	for (let r = el.getRootNode(); r && r.nodeType === Node.DOCUMENT_FRAGMENT_NODE && r.host; r = r.host.getRootNode()) {
		host = r.host;
	}
	if (host) cover += ' inside the shadow DOM of ' + one(host);
	return { contains: false, cover };
}`

// coveredError is a click or hover that never got through: another element
// sat over the target until the test's time ran out. It unwraps to the
// context's error, as rod's bare timeout did.
type coveredError struct {
	by    string
	cause error
}

func (e *coveredError) Error() string {
	return fmt.Sprintf("another element covers it: %s (still covered when the test timeout ran out)", e.by)
}

func (e *coveredError) Unwrap() error { return e.cause }

// errCovered marks one attempt that found the element covered.
var errCovered = errors.New("covered")

// pointerPoint waits until el can take the pointer and returns the viewport
// point to send it to: rod's WaitInteractable, with a covered check that
// sees through shadow roots. A covered element is retried until the page's
// deadline, then reported with what covers it; an element with
// pointer-events: none or no visible shape fails at once, as with rod.
func (s *Session) pointerPoint(el *rod.Element) (*proto.Point, error) {
	var pt *proto.Point
	var cover string
	err := utils.Retry(s.page.GetContext(), rod.DefaultSleeper(), func() (bool, error) {
		p, by, err := s.interactable(el)
		if errors.Is(err, errCovered) {
			cover = by
			return false, nil
		}
		pt = p
		return true, err
	})
	if err != nil {
		if ctxErr := s.page.GetContext().Err(); ctxErr != nil && cover != "" {
			return nil, &coveredError{by: cover, cause: ctxErr}
		}
		return nil, err
	}
	return pt, nil
}

// interactable is one attempt of pointerPoint. On errCovered, by names what
// covers el.
func (s *Session) interactable(el *rod.Element) (pt *proto.Point, by string, err error) {
	// A lazily loaded page can hold the element outside the viewport; it
	// never becomes reachable without the scroll.
	if err := el.ScrollIntoView(); err != nil {
		return nil, "", err
	}
	none, err := el.Eval(`() => getComputedStyle(this).pointerEvents === 'none'`)
	if err != nil {
		return nil, "", err
	}
	if none.Value.Bool() {
		return nil, "", &rod.NoPointerEventsError{Element: el}
	}
	shape, err := el.Shape()
	if err != nil {
		return nil, "", err
	}
	pt = shape.OnePointInside()
	if pt == nil {
		return nil, "", &rod.InvisibleShapeError{Element: el}
	}
	// The quads are in viewport coordinates and DOM.getNodeForLocation takes
	// document ones, so the scroll offset is added (as rod does).
	scroll, err := s.page.Eval(`() => ({ x: window.scrollX, y: window.scrollY })`)
	if err != nil {
		return nil, "", err
	}
	at, err := proto.DOMGetNodeForLocation{
		X: int(pt.X) + scroll.Value.Get("x").Int(),
		Y: int(pt.Y) + scroll.Value.Get("y").Int(),
	}.Call(s.page)
	if err != nil {
		if errors.Is(err, cdp.ErrNodeNotFoundAtPos) {
			return nil, "", &rod.InvisibleShapeError{Element: el}
		}
		return nil, "", err
	}
	node, err := proto.DOMResolveNode{BackendNodeID: at.BackendNodeID}.Call(s.page)
	if err != nil {
		return nil, "", err
	}
	defer func() { _ = proto.RuntimeReleaseObject{ObjectID: node.Object.ObjectID}.Call(s.page) }()
	res, err := el.Evaluate(rod.Eval(pointerCheckJS, node.Object))
	if err != nil {
		return nil, "", err
	}
	if !res.Value.Get("contains").Bool() {
		return nil, res.Value.Get("cover").Str(), errCovered
	}
	return pt, "", nil
}

// hover moves the mouse onto el once nothing covers it.
func (s *Session) hover(el *rod.Element) error {
	pt, err := s.pointerPoint(el)
	if err != nil {
		return err
	}
	return s.page.Mouse.MoveTo(*pt)
}

// click hovers el, waits for it to be enabled, and clicks it with the left
// button, as rod's Element.Click does.
func (s *Session) click(el *rod.Element) error {
	if err := s.hover(el); err != nil {
		return err
	}
	if err := el.WaitEnabled(); err != nil {
		return err
	}
	return s.page.Mouse.Click(proto.InputMouseButtonLeft, 1)
}
