# Music apps (Subsonic API)

This page is for administrators who let users play their music in music apps that speak the Subsonic API and its OpenSubsonic extensions. It covers turning them on, app passwords, what the apps list and play, and the limits that apply.

## Turning music apps on

1. Turn on **Allow music apps** in **Settings › Security**. It is off by default.
2. Turn on **Can use music apps** in the **Access** section of a user's page, or of their group's, under **Users**. It is off by default for every user, administrators included.

The user then opens **My account › Music apps**, chooses **Make a password** and names the device the app runs on. Polyfin shows, once:

| Field | What the app takes |
|---|---|
| **Server address** | The server's **Public address** (in **Settings › Notifications**) when it is set, else the address the admin app is open at. The app adds `/rest/` itself. |
| **User name** | The user's name |
| **Password** | The app password: 16 letters and digits in four groups of four, such as `k7m2 q9xa 3hfp w8c5`, shown this one time only. **Copy** copies it without the spaces. The app may take it with or without the spaces, in any letter case. |

The page lists the user's app passwords, with when each was made and last used, and **Revoke**. An administrator sees and revokes a user's app passwords in the **Music apps** section of the user's page, under **Users**. A user keeps 20 app passwords at most.

## App passwords

- **Never the account's password:** an app signs in with the user's name and an app password only. The account's password, its devices' tokens and API keys are refused.
- **Ways to sign in:** the password as it is (`p`, plain or `enc:` and hex), the token sign-in (`t`, the MD5 of the password and a salt `s` of 64 characters at most), or the password alone as `apiKey`. Polyfin finds `p` and `apiKey` by a hash of the password. For the token sign-in, it keeps each app password, encrypted with `POLYFIN_SECRET_KEY` when it is set, as its other stored keys (see [Stored keys and tokens](configuration.md#stored-keys-and-tokens) for setting the key), and takes the token of the password with or without its spaces, in lower or upper case.
- **Failures:** a wrong password counts as a failure of the app's client, as for IPTV links. A client past its failures is answered `429`, with error `40`, for a while; its valid app passwords still open.
- **Revoking:** a revoked password is refused at the app's next request, and Polyfin stops sending what it plays within 15 seconds: a song the app already received plays on. Turning **Can use music apps** off for a user, or disabling the user, deletes their app passwords. Turning **Allow music apps** off refuses every app password, without deleting them. In each case, Polyfin stops sending what the apps play within 15 seconds.
- **Activity:** making and revoking an app password are in the activity log, and so is each song an app plays, started and stopped, on the app password's name.

## What the apps list

- **Music folders:** one per music addon or local music folder of the user's libraries. Audiobooks and podcasts are left out.
- **Lists read what Polyfin holds:** artists, albums, songs, genres, random songs and album lists are read from the scans of the local music folders and from what Polyfin keeps of the music addons. No addon is asked while the app waits. A music addon lists only what Polyfin holds of it: the albums, artists and songs the users opened in their apps. Searches ask the music addons as the apps' searches do.
- **What the user may see:** parental control, blocked genres and hidden libraries apply as in their other apps. A song they may not see is not found.
- **Long lists:** an album list, random songs, songs by genre and searches are read two at a time for each user, the others waiting. A list merging two music folders, one narrowed by the user's parental control or blocked genres, and the albums listened to most or last are read from their start: past the 200,000th item, they answer empty.
- **Playlists:** a user's own playlists, those shared with them and public ones. Only their owner, or a user they are shared with to edit, changes a playlist; only its owner deletes it. An administrator lists another user's playlists by name.
- **Playlist covers:** a playlist's `coverArt` is its own identifier, and `getCoverArt` answers the image the user is shown of it, as in Jellyfin apps: its first albums' covers (see [Images of Polyfin's views](artwork-and-editing.md#images-of-polyfin-s-views)). A user under parental control or blocking genres gets the artwork of its first song that has some. A music folder's playlist shows its first song's.
- **Favorites and ratings:** stars are the user's favorites, and a rating of 1 to 5 stars is their rating of 2 to 10.
- **Play queue:** an app saves the user's play queue, with the song playing and where, for their other apps to take up.
- **Lengths:** a song's `duration` is the length its addon lists, or its scan finds. A song an addon lists without one gets it at its first play, from any app (see [Music playback](music.md#music-playback)).
- **Lyrics:** from the song's tags, or from LRCLIB as in the apps (see [Music](music.md)).

## How songs play

- **Through Polyfin:** an app is never sent to a source. A song plays as it is, with byte ranges, or converted to MP3, Opus, Ogg, AAC or FLAC when the app asks for another format, a lower bitrate or a start further on, or when the song is above the user's maximum bitrate. FLAC asked for under a bitrate, the user's maximum or the app's, is MP3.
- **Limits:** each stream counts as one playback among the user's playbacks at once, per app password. The user's allowed hours and **Can connect from outside the local network** apply.
- **Downloads:** a download is the file as it is, for a user with **Can download**.
- **Sessions:** what an app plays shows among the dashboard's sessions, under the app's name and the password's device, with the song's format and what it is converted to (see [Now playing](administration.md#now-playing)), and in the apps' now playing. The Subsonic API has no remote control: the dashboard shows no **Stop** or message for these apps.
- **Listens:** Polyfin counts a song as listened to by the same rule as in the other apps, from what it saw play. A song an app streams from its start counts as played to its end, unless the app streams or reports another song first: a song stopped early becomes a listen once its length has passed. An app's report of a song it played without Polyfin seeing it, from its cache or offline, counts once.

## API details

- The routes are `/rest/<method>` and `/rest/<method>.view`, by GET or by a POST form, answering XML, or JSON with `f=json`. Polyfin answers version 1.16.1 with `openSubsonic: true`.
- The extensions are `apiKeyAuthentication`, `formPost`, `songLyrics` and `transcodeOffset`. `getOpenSubsonicExtensions` answers without a sign-in.
- The methods: `ping`, `getLicense`, `getOpenSubsonicExtensions`, `tokenInfo`, `getUser`, `getMusicFolders`, `getIndexes`, `getArtists`, `getArtist`, `getAlbum`, `getSong`, `getMusicDirectory`, `getGenres`, `getAlbumList`, `getAlbumList2`, `getRandomSongs`, `getSongsByGenre`, `getStarred`, `getStarred2`, `getNowPlaying`, `search2`, `search3`, `getPlaylists`, `getPlaylist`, `createPlaylist`, `updatePlaylist`, `deletePlaylist`, `stream`, `download`, `getCoverArt`, `getLyrics`, `getLyricsBySongId`, `scrobble`, `star`, `unstar`, `setRating`, `getPlayQueue` and `savePlayQueue`.
- `getArtistInfo2`, `getAlbumInfo2`, `getTopSongs`, `getSimilarSongs2`, `getScanStatus`, `getInternetRadioStations`, `getPodcasts` and `getBookmarks` answer empty: Polyfin keeps none of these.
- Apps in a web page reach the API from any origin, as the Jellyfin API: they sign in with the parameters of each request, never with cookies.
- The admin API for app passwords: [App passwords in the admin API](jellyfin-api.md#app-passwords-in-the-admin-api).
