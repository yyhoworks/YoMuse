package downloader

import (
	"net/url"
	"strconv"
	"strings"

	"golang.org/x/net/html"
)

func hasPaginationBeyond(href, rel, linkText string, currentPage int, pageKind string) bool {
	if strings.EqualFold(strings.TrimSpace(rel), "next") {
		return true
	}
	hrefLow, txtLow := strings.ToLower(href), strings.ToLower(linkText)
	for _, tok := range nextPageTexts {
		if strings.Contains(txtLow, tok) && (strings.Contains(hrefLow, "myhr.php") || strings.Contains(hrefLow, "hnr.php") || strings.Contains(hrefLow, "page=") || strings.Contains(hrefLow, "p=")) {
			return true
		}
	}
	if strings.Contains(hrefLow, pageKind+".php") || strings.Contains(hrefLow, "page=") || strings.Contains(hrefLow, "p=") {
		if u, err := url.Parse(href); err == nil {
			q := u.Query()
			for _, key := range []string{"page", "p"} {
				for _, raw := range q[key] {
					if n, err := strconv.Atoi(raw); err == nil && n > currentPage {
						return true
					}
				}
			}
		}
	}
	return false
}

func extractTableTorrentIDsAndPaging(doc *html.Node, pageKind string, currentPage int) (valid bool, ids map[string]bool, hasNext bool) {
	ids = map[string]bool{}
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
	walkHTML(scope, func(n *html.Node) bool {
		if n.Type == html.ElementNode && n.Data == "a" && !isDescendantOfNav(n) {
			href := strings.TrimSpace(attrVal(n, "href"))
			if href != "" {
				if m := detailIDRe.FindStringSubmatch(href); len(m) >= 2 {
					ids[m[1]] = true
				}
				if hasPaginationBeyond(href, attrVal(n, "rel"), strings.TrimSpace(nodeText(n)), currentPage, pageKind) {
					hasNext = true
				}
			}
		}
		return true
	})

	scopeText := nodeText(scope)
	if pageKind == "myhr" {
		for _, kw := range []string{"HR编号", "还需做种时间", "剩余达标时间", "种子名称"} {
			if strings.Contains(scopeText, kw) {
				return true, ids, hasNext
			}
		}
		return len(ids) > 0, ids, hasNext
	}

	scopeLow := strings.ToLower(scopeText)
	hasExplicitEmpty := false
	for _, m := range hnrEmptyExplicitMarkers {
		if strings.Contains(scopeLow, m) {
			hasExplicitEmpty = true
			break
		}
	}
	hasUnparsedDataRows := false
	walkHTML(scope, func(tbl *html.Node) bool {
		if tbl.Type != html.ElementNode || tbl.Data != "table" || tbl == outer || isDescendantOfNav(tbl) {
			return true
		}
		var rows []*html.Node
		for c := tbl.FirstChild; c != nil; c = c.NextSibling {
			if c.Type != html.ElementNode {
				continue
			}
			if c.Data == "tr" {
				rows = append(rows, c)
			} else if c.Data == "thead" || c.Data == "tbody" {
				for r := c.FirstChild; r != nil; r = r.NextSibling {
					if r.Type == html.ElementNode && r.Data == "tr" {
						rows = append(rows, r)
					}
				}
			}
		}
		if len(rows) == 0 {
			return true
		}
		var headerCells []string
		for c := rows[0].FirstChild; c != nil; c = c.NextSibling {
			if c.Type == html.ElementNode && (c.Data == "td" || c.Data == "th") {
				headerCells = append(headerCells, strings.ToLower(strings.TrimSpace(nodeText(c))))
			}
		}
		isHRTable := false
		if len(headerCells) >= 2 {
			for _, hc := range headerCells {
				for _, tok := range hnrTableHeaders {
					if strings.Contains(hc, tok) {
						isHRTable = true
						break
					}
				}
				if isHRTable {
					break
				}
			}
		}
		if !isHRTable {
			return true
		}
		for _, dataRow := range rows[1:] {
			rt := strings.ToLower(strings.TrimSpace(nodeText(dataRow)))
			if rt == "" {
				continue
			}
			emptyRow := false
			for _, m := range hnrEmptyExplicitMarkers {
				if strings.Contains(rt, m) {
					emptyRow = true
					break
				}
			}
			if emptyRow {
				continue
			}
			rowHasID := false
			walkHTML(dataRow, func(el *html.Node) bool {
				if el.Type == html.ElementNode && el.Data == "a" && detailIDRe.MatchString(attrVal(el, "href")) {
					rowHasID = true
					return false
				}
				return true
			})
			if !rowHasID {
				hasUnparsedDataRows = true
			}
		}
		return true
	})

	if hasUnparsedDataRows {
		return false, ids, hasNext
	}
	if len(ids) > 0 || hasExplicitEmpty {
		return true, ids, hasNext
	}
	return false, ids, hasNext
}

func extractHNRIDHref(doc *html.Node) string {
	found := ""
	walkHTML(doc, func(n *html.Node) bool {
		if n.Type == html.ElementNode && n.Data == "a" {
			href := strings.TrimSpace(attrVal(n, "href"))
			if hnrIDHrefRe.MatchString(href) {
				found = href
				return false
			}
		}
		return true
	})
	return found
}
