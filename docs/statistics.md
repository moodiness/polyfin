# Statistics

This page is for administrators, and for users curious about their own viewing and listening. Polyfin follows the playbacks Jellyfin apps report, and keeps a history of the videos played and of the songs listened to.

- **System › Statistics** sums the history for administrators.
- Each user sees their own figures under **My account › Statistics**.
- The same playbacks feed the playback events of [notifications](notifications.md#playbacks).

## Playback diagnostics

Open **My account › Statistics › Diagnostics** to check your own playback requests. Choose an app, refresh the list and open the affected title. **Report a problem** previews the technical details you can share with your administrator.

- **Copy the details** copies the preview. Nothing is sent automatically.
- It includes the release number, playback method, outcome, attempts, source switch and measured times. A missing measurement appears as `null`.
- It omits names, identifiers, dates, devices, titles, file locations, source labels, links and raw error messages.

For all users, open **System › Statistics › Diagnostics** as an administrator. Choose the user and app, press **Refresh**, then open the request for the title at the time of the problem. **Failures** narrows the list to errors. A cancellation means the app closed the request. For a movie or episode, choose **Versions** to inspect the available streams as that user.

The view follows Jellyfin `PlaybackInfo` requests for videos, songs and Live TV. Apps sometimes ask for a title in advance. A request can end at preparation, and a failed start can be visible here even if it never reached ten seconds of playback. These requests add nothing to watch time or listen counts.

| What you see | How to read it |
|---|---|
| Source selected | Polyfin found a version the app can play. Open the row for the source, versions tried, delivery method and any conversion reasons. Selection includes the analysis time. Several versions can be analyzed at once. |
| Media request to first byte | How long Polyfin took to start sending the file or segment after the app requested it. This excludes the time the app waited before requesting media. |
| First media byte sent | Time from `PlaybackInfo` until Polyfin started writing the file or a media segment. A playlist or redirect alone leaves this blank. |
| First app report | The app sent a start or progress report. This can arrive before Polyfin sends media, or without it if the app reads the source directly. Only the player knows when the first picture appeared. |
| Changed source | The server observed a switch to another version during playback when processing an app report. |
| Failed | Preparation failed, a stream broke or the app reported a failed stop. Open the row for a suggested check. |

The median, P95 and P99 use only the samples recorded for each step. Title and access checks, source discovery, selection and analysis each show the duration of that step for requests that reached source selection. Selection includes analysis. **Media request to first byte** starts at the media request. The other milestones start at `PlaybackInfo`. P95 means 95% of the samples took at most that long. With few samples P99 can be the slowest one.

The view covers up to 512 requests across all users in the last 24 hours. It lives in server memory and clears on restart. Turning off **Keep a playback history** stops recording and hides the view's data. Pre-rolls, theme songs and audiobooks are excluded.

If you enable [Source reliability](versions.md#source-reliability), Polyfin also uses these requests to rank sources for each user. The optional observations share the same memory limit and lifetime. Turning off playback history stops both recording and ranking by reliability.

### Recent playback changes

When failures become more frequent or starts slow down, choose **Compare requests** to see the five most recent qualifying requests and the previous five. Open any row for its details. The comparison uses the current user and app filters. Choose **Refresh** to check again after a change.

Each comparison uses one account and one named app, in preparation order. Even in the server view, two people using the same app have separate samples. Administrators see the account name on each warning. It skips cancellations, titles awaiting release and requests with no failure, media transfer or app report. Each comparison needs ten observations.

- **Failures** appears when at least three of the latest five requests failed and there were at least two more failures than in the previous five. If a single error accounts for more than half of the recent failures, the view suggests a check for that error.
- **Source selected** and **Media request to first byte** appear when the median at least doubles and rises by at least one second. Each step uses its own measurements from requests with the same delivery method and no recorded failure. For example, an app that reads the source directly can contribute to preparation times without providing a media wait time.

For slower preparation, compare title and access checks, source discovery and selection. If media delivery slowed down, check the source and, for converted streams, transcoder load. A longer wait before the app asks for media can raise **First media byte sent** without raising **Media request to first byte**.

The view shows the most recent warning for each measure. Choose an app to check it separately. The comparisons run in your browser when you view the data. They add no stored history and send no notifications.

## Playbacks

Apps report a playback when it starts, as it goes on, and when it stops. The web player reports every ten seconds or so as it goes on, with whether it is paused.

Polyfin turns these reports into playbacks, one per title and device:

| A playback | When |
|---|---|
| Starts | With its first report. |
| Pauses and resumes | As the reports say. |
| Stops | With the stop report, or when the device reports another title. |
| Stops, for an app that closes without a stop report | Five minutes after its last report, ended at that report, as Jellyfin does. |

The time played counts only while the playback is not paused. Between two reports, at most two minutes count, so that an app put to sleep while playing does not count the hours it slept.

A playback keeps how it reached its app:

| How it plays | What it means |
|---|---|
| **Direct play** | The app reads the file as it is. |
| **Remux** | Polyfin repackages it without converting anything. |
| **Video conversion** | Polyfin converts the video, and the audio too when the app needs it. |
| **Audio conversion** | Polyfin converts only the audio. The video is sent as it is. |

- Apps report Polyfin's streams as converted even when Polyfin only repackages them. While the stream runs, Polyfin tells the two apart from what it actually does, and what a conversion converts.
- A playback that was converted for a while counts as converted, with what was converted at any time.
- DLNA devices and Stremio apps report nothing: their playbacks keep how Polyfin serves them.
- Playbacks kept before Polyfin told the video and the audio apart stay **Conversion**, with no detail.

The history keeps movies, episodes, home videos, Live TV channels, recordings and Replay programmes as playbacks, and songs as listens (see [Listens](#listens)). Audiobooks are not kept: they only send [notifications](notifications.md#playbacks).

## The history

Each video that played for at least 10 seconds is kept once it stops, with:

- the user;
- the item, and what it was called then: its name, plus its series, season and episode numbers for an episode;
- for a channel, a Replay programme or a recording, its channel;
- the app and the device;
- when it started and ended, how long it played, its last position, and how it reached the app: for a conversion, whether the video and whether the audio were converted;
- the bytes Polyfin sent the app for it (see [Bandwidth](administration.md#bandwidth)).

The bytes sent count from the end of the device's previous playback. So what the app read before it reported the start, its first range requests or segments, counts with it.

- A playback the app read from the source itself, without Polyfin, keeps no bytes sent.
- Neither do the playbacks kept before Polyfin counted them.

Playbacks under way when Polyfin stops are kept, ended at their last report. A deleted user's playbacks and listens are deleted with them.

| Setting | Where | Default | What it does |
|---|---|---|---|
| **Keep a playback history** | **Settings › Playback** | on | Turned off, no new playback nor listen is kept; those kept stay until they are too old. |
| **Days to keep playback history** | **Settings › Playback** | 365 | Playbacks and listens that started earlier are deleted, from 1 to 3650 days. |

The "Clean the playback history" task, under **System › Schedule**, deletes the old playbacks and listens when Polyfin starts, then every 24 hours.

<a id="listens"></a>

## Listens

A song counts as listened to by the rule of the scrobbles to Last.fm and ListenBrainz, whether or not the user connected either (see [What is sent and when](tracking.md#what-is-sent-and-when)):

- it played for half its length or for 4 minutes, whichever comes first;
- a song of 30 seconds or less never counts, and one whose length is unknown counts after 4 minutes;
- only the time the song played counts: not its pauses, nor a seek forward, and no more than the song moved between two reports;
- a song played again, or repeated, counts anew.

Each listen is kept once the song stops, with:

- the user;
- the song, its album and its artists, as they were called then;
- the app and the device;
- when it started and ended, and how long it played.

A song a guest plays through a share link is no listen, nor is a podcast's episode, which counts as before Polyfin 0.103.0 (see [Music playback](music.md#playback)). Listens start with Polyfin 0.103.0: the songs played before are not in the history.

Listens make the play count of songs in Jellyfin apps: a song's **PlayCount** counts its listens, its **LastPlayedDate** is when its latest listen started, and a listened song is **Played**. A song started and stopped at once no longer counts a play. This holds with **Keep a playback history** off too: the history then keeps nothing, and the play count still counts.

So the web player's rows of recently and frequently played music fill, from the songs played, latest first or most played first (see [Music playback](music.md#playback)).

**Bounded figures.** Each listen adds to sums kept by user and hour, and by user, month and song, album and artist. The figures of a period are read from the sums of the hours and months it holds whole, and from the listens of its edges only: a year or all the history reads sums, never every listen. A listen counts in the hour it started, which **When music plays** shows.

**Imports.** The server imports of Jellyfin, Emby and Plex bring no songs: these servers keep, per song, a play count and a date, not each listen with its time and length, and their songs have none of the identifiers titles are found by (see [What is imported](moving-to-polyfin.md#what-is-imported)).

## The Statistics page

**System › Statistics** shows the history for everyone or for one user, over **7 days**, **30 days**, a **Year** or **All** the history. **Videos** shows the playbacks, **Music** the listens.

With **Videos**:

| Part | What it shows |
|---|---|
| Totals | **Hours watched**, **Playbacks**, **Users**, the **Data sent** to the apps, and, for everyone, the **Data received** (see below). |
| **Hours watched per day** | Each day's column, split by user. For **All**, it becomes **Hours watched per month**, one column per month. |
| **Hours watched per user** | Each user's hours. |
| **Most played movies**, **Most played series**, **Most played channels** | Ten each, by hours watched. A channel counts its live playbacks and its Replay programmes. For everyone, click a title to list who played it and how many times; click again to close the list. The guests of share links show together as **Shared link**. |
| **Apps**, **Devices** | The apps and devices played on. |
| **How videos play** | The share of **Direct play**, **Remux** (repackaged), **Video conversion** and **Audio conversion**, and **Conversion** for the playbacks kept before Polyfin told them apart. |
| **Busiest hours** | The hours watched at each hour of the week, in the browser's time zone. Each playback is spread over the hours it lasted. |
| **Recent playbacks** | The history itself, with the data sent for each playback. A title opens its page in the web player, while the web player is served and you can still reach the title: a channel since removed, or a title out of your libraries, stays plain text. |

**Data received** is what the whole server read from its sources over the days of the period: addons' files and links, torrents, network shares and IPTV, through the source cache and the relays. What the source cache already held is read from it and does not count, so a title played again soon after can receive nothing.

- Polyfin adds what it received to the day's total every minute, and once more as it stops: stopping without a word loses a minute at most.
- The days are counted in UTC, and kept as long as the playbacks (**Days to keep playback history**). Nothing is counted while **Keep a playback history** is off, nor before this version.
- It is the server's, not a user's: with a user chosen, and under **My account**, it is not shown.

**Export CSV** downloads the playbacks and the listens of the period, for everyone or for the user chosen. A listen is of kind `song`, with its `album` and `artists`, the last two columns, and no position. A period without playbacks or listens shows only that it has none, and **Export CSV** is off when it has neither. It runs as one of the two downloads the server writes at once at most, one per user, with the data export (see [Exporting the data of a user](users.md#exporting-the-data-of-a-user)): another one fails until one ends.

With **Music**:

| Part | What it shows |
|---|---|
| Totals | **Hours listened**, **Listens**, and for everyone, **Users**. |
| **Hours listened per day** | Each day's column, split by user. For **All**, **Hours listened per month**. |
| **Hours listened per user** | Each user's hours and listens, for everyone. |
| **Most listened artists**, **Most listened albums**, **Most listened songs** | Ten each, by listens, then by time. A song with several artists counts for each of them. A song on no album counts for no album. |
| **When music plays** | The hours listened at each hour of the week, in the browser's time zone, each listen in the hour it started. |
| **Recent listens** | The listens themselves: the song, its artists and album, when, by whom, on what. A song opens its page in the web player, while you can still reach it. |

The same history feeds three [notifications](notifications.md):

- the [weekly summary](notifications.md#weekly-summary), once a week: the server's hours watched and its five most played movies and series, its music listened to and its five most listened artists and songs, or a user's own week;
- the [month in review](notifications.md#month-in-review): the same over a month;
- the [year in review](notifications.md#year-in-review): the same over a year, with ten of each, and the month with the most hours watched.

## My account

Each user, members too, sees the same figures for their own playbacks and listens under **My account › Statistics**, **Videos** and **Music**, without the user choice and the parts per user. It shows their recent playbacks and listens, and **Export CSV** downloads their own history. Their weekly summary, month and year in review tell their own music too.

<a id="compared-with-jellyfin"></a>

**Compared with Jellyfin**

- Jellyfin keeps no playback history of its own: a plugin adds one. Polyfin's is built in, and its API is Polyfin's admin API, not Jellyfin's.
- Jellyfin counts a song's play as it starts. Polyfin counts it once the song was listened to, as Last.fm does, so that skipped songs do not rise in the rows of frequently played music.

<a id="for-app-developers"></a>

API details: [Statistics and history routes](jellyfin-api.md#statistics-and-history-routes).
