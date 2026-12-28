// Test-only pool Gateway for the standalone image CI. Only the named services
// exercised by those scripts get host-local sockets. The guest publishes none.
package main

import (
	"context"
	"crypto/subtle"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/cocofhu/grasp/link"
	"github.com/cocofhu/grasp/link/linktest"
)

func main() {
	var reg link.Registry
	dir := os.Args[1]
	agent := link.Agent{Generation: "ci", Pool: "ci", Instance: "ci-guest", Key: os.Getenv(link.RunnerKeyEnv)}
	binding := agent.Binding()
	if binding == "" {
		log.Fatal("missing allocation key")
	}
	mux := http.NewServeMux()
	mux.HandleFunc(link.RegistrationPath, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get(link.GenerationHeader) != agent.Generation || r.Header.Get(link.PoolHeader) != agent.Pool || r.Header.Get(link.InstanceHeader) != agent.Instance || subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+agent.Key)) != 1 {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		linktest.Register(&reg, w, r, binding)
	})
	for name, target := range map[string]link.Target{
		"activity": {Service: link.Activity}, "session": {Service: link.Session}, "ide": {Service: link.IDE},
		"app": {Service: link.Application, Port: 3000}, "vite": {Service: link.Application, Port: 5173},
	} {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			log.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(strconv.Itoa(ln.Addr().(*net.TCPAddr).Port)), 0600); err != nil {
			log.Fatal(err)
		}
		go serve(ln, &reg, binding, target)
	}
	ln, err := net.Listen("tcp", ":"+os.Args[2])
	if err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "port"), []byte(strconv.Itoa(ln.Addr().(*net.TCPAddr).Port)), 0600); err != nil {
		log.Fatal(err)
	}
	srv := http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	log.Fatal(srv.ServeTLS(ln, filepath.Join(dir, "tls.crt"), filepath.Join(dir, "tls.key")))
}
func serve(ln net.Listener, r *link.Registry, binding string, target link.Target) {
	for {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		go func() {
			defer conn.Close()
			ctx := context.Background()
			service, err := linktest.Request(ctx, r, binding, target)
			if err != nil {
				return
			}
			defer service.Close()
			link.Relay(ctx, service, conn)
		}()
	}
}
