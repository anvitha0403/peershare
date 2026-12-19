package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"time"

	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/s3"

	"github.com/anvitha0403/peershare/auth"
	"github.com/anvitha0403/peershare/handlers"
	"github.com/anvitha0403/peershare/middlewares"
	"github.com/anvitha0403/peershare/repository"
	"github.com/anvitha0403/peershare/services"
	"github.com/anvitha0403/peershare/storage"
	"github.com/anvitha0403/peershare/utils/logger"
	"github.com/anvitha0403/peershare/utils/response"
	"github.com/joho/godotenv"
)

// newObjectStore returns the S3 store when PEERSHARE_MODE=cloud, or nil for local disk storage.
func newObjectStore() (storage.ObjectStore, error) {
	switch mode := strings.ToLower(strings.TrimSpace(os.Getenv("PEERSHARE_MODE"))); mode {
	case "", "local":
		logger.Info("storage mode: local")
		return nil, nil
	case "cloud":
		bucket := strings.TrimSpace(os.Getenv("PEERSHARE_S3_BUCKET"))
		if bucket == "" {
			return nil, errors.New("PEERSHARE_S3_BUCKET must be set in cloud mode")
		}
		cfg, err := awsconfig.LoadDefaultConfig(context.Background())
		if err != nil {
			return nil, fmt.Errorf("load aws config: %w", err)
		}
		logger.Info("storage mode: cloud (bucket %s)", bucket)
		return storage.NewS3Store(s3.NewFromConfig(cfg), bucket), nil
	default:
		return nil, fmt.Errorf("unknown PEERSHARE_MODE %q (expected local or cloud)", mode)
	}
}

func main() {
	logger.Init(true, "debug")

	err := godotenv.Load()
	if err != nil {
		logger.Fatal("Error loading .env file:%v", err)
	}
	store, err := newObjectStore()
	if err != nil {
		logger.Fatal("storage setup failed: %v", err)
	}

	db, err := repository.NewSqlLiteDB()
	if err != nil {
		logger.Fatal("database setup failed: %v", err)
	}

	svc := services.NewService(db, store)
	handlers1 := handlers.NewHandlers(svc)
	mux := http.NewServeMux()

	// Logged-out API calls get 401 JSON; logged-out page visits go to the login page.
	requireAPI := func(next http.HandlerFunc) http.HandlerFunc {
		return auth.Require(svc, func(w http.ResponseWriter, r *http.Request) {
			response.ApplicationJsonError(w, http.StatusUnauthorized, "not logged in")
		})(next).ServeHTTP
	}
	requirePage := func(next http.HandlerFunc) http.HandlerFunc {
		return auth.Require(svc, func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "/login", http.StatusFound)
		})(next).ServeHTTP
	}

	// API routes
	mux.HandleFunc("/health", handlers.HealthHandler)

	// Apply middleware
	handler := middlewares.RecoveryMiddleware(
		middlewares.LoggingMiddleware(mux),
	)

	server := &http.Server{
		Addr: ":8080",

		Handler: handler,

		// Production critical timeouts
		ReadTimeout:       10 * time.Second,
		ReadHeaderTimeout: 5 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	// // // Static files
	// fs := http.FileServer(http.Dir("./static"))

	// In development: use local disk for "live" updates
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServer(http.Dir("./static"))))
	// // mux.Handle("/static/", http.StripPrefix("/static/", fs))

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, "./static/html/download.html")
	})
	mux.HandleFunc("/download", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, "./static/html/download.html")
	})
	mux.HandleFunc("GET /login", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, "./static/html/login.html")
	})
	mux.HandleFunc("GET /register", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, "./static/html/register.html")
	})
	mux.HandleFunc("POST /login", handlers1.LoginHandler)
	mux.HandleFunc("POST /api/register", handlers1.RegisterHandler)
	mux.HandleFunc("POST /logout", handlers1.LogoutHandler)

	mux.HandleFunc("/dashboard", requirePage(func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, "./static/html/dashboard.html")
	}))

	// 2. Action Handlers
	mux.HandleFunc("POST /upload", requireAPI(handlers1.UploadHandler))
	mux.HandleFunc("POST /upload/presign", requireAPI(handlers1.PresignUploadHandler))
	mux.HandleFunc("POST /upload/confirm/{id}", requireAPI(handlers1.ConfirmUploadHandler))
	mux.HandleFunc("GET /api/mode", handlers1.ModeHandler)

	// 3. Path Parameters (Go 1.22+ syntax)
	mux.HandleFunc("DELETE /delete/file/{id}", requireAPI(handlers1.DeleteFileHandler))
	mux.HandleFunc("GET /download/{id}", requireAPI(handlers1.DownloadFileHandler))
	mux.HandleFunc("GET /download-folder/{id}", requireAPI(handlers1.DownloadFolderHandler))
	mux.HandleFunc("DELETE /delete/folder/{id}", requireAPI(handlers1.DeleteFolderHandler))
	mux.HandleFunc("GET /rootfilesandfolders", requireAPI(handlers1.GetRootFilesAndFoldersHandler))
	mux.HandleFunc("GET /folder/content/{id}", requireAPI(handlers1.GetFolderHandler))

	// Start server
	go func() {
		certFile := os.Getenv("TLS_CERT_FILE")
		keyFile := os.Getenv("TLS_KEY_FILE")
		if certFile != "" && keyFile != "" {
			server.Addr = ":8443"
			logger.Info("HTTPS enabled using TLS certificate on %s", server.Addr)
			if err := server.ListenAndServeTLS(certFile, keyFile); err != nil && err != http.ErrServerClosed {
				logger.Fatal("server error: %v", err)
			}
			return
		}

		logger.Info("Server running on %s", server.Addr)
		if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logger.Fatal("server error: %v", err)
		}
	}()

	if err != nil && err != http.ErrServerClosed {
		logger.Fatal("server error: %v", err)
	}

	// Graceful shutdown
	stop := make(chan os.Signal, 1)

	signal.Notify(
		stop,
		os.Interrupt,
	)

	<-stop

	logger.Info("Shutting down server...")

	ctx, cancel := context.WithTimeout(
		context.Background(),
		10*time.Second,
	)
	defer cancel()

	if err := server.Shutdown(ctx); err != nil {

		logger.Error("Shutdown error: %v", err)
	}

	logger.Info("Server exited properly")
}
