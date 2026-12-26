package pluginapi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
)

// extractPageLocale returns a minimal JSON object containing the pages keys
// owned by a plugin from a full admin locale file: pages.<id> plus any
// prefixed page groups such as pages.<id>_list. Missing keys yield an empty
// pages object.
func extractPageLocale(localePath, pluginID string) ([]byte, error) {
	raw, err := os.ReadFile(localePath)
	if err != nil {
		return nil, err
	}
	var root map[string]json.RawMessage
	if err := json.Unmarshal(raw, &root); err != nil {
		return nil, fmt.Errorf("parse %s: %w", localePath, err)
	}
	pagesRaw, ok := root["pages"]
	if !ok {
		return []byte("{\n  \"pages\": {}\n}\n"), nil
	}
	var pages map[string]json.RawMessage
	if err := json.Unmarshal(pagesRaw, &pages); err != nil {
		return nil, fmt.Errorf("parse pages in %s: %w", localePath, err)
	}
	outPages := map[string]json.RawMessage{}
	prefix := pluginID + "_"
	for key, entry := range pages {
		if key == pluginID || strings.HasPrefix(key, prefix) {
			outPages[key] = entry
		}
	}
	out := map[string]any{"pages": outPages}
	data, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

// mergePageLocale merges the plugin-owned pages keys from fragment into the
// host locale file without rewriting the whole JSON tree (preserves sibling
// key order).
func mergePageLocale(hostLocalePath string, fragment []byte, pluginID string) error {
	var frag struct {
		Pages map[string]json.RawMessage `json:"pages"`
	}
	if err := json.Unmarshal(fragment, &frag); err != nil {
		return fmt.Errorf("parse locale fragment: %w", err)
	}
	if len(frag.Pages) == 0 {
		return nil
	}

	raw, err := os.ReadFile(hostLocalePath)
	if err != nil {
		return err
	}
	s := strings.ReplaceAll(string(raw), "\r\n", "\n")

	keys := make([]string, 0, len(frag.Pages))
	for key := range frag.Pages {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		block, err := formatLocalePageBlock(key, frag.Pages[key])
		if err != nil {
			return err
		}
		merged, err := upsertLocalePageBlock(s, key, block)
		if err != nil {
			return fmt.Errorf("%s: %w", hostLocalePath, err)
		}
		s = merged
	}
	return os.WriteFile(hostLocalePath, []byte(s), 0o644)
}

// upsertLocalePageBlock replaces an existing pages.<key> object in s, or
// inserts the block right after the opening of the pages object.
func upsertLocalePageBlock(s, key, block string) (string, error) {
	const pagesOpen = `"pages": {`
	i := strings.Index(s, pagesOpen)
	if i < 0 {
		return "", fmt.Errorf("cannot find pages object")
	}
	pagesStart := i + len(pagesOpen)
	pagesEnd, err := findMatchingBrace(s, pagesStart-1)
	if err != nil {
		return "", err
	}
	keyMarker := fmt.Sprintf(`"%s": {`, key)
	if idx := strings.Index(s[pagesStart:pagesEnd], keyMarker); idx >= 0 {
		abs := pagesStart + idx
		end, err := findMatchingBrace(s, abs+len(keyMarker)-1)
		if err != nil {
			return "", err
		}
		// Include trailing comma if present.
		replaceEnd := end + 1
		if replaceEnd < len(s) && s[replaceEnd] == ',' {
			replaceEnd++
		}
		for replaceEnd < len(s) && (s[replaceEnd] == '\n' || s[replaceEnd] == '\r') {
			replaceEnd++
		}
		return s[:abs] + block + ",\n" + s[replaceEnd:], nil
	}
	// Insert after "pages": {
	return s[:pagesStart] + "\n    " + block + "," + s[pagesStart:], nil
}

func formatLocalePageBlock(pluginID string, entry json.RawMessage) (string, error) {
	var pretty bytes.Buffer
	if err := json.Indent(&pretty, entry, "    ", "  "); err != nil {
		return "", err
	}
	body := pretty.String()
	// json.Indent on an object keeps the leading '{'; strip indent on first line.
	return fmt.Sprintf(`"%s": %s`, pluginID, body), nil
}

func findMatchingBrace(s string, openIdx int) (int, error) {
	if openIdx < 0 || openIdx >= len(s) || s[openIdx] != '{' {
		return -1, fmt.Errorf("expected '{' at %d", openIdx)
	}
	depth := 0
	inString := false
	escape := false
	for i := openIdx; i < len(s); i++ {
		c := s[i]
		if inString {
			if escape {
				escape = false
				continue
			}
			if c == '\\' {
				escape = true
				continue
			}
			if c == '"' {
				inString = false
			}
			continue
		}
		switch c {
		case '"':
			inString = true
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return i, nil
			}
		}
	}
	return -1, fmt.Errorf("unbalanced braces")
}

// componentToPageDir maps a Menu Component such as "/system/user/index" → "system/user".
func componentToPageDir(component string) (string, error) {
	c := strings.Trim(component, "/")
	if c == "" || strings.Contains(c, "..") {
		return "", fmt.Errorf("invalid component %q", component)
	}
	parts := strings.Split(c, "/")
	if len(parts) == 0 {
		return "", fmt.Errorf("invalid component %q", component)
	}
	if parts[len(parts)-1] == "index" && len(parts) > 1 {
		parts = parts[:len(parts)-1]
	}
	return strings.Join(parts, "/"), nil
}
