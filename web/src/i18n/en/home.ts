/** The GPU methods, as the server names them. */
const gpuMethodNames: Record<string, string> = {
  cuda: 'NVIDIA',
  vaapi: 'VAAPI',
  videotoolbox: 'VideoToolbox',
  qsv: 'QSV',
  amf: 'AMF',
}

/** Home: the administrator overview, now playing and recent activity, plus Quick Connect and the page not found. */
const home = {
  quickConnect: {
    title: 'Quick Connect',
    description:
      'Sign in a TV or phone app without typing your password: choose Quick Connect in a Jellyfin app, or open Silo’s app on a TV, then enter the code it shows.',
    code: 'Quick Connect code',
    codeHint: 'Codes expire after 10 minutes.',
    lookingUp: 'Looking for the device…',
    requestTitle: 'Device waiting for approval',
    device: 'Device',
    app: 'App',
    requested: 'Asked',
    address: 'Address',
    /** Where the device asks from, told from where the person approving is. */
    network: {
      own: 'Your address',
      local: 'Your local network',
      other: 'Another network',
    },
    claims:
      'The device gives its name and its app itself. The address is where Polyfin saw it ask from.',
    otherNetwork:
      'This device asks from another network than yours. Approve it only if you started this sign-in yourself, on a device in front of you.',
    /** The web page that asked, when one did rather than an app. */
    site: 'Web page',
    hiddenSite: 'A page that hides its address',
    fromWebPage:
      'A web page asked for this sign-in, not an app on a device. Polyfin’s browser script never asks from a web page: if you are signing in from its menu, this is not its code. Do not approve it unless you are sure who asked.',
    linked:
      'You came here from a link or a QR code. To approve this device, type the code its screen shows.',
    linkedHint: 'Type the code the device shows. Codes expire after 10 minutes.',
    identity:
      'Your account uses two-step sign-in, and this device will sign in without it. Confirm it is you.',
    approve: 'Approve and sign in this device',
    approving: 'Approving…',
    approved: (device: string, user: string) => `${device} is now signed in as ${user}.`,
    another: 'Approve another device',
    steps: [
      'On the device, choose Quick Connect in a Jellyfin app, or open Silo’s app on a TV.',
      'Type the code it shows here: 6 digits from Jellyfin, 8 from Silo.',
      'Check the device, then approve it.',
    ],
    stepsLabel: 'How it works',
  },
  notFound: {
    title: 'Page not found',
    description: 'This page does not exist.',
    home: 'Back to the home page',
  },
  dashboard: {
    whatsNew: {
      title: 'What’s new',
      new: 'Unread',
      installed: 'Installed',
      all: 'All releases',
      highlights: {
        '0.195.0':
          'TV apps get more time to recover missing versions after playback. Under Versions, you can open the exact title the TV requested. Refreshing unchanged cast and crew is faster. An invalid Xtream list no longer replaces your channels.',
        '0.194.0':
          'Refreshing the same catalog from several devices is faster. Android TV gets the list of versions when you open a title. Switching between episode and file IDs no longer turns off subtitles for the rest of a series.',
        '0.193.0':
          'Watched and paused episodes load faster when you open a series or season. Movie-only requests in Continue Watching skip known episodes. Large pages now work on 32-bit servers.',
        '0.192.0':
          'Continue Watching filters load faster on long histories. Hidden series no longer cause repeated episodes across pages. Live TV channels share rewind space more fairly.',
        '0.191.0':
          'With a long watch history, watched episodes load faster when you open a series or season. Continue Watching also loads faster when an app requests it for one library.',
        '0.190.0':
          'Filtering episodes by age rating takes fewer database queries. TV diagnostics compare the versions sent on the title page and for playback. Channel matching can resume while another guide is offline.',
        '0.189.0':
          'Apps that need subtitles drawn on the video can now show ASS and SSA tracks. With Xtream copies enabled, a movie saved by its IMDb ID can find its TMDB version and appear once in search.',
        '0.188.0':
          'If an addon is temporarily unavailable, Polyfin tries again after ten minutes to load episodes for Next Up and Upcoming. Checking channels with multiple TV guides is faster.',
        '0.187.0':
          'Start the version you picked while other addons are still searching. Title pages need fewer database reads, and scheduling a cancelled recording again uses your new settings.',
        '0.186.0':
          'Search, combined catalogs and smart lists group matching movies and shows. When a catalog links IMDb and TMDB, you can find versions under both identifiers on the same title.',
        '0.185.0':
          'Sorting by date added stays consistent as new pages load. DLNA players load video details in batches. After you combine the rows, a saved Next Up folder no longer repeats those episodes.',
        '0.184.0':
          'TV guides refresh faster on channels with Replay. Scrolling keeps pages already loaded, and a full last page shows the correct number of titles.',
        '0.183.0':
          'Live TV retries missing channel lists and keeps your guide. Season counts and playback updates are faster. You can now use an external PostgreSQL 19 server.',
        '0.182.0':
          'Continue Watching now puts your latest activity first. If you finished an episode yesterday, the next one appears ahead of a movie you paused last month.',
        '0.181.0':
          'In My account › Next Up, you can now combine Continue Watching and Next Up across apps. Administrators can set the default in Settings › General.',
        '0.180.0':
          'If your app cannot play a subtitle track, Polyfin keeps your preference for the next episode. For a series already affected, select the track once in an app that can display it.',
        '0.179.0':
          'In Versions, you can compare the list Polyfin sent with what the TV showed and played. A malformed Xtream list no longer removes channels, and turning on another catalog keeps scheduled retries.',
        '0.178.0':
          'Want one row for movies in progress and upcoming episodes of your series? In My account › Next Up, turn on Combine Continue Watching and Next Up. The web player keeps the two rows separate by default.',
        '0.177.0':
          'A late report from another device no longer replaces your latest version choice. Short TV schedules refresh sooner after a channel changes guides. Large catalogs use less memory, and you can reopen setup on Home.',
        '0.176.0':
          'When a season also appears as a separate series, Next Up skips episodes you already watched under the other listing. Your history and resume points stay where you saved them.',
        '0.175.0':
          'The TV guide follows renamed channels and reads schedules beyond the first section. After an addon outage, TV apps get another chance to show late versions. Opening a preview without watching it keeps your previous choice on other devices.',
        '0.174.0':
          'Polyfin reads catalog credits faster, reuses the order of your versions when possible and skips extra TV guides once every channel has an exact match. Long lists in the admin app take less work to filter as you type.',
        '0.173.0':
          'On a phone, Save and Discard changes stay above the keyboard. You can filter long lists and see the selected result as you turn the phone. If the server rejects a field, the form takes you back to it.',
        '0.172.0':
          'Health shows which addon requests failed, even after a successful connection check. Empty catalog checks respect longer waits requested by a source. Silo sessions that save progress on the device leave your library progress intact.',
        '0.171.0':
          'Episode lists and sorted catalogs load faster. When you select a file, playback can start as soon as its source confirms it, even if other sources are still responding.',
        '0.170.0':
          'If GitHub cannot assign a Mac to build Polyfin Desktop, the build retries automatically. All installer checks still apply.',
        '0.169.0':
          'When a TV addon section returns, Polyfin checks its channels against the saved guide. The guide report now shows how many channels your profile can see and how many have a show on now.',
        '0.168.0':
          'Opening a title in Moonfin no longer cuts short a refresh in Android TV. In Versions, check whether the TV app received your saved choice and where it appeared in the list.',
        '0.167.0':
          'On a phone, menus open at your current page. Clear a Settings search to return to your edits. Live TV can match a saved guide when the channel list returns.',
        '0.166.0':
          'On a phone, open Sections beside the search box to jump to any group of settings. Settings search now finds words in any order.',
        '0.165.0':
          'When a TV addon changes its channel IDs, Polyfin matches the new channels to saved listings. Concurrent searches can reuse the first answer after an outage.',
        '0.164.0':
          'The IPTV guide report shows how many channels your profile can see and how many have a show on now. On Now can use a second guide even when the channel list loads slowly.',
        '0.163.0':
          'TV menus can include late replies with your saved version or missing choices. Guides refresh earlier when a channel runs short. Find gaps under Guide mapping.',
        '0.162.0':
          'Catalog availability warns you when a source fails and keeps results from other sources visible. If the failure leaves the page empty, Polyfin checks it again once after five seconds.',
        '0.161.0':
          'Catalog availability can now check a movie or a series it already knows while waiting for other episode lists. If a source reaches its request limit, you can refresh the page a few seconds later.',
        '0.160.0':
          'You can now preview and copy anonymous reports about TV guide gaps, IPTV channels, missing versions and slow addons.',
        '0.159.0':
          'If a TV guide has a gap, Home and the grid can show the current programme from another guide for the same channel. The next show keeps its place.',
        '0.158.0':
          'Android TV and Moonfin can read parts of HTTPS videos directly from compatible sources to save server bandwidth. You can enable this in Settings › Playback.',
        '0.157.0':
          'Smart lists now show genres, years and tags for the titles you can see. Combine filters to find a film across several libraries.',
        '0.156.0':
          'Catalog availability tells you when to retry a check. After a server restart, a stop without a position can no longer erase a saved resume point.',
        '0.155.0':
          'Catalog availability shows the first matching version while other sources respond. A temporary outage no longer causes repeated checks of the same file when you refresh.',
        '0.154.0':
          'Polyfin remembers the version you played even if your app checks the title again. Short TV guides refresh sooner, and Moonfin can wait for missing versions when you reopen a title.',
        '0.153.0':
          'Open this history from Home to catch up on updates. Each administrator can see which releases they have read in this browser.',
        '0.152.0':
          'If a source is busy, Polyfin can retry picture subtitles the next time you play the video after the wait. Other files stay available.',
        '0.151.0':
          'Start the version you picked while slower addons are still responding. Polyfin also finds files copied into new folders on SMB shares.',
        '0.150.0':
          'When you search or open a season, titles with recent stream lists get checked first. You can also browse live TV channels by category.',
        '0.149.0':
          'Menus with many versions open faster. When one addon is busy, Polyfin can still refresh sources on other hosts.',
      },
    },
    overview: {
      greeting: (hour: number, name: string) =>
        `${hour >= 18 || hour < 5 ? 'Good evening' : hour >= 12 ? 'Good afternoon' : 'Good morning'}, ${name}`,
      summary: (playing: number, problems: number) =>
        `${playing === 0 ? 'Nothing is playing' : playing === 1 ? 'One playback under way' : `${playing} playbacks under way`}${
          problems === 0
            ? ' and nothing to look at. Everything runs normally.'
            : problems === 1
              ? ', and one thing to look at.'
              : `, and ${problems} things to look at.`
        }`,
      description: 'What is playing on the server, and what happened lately.',
      conversions: 'Video conversions',
      conversionsOf: (count: number, limit: number) =>
        limit > 0 ? `${count} of ${limit}` : `${count} under way · no limit`,
      /** The Bandwidth panel: what every play moves now, and the video conversions. */
      bandwidth: 'Bandwidth',
      sentToApps: 'sent to apps',
      receivedFromSources: 'received from sources',
      /** Under the figures: the plays whose app reads the source itself, which they leave out. */
      notCounted: (plays: number) =>
        plays === 1
          ? 'One app reads its source itself: its bytes are not counted.'
          : `${plays} apps read their source themselves: their bytes are not counted.`,
      /** The Bandwidth chart: what every play moved over the period chosen. */
      history: {
        period: 'Period',
        /** The choices of the period, short, as buttons; `periods` names them in full. */
        ranges: {
          '15m': '15 min',
          '1h': '1 h',
          '6h': '6 h',
          '24h': '24 h',
        } as Record<string, string>,
        periods: {
          '15m': 'Last 15 minutes',
          '1h': 'Last hour',
          '6h': 'Last 6 hours',
          '24h': 'Last 24 hours',
        } as Record<string, string>,
        chart: 'Bandwidth over the period',
        /** Read by screen readers with the chart. */
        chartHelp: 'The left and right arrow keys read each moment.',
        sentTotal: 'Sent to apps over the period:',
        receivedTotal: 'Received from sources over the period:',
        /** Shown before the period's totals. */
        periodTotal: 'Total over the period',
        /** A moment the server was not running, or was asleep. */
        notRecorded: 'Not recorded',
      },
      uptime: 'Running for',
      problems: 'To look at',
      problemsEmpty: 'Nothing to look at',
      problemsEmptyHelp:
        'Polyfin checks its disks, sources, guides, backups and tasks. Anything that needs you shows up here.',
      /** The kind word of the tile of a new version, in To look at. */
      updateKind: 'New version',
      update: (version: string, running: string) =>
        `Polyfin ${version} is available. This server runs version ${running}.`,
      releaseNotes: 'Release notes',
      open: 'Open',
      openHealth: 'Open Health',
      serverTitle: 'Server state',
      version: 'Version',
      database: 'Database',
      databaseSize: (size: string) => `${size} on disk`,
      cache: 'Cache',
      cacheOf: (limit: string) => `of ${limit}`,
      cacheNoLimit: 'no limit',
      cacheOff: 'Off',
      cacheUnit: 'Cache in use',
      graphics: 'Graphics card',
      graphicsNone: 'None',
      graphicsCpu: 'Conversions use the processor',
      /** Under the graphics card's name, when it converts HDR. */
      hdrSupported: 'HDR supported',
    },
    /** Home's Get started card: the steps of a good setup, each done or not. */
    getStarted: {
      title: 'Get started',
      progress: (done: number, total: number) => `${done} of ${total} steps done`,
      next: 'Next',
      showSteps: (count: number) => `All ${count} steps`,
      hideSteps: 'Hide the steps',
      reopen: 'Show setup steps',
      skip: 'Skip this step',
      restore: 'Restore skipped steps',
      dismiss: 'Dismiss',
      done: 'Done',
      todo: 'To do',
      steps: {
        metadata: {
          title: 'Add a metadata addon',
          help: 'It gives titles their posters, summaries and episodes.',
        },
        library: {
          title: 'Choose your libraries',
          help: 'The catalogs of your sources that apps show as libraries.',
        },
        users: {
          title: 'Create users or an invite link',
          help: 'An account for each person you share Polyfin with.',
        },
        backups: {
          title: 'Back up the database every day',
          help: 'A copy of the accounts, the settings and what everyone watched.',
        },
        secretKey: {
          title: 'Set POLYFIN_SECRET_KEY',
          help: 'It encrypts the keys and passwords Polyfin stores. Set it, then restart.',
        },
        address: {
          title: 'Serve HTTPS or set a public address',
          help: 'Apps away from home connect securely, and notifications link to Polyfin.',
        },
        discovery: {
          title: 'Let apps on your network find Polyfin',
          help: 'Answer local network discovery with the address apps reach.',
        },
      },
    },
    /** Restart, the install of Polyfin Desktop's update, and Update now, on Home. */
    server: {
      restart: 'Restart',
      updateNow: 'Update now',
      install: (version: string) => `Install Polyfin ${version}`,
      downloading: (percent: number) => `Downloading: ${percent}%`,
      confirmWith: 'Confirm with',
      withPassword: 'Password',
      withCode: 'Two-step code',
      password: 'Your password',
      code: 'Code of your app, or a recovery code',
      identityHelp: 'Each of these actions asks for it again.',
      restartTitle: 'Restart Polyfin',
      restartText:
        'Polyfin stops what it is doing, playbacks and recordings included, and exits. Apps connect again once it answers.',
      restartBy: {
        desktop: 'Polyfin Desktop starts it again by itself.',
        confirmed:
          'Its container’s restart policy, or its service manager, starts it again, as confirmed under Settings › General.',
      },
      unknownTitle: 'Polyfin may not come back',
      unknown: {
        container:
          'Polyfin cannot see its container’s restart policy. Without one that starts it again, such as unless-stopped or always, Polyfin stays stopped until it is started on the host.',
        other:
          'Polyfin cannot tell whether a service manager starts it again. Without one, Polyfin stays stopped until it is started on the host.',
      },
      unknownHelp:
        'Once it is set, turn on “Polyfin is started again when it stops” under Settings › General, and this warning goes.',
      restartConfirm: 'Restart',
      restartAnyway: 'Restart anyway',
      /** Above the playbacks a restart or an install stops, in its confirmation. */
      stopsPlaybacks: (count: number) =>
        count === 1 ? 'This playback stops:' : `These ${count} playbacks stop:`,
      restarting: 'Restarting…',
      waitingTitle: 'Polyfin is restarting',
      waiting: 'Waiting for Polyfin to answer again…',
      waitingLong: (seconds: number) =>
        `Polyfin has not answered for ${seconds} seconds. If nothing starts it again, start it on the host.`,
      secretTitle: 'Make a new signing secret',
      secretText:
        'Polyfin makes a new signing secret, then restarts: it stops what it is doing, playbacks and recordings included, and exits. Every playback address, live stream link, image address and Configure link it gave before stops working. Apps stay signed in, and ask again for what they play once it answers.',
      secretConfirm: 'Make it and restart',
      secretAnyway: 'Make it and restart anyway',
      installTitle: (version: string) => `Install Polyfin ${version}`,
      installText:
        'Polyfin Desktop downloads the new version and checks it, then stops Polyfin, installs it and starts it, as Install Polyfin does in its menu. Playbacks and recordings stop meanwhile.',
      installConfirm: 'Install',
      installing: 'Asking…',
      installWaitingTitle: (version: string) => `Installing Polyfin ${version}`,
      installStopping: 'Polyfin stops to install the new version. Waiting for it to answer again…',
      installFailed:
        'Polyfin Desktop could not install the update: the log folder tells why. Polyfin runs on as it was.',
      updateTitle: 'Update now',
      updateText:
        'Polyfin asks the update tool set under Settings › General to update now. What the tool does next is up to it: one that replaces Polyfin’s container stops Polyfin for a moment.',
      updateConfirm: 'Send the request',
      sending: 'Sending…',
      answer: (status: number) => `The update tool answered HTTP ${status}.`,
      answerEmpty: 'Its answer holds no text.',
      watching:
        'If the tool replaces Polyfin’s container, this page reloads once Polyfin answers again.',
      gone: 'Polyfin stopped before the tool answered: the tool is probably replacing it. Waiting for Polyfin to answer again…',
      tooSoon: 'This was asked less than a minute ago. Try again in a moment.',
      close: 'Close',
    },
    live: {
      title: 'Now playing',
      empty: 'Nothing is playing right now.',
      emptyHelp: 'Playbacks from Jellyfin apps show up here within a few seconds.',
      autoRefresh: 'Updates every 3 seconds.',
      paused: 'Paused',
      unknownTitle: 'Title not found',
      movie: (year: number) => (year > 0 ? `Movie, ${year}` : 'Movie'),
      liveChannel: 'Live',
      progress: (title: string) => `Playback position of ${title}`,
      remaining: (time: string) => `${time} left`,
      /** After the position: "of 1:44:00". */
      ofRuntime: (time: string) => `of ${time}`,
      startedAt: (time: string) => `Started ${time}`,
      appOn: (app: string, device: string) => (app ? `${app} on ${device}` : device),
      /** A guest's playback through a share link, in place of its app and device. */
      sharedLink: 'Shared link',
      /** A converted download, in place of the app and device. */
      downloadOn: (app: string, device: string) =>
        app ? `Download, ${app} on ${device}` : 'Download',
      downloading: 'Downloading',
      downloadProgress: (title: string) => `Download progress of ${title}`,
      downloadNotControllable:
        'A download converted for offline viewing. It stops when the app cancels it.',
      howItPlays: 'How it plays',
      details: 'Details',
      delivery: {
        directPlay: 'Direct play',
        remux: 'Remux',
        conversion: 'Conversion',
        videoConversion: 'Video conversion',
        audioConversion: 'Audio conversion',
        trackConversion: 'Audio conversion',
        stream: 'Streaming',
      } as Record<string, string>,
      deliveryHelp: {
        directPlay: 'The app reads the file as it is.',
        remux: 'Polyfin repackages the file for the app, without re-encoding it.',
        conversion: 'Polyfin re-encodes what the app cannot play.',
        videoConversion: 'Polyfin converts the video, and the audio too when the app needs it.',
        audioConversion: 'Polyfin converts only the audio. The video is sent as it is.',
        trackConversion: 'Polyfin converts the track to a format or bitrate the app takes.',
        stream:
          'Polyfin streams the file to the app. Details show again once the app asks for more.',
      } as Record<string, string>,
      why: 'Why',
      source: 'Source',
      sent: 'Sent',
      encoder: 'Encoder',
      gpu: (method: string) => `GPU (${gpuMethodNames[method] ?? method})`,
      gpuMethod: (method: string) => gpuMethodNames[method] ?? method,
      cpu: 'CPU',
      copied: 'Copied',
      toneMapped: 'HDR to SDR',
      burned: 'Subtitles burned in',
      qualityGroup: 'Quality group',
      original: 'Original',
      sizeLimit: 'Smaller than the source',
      /** Shown when the app may switch between several qualities of converted video. */
      qualityPlayed: 'Quality played',
      /** The version the play went on from once its source failed. */
      switchedVersion: 'Switched version',
      /** What a play moves now, and where its version is read from. */
      bandwidth: {
        sent: (rate: string) => `${rate} to the app`,
        received: (rate: string) => `${rate} from the source`,
        redirected: 'The app reads the source itself',
        /** In Details: where the play goes, as the source sees it. */
        appAddress: 'App’s address',
        addressOn: (address: string, local: boolean) =>
          `${address}, ${local ? 'local network' : 'internet'}`,
        path: 'Path',
        throughPolyfin: 'Through Polyfin',
        sourceHost: 'Source’s host',
        sourceSees: 'The source sees',
        polyfinNetwork: 'Polyfin’s network',
        appNetwork: 'The app’s network',
        routes: {
          interface: (name: string) => `Network interface ${name}`,
          proxy: (address: string) => `SOCKS5 proxy ${address}`,
          wireguard: (server: string) => `WireGuard server ${server}`,
        } as Record<string, (name: string) => string>,
      },
      origins: {
        addon: 'Addon',
        torrent: 'Torrent',
        localFolder: 'Local folder',
        networkShare: 'Network share',
        iptv: 'IPTV',
      } as Record<string, string>,
      peers: (count: number) => (count === 1 ? '1 peer' : `${count} peers`),
      qualityAmong: (played: string, offered: string) => `${played}, among ${offered}`,
      sizeLimits: {
        steppedDown: (height: string) => `The app stepped down from ${height}`,
        gpu: (height: string) => `${height} at most: converted by the graphics card`,
        processor: (height: string) => `${height} at most: converted by the processor`,
        toneMapping: (height: string) => `${height} at most: HDR converted by the processor`,
        gpuToneMapping: (height: string) =>
          `${height} at most: the graphics card converts HDR in time only up to there`,
        qualityGroup: (height: string) => `Quality group: ${height}`,
        serverMax: (height: string) => `Maximum quality of converted video: ${height}`,
        app: (height: string) => `Quality allowed by the app: ${height}`,
        appBitrate: (rate: string) => `Bitrate allowed by the app: ${rate}`,
        userBitrate: (rate: string) => `User’s maximum quality: ${rate}`,
      },
      unknown: 'Unknown',
      /** A track's sample rate, given in kHz: "44.1 kHz". */
      sampleRate: (kilohertz: string) => `${kilohertz} kHz`,
      bitDepth: (bits: number) => `${bits}-bit`,
      stop: 'Stop',
      stopFor: (user: string) => `Stop ${user}’s playback`,
      stopTitle: 'Stop this playback?',
      stopConfirm: (user: string, title: string) =>
        `Stop “${title}” on ${user}’s device? The app stops playing at once.`,
      stopped: 'The app was asked to stop.',
      message: 'Send a message',
      messageTo: (user: string) => `Send a message to ${user}`,
      messageLabel: (device: string) => `Message to show on ${device}`,
      messageHint: 'Shown on the device for 10 seconds. 500 characters at most.',
      send: 'Send',
      messageSent: 'Message sent.',
      notControllable: 'This app does not accept remote control.',
      sharedNotControllable:
        'A guest watching through a share link. Revoking the link, on the user’s page, stops it.',
    },
    reasons: {
      ContainerNotSupported: 'File format not supported',
      VideoCodecNotSupported: 'Video codec not supported',
      AudioCodecNotSupported: 'Audio codec not supported',
      SubtitleCodecNotSupported: 'Subtitle format not supported',
      AudioIsExternal: 'Audio in a separate file',
      SecondaryAudioNotSupported: 'Second audio track not supported',
      VideoProfileNotSupported: 'Video profile not supported',
      VideoLevelNotSupported: 'Video level not supported',
      VideoResolutionNotSupported: 'Resolution too high',
      VideoBitDepthNotSupported: 'Video bit depth not supported',
      VideoFramerateNotSupported: 'Frame rate not supported',
      RefFramesNotSupported: 'Too many reference frames',
      AnamorphicVideoNotSupported: 'Anamorphic video not supported',
      InterlacedVideoNotSupported: 'Interlaced video not supported',
      VideoCodecTagNotSupported: 'Video codec tag not supported',
      VideoBitrateNotSupported: 'Video bitrate too high',
      AudioChannelsNotSupported: 'Too many audio channels',
      AudioProfileNotSupported: 'Audio profile not supported',
      AudioSampleRateNotSupported: 'Audio sample rate not supported',
      AudioBitDepthNotSupported: 'Audio bit depth not supported',
      AudioBitrateNotSupported: 'Audio bitrate too high',
      ContainerBitrateExceedsLimit: 'Above the bitrate limit',
      UnknownVideoStreamInfo: 'Video not described',
      UnknownAudioStreamInfo: 'Audio not described',
      DirectPlayError: 'Direct play failed',
      VideoRangeTypeNotSupported: 'HDR not supported',
      StreamCountExceedsLimit: 'Too many tracks',
    } as Record<string, string>,
    /** A member's Home. */
    member: {
      /** The member in their own playback's tile. */
      you: 'You',
      /** The lede while the member plays one title. */
      watching: (title: string, device: string) => `You are watching ${title} on ${device}.`,
      lede: 'Approve a device with Quick Connect, choose your sources and set up your account.',
      sourceCount: (count: number) =>
        count === 0 ? 'None yet' : count === 1 ? '1 source' : `${count} sources`,
    },
    activity: {
      title: 'Recent activity',
      openLog: 'Open the log',
      empty: 'No activity yet.',
      emptyHelp: 'Sign-ins, playbacks and changes to the server show up here as they happen.',
      warning: 'Warning',
      error: 'Error',
      filter: 'Show',
      filters: {
        all: 'All',
        problems: 'Problems',
        /** Sign-ins, failed sign-ins and sign-outs. */
        signIns: 'Sign-ins',
        /** Apps that stayed signed in, back after an hour unused or from another address. */
        backOnline: 'Back online',
        playback: 'Playback',
        users: 'Users',
        server: 'Server and addons',
        recordings: 'Recordings',
      },
      search: 'Search all activity',
      /** The list of users whose entries are shown, and its first choice. */
      user: 'User',
      allUsers: 'All users',
      /** The button that opens the filters past the first four, and its menu's name. */
      more: 'More',
      moreFilters: 'More filters',
      listLabel: 'Latest events',
      noMatch: 'No event matches.',
      noMatchHelp: 'Choose another filter or clear the search.',
      count: (shown: number, total: number) =>
        `${shown} of ${total} ${total === 1 ? 'event' : 'events'}.`,
      autoRefresh: 'Updates every 15 seconds.',
    },
  },
}

export default home
