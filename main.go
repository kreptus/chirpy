package main

import (
	"net/http"
	"log"
	"sync/atomic"
	"fmt"
	"encoding/json"
	"strings"
	_ "github.com/lib/pq"
	"os"
	"github.com/kreptus/chirpy/internal/database"
	"database/sql"
	"github.com/joho/godotenv"
	"time"
	"github.com/google/uuid"
)

type apiConfig struct {
	fileserverHits atomic.Int32
	database *database.Queries
	platform string
}

type User struct {
	ID uuid.UUID `json:"id"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
	Email string		`json:"email"`
}

type Chirp struct {
	ID uuid.UUID `json:"id"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
	Body string `json:"body"`
	UserID uuid.UUID `json:"user_id"`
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
	if cfg.platform != "dev" {
		respondWithError(w, http.StatusForbidden, "reset is only allowed in dev env")
		return
	}
	cfg.fileserverHits.Store(0)
	if err := cfg.database.DeleteUsers(r.Context()); err != nil {
		respondWithError(w, http.StatusInternalServerError, "Failed to reset users")
		return
	}
	w.WriteHeader(http.StatusOK)
	_,_ = w.Write([]byte("Hits reset to 0 and database reset to initial state"))
}

func (cfg *apiConfig) handlerChirp(w http.ResponseWriter, r *http.Request) {
	type parameters struct {
		Body string `json:"body"`
		UserID uuid.UUID `json:"user_id"`
	}
	decoder := json.NewDecoder(r.Body)
	params := parameters{}
	if err := decoder.Decode(&params); err != nil {
		log.Printf("Error decoding parameters: %s\n", err)
		respondWithError(w, 400, "Something went wrong")
		return
	}
	if len(params.Body) > 140 {
		respondWithError(w, 400, "body too long")
		return
	}

	data, err := cfg.database.CreateChirp(r.Context(), database.CreateChirpParams{
		Body: params.Body,
		UserID: params.UserID,
	})
	if err != nil {
		log.Printf("Error creating chirp: %v", err)
		respondWithError(w, 400, "something went wrong")
		return
	}
	chirp := Chirp{
		ID: data.ID,
		CreatedAt: data.CreatedAt,
		UpdatedAt: data.UpdatedAt,
		Body: data.Body,
		UserID: data.UserID,
	}
	respondWithJson(w, 201, chirp)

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

func (cfg *apiConfig) handlerUser(w http.ResponseWriter, r *http.Request) {
	type parameters struct {
		Email string `json:"email"`
	}
	decoder := json.NewDecoder(r.Body)
	params := parameters{}
	if err := decoder.Decode(&params); err != nil {
		log.Printf("Error decoding parameters: %s\n", err)
		respondWithError(w, 400, "Something went wrong")
		return
	}
	dbUser, err := cfg.database.CreateUser(r.Context(), params.Email)
	if err != nil {
		fmt.Printf("Error creating user")
		return
	}
	user := User{
		ID: dbUser.ID,
		CreatedAt: dbUser.CreatedAt,
		UpdatedAt: dbUser.UpdatedAt,
		Email: dbUser.Email,
	}

	respondWithJson(w, 201, user)
}

func (cfg *apiConfig) handlerGetChirps(w http.ResponseWriter, r *http.Request) {
	chirpsData, err := cfg.database.GetChirps(r.Context())
	if err != nil {
		log.Printf("Error getting chirps: %v", err)
		respondWithError(w, 400, "something wrong")
		return
	}
	chirps := make([]Chirp, len(chirpsData))
	for i, chirp := range chirpsData {
		chirps[i] = Chirp{
			ID: chirp.ID,
			CreatedAt: chirp.CreatedAt,
			UpdatedAt: chirp.UpdatedAt,
			Body: chirp.Body,
			UserID: chirp.UserID,
		}
	}
	respondWithJson(w, 200, chirps)
}

func (cfg *apiConfig) handlerGetChirp(w http.ResponseWriter, r *http.Request) {
	data := r.PathValue("chirpID")
	chirpID, err := uuid.Parse(data)
	if err != nil {
		log.Printf("chirp did not parse as UUID")
		respondWithError(w, 400, "something wrong")
		return
	}
	chirp, err := cfg.database.GetChirp(r.Context(), chirpID)
	if err != nil {
		respondWithError(w, 404, "no chirp of that ID")
		return
	}
	respondWithJson(w, 200, Chirp{
		ID: chirp.ID,
		CreatedAt: chirp.CreatedAt,
		UpdatedAt: chirp.UpdatedAt,
		Body: chirp.Body,
		UserID: chirp.UserID,
	})
}

func main() {
	if err := godotenv.Load(); err != nil {
		log.Printf("warning: could not load .env")
	}
	dbURL := os.Getenv("DB_URL")
	dbPlatform := os.Getenv("PLATFORM")
	db, err := sql.Open("postgres", dbURL)
	if err != nil {
		log.Fatalf("error opening database: %v", err)
	}
	defer db.Close()

	if err := db.Ping(); err != nil {
		log.Fatalf("error connecting to database: %v", err)
	}
	dbQueries := database.New(db)

	apiCfg := &apiConfig{
		database: dbQueries,
		platform: dbPlatform,
	}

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
	//mux.HandleFunc("POST /api/validate_chirp", handlerValidateChirp)
	mux.HandleFunc("POST /api/chirps", apiCfg.handlerChirp)
	mux.HandleFunc("POST /api/users", apiCfg.handlerUser)
	mux.HandleFunc("GET /api/chirps", apiCfg.handlerGetChirps)
	mux.HandleFunc("GET /api/chirps/{chirpID}", apiCfg.handlerGetChirp)

	// server configs
	server := &http.Server{
		Handler: mux,
		Addr: ":" + port,
	}
	defer server.Close()

	log.Fatal(server.ListenAndServe())
}

