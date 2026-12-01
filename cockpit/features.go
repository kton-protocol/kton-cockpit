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
)

// Features lists this cockpit's features, in a fixed order.
func Features() []string {
	return []string{FeatureSayBatch, FeatureSayStoredFields}
}
