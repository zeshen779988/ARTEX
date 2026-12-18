// Command lab runs the benchmark's deliberately vulnerable target.
//
//	go run ./bench/lab/cmd/lab -addr 127.0.0.1:18080
package main

import (
	"flag"
	"log"
	"net/http"
	"time"

	"github.com/Autumn-27/artex/bench/lab"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:18080", "listen address (loopback by default — this app is intentionally vulnerable)")
	flag.Parse()
	l, err := lab.New()
	if err != nil {
		log.Fatal(err)
	}
	defer l.Close()
	srv := &http.Server{Addr: *addr, Handler: l.Handler(), ReadHeaderTimeout: 10 * time.Second}
	log.Printf("[bench-lab] intentionally vulnerable target listening on http://%s", *addr)
	log.Fatal(srv.ListenAndServe())
}