package httpx

import (
	"encoding/json"
	"net/http"
)

// Envelope matches MoviePilot-Frontend's strict 3-key ApiResponse contract:
// { "success": boolean, "message": string, "data": any }.
type Envelope struct {
	Success bool   `json:"success"`
	Message string `json:"message"`
	Data    any    `json:"data"`
}

// OK writes a 200 strict 3-key envelope with data.
func OK(w http.ResponseWriter, data any) {
	OKMessage(w, "", data)
}

// OKMessage writes a 200 strict 3-key envelope with message and data.
func OKMessage(w http.ResponseWriter, message string, data any) {
	write(w, http.StatusOK, Envelope{Success: true, Message: message, Data: data})
}

// Fail writes a strict 3-key failure envelope with the given HTTP status.
func Fail(w http.ResponseWriter, status int, message string) {
	write(w, status, Envelope{Success: false, Message: message, Data: nil})
}

// RawJSON writes an unwrapped JSON payload (only for /healthz and pluginApi endpoints like /login/access-token).
func RawJSON(w http.ResponseWriter, status int, v any) {
	write(w, status, v)
}

func write(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
