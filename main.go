package main

import (
	"sort"
	"net/http"
	"log"
	"sync/atomic"
	"fmt"
	"encoding/json"
	"strings"
	_ "github.com/lib/pq"
	"os"
	"github.com/kreptus/chirpy/internal/database"
	"github.com/kreptus/chirpy/internal/auth"
	"database/sql"
	"github.com/joho/godotenv"
	"time"
	"github.com/google/uuid"
)

type apiConfig struct {
	fileserverHits atomic.Int32
	database *database.Queries
	platform string
	secret string
	polkaKey string
}

type User struct {
	ID uuid.UUID `json:"id"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
	Email string		`json:"email"`
	HashedPassword string `json:"hashed_password"`
	Token string `json:"token"`
	RefreshToken string `json:"refresh_token"`
	IsChirpyRed bool `json:"is_chirpy_red"`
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
		//UserID uuid.UUID `json:"user_id"`
	}
	decoder := json.NewDecoder(r.Body)
	params := parameters{}
	if err := decoder.Decode(&params); err != nil {
		log.Printf("Error decoding parameters: %s\n", err)
		respondWithError(w, 400, "Something went wrong")
		return
	}
	if len(params.Body) > 140 {
		respondWithError(w, 401, "body too long")
		return
	}

	bearerToken, err := auth.GetBearerToken(r.Header)
	if err != nil {
		log.Printf("%v", err)
		respondWithError(w, 400, "something wrong with bearer token")
		return
	}
	validUserID, err := auth.ValidateJWT(bearerToken, cfg.secret)
	if err != nil {
		log.Printf("%v",err)
		respondWithError(w, 401, "not valid JWT")
		return
	}

	data, err := cfg.database.CreateChirp(r.Context(), database.CreateChirpParams{
		Body: params.Body,
		UserID: validUserID,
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
		UserID: validUserID,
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
		Password string `json:"password"`
		Email string `json:"email"`
	}
	decoder := json.NewDecoder(r.Body)
	params := parameters{}
	if err := decoder.Decode(&params); err != nil {
		log.Printf("Error decoding parameters: %s\n", err)
		respondWithError(w, 400, "Something went wrong")
		return
	}
	hashedPwd, err := auth.HashPassword(params.Password)
	if err != nil {
		log.Printf("error hashing password: %v", err)
		respondWithError(w, 400, "something wrong")
		return
	}
	dbUser, err := cfg.database.CreateUser(r.Context(), database.CreateUserParams{
		Email: params.Email,
		HashedPassword: hashedPwd,
	})
	if err != nil {
		fmt.Printf("Error creating user")
		return
	}
	user := User{
		ID: dbUser.ID,
		CreatedAt: dbUser.CreatedAt,
		UpdatedAt: dbUser.UpdatedAt,
		Email: dbUser.Email,
		IsChirpyRed: dbUser.IsChirpyRed,
	}

	respondWithJson(w, 201, user)
}

func (cfg *apiConfig) handlerGetChirps(w http.ResponseWriter, r *http.Request) {

	authorIDStr := r.URL.Query().Get("author_id")
	sortStr := r.URL.Query().Get("sort")

	var chirpsData []database.Chirp
	var err error

	if authorIDStr != "" {
		authorID, parseErr := uuid.Parse(authorIDStr)
		if parseErr != nil {
			respondWithError(w, 400, "invalid author_id")
			return
		}
		chirpsData, err = cfg.database.GetChirpsByAuthor(r.Context(), authorID)
	} else {
		chirpsData, err = cfg.database.GetChirps(r.Context())
	}
	if err != nil {
		log.Printf("Error getting chirps: %v", err)
		respondWithError(w, 500, "something wrong")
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
	if sortStr == "desc" {
		sort.Slice(chirps, func(i, j int) bool {
			return chirps[i].CreatedAt.After(chirps[j].CreatedAt)
		})	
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

func (cfg *apiConfig) handlerLogin(w http.ResponseWriter, r *http.Request) {
	type parameters struct {
		Password string `json:"password"`
		Email string `json:"email"`
		ExpiresInSeconds int32 `json:"expires_in_seconds"`
	}

	decoder := json.NewDecoder(r.Body)
	params := parameters{}
	if err := decoder.Decode(&params); err != nil {
		log.Printf("error decoding: %v", err)
		respondWithError(w, 400, "wrong params")
		return
	}
	
	var expirationTime time.Duration
	if params.ExpiresInSeconds == 0 || params.ExpiresInSeconds > 60 * 60 {
		expirationTime = 60 * time.Minute
	} else {
		expirationTime = time.Duration(params.ExpiresInSeconds) * time.Second
	}

	user, err := cfg.database.GetUserByEmail(r.Context(), params.Email)
	if err != nil {
		respondWithError(w, 401, "Incorrect email or password")
		return
	}
	match, err := auth.CheckPasswordHash(params.Password, user.HashedPassword)
	if err != nil || match == false {
		respondWithError(w, 401, "Incorrect email or password")
		return
	}
	raw, err := auth.MakeJWT(user.ID, cfg.secret, expirationTime) 
	if err != nil {
		log.Printf("error making JWT: %v", err)
		respondWithError(w, 400, "something wrong")
		return
	}

	refresh_token, err := cfg.database.CreateRefreshToken(
		r.Context(), 
		database.CreateRefreshTokenParams{
			Token: auth.MakeRefreshToken(),
			UserID: user.ID,
			ExpiresAt: time.Now().UTC().Add(60 * 24 * 60 * time.Minute), // 60 days
		},
	)
	if err != nil {
		log.Printf("error creating refresh token: %v", err)
		respondWithError(w, 400, "something wrong")
		return
	}

	respondWithJson(w, 200, User{
		ID: user.ID,
		CreatedAt: user.CreatedAt,
		UpdatedAt: user.UpdatedAt,
		Email: user.Email,
		Token: raw,
		RefreshToken: refresh_token.Token,
		IsChirpyRed: user.IsChirpyRed,
	})
}

func (cfg *apiConfig) handlerRefresh(w http.ResponseWriter, r *http.Request) {
	rawToken, err := auth.GetBearerToken(r.Header)	
	if err != nil {
		fmt.Printf("Couldn't get token: %v", err)
		respondWithError(w, 400, "no token")
		return
	}
	refreshToken, err := cfg.database.GetRefreshToken(r.Context(), rawToken)
	if err != nil {
		respondWithError(w, 401, "token expired, revoked or does not exist")
		return
	}
	if refreshToken.RevokedAt.Valid || refreshToken.ExpiresAt.Before(time.Now().UTC()) {
		respondWithError(w, 401, "token expired or revoked")
		return
	}
	user, err := cfg.database.GetUserFromRefreshToken(r.Context(), refreshToken.Token)
	if err != nil {
		respondWithError(w, 400, "user does not exist for given refresh_token")
		return
	}
	access_token, err := auth.MakeJWT(user.ID, cfg.secret, 60 * time.Minute)
	if err != nil {
		log.Printf("error making JWT: %v", err)
		respondWithError(w, 400, "something wrong")
		return
	}
	type response struct {
		Token string `json:"token"`
	}
	respondWithJson(w, 200, response{Token: access_token}) 	
}

func (cfg *apiConfig) handlerRevoke(w http.ResponseWriter, r *http.Request) {
	rawToken, err := auth.GetBearerToken(r.Header)
	if err != nil {
		respondWithError(w, 400, "no token")
		return
	}
	if err := cfg.database.RevokeRefreshToken(r.Context(), rawToken); err != nil {
		respondWithError(w, 400, "could not find raw token")
		return
	}
	respondWithJson(w, 204, struct{}{})
}

func (cfg *apiConfig) handlerUpdateUser(w http.ResponseWriter, r *http.Request) {
	rawToken, err := auth.GetBearerToken(r.Header)
	if err != nil {
		respondWithError(w, 401, "token malformed or missing")
		return
	}
	user_id, err := auth.ValidateJWT(rawToken, cfg.secret)	
	if err != nil {
		respondWithError(w, 401, "token malformed or missing")
		return
	}
	type request struct {
		Email string `json:"email"`
		Password string `json:"password"`
	}

	decoder := json.NewDecoder(r.Body)
	params := request{}
	if err := decoder.Decode(&params); err != nil {
		respondWithError(w, 400, "error decoding")
		return
	}
	hashedPwd, err := auth.HashPassword(params.Password)
	if err != nil {
		respondWithError(w, 400, "hash failed")
		return
	}
	user, err := cfg.database.UpdateUser(
		r.Context(),
		database.UpdateUserParams{
			HashedPassword: hashedPwd,
			Email: params.Email,
			ID: user_id,
		},
	)
	if err != nil {
		respondWithError(w, 400, "failed to update")
		return
	}
	respondWithJson(w, 200, User{
		ID: user.ID,
		CreatedAt: user.CreatedAt,
		UpdatedAt: user.UpdatedAt,
		Email: user.Email,
		HashedPassword: user.HashedPassword,
		IsChirpyRed: user.IsChirpyRed,
	})
}

func (cfg *apiConfig) handlerDeleteChirp(w http.ResponseWriter, r *http.Request) {
	data := r.PathValue("chirpID")
	chirpId, err := uuid.Parse(data)
	if err != nil {
		respondWithError(w, 400, "invalid id")
		return
	}
	rawToken, err := auth.GetBearerToken(r.Header) 
	if err != nil {
		respondWithError(w, 401, "invalid header for bearer token")
		return
	}
	userId, err := auth.ValidateJWT(rawToken, cfg.secret)
	if err != nil {
		respondWithError(w, 403, "authentication failed")
		return
	}
	chirp, err := cfg.database.GetChirp(r.Context(), chirpId)
	if err != nil {
		respondWithError(w, 404, "chirp not found")
		return
	}
	if chirp.UserID != userId {
		respondWithError(w, 403, "not owner of chirp")
		return
	}
	_ = cfg.database.DeleteChirp(r.Context(), chirpId)
	respondWithJson(w, 204, struct{}{})
}

func (cfg *apiConfig) handlerPolkaWebhook(w http.ResponseWriter, r *http.Request) {
	apiKey, err := auth.GetAPIKey(r.Header) 
	if err != nil {
		respondWithError(w, 401, "missing header")
		return
	}
	if apiKey != cfg.polkaKey {
		respondWithError(w, 401, "api key didnt match")
		return
	}

	type request struct {
		Event string `json:"event"`
		Data struct{
			UserID uuid.UUID `json:"user_id"`
		} `json:"data"`
	}
	
	var req request
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondWithError(w, 400, "couldnt decode request")
		return
	}
	if req.Event != "user.upgraded" {
		respondWithJson(w, 204, struct{}{})
		return
	}
	if err := cfg.database.UpgradeUser(r.Context(), req.Data.UserID); err != nil {
		respondWithError(w, 404, "user cant be found")
		return
	}
	respondWithJson(w, 204, struct{}{})
}

func main() {
	if err := godotenv.Load(); err != nil {
		log.Printf("warning: could not load .env")
	}
	dbURL := os.Getenv("DB_URL")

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
		platform: os.Getenv("PLATFORM"),
		secret: os.Getenv("JWT_SECRET"),
		polkaKey: os.Getenv("POLKA_KEY"),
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
	mux.HandleFunc("POST /api/login", apiCfg.handlerLogin)
	mux.HandleFunc("POST /api/refresh", apiCfg.handlerRefresh)
	mux.HandleFunc("POST /api/revoke", apiCfg.handlerRevoke)
	mux.HandleFunc("PUT /api/users", apiCfg.handlerUpdateUser)
	mux.HandleFunc("DELETE /api/chirps/{chirpID}", apiCfg.handlerDeleteChirp)
	mux.HandleFunc("POST /api/polka/webhooks", apiCfg.handlerPolkaWebhook)

	// server configs
	server := &http.Server{
		Handler: mux,
		Addr: ":" + port,
	}
	defer server.Close()

	log.Fatal(server.ListenAndServe())
}

