/** My account: password, devices and tracking services. */
const account = {
  account: {
    catalog: {
      title: 'Catalog availability',
      help: 'Check the files and addons available to your profile. For a series, Polyfin checks up to three released episodes. Open a season to see the rest.',
      source: 'Search or choose a library',
      browse: 'Browse library',
      back: 'Back to results',
      specials: 'Specials',
      only: 'Show only available titles on this page',
      noneAvailable: 'No confirmed matches on this page. Clear the filter to see all results.',
      empty: 'No titles found on this page.',
      sourcesUnavailable:
        'A source could not return its titles. If the page stays empty, select Refresh to try again.',
      partialResults:
        'Some titles may be missing because a source did not respond. Select Refresh to try again.',
      alternative: 'Another catalog entry',
      page: 'Page',
      evidence:
        'A listing alone does not guarantee playback. Analysis means the server read the file. Recent playback uses only your profile’s progress reports when playback history is on.',
      available: 'Available',
      unknown: 'Unverified',
      missing: 'No matching version',
      upcoming: 'Not yet released',
      limited:
        'Some checks were postponed to respect a source’s request limit. Select Refresh in a few seconds to try again.',
      incomplete: 'Some sources have not confirmed their versions yet.',
      numbering: 'Conflicting year or episode numbers. Check the title before playing.',
      versions: 'Versions',
      local: 'Local file',
      remote: 'Stream',
      listed: 'Listed',
      analyzed: 'Analyzed',
      played: 'Played recently',
      checked: 'Last checked',
      episodes: 'View episodes',
    },
    requests: {
      search: 'Search catalog',
      searchHelp:
        'Choose a title to track its availability. Enter a request manually for other titles or requirements.',
      noMatches: 'No matches. You can still enter your request manually.',
      manual: 'Enter manually',
      changeTitle: 'Change title',
      audioLanguage: 'Audio language',
      subtitleLanguage: 'Subtitle language',
      originalAudio: 'Original audio',
      audioIn: (name: string) => `Audio in ${name}`,
      subtitlesIn: (name: string) => `Subtitles in ${name}`,
      quality: 'Minimum resolution',
      any: 'Any',
      hdr: 'Require HDR',
      season: 'Season',
      firstEpisode: 'First episode',
      lastEpisode: 'Last episode',
      rangeHelp:
        'For one episode, enter its number twice. Request up to 32 consecutive episodes at a time.',
      checkHelp:
        'Polyfin checks your files and addons. If a matching version is already listed, the request goes straight to Closed. Otherwise it stays open.',
      checkSubmit: 'Check and send',
      alreadyAvailable: 'Already available from your sources',
      available: 'Matching version found',
      missing: 'No matching version',
      unknown: 'Check incomplete',
      waitingEpisodes: 'Episodes still waiting',
      title: 'My requests',
      help: 'Ask the administrators for a movie or series. Only you and the administrators see your request and the reply.',
      newRequest: 'Request a title',
      fromWaiting: 'Choose from Still waiting',
      noWaiting: 'There are no waiting titles in your Watchlist.',
      kind: 'Type',
      movie: 'Movie',
      series: 'Series',
      name: 'Title',
      year: 'Year',
      details: 'Details',
      detailsHelp: 'Optional. Include episodes, audio language, subtitles or quality.',
      send: 'Send request',
      sent: 'Request sent',
      filter: 'Request status',
      open: 'Open',
      closed: 'Closed',
      refresh: 'Refresh',
      noOpen: 'No open requests.',
      noClosed: 'No closed requests.',
      previous: 'Previous',
      next: 'Next',
      pending: 'Pending',
      approved: 'Approved',
      fulfilled: 'Available',
      declined: 'Declined',
      cancelled: 'Cancelled',
      review: 'Review',
      withdraw: 'Withdraw',
      reply: 'Administrator reply',
      approve: 'Approve',
      fulfil: 'Mark available',
      decline: 'Decline',
      confirmWithdraw: 'Confirm withdrawal',
      adminHelp:
        'Review requests from all accounts. Approval records your decision. Mark a title available once the requester can watch it.',
      queue: 'Content requests',
      auto: 'Automatic approval',
      autoHelp:
        'Automatically approve new requests from the selected groups. Existing requests keep their status.',
    },
    family: {
      title: 'What to watch together',
      help: 'Create a group for up to six people or join with a code. For two hours, Polyfin combines your tastes and suggests unseen titles everyone can see. Your name, profile and history stay private.',
      create: 'Create a group',
      code: 'Invitation code',
      join: 'Join',
      copied: 'Code copied',
      copyHelp: 'Select the code and copy it manually.',
      members: 'Participants',
      expires: 'Expires',
      end: 'End for everyone',
      leave: 'Leave',
      copy: 'Copy',
      waiting:
        'Share this code with someone you want to watch with. Suggestions start when a second person joins.',
      show: 'Show suggestions',
      empty:
        'No shared suggestions yet. Open a shared library or try again with a different group.',
    },
    title: 'My account',
    signedInAs: 'Signed in as ',
    roles: { administrator: 'Administrator', member: 'Member' },
    exportData: 'Export my data',
    sectionsLabel: 'Account sections',
    /** The link to Content › Sources, for an administrator told to change something there. */
    openSources: 'Open Sources',
    /** The words above each group of sections, in the list of sections. */
    groups: {
      account: 'Account',
      watching: 'What I watch',
      languageSound: 'Languages and sound',
      services: 'Services',
      import: 'Import',
    },
    sections: {
      statistics: 'Statistics',
      tracking: 'Tracking',
      resume: 'Continue Watching',
      nextUp: 'Next Up',
      hidden: 'Hidden titles',
      homeRows: 'Home rows',
      trackChoices: 'Tracks and versions',
      taste: 'Taste profile',
      metadataLanguage: 'Metadata language',
      webTheme: 'Web player theme',
      appearance: 'Appearance',
      languages: 'Languages',
      moonfin: 'Moonfin',
      browserScript: 'Browser script',
      sound: 'Sound',
      sharedLinks: 'Shared links',
      iptvLinks: 'IPTV apps',
      stremioLinks: 'Stremio apps',
      musicApps: 'Music apps',
      reminders: 'Reminders',
      liveTv: 'Live TV',
      prerolls: 'Pre-rolls',
      import: 'Import from another server',
      appImport: 'Import from an app',
      playlists: 'Playlists',
      notifications: 'Notifications',
      devices: 'Devices',
      password: 'Password',
      twoStep: 'Two-step sign-in',
      provider: 'Identity provider',
    },
    /** My account › Metadata language. */
    metadataLanguage: {
      help: 'The language of titles’ names, overviews and images in your apps, when one of the server’s addons describes them in it; titles no addon describes in it keep the server’s description. Genres, ratings and people stay the same for everyone. The names Polyfin makes itself, such as seasons, follow it when Polyfin speaks it: English, French, German, Spanish, Italian or Portuguese.',
      label: 'Metadata language',
      server: 'The server’s',
      noLanguage:
        'No addon of the server has a language yet, so titles are described in the server’s. An administrator gives addons a language under Content › Sources.',
      /** The same, to an administrator, who gives addons a language themselves. */
      noLanguageAdministrator:
        'No addon of the server has a language yet, so titles are described in the server’s. Give one a language on its page under Content › Sources.',
      saved: 'Metadata language saved.',
    },
    /** My account › Web player theme, and the choice of a user's on their page under Users. */
    webTheme: {
      help: 'The web player’s look on every browser you sign in with. jellyfin-web’s own look is lighter, for TVs and older phones; browsers too old for LumaaGlaass get it by themselves. A browser shows a change once the web player is opened again, or right after you sign in there.',
      label: 'Web player theme',
      server: (theme: string) => `The server’s (${theme})`,
      choices: { lumaaglaass: 'LumaaGlaass', none: 'jellyfin-web’s own look', custom: 'Custom' },
      saved: 'Web player theme saved.',
    },
    /** My account › Moonfin, and the synced settings shown on a user's page under Users. */
    moonfin: {
      sectionHelp:
        'Moonfin’s apps find Polyfin’s companion: your settings synced across your devices, MDBList ratings and TMDB extras. Other apps see no change.',
      label: 'Moonfin’s companion',
      help: 'Off, Moonfin’s apps work as with any server: your settings stay on each device.',
      server: (state: string) => `Server default (${state})`,
      saved: 'Moonfin’s companion saved.',
      sync: 'Synced settings',
      notSynced: 'Not synced yet',
      settings: (count: number) => (count === 1 ? '1 setting' : `${count} settings`),
      settingsIn: (count: string, profiles: string) => `${count} in ${profiles}`,
      lastSaved: (when: string) => `Last saved ${when}`,
      lastSavedBy: (when: string, app: string) => `Last saved ${when} by ${app}`,
      profiles: { global: 'Global', tv: 'TV', desktop: 'Desktop', mobile: 'Mobile' },
      reset: 'Reset my synced settings',
      resetTitle: 'Reset your synced settings?',
      resetConfirm:
        'Polyfin forgets the settings Moonfin’s apps synced for you. Your devices then start again from the server’s defaults.',
      resetUser: 'Reset',
      resetDone: 'Synced settings reset.',
      /** The sign-in PIN of Moonfin's user picker, on My account and on a user's page. */
      pin: {
        title: 'Sign-in PIN',
        none: 'None. A PIN set in one of Moonfin’s apps comes here the next time it is typed.',
        ownSet: 'Moonfin’s apps ask for it before they open your profile, on every device.',
        userSet: 'Moonfin’s apps ask for it before they open this profile, on every device.',
        waiting: (time: string) => `Too many wrong guesses: no guess is checked before ${time}.`,
        wrong: (count: number) =>
          count === 1
            ? '1 wrong guess since the last right PIN.'
            : `${count} wrong guesses since the last right PIN.`,
        add: 'Set a PIN',
        change: 'Change PIN',
        remove: 'Remove PIN',
        addTitle: 'Set a sign-in PIN',
        changeTitle: 'Change the sign-in PIN',
        ownText:
          'Moonfin’s apps ask for it on their user picker before they open your profile, on every device. Other apps and Polyfin’s sign-in never ask for it.',
        userText: (name: string) =>
          `Moonfin’s apps ask for it on their user picker before they open ${name}’s profile. A new PIN replaces the old one without it, which is how a forgotten PIN is reset, and ends any wait after wrong guesses.`,
        current: 'Current PIN',
        forgot: 'Forgot it? An administrator can set a new one.',
        new: 'New PIN',
        digits: 'Four digits.',
        save: 'Save PIN',
        removeTitle: 'Remove your sign-in PIN?',
        removeText: 'Moonfin’s apps then open your profile without asking for a PIN.',
        userRemoveTitle: (name: string) => `Remove ${name}’s sign-in PIN?`,
        userRemoveText: 'Moonfin’s apps then open their profile without asking for a PIN.',
        saved: 'PIN saved.',
        removed: 'PIN removed.',
      },
    },
    /** My account › Browser script: the script Polyfin serves for the five sites, and its install. */
    browserScript: {
      sectionHelp:
        'A Polyfin button on the title pages of IMDb, TMDB, Trakt, Letterboxd and TheTVDB. It finds the title on this server, plays it on one of your devices, prepares it, or adds it to your favorites, Watchlist or playlists. It talks to this server only.',
      managers: 'It runs in a userscript manager, which you install once in each browser:',
      browsers: {
        chromium: {
          name: 'Chrome, Edge and Brave',
          how: 'Violentmonkey. Then, on the browser’s Extensions page, open the manager’s Details and turn on Allow User Scripts. Tampermonkey runs the script inside the page, where it stays off.',
        },
        firefox: {
          name: 'Firefox',
          how: 'Violentmonkey. Tampermonkey runs the script inside the page, where it stays off.',
        },
        safari: {
          name: 'Safari on Mac, iPhone and iPad',
          how: 'The Userscripts app, from the App Store. Turn it on in Safari’s extensions, and allow it on the five sites and, to install the script, on this server’s address. With a server on http://, it does not update the script: install it again after updating Polyfin, or use HTTPS with a certificate your devices trust.',
        },
      },
      install: 'Install the browser script',
      installHelp:
        'Your manager shows the script and asks you to confirm. It then keeps the script up to date with this server; in Safari, only over HTTPS.',
      signIn:
        'Then open a title page on one of the five sites, and sign in from the Polyfin button with Quick Connect: your password is never typed there.',
      docs: 'How it works',
    },
    /** My account › Audio region, and the names of the regions offered there and on a user's page. */
    audioRegion: {
      help: 'The dub you prefer where a language is dubbed apart for a region: French for France or for Quebec, Spanish for Spain or for Latin America, Portuguese for Brazil or for Portugal. It applies to the audio language you chose in your apps, else the server’s, when that is the region’s language, and sets it when neither is set. In that language, the audio tracks of the region play first, and its versions come first where the server orders versions by language.',
      label: 'Audio region',
      none: 'None',
      saved: 'Audio region saved.',
      regions: {
        'fr-FR': 'French (France)',
        'fr-CA': 'French (Quebec)',
        'es-ES': 'Spanish (Spain)',
        'es-419': 'Spanish (Latin America)',
        'pt-BR': 'Portuguese (Brazil)',
        'pt-PT': 'Portuguese (Portugal)',
      } as Record<string, string>,
    },
    /** My account › Interface size: the size the admin app shows in. */
    interfaceSize: {
      help: 'The size of this admin app’s text and controls, on every browser you sign in with. Compact shows more of a page on a computer; Large is easier to read on a TV, a tablet or from across a room. A phone shows both alike. Signed out, a browser keeps the last size it showed.',
      label: 'Interface size',
      compact: 'Compact',
      large: 'Large',
      saved: 'Interface size saved.',
    },
    /** My account › Sound. */
    sound: {
      help: 'Two ways to make your videos louder and more even than your apps play them, each with its cost. They apply from your next play.',
      boostVolume: 'Boost the volume in the web player',
      boostVolumeHelp:
        'Makes videos louder in the web player, in a browser and in the Jellyfin apps for Android and iOS: about 8 dB on quiet passages and 5 dB on loud ones, a compressor holding the peaks, and the player’s volume still works. Your browser does the work, but for it to reach the streams of addons, the server sends your web player those streams itself rather than sending it to their source, which takes the server’s bandwidth. It does not reach the apps’ own players, nor streams an iPhone or iPad plays as HLS. The player’s settings menu turns it on and off too.',
      convertSound: 'Convert the sound to even it',
      convertSoundHelp:
        'The server converts the audio of your videos and channels and evens it at -16 LUFS, the picture copied, so that every app plays it louder and evenly. The cost: nothing plays directly, each play takes a little of the server’s processor, and surround sound reaches a receiver converted rather than as the original track.',
      saved: 'Sound saved.',
      group: 'Your group sets these: an administrator changes them on the group’s page.',
    },
    /** My account › Pre-rolls: the user's own choice, while the server lets them make it. */
    prerolls: {
      help: 'The short videos the server plays before movies and episodes, in the Jellyfin apps that ask for them.',
      play: 'Play pre-rolls',
      playHelp: 'When off, your movies and episodes start at once.',
      on: 'Pre-rolls play before your movies and episodes.',
      off: 'Your movies and episodes start at once.',
    },
    /** My account › Live TV: what On Now lists. */
    onNow: {
      help: 'What the On Now row lists, on the home screen and the Live TV page of the web player and the Jellyfin apps. Your favorite channels come first.',
      favoritesOnly: 'Favorite channels only',
      favoritesOnlyHelp:
        'On Now lists only your favorite channels. When none of them airs anything, it lists every channel.',
      on: 'On Now lists only your favorite channels.',
      off: 'On Now lists every channel, your favorites first.',
    },
    /** My account › Taste profile. */
    taste: {
      help: 'What Polyfin learned of your taste from the movies and series you finished, watched again, stopped early, liked, disliked, marked as favorites and hid, the latest counting most. Once it knows you well enough, it ranks Top picks for you and orders similar titles and suggestions. It stays on the server: only you see it.',
      notBuilt: 'Not built yet',
      notBuiltHelp: 'Polyfin builds your profile in the background, every hour.',
      certainty: 'How well it knows you',
      builtFrom: (titles: number) => `Built from ${titles === 1 ? '1 title' : `${titles} titles`},`,
      home: 'Top picks for you',
      homeHelp:
        'Favorites and highly rated titles come first. A thumbs down removes a suggestion. Once your profile is ready, genres you often watch at this time of day move up.',
      atThisHour: (genres: string) => 'Genres favored right now include ' + genres,
      belowGate:
        'Finish or like a few more titles to personalize your suggestions. Your favorites and ratings already affect Top picks.',
      facets: {
        genre: 'Genres',
        director: 'Directors',
        cast: 'Cast',
        decade: 'Decades',
        language: 'Languages',
      },
      liked: 'You like',
      disliked: 'You like less',
      vetoed: 'left out of Top picks',
      taglines: 'Tell me why a title is for me',
      taglinesHelp:
        'A title’s page starts with “87% for you · because you like …”, once your profile knows you well enough.',
      taglinesOn: 'Titles now tell why they are for you.',
      taglinesOff: 'Titles no longer tell why they are for you.',
    },
    /** My account › Home rows. */
    homeRows: {
      help: 'The rows the administrator adds to the web player’s home page for you. Turn one off to leave it out of your home page, and out of your libraries in other apps when it is one there too. The web player’s own sections stay in its Settings › Home.',
      empty: 'No home row',
      emptyHelp: 'The administrator added no row to the web player’s home page for you.',
      watchlistKind: 'Your Watchlist playlist',
      playlistsKind: 'A row for each playlist you marked ♥',
      on: (name: string) => `${name} is back on your home page.`,
      off: (name: string) => `${name} is off your home page.`,
    },
    /** My account › Track choices. */
    trackChoices: {
      versions: 'Remember my last version',
      versionsHelp:
        'After you choose and play a version of a movie or episode, show it first on all your devices when available. An administrator’s pin takes priority.',
      seriesGroups: 'Prefer the same release group across episodes',
      seriesGroupsHelp:
        'When you haven’t picked a version, show your most frequently chosen group first. Polyfin looks for its name in the files you chose and played on at least two different episodes of the same series.',
      forgetGroups: 'Forget your release group preferences?',
      forgetGroupsHelp:
        'This clears your group preferences for all series. Your exact choices for movies and episodes stay in place.',
      forgetVersions: 'Forget your version choices?',
      forgetVersionsHelp:
        'Turning this off clears all saved versions and release group preferences. Your audio and subtitle choices stay the same.',
      help: 'When you pick another audio track or other subtitles than those a series or a movie plays by default, its next plays keep that language, on every episode and in whichever version, in every app. This follows “Set audio track based on previous item” and “Set subtitle track based on previous item” in the web player’s playback settings, which are on unless you turned them off.',
      none: 'No track choice is kept.',
      kept: (count: number) =>
        count === 1
          ? 'Track choices are kept for 1 series or movie.'
          : `Track choices are kept for ${count} series and movies.`,
      forget: 'Forget my track choices',
      title: 'Forget your track choices?',
      confirmHelp:
        'Every series and movie plays the tracks your language preferences choose again.',
      confirm: 'Forget',
      forgetting: 'Forgetting…',
      done: 'Your track choices have been forgotten.',
    },
    /** My account › Continue Watching and Hidden titles. */
    watching: {
      resumeHelp:
        'The titles under way in your Continue Watching, for the apps that cannot take one off. Remove takes a title off without changing whether it is played. An import from a tracking service or an app brings it back only with a more recent resume point.',
      hiddenHelp:
        'The titles you hid from your libraries, home rows, searches and similar titles. They still open from a link. In the web player, a title’s ⋮ menu hides it.',
      remove: 'Remove',
      removeLabel: (name: string) => `Remove ${name} from Continue Watching`,
      removed: (name: string) => `${name} is off Continue Watching.`,
      resumeEmpty: 'Nothing under way',
      resumeEmptyHelp: 'The movies and episodes you start show here until you finish them.',
      progress: (position: string, runtime: string) => `${position} of ${runtime}`,
      showAgain: 'Show again',
      showLabel: (name: string) => `Show ${name} again`,
      shown: (name: string) => `${name} is back in your lists.`,
      hiddenEmpty: 'No hidden title',
      hiddenEmptyHelp: 'Hide a title from its ⋮ menu in the web player.',
      hiddenOn: 'Hidden',
      nextUpHelp:
        'The next episode of each series you are watching, as your apps list Next Up. Remove takes a series off Next Up without changing what you watched, until you play one of its episodes or a new one comes out; its page still opens on its next episode. In the web player, a Next Up card’s ⋮ menu does the same.',
      nextUpRemoveLabel: (name: string) => `Remove ${name} from Next Up`,
      nextUpRemoved: (name: string) => `${name} is off Next Up.`,
      nextUpEmpty: 'Nothing up next',
      nextUpEmptyHelp: 'The series you are watching show here with their next episode.',
      nextUpMore: (count: number) =>
        count === 1
          ? 'And 1 more episode, in your apps.'
          : `And ${count} more episodes, in your apps.`,
      nextUpRemovedList: 'Series taken off Next Up',
      nextUpRemovedOn: 'Removed',
      nextUpDroppedList: 'Dropped on a tracking service',
      nextUpDroppedHelp:
        'They come back to Next Up, Upcoming and Continue Watching once you take them off the service’s Dropped list, or play one of their episodes.',
      nextUpDroppedOn: (service: string) => `Dropped on ${service}`,
      nextUpShowLabel: (name: string) => `Show ${name} in Next Up again`,
      nextUpShown: (name: string) => `${name} is back in Next Up.`,
      watchingApps: 'Combine Continue Watching and Next Up in all apps',
      watchingAppsHelp:
        'Keep Continue Watching visible on Home. The row follows your most recent viewing activity. Each next episode uses the date you watched the previous one. Some apps may still show an empty Next Up heading.',
      appsDefault: (state: string) => `Server default (${state})`,
      appsSaved: 'Home layout saved. Refresh Home in your apps.',
      combineContinueWatching: 'Combine the two rows in the web player only',
      combineHelp:
        'Keep both sections enabled in the web player’s Settings › Home. Other apps receive the two lists separately. The combined row shows your most recent activity first.',
      combineOn:
        'Continue Watching and Next Up will share one row when you reopen the web player’s home screen.',
      combineOff: 'Continue Watching and Next Up will appear separately again.',
      withResume: 'Remove from Continue Watching also takes the series off Next Up',
      withResumeHelp:
        'Taking an episode off Continue Watching then takes its series off Next Up too, the same way, until you play one of its episodes or a new one comes out.',
      withResumeOn: 'Remove from Continue Watching now takes the series off Next Up too.',
      withResumeOff: 'Remove from Continue Watching no longer takes the series off Next Up.',
      kinds: {
        movie: 'Movie',
        series: 'Series',
        episode: 'Episode',
        video: 'Home video',
        replay: 'Replay',
      } as Record<string, string>,
    },
    /** My account › Reminders, and the reminder settings under Notifications. */
    reminders: {
      help: 'The Live TV programmes you asked to be reminded of from their page in the web player. Each reminder comes on your targets that chose Programme starting, as long before as you set under Notifications.',
      empty: 'No reminder',
      emptyHelp: 'On the page of a programme to come in the web player, Remind me sets one.',
      everyAiring: (time: string) => `Every airing at about ${time}`,
      next: 'Next ',
      noAiring: 'No airing in the guide',
      delete: 'Delete',
      deleteLabel: (name: string) => `Delete the reminder of ${name}`,
      deleted: (name: string) => `The reminder of ${name} is deleted.`,
      settingsTitle: 'Reminders',
      before: 'Remind me before',
      beforeHelp: 'How long before a programme starts its reminder comes.',
      minutes: (minutes: number) =>
        minutes === 1 ? '1 minute' : minutes === 60 ? '1 hour' : `${minutes} minutes`,
      onApps: 'Also show reminders on my apps',
      onAppsHelp:
        'Each reminder also shows on your Jellyfin apps that accept messages, such as the web player while it is open, as Send a message shows one.',
      noTarget:
        'None of your targets chose Programme starting, and your apps are off: your reminders would reach you nowhere.',
      saved: 'Reminder settings saved.',
    },
    /** How often connected accounts are imported, from the server's setting, in minutes. */
    importEvery: (minutes: number) =>
      minutes < 60
        ? `every ${minutes} minutes`
        : minutes === 60
          ? 'every hour'
          : `every ${minutes / 60} hours`,
    serverImport: {
      description:
        'Bring your played movies and episodes, resume points and favorites over from a Jellyfin, Emby or Plex server you used before, or your movies from your Letterboxd export. They go into your account only, and only add to what Polyfin already has. Nothing is written to the other server.',
      serverKind: 'Server',
      address: 'Server address',
      addressHelp:
        'The address the server opens at in a browser, such as https://jellyfin.example.com: a public address, or one on the local network when an administrator imports.',
      privateNetwork:
        'This server is on a local network address. Only administrators can import from such a server: ask one of them to run the import.',
      name: 'Your user name there',
      password: 'Your password there',
      passwordHelp:
        'Used for this import only, and never kept. Polyfin signs in as you, as the server’s apps do, then signs out. Leave it empty if your account has none.',
      start: 'Import my watch history',
      starting: 'Starting…',
      started: 'The import has started. You can leave this page: it goes on.',
      lastTitle: 'Your last import',
      from: (server: string) => `From ${server}`,
    },
    /** My account › Import from another server, from Plex, signing in to Plex. */
    plexImport: {
      help: 'Sign in to Plex on Plex’s own page, then choose the server. Polyfin reads there, as you, the movies and episodes you played, marked as watched or synced, your resume points and your ratings, and your Plex Watchlist. Polyfin never sees your Plex password: what Plex gives it is used for this import only, then signed out.',
      signIn: 'Sign in with Plex',
      signingIn: 'Asking Plex…',
      approve: 'Sign in to Plex on its page, which opens in a new tab, then come back here.',
      open: 'Open Plex’s sign-in page',
      waiting: 'Waiting for you to sign in to Plex…',
      signedInAs: (name: string) => `Signed in to Plex as ${name}.`,
      profile: 'Plex Home profile',
      profileHelp:
        'The profile whose watch data comes over. A managed profile has no sign-in of its own: choose it here.',
      managed: (name: string) => `${name} (managed)`,
      pin: 'Profile PIN',
      pinHelp: 'The PIN this profile asks for on Plex.',
      useProfile: 'Use this profile',
      switching: 'Switching…',
      server: 'Server',
      serverHelp:
        'The Plex servers this profile reaches. Polyfin reaches the one chosen at the addresses Plex gives for it: the public ones, and those on the local network when an administrator imports.',
      privateNetwork:
        'This server did not answer at a public address, and its other addresses are on a local network. Only administrators can import from such a server: ask one of them to run the import.',
      owned: (name: string) => `${name} (yours)`,
      noServers: 'This profile reaches no Plex server.',
      watchlist: 'Watchlist to my Watchlist',
      watchlistHelp:
        'The movies and shows of your Plex Watchlist go to your Watchlist playlist in Polyfin, a series as its aired episodes. Only what you have not watched yet is added.',
      cancel: 'Cancel',
    },
    /** My account › Import from another server, with Letterboxd's export file. */
    letterboxd: {
      option: 'Letterboxd (export file)',
      help: 'In Letterboxd, open Settings › Import & Export and choose Export your data: Letterboxd gives a ZIP file. Choose it here as it is. Polyfin reads it in memory, and never keeps it.',
      watchedHelp:
        'The movies you watched are marked played, on the latest date your diary gives, as many times as it logs them. Each movie is searched by its name and year in the server’s metadata addons, and kept when they know exactly one movie of that name and year.',
      noSearch:
        'No metadata addon of this server searches movies: no movie of the export can be found. Ask an administrator to add one.',
      /** The same, to an administrator, who adds addons themselves. */
      noSearchAdministrator:
        'No metadata addon of this server searches movies: no movie of the export can be found. Add one under Content › Sources.',
      file: 'Export file',
      fileHelp: 'The ZIP file Letterboxd gives, of 20 MB at most.',
      choose: 'Choose the file',
      chooseAnother: 'Choose another file',
      tooLarge: 'This file is larger than 20 MB: choose the ZIP file Letterboxd gives.',
      watchlist: 'Watchlist to my Watchlist',
      watchlistHelp:
        'The movies of your Letterboxd watchlist go to your Watchlist playlist in Jellyfin apps. Only those you have not started are added.',
      ratings: 'Ratings',
      ratingsHelp:
        'Your stars become your rating out of 10: 3.5 stars is 7. A rating you already have in Polyfin stays.',
      likes: 'Liked movies as favorites',
      likesHelp: 'The movies you liked on Letterboxd become your favorites.',
      /** The same, on an administrator's page importing into a user's account. */
      forUser: {
        watchedHelp:
          'The movies they watched are marked played, on the latest date their diary gives, as many times as it logs them. Each movie is searched by its name and year in the server’s metadata addons, and kept when they know exactly one movie of that name and year.',
        watchlist: 'Watchlist to their Watchlist',
        watchlistHelp:
          'The movies of their Letterboxd watchlist go to their Watchlist playlist in Jellyfin apps. Only those they have not started are added.',
        ratingsHelp:
          'Their stars become their rating out of 10: 3.5 stars is 7. A rating they already have in Polyfin stays.',
        likesHelp: 'The movies they liked on Letterboxd become their favorites.',
      },
      start: 'Import from Letterboxd',
      starting: 'Sending…',
      started: 'The import has started. You can leave this page: it goes on.',
      currentTitle: 'Import in progress',
      lastTitle: 'Last import',
      ownLastTitle: 'Your last import',
      from: 'From a Letterboxd export',
      startedLabel: 'Started',
      endedLabel: 'Ended',
      startedBy: (name: string) => `Started by ${name}`,
      states: { running: 'Running', done: 'Done', failed: 'Failed' },
      problem:
        'Polyfin ran into an error during the import: the server log tells more. What was imported is kept.',
      searching: (searched: number, movies: number) =>
        `Searching the movies: ${searched} of ${movies}.`,
      searchingLabel: 'Movies searched',
      summary: (movies: number, added: string) =>
        `${movies === 1 ? '1 movie' : `${movies} movies`}: ${added}.`,
      played: (count: number) => `${count} marked played`,
      addedToWatchlist: (count: number) => `${count} added to the Watchlist playlist`,
      rated: (count: number) => `${count} rated`,
      favorites: (count: number) => `${count} made favorites`,
      unmatchedHelp:
        'These movies were not imported. Each one is searched by its name and year, and kept only when the server’s metadata addons know exactly one movie of that name and year.',
      reasons: {
        not_found: 'Not found',
        ambiguous: 'Several movies of that name and year',
        search_failed: 'Search failed',
      },
    },
    appImport: {
      description:
        'Bring over what you watched in an app built on addons: the movies and episodes you played with their dates, your resume points, and the app’s library, which goes to your Watchlist playlist in Jellyfin apps, matched by IMDb, TMDB or Kitsu. They only add to what Polyfin already has, and nothing is written to the app.',
      app: 'App',
      apps: { nuvio: 'Nuvio', stremio: 'Stremio' },
      backend: 'Nuvio backend',
      backendHelp:
        'Leave it empty for Nuvio’s own. A self-hosted backend works too, at a public address, or on the local network when an administrator signs in.',
      backendPrivateNetwork:
        'This backend is on a local network address. Only administrators can sign in to such a backend.',
      email: 'Email',
      password: 'Password',
      passwordHelp:
        'Used to read the account only, and never kept. Polyfin signs in as Nuvio’s apps do, reads the account, then signs out, unless you stay connected.',
      signIn: 'Sign in to Nuvio',
      signingIn: 'Signing in…',
      chooseTitle: 'Choose what to import',
      chooseHelp: {
        nuvio:
          'Nuvio keeps a history for each profile: choose the one to import. Polyfin keeps what it read for a few minutes only.',
        stremio:
          'Stremio keeps a history for each profile, or one for the whole account without profiles: choose the one to import. Polyfin keeps what it read for a few minutes only.',
      },
      stayConnected: 'Stay connected',
      stayConnectedHelp: {
        nuvio: (every: string) =>
          `Polyfin keeps the session, never your password, and imports the profile you choose again ${every}. The session is encrypted when the server has a POLYFIN_SECRET_KEY, and stored as is otherwise. It only reads the account. You can disconnect at any time.`,
        stremio: (every: string) =>
          `Polyfin keeps the auth key, and for a profile with a PIN that profile’s session, never the PIN, and imports the profile you choose again ${every}. They are encrypted when the server has a POLYFIN_SECRET_KEY, and stored as is otherwise. It only reads the account. You can disconnect at any time. Stremio’s terms forbid extracting its data by automated means: reading your account ${every} makes that grey area more pronounced than a one-off import.`,
      },
      unencrypted:
        'This server has no secret key: a sign-in kept to stay connected would be stored unencrypted.',
      unencryptedAdministrator:
        'This server has no POLYFIN_SECRET_KEY: a sign-in kept to stay connected would be stored unencrypted. Set the key, then restart Polyfin, to encrypt it.',
      unencryptedDocs: 'Stored keys and tokens',
      staysConnected: (every: string) =>
        `You stay connected: this profile is imported again ${every}, the same way. Addons are installed now only.`,
      wholeAccount: 'The whole account',
      profile: 'Profile',
      profileNumber: (id: string) => `Profile ${id}`,
      profileCounts: (played: number, resumes: number, library: number) =>
        `${played} watched, ${resumes === 1 ? '1 resume point' : `${resumes} resume points`}, ${library} in the library.`,
      lockedProfile: (name: string) => `${name} (PIN)`,
      pin: 'PIN',
      pinHelp:
        'This profile asks for its PIN. Polyfin sends it to Stremio only, to open the profile, and never keeps it.',
      unlock: 'Open this profile',
      unlocking: 'Opening…',
      addons: 'Addons',
      addonsHelp:
        'Each addon ticked becomes one of the account’s own addons, under My sources. Its address may hold settings and keys: Polyfin never shows it whole.',
      addonsOff: 'Own addons are turned off for this account: the app’s addons are not offered.',
      addonsParental:
        'Parental control applies to this account: its own addons are kept but not used, so the app’s addons are not offered.',
      noAddons: 'This profile has no addon.',
      back: 'Sign in again',
      start: 'Import this profile',
      starting: 'Starting…',
      started: 'The import has started. You can leave this page: it goes on.',
      currentTitle: 'Import in progress',
      lastTitle: 'Last import',
      ownLastTitle: 'Your last import',
      from: (app: string, profile: string) =>
        profile === '' ? `From ${app}` : `From ${app}, profile ${profile}`,
      startedLabel: 'Started',
      endedLabel: 'Ended',
      startedBy: (name: string) => `Started by ${name}`,
      states: { running: 'Running', done: 'Done', failed: 'Failed' },
      problem:
        'Polyfin ran into an error during the import: the server log tells more. What was imported is kept.',
      read: (count: number) => (count === 1 ? '1 title read.' : `${count} titles read.`),
      counts: (read: number, played: number, resumed: number, watchlist: number) =>
        `${read === 1 ? '1 title read' : `${read} titles read`}: ${played} marked played, ${resumed === 1 ? '1 resume point' : `${resumed} resume points`}, ${watchlist} added to the Watchlist playlist.`,
      unmatchedHelp:
        'These titles were not imported: the app names them by an identifier Polyfin does not match, or no Polyfin title has it. For a series, the app may also tell the episodes watched by their place in a list of episodes that Polyfin’s addons list otherwise.',
      reasons: {
        other_identifier: 'Not an IMDb, TMDB, Kitsu or MyAnimeList identifier',
        not_found: 'Not in Polyfin',
        episode_list: 'Its episodes do not match Polyfin’s list: none was marked played',
      },
      addonInstalled: 'added',
      addonWaiting: 'waiting',
      addonProblems: {
        not_allowed: 'not added: own addons were turned off',
        exists: 'installed already',
        invalid_address: 'not added: not an addon’s address',
        private_network:
          'not added: on a local network, which only an administrator’s import reaches',
        unreachable: 'not added: the addon did not answer',
        invalid_manifest: 'not added: not an addon',
        internal: 'not added: Polyfin ran into an error',
      },
      stremio: {
        way: 'Sign in with',
        ways: { link: 'A link code', password: 'Email and password', key: 'An auth key' },
        linkHelp:
          'Polyfin asks Stremio for a code, as Stremio’s TV apps do. You approve it in a browser where you are signed in to Stremio: this works however your account signs in, Facebook and Apple included, and Polyfin never sees your password.',
        getCode: 'Get a link code',
        gettingCode: 'Asking Stremio…',
        codeLabel: 'Link code',
        approve:
          'Open the link in a browser where you are signed in to Stremio, check that it shows this code, and approve it.',
        openLink: 'Open the link',
        waiting:
          'Waiting for your approval. The code lasts 5 minutes; once you approve it, Polyfin reads the account, then signs out, unless you stay connected.',
        cancel: 'Cancel',
        email: 'Email',
        password: 'Password',
        passwordHelp:
          'Used to read the account only, and never kept. Polyfin signs in as Stremio’s apps do, reads the account, then signs out, unless you stay connected. An account made with Facebook or Apple has no password: use a link code.',
        signIn: 'Sign in to Stremio',
        signingIn: 'Signing in…',
        key: 'Auth key',
        keyHelp:
          'The key Stremio’s web app keeps once you sign in: in your browser’s console there, JSON.parse(localStorage.getItem("profile")).auth.key gives it. Used to read the account, and kept only if you stay connected. Polyfin never signs it out, which would sign your browser out.',
        readKey: 'Read the account',
        reading: 'Reading…',
      },
      connections: {
        title: 'Connected apps',
        help: (every: string) =>
          `Imported ${every}, the way they were first imported: the same profile, without their addons. Polyfin only reads them.`,
        connectedAs: 'Connected as ',
        connected: 'Connected',
        connectedOn: (date: string) => ` since ${date}`,
        connectedBy: (name: string) => ` by ${name}`,
        status: {
          connected: 'Connected',
          importing: 'Importing',
          paused: 'Paused',
          stopped: 'Sign in again',
        },
        never: 'Not imported yet.',
        lastImport: 'Last import ',
        colon: ': ',
        nextImport: 'Next import ',
        paused:
          'The server no longer lets users import their watch history: this connection is paused until it does.',
        stopped: (app: string) =>
          `${app} refused the sign-in Polyfin kept: nothing is imported until you sign in again below, with Stay connected ticked. Disconnecting forgets it.`,
        problems: {
          unreachable: (app: string) =>
            `${app} did not answer at the last import. The next one tries again.`,
          rate_limited: (app: string) =>
            `${app} asked Polyfin to wait at the last import. The next one tries again.`,
          unexpected: (app: string) =>
            `${app} answered the last import in a way this version of Polyfin does not read. The next one tries again.`,
          profile_missing: (app: string) =>
            `The profile imported is no longer in the ${app} account. Sign in again to choose another.`,
          profile_locked: (app: string) =>
            `The profile imported now asks for a PIN, or another one, in ${app}. Sign in again to choose it with its PIN.`,
          sign_in_refused: (app: string) => `${app} refused the sign-in Polyfin kept.`,
          internal: () =>
            'Polyfin ran into an error during the last import: the server log tells more. The next one tries again.',
        },
        importNow: 'Import now',
        importing: 'Importing…',
        disconnect: 'Disconnect',
        disconnectTitle: (app: string) => `Disconnect ${app}?`,
        disconnectBody: (app: string) =>
          `Polyfin stops importing this ${app} account and forgets what it kept to read it, after signing out the session it opened. An auth key you pasted is only forgotten. What was imported stays.`,
        disconnected: (app: string) => `${app} disconnected.`,
      },
    },
    sharedLinksHelp:
      'Share a movie or an episode with someone who has no account: they watch it in their browser through a link that expires, and count among your playbacks at once.',
    statisticsHelp:
      'What you watched and listened to on this server: hours, titles, songs, apps and devices, and your recent playbacks and listens.',
    notificationsHelp:
      'Where Polyfin tells you of new episodes of the series you follow, your recordings and playbacks, your connections that stop, your account’s blocks and its sign-ins on new devices, reminds you of the programmes you chose, and sends you your weekly summary and your month and year in review.',
    devicesHelp:
      'The apps signed in with your account. A device you sign out asks for your password the next time it opens.',
    passwordHelp: 'Changing your password signs out all your Jellyfin devices.',
    currentPassword: 'Current password',
    ownerPassword:
      'This session comes from the web player’s sign-in: enter your password to make this change.',
    newPassword: 'New password',
    confirmPassword: 'Confirm new password',
    changePassword: 'Change password',
    changingPassword: 'Changing…',
    passwordChanged: 'Your password has been changed.',
    /** My account › Identity provider: the account's link to its owner's account there. */
    provider: {
      help: (name: string) =>
        `Once your account is linked to your account at ${name}, “Sign in with ${name}” opens it, in this admin app and in the web player.`,
      linked: 'Linked',
      notLinked: 'Not linked',
      link: (name: string) => `Link with ${name}`,
      otherAddress: 'A link starts at the server’s public address. Open this page there:',
      taken:
        'The link was not made: your account at the provider is linked to another account here, or this account is linked to someone else.',
    },
    /** My account › Two-step sign-in, and its steps at sign-in. */
    twoStep: {
      help: 'After your password, this admin app asks for a code from an authenticator app on your phone. Jellyfin apps cannot ask for one: once it is on, they sign in with Quick Connect, which you approve here, and your password alone no longer signs in to them. The apps and browsers signed in already stay signed in.',
      off: 'Off',
      on: 'On',
      offText: 'Your password alone signs you in.',
      onText: 'You sign in with your password, then a code from your authenticator app.',
      required:
        'Administrators must use two-step sign-in on this server. Turn it on now, or you will be asked to at your next sign-in.',
      requiredOn: 'Administrators must use two-step sign-in on this server: it stays on.',
      unreadable:
        'POLYFIN_SECRET_KEY can no longer read the key of your authenticator app, as after a restore under another key: only your recovery codes sign you in. Turn two-step sign-in off with your password, then on again.',
      turnOn: 'Turn on',
      starting: 'Preparing…',
      scan: 'Scan this QR code with your authenticator app, or enter the key by hand. Polyfin made the code itself: the key goes nowhere else.',
      qrLabel: 'QR code of the key, for your authenticator app',
      key: 'Key',
      openInApp: 'Open in an authenticator app on this device',
      code: 'Code from the app',
      codeHelp: 'The 6-digit code the app shows for Polyfin. It changes every 30 seconds.',
      confirm: 'Turn on',
      confirming: 'Checking…',
      turnedOn: 'Two-step sign-in is on.',
      recoveryTitle: 'Your recovery codes',
      recoveryHelp:
        'Each code signs you in once, in place of a code from your app, should you lose your phone. Keep them somewhere safe, such as a password manager: they are shown only now.',
      copy: 'Copy the codes',
      copied: 'The codes are copied.',
      copyFailed: 'The codes could not be copied: select them and copy them by hand.',
      saved: 'I saved them',
      codesLeft: (n: number) => (n === 1 ? '1 recovery code left' : `${n} recovery codes left`),
      newCodes: 'New recovery codes',
      newCodesTitle: 'Make new recovery codes?',
      newCodesText: 'The new codes void the former ones.',
      making: 'Making…',
      turnOff: 'Turn off',
      turnOffTitle: 'Turn two-step sign-in off?',
      turnOffText: 'Your password alone then signs you in, here and in Jellyfin apps.',
      turningOff: 'Turning off…',
      turnedOff: 'Two-step sign-in is off.',
      confirmWith: 'Confirm with',
      withCode: 'A code',
      withPassword: 'My password',
      codeOrRecovery: 'Code from the app, or a recovery code',
      password: 'Password',
    },
    tracking: {
      title: 'Tracking',
      description:
        'Connect the services that keep track of what you watch and listen to. Polyfin tells each connected service the movies and episodes you watch, or the songs you play, in your Jellyfin apps.',
      loading: 'Loading tracking services…',
      status: {
        connected: 'Connected',
        notConnected: 'Not connected',
        waiting: 'Waiting for the code',
        waitingSignIn: 'Waiting for you',
        reconnect: 'Needs connecting again',
        unreachable: 'Retrying',
        appRefused: 'App refused',
      },
      /** To an administrator: the services the server has no app for, which members do not see. */
      notSetUp: (names: string, count: number) =>
        count === 1
          ? `${names} is not set up on this server yet: add its app in the settings to connect it here.`
          : `${names} are not set up on this server yet: add their apps in the settings to connect them here.`,
      openSettings: 'Open Settings › Tracking',
      setUpApp: (name: string) => `Set up the ${name} app`,
      codeIntro: (name: string) =>
        `Connect your ${name} account: Polyfin gives you a code to enter on the ${name} site.`,
      keyIntro: (name: string) => `Connect your ${name} account with your ${name} API key.`,
      signInIntro: (name: string) =>
        `Connect your ${name} account: sign in on the ${name} site and allow Polyfin to scrobble the songs you play.`,
      tokenIntro: (name: string) =>
        `Connect your ${name} account with your ${name} user token, to have the songs you play scrobbled.`,
      keyLabel: (name: string) => `${name} API key`,
      tokenLabel: (name: string) => `${name} user token`,
      savedKeyHelp: 'Only you can show it. To use another key, disconnect, then connect again.',
      keyHelp: {
        mdblist: 'Find it on mdblist.com, in Preferences, under API key.',
        publicmetadb: 'Find it in your PublicMetaDB account.',
        listenbrainz: 'Find it on listenbrainz.org, in your settings, under User token.',
      },
      connect: 'Connect',
      connecting: 'Connecting…',
      checking: 'Checking the key…',
      reconnect: 'Connect again',
      newCode: 'Get a new code',
      signInAgain: 'Start again',
      enterCode: (site: string) => `Go to ${site}, sign in, and enter this code:`,
      codeLabel: 'Code to enter',
      openSite: (site: string) => `Open ${site}`,
      waiting: 'This page updates by itself once you have entered it.',
      expires: (when: string) => `The code expires ${when}.`,
      codeEnded:
        'The code expired or was refused before it was entered. Get a new code to try again.',
      signInStep: (site: string) =>
        `Go to ${site}, sign in if asked, and allow Polyfin to use your account.`,
      signInWaiting: 'This page updates by itself once you have allowed it.',
      signInExpires: (when: string) => `This request expires ${when}.`,
      signInEnded: 'Polyfin was not allowed in time, or was refused. Start again to try once more.',
      pinIntro: (name: string) =>
        `Connect your ${name} lists: allow Polyfin on the ${name} site, then paste here the code it shows you.`,
      redirectIntro: (name: string) =>
        `Connect your ${name} list: allow Polyfin on the ${name} site, which brings you back here.`,
      pinStep: (site: string) =>
        `Go to ${site}, sign in if asked, allow Polyfin, then copy the code it shows you here.`,
      redirectStep: (site: string) =>
        `Go to ${site}, sign in if asked, and allow Polyfin: it brings you back here once done.`,
      codeField: (name: string) => `${name} code`,
      codeFieldHelp: (name: string) => `The code ${name} shows once you allow Polyfin.`,
      addressField: 'Address or code',
      addressFieldHelp: (name: string) =>
        `If your browser could not open the page ${name} sent it to, copy that page’s address from the address bar here.`,
      pasteEnded: 'This request expired before Polyfin was allowed. Start again to try once more.',
      invalidCode: (name: string) =>
        `${name} did not accept this code, or it is for an earlier request. Start again to get a new one.`,
      tokenExpires: (date: string) => `, until ${date}`,
      returning: (name: string) => `Connecting your ${name} account…`,
      connectedAs: 'Connected as ',
      connectedWithKey: 'Connected with your API key',
      connected: 'Connected',
      connectedOn: (date: string) => ` on ${date}`,
      lastSent: ', last sent ',
      nothingSent: ', nothing sent yet',
      connectedToast: (name: string) => `${name} connected.`,
      disconnectedToast: (name: string) => `${name} disconnected.`,
      problemReconnect: (name: string) =>
        `${name} no longer accepts this connection, so nothing is sent to it. Connect again to start sending what you watch.`,
      problemUnreachable: (name: string) =>
        `${name} could not be reached lately. Polyfin keeps trying, and sends what you watched once it answers.`,
      disconnect: 'Disconnect',
      disconnectTitle: (name: string) => `Disconnect ${name}?`,
      disconnectBody: (name: string) =>
        `Polyfin stops telling it what you watch. What it already has stays on ${name}.`,
      invalidKey: (name: string) =>
        `${name} did not accept this key. Copy it again from your ${name} account.`,
      invalidToken: (name: string) =>
        `${name} did not accept this token. Copy it again from your ${name} settings.`,
      serviceUnreachable: (name: string) =>
        `${name} could not be reached. Try again in a few minutes.`,
      notAvailable: (name: string) =>
        `${name} is not set up on this server: an administrator has to add the ${name} app first.`,
      appRefused: (name: string) =>
        `${name} refused this server’s app. An administrator has to check its credentials under Settings › Tracking.`,
      traktCodeEnded:
        'The code expired, or Trakt refused it. If Trakt refused your sign-in, check two things: an administrator has added your Trakt username to this server’s Trakt app, under Members; and, on a free Trakt account, no other app is connected, as Trakt allows only one (disconnect it on Trakt under Settings › Connected apps, or use Trakt VIP). Then get a new code.',
      traktAppRefused:
        'Trakt refused this sign-in. Check that an administrator added your Trakt username to this server’s Trakt app, under Members, and that your free Trakt account has no other app connected, as Trakt allows only one. If neither applies, an administrator has to check the app’s credentials under Settings › Tracking.',
      history: {
        toggle: (name: string) => `Import my ${name} history`,
        toggleHelp: (name: string, every: string) =>
          `Marks played in Polyfin what you watched on ${name}, and picks up where you stopped, so Continue Watching and Next Up match. Imported ${every}; nothing is sent back to ${name}.`,
        listsToggle: (name: string) => `Import my ${name} lists`,
        listsToggleHelp: (name: string, every: string) =>
          `Marks played in Polyfin the episodes your ${name} lists count watched: up to each entry’s progress for Watching, On hold and Dropped, all of them for Completed. Imported ${every}; it only adds.`,
        listCounts: (played: number, unmapped: number) =>
          `${played === 1 ? '1 title' : `${played} titles`} marked played, ${unmapped === 1 ? '1 title' : `${unmapped} titles`} not found in Polyfin.`,
        importNow: 'Import now',
        importing: 'Importing…',
        importingStatus: 'Importing your history…',
        never: 'Not imported yet.',
        lastImport: 'Last import',
        colon: ': ',
        nextImport: 'Next import',
        counts: (played: number, resumed: number, unmapped: number) =>
          `${played === 1 ? '1 title' : `${played} titles`} marked played, ${resumed === 1 ? '1 resume point' : `${resumed} resume points`}, ${unmapped === 1 ? '1 title' : `${unmapped} titles`} not found in Polyfin.`,
        problem: {
          reconnect: (name: string) =>
            `${name} refused the connection during the last import. Connect again to import your history.`,
          unreachable: (name: string) =>
            `${name} could not be read whole during the last import. What was read was imported; the next import tries again.`,
          rate_limited: (name: string) =>
            `${name} asked Polyfin to wait during the last import. What was read was imported; the next import tries again.`,
        },
        watchlist: {
          lists: {
            trakt: 'watchlist',
            mdblist: 'watchlist',
            simkl: 'Plan to Watch list',
            anilist: 'Plan to Watch list',
            myanimelist: 'Plan to Watch list',
            publicmetadb: 'Watchlist',
          },
          toggle: (name: string, list: string) => `Import my ${name} ${list}`,
          toggleHelp: (name: string, list: string) =>
            `Puts the movies and series of your ${name} ${list} in your Watchlist playlist in Jellyfin apps, with each import, a series as its aired episodes. Only what you have not watched yet is added. What you started stays. A title ${name} no longer lists leaves it, unless you started it or added it yourself. Nothing is sent back to ${name}.`,
          syncToggle: (name: string, list: string) => `Sync my ${name} ${list}`,
          syncHelp: (name: string, list: string) =>
            `Puts the movies and series of your ${name} ${list} in your Watchlist playlist in Jellyfin apps, with each import, a series as its aired episodes. From when you turn this on, the movies and series you add to or take off your Watchlist playlist yourself are sent to it. A series leaves it only once none of its episodes is left. Moving entries, watching a title or deleting the playlist changes nothing there.`,
          simklNote:
            'A title Simkl lists as watching, completed, on hold or dropped is left as it is.',
          full: (name: string) =>
            `${name} refused the last title sent: your ${name} watchlist is full. Make room there; this clears once a change goes through.`,
          counts: (added: number, unmapped: number) =>
            `${added} added to the Watchlist playlist, ${unmapped === 1 ? '1 title' : `${unmapped} titles`} not found in Polyfin.`,
          added: (added: number) => `${added} added to the Watchlist playlist.`,
        },
        ratings: {
          toggle: 'Sync my ratings',
          toggleHelp: (name: string) =>
            `Sends the ratings you give movies and series to ${name} as your scores, and gives your unrated titles your ${name} scores with each import. A series ${name} splits into several entries is skipped.`,
          counts: (rated: number, skipped: number) =>
            `${rated === 1 ? '1 title' : `${rated} titles`} rated, ${skipped === 1 ? '1 rating' : `${skipped} ratings`} skipped.`,
        },
      },
    },
  },
  /** My account › IPTV apps: the links that give an IPTV app a playlist and a guide, and Xtream sign-ins. */
  iptvLinks: {
    help: 'Links and sign-ins that give an IPTV app your Live TV channels: a playlist link gives a playlist and its guide, an Xtream sign-in the channels with the movies and series of your libraries. The app plays each through Polyfin, as one of your playbacks at once.',
    off: 'You cannot make links for IPTV apps now: an administrator turned them off for this server or for your account. Your links do not work meanwhile.',
    userEmpty: 'This user has no link for an IPTV app.',
    empty: 'No link for an IPTV app',
    emptyHelp: 'Make a playlist link or an Xtream sign-in, then enter it in the app.',
    create: 'Make a link',
    nameLabel: 'Device',
    nameHelp: 'The TV or device the app runs on, to tell its link apart.',
    submit: 'Create link',
    creating: 'Creating…',
    createdTitle: 'Link created',
    createdNotice:
      'Give these addresses to the app. Anyone with them can watch your channels until you revoke the link. Copy them now: they are shown this once.',
    playlist: 'Playlist (M3U)',
    guide: 'Guide (XMLTV)',
    kindLabel: 'Kind',
    kinds: { iptv: 'Playlist link', xtream: 'Xtream sign-in' },
    kindHelp: {
      iptv: 'A playlist (M3U) of your Live TV channels and their guide (XMLTV), for apps that read playlists.',
      xtream:
        'A server, a user name and a password for apps that speak the Xtream API: your channels and their guide, with the movies and series of your libraries.',
    },
    kindFull: (max: number) =>
      `You have ${max} of these, the most you may keep: revoke one to make another.`,
    xtreamCreatedTitle: 'Xtream sign-in created',
    xtreamCreatedNotice:
      'Enter these in the app. Anyone with them can watch your channels, movies and series until you revoke the sign-in. Copy the password now: it is shown this once.',
    server: 'Server',
    userName: 'User name',
    password: 'Password',
    copyServer: 'Copy the server address',
    copyUserName: 'Copy the user name',
    copyPassword: 'Copy the password',
    copyPlaylist: 'Copy the playlist address',
    copyGuide: 'Copy the guide address',
    copied: 'Copied.',
    copyFailed: 'It could not be copied. Select it and copy it by hand.',
    done: 'Done',
    made: 'Made',
    lastUsed: 'last used',
    neverUsed: 'never used',
    revoke: 'Revoke',
    revokeLabel: (name: string) => `Revoke the link for ${name}`,
    revokeTitle: 'Revoke this link?',
    revokeConfirm: 'The app can no longer read the playlist or the guide, and what it plays stops.',
    revokeXtreamConfirm: 'The app can no longer sign in, and what it plays stops.',
    revoking: 'Revoking…',
    revoked: 'The link is revoked.',
    full: (max: number) =>
      `You have ${max} playlist links and ${max} Xtream sign-ins, the most you may keep: revoke one to make another.`,
  },
  /** My account › Stremio apps: the links that give a Stremio or Nuvio app an addon. */
  stremioLinks: {
    help: 'Links that give a Stremio or Nuvio app an addon of the movies, series, recordings and channels you have on this server. The app plays them through Polyfin, as one of your playbacks at once.',
    off: 'You cannot make links for Stremio apps now: an administrator turned them off for this server or for your account. Your links do not work meanwhile.',
    userEmpty: 'This user has no link for a Stremio app.',
    empty: 'No link for a Stremio app',
    emptyHelp: 'Make a link, then install its addon in the app.',
    create: 'Make a link',
    nameLabel: 'Device',
    nameHelp: 'The phone, TV or computer the app runs on, to tell its link apart.',
    submit: 'Create link',
    creating: 'Creating…',
    createdTitle: 'Link created',
    createdNotice:
      'Install this addon in the app. Anyone with its address can browse and play your titles until you revoke the link. Copy it now: it is shown this once.',
    address: 'Addon address for Stremio apps',
    copy: 'Copy the address',
    install: 'Install in Stremio',
    nuvioAddress: 'Addon address for Nuvio apps',
    nuvioHelp:
      'Nuvio apps install this address: the same addon, without the catalogs of collections they cannot open.',
    nuvioInstall: 'Install in Nuvio',
    collectionsAddress: 'Collections for Nuvio apps',
    collectionsHelp:
      'Nuvio apps show the collections they import as rows of folders. Nuvio TV imports this address; on Nuvio Mobile, open it in a browser and paste what it shows, which replaces the app’s collections.',
    https:
      'Stremio apps install an addon only from an https:// address, unless they run on this server’s own machine. Ask an administrator for an https:// Public address, or, in an app on this server’s machine, use this address with 127.0.0.1 as its host.',
    copied: 'Address copied.',
    copyFailed: 'The address could not be copied. Select it and copy it by hand.',
    done: 'Done',
    made: 'Made',
    lastUsed: 'last used',
    neverUsed: 'never used',
    revoke: 'Revoke',
    revokeLabel: (name: string) => `Revoke the link for ${name}`,
    revokeTitle: 'Revoke this link?',
    revokeConfirm: 'The app can no longer list or play your titles, and what it plays stops.',
    revoking: 'Revoking…',
    revoked: 'The link is revoked.',
    full: (max: number) =>
      `You have ${max} links, the most you may keep: revoke one to make another.`,
  },
  /** My account › Music apps: the app passwords that sign music apps of the Subsonic API in. */
  appPasswords: {
    help: 'App passwords let music apps of the Subsonic API play your music through Polyfin. Each app signs in with your user name and a password of its own, never your account’s password. What it plays counts among your playbacks at once.',
    off: 'You cannot make app passwords now: an administrator turned music apps off for this server or for your account. Your app passwords do not work meanwhile.',
    userEmpty: 'This user has no app password.',
    empty: 'No app password',
    emptyHelp:
      'Make a password, then sign the app in with the server’s address, your user name and the password.',
    create: 'Make a password',
    nameLabel: 'Device',
    nameHelp: 'The phone or device the app runs on, to tell its password apart.',
    submit: 'Create password',
    creating: 'Creating…',
    createdTitle: 'Password created',
    createdNotice:
      'Sign the app in with these. Anyone with the password and your user name can play your music until you revoke it. Copy the password now: it is shown this once.',
    server: 'Server address',
    userName: 'User name',
    password: 'Password',
    passwordHint: 'Type it with or without the spaces, in capitals or not.',
    copyServer: 'Copy the server address',
    copyUserName: 'Copy the user name',
    copyPassword: 'Copy the password',
    copied: 'Copied.',
    copyFailed: 'It could not be copied. Select it and copy it by hand.',
    done: 'Done',
    made: 'Made',
    lastUsed: 'last used',
    neverUsed: 'never used',
    revoke: 'Revoke',
    revokeLabel: (name: string) => `Revoke the app password for ${name}`,
    revokeTitle: 'Revoke this app password?',
    revokeConfirm:
      'The app can no longer sign in, and Polyfin stops sending what it plays within 15 seconds.',
    revoking: 'Revoking…',
    revoked: 'The app password is revoked.',
    full: (max: number) =>
      `You have ${max} app passwords, the most you may keep: revoke one to make another.`,
  },
  /** My account › Shared links, and the Shared links of a user's page. */
  shareLinks: {
    share: 'Share a title',
    off: 'You cannot make share links now: an administrator turned them off for this server or for your account. Links still active do not play meanwhile.',
    empty: 'No shared link',
    emptyHelp:
      'Share a title gives a movie or an episode through a link. In the web player, a movie’s or an episode’s page has Share too.',
    userEmpty: 'This user has no shared link.',
    expiresLabel: 'Expires',
    expiredLabel: 'Expired',
    revokedLabel: 'Revoked',
    plays: (count: number) => (count === 1 ? '1 play' : `${count} plays`),
    viewers: (count: number) => (count === 1 ? '1 viewer at once' : `${count} viewers at once`),
    states: { active: 'Active', expired: 'Expired', revoked: 'Revoked' },
    revoke: 'Revoke',
    revokeLabel: (title: string) => `Revoke the link to ${title}`,
    revokeTitle: 'Revoke this shared link?',
    revokeConfirm:
      'The link stops working at once, and whoever watches through it stops within seconds.',
    revoking: 'Revoking…',
    revoked: 'The shared link is revoked.',
    search: 'Search your libraries',
    searchHelp: 'A movie, or a series to pick one of its episodes.',
    searchButton: 'Search',
    searching: 'Searching…',
    noTitles: 'No movie or series found.',
    titlesFound: (term: string) => `Titles found for ${term}`,
    pickTitle: (name: string, details: string) => `Share ${name}, ${details}`,
    episodesOf: (series: string) => `Episodes of ${series}`,
    noEpisodes: 'This series has no episode you can share.',
    back: 'Back to the results',
    chosen: 'Title',
    change: 'Change',
    expires: 'Expires after',
    expiresHelp: 'Nobody can open the link after that. You can revoke it sooner.',
    after: (hours: number) =>
      hours === 1 ? '1 hour' : hours === 24 ? '1 day' : `${hours / 24} days`,
    viewersLabel: 'Viewers at once',
    viewersHelp:
      'How many people may watch through the link at the same time. Each counts as one of your playbacks at once.',
    submit: 'Create link',
    creating: 'Creating…',
    createdTitle: 'Link created',
    createdNotice: (title: string) =>
      `Anyone with this link can watch ${title} in a browser, without an account, until it expires. Copy it now: it is shown this once.`,
    copy: 'Copy the link',
    copied: 'Link copied.',
    copyFailed: 'The link could not be copied. Select it and copy it by hand.',
    done: 'Done',
  },
  resetPreferences: {
    button: 'Reset my preferences',
    title: 'Reset your preferences?',
    help: 'What you chose yourself goes back to the server’s defaults:',
    metadataLanguage: 'Metadata language: The server’s',
    webTheme: 'Web player theme: The server’s, unless your administrator chose yours',
    audioRegion: 'Audio region: None',
    homeRows: 'Home rows: every row is shown again',
    separateWatchingRows:
      'Use the server default for Continue Watching and Next Up and clear the web-only choice',
    nextUpWithResume: 'Remove from Continue Watching: leaves Next Up as it is',
    onNowFavoritesOnly:
      'Favorite channels only: off, On Now lists every channel, your favorites first',
    trackChoices: 'Forget all track and version choices and turn off version memory',
    appPreferences:
      'The preferences Jellyfin apps saved in your account: audio and subtitle languages and mode, home screen and display preferences',
    browserSettings:
      'The web player’s settings kept in each browser, such as its display theme, custom CSS, screensaver and backdrops: forgotten the next time the web player loads there',
    kept: 'What you watched, your favorites, your resume points, your connections and imports stay.',
    confirm: 'Reset',
    resetting: 'Resetting…',
    done: 'Your preferences have been reset.',
  },
  /** The titles an import did not find, kept for each source, and their links to IMDb or TMDB. */
  importTitles: {
    notFound: (count: number) => (count === 1 ? '1 title not found' : `${count} titles not found`),
    linkedCount: (count: number) => (count === 1 ? '1 title linked' : `${count} titles linked`),
    title: (source: string) => `Titles not found: ${source}`,
    help: 'Link one to its title on IMDb or TMDB: what it would import is added at once, and again at each later import.',
    none: 'No title is left in this list.',
    /** Why a tracking service's title was not found. */
    trackerReasons: {
      not_found: 'Not in Polyfin',
      not_mapped: 'Not identified by Polyfin',
    },
    morePlaces: (count: number) => `and ${count} more`,
    fieldLabel: (title: string) => `Link ${title} to`,
    fieldHint: 'An IMDb or TMDB id, or the title’s address on IMDb or TMDB',
    placeholder: 'tt1234567, tmdb:123…',
    link: 'Link',
    linkedTo: (title: string, by: string | null) =>
      by === null ? `Linked to ${title}.` : `Linked to ${title} by ${by}.`,
    marksStay: 'Removing the link stops it at later imports. Marks already set stay.',
    unlink: 'Remove the link',
    linked: (title: string, target: string) => `${title} is linked to ${target}.`,
    unlinked: (title: string) => `The link of ${title} is removed. Marks already set stay.`,
    errors: {
      invalid_target:
        'Enter an IMDb id (tt…), a TMDB id, or the address of a title on IMDb or TMDB.',
      kind_mismatch:
        'This title is of another kind: link a movie to a movie, and a series or an episode to a series.',
      target_not_found: 'No title has this TMDB id.',
    },
    /** The section of a user's page, for an administrator. */
    sectionTitle: 'Titles not found',
    sectionHelp:
      'The titles this user’s imports did not find, by import. Link one to its title on IMDb or TMDB: it applies at once, and again at later imports.',
    sectionNone: 'Their imports found every title.',
  },
  /** My account › Playlists: imports of playlists, their preview, and those that follow their source. */
  playlistImports: {
    help: 'Import a playlist from a file, ListenBrainz, Last.fm or Spotify. Polyfin looks for each song in this server’s music folders, then in its music addons: only songs it finds there are added. You check what it found before the playlist is saved, and a playlist from a service can follow it, daily or weekly.',
    newTitle: 'Import a playlist',
    source: 'From',
    sources: {
      file: 'A file',
      listenbrainz: 'ListenBrainz',
      lastfm: 'Last.fm',
      spotify: 'Spotify',
    },
    forUser: 'Playlist of',
    forUserHelp:
      'As an administrator, you can import a playlist for another user: it becomes theirs.',
    myself: (name: string) => `${name} (you)`,
    file: 'CSV or XSPF file',
    fileHelp: (size: string) =>
      `A CSV file with a title and an artist column, and optionally album, duration and ISRC, or an XSPF playlist; ${size} at most.`,
    choose: 'Choose a file',
    chooseAnother: 'Choose another file',
    tooLarge: (size: string) => `This file is larger than ${size}.`,
    import: 'Import',
    importing: 'Importing…',
    started: 'Import started. Polyfin looks for its songs.',
    listenBrainzUser: 'ListenBrainz user name or playlist link',
    listenBrainzHelp:
      'A user name lists their public playlists and those ListenBrainz made for them. A playlist’s link imports it at once. Private playlists cannot be read.',
    findPlaylists: 'Find playlists',
    noPlaylists: 'No public playlist was found.',
    lastFmUser: 'Last.fm user name',
    lastFmWhat: 'Songs',
    lastFmLoved: 'Loved tracks',
    lastFmTop: 'Top tracks',
    lastFmPeriod: 'Period',
    lastFmPeriods: {
      overall: 'All time',
      '7day': 'Last 7 days',
      '1month': 'Last month',
      '3month': 'Last 3 months',
      '6month': 'Last 6 months',
      '12month': 'Last 12 months',
    } as Record<string, string>,
    lastFmCount: 'How many',
    lastFmHelp:
      'Polyfin asks Last.fm with this server’s API key, one request a second. A playlist of a thousand songs takes a few seconds to read.',
    lastFmOff:
      'Last.fm is not set up on this server: an administrator saves its API key under Settings › Tracking.',
    spotifyOff:
      'Spotify is not set up on this server: an administrator registers a Spotify app and saves its Client ID under Settings › Tracking.',
    spotifyHelp:
      'Connect your Spotify account to import your own playlists, those you collaborate on, and your Liked Songs. Spotify does not give the songs of playlists you only follow.',
    connectSpotify: 'Connect Spotify',
    connecting: 'Opening Spotify…',
    connectedAs: (account: string) => `Connected to Spotify as ${account}.`,
    disconnect: 'Disconnect',
    disconnected: 'Spotify is disconnected.',
    spotifyProblem: 'Spotify refused the last request: connect again.',
    likedSongs: 'Liked Songs',
    kinds: {
      own: 'Yours',
      collaborative: 'Collaborative',
      made_for: 'Made for this user',
      liked: 'Your saved songs',
    },
    songs: (count: number) => (count === 1 ? '1 song' : `${count} songs`),
    by: (owner: string) => `by ${owner}`,
    listTitle: 'Imported playlists',
    none: 'No playlist imported yet.',
    states: {
      reading: 'Reading',
      matching: 'Looking for songs',
      ready: 'To check',
      saved: 'Saved',
      failed: 'Failed',
    },
    forName: (name: string) => `for ${name}`,
    progress: (done: number, total: number) => `${done} of ${total} songs looked for`,
    progressLabel: 'Songs looked for',
    counts: (matched: number, likely: number, notFound: number) =>
      `${matched} matched, ${likely} likely, ${notFound} not found`,
    preview: 'Check and save',
    discard: 'Discard',
    discarded: 'The import is discarded.',
    forget: 'Forget the source',
    forgotten: 'The playlist no longer follows its source.',
    follow: 'Follow the source',
    follows: {
      '': 'Not followed',
      daily: 'Every day',
      weekly: 'Every week',
    },
    followHelp:
      'Polyfin reads the source again: new songs are added at the end, and songs gone from it are removed. Songs you added, removed or picked yourself stay as you left them.',
    onlyImporter: (name: string | null) =>
      name !== null
        ? `Only ${name} can have this playlist follow Spotify or sync it: it was imported through their Spotify account.`
        : 'This playlist can no longer follow Spotify or sync: the account that imported it is gone.',
    syncNow: 'Sync now',
    syncStarted: 'Sync started.',
    syncing: 'Syncing…',
    stopFollowing: 'Stop following',
    stopped: 'The playlist no longer follows its source.',
    followSaved: 'Saved.',
    lastSync: 'Last sync',
    neverSynced: 'Not synced yet.',
    syncResult: (added: number, removed: number, unmatched: number) =>
      `${added} added, ${removed} removed, ${unmatched} not found`,
    nextSync: 'Next sync',
    syncFailed: 'The last sync failed',
    previewTitle: (name: string) => `Check ${name}`,
    previewHelp:
      'Matched songs are sure: the same ISRC, or the same title and artist and a length within 3 seconds. Likely ones are close: check them, pick another song, or leave them out. Songs not found are left out of the playlist, unless you find them with Find the song.',
    filters: {
      all: 'All',
      matched: 'Matched',
      likely: 'Likely',
      not_found: 'Not found',
      left_out: 'Left out',
    },
    filtersLabel: 'Entries shown',
    noEntries: 'No entry here.',
    statuses: {
      matched: 'Matched',
      likely: 'Likely',
      not_found: 'Not found',
    },
    leftOutPill: 'Left out',
    pickedPill: 'Your choice',
    song: 'Song',
    musicFolder: 'Music folder',
    addon: 'Music addon',
    leaveOut: 'Leave out',
    putBack: 'Put back',
    takeBack: 'Take back the match',
    findSong: 'Find the song',
    findSongOf: (title: string) => `Find the song for ${title}`,
    searchSong: 'Song to find',
    search: 'Search',
    searchingSongs: 'Searching the music folders and music addons…',
    noSongFound: 'No song found. Try other words.',
    songsFound: (count: number) => (count === 1 ? '1 song found' : `${count} songs found`),
    currentSong: 'Chosen',
    pickSong: 'Choose',
    pickSongNamed: (title: string) => `Choose ${title}`,
    name: 'Playlist name',
    save: 'Save the playlist',
    saving: 'Saving…',
    saved: (name: string) => `${name} is saved.`,
    savedFor: (name: string) => `It is saved as ${name}’s playlist.`,
    close: 'Close',
    ownTitle: 'Your playlists',
    ownHelp:
      'The playlists you own, made in your apps or imported here. Deleting one deletes it in every app, for the users it is shared with too.',
    noOwn: 'You have no playlist yet.',
    importedFrom: {
      file: 'Imported from a file',
      listenbrainz: 'Imported from ListenBrainz',
      lastfm: 'Imported from Last.fm',
      spotify: 'Imported from Spotify',
    },
    emptyPlaylist: 'Empty',
    created: 'Created',
    deletePlaylist: 'Delete',
    deletePlaylistNamed: (name: string) => `Delete ${name}`,
    deleting: 'Deleting…',
    deleteTitle: (name: string) => `Delete the playlist ${name}?`,
    deleteBody:
      'It is deleted in every app, for the users it is shared with too. This cannot be undone.',
    deleteImportedBody:
      'It is deleted in every app, for the users it is shared with too, and its import is forgotten: it no longer follows its source. This cannot be undone.',
    playlistDeleted: (name: string) => `${name} is deleted.`,
    /** What stopped an import or a sync, by the code the server keeps. */
    problems: {
      not_found: 'The source has no such playlist or user.',
      private: 'This playlist is private: only public ones can be read.',
      unreachable: 'The service could not be reached. Try again later.',
      no_key: 'Last.fm is not set up on this server.',
      invalid_key: 'Last.fm refused this server’s API key.',
      not_connected: 'Spotify is not connected, or refused the connection: connect again.',
      empty: 'This playlist has no song.',
      too_many_entries: 'This playlist has too many songs.',
      too_many_playlists:
        'This user has as many playlists as Polyfin allows (200): delete one, then save.',
      playlist_gone: 'The playlist is gone from its source.',
      internal: 'Polyfin ran into an error. Look at the server log.',
    } as Record<string, string>,
    /** The errors of the requests, by code. */
    errors: {
      too_many_imports: 'You have 20 imports not saved: save or discard some first.',
      unreadable_file: 'This file could not be read as a CSV or XSPF playlist.',
      too_many_entries: 'This file has too many songs.',
      file_too_large: 'This file is too large.',
      spotify_unavailable: 'Spotify is not set up on this server.',
      invalid_redirect:
        'Spotify only sends browsers back to an https address, or to 127.0.0.1: this server’s public address under Settings › Notifications, or without one the address you opened Polyfin at, must be one.',
      invalid_code: 'Spotify’s answer is no longer valid: connect again.',
      invalid_state: 'The import has changed meanwhile. Reload the page.',
    } as Record<string, string>,
    returning: 'Connecting Spotify…',
    connected: 'Spotify is connected.',
    refused: 'Spotify was not allowed: nothing is connected.',
  },
}

export default account
