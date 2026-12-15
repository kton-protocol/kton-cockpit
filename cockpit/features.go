package cockpit

// Features name what this cockpit can do that a frontend may need to know before it relies on it, as
// stable words rather than a release number: a build from main reports its version as "(devel)", so a
// frontend that compared release numbers would take every such build for an old one. A feature, once
// listed, stays listed while the behaviour it names holds.
const (
	// FeatureSayBatch: say --batch and serve's say/batch, all or none, one commit (SPEC §8.9).
	FeatureSayBatch = "say.batch"
	// FeatureSayStoredFields: a refusal after a claim was stored carries stored, waiting, hanging and
	// refused, and no field means nothing was stored (SPEC §6).
	FeatureSayStoredFields = "say.stored-fields"
	// FeatureIdentity: the identity verb, `cockpit identity`, cockpit_identity and serve's identity
	// (SPEC §12.8); it answers where the configuration turns it on (verbs.identity).
	FeatureIdentity = "identity"
	// FeatureSayUnlessSaid: say --unless-said, SayRequest.UnlessSaid and say/batch's unlessSaid, batch-wide
	// and per claim; a repeat of a statement this key already said is not signed and is answered as a
	// repeat, also when its expectHead is stale (SPEC §8.10).
	FeatureSayUnlessSaid = "say.unless-said"
	// FeatureRuns: serve's workflow/run answering its runId at once, run/list and run/status, and the run
	// events runStarted, runState and runFinished, which carry the run's start and, once ended, its end
	// (SPEC §12.5).
	FeatureRuns = "runs"
	// FeatureFederationPull: serve's federation/pull and initialize's events.pullMs, which pulls the federation
	// sources in the background; `federation pull --json`; and events/sourcePulled carrying from and to
	// (SPEC §9.8, SPEC §12.5).
	FeatureFederationPull = "federation.pull"
	// FeaturePublishClaims: PublishRequest.Claims, cockpit_publish's claims and publish --claim/--set: claims
	// about the new foton signed after it and committed in its commit, their text in the message (SPEC §7.9).
	FeaturePublishClaims = "publish.claims"
	// FeaturePublishHeading: PublishRequest.Heading, cockpit_publish's heading and publish --heading: the words a
	// step's two commits are headed with, every claim then a block of the body (SPEC §7.4).
	FeaturePublishHeading = "publish.heading"
)

// Features lists the core's features, in a fixed order. A linked module adds its own (module.Module's
// Features), which version --json and serve list after these; module.ReservedFeatures holds the same words,
// so no module can declare one of them.
func Features() []string {
	return []string{FeatureSayBatch, FeatureSayStoredFields, FeatureIdentity, FeatureSayUnlessSaid, FeatureRuns, FeatureFederationPull, FeaturePublishClaims, FeaturePublishHeading}
}
