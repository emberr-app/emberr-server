package api

import (
	"net/http"
	"slices"

	"github.com/emberr-app/emberr-server/internal/auth"
)

const (
	waitlistPath  = "/v1/waitlist"
	websiteOrigin = "https://emberr.app"
)

var waitlistDevices = []string{"android", "windows", "linux"}

type joinWaitlistRequest struct {
	Email   string   `json:"email"`
	Devices []string `json:"devices"`
}

func handleJoinWaitlist(waitlist *auth.Waitlist) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var request joinWaitlistRequest
		if err := readJSON(w, r, &request); err != nil {
			writeError(w, r, err)
			return
		}
		email, err := checkEmail(request.Email)
		if err != nil {
			writeError(w, r, err)
			return
		}
		if !areValidDevices(request.Devices) {
			writeError(w, r, newBadRequestError("devices must list at least one of android, windows and linux, each at most once"))
			return
		}

		if err := waitlist.Join(r.Context(), email, request.Devices); err != nil {
			writeError(w, r, err)
			return
		}
		w.WriteHeader(http.StatusOK)
	}
}

func areValidDevices(devices []string) bool {
	if len(devices) == 0 {
		return false
	}
	for index, device := range devices {
		isRepeated := slices.Contains(devices[:index], device)
		if isRepeated || !slices.Contains(waitlistDevices, device) {
			return false
		}
	}
	return true
}

func allowWebsite(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", websiteOrigin)
		next(w, r)
	}
}

func handleWaitlistPreflight(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Methods", http.MethodPost)
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
	w.WriteHeader(http.StatusNoContent)
}
