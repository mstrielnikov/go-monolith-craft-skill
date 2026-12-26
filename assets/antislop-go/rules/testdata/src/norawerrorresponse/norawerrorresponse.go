package norawerrorresponse

import "net/http"

func respondError(w http.ResponseWriter, status int, msg string) {
	_ = w
	_ = status
	_ = msg
}

func respondJSON(w http.ResponseWriter, status int, payload map[string]string) {
	_ = w
	_ = status
	_ = payload
}

func BadHandlers(w http.ResponseWriter, err error) {
	http.Error(w, err.Error(), http.StatusInternalServerError)   // want `do not pass raw err\.Error\(\) to http\.Error`
	respondError(w, http.StatusInternalServerError, err.Error()) // want `do not expose raw err\.Error\(\) in a 5xx HTTP error response`
	respondJSON(w, 500, map[string]string{"error": err.Error()}) // want `do not expose raw err\.Error\(\) in a 5xx HTTP error response`
	http.Error(w, err.Error(), http.StatusBadRequest)            // want `do not pass raw err\.Error\(\) to http\.Error`
}

func GoodHandlers(w http.ResponseWriter, err error) {
	_ = err
	http.Error(w, "internal server error", http.StatusInternalServerError)
	respondError(w, http.StatusInternalServerError, "internal server error")
	respondJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal server error"})
}
