package agent

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"

	"forge/internal/tool"
)

func formatToolObservation(result tool.Result, callErr error, limit int) string {
	content := result.Content
	if content == "" && len(result.Data) > 0 {
		content = string(result.Data)
	}
	if callErr == nil && !result.Truncated && len(result.Continuation) == 0 {
		return boundObservation(content, limit)
	}
	if callErr == nil {
		return boundResultObservation(content, "", result, limit)
	}
	if result.Truncated || len(result.Continuation) > 0 {
		return boundResultObservation(content, callErr.Error(), result, limit)
	}
	if json.Valid([]byte(content)) {
		var output json.RawMessage = []byte(content)
		raw, _ := json.Marshal(struct {
			Error  string          `json:"error"`
			Output json.RawMessage `json:"output"`
		}{Error: callErr.Error(), Output: output})
		return boundObservation(string(raw), limit)
	}
	if content == "" || content == callErr.Error() {
		return boundObservation("Error: "+callErr.Error(), limit)
	}
	return boundObservation("Error: "+callErr.Error()+"\n\nOutput:\n"+content, limit)
}

func boundResultObservation(content, errText string, result tool.Result, limit int) string {
	continuation := normalizedJSON(result.Continuation)
	runes := []rune(content)
	low, high := 0, len(runes)
	best := ""
	for low <= high {
		kept := low + (high-low)/2
		headLen := (kept + 1) / 2
		tailLen := kept - headLen
		envelope := map[string]any{"truncated": result.Truncated || kept < len(runes)}
		if errText != "" {
			envelope["error"] = errText
		}
		if kept == len(runes) {
			envelope["output"] = jsonValue(content)
		} else {
			envelope["omitted_runes"] = len(runes) - kept
			envelope["head"] = string(runes[:headLen])
			envelope["tail"] = string(runes[len(runes)-tailLen:])
		}
		if continuation != nil {
			envelope["continuation"] = continuation
		}
		raw, _ := json.Marshal(envelope)
		candidate := string(raw)
		if len([]rune(candidate)) <= limit {
			best = candidate
			low = kept + 1
		} else {
			high = kept - 1
		}
	}
	if best != "" {
		return best
	}
	return boundedText([]rune("Error: "+errText), limit)
}

func normalizedJSON(raw json.RawMessage) any {
	if len(raw) == 0 {
		return nil
	}
	var value any
	if json.Unmarshal(raw, &value) != nil {
		return string(raw)
	}
	return value
}

func jsonValue(content string) any {
	var value any
	if json.Unmarshal([]byte(content), &value) == nil {
		return value
	}
	return content
}

func boundObservation(content string, limit int) string {
	if limit <= 0 {
		return ""
	}
	runes := []rune(content)
	if len(runes) <= limit {
		return content
	}
	if json.Valid([]byte(content)) {
		var compact bytes.Buffer
		if json.Compact(&compact, []byte(content)) == nil {
			compacted := compact.String()
			if len([]rune(compacted)) <= limit {
				return compacted
			}
			return boundedJSON(compacted, limit)
		}
	}
	return boundedText(runes, limit)
}

func boundedJSON(content string, limit int) string {
	runes := []rune(content)
	low, high := 0, len(runes)
	best := ""
	for low <= high {
		kept := low + (high-low)/2
		headLen := (kept + 1) / 2
		tailLen := kept - headLen
		raw, _ := json.Marshal(struct {
			Truncated    bool   `json:"truncated"`
			OmittedRunes int    `json:"omitted_runes"`
			Head         string `json:"head"`
			Tail         string `json:"tail"`
		}{true, len(runes) - kept, string(runes[:headLen]), string(runes[len(runes)-tailLen:])})
		candidate := string(raw)
		if len([]rune(candidate)) <= limit {
			best = candidate
			low = kept + 1
		} else {
			high = kept - 1
		}
	}
	if best != "" {
		return best
	}
	return boundedText(runes, limit)
}

func boundedText(runes []rune, limit int) string {
	kept := limit
	for {
		omitted := len(runes) - kept
		marker := "\n\n[... " + strconv.Itoa(omitted) + " runes omitted ...]\n\n"
		markerLen := len([]rune(marker))
		newKept := limit - markerLen
		if newKept < 0 {
			markerRunes := []rune(strings.TrimSpace(marker))
			if len(markerRunes) > limit {
				markerRunes = markerRunes[:limit]
			}
			return string(markerRunes)
		}
		if newKept == kept {
			headLen := (kept + 1) / 2
			tailLen := kept - headLen
			return string(runes[:headLen]) + marker + string(runes[len(runes)-tailLen:])
		}
		kept = newKept
	}
}
