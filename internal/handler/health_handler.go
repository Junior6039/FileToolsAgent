package handler

import (
	"encoding/json"
	"net/http"

	"file-agent/internal/middleware"
)

// HandleHealth 健康检查
func (svc *AgentService) HandleHealth(w http.ResponseWriter, r *http.Request) error {
	if middleware.SetCORS(w, r) {
		return nil
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	return json.NewEncoder(w).Encode(map[string]interface{}{
		"status":          "ok",
		"framework":       "trpc-agent-go",
		"active_provider": svc.cfg.LLM.ActiveProvider,
		"supported_types": svc.extractorService.SupportedTypes(),
	})
}
