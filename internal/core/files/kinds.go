package files

import (
	"bytes"
	"net/http"
	"path"
	"strings"
)

// Groups are the kinds of files that an agency may refuse, as the settings show them. They are also in the CHECK of
// core.tenants.file_kinds_off.
var Groups = []string{"image", "document", "media", "design", "archive"}

// extensions says the group of each kind of file that people may send. Programs and web pages are not here, nor is what
// nobody has asked for yet: a file with another name goes in an archive.
var extensions = map[string]string{}

func init() {
	for group, list := range map[string]string{
		"image":    "png jpg jpeg webp gif svg avif heic heif tif tiff bmp",
		"document": "pdf doc docx odt rtf txt md pages xls xlsx ods csv tsv numbers ppt pptx odp key epub srt vtt ics json xml",
		"media":    "mp4 m4v mov webm avi mkv mpg mpeg mp3 wav m4a aac ogg oga ogv flac aif aiff",
		"design":   "psd psb ai eps indd idml fig sketch xd afdesign afphoto afpub cdr aep prproj mogrt drp blend raw dng cr2 cr3 nef arw ase cube ttf otf woff woff2",
		"archive":  "zip rar 7z tar gz tgz",
	} {
		for _, one := range strings.Fields(list) {
			extensions[one] = group
		}
	}
}

func extension(name string) string { return strings.ToLower(strings.TrimPrefix(path.Ext(name), ".")) }

// drawn are the images that the system opens itself.
var drawn = map[string]string{"png": "image/png", "jpg": "image/jpeg", "jpeg": "image/jpeg", "webp": "image/webp", "gif": "image/gif"}

// inline are the types that a browser shows in the page. No other one is safe there: an SVG, for example, has scripts.
var inline = map[string]string{
	"image/png": "image", "image/jpeg": "image", "image/webp": "image", "image/gif": "image",
	"application/pdf": "pdf", "video/mp4": "video", "video/webm": "video", "audio/mpeg": "audio", "audio/wave": "audio",
}

const unknown = "application/octet-stream"

// typeOf says what is inside a file, from how it starts. It has to agree with the name, or the type is unknown, and the
// browser only saves it.
func typeOf(name string, start []byte) string {
	ext, found := extension(name), http.DetectContentType(start)
	switch ext {
	case "mp4", "m4v":
		if len(start) >= 8 && string(start[4:8]) == "ftyp" {
			return "video/mp4"
		}
	case "mp3":
		if found == "audio/mpeg" || len(start) >= 2 && start[0] == 0xFF && start[1]&0xE0 == 0xE0 {
			return "audio/mpeg"
		}
	case "wav", "webm", "pdf":
		if want := map[string]string{"wav": "audio/wave", "webm": "video/webm", "pdf": "application/pdf"}[ext]; found == want {
			return found
		}
	default:
		if want := drawn[ext]; want != "" && found == want {
			return found
		}
	}

	return unknown
}

// isProgram finds what an operating system would run, whatever its name says.
func isProgram(start []byte) bool {
	for _, magic := range []string{"MZ", "\x7fELF", "#!", "\xcf\xfa\xed\xfe", "\xce\xfa\xed\xfe", "\xca\xfe\xba\xbe"} {
		if bytes.HasPrefix(start, []byte(magic)) {
			return true
		}
	}

	return false
}

// kindOf is the icon of a file.
func kindOf(name, mime string) string {
	if kind := inline[mime]; kind != "" {
		return kind
	}

	return extensions[extension(name)]
}

// clean returns the name of a file as people read it. It drops what could make one name look like another, such as the
// characters that turn the direction of the text.
func clean(name string) string {
	name = strings.Map(func(r rune) rune {
		switch {
		case r < ' ', r == 0x7F, r >= 0x80 && r < 0xA0, r >= 0x200B && r <= 0x200F, r >= 0x2028 && r <= 0x202E, r >= 0x2060 && r <= 0x2069, r == 0xFEFF, r == 0xFFFD:
			return -1
		case r == '/', r == '\\':
			return '-'
		}

		return r
	}, strings.ToValidUTF8(name, ""))
	name = strings.Join(strings.Fields(name), " ")
	if letters := []rune(name); len(letters) > maxName {
		ext := []rune(path.Ext(name))
		if len(ext) > 10 {
			ext = nil
		}
		name = strings.TrimSpace(string(letters[:maxName-len(ext)])) + string(ext)
	}

	return name
}
