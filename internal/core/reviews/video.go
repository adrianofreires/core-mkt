package reviews

import (
	"net/url"
	"regexp"
	"strings"
)

// Video is one of another site. The browser reads the same addresses in web/ui-kit/video.ts, and both follow the cases of
// web/ui-kit/testdata/videos.json.
type Video struct {
	// URL is its page, in one form only, so that the same video is always the same text.
	URL string
	// Embed is what the page of the record shows in a frame.
	Embed string
	// Site is youtube or vimeo.
	Site string
	// Tall reports a video that stands.
	Tall bool
}

// Embeds are the only sites that a page may have in a frame, for the Content-Security-Policy.
var Embeds = []string{"https://www.youtube-nocookie.com", "https://player.vimeo.com"}

var (
	tubeID  = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)
	vimeoID = regexp.MustCompile(`^[0-9]{6,12}$`)
	vimeoOf = regexp.MustCompile(`^[0-9a-f]{8,20}$`)
)

// VideoOf reads the address of a video. Anything else is not one.
func VideoOf(address string) (Video, bool) {
	address = strings.TrimSpace(address)
	if !strings.Contains(address, "://") {
		address = "https://" + address
	}
	link, err := url.Parse(address)
	if err != nil || link.Scheme != "https" && link.Scheme != "http" || link.User != nil || link.Port() != "" {
		return Video{}, false
	}
	parts := strings.Split(strings.Trim(link.EscapedPath(), "/"), "/")
	first, second := parts[0], ""
	if len(parts) > 1 {
		second = parts[1]
	}
	host := strings.ToLower(link.Hostname())
	switch host {
	case "youtu.be":
		return tube(first, len(parts) == 1, false)
	case "youtube.com", "www.youtube.com", "m.youtube.com", "www.youtube-nocookie.com":
		switch first {
		case "watch":
			return tube(link.Query().Get("v"), len(parts) == 1, false)
		case "shorts":
			return tube(second, len(parts) == 2, true)
		case "embed", "live":
			return tube(second, len(parts) == 2, false)
		}
	case "vimeo.com", "www.vimeo.com":
		return vimeo(first, second, len(parts) < 3)
	case "player.vimeo.com":
		return vimeo(second, link.Query().Get("h"), len(parts) == 2 && first == "video")
	}

	return Video{}, false
}

func tube(id string, fits, tall bool) (Video, bool) {
	if !fits || !tubeID.MatchString(id) {
		return Video{}, false
	}
	page := "https://www.youtube.com/watch?v=" + id
	if tall {
		page = "https://www.youtube.com/shorts/" + id
	}

	return Video{URL: page, Embed: Embeds[0] + "/embed/" + id, Site: "youtube", Tall: tall}, true
}

func vimeo(id, key string, fits bool) (Video, bool) {
	if !fits || !vimeoID.MatchString(id) || key != "" && !vimeoOf.MatchString(key) {
		return Video{}, false
	}
	v := Video{URL: "https://vimeo.com/" + id, Embed: Embeds[1] + "/video/" + id, Site: "vimeo"}
	if key != "" { // An unlisted video only opens with it.
		v.URL += "/" + key
		v.Embed += "?h=" + key
	}

	return v, true
}
