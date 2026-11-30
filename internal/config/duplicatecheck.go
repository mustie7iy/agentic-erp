package config

// DuplicateCheck is how a new material's create change finds the
// materials it may duplicate beyond those of its very description (ADR-0082
// As built S1b2): with SimilarityThreshold set, those with a description
// in its language at least that similar to its own, in percent; zero, the
// default, finds only equal descriptions, as before.
type DuplicateCheck struct {
	SimilarityThreshold int `yaml:"similarity_threshold,omitempty" json:"similarity_threshold,omitempty"`
}

// Similarity thresholds a tenant may set, in percent. Below the lowest,
// pg_trgm's own default limit (SHOW pg_trgm.similarity_threshold: 0.3),
// descriptions sharing a word or two match and the list says nothing; 100
// still finds descriptions that differ only in punctuation, which the
// equality check does not.
const (
	MinSimilarityThreshold = 30
	MaxSimilarityThreshold = 100
)

// On reports whether the check finds similar materials.
func (d DuplicateCheck) On() bool { return d.SimilarityThreshold != 0 }

// duplicateCheck checks the threshold: absent, or a whole percent from
// MinSimilarityThreshold to MaxSimilarityThreshold.
func (v *validator) duplicateCheck(d DuplicateCheck) {
	if d.On() && (d.SimilarityThreshold < MinSimilarityThreshold || d.SimilarityThreshold > MaxSimilarityThreshold) {
		v.err("materials.duplicate_check.similarity_threshold", "must be a whole percent from %d to %d", MinSimilarityThreshold, MaxSimilarityThreshold)
	}
}
