package main

import (
	"context"
	"net/http"
	"os"
	"os/signal"
	"time"

	"github.com/anvitha0403/peershare/handlers"
	"github.com/anvitha0403/peershare/middlewares"
	"github.com/anvitha0403/peershare/repository"
	"github.com/anvitha0403/peershare/services"
	"github.com/anvitha0403/peershare/utils/logger"
)

func main() {

	db, err := repository.NewSqlLiteDB()
	if err != nil {

	}

	logger.Init(true, "debug")

	handlers1 := handlers.NewHandlers(services.NewService(db))
	mux := http.NewServeMux()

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
	// mux.HandleFunc("/login", func(w http.ResponseWriter, r *http.Request) {
	// 	http.ServeFile(w, r, "./static/html/login.html")
	// })

	mux.HandleFunc("/dashboard", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, "./static/html/dashboard.html")
	})

	// 2. Action Handlers
	mux.HandleFunc("POST /upload", handlers1.UploadHandler)

	// 3. Path Parameters (Go 1.22+ syntax)
	mux.HandleFunc("DELETE /delete/file/{id}", (handlers1.DeleteFileHandler))
	mux.HandleFunc("GET /download/{id}", (handlers1.DownloadFileHandler))
	mux.HandleFunc("GET /download-folder/{id}", (handlers1.DownloadFolderHandler))
	mux.HandleFunc("DELETE /delete/folder/{id}", handlers1.DeleteFolderHandler)
	mux.HandleFunc("GET /rootfilesandfolders", handlers1.GetRootFilesAndFoldersHandler)
	mux.HandleFunc("GET /folder/content/{id}", handlers1.GetFolderHandler)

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
