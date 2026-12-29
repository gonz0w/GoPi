package codevium

type coldExamples [5]struct{ args, want string }

var coldCases = map[string][2]coldTask{
	"pagination": {
		{
			name: "PageCount", stub: `(total, size int) int { return total/size }`,
			intent:   "Count pages for total records, including a partial last page. Return zero for nonpositive total or size. Avoid integer overflow.",
			examples: coldExamples{{`0, 10`, "0"}, {`15, 0`, "0"}, {`20, 10`, "2"}, {`int(^uint(0)>>1), int(^uint(0)>>1)`, "1"}, {`41, 10`, "5"}},
		},
		{
			name: "PageWindow", stub: `(ids []int, start, limit int) []int { return ids }`,
			intent:   "Return at most limit IDs starting at zero-based start. Clamp negative start to zero. Return an empty slice for nonpositive limit or start beyond the data.",
			examples: coldExamples{{`[]int{3,4}, -1, 1`, "[3]"}, {`nil, 2, 1`, "[]"}, {`[]int{5}, 0, 0`, "[]"}, {`[]int{1,2}, 2, 1`, "[]"}, {`[]int{5,7,9}, 1, 8`, "[7 9]"}},
		},
	},
	"text": {
		{
			name: "SearchKey", stub: `(s string) string { return strings.ToLower(s) }`,
			intent:   "Use strings to lowercase the text, trim whitespace and replace each run of whitespace with one hyphen. Preserve punctuation.",
			examples: coldExamples{{`"  Go  Pi  "`, "go-pi"}, {`"A\tB\nC"`, "a-b-c"}, {`"   "`, ""}, {`"É!\u2003X"`, "é!-x"}, {`"  Crème  BRÛLÉE! "`, "crème-brûlée!"}},
		},
		{
			name: "Preview", stub: `(s string, limit int) string { return s }`,
			intent:   "Limit text by Unicode rune count. For truncation include one final ellipsis rune (…) within the limit. Return empty for a nonpositive limit.",
			examples: coldExamples{{`"café", 4`, "café"}, {`"abc", 1`, "…"}, {`"ok", 0`, ""}, {`"猫🐾a", 2`, "猫…"}, {`"猫🐾 café", 4`, "猫🐾 …"}},
		},
	},
	"inventory": {
		{
			name: "Stock", stub: `(counts map[string]int, sku string, reserved int) int { return counts[sku] }`,
			intent:   "Return available units for sku after subtracting reserved. Ignore negative reservations. Never report negative stock.",
			examples: coldExamples{{`nil, "x", 1`, "0"}, {`map[string]int{"x":2}, "x", 5`, "0"}, {`map[string]int{"x":3}, "x", -2`, "3"}, {`map[string]int{"x":-2}, "x", -1`, "0"}, {`map[string]int{"a":17,"b":3}, "a", 4`, "13"}},
		},
		{
			name: "Reorder", stub: `(stock, target, pack int) int { return target-stock }`,
			intent:   "Return units to order to reach target in whole packs. Round the shortage up. Return zero if already stocked or pack is nonpositive. Stock and target are between 0 and 10000.",
			examples: coldExamples{{`8, 8, 4`, "0"}, {`8, 4, 2`, "0"}, {`0, 8, 0`, "0"}, {`1, 8, 3`, "9"}, {`7, 18, 4`, "12"}},
		},
	},
	"logs": {
		{
			name: "LogLevel", stub: `(line string) string { return strings.TrimSpace(line) }`,
			intent:   "Trim surrounding whitespace. Extract a leading bracketed level, trim inside the brackets and uppercase it with strings. Return UNKNOWN for absent, empty or unclosed levels.",
			examples: coldExamples{{`"info"`, "UNKNOWN"}, {`" [ ] msg"`, "UNKNOWN"}, {`"[oops"`, "UNKNOWN"}, {`"[ ok ] [more]"`, "OK"}, {`"  [ warn ] queue full"`, "WARN"}},
		},
		{
			name: "CountRuns", stub: `(events []string) int { return len(events) }`,
			intent:   "Count runs of consecutive identical event names. A name that returns after a different event starts a new run. Empty input has no runs.",
			examples: coldExamples{{`nil`, "0"}, {`[]string{"a","a"}`, "1"}, {`[]string{"","a",""}`, "3"}, {`[]string{"",""}`, "1"}, {`[]string{"up","up","down","up","up"}`, "3"}},
		},
	},
	"billing": {
		{
			name: "Discount", stub: `(cents, percent int) int { return cents }`,
			intent:   "Return the price after a percentage discount. Round the discount down to whole cents. Clamp percent to 0 through 100. Input cents are between 0 and 1000000.",
			examples: coldExamples{{`100, -5`, "100"}, {`14, 101`, "0"}, {`101, 50`, "51"}, {`1, 99`, "1"}, {`1299, 15`, "1105"}},
		},
		{
			name: "BillableMinutes", stub: `(seconds, grace int) int { return seconds/60 }`,
			intent:   "Deduct the grace period in seconds, then round any positive remainder up to whole minutes. Both inputs are nonnegative. Use zero when fully covered.",
			examples: coldExamples{{`30, 60`, "0"}, {`100, 40`, "1"}, {`61, 60`, "1"}, {`121, 60`, "2"}, {`301, 60`, "5"}},
		},
	},
	"calendar": {
		{
			name: "OpenAt", stub: `(minute, start, end int) bool { return minute >= start && minute < end }`,
			intent:   "Check if a shop is open at minute. Times are minutes since midnight. Include start and exclude end. Support overnight hours. Equal bounds mean closed.",
			examples: coldExamples{{`60, 60, 120`, "true"}, {`120, 60, 120`, "false"}, {`55, 55, 55`, "false"}, {`1380, 1380, 90`, "true"}, {`20, 1380, 90`, "true"}},
		},
		{
			name: "NextWeekday", stub: `(today, target int) int { return target-today }`,
			intent:   "Return only Go statements for the function body. If today or target is outside 0 through 6, return -1. Otherwise return the number of days until target, from 1 through 7. Equal weekdays mean next week.",
			examples: coldExamples{{`2, 2`, "7"}, {`-1, 1`, "-1"}, {`3, 7`, "-1"}, {`5, 0`, "2"}, {`6, 2`, "3"}},
		},
	},
	"importer": {
		{
			name: "UniqueTags", stub: `(csv string) string { return strings.TrimSpace(csv) }`,
			intent:   "Split unquoted comma-delimited tags. Trim and lowercase with strings. Drop empty and duplicate tags. Join with commas in first-seen order.",
			examples: coldExamples{{`""`, ""}, {`" a, ,A"`, "a"}, {`"B,a,b"`, "b,a"}, {`"A,b, a ,C,"`, "a,b,c"}, {`" Red,BLUE ,red, ,Teal"`, "red,blue,teal"}},
		},
		{
			name: "ColumnIndex", stub: `(header []string, key string) int { if strings.TrimSpace(key) == "" { return -1 }; return 0 }`,
			intent:   "Find the first matching column after trimming spaces and ignoring ASCII case on both sides. Return -1 for blank or missing key. Use strings.",
			examples: coldExamples{{`nil, "id"`, "-1"}, {`[]string{" "}, " "`, "-1"}, {`[]string{"ID","id"}, "id"`, "0"}, {`[]string{"a"," B "}, " b"`, "1"}, {`[]string{"foo"," Name ","name"}, "NAME "`, "1"}},
		},
	},
	"telemetry": {
		{
			name: "RollingMean", stub: `(samples []int, width int) int { return 0 }`,
			intent:   "Return the integer average of the last width samples. Use all samples if fewer exist. Return zero for no data or nonpositive width. Truncate toward zero. Sums fit in int.",
			examples: coldExamples{{`nil, 2`, "0"}, {`[]int{2,5}, 0`, "0"}, {`[]int{-5,2}, 8`, "-1"}, {`[]int{50,-6,1}, 2`, "-2"}, {`[]int{90,4,6,8}, 3`, "6"}},
		},
		{
			name: "PeakStreak", stub: `(samples []int, threshold int) int { return len(samples) }`,
			intent:   "Find the longest consecutive run of samples greater than or equal to threshold. Return zero when no sample qualifies.",
			examples: coldExamples{{`nil, 3`, "0"}, {`[]int{1,2}, 3`, "0"}, {`[]int{3,3,0}, 3`, "2"}, {`[]int{5,0,4,4}, 4`, "2"}, {`[]int{5,2,6,8,7,1}, 5`, "3"}},
		},
	},
	"routing": {
		{
			name: "RoutePath", stub: `(raw string) string { return strings.TrimSpace(raw) }`,
			intent:   "Cut off the query or fragment at the first ? or #. Ensure exactly one leading slash. Drop trailing slashes except for root. Preserve interior slashes. Use strings.",
			examples: coldExamples{{`""`, "/"}, {`"///"`, "/"}, {`"a//b/?q=1"`, "/a//b"}, {`"///a//b#ref"`, "/a//b"}, {`"//v1/items///#today"`, "/v1/items"}},
		},
		{
			name: "MatchPrefix", stub: `(path, prefix string) bool { return strings.HasPrefix(path, prefix) }`,
			intent:   "Match normalized absolute URL paths only at a segment boundary. Exact matches count. Root matches all paths. Ignore trailing slashes on the prefix. Use strings.",
			examples: coldExamples{{`"/cartoon", "/cart"`, "false"}, {`"/v1", "/v1/"`, "true"}, {`"/x", "/"`, "true"}, {`"/a/b", "/a///"`, "true"}, {`"/api/users", "/api/"`, "true"}},
		},
	},
	"queue": {
		{
			name: "Backoff", stub: `(attempt int) int { return 1 }`,
			intent:   "Return a retry delay in seconds. Attempt zero waits one second. Double for each further attempt, cap at 60 seconds and return zero for negative attempts. Handle huge attempts.",
			examples: coldExamples{{`-1`, "0"}, {`0`, "1"}, {`10000`, "60"}, {`6`, "60"}, {`5`, "32"}},
		},
		{
			name: "QueueHead", stub: `(jobs []string, paused map[string]bool) string { return "" }`,
			intent:   "Return the first nonempty job name that is not paused. Missing map entries are active. Return an empty string when none qualifies.",
			examples: coldExamples{{`nil, nil`, ""}, {`[]string{"","a"}, nil`, "a"}, {`[]string{"x"}, map[string]bool{"x":true}`, ""}, {`[]string{"a","b"}, map[string]bool{"a":true}`, "b"}, {`[]string{"a","b","c"}, map[string]bool{"a":true,"b":false}`, "b"}},
		},
	},
	"storage": {
		{
			name: "Extension", stub: `(name string) string { return strings.ToLower(name) }`,
			intent:   "Return the lowercase suffix after the last dot of a base filename. A leading dot alone does not indicate an extension. Return empty for no suffix. Use strings.",
			examples: coldExamples{{`".profile"`, ""}, {`"file."`, ""}, {`"README"`, ""}, {`".env.LOCAL"`, "local"}, {`"backup.TAR.GZ"`, "gz"}},
		},
		{
			name: "DedupIDs", stub: `(ids []int) []int { return ids }`,
			intent:   "Return distinct positive IDs in the original order of their first appearance. Discard zeros and negative IDs.",
			examples: coldExamples{{`nil`, "[]"}, {`[]int{0,-1}`, "[]"}, {`[]int{8,8,7,8}`, "[8 7]"}, {`[]int{4,-4,0,2,4}`, "[4 2]"}, {`[]int{5,2,0,5,9,-2,2}`, "[5 2 9]"}},
		},
	},
	"support": {
		{
			name: "MaskEmail", stub: `(s string) string { return strings.TrimSpace(s) }`,
			intent:   "For an ASCII email with exactly one @ and two nonempty parts, keep the first local character and append ***@ and the unchanged domain. Otherwise return empty. Use strings.",
			examples: coldExamples{{`"@host"`, ""}, {`"a@@b"`, ""}, {`"a@"`, ""}, {`"a@HOST"`, "a***@HOST"}, {`"john@Example.org"`, "j***@Example.org"}},
		},
		{
			name: "Priority", stub: `(severity string, minutes int) string { return strings.ToLower(severity) }`,
			intent:   "Trim severity and lowercase with strings. Return urgent for critical issues or waits of at least 120 minutes, high for major issues or waits of at least 30 minutes, otherwise normal.",
			examples: coldExamples{{`" CRITICAL ", 1`, "urgent"}, {`"minor", 30`, "high"}, {`"minor", 29`, "normal"}, {`" Major\t", 0`, "high"}, {`"major", 120`, "urgent"}},
		},
	},
}
