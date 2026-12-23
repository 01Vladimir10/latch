// Command google runs the fake Google for the end-to-end test and prints its
// address. POST /control?do=... changes its behaviour.
package main

import (
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"

	"latch/internal/gdrive/fakegoogle"
)

func main() {
	fake := fakegoogle.New()
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		log.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle("/", fake)
	mux.HandleFunc("/control", func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("do") {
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
	fmt.Println("http://" + listener.Addr().String())
	log.Fatal(http.Serve(listener, mux))
}
