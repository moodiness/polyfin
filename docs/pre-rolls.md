# Pre-rolls

This page is for administrators. It covers pre-rolls: short videos you upload, which Jellyfin apps play before movies and episodes, the rules that choose them, and how users turn them off.

Polyfin answers a title's intros with the clips your rules choose. Open **Settings › Pre-rolls** to upload clips, write rules and test a play.

## Apps that play pre-rolls

An app plays pre-rolls when it asks for a title's intros before playing it. Nothing plays until you add a rule.

| App | Asks for intros | Before |
|---|---|---|
| Web player (jellyfin-web) | With **Cinema mode**, on by default, in the web player's **Settings › Playback** | Videos played from their start |
| Jellyfin for Android TV | With **Enable cinema mode**, "Play custom intros before movies", on by default, on the **Prerolls** page of its settings | Movies played from their start |
| Wholphin | With its **Cinema mode** setting | Titles played from their start |
| Swiftfin, Findroid, Streamyfin | Never | |

- **Resuming:** the web player and Wholphin resuming a title play no pre-roll.
- **Each clip:** the app plays it as a video of its own, then the title.

## Settings

| Setting | Where | Default | What it does |
|---|---|---|---|
| **Users may turn pre-rolls off** | **Settings › Pre-rolls** | On | Each user may turn pre-rolls off for themselves, under **My account › Pre-rolls** |

The clips, the rules and the test are on the same page. They save as they change, without the dock.

## Clips

**Upload a clip** sends a video, which shows its progress and can be stopped with **Cancel**. Polyfin reads it with ffprobe before keeping it.

| Bound | Value |
|---|---|
| Size | 500 MB a clip at most |
| Types | `.mp4`, `.m4v`, `.mkv`, `.mov`, `.webm`, `.ts`, `.m2ts`, `.avi`, `.mpg`, `.mpeg` |
| Clips | 200 at most |
| Name | 1 to 100 characters, the file's name by default |

- **Refused:** a file of another type, a larger one, or one ffprobe cannot read as a video. The reason shows under the button.
- **Where:** clips are kept in the `prerolls` folder of the data folder: `/data/prerolls` in the Docker image's volume.
- **The list:** each clip shows its length, its size and how many rules play it, with **Rename** and **Delete**.
- **Delete:** deletes the file too. The rules that played it play their other clips.
- **File missing:** a clip whose file is gone, as after a restore on another system. Rules skip it until you upload it again.

## Rules

Each play of a movie or an episode takes the clips of the first rule, in the list's order, whose conditions it meets. **Add a rule** opens the editor; the arrows move a rule up or down.

| Condition | Choices |
|---|---|
| **Plays before** | **Movies**, **Episodes**, or **Movies and episodes** |
| **Genres** | One a line; the title must have one of them. Empty for any. |
| **Content ratings** | One a line, as the title shows them, such as PG-13. Empty for any. |
| **Days** | **All year**, or **Some days of every year**, from one day to another, which may run over the new year |
| **For** | **Everyone**, or some users and groups |
| **Clips** | One or more of the clips |
| **Clips a play** | 1 to 3 |
| **Order** | **Shuffled**, or **In turn**, the next clips at each of a user's plays |
| **How often for a user** | **Every play**, or at most once every 1 to 8760 hours |

- **An episode:** its series' genres and content rating count.
- **The title:** Polyfin judges it from what it keeps, with no addon asked, so the clips come at once.
- **Waiting:** a rule that played for a user lately leaves their play to the next rule.
- **Days:** read in the server's time zone.
- **Off:** a rule turned off plays nothing and keeps its place.
- **Bounds:** 100 rules at most, names of 1 to 100 characters.

## Testing a play

**Test** tells what would play before a movie or an episode, for a user on a day. Pick the user and the day, then search the title.

- **The answer:** the title's kind, genres and rating as the rules see them, then the clips that would play, or that none would.
- **Each rule:** **Plays**, or why not: turned off, another kind of title, none of its genres or ratings, another day, another user, no clip with a file, waiting for this user until a time, or an earlier rule plays.
- **Nothing changes:** a test moves no clip in turn and starts no wait.
- **A user who turned pre-rolls off:** the test says so.

## Turning pre-rolls off

While **Users may turn pre-rolls off** is on, **My account › Pre-rolls** shows **Play pre-rolls**. Turned off, the user's movies and episodes start at once, in every app.

- **Turned on again:** when the setting is off, every user gets pre-rolls, whatever they chose.
- **Reset my preferences:** turns pre-rolls back on for the user.

## Plays of a clip

A clip plays as a video of its own, its file sent as it is or converted, as any file of the server.

- **No trace:** a clip's play keeps no watch state, no playback history, no statistics and no activity log entry.
- **Now playing:** the session shows the clip while it plays.
- **Nowhere else:** no library, search, latest additions, Continue Watching nor Next Up lists a clip.
- **Opening one:** any signed-in user opens a clip by its identifier. Only a title's intros and the admin app give it.

## Backups

Backups keep the rules, the clips' names and users' choices, not the clip files.

- **Copy the files:** back up the `prerolls` folder of the data folder with the database backups.
- **Restored without them:** each clip shows **File missing**. Upload it again, then pick it in its rules.

## Activity log

The activity log records, with the administrator's name, each clip added, renamed or deleted, each rule created, changed or deleted, and a new order of the rules.

**Compared with Jellyfin**

- Polyfin plays the clips you upload by rules. Jellyfin 12.4 answers intros with what its intro plugins give ([`UserLibraryController.cs`](https://github.com/jellyfin/jellyfin/blob/v12.4/Jellyfin.Api/Controllers/UserLibraryController.cs)).

API details: [Pre-rolls as intros for apps](jellyfin-api.md#pre-rolls-as-intros-for-apps).
