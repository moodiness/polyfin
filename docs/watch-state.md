# Watch state and preferences

This page is for users. It covers your watch state, Continue Watching, Next Up, and your preferred language and dub.

## Watch state

Polyfin keeps each user's played titles, resume points, favorites and ratings, across all their Jellyfin apps.

- Playback moves the resume point, and marks a title played near its end, with Jellyfin's thresholds (see [Played and resume thresholds](#played-and-resume-thresholds)).
- **Continue Watching** lists titles under way; **Next Up**, the next episode of each series watched (see [Continue Watching and Next Up](#continue-watching-and-next-up)).
- The **Upcoming** row lists coming episodes of every series watched or marked favorite. A library's Upcoming tab (in the web player, the tab of a TV library) also lists those of the library's first series, its first catalog page, up to 50, followed or not. It shows at once the series whose descriptions Polyfin keeps; the others are read in the background and show the next time the tab opens.
- Next Up and Upcoming look at every series watched, however many: an imported history can hold hundreds (see [Importing your watch history](tracking-imports.md#importing-your-watch-history)). Polyfin keeps each user's next and coming episodes of each series, and reads them as an app asks, without asking any addon (see [How Polyfin keeps Next Up](#how-polyfin-keeps-next-up)).
- Marking a series or season played marks its released episodes.
- Apps keeping Jellyfin's live connection (WebSocket) open hear of changes from the user's other apps at once.

Users can make playlists of movies, episodes and songs from their apps: private, shared with other users, or open to all (see [Playlists](#playlists)).

These actions take a title off the user's lists and change nothing else:

| Action | Takes off | Undone by |
|---|---|---|
| "Remove from Continue Watching" | A title, from Continue Watching | Playing it again, or an import with a resume point set after the removal |
| "Remove from Next Up" | A series, from Next Up | See [Continue Watching and Next Up](#continue-watching-and-next-up) |
| "Hide this title" | A movie, home video, series or folder of videos | "Show this title again" |

- A title removed from Continue Watching keeps its played state, plays and last played date. Tracking services are not told.
- Polyfin remembers the removal date for imports from tracking services and apps (see [How the history merges with Polyfin's](tracking-imports.md#how-the-history-merges-with-polyfin-s)).
- A hidden title leaves libraries, home rows (Latest, Continue Watching, Next Up, Upcoming), searches, similar titles, recommendations, person pages and collections. It stays in the Watchlist playlist, which leaves it out of what it lists.
- A hidden series hides its episodes; a hidden folder, its videos.
- A hidden title still opens and plays from a link, and its page still lists its seasons and episodes. Other users are not affected.

The web player has these actions in its ⋮ menus (see [Web player](web-client.md#dashboard-links-and-single-sign-on)). For other apps, use **My account** in the admin app:

| Section of **My account** | Lists | Button |
|---|---|---|
| **Continue Watching** | Each title | **Remove** |
| **Next Up** | Each episode | **Remove** |
| **Next Up**, below the episodes | Each series taken off | **Show again** |
| **Next Up**, below the series taken off, under **Dropped on a tracking service** | Each series dropped on a connected tracking service, once, with the services that list it and its latest drop date | None |
| **Hidden titles** | Each hidden title | **Show again** |

Other apps see the change at their next refresh.

### Continue Watching and Next Up

**Continue Watching** lists movies, episodes and videos stopped part way, last played first.

- By default a new resume point starts at 5% and the title counts as played at 90% (see [Played and resume thresholds](#played-and-resume-thresholds)).
- On a 45-minute episode, the first 2 minutes 15 seconds do not create a resume point. If you already stopped at 20 minutes, reopening the episode and pausing or stopping at 42 seconds keeps the 20-minute point. Watching to 5 minutes replaces it with 5 minutes.
- To clear the saved point immediately, use **Remove from Continue Watching**. The rule also protects a movie or episode when a player reports zero while changing versions.
- The resume point is the movie's or episode's, whatever version plays, a torrent's or another.

**Next Up** lists one episode per series watched, or two for a series being rewatched.

- A series counts as watched once any episode was played or started, even before the resume threshold.
- It shows the first released, unplayed episode after the furthest played, specials left out; else the first episode.
- An episode under way goes only to apps asking for one. The web player's home does not ask: the episode shows in Continue Watching instead.
- Series are ordered by when their furthest episode was played, latest first. Series with nothing played follow, latest started first.
- A series watched to its last episode out comes back once a new episode is out, placed at that episode's release, the latest one's when several came out. It shows while that release, or the user's latest play of the series, is within 60 days, or after the date the app sends (`nextUpDateCutoff`; in the web player, "Max days in 'Next Up'", a year by default).
- An episode counts as new only when it came out after the user's last play of the series and after the episodes played. Episodes released the same day, dated without a time, came out together: a season started on its release day stays in Next Up as any series under way.
- An app sending `disableFirstEpisode` gets no series with nothing played. A series one of whose episodes is played stays, its play dates known or not.
- **My account › Next Up** lists the first 100 episodes, and tells how many more the apps show.
- "Remove from Continue Watching" on an episode only clears its resume point. If it is next, it still shows in Next Up, web player included.

**A season listed as a separate series**

Next Up can recognize a season you watched under another series title. If you watched the first three episodes there, the original series can offer episode four.

- Polyfin compares the two season lists in order. Both must have the same number of consecutively numbered episodes, starting at one.
- Titles must match apart from case and punctuation. Each pair of air dates must fall within one calendar day of each other.
- A match needs at least two distinct, descriptive episode titles. Specials, missing dates, ambiguous matches and custom episode groups stay out of the comparison.
- Only episodes you marked played or watched count. Next Up stops at the first gap or saved position. If both entries suggest the same episode, the home row favors the one you started.

The played marks stay on the original entries. Continue Watching, rewatches, play counts and tracking services keep their own history.

The web player's Display settings page has two Next Up settings:

| Setting | Default | What it does |
|---|---|---|
| "Max days in 'Next Up'" | A year | The home leaves out series not watched for longer, and series back with a new episode out for longer. |
| "Enable Rewatching in Next Up" | Off | A series replayed from an earlier episode also shows the episode after the one played last, if that was played before. |

- A series finished and restarted from episode 1 shows episode 2.
- A series rewatched before its end shows twice: its next unplayed episode and the rewatch's next. Each is placed by when its previous episode was played.
- A rewatch episode under way is left out.
- The rewatching setting is saved per user in the browser only, as jellyfin-web does. The home and Next Up page send it; other apps may have their own.

**One row across apps**

In **My account › Next Up**, set **Combine Continue Watching and Next Up in all apps** to **On**. Keep Continue Watching visible, then refresh Home on each device. In the web player, leave both sections enabled in **Settings › Home**.

- Continue Watching puts your most recent viewing activity first. A paused title uses the last time you watched it. A suggested episode uses the time you watched the episode before it. If you finished episode 4 yesterday, episode 5 appears before a movie you paused last month.
- There is one card per series, even on a rewatch. If several episodes have saved positions, the most recent one represents the series. All positions remain available in **My account › Continue Watching**. A series page and a library page keep their own Next Up lists.
- Removing a suggestion takes the series off Next Up. Removing a title you started clears its saved position. The separate option to take the series off Next Up at the same time still applies. Use **My account › Next Up** to restore a removed series.

The **Server default** choice follows **Settings › General › Combine Continue Watching and Next Up by default**. This starts off. **On** and **Off** override the administrator’s choice for your account, including after a change to the default. Resetting your preferences restores **Server default**.

An app that arranges its own home screen can still show an empty Next Up heading, hide episodes with no saved position or omit Continue Watching entirely. If you prefer the app’s layout, set the all-apps choice to **Off**. This sends both lists separately again.

**One row in the web player only**

When the all-apps choice is off, **Combine the two rows in the web player only** keeps your previous web preference. With both sections enabled, the web player sorts saved positions and suggestions together by your latest viewing activity, just as it does when you combine them across apps. A rewatch and the next unplayed episode of the same series can both appear. Other apps still get separate lists.

To keep Continue Watching alone without suggestions, turn off combining across apps. In the web player, open **Settings › Home** and set the section showing **Next Up** (the sixth by default) to **None**.

- This is saved in the account, so it follows the user across browsers. Other apps have their own home settings.
- Rows the administrator placed **After Next Up** move up into its place (see [Home rows](home-rows.md#home-rows)).

**Remove from Next Up** (⋮ menu of a Next Up card in the web player) or **Remove** in **My account › Next Up** takes a series off Next Up. It covers whatever episode shows, and both entries of a rewatch. Every app's Next Up, DLNA's too, leaves the series out until:

- an episode is played after the removal: a play, a mark played dated after it, or an imported later play. jellyfin-web's ✓ dates the mark now; an undated mark dates only a never-played episode. An older imported play keeps it off;
- an episode comes out after the removal, its date known and passed; specials do not count;
- or the user picks **Show again** under **My account › Next Up**, which lists the series still off.

While it is off:

- Asked for that series alone, Next Up still answers, so its page's **Next Up** and playing it from its page work.
- Continue Watching and Upcoming do not change.
- Removing it again counts from the new removal.
- Tracking services are not told. Deleting the user deletes their removals.

A series dropped on a connected tracking service is left out too (see [Dropped series](tracking-imports.md#dropped-series)):

- of every app's Next Up, DLNA's too, of Upcoming, and of Continue Watching for its episodes;
- until no service lists it as dropped any more, or an episode is played after its latest drop date, in Polyfin or by an imported later play.

Asked for that series alone, Next Up still answers. Its played marks stay. **My account › Next Up** lists it under **Dropped on a tracking service**.

| Setting | Where | Default | What it does |
|---|---|---|---|
| **Remove from Continue Watching also takes the series off Next Up** | **My account › Next Up** | Off | "Remove from Continue Watching" on an episode, season or series also takes its series off Next Up. **Reset my preferences** turns it off. |

The web player's home keeps its rows for a minute.

- jellyfin-web 12.4 reuses the Continue Watching and Next Up lists for up to a minute after last asking, even across reloads.
- Polyfin's script makes these rows ask again at once when an item's played state or resume point changes, and on each refresh for a minute after.
- So a card marked played with its ✓ gives way to the next episode within seconds (see [Web player](web-client.md#dashboard-links-and-single-sign-on)).
- A change in another app does the same, without a reload, once the web player hears it on its live connection. Other apps show it at their next refresh.
- A card removed with "Remove from Continue Watching" or "Remove from Next Up" leaves the row at once and stays off.

**Compared with Jellyfin**

- Next Up follows Jellyfin 12.4. A series is watched once an episode has a date, played or only started ([NextUpService.cs](https://github.com/jellyfin/jellyfin/blob/v12.4/Jellyfin.Server.Implementations/Item/NextUpService.cs#L42-L70)). A series with nothing played comes last, from its first unplayed episode ([NextUpService.cs](https://github.com/jellyfin/jellyfin/blob/v12.4/Jellyfin.Server.Implementations/Item/NextUpService.cs#L204-L247), [TVSeriesManager.cs](https://github.com/jellyfin/jellyfin/blob/v12.4/Emby.Server.Implementations/TV/TVSeriesManager.cs#L145-L151)). An episode under way is left out when the app asks ([TVSeriesManager.cs](https://github.com/jellyfin/jellyfin/blob/v12.4/Emby.Server.Implementations/TV/TVSeriesManager.cs#L227-L237)).
- The web player keeps its rows for a minute on Jellyfin too: queries stay fresh a minute ([queryClient.ts](https://github.com/jellyfin/jellyfin-web/blob/v12.4/src/utils/query/queryClient.ts#L12-L50)), and server announcements do not reach them ([QueryClientEventHandler.tsx](https://github.com/jellyfin/jellyfin-web/blob/v12.4/src/components/QueryClientEventHandler.tsx#L20)). Reported upstream as jellyfin/jellyfin-web#8543. Asking again after a played change is Polyfin's own. On Jellyfin, a card marked played stays until the home redraws over a minute after last asking.
- "Enable Rewatching in Next Up" (`enableRewatching`) follows Jellyfin 12.4, off unless the app sends it ([TvShowsController.cs](https://github.com/jellyfin/jellyfin/blob/v12.4/Jellyfin.Api/Controllers/TvShowsController.cs#L90-L91)). The episode played last has the latest played date. The rewatch's next is the first played, released episode after it, specials left out ([NextUpService.cs](https://github.com/jellyfin/jellyfin/blob/v12.4/Jellyfin.Server.Implementations/Item/NextUpService.cs#L119-L156), [NextUpService.cs](https://github.com/jellyfin/jellyfin/blob/v12.4/Jellyfin.Server.Implementations/Item/NextUpService.cs#L249-L306)). It is left out when under way, dated with the previous play, and listed beside the next unplayed episode ([TVSeriesManager.cs](https://github.com/jellyfin/jellyfin/blob/v12.4/Emby.Server.Implementations/TV/TVSeriesManager.cs#L154-L176), [TVSeriesManager.cs](https://github.com/jellyfin/jellyfin/blob/v12.4/Emby.Server.Implementations/TV/TVSeriesManager.cs#L242-L248)). It applies to `seriesId` requests too, as in Jellyfin. DLNA's Next Up and next-episode preloading leave it off.
- Jellyfin 12.4 takes a series off Next Up only through its watch state: marked played, or every played or started episode marked unplayed ([TVSeriesManager.cs](https://github.com/jellyfin/jellyfin/blob/v12.4/Emby.Server.Implementations/TV/TVSeriesManager.cs#L71-L171), [NextUpService.cs](https://github.com/jellyfin/jellyfin/blob/v12.4/Jellyfin.Server.Implementations/Item/NextUpService.cs#L42-L70)). Remove from Next Up, its routes `DELETE` and `POST /Polyfin/UserItems/{itemId}/NextUp`, and its tie to Remove from Continue Watching are Polyfin's own.
- Jellyfin 12.4 has no tracking import and no dropped rule. Leaving series dropped on a tracking service out is Polyfin's own.
- Jellyfin 12.4 reads Next Up from its database at each request, for every series. A series watched to its end comes back when an episode is added, while it was watched within the app's date. Polyfin reads its addons' episodes in the background instead; the 60 days without a date are Polyfin's own.
- `disableFirstEpisode` is a parameter Jellyfin 12.4 no longer reads: it offers first episodes whatever the app sends ([TvShowsController.cs](https://github.com/jellyfin/jellyfin/blob/v12.4/Jellyfin.Api/Controllers/TvShowsController.cs#L75-L91)). Polyfin then leaves out the series with nothing played, as Jellyfin 10.8 did.

### How Polyfin keeps Next Up

For each series you watched or marked favorite, Polyfin keeps the next episode, the rewatch pick and the coming episodes. It also keeps a short identifier derived from each season's episode titles. When two identifiers match, Next Up checks the seasons against the descriptions already on the server. It only prepares full episode details for the requested page.

- **Updated when:** a play or a played mark is recorded, a series or season is marked played, a series is marked favorite, an import from a tracking service or app changes the watch state, the user opens a series' episodes, an administrator changes a series' episode order or dates, or an addon that describes titles is added, removed, turned on or off, reordered or set up again. Addons of streams or subtitles only change nothing here.
- **Episodes that come out:** an episode whose date Polyfin knows comes into Next Up at its date. Polyfin also reads again, in the background, the episodes of the series watched: every 12 hours for a series with an episode out in the last year or coming, weekly for the others, daily for a series no addon lists any more, which stays out of Next Up meanwhile. Each series comes due up to a tenth of that sooner, at random, so that the series worked out together are read again apart.
- **Pace:** these reads go 4 at a time to each addon's server, beside the server's other background requests, and wait while 12 descriptions were asked of the server in the last 5 seconds. If an addon times out, is unreachable or returns a server error, Polyfin keeps any episodes it already knows about and tries again after 10 minutes. If [background requests to that server are still paused](addons.md#how-polyfin-paces-addons), Polyfin waits. A title the addon reports as missing stays on the usual schedule.
- **Many changes at once:** after a large import, Next Up first shows the 64 series watched last. Series whose descriptions Polyfin never read are read in the background, and show within minutes.
- **Parental control and blocked genres** apply as Next Up answers: a series the user may no longer see shows no episode, and shows again once allowed.

**Upgrading:** at its first start after the update, and only then, Polyfin notes each user's series from their history, titles shown as series among their favorites included, then works them out: the 64 watched last at the user's first Next Up, the others in the background. Next Up may miss some series for the first minutes. The first start after restoring an older backup does the same.

### Track choices

**My account › Tracks and versions** shows how many series and movies have remembered audio and subtitle tracks. Next plays use them by default in every app (see [Remembered track choices](audio-and-subtitle-tracks.md#remembered-track-choices)).

- **Forget my track choices** forgets them all, after asking. Titles then play the tracks the user's language preferences choose.
- **Reset my preferences** forgets them too (see [Your own preferences](users.md#your-own-preferences)).

The same section lets you [remember the version you last chose](versions.md#remember-my-last-version) for a movie or episode and [prefer a release group across episodes](versions.md#prefer-the-same-release-group-across-episodes). Apps can also [read or change these choices](jellyfin-api.md#track-choices-for-apps).

### Played and resume thresholds

Two settings decide when a title counts as played and when a resume point is kept.

| Setting | Where | Default | What it does |
|---|---|---|---|
| **Marked played after (%)** | **Settings › Content** | 90 (from 50 to 100) | A position past this marks the title played. |
| **Resume point kept after (%)** | **Settings › Content** | 5 (from 0 to 50) | A position before this creates no resume point. Movies and episodes keep an existing one. |

- The resume threshold must be below the played one, or Polyfin refuses it.
- A title under 5 minutes is marked played once past the resume threshold, as in Jellyfin.
- When the app stops without giving a position, Polyfin uses its last progress report for that title. If the app started playback and never reported progress, the stop marks the title played and adds one play.
- If the first report after a server restart is a stop without a position, Polyfin keeps the saved resume point for a movie or episode. The play count stays the same and tracking services receive no completion. A new position from the player, including a rewind, follows the usual thresholds.
- A stop the app reports as failed changes nothing: the played mark, resume point and plays stay as they were, and tracking services hear nothing of it.

An episode stopped once its end credits begin is marked played, with no resume point, even under **Marked played after (%)**: the next episode shows in Next Up and this one leaves Continue Watching, and tracking services count the play. The credits are those [Skip intro and credits buttons](skip-segments.md) gives apps for the version played: from its chapters, the segment databases, or the episode's audio. Only credits starting in the second half of the episode and past **Resume point kept after (%)** count, so opening credits named as credits by mistake do not. Progress reports, and stops before the credits, follow the percentage rule as usual. With the skip buttons off, or no credits known, the percentage rule alone decides. Movies always follow the percentage rule, as many have scenes after their credits. Looking the credits up reads what Polyfin already stores; a segment database is asked again only when its stored answer has gone stale, as when an app asks for the segments.

**Compared with Jellyfin**

- These replace Jellyfin's `MaxResumePct` and `MinResumePct`, with the same defaults, 90 and 5.
- Jellyfin takes any values; Polyfin keeps them in the ranges above.
- Jellyfin marks a title played on any stop without a position. Polyfin uses the last reported progress when available and protects an existing movie or episode resume point if there is no matching playback session.
- A failed stop (`Failed` in `PlaybackStopInfo`) leaves the watch state alone in both.
- Jellyfin marks a title played only by the percentage. Polyfin also marks an episode played when it stops in its end credits (see above).

### Playlists

Users make playlists of movies, episodes and songs in their apps, with "Add to playlist", and change them there: rename, reorder, remove, delete. A playlist is private, shared with other users to view or to edit, or open to all with "Allow public access". Each user also has a [Watchlist playlist](tracking-imports.md#the-watchlist-playlist), which their lists fill.

- **A series added:** its aired episodes of regular seasons, in order. Specials and episodes not aired yet are left out.
- **A season added:** its aired episodes, in order.
- **Later episodes:** an episode that airs after its series or season was added is not added.
- **Other items:** a movie, an episode or a song is added itself, an album its songs.
- **Music playlists:** a playlist whose first entry is a song or an audiobook is a music playlist, and one with entries of videos a video playlist. A new playlist without entries counts as either, so that music and video apps list it to add to. Music apps that list only music playlists list them, to the users they are shared with too (see [Your playlists](music.md#your-playlists)). The Watchlist is a video playlist.
- **Sharing:** only its owner opens a playlist to all, shares it, or lets a user edit it. A user it is shared with to edit renames it, changes its entries and closes it, and keeps their own share, lowers it to viewing or gives it up; the others' shares stay as the owner made them.
- **Limits:** a playlist holds up to 10,000 entries and its name up to 500 characters, and a user owns up to 200 playlists besides their Watchlist. What would pass a limit is refused whole: nothing is added, and the app says the change failed. Remove entries, or delete a playlist, to make room.
- **Order:** apps listing a playlist get its order. Asked for a sort (`SortBy`), as for its items in a folder view, they get that sort, and **Shuffle** gets a random order, a new one each time.
- **Image:** each playlist gets a mosaic of its first entries, a series' poster standing for its episodes (see [Generated images](artwork-and-editing.md#generated-images)).
- **On your home screen:** mark a playlist ♥ (favorite) in any app to put it on the web player's home page, as a row of its own, when your administrator added a **My playlists** row (see [Playlist rows](home-rows.md#playlist-rows)). Your own playlists, those shared with you and public ones count. Remove the ♥ to take the row away.

## Metadata language

**Metadata language** is the language a user reads titles in: names, overviews and images, episodes' included.

| Setting | Where | Default | What it does |
|---|---|---|---|
| **Metadata language** | Under **My account › Languages**; for administrators, its own panel on the user's page under **Users** | **The server's** | **The server's** shows the addons' descriptions without a language. The other choices are the languages the addons were given (see [Languages](addons.md#languages)). |

- **Reset my preferences** puts back **The server's** (see [Your own preferences](users.md#your-own-preferences)).
- **No language yet:** while no addon of the server has a language, **My account** says titles are described in the server's. It tells a member that an administrator gives addons a language, and an administrator to give one a language on its page under **Content › Sources**, with **Open Sources**.
- Users under parental control or blocking genres get their language too.
- Genres, ratings, people, versions and subtitles are the same in every language. So parental control, blocked genres, hidden titles and smart lists judge every user alike.
- A title no addon describes in the language shows the server's description.
- When Polyfin speaks the language, its generated names follow it (see [Language of generated names](getting-started.md#language-of-generated-names)).
- An invite link's model user passes on their metadata language.
- A shared link's page shows the title's name, overview, poster and backdrop in the sharer's language (see [Share links](invite-and-share-links.md#share-links)).
- **Edit images** lists TMDB's images in the language first (see [Edit images](artwork-and-editing.md#edit-images)).

API details: [Metadata language](jellyfin-api.md#metadata-language-for-apps).

## Audio region

**Audio region** is the dub a user prefers when a language has regional dubs.

| Setting | Where | Default | What it does |
|---|---|---|---|
| **Audio region** | Under **My account › Languages**; for administrators, its own panel on the user's page under **Users** | **None** (no region) | **French (France)** or **French (Quebec)**, **Spanish (Spain)** or **Spanish (Latin America)**, **Portuguese (Brazil)** or **Portuguese (Portugal)**. |

- **Reset my preferences** puts back **None** (see [Your own preferences](users.md#your-own-preferences)).
- It refines the audio language, when that is the region's language. The audio language is the one chosen in the app, else the server's **Default audio language**.
- French with Quebec gets the Quebec dub first. English stays English, whatever the region.
- With no audio language of their own and no server default, the user gets the region's language.
- In that language, the region's track plays by default, then one of no known region, then another region's.
- With **Preferred audio language** in the version order, versions with that dub come first among those in the language.
- How Polyfin reads a track's or release's region: [Regional audio](audio-and-subtitle-tracks.md#regional-audio).
- An invite link's model user does not pass it on: it is the guest's own choice.

API details: [Audio region](jellyfin-api.md#audio-region-for-apps).
