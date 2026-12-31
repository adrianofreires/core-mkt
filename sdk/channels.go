package sdk

import (
	"strings"
	"unicode"
)

// The marks of the places where agencies publish. A module takes them from [ChannelIcon].
const (
	IconInstagram Icon = "instagram"
	IconFacebook  Icon = "facebook"
	IconTikTok    Icon = "tiktok"
	IconYouTube   Icon = "youtube"
	IconLinkedIn  Icon = "linkedin"
	IconWhatsApp  Icon = "whatsapp"
	IconPinterest Icon = "pinterest"
	IconThreads   Icon = "threads"
	IconTelegram  Icon = "telegram"
	IconSpotify   Icon = "spotify"
	IconX         Icon = "x"
	IconGoogleAds Icon = "google-ads"
	IconGoogle    Icon = "google"
	IconMeta      Icon = "meta"
	IconBlog      Icon = "newspaper"
	IconSite      Icon = "globe"
	IconMail      Icon = "mail"
	IconPrint     Icon = "printer"
)

// channelWords has the words that say which channel a name is about. The first line that fits wins, so what is more
// specific comes before.
var channelWords = []struct {
	icon  Icon
	words []string
}{
	{IconThreads, []string{"threads"}},
	{IconInstagram, []string{"instagram"}},
	{IconFacebook, []string{"facebook"}},
	{IconTikTok, []string{"tiktok", "tik tok"}},
	{IconYouTube, []string{"youtube"}},
	{IconLinkedIn, []string{"linkedin"}},
	{IconWhatsApp, []string{"whatsapp"}},
	{IconPinterest, []string{"pinterest"}},
	{IconTelegram, []string{"telegram"}},
	{IconSpotify, []string{"spotify"}},
	{IconX, []string{"twitter"}},
	{IconGoogleAds, []string{"google ads", "google ad"}},
	{IconGoogle, []string{"google"}},
	{IconMeta, []string{"meta ads", "meta ad"}},
	{IconBlog, []string{"blog"}},
	{IconMail, []string{"email", "e mail", "newsletter"}},
	{IconPrint, []string{"print", "impresso"}},
	{IconSite, []string{"site", "website"}},
}

// ChannelIcon returns the icon of a place where the agency publishes, or [IconShare] for one that it does not know. The name
// counts first, because an agency may give another one to a channel that came with the system, and then the ID.
func ChannelIcon(id, name string) Icon {
	for _, text := range []string{name, id} {
		words := strings.FieldsFunc(Plain(text), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
		if len(words) == 1 && words[0] == "x" { // Alone it is the network. Beside other words it may be anything.
			return IconX
		}
		said := " " + strings.Join(words, " ") + " "
		for _, one := range channelWords {
			for _, word := range one.words {
				if strings.Contains(said, " "+word+" ") {
					return one.icon
				}
			}
		}
	}

	return IconShare
}
