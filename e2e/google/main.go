// Command google runs the fake Google for the end-to-end test and prints its
// address. The port can be given as an argument. POST /control?do=... changes its behaviour.
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io"
	"log"
	"net"
	"net/http"
	"os"

	"latch/internal/gdrive/fakegoogle"
	"latch/internal/qr"
)

func main() {
	port := "0"
	if len(os.Args) > 1 {
		port = os.Args[1]
	}
	fake := fakegoogle.New()
	listener, err := net.Listen("tcp4", "127.0.0.1:"+port)
	if err != nil {
		log.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle("/", fake)
	mux.HandleFunc("/control", func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("do") {
		case "token": // Android's sign-in, which has no browser
			fmt.Fprint(w, fake.Access())
			return
		case "revoke":
			fake.Revoke()
		case "deny":
			fake.Set(func(s *fakegoogle.Server) { s.Deny = true })
		case "break":
			fake.Set(func(s *fakegoogle.Server) { s.Status = 503 })
		case "fix":
			fake.Set(func(s *fakegoogle.Server) { s.Deny, s.Status = false, 0 })
		}
		_ = json.NewEncoder(w).Encode(fake.Files())
	})
	// What a camera sees when it is held up to a QR code: one that is sent
	// along as a PNG, or one with ?text=...
	mux.HandleFunc("/camera", func(w http.ResponseWriter, r *http.Request) {
		code, err := io.ReadAll(r.Body)
		if len(code) == 0 {
			code, err = qr.Encode(r.URL.Query().Get("text"), 6)
		}
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		img, err := png.Decode(bytes.NewReader(code))
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		view := image.NewRGBA(image.Rect(0, 0, 1280, 960))
		draw.Draw(view, view.Bounds(), image.NewUniform(color.Gray{200}), image.Point{}, draw.Src)
		size := img.Bounds().Size()
		at := image.Pt((720-size.X)/2, (960-size.Y)/2) // the emulator shows only the left part
		draw.Draw(view, image.Rectangle{Min: at, Max: at.Add(size)}, img, img.Bounds().Min, draw.Src)
		_ = png.Encode(w, view)
	})
	fmt.Println("http://" + listener.Addr().String())
	log.Fatal(http.Serve(listener, mux))
}
