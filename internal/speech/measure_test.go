package speech_test

import (
	"testing"
	"time"

	"github.com/moodiness/polyfin/internal/speech"
	"github.com/moodiness/polyfin/internal/subtitles"
	"github.com/moodiness/polyfin/internal/testspeech"
)

// Against the audio of a version and against a text track of it, a
// subtitle in time fits clearly, one whose lines are a little off fits
// clearly but less, and one late by a second, or of another title, does
// not; a subtitle served synced is measured as timed. One with too few
// lines where the speech was looked for is not judged.
func TestMeasureTellsHowWellASubtitleFits(t *testing.T) {
	t.Parallel()
	const length = 20 * time.Minute
	spoken := testspeech.Bursts(1, length)
	same := func(d time.Duration) time.Duration { return d }
	inTime := testspeech.Cues(spoken, same)
	for name, reference := range map[string]speech.Reference{"audio": testspeech.Heard(spoken, length), "track": whole(spoken, length)} {
		measure := func(cues []subtitles.Cue, timing speech.Timing) speech.Fit {
			t.Helper()
			fit, ok := speech.Measure(cues, reference, timing)
			if !ok {
				t.Fatalf("%s: not judged", name)
			}
			return fit
		}
		best := measure(inTime, speech.Unchanged)
		jittered := measure(testspeech.Jittered(spoken, 300*time.Millisecond, 7), speech.Unchanged)
		late := testspeech.Cues(spoken, func(d time.Duration) time.Duration { return d + time.Second })
		if !best.Clear() || !jittered.Clear() || jittered.Share >= best.Share {
			t.Errorf("%s: in time %+v, jittered %+v", name, best, jittered)
		}
		if fit := measure(late, speech.Unchanged); fit.Clear() {
			t.Errorf("%s: a second late %+v", name, fit)
		}
		if fit := measure(late, speech.Timing{Ratio: 1, Offset: -time.Second}); !fit.Clear() || fit.Share != best.Share {
			t.Errorf("%s: synced %+v, in time %+v", name, fit, best)
		}
		if fit := measure(testspeech.Cues(testspeech.Bursts(2, length), same), speech.Unchanged); fit.Clear() {
			t.Errorf("%s: another title %+v", name, fit)
		}
	}
	few := testspeech.Cues(spoken[:5], same)
	if fit, ok := speech.Measure(few, testspeech.Heard(spoken, length), speech.Unchanged); ok {
		t.Errorf("a few lines outside the stretches judged %+v", fit)
	}
}
