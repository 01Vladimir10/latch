package main

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"time"
	"unsafe"

	"github.com/wailsapp/go-webview2/pkg/edge"
)

// lockDownWebView applies browser settings that Wails has no options for.
//
// The important one is autofill: left on, the embedded browser writes what is
// typed into text fields to an unencrypted database in its profile folder.
//
// Wails keeps the browser object private, so this reaches for it by
// reflection. The Wails version is pinned, the caller refuses to run if this
// fails, and the end-to-end test checks the effect.
func lockDownWebView(ctx context.Context) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("unexpected Wails internals: %v", r)
		}
	}()
	frontend := reflect.ValueOf(ctx.Value("frontend")).Elem()
	private := func(name string) reflect.Value {
		f := frontend.FieldByName(name)
		return reflect.NewAt(f.Type(), unsafe.Pointer(f.UnsafeAddr())).Elem()
	}
	chromium := private("chromium").Interface().(*edge.Chromium)
	window := private("mainWindow")

	result := make(chan error, 1)
	// WebView2 may only be used from the UI thread.
	window.MethodByName("Invoke").Call([]reflect.Value{reflect.ValueOf(func() {
		result <- configure(chromium)
	})})
	select {
	case err := <-result:
		return err
	case <-time.After(10 * time.Second):
		return errors.New("the browser did not respond")
	}
}

func configure(c *edge.Chromium) error {
	settings, err := c.GetSettings()
	if err != nil {
		return err
	}
	s4 := settings.GetICoreWebView2Settings4()
	if s4 == nil {
		return errors.New("this WebView2 version is too old")
	}
	if err := errors.Join(s4.PutIsGeneralAutofillEnabled(false), s4.PutIsPasswordAutosaveEnabled(false)); err != nil {
		return err
	}
	general, err1 := s4.GetIsGeneralAutofillEnabled()
	passwords, err2 := s4.GetIsPasswordAutosaveEnabled()
	if err := errors.Join(err1, err2); err != nil {
		return err
	}
	if general || passwords {
		return errors.New("autofill could not be turned off")
	}

	// Wails grants every permission a page asks for. The UI only ever needs
	// the camera, for scanning QR codes.
	for kind := edge.CoreWebView2PermissionKindUnknownPermission; kind < 32; kind++ {
		c.SetPermission(kind, edge.CoreWebView2PermissionStateDeny)
	}
	c.SetPermission(edge.CoreWebView2PermissionKindCamera, edge.CoreWebView2PermissionStateAllow)
	global := reflect.ValueOf(c).Elem().FieldByName("globalPermission")
	reflect.NewAt(global.Type(), unsafe.Pointer(global.UnsafeAddr())).Elem().SetZero()
	return nil
}
