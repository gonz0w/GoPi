package web

import (
	"html"
	"net/url"
	"regexp"
	"strings"
	"unicode/utf8"
)

var (
	ignoredHTML = regexp.MustCompile(`(?is)<!--.*?-->|<(?:script|style|noscript|svg)\b[^>]*>.*?</(?:script|style|noscript|svg)\s*>`)
	anchorHTML  = regexp.MustCompile(`(?is)<a\b[^>]*\bhref\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s>]+))[^>]*>(.*?)</a\s*>`)
	blockHTML   = regexp.MustCompile(`(?i)</?(?:article|aside|blockquote|br|dd|div|dl|dt|figcaption|figure|footer|h[1-6]|header|hr|li|main|nav|ol|p|pre|section|table|tbody|td|th|thead|tr|ul)\b[^>]*>`)
	anyHTML     = regexp.MustCompile(`(?s)<[^>]+>`)
)

func readableText(body []byte, contentType string, base *url.URL) string {
	text := strings.ToValidUTF8(string(body), " ")
	if strings.Contains(strings.ToLower(contentType), "html") || strings.Contains(strings.ToLower(text), "<html") {
		text = ignoredHTML.ReplaceAllString(text, " ")
		text = anchorHTML.ReplaceAllStringFunc(text, func(anchor string) string {
			matches := anchorHTML.FindStringSubmatch(anchor)
			if len(matches) != 5 {
				return anchor
			}
			href := matches[1]
			if href == "" {
				href = matches[2]
			}
			if href == "" {
				href = matches[3]
			}
			label := strings.TrimSpace(anyHTML.ReplaceAllString(matches[4], " "))
			link := readableLink(html.UnescapeString(href), base)
			if link == "" {
				return label
			}
			if label == "" || label == link {
				return link
			}
			return label + " (" + link + ")"
		})
		text = blockHTML.ReplaceAllString(text, "\n")
		text = anyHTML.ReplaceAllString(text, " ")
	}
	text = html.UnescapeString(text)
	return normalizeText(text)
}

func readableLink(raw string, base *url.URL) string {
	link, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || link.Scheme == "javascript" || link.Scheme == "data" {
		return ""
	}
	if base != nil {
		link = base.ResolveReference(link)
	}
	if link.Scheme != "http" && link.Scheme != "https" {
		return ""
	}
	if normalizeHost(link.Hostname()) == "duckduckgo.com" && link.Path == "/l/" {
		if destination := link.Query().Get("uddg"); destination != "" {
			if decoded, err := url.Parse(destination); err == nil && (decoded.Scheme == "http" || decoded.Scheme == "https") {
				link = decoded
			}
		}
	}
	return link.String()
}

func normalizeText(text string) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	lines := strings.Split(text, "\n")
	out := make([]string, 0, len(lines))
	blank := true
	for _, line := range lines {
		line = strings.Join(strings.Fields(line), " ")
		if line == "" {
			if !blank {
				out = append(out, "")
				blank = true
			}
			continue
		}
		out = append(out, line)
		blank = false
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

func clipText(text string, limit int) string {
	if limit <= 0 || len(text) <= limit {
		return text
	}
	const marker = "\n\n[output clipped]"
	contentLimit := limit - len(marker)
	if contentLimit <= 0 {
		return marker[:limit]
	}
	text = text[:contentLimit]
	for !utf8.ValidString(text) {
		text = text[:len(text)-1]
	}
	return strings.TrimSpace(text) + marker
}
