# Playback

How a title plays in Jellyfin apps, how analysis picks a working version, chapters, and Watch together.

See also [Versions](versions.md), [Audio and subtitle tracks](audio-and-subtitle-tracks.md), [Reading the sources](reading-the-sources.md) and [Scrubbing thumbnails](scrubbing-thumbnails.md).

## How a title plays

Polyfin handles sign-in, accounts, browsing, metadata, source choice and playback state. Apps get Polyfin's stream URLs, signed for the user, never the addons' URLs:

```mermaid
flowchart TD
  A["App presses Play"] --> P["Polyfin picks<br>a version and<br>signs a URL"]
  P --> Q{"Can the app<br>play the file<br>as it is and<br>reach the source?"}
  Q -->|"yes"| D["Direct play:<br>the app reads<br>the source"]
  Q -->|"plays it, cannot<br>reach it, or may not<br>be sent to it"| R["Relay: Polyfin<br>reads the source<br>and passes it on"]
  Q -->|"cannot play it<br>as it is"| F["FFmpeg reads<br>through the<br>source cache"]
  F --> RP["Repackage:<br>tracks copied<br>into HLS"]
  F --> CV["Convert:<br>video or audio<br>re-encoded<br>into HLS"]
```

| Mode | When | What the server does |
|---|---|---|
| Direct play | The app plays the version as it is, and its user may be sent to the source (see [Who is sent to the source](#who-is-sent-to-the-source)) | Redirects to the provider's URL; the stream skips the server |
| Relay | The player needs Polyfin to fetch the file, the user lacks permission to receive its address, or a playback rule requires a relay. Examples include sources that require headers, local network addresses, torrents, unsupported redirects and, by default, Android TV and Moonfin range requests for HTTPS video. See [Who is sent to the source](#who-is-sent-to-the-source). | Reads the stream and passes it on |
| Repackage or convert | The app cannot play the file as it is | FFmpeg reads through the source cache; Polyfin serves HLS. See [Transcoding](transcoding.md) |

The mode decides server bandwidth.

- **Opened in a browser:** a stream's address opened as a page in a browser, a link followed or an address typed, is relayed rather than redirected. Apps and the web player's video are redirected as before.
- **Streams not ready for the web:** an addon may mark a stream `notWebReady`, as Stremio's addon protocol asks for a link that is not HTTPS or not MP4: Stremio's own web player then plays it through its streaming server. Polyfin relays such a stream to browsers that cannot play it from there, and sends the others to it, as below.
- **Relayed types:** a relayed stream keeps the type its source gives it only when that is a media type, such as `video/mp4` or `audio/aac`. Anything else is passed on as `application/octet-stream`.

API details: [Direct play and media source paths for apps](jellyfin-api.md#direct-play-and-media-source-paths-for-apps).

### Streams that are HLS playlists

An addon's stream may be an HLS playlist rather than one file. A finished playlist, which ends with `#EXT-X-ENDLIST`, plays as a file of its length. A video an addon lists among other titles whose playlist has no end plays live (see [Live videos](versions.md#live-videos)).

- **Every file through Polyfin:** ffprobe, FFmpeg and relayed apps get the playlist with each address it names replaced by Polyfin's: variant and rendition playlists, segments, keys (`EXT-X-KEY`) and initialization sections (`EXT-X-MAP`). Polyfin fetches each with the headers the addon declares (`proxyHeaders`), within the source's address rules. Relative addresses are read from the playlist's own.
- **Refused:** a playlist that names an address that is not HTTP is refused, and so is a line FFmpeg would read otherwise than Polyfin wrote it: an inline key (`data:`) that holds a quote or a backslash, or a tag of more than 4095 bytes cut within an address. The stream fails rather than being read past Polyfin.
- **Byte ranges:** a segment or a section named with `EXT-X-BYTERANGE` is fetched as that range.
- **Still finished:** the playlist keeps its tags, `#EXT-X-ENDLIST` included, so it keeps its duration and seeking.
- **Bounds:** a playlist names up to 50,000 addresses, its segments, keys, sections and other playlists together, and holds up to 32 MB once each is replaced by Polyfin's. A longer one is not relayed: the stream fails, and an app that asked for the playlist receives a `502`. A day of 4-second segments names 21,600 addresses. An app has 2 minutes to read a relayed playlist whole: past them, its answer ends.
- **Played as it is:** an app that plays HLS, such as jellyfin-web, gets the playlist. It is sent to the source when it can reach it itself, and relayed as above otherwise.
- **Over HLS:** Polyfin reads no keyframe index from a playlist. It is cut every few seconds, and its video is converted, as for addon MPEG-TS files (see [Version names](versions.md#version-names)).
- **Bitrate and size:** apps get the bitrate of the variant Polyfin plays, the first the master playlist lists: its `AVERAGE-BANDWIDTH` when given, else its `BANDWIDTH`. A playlist of one variant gets the bitrates ffprobe finds in its tracks, or its segments' bytes over its duration when `EXT-X-BYTERANGE` gives them all; otherwise its bitrate is unknown. The size is not sent: it is unknown. A conversion's bitrate then follows the source's, as for a file (see [Bitrate of converted video](conversion-quality.md#bitrate-of-converted-video)).
- **Not kept:** the files a playlist names are fetched at each request, outside the source cache. A seek fetches its segment again.
- **Media only:** a file a playlist names keeps the type its source gives it only when that is a media type: video, audio, a playlist, WebVTT subtitles or a picture. Anything else is passed on as `application/octet-stream`. A file that is a web page is not relayed: the app receives a `502`.

## Versions and analysis

A title's details list each addon stream as a version (see [Title pages](versions.md#title-pages)). On first play, Polyfin analyzes a version with ffprobe in a few seconds and keeps the result. Like a Jellyfin server, it then tells the app whether it can play the version as it is.

### Addon order of versions

Versions keep the addons' order: the server's sources as in **Content › Sources**, folders included, then the user's own addons. The [version order](versions.md#version-order) settings can reorder them, also by source, or hide some. With [Source reliability](versions.md#source-reliability) enabled, recent playback results can affect the order the next time a title opens.

### Skipped versions

When the app picked no version, Polyfin skips and leaves out of its list any version that cannot be read, does not play on the app, or needs HLS but has an unreadable keyframe index. The rest keep their order from the chosen one, for apps that let the user pick there.

### Analysis timing

Polyfin tries up to 3 versions by default. It starts the next analysis when the previous version fails or stays silent for 3 seconds. With [Source reliability](versions.md#source-reliability), a source with repeated problems can get a shorter first wait of 750 ms. Unfinished analyses continue in the background for the next play.

### What FFmpeg may open

ffprobe and FFmpeg read a stream at an address of Polyfin's own, on the server's loopback interface. Polyfin fetches the bytes with the headers the source needs, within the source's address rules, and tells them what they may open there:

- **Protocols:** HTTP to Polyfin's address, and for an HLS playlist its encrypted segments and inline keys. They open no file, no other port and no TLS connection of their own.
- **One file:** a file is read by the container its bytes tell, among those that hold one file or one stream. A file whose bytes are a DASH manifest, a list of files to join or a session description (SDP) is not read as one: its analysis fails with `not a playable video`.
- **Playlists and manifests:** FFmpeg's HLS and DASH readers are used only where Polyfin found a playlist or a manifest, and rewrote its addresses.
- **Other hosts:** Polyfin's address is also FFmpeg's HTTP proxy, and answers for itself alone. An address a playlist or a manifest would still name is refused there instead of being fetched. FFmpeg skips its proxy for the hosts the server's `no_proxy` environment variable names.
- **Who may read a source or a channel:** at Polyfin's address, a source or a live channel answers ffprobe and FFmpeg alone. They get a credential of its own in their environment, which only Polyfin's own user can read, as the password of their HTTP proxy. Without it, the addresses on their command lines, which any account of the computer can read, are refused (407), and so is such an address named in a `.strm` file, which Polyfin itself would read. Their environment names no `no_proxy` entry for 127.0.0.1 or localhost, by which FFmpeg would skip its proxy, and the other addresses a run reads, a subtitle file's for one, are read directly.
- **Picture subtitles burned in:** a PGS file or a VobSub pair is read with FFmpeg's PGS and VobSub readers alone, whatever its bytes: a file of another kind, such as a manifest or a playlist, fails the conversion. FFmpeg reads Polyfin's copy of it from the disk, or the file at Polyfin's address when it could not be copied, and a pair's `.sub` file not copied at Polyfin's address too.
- **Files on the server's disk**, those of local folders that scans read (videos, songs, their covers and frames) and recordings, are read by their path with the file protocol alone, and by the containers of one file, as above: a file whose bytes are a playlist or a list of files to join is not read as one, and the files it names are not read in its place.
- **Discs** are read by their path, with FFmpeg's own disc readers.
- **Channels of tuner boxes over RTSP** are read by Polyfin itself. FFmpeg reads them from Polyfin's address too, never over RTSP.

### Files of local folders on a shared computer

At Polyfin's address, the files of local folders and network shares, recordings and playouts are served under a key of the server, which the command lines of FFmpeg and ffprobe name. Another account of the same computer can read it there and read the library's files with it, those of network shares included.

- **Who is concerned:** the desktop app on Linux, on a computer several accounts share, and Docker installs on the host's network (`network_mode: host`, as `compose.host.yaml` sets it).
- **Who is not:** a Docker install without the host's network. Only the processes of the container reach its loopback interface.
- **Until it is closed:** do not run Polyfin on a computer whose other accounts you do not trust, or run it in Docker without the host's network.

### Which version plays

The title's page plays the version the app sends. Most apps (the web player, Android TV, Swiftfin) send the title's identifier, which names the first version, so Polyfin chooses among all versions. Only a version picked in the version menu, under its own identifier, plays alone.

### Other app features

- Saved playback preferences (audio and subtitle languages, subtitle mode) pick the default tracks; otherwise the server's [default languages](audio-and-subtitle-tracks.md#default-audio-and-subtitle-languages) apply. See [Subtitles](subtitles.md).
- Apps that keep titles for offline viewing can download movies and episodes whose versions they were shown: the version's file under its name, sent to the source or relayed, or a smaller copy with [Converted downloads](transcoding.md#converted-downloads).
- Jellyfin apps' dashboards show active playback.
- Apps can control one another (play, pause, seek, messages) if the controlled app keeps Jellyfin's live connection (WebSocket) open.
- Skip intro, recap and credits buttons come from six community databases, the version's chapters and, for local folders' episodes, their audio (see [The six databases](skip-segments.md#the-six-databases)). The databases get only titles' IDs, episode numbers and runtimes.
- Apps that ask for a title's intros play the clips your rules choose first (see [Pre-rolls](pre-rolls.md)).
- **Describe versions from RemuxDB** shows versions' tracks before play, from what the community database [RemuxDB](https://remuxdb.1632022.xyz) found in the same files. It gets only titles' IDs. See [Tracks from RemuxDB](versions.md#tracks-from-remuxdb).

**Compared with Jellyfin**

- Jellyfin 12.4 lists first the version an app opens, so jellyfin-web's menu reorders after a pick. Polyfin keeps the menu as it was.
- Jellyfin's PlaybackInfo lists unreadable and unplayable versions too.
- If the app names no audio track and none is flagged default, Polyfin checks the first track against the app's profile. An undecodable track is converted, and drops "(direct play)".
  - Jellyfin 12.4 checks no audio then, and plays the file as it is ([`StreamBuilder.cs`, lines 675 to 707](https://github.com/jellyfin/jellyfin/blob/v12.4/MediaBrowser.Model/Dlna/StreamBuilder.cs#L675-L707) and [1362 to 1372](https://github.com/jellyfin/jellyfin/blob/v12.4/MediaBrowser.Model/Dlna/StreamBuilder.cs#L1362-L1372)).
  - jellyfin-web never hits this on Jellyfin, which always lists tracks. An unanalyzed Polyfin version lists none, so jellyfin-web names no track, and browsers played AC-3, E-AC-3 or DTS silently. Channels too.
- Video without audio is logged at Info once per version as "A version has no audio track", with the number of tracks found.

API details: [Version picking in PlaybackInfo for apps](jellyfin-api.md#version-picking-in-playbackinfo-for-apps).

## Who is sent to the source

Direct play sends the app to the source's own address. That address can hold what the source was set up with: the key of an addon, or the name and password of an IPTV account. So by default Polyfin sends an app there only when its user owns the source, and relays the version to everyone else. A setting chooses who is sent:

| The version comes from | Owners only (default) | Everyone | No one |
|---|---|---|---|
| An IPTV source, the server's or a user's own | Never. Polyfin builds these addresses from the account: channels, movies, episodes and past programmes are relayed, for administrators too | Every user, but for past programmes and the movies and episodes of an Xtream account with a connection limit, always relayed so that Polyfin counts their connections (see [Movies and series](iptv-movies-and-series.md#playback)) | Never |
| An addon of the server, or a `.strm` file of a local folder or network share | An administrator only. Other users get the version relayed | Every user | Never, administrators included |
| A user's own addon | That user | Every user | Never, that user included |

| Setting | Where | Default | What it does |
|---|---|---|---|
| **Send apps to the source** | **Settings › Playback** | Owners only | **Owners only**, **Everyone** or **No one**, as the table above shows. A server where it was a switch keeps its choice: on became **Everyone**, off **Owners only**. |
| **Allow redirects for Android TV and Moonfin** | **Settings › Playback** | Off | Apply **Send apps to the source** to HTTPS video range requests from these players. Other reasons to relay still apply. |

- **Owners only:** the default. An addon's address is told only to the users who set it up, and an IPTV account's to no one.
- **Everyone:** sends every app to the source it can reach, whoever the user and whatever the source, IPTV included. It saves the server's bandwidth, but users who play from a source see its address, with any key, account name or password in it.
- **No one:** relays every play through the server, administrators' and addon owners' included. A provider account that may only be used from one address then sees only the server's, for every play: analysis, conversions and direct play alike. The cost is the server's bandwidth for every direct play, which no longer skips the server.
- **What relaying costs:** the stream passes through the server, which downloads it from the source and uploads it to the app. Each of those plays uses the server's bandwidth while it lasts (see [Bandwidth](administration.md#bandwidth)).
- **What plays the same:** a relayed file seeks and resumes as before, by byte ranges, read through the source cache once the version is analyzed (see [Reading the sources](reading-the-sources.md)). A relayed HLS stream has each address it names replaced by Polyfin's (see [Streams that are HLS playlists](#streams-that-are-hls-playlists)). A relayed MPEG-TS channel is read from the channel's one connection, shared by everyone who watches it (see [How a channel plays](live-tv.md#how-a-channel-plays)).
- **What may not play:** a source that answers the users' addresses and refuses the server's no longer plays for them. Choose **Everyone**, or use a source that answers the server.
- **Playlists:** a playlist's lines are addresses too. For a user who is not sent to the source, administrators included with **No one**, a version that is an HLS playlist is relayed only with its lines replaced: it cannot be downloaded, and is refused until its first analysis, which a play makes. A DASH manifest is not passed on as it is: it plays converted.
- **At each request:** the rule is read when the stream is asked for, not when its address is given. Changing the choice, or taking an administrator's rights away, applies to the addresses apps already hold.
- **Not concerned:** DLNA devices, Silo apps and guests of shared links always play through Polyfin, whatever the choice. Local files, network shares and torrents are never sent anywhere. A `.strm` file is the exception: it names a remote address, which counts as a server addon's link (see [.strm files](local-folders.md#strm-files)).
- **Players that refuse a change of protocol:** some players never follow a redirect from `http` to `https`: Findroid's, and those on Android's default HTTP stack or the JDK's (their requests' User-Agent starts with `Dalvik/` or `Java/`). When such a player reaches Polyfin over `http`, an `https` source is relayed to it even for a user who is sent to the source. An HTTPS connection to Polyfin avoids this particular restriction.
- **Android TV and Moonfin** use byte ranges when starting, seeking or resuming an HTTPS video. By default Polyfin relays those requests even for a user allowed to reach the source. If the source sends the whole file, Polyfin can still return the requested bytes for a single range of a file with a known length.
- To save server upload bandwidth when your sources support ranges, turn on **Allow redirects for Android TV and Moonfin** in **Settings › Playback**. **Send apps to the source** then applies to those requests too. With **Owners only**, a viewer using a shared addon still goes through Polyfin unless they are an administrator. With **No one**, the switch has no effect. If a seek or resume starts the video over, turn the switch off and try again.
- **Players that send their token in a header:** a player whose request carries a token in a header (`Authorization`, or the legacy `X-Emby-Authorization`, `X-Emby-Token` and `X-MediaBrowser-Token`, whether or not legacy authorization has Polyfin read them) is relayed, even for a user who is sent to the source, as it might send that header on to the source's host. Odin is the exception, known by the app its device signed in with, whichever of those headers carries its token: it sends no header on to another host when it follows a redirect (checked with Odin 1.0.0 on an iPhone), so the choice above applies to it.
- **Players with their token in the address:** a player sent to the source from an address holding its token (`ApiKey` or `api_key`, as players and tools that build the address themselves send it) goes there through a short-lived address of Polyfin's, which holds nothing of the request's: a player that sends the address it left as its Referer, as Go's HTTP client does, tells the source that address, never the token. The source's bytes still go straight to the player.
- **Browsers and streams not ready for the web:** a page served over HTTPS may not play an `http` address, and a page's script, such as the player of HLS in jellyfin-web, reads another site's files only with its consent, which many hosts do not give. A stream its addon marks `notWebReady` is so relayed, even for a user who is sent to the source, when it is an `http` address asked by a browser with Fetch metadata (`Sec-Fetch-Dest` or `Sec-Fetch-Mode`), which every current browser sends to a server reached over HTTPS, or by the web player over HTTPS, and when a page's script reads it (`Sec-Fetch-Mode: cors`). A channel's playlist so relayed names its files at Polyfin's addresses. A `<video>` element plays an `https` file from its source, as players do, and players outside a browser are bound by neither rule. A container a browser cannot play is not the reason: Polyfin's analysis finds it, and the browser then gets the version repackaged or converted, which Polyfin reads itself.

API details: [Direct play redirects for apps](jellyfin-api.md#direct-play-redirects-for-apps).

## Chapters

Analysis also reads chapters, which apps show and let you skip through. Apps get the chapters of the version opened or played; an unplayed version has none yet.

- Chapters named intro, recap, preview or credits also give skip buttons (see [Segments of each version](skip-segments.md#segments-of-each-version)).
- Chapter images are off unless you turn them on (see [Scrubbing thumbnails and chapter images](scrubbing-thumbnails.md)).
- Chapters are always sent; they come with the first-play analysis, so never delay playback.

## Watching together

Watch together (SyncPlay in Jellyfin), the web player first, plays titles in step across devices and users. Each person joins from their own device: nobody can add someone else to a group, but the web player can invite them.

1. One person opens the SyncPlay menu, the people icon at the top of the web player, and chooses "Create a new group".
2. The others open the same menu on their own device and join that group, named after the person who created it.
3. Whoever then plays a title starts it for everyone. Pause, Play and seeking also act for the whole group.

**From a title's page:** "Watch together" in the ⋮ menu of a movie or an episode does the first step with that title.

- It creates a group, or uses the one the device is already in, and opens the title paused at its start.
- It then lists the people you can invite. Tick some and choose "Invite", or choose "Skip": a message then says how the others join, as it does when nobody can be invited. Once they are in, press Play: it starts for everyone at once.
- Choosing "Watch together" again while the group plays that title opens the list again.
- It shows to users whose **Watch together** access is Create and join (see [Watch together](user-limits.md#watch-together)), in a web player that offers SyncPlay.
- A message says why it can't start: SyncPlay turned off for the user, an access that only joins groups, a title with no source yet, or a group where someone can't play the title.

**Invitations:**

- The list shows the people who could join now: another user with the web player open, whose **Watch together** access is Create and join or Join only, inside their **Allowed hours**, who can play the title, and not in the group yet. Disabled and ended accounts, and accounts not shown on the sign-in screen, are left out. Nobody is told why someone is missing.
- Who can play the title follows their parental control, blocked genres and addons, as joining does. A library hidden from someone's **Visible libraries** leaves them in the list: its titles stay reachable (see [Visible libraries](user-limits.md#visible-libraries)).
- An invitation shows a prompt in the invitee's web player, on every device where it is open: who invites, and the title. Other Jellyfin apps get nothing.
- "Join" joins the group, as joining from the SyncPlay menu does: the title opens paused, until the host presses Play. "Not now" declines.
- Joining or declining on one device closes the prompt on the invitee's other devices.
- An invitation lasts 5 minutes, or until the group ends. A person can be invited once a minute.
- The group stays listed in everyone's SyncPlay menu, so the others can still join from there.

API details: [Watch together invitations for apps](jellyfin-api.md#watch-together-invitations-for-apps).

How groups behave:

- Any member can set what plays (up to 5,000 entries), play, pause and seek.
- Groups start and resume on Polyfin's clock, slightly ahead so every app is ready.
- Groups wait up to 30 seconds for loading or buffering apps.
- Every user may create and join groups, but only users who can see everything a group plays can join it. The SyncPlay menu lists a group to users who can see what it plays: the title playing and the titles queued after it, of which the first 50 are checked. Nothing hidden from a member is queued.
- A user keeps up to 3 groups they created. Creating another ends the oldest one that only their own devices are in. When other people are in all three, the new group is refused until one of them ends.
- A session leaves when its app disconnects or is signed out (by the app, a password change, or an administrator).
- A group ends once everyone has left it, and when Polyfin restarts. A group where no app has its live connection open ends after 5 minutes. A new watch together then starts with a new group.
- Apps need Jellyfin's live connection (WebSocket) open.
- Some Jellyfin apps don't support SyncPlay, so they can neither create nor join a group. The web player does, and so do the Jellyfin apps that show it, on computers and phones.

**Compared with Jellyfin**

- Like Jellyfin, Polyfin keeps the groups in memory.
- Jellyfin has no "Watch together" entry: its web player starts a group from the SyncPlay menu only.
- Jellyfin has no invitations: everyone finds the group in the SyncPlay menu.

<div class="moved-sections">

<a id="default-audio-and-subtitle-languages"></a>*Default audio and subtitle languages* moved to [Audio and subtitle tracks](audio-and-subtitle-tracks.md#default-audio-and-subtitle-languages).

<a id="regional-audio"></a>*Regional audio* moved to [Audio and subtitle tracks](audio-and-subtitle-tracks.md#regional-audio).

<a id="remembered-track-choices"></a>*Remembered track choices* moved to [Audio and subtitle tracks](audio-and-subtitle-tracks.md#remembered-track-choices).

<a id="carrying-a-play-on"></a>*Carrying a play on* moved to [Reading the sources](reading-the-sources.md#carrying-a-play-on).

<a id="keeping-the-files-read-across-restarts"></a>*Keeping the files read across restarts* moved to [Reading the sources](reading-the-sources.md#keeping-the-files-read-across-restarts).

<a id="preloading-the-next-episodes"></a>*Preloading the next episodes* moved to [Reading the sources](reading-the-sources.md#preloading-the-next-episodes).

<a id="sources-that-fail"></a>*Sources that fail* moved to [Reading the sources](reading-the-sources.md#sources-that-fail).

<a id="when-images-are-made"></a>*When images are made* moved to [Scrubbing thumbnails](scrubbing-thumbnails.md#when-images-are-made).

<a id="label-rules"></a>*Label rules* moved to [Versions](versions.md#label-rules).

<a id="live-videos"></a>*Live videos* moved to [Versions](versions.md#live-videos).

<a id="local-files-first-for-some-users"></a>*Local files first for some users* moved to [Versions](versions.md#local-files-first-for-some-users).

<a id="title-pages"></a>*Title pages* moved to [Versions](versions.md#title-pages).

<a id="version-names"></a>*Version names* moved to [Versions](versions.md#version-names).

<a id="version-order"></a>*Version order* moved to [Versions](versions.md#version-order).

<a id="versions-of-a-title"></a>*Versions of a title* moved to [Versions](versions.md#versions-of-a-title).

<a id="versions-of-another-title"></a>*Versions of another title* moved to [Versions](versions.md#versions-of-another-title).

<a id="which-streams-become-versions"></a>*Which streams become versions* moved to [Versions](versions.md#which-streams-become-versions).

</div>
