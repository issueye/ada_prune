package admin

import (
	"encoding/json"

	"github.com/learningdog1/ada_prune/internal/config"
)

// validateRoutingPatch checks a settings patch's routing object before
// it reaches the config file, so a bad TTL is a 400 with a field name
// rather than a save failure. The patch may carry one field; the other
// keeps its saved value, so only present fields are judged here.
func validateRoutingPatch(patch map[string]any) error {
	raw, ok := patch["routing"]
	if !ok {
		return nil
	}
	encoded, err := json.Marshal(raw)
	if err != nil {
		return FieldError(400, "routing", "routing settings are not an object")
	}
	var settings struct {
		SessionAffinity   *bool `json:"sessionAffinity"`
		SessionTTLMinutes *int  `json:"sessionTtlMinutes"`
	}
	if err := json.Unmarshal(encoded, &settings); err != nil {
		return FieldError(400, "routing", "routing settings are malformed")
	}
	if settings.SessionTTLMinutes != nil {
		probe := config.DefaultRoutingSettings()
		probe.SessionTTLMinutes = *settings.SessionTTLMinutes
		if err := config.ValidateRouting(probe); err != nil {
			return FieldError(400, "routing", "%v", err)
		}
	}
	return nil
}
