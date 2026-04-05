package response

import "net/http"

func ApplicationJsonError(w http.ResponseWriter, statusCode int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(statusCode)

	w.Write([]byte(`{"error":"` + message + `"}`))
}
