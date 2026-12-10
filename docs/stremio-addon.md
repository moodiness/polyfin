# Stremio addon for apps

Stremio and Nuvio apps can browse and play what a user's Jellyfin apps show, through a private addon of each user's own. The app installs it by its address, which holds a link of the user's: it signs in no other way.

The addon lists and plays:

- the movies and series of the user's libraries, those of addons' catalogs as well as those of [local folders](local-folders.md), [network shares](network-shares.md) and [IPTV sources](iptv-movies-and-series.md);
- the videos of the user's [home videos](local-folders.md#home-videos) folders, as movies;
- the user's finished [recordings](recordings.md);
- the Live TV channels of the user's IPTV sources, as Stremio's `tv` type.

Every stream plays through Polyfin, whichever source or addon lists it: the app never gets an addon's address, a torrent's hash or the address of any other site. Music, the channels of addons' Live TV catalogs and the [channels of your titles](live-tv.md#channels-of-your-titles) are not part of it.

<a id="turning-it-on"></a>

## Turning it on

1. Turn on **Allow the Stremio addon for apps** in **Settings › Security**. It is off by default.
2. Turn on **Can use the Stremio addon** in the **Access** section of a user's page, or of their group's, under **Users**. It is off by default for every user, administrators included.

The user then opens **My account › Stremio apps**, chooses **Make a link** and names the device the app runs on. Polyfin shows the link's addresses once, with **Install in Stremio** and **Install in Nuvio** when the address is `https://`:

| Address | What it is |
|---|---|
| `/stremio/<link>/manifest.json` | The addon's address for Stremio apps. Paste it in the app's addon search. |
| `stremio://…/manifest.json` | The same address, which opens a Stremio app on the device and offers to install the addon |
| `/stremio/<link>/nuvio/manifest.json` | The addon's address for Nuvio apps: the same addon, without the catalogs of collections Nuvio apps cannot open (see [Collections](#collections)). Paste it in **Add addon** of Nuvio. |
| `nuvio://…/nuvio/manifest.json` | The same address, which opens a Nuvio app on the device and offers to install the addon |
| `/stremio/<link>/nuvio-collections.json` | The collections Nuvio apps import (see [Collections](#collections)) |

Install the Nuvio address in Nuvio apps. No trait of their requests tells every Nuvio app from Stremio apps: Nuvio's desktop and iOS apps and its web apps for smart TVs ask as other apps and browsers do. Nuvio Mobile on Android and Nuvio TV on Android TV name themselves, so the Stremio address leaves the catalogs of collections out for them too. A link's Nuvio address is its address with `nuvio/` before `manifest.json`. Nuvio apps keep each address they install apart: in one that has the Stremio address installed, remove that addon, then install the Nuvio address.

The address is at **Public address**, in **Settings › Notifications**, when it is set, else at the address the admin app is open at. The page lists the links, with when each was made and last used, and **Revoke**. An administrator sees and revokes a user's links in the **Stremio apps** section of the user's page, under **Users**.

In the app, the addon carries the server's name and Polyfin's logo.

## HTTPS

Stremio apps install an addon only from an `https://` address, unless the app runs on the machine Polyfin runs on, at `http://127.0.0.1`. An address such as `http://192.168.1.10:8096` is refused by the app, before it reaches Polyfin.

So that apps on other devices install the addon, Polyfin needs an `https://` address with a certificate the device trusts:

- **Polyfin's own HTTPS:** a certificate of your own or one from Let's Encrypt (see [HTTPS](https-and-networking.md#https)), then set **Public address** to `https://your-host`.
- **A reverse proxy** that serves HTTPS in front of Polyfin (see [Reverse proxy](reverse-proxy.md)), then set **Public address** to the proxy's `https://` address.

The addresses of the streams follow the address the app installed the addon from: an app that installed it over `https://` plays over `https://` too.

## What the addon lists

The addon has a catalog for each of the user's libraries of movies, of series or of home videos, and the catalogs of the metadata addons behind their libraries of collections (see [Collections](#collections)). The libraries' catalogs come in the order and under the names their Jellyfin apps show, without those the user left out of My Media, after the metadata addons' home catalogs. The search across the user's libraries follows (see [Search](#search)), then **Recordings** for a user with Live TV, and **Live TV** for a user with Live TV and an IPTV source's channels, then the metadata addons' other catalogs. These two names, and the addon's description, are in the user's language, as their libraries' types are (see [Language of generated names](getting-started.md#language-of-generated-names)). Stremio apps keep the manifest they installed: an app shows these names in another language once the addon is installed again. A library of music or of other videos, and one whose catalog lists movies and series together, has no catalog: Stremio apps have no page for it. Each catalog is paged as Stremio apps page, 100 titles at a time. A library of local folders, network shares or IPTV sources is searched by name; one of an addon's catalog is searched where the addon searches that catalog. A page holds its 100 titles unless the catalog ends there, whatever parental control, blocked genres and hidden titles leave out: Stremio apps take a shorter page as the catalog's end. For a page of an addon's catalog, this has a limit: see [What is read](#what-is-read).

- **The user's libraries only:** those of the sources the user uses, the server's addons only when the user uses them, and among them those **Visible libraries** shows. Another user's own sources, and the sources an administrator keeps from the user, are never listed, and their titles neither describe nor play.
- **Parental control and blocked genres** leave out of the catalogs, the descriptions and the streams what they leave out in Jellyfin apps, an addon's titles as Polyfin's own.
- **Hidden titles** leave the catalogs, and still open by their identifier, as in Jellyfin apps: from another addon's catalog, or from the app's history.
- **Channels:** those of the user's IPTV sources their **Live TV channels** shows, in the order of their apps, each with Polyfin's logo.
- **Recordings:** the finished recordings the user sees in Jellyfin apps, the latest first.

### Collections

A library of collections is a metadata addon's collection catalog, whose collections group the addon's catalogs and other collections, as Jellyfin apps show them as collections. For these libraries, the addon serves the metadata addon's catalogs and collections as that addon serves them, through Polyfin, so that an app shows them as it shows the metadata addon's own:

- **Which catalogs:** the collection catalogs of the user's libraries, and every catalog their collections, and the collections within them, use as sources. A catalog that only the collections of a library the user does not see use is left out, and so is one no collection uses, even with **Home** on: the addon lists what the user's libraries hold.
- **As declared:** with the metadata addon's types, names, order, home flags and extras, required or not, with their options, under identifiers of Polyfin's, as `polyfin.<addon>.<catalog>`, so that two addons' catalogs never meet.
- **Order:** the catalogs without a required extra first, then the user's other libraries, the search across them, **Recordings** and **Live TV**, then the other catalogs.
- **Titles:** a catalog of titles lists them through Polyfin, with its identifiers, images and streams, under the user's rules, as a collection that groups that catalog alone lists them in Jellyfin apps, narrowed to the genre the app chooses.
- **Collections:** a collection catalog lists the library's collections, those parental control and blocked genres hide left out, each marked as a collection, with the poster the metadata addon gives it, through Polyfin, none generated, all on its first page. Opened, a collection gives its name, description and Polyfin's images, and the collections protocol's fields as the metadata addon gives them: its sources, as the catalogs above, those of other addons left out; the collections within it the user may see, by Polyfin's identifiers; and how an app lays out and merges them (`layout`, `showAll`, `merge`, `shuffle`).

Stremio apps show on their board every catalog without a required extra, in the addon's order, and the others in Discover only; they do not read the home flag. The metadata addon gives a catalog whose **Home** is off a required genre, whose options start with `None`, which keeps it off the board, and one whose **Home** is on none. So the board shows the metadata addon's home rows first, as Stremio apps show them with that addon, then the user's libraries. A collection opens on a page with its name, description and images, and an empty list of streams: a collection has no stream.

A **Home** turned on or off in the metadata addon reaches Polyfin when it downloads the addon's manifest again: at the scheduled refresh of sources, or at once with **Refresh** on the addon's page (see [Addons](addons.md)). Stremio apps keep the manifest they installed: install the addon again in the app to see the change. An app that installed the addon before it served these catalogs shows a row of collections and catalogs by collection that list nothing until it is installed again.

Nuvio apps read no collection an addon serves. They show the collections their user made or imported, as rows of folders on their home screen, each folder showing addons' catalogs. The addon serves the user's libraries of collections for Nuvio to import, at the addon's address with `nuvio-collections.json` in place of `manifest.json`, as the metadata addon exports its own:

| Address | What it is |
|---|---|
| `/stremio/<link>/nuvio-collections.json` | A collection of each library of collections, whose folders are its collections, with the images the metadata addon gives them, through Polyfin, none generated. A folder shows the collection's catalogs, then those of the collections within it, as the catalogs above, of the addon at the address the import came from. |

- **Nuvio TV:** import the address in the collections' **Import Collections**, with **From URL**. The collections join those the app holds, replacing those imported from the server before.
- **Nuvio Mobile:** open the address in a browser, copy what it shows, and paste it in **Import Collections**. The import replaces every collection the app holds.

The folders show the catalogs of the addon installed from the same link, which must be installed in the app. What Nuvio imports is a copy: import it again once the libraries or their collections changed. Nuvio apps cannot open a collection: the Nuvio address leaves the collection catalogs out.

### Search

A search in Stremio and Nuvio apps finds, under the server's name, the movies and the series the user's Jellyfin apps find when they search movies or series: those of addons' catalogs, of the user's libraries and of the addons' searches, as the user may see them. A search lists 100 titles at most, and its catalogs show nowhere else. The catalogs of libraries that are searched keep their own search too.

### Identifiers and descriptions

A movie or series known by its IMDb identifier, as most addons name titles, or as a matched file or an IPTV title whose description gives one, is named by it, as Stremio apps name titles. Opened from another addon's catalog, such a title is described and shows Polyfin's streams beside the others, when the user's Jellyfin apps would find it by that identifier: when Polyfin lists it, or one of the user's addons describes it. An episode of such a series is named by the series' identifier, its season and its number, as `tt0000001:1:2`. Other titles, episodes, recordings and channels are named by Polyfin's identifiers, starting with `polyfin:`.

Descriptions are those Jellyfin apps get: the names, overviews, years, genres and ratings they show, and a series' seasons and episodes, an addon's title described by the user's addons as for its page in Jellyfin apps. Posters, backgrounds, logos and episode pictures are served by Polyfin, at addresses apps load without credentials, as Jellyfin apps load them.

### What is read

A library of an addon's catalog is read as its Jellyfin listing reads it, from the same catalog pages Polyfin keeps: a page asks the addon for no more catalog pages than that listing would, and for none that Polyfin keeps. The first page, which Stremio apps load for every catalog at each start, does not read the catalog on in the background, as a home row does not. Titles that parental control, blocked genres or hidden titles leave out are left out before the titles are counted, so a page starts where the app asks. A search reads the first page of the catalog's own search, as Jellyfin searches do.

A library of collections is read as its Jellyfin listing reads it, whole, up to 500 collections. The manifest, the pages of the metadata addons' catalogs and the import for Nuvio read the library's collections and the description of each collection, and of the collections within it, as a collection's Jellyfin page does, each read waiting 3 seconds at most, as a whole Jellyfin listing does: a catalog that only collections described later use is served from a later manifest on. Polyfin keeps the descriptions for the next ones. A catalog's titles are read as a collection's titles are, from the same catalog pages, its pages starting where the app asks.

Catalog pages rarely tell the titles' ratings and genres, so for a user under parental control or blocked genres, Polyfin looks them up in the titles' descriptions. A Jellyfin listing waits 3 seconds for them, and ends at the first title still looked up. A page for a Stremio app waits for every lookup it started, then reads on, 30 seconds at most. A page still short then, as with a metadata addon slow to describe many titles, ends the catalog in the app until it is opened again, once the ratings are known.

A library of local folders, network shares or IPTV sources is read from the lists Polyfin stores for its sources, a window at a time: a page deep in a catalog reads no title before it. When the user's parental control, blocked genres or hidden titles leave titles out, a page reads on, in longer windows each time, until it has its 100 titles, up to 20,000 titles of the catalog read for one page. Polyfin remembers where each page of such a catalog starts for 30 minutes after its last page. After a restart, or once that is forgotten, a page finds its start by reading the 50 pages before it at most, so a page past the first 5,000 titles answers none, and the app ends the catalog there until it is browsed again from its start.

A title's streams are listed as for a play in Jellyfin apps. The stream addons whose streams Polyfin remembers for the title are not asked again. Once a stream is there, an addon slow to answer is waited for 5 seconds only, so that the app gets its answer in time; with none yet, the addons are waited for 30 seconds at most. What a slow addon answers later is kept for the next time.

## How titles play

Every stream's address is Polyfin's, under the link. An app is never sent to a source.

| The version | What the app gets |
|---|---|
| A file in MP4, Matroska or WebM of H.264, HEVC, AV1 or VP9 video, or in MPEG-TS of those or MPEG-2 video, with audio Stremio apps play | The file as it is, with byte ranges: the app seeks in it |
| Another file, or one above the user's quality group or **Maximum quality** | Converted to H.264 and AAC over HLS, when the user may have video converted, as Jellyfin apps get it: the app seeks in it |
| A channel | Relayed, copied or converted as for [IPTV apps](live-tv.md#how-the-channels-play) |

- **Versions:** each version the user's Jellyfin apps offer for the title is a stream, in their order: a local folder's files, an IPTV source's streams and the stream addons' streams, as the version rules, the user's [version filters](versions.md#version-filters-of-a-group-or-user) and quality group have them. A stream addon's version plays relayed through Polyfin, from the link the addon gave, as in Jellyfin apps.
- **Which way:** Polyfin chooses from what it knows of the file when the app asks for the streams, reading a local folder's file then if it never read it. Another file Polyfin never played, of an IPTV source or of a stream addon, is offered as it is; if it must be converted, it plays converted from its start, without seeking, the first time, and over HLS once played. A play finds its version as the stream listing left it: the stream addon is not asked again.
- **Tracks:** the audio and subtitle tracks inside a file played as it is reach the app with it, which chooses among them. The subtitle files beside a file, and those a stream addon lists with its stream, in text formats, are offered with the stream, as SubRip, from Polyfin under the link.
- **Limits:** each device playing through a link counts as one playback among the user's playbacks at once; past the limit, the app gets `429`, for a file as for a channel. The user's quality group, **Maximum quality**, conversions, allowed hours and **Can connect from outside the local network** apply as for their other apps, while the stream plays too.
- **Sessions and statistics:** each stream shows among the dashboard's sessions, under the app name `Stremio app`, or `Nuvio` for a Nuvio app (see [Turning it on](#turning-it-on)), and the link's device name, and counts in the statistics.
- **Played marks:** the apps tell Polyfin nothing of how far they played. A title is marked played once Polyfin sent as much of its file, or of its segments over HLS, as **Marked played after** asks, as for [DLNA devices](dlna.md); its resume point is left as it was.

## Links and security

- **Secret:** a link holds a random secret. Polyfin keeps only its hash, compares it in constant time, and shows the address once. Anyone with the address can browse and play the user's titles until the link is revoked, so give it to the user's own devices only.
- **Own routes:** a link opens the `/stremio/` routes only. It is no sign-in token: the Jellyfin API, the admin app and the routes of IPTV apps refuse it, and a link for IPTV apps opens no route of the addon.
- **Revoking:** **Revoke** ends a link at once: the next request gets `401`, and a stream playing stops within 15 seconds, or at its next segment over HLS. So do the changes below that delete or refuse a link, and the user's allowed hours once they end.
- **Account changes:** disabling the user, deleting the account, or taking away **Can use the Stremio addon** (from the user or their group) deletes their links. With the setting off, or once the account ends, links are refused (`403`) but kept. Without Live TV, the channels and recordings are no longer listed, and a channel or recording playing stops.
- **Wrong links:** addresses whose link does not exist count per client address, with those of IPTV apps, apart from sign-ins and share links. Past the sign-in limit, the client's unknown links are refused (`429`) for a while; its valid links still open.
- **Other sites:** the addon's answers may be read from any site, as Stremio's web app reads addons from its own.
- **Activity:** the activity log records each link made and revoked.
- **Limit:** a user keeps 20 links at most.

API details: [Stremio addon in the admin API](jellyfin-api.md#stremio-addon-in-the-admin-api).
