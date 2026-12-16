package indexer

import (
	"html"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

var (
	reTorrentsTable = regexp.MustCompile(`(?is)<table[^>]*class=(?:"[^"]*\btorrents\b[^"]*"|'[^']*\btorrents\b[^']*')[^>]*>`)
	reDetailsHref   = regexp.MustCompile(`(?is)<a\b([^>]*href=(?:"([^"]*details\.php\?[^"]*id=(\d+)[^"]*)"|'([^']*details\.php\?[^']*id=(\d+)[^']*)')[^>]*)>(.*?)</a>`)
	reDownloadHref  = regexp.MustCompile(`(?is)href=(?:"([^"]*download\.php\?[^"]+)"|'([^']*download\.php\?[^']+)')`)
	reTitleDouble   = regexp.MustCompile(`(?is)\btitle="([^"]+)"`)
	reTitleSingle   = regexp.MustCompile(`(?is)\btitle='([^']+)'`)
	reHTMLTag       = regexp.MustCompile(`(?is)<[^>]+>`)
	reSizeText      = regexp.MustCompile(`(?i)(\d+(?:\.\d+)?)\s*(TB|TiB|GB|GiB|MB|MiB|KB|KiB|B)\b`)
	reISOStamp      = regexp.MustCompile(`(20\d{2}-\d{2}-\d{2}(?:[ T]\d{2}:\d{2}(?::\d{2})?)?)`)
	rePlainInt      = regexp.MustCompile(`^\d[\d,]*$`)
	reDigitsOnly    = regexp.MustCompile(`\d+`)
	rePasskeyParam  = regexp.MustCompile(`(?i)[?&]passkey=([^&#]+)`)
	reSpaces        = regexp.MustCompile(`\s+`)
)

// asciiLower lowers only ASCII A-Z bytes so byte offsets stay 1:1 with the original UTF-8 string.
func asciiLower(s string) string {
	b := make([]byte, len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		b[i] = c
	}
	return string(b)
}

func extractTitleAttr(attrs string) string {
	if m := reTitleDouble.FindStringSubmatch(attrs); len(m) == 2 {
		return cleanHTMLText(m[1])
	}
	if m := reTitleSingle.FindStringSubmatch(attrs); len(m) == 2 {
		return cleanHTMLText(m[1])
	}
	return ""
}

// parseNexusPHPTorrentsHTML extracts torrent rows from a standard NexusPHP torrents.php HTML page.
func parseNexusPHPTorrentsHTML(body, siteName, baseURL, passkey string) []SearchResult {
	tableHTML := extractTorrentsTableHTML(body)
	if tableHTML == "" {
		return nil
	}
	rows := extractTopLevelTags(tableHTML, "tr")
	out := make([]SearchResult, 0, len(rows))
	for _, row := range rows {
		if !strings.Contains(row, "details.php?") {
			continue
		}
		dm := reDetailsHref.FindStringSubmatch(row)
		if len(dm) < 7 {
			continue
		}
		attrs := dm[1]
		relPage, tid := dm[2], dm[3]
		if relPage == "" {
			relPage, tid = dm[4], dm[5]
		}
		innerTitle := dm[6]
		title := extractTitleAttr(attrs)
		if title == "" {
			title = cleanHTMLText(innerTitle)
		}
		if title == "" {
			continue
		}

		pageURL := resolveSiteURL(baseURL, html.UnescapeString(relPage))
		dlURL := ""
		if dl := reDownloadHref.FindStringSubmatch(row); len(dl) == 3 {
			rawDL := dl[1]
			if rawDL == "" {
				rawDL = dl[2]
			}
			dlURL = resolveSiteURL(baseURL, html.UnescapeString(rawDL))
		}
		if dlURL == "" && tid != "" {
			dlURL = baseURL + "/download.php?id=" + tid
		}
		if dlURL != "" && passkey != "" && !strings.Contains(asciiLower(dlURL), "passkey=") {
			sep := "&"
			if !strings.Contains(dlURL, "?") {
				sep = "?"
			}
			dlURL += sep + "passkey=" + url.QueryEscape(passkey)
		}

		cells := extractTopLevelTags(row, "td")
		desc := extractNexusSubtitle(row, title)
		pubDate := ""
		var sizeBytes int64
		sizeIdx := -1
		for idx, cell := range cells {
			if pubDate == "" {
				if sm := reISOStamp.FindStringSubmatch(cell); len(sm) == 2 {
					pubDate = sm[1]
				}
			}
			if sizeIdx == -1 && !strings.Contains(cell, "details.php?") {
				plain := cleanHTMLText(cell)
				if sz, ok := parseHumanSizeBytes(plain); ok {
					sizeBytes = sz
					sizeIdx = idx
				}
			}
		}

		var nums []int
		if sizeIdx >= 0 {
			for idx := sizeIdx + 1; idx < len(cells) && len(nums) < 3; idx++ {
				plain := strings.ReplaceAll(cleanHTMLText(cells[idx]), ",", "")
				if rePlainInt.MatchString(plain) {
					n, _ := strconv.Atoi(plain)
					nums = append(nums, n)
				} else if m := reDigitsOnly.FindString(plain); m != "" && len(plain) <= 12 {
					n, _ := strconv.Atoi(m)
					nums = append(nums, n)
				}
			}
		}
		seeders, peers, grabs := 0, 0, 0
		if len(nums) >= 1 {
			seeders = nums[0]
		}
		if len(nums) >= 2 {
			peers = nums[1]
		}
		if len(nums) >= 3 {
			grabs = nums[2]
		}

		dlVol, upVol := detectNexusPromo(row)
		lowerRow := asciiLower(row)
		hr := strings.Contains(lowerRow, "hitandrun") || strings.Contains(lowerRow, "hit_run") || strings.Contains(lowerRow, `title="h&r"`) || strings.Contains(lowerRow, `alt="h&r"`)

		out = append(out, SearchResult{
			SiteName:       siteName,
			Title:          title,
			Description:    desc,
			Enclosure:      dlURL,
			PageURL:        pageURL,
			Size:           sizeBytes,
			Seeders:        seeders,
			Peers:          peers,
			Grabs:          grabs,
			PubDate:        pubDate,
			DownloadVolume: dlVol,
			UploadVolume:   upVol,
			HitAndRun:      hr,
		})
	}
	return out
}

func extractTorrentsTableHTML(body string) string {
	loc := reTorrentsTable.FindStringIndex(body)
	if loc == nil {
		return ""
	}
	start := loc[1]
	lower := asciiLower(body)
	depth := 1
	i := start
	for i < len(lower) {
		openIdx := strings.Index(lower[i:], "<table")
		closeIdx := strings.Index(lower[i:], "</table")
		if closeIdx < 0 {
			return body[start:]
		}
		if openIdx >= 0 && openIdx < closeIdx {
			depth++
			i += openIdx + 6
		} else {
			depth--
			if depth == 0 {
				return body[start : i+closeIdx]
			}
			i += closeIdx + 7
		}
	}
	return body[start:]
}

// extractTopLevelTags splits top-level <tag>...</tag> blocks inside an HTML fragment,
// ignoring identical tags nested inside inner <table>...</table> blocks.
func extractTopLevelTags(fragment, tag string) []string {
	lower := asciiLower(fragment)
	openTok := "<" + tag
	closeTok := "</" + tag
	var out []string
	i := 0
	tableDepth := 0
	inTag := false
	tagStart := 0
	for i < len(lower) {
		lt := strings.IndexByte(lower[i:], '<')
		if lt < 0 {
			break
		}
		pos := i + lt
		gt := strings.IndexByte(lower[pos:], '>')
		if gt < 0 {
			break
		}
		endPos := pos + gt + 1
		tok := lower[pos:endPos]

		switch {
		case strings.HasPrefix(tok, "<table") && isTagBoundary(tok, 6):
			tableDepth++
		case strings.HasPrefix(tok, "</table") && isTagBoundary(tok, 7):
			if tableDepth > 0 {
				tableDepth--
			}
		case tableDepth == 0 && !inTag && strings.HasPrefix(tok, openTok) && isTagBoundary(tok, len(openTok)):
			inTag = true
			tagStart = endPos
		case tableDepth == 0 && inTag && strings.HasPrefix(tok, closeTok) && isTagBoundary(tok, len(closeTok)):
			out = append(out, fragment[tagStart:pos])
			inTag = false
		}
		i = endPos
	}
	return out
}

func isTagBoundary(tok string, idx int) bool {
	if idx >= len(tok) {
		return true
	}
	c := tok[idx]
	return c == '>' || c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '/'
}

func extractNexusSubtitle(row, title string) string {
	lower := asciiLower(row)
	idx := strings.Index(lower, "<br")
	if idx < 0 {
		return ""
	}
	tail := row[idx:]
	if tdEnd := strings.Index(asciiLower(tail), "</td"); tdEnd > 0 {
		tail = tail[:tdEnd]
	}
	sub := cleanHTMLText(tail)
	if sub == title {
		return ""
	}
	if runes := []rune(sub); len(runes) > 120 {
		sub = string(runes[:120])
	}
	return sub
}

func detectNexusPromo(row string) (dlVol, upVol float64) {
	lower := asciiLower(row)
	switch {
	case strings.Contains(lower, "pro_free2up") || strings.Contains(lower, "2xfree") || strings.Contains(lower, "2x free"):
		return 0, 2
	case strings.Contains(lower, "pro_free") || strings.Contains(lower, `alt="free"`) || strings.Contains(lower, `class="free"`):
		return 0, 1
	case strings.Contains(lower, "pro_50pctdown2up") || strings.Contains(lower, "2x50%"):
		return 0.5, 2
	case strings.Contains(lower, "pro_50pctdown") || strings.Contains(lower, `alt="50%"`):
		return 0.5, 1
	case strings.Contains(lower, "pro_30pctdown") || strings.Contains(lower, `alt="30%"`):
		return 0.3, 1
	case strings.Contains(lower, "pro_2up") || strings.Contains(lower, `alt="2x"`):
		return 1, 2
	default:
		return 1, 1
	}
}

func formatVolumeFactor(dl, up float64) string {
	switch {
	case dl == 0 && up >= 2:
		return "2X免费"
	case dl == 0:
		return "免费"
	case dl <= 0.35 && dl > 0:
		return "30%"
	case dl <= 0.55 && dl > 0 && up >= 2:
		return "2X 50%"
	case dl <= 0.55 && dl > 0:
		return "50%"
	case up >= 2:
		return "2X"
	default:
		return ""
	}
}

func parseHumanSizeBytes(s string) (int64, bool) {
	m := reSizeText.FindStringSubmatch(strings.ReplaceAll(s, ",", ""))
	if len(m) != 3 {
		return 0, false
	}
	v, err := strconv.ParseFloat(m[1], 64)
	if err != nil {
		return 0, false
	}
	var mul float64
	switch strings.ToUpper(m[2]) {
	case "TB", "TIB":
		mul = 1024 * 1024 * 1024 * 1024
	case "GB", "GIB":
		mul = 1024 * 1024 * 1024
	case "MB", "MIB":
		mul = 1024 * 1024
	case "KB", "KIB":
		mul = 1024
	default:
		mul = 1
	}
	return int64(v * mul), true
}

func cleanHTMLText(raw string) string {
	s := reHTMLTag.ReplaceAllString(raw, " ")
	s = html.UnescapeString(s)
	return strings.TrimSpace(reSpaces.ReplaceAllString(s, " "))
}

func resolveSiteURL(base, ref string) string {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return ""
	}
	if strings.HasPrefix(ref, "http://") || strings.HasPrefix(ref, "https://") {
		return ref
	}
	bu, err := url.Parse(strings.TrimRight(base, "/") + "/")
	if err != nil {
		return base + "/" + strings.TrimLeft(ref, "/")
	}
	ru, err := url.Parse(ref)
	if err != nil {
		return base + "/" + strings.TrimLeft(ref, "/")
	}
	return bu.ResolveReference(ru).String()
}
