package response

import (
	"encoding/json"
	"net/http"
)

func String(w http.ResponseWriter, statusCode int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(statusCode)

	w.Write([]byte(`{"msg":"` + message + `"}`))
}

func ApplicationJson(w http.ResponseWriter, statusCode int, message interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(statusCode)

	json.NewEncoder(w).Encode(message)
}
