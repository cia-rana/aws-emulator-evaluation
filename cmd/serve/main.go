// Command serve serves the site directory on localhost, for looking at the
// pages before they are published.
package main

import (
	"flag"
	"log"
	"net/http"
	"strings"
	"time"
)

func main() {
	dir := flag.String("dir", "site", "directory to serve")
	addr := flag.String("addr", "localhost:8000", "address to listen on")
	delay := flag.Duration("delay", 0, "wait this long before answering a request for data, to see the pages as on a slow connection")
	flag.Parse()
	files := http.FileServer(http.Dir(*dir))
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if *delay > 0 && strings.HasPrefix(r.URL.Path, "/data/") {
			time.Sleep(*delay)
			// Not from the browser's cache either, or only the first visit is slow.
			w.Header().Set("Cache-Control", "no-store")
		}
		files.ServeHTTP(w, r)
	})
	log.Printf("serving %s at http://%s/", *dir, *addr)
	log.Fatal(http.ListenAndServe(*addr, handler))
}
