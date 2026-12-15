package main

import (
	"net/http"
	"log"
)

const port = "8080"
const filepathRoot = "."

func handlerReadiness(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Context-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	w.Write([]byte("OK"))
}

func main() {
	// to route requests
	mux := http.NewServeMux()
	fileServer := http.FileServer(http.Dir(filepathRoot))
	// handler to app path, with standard file server to a directory, here root
	mux.Handle("/app/", http.StripPrefix("/app", fileServer))

	// new /healthz readiness endpoint, accepting any HTTP method
	mux.HandleFunc("/healthz", handlerReadiness)

	// server configs
	server := &http.Server{
		Handler: mux,
		Addr: ":" + port,
	}
	defer server.Close()

	log.Fatal(server.ListenAndServe())


}

