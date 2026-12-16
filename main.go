package main

import (
	"net/http"
	"log"
	"sync/atomic"
	"fmt"
	"encoding/json"
	"strings"
)

type apiConfig struct {
	fileserverHits atomic.Int32
}

func (cfg *apiConfig) middlewareMetricsInc(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cfg.fileserverHits.Add(1)
		log.Printf("%s %s", r.Method, r.URL.Path)
		next.ServeHTTP(w, r)
	})
}

const port = "8080"
const filepathRoot = "."

func handlerReadiness(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	w.Write([]byte("OK\n"))
}


func (cfg *apiConfig) handlerHits(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html")
	w.WriteHeader(http.StatusOK)
	fmt.Fprintf(
		w, 
		`<html>
	<body>
		<h1>Welcome, Chirpy Admin</h1>
		<p>Chirpy has been visited %d times!</p>
	</body>
</html>`, 
		cfg.fileserverHits.Load(),
	)
	// w.Write([]byte("Hits: "))
}

func (cfg *apiConfig) handlerReset(w http.ResponseWriter, r *http.Request) {
	cfg.fileserverHits.Store(0)
	w.WriteHeader(http.StatusOK)
}

func handlerValidateChirp(w http.ResponseWriter, r *http.Request) {
	type parameters struct {
		Body string `json:"body"`
	}

	decoder := json.NewDecoder(r.Body)
	params := parameters{}
	if err := decoder.Decode(&params); err != nil {
		log.Printf("Error decoding parameters: %s\n", err)
		respondWithError(w, 400, "Something went wrong")
		return
	}
	if len(params.Body) > 140 {
		respondWithError(w, 400, "Chirp is too long")
		return
	}
	type cleanedResp struct {
		CleanedBody string `json:"cleaned_body"`
	}

	respondWithJson(w, 200, cleanedResp{
		CleanedBody: profaneFilter(params.Body),
	})
}

func respondWithJson(w http.ResponseWriter, code int, body any) {

	dat, err := json.Marshal(body)
	if err != nil {
		log.Printf("Error mashalling JSON: %s", err)
		w.WriteHeader(500)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_, _ = w.Write(dat)
}


func respondWithError(w http.ResponseWriter, code int, msg string) {
	type errorResp struct {
		Error string `json:"error"`
	}
	respBody := errorResp{
		Error: msg,
	}
	respondWithJson(w, code, respBody)
}

func profaneFilter(msg string) string {
	notPermitted := map[string]struct{}{"kerfuffle":{}, "sharbert":{}, "fornax":{}}
	words := strings.Split(msg, " ")
	for i, word := range words {
		if _, exists := notPermitted[strings.ToLower(word)]; exists {
			words[i] = "****"
		}
	}
	return strings.Join(words, " ")
}

func main() {
	apiCfg := &apiConfig{}
	// to route requests
	mux := http.NewServeMux()
	fileServer := http.FileServer(http.Dir(filepathRoot)) // -> http.Handler
	// handler to app path, with standard file server to a directory, here root
	//mux.Handle("/app/", http.StripPrefix("/app", fileServer))
	fsHandler := http.StripPrefix("/app", fileServer) // -> http.Handler
	mux.Handle("/app/", apiCfg.middlewareMetricsInc(fsHandler)) 

	// new /healthz readiness endpoint, accepting any HTTP method
	mux.HandleFunc("GET /api/healthz", handlerReadiness)
	mux.HandleFunc("GET /admin/metrics", apiCfg.handlerHits)
	mux.HandleFunc("POST /admin/reset", apiCfg.handlerReset)
	mux.HandleFunc("POST /api/validate_chirp", handlerValidateChirp)

	// server configs
	server := &http.Server{
		Handler: mux,
		Addr: ":" + port,
	}
	defer server.Close()

	log.Fatal(server.ListenAndServe())
}

