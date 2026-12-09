package update

// releaseMLDSAKeys are the public keys a manifest's ML-DSA signature is
// checked against: base64 ML-DSA-87 keys, separated by commas, as
// polyfin-release-sign keygen -mldsa prints them. As with releaseKeys,
// two are carried: the one the release workflow signs with, then a spare
// kept offline (see docs/development.md). A build pointing at a fake sets
// them with -ldflags "-X github.com/moodiness/polyfin/internal/desktop/update.releaseMLDSAKeys=…".
var releaseMLDSAKeys = "" +
	// The signing key.
	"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" +
	"jDKzt6zG+7qZ7uGGGBR4xcnE+4fY+19J6r/f" +
	"," +
	// The spare.
	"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" +
	"fh/m6iTlbx0dZmuyeh87gkHLNvcfOFlI+BRC"
