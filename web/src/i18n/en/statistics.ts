/** System › Statistics, and each user's own under My account. */
const statistics = {
  statistics: {
    diagnostics: {
      title: 'Diagnostics',
      help: (limit: number) =>
        `Up to ${limit} PlaybackInfo requests in the past 24 hours, cleared on restart. Apps can ask about a title without playing it.`,
      refresh: 'Refresh',
      allApps: 'All apps',
      empty: 'No requests yet',
      emptyHint: 'Open a title in a Jellyfin app and refresh this view.',
      requests: 'Requests',
      errors: 'Failures',
      confirmed: 'Reported by the app',
      switches: 'Changed source',
      timings: 'Start times',
      stage: 'Step',
      samples: 'Samples',
      median: 'Median',
      preparation: 'Source selected',
      firstByte: 'First media byte sent',
      report: 'First app report',
      explanation:
        'The preparation steps show individual durations. Selection includes analysis. Media wait starts when the app requests the file or segment. Other milestones start at PlaybackInfo. Only observed steps count. The first byte can precede the first picture. P95 covers 95% of samples.',
      changes: {
        title: 'Recent playback changes',
        compare: 'Compare requests',
        hide: 'Hide comparison',
        latest: 'Latest requests',
        previous: 'Previous requests',
        failures: (now: number, before: number, n: number) =>
          `${now} of the last ${n} requests failed, up from ${before} of the previous ${n}.`,
        timing: (now: string, before: string, n: number) =>
          `The median for the last ${n} requests rose to ${now} ms from ${before} ms for the previous ${n}.`,
        mixed: 'Open the failed requests to check each error and the suggested next step.',
        preparation: 'Compare the versions tried and the time spent on each preparation step.',
        lookupMs:
          'Title and access checks took longer. Check the server load and database response times.',
        sourcesMs:
          'Finding sources took longer. Check how quickly the library or add-ons return versions.',
        selectionMs:
          'Selection took longer. Compare the number of versions tried and the time spent analyzing them.',
        mediaWaitMs:
          'Check how quickly the source responds and, for converted streams, the load on the transcoder.',
      },
      recent: 'Recent requests',
      all: 'All',
      noFailures: 'No failures for this selection.',
      lookup: 'Title and access',
      sources: 'Finding sources',
      selection: 'Selection including analysis',
      analysis: 'Of which, last version analysis',
      mediaWait: 'Media request to first byte',
      stop: 'End of session',
      tries: 'Versions tried',
      switched: 'Source changed',
      unknown: 'Unknown title',
      states: {
        prepared: 'Prepared',
        served: 'Data sent',
        reported: 'Reported',
        stopped: 'Stopped',
        failed: 'Failed',
        cancelled: 'Cancelled',
      },
      helpFor: {
        app_error:
          'The app reported a playback error. Try another app or a different track for this title.',
        no_compatible_stream:
          'No compatible stream. Check the versions of the title and the user’s conversion permissions.',
        limit:
          'A playback or provider limit was reached. Check the active streams before trying again.',
        stream_error: 'The stream broke. Check the source and the transcoder in Health.',
        unreleased: 'This title is waiting for its digital release. Check the release date.',
        timeout:
          'The app’s time limit was reached. Try another version or check the torrent in Health.',
        request_error: 'Preparation failed. Check the server log at the time of this request.',
      },
    },
    title: 'Statistics',
    description:
      'How the server is used: hours watched and listened, the titles, songs, apps and devices, and how videos reach the apps. Audiobooks are not counted.',
    shown: 'Show',
    shownNames: { video: 'Videos', music: 'Music' },
    period: 'Period',
    periods: { '7d': '7 days', '30d': '30 days', year: 'Year', all: 'All' },
    user: 'User',
    allUsers: 'All users',
    exportCsv: 'Export CSV',
    historyOff: {
      server: 'The playback history is off: new playbacks are not counted.',
      own: 'The playback history is off on this server: new playbacks are not counted.',
    },
    openSettings: 'Open Settings › Playback',
    empty: { video: 'No playback in this period', music: 'No listen in this period' },
    emptyHint: {
      video: 'Videos played for at least 10 seconds in a Jellyfin app show here once they stop.',
      music:
        'A song counts once it played for half its length or 4 minutes, as for scrobbles. Songs listened to show here once they stop.',
    },
    figures: {
      played: 'Hours watched',
      plays: 'Playbacks',
      users: 'Users',
      sent: 'Data sent',
      received: 'Data received',
    },
    receivedHelp:
      'Data received is what the whole server read from its sources over the days of the period. Reads the source cache answered are not counted.',
    perDay: 'Hours watched per day',
    perMonth: 'Hours watched per month',
    perUser: 'Hours watched per user',
    movies: 'Most played movies',
    series: 'Most played series',
    channels: 'Most played channels',
    apps: 'Apps',
    devices: 'Devices',
    methods: 'How videos play',
    methodNames: {
      direct_play: 'Direct play',
      direct_stream: 'Remux',
      conversion: 'Conversion',
      video_conversion: 'Video conversion',
      audio_conversion: 'Audio conversion',
      '': 'Not known',
    },
    hours: 'Busiest hours',
    hoursHelp: 'Hours watched at each hour of the week, in your time zone.',
    hoursCell: (day: string, hour: string, time: string) => `${day} ${hour}: ${time}`,
    plays: (count: number) => (count === 1 ? '1 playback' : `${count} playbacks`),
    users: (count: number) => (count === 1 ? '1 user' : `${count} users`),
    share: (percent: string) => `${percent} of playbacks`,
    none: 'None in this period.',
    unknownApp: 'Unknown app',
    unknownDevice: 'Unknown device',
    bar: (label: string, time: string) => `${label}: ${time}`,
    history: 'Recent playbacks',
    historyEmpty: 'No playback in this period.',
    columns: {
      played: 'Played',
      sent: 'Data sent',
    },
    appOn: (app: string, device: string) => (app && device ? `${app} on ${device}` : app || device),
    /** A playback a guest started through a share link. */
    shared: 'Shared',
    sharedHelp: 'Played by a guest through a share link',
    sharedLink: 'Shared link',
    /** The device of a guest's playback through a share link. */
    webBrowser: 'Web browser',
    showMore: 'Show more',
    loadingMore: 'Loading…',
    /** The songs listened to. */
    music: {
      figures: { played: 'Hours listened', listens: 'Listens' },
      perDay: 'Hours listened per day',
      perMonth: 'Hours listened per month',
      perUser: 'Hours listened per user',
      artists: 'Most listened artists',
      albums: 'Most listened albums',
      songs: 'Most listened songs',
      hours: 'When music plays',
      hoursHelp:
        'Hours listened at each hour of the week, in your time zone. Each song counts in the hour it started.',
      listens: (count: number) => (count === 1 ? '1 listen' : `${count} listens`),
      history: 'Recent listens',
      historyEmpty: 'No listen in this period.',
      columns: { played: 'Listened' },
    },
  },
}

export default statistics
