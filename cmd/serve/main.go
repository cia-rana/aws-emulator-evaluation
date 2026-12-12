// Command serve serves the site directory on localhost, for looking at the
// pages before they are published.
package main

import (
	"flag"
	"log"
	"net/http"
)

func main() {
	dir := flag.String("dir", "site", "directory to serve")
	addr := flag.String("addr", "localhost:8000", "address to listen on")
	flag.Parse()
	log.Printf("serving %s at http://%s/", *dir, *addr)
	log.Fatal(http.ListenAndServe(*addr, http.FileServer(http.Dir(*dir))))
}
