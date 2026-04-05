package logger

import (
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

type Level int

var minLevel Level = InfoLevel
var logFile *os.File

const (
	DebugLevel Level = iota
	InfoLevel
	WarnLevel
	ErrorLevel
)

func parseLevel(level string) Level {
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "debug":
		return DebugLevel
	case "info":
		return InfoLevel
	case "warn", "warning":
		return WarnLevel
	case "error":
		return ErrorLevel
	default:
		return InfoLevel
	}
}

func setLevel(level string) {
	minLevel = parseLevel(level)
}

func logf(level Level, label string, format string, args ...any) {
	if level < minLevel {
		return
	}
	_, file, line, ok := runtime.Caller(2)
	if !ok {
		file = "unknown"
		line = 0
	}
	// Use only the base filename
	file = filepath.Base(file)
	log.Printf("[%s] %s:%d %s", label, file, line, fmt.Sprintf(format, args...))
}

func Debug(format string, args ...any) { logf(DebugLevel, "DEBUG", format, args...) }
func Info(format string, args ...any)  { logf(InfoLevel, "INFO", format, args...) }
func Warn(format string, args ...any)  { logf(WarnLevel, "WARN", format, args...) }
func Error(format string, args ...any) { logf(ErrorLevel, "ERROR", format, args...) }
func Fatal(format string, args ...any) {
	logf(ErrorLevel, "FATAL", format, args...)
	os.Exit(1)
}
func Init(enabled bool, level string) error {

	setLevel(level)
	if !enabled {
		log.SetOutput(io.Discard)
		return nil
	}

	configDir, err := os.UserConfigDir()
	if err != nil {
		return err
	}

	logDir := filepath.Join(configDir, "peershare", "logs")
	if err := os.MkdirAll(logDir, 0755); err != nil {
		return err
	}

	logPath := filepath.Join(logDir, "peershare.log")

	logFile, err = os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	//Create a MultiWriter for both the file and Standard Output (terminal)
	multiWriter := io.MultiWriter(os.Stdout, logFile)

	// 3. Set the log output
	log.SetOutput(multiWriter)
	Info("Server started")
	return nil
}

func Close() {
	if logFile != nil {
		_ = logFile.Close()

	}
}
