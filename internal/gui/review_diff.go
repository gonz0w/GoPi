package gui

import (
	"fmt"
	"strings"
)

type patchHunk struct {
	oldStart, newStart int
	header             string
	lines              []string
}

type reviewDetail struct {
	patch, notice  string
	source         []string
	hunks          []patchHunk
	added, removed int
}

func fileLines(text string) []string {
	lines := strings.SplitAfter(text, "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

// Trim common edges before allocating the bounded longest-common-subsequence
// table. Never present a partial patch as a complete change.
func editScript(old, next []string) ([]string, bool) {
	var lines []string
	for len(old) > 0 && len(next) > 0 && old[0] == next[0] {
		lines = append(lines, " "+old[0])
		old, next = old[1:], next[1:]
	}
	end := 0
	for end < min(len(old), len(next)) && old[len(old)-1-end] == next[len(next)-1-end] {
		end++
	}
	suffix := old[len(old)-end:]
	old, next = old[:len(old)-end], next[:len(next)-end]
	w := len(next) + 1
	if (len(old)+1)*w > 1<<20 {
		return nil, false
	}
	table := make([]uint16, (len(old)+1)*w)
	for i := len(old) - 1; i >= 0; i-- {
		for j := len(next) - 1; j >= 0; j-- {
			k := i*w + j
			if old[i] == next[j] {
				table[k] = 1 + table[k+w+1]
			} else {
				table[k] = max(table[k+1], table[k+w])
			}
		}
	}
	for i, j := 0, 0; i < len(old) || j < len(next); {
		k := i*w + j
		switch {
		case i < len(old) && j < len(next) && old[i] == next[j]:
			lines = append(lines, " "+old[i])
			i++
			j++
		case j == len(next) || i < len(old) && table[k+w] >= table[k+1]:
			lines = append(lines, "-"+old[i])
			i++
		default:
			lines = append(lines, "+"+next[j])
			j++
		}
	}
	for _, line := range suffix {
		lines = append(lines, " "+line)
	}
	return lines, true
}

func patchRange(start, count int) string {
	if count == 1 {
		return fmt.Sprint(start)
	}
	if count == 0 {
		start--
	}
	return fmt.Sprintf("%d,%d", start, count)
}

func unifiedReview(path, before, after string, addition bool) reviewDetail {
	old, next := fileLines(before), fileLines(after)
	var d reviewDetail
	if len(old)+len(next) > 4096 {
		return reviewDetail{notice: "Too many lines for review. No partial patch."}
	}
	d.source = next
	script, ok := editScript(old, next)
	if !ok {
		d.notice = "Diff exceeds the comparison limit. Source is available."
		return d
	}
	var spans [][2]int
	for i, line := range script {
		switch line[0] {
		case '+':
			d.added++
		case '-':
			d.removed++
		default:
			continue
		}
		start, stop := max(0, i-3), min(len(script), i+4)
		if n := len(spans); n > 0 && start <= spans[n-1][1] {
			spans[n-1][1] = stop
		} else {
			spans = append(spans, [2]int{start, stop})
		}
	}
	if len(spans) == 0 {
		d.notice = "No text changes."
		if addition {
			d.notice = "Empty file added. No text patch."
		}
		return d
	}
	var patch strings.Builder
	from := "a/" + path
	if addition {
		from = "/dev/null"
	}
	fmt.Fprintf(&patch, "--- %s\n+++ b/%s\n", from, path)
	left, right, cursor := 1, 1, 0
	for _, span := range spans {
		start, stop := span[0], span[1]
		left += start - cursor
		right += start - cursor
		h := patchHunk{oldStart: left, newStart: right}
		a, b := 0, 0
		for _, line := range script[start:stop] {
			if line[0] != '+' {
				a++
			}
			if line[0] != '-' {
				b++
			}
			h.lines = append(h.lines, strings.TrimSuffix(line, "\n"))
			if !strings.HasSuffix(line, "\n") {
				h.lines = append(h.lines, "\\ No newline at end of file")
			}
		}
		h.header = fmt.Sprintf("@@ -%s +%s @@", patchRange(left, a), patchRange(right, b))
		d.hunks = append(d.hunks, h)
		fmt.Fprintln(&patch, h.header)
		for _, line := range h.lines {
			fmt.Fprintln(&patch, line)
		}
		left += a
		right += b
		cursor = stop
	}
	d.patch = patch.String()
	return d
}
