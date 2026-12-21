package downloader

import (
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/net/html"
)

var (
	antiBotMarkers = []string{
		"just a moment",
		"cf-browser-verification",
		"challenge-platform",
		"attention required! | cloudflare",
		"cf-turnstile",
		"checking your browser",
		"verify you are human",
	}
	loginTextMarkers = []string{
		"您还未登录",
		"请先登录",
		"not logged in",
		"login required",
	}
	detailMetaRowheads = []string{
		"基本信息", "basic info", "h&r", "hr", "考核",
		"下载", "download", "副标题", "subtitle", "small description", "标签", "tags", "促销",
	}
	negativeHRValues = map[string]bool{
		"无": true, "否": true, "不": true, "不考核": true, "关闭": true, "免": true, "免费": true,
		"免hr": true, "免h&r": true, "no": true, "none": true, "false": true,
		"0": true, "0day": true, "0d": true, "0h": true, "off": true, "-": true, "--": true, "n/a": true,
	}
	hnrEmptyExplicitMarkers = []string{
		"no hit and runs",
		"当前没有h&r",
		"当前没有 h&r",
		"没有h&r",
		"暂无h&r",
		"森马都没有找到",
		"什么都没有找到",
	}
	hnrTableHeaders = []string{"种子", "种子名称", "torrent", "做种", "保种", "状态", "剩余", "hr编号", "h&r"}
	nextPageTexts   = []string{"下一页", "next", "»", ">>"}

	detailIDRe   = regexp.MustCompile(`(?i)(?:^|/)details\.php\?[^#]*\bid=(\d+)`)
	hnrLinkRe    = regexp.MustCompile(`(?i)(?:^|/)(hnr|myhr)\.php(?:\?[^#"']*)?`)
	hrKeyValRe   = regexp.MustCompile(`(?i)(?:^|[\s\x{00a0}|｜;；])H\s*&?\s*R\s*[:：]\s*([^\s\x{00a0}<|｜;；]{1,30})`)
	hrBadgeDayRe = regexp.MustCompile(`(?i)^h(\d{1,2})$`)
	hrDurSubRe   = regexp.MustCompile(`(?i)(\d+(?:\.\d+)?)\s*(days?|day|d|天|hours?|hrs?|hr|h|小时)`)
	hnrIDHrefRe  = regexp.MustCompile(`(?i)^/?hnr\.php\?id=\d+$`)
)

// ExtractTorrentIDFromURL extracts numeric torrent ID from a details.php?id=... URL.
func ExtractTorrentIDFromURL(pageURL string) string {
	m := detailIDRe.FindStringSubmatch(strings.TrimSpace(pageURL))
	if len(m) >= 2 {
		return m[1]
	}
	return ""
}

// SanitizeDetailPageURL strips sensitive query params leaving clean details.php?id=<digits>.
func SanitizeDetailPageURL(pageURL string) string {
	u, err := url.Parse(strings.TrimSpace(pageURL))
	if err != nil || u.Scheme == "" || u.Host == "" {
		return ""
	}
	tid := ExtractTorrentIDFromURL(pageURL)
	if tid == "" {
		return ""
	}
	return fmt.Sprintf("%s://%s/details.php?id=%s", strings.ToLower(u.Scheme), u.Host, tid)
}

func detectInvalidPage(statusCode int, finalURL, body string) string {
	if statusCode != http.StatusOK {
		return fmt.Sprintf("站点返回 HTTP %d", statusCode)
	}
	text := strings.TrimSpace(body)
	if len(text) < 200 {
		return "站点返回页面过短"
	}
	finalLow := strings.ToLower(finalURL)
	if strings.Contains(finalLow, "login.php") || strings.Contains(finalLow, "takelogin.php") || strings.Contains(finalLow, "/login") {
		return "Cookie 已失效（跳转登录页）"
	}
	sample := text
	if len(sample) > 8000 {
		sample = sample[:8000]
	}
	sampleLow := strings.ToLower(sample)
	for _, m := range antiBotMarkers {
		if strings.Contains(sampleLow, m) {
			return "触发站点反爬/验证页面，保守跳过"
		}
	}
	if strings.Contains(sampleLow, `name="username"`) && strings.Contains(sampleLow, `name="password"`) && !strings.Contains(sampleLow, "details.php") {
		return "站点返回登录表单（Cookie 可能失效）"
	}
	for _, m := range loginTextMarkers {
		if strings.Contains(sampleLow, m) {
			return "站点提示未登录"
		}
	}
	return ""
}

func attrVal(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if strings.EqualFold(a.Key, key) {
			return a.Val
		}
	}
	return ""
}

func nodeClasses(n *html.Node) map[string]bool {
	out := map[string]bool{}
	for _, c := range strings.Fields(strings.ToLower(attrVal(n, "class"))) {
		out[c] = true
	}
	return out
}

func nodeText(n *html.Node) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(cur *html.Node) {
		if cur.Type == html.ElementNode && (cur.Data == "script" || cur.Data == "style") {
			return
		}
		if cur.Type == html.TextNode {
			if t := strings.TrimSpace(cur.Data); t != "" {
				if b.Len() > 0 {
					b.WriteByte(' ')
				}
				b.WriteString(t)
			}
		}
		for c := cur.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return b.String()
}

func walkHTML(root *html.Node, fn func(*html.Node) bool) {
	if root == nil || !fn(root) {
		return
	}
	for c := root.FirstChild; c != nil; c = c.NextSibling {
		walkHTML(c, fn)
	}
}

func isDescendantOfNav(n *html.Node) bool {
	for cur := n.Parent; cur != nil; cur = cur.Parent {
		if cur.Type != html.ElementNode {
			continue
		}
		id := strings.ToLower(attrVal(cur, "id"))
		if id == "info_block" || id == "nav" || id == "menu" || id == "mainmenu" {
			return true
		}
		cls := nodeClasses(cur)
		if cls["head"] || cls["menu"] || cls["mainmenu"] {
			return true
		}
	}
	return false
}

func detectHRPageMode(doc *html.Node) string {
	foundMyHR := false
	mode := ""
	walkHTML(doc, func(n *html.Node) bool {
		if n.Type == html.ElementNode && n.Data == "a" {
			if m := hnrLinkRe.FindStringSubmatch(strings.TrimSpace(attrVal(n, "href"))); len(m) >= 2 {
				kind := strings.ToLower(m[1])
				if kind == "hnr" {
					mode = "hnr"
					return false
				}
				if kind == "myhr" {
					foundMyHR = true
				}
			}
		}
		return true
	})
	if mode != "" {
		return mode
	}
	if foundMyHR {
		return "myhr"
	}
	return ""
}

func parseHRValueHours(val string) (isHR bool, hours *float64) {
	cleaned := strings.TrimSpace(val)
	if cleaned == "" {
		return false, nil
	}
	low := strings.Trim(strings.ToLower(cleaned), "()[]（）【】")
	if negativeHRValues[low] {
		return false, nil
	}
	if h, ok := ParseDurationHours(low); ok {
		if h <= 0 {
			return false, nil
		}
		return true, &h
	}
	if m := hrBadgeDayRe.FindStringSubmatch(low); len(m) == 2 {
		if days, err := strconv.Atoi(m[1]); err == nil && days > 0 {
			h := float64(days * 24)
			return true, &h
		}
	}
	if m := hrDurSubRe.FindStringSubmatch(low); len(m) > 0 {
		if h, ok := ParseDurationHours(m[0]); ok && h > 0 {
			return true, &h
		}
	}
	return true, nil
}

func checkNodeForHRMarker(root *html.Node) (marker string, hours *float64, found bool) {
	walkHTML(root, func(el *html.Node) bool {
		if found || el.Type != html.ElementNode {
			return false
		}
		cls := nodeClasses(el)
		if el.Data == "img" {
			alt := strings.ToLower(strings.TrimSpace(attrVal(el, "alt")))
			title := strings.ToLower(strings.TrimSpace(attrVal(el, "title")))
			src := strings.ToLower(strings.TrimSpace(attrVal(el, "src")))
			clsHit := false
			for c := range cls {
				if strings.Contains(c, "hitandrun") || c == "hr" || c == "h_r" || c == "hnr" {
					clsHit = true
					break
				}
			}
			if clsHit || strings.Contains(alt, "hit and run") || strings.Contains(alt, "hitandrun") ||
				alt == "h&r" || alt == "hr" || strings.Contains(title, "h&r") ||
				strings.Contains(title, "hit and run") || strings.Contains(src, "hitandrun") {
				var hrs *float64
				if m := hrDurSubRe.FindStringSubmatch(title + " " + alt); len(m) > 0 {
					if h, ok := ParseDurationHours(m[0]); ok && h > 0 {
						hrs = &h
					}
				}
				lbl := title
				if lbl == "" {
					lbl = alt
				}
				if lbl == "" {
					lbl = "hitandrun"
				}
				marker, hours, found = fmt.Sprintf("图标(%s)", lbl), hrs, true
				return false
			}
		}

		switch el.Data {
		case "script", "style", "table", "tr", "td", "tbody", "thead":
			return true
		}
		elText := strings.TrimSpace(nodeText(el))
		elLow := strings.ToLower(elText)
		if cls["circle-text"] {
			if m := hrBadgeDayRe.FindStringSubmatch(elLow); len(m) == 2 {
				days, _ := strconv.Atoi(m[1])
				var hrs *float64
				if days > 0 {
					h := float64(days * 24)
					hrs = &h
				}
				marker, hours, found = fmt.Sprintf("徽章(%s)", elText), hrs, true
				return false
			}
			if elLow == "hr" || elLow == "h&r" {
				marker, hours, found = fmt.Sprintf("徽章(%s)", elText), nil, true
				return false
			}
		}
		for c := range cls {
			if c == "hitandrun" || c == "tag-hr" || c == "hr-tag" || c == "badge-hr" || strings.Contains(c, "hitandrun") {
				if !negativeHRValues[elLow] {
					_, hrs := parseHRValueHours(elText)
					lbl := elText
					if lbl == "" {
						lbl = "H&R"
					}
					marker, hours, found = fmt.Sprintf("标签(%s)", lbl), hrs, true
					return false
				}
			}
		}
		return true
	})
	return marker, hours, found
}

// ParseDetailPageHR parses a NexusPHP torrent detail page HTML into three-state DetailHRResult.
func ParseDetailPageHR(rawHTML string, statusCode int, finalURL, torrentID string) DetailHRResult {
	if invalid := detectInvalidPage(statusCode, finalURL, rawHTML); invalid != "" {
		return DetailHRResult{Status: "error", Reason: invalid}
	}
	doc, err := html.Parse(strings.NewReader(rawHTML))
	if err != nil {
		return DetailHRResult{Status: "error", Reason: "HTML 解析失败"}
	}
	hrPageMode := detectHRPageMode(doc)

	var outer *html.Node
	walkHTML(doc, func(n *html.Node) bool {
		if n.Type == html.ElementNode && n.Data == "table" && strings.EqualFold(attrVal(n, "id"), "outer") {
			outer = n
			return false
		}
		return true
	})
	scope := outer
	if scope == nil {
		scope = doc
	}

	hasDownloadLink := false
	hasDetailRowhead := false
	var h1Nodes []*html.Node
	type metaRow struct {
		head string
		node *html.Node
	}
	var metaRows []metaRow

	walkHTML(scope, func(n *html.Node) bool {
		if n.Type != html.ElementNode || isDescendantOfNav(n) {
			return true
		}
		switch n.Data {
		case "h1":
			h1Nodes = append(h1Nodes, n)
		case "a":
			href := strings.ToLower(attrVal(n, "href"))
			if strings.Contains(href, "download.php?id=") && (torrentID == "" || strings.Contains(href, "id="+torrentID)) {
				hasDownloadLink = true
			}
		case "tr":
			var tds []*html.Node
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				if c.Type == html.ElementNode && c.Data == "td" {
					tds = append(tds, c)
				}
			}
			if len(tds) >= 2 && nodeClasses(tds[0])["rowhead"] && nodeClasses(tds[1])["rowfollow"] {
				headText := strings.TrimSpace(nodeText(tds[0]))
				headLow := strings.ToLower(headText)
				for _, kw := range []string{"基本信息", "basic info", "下载", "download", "副标题", "subtitle"} {
					if strings.Contains(headLow, kw) {
						hasDetailRowhead = true
						break
					}
				}
				for _, kw := range detailMetaRowheads {
					if strings.Contains(headLow, kw) {
						metaRows = append(metaRows, metaRow{head: headText, node: tds[1]})
						break
					}
				}
			}
		}
		return true
	})

	if !hasDownloadLink && !hasDetailRowhead {
		return DetailHRResult{
			Status:     "error",
			Reason:     "页面缺少种子详情结构（可能种子已删或非标准详情页）",
			HRPageMode: hrPageMode,
		}
	}

	boolTrue, boolFalse := true, false
	for _, h1 := range h1Nodes {
		if marker, hrs, ok := checkNodeForHRMarker(h1); ok {
			return DetailHRResult{
				Status: "hr", IsHR: &boolTrue, SeedHours: hrs, Marker: marker,
				Reason: fmt.Sprintf("详情页标题命中 %s", marker), HRPageMode: hrPageMode,
			}
		}
	}
	for _, mr := range metaRows {
		headLow := strings.ToLower(mr.head)
		if headLow == "h&r" || headLow == "hr" || headLow == "h&r:" || headLow == "hr:" || strings.Contains(headLow, "h&r") {
			valText := strings.TrimSpace(nodeText(mr.node))
			if isHRVal, hrs := parseHRValueHours(valText); isHRVal {
				short := valText
				if r := []rune(short); len(r) > 24 {
					short = string(r[:24])
				}
				return DetailHRResult{
					Status: "hr", IsHR: &boolTrue, SeedHours: hrs,
					Marker: fmt.Sprintf("H&R行(%s)", short),
					Reason: fmt.Sprintf("详情页[%s]命中 %s", mr.head, short), HRPageMode: hrPageMode,
				}
			}
			continue
		}
		if marker, hrs, ok := checkNodeForHRMarker(mr.node); ok {
			return DetailHRResult{
				Status: "hr", IsHR: &boolTrue, SeedHours: hrs, Marker: marker,
				Reason: fmt.Sprintf("详情页[%s]命中 %s", mr.head, marker), HRPageMode: hrPageMode,
			}
		}
		if strings.Contains(headLow, "基本信息") || strings.Contains(headLow, "basic info") ||
			strings.Contains(headLow, "标签") || strings.Contains(headLow, "tags") {
			if m := hrKeyValRe.FindStringSubmatch(nodeText(mr.node)); len(m) >= 2 {
				rawVal := strings.TrimSpace(m[1])
				if isHRVal, hrs := parseHRValueHours(rawVal); isHRVal {
					return DetailHRResult{
						Status: "hr", IsHR: &boolTrue, SeedHours: hrs,
						Marker: fmt.Sprintf("H&R:%s", rawVal),
						Reason: fmt.Sprintf("详情页[%s]命中 H&R:%s", mr.head, rawVal), HRPageMode: hrPageMode,
					}
				}
			}
		}
	}
	return DetailHRResult{Status: "non_hr", IsHR: &boolFalse, Reason: "详情页已核验无 H&R 标记", HRPageMode: hrPageMode}
}

