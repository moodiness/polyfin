package notifications

import (
	"strings"
	"testing"
)

// Discord reads an embed's title and description as markdown: what users,
// apps and addons name there is escaped, so that it shows as written,
// formatting nothing and hiding no link, while web addresses are left for
// Discord to link whole.
func TestDiscordShowsTextsAsWritten(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]string{
		"Recording finished: Late Show":                         "Recording finished: Late Show",
		"• Sam is watching A\n• New episode of B":               "• Sam is watching A\n• New episode of B",
		"2 hours watched, 1 playback.\nMovies: Harbour Lights.": "2 hours watched, 1 playback.\nMovies: Harbour Lights.",
		// A device name sent with a wrong password, as AccountBlocked tells it.
		"Jellyfin Web on Chrome.\n\n**Action required:** [Unblock the account here](https://203.0.113.7/polyfin-login)": "Jellyfin Web on Chrome.\n\n" +
			`\*\*Action required:\*\* \[Unblock the account here\](https://203.0.113.7/polyfin-login)`,
		"[a](<https://203.0.113.7/>)":                         `\[a\](\<https://203.0.113.7/>)`,
		"john_doe ~~x~~ `code` ||spoiler|| <@123> <t:0:R> \\": "john\\_doe \\~\\~x\\~\\~ \\`code\\` \\|\\|spoiler\\|\\| \\<@123> \\<t:0:R> \\\\",
		"# Heading\n-# small\n - item\n+ item\n> quote\n>>> quotes\n  12. item\n1 playback. Spider-Man #1, a > b - c": `\# Heading` + "\n" +
			`\-# small` + "\n " + `\- item` + "\n" + `\+ item` + "\n" + `\> quote` + "\n" + `\>>> quotes` + "\n  " + `12\. item` + "\n" +
			"1 playback. Spider-Man #1, a > b - c",
		"x\r# a\u2028- b\v> c": "x\r" + `\# a` + "\u2028" + `\- b` + "\v" + `\> c`,
		// Addresses keep their characters, Discord linking them whole.
		`Get "https://192.0.2.1/v1/a_b~c(d)": timeout`: `Get "https://192.0.2.1/v1/a_b~c(d)": timeout`,
		"https://192.0.2.1/a_b, http://192.0.2.1/~c_":  "https://192.0.2.1/a_b, http://192.0.2.1/~c_",
		// Only what an address is written with, and as Discord finds it.
		"https://192.0.2.1/a_*b*_":   `https://192.0.2.1/a_\*b\*\_`,
		"https://192.0.2.1/[x](y_z)": `https://192.0.2.1/\[x\](y\_z)`,
		"xhttps://192.0.2.1/a_b":     `xhttps://192.0.2.1/a\_b`,
		"https://_ x_":               `https://\_ x\_`,
		"http://192.0.2.1/__a__ `b`": "http://192.0.2.1/__a__ \\`b\\`",
	} {
		if got := discordText(text); got != want {
			t.Errorf("discordText(%q) = %q, want %q", text, got, want)
		}
	}
}

// The embed's title and description are escaped, then clipped to
// Discord's bounds; the footer, which Discord does not read as markdown,
// is left as it is.
func TestDiscordMessageEscapesItsTitleAndDescription(t *testing.T) {
	t.Parallel()
	ev := Event{Type: AccountBlocked, Title: "Account blocked: _admin_", Server: ServerJSON{Name: "Home_Server *1*"},
		Message: "Last attempt from 198.51.100.4, with Jellyfin Web on [Unblock](https://198.51.100.4/x)."}
	embed := discordMessage(ev).Embeds[0]
	if embed.Title != `Account blocked: \_admin\_` || embed.Footer.Text != "Home_Server *1*" ||
		embed.Description != `Last attempt from 198.51.100.4, with Jellyfin Web on \[Unblock\](https://198.51.100.4/x).` {
		t.Errorf("embed: %+v", embed)
	}
	ev.Title, ev.Message = strings.Repeat("*", 300), strings.Repeat("[", 5000)
	embed = discordMessage(ev).Embeds[0]
	if title := []rune(embed.Title); len(title) != discordTitle || !strings.HasPrefix(embed.Title, `\*\*`) {
		t.Errorf("title of %d characters: %q", len(title), embed.Title)
	}
	if description := []rune(embed.Description); len(description) != discordDescription || !strings.HasPrefix(embed.Description, `\[\[`) {
		t.Errorf("description of %d characters", len(description))
	}
}
