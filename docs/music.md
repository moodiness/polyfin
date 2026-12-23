# Music, audiobooks and podcasts

This page is for administrators who add music, from Eclipse music addons or from local music folders. It covers music libraries, local music files, lyrics, playback, the volume between songs, and what users under parental control see.

## Music addons

Eclipse music addons install like Stremio addons (see [Server addons](addons.md#server-addons)):

1. Open **Add a source**: under **Content › Sources** for the server, or under **My sources** for a user's own.
2. Choose the **Eclipse addon** tab.
3. Paste its manifest address, or its base address (`https://addon.example/{token}/`).

- Polyfin tells Stremio and Eclipse addons apart by their manifest.
- Eclipse addon addresses are redacted like manifest addresses (see [Manifest addresses](addons.md#manifest-addresses)).
- The sources list names their kind **Eclipse**, in its filter and on their badge. **System › Health** marks their row with the same badge, in the details of **Addons**.

Stremio addons that list songs are not music addons: their catalogs are video libraries, and their streams with sound only do not play (see [Stremio addons that list music](addons.md#stremio-addons-that-list-music)).

### Music addon settings

Change the settings an addon declares in **Addon settings**, on the addon's page under **Content › Sources** or **My sources**. They can be pickers, switches, texts and numbers.

- Each setting holds one value.
- A per-network setting keeps its Wi-Fi default.
- Settings travel as query parameters with every request to the addon, as Eclipse sends them (see [How Polyfin asks an addon](addons.md#how-polyfin-asks-an-addon)).

## Music libraries

Each catalog row of an addon is a library under **Content › Libraries**: songs, albums, artists or playlists.

| The addon's `contentType` | The library | Its tracks |
|---|---|---|
| Music | A Jellyfin music library | Songs |
| `audiobook` | A books library | Audiobooks, with the chapters their stream gives |
| Podcasts | A music library, as podcasts have no Jellyfin type | Songs |

A [local music folder](#music-folders) is a music library too. Each user can have the songs they play scrobbled to their own Last.fm or ListenBrainz account (see [Music: Last.fm and ListenBrainz](tracking.md#music-last-fm-and-listenbrainz)). The songs listened to are kept for the statistics (see [Listens](statistics.md#listens)).

### What a row lists

A row lists its own items. When an app asks for another kind, the library derives it:

- the albums and artists its songs name;
- or the songs of its albums, playlists or artists, reading at most 50 of their pages, 8 at a time.

An album or artist that a song only names is found again through the addon's search when opened. So addons without catalogs still serve search, and album, artist and playlist pages.

- **Artists found by name:** an artist a song or an album names opens the page of the first artist of that name the addon's search finds whose page the addon gives, among the first three of that name. Polyfin keeps which one. Addons also find accounts or channels named after an artist, whose page they can't give: those are passed over.
- **Pages that stop working:** when the addon no longer gives the page of the artist kept, the artist is looked for again by name, and the picture and genres that page gave are forgotten.
- **Without a page:** an artist with no page at the addon, such as a name of several artists credited together ("Velmor & Amber Club"), or an artist the addon lists but whose page it can't give, shows the songs and albums the search finds by that name. A page the addon couldn't give is asked for again after 10 minutes.
- **Albums:** an artist whose page at the addon lists no albums shows the albums its top songs name. The artist's details count the albums listed: the web player shows an artist's albums only when their details count some.

### In music apps

Jellyfin music apps list each music library on its own, as on a Jellyfin server with several music libraries: its albums, artists, songs, genres and playlists.

- **One library at a time:** apps that show the music library chosen in their settings show that row's music, or that folder's. Choose there which library to browse.
- **An addon without rows** has only its "My music" library, which starts empty for each user and fills with the songs they find with the app's search and play or mark favorite (see [My music](#my-music)). Until then, an app browsing it shows nothing.
- **Names:** every "My music" is named "My music" until it gets a name of its own under **Content › Libraries**, so that apps tell the addons' apart.
- **Genres:** a music library lists the genres its songs and albums are tagged with: a music folder's tags, and the genres an addon gives. Most addons give none, so their libraries list no genres.
- **Playlists:** your own playlists, those shared with you and public ones, and those of music folders (see [Your playlists](#your-playlists)).

### What Polyfin keeps

| Answer | Read again after |
|---|---|
| Catalog pages | **Refresh catalogs after (minutes)** |
| Album, artist and playlist pages | 6 hours |
| Searches | 10 minutes (kept, then dropped) |

- A page due to be read again is still served at once, for up to 24 more hours, while Polyfin asks the addon again in the background.
- At most 8 requests for pages go to one addon at a time.

### Artwork

Artwork comes from the addons: Polyfin relays the images they give. Where an addon gives none, an item borrows the artwork of its songs:

| Item | Without artwork from the addon, it shows |
|---|---|
| Song | Its album's artwork, as on Jellyfin: apps draw the album's image for a song without its own. None when the user may not see the album. |
| Album | The artwork of the first song listed with one that names it. Once opened, its page's own, else its page's first song's. |
| Artist | The artwork of the first song or album listed with one that names them. Once opened, their picture at the addon, else their page's first album's, else their first song's. |
| Playlist | An addon's playlist, once opened: its page's own, else its first song's. A user's own playlist, made in an app or imported: each user's own square image of its first albums' covers, as Jellyfin draws one (see [Images of Polyfin's views](artwork-and-editing.md#images-of-polyfin-s-views)). |

- **Kept:** lists show what an album, artist or playlist borrowed last, so that they show the same. Opening one borrows again from its page, so that it follows its songs when the addon changes their artwork.
- **Dead images:** artwork its host no longer has is not borrowed, and an album or artist that borrowed it borrows another song's at the next list. A song does not name a dead album image: apps show their placeholder.
- **Explicit songs and albums** lend no artwork. Users under parental control or blocking genres see only the artwork the addon gives each item, never borrowed artwork, as with generated images (see [Generated images](artwork-and-editing.md#generated-images)).
- **Music folders** borrow nothing: their albums, artists and playlists show the artwork their scans find (see [Albums and artists](#albums-and-artists)).
- **Shown as given:** an addon's image is shown as it is, even when it is no cover, such as the sound wave some archives draw for an upload without one.
- **Sizes:** apps get the addon's image at the size the addon links, or resized for a smaller size they ask for, at least that size (see [Cache](artwork-and-editing.md#cache)). Subsonic apps' `getCoverArt` with a `size` gets the image resized to fit that size, without it the image as it is. No app gets more pixels than the addon links: an addon that links covers of 800 by 800 pixels gives no larger ones, even where its image host keeps larger copies of the same picture. That is the addon's choice, to ask of its author. The same goes for a song's video still, often 400 by 225 pixels, which a player screen shows several times enlarged.
- **What apps ask for:** an app that asks for a size in points, not counting the screen's pixel density, gets that size, rounded up, and enlarges it on a sharp screen. Some apps ask for the image as it is and resize it themselves, and keep their own copy until their image cache is cleared.
- **None at all:** songs whose addon gives no artwork, on no album, show the app's placeholder. So do the albums, artists and playlists whose songs have none, such as the books of an audiobook addon that gives no covers.
- **No other source:** Polyfin looks music artwork up nowhere else. TMDB and TVDB hold no music.

### Searching music

A search asks every music addon of yours at once, with the words typed. It answers with what they found by the same times as a search of movies and shows (see [Searches](addons-and-libraries.md#searches)), but for the wait after the first addon in the order found something, 1 second instead of 0.3. It doesn't wait for the slowest of them:

| Step | Time |
|---|---|
| Every music addon has answered | At once |
| The first addon in the order found something, those before it having answered | Once the others answered, or 1 second after its answer at most |
| An addon earlier in the order hasn't answered, and a later one answered | 3 seconds after that answer, at most |
| Every addon before one that found nothing has answered | 1 second after that answer, at most, whatever is found meanwhile |
| No addon has answered | 10 seconds at most |

- **Later answers:** an addon's answer that comes later is kept for 10 minutes. The same search finds it at once the next time.
- **An addon that doesn't answer:** one that held a search for 3 or 10 seconds without answering, or didn't answer within 15 seconds, is left out of searches for 5 minutes, unless it answers meanwhile. **System › Health** names it, and the log too (see [Search catalog too slow](health.md#search-catalog-too-slow)). A search that ended at one of its 1 second waits leaves no addon out.
- **Why 1 second:** music addons take from half a second to two to search, and find different songs. With 0.3 seconds, the same search showed only the fastest addon's songs the first time, and every addon's songs the second time, once their answers were kept.
- **One letter:** a search of a single letter asks no music addon. Music folders still answer it. A single Chinese, Japanese or Korean character, often a whole word, is asked.
- **Searches given up:** a search the app no longer waits for, as when you type further, is stopped. A search Polyfin stopped waiting for at the times above goes on, and its answer is kept.
- **Order:** results are ranked by how they match the search, as titles are (see [Order of results](addons-and-libraries.md#order-of-results)). A song ranks by its title, its words counted across its artists and album too: "artist song" finds the song. An album or a playlist ranks by its title, with its artists or creator; an artist by name. Within a rank, the addons take turns in their order.
- **Artists and albums searched:** the songs, albums and playlists of the artist named by the search come right after those named as the search, before those whose name only starts with it: a search of an artist lists the artist's songs before uploads named after the artist. So do the songs of an album named as the search. An artist counts when their name is the search, or when several artists are named together, with "&", ",", "/", "x", "feat." or the like, and one of them, or a run of them, is the search: "Velmor & Amber Club" and "Amber Club feat. Velmor" for "velmor", "Velmor & Amber, Tide" for "velmor & amber". A longer name, such as "Velmor Quartet" or "Velmors", doesn't count. A band whose name holds such a word counts for each of its parts too: "Echo & the Waves" for "echo" and for "the waves", "Velmor & Friends" for "friends".
- **Songs left out:** a song that holds no word of the search in its title, artists or album is left out, once another song holds one. A word misspelt by a letter counts, so the songs an addon found by correcting the spelling stay (see [Order of results](addons-and-libraries.md#order-of-results)). A song whose title is written in another script than the search, such as Japanese for a search in Latin letters, stays: the addon may have found it under another name. So a search without letters, such as "1999", leaves no song with letters out. When no song holds a word of the search, the addons' songs all stay.
- **The web player** shows its search results once every search it sent has answered, the artists' first. A music addon that doesn't answer holds them 3 seconds at most when another music addon answers, 10 when none does, then not at all while it is left out.

### My music

Every music addon with a search also offers "My music", a catalog Polyfin makes. It is listed with the addon's rows under **Content › Libraries** and **My sources**. It is turned on, named and ordered like any library. Without a name of its own, apps show it as "My music" in the server's language, such as "Ma musique" in French.

Each user sees their own music of the addon in it:

- the songs they played, most recently played first, then the songs they marked favorite;
- then the albums, artists and playlists they marked favorite.

- **Other kinds:** asked for another kind, it lists the albums and artists its songs name (and its albums' artists). Or it lists the songs of its albums, playlists and artists, as a row does.
- **Limit:** each kind lists at most **Titles read per movie and series catalog**.
- **Search:** searching from it searches the addon, as in any music library.
- **No requests:** Polyfin never asks the addon for this catalog. It has no automatic image, since every user sees a different list.

When it is turned on:

- **An addon without rows**, as many music addons that only search, gets "My music" turned on as its library. Music apps that start from a library then find the addon. The message that confirms the addon was added says so.
- **Empty at first:** it starts empty for every user. A user's songs show up once they found them with search, and played them or marked them favorite.
- **An addon with rows** keeps them as its libraries, with "My music" offered but off.
- **Library limit:** rows and "My music" are turned on this way only until the server has 20 libraries, as other addons' catalogs are (see [Server addons](addons.md#server-addons)).
- **Older addons:** addons added before "My music" existed keep their libraries. An administrator turns "My music" on under **Content › Libraries**, and users under **My sources**.

### Instant mixes

| Mix of | Holds |
|---|---|
| A song | That song, then its album's and its artist's other songs |
| An album | Its songs, and its artist's songs |
| An artist or a playlist | Their songs |

Every mix is shuffled.

**Compared with Jellyfin**

- Polyfin builds mixes from album and artist. Jellyfin's instant mixes pick songs that share genres, which addons rarely give.

### Your playlists

Users make playlists of songs in their music apps, from the songs of music addons and of music folders alike, and in Subsonic apps (see [Subsonic apps](subsonic-apps.md)).

- **Music playlists:** a playlist whose first entry is a song is a music playlist, and so is a new one without entries. Music apps that list only music playlists, for their playlists or for "Add to playlist", list these. Playlists of movies and episodes, and the Watchlist, stay out (see [Playlists](watch-state.md#playlists)).
- **Your own:** music apps list them as the user's own playlists, and the playlists of music folders as the library's (see [Playlists](#playlists)).
- **Sharing:** a playlist is private, shared with chosen users to listen or to edit, or open to all, as any playlist (see [Playlists](watch-state.md#playlists)). Apps that offer it share with chosen users; Subsonic apps make a playlist public or private. A playlist is shared with users, not with groups.
- **Favorites:** a song marked favorite in a Jellyfin app is starred in Subsonic apps, and the other way round. Apps that list favorites by library find a music addon's in its "My music" (see [My music](#my-music)), and a music folder's in its library.

## Music folders

A folder or share added as holding **Music** is a music library of its own (see [Local folders](local-folders.md)). Its audio files are read with their tags, and grouped into albums and artists. The library answers as an Eclipse music addon's does:

- albums, artists and songs views;
- album and artist pages;
- search, lyrics, scrobbling, statistics and playback.

It differs from an addon's library in two ways:

- It is one row of albums, read from its scans, never kept as addon answers are.
- Its songs view lists every album's songs, not the first 50.

What a folder holds can change, to or from music. Nothing users did follows the change (see [Changing what a folder holds](local-folders.md#changing-what-a-folder-holds)).

```
/media/music/Tone Quartet/Sine Studies/01 First Light.flac
/media/music/Tone Quartet/Sine Studies/CD2/01 Second Wind.flac
/media/music/Tone Quartet/Sine Studies/cover.jpg
```

### Files and tags

A scan lists these files:

| Kind | Extensions |
|---|---|
| Audio | `.mp3`, `.flac`, `.m4a`, `.m4b`, `.alac`, `.aac`, `.ogg`, `.oga`, `.opus`, `.wav`, `.aif`, `.aiff`, `.wma`, `.ape`, `.wv`, `.dsf` |
| Lyrics | `.lrc` |
| Playlists | `.m3u`, `.m3u8` |
| Artwork | Images beside the audio files |

- Hidden folders are left out.
- A music folder's subfolders named `Extras` or `Other` are read, as an album may bear such a name.

Each new or changed file is read with ffprobe. Polyfin keeps its title, artist, artists, album, album artist, and track and disc numbers. It also keeps its year (from its date), its genres (several separated by `;`), whether it is part of a compilation, its lyrics, its length, its audio, and whether it embeds a cover. Tags of MP3 (ID3), FLAC, Ogg and Opus (Vorbis comments), MP4 and M4A, WMA and WAV are read as ffprobe reads them.

A scan also keeps a file's gains, which even the volume between songs (see [Volume between songs](#volume-between-songs)):

- its `REPLAYGAIN_TRACK_GAIN` and `REPLAYGAIN_ALBUM_GAIN` tags, from ID3, Vorbis comments and MP4 alike, such as `-6.54 dB`;
- else Opus's `R128_TRACK_GAIN` and `R128_ALBUM_GAIN`, moved from EBU R128's -23 LUFS to the same -18 LUFS reference.

Files kept before Polyfin read gains have their tags read again once, at the next scan.

A file without some tags takes them from its path, as in `Artist/Album/01 Title.flac`:

- **Title:** its name without the number heading it, which is its track number. `1-07 Title` gives disc 1, track 7.
- **Album:** its folder's name. A folder named only after a disc, such as `CD2` or `Disc 2`, gives the disc number, and the folder above gives the album.
- **Artist:** the name of the folder above the album's.

A file whose tags and path give no title or no album is left out of the library, such as an untagged file at the folder's root. The folder's page lists it under **Tracks left out**, with why.

On a share, ffprobe and FFmpeg read each new or changed file through Polyfin, at most 16 MB of it per scan. That covers the tags, the stream headers and the embedded cover at its head, and the index at its end for MP4 files that keep it there. A file whose tags lie beyond is read by its path.

### Albums and artists

- **Albums:** tracks of the same album name and album artist, in any letter case, are one album. A track's album artist is its album artist tag. Otherwise it is "Various Artists" for a compilation (the compilation tag set to 1), else its artist tag as written.
- **A track's artists:** the names of its artists tag, a tag given several times as Vorbis comments allow. Otherwise they are the names of its artist tag, separated by `;`. `Ann; Ben` gives Ann and Ben, each with their page, and the song is listed under each. The artist tag is kept as written, for search.
- **An album's artists:** its album artist tag's, split the same way.
- **Track order:** disc, then track, then path.
- **Album details:** its title and artist are those of its first track. Its year is the latest of its tracks'. Its genres are all of theirs.
- **Artists:** albums group into artists by album artist. An artist's page lists their albums and songs, including songs on other artists' albums, at most 100.
- **Album artwork:** the cover embedded in its first track that embeds one. Otherwise, `cover`, `folder` or `front` (`.jpg`, `.jpeg`, `.png` or `.webp`, any letter case) beside its first track.
- **Artist pictures:** `artist`, `folder` or `photo` (`.jpg`, `.jpeg`, `.png` or `.webp`, any letter case) in their folder. That is the folder holding the folders of their albums, and of no album of another artist. Without one, it is the artwork of their first album. The artists views show it.
- **Search:** it finds songs by title, artist and album, albums by title and artist, and artists by name. Every word must be found, in any letter case.

The folder's figures count its tracks, albums and album artists. They also count its tracks with a gain (from their tags or measured), those measured, and the tracks left out.

### Playlists

The `.m3u` and `.m3u8` files of the folder are the playlists of its library. Its Playlists view lists them by name, with the user's own playlists.

- **Title:** its `#PLAYLIST:` line, else its file's name.
- **Lines:** they name tracks by paths relative to the playlist's folder, or absolute within the folder's path in the container, as paths or `file:` addresses. They may use slashes or backslashes, in any letter case. The playlist's songs are those, in order.
- **Windows paths:** a line may name its track by a Windows path, `D:\Music\…`, or a `file:///D:/Music/…` address, in any letter case.
- **Left out:** a line that names no track of the folder, or leads out of it. A playlist naming none is not listed.
- **Search** finds playlists by title.

### Rescans

- A rescan reads again the files new or changed by size and modification time, and forgets the files gone.
- It chooses again the artwork of the albums and artists whose first track or image changed.
- Lyrics files and playlists are read again when they change.
- Watching notices audio files, artwork, lyrics files and playlists, as it notices videos (see [Watching for changes](local-folders.md#watching-for-changes)).

The tracks a scan first finds count among the files added in the [weekly summary](notifications.md#weekly-summary), which names them by album.

<a id="limits"></a>

### Music folder limits

- **Playlists are read only:** apps cannot add songs to them, reorder or delete them. On a share, a playlist's absolute paths name nothing; relative paths do.
- **Artist names split at `;` only:** `A feat. B`, `A & B` or `A/B` is one artist, unless an artists tag names them. Without an album artist tag, an album's artist is the artist tag as written, one name.
- **Artists one by one:** apps list a song's artists one by one, as Jellyfin does, rather than its artist tag as written.
- **Artists views:** they list album artists. An artist credited only on songs is reached from those songs, and from search.
- **Lyrics files:** lyrics are read from `.lrc` files and tags, not from `.txt` files.

**Compared with Jellyfin**

- Polyfin groups albums by album artist and name, rather than by folder. Both read music folders with their tags, playlists and lyrics files.
- Polyfin splits artists at `;` only, and reads no `.txt` lyrics.

<a id="playlist-imports"></a>

## Playlist imports

Each user can bring their playlists from **My account › Playlists**: from a file, ListenBrainz, Last.fm or Spotify. Polyfin looks for each song of the playlist on this server, and the user checks what it found before the playlist is saved.

**Only songs the server holds are added:** a song is added when one of the server's music folders holds it, or one of its music addons finds it for the user. Polyfin never downloads a song, and a song it finds nowhere stays out of the playlist.

### Sources

| Source | What is imported | What it needs |
|---|---|---|
| A file | A CSV file (columns for the title and the artist, and optionally the album, the duration and the ISRC, in any order, separated by commas, semicolons or tabs) or an XSPF playlist, 8 MiB at most | Nothing |
| ListenBrainz | A user's public playlists and those ListenBrainz made for them, listed by user name, or one playlist by its link | Nothing. Private playlists cannot be read. |
| Last.fm | A user's loved tracks, or their top tracks of a period (all time, or the last 7 days to 12 months), 100 by default and 1,000 at most | The server's Last.fm API key (see [Last.fm](tracking.md#lastfm)) |
| Spotify | The user's own playlists, those they collaborate on, and their Liked Songs | The server's Spotify app, then each user connects their own Spotify account (see [Spotify](tracking.md#spotify)) |

- **Spotify:** its Web API gives the songs of a playlist only to its owner and its collaborators. Playlists the user only follows are not listed. **Connect Spotify** opens Spotify's sign-in, which sends the browser back to `/admin/me/account/spotify`; **Disconnect** forgets the connection.
- **Last.fm:** Polyfin asks Last.fm one request a second, with the server's API key. A playlist of 1,000 songs takes a few seconds to read.
- **CSV files:** a header row names the columns, in any order; without one, they are the title, the artist, the album, the duration and the ISRC. The separator is the one the header row is read with, else the one that cuts each of the first rows into as many cells, so a file of commas whose artists are joined by semicolons, quoted or not, is read right, and a file of semicolons whose artists are joined by commas too. Durations are in seconds, in minutes and seconds (`3:09`), or in milliseconds.
- **Limits:** a playlist holds 10,000 songs at most, and a user keeps 20 imports not saved at most.

### Matching

Polyfin reads the playlist and looks for its songs in the background, a music folder's songs first, then the music addons'. **My account › Playlists** shows how far it has gone; the user can leave the page meanwhile.

- **Matched:** the same ISRC, or the same title and artist and a length within 3 seconds. Letter case, accents, apostrophes, punctuation, "&", featured artists, and a remaster or the release named after a dash or in brackets ("- Remastered 2011", "(2017 Remaster)", "- From the Motion Picture …") do not count.
- **Likely:** a length within 10 seconds, no length, another version of the title (such as a live one or a radio edit), no artist with the same length, or a title of symbols only, such as an emoji, that the addon writes with other symbols, by the same artist, on the same album and as long. When two songs of the album fit, the user chooses.
- **Not found:** nothing close.

An entry keeps up to 5 candidates, a music folder's first.

The music addons are asked for an entry's first artist and its title. When they find nothing likely, Polyfin searches wider, one search after the other, until one finds a likely song:

1. the first artist and the title without what a dash or brackets add to it ("- Remastered 2011", "(Live)");
2. the first artist and the album, then the songs of that album, read from its page: a song named after its album, or titled with symbols, is seldom among the songs a search finds;
3. the title alone.

A song found so is matched or likely as above: the wider searches find more songs, never a looser match. Each search waits for its turn with the addon, as the first one does, and its answer is kept, so the songs of one album are read once for the whole playlist.

Songs of music folders read before playlist imports came have no ISRC until their file changes: they match by title, artist and length meanwhile.

### Checking and saving

**Check and save** opens the import's entries, by **Matched**, **Likely**, **Not found** and **Left out**:

- **Another song:** an entry with more candidates lets the user pick another one.
- **Find the song:** for an entry not found, or matched to the wrong song, the user searches the songs of the playlist's user, in the server's music folders and in their music addons, as their apps search music. The search starts with the entry's artist and title, which the user can change. **Choose** makes a song found the entry's song, as a song picked; it then shows among the entry's candidates, until another song found takes its place.
- **Leave out:** the entry stays out of the playlist. **Put back** takes it back.
- **Take back the match:** an entry whose song the user picked or found goes back to the one Polyfin found, or to none.

Choices are kept until the playlist is saved. **Save the playlist** names it and saves it with its matched and likely songs and those the user picked or found, in order. **Discard** forgets an import not saved.

An administrator can import a playlist for another user, under **Playlist of**: the playlist is saved as that user's, and the import shows on the administrator's list as theirs. A Spotify playlist imported so reads the administrator's Spotify account: only that administrator can have it follow Spotify or sync it.

### Following the source

A playlist from ListenBrainz, Last.fm or Spotify can follow its source, **Every day** or **Every week**, chosen when it is saved or later. **Sync now** syncs it at once, and **Stop following** stops.

- **New songs** of the source are added at the end of the playlist.
- **Songs gone** from the source are removed from it.
- **The user's changes stay:** songs they added to the playlist, removed from it, left out, picked or found stay as they left them.
- **Its result:** each followed playlist shows its last sync, how many songs it added and removed and how many were not found, its next sync, and what stopped the last one, such as a playlist gone from its source or a Spotify connection refused.

Deleting the playlist forgets its import (see [Deleting playlists](#deleting-playlists)). **Forget the source** keeps the playlist and forgets where it came from.

The [activity log](administration.md#activity-log) records the playlists imported, and for whom, the syncs that changed something or were asked, and the syncs that failed.

### Deleting playlists

**Your playlists**, under **My account › Playlists**, lists the playlists the user owns, made in their apps or imported, by name, with where an imported one came from. **Delete** deletes one once the user confirms it, in a dialog that names it:

- **Everywhere:** the playlist is gone from every app, for the users it is shared with too, as when an app deletes it. This cannot be undone.
- **Its import:** an imported playlist's import is forgotten, and the playlist no longer follows its source.
- **From the imports:** a saved import has **Delete** too. An administrator deletes there the playlists they imported for another user under **Playlist of**, and no other playlist of that user's.
- **The Watchlist:** it is not listed, as the user's lists fill it (see [The Watchlist playlist](tracking-imports.md#the-watchlist-playlist)).

<a id="playback"></a>

## Music playback

Polyfin decides how to play a track with the app's device profile, as Jellyfin decides for audio.

**The track's format:**

- It comes from the codec, container, sample rate and bit depth of the addon's stream reply.
- When the reply or the track listing gives only a known format (`flac`, `mp3`, `aac`, `m4a`, `opus`, `ogg` or `wav`), Polyfin takes the codec and container from it.
- The stream is analyzed, as an audio file, only when neither gives its codec and container, or when the track has no length (see below). Tracks listed with a `streamURL` play from it the same way.
- The reply does not give a lossless stream's bitrate. Polyfin takes it as the bitrate of its samples in stereo, so that a bitrate limit converts it.
- **Local songs** play from the folder or the share through Polyfin, as other local files do. Their format, codec, sample rate and bit depth come from the scan, so playback decides without probing them.

**The track's length:** apps show it to play the track, and its progress.

- It comes from the addon's listing (`duration`, in seconds, or `durationMs`), or from the scan for local songs.
- **Tracks listed without one:** some addons list tracks without a length. The first play of such a track analyzes its stream. When the app asks for the length to play it, as Jellyfin apps ask `PlaybackInfo` first, the play waits for the analysis 3 seconds at most, and the app gets the length. When the app asks for the track's bytes only, as through `/Audio/{id}/universal` or a Subsonic app's stream, which carry no length, the track starts at once and the analysis goes on while it plays. Polyfin keeps the length found on the track: lists, details and music apps show it from then on. An analysis that takes longer than the play waits goes on while the track plays, and its length shows from the next play. Until that first play, the track shows no length.
- **Playing ahead:** with **Prepare playback in advance** on, the next track is analyzed while the one before it plays, so that it starts at once, its length known.
- A live stream, such as a radio station, has no length, and shows none.
- A catalog refresh without a length keeps the measured length, even when playback and the refresh overlap. A length supplied by the addon takes precedence.

**How it plays:**

- **As it is:** through the same source and relay rules as videos (see [Playback](playback.md)). A track whose link expires before the track ends is always relayed, so that Polyfin can renew the link while it plays.
- **Converted:** with FFmpeg, to the codec, bitrate, sample rate and channels the app asks for. It is sent progressively or in 3-second HLS segments (see [Transcoding](transcoding.md)).
- **Channels of a converted track:** the app's are the most it gets. A track with fewer keeps its own, as in Jellyfin. So a stereo song stays stereo for an app that takes 5.1, even when its addon does not say how many channels it has.
- **Conversions at once:** the server converts four tracks per processor at once, eight at least, and a user's apps a quarter of them, four at least, whether Jellyfin apps, Subsonic apps or DLNA devices play them. Past either, a track converted progressively answers `503`, or a Subsonic error, without starting. A player that leaves a progressively converted track unread for 2 minutes has its conversion stopped.
- **HLS conversions:** a track's conversion into segments is its user's own: another user naming the same play session gets one of theirs. A user keeps 8 at most, within their share: past it, the one they asked for least recently stops. When their share is taken by tracks converted progressively, the segment answers `503`.
- **Playlists and manifests:** a track whose stream is an HLS playlist or a DASH manifest is read by FFmpeg through Polyfin, as a channel's is: each file it names is fetched with the stream's headers, within its source's address rules (see [What FFmpeg may open](playback.md#what-ffmpeg-may-open)).

**Links:**

- An expired link is asked for again a minute before it expires (`expiresAt`), or once it fails.
- A link given less than 15 seconds ago is used until it expires, so one play asks for it once.
- An app sent to the source goes there at once with a link the addon gave less than 15 seconds ago: Polyfin does not ask the link for its first byte before, as it does for other links, so the app does not wait for the source's first byte twice. A link the track is listed with (`streamURL`), which may be as old as its listing, is still asked first, and asked for again from the addon once it fails.
- Plays of the same track at the same time share one request.

**Tracks that cannot play:**

- A track whose addon gives no stream does not play. That is when the addon cannot be reached, answers an HTTP error other than `404`, or gives no stream address. Apps say the track cannot be played, as for a title none of whose versions plays.
- A `404` means the track no longer exists: it is not found.

**Next track:** with **Prepare playback in advance** on, Polyfin resolves the next track as a track starts. That is the next one in the queue the app reports, else the next one on the album (see [Playback](reading-the-sources.md#preparing-playback-in-advance)).

**User limits:** the user's conversion permission, bitrate limit and number of playbacks at once apply (see [Users](users.md)). Quality groups, which are about video heights, do not.

**Downloads:** tracks and audiobooks download with **Can download**, as Jellyfin's audio does, as the stream their addon gives. Apps that read `CanDownload` see it `true` for the tracks the user may download, and `false` without the permission:

- **Streams not known yet:** a listing never asks the addon for a track's stream. Until Polyfin knows it, from the track's details or a play, `CanDownload` follows the permission alone, and the download asks the addon for the stream.
- **Playlists and manifests:** a track whose stream is an HLS playlist or a DASH manifest is not one file. It does not download, and its `CanDownload` is `false` once its stream is known.
- **Playing from the file:** some music apps play songs from the file route rather than the stream route when they do not convert. It plays a song to every user who may play it, with **Can download** or not, as the stream route does. Saving it for offline listening in those apps also goes through it.

**Plays and resume points:**

- A song's plays are its listens: it counts one play, is played, and dated when it started, once it played for half its length or 4 minutes, as a scrobble (see [Listens](statistics.md#listens)). A song started and skipped counts none. Songs keep no resume points.
- A podcast's episode is no listen: it counts a play as it starts and is played past **Marked played after (%)**, as before Polyfin 0.103.0, and is not in the music statistics.
- Listings of songs sorted by **DatePlayed** or **PlayCount**, kept to the played ones, as the web player's rows of recently and frequently played music ask, list the songs the user played: latest first, or most played first. They read the user's plays in order, never the whole library, for a music library (the songs of its addon or music folder) or for every one. `TotalRecordCount` counts the songs listed and one more while more follow, and `X-Polyfin-Partial-Total` is then `true`: counting every song played would read them all.
- Listings of songs sorted by `DatePlayed` or `PlayCount` with `SortOrder=Descending` but not kept to the played ones, as the sections of recently and frequently played songs of music apps ask, list the songs the user played first, latest or most played first, then the other songs of the library, as Jellyfin does. The songs played are those of the library's addon or music folder, or of every music library, wherever they were played from: a search, an artist's page, an album or another row. Up to 200 of them come first.
- After the upgrade to Polyfin 0.103.0, the songs of the user data kept before are marked in the background, a batch at a time, and the log says "The songs of the user data kept before are marked" once they all are. A failure is logged once and tried again after a minute, then later each time, up to an hour apart. Until a user's are, their listings of played songs read the library, as before.
- Audiobooks keep their resume points, with Jellyfin's audiobook thresholds.
- The activity log records audio playback as Jellyfin does.

Eclipse's video renditions are not used: Jellyfin music apps cannot show a video for a song.

**Compared with Jellyfin**

- Songs have no resume points, as in Jellyfin.
- Jellyfin counts a song's play as it starts; Polyfin once it was listened to.
- After the songs played, an addon's library lists the songs of its rows, as it does in any listing: Jellyfin lists every song of a library.

API details: [Music playback](jellyfin-api.md#music-playback-for-apps).

## Lyrics

Addons give no lyrics. With **Song lyrics from LRCLIB** on, Polyfin finds them on [LRCLIB](https://lrclib.net), a free and open lyrics database, and apps show them:

- synced line by line when LRCLIB has them, so that apps follow the song;
- else as plain text.

| Setting | Where | Default | What it does |
|---|---|---|---|
| **Song lyrics from LRCLIB** | **Settings › Content › Music** | On | Looks songs up on LRCLIB, and gives apps their lyrics. Off, songs have no lyrics and LRCLIB is never asked. Lyrics found before are kept, and shown again once it is back on. |

Instrumentals, songs LRCLIB does not know, and audiobooks have no lyrics.

### Lyrics of local songs

A song of a [local music folder](#music-folders) has its own lyrics: those of the `.lrc` file of the same name beside it, else those of its lyrics tag.

- They are synced line by line when timed, plain otherwise.
- A lyrics file or tag over 1 MiB is not read. Lyrics are read up to 5,000 lines, 200 times for a line sung several times, and 1 MiB of text in all: the rest is left out. A long song has a few hundred lines.
- They come before LRCLIB's. Polyfin never looks up a song with lyrics of its own on LRCLIB.
- They are served with **Song lyrics from LRCLIB** off too.
- Lyrics an administrator chooses or uploads replace them, until deleted (see [Choosing lyrics](#choosing-lyrics)). The file and the tag are never changed.

Other local songs have LRCLIB's.

### How Polyfin asks LRCLIB

Polyfin looks a song up when an app prepares its play or starts playing it, when its details open, or when an app asks for its lyrics. It never looks up a whole album or list at once: listings only show what is already known.

- **What it sends:** the song's artist, title, album and length, and nothing else. Its requests name Polyfin, its version and its repository, as LRCLIB asks.
- **Albums:** LRCLIB finds a song on an album only under the album's exact name, and addons name albums their own way: a compilation, a single, or a video's views. A song LRCLIB does not know on its album is asked about again without it, by its artist, title and length.
- **Lengths:** LRCLIB matches lengths to within 2 seconds, so that the lyrics found are timed for the recording played, not a live one or an edit. A song whose length is unknown is not looked up until its length is known, as for songs some addons list without one, until their first play (see [Music playback](#music-playback)).
- **Once a song:** Polyfin keeps what LRCLIB answered, lyrics or not, in its database. A song LRCLIB did not know is asked about again after 30 days, as LRCLIB grows every day.
- **Failures:** a request that fails is not taken for "no lyrics", and the song is asked about again later. That is when LRCLIB cannot be reached, answers an error, or does not answer within 10 seconds. After a failure, Polyfin leaves LRCLIB alone for a minute, or as long as LRCLIB asks, an hour at most.
- **No waiting:** playback and listings never wait for LRCLIB. A song's details wait one second at most, and a request for its lyrics 5 seconds. A later answer serves the next request.
- **Pace:** at most 4 requests go to LRCLIB at a time.

Apps show their lyrics button once a song's lyrics are known. The web player takes it from the list the song was played from. A song looked up as it plays for the first time shows the button the next time it is played from a list, or at once on its own page.

Some music apps ask for a song's lyrics only when the song's playback information lists them, as Jellyfin lists a song's lyrics file. Polyfin lists a song's lyrics there once they are known. A song is looked up while its addon is asked for its stream: when LRCLIB answers first, the song shows its lyrics from its first play, otherwise from its next one. Playback never waits for LRCLIB.

### Choosing lyrics

When the lyrics found are another song's, or LRCLIB found none under the song's name, an administrator can choose others in the web player. **Song lyrics from LRCLIB** must be on:

1. In the song's menu, choose **Edit lyrics**. The song's lyrics, if any, show at the top.
2. Below them, choose the search button. Polyfin searches LRCLIB for the song's title, artist and album. It lists the results under the name LRCLIB: the lyrics of the songs whose length is closest first, synced before plain. Each result says whether it is synced, and its preview button shows all its lines.
3. Choose the download button of the lyrics you want. They are the song's lyrics at once, for every user, synced or plain as listed.

An administrator can also upload a lyrics file, whether **Song lyrics from LRCLIB** is on or not:

1. In the editor, choose the add button beside the search button.
2. Pick an `.lrc` or `.txt` file, and upload it.

Its lyrics are the song's at once, for every user.

- **How it is read:** as a local song's `.lrc` file (see [Lyrics of local songs](#lyrics-of-local-songs)). It is synced line by line when its lines start with a time, plain text otherwise. A `.txt` file is read the same way. The word timing of enhanced LRC is left out.
- **Refused files:** a file over 1 MiB, one that is not UTF-8 text, or one without a line of text. The song keeps its lyrics. 1 MiB holds any song's lyrics many times over.

What Polyfin keeps:

- **Chosen and uploaded lyrics:** they are kept in Polyfin's database, as those found are, and replace them. No automatic look-up replaces them later. Choosing or uploading other lyrics replaces them again.
- **Local songs:** they replace a local song's own lyrics too, from its `.lrc` file or lyrics tag.
- **Deleting:** the editor's delete button, once confirmed, removes the lyrics Polyfin keeps for the song: chosen, uploaded or found. The song then has none. The removal is kept as a choice too: no automatic look-up gives the song lyrics again, until lyrics are chosen or uploaded for it.
- **A local song's own lyrics:** they are never deleted. Its `.lrc` file and tag stay as they are, and its lyrics show again.

With **Song lyrics from LRCLIB** off:

- the search finds nothing, and LRCLIB is not asked;
- lyrics chosen are kept, and shown again once it is back on;
- lyrics uploaded are not LRCLIB's, so they show whatever the setting;
- the delete button removes either.

Other rules:

- Searches and choices are asked of LRCLIB as look-ups are. They name Polyfin in the same way, and count among its 4 requests at a time.
- While LRCLIB is left alone after a failure, or when it fails, the search finds nothing. Uploads never ask LRCLIB.
- Only administrators see **Edit lyrics**. Polyfin refuses others' searches, choices, uploads and removals.

**Compared with Jellyfin**

- Polyfin asks LRCLIB itself, without a plugin, and reads the `.lrc` files and lyrics tags of local music folders. Jellyfin reads lyrics from the `.lrc` and `.txt` files next to the songs, or downloads them with a lyrics plugin.
- Polyfin keeps chosen or uploaded lyrics in its database, and its delete button removes only those. Jellyfin saves them as a file next to the song, and its delete button deletes the song's lyrics files. Polyfin leaves the song's files as they are.
- Polyfin reads an uploaded `.txt` file as an `.lrc` file, synced when its lines start with a time. Jellyfin reads it as plain text.
- Lines are synced, not words: the word timing of enhanced LRC is left out.

API details: [Song lyrics](jellyfin-api.md#song-lyrics-for-apps).

## Volume between songs

Songs from different albums and addons are mastered at very different volumes. Polyfin tells apps how much to raise or lower each song and each album, as Jellyfin's `NormalizationGain` does. Apps that apply it, such as the web player, play them all at about the same volume.

The songs themselves are not changed: an app that ignores the gain plays them as before.

| Setting | Where | Default | What it does |
|---|---|---|---|
| **Even the volume between songs** | **Settings › Content › Music** | On | Gives apps the gains known. Off, apps get none and nothing is measured. |
| **Measure the loudness of songs without a gain** | **Settings › Content › Music** | Off | **Off**, **Local songs** or **Local and addon songs**: measures the songs that have no track gain, with FFmpeg's `ebur128` filter (EBU R128). |

**Gains:**

- They are relative to -18 LUFS, the reference of ReplayGain 2.0 and of Jellyfin's gains.
- Players of streaming services often bring songs to -14 LUFS, and lower loud songs only. So an app applying these gains plays a loud song about 4 dB quieter than such a player does. To play the songs as the addon gives them, leave **Measure the loudness of songs without a gain** off for addon songs, or turn off the app's normalization, such as the web player's Audio Normalization, in its playback settings.
- A song's gain is its ReplayGain track tag (see [Files and tags](#files-and-tags)), else its measured loudness.
- An album's gain is its album tag, when all its songs agree on one. Otherwise it is the loudness of all its songs together, each weighed by its length, once each one's is known.

**Measuring:**

- **Local songs** are measured in the background after a scan.
- **Addon songs:** they are measured after their first play, by reading their stream once more, through the same relay and link renewal as playback. A whole album or catalog is never measured ahead.
- **Once:** a song is measured once, its audio alone decoded. Its loudness is kept in the database with the song, as an analysis is. It is measured again only when a local file changes.
- **Pace:** two songs are measured at a time, over local and addon songs. FFmpeg runs at the lowest priority, as for the audio of local episodes (see [Skip buttons](skip-segments.md)).
- **Never measured:** songs longer than 15 minutes, podcasts' long episodes among them, songs whose length the addon does not give, and audiobooks.
- **Failures:** a song whose stream fails is tried again after a day, three times at most.
- **Silence:** a silent song has no gain.

## Health and parental control

Music addon requests count in **System › Health** like a Stremio addon's: last answer, failures and response time, with the same manifest check (see [Administration](administration.md)). What a failure says, and what to check when an addon refuses Polyfin's requests, is in [Addons that fail](addons.md#addons-that-fail).

- **Explicit music:** explicit songs and albums are hidden from users whose parental control sets a highest rating.
- **Unrated:** music has no rating. So all music is hidden from users who block unrated music, and audiobooks from users who block unrated books.
- **Other limits:** visible libraries and allowed hours apply as elsewhere.

API details: [Music libraries](jellyfin-api.md#music-libraries-for-apps).
