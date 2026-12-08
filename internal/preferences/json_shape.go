package preferences

import (
	"bytes"
	"encoding/json"

	"github.com/SisyphusSQ/codex-pulse/internal/jsonshape"
)

func validateLegacyJSONShape(content []byte) error {
	if err := validateJSONDocument(content); err != nil {
		return err
	}
	root, err := decodeExactObject(content,
		[]string{
			"schema_version", "onboarding_version", "onboarding_completed", "codex_home",
			"online_quota_enabled", "reset_credits_enabled",
		},
		nil,
	)
	if err != nil {
		return err
	}
	_, err = decodeObjectField(root, "codex_home", "path", "device_id", "inode", "confirmed_at_ms")
	return err
}

func validateV2JSONShape(content []byte) error {
	if err := validateJSONDocument(content); err != nil {
		return err
	}
	root, err := decodeExactObject(content,
		[]string{
			"schema_version", "revision", "onboarding", "codex_home", "online", "refresh", "updates", "ui",
		},
		[]string{"detached_homes", "pending_switch", "pending_resume", "last_switch"},
	)
	if err != nil {
		return err
	}
	if _, err := decodeObjectField(root, "onboarding", "version", "completed"); err != nil {
		return err
	}
	if err := validateCodexHomeJSON(root["codex_home"]); err != nil {
		return err
	}
	if _, err := decodeObjectFieldExact(root, "online",
		[]string{"quota_enabled", "reset_credits_enabled"},
		[]string{"grok_quota_enabled", "grok_auto_refresh_enabled"},
	); err != nil {
		return err
	}
	return validateSharedPreferencesObjects(root)
}

func validateV3JSONShape(content []byte) error {
	if err := validateJSONDocument(content); err != nil {
		return err
	}
	root, err := decodeExactObject(content,
		[]string{
			"schema_version", "revision", "onboarding", "online", "refresh", "updates", "ui", "providers",
		},
		[]string{"codex_home", "detached_homes", "pending_switch", "pending_resume", "last_switch"},
	)
	if err != nil {
		return err
	}
	if _, err := decodeObjectField(root, "onboarding", "version", "completed"); err != nil {
		return err
	}
	if raw, exists := root["codex_home"]; exists {
		if err := validateCodexHomeJSON(raw); err != nil {
			return err
		}
	}
	if _, err := decodeObjectFieldExact(root, "online", onlineFieldsFor(preferencesSchemaV3), nil); err != nil {
		return err
	}
	if err := validateProvidersJSONFor(root["providers"], preferencesSchemaV3); err != nil {
		return err
	}
	return validateSharedPreferencesObjects(root)
}

func validateCurrentJSONShape(content []byte) error {
	return validateTypedJSONShape(content, CurrentPreferencesSchemaVersion)
}

// validateTypedJSONShape 校验 v4 及之后与当前 Snapshot 同构的文档，按版本限定
// providers 与 online 的精确字段集合。
func validateTypedJSONShape(content []byte, version int) error {
	if err := validateJSONDocument(content); err != nil {
		return err
	}
	root, err := decodeExactObject(content,
		[]string{
			"schema_version", "revision", "onboarding", "online", "refresh", "updates", "ui", "providers",
			"codex_accounts",
		},
		[]string{"codex_home", "detached_homes", "pending_switch", "pending_resume", "last_switch", "opencode_database_paths"},
	)
	if err != nil {
		return err
	}
	if _, exists := root["opencode_database_paths"]; exists && version < CurrentPreferencesSchemaVersion {
		return ErrInvalidPreferences
	}
	if _, err := decodeObjectField(root, "onboarding", "version", "completed"); err != nil {
		return err
	}
	if raw, exists := root["codex_home"]; exists {
		if err := validateCodexHomeJSON(raw); err != nil {
			return err
		}
	}
	if _, err := decodeObjectFieldExact(root, "online", onlineFieldsFor(version), nil); err != nil {
		return err
	}
	if _, err := decodeObjectField(root, "codex_accounts", "retain_quota_history"); err != nil {
		return err
	}
	if err := validateProvidersJSONFor(root["providers"], version); err != nil {
		return err
	}
	return validateSharedPreferencesObjects(root)
}

func onlineFieldsFor(version int) []string {
	fields := []string{
		"quota_enabled", "reset_credits_enabled", "cursor_online_enabled",
		"grok_quota_enabled", "grok_auto_refresh_enabled",
	}
	if version >= preferencesSchemaV6 {
		fields = append(fields, "agy_online_enabled")
	}
	return fields
}

func providerNamesFor(version int) []string {
	names := []string{"codex", "cursor", "grok"}
	if version >= preferencesSchemaV5 {
		names = append(names, "dsh")
	}
	if version >= preferencesSchemaV6 {
		names = append(names, "agy")
	}
	if version >= CurrentPreferencesSchemaVersion {
		names = append(names, "opencode")
	}
	return names
}

func validateProvidersJSONFor(raw json.RawMessage, version int) error {
	names := providerNamesFor(version)
	providers, err := decodeRequiredObject(raw, names...)
	if err != nil {
		return err
	}
	for _, name := range names {
		if _, err := decodeRequiredObject(providers[name], "intent"); err != nil {
			return err
		}
	}
	return nil
}

func validateSharedPreferencesObjects(root map[string]json.RawMessage) error {
	if _, err := decodeObjectField(root, "refresh",
		"quota_interval_seconds", "reset_credits_interval_seconds", "reconcile_interval_seconds",
		"jsonl_debounce_milliseconds",
	); err != nil {
		return err
	}
	updates, err := decodeObjectFieldExact(root, "updates",
		[]string{"auto_check_enabled", "auto_download_enabled", "channel", "check_interval_seconds"},
		[]string{"skipped_version", "snooze_until_ms", "last_check_at_ms"},
	)
	if err != nil {
		return err
	}
	if hasNullField(updates, "skipped_version", "snooze_until_ms", "last_check_at_ms") {
		return ErrInvalidPreferences
	}
	if _, err := decodeObjectField(root, "ui", "locale", "launch_behavior", "overview_range"); err != nil {
		return err
	}
	if raw, exists := root["detached_homes"]; exists {
		if isJSONNull(raw) {
			return ErrInvalidPreferences
		}
		var homes []json.RawMessage
		if err := json.Unmarshal(raw, &homes); err != nil {
			return ErrInvalidPreferences
		}
		for _, home := range homes {
			if err := validateCodexHomeJSON(home); err != nil {
				return err
			}
		}
	}
	if raw, exists := root["pending_switch"]; exists {
		journal, err := decodeRequiredObject(raw,
			"switch_id", "attempt_id", "previous", "target", "strategy", "started_at_ms",
		)
		if err != nil {
			return err
		}
		if err := validateCodexHomeJSON(journal["previous"]); err != nil {
			return err
		}
		if err := validateCodexHomeJSON(journal["target"]); err != nil {
			return err
		}
	}
	if raw, exists := root["pending_resume"]; exists {
		if _, err := decodeRequiredObject(raw,
			"switch_id", "attempt_id", "generation", "target_generation", "strategy", "started_at_ms",
		); err != nil {
			return err
		}
	}
	if raw, exists := root["last_switch"]; exists {
		if _, err := decodeRequiredObject(raw,
			"switch_id", "from_generation", "to_generation", "strategy", "outcome", "finished_at_ms",
		); err != nil {
			return err
		}
	}
	return nil
}

func validateCodexHomeJSON(raw json.RawMessage) error {
	home, err := decodeRequiredObject(raw, "source", "generation", "data_store_key")
	if err != nil {
		return err
	}
	_, err = decodeObjectField(home, "source", "path", "device_id", "inode", "confirmed_at_ms")
	return err
}

func validateJSONDocument(content []byte) error {
	if jsonshape.ValidateDocument(content) != nil {
		return ErrInvalidPreferences
	}
	return nil
}

func decodeObjectField(
	object map[string]json.RawMessage,
	field string,
	required ...string,
) (map[string]json.RawMessage, error) {
	raw, exists := object[field]
	if !exists {
		return nil, ErrInvalidPreferences
	}
	return decodeRequiredObject(raw, required...)
}

func decodeObjectFieldExact(
	object map[string]json.RawMessage,
	field string,
	required []string,
	optional []string,
) (map[string]json.RawMessage, error) {
	raw, exists := object[field]
	if !exists {
		return nil, ErrInvalidPreferences
	}
	return decodeExactObject(raw, required, optional)
}

func decodeRequiredObject(content []byte, required ...string) (map[string]json.RawMessage, error) {
	return decodeExactObject(content, required, nil)
}

func decodeExactObject(
	content []byte,
	required []string,
	optional []string,
) (map[string]json.RawMessage, error) {
	if isJSONNull(content) {
		return nil, ErrInvalidPreferences
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(content, &object); err != nil || object == nil {
		return nil, ErrInvalidPreferences
	}
	allowed := make(map[string]struct{}, len(required)+len(optional))
	for _, field := range required {
		allowed[field] = struct{}{}
		raw, exists := object[field]
		if !exists || isJSONNull(raw) {
			return nil, ErrInvalidPreferences
		}
	}
	for _, field := range optional {
		allowed[field] = struct{}{}
	}
	for field, raw := range object {
		if _, exists := allowed[field]; !exists || isJSONNull(raw) {
			return nil, ErrInvalidPreferences
		}
	}
	return object, nil
}

func hasNullField(object map[string]json.RawMessage, fields ...string) bool {
	for _, field := range fields {
		if raw, exists := object[field]; exists && isJSONNull(raw) {
			return true
		}
	}
	return false
}

func isJSONNull(content []byte) bool {
	return bytes.Equal(bytes.TrimSpace(content), []byte("null"))
}
