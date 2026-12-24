package admin

import (
	"context"
	"encoding/json"

	"github.com/learningdog1/ada_prune/internal/config"
	"github.com/learningdog1/ada_prune/internal/gateway/privacy"
)

// PrivacyDryRunResult is the settings-page preview: what would be caught
// and what the upstream would see instead. It is computed locally and
// never persisted.
type PrivacyDryRunResult struct {
	Hits    map[string]int `json:"hits"`
	Preview string         `json:"preview"`
}

// maxDryRunBytes bounds the preview input; the data plane has its own,
// larger body cap.
const maxDryRunBytes = 256 << 10

// PrivacyDryRun runs the detector over text under the given kind switches
// (the saved ones when kinds is nil), regardless of whether redaction is
// enabled, so the operator can see the effect before turning it on —
// including switches they have not saved yet.
func (s *Service) PrivacyDryRun(ctx context.Context, text string, kinds map[string]bool) (PrivacyDryRunResult, error) {
	if len(text) > maxDryRunBytes {
		return PrivacyDryRunResult{}, Errorf(400, "dry-run text is too large")
	}
	settings := s.d.Cfg.Get().Privacy
	if kinds != nil {
		settings.Kinds = kinds
		if err := config.ValidatePrivacy(settings); err != nil {
			return PrivacyDryRunResult{}, FieldError(400, "privacy", "%v", err)
		}
	}
	policy := privacy.PolicyFrom(settings.Enabled, settings.Action, settings.Restore, settings.Kinds)
	// Same persistent salt as the data plane, so preview placeholders
	// match real requests. The salt itself never leaves the store.
	salt, err := s.d.Store.PrivacySalt()
	if err != nil {
		return PrivacyDryRunResult{}, Errorf(500, "privacy placeholder salt unavailable")
	}
	preview, hits, err := privacy.DryRun(policy, text, salt)
	if err != nil {
		return PrivacyDryRunResult{}, Errorf(500, "privacy dry-run failed: %v", err)
	}
	out := PrivacyDryRunResult{Hits: map[string]int{}, Preview: preview}
	for kind, count := range hits {
		out.Hits[string(kind)] = count
	}
	return out, nil
}

// PrivacySaltResetResult confirms a salt rotation. It never carries
// the salt.
type PrivacySaltResetResult struct {
	Reset bool `json:"reset"`
}

// ResetPrivacySalt rotates the placeholder salt. Every placeholder
// changes from the next request on; upstream prompt caches go cold
// once and old placeholders become unlinkable to new ones.
func (s *Service) ResetPrivacySalt(ctx context.Context) (PrivacySaltResetResult, error) {
	if err := s.d.Store.ResetPrivacySalt(); err != nil {
		return PrivacySaltResetResult{}, Errorf(500, "privacy placeholder salt reset failed")
	}
	return PrivacySaltResetResult{Reset: true}, nil
}

// validatePrivacyPatch checks a settings patch's privacy object before it
// reaches the config file, so a bad action or kind is a 400 with a field
// name rather than a save failure.
func validatePrivacyPatch(patch map[string]any) error {
	raw, ok := patch["privacy"]
	if !ok {
		return nil
	}
	encoded, err := json.Marshal(raw)
	if err != nil {
		return FieldError(400, "privacy", "privacy settings are not an object")
	}
	var settings config.PrivacySettings
	if err := json.Unmarshal(encoded, &settings); err != nil {
		return FieldError(400, "privacy", "privacy settings are malformed")
	}
	if settings.Action == "" {
		settings.Action = "redact"
	}
	if err := config.ValidatePrivacy(settings); err != nil {
		return FieldError(400, "privacy", "%v", err)
	}
	return nil
}
