# IPTV sources

This page is for administrators, and for users who add their own sources. It shows how to import an M3U playlist or an Xtream Codes account directly, without a Stremio addon. It then covers how to shape the source's channels.

- HDHomeRun tuners have their own page: [HDHomeRun tuners](hdhomerun.md).
- Request headers, user agents and DASH channels have theirs: [IPTV stream headers and encryption](iptv-streams.md).
- Past programmes and imported titles have theirs too: [Replay](iptv-replay.md) and [IPTV movies and series](iptv-movies-and-series.md).
- For the programme guide, recordings and how channels play, see [Live TV](live-tv.md).

## Adding a source

Open **Add a source**, then choose **IPTV source** under **Kind of source**. It is in **Content › Sources** for the server's sources, and in **My sources** for your own.

Adding a source takes two steps: the **Account**, then **What to import** and its categories.

Sources follow the same rules as addons (see [Addons and libraries](addons-and-libraries.md)):

- A user may add their own sources only with **Allow users' own addons** on, the user's **Can add their own addons**, and no parental control or blocked genres (see [Users' own addons](sign-in-and-security.md#users-own-addons)).
- Only an administrator's source may be on a local network address, or read a file of the server (see [Lists and guides that are files of the server](#lists-and-guides-that-are-files-of-the-server)). Only such a source keeps channels at `rtsp://` addresses (see [Tuner boxes on the local network (RTSP)](#tuner-boxes-on-the-local-network-rtsp)).
- A source on a public address reaches public addresses only, for its list and for the streams and logos the list names. To let a source name addresses of the local network, add it by its local address (see [What an addon may reach](addons.md#what-an-addon-may-reach)).

### M3U playlists

An **M3U playlist** source takes these fields:

| Field | Required | What it takes |
|---|---|---|
| **Name** | Yes | The source's name |
| **Playlist address** | Yes | The list's address. Administrators see **Playlist address or file**, which also takes a file of the server. |
| **User agent (optional)** | No | See [Headers and user agent](iptv-streams.md#headers-and-user-agent) |
| **Programme guide address (XMLTV, optional)** | No | An XMLTV guide. Administrators see **Programme guide address or file (XMLTV, optional)**. |

Polyfin reads these lines of the list:

| Line | What it gives |
|---|---|
| `#EXTINF` | The channel's `tvg-id`, `tvg-name`, `tvg-logo`, `tvg-chno` and `group-title`, and its name after the comma |
| `channel-number` or `tvg-channel-no` on `#EXTINF` | The channel's number, when the line has no `tvg-chno` |
| Header attributes of `#EXTINF`, `#EXTVLCOPT` and `#EXTHTTP` lines, and the end of an address after a `\|` | The headers its stream is requested with (see [Headers and user agent](iptv-streams.md#headers-and-user-agent)) |
| `#KODIPROP` | A DASH stream's manifest type, and how it is encrypted (see [DASH channels and encryption](iptv-streams.md#dash-channels-and-encryption)) |
| An address starting with `rtsp://` | A channel of a tuner on the local network, for a source on the local network (see [Tuner boxes on the local network (RTSP)](#tuner-boxes-on-the-local-network-rtsp)) |

- Attribute values may be quoted with double quotes, single quotes or none.
- A byte order mark, CRLF line ends and `#EXTGRP` lines are accepted.
- A decimal number, such as `104.5`, shows as written in apps. The channel sorts after 104 and before 105.
- An Xtream account's decimal `num` works the same way.
- A `tvg-logo` must be a picture, such as a PNG or a JPEG. A logo given as SVG is not shown (see [Artwork](artwork-and-editing.md#artwork)).
- An entry whose address is an `.m3u` list on the list's own host is left out, as a tuner box's list of all its channels is.

**Compared with Jellyfin**

- Polyfin keeps a decimal channel number, as Jellyfin does ([M3uParser.cs](https://github.com/jellyfin/jellyfin/blob/v12.4/src/Jellyfin.LiveTv/TunerHosts/M3uParser.cs#L170-L181)).

### Lists and guides that are files of the server

An administrator may give an M3U list or an XMLTV guide as a file of the server, instead of an address. Write it in one of these forms:

- an absolute path, such as `/iptv/custom.m3u`, or `C:\IPTV\custom.m3u` with Polyfin Desktop on Windows;
- a `file://` address, such as `file:///iptv/custom.m3u`.

Polyfin reads the file as it reads a list or a guide from an address. Parsing, categories, headers and guide matching are the same.

| Case | What happens |
|---|---|
| No file at the path, a folder, or a file Polyfin may not read | Refused when the source or the guide is added, with the reason |
| A relative path | Refused. Give the whole path. |
| The file changed | Read again within 5 minutes. Polyfin checks its modification time every 5 minutes. |
| The file was modified with a date older than its last read | Read again at the next refresh |
| The file is gone, or Polyfin can no longer read it | Shown within 5 minutes on the source's row, its page and **System › Health**. The channels or programmes stay. |

- The file is also read again at each refresh (see [Refreshing](#refreshing)).
- A file that cannot be read is tried again as a failed download is (see [When guides are fetched](live-tv.md#when-guides-are-fetched)).
- The path is shown in full, as a path holds no credential.
- Only administrators may give a file, for the server's sources or for their own.
- A member's source or guide is refused any file of the server, whether the file exists or not.
- A source whose owner is no longer an administrator stops reading its file.

With Docker, Polyfin sees only the files of the volumes mounted in its container. Give the path inside the container. Mount the folder that holds the file, read-only, in the `polyfin` service of `compose.yaml`:

```yaml
services:
  polyfin:
    volumes:
      - ./iptv:/iptv:ro
```

Run `docker compose up -d` so that the container gets the volume, then give `/iptv/custom.m3u`. User 65532 must be able to read the file.

**Compared with Jellyfin**

- Jellyfin's M3U tuners and XMLTV guides also take a file or an address. Anything that does not start with `http` is opened as a file ([M3uParser.cs](https://github.com/jellyfin/jellyfin/blob/v12.4/src/Jellyfin.LiveTv/TunerHosts/M3uParser.cs#L52-L55), [XmlTvListingsProvider.cs](https://github.com/jellyfin/jellyfin/blob/v12.4/src/Jellyfin.LiveTv/Listings/XmlTvListingsProvider.cs#L118-L124)).
- Both refuse a missing file when the tuner or the guide is saved ([M3UTunerHost.cs](https://github.com/jellyfin/jellyfin/blob/v12.4/src/Jellyfin.LiveTv/TunerHosts/M3UTunerHost.cs#L133-L138), [XmlTvListingsProvider.cs](https://github.com/jellyfin/jellyfin/blob/v12.4/src/Jellyfin.LiveTv/Listings/XmlTvListingsProvider.cs#L342-L346)).
- Polyfin takes absolute paths only, whose meaning does not depend on how it was started. Jellyfin also takes a path relative to its working folder.
- Polyfin reads a list or a guide file again once it changed, and at each refresh. Jellyfin reads a guide file again once its copy is an hour old ([XmlTvListingsProvider.cs](https://github.com/jellyfin/jellyfin/blob/v12.4/src/Jellyfin.LiveTv/Listings/XmlTvListingsProvider.cs#L30)).

### Xtream Codes accounts

An **Xtream Codes account** source takes a **Name**, the **Server address**, a **Username** and a **Password**.

- Optionally, it takes a **User agent (optional)** (see [Headers and user agent](iptv-streams.md#headers-and-user-agent)) and an XMLTV guide address.
- By default, the guide is the one the server publishes for the account: **Use the provider's programme guide**.
- Polyfin reads the account through its player API: its live categories and streams.
- Its channels stream in MPEG-TS, or in HLS when the account allows only HLS.
- The account's address, with its username and password, is stored encrypted when `POLYFIN_SECRET_KEY` is set. Its channels' stream addresses, which hold them too, are stored as they are (see [Addon and source addresses](configuration.md#addon-and-source-addresses)).

### What is read

- Lists are read as they arrive, up to 100 MB and 100,000 channels. An Xtream account's category list may hold up to 10,000 categories, and its login answer 1 MB: past either, the account cannot be read.
- A list that cannot be read is not added.
- Headings that lists put between channels are skipped. These are names without a letter or digit, or drawn with a run of three or more decoration characters, such as `##### NAME #####` or `=== NAME ===`.
- Addresses and logins are stored as manifest addresses are. They are never shown in full, only the server's scheme and host, and never logged.
- The archive of past programmes a list gives for a channel (catch-up) is read on every download. Its programmes play from Replay (see [Replay](iptv-replay.md)).
- An Xtream account's connection limit, which its login gives, bounds the channels, past programmes, movies and episodes played at once (see [Connection limits](live-tv.md#connection-limits)).

Polyfin paces its requests to a provider's server: its lists, its guide, and the details of a title.

| The server | Polyfin |
|---|---|
| Any request | Starts requests to the same server at least a second apart |
| Answers "too many requests" for a list or a title's details | Asks again when the server says, or after 2 seconds. At most twice, and only for a wait of 30 seconds or less. |
| Asks for a wait longer than 30 seconds | Defers downloads from that server and continues with other providers. See [Refreshing](#refreshing). |

## HDHomeRun tuners

An HDHomeRun tuner on the local network is a source too. Administrators add it with **Add a source**, choosing **HDHomeRun tuner** under **Kind of source**. See [HDHomeRun tuners](hdhomerun.md) for finding tuners, their channels and how they are shared.

## Tuner boxes on the local network (RTSP)

Some cable boxes and other tuners on the local network serve their channels over RTSP, and list them in an M3U playlist on the box itself, such as `http://192.168.0.1/dvb/m3u/tvhd.m3u`. Add that playlist as an **M3U playlist** source, by its address on the local network. Each `rtsp://` line becomes a channel, which plays as the others do.

- **Which sources:** only a source whose list is read from the local network, or is a file of the server, keeps its `rtsp://` channels. A list read from the internet, a user's own source among them, leaves them out, and Polyfin logs how many.
- **Which addresses:** a box must be on the local network. Polyfin checks the address it connects to, so a name that leads to the internet is refused, and takes the stream only from the box's own address. An `rtsp://` address with a login does not play: Polyfin does not sign in to RTSP servers. It shows as **No live stream**.
- **Channels only:** an `rtsp://` line is always a live channel, whatever its address ends with.
- **The list of all channels:** an entry whose address is an `.m3u` list on the list's own host, as a box's list of all its channels is, is no channel. It is left out, and Polyfin logs how many.
- **Headers and options:** RTSP requests carry Polyfin's user agent and nothing from the list. `#EXTVLCOPT` options other than headers, such as `network-caching`, are ignored: Polyfin keeps its own buffer.
- **Added streams:** an administrator may add the `rtsp://` address of a tuner on the local network as a channel's stream, for a source on the local network (see [Channels](#channels)).
- **Other RTSP servers:** a server that sends MPEG-TS plays too. When it refuses SETUP on the address itself, Polyfin asks for its description and plays the one MPEG-TS stream it describes. A server that sends anything else, such as a camera's H.264 video, fails as **No live stream**.
- **Radio:** Polyfin's live channels need video, so a list of radio stations does not play.

How a channel plays:

1. Polyfin asks the box for the channel at the line's address, as written, then for its stream.
2. The box sends the stream over UDP. When nothing comes within 3 seconds, and the box offers it, the stream comes over the box's RTSP connection instead.
3. One session of the box, and one of its tuners, serves each channel, whoever watches it (see [How a channel plays](live-tv.md#how-a-channel-plays)). FFmpeg reads the stream from Polyfin, never from the box.
4. Polyfin keeps the session alive while the channel plays. It sends the final request to the box 20 seconds after the last viewer leaves. Over TCP, sending that request and waiting for the reply take at most 2 seconds in total.

Tuners:

- **Their number:** at each refresh, Polyfin asks the box how many tuners it has. When every channel of the source is that box's and the box tells, the source plays that many channels at once, and shares them as an HDHomeRun tuner shares its tuners, recordings included (see [Connection limits](live-tv.md#connection-limits)). A box that does not tell, or a source with channels of another host, has no limit. Two sources of the same box each count all its tuners: the box then refuses what goes beyond them, as below.
- **All in use:** the box refuses the channel. Polyfin first closes a channel of the source that no one watches any more, then asks again every second for 5 seconds. A refusal that lasts shows as **Refused by the provider**, and nothing appears under **System › Health**.
- **A tuning the box refuses**, such as a frequency it does not receive, shows as **No live stream**.

The network between the box and Polyfin:

- **UDP:** the box's UDP must reach Polyfin. Installed on a computer, Polyfin may need the firewall to let incoming UDP in. In Docker, see [Tuner boxes that stream over UDP](installation.md#tuner-boxes-that-stream-over-udp).
- **When UDP never arrives:** a box that also streams over its RTSP connection plays that way, and Polyfin uses that way for the box's channels for the next hour. A box that does not fails as **Nothing came**. Polyfin then warns once an hour, naming the ways out: the host's network, an address of the container's own on the local network, `POLYFIN_RTSP_PORTS` published, or, installed on a computer, incoming UDP let through its firewall. For 5 minutes, the box's channels fail at once; then Polyfin tries UDP again.

## What to import

The add flow's second step starts with **What to import**:

| Type | Default | What it imports |
|---|---|---|
| **Live TV channels** | On | The provider's live channels, as a Live TV catalog |
| **Movies** | Off | The provider's movies, as a library |
| **Series** | Off | The provider's series, as a library |

With **Movies** and **Series** off, an M3U playlist's movies and episodes stay channels.

The step then previews the **Categories to import**, to include or leave out:

- Channel categories **By group** or **By country**, with their channel counts.
- With movies or series on, their categories for each type, with title counts and search, and **Include all** and **Exclude all**.
- The preview downloads the list once, and reuses it for 5 minutes.
- A member runs two previews at once, of accounts or of sources, whatever they group by: a third waits for one of theirs to end. Administrators run any number.

The step also shows the [import options](#import-options). For movies and series, it shows the libraries choice, whether the metadata addons describe titles, and whether titles take those addons' names once opened (see [Movies and series libraries](iptv-movies-and-series.md#movies-and-series-libraries) and [Names from the metadata addons](iptv-movies-and-series.md#names-from-the-metadata-addons)). For an Xtream account, an administrator also sees **Describe new titles after each download** (see [Describing titles in the background](iptv-movies-and-series.md#describing-titles-in-the-background)).

## Import options

**Import options** turn the list into the source's line-up. You choose them when you add the source, and can change them later on the source page.

- On the source page, they apply to the list already downloaded.
- **Save and rebuild** applies them, and **Discard changes** drops them.

| Option | Default | What it does |
|---|---|---|
| **Categories** | **As the provider groups them** | Categories from the provider's groups, or **One per country** |
| **Channels** | **One per entry** | One channel per entry, or **Merge quality variants** |
| **Categories to import** | All included | The groups and countries left out |
| **Turn on new channels** | On | Whether channels a refresh finds arrive turned on or off |
| **Only in these groups** | Empty | With **Turn on new channels** on, the provider groups whose new channels and categories arrive turned on. See [New channels by group](#new-channels-by-group). |
| **Numbering** | **The provider's numbers** | The list's number (`tvg-chno`, or Xtream's `num`). With **In line-up order**, apps number channels by their place. |

### New channels by group

**Only in these groups** lists provider groups, one a line, up to 100. It shows while **Turn on new channels** is on: off, every new channel arrives turned off and every new category turned on, whatever the groups.

- **Empty:** every new channel and every new category arrives turned on.
- **With groups:** a new channel arrives turned on only when its provider group matches one of the lines. The others arrive turned off, for you to review.
- **New categories:** a new category arrives turned on when the group of one of its channels matches. With **One per country**, that is any channel of the country.
- **Matching:** case and accents do not count, and `*` stands for any text. `news` matches a group named News and no other, `sport*` matches Sports HD, and `*kids*` matches UK | Kids.
- **What is already there:** channels and categories the line-up already holds keep their state. The groups apply from the first download, and to channels that come back after their group is imported again.

### Categories by country

A channel's country comes from the group's name first, then from the channel's name.

- Polyfin reads a flag, or a prefix such as `FR|`, `[FR]`, `(FR)`, `FR:` or `FR -`.
- `UK` counts as GB.
- Channels without a country go under Other, last.

### Merged channels

With **Merge quality variants**, entries of a category with the same name become one channel, with a stream per entry.

- Names are compared without country prefixes and quality tags.
- The channel's name keeps the brackets that belong to it, such as "Zeb (Prime)".
- Streams are ordered best quality first: 4K, UHD, FHD, HD, SD, then the others.
- A merged channel's details offer one version per turned-on stream, best first.
- Playing it tries them in order, past those that fail, up to **Versions tried when one does not work**. Only streams that fit the user's quality group are tried (see [Playback](playback.md)).
- Variants in different categories, such as groups by quality, stay apart. On Now lists their programme once, on one that plays (see [Channels that share a guide channel](live-tv.md#channels-that-share-a-guide-channel)).

**Compared with Jellyfin**

- Polyfin merges quality variants into one channel, whose streams apps offer as versions. Jellyfin's tuner channels each have one source.

## The source page

Each source has its own page, titled with the source's name and kind: **M3U playlist** or **Xtream Codes account**. Select its row in **Content › Sources** or **My sources**: the page opens beside the list.

![An M3U playlist source's page on Summary, beside the list of sources, with Download again and its six sections as words under its name](images/iptv-source.webp)

- The page's head holds **Download again**, on every section, and the more-actions menu with **Edit the address** (an M3U playlist) or **Edit the account** (an Xtream Codes account), and **Remove**.
- The page has six sections, as words under its name: **Summary**, **Import options**, **Categories**, **Channels**, **Guides** and **Guide mapping**.
- A failed download shows first, above the sections, with **Download again** and **Edit the address** or **Edit the account** (see [The page of a source](addons.md#the-page-of-a-source)). **Summary** then shows the Live TV figures, the first channels, **Enabled**, **Used by**, the order, and the lists' downloads.
- While **Live TV channels** is off, the four Live TV sections are hidden: **Categories**, **Channels**, **Guides** and **Guide mapping**.
- **Content › Live TV** also lists each IPTV source's channel counts; its row opens the source's **Channels**.

### Editing the address or the account

**Edit the address** (an M3U playlist) and **Edit the account** (an Xtream Codes account) change the source's name, its list or account, and its user agent. A list's or an account's address may hold your login. Polyfin never sends it to the browser whole: the page and the form only get its scheme and host, such as `https://lists.example/…`.

| Field | What it shows | Left empty |
|---|---|---|
| **Playlist address** (**Playlist address or file** for administrators) | The current address, as `https://lists.example/…`, as the field's placeholder and under it | Keeps the current address |
| **Server address** | The current server, as `https://tv.example:8080/…`, as the field's placeholder and under it | Keeps the current server |
| **Username** | Nothing, as it is never shown | Keeps the current username |
| **Password** | Nothing, as it is never shown | Keeps the current password |

- **Typing replaces:** a new address, server, username or password replaces the current one. Polyfin reads the list or the account with it first, and keeps it only if it can be read.
- **Each Xtream field on its own:** a new password alone, after the provider changed it, keeps the server and the username.
- **Shown whole:** a list that is a file of the server, and an [HDHomeRun tuner](#hdhomerun-tuners)'s **Tuner address**, hold no login. Their field holds the whole path or address, to change as it is.
- **Not given back:** the admin app never shows a saved address in full. Keep the one your provider gave you if you need it elsewhere.

### Summary

The **Summary** shows the counts, including movies and series, the last successful download, the last attempt and the next attempt. If a download fails, the warning at the top of the page shows how many times it has failed in a row.

Choose **Report a problem** to compare the number of entries in the downloaded list with the channels shown in apps and those matched to a guide. **Copy the details** leaves out the address, account and channel names. If programmes are missing, open the [report on the Guides page](live-tv.md#when-on-now-is-empty) before refreshing. Compare the whole source with the visible channels and current listings under **Your profile**.

- For an Xtream account that imports movies or series, **Metadata descriptions** counts its titles described with the metadata addons, those not found, those without a TMDB or IMDb id, and those that failed. For an administrator, **Describe titles now** describes the others in the background, one every 2 seconds, after a confirmation with their count and about how long it takes; **Stop describing** stops it (see [Describing titles in the background](iptv-movies-and-series.md#describing-titles-in-the-background)). A member sees the counts of their own source only.
- When channels keep their past programmes, a notice counts those apps show.
- Its **See them** lists them under **Channels**.

<a id="import-options-1"></a>

### Import options on the source page

The same choices as when adding the source, applied to the list already downloaded. They include **What to import**, the libraries choice, enrichment, **Name titles after the metadata addons** (see [Names from the metadata addons](iptv-movies-and-series.md#names-from-the-metadata-addons)) and, for an Xtream account, **Describe new titles after each download** (see [Describing titles in the background](iptv-movies-and-series.md#describing-titles-in-the-background)), **Group copies of a title as versions** (see [Versions of the same title](iptv-movies-and-series.md#versions-of-the-same-title)) and **Offer copies as versions of the other libraries' titles** (see [Versions of the other libraries' titles](iptv-movies-and-series.md#versions-of-the-other-libraries-titles)).

### Categories

Add, rename, reorder, turn on or off, and delete categories.

- Reorder by drag and drop, or with the arrows.
- Only categories you added can be deleted. Their channels go back to their own categories.

### Channels

The channel list loads from the server 100 at a time, with page buttons only when the channels do not fit on one page. It filters by search, category, state, visibility in apps, guide and archive, on two rows of three.

- A channel whose provider keeps its past programmes shows for how many days, such as **Replay, 7 days**.
- A channel whose every turned-on stream needs a DRM Polyfin does not support, such as Widevine, shows **Needs a DRM**, and is not shown in apps (see [DASH channels and encryption](iptv-streams.md#dash-channels-and-encryption)).
- On/off switches turn a channel on or off. A selection turns several on or off.
- **Show in apps** in the editor, **Show in apps** and **Hide from apps** for a selection, and the same in **Change by keyword**, keep a channel out of apps while it stays on (see [Show in apps](#show-in-apps)). Such a channel shows **Hidden from apps**.
- On a server source, a channel lists the [channel groups](#channel-groups) that hold it. While apps leave out the channels of no group, one that no group holds shows **In no group**. The filter on visibility in apps goes by the channel's own state and Show in apps: such a channel is listed under **Shown**, while the source's count of channels shown leaves it out.
- **Change by keyword** shows a count of what would change, then applies it.
- Channels move within a category, or to another category or place.
- An editor sets the name, logo, description, category, fixed number, Show in apps, streams and guide. Streams can be reordered, turned off or added.

Edits work one by one, or in bulk by selection, category or keyword.

- A bulk edit first counts what would change.
- The server pages and searches the lists, so line-ups of tens of thousands of channels stay quick.
- An added stream's address is yours, not the source's: an administrator's may be on the local network, a user's own must be public. It is never shown in full.
- An administrator may add the `rtsp://` address of a tuner on the local network to a channel of a source on the local network (see [Tuner boxes on the local network (RTSP)](#tuner-boxes-on-the-local-network-rtsp)).
- On a server source, a channel linked to channels of other sources shows its place, such as **Source 1 of 3**, and its editor lists them under **Linked sources** (see [Linked channels](#linked-channels)).

#### Stream health

Each stream shows how it last answered when its channel was opened.

| State | Meaning | What Polyfin does |
|---|---|---|
| **No live stream** | An error, a web page, an empty answer or bytes of no video | Leaves the stream out of its channel for an hour, then 6 hours, then a day while it keeps failing |
| **Nothing came** | The stream sent nothing in time | Leaves it out for 10 minutes once nothing came twice in a row. After one silence, tries it again at the next start, after the channel's other streams, whether it played before or not. |
| **Refused by the provider** | The provider would not serve it then: connections in use, or too many requests | Tries it again at the next start |
| **Needs a DRM Polyfin does not support** | See [DASH channels and encryption](iptv-streams.md#dash-channels-and-encryption) | Leaves it out as a dead stream |
| **The list's keys do not decrypt it** | See [DASH channels and encryption](iptv-streams.md#dash-channels-and-encryption) | Leaves it out as a dead stream |

- A stream can be silent once when its provider was slow, or when a proxy was starting the channel for its first viewer.
- Streams that failed come after the others in their channel.
- A stream that plays is healthy again. So is a stream the list gives a new address.
- A stream analyzed before plays without another analysis. It counts as played once it answers with a live stream.
- A start stopped or replaced while the stream opens or is analyzed tells nothing of the stream. An example is a viewer who switches channels on a source of one connection. No failure is recorded, and the next start tries the stream again.
- **Try every stream again** forgets it all for the channel. Its next start tries every stream, including those that failed within the last 15 minutes.

### Guides

The catalog's XMLTV guides in order, with their status and the automatic mapping. **Download the guides** fetches them all again. See [XMLTV guides](live-tv.md#xmltv-guides).

### Guide mapping

Use **No programme now** to find channels with a guide but no current XMLTV programme. **Without a guide** lists channels without an assignment. Each row has one **Change** button, which opens a search across the guides, showing what airs now, with **No guide** and **Back to automatic** beside **Cancel**. See [Remapping and mapping by hand](live-tv.md#remapping-and-mapping-by-hand).

A Stremio addon's Live TV catalog has the same **Guides** and **Guide mapping** views. Open them with **Guides and mapping** on its row in **Content › Live TV** (see [Live TV](live-tv.md)).

## How the line-up is kept

Polyfin keeps the line-up, and reconciles it with the list on every download and option change. It matches by stable keys:

- a category by its group or country;
- a channel by its entry, or by its category and name when merged;
- a channel by any of its former streams, when the **Channels** option changes.

Reconciling keeps your edits and follows the provider:

- The administrator's edits stay.
- The provider's names, logos, numbers and guide identifiers update underneath.
- What the list dropped, or what the options now leave out, goes away with its edits.
- A source added before line-ups existed keeps what it showed. The groups it did not show become turned-off categories.

### What apps show

Apps list the turned-on channels of turned-on categories that have a turned-on stream, and whose **Show in apps** is on.

- They list them in category order, then channel order, after the [channel groups](#channel-groups) when the server has some.
- A channel's category is its genre.
- **Channels read per Live TV catalog** counts only these channels.
- A channel no longer in the line-up, or turned off, is no longer listed nor played.

### Show in apps

**Show in apps** keeps a channel on, and its recordings, while apps no longer list it.

- **Where it is left out:** the channel lists and the guide of Jellyfin apps, what airs now, searches, DLNA, and the playlists and guides of IPTV apps (see [Playlists for IPTV apps](live-tv.md#playlists-for-iptv-apps)). A request for it by its identifier is answered as for a channel that no longer exists.
- **What it keeps:** the recordings and series recordings set on it are still made, and it keeps its place and its number, as a channel a user's channel rule hides.
- **Where it is set:** in the channel's editor, for a selection, by keyword, and for every channel of a channel group, on the group's page.

### A source behaves as an addon

A source behaves as an installed addon with one TV catalog:

- It is listed, ordered, turned off and removed with the addons.
- Its catalog is enabled in **Content › Libraries**, where its guide panel is, whatever the number of libraries.
- Its channels play, record, and follow the **Live TV** permission, quality groups, parental control and allowed hours as any channel (see [Users](users.md) and [Live TV](live-tv.md)).
- Its streams always reach apps through Polyfin: their addresses hold the account, so no app is sent to them, unless **Send apps to the source** is **Everyone** in **Settings › Playback** (see [Who is sent to the source](playback.md#who-is-sent-to-the-source)), and even then past programmes and the movies and episodes of an account with a connection limit are relayed (see [Movies and series](iptv-movies-and-series.md#playback)). **No one** relays the addons' plays too, administrators' included: a provider account that may only be used from one address then sees only the server's, for every play, at the cost of the server's bandwidth.
- **Edit the account** renames it, and changes its address, login or user agent.
- A new address or user agent is fetched first. What an edit leaves empty, the address, the server, the username or the password, keeps the current one (see [Editing the address or the account](#editing-the-address-or-the-account)).

## Channel groups

Channel groups are categories an administrator makes across the server's IPTV sources, under **Content › Live TV**, in **Channel groups**. Apps list each group as a category, before the sources' own categories.

- **Which channels:** a group holds the channels its rules match among those of the server's IPTV sources that are on and that apps list. A user's own sources are never grouped.
- **Rules:** a rule matches a field of the channel, **Name**, **Category** (its name, or the group of the list it came from), **Guide id**, **Number** or **Source** (its name), by **Contains**, **Starts with**, **Equals** or **Regular expression**, with **Ignore case** or not. A regular expression has no look-around nor back-reference. A group has at most 30 rules, each of 1 to 200 characters.
- **Exclusions:** a rule with **Leave out the channels it matches** keeps those channels out of the group.
- **Channels match:** **Any rule** holds a channel that one rule matches, **Every rule** one that each matches; in both cases, one that no exclusion matches. A group without a rule that is no exclusion holds no channel.
- **Order of its channels:** **In line-up order** (the sources' order, then each line-up's), **By name** or **By number**.
- **First number:** numbers the group's channels from it, in that order. Empty, they keep their own numbers. The numbers it gives may repeat those of channels outside the group, which keep theirs: choose a first number the other channels leave free.
- **Order of the groups:** the arrows of the list order the groups; apps list their channels group after group, each channel once, in the first group that holds it, which places and numbers it. Every group that holds a channel is among its genres.
- **Preview:** while the rules are edited, the page counts the channels they match and lists the first 20 in the group's order. A regular expression that cannot be read, or that is too large to match every channel quickly, shows its error under its rule. The preview counts among the first 200,000 channels at most.
- **Show in apps:** **Show its channels** and **Hide its channels** count the channels the group holds, then turn their [Show in apps](#show-in-apps) on or off.
- **List the channels of no group:** off, apps leave out the channels of the server's sources that no group holds, as Show in apps does. Users' own sources are always listed.

Which channels a group holds is worked out once, when Live TV first reads the channels after a change of a group, a line-up or the server's sources, and kept with them: apps' requests never match a rule. A change of a group places the channels again from those read already. Only the groups are stored.

A user's **Live TV channels** rule still names the sources' categories: a channel it hides stays hidden whatever group holds it (see [Users](users.md)).

## Linked channels

Providers often carry the same channel. A linked channel is one channel of the server's IPTV sources served by the same channel of other sources too: apps list it once, and its play goes on from the next source when one fails.

- **Automatically:** **Link channels automatically**, beside the channel groups under **Content › Live TV**, links the channels that share a guide id. **Off** links none; **Within each group** links those a [channel group](#channel-groups) holds together; **Across sources** links them across all the server's sources. A link takes the first channel of each source that has the guide id, in the sources' order, led by the first one apps list: a channel with Show in apps off, or in no group while the channels of no group are left out, comes second. Guide ids are what providers share, so they tell the same channel apart from one of a similar name.
- **By hand:** in a channel's editor, **Linked sources** lists the link's channels in order. **Link a channel** searches the other sources by name or guide id, and lists those of the same guide id while the search is empty. The arrows order them, and the bin takes one out. A link holds at most 10 channels, one per source. A link made by hand wins over the automatic ones: a channel alone in its editor's list is kept out of them. **Link automatically again** undoes it.
- **What apps list:** the first channel of the link, with its number, its group and its name. The others are left out of apps as with [Show in apps](#show-in-apps) off, and still record. A link made by hand whose first channel has Show in apps off, or is in no group while the channels of no group are left out, is hidden whole: put a channel apps list first. The link's guide is the first one of its channels that has a guide mapping, among those the user's channel rule shows.
- **Users' channel rules:** each source of a link plays for a user only when their **Live TV channels** rule shows its channel. A link whose first channel the rule hides is hidden whole. A source the rule hides never gives the guide either.
- **State of each source:** **Working**; **Held back** until a time, after it failed; **No tuner free** while its connections or tuners are all in use; **Off** when the channel or its source is off. **Test** tries the channel's streams now and tells how they answered.

Which channels are linked is worked out with the channel groups, when Live TV first reads the channels after a change, and kept with them. How a linked channel plays is in [Linked channels](live-tv.md#linked-channels).

## Refreshing

The list is downloaded:

- when the source is added;
- again, with the guides, once the hours set in **Refresh Live TV lists and guides every (hours)** have passed (see the table below);
- when you press **Refresh** on the source's row, or **Download again** in its page's header;
- for a list that is a file of the server, within 5 minutes once the file changed or became unreadable (see [Lists and guides that are files of the server](#lists-and-guides-that-are-files-of-the-server)).

| Setting | Where | Default | What it does |
|---|---|---|---|
| **Refresh Live TV lists and guides every (hours)** | **Settings › Live TV** | 12 | How often lists and guides download again, from 1 to 168 hours. See [When guides are fetched](live-tv.md#when-guides-are-fetched). |

- If a download fails, Polyfin keeps the previous channels. The provider may still be unable to play them. Check the source's page or **System › Health** for the reason and the number of consecutive failures.
- Each source follows its own [retry schedule](live-tv.md#when-guides-are-fetched). A successful refresh of all enabled lists clears the failure count.
- If an Xtream list is truncated, contains a second list or error message after the first, or contains text the database cannot store, Polyfin keeps the previous lists, including channel edits and guide assignments. Other sources can still refresh.
- If an Xtream connection limit or an HDHomeRun tuner count is too large to store, the refresh fails for that source alone. If only a channel number is too large, Polyfin keeps the channel and omits the number.
- Turning on movies or series can download just those titles. This leaves any scheduled retry for live channels in place.
- If you change accounts during a download, Polyfin discards the old account's reply.
- After every list refresh and change of options, channels are mapped to the guides again.
- After every successful download and change of options, an Xtream account with **Describe new titles after each download** on describes its titles that need it (see [Describing titles in the background](iptv-movies-and-series.md#describing-titles-in-the-background)).

## Past programmes, movies and series

The past programmes a provider keeps play from a Replay view: see [Replay](iptv-replay.md). A source's movies and series become libraries: see [IPTV movies and series](iptv-movies-and-series.md).

## Using Dispatcharr

Dispatcharr is an IPTV channel and guide manager. It gathers providers' lists into channels with numbers, logos, groups and a guide.

- It shares one provider connection per channel between every app that watches it.
- It keeps within each provider's connection limit.
- It fails over to a channel's next stream when one breaks.

Polyfin takes its channels in three ways: as an [M3U playlist](#as-an-m3u-playlist-with-its-guide-advised) (advised), an [Xtream Codes account](#as-an-xtream-codes-account) or an [HDHomeRun tuner](#as-an-hdhomerun-tuner). In the addresses below, replace `nas.lan:9191` with Dispatcharr's address and port.

### As an M3U playlist with its guide (advised)

Add an **M3U playlist** source with:

- **Playlist address:** `http://nas.lan:9191/output/m3u`, or `http://nas.lan:9191/output/m3u/<channel profile>` for a profile's channels only.
- **Programme guide address (XMLTV, optional):** `http://nas.lan:9191/output/epg`, with the same profile when the playlist has one. Its channel ids match the playlist's `tvg-id`, so every channel takes its guide.

Dispatcharr's options go in the addresses' query:

| Option | What it does |
|---|---|
| `tvg_id_source` | What `tvg-id` holds: `channel_number` (its default), `tvg_id` or `gracenote`. Give the playlist and the guide the same one. |
| `cachedlogos=false` | Gives the provider's logo addresses instead of Dispatcharr's cached logos |
| `direct=true` | Gives the provider's own stream addresses. Dispatcharr then neither shares connections nor fails over. Leave it off. |
| `days`, `prev_days` | Bound the guide |

- Dispatcharr serves these addresses only to local networks by default.
- Polyfin reaches a local network address only for a source an administrator adds to the server by its local network address.
- Channels keep Dispatcharr's numbers, decimals included, its logos, its groups as categories, and its guide.

This is the advised way. It carries everything Dispatcharr curates, needs no login, and lets Dispatcharr enforce the connection limits itself.

### As an Xtream Codes account

Add an **Xtream Codes account** with these settings:

- the server `http://nas.lan:9191`;
- a Dispatcharr user, and that user's XC password, set on the user in Dispatcharr;
- **Use the provider's programme guide**.

Polyfin then knows the connection limit Dispatcharr gives the user (`max_connections`). It may also import Dispatcharr's movies and series. Dispatcharr rounds decimal numbers here: 104.5 shows as 105.

### As an HDHomeRun tuner

Add an **HDHomeRun tuner** by address: `http://nas.lan:9191/hdhr`, or `http://nas.lan:9191/hdhr/<channel profile>` (see [HDHomeRun tuners](hdhomerun.md)).

- **Find tuners** does not see Dispatcharr, which does not answer HDHomeRun's discovery.
- Its line-up gives numbers and names only, and the channels have no groups.
- Add the XMLTV guide `http://nas.lan:9191/output/epg` to the tuner's catalog in **Content › Live TV**. Its icons give the channels their logos.
- Its tuner count is the sum of Dispatcharr's account limits, or 10 when one has none.

### Connection limits and failover

Dispatcharr shares one provider connection per channel between Polyfin and its other apps. It keeps within each provider account's limit.

| Case | What happens |
|---|---|
| Every connection is in use | Dispatcharr refuses a new channel (HTTP 503). Polyfin tells the app no stream suits. The stream shows **Refused by the provider**, but is not left out. |
| An M3U source | Polyfin knows no limit, and lets Dispatcharr decide |
| An Xtream account | Polyfin also keeps within the user's `max_connections` (see [Connection limits](live-tv.md#connection-limits)) |

Dispatcharr fails over inside the one channel address. A stream that breaks while playing switches to the next one without Polyfin noticing. Keep **Merge quality variants** off for its sources, as Dispatcharr's channels are already merged.

Dispatcharr sends nothing until it holds about 1 MB of a channel. A low-bitrate channel can take 10 seconds or more to fill it. Dispatcharr also waits on a silent stream before it fails over.

- Polyfin waits 20 seconds for a channel's first bytes (see [How a channel plays](live-tv.md#how-a-channel-plays)).
- A channel that took longer is tried again at the next start, rather than left out.
- Dispatcharr keeps starting the channel meanwhile, so the next try is quick.

### Recording

Record with Polyfin's DVR from any Jellyfin app's guide, as for any channel (see [Recordings](live-tv.md#recordings)).

- Each recording takes one Dispatcharr connection while it runs.
- It shares that connection with anyone watching the same channel.
- Dispatcharr's own recordings are not shown in Polyfin.

<div class="moved-sections">

<a id="tuners-in-use"></a>*Tuners in use* moved to [HDHomeRun tuners](hdhomerun.md#tuners-in-use).

<a id="replay"></a>*Replay* moved to [Replay](iptv-replay.md#replay).

<a id="dash-channels-and-encryption"></a>*DASH channels and encryption* moved to [IPTV stream headers and encryption](iptv-streams.md#dash-channels-and-encryption).

<a id="headers-and-user-agent"></a>*Headers and user agent* moved to [IPTV stream headers and encryption](iptv-streams.md#headers-and-user-agent).

</div>
