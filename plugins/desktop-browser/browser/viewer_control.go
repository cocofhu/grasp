package browser

import (
	"context"
	"time"
)

// The engine can outlive many viewers. A page handle belongs to exactly
// one of them, even when a replacement viewer adopts the very same page.
func (se *Session) checkControl(ctx context.Context) error {
	if se.life.Err() != nil || se.svc.ctx.Err() != nil {
		return ErrViewerClosed
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	stop := context.AfterFunc(se.life, cancel)
	defer stop()
	if !se.authorized(ctx, se.viewer) {
		return ErrViewerClosed
	}
	current, err := se.svc.resolveDesktop(ctx, se.launch.name)
	if err != nil || current != se.launch || se.life.Err() != nil || se.svc.ctx.Err() != nil {
		return ErrViewerClosed
	}
	return ctx.Err()
}

func (v *viewerPage) control(run func(Page) error) error {
	if err := v.session.checkControl(v.session.life); err != nil {
		return err
	}
	return run(v.session.page)
}

func (v *viewerPage) Goto(url string) error {
	return v.control(func(p Page) error { return p.Goto(url) })
}

func (v *viewerPage) OpenTab(url string) error {
	return v.control(func(p Page) error { return p.OpenTab(url) })
}

func (v *viewerPage) Navigate(action string) error {
	return v.control(func(p Page) error { return p.Navigate(action) })
}

func (v *viewerPage) SetInspect(on bool) error {
	return v.control(func(p Page) error { return p.SetInspect(on) })
}

func (v *viewerPage) SetViewport(width, height int, dpr float64) error {
	return v.control(func(p Page) error { return p.SetViewport(width, height, dpr) })
}

func (v *viewerPage) DispatchMouse(event MouseEvent) error {
	return v.control(func(p Page) error { return p.DispatchMouse(event) })
}

func (v *viewerPage) DispatchKey(event KeyEvent) error {
	return v.control(func(p Page) error { return p.DispatchKey(event) })
}

func (v *viewerPage) StartScreencast(onFrame func(Frame)) error {
	return v.control(func(p Page) error { return p.StartScreencast(onFrame) })
}

func (v *viewerPage) URL(ctx context.Context) (string, error) {
	if err := v.session.checkControl(ctx); err != nil {
		return "", err
	}
	return v.session.page.URL(ctx)
}
