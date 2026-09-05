package api

import (
	"net/http"
)

// handleEventMatches exposes the event's bracket matches for viewing (AC-R6.6):
// every match across both stages, resolved with participant names. Any signed-in
// user may read them — results are public tournament data, not admin data. An
// event with no bracket yet returns 200 with bracket_url null and no matches.
func (s *Server) handleEventMatches(w http.ResponseWriter, r *http.Request) {
	ev, view, err := s.bracketSvc.ListEventMatches(r.Context(), r.PathValue("id"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	var bracketURL any
	if view.BracketURL != "" {
		bracketURL = view.BracketURL
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"event":         eventView(ev),
		"bracket_url":   bracketURL,
		"group_total":   view.GroupTotal,
		"bracket_total": view.BracketTotal,
		"matches":       view.Matches,
	})
}
