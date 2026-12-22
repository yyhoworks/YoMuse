package strm

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"path"
	"strings"
)

var videoExtensions = map[string]bool{
	".mkv": true, ".mp4": true, ".avi": true, ".mov": true, ".wmv": true,
	".flv": true, ".webm": true, ".m4v": true, ".ts": true, ".m2ts": true,
	".mpg": true, ".mpeg": true, ".iso": true, ".rmvb": true, ".vob": true,
}

var subtitleExtensions = map[string]bool{
	".srt": true, ".ass": true, ".ssa": true, ".vtt": true,
}

var nonMediaExtensions = map[string]bool{
	".nfo": true, ".jpg": true, ".jpeg": true, ".png": true, ".webp": true,
	".gif": true, ".bmp": true, ".tbn": true, ".json": true, ".xml": true, ".txt": true,
}

// IsVideoExt reports whether name has a supported video extension.
func IsVideoExt(name string) bool {
	return videoExtensions[strings.ToLower(path.Ext(name))]
}

// IsSubtitleExt reports whether name has a supported subtitle extension.
func IsSubtitleExt(name string) bool {
	return subtitleExtensions[strings.ToLower(path.Ext(name))]
}

// IsNFOExt reports whether name is a Kodi/Emby .nfo metadata file.
func IsNFOExt(name string) bool {
	return strings.EqualFold(path.Ext(name), ".nfo")
}

// IsNonMediaExt reports whether name has a supported metadata/artwork sidecar extension.
func IsNonMediaExt(name string) bool {
	return nonMediaExtensions[strings.ToLower(path.Ext(name))]
}

// SafeName validates a single path segment (no slashes, control chars, or dot traversal).
func SafeName(v string) (string, error) {
	v = strings.TrimSpace(v)
	if v == "" || v == "." || v == ".." || strings.ContainsAny(v, "/\\\x00\r\n") {
		return "", errors.New("文件名包含非法路径字符")
	}
	return v, nil
}

// SafeRelative cleans and validates a slash-separated relative path under an output root.
func SafeRelative(v string) (string, error) {
	v = strings.TrimSpace(strings.ReplaceAll(v, "\\", "/"))
	v = strings.TrimLeft(v, "/")
	if v == "" || v == "." {
		return "", nil
	}
	if strings.ContainsAny(v, "\x00\r\n") {
		return "", errors.New("路径包含非法控制字符")
	}
	parts := strings.Split(v, "/")
	clean := make([]string, 0, len(parts))
	for _, p := range parts {
		if p == "" || p == "." {
			continue
		}
		if p == ".." {
			return "", errors.New("相对路径禁止包含父目录跳转")
		}
		clean = append(clean, p)
	}
	return strings.Join(clean, "/"), nil
}

// StrmName replaces a video file's extension with .strm.
func StrmName(videoName string) string {
	ext := path.Ext(videoName)
	return strings.TrimSuffix(videoName, ext) + ".strm"
}

// ContentHash returns a lowercase SHA-256 hex digest of content.
func ContentHash(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
