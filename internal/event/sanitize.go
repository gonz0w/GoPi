package event

import (
	"bytes"
	"encoding/json"
	"io"
	"regexp"
	"strings"
	"unicode/utf8"
)

const (
	maxSanitizedDataBytes = 1 << 20
	maxSanitizedTextBytes = 64 << 10
	redactedValue         = "***"
)

var (
	privateKeyBlockRE     = regexp.MustCompile(`(?s)-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----.*?-----END [A-Z0-9 ]*PRIVATE KEY-----`)
	privateKeyRemainderRE = regexp.MustCompile(`(?s)-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----.*`)
	authorizationRE       = regexp.MustCompile(`(?i)\b(authorization\s*[:=]\s*)((?:bearer|basic)\s+)([A-Za-z0-9._~+/%:=-]+)`)
	authSchemeRE          = regexp.MustCompile(`(?i)\b((?:bearer|basic)\s+)([A-Za-z0-9._~+/%:=-]{8,})`)
	assignmentRE          = regexp.MustCompile(`(?i)((?:\\?["'])?(?:proxy[-_]?authorization|authorization|aws[-_]?access[-_]?key[-_]?id|aws[-_]?secret[-_]?access[-_]?key|x[-_]?api[-_]?key|api[-_]?key|secret[-_]?key|private[-_]?key|access[-_]?token|refresh[-_]?token|session[-_]?token|auth[-_]?token|id[-_]?token|token|client[-_]?secret|password|passwd|secret|credential)(?:\\?["'])?\s*[:=]\s*)(\\?["'][^"'\r\n]*\\?["']|[^\s,;}\]]+)`)
	sourceExpressionRE    = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*(?:\.[A-Za-z_][A-Za-z0-9_]*)+$`)
	identifierRE          = regexp.MustCompile(`^[A-Za-z_][A-Za-z_]*$`)
)

// Sanitize returns a copy safe for persistence or presentation. Event metadata
// is retained; only untrusted data fields are rewritten.
func Sanitize(ev Event) Event {
	ev.ID = StripTerminalControls(ev.ID)
	ev.RunID = StripTerminalControls(ev.RunID)
	ev.ParentRunID = StripTerminalControls(ev.ParentRunID)
	ev.SessionID = StripTerminalControls(ev.SessionID)
	ev.ConversationSessionID = StripTerminalControls(ev.ConversationSessionID)
	ev.Type = StripTerminalControls(ev.Type)
	ev.Source = StripTerminalControls(ev.Source)
	ev.Data = SanitizeData(ev.Data)
	return ev
}

// SanitizeData recursively redacts explicitly sensitive JSON fields. Oversized
// or malformed data fails closed rather than persisting an uninspected payload.
func SanitizeData(data json.RawMessage) json.RawMessage {
	if len(data) == 0 {
		return data
	}
	if len(data) > maxSanitizedDataBytes {
		return json.RawMessage(`{"redacted":"event data exceeded sanitization limit"}`)
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return mustMarshal(SanitizeText(string(data)))
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return mustMarshal(SanitizeText(string(data)))
	}
	return mustMarshal(sanitizeJSONValue(value, ""))
}

// SanitizeField applies free-text credential redaction only to fields expected
// to carry diagnostics or process/provider output. Other fields retain ordinary
// source and model text while still having terminal controls removed.
func SanitizeField(key, value string) string {
	if isFreeTextField(key) {
		return SanitizeText(value)
	}
	return StripTerminalControls(value)
}

// SanitizeText removes terminal controls and obvious credentials from bounded
// diagnostic text. Unscanned overflow is discarded so it cannot leak.
func SanitizeText(value string) string {
	truncated := len(value) > maxSanitizedTextBytes
	if truncated {
		value = value[:maxSanitizedTextBytes]
	}
	value = sanitizeCredentials(value)
	if truncated {
		value += "\n[redacted: output exceeded sanitization limit]"
	}
	return value
}

// SanitizeDiagnostic scans a complete paste before line selection so multiline
// credentials cannot straddle an excerpt boundary.
func SanitizeDiagnostic(value string) string {
	if len(value) > maxSanitizedDataBytes {
		return ""
	}
	return assignmentRE.ReplaceAllString(sanitizeCredentials(value), "${1}***")
}

func sanitizeCredentials(value string) string {
	value = StripTerminalControls(value)
	value = privateKeyBlockRE.ReplaceAllString(value, "[REDACTED PRIVATE KEY]")
	value = privateKeyRemainderRE.ReplaceAllString(value, "[REDACTED PRIVATE KEY]")
	value = replaceAuthorization(value)
	value = authSchemeRE.ReplaceAllString(value, `${1}***`)
	value = assignmentRE.ReplaceAllStringFunc(value, redactAssignment)
	return value
}

// SanitizeProse treats credential assignments as literals even when a short
// value resembles a source identifier. Use it for recorded decision notes.
func SanitizeProse(text string) string {
	return assignmentRE.ReplaceAllString(SanitizeText(text), "${1}***")
}

// IsSensitiveKey reports keys whose values must never be emitted. Separators
// and casing are ignored to cover common JSON and structured-log conventions.
func IsSensitiveKey(key string) bool {
	normalized := normalizeKey(key)
	switch normalized {
	case "apikey", "xapikey", "authorization", "password", "passwd", "secret",
		"clientsecret", "privatekey", "credential", "credentials", "accesstoken",
		"refreshtoken", "sessiontoken", "authtoken", "idtoken", "secretkey",
		"awsaccesskeyid", "awssecretaccesskey", "proxyauthorization":
		return true
	}
	return strings.HasSuffix(normalized, "apikey") ||
		strings.HasSuffix(normalized, "password") ||
		strings.HasSuffix(normalized, "secret") ||
		strings.HasSuffix(normalized, "secretkey") ||
		strings.HasSuffix(normalized, "token") ||
		strings.HasSuffix(normalized, "privatekey")
}

func sanitizeJSONValue(value any, key string) any {
	if IsSensitiveKey(key) {
		return redactedValue
	}
	switch typed := value.(type) {
	case map[string]any:
		clean := make(map[string]any, len(typed))
		for childKey, child := range typed {
			cleanKey := StripTerminalControls(childKey)
			clean[cleanKey] = sanitizeJSONValue(child, cleanKey)
		}
		return clean
	case []any:
		for i, child := range typed {
			typed[i] = sanitizeJSONValue(child, key)
		}
		return typed
	case string:
		return SanitizeField(key, typed)
	default:
		return value
	}
}

func isFreeTextField(key string) bool {
	switch normalizeKey(key) {
	case "output", "stdout", "stderr", "error", "reason", "message", "detail",
		"diagnostic", "response", "responsebody", "provideroutput", "body", "text", "content":
		return true
	default:
		return false
	}
}

func normalizeKey(key string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(key) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func replaceAuthorization(value string) string {
	return authorizationRE.ReplaceAllStringFunc(value, func(match string) string {
		parts := authorizationRE.FindStringSubmatch(match)
		if len(parts) != 4 {
			return "[REDACTED AUTHORIZATION]"
		}
		return parts[1] + parts[2] + redactedValue
	})
}

func redactAssignment(match string) string {
	parts := assignmentRE.FindStringSubmatch(match)
	if len(parts) != 3 || !isCredentialLiteral(parts[2]) {
		return match
	}
	value := parts[2]
	switch {
	case strings.HasPrefix(value, `\"`):
		value = `\"` + redactedValue + `\"`
	case strings.HasPrefix(value, `"`):
		value = `"` + redactedValue + `"`
	case strings.HasPrefix(value, `\'`):
		value = `\'` + redactedValue + `\'`
	case strings.HasPrefix(value, `'`):
		value = `'` + redactedValue + `'`
	default:
		value = redactedValue
	}
	return parts[1] + value
}

func isCredentialLiteral(value string) bool {
	quoted := strings.HasPrefix(value, `"`) || strings.HasPrefix(value, `'`) ||
		strings.HasPrefix(value, `\"`) || strings.HasPrefix(value, `\'`)
	plain := strings.Trim(value, `\"'`)
	if plain == "" || plain == redactedValue || strings.HasPrefix(plain, "[") || strings.HasPrefix(plain, "<") {
		return false
	}
	lower := strings.ToLower(plain)
	for _, prefix := range []string{"$", "%", "=", "os.", "env.", "process.", "config.", "settings.", "getenv(", "secret("} {
		if strings.HasPrefix(lower, prefix) {
			return false
		}
	}
	for _, placeholder := range []string{"example", "example-token", "your-api-key", "replace-me", "changeme", "dummy", "test", "xxx"} {
		if lower == placeholder {
			return false
		}
	}
	if len(plain) < 6 {
		return false
	}
	if strings.Contains(plain, "(") && strings.HasSuffix(plain, ")") {
		return false
	}
	if sourceExpressionRE.MatchString(plain) {
		return false
	}
	if !quoted && identifierRE.MatchString(plain) && lower != "secret" && lower != "password" {
		return false
	}
	return true
}

func mustMarshal(value any) json.RawMessage {
	data, err := json.Marshal(value)
	if err != nil {
		return json.RawMessage(`{"redacted":"event data could not be sanitized"}`)
	}
	return data
}

// StripTerminalControls removes ANSI/ECMA-48 escape and string-control
// sequences, including unterminated OSC payloads. Newlines and tabs are kept.
func StripTerminalControls(value string) string {
	var out strings.Builder
	out.Grow(len(value))
	for i := 0; i < len(value); {
		switch value[i] {
		case 0x1b:
			i = skipEscape(value, i)
			continue
		case 0x9b:
			i = skipCSI(value, i+1)
			continue
		case 0x9d, 0x90, 0x98, 0x9e, 0x9f:
			i = skipStringControl(value, i+1)
			continue
		}
		r, size := utf8.DecodeRuneInString(value[i:])
		if r >= 0x80 && r <= 0x9f {
			switch r {
			case 0x9b:
				i = skipCSI(value, i+size)
			case 0x90, 0x98, 0x9d, 0x9e, 0x9f:
				i = skipStringControl(value, i+size)
			default:
				i += size
			}
			continue
		}
		if (r < 0x20 && r != '\n' && r != '\t') || r == 0x7f {
			i += size
			continue
		}
		out.WriteString(value[i : i+size])
		i += size
	}
	return out.String()
}

func skipEscape(value string, start int) int {
	if start+1 >= len(value) {
		return len(value)
	}
	switch value[start+1] {
	case '[':
		return skipCSI(value, start+2)
	case ']', 'P', 'X', '^', '_':
		return skipStringControl(value, start+2)
	default:
		return start + 2
	}
}

func skipCSI(value string, i int) int {
	for i < len(value) {
		if value[i] >= 0x40 && value[i] <= 0x7e {
			return i + 1
		}
		i++
	}
	return len(value)
}

func skipStringControl(value string, i int) int {
	for i < len(value) {
		if value[i] == 0x07 || value[i] == 0x9c {
			return i + 1
		}
		if value[i] == 0x1b && i+1 < len(value) && value[i+1] == '\\' {
			return i + 2
		}
		if i+1 < len(value) && value[i] == 0xc2 && value[i+1] == 0x9c {
			return i + 2
		}
		i++
	}
	return len(value)
}
