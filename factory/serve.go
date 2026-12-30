//go:build ignore

// serve.go is a tiny static server for the factory dashboard.
// Run from the repository root:  go run factory/serve.go
// Then open http://localhost:8099
package main

import (
	"fmt"
	"log"
	"net/http"
	"os"
)

const addr = "127.0.0.1:8099"

func main() {
	dir := "factory"
	if _, err := os.Stat(dir); err != nil {
		log.Fatalf("directory %q not found: run this command from the repository root", dir)
	}

	files := http.FileServer(http.Dir(dir))
	mux := http.NewServeMux()
	mux.Handle("/", noCache(files))

	fmt.Printf("Factory dashboard: http://%s\n", addr)
	log.Fatal(http.ListenAndServe(addr, mux))
}

// noCache makes sure the dashboard always sees the latest board.json.
func noCache(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}
